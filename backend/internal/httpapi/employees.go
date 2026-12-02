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

	"github.com/ragbuaj/NoNameProject/backend/internal/auth"
	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/employees"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/organization"
)

// Employees is the employee store the handlers use (*employees.Store in
// production, a fake in unit tests).
type Employees interface {
	List(ctx context.Context, f employees.Filter) (employees.Page, error)
	Get(ctx context.Context, id uuid.UUID) (employees.Employee, error)
	Create(ctx context.Context, actor, companyID uuid.UUID, in employees.Input) (employees.Employee, error)
	Update(ctx context.Context, actor, id uuid.UUID, version int32, in employees.Input) (employees.Employee, error)
	Link(ctx context.Context, actor, employeeID, userID uuid.UUID) (employees.Employee, error)
	Unlink(ctx context.Context, actor, employeeID uuid.UUID) error
	LinkableUsers(ctx context.Context) ([]employees.User, error)
}

// employeeHandlers serves /api/v1/employees. Employee records are personal
// data, so every route is closed by default: reading and editing need
// masterdata.manage, the account link needs user.manage, both over the whole
// tenant. Narrower, scoped reading comes with authz.Can/Filter (#10).
type employeeHandlers struct {
	store  Employees
	grants Access
	log    *slog.Logger
}

func (h employeeHandlers) register(mux *http.ServeMux) {
	data := func(next actorHandler) http.HandlerFunc { return h.guard(authz.MasterdataManage, next) }
	link := func(next actorHandler) http.HandlerFunc { return h.guard(authz.UserManage, next) }

	mux.HandleFunc("GET /api/v1/employees", data(h.list))
	mux.HandleFunc("POST /api/v1/employees", data(h.create))
	mux.HandleFunc("GET /api/v1/employees/{id}", data(h.get))
	mux.HandleFunc("PUT /api/v1/employees/{id}", data(h.update))
	mux.HandleFunc("PUT /api/v1/employees/{id}/user", link(h.link))
	mux.HandleFunc("DELETE /api/v1/employees/{id}/user", link(h.unlink))
	mux.HandleFunc("GET /api/v1/employee-linkable-users", link(h.linkableUsers))
}

func (h employeeHandlers) guard(need authz.Permission, next actorHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, ok := auth.PrincipalFrom(r.Context())
		if !ok {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		g, err := h.grants.Grants(r.Context(), p.User.ID)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		if !g.HasTenantWide(need, authz.DataScopeAll) {
			writeErr(w, http.StatusForbidden, "forbidden")
			return
		}
		next(w, r, p.User.ID)
	}
}

type employeeJSON struct {
	ID           uuid.UUID         `json:"id"`
	CompanyID    uuid.UUID         `json:"company_id"`
	SiteID       uuid.UUID         `json:"site_id"`
	DepartmentID uuid.UUID         `json:"department_id"`
	EmployeeNo   string            `json:"employee_no"`
	Name         string            `json:"name"`
	Position     string            `json:"position"`
	IsActive     bool              `json:"is_active"`
	User         *employeeUserJSON `json:"user"`
	Version      int32             `json:"version"`
	CreatedAt    time.Time         `json:"created_at"`
	UpdatedAt    time.Time         `json:"updated_at"`
}

type employeeUserJSON struct {
	ID          uuid.UUID `json:"id"`
	Email       string    `json:"email"`
	DisplayName string    `json:"display_name"`
}

func toEmployeeJSON(e employees.Employee) employeeJSON {
	var user *employeeUserJSON
	if e.UserID != nil {
		user = &employeeUserJSON{*e.UserID, e.UserEmail, e.UserName}
	}
	return employeeJSON{
		ID: e.ID, CompanyID: e.CompanyID, SiteID: e.SiteID, DepartmentID: e.DepartmentID,
		EmployeeNo: e.EmployeeNo, Name: e.Name, Position: e.Position, IsActive: e.IsActive,
		User: user, Version: e.Version, CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt,
	}
}

type employeeBody struct {
	CompanyID    *uuid.UUID `json:"company_id"`
	SiteID       *uuid.UUID `json:"site_id"`
	DepartmentID *uuid.UUID `json:"department_id"`
	EmployeeNo   *string    `json:"employee_no"`
	Name         *string    `json:"name"`
	Position     *string    `json:"position"`
	IsActive     *bool      `json:"is_active"`
	Version      *int32     `json:"version"`
}

type linkBody struct {
	UserID *uuid.UUID `json:"user_id"`
}

func employeeInput(b employeeBody) (employees.Input, organization.FieldErrors) {
	in := employees.Input{
		SiteID:       derefUUID(b.SiteID),
		DepartmentID: derefUUID(b.DepartmentID),
		EmployeeNo:   deref(b.EmployeeNo),
		Name:         deref(b.Name),
		Position:     deref(b.Position),
		IsActive:     b.IsActive == nil || *b.IsActive,
	}
	errs := organization.FieldErrors{}
	if b.EmployeeNo == nil {
		errs["employee_no"] = "required"
	}
	return in, merge(errs, organization.FieldErrors(in.Validate()))
}

const maxQueryLen = 100

// employeeFilter reads ?company_id=&active=&q=&cursor=&limit=.
func employeeFilter(r *http.Request) (employees.Filter, organization.FieldErrors) {
	q := r.URL.Query()
	var f employees.Filter
	errs := organization.FieldErrors{}
	id := func(name string) uuid.UUID {
		raw := q.Get(name)
		if raw == "" {
			return uuid.Nil
		}
		v, err := uuid.Parse(raw)
		if err != nil || v == uuid.Nil {
			errs[name] = "invalid"
		}
		return v
	}
	f.CompanyID, f.After = id("company_id"), id("cursor")
	switch raw := q.Get("active"); raw {
	case "":
	case "true", "false":
		active := raw == "true"
		f.Active = &active
	default:
		errs["active"] = "invalid"
	}
	f.Query = q.Get("q")
	// A NUL byte or broken UTF-8 would be refused by the database as a 500.
	if !utf8.ValidString(f.Query) || strings.ContainsRune(f.Query, 0) || utf8.RuneCountInString(f.Query) > maxQueryLen {
		errs["q"] = "invalid"
	}
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > employees.MaxLimit {
			errs["limit"] = "invalid"
		}
		f.Limit = n
	}
	return f, errs
}

func (h employeeHandlers) list(w http.ResponseWriter, r *http.Request, _ uuid.UUID) {
	f, errs := employeeFilter(r)
	if len(errs) > 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid_request", Fields: errs})
		return
	}
	page, err := h.store.List(r.Context(), f)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": mapSlice(page.Items, toEmployeeJSON), "next_cursor": page.Next})
}

func (h employeeHandlers) get(w http.ResponseWriter, r *http.Request, _ uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	e, err := h.store.Get(r.Context(), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toEmployeeJSON(e))
}

func (h employeeHandlers) create(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	var b employeeBody
	if !decodeBody(w, r, &b) {
		return
	}
	in, errs := employeeInput(b)
	if b.CompanyID == nil || *b.CompanyID == uuid.Nil {
		errs["company_id"] = "required"
	}
	if b.Version != nil {
		errs["version"] = "not_allowed"
	}
	if !validOrReport(w, errs) {
		return
	}
	e, err := h.store.Create(r.Context(), actor, *b.CompanyID, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/employees/"+e.ID.String())
	writeJSON(w, http.StatusCreated, toEmployeeJSON(e))
}

func (h employeeHandlers) update(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var b employeeBody
	if !decodeBody(w, r, &b) {
		return
	}
	in, errs := employeeInput(b)
	if b.CompanyID != nil {
		errs["company_id"] = "not_allowed"
	}
	requireVersion(errs, b.Version)
	requireActive(errs, b.IsActive)
	// PUT replaces the record: a missing position must not clear it.
	if b.Position == nil {
		errs["position"] = "required"
	}
	if !validOrReport(w, errs) {
		return
	}
	e, err := h.store.Update(r.Context(), actor, id, *b.Version, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toEmployeeJSON(e))
}

func (h employeeHandlers) link(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var b linkBody
	if !decodeBody(w, r, &b) {
		return
	}
	if b.UserID == nil || *b.UserID == uuid.Nil {
		validOrReport(w, organization.FieldErrors{"user_id": "required"})
		return
	}
	e, err := h.store.Link(r.Context(), actor, id, *b.UserID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toEmployeeJSON(e))
}

func (h employeeHandlers) unlink(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := h.store.Unlink(r.Context(), actor, id); err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func (h employeeHandlers) linkableUsers(w http.ResponseWriter, r *http.Request, _ uuid.UUID) {
	list, err := h.store.LinkableUsers(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": mapSlice(list, func(u employees.User) employeeUserJSON {
		return employeeUserJSON{u.ID, u.Email, u.DisplayName}
	})})
}

func (h employeeHandlers) fail(w http.ResponseWriter, r *http.Request, err error) {
	field := func(status int, code, name, problem string) {
		writeJSON(w, status, errorResponse{Error: code, Fields: organization.FieldErrors{name: problem}})
	}
	switch {
	case errors.Is(err, employees.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not_found")
	case errors.Is(err, employees.ErrForbidden):
		writeErr(w, http.StatusForbidden, "forbidden")
	case errors.Is(err, employees.ErrCompanyNotFound):
		field(http.StatusUnprocessableEntity, "validation_failed", "company_id", "not_found")
	case errors.Is(err, employees.ErrSiteNotFound):
		field(http.StatusUnprocessableEntity, "validation_failed", "site_id", "not_found")
	case errors.Is(err, employees.ErrDepartmentNotFound):
		field(http.StatusUnprocessableEntity, "validation_failed", "department_id", "not_found")
	case errors.Is(err, employees.ErrUserNotFound):
		field(http.StatusUnprocessableEntity, "validation_failed", "user_id", "not_found")
	case errors.Is(err, employees.ErrNumberTaken):
		field(http.StatusConflict, "number_taken", "employee_no", "taken")
	case errors.Is(err, employees.ErrVersionConflict):
		writeErr(w, http.StatusConflict, "version_conflict")
	case errors.Is(err, employees.ErrInactive):
		writeErr(w, http.StatusConflict, "employee_inactive")
	case errors.Is(err, employees.ErrUserInactive):
		writeErr(w, http.StatusConflict, "user_inactive")
	case errors.Is(err, employees.ErrEmployeeLinked):
		writeErr(w, http.StatusConflict, "employee_linked")
	case errors.Is(err, employees.ErrUserLinked):
		writeErr(w, http.StatusConflict, "user_linked")
	case errors.Is(err, employees.ErrBusy):
		w.Header().Set("Retry-After", "1")
		writeErr(w, http.StatusServiceUnavailable, "busy")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		writeErr(w, http.StatusServiceUnavailable, "unavailable")
	default:
		h.log.ErrorContext(r.Context(), "employee request failed",
			slog.String("method", r.Method), slog.String("path", r.URL.Path), slog.Any("error", err))
		writeErr(w, http.StatusInternalServerError, "internal")
	}
}
