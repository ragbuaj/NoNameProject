package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/customfields"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/categories"
)

// Categories is the asset category store the handlers use
// (*categories.Store in production, a fake in unit tests).
type Categories interface {
	ListCategories(ctx context.Context) ([]categories.Category, error)
	GetCategory(ctx context.Context, id uuid.UUID) (categories.Category, error)
	CreateCategory(ctx context.Context, in categories.Input) (categories.Category, error)
	UpdateCategory(ctx context.Context, id uuid.UUID, version int32, in categories.Input) (categories.Category, error)
	DeleteCategory(ctx context.Context, id uuid.UUID) error
}

// maxCategoryBodyBytes: a category carries up to 50 definitions with their
// options, far more than other master data.
const maxCategoryBodyBytes = 256 << 10

// categoryHandlers serves /api/v1/asset-categories. Categories are
// tenant-level data (spec 3.9): whoever works with assets or master data
// reads all of them; changing them needs masterdata.manage tenant-wide.
type categoryHandlers struct {
	store Categories
	log   *slog.Logger
}

func (h categoryHandlers) register(rs *routes) {
	read := heldAny(authz.AssetRead, authz.AssetManage, authz.MasterdataManage)
	manage := tenantWide(authz.MasterdataManage)

	rs.handle("GET /api/v1/asset-categories", read, plain(h.list))
	rs.handle("POST /api/v1/asset-categories", manage, plain(h.create))
	rs.handle("GET /api/v1/asset-categories/{id}", read, plain(h.get))
	rs.handle("PUT /api/v1/asset-categories/{id}", manage, plain(h.update))
	rs.handle("DELETE /api/v1/asset-categories/{id}", manage, plain(h.delete))
}

type categoryJSON struct {
	ID        uuid.UUID          `json:"id"`
	Code      string             `json:"code"`
	Name      string             `json:"name"`
	Fields    []customfields.Def `json:"fields"`
	IsActive  bool               `json:"is_active"`
	Version   int32              `json:"version"`
	CreatedAt time.Time          `json:"created_at"`
	UpdatedAt time.Time          `json:"updated_at"`
}

func toCategoryJSON(c categories.Category) categoryJSON {
	if c.Fields == nil {
		c.Fields = []customfields.Def{}
	}
	return categoryJSON{c.ID, c.Code, c.Name, c.Fields, c.IsActive, c.Version, c.CreatedAt, c.UpdatedAt}
}

// categoryBody: fields is a pointer so that leaving it out of a PUT cannot
// read as "no fields".
type categoryBody struct {
	Code     *string             `json:"code"`
	Name     *string             `json:"name"`
	Fields   *[]customfields.Def `json:"fields"`
	IsActive *bool               `json:"is_active"`
	Version  *int32              `json:"version"`
}

func categoryInput(b categoryBody) (categories.Input, map[string]string) {
	in := categories.Input{Code: deref(b.Code), Name: deref(b.Name), IsActive: b.IsActive == nil || *b.IsActive}
	if b.Fields != nil {
		in.Fields = *b.Fields
	}
	return in, merge(requireText(b.Code, b.Name), in.Validate())
}

func (h categoryHandlers) list(w http.ResponseWriter, r *http.Request) {
	list, err := h.store.ListCategories(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": mapSlice(list, toCategoryJSON)})
}

func (h categoryHandlers) get(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	c, err := h.store.GetCategory(r.Context(), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toCategoryJSON(c))
}

func (h categoryHandlers) create(w http.ResponseWriter, r *http.Request) {
	var b categoryBody
	if !decodeBodyUpTo(w, r, &b, maxCategoryBodyBytes) {
		return
	}
	in, errs := categoryInput(b)
	if b.Version != nil {
		errs["version"] = "not_allowed"
	}
	if !validOrReport(w, errs) {
		return
	}
	c, err := h.store.CreateCategory(r.Context(), in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toCategoryJSON(c))
}

func (h categoryHandlers) update(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var b categoryBody
	if !decodeBodyUpTo(w, r, &b, maxCategoryBodyBytes) {
		return
	}
	in, errs := categoryInput(b)
	requireVersion(errs, b.Version)
	requireActive(errs, b.IsActive)
	if b.Fields == nil {
		errs["fields"] = "required"
	}
	if !validOrReport(w, errs) {
		return
	}
	c, err := h.store.UpdateCategory(r.Context(), id, *b.Version, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toCategoryJSON(c))
}

func (h categoryHandlers) delete(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := h.store.DeleteCategory(r.Context(), id); err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func (h categoryHandlers) fail(w http.ResponseWriter, r *http.Request, err error) {
	var fields *categories.FieldsError
	switch {
	case errors.As(err, &fields):
		validOrReport(w, fields.Fields)
	case errors.Is(err, categories.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not_found")
	case errors.Is(err, categories.ErrCodeTaken):
		writeJSON(w, http.StatusConflict, errorResponse{Error: "code_taken", Fields: map[string]string{"code": "taken"}})
	case errors.Is(err, categories.ErrLimit):
		writeErr(w, http.StatusConflict, "limit_reached")
	case errors.Is(err, categories.ErrVersionConflict):
		writeErr(w, http.StatusConflict, "version_conflict")
	case errors.Is(err, categories.ErrInUse):
		writeErr(w, http.StatusConflict, "in_use")
	case errors.Is(err, categories.ErrBusy):
		w.Header().Set("Retry-After", "1")
		writeErr(w, http.StatusServiceUnavailable, "busy")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		writeErr(w, http.StatusServiceUnavailable, "unavailable")
	default:
		h.log.ErrorContext(r.Context(), "category request failed",
			slog.String("method", r.Method), slog.String("path", r.URL.Path), slog.Any("error", err))
		writeErr(w, http.StatusInternalServerError, "internal")
	}
}
