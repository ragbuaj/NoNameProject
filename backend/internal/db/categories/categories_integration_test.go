//go:build integration

// Runs against the docker compose PostgreSQL with .env loaded
// (make test-integration). The store runs as the real app login, so grants
// and RLS are the production ones.
package categories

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

	"github.com/ragbuaj/NoNameProject/backend/internal/config"
	"github.com/ragbuaj/NoNameProject/backend/internal/customfields"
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
	}{{&tenantA, "cat-a-" + suffix}, {&tenantB, "cat-b-" + suffix}} {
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
			for _, table := range []string{"asset_categories", "asset_conditions"} {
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

func input(code string, fields ...customfields.Def) Input {
	return Input{Code: code, Name: "Kategori " + code, Fields: fields, IsActive: true}
}

var chassis = customfields.Def{Key: "chassis_no", Label: "No. Rangka", Type: customfields.TypeText, Required: true}

func TestCreateReadUpdateDelete(t *testing.T) {
	s, ctx := NewStore(appDB), ctxOf(tenantA)
	fuel := customfields.Def{Key: "fuel", Label: "BBM", Type: customfields.TypeChoice, Options: []string{"Solar"}}
	c, err := s.CreateCategory(ctx, input("VEH", chassis, fuel))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	got, err := s.GetCategory(ctx, c.ID)
	if err != nil || len(got.Fields) != 2 || got.Fields[1].Options[0] != "Solar" || !got.Fields[0].Required || got.Version != 1 {
		t.Fatalf("get = %+v, %v", got, err)
	}
	if _, err := s.CreateCategory(ctx, input("VEH")); !errors.Is(err, ErrCodeTaken) {
		t.Errorf("duplicate code = %v", err)
	}

	archived := fuel
	archived.Archived = true
	up, err := s.UpdateCategory(ctx, c.ID, 1, input("VEH", chassis, archived))
	if err != nil || up.Version != 2 || !up.Fields[1].Archived {
		t.Fatalf("update = %+v, %v", up, err)
	}
	if _, err := s.UpdateCategory(ctx, c.ID, 1, input("VEH", chassis, archived)); !errors.Is(err, ErrVersionConflict) {
		t.Errorf("stale version = %v", err)
	}
	var fields *FieldsError
	if _, err := s.UpdateCategory(ctx, c.ID, 2, input("VEH", chassis)); !errors.As(err, &fields) || fields.Fields["fields"] != "removed" {
		t.Errorf("removing a field = %v", err)
	}
	if _, err := s.UpdateCategory(ctx, uuid.New(), 1, input("X")); !errors.Is(err, ErrNotFound) {
		t.Errorf("update unknown = %v", err)
	}

	if err := s.DeleteCategory(ctx, c.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if err := s.DeleteCategory(ctx, c.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete again = %v", err)
	}
	if list, err := s.ListCategories(ctx); err != nil || len(list) != 0 {
		t.Errorf("list = %v, %v", list, err)
	}
}

func TestOtherTenantSeesNothing(t *testing.T) {
	s := NewStore(appDB)
	c, err := s.CreateCategory(ctxOf(tenantA), input("ISO", chassis))
	if err != nil {
		t.Fatal(err)
	}
	b := ctxOf(tenantB)
	if list, err := s.ListCategories(b); err != nil || len(list) != 0 {
		t.Errorf("list = %v, %v", list, err)
	}
	if _, err := s.GetCategory(b, c.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("get = %v", err)
	}
	if _, err := s.UpdateCategory(b, c.ID, 1, input("ISO", chassis)); !errors.Is(err, ErrNotFound) {
		t.Errorf("update = %v", err)
	}
	if err := s.DeleteCategory(b, c.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete = %v", err)
	}
	// Codes are unique per tenant only.
	if _, err := s.CreateCategory(b, input("ISO")); err != nil {
		t.Errorf("same code in another tenant = %v", err)
	}
}

// While an asset write holds the category, its definitions cannot change.
func TestLockForUseBlocksDefinitionChanges(t *testing.T) {
	s, ctx := NewStore(appDB), ctxOf(tenantA)
	c, err := s.CreateCategory(ctx, input("LOCK", chassis))
	if err != nil {
		t.Fatal(err)
	}
	err = appDB.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		got, err := LockForUse(ctx, tx, c.ID)
		if err != nil || len(got.Fields) != 1 {
			return fmt.Errorf("lock = %+v, %w", got, err)
		}
		// Another connection: a context without this transaction.
		_, err = s.UpdateCategory(ctxOf(tenantA), c.ID, 1, input("LOCK", chassis))
		if !errors.Is(err, ErrBusy) {
			return fmt.Errorf("update while locked = %w", err)
		}
		_, err = LockForUse(ctx, tx, uuid.New())
		if !errors.Is(err, ErrNotFound) {
			return fmt.Errorf("lock unknown = %w", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestCategoriesPerTenantAreCapped(t *testing.T) {
	s, ctx := NewStore(appDB), ctxOf(tenantB)
	if err := asOwner(context.Background(), tenantB, func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), `INSERT INTO public.asset_categories (code, name)
			SELECT 'CAP' || i, 'n' FROM generate_series(1, $1::int) i`, MaxPerTenant)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateCategory(ctx, input("ONEMORE")); !errors.Is(err, ErrLimit) {
		t.Errorf("create over the limit = %v", err)
	}
}

// The constraints hold even without the Go checks.
func TestDatabaseGuards(t *testing.T) {
	for name, sql := range map[string]string{
		"fields not an array": `INSERT INTO public.asset_categories (code, name, fields) VALUES ('G1', 'n', '{}')`,
		"too many fields":     `INSERT INTO public.asset_categories (code, name, fields) SELECT 'G2', 'n', jsonb_agg(i) FROM generate_series(1, 51) i`,
		"blank name":          `INSERT INTO public.asset_categories (code, name) VALUES ('G3', ' ')`,
		"bad code":            `INSERT INTO public.asset_categories (code, name) VALUES ('a b', 'n')`,
	} {
		err := asOwner(context.Background(), tenantA, func(tx pgx.Tx) error {
			_, err := tx.Exec(context.Background(), sql)
			return err
		})
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != "23514" {
			t.Errorf("%s: %v, want check_violation", name, err)
		}
	}
}
