package db

import (
	"context"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" database/sql driver for goose
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"

	"github.com/ragbuaj/NoNameProject/backend/migrations"
)

// AppRole is the group role the application logs in through
// (created by migrations/00001_tenants_rls.sql).
const AppRole = "app_runtime"

// Direction picks what Migrate does.
type Direction string

const (
	MigrateUp     Direction = "up"     // apply every pending migration
	MigrateDown   Direction = "down"   // roll back the latest migration
	MigrateStatus Direction = "status" // log applied and pending migrations
)

// Valid reports whether d is one of the known directions.
func (d Direction) Valid() bool {
	return d == MigrateUp || d == MigrateDown || d == MigrateStatus
}

// Migrate runs the embedded migrations with the owner account in url. A
// PostgreSQL advisory lock makes concurrent runs (several instances starting
// at once) wait for each other instead of racing.
func Migrate(ctx context.Context, url string, dir Direction, log *slog.Logger) error {
	if !dir.Valid() {
		return fmt.Errorf("migrate: unknown direction %q", dir)
	}

	conn, err := sql.Open("pgx", url)
	if err != nil {
		return fmt.Errorf("migrate: open: %w", err)
	}
	defer func() { _ = conn.Close() }()

	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return fmt.Errorf("migrate: lock: %w", err)
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, conn, migrations.FS, goose.WithSessionLocker(locker))
	if err != nil {
		return fmt.Errorf("migrate: load migrations: %w", err)
	}

	switch dir {
	case MigrateUp:
		results, err := provider.Up(ctx)
		var partial *goose.PartialError
		if errors.As(err, &partial) {
			results = partial.Applied
		}
		for _, r := range results {
			log.InfoContext(ctx, "migration applied", slog.String("file", r.Source.Path), slog.Duration("took", r.Duration))
		}
		if err != nil {
			return fmt.Errorf("migrate up: %w", err)
		}
		if len(results) == 0 {
			log.InfoContext(ctx, "no pending migrations")
		}
		// After goose, so app_runtime exists. Not rolled back by Down: the
		// job tables hold no business data and River upgrades them itself.
		if err := migrateRiver(ctx, url, log); err != nil {
			return err
		}
	case MigrateDown:
		r, err := provider.Down(ctx)
		if err != nil {
			return fmt.Errorf("migrate down: %w", err)
		}
		log.InfoContext(ctx, "migration rolled back", slog.String("file", r.Source.Path))
	case MigrateStatus:
		statuses, err := provider.Status(ctx)
		if err != nil {
			return fmt.Errorf("migrate status: %w", err)
		}
		for _, s := range statuses {
			log.InfoContext(ctx, "migration", slog.String("file", s.Source.Path), slog.String("state", string(s.State)))
		}
	}
	return nil
}

// EnsureDevAppLogin creates or updates the application's login role and makes
// it a member of AppRole. Production login roles are created by operations;
// this exists so a fresh development database works after `migrate up`.
//
// It refuses a role that is a superuser or can bypass RLS, because the
// tenant policies would not apply to it. The password is sent as a
// SCRAM-SHA-256 verifier, never as plain text, so it cannot end up in the
// server log through log_statement or an error's STATEMENT line.
func EnsureDevAppLogin(ctx context.Context, ownerURL, user, password string) error {
	if user == "" || password == "" {
		return errors.New("dev app login: user and password are required")
	}
	verifier, err := scramVerifier(password)
	if err != nil {
		return fmt.Errorf("dev app login: %w", err)
	}

	conn, err := pgx.Connect(ctx, ownerURL)
	if err != nil {
		return fmt.Errorf("dev app login: connect: %w", err)
	}
	defer func() { _ = conn.Close(ctx) }()

	// Test packages run in parallel and each calls this; concurrent role DDL
	// fails with "tuple concurrently updated". Closing releases the lock.
	if _, err := conn.Exec(ctx, `SELECT pg_catalog.pg_advisory_lock(pg_catalog.hashtext('nnp.dev_app_login'))`); err != nil {
		return fmt.Errorf("dev app login: lock: %w", err)
	}

	var exists, super, bypass bool
	err = conn.QueryRow(ctx,
		`SELECT true, rolsuper, rolbypassrls FROM pg_catalog.pg_roles WHERE rolname = $1`, user,
	).Scan(&exists, &super, &bypass)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("dev app login: look up role: %w", err)
	}
	if super || bypass {
		return fmt.Errorf("dev app login: role %q is a superuser or has BYPASSRLS; use a separate DB_USER for the app", user)
	}

	verb := "CREATE"
	if exists {
		verb = "ALTER"
	}
	// DDL takes no bind parameters; format() with %I and %L quotes the
	// identifier and the verifier literal inside the server.
	var stmts [2]string
	err = conn.QueryRow(ctx,
		`SELECT format('%s ROLE %I WITH LOGIN NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE NOREPLICATION PASSWORD %L', $1::text, $2::text, $3::text),
		        format('GRANT %I TO %I WITH INHERIT TRUE', $4::text, $2::text)`,
		verb, user, verifier, AppRole,
	).Scan(&stmts[0], &stmts[1])
	if err != nil {
		return fmt.Errorf("dev app login: build statements: %w", err)
	}
	for _, s := range stmts {
		if _, err := conn.Exec(ctx, s); err != nil {
			return fmt.Errorf("dev app login: %s role %q: %w", verb, user, sanitize(err))
		}
	}
	return nil
}

// sanitize keeps the server's message and code but drops the detail fields,
// which can quote the statement. Context and connection errors pass through.
func sanitize(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return fmt.Errorf("%s (SQLSTATE %s)", pgErr.Message, pgErr.Code)
	}
	return err
}

// scramVerifier builds the SCRAM-SHA-256 verifier PostgreSQL stores for a
// password (RFC 5802/7677), in the same format the server writes into
// pg_authid. The server accepts it in CREATE/ALTER ROLE ... PASSWORD and
// stores it as is.
func scramVerifier(password string) (string, error) {
	const iterations = 4096
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("salt: %w", err)
	}
	salted, err := pbkdf2.Key(sha256.New, password, salt, iterations, sha256.Size)
	if err != nil {
		return "", fmt.Errorf("derive key: %w", err)
	}
	mac := func(key []byte, msg string) []byte {
		h := hmac.New(sha256.New, key)
		h.Write([]byte(msg))
		return h.Sum(nil)
	}
	storedKey := sha256.Sum256(mac(salted, "Client Key"))
	serverKey := mac(salted, "Server Key")

	b64 := base64.StdEncoding.EncodeToString
	return fmt.Sprintf("SCRAM-SHA-256$%d:%s$%s:%s", iterations, b64(salt), b64(storedKey[:]), b64(serverKey)), nil
}

// migrateRiver creates or upgrades River's own tables with the owner login
// and grants them to AppRole. River versions its schema itself
// (river_migration), so this only applies what is missing. Its tables hold
// jobs, not tenant data, and have no tenant_id (docs/multi-tenancy.md).
// Under an advisory lock, because test packages and several instances may
// migrate at once.
func migrateRiver(ctx context.Context, url string, log *slog.Logger) error {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return fmt.Errorf("migrate river: open: %w", err)
	}
	defer pool.Close()

	conn, err := pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("migrate river: connect: %w", err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `SELECT pg_catalog.pg_advisory_lock(pg_catalog.hashtext('nnp.river_migrate'))`); err != nil {
		return fmt.Errorf("migrate river: lock: %w", err)
	}
	defer func() {
		_, _ = conn.Exec(context.WithoutCancel(ctx), `SELECT pg_catalog.pg_advisory_unlock(pg_catalog.hashtext('nnp.river_migrate'))`)
	}()

	migrator, err := rivermigrate.New(riverpgxv5.New(pool), nil)
	if err != nil {
		return fmt.Errorf("migrate river: %w", err)
	}
	res, err := migrator.Migrate(ctx, rivermigrate.DirectionUp, nil)
	if err != nil {
		return fmt.Errorf("migrate river: %w", err)
	}
	for _, v := range res.Versions {
		log.InfoContext(ctx, "river migration applied", slog.Int("version", v.Version))
	}

	// Every river_* table and sequence, whatever the River version added.
	// river_migration is schema metadata owned by migrations, so app_runtime
	// receives SELECT only (no INSERT/UPDATE/DELETE).
	_, err = conn.Exec(ctx, `
DO $$
DECLARE
    t text;
BEGIN
    FOR t IN SELECT tablename FROM pg_catalog.pg_tables
             WHERE schemaname = 'public' AND tablename LIKE 'river\_%'
               AND tablename <> 'river_migration' LOOP
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON public.%I TO app_runtime', t);
    END LOOP;
    IF EXISTS (SELECT 1 FROM pg_catalog.pg_tables
                WHERE schemaname = 'public' AND tablename = 'river_migration') THEN
        REVOKE INSERT, UPDATE, DELETE ON public.river_migration FROM app_runtime;
        GRANT SELECT ON public.river_migration TO app_runtime;
    END IF;
    FOR t IN SELECT sequencename FROM pg_catalog.pg_sequences
             WHERE schemaname = 'public' AND sequencename LIKE 'river\_%' LOOP
        EXECUTE format('GRANT USAGE, SELECT ON SEQUENCE public.%I TO app_runtime', t);
    END LOOP;
END
$$`)
	if err != nil {
		return fmt.Errorf("migrate river: grant: %w", sanitize(err))
	}
	return nil
}
