//go:build integration

// Runs against the docker compose PostgreSQL with .env loaded
// (make test-integration). The store runs as the real app login, so grants
// and RLS are the production ones.
package vendors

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
	}{{&tenantA, "ven-a-" + suffix}, {&tenantB, "ven-b-" + suffix}} {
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
			// roles are seeded with every tenant.
			for _, table := range []string{"vendors", "asset_conditions", "user_role_assignments", "roles"} {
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

func input(name string, roles ...Role) Input {
	if len(roles) == 0 {
		roles = []Role{RoleSupplier}
	}
	return Input{Name: name, Roles: roles, IsActive: true}
}

func create(ctx context.Context, t *testing.T, s *Store, in Input) Vendor {
	t.Helper()
	v, err := s.CreateVendor(ctx, in)
	if err != nil {
		t.Fatalf("create %q: %v", in.Name, err)
	}
	return v
}

func TestCreateReadUpdateDelete(t *testing.T) {
	s, ctx := NewStore(appDB), ctxOf(tenantA)
	in := input("CRUD Lift Jaya", RoleService)
	in.TaxID, in.ContactName, in.ContactPhone, in.ContactEmail = "0123456789012345", "Budi", "021-555", "budi@lift.test"
	v := create(ctx, t, s, in)
	got, err := s.GetVendor(ctx, v.ID)
	if err != nil || got.ContactEmail != in.ContactEmail || got.TaxID != in.TaxID || !slices.Equal(got.Roles, in.Roles) || got.Version != 1 {
		t.Fatalf("get = %+v, %v", got, err)
	}
	if _, err := s.CreateVendor(ctx, input("crud  LIFT jaya")); !errors.Is(err, ErrNameTaken) {
		t.Errorf("same name, other case = %v", err)
	}

	in.Roles, in.IsActive = []Role{RoleSupplier, RoleService}, false
	upd, err := s.UpdateVendor(ctx, v.ID, 1, in)
	if err != nil || upd.Version != 2 || upd.IsActive || len(upd.Roles) != 2 {
		t.Fatalf("update = %+v, %v", upd, err)
	}
	if _, err := s.UpdateVendor(ctx, v.ID, 1, in); !errors.Is(err, ErrVersionConflict) {
		t.Errorf("stale update = %v", err)
	}
	if _, err := s.UpdateVendor(ctx, uuid.New(), 1, in); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown update = %v", err)
	}
	if err := s.DeleteVendor(ctx, v.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteVendor(ctx, v.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete again = %v", err)
	}
}

// Writers that skip Normalize cannot store a second spelling of a name.
func TestNameSpacingConstraint(t *testing.T) {
	for _, name := range []string{" Spaced", "Spaced ", "Two  Spaces"} {
		err := appDB.InTx(ctxOf(tenantA), func(ctx context.Context, tx db.Tx) error {
			_, err := tx.Exec(ctx, `INSERT INTO public.vendors (name, is_supplier) VALUES ($1, true)`, name)
			return err
		})
		if err == nil {
			t.Errorf("%q accepted", name)
		}
	}
}

// The database keeps the rules even for a writer that skips Validate.
func TestConstraints(t *testing.T) {
	s, ctx := NewStore(appDB), ctxOf(tenantA)
	bad := map[string]Input{
		"no role": {Name: "Con A"},
		"tax id":  {Name: "Con B", Roles: []Role{RoleSupplier}, TaxID: "<x>"},
		"phone":   {Name: "Con C", Roles: []Role{RoleSupplier}, ContactPhone: "abc"},
		"name":    {Name: "", Roles: []Role{RoleSupplier}},
	}
	for what, in := range bad {
		if _, err := s.CreateVendor(ctx, in); err == nil {
			t.Errorf("%s accepted", what)
		}
	}
}

func TestTenantIsolation(t *testing.T) {
	s := NewStore(appDB)
	v := create(ctxOf(tenantA), t, s, input("Iso Vendor"))
	other := ctxOf(tenantB)
	if _, err := s.GetVendor(other, v.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("get from other tenant = %v", err)
	}
	if _, err := s.UpdateVendor(other, v.ID, 1, input("Taken Over")); !errors.Is(err, ErrNotFound) {
		t.Errorf("update from other tenant = %v", err)
	}
	if err := s.DeleteVendor(other, v.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete from other tenant = %v", err)
	}
	page, err := s.ListVendors(other, Filter{Query: "Iso"})
	if err != nil || len(page.Items) != 0 {
		t.Errorf("list from other tenant = %+v, %v", page.Items, err)
	}
	// Names are unique per tenant, not across them.
	create(other, t, s, input("Iso Vendor"))
}

func TestListFiltersAndPages(t *testing.T) {
	s, ctx := NewStore(appDB), ctxOf(tenantA)
	create(ctx, t, s, input("page b", RoleService))
	create(ctx, t, s, input("Page A"))
	off := input("PAGE C", RoleSupplier, RoleService)
	off.IsActive = false
	off.ContactName = "Secretname"
	create(ctx, t, s, off)
	create(ctx, t, s, input("100% Other_x"))

	names := func(f Filter) []string {
		t.Helper()
		var out []string
		for {
			p, err := s.ListVendors(ctx, f)
			if err != nil {
				t.Fatal(err)
			}
			for _, v := range p.Items {
				out = append(out, v.Name)
			}
			if p.Next == nil {
				return out
			}
			f.After = *p.Next
		}
	}
	active := true
	cases := []struct {
		f    Filter
		want []string
	}{
		{Filter{Query: "page ", Limit: 1}, []string{"Page A", "page b", "PAGE C"}},
		{Filter{Query: "page ", Role: RoleService}, []string{"page b", "PAGE C"}},
		{Filter{Query: "page ", Active: &active}, []string{"Page A", "page b"}},
		{Filter{Query: "0% other_"}, []string{"100% Other_x"}},
		{Filter{Query: "Secretname"}, nil},
		{Filter{Query: " page   a "}, []string{"Page A"}},
	}
	for _, c := range cases {
		if got := names(c.f); !slices.Equal(got, c.want) {
			t.Errorf("%+v = %q, want %q", c.f, got, c.want)
		}
	}
}

func TestLockForUse(t *testing.T) {
	s, ctx := NewStore(appDB), ctxOf(tenantA)
	v := create(ctx, t, s, input("Lock Vendor", RoleSupplier))
	lock := func(id uuid.UUID, role Role) error {
		return appDB.InTx(ctx, func(ctx context.Context, tx db.Tx) error { return LockForUse(ctx, tx, id, role) })
	}
	if err := lock(v.ID, RoleSupplier); err != nil {
		t.Errorf("supplier = %v", err)
	}
	if err := lock(v.ID, RoleService); !errors.Is(err, ErrWrongRole) {
		t.Errorf("service = %v", err)
	}
	if err := lock(uuid.New(), RoleSupplier); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown = %v", err)
	}
	off := input("Lock Vendor")
	off.IsActive = false
	if _, err := s.UpdateVendor(ctx, v.ID, 1, off); err != nil {
		t.Fatal(err)
	}
	if err := lock(v.ID, RoleSupplier); !errors.Is(err, ErrInactive) {
		t.Errorf("inactive = %v", err)
	}
}

// No table points at vendors yet (#12 is first), so the test makes one. It
// gets RLS in the same transaction: internal/db sweeps every table for it
// while packages run in parallel.
func TestReferencedVendorCannotBeDeleted(t *testing.T) {
	s, ctx := NewStore(appDB), ctxOf(tenantA)
	v := create(ctx, t, s, input("Ref Vendor"))
	table := "vendor_ref_" + fmt.Sprint(time.Now().UnixNano())
	exec := func(sql string, args ...any) {
		t.Helper()
		if err := asOwner(ctx, tenantA, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TABLE public.` + table + ` (tenant_id uuid NOT NULL, vendor_id uuid,
		FOREIGN KEY (tenant_id, vendor_id) REFERENCES public.vendors (tenant_id, id) ON DELETE RESTRICT);
		SELECT public.enable_tenant_rls('public.` + table + `')`)
	defer exec(`DROP TABLE public.` + table)
	exec(`INSERT INTO public.`+table+` VALUES (public.current_tenant_id(), $1)`, v.ID)
	if err := s.DeleteVendor(ctx, v.ID); !errors.Is(err, ErrInUse) {
		t.Errorf("delete referenced = %v", err)
	}
}
