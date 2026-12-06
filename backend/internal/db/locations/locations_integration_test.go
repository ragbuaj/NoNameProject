//go:build integration

// Runs against the docker compose PostgreSQL with .env loaded
// (make test-integration). The store runs as the real app login, so the tree
// rules are checked with the production grants, triggers, and RLS.
package locations

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"sync"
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
	}{{&tenantA, "loc-a-" + suffix}, {&tenantB, "loc-b-" + suffix}} {
		*t.id = tenant.MustParse(uuid.NewString())
		if err := asOwner(ctx, *t.id, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `INSERT INTO public.tenants (id, slug, name, status) VALUES ($1, $2, $2, 'active')`, t.id.String(), t.slug)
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
			// Leaves first: the parent key refuses to delete a parent.
			for {
				tag, err := tx.Exec(ctx, `
					DELETE FROM public.locations l
					 WHERE l.tenant_id = public.current_tenant_id()
					   AND NOT EXISTS (SELECT 1 FROM public.locations c WHERE c.parent_location_id = l.id)`)
				if err != nil {
					return err
				}
				if tag.RowsAffected() == 0 {
					break
				}
			}
			for _, sql := range []string{
				`DELETE FROM public.sites WHERE tenant_id = public.current_tenant_id()`,
				`DELETE FROM public.asset_conditions WHERE tenant_id = public.current_tenant_id()`,
				`DELETE FROM public.companies WHERE tenant_id = public.current_tenant_id()`,
				`DELETE FROM public.roles WHERE tenant_id = public.current_tenant_id()`,
				`DELETE FROM public.tenants WHERE id = public.current_tenant_id()`,
			} {
				if _, err := tx.Exec(ctx, sql); err != nil {
					return err
				}
			}
			return nil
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

func grant(scope authz.Scope, t authz.DataType, sites ...uuid.UUID) authz.Scoped {
	const p = authz.OrgRead
	return authz.NewGrants([]authz.Grant{{Permission: p, DataScope: authz.DataScopeAll, Scope: scope, Sites: sites}}).Filter(p, t)
}

func all(t authz.DataType) authz.Scoped {
	return grant(authz.Scope{Type: authz.ScopeTenant, DepartmentMode: authz.DeptAll}, t)
}

// newSite creates a company with one site in tenant ctx.
func newSite(t *testing.T, ctx context.Context) organization.Site {
	t.Helper()
	org := organization.NewStore(appDB)
	co, err := org.CreateCompany(ctx, organization.CompanyInput{Code: "PT-" + uuid.NewString()[:8], Name: "PT Test", IsActive: true})
	if err != nil {
		t.Fatalf("create company: %v", err)
	}
	site, err := org.CreateSite(ctx, co.ID, organization.SiteInput{Code: "KP", Name: "Kantor Pusat", IsActive: true})
	if err != nil {
		t.Fatalf("create site: %v", err)
	}
	return site
}

func input(code, typ string, parent *Location) Input {
	in := Input{Type: typ, Code: code, Name: "Lokasi " + code, IsActive: true}
	if parent != nil {
		in.ParentLocationID = &parent.ID
	}
	return in
}

func mustCreate(t *testing.T, s *Store, ctx context.Context, site uuid.UUID, in Input) Location {
	t.Helper()
	l, err := s.CreateLocation(ctx, site, in)
	if err != nil {
		t.Fatalf("create %s: %v", in.Code, err)
	}
	return l
}

func get(t *testing.T, s *Store, ctx context.Context, id uuid.UUID) Location {
	t.Helper()
	l, err := s.GetLocation(ctx, all(Data), id)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	return l
}

// change re-reads the location so the version is current, then applies edit.
func change(s *Store, ctx context.Context, id uuid.UUID, edit func(*Input)) (Location, error) {
	cur, err := s.GetLocation(ctx, all(Data), id)
	if err != nil {
		return Location{}, err
	}
	in := Input{ParentLocationID: cur.ParentLocationID, Type: cur.Type, Code: cur.Code, Name: cur.Name, IsActive: cur.IsActive}
	edit(&in)
	return s.UpdateLocation(ctx, id, cur.Version, in)
}

func move(s *Store, ctx context.Context, id uuid.UUID, parent *uuid.UUID) (Location, error) {
	return change(s, ctx, id, func(in *Input) { in.ParentLocationID = parent })
}

// wantWarehouse checks which warehouse each location belongs to (nil: none).
func wantWarehouse(t *testing.T, s *Store, ctx context.Context, want *Location, locs ...Location) {
	t.Helper()
	for _, l := range locs {
		got := get(t, s, ctx, l.ID).WarehouseID
		switch {
		case want == nil && got != nil:
			t.Errorf("%s: warehouse = %v, want none", l.Code, *got)
		case want != nil && (got == nil || *got != want.ID):
			t.Errorf("%s: warehouse = %v, want %s", l.Code, got, want.Code)
		}
	}
}

// "is this a warehouse or below one" follows creates, moves and type changes.
func TestWarehouseFollowsTree(t *testing.T) {
	s, ctx := NewStore(appDB), ctxOf(tenantA)
	site := newSite(t, ctx)
	building := mustCreate(t, s, ctx, site.ID, input("GD", TypeBuilding, nil))
	store := mustCreate(t, s, ctx, site.ID, input("GDG", TypeWarehouse, &building))
	rack := mustCreate(t, s, ctx, site.ID, input("RAK", TypeArea, &store))
	bin := mustCreate(t, s, ctx, site.ID, input("BIN", TypeArea, &rack))

	wantWarehouse(t, s, ctx, nil, building)
	wantWarehouse(t, s, ctx, &store, store, rack, bin)

	// Out of the warehouse and back.
	if _, err := move(s, ctx, rack.ID, &building.ID); err != nil {
		t.Fatalf("move out: %v", err)
	}
	wantWarehouse(t, s, ctx, nil, rack, bin)
	if _, err := move(s, ctx, rack.ID, &store.ID); err != nil {
		t.Fatalf("move in: %v", err)
	}
	wantWarehouse(t, s, ctx, &store, rack, bin)

	// The building becomes a warehouse: the nested one keeps its own.
	if _, err := change(s, ctx, building.ID, func(in *Input) { in.Type = TypeWarehouse }); err != nil {
		t.Fatalf("to warehouse: %v", err)
	}
	wantWarehouse(t, s, ctx, &building, building)
	wantWarehouse(t, s, ctx, &store, store, rack, bin)

	// The nested warehouse stops being one: its subtree joins the outer one.
	if _, err := change(s, ctx, store.ID, func(in *Input) { in.Type = TypeRoom }); err != nil {
		t.Fatalf("to room: %v", err)
	}
	wantWarehouse(t, s, ctx, &building, store, rack, bin)
	if _, err := change(s, ctx, building.ID, func(in *Input) { in.Type = TypeBuilding }); err != nil {
		t.Fatalf("back to building: %v", err)
	}
	wantWarehouse(t, s, ctx, nil, building, store, rack, bin)

	// A rename does not touch the children.
	before := get(t, s, ctx, rack.ID)
	if _, err := change(s, ctx, store.ID, func(in *Input) { in.Name = "Baru" }); err != nil {
		t.Fatalf("rename: %v", err)
	}
	if after := get(t, s, ctx, rack.ID); after.Version != before.Version {
		t.Errorf("rename of the parent bumped the child version to %d", after.Version)
	}
}

// A direct write to the derived column cannot make it wrong.
func TestWarehouseColumnCannotBeForged(t *testing.T) {
	s, ctx := NewStore(appDB), ctxOf(tenantA)
	site := newSite(t, ctx)
	room := mustCreate(t, s, ctx, site.ID, input("R", TypeRoom, nil))
	other := mustCreate(t, s, ctx, site.ID, input("G", TypeWarehouse, nil))

	err := appDB.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE public.locations SET warehouse_location_id = $2 WHERE id = $1`, room.ID, other.ID)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	wantWarehouse(t, s, ctx, nil, room)
}

// An owner statement that lists a child before its parent still ends up with
// the right warehouse.
func TestWarehouseWhenChildInsertedFirst(t *testing.T) {
	s, ctx := NewStore(appDB), ctxOf(tenantA)
	site := newSite(t, ctx)
	store, rack := uuid.New(), uuid.New()
	err := asOwner(context.Background(), tenantA, func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), `
			INSERT INTO public.locations (id, company_id, site_id, parent_location_id, type, code, name)
			VALUES ($1, $3, $4, $2, 'AREA', 'RAK', 'Rak'), ($2, $3, $4, NULL, 'GUDANG', 'GDG', 'Gudang')`,
			rack, store, site.CompanyID, site.ID)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	wantWarehouse(t, s, ctx, &Location{ID: store, Code: "GDG"}, Location{ID: rack, Code: "RAK"})
}

func TestParentRules(t *testing.T) {
	s, ctx := NewStore(appDB), ctxOf(tenantA)
	site, elsewhere := newSite(t, ctx), newSite(t, ctx)
	a := mustCreate(t, s, ctx, site.ID, input("A", TypeBuilding, nil))
	b := mustCreate(t, s, ctx, site.ID, input("B", TypeFloor, &a))
	c := mustCreate(t, s, ctx, site.ID, input("C", TypeRoom, &b))
	foreign := mustCreate(t, s, ctx, elsewhere.ID, input("X", TypeBuilding, nil))

	if _, err := s.CreateLocation(ctx, site.ID, input("D", TypeRoom, &foreign)); !errors.Is(err, ErrInvalidParent) {
		t.Errorf("parent in another site: %v", err)
	}
	if _, err := move(s, ctx, b.ID, &foreign.ID); !errors.Is(err, ErrInvalidParent) {
		t.Errorf("move to another site: %v", err)
	}
	for name, parent := range map[string]uuid.UUID{"itself": a.ID, "child": b.ID, "grandchild": c.ID} {
		if _, err := move(s, ctx, a.ID, &parent); !errors.Is(err, ErrCycle) {
			t.Errorf("move under %s: %v, want ErrCycle", name, err)
		}
	}
	if _, err := s.CreateLocation(ctx, uuid.New(), input("D", TypeRoom, nil)); !errors.Is(err, ErrSiteNotFound) {
		t.Errorf("unknown site: %v", err)
	}
	if _, err := s.CreateLocation(ctx, site.ID, input("A", TypeRoom, nil)); !errors.Is(err, ErrCodeTaken) {
		t.Errorf("code twice in a site: %v", err)
	}
	if _, err := s.CreateLocation(ctx, elsewhere.ID, input("A", TypeRoom, nil)); err != nil {
		t.Errorf("same code in another site: %v", err)
	}
	if _, err := s.UpdateLocation(ctx, a.ID, a.Version+1, input("A", TypeBuilding, nil)); !errors.Is(err, ErrVersionConflict) {
		t.Errorf("stale version: %v", err)
	}
	if _, err := s.UpdateLocation(ctx, uuid.New(), 1, input("Z", TypeBuilding, nil)); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown id: %v", err)
	}
}

// A warehouse that stops being one while moving under its own child is still
// reported as a cycle.
func TestCycleWithTypeChange(t *testing.T) {
	s, ctx := NewStore(appDB), ctxOf(tenantA)
	site := newSite(t, ctx)
	store := mustCreate(t, s, ctx, site.ID, input("G", TypeWarehouse, nil))
	rack := mustCreate(t, s, ctx, site.ID, input("R", TypeArea, &store))
	_, err := change(s, ctx, store.ID, func(in *Input) { in.Type, in.ParentLocationID = TypeRoom, &rack.ID })
	if !errors.Is(err, ErrCycle) {
		t.Fatalf("err = %v, want ErrCycle", err)
	}
}

func TestDepthLimit(t *testing.T) {
	s, ctx := NewStore(appDB), ctxOf(tenantA)
	site := newSite(t, ctx)
	chain := []Location{mustCreate(t, s, ctx, site.ID, input("L1", TypeWarehouse, nil))}
	for i := 2; i <= 16; i++ {
		chain = append(chain, mustCreate(t, s, ctx, site.ID, input(fmt.Sprint("L", i), TypeArea, &chain[len(chain)-1])))
	}
	if _, err := s.CreateLocation(ctx, site.ID, input("L17", TypeArea, &chain[15])); !errors.Is(err, ErrTooDeep) {
		t.Errorf("17th level: %v", err)
	}
	// A two level subtree does not fit under level 15.
	top := mustCreate(t, s, ctx, site.ID, input("T", TypeArea, nil))
	mustCreate(t, s, ctx, site.ID, input("T2", TypeArea, &top))
	if _, err := move(s, ctx, top.ID, &chain[14].ID); !errors.Is(err, ErrTooDeep) {
		t.Errorf("move past the limit: %v", err)
	}
	if _, err := move(s, ctx, top.ID, &chain[13].ID); err != nil {
		t.Errorf("move up to the limit: %v", err)
	}
	// The cascade reaches the bottom of the deepest tree allowed.
	if _, err := change(s, ctx, chain[0].ID, func(in *Input) { in.Type = TypeBuilding }); err != nil {
		t.Fatalf("type change at the top: %v", err)
	}
	wantWarehouse(t, s, ctx, nil, chain...)
}

func TestDelete(t *testing.T) {
	s, ctx := NewStore(appDB), ctxOf(tenantA)
	site := newSite(t, ctx)
	a := mustCreate(t, s, ctx, site.ID, input("A", TypeWarehouse, nil))
	b := mustCreate(t, s, ctx, site.ID, input("B", TypeArea, &a))

	if err := s.DeleteLocation(ctx, a.ID); !errors.Is(err, ErrInUse) {
		t.Errorf("delete with a child: %v", err)
	}
	// A site with locations cannot be deleted.
	if err := organization.NewStore(appDB).DeleteSite(ctx, site.ID); !errors.Is(err, organization.ErrInUse) {
		t.Errorf("delete site with locations: %v", err)
	}
	for _, id := range []uuid.UUID{b.ID, a.ID} {
		if err := s.DeleteLocation(ctx, id); err != nil {
			t.Fatalf("delete: %v", err)
		}
	}
	if err := s.DeleteLocation(ctx, a.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete twice: %v", err)
	}
}

// Two moves that are each valid alone must not both commit.
func TestConcurrentOppositeMovesCannotCreateCycle(t *testing.T) {
	s, ctx := NewStore(appDB), ctxOf(tenantA)
	site := newSite(t, ctx)
	for i := range 10 {
		a := mustCreate(t, s, ctx, site.ID, input(fmt.Sprint("A", i), TypeArea, nil))
		b := mustCreate(t, s, ctx, site.ID, input(fmt.Sprint("B", i), TypeArea, nil))
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for n, p := range [][2]Location{{a, b}, {b, a}} {
			wg.Go(func() { _, errs[n] = s.UpdateLocation(ctx, p[0].ID, 1, input(p[0].Code, TypeArea, &p[1])) })
		}
		wg.Wait()
		failed := slices.DeleteFunc(errs, func(err error) bool { return err == nil })
		if len(failed) != 1 || !errors.Is(failed[0], ErrCycle) {
			t.Fatalf("round %d: errors = %v, want exactly one ErrCycle", i, failed)
		}
	}
}

// A new child must see a concurrent warehouse change above it.
func TestConcurrentInsertAndTypeChange(t *testing.T) {
	s, ctx := NewStore(appDB), ctxOf(tenantA)
	site := newSite(t, ctx)
	for i := range 10 {
		top := mustCreate(t, s, ctx, site.ID, input(fmt.Sprint("W", i), TypeWarehouse, nil))
		var child Location
		var createErr, changeErr error
		var wg sync.WaitGroup
		wg.Go(func() { child, createErr = s.CreateLocation(ctx, site.ID, input(fmt.Sprint("C", i), TypeArea, &top)) })
		wg.Go(func() { _, changeErr = change(s, ctx, top.ID, func(in *Input) { in.Type = TypeRoom }) })
		wg.Wait()
		if createErr != nil || changeErr != nil {
			t.Fatalf("create: %v, change: %v", createErr, changeErr)
		}
		wantWarehouse(t, s, ctx, nil, child)
	}
}

func TestMultiRowUpdateCannotCreateCycle(t *testing.T) {
	s, ctx := NewStore(appDB), ctxOf(tenantA)
	site := newSite(t, ctx)
	a := mustCreate(t, s, ctx, site.ID, input("A", TypeArea, nil))
	b := mustCreate(t, s, ctx, site.ID, input("B", TypeArea, nil))
	err := appDB.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		_, err := tx.Exec(ctx, `
			UPDATE public.locations SET parent_location_id = CASE id WHEN $1 THEN $2::uuid ELSE $1::uuid END
			 WHERE id IN ($1, $2)`, a.ID, b.ID)
		return err
	})
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.ConstraintName != "locations_no_cycle" {
		t.Fatalf("err = %v, want locations_no_cycle", err)
	}
}

func TestScopeAndTenantIsolation(t *testing.T) {
	s, ctx := NewStore(appDB), ctxOf(tenantA)
	site, other := newSite(t, ctx), newSite(t, ctx)
	mine := mustCreate(t, s, ctx, site.ID, input("A", TypeRoom, nil))
	theirs := mustCreate(t, s, ctx, other.ID, input("A", TypeRoom, nil))

	siteGrant := authz.Scope{Type: authz.ScopeSite, CompanyID: site.CompanyID, SiteID: site.ID, DepartmentMode: authz.DeptAll}
	if _, err := s.GetLocation(ctx, grant(siteGrant, Data, site.ID), mine.ID); err != nil {
		t.Errorf("own site: %v", err)
	}
	if _, err := s.GetLocation(ctx, grant(siteGrant, Data, site.ID), theirs.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("other site: %v", err)
	}
	if list, err := s.ListLocations(ctx, grant(siteGrant, Data, site.ID), other.ID); err != nil || len(list) != 0 {
		t.Errorf("list other site: %d rows, %v", len(list), err)
	}
	if _, err := s.GetSite(ctx, grant(siteGrant, SiteData, site.ID), other.ID); !errors.Is(err, ErrSiteNotFound) {
		t.Errorf("GetSite other site: %v", err)
	}
	// Locations have no department (spec 3.9).
	dept := authz.Scope{Type: authz.ScopeTenant, DepartmentMode: authz.DeptFixed, DepartmentID: uuid.New()}
	if list, err := s.ListLocations(ctx, grant(dept, Data), site.ID); err != nil || len(list) != 0 {
		t.Errorf("department grant: %d rows, %v", len(list), err)
	}

	ctxB := ctxOf(tenantB)
	if _, err := s.GetLocation(ctxB, all(Data), mine.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("tenant B reads tenant A: %v", err)
	}
	if _, err := s.CreateLocation(ctxB, site.ID, input("B", TypeRoom, nil)); !errors.Is(err, ErrSiteNotFound) {
		t.Errorf("tenant B creates in tenant A's site: %v", err)
	}
	if err := s.DeleteLocation(ctxB, mine.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("tenant B deletes tenant A: %v", err)
	}
}
