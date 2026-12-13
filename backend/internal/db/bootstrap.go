package db

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ragbuaj/NoNameProject/backend/internal/db/audit"
)

// ErrBootstrapTarget means GrantTenantAdmin found no active user with that
// id in the tenant.
var ErrBootstrapTarget = errors.New("db: no such active user in this tenant")

// GrantTenantAdmin gives user the built-in Admin Tenant role over the whole
// tenant, as the table owner. It is the platform's way to hand a new tenant
// its first administrator; after that, admins manage roles through the API.
// Idempotent.
func GrantTenantAdmin(ctx context.Context, ownerURL string, tenantID, userID uuid.UUID) error {
	conn, err := pgx.Connect(ctx, ownerURL)
	if err != nil {
		return fmt.Errorf("db: grant admin: connect: %w", sanitize(err))
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = conn.Close(closeCtx)
	}()

	return pgx.BeginTxFunc(ctx, conn, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		// Act as the tenant: FORCE ROW LEVEL SECURITY binds a non-superuser
		// owner too, and every lookup below names the tenant explicitly in
		// case the owner is a superuser (which skips RLS).
		if _, err := tx.Exec(ctx, "SELECT pg_catalog.set_config('app.tenant_id', $1, true)", tenantID.String()); err != nil {
			return err
		}
		return GrantTenantAdminTx(ctx, tx, tenantID, userID)
	})
}

// GrantTenantAdminTx assigns the built-in Admin Tenant role over the whole
// tenant to userID inside the caller's transaction (which must already have
// app.tenant_id set to tenantID). Idempotent; returns ErrBootstrapTarget if
// userID is not an active user in tenantID.
func GrantTenantAdminTx(ctx context.Context, tx Tx, tenantID, userID uuid.UUID) error {
	// A disabled user would not count as an active admin.
	var exists bool
	if err := tx.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM public.users WHERE tenant_id = $1 AND id = $2 AND status = 'active')`, tenantID, userID,
	).Scan(&exists); err != nil {
		return fmt.Errorf("db: grant admin: %w", sanitize(err))
	}
	if !exists {
		return ErrBootstrapTarget
	}
	var role uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM public.roles WHERE tenant_id = $1 AND builtin_key = 'tenant_admin'`, tenantID).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		return errors.New("db: grant admin: the tenant has no built-in Admin Tenant role; is migration 00004 applied?")
	}
	if err != nil {
		return fmt.Errorf("db: grant admin: %w", sanitize(err))
	}
	// ON CONFLICT: running it twice is harmless.
	var assignment uuid.UUID
	err = tx.QueryRow(ctx, `
		INSERT INTO public.user_role_assignments (tenant_id, user_id, role_id, scope_type, department_mode)
		VALUES ($1, $2, $3, 'TENANT', 'ALL')
		ON CONFLICT DO NOTHING
		RETURNING id`, tenantID, userID, role).Scan(&assignment)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // already an admin: nothing changed, nothing to record
	}
	if err != nil {
		return fmt.Errorf("db: grant admin: %w", sanitize(err))
	}
	// The platform is the actor (no user): the tenant had nobody to ask.
	return audit.Record(ctx, tx, audit.Entry{
		Action: "role_assignment.created", EntityType: "role_assignment", EntityID: assignment,
		Data: map[string]any{"user_id": userID.String(), "role_id": role.String(), "scope": map[string]any{"type": "TENANT"}, "bootstrap": true},
	})
}
