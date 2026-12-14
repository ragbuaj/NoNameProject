//go:build integration

package stocktakes_test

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
	"github.com/ragbuaj/NoNameProject/backend/internal/db/approvals"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/assets"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/stocktakes"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

var (
	ownerURL string
	appDB    *db.DB
	tenantA  tenant.ID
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
	tenantA = tenant.MustParse(uuid.NewString())
	if err := asOwner(ctx, tenantA, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO public.tenants (id, slug, name) VALUES ($1, $2, $2)`, tenantA.String(), "st-a-"+suffix)
		return err
	}); err != nil {
		return 0, err
	}
	defer cleanup()
	return m.Run(), nil
}

func cleanup() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	err := asOwner(ctx, tenantA, func(tx pgx.Tx) error {
		for _, stmt := range []string{
			`ALTER TABLE public.approval_actions DISABLE TRIGGER approval_actions_append_only`,
			`ALTER TABLE public.asset_events DISABLE TRIGGER asset_events_append_only`,
			`ALTER TABLE public.audit_log DISABLE TRIGGER audit_log_append_only`,
			`DELETE FROM public.audit_log WHERE tenant_id = public.current_tenant_id()`,
			`ALTER TABLE public.audit_log ENABLE TRIGGER audit_log_append_only`,
			`UPDATE public.stocktakes SET current_approval_request_id = NULL WHERE tenant_id = public.current_tenant_id()`,
			`UPDATE public.users SET employee_id = NULL WHERE tenant_id = public.current_tenant_id()`,
		} {
			if _, err := tx.Exec(ctx, stmt); err != nil {
				return fmt.Errorf("%s: %w", stmt, err)
			}
		}
		for _, kind := range []string{"ACTION", "CAUSE", "SYMPTOM"} {
			if _, err := tx.Exec(ctx, `DELETE FROM public.failure_codes WHERE tenant_id = public.current_tenant_id() AND kind = $1`, kind); err != nil {
				return fmt.Errorf("failure_codes(%s): %w", kind, err)
			}
		}
		for _, table := range []string{
			"stocktake_reconciliations", "stocktake_counts", "stocktake_assignees", "stocktakes",
			"work_request_photos", "work_requests",
			"approval_actions", "approval_request_steps", "approval_requests",
			"approval_delegations", "approval_rule_steps", "approval_rules",
			"asset_events", "assets",
			"asset_code_counters", "asset_code_formats",
			"asset_categories", "locations", "asset_conditions",
			"user_role_assignments", "role_permissions", "roles",
			"employees", "users", "departments", "sites", "companies",
		} {
			if _, err := tx.Exec(ctx, `DELETE FROM public.`+table+` WHERE tenant_id = public.current_tenant_id()`); err != nil {
				return fmt.Errorf("%s: %w", table, err)
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM public.tenants WHERE id = $1::uuid`, tenantA.String()); err != nil {
			return err
		}
		for _, enable := range []string{
			`ALTER TABLE public.asset_events ENABLE TRIGGER asset_events_append_only`,
			`ALTER TABLE public.approval_actions ENABLE TRIGGER approval_actions_append_only`,
		} {
			if _, err := tx.Exec(ctx, enable); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "cleanup:", err)
	}
}

func asOwner(ctx context.Context, id tenant.ID, fn func(pgx.Tx) error) error {
	conn, err := pgx.Connect(ctx, ownerURL)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(ctx) }()
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('app.tenant_id', $1, true)`, id.String()); err != nil {
			return err
		}
		return fn(tx)
	})
}

type fixture struct {
	companyID     uuid.UUID
	site1ID       uuid.UUID
	site2ID       uuid.UUID
	locParentID   uuid.UUID
	locChildID    uuid.UUID
	locOtherID    uuid.UUID
	dept1ID       uuid.UUID
	cat1ID        uuid.UUID
	cat2ID        uuid.UUID
	condGoodID    uuid.UUID
	assetQR       uuid.UUID
	assetManual   uuid.UUID
	assetManualCd string
	assetDisposed uuid.UUID
	assetOtherCat uuid.UUID
	assetOtherLoc uuid.UUID
	managerID     uuid.UUID
	clerkID       uuid.UUID
}

func seedFixture(t *testing.T, tid tenant.ID) fixture {
	t.Helper()
	var f fixture
	tag := uuid.NewString()[:8]
	ctx := t.Context()

	if err := asOwner(ctx, tid, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO public.companies (code, name) VALUES ($1, $2) RETURNING id`,
			"CO-"+tag, "PT Opname "+tag).Scan(&f.companyID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO public.sites (company_id, code, name) VALUES ($1, $2, 'Site Utama') RETURNING id`,
			f.companyID, "S1-"+tag).Scan(&f.site1ID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO public.sites (company_id, code, name) VALUES ($1, $2, 'Site Lain') RETURNING id`,
			f.companyID, "S2-"+tag).Scan(&f.site2ID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO public.locations (company_id, site_id, type, code, name) VALUES ($1, $2, 'GEDUNG', $3, 'Gedung A') RETURNING id`,
			f.companyID, f.site1ID, "GA-"+tag).Scan(&f.locParentID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO public.locations (company_id, site_id, parent_location_id, type, code, name) VALUES ($1, $2, $3, 'RUANGAN', $4, 'Ruang Genset') RETURNING id`,
			f.companyID, f.site1ID, f.locParentID, "RG-"+tag).Scan(&f.locChildID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO public.locations (company_id, site_id, type, code, name) VALUES ($1, $2, 'GEDUNG', $3, 'Gedung B') RETURNING id`,
			f.companyID, f.site1ID, "GB-"+tag).Scan(&f.locOtherID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO public.departments (company_id, code, name) VALUES ($1, $2, 'Operations') RETURNING id`,
			f.companyID, "D1-"+tag).Scan(&f.dept1ID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO public.asset_categories (code, name) VALUES ($1, 'Mesin') RETURNING id`,
			"CAT1-"+tag).Scan(&f.cat1ID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO public.asset_categories (code, name) VALUES ($1, 'IT') RETURNING id`,
			"CAT2-"+tag).Scan(&f.cat2ID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT id FROM public.asset_conditions WHERE tenant_id = public.current_tenant_id() AND code = 'BAIK'`).Scan(&f.condGoodID); err != nil {
			return err
		}

		// Asset 1: in locParentID + cat1ID (expected!)
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.assets (asset_code, name, category_id, company_id, site_id, location_id, department_id, status)
			VALUES ($1, 'Genset Utama', $2, $3, $4, $5, $6, 'AKTIF') RETURNING id`,
			"GS-QR-"+tag, f.cat1ID, f.companyID, f.site1ID, f.locParentID, f.dept1ID).Scan(&f.assetQR); err != nil {
			return err
		}
		// Asset 2: in locChildID (child of locParentID) + cat1ID (expected!)
		f.assetManualCd = "GS-001-" + tag
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.assets (asset_code, name, category_id, company_id, site_id, location_id, department_id, status)
			VALUES ($1, 'Pompa Cadangan', $2, $3, $4, $5, $6, 'IDLE') RETURNING id`,
			f.assetManualCd, f.cat1ID, f.companyID, f.site1ID, f.locChildID, f.dept1ID).Scan(&f.assetManual); err != nil {
			return err
		}
		// Asset 3: written-off (DIHAPUSKAN) in locParentID + cat1ID (NOT expected!)
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.assets (asset_code, name, category_id, company_id, site_id, location_id, department_id, status)
			VALUES ($1, 'Kompresor Lama', $2, $3, $4, $5, $6, 'DIHAPUSKAN') RETURNING id`,
			"GS-DEL-"+tag, f.cat1ID, f.companyID, f.site1ID, f.locParentID, f.dept1ID).Scan(&f.assetDisposed); err != nil {
			return err
		}
		// Asset 4: different category in locParentID (NOT expected!)
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.assets (asset_code, name, category_id, company_id, site_id, location_id, department_id, status)
			VALUES ($1, 'Laptop Admin', $2, $3, $4, $5, $6, 'AKTIF') RETURNING id`,
			"IT-001-"+tag, f.cat2ID, f.companyID, f.site1ID, f.locParentID, f.dept1ID).Scan(&f.assetOtherCat); err != nil {
			return err
		}
		// Asset 5: different location outside subtree (NOT expected!)
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.assets (asset_code, name, category_id, company_id, site_id, location_id, department_id, status)
			VALUES ($1, 'Pompa Gedung B', $2, $3, $4, $5, $6, 'AKTIF') RETURNING id`,
			"GS-OB-"+tag, f.cat1ID, f.companyID, f.site1ID, f.locOtherID, f.dept1ID).Scan(&f.assetOtherLoc); err != nil {
			return err
		}

		mkUser := func(sub, name string) (uuid.UUID, error) {
			var id uuid.UUID
			err := tx.QueryRow(ctx, `
				INSERT INTO public.users (idp_issuer, idp_subject, email, display_name, status)
				VALUES ('http://itest', $1, $2, $3, 'active') RETURNING id`,
				sub, sub+"@example.test", name).Scan(&id)
			return id, err
		}
		var err error
		if f.managerID, err = mkUser("mgr-"+tag, "Manajer Opname"); err != nil {
			return err
		}
		if f.clerkID, err = mkUser("clk-"+tag, "Petugas Opname"); err != nil {
			return err
		}
		return nil
	}); err != nil {
		t.Fatalf("seedFixture: %v", err)
	}
	return f
}

func siteGrants(perm authz.Permission, companyID, siteID uuid.UUID) authz.Grants {
	return authz.NewGrants([]authz.Grant{{
		Permission: perm,
		DataScope:  authz.DataScopeAll,
		Scope: authz.Scope{
			Type:           authz.ScopeSite,
			CompanyID:      companyID,
			SiteID:         siteID,
			DepartmentMode: authz.DeptAll,
		},
		Sites: []uuid.UUID{siteID},
	}})
}

func TestStocktakeLifecycleAndIdempotentBatchSync(t *testing.T) {
	ctx := tenant.WithID(t.Context(), tenantA)
	f := seedFixture(t, tenantA)
	store := stocktakes.NewStore(appDB, approvals.NewStore(appDB, nil))

	site1Scope := siteGrants(authz.StocktakeManage, f.companyID, f.site1ID).Filter(authz.StocktakeManage, stocktakes.Data("st"))
	site2Scope := siteGrants(authz.StocktakeManage, f.companyID, f.site2ID).Filter(authz.StocktakeManage, stocktakes.Data("st"))

	// 1. Create DRAFT session scoped to site1 + locParentID (subtree) + cat1ID + assignee.
	created, err := store.Create(ctx, site1Scope, f.managerID, stocktakes.CreateInput{
		Title:           "Opname Mesin Gedung A",
		SiteID:          f.site1ID,
		LocationID:      &f.locParentID,
		CategoryID:      &f.cat1ID,
		PeriodStart:     "2026-12-01",
		PeriodEnd:       "2026-12-15",
		Notes:           "Scan seluruh mesin di Gedung A dan ruangannya",
		AssigneeUserIDs: []uuid.UUID{f.clerkID},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.Status != stocktakes.StatusDraft || created.Version != 1 {
		t.Fatalf("created = (status=%s, ver=%d), want (DRAFT, 1)", created.Status, created.Version)
	}
	if len(created.Assignees) != 1 || created.Assignees[0].UserID != f.clerkID {
		t.Fatalf("assignees = %+v, want [%s]", created.Assignees, f.clerkID)
	}

	// Recording counts before Start must fail with ErrInvalidStatus.
	if _, err := store.RecordCountsBatch(ctx, site1Scope, f.clerkID, created.ID, stocktakes.BatchCountsInput{
		Items: []stocktakes.BatchCountItemInput{{
			IdempotencyKey: "pre-start-1",
			ScannedCode:    f.assetManualCd,
			ScanMethod:     stocktakes.ScanMethodManual,
			ScannedAt:      time.Now().UTC(),
		}},
	}); !errors.Is(err, stocktakes.ErrInvalidStatus) {
		t.Fatalf("RecordCountsBatch on DRAFT err = %v, want ErrInvalidStatus", err)
	}

	// 2. Start session -> BERJALAN, expected_count must be 2 (assetQR in parent + assetManual in child).
	started, err := store.Start(ctx, site1Scope, f.managerID, created.ID, created.Version)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if started.Status != stocktakes.StatusBerjalan || started.StartedAt == nil || started.Version != 2 {
		t.Fatalf("started = (status=%s, startedAt=%v, ver=%d), want (BERJALAN, non-nil, 2)", started.Status, started.StartedAt, started.Version)
	}
	if started.ExpectedCount != 2 {
		t.Fatalf("ExpectedCount = %d, want 2", started.ExpectedCount)
	}

	// Snapshot asset versions before scan sync to verify ADR-0012 (public.assets never mutated).
	assetVersion := func(assetID uuid.UUID) int32 {
		t.Helper()
		var v int32
		if err := asOwner(ctx, tenantA, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT version FROM public.assets WHERE tenant_id = public.current_tenant_id() AND id = $1`, assetID).Scan(&v)
		}); err != nil {
			t.Fatalf("query asset version: %v", err)
		}
		return v
	}
	verQRBefore := assetVersion(f.assetQR)
	verManualBefore := assetVersion(f.assetManual)

	// 3. RecordCountsBatch: QR URL, manual code (case-insensitive), and unregistered code.
	t0 := time.Now().UTC().Truncate(time.Second)
	batch := stocktakes.BatchCountsInput{
		Items: []stocktakes.BatchCountItemInput{
			{
				IdempotencyKey:      "offline-1",
				ScannedCode:         "https://app.test/assets/" + f.assetQR.String(),
				ObservedLocationID:  &f.locParentID,
				ObservedConditionID: &f.condGoodID,
				ScanMethod:          stocktakes.ScanMethodQR,
				ScannedAt:           t0,
				Notes:               "Terbaca jelas",
			},
			{
				IdempotencyKey:      "offline-2",
				ScannedCode:         f.assetManualCd,
				ObservedLocationID:  &f.locChildID,
				ObservedConditionID: &f.condGoodID,
				ScanMethod:          stocktakes.ScanMethodManual,
				ScannedAt:           t0.Add(time.Second),
			},
			{
				IdempotencyKey:     "offline-3",
				ScannedCode:        "UNKNOWN-999",
				ObservedLocationID: &f.locChildID,
				ScanMethod:         stocktakes.ScanMethodManual,
				ScannedAt:          t0.Add(2 * time.Second),
				Notes:              "Aset tidak terdaftar di sistem",
			},
		},
	}

	res1, err := store.RecordCountsBatch(ctx, site1Scope, f.clerkID, started.ID, batch)
	if err != nil {
		t.Fatalf("RecordCountsBatch #1: %v", err)
	}
	if res1.AcceptedCount != 3 || res1.DuplicateCount != 0 || len(res1.Items) != 3 {
		t.Fatalf("res1 = %+v, want accepted=3 duplicate=0", res1)
	}
	if !res1.Items[0].Registered || res1.Items[0].AssetID == nil || *res1.Items[0].AssetID != f.assetQR {
		t.Fatalf("item[0] = %+v, want matched assetQR", res1.Items[0])
	}
	if !res1.Items[1].Registered || res1.Items[1].AssetID == nil || *res1.Items[1].AssetID != f.assetManual {
		t.Fatalf("item[1] = %+v, want matched assetManual", res1.Items[1])
	}
	if res1.Items[2].Registered || res1.Items[2].AssetID != nil {
		t.Fatalf("item[2] = %+v, want unregistered (asset_id=nil)", res1.Items[2])
	}

	// 4. Re-send the exact same batch -> idempotent: 0 accepted, 3 duplicates, same count IDs!
	res2, err := store.RecordCountsBatch(ctx, site1Scope, f.clerkID, started.ID, batch)
	if err != nil {
		t.Fatalf("RecordCountsBatch #2: %v", err)
	}
	if res2.AcceptedCount != 0 || res2.DuplicateCount != 3 {
		t.Fatalf("res2 = (accepted=%d, duplicate=%d), want (0, 3)", res2.AcceptedCount, res2.DuplicateCount)
	}
	for i := range res2.Items {
		if res2.Items[i].Outcome != stocktakes.OutcomeDuplicate {
			t.Fatalf("res2.Items[%d].Outcome = %s, want DUPLICATE", i, res2.Items[i].Outcome)
		}
		if res2.Items[i].CountID != res1.Items[i].CountID {
			t.Fatalf("res2.Items[%d].CountID = %s, want %s", i, res2.Items[i].CountID, res1.Items[i].CountID)
		}
	}

	// Verify ADR-0012: public.assets rows untouched.
	if v := assetVersion(f.assetQR); v != verQRBefore {
		t.Fatalf("assetQR version changed: %d -> %d", verQRBefore, v)
	}
	if v := assetVersion(f.assetManual); v != verManualBefore {
		t.Fatalf("assetManual version changed: %d -> %d", verManualBefore, v)
	}

	// Verify live counts on Get + ListCounts filters.
	detail, err := store.Get(ctx, site1Scope, started.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if detail.CountedCount != 3 || detail.RegisteredCount != 2 || detail.UnregisteredCount != 1 {
		t.Fatalf("counts = (total=%d, reg=%d, unreg=%d), want (3, 2, 1)", detail.CountedCount, detail.RegisteredCount, detail.UnregisteredCount)
	}

	regOnly := true
	countsReg, err := store.ListCounts(ctx, site1Scope, started.ID, stocktakes.CountListFilter{RegisteredOnly: &regOnly})
	if err != nil {
		t.Fatalf("ListCounts(registered): %v", err)
	}
	if countsReg.Total != 2 || len(countsReg.Items) != 2 {
		t.Fatalf("countsReg = (total=%d, len=%d), want (2, 2)", countsReg.Total, len(countsReg.Items))
	}

	unregOnly := false
	countsUnreg, err := store.ListCounts(ctx, site1Scope, started.ID, stocktakes.CountListFilter{RegisteredOnly: &unregOnly})
	if err != nil {
		t.Fatalf("ListCounts(unregistered): %v", err)
	}
	if countsUnreg.Total != 1 || countsUnreg.Items[0].ScannedCode != "UNKNOWN-999" {
		t.Fatalf("countsUnreg = %+v, want 1 item UNKNOWN-999", countsUnreg)
	}

	// 5. Site scope isolation: site1 sees the session; site2 sees 0 and gets ErrNotFound.
	list1, err := store.List(ctx, site1Scope, stocktakes.ListFilter{})
	if err != nil {
		t.Fatalf("List site1: %v", err)
	}
	if list1.Total != 1 || list1.Summary.TotalRunning != 1 {
		t.Fatalf("list1 = (total=%d, summary=%+v), want total=1 running=1", list1.Total, list1.Summary)
	}

	list2, err := store.List(ctx, site2Scope, stocktakes.ListFilter{})
	if err != nil {
		t.Fatalf("List site2: %v", err)
	}
	if list2.Total != 0 {
		t.Fatalf("list2.Total = %d, want 0", list2.Total)
	}
	if _, err := store.Get(ctx, site2Scope, started.ID); !errors.Is(err, stocktakes.ErrNotFound) {
		t.Fatalf("site2 Get err = %v, want ErrNotFound", err)
	}
	if _, err := store.ListCounts(ctx, site2Scope, started.ID, stocktakes.CountListFilter{}); !errors.Is(err, stocktakes.ErrNotFound) {
		t.Fatalf("site2 ListCounts err = %v, want ErrNotFound", err)
	}
	if _, err := store.Create(ctx, site2Scope, f.managerID, stocktakes.CreateInput{
		Title:       "Cross-site create attempt",
		SiteID:      f.site1ID,
		PeriodStart: "2026-12-01",
		PeriodEnd:   "2026-12-10",
	}); !errors.Is(err, stocktakes.ErrNotFound) {
		t.Fatalf("site2 Create on site1 err = %v, want ErrNotFound", err)
	}

	// 6. Cancel from BERJALAN -> DIBATALKAN.
	cancelled, err := store.Cancel(ctx, site1Scope, f.managerID, started.ID, started.Version)
	if err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	if cancelled.Status != stocktakes.StatusDibatalkan {
		t.Fatalf("cancelled.Status = %s, want DIBATALKAN", cancelled.Status)
	}
}

func TestStocktakeReconciliationAndApprovalLifecycle(t *testing.T) {
	ctx := tenant.WithID(t.Context(), tenantA)
	f := seedFixture(t, tenantA)

	// Seed additional assets (total 4 expected in locParentID subtree + cat1ID),
	// a second condition, an approver user, and an active STOCKTAKE_ADJUSTMENT rule.
	var (
		condDamagedID uuid.UUID
		assetMissing  uuid.UUID
		assetCondDiff uuid.UUID
		approverID    uuid.UUID
	)
	tag := uuid.NewString()[:8]
	if err := asOwner(ctx, tenantA, func(tx pgx.Tx) error {
		// Set initial condition BAIK on existing expected assets so condition comparison is deterministic.
		if _, err := tx.Exec(ctx, `UPDATE public.assets SET condition_id = $1 WHERE id IN ($2, $3)`, f.condGoodID, f.assetQR, f.assetManual); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			SELECT id FROM public.asset_conditions
			 WHERE tenant_id = public.current_tenant_id() AND code <> 'BAIK'
			 LIMIT 1`).Scan(&condDamagedID); err != nil {
			if err := tx.QueryRow(ctx, `
				INSERT INTO public.asset_conditions (code, name)
				VALUES ($1, 'Rusak Berat') RETURNING id`, "RB-"+tag).Scan(&condDamagedID); err != nil {
				return err
			}
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.assets (asset_code, name, category_id, company_id, site_id, location_id, department_id, status, condition_id)
			VALUES ($1, 'Kompresor Hilang', $2, $3, $4, $5, $6, 'AKTIF', $7) RETURNING id`,
			"GS-MISS-"+tag, f.cat1ID, f.companyID, f.site1ID, f.locParentID, f.dept1ID, f.condGoodID).Scan(&assetMissing); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.assets (asset_code, name, category_id, company_id, site_id, location_id, department_id, status, condition_id)
			VALUES ($1, 'Blower Rusak', $2, $3, $4, $5, $6, 'AKTIF', $7) RETURNING id`,
			"GS-COND-"+tag, f.cat1ID, f.companyID, f.site1ID, f.locParentID, f.dept1ID, f.condGoodID).Scan(&assetCondDiff); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.users (idp_issuer, idp_subject, email, display_name, status)
			VALUES ('http://itest', $1, $2, 'Approver Opname', 'active') RETURNING id`,
			"apr-"+tag, "apr-"+tag+"@example.test").Scan(&approverID); err != nil {
			return err
		}
		return nil
	}); err != nil {
		t.Fatalf("seed reconciliation extras: %v", err)
	}

	appStore := approvals.NewStore(appDB, nil)
	store := stocktakes.NewStore(appDB, appStore)
	store.RegisterApprovalHook()

	// Create an active STOCKTAKE_ADJUSTMENT approval rule targeting approverID.
	if _, err := appStore.CreateRule(ctx, f.managerID, approvals.RuleInput{
		Name:          "Stocktake Adjustment " + tag,
		DocumentType:  approvals.DocStocktakeAdjustment,
		SiteID:        &f.site1ID,
		PriorityOrder: 10,
		IsActive:      true,
		Steps: []approvals.RuleStepInput{{
			StepNo:         1,
			ApproverType:   approvals.ApproverUser,
			UserID:         &approverID,
			EscalationType: approvals.EscalateTenantAdmin,
		}},
	}); err != nil {
		t.Fatalf("CreateRule: %v", err)
	}

	site1Scope := siteGrants(authz.StocktakeManage, f.companyID, f.site1ID).Filter(authz.StocktakeManage, stocktakes.Data("st"))

	// 1. Create and Start stocktake (4 expected assets: assetQR, assetManual, assetMissing, assetCondDiff).
	created, err := store.Create(ctx, site1Scope, f.managerID, stocktakes.CreateInput{
		Title:           "Opname Rekonsiliasi " + tag,
		SiteID:          f.site1ID,
		LocationID:      &f.locParentID,
		CategoryID:      &f.cat1ID,
		PeriodStart:     "2026-12-01",
		PeriodEnd:       "2026-12-20",
		AssigneeUserIDs: []uuid.UUID{f.clerkID},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	started, err := store.Start(ctx, site1Scope, f.managerID, created.ID, created.Version)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if started.ExpectedCount != 4 {
		t.Fatalf("ExpectedCount = %d, want 4", started.ExpectedCount)
	}

	// Snapshot versions of all 4 expected assets before counts/reconciliation/approval.
	type assetSnap struct {
		locationID  uuid.UUID
		status      string
		conditionID *uuid.UUID
		version     int32
	}
	readAsset := func(assetID uuid.UUID) assetSnap {
		t.Helper()
		var s assetSnap
		if err := asOwner(ctx, tenantA, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `
				SELECT location_id, status, condition_id, version
				  FROM public.assets
				 WHERE tenant_id = public.current_tenant_id() AND id = $1`, assetID).Scan(
				&s.locationID, &s.status, &s.conditionID, &s.version,
			)
		}); err != nil {
			t.Fatalf("readAsset(%s): %v", assetID, err)
		}
		return s
	}
	snapQRBefore := readAsset(f.assetQR)
	snapManualBefore := readAsset(f.assetManual)
	snapMissingBefore := readAsset(assetMissing)
	snapCondBefore := readAsset(assetCondDiff)

	// 2. Record counts producing all 5 finding types:
	//    - assetQR -> SESUAI (locParentID, condGoodID)
	//    - assetManual (expected in locChildID) -> PINDAH_LOKASI (observed in locParentID)
	//    - assetMissing -> TIDAK_DITEMUKAN (not scanned)
	//    - assetCondDiff -> KONDISI_BERBEDA (observed condDamagedID at locParentID)
	//    - UNREG-777 -> TIDAK_TERDAFTAR (observed in locChildID)
	t0 := time.Now().UTC().Truncate(time.Second)
	if _, err := store.RecordCountsBatch(ctx, site1Scope, f.clerkID, started.ID, stocktakes.BatchCountsInput{
		Items: []stocktakes.BatchCountItemInput{
			{
				IdempotencyKey:      "rec-1",
				ScannedCode:         f.assetQR.String(),
				ObservedLocationID:  &f.locParentID,
				ObservedConditionID: &f.condGoodID,
				ScanMethod:          stocktakes.ScanMethodQR,
				ScannedAt:           t0,
			},
			{
				IdempotencyKey:      "rec-2",
				ScannedCode:         f.assetManualCd,
				ObservedLocationID:  &f.locParentID,
				ObservedConditionID: &f.condGoodID,
				ScanMethod:          stocktakes.ScanMethodManual,
				ScannedAt:           t0.Add(time.Second),
			},
			{
				IdempotencyKey:      "rec-3",
				ScannedCode:         assetCondDiff.String(),
				ObservedLocationID:  &f.locParentID,
				ObservedConditionID: &condDamagedID,
				ScanMethod:          stocktakes.ScanMethodQR,
				ScannedAt:           t0.Add(2 * time.Second),
			},
			{
				IdempotencyKey:      "rec-4",
				ScannedCode:         "UNREG-777-" + tag,
				ObservedLocationID:  &f.locChildID,
				ObservedConditionID: &f.condGoodID,
				ScanMethod:          stocktakes.ScanMethodManual,
				ScannedAt:           t0.Add(3 * time.Second),
			},
		},
	}); err != nil {
		t.Fatalf("RecordCountsBatch: %v", err)
	}

	// 3. Reconcile -> BERJALAN -> REKONSILIASI; public.assets must remain untouched!
	reconciled, err := store.Reconcile(ctx, site1Scope, f.managerID, started.ID, started.Version)
	if err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if reconciled.Status != stocktakes.StatusRekonsiliasi || reconciled.ReconciliationStartedAt == nil {
		t.Fatalf("reconciled = (status=%s, startedAt=%v), want (REKONSILIASI, non-nil)", reconciled.Status, reconciled.ReconciliationStartedAt)
	}

	listRes, err := store.ListReconciliations(ctx, site1Scope, reconciled.ID, stocktakes.ReconciliationListFilter{})
	if err != nil {
		t.Fatalf("ListReconciliations: %v", err)
	}
	if listRes.Summary.TotalMatched != 1 || listRes.Summary.TotalMoved != 1 ||
		listRes.Summary.TotalMissing != 1 || listRes.Summary.TotalUnregistered != 1 ||
		listRes.Summary.TotalConditionDiff != 1 || listRes.Summary.TotalActionable != 4 {
		t.Fatalf("summary = %+v, want matched=1 moved=1 missing=1 unreg=1 condDiff=1 actionable=4", listRes.Summary)
	}

	assertAssetsUntouched := func(stage string) {
		t.Helper()
		if got := readAsset(f.assetQR); got.version != snapQRBefore.version {
			t.Fatalf("%s: assetQR mutated: v%d -> v%d", stage, snapQRBefore.version, got.version)
		}
		if got := readAsset(f.assetManual); got.version != snapManualBefore.version {
			t.Fatalf("%s: assetManual mutated: v%d -> v%d", stage, snapManualBefore.version, got.version)
		}
		if got := readAsset(assetMissing); got.version != snapMissingBefore.version {
			t.Fatalf("%s: assetMissing mutated: v%d -> v%d", stage, snapMissingBefore.version, got.version)
		}
		if got := readAsset(assetCondDiff); got.version != snapCondBefore.version {
			t.Fatalf("%s: assetCondDiff mutated: v%d -> v%d", stage, snapCondBefore.version, got.version)
		}
	}
	assertAssetsUntouched("after Reconcile")

	// Locate specific findings.
	byFinding := map[stocktakes.FindingType]stocktakes.ReconciliationItem{}
	for _, it := range listRes.Items {
		byFinding[it.FindingType] = it
	}

	// SubmitApproval must fail with ValidationError before REGISTER_ASSET payload is configured.
	if _, err := store.SubmitApproval(ctx, site1Scope, f.managerID, reconciled.ID, reconciled.Version); !errors.Is(err, stocktakes.ErrValidation) {
		t.Fatalf("SubmitApproval without register payload err = %v, want ErrValidation", err)
	}

	// 4. UpdateReconciliation: configure REGISTER_ASSET payload & switch KONDISI_BERBEDA to CREATE_DAMAGE_REPORT.
	if _, err := store.UpdateReconciliation(ctx, site1Scope, f.managerID, reconciled.ID, byFinding[stocktakes.FindingUnregistered].ID, stocktakes.UpdateReconciliationInput{
		ProposedAction:  stocktakes.ActionRegisterAsset,
		ResolutionNotes: "Daftarkan sebagai aset baru",
		ProposedPayload: map[string]any{
			"name":          "Motor Cadangan Baru " + tag,
			"category_id":   f.cat1ID.String(),
			"department_id": f.dept1ID.String(),
			// Omit location_id to verify fallback to observed_location_id (locChildID).
		},
	}); err != nil {
		t.Fatalf("UpdateReconciliation(REGISTER_ASSET): %v", err)
	}

	if _, err := store.UpdateReconciliation(ctx, site1Scope, f.managerID, reconciled.ID, byFinding[stocktakes.FindingConditionDiff].ID, stocktakes.UpdateReconciliationInput{
		ProposedAction:  stocktakes.ActionCreateDamageReport,
		ResolutionNotes: "Getaran berlebih pada blower",
		ProposedPayload: map[string]any{
			"title":   "Blower rusak ditemukan saat opname",
			"urgency": "TINGGI",
		},
	}); err != nil {
		t.Fatalf("UpdateReconciliation(CREATE_DAMAGE_REPORT): %v", err)
	}

	// Disallowed action on SESUAI must fail validation.
	if _, err := store.UpdateReconciliation(ctx, site1Scope, f.managerID, reconciled.ID, byFinding[stocktakes.FindingMatched].ID, stocktakes.UpdateReconciliationInput{
		ProposedAction: stocktakes.ActionMarkLost,
	}); !errors.Is(err, stocktakes.ErrValidation) {
		t.Fatalf("UpdateReconciliation(disallowed action) err = %v, want ErrValidation", err)
	}

	// 5. SubmitApproval -> MENUNGGU_APPROVAL; public.assets STILL untouched!
	submitted, err := store.SubmitApproval(ctx, site1Scope, f.managerID, reconciled.ID, reconciled.Version)
	if err != nil {
		t.Fatalf("SubmitApproval #1: %v", err)
	}
	if submitted.Status != stocktakes.StatusMenungguApproval || submitted.CurrentApprovalRequestID == nil {
		t.Fatalf("submitted = (status=%s, reqID=%v), want (MENUNGGU_APPROVAL, non-nil)", submitted.Status, submitted.CurrentApprovalRequestID)
	}
	assertAssetsUntouched("while MENUNGGU_APPROVAL")

	// 6. Reject -> returns to REKONSILIASI; public.assets STILL untouched!
	req1, err := appStore.GetRequest(ctx, approverID, *submitted.CurrentApprovalRequestID, true)
	if err != nil {
		t.Fatalf("GetRequest #1: %v", err)
	}
	if _, err := appStore.Reject(ctx, approverID, req1.ID, req1.Version, "Periksa ulang lokasi aset"); err != nil {
		t.Fatalf("Reject: %v", err)
	}
	afterReject, err := store.Get(ctx, site1Scope, reconciled.ID)
	if err != nil {
		t.Fatalf("Get after reject: %v", err)
	}
	if afterReject.Status != stocktakes.StatusRekonsiliasi || afterReject.CurrentApprovalRequestID != nil {
		t.Fatalf("afterReject = (status=%s, reqID=%v), want (REKONSILIASI, nil)", afterReject.Status, afterReject.CurrentApprovalRequestID)
	}
	assertAssetsUntouched("after Reject")

	// 7. Re-submit -> Approve -> SELESAI + all adjustments applied atomically!
	submitted2, err := store.SubmitApproval(ctx, site1Scope, f.managerID, afterReject.ID, afterReject.Version)
	if err != nil {
		t.Fatalf("SubmitApproval #2: %v", err)
	}
	req2, err := appStore.GetRequest(ctx, approverID, *submitted2.CurrentApprovalRequestID, true)
	if err != nil {
		t.Fatalf("GetRequest #2: %v", err)
	}
	if _, err := appStore.Approve(ctx, approverID, req2.ID, req2.Version, "Disetujui untuk penyesuaian aset"); err != nil {
		t.Fatalf("Approve: %v", err)
	}

	finalDetail, err := store.Get(ctx, site1Scope, reconciled.ID)
	if err != nil {
		t.Fatalf("Get final: %v", err)
	}
	if finalDetail.Status != stocktakes.StatusSelesai || finalDetail.CompletedAt == nil {
		t.Fatalf("finalDetail = (status=%s, completedAt=%v), want (SELESAI, non-nil)", finalDetail.Status, finalDetail.CompletedAt)
	}

	// Verify moved asset: location_id updated to locParentID + MOVED event.
	movedSnap := readAsset(f.assetManual)
	if movedSnap.locationID != f.locParentID {
		t.Fatalf("moved asset location_id = %s, want %s", movedSnap.locationID, f.locParentID)
	}

	// Verify missing asset: status == HILANG + STATUS_CHANGED event.
	missingSnap := readAsset(assetMissing)
	if missingSnap.status != assets.StatusLost {
		t.Fatalf("missing asset status = %s, want HILANG", missingSnap.status)
	}

	// Verify condition-diff asset: condition_id == condDamagedID + CONDITION_CHANGED + work_requests row.
	condSnap := readAsset(assetCondDiff)
	if condSnap.conditionID == nil || *condSnap.conditionID != condDamagedID {
		t.Fatalf("condDiff asset condition_id = %v, want %s", condSnap.conditionID, condDamagedID)
	}

	// Verify applied_at, applied_result, newly registered asset, work request, and asset_events.
	finalRecs, err := store.ListReconciliations(ctx, site1Scope, reconciled.ID, stocktakes.ReconciliationListFilter{})
	if err != nil {
		t.Fatalf("ListReconciliations final: %v", err)
	}
	var newAssetID uuid.UUID
	for _, it := range finalRecs.Items {
		if it.FindingType == stocktakes.FindingMatched {
			if it.AppliedAt != nil {
				t.Fatalf("matched item should not have AppliedAt set")
			}
			continue
		}
		if it.AppliedAt == nil || len(it.AppliedResult) == 0 {
			t.Fatalf("finding %s missing AppliedAt/AppliedResult: %+v", it.FindingType, it)
		}
		if it.FindingType == stocktakes.FindingUnregistered {
			rawID, _ := it.AppliedResult["asset_id"].(string)
			parsed, err := uuid.Parse(rawID)
			if err != nil {
				t.Fatalf("invalid registered asset_id %q: %v", rawID, err)
			}
			newAssetID = parsed
		}
	}
	if newAssetID == uuid.Nil {
		t.Fatalf("expected newly registered asset_id in AppliedResult")
	}

	if err := asOwner(ctx, tenantA, func(tx pgx.Tx) error {
		checkEvent := func(assetID uuid.UUID, evType string) error {
			var count int
			if err := tx.QueryRow(ctx, `
				SELECT count(*) FROM public.asset_events
				 WHERE tenant_id = public.current_tenant_id() AND asset_id = $1 AND type = $2`,
				assetID, evType).Scan(&count); err != nil {
				return err
			}
			if count == 0 {
				return fmt.Errorf("expected %s event for asset %s", evType, assetID)
			}
			return nil
		}
		if err := checkEvent(f.assetManual, assets.EventMoved); err != nil {
			return err
		}
		if err := checkEvent(assetMissing, assets.EventStatusChanged); err != nil {
			return err
		}
		if err := checkEvent(assetCondDiff, assets.EventConditionChanged); err != nil {
			return err
		}
		if err := checkEvent(assetCondDiff, "DAMAGE_REPORTED"); err != nil {
			return err
		}
		if err := checkEvent(newAssetID, assets.EventCreated); err != nil {
			return err
		}

		// Check work_requests row for assetCondDiff.
		var wrUrgency string
		if err := tx.QueryRow(ctx, `
			SELECT urgency FROM public.work_requests
			 WHERE tenant_id = public.current_tenant_id() AND asset_id = $1`, assetCondDiff).Scan(&wrUrgency); err != nil {
			return fmt.Errorf("work_requests row missing: %w", err)
		}
		if wrUrgency != "HIGH" {
			return fmt.Errorf("work_request urgency = %s, want HIGH", wrUrgency)
		}

		// Check newly registered asset location fallback to locChildID.
		var regLocID uuid.UUID
		var regStatus string
		if err := tx.QueryRow(ctx, `
			SELECT location_id, status FROM public.assets
			 WHERE tenant_id = public.current_tenant_id() AND id = $1`, newAssetID).Scan(&regLocID, &regStatus); err != nil {
			return fmt.Errorf("registered asset missing: %w", err)
		}
		if regLocID != f.locChildID || regStatus != assets.StatusActive {
			return fmt.Errorf("registered asset = (loc=%s, status=%s), want (%s, AKTIF)", regLocID, regStatus, f.locChildID)
		}
		return nil
	}); err != nil {
		t.Fatalf("post-approval DB assertions: %v", err)
	}
}
