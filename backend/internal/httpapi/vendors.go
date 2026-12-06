package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/organization"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/vendors"
)

// Vendors is the vendor store the handlers use (*vendors.Store in
// production, a fake in unit tests).
type Vendors interface {
	ListVendors(ctx context.Context, f vendors.Filter) (vendors.Page, error)
	GetVendor(ctx context.Context, id uuid.UUID) (vendors.Vendor, error)
	CreateVendor(ctx context.Context, in vendors.Input) (vendors.Vendor, error)
	UpdateVendor(ctx context.Context, id uuid.UUID, version int32, in vendors.Input) (vendors.Vendor, error)
	DeleteVendor(ctx context.Context, id uuid.UUID) error
}

// vendorDetailPermissions are the jobs that deal with a vendor, and so see
// its contact and tax id. Everyone else who may read vendors (viewers,
// technicians looking at an asset) gets names and roles only: contact
// details are personal data.
var vendorDetailPermissions = []authz.Permission{
	authz.MasterdataManage, authz.AssetManage, authz.StockMove, authz.WOCreate,
}

// vendorHandlers serves /api/v1/vendors. Vendors are tenant-level data
// (spec 3.9); changing them needs masterdata.manage tenant-wide.
type vendorHandlers struct {
	store Vendors
	log   *slog.Logger
}

func (h vendorHandlers) register(rs *routes) {
	read := heldAny(authz.AssetRead, append([]authz.Permission{authz.WORead}, vendorDetailPermissions...)...)
	manage := tenantWide(authz.MasterdataManage)

	rs.handle("GET /api/v1/vendors", read, plain(h.list))
	rs.handle("POST /api/v1/vendors", manage, plain(h.create))
	rs.handle("GET /api/v1/vendors/{id}", read, plain(h.get))
	rs.handle("PUT /api/v1/vendors/{id}", manage, plain(h.update))
	rs.handle("DELETE /api/v1/vendors/{id}", manage, plain(h.delete))
}

// vendorJSON leaves tax_id and contact out entirely (not empty) for callers
// who may not see them, so a client cannot mistake "hidden" for "none".
type vendorJSON struct {
	ID        uuid.UUID          `json:"id"`
	Name      string             `json:"name"`
	Roles     []vendors.Role     `json:"roles"`
	TaxID     *string            `json:"tax_id,omitempty"`
	Contact   *vendorContactJSON `json:"contact,omitempty"`
	IsActive  bool               `json:"is_active"`
	Version   int32              `json:"version"`
	CreatedAt time.Time          `json:"created_at"`
	UpdatedAt time.Time          `json:"updated_at"`
}

type vendorContactJSON struct {
	Name  string `json:"name"`
	Phone string `json:"phone"`
	Email string `json:"email"`
}

// vendorView renders vendors for the caller in ctx.
func vendorView(ctx context.Context) func(vendors.Vendor) vendorJSON {
	details := slices.ContainsFunc(vendorDetailPermissions, authz.GrantsFrom(ctx).Has)
	return func(v vendors.Vendor) vendorJSON {
		out := vendorJSON{
			ID: v.ID, Name: v.Name, Roles: v.Roles, IsActive: v.IsActive,
			Version: v.Version, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
		}
		if out.Roles == nil {
			out.Roles = []vendors.Role{}
		}
		if details {
			out.TaxID = &v.TaxID
			out.Contact = &vendorContactJSON{v.ContactName, v.ContactPhone, v.ContactEmail}
		}
		return out
	}
}

// vendorBody: pointers so that a PUT leaving a field out cannot wipe it.
type vendorBody struct {
	Name     *string            `json:"name"`
	Roles    *[]vendors.Role    `json:"roles"`
	TaxID    *string            `json:"tax_id"`
	Contact  *vendorContactBody `json:"contact"`
	IsActive *bool              `json:"is_active"`
	Version  *int32             `json:"version"`
}

type vendorContactBody struct {
	Name  *string `json:"name"`
	Phone *string `json:"phone"`
	Email *string `json:"email"`
}

func vendorInput(b vendorBody) (vendors.Input, organization.FieldErrors) {
	in := vendors.Input{Name: deref(b.Name), TaxID: deref(b.TaxID), IsActive: b.IsActive == nil || *b.IsActive}
	if b.Roles != nil {
		in.Roles = *b.Roles
	}
	if c := b.Contact; c != nil {
		in.ContactName, in.ContactPhone, in.ContactEmail = deref(c.Name), deref(c.Phone), deref(c.Email)
	}
	return in, organization.FieldErrors(in.Validate())
}

// requireDetails: PUT replaces the record, so a field left out must not
// quietly erase what is stored.
func requireDetails(errs organization.FieldErrors, b vendorBody) {
	if b.TaxID == nil {
		errs["tax_id"] = "required"
	}
	c := b.Contact
	if c == nil {
		c = &vendorContactBody{}
	}
	for field, v := range map[string]*string{"contact_name": c.Name, "contact_phone": c.Phone, "contact_email": c.Email} {
		if v == nil {
			errs[field] = "required"
		}
	}
}

func vendorFilter(r *http.Request) (vendors.Filter, organization.FieldErrors) {
	q := r.URL.Query()
	var f vendors.Filter
	errs := organization.FieldErrors{}
	if raw := q.Get("cursor"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil || id == uuid.Nil {
			errs["cursor"] = "invalid"
		}
		f.After = id
	}
	switch raw := q.Get("active"); raw {
	case "":
	case "true", "false":
		active := raw == "true"
		f.Active = &active
	default:
		errs["active"] = "invalid"
	}
	switch role := vendors.Role(q.Get("role")); role {
	case "", vendors.RoleSupplier, vendors.RoleService:
		f.Role = role
	default:
		errs["role"] = "invalid"
	}
	f.Query = q.Get("q")
	// A NUL byte or broken UTF-8 would be refused by the database as a 500.
	if !utf8.ValidString(f.Query) || strings.ContainsRune(f.Query, 0) || utf8.RuneCountInString(f.Query) > maxQueryLen {
		errs["q"] = "invalid"
	}
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > vendors.MaxLimit {
			errs["limit"] = "invalid"
		}
		f.Limit = n
	}
	return f, errs
}

func (h vendorHandlers) list(w http.ResponseWriter, r *http.Request) {
	f, errs := vendorFilter(r)
	if len(errs) > 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid_request", Fields: errs})
		return
	}
	page, err := h.store.ListVendors(r.Context(), f)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": mapSlice(page.Items, vendorView(r.Context())), "next_cursor": page.Next})
}

func (h vendorHandlers) get(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	v, err := h.store.GetVendor(r.Context(), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, vendorView(r.Context())(v))
}

func (h vendorHandlers) create(w http.ResponseWriter, r *http.Request) {
	var b vendorBody
	if !decodeBody(w, r, &b) {
		return
	}
	in, errs := vendorInput(b)
	if b.Version != nil {
		errs["version"] = "not_allowed"
	}
	if !validOrReport(w, errs) {
		return
	}
	v, err := h.store.CreateVendor(r.Context(), in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, vendorView(r.Context())(v))
}

func (h vendorHandlers) update(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var b vendorBody
	if !decodeBody(w, r, &b) {
		return
	}
	in, errs := vendorInput(b)
	requireVersion(errs, b.Version)
	requireActive(errs, b.IsActive)
	requireDetails(errs, b)
	if !validOrReport(w, errs) {
		return
	}
	v, err := h.store.UpdateVendor(r.Context(), id, *b.Version, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, vendorView(r.Context())(v))
}

func (h vendorHandlers) delete(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := h.store.DeleteVendor(r.Context(), id); err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func (h vendorHandlers) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, vendors.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not_found")
	case errors.Is(err, vendors.ErrNameTaken):
		writeJSON(w, http.StatusConflict, errorResponse{Error: "name_taken", Fields: organization.FieldErrors{"name": "taken"}})
	case errors.Is(err, vendors.ErrVersionConflict):
		writeErr(w, http.StatusConflict, "version_conflict")
	case errors.Is(err, vendors.ErrInUse):
		writeErr(w, http.StatusConflict, "in_use")
	case errors.Is(err, vendors.ErrBusy):
		w.Header().Set("Retry-After", "1")
		writeErr(w, http.StatusServiceUnavailable, "busy")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		writeErr(w, http.StatusServiceUnavailable, "unavailable")
	default:
		h.log.ErrorContext(r.Context(), "vendor request failed",
			slog.String("method", r.Method), slog.String("path", r.URL.Path), slog.Any("error", err))
		writeErr(w, http.StatusInternalServerError, "internal")
	}
}
