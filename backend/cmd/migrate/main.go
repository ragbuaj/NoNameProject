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
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/config"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/onboarding"
)

func main() {
	log := newLogger(os.Getenv("APP_ENV"), os.Stdout)
	if err := run(log, os.Args[1:]); err != nil {
		log.Error("migrate failed", slog.Any("error", err))
		os.Exit(1)
	}
}

func newLogger(appEnv string, w io.Writer) *slog.Logger {
	if config.Environment(strings.TrimSpace(appEnv)) == config.EnvDevelopment {
		return slog.New(slog.NewTextHandler(w, nil))
	}
	return slog.New(slog.NewJSONHandler(w, nil))
}

const usage = "usage: migrate up|status|down|seed-dev|grant-admin <tenant-id> <user-id>|onboard [flags]"

func run(log *slog.Logger, args []string) error {
	if len(args) >= 1 && args[0] == "onboard" {
		return onboardTenant(log, args[1:])
	}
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

// onboardTenant atomically creates a new tenant, its first company, root site,
// optional department, built-in roles, default config catalog, and first Admin Tenant.
func onboardTenant(log *slog.Logger, args []string) error {
	fs := flag.NewFlagSet("onboard", flag.ContinueOnError)
	var in onboarding.OnboardTenantInput
	var rawTenantID string
	fs.StringVar(&rawTenantID, "tenant-id", "", "optional tenant UUID (generated if empty)")
	fs.StringVar(&in.Slug, "slug", "", "tenant slug (lowercase letters, digits, hyphens)")
	fs.StringVar(&in.Name, "name", "", "tenant display name")
	fs.StringVar(&in.Setup.CompanyCode, "company-code", "", "initial company code")
	fs.StringVar(&in.Setup.CompanyName, "company-name", "", "initial company name")
	fs.StringVar(&in.Setup.SiteCode, "site-code", "", "initial root site code")
	fs.StringVar(&in.Setup.SiteName, "site-name", "", "initial root site name")
	fs.StringVar(&in.Setup.DepartmentCode, "dept-code", "", "optional initial department code")
	fs.StringVar(&in.Setup.DepartmentName, "dept-name", "", "optional initial department name")
	fs.StringVar(&in.AdminIssuer, "admin-issuer", "", "optional first admin OIDC issuer URL")
	fs.StringVar(&in.AdminSubject, "admin-subject", "", "optional first admin OIDC subject")
	fs.StringVar(&in.AdminEmail, "admin-email", "", "optional first admin email")
	fs.StringVar(&in.AdminName, "admin-name", "", "optional first admin display name")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if rawTenantID != "" {
		id, err := uuid.Parse(rawTenantID)
		if err != nil || id == uuid.Nil {
			return fmt.Errorf("onboard: invalid --tenant-id %q", rawTenantID)
		}
		in.TenantID = id
	}
	cfg, err := config.LoadMigrate()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	res, err := onboarding.OnboardTenant(ctx, cfg.DB.URL(), in)
	if err != nil {
		return err
	}
	log.Info("tenant onboarded",
		slog.String("tenant_id", res.TenantID.String()),
		slog.String("slug", res.TenantSlug),
		slog.String("company_id", res.CompanyID.String()),
		slog.String("site_id", res.SiteID.String()),
	)
	return nil
}
