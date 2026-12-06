//go:build integration

// Runs against the docker compose PostgreSQL with .env loaded:
//
//	make test-integration
//
// The store runs as the real app login (DB_USER), so grants and RLS are the
// production ones. Fixtures are written as the owner.
package employees

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/config"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/organization"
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
	}{{&tenantA, "emp-a-" + suffix}, {&tenantB, "emp-b-" + suffix}} {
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
			if err := dropAudit(ctx, tx); err != nil {
				return err
			}
			// The fixtures only make root sites.
			for _, table := range []string{"asset_conditions", "user_role_assignments", "roles", "users", "employees", "departments", "sites", "companies"} {
				if _, err := tx.Exec(ctx, `DELETE FROM public.`+table+` WHERE tenant_id = public.current_tenant_id()`); err != nil {
					return err
				}
			}
			_, err := tx.Exec(ctx, `DELETE FROM public.tenants WHERE id = public.current_tenant_id()`)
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

func ctxOf(id tenant.ID) context.Context { return tenant.WithID(context.Background(), id) }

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

func newUser(t *testing.T, id tenant.ID) uuid.UUID {
	t.Helper()
	sub := uuid.NewString()
	return ownerRow(t, id, `INSERT INTO public.users (idp_issuer, idp_subject, email) VALUES ('test', $1, $1) RETURNING id`, sub)
}

// newActor creates a user holding perms over the whole tenant through a
// custom role.
func newActor(t *testing.T, id tenant.ID, perms ...authz.Permission) uuid.UUID {
	t.Helper()
	u := newUser(t, id)
	role := ownerRow(t, id, `INSERT INTO public.roles (name) VALUES ($1) RETURNING id`, uuid.NewString())
	for _, p := range perms {
		ownerRow(t, id, `INSERT INTO public.role_permissions (role_id, permission_code) VALUES ($1, $2) RETURNING role_id`, role, string(p))
	}
	ownerRow(t, id, `INSERT INTO public.user_role_assignments (user_id, role_id, scope_type, department_mode)
		VALUES ($1, $2, 'TENANT', 'ALL') RETURNING id`, u, role)
	return u
}

type org struct{ company, site, dept, dept2 uuid.UUID }

func newOrg(t *testing.T, id tenant.ID) org {
	t.Helper()
	code := "C" + uuid.NewString()[:8]
	var o org
	o.company = ownerRow(t, id, `INSERT INTO public.companies (code, name) VALUES ($1, $1) RETURNING id`, code)
	o.site = ownerRow(t, id, `INSERT INTO public.sites (company_id, code, name) VALUES ($1, 'JKT', 'Jakarta') RETURNING id`, o.company)
	o.dept = ownerRow(t, id, `INSERT INTO public.departments (company_id, code, name) VALUES ($1, 'IT', 'IT') RETURNING id`, o.company)
	o.dept2 = ownerRow(t, id, `INSERT INTO public.departments (company_id, code, name) VALUES ($1, 'FIN', 'Keuangan') RETURNING id`, o.company)
	return o
}

func (o org) input(no, name string) Input {
	return Input{SiteID: o.site, DepartmentID: o.dept, EmployeeNo: no, Name: name, IsActive: true}
}

func mustCreate(t *testing.T, s *Store, actor uuid.UUID, o org, in Input) Employee {
	t.Helper()
	e, err := s.Create(ctxOf(tenantA), actor, o.company, in)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	return e
}

// -------------------------------------------------------------------- tests

func TestCreateKeepsSiteAndDepartmentInTheCompany(t *testing.T) {
	s, ctx := NewStore(appDB), ctxOf(tenantA)
	admin := newActor(t, tenantA, authz.MasterdataManage)
	o, other, foreign := newOrg(t, tenantA), newOrg(t, tenantA), newOrg(t, tenantB)

	e := mustCreate(t, s, admin, o, o.input(" 2020/001 ", " Budi "))
	if e.EmployeeNo != "2020/001" || e.Name != "Budi" || e.Version != 1 || e.UserID != nil {
		t.Fatalf("created = %+v", e)
	}

	cases := []struct {
		name    string
		company uuid.UUID
		edit    func(*Input)
		want    error
	}{
		{"site of another company", o.company, func(in *Input) { in.SiteID = other.site }, ErrSiteNotFound},
		{"department of another company", o.company, func(in *Input) { in.DepartmentID = other.dept }, ErrDepartmentNotFound},
		{"site of another tenant", o.company, func(in *Input) { in.SiteID = foreign.site }, ErrSiteNotFound},
		{"company of another tenant", foreign.company, func(*Input) {}, ErrCompanyNotFound},
		{"number reused in the company", o.company, func(in *Input) { in.EmployeeNo = "2020/001" }, ErrNumberTaken},
	}
	for _, c := range cases {
		in := o.input(uuid.NewString()[:8], "X")
		c.edit(&in)
		if _, err := s.Create(ctx, admin, c.company, in); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", c.name, err, c.want)
		}
	}
	// The same number is free in another company.
	mustCreate(t, s, admin, other, other.input("2020/001", "Sari"))

	// Another tenant sees nothing.
	if _, err := s.Get(ctxOf(tenantB), all(), e.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("other tenant Get = %v, want ErrNotFound", err)
	}
}

func TestListFiltersAndPages(t *testing.T) {
	s, ctx := NewStore(appDB), ctxOf(tenantA)
	admin := newActor(t, tenantA, authz.MasterdataManage)
	o := newOrg(t, tenantA)
	for i, n := range []string{"Citra", "Andi", "Budi", "100%"} {
		mustCreate(t, s, admin, o, o.input(fmt.Sprintf("N-%d", i), n))
	}
	gone := o.input("OUT-1", "Dewi")
	gone.IsActive = false
	mustCreate(t, s, admin, o, gone)

	active := true
	var names []string
	f := Filter{CompanyID: o.company, Active: &active, Limit: 3}
	for {
		p, err := s.List(ctx, all(), f)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range p.Items {
			names = append(names, e.Name)
		}
		if p.Next == nil {
			break
		}
		f.After = *p.Next
	}
	if got := fmt.Sprint(names); got != "[100% Andi Budi Citra]" {
		t.Errorf("active employees = %s", got)
	}

	// Wildcards are literal text.
	for q, want := range map[string]int{"%": 1, "_": 0, "out-": 1, "bud": 1} {
		p, err := s.List(ctx, all(), Filter{CompanyID: o.company, Query: q})
		if err != nil || len(p.Items) != want {
			t.Errorf("query %q = %d items (%v), want %d", q, len(p.Items), err, want)
		}
	}
}

func TestLinkIsOneToOne(t *testing.T) {
	s, ctx := NewStore(appDB), ctxOf(tenantA)
	admin := newActor(t, tenantA, authz.MasterdataManage, authz.UserManage)
	o := newOrg(t, tenantA)
	e1 := mustCreate(t, s, admin, o, o.input("L-1", "Satu"))
	e2 := mustCreate(t, s, admin, o, o.input("L-2", "Dua"))
	u1, u2, foreign := newUser(t, tenantA), newUser(t, tenantA), newUser(t, tenantB)

	linked, err := s.Link(ctx, admin, e1.ID, u1)
	if err != nil || linked.UserID == nil || *linked.UserID != u1 {
		t.Fatalf("link = %+v, %v", linked, err)
	}
	if _, err := s.Link(ctx, admin, e1.ID, u1); err != nil {
		t.Errorf("same link again = %v, want nil", err)
	}
	for name, c := range map[string]struct {
		employee, user uuid.UUID
		want           error
	}{
		"employee already linked": {e1.ID, u2, ErrEmployeeLinked},
		"user already linked":     {e2.ID, u1, ErrUserLinked},
		"user of another tenant":  {e2.ID, foreign, ErrUserNotFound},
		"unknown employee":        {uuid.New(), u2, ErrNotFound},
	} {
		if _, err := s.Link(ctx, admin, c.employee, c.user); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", name, err, c.want)
		}
	}
	free, err := s.LinkableUsers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range free {
		if u.ID == u1 || u.ID == foreign {
			t.Errorf("linkable users contains %s", u.ID)
		}
	}

	if err := s.Unlink(ctx, admin, e1.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Unlink(ctx, admin, e1.ID); err != nil {
		t.Errorf("unlink twice = %v", err)
	}
	if _, err := s.Link(ctx, admin, e2.ID, u1); err != nil {
		t.Errorf("link after unlink = %v", err)
	}
}

// Deactivated employees cannot be picked for anything new; LockActive is the
// check later modules (custodian, WO labor) use too.
func TestDeactivatedEmployeeCannotBePicked(t *testing.T) {
	s, ctx := NewStore(appDB), ctxOf(tenantA)
	admin := newActor(t, tenantA, authz.MasterdataManage, authz.UserManage)
	o := newOrg(t, tenantA)
	in := o.input("D-1", "Keluar")
	in.IsActive = false
	e := mustCreate(t, s, admin, o, in)

	if _, err := s.Link(ctx, admin, e.ID, newUser(t, tenantA)); !errors.Is(err, ErrInactive) {
		t.Errorf("link inactive = %v, want ErrInactive", err)
	}
	err := appDB.InTx(ctx, func(ctx context.Context, tx db.Tx) error { return LockActive(ctx, tx, e.ID) })
	if !errors.Is(err, ErrInactive) {
		t.Errorf("LockActive = %v, want ErrInactive", err)
	}
}

func TestWritesNeedPermission(t *testing.T) {
	s, ctx := NewStore(appDB), ctxOf(tenantA)
	data := newActor(t, tenantA, authz.MasterdataManage)
	users := newActor(t, tenantA, authz.UserManage)
	both := newActor(t, tenantA, authz.MasterdataManage, authz.UserManage)
	o := newOrg(t, tenantA)
	e := mustCreate(t, s, data, o, o.input("P-1", "Pegawai"))

	if _, err := s.Create(ctx, users, o.company, o.input("P-2", "X")); !errors.Is(err, ErrForbidden) {
		t.Errorf("create without masterdata.manage = %v", err)
	}
	if _, err := s.Link(ctx, data, e.ID, newUser(t, tenantA)); !errors.Is(err, ErrForbidden) {
		t.Errorf("link without user.manage = %v", err)
	}
	linked, err := s.Link(ctx, users, e.ID, newUser(t, tenantA))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Unlink(ctx, data, e.ID); !errors.Is(err, ErrForbidden) {
		t.Errorf("unlink without user.manage = %v", err)
	}

	// Name changes stay master data; department and active state of a linked
	// employee change the account's access.
	in := o.input("P-1", "Nama Baru")
	updated, err := s.Update(ctx, data, e.ID, linked.Version, in)
	if err != nil {
		t.Fatalf("rename linked employee: %v", err)
	}
	moved, off := in, in
	moved.DepartmentID = o.dept2
	off.IsActive = false
	for name, x := range map[string]Input{"department": moved, "deactivate": off} {
		if _, err := s.Update(ctx, data, e.ID, updated.Version, x); !errors.Is(err, ErrForbidden) {
			t.Errorf("%s of linked employee = %v, want ErrForbidden", name, err)
		}
	}
	got, err := s.Update(ctx, both, e.ID, updated.Version, off)
	if err != nil || got.IsActive || got.UserID == nil {
		t.Fatalf("deactivate = %+v, %v; want inactive and still linked", got, err)
	}
	if _, err := s.Update(ctx, both, e.ID, updated.Version, off); !errors.Is(err, ErrVersionConflict) {
		t.Errorf("stale version = %v", err)
	}
}

// Changing which employee an account follows changes what its
// FOLLOW_EMPLOYEE grants reach, so user.manage alone is not enough.
func TestLinkCannotEscalate(t *testing.T) {
	s, ctx := NewStore(appDB), ctxOf(tenantA)
	o := newOrg(t, tenantA)
	admin := newActor(t, tenantA, authz.MasterdataManage)
	manager := newActor(t, tenantA, authz.UserManage)
	supervisor := ownerRow(t, tenantA, `SELECT id FROM public.roles WHERE tenant_id = public.current_tenant_id() AND builtin_key = 'supervisor'`)
	ownerRow(t, tenantA, `INSERT INTO public.user_role_assignments (user_id, role_id, scope_type, department_mode)
		VALUES ($1, $2, 'TENANT', 'FOLLOW_EMPLOYEE') RETURNING id`, manager, supervisor)
	mine := mustCreate(t, s, admin, o, o.input("E-1", "Saya"))

	if _, err := s.Link(ctx, manager, mine.ID, manager); !errors.Is(err, ErrForbidden) {
		t.Errorf("self link with follow grants = %v, want ErrForbidden", err)
	}

	// The same rule for another account, through every write that moves its reach.
	staff := newUser(t, tenantA)
	ownerRow(t, tenantA, `INSERT INTO public.user_role_assignments (user_id, role_id, scope_type, department_mode)
		VALUES ($1, $2, 'TENANT', 'FOLLOW_EMPLOYEE') RETURNING id`, staff, supervisor)
	if _, err := s.Link(ctx, manager, mine.ID, staff); !errors.Is(err, ErrForbidden) {
		t.Errorf("link account with follow grants = %v, want ErrForbidden", err)
	}
	tenantAdmin := newUser(t, tenantA)
	ownerRow(t, tenantA, `INSERT INTO public.user_role_assignments (user_id, role_id, scope_type, department_mode)
		SELECT $1, id, 'TENANT', 'ALL' FROM public.roles
		 WHERE tenant_id = public.current_tenant_id() AND builtin_key = 'tenant_admin' RETURNING id`, tenantAdmin)
	linked, err := s.Link(ctx, tenantAdmin, mine.ID, staff)
	if err != nil {
		t.Fatalf("tenant admin link = %v", err)
	}
	if err := s.Unlink(ctx, manager, mine.ID); !errors.Is(err, ErrForbidden) {
		t.Errorf("unlink = %v, want ErrForbidden", err)
	}
	both := newActor(t, tenantA, authz.MasterdataManage, authz.UserManage)
	moved := o.input("E-1", "Saya")
	moved.DepartmentID = o.dept2
	if _, err := s.Update(ctx, both, mine.ID, linked.Version, moved); !errors.Is(err, ErrForbidden) {
		t.Errorf("move linked employee = %v, want ErrForbidden", err)
	}
	if _, err := s.Update(ctx, tenantAdmin, mine.ID, linked.Version, moved); err != nil {
		t.Errorf("tenant admin move = %v", err)
	}

	off := newUser(t, tenantA)
	ownerRow(t, tenantA, `UPDATE public.users SET status = 'disabled' WHERE id = $1 RETURNING id`, off)
	if _, err := s.Link(ctx, manager, mustCreate(t, s, admin, o, o.input("E-2", "Lain")).ID, off); !errors.Is(err, ErrUserInactive) {
		t.Errorf("link disabled account = %v, want ErrUserInactive", err)
	}
}

// The database keeps the rules for any code path: no delete, no company
// change, no cross-tenant link, and organization records in use stay.
func TestDatabaseGuards(t *testing.T) {
	s, ctx := NewStore(appDB), ctxOf(tenantA)
	admin := newActor(t, tenantA, authz.MasterdataManage)
	o := newOrg(t, tenantA)
	e := mustCreate(t, s, admin, o, o.input("G-1", "Guard"))

	for name, sql := range map[string]string{
		"delete":         `DELETE FROM public.employees WHERE id = $1`,
		"change company": `UPDATE public.employees SET company_id = company_id WHERE id = $1`,
	} {
		err := appDB.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
			_, err := tx.Exec(ctx, sql, e.ID)
			return err
		})
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != "42501" {
			t.Errorf("%s = %v, want permission denied", name, err)
		}
	}

	otherUser := newUser(t, tenantB)
	err := appDB.InTx(ctxOf(tenantB), func(ctx context.Context, tx db.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE public.users SET employee_id = $2 WHERE id = $1`, otherUser, e.ID)
		return err
	})
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.ConstraintName != "users_employee_fk" {
		t.Errorf("cross-tenant link = %v, want users_employee_fk", err)
	}

	orgs := organization.NewStore(appDB)
	if err := orgs.DeleteDepartment(ctx, o.dept); !errors.Is(err, organization.ErrInUse) {
		t.Errorf("delete department with employees = %v, want ErrInUse", err)
	}
	if err := orgs.DeleteSite(ctx, o.site); !errors.Is(err, organization.ErrInUse) {
		t.Errorf("delete site with employees = %v, want ErrInUse", err)
	}
}

// all is the scope of a tenant-wide reader.
func all() authz.Scoped {
	return authz.NewGrants([]authz.Grant{{Permission: authz.MasterdataManage, DataScope: authz.DataScopeAll,
		Scope: authz.Scope{Type: authz.ScopeTenant, DepartmentMode: authz.DeptAll}}}).
		Filter(authz.MasterdataManage, Data("e"))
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
