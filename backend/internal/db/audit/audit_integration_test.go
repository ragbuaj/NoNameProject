//go:build integration

// Runs against the docker compose PostgreSQL with .env loaded:
//
//	make test-integration
//
// The helper runs as the real app login (DB_USER), so grants, RLS and the
// append-only guards are the production ones.
package audit_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ragbuaj/NoNameProject/backend/internal/config"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/audit"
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
	}{{&tenantA, "aud-a-" + suffix}, {&tenantB, "aud-b-" + suffix}} {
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
			// The log cannot be deleted, not even by the owner: a test tenant
			// is the one place where the guard is lifted, for this transaction.
			for _, sql := range []string{
				`ALTER TABLE public.audit_log DISABLE TRIGGER audit_log_append_only`,
				`DELETE FROM public.audit_log WHERE tenant_id = public.current_tenant_id()`,
				`ALTER TABLE public.audit_log ENABLE TRIGGER audit_log_append_only`,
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

// asOwner runs fn as the table owner with the tenant set (FORCE ROW LEVEL
// SECURITY binds a non-superuser owner too).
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

// write appends one row as the application, in its own transaction.
func write(t *testing.T, id tenant.ID, e audit.Entry) {
	t.Helper()
	err := appDB.InTx(ctxOf(id), func(ctx context.Context, tx db.Tx) error { return audit.Record(ctx, tx, e) })
	if err != nil {
		t.Fatal(err)
	}
}

func count(t *testing.T, id tenant.ID, where string, args ...any) int {
	t.Helper()
	var n int
	err := appDB.InTx(ctxOf(id), func(ctx context.Context, tx db.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM public.audit_log WHERE `+where, args...).Scan(&n)
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func isPrivilegeError(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "42501"
}

func TestAuditLogIsAppendOnly(t *testing.T) {
	entity := uuid.New()
	write(t, tenantA, audit.Entry{
		Actor: uuid.New(), Action: "asset.created", EntityType: "asset", EntityID: entity,
		Data: map[string]any{"asset_code": "A-1"},
	})

	app := func(sql string, args ...any) error {
		return appDB.InTx(ctxOf(tenantA), func(ctx context.Context, tx db.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
	}
	owner := func(sql string, args ...any) error {
		return asOwner(context.Background(), tenantA, func(tx pgx.Tx) error {
			_, err := tx.Exec(context.Background(), sql, args...)
			return err
		})
	}
	for _, c := range []struct {
		name string
		sql  string
		args []any
	}{
		{"update", `UPDATE public.audit_log SET action = 'asset.deleted' WHERE entity_id = $1`, []any{entity}},
		{"update of the tenant", `UPDATE public.audit_log SET tenant_id = tenant_id WHERE entity_id = $1`, []any{entity}},
		{"delete", `DELETE FROM public.audit_log WHERE entity_id = $1`, []any{entity}},
		{"truncate", `TRUNCATE public.audit_log`, nil},
	} {
		// The application role has no UPDATE, DELETE or TRUNCATE privilege.
		if err := app(c.sql, c.args...); !isPrivilegeError(err) {
			t.Errorf("app %s = %v, want permission denied", c.name, err)
		}
		// The owner has the privilege, so the trigger is what stops it.
		err := owner(c.sql, c.args...)
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != "42501" || !strings.Contains(pg.Message, "append-only") {
			t.Errorf("owner %s = %v, want the append-only trigger", c.name, err)
		}
	}
	if n := count(t, tenantA, `entity_id = $1 AND action = 'asset.created'`, entity); n != 1 {
		t.Errorf("row after the attempts: count = %d, want 1", n)
	}
}

func TestAuditRowRollsBackWithTheChange(t *testing.T) {
	entity := uuid.New()
	boom := errors.New("the change failed")
	err := appDB.InTx(ctxOf(tenantA), func(ctx context.Context, tx db.Tx) error {
		if err := audit.Record(ctx, tx, audit.Entry{
			Actor: uuid.New(), Action: "role.created", EntityType: "role", EntityID: entity,
		}); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	if n := count(t, tenantA, `entity_id = $1`, entity); n != 0 {
		t.Errorf("rolled-back change left %d audit rows", n)
	}
}

func TestAuditLogIsPerTenant(t *testing.T) {
	entity := uuid.New()
	write(t, tenantA, audit.Entry{Actor: uuid.New(), Action: "role.created", EntityType: "role", EntityID: entity})

	if n := count(t, tenantB, `entity_id = $1`, entity); n != 0 {
		t.Errorf("tenant B sees %d rows of tenant A", n)
	}
	// The tenant id is not something the application may set: it comes from
	// the transaction. Naming another tenant is refused by the grants.
	err := appDB.InTx(ctxOf(tenantB), func(ctx context.Context, tx db.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO public.audit_log (tenant_id, action, entity_type) VALUES ($1, 'role.created', 'role')`,
			tenantA.String())
		return err
	})
	if !isPrivilegeError(err) {
		t.Errorf("insert for another tenant = %v, want permission denied", err)
	}
}

func TestPlatformActorIsNull(t *testing.T) {
	entity := uuid.New()
	write(t, tenantA, audit.Entry{Action: "role_assignment.created", EntityType: "role_assignment", EntityID: entity})
	if n := count(t, tenantA, `entity_id = $1 AND actor_user_id IS NULL`, entity); n != 1 {
		t.Errorf("platform rows = %d, want 1", n)
	}
}

func TestSensitiveDataNeverReachesTheLog(t *testing.T) {
	entity := uuid.New()
	err := appDB.InTx(ctxOf(tenantA), func(ctx context.Context, tx db.Tx) error {
		return audit.Record(ctx, tx, audit.Entry{
			Actor: uuid.New(), Action: "vendor.updated", EntityType: "vendor", EntityID: entity,
			Data: map[string]any{"contact_email": "x@example.test", "tax_id": "00.000.000.0-000.000"},
		})
	})
	if !errors.Is(err, audit.ErrSensitiveKey) {
		t.Errorf("err = %v, want ErrSensitiveKey", err)
	}
	if n := count(t, tenantA, `entity_id = $1`, entity); n != 0 {
		t.Errorf("sensitive entry wrote %d rows", n)
	}
	// The size cap and the name format are also enforced by the database.
	var pg *pgconn.PgError
	huge := strings.Repeat("x", 9000)
	err = appDB.InTx(ctxOf(tenantA), func(ctx context.Context, tx db.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO public.audit_log (action, entity_type, data) VALUES ('a.b', 'a', jsonb_build_object('note', $1::text))`, huge)
		return err
	})
	if !errors.As(err, &pg) || pg.ConstraintName != "audit_log_data_check" {
		t.Errorf("oversized data = %v", err)
	}
	err = appDB.InTx(ctxOf(tenantA), func(ctx context.Context, tx db.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO public.audit_log (action, entity_type) VALUES ('Bad Action', 'a')`)
		return err
	})
	if !errors.As(err, &pg) || pg.ConstraintName != "audit_log_action_check" {
		t.Errorf("bad action = %v", err)
	}
}
