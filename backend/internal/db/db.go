// Package db is the only way the application reaches PostgreSQL.
//
// Tenant data is read and written inside InTx, which opens a transaction and
// runs set_config('app.tenant_id', <tenant>, true) as its first statement.
// The "true" makes it SET LOCAL: the value ends with the transaction, so it
// never stays on a pooled connection for the next request. Row-Level
// Security policies (migrations/00001_tenants_rls.sql) read that value, so a
// query sees only rows of the tenant in the request context, and a query that
// somehow runs without it sees no rows at all.
//
// The connection pool is unexported and lint (depguard in .golangci.yml)
// forbids importing pgx outside this package, so there is no second path to
// the database that skips the tenant.
package db

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

// ErrNoTenant is returned by InTx when the context carries no tenant.
var ErrNoTenant = tenant.ErrMissing

// ErrNoRows is pgx.ErrNoRows, so code outside this package (which may not
// import pgx) can still check for "not found".
var ErrNoRows = pgx.ErrNoRows

// Tx is what a transaction function may do: run statements. It matches the
// DBTX interface that sqlc generates for pgx, so generated queries take it
// directly. Commit, rollback, and the raw connection stay with InTx.
type Tx interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// DB wraps the connection pool.
type DB struct {
	pool *pgxpool.Pool
}

// Open creates the pool. It connects lazily, so the app starts even while the
// database is still booting.
func Open(ctx context.Context, url string) (*DB, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("db: parse connection settings: %w", err)
	}
	return openWithConfig(ctx, cfg)
}

func openWithConfig(ctx context.Context, cfg *pgxpool.Config) (*DB, error) {
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("db: create pool: %w", err)
	}
	return &DB{pool: pool}, nil
}

// Close closes every connection in the pool.
func (d *DB) Close() { d.pool.Close() }

// ErrUnsafeRole means the application logged in with a role that could skip
// Row-Level Security: a superuser, a role with BYPASSRLS, a member of such a
// role (reachable with SET ROLE), or a member of the owner of an RLS table
// (an owner can disable RLS on its tables).
var ErrUnsafeRole = errors.New("db: login role can bypass row-level security; connect as a plain member of " + AppRole)

// ErrTenantChanged means app.tenant_id no longer matched the request's tenant
// at the end of the transaction; the transaction is rolled back.
var ErrTenantChanged = errors.New("db: app.tenant_id was changed inside the transaction")

// ErrNestedTx means InTx was called from inside another InTx. That would take
// a second pool connection outside the first transaction (and can deadlock a
// small pool); pass the Tx down instead.
var ErrNestedTx = errors.New("db: InTx called inside InTx; pass the Tx down instead")

// unsafeRoleQuery is true when current_user can escape RLS in any of the
// ways ErrUnsafeRole lists. pg_has_role(..., 'MEMBER') also covers the role
// itself.
const unsafeRoleQuery = `
SELECT EXISTS (
         SELECT 1 FROM pg_catalog.pg_roles r
         WHERE (r.rolsuper OR r.rolbypassrls)
           AND pg_catalog.pg_has_role(current_user, r.oid, 'MEMBER'))
    OR EXISTS (
         SELECT 1 FROM pg_catalog.pg_class c
         WHERE c.relrowsecurity
           AND pg_catalog.pg_has_role(current_user, c.relowner, 'MEMBER'))`

// Ping checks that the database answers and that the login role is subject
// to Row-Level Security. It reads no tenant data. The readiness probe calls
// it, so a misconfigured DB_USER keeps the instance out of rotation.
func (d *DB) Ping(ctx context.Context) error {
	var unsafe bool
	if err := d.pool.QueryRow(ctx, unsafeRoleQuery).Scan(&unsafe); err != nil {
		return fmt.Errorf("db: ping: %w", err)
	}
	if unsafe {
		return ErrUnsafeRole
	}
	return nil
}

type inTxKey struct{}

// InTx runs fn in a transaction bound to the tenant in ctx. It commits when
// fn returns nil and rolls back when fn returns an error or panics. Errors
// from fn come back unwrapped, so errors.Is(err, db.ErrNoRows) still works.
// Do not call InTx again inside fn; use the Tx you were given.
//
//	err := database.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
//		return queries.New(tx).CreateAsset(ctx, params)
//	})
func (d *DB) InTx(ctx context.Context, fn func(ctx context.Context, tx Tx) error) error {
	id, err := tenant.FromContext(ctx)
	if err != nil {
		return fmt.Errorf("db: %w", err)
	}
	if ctx.Value(inTxKey{}) != nil {
		return ErrNestedTx
	}

	// Pinned to READ COMMITTED (each statement sees rows committed before
	// it), whatever the database default is; code such as the users
	// first-login upsert relies on it.
	tx, err := d.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return fmt.Errorf("db: begin: %w", err)
	}
	// No-op after a successful commit; otherwise (error or panic) it rolls
	// back. WithoutCancel so a cancelled request still releases the
	// connection cleanly.
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	// set_config with is_local=true is SET LOCAL that accepts a bind
	// parameter, so the value never goes through string building.
	if _, err := tx.Exec(ctx, "SELECT pg_catalog.set_config('app.tenant_id', $1, true)", id.String()); err != nil {
		return fmt.Errorf("db: set tenant: %w", err)
	}

	if err := fn(context.WithValue(ctx, inTxKey{}, true), tx); err != nil {
		return err
	}

	// Refuse to commit if fn switched the tenant (set_config or SET, local
	// or session level): its writes may belong to another tenant, and a
	// session-level SET would stay on the pooled connection.
	var same bool
	if err := tx.QueryRow(ctx,
		"SELECT coalesce(pg_catalog.current_setting('app.tenant_id', true), '') = $1", id.String(),
	).Scan(&same); err != nil {
		return fmt.Errorf("db: check tenant: %w", err)
	}
	if !same {
		return ErrTenantChanged
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("db: commit: %w", err)
	}
	return nil
}
