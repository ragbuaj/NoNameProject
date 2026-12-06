//go:build integration

// Runs against the docker compose PostgreSQL with .env loaded:
//
//	make test-integration
//
// Every assertion runs as the real app login (DB_USER), so the site tree
// rules are checked with the same grants, triggers, and RLS as production.
package organization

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
	}{{&tenantA, "org-a-" + suffix}, {&tenantB, "org-b-" + suffix}} {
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
			if _, err := tx.Exec(ctx, `DELETE FROM public.departments WHERE tenant_id = public.current_tenant_id()`); err != nil {
				return err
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
			for _, sql := range []string{`DELETE FROM public.asset_conditions WHERE tenant_id = public.current_tenant_id()`, `DELETE FROM public.companies WHERE tenant_id = public.current_tenant_id()`, `DELETE FROM public.roles WHERE tenant_id = public.current_tenant_id()`, `DELETE FROM public.tenants WHERE id = public.current_tenant_id()`} {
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

// asOwner runs fn as the table owner with the tenant set (FORCE ROW LEVEL
// SECURITY applies to the owner too).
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

func ctxA() context.Context { return tenant.WithID(context.Background(), tenantA) }
func ctxB() context.Context { return tenant.WithID(context.Background(), tenantB) }

func mustCompany(t *testing.T, s *Store, ctx context.Context) Company {
	t.Helper()
	c, err := s.CreateCompany(ctx, CompanyInput{Code: "PT-" + uuid.NewString()[:8], Name: "PT Test", IsActive: true})
	if err != nil {
		t.Fatalf("create company: %v", err)
	}
	return c
}

func mustSite(t *testing.T, s *Store, ctx context.Context, company uuid.UUID, parent *Site, code string) Site {
	t.Helper()
	in := SiteInput{Code: code, Name: "Site " + code, IsActive: true}
	if parent != nil {
		in.ParentSiteID = &parent.ID
	}
	x, err := s.CreateSite(ctx, company, in)
	if err != nil {
		t.Fatalf("create site %s: %v", code, err)
	}
	return x
}

// move re-reads the site so the version is current, then changes only its
// parent.
func move(s *Store, ctx context.Context, x Site, parent *uuid.UUID) (Site, error) {
	cur, err := s.GetSite(ctx, all(SiteData), x.ID)
	if err != nil {
		return Site{}, err
	}
	return s.UpdateSite(ctx, x.ID, cur.Version, SiteInput{ParentSiteID: parent, Code: cur.Code, Name: cur.Name, IsActive: cur.IsActive})
}

// assertPathsMatchParents compares site_paths with the closure computed
// from parent_site_id by a recursive query. Any drift fails the test.
func assertPathsMatchParents(t *testing.T, ctx context.Context) {
	t.Helper()
	err := appDB.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var diff int
		err := tx.QueryRow(ctx, `
			WITH RECURSIVE expected (ancestor_id, descendant_id, depth) AS (
			    SELECT id, id, 0 FROM public.sites
			    UNION ALL
			    SELECT s.parent_site_id, e.descendant_id, e.depth + 1
			      FROM expected e JOIN public.sites s ON s.id = e.ancestor_id
			     WHERE s.parent_site_id IS NOT NULL AND e.depth < 1000
			)
			SELECT count(*) FROM (
			    (SELECT ancestor_id, descendant_id, depth FROM expected
			     EXCEPT ALL SELECT ancestor_id, descendant_id, depth FROM public.site_paths)
			    UNION ALL
			    (SELECT ancestor_id, descendant_id, depth FROM public.site_paths
			     EXCEPT ALL SELECT ancestor_id, descendant_id, depth FROM expected)
			) d`).Scan(&diff)
		if err != nil {
			return err
		}
		if diff != 0 {
			return fmt.Errorf("site_paths differs from parent_site_id in %d rows", diff)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func sorted(ids ...uuid.UUID) []uuid.UUID {
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	return ids
}

func subtree(t *testing.T, s *Store, ctx context.Context, id uuid.UUID) []uuid.UUID {
	t.Helper()
	ids, err := s.SiteSubtree(ctx, all(SiteData), id)
	if err != nil {
		t.Fatalf("subtree: %v", err)
	}
	return sorted(ids...)
}

// Kantor Pusat › Kanwil Jatim › Cabang Surabaya › Capem Sidoarjo, plus
// Kanwil Jabar as a sibling. Then move Cabang Surabaya (with Sidoarjo)
// under Kanwil Jabar, to the root, and back.
func TestSitePathsMatchParents(t *testing.T) {
	s := NewStore(appDB)
	ctx := ctxA()
	co := mustCompany(t, s, ctx)

	pusat := mustSite(t, s, ctx, co.ID, nil, "KP")
	jatim := mustSite(t, s, ctx, co.ID, &pusat, "KW-JATIM")
	jabar := mustSite(t, s, ctx, co.ID, &pusat, "KW-JABAR")
	sby := mustSite(t, s, ctx, co.ID, &jatim, "CB-SBY")
	sda := mustSite(t, s, ctx, co.ID, &sby, "CP-SDA")
	assertPathsMatchParents(t, ctx)

	if got, want := subtree(t, s, ctx, jatim.ID), sorted(jatim.ID, sby.ID, sda.ID); !slices.Equal(got, want) {
		t.Fatalf("subtree(jatim) = %v, want %v", got, want)
	}

	if _, err := move(s, ctx, sby, &jabar.ID); err != nil {
		t.Fatalf("move: %v", err)
	}
	assertPathsMatchParents(t, ctx)
	if got, want := subtree(t, s, ctx, jatim.ID), sorted(jatim.ID); !slices.Equal(got, want) {
		t.Fatalf("after move subtree(jatim) = %v, want %v", got, want)
	}
	if got, want := subtree(t, s, ctx, jabar.ID), sorted(jabar.ID, sby.ID, sda.ID); !slices.Equal(got, want) {
		t.Fatalf("after move subtree(jabar) = %v, want %v", got, want)
	}

	if _, err := move(s, ctx, sby, nil); err != nil {
		t.Fatalf("move to root: %v", err)
	}
	assertPathsMatchParents(t, ctx)
	if got, want := subtree(t, s, ctx, pusat.ID), sorted(pusat.ID, jatim.ID, jabar.ID); !slices.Equal(got, want) {
		t.Fatalf("subtree(pusat) = %v, want %v", got, want)
	}
	if _, err := move(s, ctx, sby, &pusat.ID); err != nil {
		t.Fatalf("move back: %v", err)
	}
	assertPathsMatchParents(t, ctx)

	// An update that keeps the parent leaves the paths alone.
	if _, err := move(s, ctx, sby, &pusat.ID); err != nil {
		t.Fatalf("same parent: %v", err)
	}
	assertPathsMatchParents(t, ctx)

	if err := s.DeleteSite(ctx, sda.ID); err != nil {
		t.Fatalf("delete leaf: %v", err)
	}
	assertPathsMatchParents(t, ctx)
}

func TestSubtreeIDsMergesRootsAndIgnoresUnknown(t *testing.T) {
	s := NewStore(appDB)
	ctx := ctxA()
	co := mustCompany(t, s, ctx)
	root := mustSite(t, s, ctx, co.ID, nil, "R")
	a := mustSite(t, s, ctx, co.ID, &root, "A")
	b := mustSite(t, s, ctx, co.ID, &a, "B")

	var got []uuid.UUID
	err := appDB.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var err error
		got, err = SubtreeIDs(ctx, tx, []uuid.UUID{a.ID, root.ID, uuid.New()})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	// No duplicates, nearest first: root and a are both roots of the
	// request (depth 0), b is one level below a.
	if len(got) != 3 || got[2] != b.ID || !slices.Contains(got[:2], root.ID) || !slices.Contains(got[:2], a.ID) {
		t.Fatalf("SubtreeIDs = %v, want [root a] then b", got)
	}
}

func TestSiteCannotMoveUnderItselfOrDescendant(t *testing.T) {
	s := NewStore(appDB)
	ctx := ctxA()
	co := mustCompany(t, s, ctx)
	a := mustSite(t, s, ctx, co.ID, nil, "A")
	b := mustSite(t, s, ctx, co.ID, &a, "B")
	c := mustSite(t, s, ctx, co.ID, &b, "C")

	for name, parent := range map[string]uuid.UUID{"itself": a.ID, "child": b.ID, "grandchild": c.ID} {
		if _, err := move(s, ctx, a, &parent); !errors.Is(err, ErrCycle) {
			t.Errorf("move under %s: err = %v, want ErrCycle", name, err)
		}
	}
	assertPathsMatchParents(t, ctx)
}

func TestSiteParentMustBeInSameCompany(t *testing.T) {
	s := NewStore(appDB)
	ctx := ctxA()
	co1, co2 := mustCompany(t, s, ctx), mustCompany(t, s, ctx)
	other := mustSite(t, s, ctx, co2.ID, nil, "OTHER")

	if _, err := s.CreateSite(ctx, co1.ID, SiteInput{ParentSiteID: &other.ID, Code: "X", Name: "X"}); !errors.Is(err, ErrInvalidParent) {
		t.Fatalf("create under other company: err = %v, want ErrInvalidParent", err)
	}
	mine := mustSite(t, s, ctx, co1.ID, nil, "MINE")
	if _, err := move(s, ctx, mine, &other.ID); !errors.Is(err, ErrInvalidParent) {
		t.Fatalf("move under other company: err = %v, want ErrInvalidParent", err)
	}
	missing := uuid.New()
	if _, err := s.CreateSite(ctx, co1.ID, SiteInput{ParentSiteID: &missing, Code: "Y", Name: "Y"}); !errors.Is(err, ErrInvalidParent) {
		t.Fatalf("create under missing parent: err = %v, want ErrInvalidParent", err)
	}
	if _, err := s.CreateSite(ctx, uuid.New(), SiteInput{Code: "Z", Name: "Z"}); !errors.Is(err, ErrCompanyNotFound) {
		t.Fatalf("create in missing company: err = %v, want ErrCompanyNotFound", err)
	}
	if _, err := s.CreateDepartment(ctx, uuid.New(), DepartmentInput{Code: "Z", Name: "Z"}); !errors.Is(err, ErrCompanyNotFound) {
		t.Fatalf("department in missing company: err = %v, want ErrCompanyNotFound", err)
	}
}

// The app role cannot change a site's company (no UPDATE grant), and the
// trigger refuses it even for a role that has the grant.
func TestSiteCompanyIsFixed(t *testing.T) {
	s := NewStore(appDB)
	ctx := ctxA()
	co1, co2 := mustCompany(t, s, ctx), mustCompany(t, s, ctx)
	x := mustSite(t, s, ctx, co1.ID, nil, "FIXED")

	err := appDB.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE public.sites SET company_id = $2 WHERE id = $1`, x.ID, co2.ID)
		return err
	})
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != "42501" {
		t.Fatalf("app UPDATE company_id: err = %v, want insufficient_privilege", err)
	}
	err = asOwner(context.Background(), tenantA, func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), `UPDATE public.sites SET company_id = $2 WHERE id = $1`, x.ID, co2.ID)
		return err
	})
	if !errors.As(err, &pg) || pg.ConstraintName != "sites_company_fixed" {
		t.Fatalf("owner UPDATE company_id: err = %v, want sites_company_fixed", err)
	}
}

// site_paths feeds authorization scope, so the app role may only change it
// through the sites triggers: direct INSERT, UPDATE, and DELETE all fail.
func TestSitePathsCannotBeWrittenDirectly(t *testing.T) {
	s := NewStore(appDB)
	ctx := ctxA()
	co := mustCompany(t, s, ctx)
	a := mustSite(t, s, ctx, co.ID, nil, "A")
	b := mustSite(t, s, ctx, co.ID, nil, "B")

	for name, sql := range map[string]string{
		"insert": `INSERT INTO public.site_paths (ancestor_id, descendant_id, depth) VALUES ($1, $2, 1)`,
		"update": `UPDATE public.site_paths SET depth = depth + 1 WHERE ancestor_id = $1 OR descendant_id = $2`,
		"delete": `DELETE FROM public.site_paths WHERE ancestor_id = $1 OR descendant_id = $2`,
	} {
		err := appDB.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
			_, err := tx.Exec(ctx, sql, a.ID, b.ID)
			return err
		})
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != "42501" {
			t.Errorf("%s site_paths: err = %v, want insufficient_privilege", name, err)
		}
	}
	assertPathsMatchParents(t, ctx)
}

// One UPDATE that swaps two parents passes every BEFORE check; the AFTER
// trigger must still refuse the second row.
func TestMultiRowUpdateCannotCreateCycle(t *testing.T) {
	s := NewStore(appDB)
	ctx := ctxA()
	co := mustCompany(t, s, ctx)
	a := mustSite(t, s, ctx, co.ID, nil, "A")
	b := mustSite(t, s, ctx, co.ID, nil, "B")

	err := appDB.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		_, err := tx.Exec(ctx, `
			UPDATE public.sites SET parent_site_id = CASE id WHEN $1::uuid THEN $2::uuid ELSE $1::uuid END
			 WHERE id IN ($1, $2)`, a.ID, b.ID)
		return err
	})
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.ConstraintName != "sites_no_cycle" {
		t.Fatalf("swap parents: err = %v, want sites_no_cycle", err)
	}
	assertPathsMatchParents(t, ctx)
}

// The tree lock needs READ COMMITTED; a stricter level is refused rather
// than trusted with a stale snapshot.
func TestTreeChangeRefusesOtherIsolationLevels(t *testing.T) {
	s := NewStore(appDB)
	co := mustCompany(t, s, ctxA())

	// The app always runs READ COMMITTED (db.InTx), so open a REPEATABLE
	// READ transaction as the owner to hit the guard.
	conn, err := pgx.Connect(context.Background(), ownerURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	err = pgx.BeginTxFunc(context.Background(), conn, pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(context.Background(), `SELECT pg_catalog.set_config('app.tenant_id', $1, true)`, tenantA.String()); err != nil {
			return err
		}
		_, err := tx.Exec(context.Background(), `INSERT INTO public.sites (company_id, code, name) VALUES ($1, 'RR', 'RR')`, co.ID)
		return err
	})
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != "55000" {
		t.Fatalf("insert under REPEATABLE READ: err = %v, want object_not_in_prerequisite_state", err)
	}
}

// Opposite moves started together (A under B, B under A) must not both
// succeed: the per-company tree lock makes the second one see the first.
func TestConcurrentOppositeMovesCannotCreateCycle(t *testing.T) {
	s := NewStore(appDB)
	ctx := ctxA()
	for range 10 {
		co := mustCompany(t, s, ctx)
		a := mustSite(t, s, ctx, co.ID, nil, "A")
		b := mustSite(t, s, ctx, co.ID, nil, "B")

		var wg sync.WaitGroup
		errs := make([]error, 2)
		start := make(chan struct{})
		for i, pair := range [][2]Site{{a, b}, {b, a}} {
			wg.Go(func() {
				<-start
				_, errs[i] = s.UpdateSite(ctx, pair[0].ID, pair[0].Version,
					SiteInput{ParentSiteID: &pair[1].ID, Code: pair[0].Code, Name: pair[0].Name, IsActive: true})
			})
		}
		close(start)
		wg.Wait()

		ok := 0
		for _, err := range errs {
			switch {
			case err == nil:
				ok++
			case errors.Is(err, ErrCycle):
			default:
				t.Fatalf("unexpected error: %v", err)
			}
		}
		if ok != 1 {
			t.Fatalf("%d of 2 opposite moves succeeded, want exactly 1 (errors: %v)", ok, errs)
		}
		assertPathsMatchParents(t, ctx)
	}
}

func TestDeleteRefusesWhileReferenced(t *testing.T) {
	s := NewStore(appDB)
	ctx := ctxA()
	co := mustCompany(t, s, ctx)
	parent := mustSite(t, s, ctx, co.ID, nil, "P")
	child := mustSite(t, s, ctx, co.ID, &parent, "C")
	dept, err := s.CreateDepartment(ctx, co.ID, DepartmentInput{Code: "IT", Name: "IT", IsActive: true})
	if err != nil {
		t.Fatal(err)
	}

	if err := s.DeleteSite(ctx, parent.ID); !errors.Is(err, ErrInUse) {
		t.Fatalf("delete parent site: err = %v, want ErrInUse", err)
	}
	if err := s.DeleteCompany(ctx, co.ID); !errors.Is(err, ErrInUse) {
		t.Fatalf("delete company with sites: err = %v, want ErrInUse", err)
	}
	for _, del := range []func() error{
		func() error { return s.DeleteSite(ctx, child.ID) },
		func() error { return s.DeleteSite(ctx, parent.ID) },
		func() error { return s.DeleteDepartment(ctx, dept.ID) },
		func() error { return s.DeleteCompany(ctx, co.ID) },
	} {
		if err := del(); err != nil {
			t.Fatalf("delete: %v", err)
		}
	}
	if err := s.DeleteCompany(ctx, co.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete again: err = %v, want ErrNotFound", err)
	}
}

func TestUpdateNeedsCurrentVersion(t *testing.T) {
	s := NewStore(appDB)
	ctx := ctxA()
	co := mustCompany(t, s, ctx)

	in := CompanyInput{Code: co.Code, Name: "  Renamed  ", IsActive: true}
	updated, err := s.UpdateCompany(ctx, co.ID, co.Version, in)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Version != co.Version+1 || updated.Name != "Renamed" {
		t.Fatalf("updated = %+v", updated)
	}
	if _, err := s.UpdateCompany(ctx, co.ID, co.Version, in); !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("stale version: err = %v, want ErrVersionConflict", err)
	}
	if _, err := s.UpdateCompany(ctx, uuid.New(), 1, in); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: err = %v, want ErrNotFound", err)
	}

	dept, err := s.CreateDepartment(ctx, co.ID, DepartmentInput{Code: "HR", Name: "HR", IsActive: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateDepartment(ctx, dept.ID, dept.Version+1, DepartmentInput{Code: "HR", Name: "HR"}); !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("department stale version: err = %v, want ErrVersionConflict", err)
	}
	site := mustSite(t, s, ctx, co.ID, nil, "V")
	if _, err := s.UpdateSite(ctx, site.ID, site.Version+1, SiteInput{Code: "V", Name: "V"}); !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("site stale version: err = %v, want ErrVersionConflict", err)
	}
}

func TestCodesAreUniquePerScope(t *testing.T) {
	s := NewStore(appDB)
	ctx := ctxA()
	co1, co2 := mustCompany(t, s, ctx), mustCompany(t, s, ctx)

	if _, err := s.CreateCompany(ctx, CompanyInput{Code: co1.Code, Name: "Dup"}); !errors.Is(err, ErrCodeTaken) {
		t.Fatalf("duplicate company code: err = %v, want ErrCodeTaken", err)
	}
	mustSite(t, s, ctx, co1.ID, nil, "JKT")
	if _, err := s.CreateSite(ctx, co1.ID, SiteInput{Code: "JKT", Name: "Dup"}); !errors.Is(err, ErrCodeTaken) {
		t.Fatalf("duplicate site code: err = %v, want ErrCodeTaken", err)
	}
	// The same code in another company is fine.
	mustSite(t, s, ctx, co2.ID, nil, "JKT")

	if _, err := s.CreateDepartment(ctx, co1.ID, DepartmentInput{Code: "FIN", Name: "Finance"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateDepartment(ctx, co1.ID, DepartmentInput{Code: "FIN", Name: "Dup"}); !errors.Is(err, ErrCodeTaken) {
		t.Fatalf("duplicate department code: err = %v, want ErrCodeTaken", err)
	}
	// Another tenant may reuse every code.
	if _, err := s.CreateCompany(ctxB(), CompanyInput{Code: co1.Code, Name: "Other tenant"}); err != nil {
		t.Fatalf("same code in tenant B: %v", err)
	}
}

func TestTenantsCannotSeeOrLinkEachOthersOrganization(t *testing.T) {
	s := NewStore(appDB)
	coA := mustCompany(t, s, ctxA())
	siteA := mustSite(t, s, ctxA(), coA.ID, nil, "A-ROOT")
	deptA, err := s.CreateDepartment(ctxA(), coA.ID, DepartmentInput{Code: "OPS", Name: "Ops"})
	if err != nil {
		t.Fatal(err)
	}

	b := ctxB()
	if _, err := s.GetCompany(b, all(CompanyData), coA.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("B get A's company: err = %v, want ErrNotFound", err)
	}
	if _, err := s.GetSite(b, all(SiteData), siteA.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("B get A's site: err = %v, want ErrNotFound", err)
	}
	if _, err := s.GetDepartment(b, all(DepartmentData), deptA.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("B get A's department: err = %v, want ErrNotFound", err)
	}
	if _, err := s.SiteSubtree(b, all(SiteData), siteA.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("B subtree of A's site: err = %v, want ErrNotFound", err)
	}
	if _, err := s.ListSites(b, all(SiteData), coA.ID); !errors.Is(err, ErrCompanyNotFound) {
		t.Errorf("B list A's sites: err = %v, want ErrCompanyNotFound", err)
	}
	if _, err := s.CreateSite(b, coA.ID, SiteInput{Code: "X", Name: "X"}); !errors.Is(err, ErrCompanyNotFound) {
		t.Errorf("B create site in A's company: err = %v, want ErrCompanyNotFound", err)
	}
	if _, err := s.UpdateSite(b, siteA.ID, siteA.Version, SiteInput{Code: "X", Name: "X"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("B update A's site: err = %v, want ErrNotFound", err)
	}
	if err := s.DeleteSite(b, siteA.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("B delete A's site: err = %v, want ErrNotFound", err)
	}

	// A parent id from tenant A is refused for a site of tenant B, even
	// though foreign key checks ignore RLS: the key includes tenant_id.
	coB := mustCompany(t, s, b)
	if _, err := s.CreateSite(b, coB.ID, SiteInput{ParentSiteID: &siteA.ID, Code: "Y", Name: "Y"}); !errors.Is(err, ErrInvalidParent) {
		t.Errorf("B site under A's site: err = %v, want ErrInvalidParent", err)
	}
	list, err := s.ListCompanies(b, all(CompanyData))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		if c.ID == coA.ID {
			t.Errorf("B lists A's company")
		}
	}
}

// all is the scope of a tenant-wide reader.
func all(t authz.DataType) authz.Scoped {
	const p = authz.OrgRead
	return authz.NewGrants([]authz.Grant{{Permission: p, DataScope: authz.DataScopeAll,
		Scope: authz.Scope{Type: authz.ScopeTenant, DepartmentMode: authz.DeptAll}}}).Filter(p, t)
}
