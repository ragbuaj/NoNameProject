package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/auth"
	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/access"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/organization"
)

// Access is the role store plus the grants resolver the handlers use
// (AccessService in production, a fake in unit tests).
type Access interface {
	Grants(ctx context.Context, user uuid.UUID) (authz.Grants, error)

	ListRoles(ctx context.Context) ([]access.Role, error)
	GetRole(ctx context.Context, id uuid.UUID) (access.Role, error)
	CreateRole(ctx context.Context, actor uuid.UUID, in access.RoleInput) (access.Role, error)
	UpdateRole(ctx context.Context, actor, id uuid.UUID, version int32, in access.RoleInput) (access.Role, error)
	DuplicateRole(ctx context.Context, actor, id uuid.UUID, name string) (access.Role, error)
	DeleteRole(ctx context.Context, actor, id uuid.UUID) error

	ListAssignments(ctx context.Context, user *uuid.UUID) ([]access.Assignment, error)
	CreateAssignment(ctx context.Context, actor uuid.UUID, in access.AssignmentInput) (access.Assignment, error)
	DeleteAssignment(ctx context.Context, actor, id uuid.UUID) error

	ListUsers(ctx context.Context) ([]access.User, error)
}

// AccessService joins the store and the resolver into an Access.
type AccessService struct {
	*access.Store
	Resolver *access.Resolver
}

// NewAccessService checks both parts at startup rather than on the first
// request.
func NewAccessService(store *access.Store, resolver *access.Resolver) AccessService {
	if store == nil || resolver == nil {
		panic("httpapi: NewAccessService needs a store and a resolver")
	}
	return AccessService{Store: store, Resolver: resolver}
}

// Grants implements Access.
func (s AccessService) Grants(ctx context.Context, user uuid.UUID) (authz.Grants, error) {
	return s.Resolver.Grants(ctx, user)
}

// accessHandlers serves the role and assignment screens. Every route needs
// role.manage over the whole tenant (a sensitive permission), checked here
// from the cached grants; the store checks it again, fresh, inside each
// write transaction.
type accessHandlers struct {
	svc Access
	log *slog.Logger
}

func (h accessHandlers) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/me/permissions", h.myPermissions)

	mux.HandleFunc("GET /api/v1/permissions", h.guard(h.listPermissions))
	mux.HandleFunc("GET /api/v1/roles", h.guard(h.listRoles))
	mux.HandleFunc("POST /api/v1/roles", h.guard(h.createRole))
	mux.HandleFunc("GET /api/v1/roles/{id}", h.guard(h.getRole))
	mux.HandleFunc("PUT /api/v1/roles/{id}", h.guard(h.updateRole))
	mux.HandleFunc("DELETE /api/v1/roles/{id}", h.guard(h.deleteRole))
	mux.HandleFunc("POST /api/v1/roles/{id}/duplicate", h.guard(h.duplicateRole))

	mux.HandleFunc("GET /api/v1/role-assignments", h.guard(h.listAssignments))
	mux.HandleFunc("POST /api/v1/role-assignments", h.guard(h.createAssignment))
	mux.HandleFunc("DELETE /api/v1/role-assignments/{id}", h.guard(h.deleteAssignment))

	mux.HandleFunc("GET /api/v1/users", h.guard(h.listUsers))
}

// actorHandler is a handler that knows the signed-in user.
type actorHandler func(w http.ResponseWriter, r *http.Request, actor uuid.UUID)

// guard lets a request through only for a user with role.manage over the
// whole tenant (deny by default).
func (h accessHandlers) guard(next actorHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, ok := auth.PrincipalFrom(r.Context())
		if !ok {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		g, err := h.svc.Grants(r.Context(), p.User.ID)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		if !g.HasTenantWide(authz.RoleManage, authz.DataScopeAll) {
			writeErr(w, http.StatusForbidden, "forbidden")
			return
		}
		next(w, r, p.User.ID)
	}
}

// ------------------------------------------------------------------ JSON

type permissionJSON struct {
	Code         authz.Permission `json:"code"`
	Group        string           `json:"group"`
	Label        string           `json:"label"`
	HasDataScope bool             `json:"has_data_scope"`
	IsSensitive  bool             `json:"is_sensitive"`
}

type rolePermissionJSON struct {
	Code      authz.Permission `json:"code"`
	DataScope authz.DataScope  `json:"data_scope"`
}

type roleJSON struct {
	ID            uuid.UUID            `json:"id"`
	Name          string               `json:"name"`
	Description   string               `json:"description"`
	BuiltinKey    *string              `json:"builtin_key"`
	Permissions   []rolePermissionJSON `json:"permissions"`
	AssignedUsers int                  `json:"assigned_users"`
	Version       int32                `json:"version"`
	CreatedAt     time.Time            `json:"created_at"`
	UpdatedAt     time.Time            `json:"updated_at"`
}

func toRoleJSON(r access.Role) roleJSON {
	var builtin *string
	if r.BuiltinKey != "" {
		builtin = &r.BuiltinKey
	}
	perms := make([]rolePermissionJSON, 0, len(r.Permissions))
	for _, p := range r.Permissions {
		perms = append(perms, rolePermissionJSON{p.Code, p.DataScope})
	}
	return roleJSON{r.ID, r.Name, r.Description, builtin, perms, r.AssignedUsers, r.Version, r.CreatedAt, r.UpdatedAt}
}

type assignmentJSON struct {
	ID                 uuid.UUID            `json:"id"`
	UserID             uuid.UUID            `json:"user_id"`
	UserEmail          string               `json:"user_email"`
	UserName           string               `json:"user_name"`
	RoleID             uuid.UUID            `json:"role_id"`
	RoleName           string               `json:"role_name"`
	RoleBuiltinKey     *string              `json:"role_builtin_key"`
	ScopeType          authz.ScopeType      `json:"scope_type"`
	ScopeID            *uuid.UUID           `json:"scope_id"`
	CompanyID          *uuid.UUID           `json:"company_id"`
	IncludeDescendants bool                 `json:"include_descendants"`
	DepartmentMode     authz.DepartmentMode `json:"department_mode"`
	DepartmentID       *uuid.UUID           `json:"department_id"`
	CreatedAt          time.Time            `json:"created_at"`
}

func toAssignmentJSON(a access.Assignment) assignmentJSON {
	var scopeID *uuid.UUID
	switch a.Scope.Type {
	case authz.ScopeCompany:
		scopeID = idOrNil(a.Scope.CompanyID)
	case authz.ScopeSite:
		scopeID = idOrNil(a.Scope.SiteID)
	}
	var builtin *string
	if a.RoleBuiltin != "" {
		builtin = &a.RoleBuiltin
	}
	return assignmentJSON{
		ID: a.ID, UserID: a.UserID, UserEmail: a.UserEmail, UserName: a.UserName,
		RoleID: a.RoleID, RoleName: a.RoleName, RoleBuiltinKey: builtin, ScopeType: a.Scope.Type, ScopeID: scopeID,
		CompanyID: idOrNil(a.Scope.CompanyID), IncludeDescendants: a.Scope.IncludeDescendants,
		DepartmentMode: a.Scope.DepartmentMode, DepartmentID: idOrNil(a.Scope.DepartmentID),
		CreatedAt: a.CreatedAt,
	}
}

type userJSON struct {
	ID          uuid.UUID `json:"id"`
	Email       string    `json:"email"`
	DisplayName string    `json:"display_name"`
	Status      string    `json:"status"`
}

// Request bodies. Pointers tell "missing" from a zero value.

type roleBody struct {
	Name        *string               `json:"name"`
	Description *string               `json:"description"`
	Permissions *[]rolePermissionJSON `json:"permissions"`
	Version     *int32                `json:"version"`
}

type duplicateBody struct {
	Name *string `json:"name"`
}

type assignmentBody struct {
	UserID             *uuid.UUID `json:"user_id"`
	RoleID             *uuid.UUID `json:"role_id"`
	ScopeType          *string    `json:"scope_type"`
	ScopeID            *uuid.UUID `json:"scope_id"`
	IncludeDescendants *bool      `json:"include_descendants"`
	DepartmentMode     *string    `json:"department_mode"`
	DepartmentID       *uuid.UUID `json:"department_id"`
}

// ------------------------------------------------------------- handlers

// myPermissions tells the web app what the signed-in user may do, so it
// can hide screens. A convenience only; every route checks again.
func (h accessHandlers) myPermissions(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok {
		writeErr(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	g, err := h.svc.Grants(r.Context(), p.User.ID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	held, tenantWide := []authz.Permission{}, []authz.Permission{}
	for _, info := range authz.Catalog {
		if g.Has(info.Code) {
			held = append(held, info.Code)
		}
		if g.HasTenantWide(info.Code, authz.DataScopeAll) {
			tenantWide = append(tenantWide, info.Code)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"permissions": held, "tenant_wide": tenantWide})
}

func (h accessHandlers) listPermissions(w http.ResponseWriter, _ *http.Request, _ uuid.UUID) {
	out := make([]permissionJSON, 0, len(authz.Catalog))
	for _, p := range authz.Catalog {
		out = append(out, permissionJSON{p.Code, p.Group, p.Label, p.HasDataScope, p.Sensitive})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (h accessHandlers) listRoles(w http.ResponseWriter, r *http.Request, _ uuid.UUID) {
	list, err := h.svc.ListRoles(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": mapSlice(list, toRoleJSON)})
}

func (h accessHandlers) getRole(w http.ResponseWriter, r *http.Request, _ uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	role, err := h.svc.GetRole(r.Context(), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toRoleJSON(role))
}

func (h accessHandlers) createRole(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	var b roleBody
	if !decodeBody(w, r, &b) {
		return
	}
	in, errs := roleInput(b)
	if b.Version != nil {
		errs["version"] = "not_allowed"
	}
	if !validOrReport(w, errs) {
		return
	}
	role, err := h.svc.CreateRole(r.Context(), actor, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/roles/"+role.ID.String())
	writeJSON(w, http.StatusCreated, toRoleJSON(role))
}

func (h accessHandlers) updateRole(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var b roleBody
	if !decodeBody(w, r, &b) {
		return
	}
	in, errs := roleInput(b)
	requireVersion(errs, b.Version)
	if !validOrReport(w, errs) {
		return
	}
	role, err := h.svc.UpdateRole(r.Context(), actor, id, *b.Version, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toRoleJSON(role))
}

func (h accessHandlers) duplicateRole(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var b duplicateBody
	if !decodeBody(w, r, &b) {
		return
	}
	if b.Name == nil {
		validOrReport(w, organization.FieldErrors{"name": "required"})
		return
	}
	role, err := h.svc.DuplicateRole(r.Context(), actor, id, *b.Name)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/roles/"+role.ID.String())
	writeJSON(w, http.StatusCreated, toRoleJSON(role))
}

func (h accessHandlers) deleteRole(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := h.svc.DeleteRole(r.Context(), actor, id); err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func (h accessHandlers) listAssignments(w http.ResponseWriter, r *http.Request, _ uuid.UUID) {
	var user *uuid.UUID
	if raw := r.URL.Query().Get("user_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil || id == uuid.Nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid_request", Fields: organization.FieldErrors{"user_id": "invalid"}})
			return
		}
		user = &id
	}
	list, err := h.svc.ListAssignments(r.Context(), user)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": mapSlice(list, toAssignmentJSON)})
}

func (h accessHandlers) createAssignment(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	var b assignmentBody
	if !decodeBody(w, r, &b) {
		return
	}
	in, errs := assignmentInput(b)
	if !validOrReport(w, errs) {
		return
	}
	a, err := h.svc.CreateAssignment(r.Context(), actor, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toAssignmentJSON(a))
}

func (h accessHandlers) deleteAssignment(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := h.svc.DeleteAssignment(r.Context(), actor, id); err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func (h accessHandlers) listUsers(w http.ResponseWriter, r *http.Request, _ uuid.UUID) {
	list, err := h.svc.ListUsers(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": mapSlice(list, func(u access.User) userJSON {
		return userJSON{u.ID, u.Email, u.DisplayName, u.Status}
	})})
}

// ------------------------------------------------------------- inputs

func roleInput(b roleBody) (access.RoleInput, organization.FieldErrors) {
	errs := organization.FieldErrors{}
	if b.Name == nil {
		errs["name"] = "required"
	}
	if b.Permissions == nil {
		errs["permissions"] = "required"
	}
	in := access.RoleInput{Name: deref(b.Name), Description: deref(b.Description)}
	if b.Permissions != nil {
		for _, p := range *b.Permissions {
			in.Permissions = append(in.Permissions, access.RolePermission{Code: p.Code, DataScope: p.DataScope})
		}
	}
	return in, merge(errs, organization.FieldErrors(in.Validate()))
}

func assignmentInput(b assignmentBody) (access.AssignmentInput, organization.FieldErrors) {
	errs := organization.FieldErrors{}
	if b.UserID == nil || *b.UserID == uuid.Nil {
		errs["user_id"] = "required"
	}
	if b.RoleID == nil || *b.RoleID == uuid.Nil {
		errs["role_id"] = "required"
	}
	if b.ScopeType == nil {
		errs["scope_type"] = "required"
	}
	if b.DepartmentMode == nil {
		errs["department_mode"] = "required"
	}
	sc := authz.Scope{
		Type:               authz.ScopeType(deref(b.ScopeType)),
		IncludeDescendants: b.IncludeDescendants != nil && *b.IncludeDescendants,
		DepartmentMode:     authz.DepartmentMode(deref(b.DepartmentMode)),
		DepartmentID:       derefUUID(b.DepartmentID),
	}
	switch sc.Type {
	case authz.ScopeCompany:
		sc.CompanyID = derefUUID(b.ScopeID)
	case authz.ScopeSite:
		sc.SiteID = derefUUID(b.ScopeID)
	case authz.ScopeTenant:
		if b.ScopeID != nil {
			errs["scope_id"] = "not_allowed"
		}
	}
	in := access.AssignmentInput{UserID: derefUUID(b.UserID), RoleID: derefUUID(b.RoleID), Scope: sc}
	return in, merge(errs, organization.FieldErrors(sc.Validate()))
}

// ------------------------------------------------------------- errors

func (h accessHandlers) fail(w http.ResponseWriter, r *http.Request, err error) {
	var (
		esc *access.EscalationError
		val *access.ValidationError
	)
	switch {
	case errors.As(err, &val):
		writeJSON(w, http.StatusUnprocessableEntity, errorResponse{Error: "validation_failed", Fields: organization.FieldErrors(val.Fields)})
	case errors.As(err, &esc):
		// The missing permissions are the actor's own; naming them lets an
		// admin see why the request was refused.
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "escalation", "permissions": esc.Permissions})
	case errors.Is(err, access.ErrForbidden):
		writeErr(w, http.StatusForbidden, "forbidden")
	case errors.Is(err, access.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not_found")
	case errors.Is(err, access.ErrNameTaken):
		writeJSON(w, http.StatusConflict, errorResponse{Error: "name_taken", Fields: organization.FieldErrors{"name": "taken"}})
	case errors.Is(err, access.ErrVersionConflict):
		writeErr(w, http.StatusConflict, "version_conflict")
	case errors.Is(err, access.ErrBuiltinLocked):
		writeErr(w, http.StatusConflict, "builtin_locked")
	case errors.Is(err, access.ErrInUse):
		writeErr(w, http.StatusConflict, "in_use")
	case errors.Is(err, access.ErrDuplicate):
		writeErr(w, http.StatusConflict, "duplicate")
	case errors.Is(err, access.ErrLastAdmin):
		writeErr(w, http.StatusConflict, "last_admin")
	case errors.Is(err, access.ErrSensitiveScope):
		writeErr(w, http.StatusUnprocessableEntity, "sensitive_scope")
	case errors.Is(err, access.ErrBusy):
		w.Header().Set("Retry-After", "1")
		writeErr(w, http.StatusServiceUnavailable, "busy")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		writeErr(w, http.StatusServiceUnavailable, "unavailable")
	default:
		h.log.ErrorContext(r.Context(), "access request failed",
			slog.String("method", r.Method), slog.String("path", r.URL.Path), slog.Any("error", err))
		writeErr(w, http.StatusInternalServerError, "internal")
	}
}

func idOrNil(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

func derefUUID(id *uuid.UUID) uuid.UUID {
	if id == nil {
		return uuid.Nil
	}
	return *id
}
