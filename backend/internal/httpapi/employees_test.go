package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/auth"
	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/employees"
	"github.com/ragbuaj/NoNameProject/backend/internal/storage"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

var employeeID = uuid.MustParse("0190a000-0000-7000-8000-0000000000e1")

// fakeEmployees returns err and records what reached it.
type fakeEmployees struct {
	err    error
	calls  int
	scope  authz.Scoped
	filter employees.Filter
}

func (f *fakeEmployees) one() (employees.Employee, error) {
	f.calls++
	return employees.Employee{ID: employeeID, EmployeeNo: "E-1", Name: "Budi", Version: 1}, f.err
}
func (f *fakeEmployees) List(_ context.Context, s authz.Scoped, in employees.Filter) (employees.Page, error) {
	f.scope = s
	f.calls++
	f.filter = in
	return employees.Page{Items: []employees.Employee{{ID: employeeID}}}, f.err
}
func (f *fakeEmployees) Get(context.Context, authz.Scoped, uuid.UUID) (employees.Employee, error) {
	return f.one()
}
func (f *fakeEmployees) Create(context.Context, uuid.UUID, uuid.UUID, employees.Input) (employees.Employee, error) {
	return f.one()
}
func (f *fakeEmployees) Update(context.Context, uuid.UUID, uuid.UUID, int32, employees.Input) (employees.Employee, error) {
	return f.one()
}
func (f *fakeEmployees) Link(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) (employees.Employee, error) {
	return f.one()
}
func (f *fakeEmployees) Unlink(context.Context, uuid.UUID, uuid.UUID) error {
	f.calls++
	return f.err
}
func (f *fakeEmployees) LinkableUsers(context.Context) ([]employees.User, error) {
	f.calls++
	return []employees.User{{ID: actorID, Email: "a@example.test"}}, f.err
}

func tenantGrants(perms ...authz.Permission) authz.Grants {
	var list []authz.Grant
	for _, p := range perms {
		list = append(list, authz.Grant{Permission: p, DataScope: authz.DataScopeAll,
			Scope: authz.Scope{Type: authz.ScopeTenant, DepartmentMode: authz.DeptAll}})
	}
	return authz.NewGrants(list)
}

func serveEmployees(t *testing.T, g authz.Grants, f *fakeEmployees, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	quiet := slog.New(slog.DiscardHandler)
	authn := auth.Middleware(
		fixedVerifier{auth.Identity{Subject: "s", Tenant: tenant.MustParse("0b9f1a52-4a43-4a8e-9d55-2d1f2b2c9a01")}},
		fixedResolver{auth.User{ID: actorID}},
		quiet,
	)
	h := NewRouter(fakePinger{}, authn, &fakeOrg{}, &fakeAccess{grants: g}, f, &fakeCategories{}, &fakeLocations{}, &fakeVendors{}, &fakeTenantConfig{}, &fakeAssets{}, &fakeAttachments{}, &fakeMeters{}, &fakeImports{}, &fakeOnboarding{}, &fakeApprovals{}, &fakeWorkRequests{}, &fakeWorkOrders{}, &fakeJobTemplates{}, &fakePM{}, &fakeTransfers{}, &fakeDisposals{}, &fakeStocktakes{}, &fakeStock{}, storage.NewMemory(), "https://app.test", quiet)
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer x")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// Deny by default: personal data needs masterdata.manage, the account link
// needs user.manage over the whole tenant.
func TestEmployeeRoutesAreClosed(t *testing.T) {
	one := "/api/v1/employees/" + employeeID.String()
	dataRoutes := []routeCase{
		{http.MethodGet, "/api/v1/employees"}, {http.MethodPost, "/api/v1/employees"},
		{http.MethodGet, one}, {http.MethodPut, one},
	}
	linkRoutes := []routeCase{
		{http.MethodPut, one + "/user"}, {http.MethodDelete, one + "/user"},
		{http.MethodGet, "/api/v1/employee-linkable-users"},
	}
	narrow := authz.NewGrants([]authz.Grant{
		{Permission: authz.UserManage, DataScope: authz.DataScopeAll,
			Scope: authz.Scope{Type: authz.ScopeCompany, CompanyID: companyID, DepartmentMode: authz.DeptAll}},
	})
	cases := []struct {
		name   string
		grants authz.Grants
		routes []routeCase
	}{
		{"no grants, data", authz.Grants{}, dataRoutes},
		{"no grants, link", authz.Grants{}, linkRoutes},
		{"company scoped user.manage cannot link", narrow, linkRoutes},
		{"user.manage cannot read data", tenantGrants(authz.UserManage), dataRoutes},
		{"masterdata.manage cannot link", tenantGrants(authz.MasterdataManage), linkRoutes},
	}
	for _, c := range cases {
		for _, rt := range c.routes {
			f := &fakeEmployees{}
			rec := serveEmployees(t, c.grants, f, rt.method, rt.path, `{}`)
			if rec.Code != http.StatusForbidden || f.calls != 0 {
				t.Errorf("%s: %s %s = %d (calls %d), want 403 and no store call", c.name, rt.method, rt.path, rec.Code, f.calls)
			}
		}
	}
}

func TestEmployeeValidation(t *testing.T) {
	all := tenantGrants(authz.MasterdataManage, authz.UserManage)
	one := "/api/v1/employees/" + employeeID.String()
	ids := `"site_id":"` + siteID.String() + `","department_id":"` + siteID.String() + `"`
	create := `{"company_id":"` + companyID.String() + `",` + ids + `,"employee_no":"2020/001","name":" Budi "}`
	cases := []struct {
		name, method, path, body string
		status                   int
		contains                 string
	}{
		{"create", http.MethodPost, "/api/v1/employees", create, 201, `"employee_no"`},
		{"create empty", http.MethodPost, "/api/v1/employees", `{}`, 422, `"company_id":"required"`},
		{"no national id field", http.MethodPost, "/api/v1/employees", `{"nik":"1"}`, 400, "invalid_json"},
		{"put needs is_active", http.MethodPut, one, `{` + ids + `,"employee_no":"E1","name":"A","position":"","version":1}`, 422, `"is_active":"required"`},
		{"put needs position", http.MethodPut, one, `{` + ids + `,"employee_no":"E1","name":"A","is_active":true,"version":1}`, 422, `"position":"required"`},
		{"company is fixed", http.MethodPut, one, create, 422, `"company_id":"not_allowed"`},
		{"link needs user", http.MethodPut, one + "/user", `{}`, 422, `"user_id":"required"`},
		{"bad filter", http.MethodGet, "/api/v1/employees?active=yes&limit=0&q=%00", "", 400, `"active":"invalid"`},
		{"unlink", http.MethodDelete, one + "/user", "", 204, ""},
		{"no delete route", http.MethodDelete, one, "", 404, "not_found"},
	}
	for _, c := range cases {
		rec := serveEmployees(t, all, &fakeEmployees{}, c.method, c.path, c.body)
		if rec.Code != c.status || !strings.Contains(rec.Body.String(), c.contains) {
			t.Errorf("%s = %d %s, want %d containing %q", c.name, rec.Code, rec.Body, c.status, c.contains)
		}
	}

	f := &fakeEmployees{}
	serveEmployees(t, all, f, http.MethodGet, "/api/v1/employees?active=true&q=bu&limit=10", "")
	if f.filter.Active == nil || !*f.filter.Active || f.filter.Query != "bu" || f.filter.Limit != 10 {
		t.Errorf("filter = %+v", f.filter)
	}
}

func TestEmployeeStoreErrors(t *testing.T) {
	all := tenantGrants(authz.UserManage)
	body := `{"user_id":"` + actorID.String() + `"}`
	for err, want := range map[error]int{
		employees.ErrNotFound:       404,
		employees.ErrForbidden:      403,
		employees.ErrInactive:       409,
		employees.ErrEmployeeLinked: 409,
		employees.ErrUserLinked:     409,
		employees.ErrUserInactive:   409,
		employees.ErrUserNotFound:   422,
		employees.ErrBusy:           503,
		context.DeadlineExceeded:    503,
	} {
		rec := serveEmployees(t, all, &fakeEmployees{err: err}, http.MethodPut,
			"/api/v1/employees/"+employeeID.String()+"/user", body)
		if rec.Code != want {
			t.Errorf("%v = %d, want %d", err, rec.Code, want)
		}
	}
}

// A holder of masterdata.manage for one site reads employees there, with the
// list narrowed in the query and the linked account's details withheld.
func TestScopedEmployeeReader(t *testing.T) {
	scoped := authz.NewGrants([]authz.Grant{{Permission: authz.MasterdataManage, DataScope: authz.DataScopeAll,
		Scope: authz.Scope{Type: authz.ScopeSite, CompanyID: companyID, SiteID: siteID, DepartmentMode: authz.DeptAll},
		Sites: []uuid.UUID{siteID}}})
	f := &fakeEmployees{}
	rec := serveEmployees(t, scoped, f, http.MethodGet, "/api/v1/employees", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d %s", rec.Code, rec.Body)
	}
	sql := f.scope.SQL(func(any) string { return "$1" })
	if sql != "((e.site_id = ANY($1)))" {
		t.Fatalf("scope = %q", sql)
	}
}

func TestEmployeeViewHidesAccountFromScopedReaders(t *testing.T) {
	uid := actorID
	e := employees.Employee{ID: employeeID, UserID: &uid, UserEmail: "a@example.test", UserName: "A"}
	scoped := authz.NewGrants([]authz.Grant{{Permission: authz.MasterdataManage, DataScope: authz.DataScopeAll,
		Scope: authz.Scope{Type: authz.ScopeCompany, CompanyID: companyID, DepartmentMode: authz.DeptAll}}})
	for _, c := range []struct {
		grants authz.Grants
		email  string
	}{{scoped, ""}, {tenantGrants(authz.MasterdataManage), "a@example.test"}} {
		got := employeeView(authz.WithGrants(t.Context(), c.grants))(e)
		if got.User == nil || got.User.ID != uid || got.User.Email != c.email {
			t.Errorf("user = %+v, want id with email %q", got.User, c.email)
		}
	}
}
