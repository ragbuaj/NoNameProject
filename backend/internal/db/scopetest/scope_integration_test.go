//go:build integration

// Package scopetest checks data scope end to end: grants loaded from real
// assignments, queries narrowed by authz.Filter, and the HTTP router.
// It lives under internal/db because it writes fixtures with SQL.
//
//	make test-integration
package scopetest

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ragbuaj/NoNameProject/backend/internal/auth"
	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/config"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/access"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/approvals"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/assets"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/attachments"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/categories"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/disposals"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/employees"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/imports"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/jobtemplates"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/locations"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/meters"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/onboarding"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/organization"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/pm"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/stock"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/stocktakes"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/tenantconfig"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/transfers"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/vendors"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/workorders"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/workrequests"
	"github.com/ragbuaj/NoNameProject/backend/internal/httpapi"
	"github.com/ragbuaj/NoNameProject/backend/internal/storage"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

var (
	ownerURL string
	appDB    *db.DB
	tid      tenant.ID
)

func TestMain(m *testing.M) {
	code, err := run(m)
	if err != nil {
		fmt.Fprintln(os.Stderr, "integration setup:", err)
		os.Exit(1)
	}
	os.Exit(code)
}

func run(m *testing.M) (int, error) {
	cfg, err := config.LoadMigrateFrom(os.LookupEnv, os.ReadFile)
	if err != nil {
		return 0, err
	}
	if cfg.Env != config.EnvDevelopment {
		return 0, errors.New("integration tests create tenants; run them only with APP_ENV=development")
	}
	ownerURL = cfg.DB.URL()
	app := cfg.DB
	app.User, app.Password = cfg.AppUser, cfg.AppPassword

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := db.Migrate(ctx, ownerURL, db.MigrateUp, slog.New(slog.DiscardHandler)); err != nil {
		return 0, err
	}
	if err := db.EnsureDevAppLogin(ctx, ownerURL, cfg.AppUser, cfg.AppPassword.Reveal()); err != nil {
		return 0, err
	}
	if appDB, err = db.Open(ctx, app.URL()); err != nil {
		return 0, err
	}
	defer appDB.Close()

	tid = tenant.MustParse(uuid.NewString())
	slug := fmt.Sprintf("scope-%d", time.Now().UnixNano())
	if err := asOwner(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO public.tenants (id, slug, name, status) VALUES ($1, $2, $2, 'active')`, tid.String(), slug)
		return err
	}); err != nil {
		return 0, err
	}
	defer cleanup()
	return m.Run(), nil
}

func cleanup() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	err := asOwner(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE public.users SET employee_id = NULL WHERE tenant_id = public.current_tenant_id()`); err != nil {
			return err
		}
		for _, table := range []string{"asset_conditions", "user_role_assignments", "role_permissions", "roles", "employees", "users", "departments"} {
			if _, err := tx.Exec(ctx, `DELETE FROM public.`+table+` WHERE tenant_id = public.current_tenant_id()`); err != nil {
				return err
			}
		}
		// Leaves first: the parent key refuses to delete a parent.
		for {
			tag, err := tx.Exec(ctx, `
				DELETE FROM public.sites s
				 WHERE s.tenant_id = public.current_tenant_id() AND NOT EXISTS (SELECT 1 FROM public.sites c WHERE c.parent_site_id = s.id)`)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				break
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM public.companies WHERE tenant_id = public.current_tenant_id()`); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM public.tenants WHERE id = public.current_tenant_id()`)
		return err
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "cleanup:", err)
	}
}

func asOwner(ctx context.Context, fn func(pgx.Tx) error) error {
	conn, err := pgx.Connect(ctx, ownerURL)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(ctx) }()
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('app.tenant_id', $1, true)`, tid.String()); err != nil {
			return err
		}
		return fn(tx)
	})
}

func ownerRow(t *testing.T, sql string, args ...any) uuid.UUID {
	t.Helper()
	var out uuid.UUID
	if err := asOwner(t.Context(), func(tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), sql, args...).Scan(&out)
	}); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return out
}

func newUser(t *testing.T) uuid.UUID {
	t.Helper()
	return ownerRow(t, `INSERT INTO public.users (idp_issuer, idp_subject, email) VALUES ('test', $1, $1) RETURNING id`, uuid.NewString())
}

type assignment struct {
	scope       string // TENANT, COMPANY, SITE
	company     uuid.UUID
	site        uuid.UUID
	descendants bool
	mode        string // ALL, FIXED, FOLLOW_EMPLOYEE
	dept        uuid.UUID
}

func nullable(id uuid.UUID) any {
	if id == uuid.Nil {
		return nil
	}
	return id
}

// grant gives user a new role with perms through a.
func grant(t *testing.T, user uuid.UUID, a assignment, perms ...authz.Permission) {
	t.Helper()
	role := ownerRow(t, `INSERT INTO public.roles (name) VALUES ($1) RETURNING id`, uuid.NewString())
	for _, p := range perms {
		ownerRow(t, `INSERT INTO public.role_permissions (role_id, permission_code) VALUES ($1, $2) RETURNING role_id`, role, string(p))
	}
	if a.mode == "" {
		a.mode = "ALL"
	}
	ownerRow(t, `INSERT INTO public.user_role_assignments
		(user_id, role_id, scope_type, company_id, site_id, include_descendants, department_mode, department_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id`,
		user, role, a.scope, nullable(a.company), nullable(a.site), a.descendants, a.mode, nullable(a.dept))
}

type world struct {
	coA, coB          uuid.UUID
	hq, branch, other uuid.UUID // company A: hq > branch, other
	siteB             uuid.UUID
	itA, finA, itB    uuid.UUID
	employees         []employees.Employee
}

func newWorld(t *testing.T) world {
	t.Helper()
	ctx := tenant.WithID(t.Context(), tid)
	org, emp := organization.NewStore(appDB), employees.NewStore(appDB)
	admin := newUser(t)
	grant(t, admin, assignment{scope: "TENANT"}, authz.MasterdataManage)

	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	code := func() string { return "X" + uuid.NewString()[24:] }
	company := func() uuid.UUID {
		c := code()
		x, err := org.CreateCompany(ctx, organization.CompanyInput{Code: c, Name: c, IsActive: true})
		must(err)
		return x.ID
	}
	site := func(co uuid.UUID, parent *uuid.UUID) uuid.UUID {
		c := code()
		x, err := org.CreateSite(ctx, co, organization.SiteInput{ParentSiteID: parent, Code: c, Name: c, IsActive: true})
		must(err)
		return x.ID
	}
	dept := func(co uuid.UUID) uuid.UUID {
		c := code()
		x, err := org.CreateDepartment(ctx, co, organization.DepartmentInput{Code: c, Name: c, IsActive: true})
		must(err)
		return x.ID
	}

	w := world{coA: company(), coB: company()}
	w.hq = site(w.coA, nil)
	w.branch = site(w.coA, &w.hq)
	w.other = site(w.coA, nil)
	w.siteB = site(w.coB, nil)
	w.itA, w.finA, w.itB = dept(w.coA), dept(w.coA), dept(w.coB)
	for _, p := range []struct{ co, site, dept uuid.UUID }{
		{w.coA, w.hq, w.itA}, {w.coA, w.hq, w.finA},
		{w.coA, w.branch, w.itA}, {w.coA, w.branch, w.finA},
		{w.coA, w.other, w.itA}, {w.coB, w.siteB, w.itB},
	} {
		e, err := emp.Create(ctx, admin, p.co, employees.Input{
			SiteID: p.site, DepartmentID: p.dept, EmployeeNo: code(), Name: "Pegawai", Position: "Staf", IsActive: true,
		})
		must(err)
		w.employees = append(w.employees, e)
	}
	return w
}

func loadGrants(t *testing.T, user uuid.UUID) authz.Grants {
	t.Helper()
	g, err := access.NewResolver(appDB).Grants(tenant.WithID(t.Context(), tid), user)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func sorted(ids []uuid.UUID) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.String())
	}
	slices.Sort(out)
	return out
}

// The SQL filter selects exactly the rows Can allows, for each kind of
// assignment. Employees of other tests share the tenant, so only this
// world's rows are compared.
func TestFilterMatchesCan(t *testing.T) {
	w := newWorld(t)
	ctx := tenant.WithID(t.Context(), tid)
	org, emp := organization.NewStore(appDB), employees.NewStore(appDB)

	// The FOLLOW_EMPLOYEE user is a finance employee at the branch.
	follower := newUser(t)
	ownerRow(t, `UPDATE public.users SET employee_id = $1 WHERE id = $2 RETURNING id`, w.employees[3].ID, follower)

	const read, data = authz.OrgRead, authz.MasterdataManage
	cases := []struct {
		name      string
		user      uuid.UUID
		a         []assignment
		employees int // of this world
		sites     int // of company A
	}{
		{"company", newUser(t), []assignment{{scope: "COMPANY", company: w.coA}}, 5, 3},
		{"site only", newUser(t), []assignment{{scope: "SITE", company: w.coA, site: w.hq}}, 2, 1},
		{"site and below", newUser(t), []assignment{{scope: "SITE", company: w.coA, site: w.hq, descendants: true}}, 4, 2},
		{"fixed department", newUser(t), []assignment{{scope: "COMPANY", company: w.coA, mode: "FIXED", dept: w.itA}}, 3, 0},
		{"follow employee", follower, []assignment{{scope: "COMPANY", company: w.coA, mode: "FOLLOW_EMPLOYEE"}}, 2, 0},
		{"follow without employee", newUser(t), []assignment{{scope: "TENANT", mode: "FOLLOW_EMPLOYEE"}}, 0, 0},
		{"assignments do not combine", newUser(t), []assignment{
			{scope: "SITE", company: w.coA, site: w.hq, mode: "FIXED", dept: w.itA},
			{scope: "SITE", company: w.coA, site: w.branch, mode: "FIXED", dept: w.finA},
		}, 2, 0},
		{"no assignment", newUser(t), nil, 0, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for _, a := range c.a {
				grant(t, c.user, a, read, data)
			}
			g := loadGrants(t, c.user)
			scope := g.Filter(data, employees.Data("e"))

			page, err := emp.List(ctx, scope, employees.Filter{CompanyID: w.coA, Limit: 100})
			if err != nil {
				t.Fatal(err)
			}
			var got, want []uuid.UUID
			for _, e := range page.Items {
				got = append(got, e.ID)
			}
			for _, e := range w.employees {
				allowed := g.Can(data, e.Record())
				if allowed && e.CompanyID == w.coA {
					want = append(want, e.ID)
				}
				_, err := emp.Get(ctx, scope, e.ID)
				if allowed != (err == nil) || (err != nil && !errors.Is(err, employees.ErrNotFound)) {
					t.Errorf("get %s: Can = %v, err = %v", e.ID, allowed, err)
				}
			}
			if !slices.Equal(sorted(got), sorted(want)) || len(got) != c.employees {
				t.Errorf("employees: filter %d, Can %d, want %d", len(got), len(want), c.employees)
			}

			sites, err := org.ListSites(ctx, g.Filter(read, organization.SiteData), w.coA)
			// A caller who cannot see the company is told it does not exist.
			if err != nil && (c.sites != 0 || !errors.Is(err, organization.ErrCompanyNotFound)) {
				t.Fatal(err)
			}
			for _, s := range sites {
				if !g.Can(read, s.Record()) {
					t.Errorf("site %s listed but Can refuses it", s.ID)
				}
			}
			if len(sites) != c.sites {
				t.Errorf("sites of company A = %d, want %d", len(sites), c.sites)
			}
		})
	}
}

type verifier struct{}

func (verifier) Verify(context.Context, string) (auth.Identity, error) {
	return auth.Identity{Subject: "s", Tenant: tid}, nil
}

type resolver struct{ id uuid.UUID }

func (r resolver) Resolve(context.Context, auth.Identity) (auth.User, error) {
	return auth.User{ID: r.id}, nil
}

type pinger struct{}

func (pinger) Ping(context.Context) error { return nil }

func router(user uuid.UUID) http.Handler {
	quiet := slog.New(slog.DiscardHandler)
	res := access.NewResolver(appDB)
	return httpapi.NewRouter(pinger{}, auth.Middleware(verifier{}, resolver{user}, quiet),
		organization.NewStore(appDB), httpapi.NewAccessService(access.NewStore(appDB, res), res),
		employees.NewStore(appDB), categories.NewStore(appDB), locations.NewStore(appDB), vendors.NewStore(appDB), tenantconfig.NewStore(appDB), assets.NewStore(appDB), attachments.NewStore(appDB), meters.NewStore(appDB), imports.NewService(appDB, imports.NewStore(appDB), storage.NewMemory(), nil), onboarding.NewStore(appDB, res, nil, ""), approvals.NewStore(appDB, nil), workrequests.NewStore(appDB), workorders.NewStore(appDB, approvals.NewStore(appDB, nil), nil), jobtemplates.NewStore(appDB), pm.NewStore(appDB), transfers.NewStore(appDB, approvals.NewStore(appDB, nil)), disposals.NewStore(appDB, approvals.NewStore(appDB, nil)), stocktakes.NewStore(appDB, approvals.NewStore(appDB, nil)), stock.NewStore(appDB), storage.NewMemory(), "https://app.test", quiet)
}

func call(t *testing.T, h http.Handler, method, path, body string) (int, string) {
	t.Helper()
	req := httptest.NewRequestWithContext(tenant.WithID(t.Context(), tid), method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer x")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

// Someone who manages one site cannot reach another company's records by id,
// and cannot tell them apart from records that do not exist.
func TestNoAccessByIDOutsideScope(t *testing.T) {
	w := newWorld(t)
	user := newUser(t)
	grant(t, user, assignment{scope: "SITE", company: w.coA, site: w.hq},
		authz.OrgRead, authz.OrgManage, authz.MasterdataManage)
	h := router(user)

	mine, theirs := w.employees[0].ID, w.employees[5].ID
	if code, body := call(t, h, "GET", "/api/v1/employees/"+mine.String(), ""); code != http.StatusOK {
		t.Fatalf("own employee = %d %s", code, body)
	}
	if code, body := call(t, h, "GET", "/api/v1/sites/"+w.hq.String(), ""); code != http.StatusOK {
		t.Fatalf("own site = %d %s", code, body)
	}

	emp := fmt.Sprintf(`{"site_id":%q,"department_id":%q,"employee_no":"Z1","name":"ZZ","position":"Staf","is_active":true,"version":1}`, w.siteB, w.itB)
	unit := `{"code":"ZZ","name":"ZZ","is_active":true,"version":1}`
	cases := []struct {
		method, path, body string
		id                 uuid.UUID
		want               int
	}{
		{"GET", "/api/v1/employees/%s", "", theirs, 404},
		{"GET", "/api/v1/employees/%s", "", w.employees[4].ID, 404},
		{"PUT", "/api/v1/employees/%s", emp, theirs, 404},
		{"GET", "/api/v1/companies/%s", "", w.coB, 404},
		{"PUT", "/api/v1/companies/%s", unit, w.coB, 404},
		{"DELETE", "/api/v1/companies/%s", "", w.coB, 404},
		{"GET", "/api/v1/sites/%s", "", w.siteB, 404},
		{"GET", "/api/v1/sites/%s", "", w.other, 404},
		{"GET", "/api/v1/sites/%s/subtree", "", w.siteB, 404},
		{"PUT", "/api/v1/sites/%s", unit, w.siteB, 404},
		{"DELETE", "/api/v1/sites/%s", "", w.siteB, 404},
		{"GET", "/api/v1/departments/%s", "", w.itB, 404},
		{"PUT", "/api/v1/departments/%s", unit, w.itB, 404},
		{"DELETE", "/api/v1/departments/%s", "", w.itB, 404},
		// Tenant-level routes are refused before the id is looked at.
		{"PUT", "/api/v1/employees/%s/user", `{"user_id":"` + user.String() + `"}`, theirs, 403},
		{"DELETE", "/api/v1/employees/%s/user", "", theirs, 403},
		{"GET", "/api/v1/roles/%s", "", uuid.New(), 403},
		{"PUT", "/api/v1/roles/%s", `{}`, uuid.New(), 403},
		{"DELETE", "/api/v1/roles/%s", "", uuid.New(), 403},
		{"POST", "/api/v1/roles/%s/duplicate", `{}`, uuid.New(), 403},
		{"DELETE", "/api/v1/role-assignments/%s", "", uuid.New(), 403},
	}
	for _, c := range cases {
		path := fmt.Sprintf(c.path, c.id)
		code, body := call(t, h, c.method, path, c.body)
		if code != c.want {
			t.Errorf("%s %s = %d %s, want %d", c.method, path, code, body, c.want)
		}
		if c.want != http.StatusNotFound {
			continue
		}
		// Same answer as for an id that does not exist.
		missingCode, missingBody := call(t, h, c.method, fmt.Sprintf(c.path, uuid.New()), c.body)
		if missingCode != code || missingBody != body {
			t.Errorf("%s %s: out of scope %d %s, missing %d %s", c.method, c.path, code, body, missingCode, missingBody)
		}
	}

	// Nothing was changed or removed.
	reader := newUser(t)
	grant(t, reader, assignment{scope: "TENANT"}, authz.OrgRead, authz.MasterdataManage)
	check := router(reader)
	for _, path := range []string{
		"/api/v1/companies/" + w.coB.String(), "/api/v1/sites/" + w.siteB.String(),
		"/api/v1/departments/" + w.itB.String(), "/api/v1/employees/" + theirs.String(),
	} {
		code, body := call(t, check, "GET", path, "")
		if code != http.StatusOK || strings.Contains(body, "ZZ") {
			t.Errorf("%s after the attempts = %d %s", path, code, body)
		}
	}
}

// A page cursor outside the scope is not a starting point: it would show
// where that employee's name sorts.
func TestCursorAndOwnStayInScope(t *testing.T) {
	w := newWorld(t)
	ctx := tenant.WithID(t.Context(), tid)
	emp := employees.NewStore(appDB)
	user := newUser(t)
	grant(t, user, assignment{scope: "SITE", company: w.coA, site: w.hq}, authz.MasterdataManage)
	scope := loadGrants(t, user).Filter(authz.MasterdataManage, employees.Data("e"))

	inside, err := emp.List(ctx, scope, employees.Filter{After: w.employees[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	outside, err := emp.List(ctx, scope, employees.Filter{After: w.employees[5].ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(inside.Items) != 1 || len(outside.Items) != 0 {
		t.Errorf("after own = %d rows (want 1), after another company = %d (want 0)", len(inside.Items), len(outside.Items))
	}

	own := authz.NewGrants([]authz.Grant{{Permission: authz.AssetRead, DataScope: authz.DataScopeOwn,
		Scope: authz.Scope{Type: authz.ScopeTenant, DepartmentMode: authz.DeptAll}}}).
		WithEmployee(authz.Employee{ID: w.employees[2].ID})
	page, err := emp.List(ctx, own.Filter(authz.AssetRead, employees.Data("e")), employees.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].ID != w.employees[2].ID {
		t.Errorf("own = %+v, want only the caller", page.Items)
	}
}

// What a manager can see but not change answers 403.
func TestSeenButNotManageable(t *testing.T) {
	w := newWorld(t)
	user := newUser(t)
	grant(t, user, assignment{scope: "SITE", company: w.coA, site: w.hq},
		authz.OrgRead, authz.OrgManage, authz.MasterdataManage)
	h := router(user)
	newSite := func(parent string) string {
		return fmt.Sprintf(`{"company_id":%q,%s"code":"N%s","name":"N","is_active":true}`, w.coA, parent, uuid.NewString()[28:])
	}
	emp := func(extra string, site uuid.UUID) string {
		return fmt.Sprintf(`{%s,"site_id":%q,"department_id":%q,"employee_no":"N%s","name":"N","position":"Staf","is_active":true}`,
			extra, site, w.itA, uuid.NewString()[28:])
	}
	for name, c := range map[string]struct{ method, path, body string }{
		"child without descendants": {"POST", "/api/v1/sites", newSite(fmt.Sprintf(`"parent_site_id":%q,`, w.hq))},
		"root site":                 {"POST", "/api/v1/sites", newSite("")},
		"department":                {"POST", "/api/v1/departments", fmt.Sprintf(`{"company_id":%q,"code":"ND","name":"N","is_active":true}`, w.coA)},
		"company":                   {"PUT", "/api/v1/companies/" + w.coA.String(), `{"code":"ZZ","name":"ZZ","is_active":true,"version":1}`},
		"employee at another site":  {"POST", "/api/v1/employees", emp(fmt.Sprintf(`"company_id":%q`, w.coA), w.other)},
		"move employee out":         {"PUT", "/api/v1/employees/" + w.employees[0].ID.String(), emp(`"version":1`, w.other)},
	} {
		if code, body := call(t, h, c.method, c.path, c.body); code != http.StatusForbidden {
			t.Errorf("%s = %d %s, want 403", name, code, body)
		}
	}
}
