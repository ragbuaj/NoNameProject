// Command migrate applies the database migrations in backend/migrations.
//
//	go run ./cmd/migrate up      # apply pending migrations
//	go run ./cmd/migrate status  # list applied and pending migrations
//	go run ./cmd/migrate down    # roll back the latest one (development only)
//	go run ./cmd/migrate seed-dev # demo tenants for the dev Keycloak users (development only)
//	go run ./cmd/migrate grant-admin <tenant-id> <user-id> # first Admin Tenant of a tenant
//
// It connects as the table owner (DB_MIGRATE_USER), never as the app login.
// In development, `up` also creates the app login (DB_USER) as a member of
// the app_runtime role, so a fresh database is ready for the backend.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/config"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(log, os.Args[1:]); err != nil {
		log.Error("migrate failed", slog.Any("error", err))
		os.Exit(1)
	}
}

const usage = "usage: migrate up|status|down|seed-dev|grant-admin <tenant-id> <user-id>"

func run(log *slog.Logger, args []string) error {
	if len(args) == 3 && args[0] == "grant-admin" {
		return grantAdmin(log, args[1], args[2])
	}
	if len(args) != 1 {
		return errors.New(usage)
	}

	cfg, err := config.LoadMigrate()
	if err != nil {
		return err
	}

	if args[0] == "seed-dev" {
		return seedDev(log, cfg)
	}
	dir := db.Direction(args[0])
	if !dir.Valid() {
		return errors.New(usage)
	}
	if dir == db.MigrateDown && cfg.Env != config.EnvDevelopment {
		return fmt.Errorf("down is only allowed when APP_ENV=development, got %q", cfg.Env)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := db.Migrate(ctx, cfg.DB.URL(), dir, log); err != nil {
		return err
	}

	if dir == db.MigrateUp && cfg.Env == config.EnvDevelopment {
		if err := db.EnsureDevAppLogin(ctx, cfg.DB.URL(), cfg.AppUser, cfg.AppPassword.Reveal()); err != nil {
			return err
		}
		log.Info("app login ready", slog.String("user", cfg.AppUser), slog.String("role", db.AppRole))
	}
	return nil
}

// grantAdmin gives a user the built-in Admin Tenant role. A new tenant has
// nobody who may assign roles, so the platform names the first admin; the
// user must have signed in once (users row). Allowed in every environment
// and logged, as a platform operation.
func grantAdmin(log *slog.Logger, rawTenant, rawUser string) error {
	tenantID, err := uuid.Parse(rawTenant)
	if err != nil || tenantID == uuid.Nil {
		return fmt.Errorf("grant-admin: invalid tenant id %q", rawTenant)
	}
	userID, err := uuid.Parse(rawUser)
	if err != nil || userID == uuid.Nil {
		return fmt.Errorf("grant-admin: invalid user id %q", rawUser)
	}
	cfg, err := config.LoadMigrate()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := db.GrantTenantAdmin(ctx, cfg.DB.URL(), tenantID, userID); err != nil {
		return err
	}
	// The audit row (actor: the platform) is written by GrantTenantAdmin.
	log.Info("admin tenant granted", slog.String("tenant", tenantID.String()), slog.String("user", userID.String()))
	return nil
}

// seedDev creates the demo tenants the dev Keycloak users belong to. Never
// outside development: fixed, publicly known tenant ids must not reach a
// real database.
func seedDev(log *slog.Logger, cfg config.MigrateConfig) error {
	if cfg.Env != config.EnvDevelopment {
		return fmt.Errorf("seed-dev is only allowed when APP_ENV=development, got %q", cfg.Env)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := db.SeedDevTenants(ctx, cfg.DB.URL()); err != nil {
		return err
	}
	for _, t := range db.DevTenants {
		log.Info("dev tenant ready", slog.String("slug", t.Slug), slog.String("id", t.ID))
	}
	return nil
}
