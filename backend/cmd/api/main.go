// Command api runs the NoNameProject HTTP backend.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/riverqueue/river"

	"github.com/ragbuaj/NoNameProject/backend/internal/auth"
	"github.com/ragbuaj/NoNameProject/backend/internal/config"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/access"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/approvals"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/assets"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/attachments"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/categories"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/disposals"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/employees"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/imports"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/jobtemplates"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/locations"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/meters"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/onboarding"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/organization"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/pm"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/stock"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/stocktakes"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/tenantconfig"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/transfers"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/users"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/vendors"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/workorders"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/workrequests"
	"github.com/ragbuaj/NoNameProject/backend/internal/httpapi"
	"github.com/ragbuaj/NoNameProject/backend/internal/idp"
	"github.com/ragbuaj/NoNameProject/backend/internal/storage"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

func main() {
	if err := run(); err != nil {
		slog.Error("backend stopped", slog.Any("error", err))
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	log := newLogger(cfg)
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// The pool connects lazily, so the app starts even if the database is
	// still booting; /readyz reports when it becomes reachable.
	database, err := db.Open(ctx, cfg.DB.URL())
	if err != nil {
		return err
	}
	defer database.Close()

	// Keycloak keys are fetched on the first request, so the app also starts
	// while Keycloak is still booting.
	verifier := auth.NewVerifier(auth.VerifierConfig{
		IssuerURL: cfg.Auth.IssuerURL,
		Audience:  cfg.Auth.Audience,
		JWKSURL:   cfg.Auth.JWKSURL,
		Clients:   cfg.Auth.Clients,
	})
	if cfg.Auth.AutoCreateUsers {
		log.Warn("AUTH_AUTO_CREATE_USERS is on: any valid token of an existing tenant creates a user (development only)")
	}
	authn := auth.Middleware(verifier, users.NewStore(database, cfg.Auth.AutoCreateUsers), log)

	// Roles and permissions live in the database (ADR-0015); grants are
	// cached per user for access.CacheTTL.
	resolver := access.NewResolver(database)
	accessSvc := httpapi.NewAccessService(access.NewStore(database, resolver), resolver)

	files := storage.NewS3(storage.S3Config{
		Endpoint: cfg.Storage.Endpoint, PublicEndpoint: cfg.Storage.PublicEndpoint, Region: cfg.Storage.Region,
		Bucket: cfg.Storage.Bucket, AccessKey: cfg.Storage.AccessKey.Reveal(), SecretKey: cfg.Storage.SecretKey.Reveal(),
		PathStyle: cfg.Storage.PathStyle,
	})
	if cfg.Storage.AutoCreateBucket {
		// Development only (config refuses it elsewhere). Failing here does not
		// stop the app: uploads fail until the storage service is up.
		if err := files.EnsureBucket(ctx); err != nil {
			log.Warn("could not create the storage bucket", slog.Any("error", err))
		}
	}

	// Bulk imports, approval SLA timers, work order hold timeouts, and periodic
	// PM work order generation run as River jobs on the same PostgreSQL
	// (ADR-0007). The workers start with the process and are stopped after the
	// HTTP server.
	importStore := imports.NewStore(database)
	approvalStore := approvals.NewStore(database, nil)
	woStore := workorders.NewStore(database, approvalStore, nil)
	pmStore := pm.NewStore(database)
	transferStore := transfers.NewStore(database, approvalStore)
	disposalStore := disposals.NewStore(database, approvalStore)
	stocktakeStore := stocktakes.NewStore(database, approvalStore)
	stockStore := stock.NewStore(database)
	workers := river.NewWorkers()
	imports.RegisterWorkers(workers, imports.NewRunner(importStore, files, log))
	approvals.RegisterWorkers(workers, approvalStore, log)
	workorders.RegisterWorkers(workers, woStore, log)
	pm.RegisterWorkers(workers, database, pmStore, log)
	jobs, err := database.NewJobs(workers, log, pm.PeriodicJobs()...)
	if err != nil {
		return err
	}
	approvalStore.SetJobs(jobs)
	woStore.SetJobs(jobs)
	pmStore.SetJobs(jobs)
	woStore.RegisterApprovalHook()
	transferStore.RegisterApprovalHook()
	disposalStore.RegisterApprovalHook()
	stocktakeStore.RegisterApprovalHook()
	if err := jobs.Start(ctx); err != nil {
		return err
	}
	defer func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer cancel()
		if err := jobs.Stop(stopCtx); err != nil {
			log.Warn("job workers did not stop in time", slog.Any("error", err))
		}
	}()

	idpAdmin := idp.NewKeycloakAdmin(idp.KeycloakConfig{
		BaseURL:      cfg.Auth.Admin.URL,
		Realm:        cfg.Auth.Admin.Realm,
		IssuerURL:    cfg.Auth.IssuerURL,
		ClientID:     cfg.Auth.Admin.ClientID,
		ClientSecret: cfg.Auth.Admin.ClientSecret,
		Logger:       log,
	})
	onboardingStore := onboarding.NewStore(database, resolver, idpAdmin, cfg.WebBaseURL)

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           httpapi.NewRouter(database, authn, organization.NewStore(database), accessSvc, employees.NewStore(database), categories.NewStore(database), locations.NewStore(database), vendors.NewStore(database), tenantconfig.NewStore(database), assets.NewStore(database), attachments.NewStore(database), meters.NewStore(database), imports.NewService(database, importStore, files, jobs), onboardingStore, approvalStore, workrequests.NewStore(database), woStore, jobtemplates.NewStore(database), pmStore, transferStore, disposalStore, stocktakeStore, stockStore, files, cfg.WebBaseURL, log),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	serveErr := make(chan error, 1)
	go func() {
		log.Info("backend listening", slog.String("addr", cfg.HTTPAddr), slog.String("env", string(cfg.Env)))
		serveErr <- srv.ListenAndServe()
	}()

	select {
	case err := <-serveErr:
		if !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("http server: %w", err)
		}
		return nil
	case <-ctx.Done():
	}

	log.Info("shutting down", slog.Duration("timeout", cfg.ShutdownTimeout))
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("graceful shutdown: %w", err)
	}
	return nil
}

func newLogger(cfg config.Config) *slog.Logger {
	var level slog.Level
	_ = level.UnmarshalText([]byte(cfg.LogLevel)) // already validated by config

	opts := &slog.HandlerOptions{Level: level}
	var h slog.Handler = slog.NewJSONHandler(os.Stdout, opts)
	if cfg.Env == config.EnvDevelopment {
		h = slog.NewTextHandler(os.Stdout, opts)
	}
	// Lines logged with a context (log.InfoContext) carry the tenant_id.
	return slog.New(tenant.NewLogHandler(h))
}
