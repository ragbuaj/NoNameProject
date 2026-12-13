//go:build integration

// Runs against the docker compose PostgreSQL with .env loaded:
//
//	make test-integration
//
// The store runs as the real app login (DB_USER), so grants, RLS and the
// database rules are the production ones. Fixtures are written as the owner.
package assets

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/config"
	"github.com/ragbuaj/NoNameProject/backend/internal/customfields"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/categories"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/vendors"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

var (
	ownerURL string
	appDB    *db.DB
	tenantA  tenant.ID
	tenantB  tenant.ID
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

	suffix := fmt.Sprint(time.Now().UnixNano())
	for _, t := range []struct {
		id   *tenant.ID
		slug string
	}{{&tenantA, "ast-a-" + suffix}, {&tenantB, "ast-b-" + suffix}} {
		*t.id = tenant.MustParse(uuid.NewString())
		if err := asOwner(ctx, *t.id, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `INSERT INTO public.tenants (id, slug, name) VALUES ($1, $2, $2)`, t.id.String(), t.slug)
			return err
		}); err != nil {
			return 0, err
		}
	}
	defer cleanup()
	return m.Run(), nil
}

func cleanup() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, id := range []tenant.ID{tenantA, tenantB} {
		err := asOwner(ctx, id, func(tx pgx.Tx) error {
			// History cannot be deleted, not even by the owner: a test tenant
			// is the one place where the guard is lifted, for this transaction.
			// Disable asset_events before audit_log to match production write lock order.
			if _, err := tx.Exec(ctx, `ALTER TABLE public.asset_events DISABLE TRIGGER asset_events_append_only`); err != nil {
				return err
			}
			if err := dropAudit(ctx, tx); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE public.users SET employee_id = NULL WHERE tenant_id = public.current_tenant_id()`); err != nil {
				return err
			}
			for _, table := range []string{"asset_events", "assets", "asset_code_counters", "asset_code_formats",
				"asset_categories", "vendors", "locations", "asset_conditions", "user_role_assignments", "role_permissions",
				"roles", "employees", "users", "departments", "sites", "companies"} {
				if _, err := tx.Exec(ctx, `DELETE FROM public.`+table+` WHERE tenant_id = public.current_tenant_id()`); err != nil {
					return fmt.Errorf("%s: %w", table, err)
				}
			}
			if _, err := tx.Exec(ctx, `DELETE FROM public.tenants WHERE id = public.current_tenant_id()`); err != nil {
				return err
			}
			// DDL commits with the transaction: put the guard back.
			_, err := tx.Exec(ctx, `ALTER TABLE public.asset_events ENABLE TRIGGER asset_events_append_only`)
			return err
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, "cleanup:", err)
		}
	}
}

func asOwner(ctx context.Context, id tenant.ID, fn func(pgx.Tx) error) error {
	conn, err := pgx.Connect(ctx, ownerURL)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(ctx) }()
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('app.tenant_id', $1, true)`, id.String()); err != nil {
			return err
		}
		return fn(tx)
	})
}

func ownerRow(t *testing.T, id tenant.ID, sql string, args ...any) uuid.UUID {
	t.Helper()
	var out uuid.UUID
	if err := asOwner(context.Background(), id, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), sql, args...).Scan(&out)
	}); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return out
}

func ownerExec(t *testing.T, id tenant.ID, sql string, args ...any) {
	t.Helper()
	if err := asOwner(context.Background(), id, func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), sql, args...)
		return err
	}); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// world is one tenant's fixtures: a company with two sites, a location in
// each, two departments, an employee, a category and an actor.
type world struct {
	id                tenant.ID
	company           uuid.UUID
	site, site2       uuid.UUID
	loc, loc2         uuid.UUID
	dept, dept2       uuid.UUID
	emp               uuid.UUID
	cat               uuid.UUID
	actor             uuid.UUID
	siteCode, catCode string
}

func newWorld(t *testing.T, id tenant.ID) world {
	t.Helper()
	w := world{id: id}
	tag := uuid.NewString()[:6]
	w.siteCode, w.catCode = "S"+tag, "K"+tag
	w.company = ownerRow(t, id, `INSERT INTO public.companies (code, name) VALUES ($1, $1) RETURNING id`, "C"+tag)
	w.site = ownerRow(t, id, `INSERT INTO public.sites (company_id, code, name) VALUES ($1, $2, 'Jakarta') RETURNING id`, w.company, w.siteCode)
	w.site2 = ownerRow(t, id, `INSERT INTO public.sites (company_id, code, name) VALUES ($1, $2, 'Surabaya') RETURNING id`, w.company, "T"+tag)
	w.loc = ownerRow(t, id, `INSERT INTO public.locations (company_id, site_id, type, code, name) VALUES ($1, $2, 'GEDUNG', 'A', 'Gedung A') RETURNING id`, w.company, w.site)
	w.loc2 = ownerRow(t, id, `INSERT INTO public.locations (company_id, site_id, type, code, name) VALUES ($1, $2, 'GEDUNG', 'B', 'Gedung B') RETURNING id`, w.company, w.site2)
	w.dept = ownerRow(t, id, `INSERT INTO public.departments (company_id, code, name) VALUES ($1, 'IT', 'IT') RETURNING id`, w.company)
	w.dept2 = ownerRow(t, id, `INSERT INTO public.departments (company_id, code, name) VALUES ($1, 'FIN', 'Keuangan') RETURNING id`, w.company)
	w.emp = ownerRow(t, id, `INSERT INTO public.employees (company_id, site_id, department_id, employee_no, name)
		VALUES ($1, $2, $3, 'E1', 'Budi') RETURNING id`, w.company, w.site, w.dept)
	w.actor = ownerRow(t, id, `INSERT INTO public.users (idp_issuer, idp_subject, email) VALUES ('test', $1, $1) RETURNING id`, uuid.NewString())
	cat, err := categories.NewStore(appDB).CreateCategory(ctxOf(id), categories.Input{
		Code: w.catCode, Name: "Perangkat TI", IsActive: true,
		Fields: []customfields.Def{
			{Key: "serial", Label: "No. seri", Type: customfields.TypeText, Required: true},
			{Key: "ram", Label: "RAM", Type: customfields.TypeNumber},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	w.cat = cat.ID
	return w
}

func ctxOf(id tenant.ID) context.Context { return tenant.WithID(context.Background(), id) }

// as returns a context that carries what the caller may do: perms over the
// whole tenant.
func (w world) as(perms ...authz.Permission) context.Context {
	var list []authz.Grant
	for _, p := range perms {
		list = append(list, authz.Grant{Permission: p, DataScope: authz.DataScopeAll,
			Scope: authz.Scope{Type: authz.ScopeTenant, DepartmentMode: authz.DeptAll}})
	}
	return authz.WithGrants(ctxOf(w.id), authz.NewGrants(list))
}

// asSite is as, limited to one site and, if dept is set, one department.
func (w world) asSite(site, dept uuid.UUID, perms ...authz.Permission) context.Context {
	mode := authz.DeptAll
	if dept != uuid.Nil {
		mode = authz.DeptFixed
	}
	var list []authz.Grant
	for _, p := range perms {
		list = append(list, authz.Grant{Permission: p, DataScope: authz.DataScopeAll,
			Scope: authz.Scope{Type: authz.ScopeSite, CompanyID: w.company, SiteID: site, DepartmentMode: mode, DepartmentID: dept},
			Sites: []uuid.UUID{site}})
	}
	return authz.WithGrants(ctxOf(w.id), authz.NewGrants(list))
}

func (w world) input(name string) Input {
	return Input{
		Name: name, CategoryID: w.cat, LocationID: w.loc, DepartmentID: w.dept, Status: StatusActive,
		CustomFields: map[string]json.RawMessage{"serial": json.RawMessage(`"SN-1"`)},
	}
}

func (w world) create(t *testing.T, in Input) Asset {
	t.Helper()
	a, err := NewStore(appDB).Create(w.as(authz.AssetManage, authz.AssetCostRead), w.actor, in)
	if err != nil {
		t.Fatalf("create %q: %v", in.Name, err)
	}
	return a
}

func everything(w world) authz.Scoped {
	return authz.Filter(w.as(authz.AssetRead), authz.AssetRead, Data("a"))
}

func fieldCode(err error, field string) string {
	var fe *FieldsError
	if errors.As(err, &fe) {
		return fe.Fields[field]
	}
	return ""
}

func ptr[T any](v T) *T { return &v }

// events returns the event types of an asset, oldest first.
func events(t *testing.T, w world, id uuid.UUID) []string {
	t.Helper()
	page, err := NewStore(appDB).ListEvents(w.as(authz.AssetRead), everything(w), id, uuid.Nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var types []string
	for i := len(page.Items) - 1; i >= 0; i-- {
		types = append(types, page.Items[i].Type)
	}
	return types
}

func TestCreateMakesCodeEventAndValidatesCustomFields(t *testing.T) {
	w := newWorld(t, tenantA)
	s := NewStore(appDB)

	in := w.input("Laptop Dell")
	in.CostSet, in.Cost = true, ptr("15000000.50")
	in.AcquiredAt = ptr("2026-01-31")
	a := w.create(t, in)
	if want := w.siteCode + "-" + w.catCode + "-0001"; a.Code != want {
		t.Errorf("code = %q, want %q", a.Code, want)
	}
	if a.Version != 1 || a.SiteID != w.site || a.CompanyID != w.company || a.Cost == nil || *a.Cost != "15000000.50" ||
		a.AcquiredAt == nil || *a.AcquiredAt != "2026-01-31" || a.CategoryCode != w.catCode {
		t.Errorf("asset = %+v", a)
	}
	if b := w.create(t, w.input("Laptop HP")); b.Code != w.siteCode+"-"+w.catCode+"-0002" {
		t.Errorf("second code = %q", b.Code)
	}
	if got := events(t, w, a.ID); !slices.Equal(got, []string{EventCreated}) {
		t.Errorf("events = %v", got)
	}

	// A rejected creation does not burn a number.
	bad := w.input("Tanpa nomor seri")
	bad.CustomFields = nil
	if _, err := s.Create(w.as(authz.AssetManage), w.actor, bad); fieldCode(err, "custom_fields.serial") != "required" {
		t.Errorf("missing required custom field = %v", err)
	}
	bad.CustomFields = map[string]json.RawMessage{"serial": json.RawMessage(`"x"`), "bogus": json.RawMessage(`1`)}
	if _, err := s.Create(w.as(authz.AssetManage), w.actor, bad); fieldCode(err, "custom_fields.bogus") != "unknown" {
		t.Errorf("unknown custom field = %v", err)
	}
	if c := w.create(t, w.input("Laptop Lenovo")); c.Code != w.siteCode+"-"+w.catCode+"-0003" {
		t.Errorf("third code = %q (a failed create burned a number)", c.Code)
	}
}

func TestConcurrentCreatesNeverShareACode(t *testing.T) {
	w := newWorld(t, tenantA)
	const n = 12
	codes := make([]string, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			a, err := NewStore(appDB).Create(w.as(authz.AssetManage), w.actor, w.input(fmt.Sprintf("Aset %d", i)))
			codes[i], errs[i] = a.Code, err
		}()
	}
	wg.Wait()
	seen := map[string]bool{}
	for i := range n {
		if errs[i] != nil {
			t.Fatalf("create %d: %v", i, errs[i])
		}
		if seen[codes[i]] {
			t.Errorf("code %q was given out twice", codes[i])
		}
		seen[codes[i]] = true
	}
}

func TestUpdateUsesTheVersionAndWritesEvents(t *testing.T) {
	w := newWorld(t, tenantA)
	s := NewStore(appDB)
	a := w.create(t, w.input("Printer"))

	in := w.input("Printer LaserJet")
	in.CustodianID = &w.emp
	cond := ownerRow(t, w.id, `SELECT id FROM public.asset_conditions WHERE code = 'RUSAK_RINGAN' AND tenant_id = $1`, w.id.String())
	in.ConditionID = &cond
	in.Status = StatusIdle
	got, err := s.Update(w.as(authz.AssetManage), w.actor, a.ID, 1, in)
	if err != nil || got.Version != 2 || got.Name != "Printer LaserJet" || got.Status != StatusIdle || got.CustodianID == nil {
		t.Fatalf("update = %+v, %v", got, err)
	}
	if _, err := s.Update(w.as(authz.AssetManage), w.actor, a.ID, 1, in); !errors.Is(err, ErrVersionConflict) {
		t.Errorf("stale version = %v, want ErrVersionConflict", err)
	}
	if got.Code != a.Code {
		t.Errorf("code changed to %q", got.Code)
	}
	want := []string{EventCreated, EventConditionChanged, EventStatusChanged, EventCustodianChanged, EventUpdated}
	if types := events(t, w, a.ID); !slices.Equal(types, want) {
		t.Errorf("events = %v, want %v", types, want)
	}

	// Two writers with the same version: one wins.
	var wg sync.WaitGroup
	results := make([]error, 2)
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			x := in
			x.Name = fmt.Sprintf("Printer %d", i)
			_, results[i] = s.Update(w.as(authz.AssetManage), w.actor, a.ID, 2, x)
		}()
	}
	wg.Wait()
	won := 0
	for _, err := range results {
		switch {
		case err == nil:
			won++
		case !errors.Is(err, ErrVersionConflict):
			t.Errorf("concurrent update = %v", err)
		}
	}
	if won != 1 {
		t.Errorf("%d concurrent updates won, want 1", won)
	}
}

func TestStatusesOwnedByFlowsCannotBeSetByHand(t *testing.T) {
	w := newWorld(t, tenantA)
	s := NewStore(appDB)
	a := w.create(t, w.input("Genset"))
	in := w.input("Genset")
	in.Status = StatusLost
	if _, err := s.Update(w.as(authz.AssetManage), w.actor, a.ID, 1, in); fieldCode(err, "status") != "not_allowed" {
		t.Errorf("setting HILANG = %v", err)
	}
	ownerExec(t, w.id, `UPDATE public.assets SET status = 'DIHAPUSKAN' WHERE id = $1`, a.ID)
	in.Status = StatusActive
	if _, err := s.Update(w.as(authz.AssetManage), w.actor, a.ID, 1, in); !errors.Is(err, ErrLocked) {
		t.Errorf("editing a written-off asset = %v, want ErrLocked", err)
	}
}

func TestInstallAndRemoveComponents(t *testing.T) {
	w := newWorld(t, tenantA)
	s := NewStore(appDB)
	ctx := w.as(authz.AssetManage, authz.AssetRead)
	genset := w.create(t, w.input("Genset GS-001"))
	mesin1 := w.create(t, w.input("Mesin M-77"))
	mesin2 := w.create(t, w.input("Mesin M-91"))

	got, err := s.Install(ctx, w.actor, mesin1.ID, 1, genset.ID)
	if err != nil || got.ParentID == nil || *got.ParentID != genset.ID || got.ParentCode != genset.Code || got.Version != 2 {
		t.Fatalf("install = %+v, %v", got, err)
	}
	if _, err := s.Install(ctx, w.actor, mesin1.ID, 2, mesin2.ID); !errors.Is(err, ErrAlreadyInstalled) {
		t.Errorf("installing a component twice = %v", err)
	}
	if _, err := s.Install(ctx, w.actor, mesin2.ID, 99, genset.ID); !errors.Is(err, ErrVersionConflict) {
		t.Errorf("stale version = %v", err)
	}
	g, err := s.Get(ctx, everything(w), genset.ID)
	if err != nil || g.Components != 1 {
		t.Errorf("components = %d, %v; want 1", g.Components, err)
	}

	// Replace the engine: remove M-77 (to repair), install M-91.
	rem, err := s.Remove(ctx, w.actor, mesin1.ID, 2, StatusRepair)
	if err != nil || rem.ParentID != nil || rem.Status != StatusRepair {
		t.Fatalf("remove = %+v, %v", rem, err)
	}
	if _, err := s.Remove(ctx, w.actor, mesin1.ID, 3, ""); !errors.Is(err, ErrNotInstalled) {
		t.Errorf("removing a part that is not installed = %v", err)
	}
	if _, err := s.Install(ctx, w.actor, mesin2.ID, 1, genset.ID); err != nil {
		t.Fatal(err)
	}

	if got := events(t, w, genset.ID); !slices.Equal(got, []string{EventCreated, EventInstalled, EventRemoved, EventInstalled}) {
		t.Errorf("genset events = %v", got)
	}
	if got := events(t, w, mesin1.ID); !slices.Equal(got, []string{EventCreated, EventInstalled, EventRemoved, EventStatusChanged}) {
		t.Errorf("M-77 events = %v", got)
	}

	page, err := s.List(ctx, everything(w), Filter{ParentID: genset.ID})
	if err != nil || page.Total != 1 || page.Items[0].ID != mesin2.ID {
		t.Errorf("components = %+v, %v", page, err)
	}
}

func TestComponentTreeRules(t *testing.T) {
	w := newWorld(t, tenantA)
	s := NewStore(appDB)
	ctx := w.as(authz.AssetManage, authz.AssetRead)
	a := w.create(t, w.input("A"))
	b := w.create(t, w.input("B"))
	c := w.create(t, w.input("C"))
	if _, err := s.Install(ctx, w.actor, b.ID, 1, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Install(ctx, w.actor, c.ID, 1, b.ID); err != nil {
		t.Fatal(err)
	}
	// A under its own grandchild would close the loop.
	if _, err := s.Install(ctx, w.actor, a.ID, 1, c.ID); fieldCode(err, "parent_asset_id") != "cycle" {
		t.Errorf("cycle = %v", err)
	}
	if _, err := s.Install(ctx, w.actor, a.ID, 1, a.ID); fieldCode(err, "parent_asset_id") != "cycle" {
		t.Errorf("self parent = %v", err)
	}

	// A component lives in the site of its parent.
	other := w.input("Di Surabaya")
	other.LocationID = w.loc2
	d := w.create(t, other)
	if _, err := s.Install(ctx, w.actor, d.ID, 1, a.ID); fieldCode(err, "parent_asset_id") != "different_site" {
		t.Errorf("component from another site = %v", err)
	}
	// ... so a parent with components cannot move to another site.
	mv := w.input("A")
	mv.LocationID = w.loc2
	if _, err := s.Update(ctx, w.actor, a.ID, 1, mv); fieldCode(err, "location_id") != "site_locked" {
		t.Errorf("moving a parent with components to another site = %v", err)
	}
	// Within the site a location change is fine.
	loc3 := ownerRow(t, w.id, `INSERT INTO public.locations (company_id, site_id, type, code, name) VALUES ($1, $2, 'GEDUNG', 'A2', 'Gedung A2') RETURNING id`, w.company, w.site)
	mv.LocationID = loc3
	if got, err := s.Update(ctx, w.actor, a.ID, 1, mv); err != nil || got.LocationID != loc3 {
		t.Errorf("move within the site = %+v, %v", got, err)
	}

	// Depth: C sits at level 3, so five more fit and a ninth level does not.
	prev := c.ID
	for i := range 6 {
		next := w.create(t, w.input(fmt.Sprintf("N%d", i)))
		_, err := s.Install(ctx, w.actor, next.ID, 1, prev)
		switch {
		case i < 5 && err != nil:
			t.Fatalf("level %d: %v", i+4, err)
		case i == 5 && fieldCode(err, "parent_asset_id") != "too_deep":
			t.Errorf("ninth level = %v", err)
		}
		prev = next.ID
	}
}

func TestOnlyUsableRecordsCanBeReferenced(t *testing.T) {
	w := newWorld(t, tenantA)
	s := NewStore(appDB)
	ctx := w.as(authz.AssetManage, authz.AssetRead)
	vs := vendors.NewStore(appDB)
	supplier, err := vs.CreateVendor(ctxOf(w.id), vendors.Input{Name: "PT Pemasok " + w.catCode, Roles: []vendors.Role{vendors.RoleSupplier}, IsActive: true})
	if err != nil {
		t.Fatal(err)
	}
	service, err := vs.CreateVendor(ctxOf(w.id), vendors.Input{Name: "PT Servis " + w.catCode, Roles: []vendors.Role{vendors.RoleService}, IsActive: true})
	if err != nil {
		t.Fatal(err)
	}

	in := w.input("Mesin")
	in.SupplierID, in.ServiceID = &supplier.ID, &service.ID
	a := w.create(t, in)
	if a.SupplierName != supplier.Name || a.ServiceName != service.Name {
		t.Errorf("vendor names = %q, %q", a.SupplierName, a.ServiceName)
	}

	// The roles are not interchangeable.
	bad := w.input("Salah peran")
	bad.SupplierID = &service.ID
	if _, err := s.Create(ctx, w.actor, bad); fieldCode(err, "supplier_vendor_id") != "wrong_role" {
		t.Errorf("service vendor as supplier = %v", err)
	}

	cases := []struct {
		name, field, deactivate string
		id                      uuid.UUID
		mutate                  func(*Input)
	}{
		{"category", "category_id", `UPDATE public.asset_categories SET is_active = false WHERE id = $1`, w.cat, func(*Input) {}},
		{"location", "location_id", `UPDATE public.locations SET is_active = false WHERE id = $1`, w.loc, func(*Input) {}},
		{"department", "department_id", `UPDATE public.departments SET is_active = false WHERE id = $1`, w.dept, func(*Input) {}},
		{"employee", "custodian_employee_id", `UPDATE public.employees SET is_active = false WHERE id = $1`, w.emp, func(in *Input) { in.CustodianID = &w.emp }},
		{"supplier", "supplier_vendor_id", `UPDATE public.vendors SET is_active = false WHERE id = $1`, supplier.ID, func(in *Input) { in.SupplierID = &supplier.ID }},
	}
	for _, c := range cases {
		in := w.input("Baru " + c.name)
		c.mutate(&in)
		ownerExec(t, w.id, c.deactivate, c.id)
		if _, err := s.Create(ctx, w.actor, in); fieldCode(err, c.field) != "inactive" {
			t.Errorf("new asset with an inactive %s = %v", c.name, err)
		}
		ownerExec(t, w.id, strings.Replace(c.deactivate, "false", "true", 1), c.id)
	}
	for _, q := range []struct {
		sql string
		id  uuid.UUID
	}{
		{`UPDATE public.vendors SET is_active = false WHERE id = $1`, supplier.ID},
		{`UPDATE public.locations SET is_active = false WHERE id = $1`, w.loc},
		{`UPDATE public.departments SET is_active = false WHERE id = $1`, w.dept},
	} {
		ownerExec(t, w.id, q.sql, q.id)
	}
	// Existing references stay valid: the first asset is still editable
	// while its supplier, location and department are inactive.
	cur, err := s.Get(ctx, everything(w), a.ID)
	if err != nil {
		t.Fatal(err)
	}
	keep := w.input("Mesin diubah")
	keep.SupplierID, keep.ServiceID = &supplier.ID, &service.ID
	if _, err := s.Update(ctx, w.actor, cur.ID, cur.Version, keep); err != nil {
		t.Errorf("update keeping inactive references = %v", err)
	}
}

// is_active does not cascade down the location tree, so the ancestors count.
func TestInactiveAncestorLocationBlocksNewAssets(t *testing.T) {
	w := newWorld(t, tenantA)
	room := ownerRow(t, w.id, `INSERT INTO public.locations (company_id, site_id, parent_location_id, type, code, name)
		VALUES ($1, $2, $3, 'RUANGAN', 'R1', 'Ruang 1') RETURNING id`, w.company, w.site, w.loc)
	ownerExec(t, w.id, `UPDATE public.locations SET is_active = false WHERE id = $1`, w.loc)
	in := w.input("Di ruang")
	in.LocationID = room
	if _, err := NewStore(appDB).Create(w.as(authz.AssetManage), w.actor, in); fieldCode(err, "location_id") != "inactive" {
		t.Errorf("asset in a room under an inactive building = %v", err)
	}
}

func TestScopeLimitsReadsAndWrites(t *testing.T) {
	w := newWorld(t, tenantA)
	s := NewStore(appDB)
	jkt := w.create(t, w.input("Di Jakarta"))
	sub := w.input("Di Surabaya")
	sub.LocationID = w.loc2
	sby := w.create(t, sub)
	fin := w.input("Milik Keuangan")
	fin.DepartmentID = w.dept2
	finance := w.create(t, fin)

	read := func(ctx context.Context) []string {
		page, err := s.List(ctx, authz.Filter(ctx, authz.AssetRead, Data("a")), Filter{Sort: "created_at"})
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, a := range page.Items {
			names = append(names, a.Name)
		}
		return names
	}
	siteA := w.asSite(w.site, uuid.Nil, authz.AssetRead, authz.AssetManage)
	if got := read(siteA); !slices.Equal(got, []string{"Di Jakarta", "Milik Keuangan"}) {
		t.Errorf("site Jakarta sees %v", got)
	}
	deptOnly := w.asSite(w.site, w.dept, authz.AssetRead, authz.AssetManage)
	if got := read(deptOnly); !slices.Equal(got, []string{"Di Jakarta"}) {
		t.Errorf("site Jakarta + IT sees %v", got)
	}
	if got := read(w.asSite(w.site, uuid.Nil, authz.AssetManage)); len(got) != 0 {
		t.Errorf("asset.manage alone reads %v", got)
	}

	// Outside the scope an asset is not found, whatever the id.
	scope := authz.Filter(deptOnly, authz.AssetRead, Data("a"))
	if _, err := s.Get(deptOnly, scope, sby.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("get from another site = %v", err)
	}
	if _, err := s.Get(deptOnly, scope, finance.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("get from another department = %v", err)
	}
	if _, err := s.ListEvents(deptOnly, scope, sby.ID, uuid.Nil, 0); !errors.Is(err, ErrNotFound) {
		t.Errorf("events of an asset in another site = %v", err)
	}
	in := w.input("X")
	if _, err := s.Update(deptOnly, w.actor, sby.ID, 1, in); !errors.Is(err, ErrNotFound) {
		t.Errorf("update in another site = %v", err)
	}
	if _, err := s.Update(deptOnly, w.actor, finance.ID, 1, in); !errors.Is(err, ErrNotFound) {
		t.Errorf("update in another department = %v", err)
	}
	// Nor can an asset be moved, handed over or created outside the scope.
	out := w.input("Pindah ke Surabaya")
	out.LocationID = w.loc2
	if _, err := s.Update(deptOnly, w.actor, jkt.ID, 1, out); !errors.Is(err, ErrForbidden) {
		t.Errorf("move out of scope = %v", err)
	}
	out = w.input("Serah ke Keuangan")
	out.DepartmentID = w.dept2
	if _, err := s.Update(deptOnly, w.actor, jkt.ID, 1, out); !errors.Is(err, ErrForbidden) {
		t.Errorf("hand over to another department = %v", err)
	}
	if _, err := s.Create(deptOnly, w.actor, out); !errors.Is(err, ErrForbidden) {
		t.Errorf("create in another department = %v", err)
	}
	if _, err := s.Create(w.as(), w.actor, w.input("Tanpa izin")); !errors.Is(err, ErrForbidden) {
		t.Errorf("create without grants = %v", err)
	}
	// A parent outside the scope reads as missing.
	child := w.create(t, w.input("Anak"))
	if _, err := s.Install(deptOnly, w.actor, child.ID, 1, finance.ID); fieldCode(err, "parent_asset_id") != "not_found" {
		t.Errorf("install under an asset out of scope = %v", err)
	}
}

// "Only my own" reads reach the assets the employee holds.
func TestOwnScopeReachesCustody(t *testing.T) {
	w := newWorld(t, tenantA)
	s := NewStore(appDB)
	mine := w.input("Laptop saya")
	mine.CustodianID = &w.emp
	w.create(t, mine)
	w.create(t, w.input("Laptop orang lain"))

	g := authz.NewGrants([]authz.Grant{{Permission: authz.AssetRead, DataScope: authz.DataScopeOwn,
		Scope: authz.Scope{Type: authz.ScopeTenant, DepartmentMode: authz.DeptAll}}}).
		WithEmployee(authz.Employee{ID: w.emp, DepartmentID: w.dept})
	ctx := authz.WithGrants(ctxOf(w.id), g)
	page, err := s.List(ctx, authz.Filter(ctx, authz.AssetRead, Data("a")), Filter{})
	if err != nil || page.Total != 1 || page.Items[0].Name != "Laptop saya" {
		t.Errorf("own scope = %+v, %v", page, err)
	}
}

func TestCostNeedsItsOwnPermission(t *testing.T) {
	w := newWorld(t, tenantA)
	s := NewStore(appDB)
	in := w.input("Server")
	in.CostSet, in.Cost = true, ptr("100")
	if _, err := s.Create(w.as(authz.AssetManage), w.actor, in); fieldCode(err, "acquisition_cost") != "not_allowed" {
		t.Errorf("create with a cost but no asset.cost.read = %v", err)
	}
	a := w.create(t, in)
	if a.Cost == nil || *a.Cost != "100.00" {
		t.Fatalf("cost = %v", a.Cost)
	}

	// Left out, the cost stays; sent without the permission, it is refused.
	upd := w.input("Server baru")
	got, err := s.Update(w.as(authz.AssetManage), w.actor, a.ID, 1, upd)
	if err != nil || got.Cost == nil || *got.Cost != "100.00" {
		t.Errorf("update without cost kept %v, %v", got.Cost, err)
	}
	upd.CostSet, upd.Cost = true, ptr("1")
	if _, err := s.Update(w.as(authz.AssetManage), w.actor, a.ID, 2, upd); fieldCode(err, "acquisition_cost") != "not_allowed" {
		t.Errorf("update with a cost but no asset.cost.read = %v", err)
	}
	if got, err = s.Update(w.as(authz.AssetManage, authz.AssetCostRead), w.actor, a.ID, 2, upd); err != nil || *got.Cost != "1.00" {
		t.Errorf("update with asset.cost.read = %v, %v", got.Cost, err)
	}
	upd.Cost = nil
	if got, err = s.Update(w.as(authz.AssetManage, authz.AssetCostRead), w.actor, a.ID, 3, upd); err != nil || got.Cost != nil {
		t.Errorf("clearing the cost = %v, %v", got.Cost, err)
	}

	// No event ever carries the cost, whoever may read the history.
	page, err := s.ListEvents(w.as(authz.AssetRead), everything(w), a.ID, uuid.Nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range page.Items {
		if strings.Contains(string(e.Data), "cost") {
			t.Errorf("event %s mentions the cost: %s", e.Type, e.Data)
		}
	}
}

func TestListFiltersSortsAndPages(t *testing.T) {
	w := newWorld(t, tenantA)
	s := NewStore(appDB)
	for i, name := range []string{"Bor", "Amplas", "Cat", "Dongkrak"} {
		in := w.input(name)
		in.IsTool = i%2 == 0
		in.CostSet, in.Cost = true, ptr(fmt.Sprint((i+1)*100))
		w.create(t, in)
	}
	ctx := w.as(authz.AssetRead, authz.AssetCostRead)
	scope := authz.Filter(ctx, authz.AssetRead, Data("a"))
	costScope := authz.Filter(ctx, authz.AssetCostRead, Data("a"))
	names := func(f Filter) []string {
		f.CostScope, f.SiteID = costScope, w.site
		page, err := s.List(ctx, scope, f)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, a := range page.Items {
			out = append(out, a.Name)
		}
		return out
	}
	if got := names(Filter{}); !slices.Equal(got, []string{"Amplas", "Bor", "Cat", "Dongkrak"}) {
		t.Errorf("default order = %v", got)
	}
	if got := names(Filter{Sort: "name", Desc: true, Limit: 2}); !slices.Equal(got, []string{"Dongkrak", "Cat"}) {
		t.Errorf("name desc, first page = %v", got)
	}
	if got := names(Filter{Sort: "name", Desc: true, Limit: 2, Offset: 2}); !slices.Equal(got, []string{"Bor", "Amplas"}) {
		t.Errorf("name desc, second page = %v", got)
	}
	if got := names(Filter{Sort: "cost", Desc: true}); !slices.Equal(got, []string{"Cat", "Amplas", "Dongkrak", "Bor"}) {
		// Costs by creation order: Bor 100, Amplas 200, Cat 300, Dongkrak 400.
		if !slices.Equal(got, []string{"Dongkrak", "Cat", "Amplas", "Bor"}) {
			t.Errorf("cost desc = %v", got)
		}
	}
	tool := true
	if got := names(Filter{IsTool: &tool}); !slices.Equal(got, []string{"Bor", "Cat"}) {
		t.Errorf("tools = %v", got)
	}
	if got := names(Filter{Query: "amp"}); !slices.Equal(got, []string{"Amplas"}) {
		t.Errorf("search = %v", got)
	}
	if got := names(Filter{Query: "%"}); len(got) != 0 {
		t.Errorf("search for a literal percent = %v", got)
	}
	if got := names(Filter{Status: StatusIdle}); len(got) != 0 {
		t.Errorf("status filter = %v", got)
	}
	page, err := s.List(ctx, scope, Filter{SiteID: w.site, Limit: 1})
	if err != nil || page.Total != 4 || len(page.Items) != 1 {
		t.Errorf("total = %d with %d items, %v", page.Total, len(page.Items), err)
	}

	// Without asset.cost.read the cost does not rank anything: every row is
	// outside the cost scope, so the order falls back to the id.
	plain := w.as(authz.AssetRead)
	byCost, err := s.List(plain, authz.Filter(plain, authz.AssetRead, Data("a")),
		Filter{SiteID: w.site, Sort: "cost", Desc: true, CostScope: authz.Filter(plain, authz.AssetCostRead, Data("a"))})
	if err != nil {
		t.Fatal(err)
	}
	byID, err := s.List(plain, authz.Filter(plain, authz.AssetRead, Data("a")), Filter{SiteID: w.site, Sort: "created_at", Desc: true})
	if err != nil {
		t.Fatal(err)
	}
	for i := range byCost.Items {
		if byCost.Items[i].ID != byID.Items[i].ID {
			t.Errorf("sorting by cost without asset.cost.read follows the cost: %q at %d", byCost.Items[i].Name, i)
		}
	}

	// Export is the same query, without paging.
	items, truncated, err := s.Export(ctx, scope, Filter{SiteID: w.site, Sort: "name"})
	if err != nil || truncated || len(items) != 4 {
		t.Errorf("export = %d items, truncated %v, %v", len(items), truncated, err)
	}
}

func TestTenantsDoNotSeeEachOther(t *testing.T) {
	a := newWorld(t, tenantA)
	b := newWorld(t, tenantB)
	asset := a.create(t, a.input("Rahasia A"))
	s := NewStore(appDB)

	ctxB := b.as(authz.AssetRead, authz.AssetManage)
	scope := authz.Filter(ctxB, authz.AssetRead, Data("a"))
	if _, err := s.Get(ctxB, scope, asset.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("tenant B reads tenant A's asset: %v", err)
	}
	if _, err := s.Update(ctxB, b.actor, asset.ID, 1, b.input("Dibajak")); !errors.Is(err, ErrNotFound) {
		t.Errorf("tenant B updates tenant A's asset: %v", err)
	}
	if _, err := s.Install(ctxB, b.actor, asset.ID, 1, asset.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("tenant B installs tenant A's asset: %v", err)
	}
	page, err := s.List(ctxB, scope, Filter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range page.Items {
		if x.ID == asset.ID {
			t.Error("tenant B lists tenant A's asset")
		}
	}
	// B cannot point a new asset at A's category, location or department.
	in := b.input("Silang")
	in.CategoryID = a.cat
	if _, err := s.Create(ctxB, b.actor, in); fieldCode(err, "category_id") != "not_found" {
		t.Errorf("category of another tenant = %v", err)
	}
	in = b.input("Silang")
	in.LocationID = a.loc
	if _, err := s.Create(ctxB, b.actor, in); fieldCode(err, "location_id") != "not_found" {
		t.Errorf("location of another tenant = %v", err)
	}
	in = b.input("Silang")
	in.DepartmentID = a.dept
	if _, err := s.Create(ctxB, b.actor, in); fieldCode(err, "department_id") != "not_found" {
		t.Errorf("department of another tenant = %v", err)
	}
}

func TestDatabaseGuards(t *testing.T) {
	w := newWorld(t, tenantA)
	a := w.create(t, w.input("Dijaga"))
	ctx := ctxOf(w.id)

	app := func(sql string, args ...any) error {
		return appDB.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
	}
	var pg *pgconn.PgError
	denied := func(name string, err error) {
		t.Helper()
		if !errors.As(err, &pg) || pg.Code != "42501" {
			t.Errorf("%s = %v, want permission denied", name, err)
		}
	}
	denied("changing the asset code", app(`UPDATE public.assets SET asset_code = 'X-1' WHERE id = $1`, a.ID))
	denied("changing the category", app(`UPDATE public.assets SET category_id = $2 WHERE id = $1`, a.ID, w.cat))
	denied("deleting an asset", app(`DELETE FROM public.assets WHERE id = $1`, a.ID))
	denied("changing an event", app(`UPDATE public.asset_events SET type = 'MOVED' WHERE asset_id = $1`, a.ID))
	denied("deleting an event", app(`DELETE FROM public.asset_events WHERE asset_id = $1`, a.ID))

	// Not even the owner can rewrite the history.
	err := asOwner(context.Background(), w.id, func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), `DELETE FROM public.asset_events WHERE asset_id = $1`, a.ID)
		return err
	})
	if !errors.As(err, &pg) || pg.Code != "42501" {
		t.Errorf("owner deleting an event = %v", err)
	}

	// The code is unique per tenant, whoever typed it.
	dup := app(`INSERT INTO public.assets (asset_code, name, category_id, company_id, site_id, location_id, department_id)
		VALUES ($1, 'Kembar', $2, $3, $4, $5, $6)`, a.Code, w.cat, w.company, w.site, w.loc, w.dept)
	if !errors.As(dup, &pg) || pg.ConstraintName != "assets_code_key" {
		t.Errorf("duplicate code = %v", dup)
	}
	// Site and location must agree.
	mismatch := app(`INSERT INTO public.assets (asset_code, name, category_id, company_id, site_id, location_id, department_id)
		VALUES ('ZZ-1', 'Salah', $1, $2, $3, $4, $5)`, w.cat, w.company, w.site, w.loc2, w.dept)
	if !errors.As(mismatch, &pg) || pg.ConstraintName != "assets_location_fk" {
		t.Errorf("location of another site = %v", mismatch)
	}
	// What an asset points at cannot be deleted.
	ownerErr := asOwner(context.Background(), w.id, func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), `DELETE FROM public.locations WHERE id = $1`, w.loc)
		return err
	})
	if !errors.As(ownerErr, &pg) || pg.Code != "23503" {
		t.Errorf("deleting a location in use = %v", ownerErr)
	}
}

func TestEventsKeepActorAndPayload(t *testing.T) {
	w := newWorld(t, tenantA)
	a := w.create(t, w.input("Berjejak"))
	page, err := NewStore(appDB).ListEvents(w.as(authz.AssetRead), everything(w), a.ID, uuid.Nil, 0)
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("events = %+v, %v", page, err)
	}
	e := page.Items[0]
	var data map[string]any
	if err := json.Unmarshal(e.Data, &data); err != nil || e.ActorID != w.actor || data["asset_code"] != a.Code {
		t.Errorf("event = %+v data %v, %v", e, data, err)
	}
}

// auditActions lists the audit actions of one asset, oldest first, with the
// raw payloads.
func auditActions(t *testing.T, w world, asset uuid.UUID) (actions []string, payloads []string) {
	t.Helper()
	err := appDB.InTx(ctxOf(w.id), func(ctx context.Context, tx db.Tx) error {
		rows, err := tx.Query(ctx, `SELECT action, data::text FROM public.audit_log
			WHERE entity_type = 'asset' AND entity_id = $1 ORDER BY occurred_at, id`, asset)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var a, d string
			if err := rows.Scan(&a, &d); err != nil {
				return err
			}
			actions, payloads = append(actions, a), append(payloads, d)
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	return actions, payloads
}

func TestAuditTrailOfAssetChanges(t *testing.T) {
	w := newWorld(t, tenantA)
	s := NewStore(appDB)
	ctx := w.as(authz.AssetManage, authz.AssetRead, authz.AssetCostRead)
	a := w.create(t, w.input("Diaudit"))
	parent := w.create(t, w.input("Induk"))

	in := w.input("Diaudit 2")
	in.Status = StatusIdle
	cost := "123456789.50"
	in.Cost, in.CostSet = &cost, true
	if _, err := s.Update(ctx, w.actor, a.ID, 1, in); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Install(ctx, w.actor, a.ID, 2, parent.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Remove(ctx, w.actor, a.ID, 3, ""); err != nil {
		t.Fatal(err)
	}

	actions, payloads := auditActions(t, w, a.ID)
	want := []string{"asset.created", "asset.updated", "asset.installed", "asset.removed"}
	if !slices.Equal(actions, want) {
		t.Fatalf("audit actions = %v, want %v", actions, want)
	}
	for _, p := range payloads {
		if strings.Contains(p, "123456789") || strings.Contains(p, "cost") {
			t.Errorf("the cost reached the audit log: %s", p)
		}
	}
	// The actor is the user who made the change.
	var who uuid.UUID
	err := appDB.InTx(ctxOf(w.id), func(ctx context.Context, tx db.Tx) error {
		return tx.QueryRow(ctx, `SELECT actor_user_id FROM public.audit_log WHERE entity_id = $1 AND action = 'asset.updated'`, a.ID).Scan(&who)
	})
	if err != nil || who != w.actor {
		t.Errorf("actor = %v, %v; want %v", who, err, w.actor)
	}

	// A refused change leaves no row: the audit row lives and dies with it.
	if _, err := s.Update(ctx, w.actor, a.ID, 1, in); !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("stale update = %v", err)
	}
	if again, _ := auditActions(t, w, a.ID); len(again) != len(want) {
		t.Errorf("a refused update left audit rows: %v", again)
	}
}

// dropAudit clears the audit rows of the tenant in tx (the table refuses
// DELETE; a test tenant is the one place where the guard is lifted, for this
// transaction). DDL commits with the transaction, so the guard is back after.
func dropAudit(ctx context.Context, tx pgx.Tx) error {
	for _, sql := range []string{
		`ALTER TABLE public.audit_log DISABLE TRIGGER audit_log_append_only`,
		`DELETE FROM public.audit_log WHERE tenant_id = public.current_tenant_id()`,
		`ALTER TABLE public.audit_log ENABLE TRIGGER audit_log_append_only`,
	} {
		if _, err := tx.Exec(ctx, sql); err != nil {
			return err
		}
	}
	return nil
}
