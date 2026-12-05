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

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/organization"
)

// Organization is the organization store the handlers use
// (*organization.Store in production, a fake in unit tests).
type Organization interface {
	ListCompanies(ctx context.Context, scope authz.Scoped) ([]organization.Company, error)
	GetCompany(ctx context.Context, scope authz.Scoped, id uuid.UUID) (organization.Company, error)
	CreateCompany(ctx context.Context, in organization.CompanyInput) (organization.Company, error)
	UpdateCompany(ctx context.Context, id uuid.UUID, version int32, in organization.CompanyInput) (organization.Company, error)
	DeleteCompany(ctx context.Context, id uuid.UUID) error

	ListSites(ctx context.Context, scope authz.Scoped, companyID uuid.UUID) ([]organization.Site, error)
	GetSite(ctx context.Context, scope authz.Scoped, id uuid.UUID) (organization.Site, error)
	CreateSite(ctx context.Context, companyID uuid.UUID, in organization.SiteInput) (organization.Site, error)
	UpdateSite(ctx context.Context, id uuid.UUID, version int32, in organization.SiteInput) (organization.Site, error)
	DeleteSite(ctx context.Context, id uuid.UUID) error
	SiteSubtree(ctx context.Context, scope authz.Scoped, id uuid.UUID) ([]uuid.UUID, error)

	ListDepartments(ctx context.Context, scope authz.Scoped, companyID uuid.UUID) ([]organization.Department, error)
	GetDepartment(ctx context.Context, scope authz.Scoped, id uuid.UUID) (organization.Department, error)
	CreateDepartment(ctx context.Context, companyID uuid.UUID, in organization.DepartmentInput) (organization.Department, error)
	UpdateDepartment(ctx context.Context, id uuid.UUID, version int32, in organization.DepartmentInput) (organization.Department, error)
	DeleteDepartment(ctx context.Context, id uuid.UUID) error
}

// maxBodyBytes caps request bodies; organization records are tiny.
const maxBodyBytes = 16 << 10

// orgHandlers serves /api/v1/companies, /sites and /departments. Reading
// needs org.read and returns only what that grant reaches; writing needs
// org.manage over the record. A record the caller cannot see is "not found";
// one they can see but not change is "forbidden" (docs/authz.md).
type orgHandlers struct {
	store  Organization
	access Access
	log    *slog.Logger
}

func (h orgHandlers) register(rs *routes) {
	read, manage := held(authz.OrgRead), held(authz.OrgManage)

	rs.handle("GET /api/v1/companies", read, plain(h.listCompanies))
	rs.handle("POST /api/v1/companies", tenantWide(authz.OrgManage), plain(h.createCompany))
	rs.handle("GET /api/v1/companies/{id}", read, plain(h.getCompany))
	rs.handle("PUT /api/v1/companies/{id}", manage, plain(h.updateCompany))
	rs.handle("DELETE /api/v1/companies/{id}", manage, plain(h.deleteCompany))

	rs.handle("GET /api/v1/sites", read, plain(h.listSites))
	rs.handle("POST /api/v1/sites", manage, plain(h.createSite))
	rs.handle("GET /api/v1/sites/{id}", read, plain(h.getSite))
	rs.handle("PUT /api/v1/sites/{id}", manage, plain(h.updateSite))
	rs.handle("DELETE /api/v1/sites/{id}", manage, plain(h.deleteSite))
	rs.handle("GET /api/v1/sites/{id}/subtree", read, plain(h.siteSubtree))

	rs.handle("GET /api/v1/departments", read, plain(h.listDepartments))
	rs.handle("POST /api/v1/departments", manage, plain(h.createDepartment))
	rs.handle("GET /api/v1/departments/{id}", read, plain(h.getDepartment))
	rs.handle("PUT /api/v1/departments/{id}", manage, plain(h.updateDepartment))
	rs.handle("DELETE /api/v1/departments/{id}", manage, plain(h.deleteDepartment))
}

// ------------------------------------------------------------------- scope

// readScope is what the caller may read of t.
func readScope(r *http.Request, t authz.DataType) authz.Scoped {
	return authz.Filter(r.Context(), authz.OrgRead, t)
}

// seenScope is what a write may be aimed at: records the caller may read or
// manage. Anything else is "not found".
func seenScope(r *http.Request, t authz.DataType) authz.Scoped {
	read := readScope(r, t)
	// Context rows are readable from a site grant, not manageable.
	t.ReadableFromSite = false
	return read.Or(authz.Filter(r.Context(), authz.OrgManage, t))
}

// mayManage reports whether the caller has org.manage over record, answering
// 403 when not.
func mayManage(w http.ResponseWriter, r *http.Request, record authz.Record) bool {
	if authz.Can(r.Context(), authz.OrgManage, record) {
		return true
	}
	writeErr(w, http.StatusForbidden, "forbidden")
	return false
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
	list, err := h.store.ListCompanies(r.Context(), readScope(r, organization.CompanyData))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": mapSlice(list, toCompanyJSON)})
}

func (h orgHandlers) getCompany(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	c, err := h.store.GetCompany(r.Context(), readScope(r, organization.CompanyData), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toCompanyJSON(c))
}

func (h orgHandlers) createCompany(w http.ResponseWriter, r *http.Request) {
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

// managedCompany is the company in the path, if the caller may change it;
// otherwise it has answered.
func (h orgHandlers) managedCompany(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, ok := pathID(w, r)
	if !ok {
		return uuid.Nil, false
	}
	if _, err := h.store.GetCompany(r.Context(), seenScope(r, organization.CompanyData), id); err != nil {
		h.fail(w, r, err)
		return uuid.Nil, false
	}
	return id, mayManage(w, r, organization.CompanyRecord(id))
}

func (h orgHandlers) updateCompany(w http.ResponseWriter, r *http.Request) {
	id, ok := h.managedCompany(w, r)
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
	if id, ok := h.managedCompany(w, r); ok {
		h.delete(w, r, id, h.store.DeleteCompany)
	}
}

// seesCompany checks the company a new or listed record names: one outside
// scope is reported like one that does not exist.
func (h orgHandlers) seesCompany(w http.ResponseWriter, r *http.Request, scope authz.Scoped, id uuid.UUID) bool {
	_, err := h.store.GetCompany(r.Context(), scope, id)
	if errors.Is(err, organization.ErrNotFound) {
		err = organization.ErrCompanyNotFound
	}
	if err != nil {
		h.fail(w, r, err)
		return false
	}
	return true
}

func companyInput(b companyBody) (organization.CompanyInput, organization.FieldErrors) {
	in := organization.CompanyInput{Code: deref(b.Code), Name: deref(b.Name), IsActive: b.IsActive == nil || *b.IsActive}
	return in, merge(requireText(b.Code, b.Name), in.Validate())
}

// -------------------------------------------------------------------- sites

// listSites returns only the sites in scope, not their ancestors: the client
// shows a site whose parent is absent as a root.
func (h orgHandlers) listSites(w http.ResponseWriter, r *http.Request) {
	companyID, ok := queryCompanyID(w, r)
	if !ok || !h.seesCompany(w, r, readScope(r, organization.CompanyData), companyID) {
		return
	}
	list, err := h.store.ListSites(r.Context(), readScope(r, organization.SiteData), companyID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": mapSlice(list, toSiteJSON)})
}

func (h orgHandlers) getSite(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	x, err := h.store.GetSite(r.Context(), readScope(r, organization.SiteData), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toSiteJSON(x))
}

func (h orgHandlers) createSite(w http.ResponseWriter, r *http.Request) {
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
	if !h.seesCompany(w, r, seenScope(r, organization.CompanyData), *b.CompanyID) ||
		!h.mayAddSite(w, r, *b.CompanyID, in.ParentSiteID) {
		return
	}
	x, err := h.store.CreateSite(r.Context(), *b.CompanyID, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.access.Invalidate(r.Context()) // "with descendants" grants gained a site
	writeJSON(w, http.StatusCreated, toSiteJSON(x))
}

// mayAddSite: a root site is a company-level change; a child needs
// org.manage over the parent including what is added below it.
func (h orgHandlers) mayAddSite(w http.ResponseWriter, r *http.Request, company uuid.UUID, parentID *uuid.UUID) bool {
	if parentID == nil {
		return mayManage(w, r, organization.CompanyRecord(company))
	}
	parent, err := h.store.GetSite(r.Context(), seenScope(r, organization.SiteData), *parentID)
	if errors.Is(err, organization.ErrNotFound) || (err == nil && parent.CompanyID != company) {
		err = organization.ErrInvalidParent
	}
	if err != nil {
		h.fail(w, r, err)
		return false
	}
	if !authz.GrantsFrom(r.Context()).CanBelow(authz.OrgManage, parent.Record()) {
		writeErr(w, http.StatusForbidden, "forbidden")
		return false
	}
	return true
}

// managedSite is the site in the path, if the caller may change it.
func (h orgHandlers) managedSite(w http.ResponseWriter, r *http.Request) (organization.Site, bool) {
	id, ok := pathID(w, r)
	if !ok {
		return organization.Site{}, false
	}
	cur, err := h.store.GetSite(r.Context(), seenScope(r, organization.SiteData), id)
	if err != nil {
		h.fail(w, r, err)
		return organization.Site{}, false
	}
	return cur, mayManage(w, r, cur.Record())
}

// updateSite replaces the editable fields. A different parent_site_id moves
// the site with its subtree; null makes it a root. A move changes who sees
// the subtree, so it needs org.manage over the whole company.
func (h orgHandlers) updateSite(w http.ResponseWriter, r *http.Request) {
	cur, ok := h.managedSite(w, r)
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
	// The parent is compared with the version the caller names, so a
	// concurrent move cannot turn an edit into an unchecked move.
	if cur.Version != *b.Version {
		h.fail(w, r, organization.ErrVersionConflict)
		return
	}
	if !sameID(cur.ParentSiteID, in.ParentSiteID) && !mayManage(w, r, organization.CompanyRecord(cur.CompanyID)) {
		return
	}
	x, err := h.store.UpdateSite(r.Context(), cur.ID, *b.Version, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.access.Invalidate(r.Context())
	writeJSON(w, http.StatusOK, toSiteJSON(x))
}

func sameID(a, b *uuid.UUID) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func (h orgHandlers) deleteSite(w http.ResponseWriter, r *http.Request) {
	if cur, ok := h.managedSite(w, r); ok && h.delete(w, r, cur.ID, h.store.DeleteSite) {
		h.access.Invalidate(r.Context())
	}
}

// siteSubtree lists the site and every site below it, within the caller's
// scope.
func (h orgHandlers) siteSubtree(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	ids, err := h.store.SiteSubtree(r.Context(), readScope(r, organization.SiteData), id)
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
	companyID, ok := queryCompanyID(w, r)
	if !ok || !h.seesCompany(w, r, readScope(r, organization.CompanyData), companyID) {
		return
	}
	list, err := h.store.ListDepartments(r.Context(), readScope(r, organization.DepartmentData), companyID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": mapSlice(list, toDepartmentJSON)})
}

func (h orgHandlers) getDepartment(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	d, err := h.store.GetDepartment(r.Context(), readScope(r, organization.DepartmentData), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toDepartmentJSON(d))
}

func (h orgHandlers) createDepartment(w http.ResponseWriter, r *http.Request) {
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
	if !h.seesCompany(w, r, seenScope(r, organization.CompanyData), *b.CompanyID) ||
		!mayManage(w, r, organization.CompanyRecord(*b.CompanyID)) {
		return
	}
	d, err := h.store.CreateDepartment(r.Context(), *b.CompanyID, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toDepartmentJSON(d))
}

// managedDepartment is managedCompany for departments, which are managed at
// company level.
func (h orgHandlers) managedDepartment(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, ok := pathID(w, r)
	if !ok {
		return uuid.Nil, false
	}
	d, err := h.store.GetDepartment(r.Context(), seenScope(r, organization.DepartmentData), id)
	if err != nil {
		h.fail(w, r, err)
		return uuid.Nil, false
	}
	return id, mayManage(w, r, organization.CompanyRecord(d.CompanyID))
}

func (h orgHandlers) updateDepartment(w http.ResponseWriter, r *http.Request) {
	id, ok := h.managedDepartment(w, r)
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
	if id, ok := h.managedDepartment(w, r); ok {
		h.delete(w, r, id, h.store.DeleteDepartment)
	}
}

func departmentInput(b departmentBody) (organization.DepartmentInput, organization.FieldErrors) {
	in := organization.DepartmentInput{Code: deref(b.Code), Name: deref(b.Name), IsActive: b.IsActive == nil || *b.IsActive}
	return in, merge(requireText(b.Code, b.Name), in.Validate())
}

// ------------------------------------------------------------------ helpers

// delete runs del and answers; true means the record is gone.
func (h orgHandlers) delete(w http.ResponseWriter, r *http.Request, id uuid.UUID, del func(context.Context, uuid.UUID) error) bool {
	if err := del(r.Context(), id); err != nil {
		h.fail(w, r, err)
		return false
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
	return true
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
	return decodeBodyUpTo(w, r, dst, maxBodyBytes)
}

// decodeBodyUpTo is decodeBody with another size limit.
func decodeBodyUpTo(w http.ResponseWriter, r *http.Request, dst any, limit int64) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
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
