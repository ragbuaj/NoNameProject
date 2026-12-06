//go:build integration

// Runs against the docker compose PostgreSQL with .env loaded:
//
//	make test-integration
package users

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ragbuaj/NoNameProject/backend/internal/auth"
	"github.com/ragbuaj/NoNameProject/backend/internal/config"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

const issuer = "http://localhost:8180/realms/itest"

var (
	ownerURL  string
	appDB     *db.DB
	tenantA   tenant.ID
	tenantB   tenant.ID
	suspended tenant.ID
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
		id     *tenant.ID
		slug   string
		status string
	}{
		{&tenantA, "users-a-" + suffix, "active"},
		{&tenantB, "users-b-" + suffix, "active"},
		{&suspended, "users-s-" + suffix, "suspended"},
	} {
		*t.id = tenant.MustParse(uuid.NewString())
		if err := asOwner(ctx, *t.id,
			`INSERT INTO public.tenants (id, slug, name, status) VALUES ($1, $2, $2, $3)`,
			t.id.String(), t.slug, t.status); err != nil {
			return 0, err
		}
	}
	defer cleanup()

	return m.Run(), nil
}

func cleanup() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, id := range []tenant.ID{tenantA, tenantB, suspended} {
		for _, sql := range []string{
			`DELETE FROM public.asset_conditions WHERE tenant_id = $1`,
			`DELETE FROM public.users WHERE tenant_id = $1`,
			// Every tenant gets built-in roles (00004).
			`DELETE FROM public.roles WHERE tenant_id = $1`,
			`DELETE FROM public.tenants WHERE id = $1`,
		} {
			if err := asOwner(ctx, id, sql, id.String()); err != nil {
				fmt.Fprintln(os.Stderr, "cleanup:", err)
			}
		}
	}
}

// asOwner runs one statement as the table owner with the tenant set,
// because FORCE ROW LEVEL SECURITY applies to the owner too.
func asOwner(ctx context.Context, id tenant.ID, sql string, args ...any) error {
	conn, err := pgx.Connect(ctx, ownerURL)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(ctx) }()
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('app.tenant_id', $1, true)`, id.String()); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, sql, args...)
		return err
	})
}

func identity(t tenant.ID) auth.Identity {
	return auth.Identity{Issuer: issuer, Subject: uuid.NewString(), Tenant: t, Email: "user@example.test", Name: "Test User"}
}

// resolve does what the middleware does: tenant from the token into ctx,
// then Resolve.
func resolve(s *Store, id auth.Identity) (auth.User, error) {
	return s.Resolve(tenant.WithID(context.Background(), id.Tenant), id)
}

func TestFirstLoginCreatesUserAndLaterLoginsReuseIt(t *testing.T) {
	s := NewStore(appDB, true)
	id := identity(tenantA)

	first, err := resolve(s, id)
	if err != nil {
		t.Fatalf("first login: %v", err)
	}
	if first.ID == uuid.Nil || first.EmployeeID != nil || first.Email != id.Email {
		t.Fatalf("first login user = %+v", first)
	}

	id.Email, id.Name = "renamed@example.test", "Renamed"
	again, err := resolve(s, id)
	if err != nil {
		t.Fatalf("second login: %v", err)
	}
	if again.ID != first.ID {
		t.Fatalf("second login got user %s, want %s", again.ID, first.ID)
	}

	err = appDB.InTx(tenant.WithID(context.Background(), tenantA), func(ctx context.Context, tx db.Tx) error {
		var email string
		var n int
		if err := tx.QueryRow(ctx, `SELECT email FROM public.users WHERE id = $1`, first.ID).Scan(&email); err != nil {
			return err
		}
		if email != "renamed@example.test" {
			t.Errorf("email = %q, want the updated one", email)
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM public.users WHERE idp_subject = $1`, id.Subject).Scan(&n); err != nil {
			return err
		}
		if n != 1 {
			t.Errorf("%d rows for one login, want 1", n)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestLoginOfOneTenantIsRejectedInAnother(t *testing.T) {
	s := NewStore(appDB, true)
	id := identity(tenantA)
	userA, err := resolve(s, id)
	if err != nil {
		t.Fatal(err)
	}

	// Same Keycloak login, token now claims tenant B.
	id.Tenant = tenantB
	if _, err := resolve(s, id); !errors.Is(err, auth.ErrTenantMismatch) {
		t.Fatalf("err = %v, want ErrTenantMismatch", err)
	}

	err = appDB.InTx(tenant.WithID(context.Background(), tenantB), func(ctx context.Context, tx db.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM public.users WHERE id = $1 OR idp_subject = $2`, userA.ID, id.Subject).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Errorf("tenant B sees %d rows of tenant A's user", n)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestUnknownTenantIsRejected(t *testing.T) {
	s := NewStore(appDB, true)
	if _, err := resolve(s, identity(tenant.MustParse(uuid.NewString()))); !errors.Is(err, auth.ErrUnknownTenant) {
		t.Fatalf("err = %v, want ErrUnknownTenant", err)
	}
}

func TestSuspendedTenantIsRejected(t *testing.T) {
	s := NewStore(appDB, true)
	if _, err := resolve(s, identity(suspended)); !errors.Is(err, auth.ErrTenantInactive) {
		t.Fatalf("err = %v, want ErrTenantInactive", err)
	}
}

func TestDisabledUserIsRejected(t *testing.T) {
	s := NewStore(appDB, true)
	id := identity(tenantA)
	u, err := resolve(s, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := asOwner(context.Background(), tenantA, `UPDATE public.users SET status = 'disabled' WHERE id = $1`, u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := resolve(s, id); !errors.Is(err, auth.ErrUserInactive) {
		t.Fatalf("err = %v, want ErrUserInactive", err)
	}
}

func TestWithoutAutoCreateUnknownUserIsRejected(t *testing.T) {
	s := NewStore(appDB, false)
	if _, err := resolve(s, identity(tenantA)); !errors.Is(err, auth.ErrUserInactive) {
		t.Fatalf("err = %v, want ErrUserInactive", err)
	}
}

func TestConcurrentFirstLoginsGetOneAccount(t *testing.T) {
	s := NewStore(appDB, true)
	id := identity(tenantA)

	const n = 8
	ids := make(chan uuid.UUID, n)
	errs := make(chan error, n)
	var wg sync.WaitGroup
	for range n {
		wg.Go(func() {
			u, err := resolve(s, id)
			if err != nil {
				errs <- err
				return
			}
			ids <- u.ID
		})
	}
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		t.Errorf("concurrent first login: %v", err)
	}
	var first uuid.UUID
	for got := range ids {
		if first == uuid.Nil {
			first = got
		} else if got != first {
			t.Fatalf("concurrent first logins got different users: %s and %s", first, got)
		}
	}
}

// The login lookup runs before any user context exists, so a site or
// department policy on users would hide a user's own row.
func TestUsersHasOnlyTenantPolicies(t *testing.T) {
	conn, err := pgx.Connect(context.Background(), ownerURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	rows, err := conn.Query(context.Background(),
		`SELECT policyname FROM pg_catalog.pg_policies WHERE schemaname = 'public' AND tablename = 'users' ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 2 || names[0] != "tenant_isolation" || names[1] != "tenant_rows" {
		t.Fatalf("users policies = %v, want only tenant_isolation and tenant_rows", names)
	}
}

func TestAppCannotMoveOrDeleteUsers(t *testing.T) {
	s := NewStore(appDB, true)
	u, err := resolve(s, identity(tenantA))
	if err != nil {
		t.Fatal(err)
	}
	ctx := tenant.WithID(context.Background(), tenantA)
	for _, sql := range []string{
		`INSERT INTO public.users (idp_issuer, idp_subject, employee_id) VALUES ('x', 'y', $1)`,
		`UPDATE public.users SET tenant_id = '` + tenantB.String() + `' WHERE id = $1`,
		`UPDATE public.users SET idp_subject = 'someone-else' WHERE id = $1`,
		`DELETE FROM public.users WHERE id = $1`,
	} {
		err := appDB.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
			_, err := tx.Exec(ctx, sql, u.ID)
			return err
		})
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
			t.Errorf("%s: err = %v, want insufficient_privilege (42501)", sql, err)
		}
	}
}
