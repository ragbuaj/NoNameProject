//go:build integration

// Runs against the docker compose PostgreSQL with .env loaded:
//
//	make test-integration
//
// The store runs as the real app login (DB_USER), so grants, triggers, and
// RLS are the production ones. Fixtures are written as the owner.
package access

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/config"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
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
	}{{&tenantA, "acc-a-" + suffix}, {&tenantB, "acc-b-" + suffix}} {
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
		if err := deleteTenant(ctx, id); err != nil {
			fmt.Fprintln(os.Stderr, "cleanup:", err)
		}
	}
}

func deleteTenant(ctx context.Context, id tenant.ID) error {
	return asOwner(ctx, id, func(tx pgx.Tx) error {
		if err := dropAudit(ctx, tx); err != nil {
			return err
		}
		for _, sql := range []string{
			`DELETE FROM public.user_role_assignments WHERE tenant_id = public.current_tenant_id()`,
			`DELETE FROM public.roles WHERE tenant_id = public.current_tenant_id()`,
			`DELETE FROM public.users WHERE tenant_id = public.current_tenant_id()`,
			`DELETE FROM public.departments WHERE tenant_id = public.current_tenant_id()`,
		} {
			if _, err := tx.Exec(ctx, sql); err != nil {
				return err
			}
		}
		for {
			tag, err := tx.Exec(ctx, `DELETE FROM public.sites s WHERE s.tenant_id = public.current_tenant_id() AND NOT EXISTS (SELECT 1 FROM public.sites c WHERE c.parent_site_id = s.id)`)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				break
			}
		}
		for _, sql := range []string{`DELETE FROM public.asset_conditions WHERE tenant_id = public.current_tenant_id()`, `DELETE FROM public.companies WHERE tenant_id = public.current_tenant_id()`, `DELETE FROM public.tenants WHERE id = public.current_tenant_id()`} {
			if _, err := tx.Exec(ctx, sql); err != nil {
				return err
			}
		}
		return nil
	})
}

// asOwner runs fn as the table owner with the tenant set.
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

// ownerRow runs one statement returning an id as the owner.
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

func newUser(t *testing.T, id tenant.ID) uuid.UUID {
	t.Helper()
	sub := uuid.NewString()
	return ownerRow(t, id, `INSERT INTO public.users (idp_issuer, idp_subject, email) VALUES ('test', $1, $1) RETURNING id`, sub)
}

func builtin(t *testing.T, id tenant.ID, key string) uuid.UUID {
	t.Helper()
	return ownerRow(t, id, `SELECT id FROM public.roles WHERE tenant_id = public.current_tenant_id() AND builtin_key = $1`, key)
}

// grant assigns a role as the owner (bootstrap: skips the store rules but
// not the CHECK constraints).
func grant(t *testing.T, id tenant.ID, user, role uuid.UUID, sc authz.Scope) uuid.UUID {
	t.Helper()
	return ownerRow(t, id, `
		INSERT INTO public.user_role_assignments
		       (user_id, role_id, scope_type, company_id, site_id, include_descendants, department_mode, department_id)
		VALUES ($1, $2, $3, coalesce($4, (SELECT company_id FROM public.sites WHERE id = $5)), $5, $6, $7, $8) RETURNING id`,
		user, role, string(sc.Type), nullID(sc.CompanyID), nullID(sc.SiteID), sc.IncludeDescendants,
		string(sc.DepartmentMode), nullID(sc.DepartmentID))
}

// org is a small tree: company > kanwil > cabang, plus jakarta, and two
// departments.
type org struct {
	company, kanwil, cabang, jakarta, deptIT, deptFin uuid.UUID
}

func newOrg(t *testing.T, id tenant.ID) org {
	t.Helper()
	code := "C" + uuid.NewString()[:8]
	var o org
	o.company = ownerRow(t, id, `INSERT INTO public.companies (code, name) VALUES ($1, $1) RETURNING id`, code)
	site := func(c string, parent *uuid.UUID) uuid.UUID {
		return ownerRow(t, id, `INSERT INTO public.sites (company_id, parent_site_id, code, name) VALUES ($1, $2, $3, $3) RETURNING id`, o.company, parent, c)
	}
	o.kanwil = site("KANWIL", nil)
	o.cabang = site("CABANG", &o.kanwil)
	o.jakarta = site("JKT", nil)
	o.deptIT = ownerRow(t, id, `INSERT INTO public.departments (company_id, code, name) VALUES ($1, 'IT', 'IT') RETURNING id`, o.company)
	o.deptFin = ownerRow(t, id, `INSERT INTO public.departments (company_id, code, name) VALUES ($1, 'FIN', 'Keuangan') RETURNING id`, o.company)
	return o
}

func tenantWide() authz.Scope {
	return authz.Scope{Type: authz.ScopeTenant, DepartmentMode: authz.DeptAll}
}

func siteScope(site uuid.UUID, desc bool) authz.Scope {
	return authz.Scope{Type: authz.ScopeSite, SiteID: site, IncludeDescendants: desc, DepartmentMode: authz.DeptAll}
}

// newAdmin creates a user holding the built-in Admin Tenant role.
func newAdmin(t *testing.T, id tenant.ID) uuid.UUID {
	t.Helper()
	u := newUser(t, id)
	grant(t, id, u, builtin(t, id, authz.BuiltinTenantAdmin), tenantWide())
	return u
}

func newStore() *Store { return NewStore(appDB, NewResolver(appDB)) }

func constraintOf(err error) string {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		return pg.ConstraintName
	}
	return ""
}

// -------------------------------------------------------------------- tests

func TestCatalogMatchesDatabase(t *testing.T) {
	type row struct {
		code               string
		dataScope, sensitv bool
	}
	var got []row
	err := appDB.InTx(ctxOf(tenantA), func(ctx context.Context, tx db.Tx) error {
		rows, err := tx.Query(ctx, `SELECT code, has_data_scope, is_sensitive FROM public.permissions ORDER BY code COLLATE "C"`)
		if err != nil {
			return err
		}
		got, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
			var x row
			err := r.Scan(&x.code, &x.dataScope, &x.sensitv)
			return x, err
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var want []row
	for _, p := range authz.Catalog {
		want = append(want, row{string(p.Code), p.HasDataScope, p.Sensitive})
	}
	slices.SortFunc(want, func(a, b row) int {
		switch {
		case a.code < b.code:
			return -1
		case a.code > b.code:
			return 1
		}
		return 0
	})
	if !slices.Equal(got, want) {
		t.Fatalf("permissions table and authz.Catalog differ:\n db: %v\n go: %v", got, want)
	}
}

// The built-in roles follow the table in spec 3.9.
func TestBuiltinRolesMatchSpec(t *testing.T) {
	const (
		A = authz.DataScopeAll
		O = authz.DataScopeOwn
	)
	want := map[string]map[authz.Permission]authz.DataScope{
		authz.BuiltinTenantAdmin: {
			authz.AssetRead: A, authz.AssetCostRead: A, authz.AssetManage: A, authz.AssetTransferRequest: A,
			authz.AssetDisposalRequest: A, authz.DamageReportCreate: A, authz.WORead: A, authz.WOCreate: A,
			authz.StockMove: A, authz.StockAdjust: A, authz.StocktakeManage: A, authz.StocktakeCount: A,
			authz.PMManage: A, authz.OrgRead: A, authz.OrgManage: A, authz.MasterdataManage: A,
			authz.LocationManage: A, authz.UserManage: A, authz.RoleManage: A, authz.ApprovalRuleManage: A,
			authz.TenantSettingsManage: A,
		},
		authz.BuiltinSiteManager: {
			authz.AssetRead: A, authz.AssetCostRead: A, authz.AssetManage: A, authz.AssetTransferRequest: A,
			authz.AssetDisposalRequest: A, authz.DamageReportCreate: A, authz.WORead: A, authz.WOCreate: A,
			authz.StockMove: A, authz.StockAdjust: A, authz.StocktakeManage: A, authz.StocktakeCount: A,
			authz.PMManage: A, authz.OrgRead: A, authz.LocationManage: A,
		},
		authz.BuiltinSupervisor: {
			authz.AssetRead: A, authz.AssetCostRead: A, authz.AssetManage: A, authz.AssetTransferRequest: A,
			authz.AssetDisposalRequest: A, authz.DamageReportCreate: A, authz.WORead: A, authz.WOCreate: A,
			authz.WOExecute: A, authz.StocktakeManage: A, authz.StocktakeCount: A, authz.PMManage: A, authz.OrgRead: A,
		},
		authz.BuiltinTechnician: {
			authz.AssetRead: A, authz.DamageReportCreate: A, authz.WORead: O, authz.WOExecute: O, authz.OrgRead: A,
		},
		authz.BuiltinWarehouseClerk: {
			authz.AssetRead: A, authz.DamageReportCreate: A, authz.StockMove: A, authz.StockAdjustRequest: A,
			authz.StocktakeCount: A, authz.OrgRead: A,
		},
		authz.BuiltinStocktakeClerk: {
			authz.AssetRead: A, authz.DamageReportCreate: A, authz.StocktakeCount: A, authz.OrgRead: A,
		},
		authz.BuiltinViewer: {authz.AssetRead: A, authz.DamageReportCreate: A, authz.OrgRead: A},
	}
	roles, err := newStore().ListRoles(ctxOf(tenantA))
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, r := range roles {
		w, ok := want[r.BuiltinKey]
		if !ok {
			continue
		}
		found++
		got := map[authz.Permission]authz.DataScope{}
		for _, p := range r.Permissions {
			got[p.Code] = p.DataScope
		}
		if len(got) != len(w) {
			t.Errorf("%s: %d permissions, want %d: %v", r.BuiltinKey, len(got), len(w), got)
		}
		for code, ds := range w {
			if got[code] != ds {
				t.Errorf("%s: %s = %q, want %q", r.BuiltinKey, code, got[code], ds)
			}
		}
	}
	if found != len(want) {
		t.Fatalf("found %d built-in roles, want %d", found, len(want))
	}
	if roles[0].BuiltinKey != authz.BuiltinTenantAdmin {
		t.Fatalf("built-in roles must come first, got %q", roles[0].Name)
	}
}

func TestBuiltinRolesAreLocked(t *testing.T) {
	ctx := ctxOf(tenantA)
	s := newStore()
	admin := newAdmin(t, tenantA)
	viewer := builtin(t, tenantA, authz.BuiltinViewer)
	technician := builtin(t, tenantA, authz.BuiltinTechnician)

	if _, err := s.UpdateRole(ctx, admin, viewer, 1, RoleInput{Name: "Viewer 2"}); !errors.Is(err, ErrBuiltinLocked) {
		t.Fatalf("UpdateRole(builtin) = %v, want ErrBuiltinLocked", err)
	}
	if err := s.DeleteRole(ctx, admin, viewer); !errors.Is(err, ErrBuiltinLocked) {
		t.Fatalf("DeleteRole(builtin) = %v, want ErrBuiltinLocked", err)
	}

	// The database refuses it too, whatever the code does.
	for _, tc := range []struct {
		name string
		role uuid.UUID
		sql  string
	}{
		{"rename", viewer, `UPDATE public.roles SET name = 'x' WHERE id = $1`},
		{"delete", viewer, `DELETE FROM public.roles WHERE id = $1`},
		{"add permission", viewer, `INSERT INTO public.role_permissions (role_id, permission_code) VALUES ($1, 'asset.manage')`},
		{"drop permission", viewer, `DELETE FROM public.role_permissions WHERE role_id = $1`},
		{"widen permission", technician, `UPDATE public.role_permissions SET data_scope = 'ALL' WHERE role_id = $1`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := appDB.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
				_, err := tx.Exec(ctx, tc.sql, tc.role)
				return err
			})
			if constraintOf(err) != "roles_builtin_locked" {
				t.Fatalf("err = %v, want roles_builtin_locked", err)
			}
		})
	}

	// Duplicating a built-in role gives an editable custom role.
	dup, err := s.DuplicateRole(ctx, admin, viewer, "Viewer plus")
	if err != nil {
		t.Fatal(err)
	}
	if dup.BuiltinKey != "" || len(dup.Permissions) != 3 {
		t.Fatalf("duplicate = %+v, want a custom role with Viewer's 3 permissions", dup)
	}
	in := RoleInput{Name: "Viewer plus", Permissions: append(slices.Clone(dup.Permissions), RolePermission{authz.AssetCostRead, authz.DataScopeAll})}
	if _, err := s.UpdateRole(ctx, admin, dup.ID, dup.Version, in); err != nil {
		t.Fatalf("update duplicate: %v", err)
	}
}

func TestRoleValidation(t *testing.T) {
	ctx := ctxOf(tenantA)
	s := newStore()
	admin := newAdmin(t, tenantA)
	cases := map[string]struct {
		in    RoleInput
		field string
		code  string
	}{
		"own without data scope": {RoleInput{Name: "x1", Permissions: []RolePermission{{authz.StockMove, authz.DataScopeOwn}}}, "permissions.stock.move", "own_not_allowed"},
		"unknown permission":     {RoleInput{Name: "x2", Permissions: []RolePermission{{"rocket.launch", authz.DataScopeAll}}}, "permissions.rocket.launch", "unknown"},
		"duplicate permission":   {RoleInput{Name: "x3", Permissions: []RolePermission{{authz.AssetRead, authz.DataScopeAll}, {authz.AssetRead, authz.DataScopeOwn}}}, "permissions.asset.read", "duplicate"},
		"blank name":             {RoleInput{Name: "  "}, "name", "required"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := s.CreateRole(ctx, admin, tc.in)
			var v *ValidationError
			if !errors.As(err, &v) || v.Fields[tc.field] != tc.code {
				t.Fatalf("err = %v, want %s=%s", err, tc.field, tc.code)
			}
		})
	}

	if _, err := s.CreateRole(ctx, admin, RoleInput{Name: "Teknisi Senior"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateRole(ctx, admin, RoleInput{Name: "teknisi senior"}); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("same name other case = %v, want ErrNameTaken", err)
	}
	// OWN is fine where the permission has a data scope.
	r, err := s.CreateRole(ctx, admin, RoleInput{Name: "Teknisi WO", Permissions: []RolePermission{{authz.WOExecute, authz.DataScopeOwn}}})
	if err != nil || len(r.Permissions) != 1 || r.Permissions[0].DataScope != authz.DataScopeOwn {
		t.Fatalf("CreateRole OWN = %+v, %v", r, err)
	}
	if _, err := s.UpdateRole(ctx, admin, r.ID, r.Version+1, RoleInput{Name: "Teknisi WO"}); !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("stale version = %v, want ErrVersionConflict", err)
	}
}

func TestOnlyRoleManagersWrite(t *testing.T) {
	ctx := ctxOf(tenantA)
	s := newStore()
	o := newOrg(t, tenantA)
	// Manager of the whole kanwil tree, but no role.manage.
	manager := newUser(t, tenantA)
	grant(t, tenantA, manager, builtin(t, tenantA, authz.BuiltinSiteManager), siteScope(o.kanwil, true))
	if _, err := s.CreateRole(ctx, manager, RoleInput{Name: "Nope"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("CreateRole without role.manage = %v, want ErrForbidden", err)
	}
	other := newUser(t, tenantA)
	in := AssignmentInput{UserID: other, RoleID: builtin(t, tenantA, authz.BuiltinViewer), Scope: siteScope(o.cabang, false)}
	if _, err := s.CreateAssignment(ctx, manager, in); !errors.Is(err, ErrForbidden) {
		t.Fatalf("CreateAssignment without role.manage = %v, want ErrForbidden", err)
	}

	// A disabled admin is no admin.
	admin := newAdmin(t, tenantA)
	newAdmin(t, tenantA) // so the tenant keeps an active admin
	ownerExec(t, tenantA, `UPDATE public.users SET status = 'disabled' WHERE id = $1`, admin)
	if _, err := s.CreateRole(ctx, admin, RoleInput{Name: "Disabled admin role"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("CreateRole by disabled admin = %v, want ErrForbidden", err)
	}
}

func TestSensitivePermissionsOnlyTenantWide(t *testing.T) {
	ctx := ctxOf(tenantA)
	s := newStore()
	o := newOrg(t, tenantA)
	admin := newAdmin(t, tenantA)
	user := newUser(t, tenantA)
	adminRole := builtin(t, tenantA, authz.BuiltinTenantAdmin)

	for name, sc := range map[string]authz.Scope{
		"company":        {Type: authz.ScopeCompany, CompanyID: o.company, DepartmentMode: authz.DeptAll},
		"site":           siteScope(o.kanwil, true),
		"tenant in dept": {Type: authz.ScopeTenant, DepartmentMode: authz.DeptFollowEmployee},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := s.CreateAssignment(ctx, admin, AssignmentInput{UserID: user, RoleID: adminRole, Scope: sc})
			if !errors.Is(err, ErrSensitiveScope) {
				t.Fatalf("Admin Tenant @ %s = %v, want ErrSensitiveScope", name, err)
			}
		})
	}

	// A custom role assigned at a site cannot gain a sensitive permission.
	r, err := s.CreateRole(ctx, admin, RoleInput{Name: "Site helper", Permissions: []RolePermission{{authz.AssetRead, authz.DataScopeAll}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateAssignment(ctx, admin, AssignmentInput{UserID: user, RoleID: r.ID, Scope: siteScope(o.cabang, false)}); err != nil {
		t.Fatal(err)
	}
	in := RoleInput{Name: r.Name, Permissions: []RolePermission{{authz.AssetRead, authz.DataScopeAll}, {authz.UserManage, authz.DataScopeAll}}}
	if _, err := s.UpdateRole(ctx, admin, r.ID, r.Version, in); !errors.Is(err, ErrSensitiveScope) {
		t.Fatalf("add sensitive to site-assigned role = %v, want ErrSensitiveScope", err)
	}

	// The database refuses both directions even without the store.
	err = appDB.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO public.role_permissions (role_id, permission_code) VALUES ($1, 'role.manage')`, r.ID)
		return err
	})
	if constraintOf(err) != "sensitive_needs_tenant_scope" {
		t.Fatalf("raw add sensitive = %v, want sensitive_needs_tenant_scope", err)
	}
	err = appDB.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO public.user_role_assignments (user_id, role_id, scope_type, company_id, department_mode)
			VALUES ($1, $2, 'COMPANY', $3, 'ALL')`, user, adminRole, o.company)
		return err
	})
	if constraintOf(err) != "sensitive_needs_tenant_scope" {
		t.Fatalf("raw narrow admin assignment = %v, want sensitive_needs_tenant_scope", err)
	}
}

func TestCannotGrantWhatYouDoNotHold(t *testing.T) {
	ctx := ctxOf(tenantA)
	s := newStore()
	o := newOrg(t, tenantA)
	admin := newAdmin(t, tenantA)

	// A delegated role manager: role.manage tenant-wide, assets only in the
	// kanwil tree, and no cost permission at all.
	mgrRole, err := s.CreateRole(ctx, admin, RoleInput{Name: "Role manager", Permissions: []RolePermission{{authz.RoleManage, authz.DataScopeAll}}})
	if err != nil {
		t.Fatal(err)
	}
	mgr := newUser(t, tenantA)
	if _, err := s.CreateAssignment(ctx, admin, AssignmentInput{UserID: mgr, RoleID: mgrRole.ID, Scope: tenantWide()}); err != nil {
		t.Fatal(err)
	}
	reader, err := s.CreateRole(ctx, admin, RoleInput{Name: "Reader", Permissions: []RolePermission{{authz.AssetRead, authz.DataScopeAll}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateAssignment(ctx, admin, AssignmentInput{UserID: mgr, RoleID: reader.ID, Scope: siteScope(o.kanwil, true)}); err != nil {
		t.Fatal(err)
	}

	// Role definitions need the permission tenant-wide.
	_, err = s.CreateRole(ctx, mgr, RoleInput{Name: "Cost", Permissions: []RolePermission{{authz.AssetCostRead, authz.DataScopeAll}}})
	var esc *EscalationError
	if !errors.As(err, &esc) || !slices.Equal(esc.Permissions, []authz.Permission{authz.AssetCostRead}) {
		t.Fatalf("CreateRole with unheld permission = %v, want escalation on asset.cost.read", err)
	}
	if _, err := s.DuplicateRole(ctx, mgr, builtin(t, tenantA, authz.BuiltinSupervisor), "Supervisor copy"); !errors.Is(err, ErrEscalation) {
		t.Fatalf("DuplicateRole of a wider role = %v, want ErrEscalation", err)
	}

	// Assignments: Reader inside the kanwil tree is fine, outside is not.
	target := newUser(t, tenantA)
	if _, err := s.CreateAssignment(ctx, mgr, AssignmentInput{UserID: target, RoleID: reader.ID, Scope: siteScope(o.cabang, true)}); err != nil {
		t.Fatalf("assign inside own scope: %v", err)
	}
	if _, err := s.CreateAssignment(ctx, mgr, AssignmentInput{UserID: target, RoleID: reader.ID, Scope: siteScope(o.jakarta, false)}); !errors.Is(err, ErrEscalation) {
		t.Fatalf("assign outside own scope = %v, want ErrEscalation", err)
	}
	company := authz.Scope{Type: authz.ScopeCompany, CompanyID: o.company, DepartmentMode: authz.DeptAll}
	if _, err := s.CreateAssignment(ctx, mgr, AssignmentInput{UserID: target, RoleID: reader.ID, Scope: company}); !errors.Is(err, ErrEscalation) {
		t.Fatalf("assign whole company = %v, want ErrEscalation", err)
	}

	// Revoking is checked like granting: the manager cannot remove an
	// admin's assignment.
	adminAssignments, err := s.ListAssignments(ctx, &admin)
	if err != nil || len(adminAssignments) != 1 {
		t.Fatalf("admin assignments = %v, %v", adminAssignments, err)
	}
	if err := s.DeleteAssignment(ctx, mgr, adminAssignments[0].ID); !errors.Is(err, ErrEscalation) {
		t.Fatalf("revoke admin by narrower manager = %v, want ErrEscalation", err)
	}

	// Admin Tenant may assign Teknisi although it has no wo.execute.
	if _, err := s.CreateAssignment(ctx, admin, AssignmentInput{UserID: target, RoleID: builtin(t, tenantA, authz.BuiltinTechnician), Scope: siteScope(o.jakarta, false)}); err != nil {
		t.Fatalf("admin assigns Teknisi: %v", err)
	}
}

func TestAtLeastOneActiveAdmin(t *testing.T) {
	// A fresh tenant, so "the only admin" really is the only one.
	ctx := context.Background()
	id := tenant.MustParse(uuid.NewString())
	if err := asOwner(ctx, id, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO public.tenants (id, slug, name) VALUES ($1, $2, $2)`, id.String(), "acc-admin-"+id.String()[:8])
		return err
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = deleteTenant(context.Background(), id) })

	tctx := ctxOf(id)
	s := newStore()
	only := newAdmin(t, id)
	list, err := s.ListAssignments(tctx, &only)
	if err != nil || len(list) != 1 {
		t.Fatalf("assignments = %v, %v", list, err)
	}
	if err := s.DeleteAssignment(tctx, only, list[0].ID); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("delete the only admin = %v, want ErrLastAdmin", err)
	}

	// The database refuses it too: deleting the row or disabling the user.
	err = appDB.InTx(tctx, func(ctx context.Context, tx db.Tx) error {
		_, err := tx.Exec(ctx, `DELETE FROM public.user_role_assignments WHERE id = $1`, list[0].ID)
		return err
	})
	if constraintOf(err) != "tenant_needs_admin" {
		t.Fatalf("raw delete of last admin = %v, want tenant_needs_admin", err)
	}
	err = appDB.InTx(tctx, func(ctx context.Context, tx db.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE public.users SET status = 'disabled' WHERE id = $1`, only)
		return err
	})
	if constraintOf(err) != "tenant_needs_admin" {
		t.Fatalf("disable last admin = %v, want tenant_needs_admin", err)
	}

	// With a second admin, the first may go, also by its own hand.
	second := newUser(t, id)
	if _, err := s.CreateAssignment(tctx, only, AssignmentInput{UserID: second, RoleID: builtin(t, id, authz.BuiltinTenantAdmin), Scope: tenantWide()}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteAssignment(tctx, only, list[0].ID); err != nil {
		t.Fatalf("delete one of two admins: %v", err)
	}
	// Disabling a user who is no admin is unaffected.
	err = appDB.InTx(tctx, func(ctx context.Context, tx db.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE public.users SET status = 'disabled' WHERE id = $1`, only)
		return err
	})
	if err != nil {
		t.Fatalf("disable non-admin: %v", err)
	}
}

func TestRoleInUseCannotBeDeleted(t *testing.T) {
	ctx := ctxOf(tenantA)
	s := newStore()
	o := newOrg(t, tenantA)
	admin := newAdmin(t, tenantA)
	r, err := s.CreateRole(ctx, admin, RoleInput{Name: "Used role", Permissions: []RolePermission{{authz.AssetRead, authz.DataScopeAll}}})
	if err != nil {
		t.Fatal(err)
	}
	user := newUser(t, tenantA)
	a, err := s.CreateAssignment(ctx, admin, AssignmentInput{UserID: user, RoleID: r.ID, Scope: siteScope(o.cabang, false)})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.GetRole(ctx, r.ID)
	if err != nil || got.AssignedUsers != 1 {
		t.Fatalf("assigned users = %d (%v), want 1", got.AssignedUsers, err)
	}
	if err := s.DeleteRole(ctx, admin, r.ID); !errors.Is(err, ErrInUse) {
		t.Fatalf("delete used role = %v, want ErrInUse", err)
	}
	// The site is in use too.
	err = asOwner(context.Background(), tenantA, func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), `DELETE FROM public.sites WHERE id = $1`, o.cabang)
		return err
	})
	if constraintOf(err) != "ura_site_fk" {
		t.Fatalf("delete assigned site = %v, want ura_site_fk", err)
	}
	if err := s.DeleteAssignment(ctx, admin, a.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteRole(ctx, admin, r.ID); err != nil {
		t.Fatalf("delete unused role: %v", err)
	}
	if _, err := s.GetRole(ctx, r.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted role = %v, want ErrNotFound", err)
	}
}

func TestAssignmentValidation(t *testing.T) {
	ctx := ctxOf(tenantA)
	s := newStore()
	o := newOrg(t, tenantA)
	other := newOrg(t, tenantA)
	admin := newAdmin(t, tenantA)
	user := newUser(t, tenantA)
	viewer := builtin(t, tenantA, authz.BuiltinViewer)

	cases := map[string]struct {
		in    AssignmentInput
		field string
	}{
		"unknown user":                {AssignmentInput{UserID: uuid.New(), RoleID: viewer, Scope: siteScope(o.cabang, false)}, "user_id"},
		"unknown role":                {AssignmentInput{UserID: user, RoleID: uuid.New(), Scope: siteScope(o.cabang, false)}, "role_id"},
		"unknown site":                {AssignmentInput{UserID: user, RoleID: viewer, Scope: siteScope(uuid.New(), false)}, "scope_id"},
		"department of other company": {AssignmentInput{UserID: user, RoleID: viewer, Scope: authz.Scope{Type: authz.ScopeSite, SiteID: o.cabang, DepartmentMode: authz.DeptFixed, DepartmentID: other.deptIT}}, "department_id"},
		"fixed at tenant":             {AssignmentInput{UserID: user, RoleID: viewer, Scope: authz.Scope{Type: authz.ScopeTenant, DepartmentMode: authz.DeptFixed, DepartmentID: o.deptIT}}, "department_id"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := s.CreateAssignment(ctx, admin, tc.in)
			var v *ValidationError
			if !errors.As(err, &v) || v.Fields[tc.field] == "" {
				t.Fatalf("err = %v, want a problem on %s", err, tc.field)
			}
		})
	}

	// FOLLOW_EMPLOYEE is stored as is (applied in #10 once employees exist).
	sc := authz.Scope{Type: authz.ScopeSite, SiteID: o.cabang, DepartmentMode: authz.DeptFollowEmployee}
	a, err := s.CreateAssignment(ctx, admin, AssignmentInput{UserID: user, RoleID: viewer, Scope: sc})
	if err != nil {
		t.Fatal(err)
	}
	if a.Scope.CompanyID != o.company || a.Scope.DepartmentMode != authz.DeptFollowEmployee {
		t.Fatalf("assignment scope = %+v, want the site's company and FOLLOW_EMPLOYEE", a.Scope)
	}
	if _, err := s.CreateAssignment(ctx, admin, AssignmentInput{UserID: user, RoleID: viewer, Scope: sc}); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("same assignment twice = %v, want ErrDuplicate", err)
	}
	fixed := authz.Scope{Type: authz.ScopeCompany, CompanyID: o.company, DepartmentMode: authz.DeptFixed, DepartmentID: o.deptIT}
	if _, err := s.CreateAssignment(ctx, admin, AssignmentInput{UserID: user, RoleID: viewer, Scope: fixed}); err != nil {
		t.Fatalf("company + fixed department: %v", err)
	}
}

// The resolver answers "what may this user do at site X", follows
// site_paths for "with descendants", and keeps assignments apart.
func TestGrantsFollowSiteTree(t *testing.T) {
	ctx := ctxOf(tenantA)
	s := newStore()
	o := newOrg(t, tenantA)
	admin := newAdmin(t, tenantA)
	hendra := newUser(t, tenantA)
	if _, err := s.CreateAssignment(ctx, admin, AssignmentInput{UserID: hendra, RoleID: builtin(t, tenantA, authz.BuiltinSiteManager), Scope: siteScope(o.kanwil, true)}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateAssignment(ctx, admin, AssignmentInput{UserID: hendra, RoleID: builtin(t, tenantA, authz.BuiltinViewer),
		Scope: authz.Scope{Type: authz.ScopeCompany, CompanyID: o.company, DepartmentMode: authz.DeptFixed, DepartmentID: o.deptIT}}); err != nil {
		t.Fatal(err)
	}

	res := NewResolver(appDB)
	g, err := res.Grants(ctx, hendra)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.AtSite(authz.WOCreate, o.cabang)) != 1 {
		t.Fatal("manager of kanwil with descendants must create WO at cabang")
	}
	if len(g.AtSite(authz.WOCreate, o.jakarta)) != 0 {
		t.Fatal("manager of kanwil must not create WO at jakarta")
	}
	atJkt := g.AtSite(authz.AssetRead, o.jakarta)
	if len(atJkt) != 1 || atJkt[0].Scope.DepartmentMode != authz.DeptFixed || atJkt[0].Scope.DepartmentID != o.deptIT {
		t.Fatalf("asset.read at jakarta = %+v, want only the IT-filtered Viewer grant", atJkt)
	}
	if g.HasTenantWide(authz.RoleManage, authz.DataScopeAll) {
		t.Fatal("site manager must not manage roles")
	}

	// A branch added under the tree later is covered after a reload.
	newBranch := ownerRow(t, tenantA, `INSERT INTO public.sites (company_id, parent_site_id, code, name) VALUES ($1, $2, 'NEW', 'New') RETURNING id`, o.company, o.cabang)
	var fresh authz.Grants
	if err := appDB.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var err error
		fresh, err = LoadGrants(ctx, tx, hendra)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(fresh.AtSite(authz.WOCreate, newBranch)) != 1 {
		t.Fatal("a new descendant site must be covered by a 'with descendants' assignment")
	}

	// Another tenant sees none of it.
	gB, err := res.Grants(ctxOf(tenantB), hendra)
	if err != nil {
		t.Fatal(err)
	}
	if len(gB.All()) != 0 {
		t.Fatalf("tenant B sees %d grants of a tenant A user", len(gB.All()))
	}
	rolesB, err := s.ListRoles(ctxOf(tenantB))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rolesB {
		if r.BuiltinKey == "" {
			t.Fatalf("tenant B sees custom role %q", r.Name)
		}
	}
}

func TestResolverCacheInvalidation(t *testing.T) {
	ctx := ctxOf(tenantA)
	res := NewResolver(appDB)
	s := NewStore(appDB, res)
	o := newOrg(t, tenantA)
	admin := newAdmin(t, tenantA)
	user := newUser(t, tenantA)

	g, err := res.Grants(ctx, user)
	if err != nil || g.Has(authz.AssetRead) {
		t.Fatalf("new user grants = %v, %v; want none", g.All(), err)
	}
	a, err := s.CreateAssignment(ctx, admin, AssignmentInput{UserID: user, RoleID: builtin(t, tenantA, authz.BuiltinViewer), Scope: siteScope(o.cabang, false)})
	if err != nil {
		t.Fatal(err)
	}
	if g, _ = res.Grants(ctx, user); !g.Has(authz.AssetRead) {
		t.Fatal("a write through the store must invalidate the cache")
	}

	// A change that bypasses the store shows up once the entry expires.
	ownerExec(t, tenantA, `DELETE FROM public.user_role_assignments WHERE id = $1`, a.ID)
	if g, _ = res.Grants(ctx, user); !g.Has(authz.AssetRead) {
		t.Fatal("expected the cached grants before expiry")
	}
	res.now = func() time.Time { return time.Now().Add(CacheTTL + time.Second) }
	if g, _ = res.Grants(ctx, user); g.Has(authz.AssetRead) {
		t.Fatal("an expired cache entry must be reloaded")
	}
}

// Findings of the #9 security review.
func TestReviewHardening(t *testing.T) {
	ctx := ctxOf(tenantA)
	s := newStore()
	admin := newAdmin(t, tenantA)
	adminRole := builtin(t, tenantA, authz.BuiltinTenantAdmin)

	// A duplicate of Admin Tenant holds every permission tenant-wide, but
	// may not hand out (or take away) the built-in Admin role itself.
	dup, err := s.DuplicateRole(ctx, admin, adminRole, "Admin salinan "+uuid.NewString()[:6])
	if err != nil {
		t.Fatal(err)
	}
	m := newUser(t, tenantA)
	if _, err := s.CreateAssignment(ctx, admin, AssignmentInput{UserID: m, RoleID: dup.ID, Scope: tenantWide()}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateAssignment(ctx, m, AssignmentInput{UserID: m, RoleID: adminRole, Scope: tenantWide()}); !errors.Is(err, ErrEscalation) {
		t.Fatalf("duplicate-admin self-promotes = %v, want ErrEscalation", err)
	}
	own, err := s.ListAssignments(ctx, &admin)
	if err != nil || len(own) != 1 {
		t.Fatalf("admin assignments = %v, %v", own, err)
	}
	if err := s.DeleteAssignment(ctx, m, own[0].ID); !errors.Is(err, ErrEscalation) {
		t.Fatalf("duplicate-admin revokes real admin = %v, want ErrEscalation", err)
	}

	// A narrower role manager: role.manage plus asset.read OWN, tenant-wide.
	mgrRole, err := s.CreateRole(ctx, admin, RoleInput{Name: "Mgr " + uuid.NewString()[:6], Permissions: []RolePermission{
		{authz.RoleManage, authz.DataScopeAll}, {authz.AssetRead, authz.DataScopeOwn}}})
	if err != nil {
		t.Fatal(err)
	}
	mgr := newUser(t, tenantA)
	if _, err := s.CreateAssignment(ctx, admin, AssignmentInput{UserID: mgr, RoleID: mgrRole.ID, Scope: tenantWide()}); err != nil {
		t.Fatal(err)
	}
	// Deleting a role is checked like removing its permissions.
	approvals, err := s.CreateRole(ctx, admin, RoleInput{Name: "Approvals " + uuid.NewString()[:6], Permissions: []RolePermission{{authz.ApprovalRuleManage, authz.DataScopeAll}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteRole(ctx, mgr, approvals.ID); !errors.Is(err, ErrEscalation) {
		t.Fatalf("narrow manager deletes wider role = %v, want ErrEscalation", err)
	}
	// Narrowing ALL to OWN changes a permission the manager holds only as OWN.
	reader, err := s.CreateRole(ctx, admin, RoleInput{Name: "Reader " + uuid.NewString()[:6], Permissions: []RolePermission{{authz.AssetRead, authz.DataScopeAll}}})
	if err != nil {
		t.Fatal(err)
	}
	in := RoleInput{Name: reader.Name, Permissions: []RolePermission{{authz.AssetRead, authz.DataScopeOwn}}}
	if _, err := s.UpdateRole(ctx, mgr, reader.ID, reader.Version, in); !errors.Is(err, ErrEscalation) {
		t.Fatalf("ALL->OWN by an OWN holder = %v, want ErrEscalation", err)
	}

	// Invisible characters would let a role pass for another.
	_, err = s.CreateRole(ctx, admin, RoleInput{Name: "Admin Tenant\u200b"})
	var v *ValidationError
	if !errors.As(err, &v) || v.Fields["name"] != "invalid_characters" {
		t.Fatalf("zero-width name = %v, want invalid_characters", err)
	}

	// The app cannot take another tenant's authorization lock.
	err = appDB.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		_, err := tx.Exec(ctx, `SELECT public.lock_tenant_authz($1)`, tenantB.String())
		return err
	})
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != "42501" {
		t.Fatalf("lock other tenant = %v, want insufficient_privilege", err)
	}
}

func TestGrantTenantAdmin(t *testing.T) {
	tid := uuid.MustParse(tenantA.String())
	disabled := newUser(t, tenantA)
	ownerExec(t, tenantA, `UPDATE public.users SET status = 'disabled' WHERE id = $1`, disabled)
	if err := db.GrantTenantAdmin(context.Background(), ownerURL, tid, disabled); !errors.Is(err, db.ErrBootstrapTarget) {
		t.Fatalf("grant to disabled user = %v, want ErrBootstrapTarget", err)
	}
	if err := db.GrantTenantAdmin(context.Background(), ownerURL, uuid.MustParse(tenantB.String()), newUser(t, tenantA)); !errors.Is(err, db.ErrBootstrapTarget) {
		t.Fatalf("grant across tenants = %v, want ErrBootstrapTarget", err)
	}
	u := newUser(t, tenantA)
	for range 2 { // idempotent
		if err := db.GrantTenantAdmin(context.Background(), ownerURL, tid, u); err != nil {
			t.Fatal(err)
		}
	}
	g, err := NewResolver(appDB).Grants(ctxOf(tenantA), u)
	if err != nil || !g.IsTenantAdmin() {
		t.Fatalf("granted user admin = %v (%v), want true", g.IsTenantAdmin(), err)
	}
	list, err := newStore().ListAssignments(ctxOf(tenantA), &u)
	if err != nil || len(list) != 1 {
		t.Fatalf("assignments after two grants = %d (%v), want 1", len(list), err)
	}
	// One change, one audit row, by the platform (no actor); the second,
	// idempotent grant changed nothing and wrote nothing.
	var n int
	err = appDB.InTx(ctxOf(tenantA), func(ctx context.Context, tx db.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM public.audit_log
			WHERE action = 'role_assignment.created' AND actor_user_id IS NULL AND data->>'user_id' = $1`, u.String()).Scan(&n)
	})
	if err != nil || n != 1 {
		t.Errorf("bootstrap audit rows = %d (%v), want 1", n, err)
	}
}

func TestRoleChangesAreAudited(t *testing.T) {
	s := newStore()
	admin := newUser(t, tenantA)
	if err := db.GrantTenantAdmin(context.Background(), ownerURL, uuid.MustParse(tenantA.String()), admin); err != nil {
		t.Fatal(err)
	}
	ctx := ctxOf(tenantA)
	r, err := s.CreateRole(ctx, admin, RoleInput{Name: "Diaudit " + uuid.NewString()[:6]})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateRole(ctx, admin, r.ID, r.Version, RoleInput{Name: r.Name + "!"}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteRole(ctx, admin, r.ID); err != nil {
		t.Fatal(err)
	}
	var actions []string
	err = appDB.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		rows, err := tx.Query(ctx, `SELECT action FROM public.audit_log
			WHERE entity_type = 'role' AND entity_id = $1 AND actor_user_id = $2 ORDER BY occurred_at, id`, r.ID, admin)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var a string
			if err := rows.Scan(&a); err != nil {
				return err
			}
			actions = append(actions, a)
		}
		return rows.Err()
	})
	if err != nil || !slices.Equal(actions, []string{"role.created", "role.updated", "role.deleted"}) {
		t.Errorf("role audit = %v (%v)", actions, err)
	}

	// A refused change leaves nothing behind.
	if _, err := s.UpdateRole(ctx, admin, r.ID, 1, RoleInput{Name: "Hilang"}); err == nil {
		t.Fatal("updating a deleted role worked")
	}
	var after int
	_ = appDB.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM public.audit_log WHERE entity_id = $1`, r.ID).Scan(&after)
	})
	if after != 3 {
		t.Errorf("audit rows for the role = %d, want 3", after)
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
