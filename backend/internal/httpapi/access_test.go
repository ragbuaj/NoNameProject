package httpapi

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/auth"
	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/access"
	"github.com/ragbuaj/NoNameProject/backend/internal/storage"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

// fakeAccess returns grants and err, and records the last input.
type fakeAccess struct {
	invalidated int
	grants      authz.Grants
	err         error

	gotActor      uuid.UUID
	gotVersion    int32
	gotRole       access.RoleInput
	gotAssignment access.AssignmentInput
	gotName       string
}

var (
	roleID       = uuid.MustParse("0190a000-0000-7000-8000-0000000000a1")
	assignmentID = uuid.MustParse("0190a000-0000-7000-8000-0000000000a2")
	actorID      = uuid.MustParse("0190a000-0000-7000-8000-0000000000a3")
)

func (f *fakeAccess) Grants(context.Context, uuid.UUID) (authz.Grants, error) { return f.grants, nil }
func (f *fakeAccess) Invalidate(context.Context)                              { f.invalidated++ }
func (f *fakeAccess) ListRoles(context.Context) ([]access.Role, error) {
	return []access.Role{{ID: roleID, Name: "Viewer", BuiltinKey: authz.BuiltinViewer,
		Permissions: []access.RolePermission{{Code: authz.AssetRead, DataScope: authz.DataScopeAll}}, Version: 1}}, f.err
}
func (f *fakeAccess) GetRole(_ context.Context, id uuid.UUID) (access.Role, error) {
	return access.Role{ID: id, Name: "Custom", Version: 1}, f.err
}
func (f *fakeAccess) CreateRole(_ context.Context, actor uuid.UUID, in access.RoleInput) (access.Role, error) {
	f.gotActor, f.gotRole = actor, in
	return access.Role{ID: roleID, Name: in.Name, Version: 1}, f.err
}
func (f *fakeAccess) UpdateRole(_ context.Context, actor, id uuid.UUID, v int32, in access.RoleInput) (access.Role, error) {
	f.gotActor, f.gotVersion, f.gotRole = actor, v, in
	return access.Role{ID: id, Name: in.Name, Version: v + 1}, f.err
}
func (f *fakeAccess) DuplicateRole(_ context.Context, actor, _ uuid.UUID, name string) (access.Role, error) {
	f.gotActor, f.gotName = actor, name
	return access.Role{ID: roleID, Name: name, Version: 1}, f.err
}
func (f *fakeAccess) DeleteRole(_ context.Context, actor, _ uuid.UUID) error {
	f.gotActor = actor
	return f.err
}
func (f *fakeAccess) ListAssignments(context.Context, *uuid.UUID) ([]access.Assignment, error) {
	return []access.Assignment{{ID: assignmentID, RoleID: roleID, Scope: authz.Scope{Type: authz.ScopeSite, CompanyID: companyID, SiteID: siteID, DepartmentMode: authz.DeptAll}}}, f.err
}
func (f *fakeAccess) CreateAssignment(_ context.Context, actor uuid.UUID, in access.AssignmentInput) (access.Assignment, error) {
	f.gotActor, f.gotAssignment = actor, in
	return access.Assignment{ID: assignmentID, UserID: in.UserID, RoleID: in.RoleID, Scope: in.Scope}, f.err
}
func (f *fakeAccess) DeleteAssignment(_ context.Context, actor, _ uuid.UUID) error {
	f.gotActor = actor
	return f.err
}
func (f *fakeAccess) ListUsers(context.Context) ([]access.User, error) {
	return []access.User{{ID: actorID, Email: "a@example.test", Status: "active"}}, f.err
}

func adminGrants() authz.Grants {
	return authz.NewGrants([]authz.Grant{{Permission: authz.RoleManage, DataScope: authz.DataScopeAll,
		BuiltinKey: authz.BuiltinTenantAdmin, Scope: authz.Scope{Type: authz.ScopeTenant, DepartmentMode: authz.DeptAll}}})
}

// serveAccess sends one request signed in as actorID.
func serveAccess(t *testing.T, acc *fakeAccess, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	quiet := slog.New(slog.DiscardHandler)
	authn := auth.Middleware(
		fixedVerifier{auth.Identity{Subject: "s", Tenant: tenant.MustParse("0b9f1a52-4a43-4a8e-9d55-2d1f2b2c9a01")}},
		fixedResolver{auth.User{ID: actorID}},
		quiet,
	)
	h := NewRouter(fakePinger{}, authn, &fakeOrg{}, acc, &fakeEmployees{}, &fakeCategories{}, &fakeLocations{}, &fakeVendors{}, &fakeTenantConfig{}, &fakeAssets{}, &fakeAttachments{}, &fakeMeters{}, &fakeImports{}, &fakeOnboarding{}, &fakeApprovals{}, &fakeWorkRequests{}, &fakeWorkOrders{}, &fakeJobTemplates{}, &fakePM{}, &fakeTransfers{}, &fakeDisposals{}, &fakeStocktakes{}, &fakeStock{}, storage.NewMemory(), "https://app.test", quiet)
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer x")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

type routeCase struct{ method, path string }

var accessRoutes = []routeCase{
	{http.MethodGet, "/api/v1/permissions"},
	{http.MethodGet, "/api/v1/roles"},
	{http.MethodPost, "/api/v1/roles"},
	{http.MethodGet, "/api/v1/roles/" + roleID.String()},
	{http.MethodPut, "/api/v1/roles/" + roleID.String()},
	{http.MethodDelete, "/api/v1/roles/" + roleID.String()},
	{http.MethodPost, "/api/v1/roles/" + roleID.String() + "/duplicate"},
	{http.MethodGet, "/api/v1/role-assignments"},
	{http.MethodPost, "/api/v1/role-assignments"},
	{http.MethodDelete, "/api/v1/role-assignments/" + assignmentID.String()},
	{http.MethodGet, "/api/v1/users"},
}

// Deny by default: without role.manage over the whole tenant, every role
// route answers 403 before reaching the store.
func TestAccessRoutesNeedTenantWideRoleManage(t *testing.T) {
	narrow := authz.NewGrants([]authz.Grant{{Permission: authz.RoleManage, DataScope: authz.DataScopeAll,
		Scope: authz.Scope{Type: authz.ScopeCompany, CompanyID: companyID, DepartmentMode: authz.DeptAll}}})
	for _, g := range []authz.Grants{{}, narrow} {
		for _, rt := range accessRoutes {
			f := &fakeAccess{grants: g}
			rec := serveAccess(t, f, rt.method, rt.path, `{}`)
			if rec.Code != http.StatusForbidden {
				t.Errorf("%s %s = %d, want 403", rt.method, rt.path, rec.Code)
			}
			if f.gotActor != uuid.Nil {
				t.Errorf("%s %s reached the store", rt.method, rt.path)
			}
		}
	}
}

func TestAccessRoutesRequireAuth(t *testing.T) {
	h := NewRouter(fakePinger{}, denyAll, &fakeOrg{}, &fakeAccess{grants: adminGrants()}, &fakeEmployees{}, &fakeCategories{}, &fakeLocations{}, &fakeVendors{}, &fakeTenantConfig{}, &fakeAssets{}, &fakeAttachments{}, &fakeMeters{}, &fakeImports{}, &fakeOnboarding{}, &fakeApprovals{}, &fakeWorkRequests{}, &fakeWorkOrders{}, &fakeJobTemplates{}, &fakePM{}, &fakeTransfers{}, &fakeDisposals{}, &fakeStocktakes{}, &fakeStock{}, storage.NewMemory(), "https://app.test", slog.New(slog.DiscardHandler))
	for _, rt := range append(accessRoutes, routeCase{http.MethodGet, "/api/v1/me/permissions"}) {
		req := httptest.NewRequestWithContext(t.Context(), rt.method, rt.path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s = %d, want 401", rt.method, rt.path, rec.Code)
		}
	}
}

func TestMyPermissions(t *testing.T) {
	rec := serveAccess(t, &fakeAccess{grants: adminGrants()}, http.MethodGet, "/api/v1/me/permissions", "")
	got := decode(t, rec)
	if rec.Code != http.StatusOK || fmt.Sprint(got["tenant_wide"]) != "[role.manage]" {
		t.Fatalf("me/permissions = %d %v", rec.Code, got)
	}
	rec = serveAccess(t, &fakeAccess{}, http.MethodGet, "/api/v1/me/permissions", "")
	if got := decode(t, rec); fmt.Sprint(got["permissions"]) != "[]" {
		t.Fatalf("no grants = %v, want empty lists", got)
	}
}

func TestListRolesAndPermissions(t *testing.T) {
	rec := serveAccess(t, &fakeAccess{grants: adminGrants()}, http.MethodGet, "/api/v1/roles", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"builtin_key":"viewer"`) {
		t.Fatalf("roles = %d %s", rec.Code, rec.Body.String())
	}
	rec = serveAccess(t, &fakeAccess{grants: adminGrants()}, http.MethodGet, "/api/v1/permissions", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"code":"role.manage","group":"Administrasi"`) ||
		!strings.Contains(rec.Body.String(), `"is_sensitive":true`) {
		t.Fatalf("permissions = %d %s", rec.Code, rec.Body.String())
	}
}

func TestRoleBodies(t *testing.T) {
	rolePath := "/api/v1/roles/" + roleID.String()
	tests := []struct {
		name, method, path, body string
		status                   int
		field, code              string
	}{
		{"create ok", http.MethodPost, "/api/v1/roles", `{"name":"Teknisi Senior","permissions":[{"code":"wo.execute","data_scope":"OWN"}]}`, http.StatusCreated, "", ""},
		{"create without permissions", http.MethodPost, "/api/v1/roles", `{"name":"x"}`, http.StatusUnprocessableEntity, "permissions", "required"},
		{"create with version", http.MethodPost, "/api/v1/roles", `{"name":"x","permissions":[],"version":1}`, http.StatusUnprocessableEntity, "version", "not_allowed"},
		{"own on a plain permission", http.MethodPost, "/api/v1/roles", `{"name":"x","permissions":[{"code":"stock.move","data_scope":"OWN"}]}`, http.StatusUnprocessableEntity, "permissions.stock.move", "own_not_allowed"},
		{"unknown permission", http.MethodPost, "/api/v1/roles", `{"name":"x","permissions":[{"code":"nuke.all","data_scope":"ALL"}]}`, http.StatusUnprocessableEntity, "permissions.nuke.all", "unknown"},
		{"builtin key cannot be sent", http.MethodPost, "/api/v1/roles", `{"name":"x","permissions":[],"builtin_key":"tenant_admin"}`, http.StatusBadRequest, "", ""},
		{"update needs version", http.MethodPut, rolePath, `{"name":"x","permissions":[]}`, http.StatusUnprocessableEntity, "version", "required"},
		{"update ok", http.MethodPut, rolePath, `{"name":"x","permissions":[],"version":3}`, http.StatusOK, "", ""},
		{"duplicate needs name", http.MethodPost, rolePath + "/duplicate", `{}`, http.StatusUnprocessableEntity, "name", "required"},
		{"duplicate ok", http.MethodPost, rolePath + "/duplicate", `{"name":"Copy"}`, http.StatusCreated, "", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeAccess{grants: adminGrants()}
			rec := serveAccess(t, f, tc.method, tc.path, tc.body)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.status, rec.Body.String())
			}
			if tc.field != "" {
				fields, _ := decode(t, rec)["fields"].(map[string]any)
				if fields[tc.field] != tc.code {
					t.Fatalf("fields = %v, want %s=%s", fields, tc.field, tc.code)
				}
			}
			if rec.Code < 300 && f.gotActor != actorID {
				t.Fatalf("store got actor %v, want the signed-in user", f.gotActor)
			}
		})
	}
}

func TestAssignmentBodies(t *testing.T) {
	ids := `"user_id":"` + uuid.NewString() + `","role_id":"` + roleID.String() + `"`
	siteOK := `{` + ids + `,"scope_type":"SITE","scope_id":"` + siteID.String() + `","include_descendants":true,"department_mode":"FOLLOW_EMPLOYEE"}`
	tests := []struct {
		name, body  string
		status      int
		field, code string
	}{
		{"site ok", siteOK, http.StatusCreated, "", ""},
		{"tenant ok", `{` + ids + `,"scope_type":"TENANT","department_mode":"ALL"}`, http.StatusCreated, "", ""},
		{"tenant with scope id", `{` + ids + `,"scope_type":"TENANT","scope_id":"` + siteID.String() + `","department_mode":"ALL"}`, http.StatusUnprocessableEntity, "scope_id", "not_allowed"},
		{"missing mode", `{` + ids + `,"scope_type":"TENANT"}`, http.StatusUnprocessableEntity, "department_mode", "required"},
		{"missing user", `{"role_id":"` + roleID.String() + `","scope_type":"TENANT","department_mode":"ALL"}`, http.StatusUnprocessableEntity, "user_id", "required"},
		{"site without id", `{` + ids + `,"scope_type":"SITE","department_mode":"ALL"}`, http.StatusUnprocessableEntity, "scope_id", "required"},
		{"fixed without department", `{` + ids + `,"scope_type":"COMPANY","scope_id":"` + companyID.String() + `","department_mode":"FIXED"}`, http.StatusUnprocessableEntity, "department_id", "required"},
		{"unknown scope type", `{` + ids + `,"scope_type":"PLANET","department_mode":"ALL"}`, http.StatusUnprocessableEntity, "scope_type", "invalid"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := serveAccess(t, &fakeAccess{grants: adminGrants()}, http.MethodPost, "/api/v1/role-assignments", tc.body)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.status, rec.Body.String())
			}
			if tc.field != "" {
				fields, _ := decode(t, rec)["fields"].(map[string]any)
				if fields[tc.field] != tc.code {
					t.Fatalf("fields = %v, want %s=%s", fields, tc.field, tc.code)
				}
			}
		})
	}

	f := &fakeAccess{grants: adminGrants()}
	serveAccess(t, f, http.MethodPost, "/api/v1/role-assignments", siteOK)
	if sc := f.gotAssignment.Scope; sc.SiteID != siteID || !sc.IncludeDescendants || sc.DepartmentMode != authz.DeptFollowEmployee {
		t.Fatalf("store got scope %+v", sc)
	}
	rec := serveAccess(t, &fakeAccess{grants: adminGrants()}, http.MethodGet, "/api/v1/role-assignments", "")
	if !strings.Contains(rec.Body.String(), `"scope_id":"`+siteID.String()+`"`) {
		t.Fatalf("assignment list = %s", rec.Body.String())
	}
	if rec := serveAccess(t, &fakeAccess{grants: adminGrants()}, http.MethodGet, "/api/v1/role-assignments?user_id=nope", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad user_id filter = %d, want 400", rec.Code)
	}
}

func TestAccessErrorMapping(t *testing.T) {
	tests := []struct {
		err    error
		status int
		code   string
	}{
		{&access.EscalationError{Permissions: []authz.Permission{authz.AssetCostRead}}, http.StatusForbidden, "escalation"},
		{access.ErrForbidden, http.StatusForbidden, "forbidden"},
		{access.ErrNotFound, http.StatusNotFound, "not_found"},
		{access.ErrBuiltinLocked, http.StatusConflict, "builtin_locked"},
		{access.ErrInUse, http.StatusConflict, "in_use"},
		{access.ErrLastAdmin, http.StatusConflict, "last_admin"},
		{access.ErrDuplicate, http.StatusConflict, "duplicate"},
		{access.ErrVersionConflict, http.StatusConflict, "version_conflict"},
		{access.ErrNameTaken, http.StatusConflict, "name_taken"},
		{access.ErrSensitiveScope, http.StatusUnprocessableEntity, "sensitive_scope"},
		{&access.ValidationError{Fields: access.FieldErrors{"department_id": "not_found"}}, http.StatusUnprocessableEntity, "validation_failed"},
		{fmt.Errorf("wrapped: %w", access.ErrBusy), http.StatusServiceUnavailable, "busy"},
		{fmt.Errorf("db exploded"), http.StatusInternalServerError, "internal"},
	}
	for _, tc := range tests {
		t.Run(tc.code, func(t *testing.T) {
			rec := serveAccess(t, &fakeAccess{grants: adminGrants(), err: tc.err}, http.MethodDelete, "/api/v1/role-assignments/"+assignmentID.String(), "")
			got := decode(t, rec)
			if rec.Code != tc.status || got["error"] != tc.code {
				t.Fatalf("= %d %v, want %d %s", rec.Code, got, tc.status, tc.code)
			}
			if tc.code == "internal" && strings.Contains(rec.Body.String(), "exploded") {
				t.Fatal("internal error text leaked")
			}
			if tc.code == "escalation" && fmt.Sprint(got["permissions"]) != "[asset.cost.read]" {
				t.Fatalf("escalation body = %v", got)
			}
		})
	}
}
