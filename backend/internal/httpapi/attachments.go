package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/assets"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/attachments"
	"github.com/ragbuaj/NoNameProject/backend/internal/qrlabel"
	"github.com/ragbuaj/NoNameProject/backend/internal/storage"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

// Attachments is the attachment store the handlers use (*attachments.Store
// in production, a fake in unit tests).
type Attachments interface {
	List(ctx context.Context, scope authz.Scoped, assetID uuid.UUID) ([]attachments.Attachment, error)
	Get(ctx context.Context, scope authz.Scoped, assetID, id uuid.UUID) (attachments.Attachment, error)
	Create(ctx context.Context, actor, assetID uuid.UUID, up attachments.Upload) (attachments.Attachment, error)
	MarkReady(ctx context.Context, actor, assetID, id uuid.UUID) (attachments.Attachment, error)
	DeletePending(ctx context.Context, actor, assetID, id uuid.UUID) (bool, error)
	Delete(ctx context.Context, actor, assetID, id uuid.UUID) (attachments.Attachment, error)
}

// maxLabels is how many labels one request may print.
const maxLabels = 100

// attachmentHandlers serves the files and labels of assets. Every route
// resolves the asset first, inside the caller's asset.read / asset.manage
// scope; the file is reachable only through that.
type attachmentHandlers struct {
	store   Attachments
	assets  Assets
	files   storage.FileStorage
	webBase string
	log     *slog.Logger
}

func (h attachmentHandlers) register(rs *routes) {
	read := held(authz.AssetRead)
	manage := held(authz.AssetManage)

	rs.handle("GET /api/v1/assets/{id}/attachments", read, plain(h.list))
	rs.handle("POST /api/v1/assets/{id}/attachments", manage, h.create)
	rs.handle("POST /api/v1/assets/{id}/attachments/{attachmentId}/complete", manage, h.complete)
	rs.handle("GET /api/v1/assets/{id}/attachments/{attachmentId}/download", read, plain(h.download))
	rs.handle("DELETE /api/v1/assets/{id}/attachments/{attachmentId}", manage, h.remove)
	rs.handle("GET /api/v1/assets/{id}/label", read, plain(h.label))
	rs.handle("POST /api/v1/assets/labels", read, plain(h.labels))
}

type attachmentJSON struct {
	ID          uuid.UUID  `json:"id"`
	Kind        string     `json:"kind"`
	FileName    string     `json:"file_name"`
	ContentType string     `json:"content_type"`
	Size        int64      `json:"size"`
	Status      string     `json:"status"`
	UploadedBy  uuid.UUID  `json:"uploaded_by"`
	CreatedAt   time.Time  `json:"created_at"`
	ReadyAt     *time.Time `json:"ready_at,omitempty"`
}

func attachmentView(a attachments.Attachment) attachmentJSON {
	return attachmentJSON{
		ID: a.ID, Kind: a.Kind, FileName: a.FileName, ContentType: a.ContentType, Size: a.Size,
		Status: a.Status, UploadedBy: a.UploadedBy, CreatedAt: a.CreatedAt, ReadyAt: a.ReadyAt,
	}
}

func assetReadScope(ctx context.Context) authz.Scoped {
	return authz.Filter(ctx, authz.AssetRead, assets.Data("a"))
}

func assetManageScope(ctx context.Context) authz.Scoped {
	return authz.Filter(ctx, authz.AssetManage, assets.Data("a"))
}

func attachmentID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("attachmentId"))
	if err != nil || id == uuid.Nil {
		writeErr(w, http.StatusNotFound, "not_found")
		return uuid.Nil, false
	}
	return id, true
}

// keyOf returns the object key of an attachment after checking it still lies
// inside the caller's tenant: a row is data from outside the process, and the
// check is cheap.
func keyOf(ctx context.Context, a attachments.Attachment) (string, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return "", err
	}
	tenantID, err := uuid.Parse(tid.String())
	if err != nil {
		return "", err
	}
	if err := storage.CheckKey(tenantID, a.Key); err != nil {
		return "", err
	}
	return a.Key, nil
}

// stagingKeyOf returns the temporary upload key of an attachment after
// checking it lies inside the caller's tenant.
func stagingKeyOf(ctx context.Context, a attachments.Attachment) (string, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return "", err
	}
	tenantID, err := uuid.Parse(tid.String())
	if err != nil {
		return "", err
	}
	key := storage.AssetStagingKey(tenantID, a.AssetID, a.ID)
	if err := storage.CheckKey(tenantID, key); err != nil {
		return "", err
	}
	return key, nil
}

func (h attachmentHandlers) list(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	items, err := h.store.List(r.Context(), assetReadScope(r.Context()), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := make([]attachmentJSON, 0, len(items))
	for _, a := range items {
		out = append(out, attachmentView(a))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

type createAttachmentBody struct {
	FileName    *string `json:"file_name"`
	ContentType *string `json:"content_type"`
	Size        *int64  `json:"size"`
}

type uploadJSON struct {
	URL       string            `json:"url"`
	Method    string            `json:"method"`
	Headers   map[string]string `json:"headers"`
	ExpiresAt time.Time         `json:"expires_at"`
}

// create checks what the client says about the file, records a pending
// attachment and hands back a short-lived URL bound to exactly that type and
// size. The key is never taken from, or shown to, the client.
func (h attachmentHandlers) create(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var b createAttachmentBody
	if !decodeBody(w, r, &b) {
		return
	}
	errs := map[string]string{}
	if b.FileName == nil {
		errs["file_name"] = "required"
	}
	if b.ContentType == nil {
		errs["content_type"] = "required"
	}
	if b.Size == nil {
		errs["size"] = "required"
	}
	if len(errs) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, errorResponse{Error: "validation_failed", Fields: errs})
		return
	}
	up, errs := attachments.CheckUpload(*b.FileName, *b.ContentType, *b.Size)
	if len(errs) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, errorResponse{Error: "validation_failed", Fields: errs})
		return
	}
	ctx := r.Context()
	a, err := h.store.Create(ctx, actor, id, up)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	stagingKey, err := stagingKeyOf(ctx, a)
	if err == nil {
		var p storage.Presigned
		p, err = h.files.PresignUpload(ctx, stagingKey, storage.UploadOptions{ContentType: a.ContentType, Size: a.Size})
		if err == nil {
			writeJSON(w, http.StatusCreated, map[string]any{
				"attachment": attachmentView(a),
				"upload":     uploadJSON{URL: p.URL, Method: p.Method, Headers: p.Headers, ExpiresAt: p.ExpiresAt},
			})
			return
		}
	}
	// No URL to give: do not leave a pending record behind.
	_, _ = h.store.DeletePending(context.WithoutCancel(ctx), actor, id, a.ID)
	h.fail(w, r, err)
}

// complete is called after the client has put the file. The server looks at
// the stored object itself: it must exist, have the declared size and type,
// and start with the bytes of that type. Anything else is deleted.
func (h attachmentHandlers) complete(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	aid, ok := attachmentID(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	a, err := h.store.Get(ctx, assetManageScope(ctx), id, aid)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if a.Status == attachments.StatusReady {
		writeJSON(w, http.StatusOK, attachmentView(a))
		return
	}
	finalKey, err := keyOf(ctx, a)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	stagingKey, err := stagingKeyOf(ctx, a)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	reject := func(field, code string) {
		_ = h.files.Delete(context.WithoutCancel(ctx), stagingKey)
		_, _ = h.store.DeletePending(context.WithoutCancel(ctx), actor, id, aid)
		writeJSON(w, http.StatusUnprocessableEntity, errorResponse{Error: "validation_failed", Fields: map[string]string{field: code}})
	}
	handleMissingStaging := func() {
		cur, gerr := h.store.Get(ctx, assetManageScope(ctx), id, aid)
		switch {
		case gerr == nil && cur.Status == attachments.StatusReady:
			writeJSON(w, http.StatusOK, attachmentView(cur))
		case errors.Is(gerr, attachments.ErrNotFound):
			writeErr(w, http.StatusNotFound, "not_found")
		case gerr != nil:
			h.fail(w, r, gerr)
		default:
			writeJSON(w, http.StatusUnprocessableEntity, errorResponse{Error: "validation_failed", Fields: map[string]string{"file": "not_uploaded"}})
		}
	}
	info, err := h.files.Stat(ctx, stagingKey)
	switch {
	case errors.Is(err, storage.ErrNotFound):
		// Not uploaded (yet), or a concurrent complete just promoted and deleted it.
		handleMissingStaging()
		return
	case err != nil:
		h.fail(w, r, err)
		return
	case info.Size != a.Size:
		reject("size", "mismatch")
		return
	case info.ContentType != a.ContentType:
		reject("content_type", "mismatch")
		return
	}
	handlePreconditionFailed := func() {
		cur, gerr := h.store.Get(ctx, assetManageScope(ctx), id, aid)
		switch {
		case gerr == nil && cur.Status == attachments.StatusReady:
			writeJSON(w, http.StatusOK, attachmentView(cur))
		case errors.Is(gerr, attachments.ErrNotFound):
			writeErr(w, http.StatusNotFound, "not_found")
		case gerr != nil:
			h.fail(w, r, gerr)
		default:
			writeErr(w, http.StatusConflict, "file_changed")
		}
	}
	etag := info.ETag
	head, err := h.files.Head(ctx, stagingKey, 512, etag)
	switch {
	case errors.Is(err, storage.ErrNotFound):
		handleMissingStaging()
		return
	case errors.Is(err, storage.ErrPreconditionFailed):
		handlePreconditionFailed()
		return
	case err != nil:
		h.fail(w, r, err)
		return
	}
	if !attachments.SniffOK(a.ContentType, head) {
		reject("content_type", "content_mismatch")
		return
	}
	if attachments.IsOOXML(a.ContentType) {
		data, err := h.files.Read(ctx, stagingKey, a.Size)
		if errors.Is(err, storage.ErrNotFound) {
			handleMissingStaging()
			return
		}
		if errors.Is(err, storage.ErrTooLarge) {
			reject("size", "mismatch")
			return
		}
		if err != nil {
			h.fail(w, r, err)
			return
		}
		if int64(len(data)) != a.Size {
			reject("size", "mismatch")
			return
		}
		if !attachments.ValidateOOXML(a.ContentType, data) {
			reject("content_type", "content_mismatch")
			return
		}
	}
	if err := h.files.Copy(ctx, stagingKey, finalKey, etag); err != nil {
		switch {
		case errors.Is(err, storage.ErrNotFound):
			handleMissingStaging()
		case errors.Is(err, storage.ErrPreconditionFailed):
			handlePreconditionFailed()
		default:
			h.fail(w, r, err)
		}
		return
	}
	a, err = h.store.MarkReady(ctx, actor, id, aid)
	if err != nil {
		cur, gerr := h.store.Get(context.WithoutCancel(ctx), assetManageScope(ctx), id, aid)
		if errors.Is(gerr, attachments.ErrNotFound) || (gerr == nil && cur.Status == attachments.StatusPending) {
			_ = h.files.Delete(context.WithoutCancel(ctx), finalKey)
		}
		h.fail(w, r, err)
		return
	}
	_ = h.files.Delete(context.WithoutCancel(ctx), stagingKey)
	writeJSON(w, http.StatusOK, attachmentView(a))
}

// download answers with a URL that lives a minute, only after the asset (and
// so the file) is confirmed to be within the caller's asset.read scope.
func (h attachmentHandlers) download(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	aid, ok := attachmentID(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	a, err := h.store.Get(ctx, assetReadScope(ctx), id, aid)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if a.Status != attachments.StatusReady {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	key, err := keyOf(ctx, a)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	// Photos show in the page; everything else is saved, never rendered.
	disposition := "attachment"
	if a.Kind == attachments.KindPhoto {
		disposition = "inline"
	}
	p, err := h.files.PresignDownload(ctx, key, storage.DownloadOptions{
		ContentType: a.ContentType, Disposition: disposition, FileName: a.FileName,
	})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"url": p.URL, "expires_at": p.ExpiresAt})
}

func (h attachmentHandlers) remove(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	aid, ok := attachmentID(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	a, err := h.store.Delete(ctx, actor, id, aid)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	// The record is gone and committed; a failure to delete the object only
	// leaves an orphan that nothing can reach.
	if key, kerr := keyOf(ctx, a); kerr == nil {
		if derr := h.files.Delete(context.WithoutCancel(ctx), key); derr != nil {
			h.log.WarnContext(ctx, "delete object failed", slog.String("attachment_id", a.ID.String()), slog.Any("error", derr))
		}
	}
	if skey, kerr := stagingKeyOf(ctx, a); kerr == nil {
		if derr := h.files.Delete(context.WithoutCancel(ctx), skey); derr != nil {
			h.log.WarnContext(ctx, "delete staging object failed", slog.String("attachment_id", a.ID.String()), slog.Any("error", derr))
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// label prints the label of one asset; labels prints many.
func (h attachmentHandlers) label(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	h.writeLabels(w, r, []uuid.UUID{id})
}

type labelsBody struct {
	IDs []uuid.UUID `json:"ids"`
}

func (h attachmentHandlers) labels(w http.ResponseWriter, r *http.Request) {
	var b labelsBody
	if !decodeBody(w, r, &b) {
		return
	}
	switch {
	case len(b.IDs) == 0:
		writeJSON(w, http.StatusUnprocessableEntity, errorResponse{Error: "validation_failed", Fields: map[string]string{"ids": "required"}})
		return
	case len(b.IDs) > maxLabels:
		writeJSON(w, http.StatusUnprocessableEntity, errorResponse{Error: "validation_failed", Fields: map[string]string{"ids": "too_many"}})
		return
	}
	// Keep the order the caller chose, drop repeats.
	seen := map[uuid.UUID]bool{}
	ids := make([]uuid.UUID, 0, len(b.IDs))
	for _, id := range b.IDs {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if slices.Contains(ids, uuid.Nil) {
		writeJSON(w, http.StatusUnprocessableEntity, errorResponse{Error: "validation_failed", Fields: map[string]string{"ids": "invalid"}})
		return
	}
	h.writeLabels(w, r, ids)
}

type assetBatchGetter interface {
	GetMany(ctx context.Context, scope authz.Scoped, ids []uuid.UUID) ([]assets.Asset, error)
}

// writeLabels reads each asset in the caller's scope (all of them, or 404:
// no partial sheet that would hint at which ids exist) and writes the sheet.
// The QR holds the asset page address only; the page itself needs a login.
func (h attachmentHandlers) writeLabels(w http.ResponseWriter, r *http.Request, ids []uuid.UUID) {
	ctx := r.Context()
	scope := assetReadScope(ctx)
	labels := make([]qrlabel.Label, 0, len(ids))
	if bg, ok := h.assets.(assetBatchGetter); ok {
		found, err := bg.GetMany(ctx, scope, ids)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		byID := make(map[uuid.UUID]assets.Asset, len(found))
		for _, a := range found {
			byID[a.ID] = a
		}
		for _, id := range ids {
			a, ok := byID[id]
			if !ok {
				h.fail(w, r, assets.ErrNotFound)
				return
			}
			labels = append(labels, qrlabel.Label{ID: a.ID, Code: a.Code, Name: a.Name, Site: a.SiteName})
		}
	} else {
		for _, id := range ids {
			a, err := h.assets.Get(ctx, scope, id)
			if err != nil {
				h.fail(w, r, err)
				return
			}
			labels = append(labels, qrlabel.Label{ID: a.ID, Code: a.Code, Name: a.Name, Site: a.SiteName})
		}
	}
	page, err := qrlabel.Sheet(h.webBase, labels)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	hd := w.Header()
	hd.Set("Content-Type", "text/html; charset=utf-8")
	hd.Set("Cache-Control", "no-store")
	hd.Set("X-Content-Type-Options", "nosniff")
	// A printable page only: no script, no external resource.
	hd.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	_, _ = w.Write(page)
}

func (h attachmentHandlers) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, attachments.ErrNotFound), errors.Is(err, assets.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not_found")
	case errors.Is(err, attachments.ErrTooMany):
		writeErr(w, http.StatusConflict, "too_many_attachments")
	case errors.Is(err, attachments.ErrBusy), errors.Is(err, assets.ErrBusy):
		w.Header().Set("Retry-After", "1")
		writeErr(w, http.StatusServiceUnavailable, "busy")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		writeErr(w, http.StatusServiceUnavailable, "unavailable")
	default:
		h.log.ErrorContext(r.Context(), "attachment request failed",
			slog.String("method", r.Method), slog.String("path", r.URL.Path), slog.Any("error", err))
		writeErr(w, http.StatusInternalServerError, "internal")
	}
}
