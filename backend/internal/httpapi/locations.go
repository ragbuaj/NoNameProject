package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/locations"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/organization"
)

// Locations is the location store the handlers use (*locations.Store in
// production, a fake in unit tests).
type Locations interface {
	GetSite(ctx context.Context, scope authz.Scoped, id uuid.UUID) (locations.Site, error)
	ListLocations(ctx context.Context, scope authz.Scoped, siteID uuid.UUID) ([]locations.Location, error)
	GetLocation(ctx context.Context, scope authz.Scoped, id uuid.UUID) (locations.Location, error)
	CreateLocation(ctx context.Context, siteID uuid.UUID, in locations.Input) (locations.Location, error)
	UpdateLocation(ctx context.Context, id uuid.UUID, version int32, in locations.Input) (locations.Location, error)
	DeleteLocation(ctx context.Context, id uuid.UUID) error
}

// locationHandlers serves /api/v1/locations. A location is data of its site
// (spec 3.9): org.read or location.manage over that site reads it, only
// location.manage writes it. Outside that scope it is "not found".
type locationHandlers struct {
	store Locations
	log   *slog.Logger
}

func (h locationHandlers) register(rs *routes) {
	read := heldAny(authz.OrgRead, authz.LocationManage)
	manage := held(authz.LocationManage)

	rs.handle("GET /api/v1/locations", read, plain(h.list))
	rs.handle("POST /api/v1/locations", manage, plain(h.create))
	rs.handle("GET /api/v1/locations/{id}", read, plain(h.get))
	rs.handle("PUT /api/v1/locations/{id}", manage, plain(h.update))
	rs.handle("DELETE /api/v1/locations/{id}", manage, plain(h.delete))
}

// locationScope is what the caller may see of t: what they may read or manage.
func locationScope(r *http.Request, t authz.DataType) authz.Scoped {
	return authz.Filter(r.Context(), authz.OrgRead, t).Or(authz.Filter(r.Context(), authz.LocationManage, t))
}

// mayManageLocation reports whether the caller has location.manage over
// record, answering 403 when not.
func mayManageLocation(w http.ResponseWriter, r *http.Request, record authz.Record) bool {
	if authz.Can(r.Context(), authz.LocationManage, record) {
		return true
	}
	writeErr(w, http.StatusForbidden, "forbidden")
	return false
}

type locationJSON struct {
	ID               uuid.UUID  `json:"id"`
	SiteID           uuid.UUID  `json:"site_id"`
	ParentLocationID *uuid.UUID `json:"parent_location_id"`
	Type             string     `json:"type"`
	// WarehouseLocationID: the warehouse this location is or sits in; null
	// when it cannot hold stock.
	WarehouseLocationID *uuid.UUID `json:"warehouse_location_id"`
	Code                string     `json:"code"`
	Name                string     `json:"name"`
	IsActive            bool       `json:"is_active"`
	Version             int32      `json:"version"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

func toLocationJSON(l locations.Location) locationJSON {
	return locationJSON{l.ID, l.SiteID, l.ParentLocationID, l.Type, l.WarehouseID, l.Code, l.Name, l.IsActive, l.Version, l.CreatedAt, l.UpdatedAt}
}

type locationBody struct {
	SiteID           *uuid.UUID   `json:"site_id"`
	ParentLocationID optionalUUID `json:"parent_location_id"`
	Type             *string      `json:"type"`
	Code             *string      `json:"code"`
	Name             *string      `json:"name"`
	IsActive         *bool        `json:"is_active"`
	Version          *int32       `json:"version"`
}

func locationInput(b locationBody) (locations.Input, organization.FieldErrors) {
	in := locations.Input{
		ParentLocationID: b.ParentLocationID.Value,
		Type:             deref(b.Type),
		Code:             deref(b.Code),
		Name:             deref(b.Name),
		IsActive:         b.IsActive == nil || *b.IsActive,
	}
	required := requireText(b.Code, b.Name)
	if b.Type == nil {
		required["type"] = "required"
	}
	return in, merge(required, in.Validate())
}

// list returns the whole tree of one site, flat; the client builds it from
// parent_location_id.
func (h locationHandlers) list(w http.ResponseWriter, r *http.Request) {
	raw := r.URL.Query().Get("site_id")
	siteID, err := uuid.Parse(raw)
	if err != nil || siteID == uuid.Nil {
		code := "invalid"
		if raw == "" {
			code = "required"
		}
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid_request", Fields: organization.FieldErrors{"site_id": code}})
		return
	}
	if _, err := h.store.GetSite(r.Context(), locationScope(r, locations.SiteData), siteID); err != nil {
		h.fail(w, r, err)
		return
	}
	list, err := h.store.ListLocations(r.Context(), locationScope(r, locations.Data), siteID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": mapSlice(list, toLocationJSON)})
}

// visible is the location in the path, if the caller may see it; otherwise it
// has answered.
func (h locationHandlers) visible(w http.ResponseWriter, r *http.Request) (locations.Location, bool) {
	id, ok := pathID(w, r)
	if !ok {
		return locations.Location{}, false
	}
	l, err := h.store.GetLocation(r.Context(), locationScope(r, locations.Data), id)
	if err != nil {
		h.fail(w, r, err)
		return locations.Location{}, false
	}
	return l, true
}

func (h locationHandlers) get(w http.ResponseWriter, r *http.Request) {
	if l, ok := h.visible(w, r); ok {
		writeJSON(w, http.StatusOK, toLocationJSON(l))
	}
}

func (h locationHandlers) create(w http.ResponseWriter, r *http.Request) {
	var b locationBody
	if !decodeBody(w, r, &b) {
		return
	}
	in, errs := locationInput(b)
	if b.SiteID == nil || *b.SiteID == uuid.Nil {
		errs["site_id"] = "required"
	}
	if b.Version != nil {
		errs["version"] = "not_allowed"
	}
	if !validOrReport(w, errs) {
		return
	}
	site, err := h.store.GetSite(r.Context(), locationScope(r, locations.SiteData), *b.SiteID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if !mayManageLocation(w, r, site.Record()) {
		return
	}
	l, err := h.store.CreateLocation(r.Context(), site.ID, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toLocationJSON(l))
}

// update replaces the editable fields. A different parent_location_id moves
// the location with its subtree; null makes it a root. The site never
// changes, so the check on the current row covers the new values too.
func (h locationHandlers) update(w http.ResponseWriter, r *http.Request) {
	cur, ok := h.visible(w, r)
	if !ok || !mayManageLocation(w, r, cur.Record()) {
		return
	}
	var b locationBody
	if !decodeBody(w, r, &b) {
		return
	}
	in, errs := locationInput(b)
	if b.SiteID != nil {
		errs["site_id"] = "not_allowed"
	}
	requireVersion(errs, b.Version)
	requireActive(errs, b.IsActive)
	if !b.ParentLocationID.Set {
		errs["parent_location_id"] = "required"
	}
	if !validOrReport(w, errs) {
		return
	}
	l, err := h.store.UpdateLocation(r.Context(), cur.ID, *b.Version, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toLocationJSON(l))
}

func (h locationHandlers) delete(w http.ResponseWriter, r *http.Request) {
	cur, ok := h.visible(w, r)
	if !ok || !mayManageLocation(w, r, cur.Record()) {
		return
	}
	if err := h.store.DeleteLocation(r.Context(), cur.ID); err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

// fail maps store errors to HTTP, like orgHandlers.fail.
func (h locationHandlers) fail(w http.ResponseWriter, r *http.Request, err error) {
	field := func(name, code string) {
		writeJSON(w, http.StatusUnprocessableEntity, errorResponse{Error: "validation_failed", Fields: organization.FieldErrors{name: code}})
	}
	switch {
	case errors.Is(err, locations.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not_found")
	case errors.Is(err, locations.ErrSiteNotFound):
		field("site_id", "not_found")
	case errors.Is(err, locations.ErrInvalidParent):
		field("parent_location_id", "not_found")
	case errors.Is(err, locations.ErrCycle):
		field("parent_location_id", "cycle")
	case errors.Is(err, locations.ErrTooDeep):
		field("parent_location_id", "too_deep")
	case errors.Is(err, locations.ErrCodeTaken):
		writeJSON(w, http.StatusConflict, errorResponse{Error: "code_taken", Fields: organization.FieldErrors{"code": "taken"}})
	case errors.Is(err, locations.ErrVersionConflict):
		writeErr(w, http.StatusConflict, "version_conflict")
	case errors.Is(err, locations.ErrInUse):
		writeErr(w, http.StatusConflict, "in_use")
	case errors.Is(err, locations.ErrBusy):
		w.Header().Set("Retry-After", "1")
		writeErr(w, http.StatusServiceUnavailable, "busy")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		writeErr(w, http.StatusServiceUnavailable, "unavailable")
	default:
		h.log.ErrorContext(r.Context(), "location request failed",
			slog.String("method", r.Method), slog.String("path", r.URL.Path), slog.Any("error", err))
		writeErr(w, http.StatusInternalServerError, "internal")
	}
}
