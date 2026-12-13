//go:build integration

package jobtemplates_test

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

	"github.com/ragbuaj/NoNameProject/backend/internal/config"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/categories"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/jobtemplates"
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
	for _, tc := range []struct {
		id   *tenant.ID
		slug string
	}{{&tenantA, "jt-a-" + suffix}, {&tenantB, "jt-b-" + suffix}} {
		*tc.id = tenant.MustParse(uuid.NewString())
		if err := asOwner(ctx, *tc.id, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `INSERT INTO public.tenants (id, slug, name) VALUES ($1, $2, $2)`, tc.id.String(), tc.slug)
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
			if _, err := tx.Exec(ctx, `ALTER TABLE public.audit_log DISABLE TRIGGER audit_log_append_only`); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM public.audit_log WHERE tenant_id = $1::uuid`, id.String()); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `ALTER TABLE public.audit_log ENABLE TRIGGER audit_log_append_only`); err != nil {
				return err
			}
			for _, table := range []string{
				"job_template_tools", "job_template_parts", "job_template_tasks", "job_templates",
				"asset_categories", "users",
			} {
				if _, err := tx.Exec(ctx, `DELETE FROM public.`+table+` WHERE tenant_id = $1::uuid`, id.String()); err != nil {
					return fmt.Errorf("%s: %w", table, err)
				}
			}
			_, err := tx.Exec(ctx, `DELETE FROM public.tenants WHERE id = $1::uuid`, id.String())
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
		if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, id.String()); err != nil {
			return err
		}
		return fn(tx)
	})
}

func seedUser(t *testing.T, ctx context.Context, tid tenant.ID, subject, name string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := asOwner(ctx, tid, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			INSERT INTO public.users (idp_issuer, idp_subject, display_name)
			VALUES ('https://idp.test', $1, $2)
			RETURNING id`, subject, name).Scan(&id)
	}); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	return id
}

func TestJobTemplatesCRUDAndIsolation(t *testing.T) {
	ctxA := tenant.WithID(context.Background(), tenantA)
	ctxB := tenant.WithID(context.Background(), tenantB)

	userA := seedUser(t, ctxA, tenantA, "planner@a.test", "Planner A")
	_ = seedUser(t, ctxB, tenantB, "planner@b.test", "Planner B")

	catStore := categories.NewStore(appDB)
	activeCat, err := catStore.CreateCategory(ctxA, categories.Input{
		Code:     "GENSET",
		Name:     "Generator Set",
		IsActive: true,
	})
	if err != nil {
		t.Fatalf("create active category: %v", err)
	}
	inactiveCat, err := catStore.CreateCategory(ctxA, categories.Input{
		Code:     "OLD-CAT",
		Name:     "Deprecated Category",
		IsActive: false,
	})
	if err != nil {
		t.Fatalf("create inactive category: %v", err)
	}

	store := jobtemplates.NewStore(appDB)

	// Reject inactive category.
	if _, err := store.CreateTemplate(ctxA, userA, jobtemplates.CreateInput{
		Code:       "PM-BAD-CAT",
		Name:       "Inactive Category Template",
		CategoryID: &inactiveCat.ID,
	}); !errors.Is(err, jobtemplates.ErrCategoryInactive) {
		t.Fatalf("CreateTemplate inactive category = %v, want ErrCategoryInactive", err)
	}

	// Reject unknown category.
	missingCat := uuid.New()
	if _, err := store.CreateTemplate(ctxA, userA, jobtemplates.CreateInput{
		Code:       "PM-MISSING-CAT",
		Name:       "Missing Category Template",
		CategoryID: &missingCat,
	}); !errors.Is(err, jobtemplates.ErrCategoryNotFound) {
		t.Fatalf("CreateTemplate missing category = %v, want ErrCategoryNotFound", err)
	}

	// Create valid template with tasks, parts, tools.
	created, err := store.CreateTemplate(ctxA, userA, jobtemplates.CreateInput{
		Code:                     "PM-GEN-500",
		Name:                     "Servis 500 Jam Genset",
		Description:              "Perawatan berkala setiap 500 jam operasi",
		CategoryID:               &activeCat.ID,
		WOType:                   jobtemplates.TypeMaintenance,
		DefaultPriority:          jobtemplates.PriorityHigh,
		EstimatedDurationMinutes: 120,
		Tasks: []jobtemplates.TaskInput{
			{Title: "Cek level oli mesin", Description: "Pastikan oli dalam batas normal"},
			{Title: "Ganti filter oli"},
		},
		Parts: []jobtemplates.PartInput{
			{PartName: "Filter Oli", PartCode: "FLT-01", PlannedQty: "1", Unit: "pcs", UnitCost: "125000"},
			{PartName: "Oli Mesin 15W-40", PartCode: "OLI-15W40", PlannedQty: "4.5", Unit: "liter", UnitCost: "80000"},
		},
		Tools: []jobtemplates.ToolInput{
			{ToolName: "Kunci Filter Oli", PlannedQty: 1},
			{ToolName: "Multimeter Digital", PlannedQty: 1, Notes: "Cek tegangan alternator"},
		},
	})
	if err != nil {
		t.Fatalf("CreateTemplate: %v", err)
	}
	if created.Code != "PM-GEN-500" || created.Version != 1 || !created.IsActive ||
		created.CategoryCode != "GENSET" || created.TaskCount != 2 || created.PartCount != 2 || created.ToolCount != 2 ||
		len(created.Tasks) != 2 || len(created.Parts) != 2 || len(created.Tools) != 2 {
		t.Fatalf("unexpected created template: %+v", created)
	}

	// Duplicate code rejected.
	if _, err := store.CreateTemplate(ctxA, userA, jobtemplates.CreateInput{
		Code: "PM-GEN-500",
		Name: "Duplicate Code",
	}); !errors.Is(err, jobtemplates.ErrDuplicateCode) {
		t.Fatalf("duplicate code err = %v, want ErrDuplicateCode", err)
	}

	// Tenant isolation: tenant B cannot read tenant A's template.
	if _, err := store.GetTemplate(ctxB, created.ID); !errors.Is(err, jobtemplates.ErrNotFound) {
		t.Fatalf("cross-tenant GetTemplate = %v, want ErrNotFound", err)
	}

	// Optimistic locking on update.
	if _, err := store.UpdateTemplate(ctxA, userA, created.ID, jobtemplates.UpdateInput{
		Version: 99,
		Code:    created.Code,
		Name:    "Stale Update",
	}); !errors.Is(err, jobtemplates.ErrVersionConflict) {
		t.Fatalf("stale UpdateTemplate = %v, want ErrVersionConflict", err)
	}

	// Valid update replaces items and bumps version.
	updated, err := store.UpdateTemplate(ctxA, userA, created.ID, jobtemplates.UpdateInput{
		Version:                  created.Version,
		Code:                     "PM-GEN-500",
		Name:                     "Servis 500 Jam Genset (Revisi)",
		Description:              "Termasuk pengecekan baterai",
		CategoryID:               &activeCat.ID,
		WOType:                   jobtemplates.TypeInspection,
		DefaultPriority:          jobtemplates.PriorityMedium,
		EstimatedDurationMinutes: 150,
		Tasks: []jobtemplates.TaskInput{
			{Seq: 1, Title: "Periksa tegangan baterai"},
		},
		Parts: []jobtemplates.PartInput{
			{PartName: "Air Aki", PlannedQty: "2", Unit: "liter", UnitCost: "15000"},
		},
		Tools: []jobtemplates.ToolInput{
			{ToolName: "Hydrometer", PlannedQty: 1},
		},
	})
	if err != nil {
		t.Fatalf("UpdateTemplate: %v", err)
	}
	if updated.Version != 2 || updated.WOType != jobtemplates.TypeInspection ||
		len(updated.Tasks) != 1 || len(updated.Parts) != 1 || len(updated.Tools) != 1 {
		t.Fatalf("unexpected updated template: %+v", updated)
	}

	// SetActive: deactivate then verify ActiveOnly filter.
	deactivated, err := store.SetActive(ctxA, userA, updated.ID, updated.Version, false)
	if err != nil {
		t.Fatalf("SetActive(false): %v", err)
	}
	if deactivated.IsActive || deactivated.Version != 3 {
		t.Fatalf("unexpected deactivated template: isActive=%v version=%d", deactivated.IsActive, deactivated.Version)
	}

	activeTrue := true
	listActive, err := store.ListTemplates(ctxA, jobtemplates.ListFilter{ActiveOnly: &activeTrue})
	if err != nil {
		t.Fatalf("ListTemplates(ActiveOnly=true): %v", err)
	}
	if listActive.Total != 0 || len(listActive.Items) != 0 {
		t.Fatalf("expected 0 active templates, got %+v", listActive)
	}

	listAll, err := store.ListTemplates(ctxA, jobtemplates.ListFilter{Query: "Revisi", CategoryID: activeCat.ID})
	if err != nil {
		t.Fatalf("ListTemplates(all): %v", err)
	}
	if listAll.Total != 1 || len(listAll.Items) != 1 || listAll.Items[0].ID != created.ID {
		t.Fatalf("unexpected ListTemplates(all): %+v", listAll)
	}
}
