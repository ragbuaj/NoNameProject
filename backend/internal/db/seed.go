package db

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// DevTenant is a demo tenant for local development. Its id matches the
// tenant_id attribute of the demo users in keycloak/realm-nonameproject-dev.json.
type DevTenant struct {
	ID   string
	Slug string
	Name string
}

// DevTenants are created by `go run ./cmd/migrate seed-dev`.
var DevTenants = []DevTenant{
	{ID: "a0000000-0000-4000-8000-00000000000a", Slug: "demo-a", Name: "Demo A (dev)"},
	{ID: "b0000000-0000-4000-8000-00000000000b", Slug: "demo-b", Name: "Demo B (dev)"},
}

// SeedDevTenants inserts DevTenants as the table owner (the app role may
// only read tenants). It is idempotent, and fails instead of touching a
// tenant whose id or slug is already used differently. Callers must allow
// it only when APP_ENV=development.
func SeedDevTenants(ctx context.Context, ownerURL string) error {
	conn, err := pgx.Connect(ctx, ownerURL)
	if err != nil {
		return fmt.Errorf("db: seed: connect: %w", sanitize(err))
	}
	defer func() {
		// A fresh context: ctx may already be cancelled (Ctrl+C).
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = conn.Close(closeCtx)
	}()

	for _, t := range DevTenants {
		err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
			// FORCE ROW LEVEL SECURITY binds the owner too (unless it is a
			// superuser), so act as the tenant being seeded.
			if _, err := tx.Exec(ctx, "SELECT pg_catalog.set_config('app.tenant_id', $1, true)", t.ID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx,
				`INSERT INTO public.tenants (id, slug, name) VALUES ($1, $2, $3) ON CONFLICT (id) DO NOTHING`,
				t.ID, t.Slug, t.Name); err != nil {
				return err
			}
			var slug string
			if err := tx.QueryRow(ctx, `SELECT slug FROM public.tenants WHERE id = $1`, t.ID).Scan(&slug); err != nil {
				return err
			}
			if slug != t.Slug {
				return fmt.Errorf("tenant %s exists with slug %q, want %q; not touching it", t.ID, slug, t.Slug)
			}
			return nil
		})
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return fmt.Errorf("db: seed tenant %s: slug already used by another tenant; not touching it", t.Slug)
		}
		if err != nil {
			return fmt.Errorf("db: seed tenant %s: %w", t.Slug, err)
		}
	}
	return nil
}
