package httpapi

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/imports"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/organization"
	"github.com/ragbuaj/NoNameProject/backend/internal/importfile"
)

// Imports is the import service the handlers use (*imports.Service in
// production, a fake in unit tests).
type Imports interface {
	Begin(ctx context.Context, g authz.Grants, actor uuid.UUID, kind imports.Kind, fileName, contentType string, size int64) (imports.Upload, error)
	StartValidation(ctx context.Context, g authz.Grants, actor, id uuid.UUID) (imports.Job, error)
	StartApply(ctx context.Context, g authz.Grants, actor, id uuid.UUID, skipErrors bool) (imports.Job, error)
	ImportOf(ctx context.Context, actor, id uuid.UUID) (imports.Job, error)
	RecentOf(ctx context.Context, actor uuid.UUID) ([]imports.Job, error)
	ResultRowsOf(ctx context.Context, actor, id uuid.UUID, f imports.RowFilter) (imports.RowPage, error)
	WriteResult(ctx context.Context, actor, id uuid.UUID, w io.Writer) error
}

// importHandlers serves /api/v1/imports (issue #16, docs/import.md). An
// import is the upload of one user: only that user sees it. Which kinds a
// user may import follows what they may do one record at a time: assets
// need asset.manage, locations location.manage, employees masterdata.manage,
// vendors masterdata.manage over the whole tenant. The route lets in anyone
// who has one of those; the service checks the kind.
type importHandlers struct {
	svc Imports
	log *slog.Logger
}

func (h importHandlers) register(rs *routes) {
	any := heldAny(authz.AssetManage, authz.LocationManage, authz.MasterdataManage)

	rs.handle("GET /api/v1/import-templates/{kind}", any, h.template)
	rs.handle("GET /api/v1/imports", any, h.recent)
	rs.handle("POST /api/v1/imports", any, h.create)
	rs.handle("GET /api/v1/imports/{id}", any, h.get)
	rs.handle("POST /api/v1/imports/{id}/validate", any, h.validate)
	rs.handle("GET /api/v1/imports/{id}/rows", any, h.rows)
	rs.handle("POST /api/v1/imports/{id}/apply", any, h.apply)
	rs.handle("GET /api/v1/imports/{id}/result", any, h.result)
}

type importJSON struct {
	ID             uuid.UUID  `json:"id"`
	Kind           string     `json:"kind"`
	Status         string     `json:"status"`
	FileName       string     `json:"file_name"`
	Format         string     `json:"format"`
	SizeBytes      int64      `json:"size_bytes"`
	TotalRows      int        `json:"total_rows"`
	ValidRows      int        `json:"valid_rows"`
	ErrorRows      int        `json:"error_rows"`
	AppliedRows    int        `json:"applied_rows"`
	SkipErrorRows  bool       `json:"skip_error_rows"`
	FailureCode    string     `json:"failure_code,omitempty"`
	FailureMessage string     `json:"failure_message,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	ValidatedAt    *time.Time `json:"validated_at"`
	AppliedAt      *time.Time `json:"applied_at"`
}

func importView(j imports.Job) importJSON {
	out := importJSON{
		ID: j.ID, Kind: string(j.Kind), Status: string(j.Status), FileName: j.FileName, Format: string(j.Format),
		SizeBytes: j.SizeBytes, TotalRows: j.TotalRows, ValidRows: j.ValidRows, ErrorRows: j.ErrorRows,
		AppliedRows: j.AppliedRows, SkipErrorRows: j.SkipErrors, FailureCode: j.FailureCode,
		CreatedAt: j.CreatedAt, ValidatedAt: j.ValidatedAt, AppliedAt: j.AppliedAt,
	}
	if j.FailureCode != "" {
		out.FailureMessage = imports.FailureMessage(j.FailureCode)
	}
	return out
}

// kindField reads the kind named by the request. Stock is a known kind that
// cannot be imported yet, and says so.
func kindField(raw string) (imports.Kind, organization.FieldErrors) {
	if k, ok := imports.ParseKind(raw); ok {
		return k, nil
	}
	if raw == "STOCK" || raw == "stock" {
		return "", organization.FieldErrors{"kind": "not_available_yet"}
	}
	return "", organization.FieldErrors{"kind": "invalid"}
}

// template: the header of the file for a kind, as a CSV that Excel opens.
func (h importHandlers) template(w http.ResponseWriter, r *http.Request, _ uuid.UUID) {
	kind, errs := kindField(r.PathValue("kind"))
	if !validOrReport400(w, errs) {
		return
	}
	if !imports.Allowed(kind, authz.GrantsFrom(r.Context())) {
		writeErr(w, http.StatusForbidden, "forbidden")
		return
	}
	setDownloadHeaders(w, "template-"+string(kind)+".csv")
	if err := importfile.WriteCSV(w, imports.Template(kind)); err != nil {
		h.log.WarnContext(r.Context(), "write import template failed", slog.Any("error", err))
	}
}

func setDownloadHeaders(w http.ResponseWriter, name string) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
}

func (h importHandlers) recent(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	jobs, err := h.svc.RecentOf(r.Context(), actor)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": mapSlice(jobs, importView)})
}

type importBody struct {
	Kind        *string `json:"kind"`
	FileName    *string `json:"file_name"`
	ContentType *string `json:"content_type"`
	Size        *int64  `json:"size"`
}

type importUploadJSON struct {
	URL       string            `json:"url"`
	Method    string            `json:"method"`
	Headers   map[string]string `json:"headers"`
	ExpiresAt time.Time         `json:"expires_at"`
}

func (h importHandlers) create(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	var b importBody
	if !decodeBody(w, r, &b) {
		return
	}
	errs := organization.FieldErrors{}
	var kind imports.Kind
	if b.Kind == nil {
		errs["kind"] = "required"
	} else {
		kind, errs = kindField(*b.Kind)
		if errs == nil {
			errs = organization.FieldErrors{}
		}
	}
	for field, missing := range map[string]bool{
		"file_name": b.FileName == nil, "content_type": b.ContentType == nil, "size": b.Size == nil,
	} {
		if missing {
			errs[field] = "required"
		}
	}
	if !validOrReport(w, errs) {
		return
	}
	up, err := h.svc.Begin(r.Context(), authz.GrantsFrom(r.Context()), actor, kind, *b.FileName, *b.ContentType, *b.Size)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"import": importView(up.Job),
		"upload": importUploadJSON{URL: up.URL, Method: up.Method, Headers: up.Headers, ExpiresAt: up.ExpiresAt},
	})
}

func (h importHandlers) get(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	j, err := h.svc.ImportOf(r.Context(), actor, id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, importView(j))
}

func (h importHandlers) validate(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	j, err := h.svc.StartValidation(r.Context(), authz.GrantsFrom(r.Context()), actor, id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, importView(j))
}

type applyBody struct {
	SkipErrorRows *bool `json:"skip_error_rows"`
}

func (h importHandlers) apply(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var b applyBody
	if !decodeBody(w, r, &b) {
		return
	}
	j, err := h.svc.StartApply(r.Context(), authz.GrantsFrom(r.Context()), actor, id, b.SkipErrorRows != nil && *b.SkipErrorRows)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, importView(j))
}

type rowProblemJSON struct {
	Column  string `json:"column"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type importRowJSON struct {
	Row    int              `json:"row"`
	Status string           `json:"status"`
	Errors []rowProblemJSON `json:"errors"`
}

func (h importHandlers) rows(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	f := imports.RowFilter{}
	errs := organization.FieldErrors{}
	switch s := q.Get("status"); s {
	case "", imports.RowValid, imports.RowError, imports.RowApplied:
		f.Status = s
	default:
		errs["status"] = "invalid"
	}
	if c := q.Get("cursor"); c != "" {
		n, err := strconv.Atoi(c)
		if err != nil || n < 0 {
			errs["cursor"] = "invalid"
		}
		f.After = n
	}
	if l := q.Get("limit"); l != "" {
		n, err := strconv.Atoi(l)
		if err != nil || n < 1 || n > imports.MaxRowLimit {
			errs["limit"] = "invalid"
		}
		f.Limit = n
	}
	if !validOrReport400(w, errs) {
		return
	}
	page, err := h.svc.ResultRowsOf(r.Context(), actor, id, f)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": mapSlice(page.Items, func(row imports.Row) importRowJSON {
			return importRowJSON{Row: row.No, Status: row.Status, Errors: mapSlice(row.Errors, func(p imports.RowProblem) rowProblemJSON {
				return rowProblemJSON{Column: p.Column, Code: p.Code, Message: imports.Message(p.Code)}
			})}
		}),
		"next_cursor": page.Next,
	})
}

func (h importHandlers) result(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	j, err := h.svc.ImportOf(r.Context(), actor, id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	setDownloadHeaders(w, "hasil-impor-"+string(j.Kind)+".csv")
	if err := h.svc.WriteResult(r.Context(), actor, id, w); err != nil {
		// Headers are sent already; the client sees a cut file.
		h.log.WarnContext(r.Context(), "write import result failed", slog.Any("error", err))
	}
}

func (h importHandlers) fail(w http.ResponseWriter, r *http.Request, err error) {
	var fe *imports.FileError
	switch {
	case errors.Is(err, imports.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not_found")
	case errors.Is(err, imports.ErrForbidden):
		writeErr(w, http.StatusForbidden, "forbidden")
	case errors.Is(err, imports.ErrInvalid):
		writeErr(w, http.StatusBadRequest, "invalid_request")
	case errors.Is(err, imports.ErrWrongState):
		writeErr(w, http.StatusConflict, "wrong_state")
	case errors.Is(err, imports.ErrHasErrors):
		writeErr(w, http.StatusConflict, "has_errors")
	case errors.Is(err, imports.ErrNothingToApply):
		writeErr(w, http.StatusConflict, "nothing_to_apply")
	case errors.As(err, &fe):
		writeJSON(w, http.StatusUnprocessableEntity, errorResponse{Error: "file_invalid", Fields: organization.FieldErrors{"file": fe.Code}})
	case errors.Is(err, imports.ErrBusy):
		w.Header().Set("Retry-After", "1")
		writeErr(w, http.StatusServiceUnavailable, "busy")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		writeErr(w, http.StatusServiceUnavailable, "unavailable")
	default:
		h.log.ErrorContext(r.Context(), "import request failed",
			slog.String("method", r.Method), slog.String("path", r.URL.Path), slog.Any("error", err))
		writeErr(w, http.StatusInternalServerError, "internal")
	}
}
