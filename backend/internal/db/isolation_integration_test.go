//go:build integration

// Tenant isolation tests against a real PostgreSQL. Run with the database
// from docker compose up and the variables from .env loaded:
//
//	make test-integration
//	# or: cd backend && go test -tags integration -count=1 ./internal/db/
//
// Setup runs the real migrations as the owner (DB_MIGRATE_USER), and every
// assertion runs as the real app login (DB_USER), so the tests exercise the
// same roles, grants, and policies as production.
package db

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ragbuaj/NoNameProject/backend/internal/config"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

// probeSchema holds a throwaway tenant table built with the same
// enable_tenant_rls() call every business table uses. It is dropped after
// the run and skipped by the catalog check.
const probeSchema = "itest_rls"

var (
	ownerURL string
	appURL   string
	tenantA  tenant.ID
	tenantB  tenant.ID
	noteOfB  string // a row that belongs to tenant B
)

func TestMain(m *testing.M) {
	run, err := setup()
	if err != nil {
		fmt.Fprintln(os.Stderr, "integration setup:", err)
		os.Exit(1)
	}
	os.Exit(run(m))
}

func setup() (func(*testing.M) int, error) {
	cfg, err := config.LoadMigrateFrom(os.LookupEnv, os.ReadFile)
	if err != nil {
		return nil, err
	}
	if cfg.Env != config.EnvDevelopment {
		return nil, errors.New("integration tests create roles and tables; run them only with APP_ENV=development")
	}
	ownerURL = cfg.DB.URL()
	app := cfg.DB
	app.User, app.Password = cfg.AppUser, cfg.AppPassword
	appURL = app.URL()

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	if err := Migrate(ctx, ownerURL, MigrateUp, slog.New(slog.DiscardHandler)); err != nil {
		return nil, err
	}
	if err := EnsureDevAppLogin(ctx, ownerURL, cfg.AppUser, cfg.AppPassword.Reveal()); err != nil {
		return nil, err
	}

	owner, err := pgx.Connect(ctx, ownerURL)
	if err != nil {
		return nil, err
	}
	defer func() { _ = owner.Close(ctx) }()

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	if tenantA, err = createTenant(ctx, owner, "itest-a-"+suffix); err != nil {
		return nil, err
	}
	if tenantB, err = createTenant(ctx, owner, "itest-b-"+suffix); err != nil {
		return nil, err
	}

	for _, stmt := range []string{
		`DROP SCHEMA IF EXISTS ` + probeSchema + ` CASCADE`,
		`CREATE SCHEMA ` + probeSchema,
		`CREATE TABLE ` + probeSchema + `.notes (
			id        uuid PRIMARY KEY DEFAULT gen_random_uuid(),
			tenant_id uuid NOT NULL REFERENCES public.tenants (id),
			body      text NOT NULL
		)`,
		`SELECT public.enable_tenant_rls('` + probeSchema + `.notes')`,
		`GRANT USAGE ON SCHEMA ` + probeSchema + ` TO ` + AppRole,
		`GRANT SELECT, INSERT, UPDATE, DELETE ON ` + probeSchema + `.notes TO ` + AppRole,
	} {
		if _, err := owner.Exec(ctx, stmt); err != nil {
			return nil, fmt.Errorf("probe schema: %w", err)
		}
	}
	for _, n := range []struct {
		id   tenant.ID
		body string
	}{{tenantA, "a1"}, {tenantA, "a2"}, {tenantB, "b1"}} {
		id, err := asOwner(ctx, owner, n.id, `INSERT INTO `+probeSchema+`.notes (tenant_id, body) VALUES ($1, $2) RETURNING id::text`, n.id.String(), n.body)
		if err != nil {
			return nil, err
		}
		if n.id == tenantB {
			noteOfB = id
		}
	}

	return func(m *testing.M) int {
		code := m.Run()
		teardown()
		return code
	}, nil
}

func teardown() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	owner, err := pgx.Connect(ctx, ownerURL)
	if err != nil {
		fmt.Fprintln(os.Stderr, "teardown:", err)
		return
	}
	defer func() { _ = owner.Close(ctx) }()
	if _, err := owner.Exec(ctx, `DROP SCHEMA IF EXISTS `+probeSchema+` CASCADE`); err != nil {
		fmt.Fprintln(os.Stderr, "teardown:", err)
	}
	for _, id := range []tenant.ID{tenantA, tenantB} {
		// Every tenant gets built-in roles (00004); they go first, in a
		// statement of their own (a data-modifying CTE would run after the
		// tenant delete and trip the role_permissions key).
		if _, err := asOwner(ctx, owner, id, `
			WITH gone AS (DELETE FROM public.roles WHERE tenant_id = $1 RETURNING 1)
			SELECT count(*)::text FROM gone`, id.String()); err != nil {
			fmt.Fprintln(os.Stderr, "teardown:", err)
		}
		// And the default asset conditions (00009).
		if _, err := asOwner(ctx, owner, id, `
			WITH gone AS (DELETE FROM public.asset_conditions WHERE tenant_id = $1 RETURNING 1)
			SELECT count(*)::text FROM gone`, id.String()); err != nil {
			fmt.Fprintln(os.Stderr, "teardown:", err)
		}
		if _, err := asOwner(ctx, owner, id, `DELETE FROM public.tenants WHERE id = $1 RETURNING id::text`, id.String()); err != nil {
			fmt.Fprintln(os.Stderr, "teardown:", err)
		}
	}
}

// asOwner runs one statement as the owner with app.tenant_id set, because
// FORCE ROW LEVEL SECURITY applies to the owner too (unless it is a
// superuser, as in the default docker compose setup).
func asOwner(ctx context.Context, owner *pgx.Conn, id tenant.ID, sql string, args ...any) (string, error) {
	var out string
	err := pgx.BeginFunc(ctx, owner, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('app.tenant_id', $1, true)`, id.String()); err != nil {
			return err
		}
		return tx.QueryRow(ctx, sql, args...).Scan(&out)
	})
	return out, err
}

func createTenant(ctx context.Context, owner *pgx.Conn, slug string) (tenant.ID, error) {
	var raw string
	if err := owner.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&raw); err != nil {
		return tenant.ID{}, err
	}
	id, err := tenant.Parse(raw)
	if err != nil {
		return tenant.ID{}, err
	}
	_, err = asOwner(ctx, owner, id, `INSERT INTO public.tenants (id, slug, name) VALUES ($1, $2, $2) RETURNING id::text`, id.String(), slug)
	return id, err
}

// openApp opens a pool as the app login. maxConns 1 makes every call reuse
// the same physical connection, which is what a leak would need.
func openApp(t *testing.T, maxConns int32) *DB {
	t.Helper()
	cfg, err := pgxpool.ParseConfig(appURL)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = maxConns
	d, err := openWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	return d
}

func ctxFor(id tenant.ID) context.Context {
	return tenant.WithID(context.Background(), id)
}

func countNotes(ctx context.Context, q Tx) (int, error) {
	var n int
	err := q.QueryRow(ctx, `SELECT count(*) FROM `+probeSchema+`.notes`).Scan(&n)
	return n, err
}

func wantSQLState(t *testing.T, err error, code string) {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != code {
		t.Fatalf("err = %v, want SQLSTATE %s", err, code)
	}
}

func TestAppLoginIsSubjectToRLS(t *testing.T) {
	d := openApp(t, 2)
	ctx := context.Background()

	if err := d.Ping(ctx); err != nil {
		t.Fatalf("Ping as app login: %v", err)
	}

	var super, bypass, member bool
	var owned int
	err := d.pool.QueryRow(ctx, `
		SELECT r.rolsuper, r.rolbypassrls, pg_catalog.pg_has_role(current_user, $1, 'USAGE'),
		       (SELECT count(*) FROM pg_catalog.pg_class c
		         WHERE c.relowner IN (r.oid, (SELECT oid FROM pg_catalog.pg_roles WHERE rolname = $1)))
		FROM pg_catalog.pg_roles r WHERE r.rolname = current_user`, AppRole,
	).Scan(&super, &bypass, &member, &owned)
	if err != nil {
		t.Fatal(err)
	}
	if super || bypass || !member || owned != 0 {
		t.Fatalf("app login: superuser=%v bypassrls=%v member of %s=%v owns %d relations; want false,false,true,0",
			super, bypass, AppRole, member, owned)
	}
}

func TestPingRejectsRoleThatBypassesRLS(t *testing.T) {
	cfg, err := pgxpool.ParseConfig(ownerURL)
	if err != nil {
		t.Fatal(err)
	}
	owner, err := openWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()

	var bypasses bool
	if err := owner.pool.QueryRow(context.Background(),
		`SELECT rolsuper OR rolbypassrls FROM pg_catalog.pg_roles WHERE rolname = current_user`).Scan(&bypasses); err != nil {
		t.Fatal(err)
	}
	if !bypasses {
		t.Skip("migration user is not a superuser here; nothing to check")
	}
	if err := owner.Ping(context.Background()); !errors.Is(err, ErrUnsafeRole) {
		t.Fatalf("Ping as superuser: err = %v, want ErrUnsafeRole", err)
	}
}

func TestTenantReadsOnlyItsOwnRows(t *testing.T) {
	d := openApp(t, 2)

	err := d.InTx(ctxFor(tenantA), func(ctx context.Context, tx Tx) error {
		rows, err := tx.Query(ctx, `SELECT tenant_id::text FROM `+probeSchema+`.notes`)
		if err != nil {
			return err
		}
		owners, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		if len(owners) != 2 {
			t.Errorf("tenant A sees %d notes, want 2", len(owners))
		}
		for _, o := range owners {
			if o != tenantA.String() {
				t.Errorf("tenant A sees a note of tenant %s", o)
			}
		}

		rows, err = tx.Query(ctx, `SELECT id::text FROM public.tenants`)
		if err != nil {
			return err
		}
		visible, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		if len(visible) != 1 || visible[0] != tenantA.String() {
			t.Errorf("tenant A sees tenants %v, want only itself", visible)
		}

		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+probeSchema+`.notes WHERE id = $1`, noteOfB).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Errorf("tenant A can read tenant B's note by id")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTenantCannotWriteOtherTenantsRows(t *testing.T) {
	d := openApp(t, 2)
	ctx := ctxFor(tenantA)

	t.Run("insert for another tenant", func(t *testing.T) {
		err := d.InTx(ctx, func(ctx context.Context, tx Tx) error {
			_, err := tx.Exec(ctx, `INSERT INTO `+probeSchema+`.notes (tenant_id, body) VALUES ($1, 'x')`, tenantB.String())
			return err
		})
		wantRLSViolation(t, err)
	})

	t.Run("move own row to another tenant", func(t *testing.T) {
		err := d.InTx(ctx, func(ctx context.Context, tx Tx) error {
			_, err := tx.Exec(ctx, `UPDATE `+probeSchema+`.notes SET tenant_id = $1`, tenantB.String())
			return err
		})
		wantRLSViolation(t, err)
	})

	t.Run("update or delete another tenant's row", func(t *testing.T) {
		err := d.InTx(ctx, func(ctx context.Context, tx Tx) error {
			tag, err := tx.Exec(ctx, `UPDATE `+probeSchema+`.notes SET body = 'hacked' WHERE id = $1`, noteOfB)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 0 {
				t.Errorf("update touched %d of tenant B's rows", tag.RowsAffected())
			}
			tag, err = tx.Exec(ctx, `DELETE FROM `+probeSchema+`.notes WHERE id = $1`, noteOfB)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 0 {
				t.Errorf("delete removed %d of tenant B's rows", tag.RowsAffected())
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("tenant registry is read-only for the app", func(t *testing.T) {
		err := d.InTx(ctx, func(ctx context.Context, tx Tx) error {
			_, err := tx.Exec(ctx, `UPDATE public.tenants SET name = 'x'`)
			return err
		})
		wantSQLState(t, err, "42501") // permission denied
	})

	// Tenant B's row must be untouched after all of the above.
	err := d.InTx(ctxFor(tenantB), func(ctx context.Context, tx Tx) error {
		var body string
		if err := tx.QueryRow(ctx, `SELECT body FROM `+probeSchema+`.notes WHERE id = $1`, noteOfB).Scan(&body); err != nil {
			return err
		}
		if body != "b1" {
			t.Errorf("tenant B's note body = %q, want b1", body)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestQueryWithoutTenantSeesNothing(t *testing.T) {
	d := openApp(t, 1)
	ctx := context.Background()

	if err := d.InTx(ctx, func(context.Context, Tx) error { return nil }); !errors.Is(err, ErrNoTenant) {
		t.Fatalf("InTx without tenant: err = %v, want ErrNoTenant", err)
	}

	// Bypass the helper on purpose: RLS is the last line of defence.
	if n, err := countNotes(ctx, d.pool); err != nil || n != 0 {
		t.Fatalf("raw query without tenant: %d rows, err %v; want 0", n, err)
	}
	var tenants int
	if err := d.pool.QueryRow(ctx, `SELECT count(*) FROM public.tenants`).Scan(&tenants); err != nil || tenants != 0 {
		t.Fatalf("raw tenants query without tenant: %d rows, err %v; want 0", tenants, err)
	}
	_, err := d.pool.Exec(ctx, `INSERT INTO `+probeSchema+`.notes (tenant_id, body) VALUES ($1, 'x')`, tenantA.String())
	wantRLSViolation(t, err)
}

func TestTenantDoesNotLeakThroughPooledConnection(t *testing.T) {
	d := openApp(t, 1) // one connection: the next query reuses it

	err := d.InTx(ctxFor(tenantA), func(ctx context.Context, tx Tx) error {
		n, err := countNotes(ctx, tx)
		if err == nil && n != 2 {
			t.Errorf("inside InTx tenant A sees %d notes, want 2", n)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	var setting string
	if err := d.pool.QueryRow(ctx, `SELECT coalesce(current_setting('app.tenant_id', true), '')`).Scan(&setting); err != nil {
		t.Fatal(err)
	}
	if setting != "" {
		t.Fatalf("app.tenant_id is %q after the transaction, want empty", setting)
	}
	if n, err := countNotes(ctx, d.pool); err != nil || n != 0 {
		t.Fatalf("after InTx the same connection sees %d rows, err %v; want 0", n, err)
	}

	// The next tenant on the same connection sees only its own rows.
	err = d.InTx(ctxFor(tenantB), func(ctx context.Context, tx Tx) error {
		n, err := countNotes(ctx, tx)
		if err == nil && n != 1 {
			t.Errorf("tenant B sees %d notes, want 1", n)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestInTxRollsBackOnError(t *testing.T) {
	d := openApp(t, 1)
	ctx := ctxFor(tenantA)
	boom := errors.New("boom")

	err := d.InTx(ctx, func(ctx context.Context, tx Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO `+probeSchema+`.notes (tenant_id, body) VALUES ($1, 'rolled back')`, tenantA.String()); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want the function's own error", err)
	}

	err = d.InTx(ctx, func(ctx context.Context, tx Tx) error {
		n, err := countNotes(ctx, tx)
		if err == nil && n != 2 {
			t.Errorf("tenant A has %d notes after rollback, want 2", n)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestAppCannotChangeRLSSetup(t *testing.T) {
	d := openApp(t, 1)
	err := d.InTx(ctxFor(tenantA), func(ctx context.Context, tx Tx) error {
		_, err := tx.Exec(ctx, `SELECT public.enable_tenant_rls('`+probeSchema+`.notes')`)
		return err
	})
	wantSQLState(t, err, "42501")

	err = d.InTx(ctxFor(tenantA), func(ctx context.Context, tx Tx) error {
		_, err := tx.Exec(ctx, `ALTER TABLE `+probeSchema+`.notes DISABLE ROW LEVEL SECURITY`)
		return err
	})
	wantSQLState(t, err, "42501") // must be owner
}

func TestEnableTenantRLSRequiresTenantColumn(t *testing.T) {
	ctx := context.Background()
	owner, err := pgx.Connect(ctx, ownerURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = owner.Close(ctx) }()

	// Rolled back: the function raises, so the table never stays behind.
	err = pgx.BeginFunc(ctx, owner, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `CREATE TABLE `+probeSchema+`.no_tenant (id int)`); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `SELECT public.enable_tenant_rls('`+probeSchema+`.no_tenant')`)
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "tenant_id uuid NOT NULL") {
		t.Fatalf("err = %v, want the missing tenant_id error", err)
	}
}

// TestEveryTableIsTenantIsolated is the guard for future migrations: a table
// without enable_tenant_rls(), or a view that runs with its owner's rights,
// fails here instead of leaking in production.
func TestEveryTableIsTenantIsolated(t *testing.T) {
	ctx := context.Background()
	owner, err := pgx.Connect(ctx, ownerURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = owner.Close(ctx) }()

	// Tables the app role never gets privileges on.
	allowed := map[string]bool{"public.goose_db_version": true}
	// System catalogs shared by every tenant (no tenant data): the app may
	// read them and nothing else.
	globalReadOnly := map[string]bool{"public.permissions": true}

	// A valid tenant_isolation policy is RESTRICTIVE, covers every command
	// (polcmd '*') and every role (polroles {0} = PUBLIC), and both its
	// USING and WITH CHECK compare against current_tenant_id().
	rows, err := owner.Query(ctx, `
		SELECT n.nspname || '.' || c.relname,
		       c.relkind::text,
		       c.relrowsecurity,
		       c.relforcerowsecurity,
		       EXISTS (SELECT 1 FROM pg_catalog.pg_policy p
		                WHERE p.polrelid = c.oid
		                  AND p.polname = 'tenant_isolation'
		                  AND NOT p.polpermissive
		                  AND p.polcmd = '*'
		                  AND p.polroles = '{0}'
		                  AND pg_catalog.pg_get_expr(p.polqual, p.polrelid) ~ '^\(\w+ = current_tenant_id\(\)\)$'
		                  AND pg_catalog.pg_get_expr(p.polwithcheck, p.polrelid) ~ '^\(\w+ = current_tenant_id\(\)\)$'),
		       EXISTS (SELECT 1 FROM pg_catalog.pg_options_to_table(c.reloptions) o
		                WHERE o.option_name = 'security_invoker'
		                  AND lower(o.option_value) IN ('true', 'on', '1', 'yes')),
		       pg_catalog.has_table_privilege($1, c.oid, 'SELECT, INSERT, UPDATE, DELETE')
		FROM pg_catalog.pg_class c
		JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		WHERE c.relkind IN ('r', 'p', 'v', 'm', 'f')
		  AND n.nspname NOT IN ('pg_catalog', 'information_schema', $2)
		  AND n.nspname NOT LIKE 'pg\_toast%'
		  AND n.nspname NOT LIKE 'pg\_temp%'`, AppRole, probeSchema)
	if err != nil {
		t.Fatal(err)
	}
	type rel struct {
		name, kind                                string
		rls, force, restrictive, invoker, appUses bool
	}
	rels, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (rel, error) {
		var x rel
		err := r.Scan(&x.name, &x.kind, &x.rls, &x.force, &x.restrictive, &x.invoker, &x.appUses)
		return x, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rels) == 0 {
		t.Fatal("found no relations; are migrations applied?")
	}

	for _, r := range rels {
		switch {
		case allowed[r.name]:
			if r.appUses {
				t.Errorf("%s is allow-listed but %s has privileges on it", r.name, AppRole)
			}
		case globalReadOnly[r.name]:
			var canRead, canWrite bool
			if err := owner.QueryRow(ctx, `
				SELECT pg_catalog.has_table_privilege($1, $2::regclass, 'SELECT'),
				       pg_catalog.has_table_privilege($1, $2::regclass, 'INSERT, UPDATE, DELETE, TRUNCATE, REFERENCES, TRIGGER')
				    OR pg_catalog.has_any_column_privilege($1, $2::regclass, 'INSERT, UPDATE, REFERENCES')`,
				AppRole, r.name).Scan(&canRead, &canWrite); err != nil {
				t.Fatal(err)
			}
			if !canRead || canWrite {
				t.Errorf("global catalog %s: %s may read=%v write=%v, want read only", r.name, AppRole, canRead, canWrite)
			}
		case r.kind == "r" && strings.HasPrefix(r.name, "public.river_"):
			// River's own job tables (ADR-0007, migrateRiver): they are created
			// by River's migrator, not by enable_tenant_rls(), and hold jobs, not
			// business rows. What keeps them safe is that a job carries only ids
			// and its worker reads data through InTx. A tenant_id column here
			// would mean someone stored tenant data in a table RLS skips.
			var hasTenantColumn bool
			if err := owner.QueryRow(ctx, `
				SELECT EXISTS (SELECT 1 FROM pg_catalog.pg_attribute
				                WHERE attrelid = $1::regclass AND attname = 'tenant_id' AND NOT attisdropped)`,
				r.name).Scan(&hasTenantColumn); err != nil {
				t.Fatal(err)
			}
			if hasTenantColumn {
				t.Errorf("%s has a tenant_id column but no row level security", r.name)
			}
		case r.kind == "m":
			t.Errorf("%s is a materialized view; RLS does not apply to it", r.name)
		case r.kind == "f":
			t.Errorf("%s is a foreign table; RLS does not protect the remote data", r.name)
		case r.kind == "v":
			if !r.invoker {
				t.Errorf("view %s must be created WITH (security_invoker = true)", r.name)
			}
		default:
			if !r.rls || !r.force || !r.restrictive {
				t.Errorf("table %s: rls=%v force=%v valid restrictive tenant_isolation=%v; call public.enable_tenant_rls() in its migration",
					r.name, r.rls, r.force, r.restrictive)
			}
		}
	}

	// SECURITY DEFINER functions run as their owner and skip RLS, so every
	// function callable by app_runtime must be reviewed and allow-listed here.
	allowedDefiners := map[string]string{
		"list_active_pm_tenant_ids()": "periodic River PM dispatcher: returns only distinct tenant UUIDs with active maintenance_schedules, no business data",
	}
	rows, err = owner.Query(ctx, `
		SELECT p.oid::regprocedure::text
		FROM pg_catalog.pg_proc p
		JOIN pg_catalog.pg_namespace n ON n.oid = p.pronamespace
		WHERE p.prosecdef
		  AND n.nspname NOT IN ('pg_catalog', 'information_schema')
		  AND pg_catalog.has_function_privilege($1, p.oid, 'EXECUTE')`, AppRole)
	if err != nil {
		t.Fatal(err)
	}
	definers, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	for _, fn := range definers {
		if _, ok := allowedDefiners[fn]; ok {
			continue
		}
		t.Errorf("%s can execute SECURITY DEFINER function %s; review it and allow-list it here", AppRole, fn)
	}
}

func TestInTxRefusesNesting(t *testing.T) {
	d := openApp(t, 2)
	var inner error
	err := d.InTx(ctxFor(tenantA), func(ctx context.Context, _ Tx) error {
		inner = d.InTx(ctx, func(context.Context, Tx) error { return nil })
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !errors.Is(inner, ErrNestedTx) {
		t.Fatalf("nested InTx: err = %v, want ErrNestedTx", inner)
	}
}

func TestInTxRefusesTenantSwitch(t *testing.T) {
	d := openApp(t, 1)

	for name, stmt := range map[string]string{
		"set_config local":   `SELECT pg_catalog.set_config('app.tenant_id', $1, true)`,
		"set_config session": `SELECT pg_catalog.set_config('app.tenant_id', $1, false)`,
	} {
		t.Run(name, func(t *testing.T) {
			err := d.InTx(ctxFor(tenantA), func(ctx context.Context, tx Tx) error {
				if _, err := tx.Exec(ctx, stmt, tenantB.String()); err != nil {
					return err
				}
				_, err := tx.Exec(ctx, `UPDATE `+probeSchema+`.notes SET body = 'switched' WHERE id = $1`, noteOfB)
				return err
			})
			if !errors.Is(err, ErrTenantChanged) {
				t.Fatalf("err = %v, want ErrTenantChanged", err)
			}

			// Rolled back: B's note is untouched, and the connection is clean.
			var setting string
			if err := d.pool.QueryRow(context.Background(),
				`SELECT coalesce(current_setting('app.tenant_id', true), '')`).Scan(&setting); err != nil {
				t.Fatal(err)
			}
			if setting != "" {
				t.Fatalf("app.tenant_id = %q on the pooled connection after rollback, want empty", setting)
			}
		})
	}

	err := d.InTx(ctxFor(tenantB), func(ctx context.Context, tx Tx) error {
		var body string
		if err := tx.QueryRow(ctx, `SELECT body FROM `+probeSchema+`.notes WHERE id = $1`, noteOfB).Scan(&body); err != nil {
			return err
		}
		if body != "b1" {
			t.Errorf("tenant B's note body = %q after the refused switch, want b1", body)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// wantRLSViolation checks for a row-level security rejection specifically:
// SQLSTATE 42501 alone also covers a plain missing privilege.
func wantRLSViolation(t *testing.T, err error) {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "42501" || !strings.Contains(pgErr.Message, "row-level security") {
		t.Fatalf("err = %v, want a row-level security violation", err)
	}
}
