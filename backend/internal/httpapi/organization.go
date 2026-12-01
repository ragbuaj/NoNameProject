package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/db/organization"
)

// Organization is the organization store the handlers use
// (*organization.Store in production, a fake in unit tests).
type Organization interface {
	ListCompanies(ctx context.Context) ([]organization.Company, error)
	GetCompany(ctx context.Context, id uuid.UUID) (organization.Company, error)
	CreateCompany(ctx context.Context, in organization.CompanyInput) (organization.Company, error)
	UpdateCompany(ctx context.Context, id uuid.UUID, version int32, in organization.CompanyInput) (organization.Company, error)
	DeleteCompany(ctx context.Context, id uuid.UUID) error

	ListSites(ctx context.Context, companyID uuid.UUID) ([]organization.Site, error)
	GetSite(ctx context.Context, id uuid.UUID) (organization.Site, error)
	CreateSite(ctx context.Context, companyID uuid.UUID, in organization.SiteInput) (organization.Site, error)
	UpdateSite(ctx context.Context, id uuid.UUID, version int32, in organization.SiteInput) (organization.Site, error)
	DeleteSite(ctx context.Context, id uuid.UUID) error
	SiteSubtree(ctx context.Context, id uuid.UUID) ([]uuid.UUID, error)

	ListDepartments(ctx context.Context, companyID uuid.UUID) ([]organization.Department, error)
	GetDepartment(ctx context.Context, id uuid.UUID) (organization.Department, error)
	CreateDepartment(ctx context.Context, companyID uuid.UUID, in organization.DepartmentInput) (organization.Department, error)
	UpdateDepartment(ctx context.Context, id uuid.UUID, version int32, in organization.DepartmentInput) (organization.Department, error)
	DeleteDepartment(ctx context.Context, id uuid.UUID) error
}

// maxBodyBytes caps request bodies; organization records are tiny.
const maxBodyBytes = 16 << 10

// orgHandlers serves /api/v1/companies, /sites and /departments. Every route
// runs behind the auth middleware, so the caller is signed in and the
// tenant comes from the verified token; RLS keeps each query in that tenant.
//
// AUTHZ(#9/#10): there is no per-permission check yet. Each handler marks
// where it goes with an AUTHZ comment naming the permission; until then any
// signed-in user of the tenant can read and change organization data.
type orgHandlers struct {
	store Organization
	log   *slog.Logger
}

func (h orgHandlers) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/companies", h.listCompanies)
	mux.HandleFunc("POST /api/v1/companies", h.createCompany)
	mux.HandleFunc("GET /api/v1/companies/{id}", h.getCompany)
	mux.HandleFunc("PUT /api/v1/companies/{id}", h.updateCompany)
	mux.HandleFunc("DELETE /api/v1/companies/{id}", h.deleteCompany)

	mux.HandleFunc("GET /api/v1/sites", h.listSites)
	mux.HandleFunc("POST /api/v1/sites", h.createSite)
	mux.HandleFunc("GET /api/v1/sites/{id}", h.getSite)
	mux.HandleFunc("PUT /api/v1/sites/{id}", h.updateSite)
	mux.HandleFunc("DELETE /api/v1/sites/{id}", h.deleteSite)
	mux.HandleFunc("GET /api/v1/sites/{id}/subtree", h.siteSubtree)

	mux.HandleFunc("GET /api/v1/departments", h.listDepartments)
	mux.HandleFunc("POST /api/v1/departments", h.createDepartment)
	mux.HandleFunc("GET /api/v1/departments/{id}", h.getDepartment)
	mux.HandleFunc("PUT /api/v1/departments/{id}", h.updateDepartment)
	mux.HandleFunc("DELETE /api/v1/departments/{id}", h.deleteDepartment)
}

// ------------------------------------------------------------------ JSON

type companyJSON struct {
	ID        uuid.UUID `json:"id"`
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	IsActive  bool      `json:"is_active"`
	Version   int32     `json:"version"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func toCompanyJSON(c organization.Company) companyJSON {
	return companyJSON{c.ID, c.Code, c.Name, c.IsActive, c.Version, c.CreatedAt, c.UpdatedAt}
}

type siteJSON struct {
	ID           uuid.UUID  `json:"id"`
	CompanyID    uuid.UUID  `json:"company_id"`
	ParentSiteID *uuid.UUID `json:"parent_site_id"`
	Code         string     `json:"code"`
	Name         string     `json:"name"`
	IsActive     bool       `json:"is_active"`
	Version      int32      `json:"version"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

func toSiteJSON(x organization.Site) siteJSON {
	return siteJSON{x.ID, x.CompanyID, x.ParentSiteID, x.Code, x.Name, x.IsActive, x.Version, x.CreatedAt, x.UpdatedAt}
}

type departmentJSON struct {
	ID        uuid.UUID `json:"id"`
	CompanyID uuid.UUID `json:"company_id"`
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	IsActive  bool      `json:"is_active"`
	Version   int32     `json:"version"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func toDepartmentJSON(d organization.Department) departmentJSON {
	return departmentJSON{d.ID, d.CompanyID, d.Code, d.Name, d.IsActive, d.Version, d.CreatedAt, d.UpdatedAt}
}

func mapSlice[T, J any](in []T, f func(T) J) []J {
	out := make([]J, 0, len(in))
	for _, v := range in {
		out = append(out, f(v))
	}
	return out
}

// Request bodies. Pointers tell "missing" from a zero value, so required
// fields are reported instead of silently becoming "" or false.

type companyBody struct {
	Code     *string `json:"code"`
	Name     *string `json:"name"`
	IsActive *bool   `json:"is_active"`
	Version  *int32  `json:"version"`
}

type siteBody struct {
	CompanyID    *uuid.UUID   `json:"company_id"`
	ParentSiteID optionalUUID `json:"parent_site_id"`
	Code         *string      `json:"code"`
	Name         *string      `json:"name"`
	IsActive     *bool        `json:"is_active"`
	Version      *int32       `json:"version"`
}

type departmentBody struct {
	CompanyID *uuid.UUID `json:"company_id"`
	Code      *string    `json:"code"`
	Name      *string    `json:"name"`
	IsActive  *bool      `json:"is_active"`
	Version   *int32     `json:"version"`
}

// --------------------------------------------------------------- companies

func (h orgHandlers) listCompanies(w http.ResponseWriter, r *http.Request) {
	// AUTHZ(#9/#10): org.read
	list, err := h.store.ListCompanies(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": mapSlice(list, toCompanyJSON)})
}

func (h orgHandlers) getCompany(w http.ResponseWriter, r *http.Request) {
	// AUTHZ(#9/#10): org.read
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	c, err := h.store.GetCompany(r.Context(), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toCompanyJSON(c))
}

func (h orgHandlers) createCompany(w http.ResponseWriter, r *http.Request) {
	// AUTHZ(#9/#10): org.manage
	var b companyBody
	if !decodeBody(w, r, &b) {
		return
	}
	in, errs := companyInput(b)
	if b.Version != nil {
		errs["version"] = "not_allowed"
	}
	if !validOrReport(w, errs) {
		return
	}
	c, err := h.store.CreateCompany(r.Context(), in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toCompanyJSON(c))
}

func (h orgHandlers) updateCompany(w http.ResponseWriter, r *http.Request) {
	// AUTHZ(#9/#10): org.manage
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var b companyBody
	if !decodeBody(w, r, &b) {
		return
	}
	in, errs := companyInput(b)
	requireVersion(errs, b.Version)
	requireActive(errs, b.IsActive)
	if !validOrReport(w, errs) {
		return
	}
	c, err := h.store.UpdateCompany(r.Context(), id, *b.Version, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toCompanyJSON(c))
}

func (h orgHandlers) deleteCompany(w http.ResponseWriter, r *http.Request) {
	// AUTHZ(#9/#10): org.manage
	h.delete(w, r, h.store.DeleteCompany)
}

func companyInput(b companyBody) (organization.CompanyInput, organization.FieldErrors) {
	in := organization.CompanyInput{Code: deref(b.Code), Name: deref(b.Name), IsActive: b.IsActive == nil || *b.IsActive}
	return in, merge(requireText(b.Code, b.Name), in.Validate())
}

// -------------------------------------------------------------------- sites

func (h orgHandlers) listSites(w http.ResponseWriter, r *http.Request) {
	// AUTHZ(#9/#10): org.read. Once scopes exist, a user limited to some
	// sites still needs the whole tree for context; decide then whether to
	// return only allowed sites plus their ancestors.
	companyID, ok := queryCompanyID(w, r)
	if !ok {
		return
	}
	list, err := h.store.ListSites(r.Context(), companyID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": mapSlice(list, toSiteJSON)})
}

func (h orgHandlers) getSite(w http.ResponseWriter, r *http.Request) {
	// AUTHZ(#9/#10): org.read
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	x, err := h.store.GetSite(r.Context(), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toSiteJSON(x))
}

func (h orgHandlers) createSite(w http.ResponseWriter, r *http.Request) {
	// AUTHZ(#9/#10): org.manage
	var b siteBody
	if !decodeBody(w, r, &b) {
		return
	}
	in, errs := siteInput(b)
	if b.CompanyID == nil || *b.CompanyID == uuid.Nil {
		errs["company_id"] = "required"
	}
	if b.Version != nil {
		errs["version"] = "not_allowed"
	}
	if !validOrReport(w, errs) {
		return
	}
	x, err := h.store.CreateSite(r.Context(), *b.CompanyID, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toSiteJSON(x))
}

// updateSite replaces the editable fields. A different parent_site_id moves
// the site with its subtree; null makes it a root.
func (h orgHandlers) updateSite(w http.ResponseWriter, r *http.Request) {
	// AUTHZ(#9/#10): org.manage. A move changes who sees the subtree
	// (scope "with descendants"), so it may need its own permission.
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var b siteBody
	if !decodeBody(w, r, &b) {
		return
	}
	in, errs := siteInput(b)
	if b.CompanyID != nil {
		errs["company_id"] = "not_allowed"
	}
	requireVersion(errs, b.Version)
	requireActive(errs, b.IsActive)
	if !b.ParentSiteID.Set {
		errs["parent_site_id"] = "required"
	}
	if !validOrReport(w, errs) {
		return
	}
	x, err := h.store.UpdateSite(r.Context(), id, *b.Version, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toSiteJSON(x))
}

func (h orgHandlers) deleteSite(w http.ResponseWriter, r *http.Request) {
	// AUTHZ(#9/#10): org.manage
	h.delete(w, r, h.store.DeleteSite)
}

// siteSubtree lists the site and every site below it: the expansion that
// scope "with descendants" (#9, #10) uses.
func (h orgHandlers) siteSubtree(w http.ResponseWriter, r *http.Request) {
	// AUTHZ(#9/#10): org.read
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	ids, err := h.store.SiteSubtree(r.Context(), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"site_ids": ids})
}

func siteInput(b siteBody) (organization.SiteInput, organization.FieldErrors) {
	in := organization.SiteInput{
		ParentSiteID: b.ParentSiteID.Value,
		Code:         deref(b.Code),
		Name:         deref(b.Name),
		IsActive:     b.IsActive == nil || *b.IsActive,
	}
	return in, merge(requireText(b.Code, b.Name), in.Validate())
}

// -------------------------------------------------------------- departments

func (h orgHandlers) listDepartments(w http.ResponseWriter, r *http.Request) {
	// AUTHZ(#9/#10): org.read
	companyID, ok := queryCompanyID(w, r)
	if !ok {
		return
	}
	list, err := h.store.ListDepartments(r.Context(), companyID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": mapSlice(list, toDepartmentJSON)})
}

func (h orgHandlers) getDepartment(w http.ResponseWriter, r *http.Request) {
	// AUTHZ(#9/#10): org.read
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	d, err := h.store.GetDepartment(r.Context(), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toDepartmentJSON(d))
}

func (h orgHandlers) createDepartment(w http.ResponseWriter, r *http.Request) {
	// AUTHZ(#9/#10): org.manage
	var b departmentBody
	if !decodeBody(w, r, &b) {
		return
	}
	in, errs := departmentInput(b)
	if b.CompanyID == nil || *b.CompanyID == uuid.Nil {
		errs["company_id"] = "required"
	}
	if b.Version != nil {
		errs["version"] = "not_allowed"
	}
	if !validOrReport(w, errs) {
		return
	}
	d, err := h.store.CreateDepartment(r.Context(), *b.CompanyID, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toDepartmentJSON(d))
}

func (h orgHandlers) updateDepartment(w http.ResponseWriter, r *http.Request) {
	// AUTHZ(#9/#10): org.manage
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var b departmentBody
	if !decodeBody(w, r, &b) {
		return
	}
	in, errs := departmentInput(b)
	if b.CompanyID != nil {
		errs["company_id"] = "not_allowed"
	}
	requireVersion(errs, b.Version)
	requireActive(errs, b.IsActive)
	if !validOrReport(w, errs) {
		return
	}
	d, err := h.store.UpdateDepartment(r.Context(), id, *b.Version, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toDepartmentJSON(d))
}

func (h orgHandlers) deleteDepartment(w http.ResponseWriter, r *http.Request) {
	// AUTHZ(#9/#10): org.manage
	h.delete(w, r, h.store.DeleteDepartment)
}

func departmentInput(b departmentBody) (organization.DepartmentInput, organization.FieldErrors) {
	in := organization.DepartmentInput{Code: deref(b.Code), Name: deref(b.Name), IsActive: b.IsActive == nil || *b.IsActive}
	return in, merge(requireText(b.Code, b.Name), in.Validate())
}

// ------------------------------------------------------------------ helpers

func (h orgHandlers) delete(w http.ResponseWriter, r *http.Request, del func(context.Context, uuid.UUID) error) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := del(r.Context(), id); err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

// errorResponse is the one error shape of the API: a stable code for the
// client to branch on, plus per-field codes for validation errors.
type errorResponse struct {
	Error  string                   `json:"error"`
	Fields organization.FieldErrors `json:"fields,omitempty"`
}

func writeErr(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, errorResponse{Error: code})
}

// fail maps store errors to HTTP. Unknown errors are logged and answered
// with a bare 500, never with their text.
func (h orgHandlers) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, organization.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not_found")
	case errors.Is(err, organization.ErrCompanyNotFound):
		writeJSON(w, http.StatusUnprocessableEntity, errorResponse{Error: "validation_failed", Fields: organization.FieldErrors{"company_id": "not_found"}})
	case errors.Is(err, organization.ErrInvalidParent):
		writeJSON(w, http.StatusUnprocessableEntity, errorResponse{Error: "validation_failed", Fields: organization.FieldErrors{"parent_site_id": "not_found"}})
	case errors.Is(err, organization.ErrCycle):
		writeJSON(w, http.StatusUnprocessableEntity, errorResponse{Error: "validation_failed", Fields: organization.FieldErrors{"parent_site_id": "cycle"}})
	case errors.Is(err, organization.ErrCodeTaken):
		writeJSON(w, http.StatusConflict, errorResponse{Error: "code_taken", Fields: organization.FieldErrors{"code": "taken"}})
	case errors.Is(err, organization.ErrVersionConflict):
		writeErr(w, http.StatusConflict, "version_conflict")
	case errors.Is(err, organization.ErrInUse):
		writeErr(w, http.StatusConflict, "in_use")
	case errors.Is(err, organization.ErrBusy):
		w.Header().Set("Retry-After", "1")
		writeErr(w, http.StatusServiceUnavailable, "busy")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		// The client went away; nobody reads the answer.
		writeErr(w, http.StatusServiceUnavailable, "unavailable")
	default:
		h.log.ErrorContext(r.Context(), "organization request failed",
			slog.String("method", r.Method), slog.String("path", r.URL.Path), slog.Any("error", err))
		writeErr(w, http.StatusInternalServerError, "internal")
	}
}

func pathID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil || id == uuid.Nil {
		// An id that cannot exist is "not found", like any other unknown id.
		writeErr(w, http.StatusNotFound, "not_found")
		return uuid.Nil, false
	}
	return id, true
}

func queryCompanyID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	raw := r.URL.Query().Get("company_id")
	id, err := uuid.Parse(raw)
	if err != nil || id == uuid.Nil {
		code := "invalid"
		if raw == "" {
			code = "required"
		}
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid_request", Fields: organization.FieldErrors{"company_id": code}})
		return uuid.Nil, false
	}
	return id, true
}

// decodeBody reads one JSON object of at most maxBodyBytes, rejecting
// unknown fields and trailing data.
func decodeBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeErr(w, http.StatusRequestEntityTooLarge, "body_too_large")
			return false
		}
		writeErr(w, http.StatusBadRequest, "invalid_json")
		return false
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		writeErr(w, http.StatusBadRequest, "invalid_json")
		return false
	}
	return true
}

func validOrReport(w http.ResponseWriter, errs organization.FieldErrors) bool {
	if len(errs) == 0 {
		return true
	}
	writeJSON(w, http.StatusUnprocessableEntity, errorResponse{Error: "validation_failed", Fields: errs})
	return false
}

func requireText(code, name *string) organization.FieldErrors {
	errs := organization.FieldErrors{}
	if code == nil {
		errs["code"] = "required"
	}
	if name == nil {
		errs["name"] = "required"
	}
	return errs
}

// requireActive: PUT replaces the record, so a missing is_active must not
// quietly re-activate a disabled one.
func requireActive(errs organization.FieldErrors, v *bool) {
	if v == nil {
		errs["is_active"] = "required"
	}
}

// optionalUUID tells a JSON field that is absent (Set false) from one that
// is null (Set true, Value nil). For a site update, absent must not mean
// "move to the root".
type optionalUUID struct {
	Set   bool
	Value *uuid.UUID
}

func (o *optionalUUID) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		o.Value = nil
		return nil
	}
	var id uuid.UUID
	if err := json.Unmarshal(b, &id); err != nil {
		return err
	}
	o.Value = &id
	return nil
}

func requireVersion(errs organization.FieldErrors, v *int32) {
	switch {
	case v == nil:
		errs["version"] = "required"
	case *v < 1:
		errs["version"] = "invalid"
	}
}

// merge keeps the first problem reported for a field ("required" wins over
// "invalid_format" for a missing code).
func merge(first, second organization.FieldErrors) organization.FieldErrors {
	for k, v := range second {
		if _, ok := first[k]; !ok {
			first[k] = v
		}
	}
	return first
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
