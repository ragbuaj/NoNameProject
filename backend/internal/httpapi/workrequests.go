package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/attachments"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/organization"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/workrequests"
	"github.com/ragbuaj/NoNameProject/backend/internal/storage"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

// WorkRequests is the store the work request HTTP handlers use
// (*workrequests.Store in production, a fake in unit tests).
type WorkRequests interface {
	Create(ctx context.Context, actor uuid.UUID, scope authz.Scoped, in workrequests.CreateInput) (workrequests.WorkRequest, error)
	List(ctx context.Context, actor uuid.UUID, scope authz.Scoped, includeOwn bool, filter workrequests.ListFilter) ([]workrequests.WorkRequest, error)
	Get(ctx context.Context, actor uuid.UUID, scope authz.Scoped, includeOwn bool, id uuid.UUID) (workrequests.WorkRequest, error)
	Verify(ctx context.Context, actor uuid.UUID, scope authz.Scoped, id uuid.UUID, version int32, note string) (workrequests.WorkRequest, error)
	Reject(ctx context.Context, actor uuid.UUID, scope authz.Scoped, id uuid.UUID, version int32, reason string) (workrequests.WorkRequest, error)
	CreatePhoto(ctx context.Context, actor uuid.UUID, scope authz.Scoped, includeOwn bool, requestID uuid.UUID, fileName, contentType string, size int64) (workrequests.Photo, error)
	GetPhoto(ctx context.Context, actor uuid.UUID, scope authz.Scoped, includeOwn bool, requestID, photoID uuid.UUID) (workrequests.Photo, error)
	MarkPhotoReady(ctx context.Context, actor uuid.UUID, scope authz.Scoped, includeOwn bool, requestID, photoID uuid.UUID) (workrequests.Photo, error)
	DeletePendingPhoto(ctx context.Context, actor uuid.UUID, scope authz.Scoped, includeOwn bool, requestID, photoID uuid.UUID) (bool, error)
}

var _ WorkRequests = (*workrequests.Store)(nil)

type workRequestHandlers struct {
	store WorkRequests
	files storage.FileStorage
	log   *slog.Logger
}

func (h workRequestHandlers) register(rs *routes) {
	read := heldAny(authz.WOCreate, authz.WORead, authz.DamageReportCreate)
	report := held(authz.DamageReportCreate)
	verify := held(authz.WOCreate)
	photoWrite := heldAny(authz.DamageReportCreate, authz.WOCreate)

	rs.handle("GET /api/v1/work-requests", read, h.list)
	rs.handle("POST /api/v1/work-requests", report, h.create)
	rs.handle("GET /api/v1/work-requests/{id}", read, h.get)
	rs.handle("POST /api/v1/work-requests/{id}/verify", verify, h.verify)
	rs.handle("POST /api/v1/work-requests/{id}/reject", verify, h.reject)
	rs.handle("POST /api/v1/work-requests/{id}/photos", photoWrite, h.createPhoto)
	rs.handle("POST /api/v1/work-requests/{id}/photos/{photoId}/complete", photoWrite, h.completePhoto)
	rs.handle("GET /api/v1/work-requests/{id}/photos/{photoId}/download", read, h.downloadPhoto)
}

// ------------------------------------------------------------------- scope

func workRequestCreateScope(ctx context.Context) authz.Scoped {
	return authz.Filter(ctx, authz.DamageReportCreate, workrequests.Data("a"))
}

func workRequestReadScope(ctx context.Context) (authz.Scoped, bool) {
	g := authz.GrantsFrom(ctx)
	data := workrequests.Data("r")
	scope := g.Filter(authz.WOCreate, data).Or(g.Filter(authz.WORead, data))
	return scope, g.Has(authz.DamageReportCreate)
}

func workRequestVerifyScope(ctx context.Context) authz.Scoped {
	return authz.Filter(ctx, authz.WOCreate, workrequests.Data("r"))
}

// ------------------------------------------------------------------ JSON

type photoJSON struct {
	ID            uuid.UUID                `json:"id"`
	WorkRequestID uuid.UUID                `json:"work_request_id"`
	FileName      string                   `json:"file_name"`
	ContentType   string                   `json:"content_type"`
	Size          int64                    `json:"size"`
	Status        workrequests.PhotoStatus `json:"status"`
	UploadedBy    uuid.UUID                `json:"uploaded_by"`
	CreatedAt     time.Time                `json:"created_at"`
}

func toPhotoJSON(p workrequests.Photo) photoJSON {
	return photoJSON{
		ID:            p.ID,
		WorkRequestID: p.WorkRequestID,
		FileName:      p.FileName,
		ContentType:   p.ContentType,
		Size:          p.SizeBytes,
		Status:        p.Status,
		UploadedBy:    p.UploadedBy,
		CreatedAt:     p.CreatedAt,
	}
}

type workRequestJSON struct {
	ID               uuid.UUID            `json:"id"`
	RequestNo        string               `json:"request_no"`
	AssetID          uuid.UUID            `json:"asset_id"`
	AssetCode        string               `json:"asset_code"`
	AssetName        string               `json:"asset_name"`
	CompanyID        uuid.UUID            `json:"company_id"`
	SiteID           uuid.UUID            `json:"site_id"`
	SiteName         string               `json:"site_name"`
	DepartmentID     *uuid.UUID           `json:"department_id"`
	Title            string               `json:"title"`
	Description      string               `json:"description"`
	Urgency          workrequests.Urgency `json:"urgency"`
	ReportedBy       uuid.UUID            `json:"reported_by"`
	ReporterName     string               `json:"reporter_name"`
	ReportedAt       time.Time            `json:"reported_at"`
	Status           workrequests.Status  `json:"status"`
	VerifiedBy       *uuid.UUID           `json:"verified_by"`
	VerifierName     string               `json:"verifier_name"`
	VerifiedAt       *time.Time           `json:"verified_at"`
	VerificationNote string               `json:"verification_note"`
	RejectionReason  string               `json:"rejection_reason"`
	WorkOrderID      *uuid.UUID           `json:"work_order_id"`
	Version          int32                `json:"version"`
	CreatedAt        time.Time            `json:"created_at"`
	UpdatedAt        time.Time            `json:"updated_at"`
	Photos           []photoJSON          `json:"photos"`
}

func toWorkRequestJSON(wr workrequests.WorkRequest) workRequestJSON {
	photos := make([]photoJSON, 0, len(wr.Photos))
	for _, p := range wr.Photos {
		photos = append(photos, toPhotoJSON(p))
	}
	return workRequestJSON{
		ID:               wr.ID,
		RequestNo:        wr.RequestNo,
		AssetID:          wr.AssetID,
		AssetCode:        wr.AssetCode,
		AssetName:        wr.AssetName,
		CompanyID:        wr.CompanyID,
		SiteID:           wr.SiteID,
		SiteName:         wr.SiteName,
		DepartmentID:     wr.DepartmentID,
		Title:            wr.Title,
		Description:      wr.Description,
		Urgency:          wr.Urgency,
		ReportedBy:       wr.ReportedBy,
		ReporterName:     wr.ReporterName,
		ReportedAt:       wr.ReportedAt,
		Status:           wr.Status,
		VerifiedBy:       wr.VerifiedBy,
		VerifierName:     wr.VerifierName,
		VerifiedAt:       wr.VerifiedAt,
		VerificationNote: wr.VerificationNote,
		RejectionReason:  wr.RejectionReason,
		WorkOrderID:      wr.WorkOrderID,
		Version:          wr.Version,
		CreatedAt:        wr.CreatedAt,
		UpdatedAt:        wr.UpdatedAt,
		Photos:           photos,
	}
}

type createWorkRequestBody struct {
	AssetID     *string `json:"asset_id"`
	Title       *string `json:"title"`
	Description *string `json:"description"`
	Urgency     *string `json:"urgency"`
}

type verifyWorkRequestBody struct {
	Version *int32  `json:"version"`
	Note    *string `json:"note"`
}

type rejectWorkRequestBody struct {
	Version *int32  `json:"version"`
	Reason  *string `json:"reason"`
}

// ---------------------------------------------------------------- handlers

func (h workRequestHandlers) list(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	errs := organization.FieldErrors{}
	var filter workrequests.ListFilter

	if raw := r.URL.Query().Get("status"); raw != "" {
		st := workrequests.Status(raw)
		if !st.Valid() {
			errs["status"] = "invalid"
		} else {
			filter.Status = st
		}
	}
	if raw := r.URL.Query().Get("urgency"); raw != "" {
		urg := workrequests.Urgency(raw)
		if !urg.Valid() {
			errs["urgency"] = "invalid"
		} else {
			filter.Urgency = urg
		}
	}
	if raw := r.URL.Query().Get("asset_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil || id == uuid.Nil {
			errs["asset_id"] = "invalid"
		} else {
			filter.AssetID = id
		}
	}
	if raw := r.URL.Query().Get("q"); raw != "" {
		if !utf8.ValidString(raw) || strings.ContainsRune(raw, 0) || utf8.RuneCountInString(raw) > 100 {
			errs["q"] = "invalid"
		} else {
			filter.Query = raw
		}
	}
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > workrequests.MaxListLimit {
			errs["limit"] = "invalid"
		} else {
			filter.Limit = n
		}
	}
	if !validOrReport400(w, errs) {
		return
	}

	ctx := r.Context()
	scope, includeOwn := workRequestReadScope(ctx)
	list, err := h.store.List(ctx, actor, scope, includeOwn, filter)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	items := make([]workRequestJSON, 0, len(list))
	for _, wr := range list {
		items = append(items, toWorkRequestJSON(wr))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h workRequestHandlers) create(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	var body createWorkRequestBody
	if !decodeBody(w, r, &body) {
		return
	}
	errs := organization.FieldErrors{}
	var in workrequests.CreateInput
	if body.AssetID == nil || strings.TrimSpace(*body.AssetID) == "" {
		errs["asset_id"] = "required"
	} else if parsed, err := uuid.Parse(strings.TrimSpace(*body.AssetID)); err != nil || parsed == uuid.Nil {
		errs["asset_id"] = "invalid_id"
	} else {
		in.AssetID = parsed
	}
	in.Title = deref(body.Title)
	in.Description = deref(body.Description)
	if body.Urgency != nil && *body.Urgency != "" {
		in.Urgency = workrequests.Urgency(*body.Urgency)
	}
	if err := in.Validate(); err != nil {
		var valErr *workrequests.ValidationError
		if errors.As(err, &valErr) {
			errs = merge(errs, organization.FieldErrors(valErr.Fields))
		}
	}
	if !validOrReport(w, errs) {
		return
	}

	ctx := r.Context()
	wr, err := h.store.Create(ctx, actor, workRequestCreateScope(ctx), in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toWorkRequestJSON(wr))
}

func (h workRequestHandlers) get(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	scope, includeOwn := workRequestReadScope(ctx)
	wr, err := h.store.Get(ctx, actor, scope, includeOwn, id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toWorkRequestJSON(wr))
}

func (h workRequestHandlers) verify(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body verifyWorkRequestBody
	if !decodeBody(w, r, &body) {
		return
	}
	errs := organization.FieldErrors{}
	requireVersion(errs, body.Version)
	if !validOrReport(w, errs) {
		return
	}

	ctx := r.Context()
	wr, err := h.store.Verify(ctx, actor, workRequestVerifyScope(ctx), id, *body.Version, deref(body.Note))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toWorkRequestJSON(wr))
}

func (h workRequestHandlers) reject(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body rejectWorkRequestBody
	if !decodeBody(w, r, &body) {
		return
	}
	errs := organization.FieldErrors{}
	requireVersion(errs, body.Version)
	if strings.TrimSpace(deref(body.Reason)) == "" {
		errs["reason"] = "required"
	}
	if !validOrReport(w, errs) {
		return
	}

	ctx := r.Context()
	wr, err := h.store.Reject(ctx, actor, workRequestVerifyScope(ctx), id, *body.Version, deref(body.Reason))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toWorkRequestJSON(wr))
}

// ------------------------------------------------------------------ photos

func photoID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("photoId"))
	if err != nil || id == uuid.Nil {
		writeErr(w, http.StatusNotFound, "not_found")
		return uuid.Nil, false
	}
	return id, true
}

func workRequestPhotoKey(ctx context.Context, requestID, pid uuid.UUID) (string, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return "", err
	}
	tenantID, err := uuid.Parse(tid.String())
	if err != nil {
		return "", err
	}
	key := storage.WorkRequestPhotoKey(tenantID, requestID, pid)
	if err := storage.CheckKey(tenantID, key); err != nil {
		return "", err
	}
	return key, nil
}

func workRequestPhotoStagingKey(ctx context.Context, requestID, pid uuid.UUID) (string, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return "", err
	}
	tenantID, err := uuid.Parse(tid.String())
	if err != nil {
		return "", err
	}
	key := storage.WorkRequestPhotoStagingKey(tenantID, requestID, pid)
	if err := storage.CheckKey(tenantID, key); err != nil {
		return "", err
	}
	return key, nil
}

func (h workRequestHandlers) createPhoto(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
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
	if up.Kind != attachments.KindPhoto {
		writeJSON(w, http.StatusUnprocessableEntity, errorResponse{Error: "validation_failed", Fields: map[string]string{"content_type": "not_allowed"}})
		return
	}

	ctx := r.Context()
	scope := workRequestVerifyScope(ctx)
	includeOwn := authz.GrantsFrom(ctx).Has(authz.DamageReportCreate)
	photo, err := h.store.CreatePhoto(ctx, actor, scope, includeOwn, id, up.FileName, up.ContentType, up.Size)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	stagingKey, err := workRequestPhotoStagingKey(ctx, id, photo.ID)
	if err == nil {
		var p storage.Presigned
		p, err = h.files.PresignUpload(ctx, stagingKey, storage.UploadOptions{ContentType: photo.ContentType, Size: photo.SizeBytes})
		if err == nil {
			writeJSON(w, http.StatusCreated, map[string]any{
				"photo":  toPhotoJSON(photo),
				"upload": uploadJSON{URL: p.URL, Method: p.Method, Headers: p.Headers, ExpiresAt: p.ExpiresAt},
			})
			return
		}
	}
	// No URL to give: do not leave a pending record behind.
	_, _ = h.store.DeletePendingPhoto(context.WithoutCancel(ctx), actor, scope, includeOwn, id, photo.ID)
	h.fail(w, r, err)
}

func (h workRequestHandlers) completePhoto(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	pid, ok := photoID(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	scope := workRequestVerifyScope(ctx)
	includeOwn := authz.GrantsFrom(ctx).Has(authz.DamageReportCreate)

	photo, err := h.store.GetPhoto(ctx, actor, scope, includeOwn, id, pid)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if photo.Status == workrequests.PhotoStatusReady {
		writeJSON(w, http.StatusOK, toPhotoJSON(photo))
		return
	}

	finalKey, err := workRequestPhotoKey(ctx, id, pid)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	stagingKey, err := workRequestPhotoStagingKey(ctx, id, pid)
	if err != nil {
		h.fail(w, r, err)
		return
	}

	reject := func(field, code string) {
		_ = h.files.Delete(context.WithoutCancel(ctx), stagingKey)
		_, _ = h.store.DeletePendingPhoto(context.WithoutCancel(ctx), actor, scope, includeOwn, id, pid)
		writeJSON(w, http.StatusUnprocessableEntity, errorResponse{Error: "validation_failed", Fields: map[string]string{field: code}})
	}
	handleMissingStaging := func() {
		cur, gerr := h.store.GetPhoto(ctx, actor, scope, includeOwn, id, pid)
		switch {
		case gerr == nil && cur.Status == workrequests.PhotoStatusReady:
			writeJSON(w, http.StatusOK, toPhotoJSON(cur))
		case errors.Is(gerr, workrequests.ErrNotFound):
			writeErr(w, http.StatusNotFound, "not_found")
		case gerr != nil:
			h.fail(w, r, gerr)
		default:
			writeJSON(w, http.StatusUnprocessableEntity, errorResponse{Error: "validation_failed", Fields: map[string]string{"file": "not_uploaded"}})
		}
	}
	handlePreconditionFailed := func() {
		cur, gerr := h.store.GetPhoto(ctx, actor, scope, includeOwn, id, pid)
		switch {
		case gerr == nil && cur.Status == workrequests.PhotoStatusReady:
			writeJSON(w, http.StatusOK, toPhotoJSON(cur))
		case errors.Is(gerr, workrequests.ErrNotFound):
			writeErr(w, http.StatusNotFound, "not_found")
		case gerr != nil:
			h.fail(w, r, gerr)
		default:
			writeErr(w, http.StatusConflict, "file_changed")
		}
	}

	info, err := h.files.Stat(ctx, stagingKey)
	switch {
	case errors.Is(err, storage.ErrNotFound):
		handleMissingStaging()
		return
	case err != nil:
		h.fail(w, r, err)
		return
	case info.Size != photo.SizeBytes:
		reject("size", "mismatch")
		return
	case info.ContentType != photo.ContentType:
		reject("content_type", "mismatch")
		return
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
	if !attachments.SniffOK(photo.ContentType, head) {
		reject("content_type", "content_mismatch")
		return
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

	photo, err = h.store.MarkPhotoReady(ctx, actor, scope, includeOwn, id, pid)
	if err != nil {
		if errors.Is(err, workrequests.ErrAlreadyDecided) {
			_ = h.files.Delete(context.WithoutCancel(ctx), finalKey)
			_ = h.files.Delete(context.WithoutCancel(ctx), stagingKey)
			_, _ = h.store.DeletePendingPhoto(context.WithoutCancel(ctx), actor, scope, includeOwn, id, pid)
			h.fail(w, r, err)
			return
		}
		cur, gerr := h.store.GetPhoto(context.WithoutCancel(ctx), actor, scope, includeOwn, id, pid)
		if errors.Is(gerr, workrequests.ErrNotFound) || (gerr == nil && cur.Status == workrequests.PhotoStatusPending) {
			_ = h.files.Delete(context.WithoutCancel(ctx), finalKey)
		}
		h.fail(w, r, err)
		return
	}
	_ = h.files.Delete(context.WithoutCancel(ctx), stagingKey)
	writeJSON(w, http.StatusOK, toPhotoJSON(photo))
}

func (h workRequestHandlers) downloadPhoto(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	pid, ok := photoID(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	scope, includeOwn := workRequestReadScope(ctx)
	photo, err := h.store.GetPhoto(ctx, actor, scope, includeOwn, id, pid)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if photo.Status != workrequests.PhotoStatusReady {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	key, err := workRequestPhotoKey(ctx, id, pid)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	p, err := h.files.PresignDownload(ctx, key, storage.DownloadOptions{
		ContentType: photo.ContentType,
		Disposition: "inline",
		FileName:    photo.FileName,
	})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"url":        p.URL,
		"method":     p.Method,
		"expires_at": p.ExpiresAt,
	})
}

func (h workRequestHandlers) fail(w http.ResponseWriter, r *http.Request, err error) {
	var valErr *workrequests.ValidationError
	switch {
	case errors.Is(err, workrequests.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not_found")
	case errors.As(err, &valErr):
		writeJSON(w, http.StatusUnprocessableEntity, errorResponse{Error: "validation_failed", Fields: valErr.Fields})
	case errors.Is(err, workrequests.ErrReasonRequired):
		writeJSON(w, http.StatusUnprocessableEntity, errorResponse{Error: "validation_failed", Fields: map[string]string{"reason": "required"}})
	case errors.Is(err, workrequests.ErrValidation):
		writeErr(w, http.StatusUnprocessableEntity, "validation_failed")
	case errors.Is(err, workrequests.ErrVersionConflict):
		writeErr(w, http.StatusConflict, "version_conflict")
	case errors.Is(err, workrequests.ErrAlreadyDecided):
		writeErr(w, http.StatusConflict, "already_decided")
	case errors.Is(err, workrequests.ErrTooManyPhotos):
		writeErr(w, http.StatusConflict, "too_many_photos")
	case errors.Is(err, workrequests.ErrForbidden):
		writeErr(w, http.StatusForbidden, "forbidden")
	case errors.Is(err, workrequests.ErrBusy):
		w.Header().Set("Retry-After", "1")
		writeErr(w, http.StatusServiceUnavailable, "busy")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		writeErr(w, http.StatusServiceUnavailable, "unavailable")
	default:
		h.log.ErrorContext(r.Context(), "work request failed",
			slog.String("method", r.Method), slog.String("path", r.URL.Path), slog.Any("error", err))
		writeErr(w, http.StatusInternalServerError, "internal")
	}
}
