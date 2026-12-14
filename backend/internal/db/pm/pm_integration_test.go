//go:build integration

package pm_test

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

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/config"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/categories"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/jobtemplates"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/pm"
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
	}{{&tenantA, "pm-a-" + suffix}, {&tenantB, "pm-b-" + suffix}} {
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
			for _, stmt := range []string{
				`ALTER TABLE public.wo_status_history DISABLE TRIGGER wo_status_history_append_only`,
				`ALTER TABLE public.meter_readings DISABLE TRIGGER meter_readings_append_only`,
				`ALTER TABLE public.asset_events DISABLE TRIGGER asset_events_append_only`,
				`ALTER TABLE public.audit_log DISABLE TRIGGER audit_log_append_only`,
			} {
				if _, err := tx.Exec(ctx, stmt); err != nil {
					return err
				}
			}
			for _, kind := range []string{"ACTION", "CAUSE", "SYMPTOM"} {
				if _, err := tx.Exec(ctx, `DELETE FROM public.failure_codes WHERE tenant_id = public.current_tenant_id() AND kind = $1`, kind); err != nil {
					return fmt.Errorf("failure_codes(%s): %w", kind, err)
				}
			}
			for _, table := range []string{
				"audit_log",
				"pm_generation_runs",
				"wo_status_history",
				"wo_tools", "wo_parts", "wo_tasks", "wo_labor", "wo_photos",
				"work_orders",
				"maintenance_schedules",
				"meter_readings",
				"asset_meters",
				"job_template_tools", "job_template_parts", "job_template_tasks", "job_templates",
				"asset_events", "assets",
				"asset_categories", "locations", "asset_conditions", "vendors",
				"user_role_assignments", "role_permissions", "roles",
				"employees", "departments", "sites", "companies", "users",
			} {
				if _, err := tx.Exec(ctx, `DELETE FROM public.`+table+` WHERE tenant_id = public.current_tenant_id()`); err != nil {
					return fmt.Errorf("%s: %w", table, err)
				}
			}
			for _, stmt := range []string{
				`ALTER TABLE public.audit_log ENABLE TRIGGER audit_log_append_only`,
				`ALTER TABLE public.asset_events ENABLE TRIGGER asset_events_append_only`,
				`ALTER TABLE public.meter_readings ENABLE TRIGGER meter_readings_append_only`,
				`ALTER TABLE public.wo_status_history ENABLE TRIGGER wo_status_history_append_only`,
			} {
				if _, err := tx.Exec(ctx, stmt); err != nil {
					return err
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

type fixture struct {
	userID     uuid.UUID
	companyID  uuid.UUID
	site1ID    uuid.UUID
	site2ID    uuid.UUID
	deptID     uuid.UUID
	loc1ID     uuid.UUID
	loc2ID     uuid.UUID
	categoryID uuid.UUID
	asset1ID   uuid.UUID
	asset2ID   uuid.UUID
	meter1ID   uuid.UUID
	templateID uuid.UUID
}

func seedFixture(t *testing.T, tid tenant.ID) fixture {
	t.Helper()
	ctx := tenant.WithID(context.Background(), tid)
	var f fixture

	if err := asOwner(ctx, tid, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.users (idp_issuer, idp_subject, display_name)
			VALUES ('https://idp.test', $1, 'Planner PM')
			RETURNING id`, "pm-"+uuid.NewString()).Scan(&f.userID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.companies (code, name) VALUES ('CMP-PM', 'PT PM Utama') RETURNING id`,
		).Scan(&f.companyID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.sites (company_id, code, name) VALUES ($1, 'S1', 'Site Jakarta') RETURNING id`,
			f.companyID,
		).Scan(&f.site1ID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.sites (company_id, code, name) VALUES ($1, 'S2', 'Site Surabaya') RETURNING id`,
			f.companyID,
		).Scan(&f.site2ID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.departments (company_id, code, name) VALUES ($1, 'OPS', 'Operasional') RETURNING id`,
			f.companyID,
		).Scan(&f.deptID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.locations (company_id, site_id, type, code, name) VALUES ($1, $2, 'RUANGAN', 'LOC-1', 'Ruang Genset 1') RETURNING id`,
			f.companyID, f.site1ID,
		).Scan(&f.loc1ID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.locations (company_id, site_id, type, code, name) VALUES ($1, $2, 'RUANGAN', 'LOC-2', 'Ruang Genset 2') RETURNING id`,
			f.companyID, f.site2ID,
		).Scan(&f.loc2ID); err != nil {
			return err
		}
		return nil
	}); err != nil {
		t.Fatalf("seed org: %v", err)
	}

	catStore := categories.NewStore(appDB)
	cat, err := catStore.CreateCategory(ctx, categories.Input{
		Code:     "GENSET",
		Name:     "Generator Set",
		IsActive: true,
	})
	if err != nil {
		t.Fatalf("create category: %v", err)
	}
	f.categoryID = cat.ID

	jtStore := jobtemplates.NewStore(appDB)
	tmpl, err := jtStore.CreateTemplate(ctx, f.userID, jobtemplates.CreateInput{
		Code:            "JT-PM-01",
		Name:            "Servis Berkala Genset",
		CategoryID:      &f.categoryID,
		WOType:          jobtemplates.TypeMaintenance,
		DefaultPriority: jobtemplates.PriorityMedium,
	})
	if err != nil {
		t.Fatalf("create job template: %v", err)
	}
	f.templateID = tmpl.ID

	if err := asOwner(ctx, tid, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.assets (
				asset_code, name, category_id, company_id, site_id, location_id, department_id, status
			) VALUES ('AST-S1-001', 'Genset Site 1', $1, $2, $3, $4, $5, 'AKTIF')
			RETURNING id`,
			f.categoryID, f.companyID, f.site1ID, f.loc1ID, f.deptID,
		).Scan(&f.asset1ID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.assets (
				asset_code, name, category_id, company_id, site_id, location_id, department_id, status
			) VALUES ('AST-S2-001', 'Genset Site 2', $1, $2, $3, $4, $5, 'AKTIF')
			RETURNING id`,
			f.categoryID, f.companyID, f.site2ID, f.loc2ID, f.deptID,
		).Scan(&f.asset2ID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.asset_meters (asset_id, name, unit, created_by)
			VALUES ($1, 'Jam Operasi', 'jam', $2)
			RETURNING id`,
			f.asset1ID, f.userID,
		).Scan(&f.meter1ID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO public.meter_readings (meter_id, seq, kind, value, delta, read_at, recorded_by)
			VALUES ($1, 1, 'READING', 1000.00, 0.00, now() - interval '2 days', $2)`,
			f.meter1ID, f.userID,
		)
		return err
	}); err != nil {
		t.Fatalf("seed assets & meter: %v", err)
	}

	return f
}

func tenantScope() authz.Scoped {
	g := authz.NewGrants([]authz.Grant{{
		Permission: authz.PMManage,
		DataScope:  authz.DataScopeAll,
		Scope: authz.Scope{
			Type:           authz.ScopeTenant,
			DepartmentMode: authz.DeptAll,
		},
	}})
	return g.Filter(authz.PMManage, pm.Data("ms"))
}

func siteScope(companyID, siteID uuid.UUID) authz.Scoped {
	g := authz.NewGrants([]authz.Grant{{
		Permission: authz.PMManage,
		DataScope:  authz.DataScopeAll,
		Scope: authz.Scope{
			Type:           authz.ScopeSite,
			CompanyID:      companyID,
			SiteID:         siteID,
			DepartmentMode: authz.DeptAll,
		},
		Sites: []uuid.UUID{siteID},
	}})
	return g.Filter(authz.PMManage, pm.Data("ms"))
}

func TestMaintenanceSchedulesLifecycleAndScope(t *testing.T) {
	ctxA := tenant.WithID(context.Background(), tenantA)
	ctxB := tenant.WithID(context.Background(), tenantB)
	f := seedFixture(t, tenantA)
	store := pm.NewStore(appDB)

	fullScope := tenantScope()
	s1Scope := siteScope(f.companyID, f.site1ID)
	s2Scope := siteScope(f.companyID, f.site2ID)

	today := time.Now().UTC().Truncate(24 * time.Hour)

	// 1. Create ASSET TIME_FIXED schedule on Site 1 (due in 3 days -> due soon).
	fixedDue := today.AddDate(0, 0, 3)
	fixedSched, err := store.Create(ctxA, fullScope, true, f.userID, pm.CreateInput{
		Code:          "PM-FIX-01",
		Name:          "Inspeksi Mingguan Genset 1",
		TargetType:    pm.TargetAsset,
		AssetID:       uuidPtr(f.asset1ID),
		JobTemplateID: f.templateID,
		TriggerType:   pm.TriggerTimeFixed,
		IntervalValue: int32Ptr(7),
		IntervalUnit:  unitPtr(pm.UnitDay),
		LeadDays:      int32Ptr(7),
		AnchorDate:    timePtr(fixedDue),
		Priority:      pm.PriorityHigh,
	})
	if err != nil {
		t.Fatalf("Create ASSET TIME_FIXED: %v", err)
	}
	if fixedSched.Code != "PM-FIX-01" || fixedSched.Version != 1 || !fixedSched.IsActive ||
		fixedSched.SiteID == nil || *fixedSched.SiteID != f.site1ID ||
		!fixedSched.IsDueSoon || fixedSched.IsOverdue {
		t.Fatalf("unexpected fixed schedule: %+v", fixedSched)
	}

	// Duplicate code rejected.
	if _, err := store.Create(ctxA, fullScope, true, f.userID, pm.CreateInput{
		Code:          "PM-FIX-01",
		Name:          "Duplicate",
		TargetType:    pm.TargetAsset,
		AssetID:       uuidPtr(f.asset1ID),
		JobTemplateID: f.templateID,
		TriggerType:   pm.TriggerTimeFixed,
		IntervalValue: int32Ptr(7),
		IntervalUnit:  unitPtr(pm.UnitDay),
		AnchorDate:    timePtr(fixedDue),
	}); !errors.Is(err, pm.ErrCodeTaken) {
		t.Fatalf("duplicate code err = %v, want ErrCodeTaken", err)
	}

	// 2. Create ASSET TIME_FLOATING schedule on Site 2 (overdue by 2 days).
	overdueDate := today.AddDate(0, 0, -2)
	floatSched, err := store.Create(ctxA, fullScope, true, f.userID, pm.CreateInput{
		Code:          "PM-FLT-01",
		Name:          "Servis Bulanan Genset 2",
		TargetType:    pm.TargetAsset,
		AssetID:       uuidPtr(f.asset2ID),
		JobTemplateID: f.templateID,
		TriggerType:   pm.TriggerTimeFloating,
		IntervalValue: int32Ptr(1),
		IntervalUnit:  unitPtr(pm.UnitMonth),
		LeadDays:      int32Ptr(5),
		AnchorDate:    timePtr(overdueDate),
		Priority:      pm.PriorityCritical,
	})
	if err != nil {
		t.Fatalf("Create ASSET TIME_FLOATING: %v", err)
	}
	if !floatSched.IsOverdue || floatSched.IsDueSoon {
		t.Fatalf("expected overdue floating schedule, got overdue=%v dueSoon=%v", floatSched.IsOverdue, floatSched.IsDueSoon)
	}

	// 3. Create ASSET METER schedule on Site 1 (latest reading is 1000.00, interval 500, lead 50 -> next_due_meter 1500.00).
	meterSched, err := store.Create(ctxA, fullScope, true, f.userID, pm.CreateInput{
		Code:          "PM-MTR-01",
		Name:          "Overhaul 500 Jam Genset 1",
		TargetType:    pm.TargetAsset,
		AssetID:       uuidPtr(f.asset1ID),
		JobTemplateID: f.templateID,
		TriggerType:   pm.TriggerMeter,
		MeterID:       uuidPtr(f.meter1ID),
		MeterInterval: strPtr("500"),
		MeterLead:     "50",
		Priority:      pm.PriorityMedium,
	})
	if err != nil {
		t.Fatalf("Create ASSET METER: %v", err)
	}
	if meterSched.MeterName != "Jam Operasi" || meterSched.MeterUnit != "jam" ||
		meterSched.LastMeterValue == nil || *meterSched.LastMeterValue != "1000.00" ||
		meterSched.NextDueMeter == nil || *meterSched.NextDueMeter != "1500.00" ||
		meterSched.CurrentMeterValue == nil || *meterSched.CurrentMeterValue != "1000.00" ||
		meterSched.RemainingMeter == nil || *meterSched.RemainingMeter != "500.00" ||
		meterSched.IsDueSoon || meterSched.IsOverdue {
		t.Fatalf("unexpected meter schedule: %+v", meterSched)
	}

	// Add meter reading at 1460.00 -> remaining 40.00 <= lead 50.00 -> IsDueSoon=true, IsOverdue=false.
	if err := asOwner(ctxA, tenantA, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctxA, `
			INSERT INTO public.meter_readings (meter_id, seq, kind, value, delta, read_at, prev_seq, prev_value, prev_read_at, recorded_by)
			SELECT meter_id, 2, 'READING', 1460.00, 460.00, now() - interval '1 day', seq, value, read_at, $2
			  FROM public.meter_readings
			 WHERE tenant_id = public.current_tenant_id() AND meter_id = $1 AND seq = 1`,
			f.meter1ID, f.userID,
		)
		return err
	}); err != nil {
		t.Fatalf("insert reading seq 2: %v", err)
	}
	meterDueSoon, err := store.Get(ctxA, fullScope, meterSched.ID)
	if err != nil {
		t.Fatalf("Get meter schedule (due soon): %v", err)
	}
	if !meterDueSoon.IsDueSoon || meterDueSoon.IsOverdue ||
		meterDueSoon.CurrentMeterValue == nil || *meterDueSoon.CurrentMeterValue != "1460.00" ||
		meterDueSoon.RemainingMeter == nil || *meterDueSoon.RemainingMeter != "40.00" {
		t.Fatalf("expected meter due soon, got %+v", meterDueSoon)
	}

	// Add meter reading at 1520.00 -> remaining -20.00 -> IsOverdue=true, IsDueSoon=false.
	if err := asOwner(ctxA, tenantA, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctxA, `
			INSERT INTO public.meter_readings (meter_id, seq, kind, value, delta, read_at, prev_seq, prev_value, prev_read_at, recorded_by)
			SELECT meter_id, 3, 'READING', 1520.00, 60.00, now(), seq, value, read_at, $2
			  FROM public.meter_readings
			 WHERE tenant_id = public.current_tenant_id() AND meter_id = $1 AND seq = 2`,
			f.meter1ID, f.userID,
		)
		return err
	}); err != nil {
		t.Fatalf("insert reading seq 3: %v", err)
	}
	meterOverdue, err := store.Get(ctxA, fullScope, meterSched.ID)
	if err != nil {
		t.Fatalf("Get meter schedule (overdue): %v", err)
	}
	if !meterOverdue.IsOverdue || meterOverdue.IsDueSoon ||
		meterOverdue.RemainingMeter == nil || *meterOverdue.RemainingMeter != "-20.00" {
		t.Fatalf("expected meter overdue, got %+v", meterOverdue)
	}

	// 4. Create CATEGORY TIME_FIXED: forbidden without allowCategory, allowed with allowCategory.
	catDue := today.AddDate(0, 0, 10)
	if _, err := store.Create(ctxA, s1Scope, false, f.userID, pm.CreateInput{
		Code:          "PM-CAT-01",
		Name:          "Standar Kategori Genset",
		TargetType:    pm.TargetCategory,
		CategoryID:    uuidPtr(f.categoryID),
		JobTemplateID: f.templateID,
		TriggerType:   pm.TriggerTimeFixed,
		IntervalValue: int32Ptr(30),
		IntervalUnit:  unitPtr(pm.UnitDay),
		AnchorDate:    timePtr(catDue),
	}); !errors.Is(err, pm.ErrForbidden) {
		t.Fatalf("Create CATEGORY without allowCategory = %v, want ErrForbidden", err)
	}

	catSched, err := store.Create(ctxA, fullScope, true, f.userID, pm.CreateInput{
		Code:          "PM-CAT-01",
		Name:          "Standar Kategori Genset",
		TargetType:    pm.TargetCategory,
		CategoryID:    uuidPtr(f.categoryID),
		JobTemplateID: f.templateID,
		TriggerType:   pm.TriggerTimeFixed,
		IntervalValue: int32Ptr(30),
		IntervalUnit:  unitPtr(pm.UnitDay),
		AnchorDate:    timePtr(catDue),
	})
	if err != nil {
		t.Fatalf("Create CATEGORY TIME_FIXED: %v", err)
	}
	if catSched.CategoryName != "Generator Set" || catSched.SiteID != nil {
		t.Fatalf("unexpected category schedule: %+v", catSched)
	}

	// 5. Site scope isolation: Site 1 sees Site 1 ASSET schedules + CATEGORY schedule, NOT Site 2's schedule.
	listS1, err := store.List(ctxA, s1Scope, pm.ListFilter{})
	if err != nil {
		t.Fatalf("List(s1Scope): %v", err)
	}
	if listS1.Total != 3 || listS1.Summary.TotalActive != 3 || listS1.Summary.MeterBased != 1 || listS1.Summary.Overdue != 1 {
		t.Fatalf("unexpected s1 list/summary: total=%d summary=%+v", listS1.Total, listS1.Summary)
	}
	if _, err := store.Get(ctxA, s1Scope, floatSched.ID); !errors.Is(err, pm.ErrNotFound) {
		t.Fatalf("s1Scope Get(site2 schedule) = %v, want ErrNotFound", err)
	}
	// Site 2 can read CATEGORY schedule, but cannot SetActive on it without allowCategory.
	if _, err := store.Get(ctxA, s2Scope, catSched.ID); err != nil {
		t.Fatalf("s2Scope Get(category schedule): %v", err)
	}
	if _, err := store.SetActive(ctxA, s2Scope, false, f.userID, catSched.ID, catSched.Version, false); !errors.Is(err, pm.ErrForbidden) {
		t.Fatalf("s2Scope SetActive(category, allowCategory=false) = %v, want ErrForbidden", err)
	}

	// Cross-tenant isolation: tenant B cannot read tenant A's schedule.
	if _, err := store.Get(ctxB, fullScope, fixedSched.ID); !errors.Is(err, pm.ErrNotFound) {
		t.Fatalf("cross-tenant Get = %v, want ErrNotFound", err)
	}

	// 6. Update with version conflict, then valid Update.
	if _, err := store.Update(ctxA, fullScope, true, f.userID, fixedSched.ID, pm.UpdateInput{
		Version:       99,
		Code:          fixedSched.Code,
		Name:          "Stale Update",
		TargetType:    pm.TargetAsset,
		AssetID:       uuidPtr(f.asset1ID),
		JobTemplateID: f.templateID,
		TriggerType:   pm.TriggerTimeFixed,
		IntervalValue: int32Ptr(7),
		IntervalUnit:  unitPtr(pm.UnitDay),
		AnchorDate:    timePtr(fixedDue),
	}); !errors.Is(err, pm.ErrVersionConflict) {
		t.Fatalf("stale Update = %v, want ErrVersionConflict", err)
	}

	updatedFixed, err := store.Update(ctxA, fullScope, true, f.userID, fixedSched.ID, pm.UpdateInput{
		Version:       fixedSched.Version,
		Code:          fixedSched.Code,
		Name:          "Inspeksi Mingguan Genset 1 (Revisi)",
		TargetType:    pm.TargetAsset,
		AssetID:       uuidPtr(f.asset1ID),
		JobTemplateID: f.templateID,
		TriggerType:   pm.TriggerTimeFixed,
		IntervalValue: int32Ptr(7),
		IntervalUnit:  unitPtr(pm.UnitDay),
		LeadDays:      int32Ptr(7),
		AnchorDate:    timePtr(fixedDue),
		Priority:      pm.PriorityCritical,
	})
	if err != nil {
		t.Fatalf("Update fixed schedule: %v", err)
	}
	if updatedFixed.Version != 2 || updatedFixed.Priority != pm.PriorityCritical {
		t.Fatalf("unexpected updated schedule: %+v", updatedFixed)
	}

	// 7. Calendar projection across 30 days from today:
	// - fixedSched (every 7 days starting today+3): today+3 (not projected), today+10, today+17, today+24 (3 projected) = 4 events
	// - catSched (every 30 days starting today+10): today+10 (not projected) = 1 event
	// - floatSched (due today-2): outside [today, today+30]
	// - meterSched: meter-based, not on calendar
	events, err := store.Calendar(ctxA, fullScope, today, today.AddDate(0, 0, 30))
	if err != nil {
		t.Fatalf("Calendar: %v", err)
	}
	if len(events) != 5 {
		t.Fatalf("Calendar expected 5 events, got %d: %+v", len(events), events)
	}
	projectedCount := 0
	for i, ev := range events {
		if ev.IsProjected {
			projectedCount++
		}
		if i > 0 && ev.Date.Before(events[i-1].Date) {
			t.Fatalf("Calendar events not sorted by date: %v before %v", ev.Date, events[i-1].Date)
		}
	}
	if projectedCount != 3 {
		t.Fatalf("expected 3 projected events, got %d", projectedCount)
	}

	// 8. SetActive(false) removes schedule from Calendar and ActiveOnly list.
	deactivated, err := store.SetActive(ctxA, fullScope, true, f.userID, updatedFixed.ID, updatedFixed.Version, false)
	if err != nil {
		t.Fatalf("SetActive(false): %v", err)
	}
	if deactivated.IsActive || deactivated.Version != 3 {
		t.Fatalf("unexpected deactivated schedule: isActive=%v version=%d", deactivated.IsActive, deactivated.Version)
	}
	eventsAfter, err := store.Calendar(ctxA, fullScope, today, today.AddDate(0, 0, 30))
	if err != nil {
		t.Fatalf("Calendar after deactivate: %v", err)
	}
	if len(eventsAfter) != 1 || eventsAfter[0].ScheduleID != catSched.ID {
		t.Fatalf("expected only catSched on calendar after deactivation, got %+v", eventsAfter)
	}
}
