//go:build loadtest

package loadtest_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/config"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/approvals"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/assets"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/stock"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/stocktakes"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/workorders"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

var (
	ownerURL string
	appDB    *db.DB
)

func TestMain(m *testing.M) {
	code, err := run(m)
	if err != nil {
		fmt.Fprintln(os.Stderr, "loadtest setup:", err)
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
		return 0, errors.New("loadtest creates ephemeral tenants; run only with APP_ENV=development")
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

	return m.Run(), nil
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

func createTestTenant(t *testing.T, prefix string) tenant.ID {
	t.Helper()
	tid := tenant.MustParse(uuid.NewString())
	slug := fmt.Sprintf("lt-%s-%d-%s", prefix, time.Now().UnixNano(), uuid.NewString()[:6])
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := asOwner(ctx, tid, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO public.tenants (id, slug, name) VALUES ($1, $2, $2)`, tid.String(), slug)
		return err
	}); err != nil {
		t.Fatalf("createTestTenant(%s): %v", prefix, err)
	}
	t.Cleanup(func() {
		cleanupTenant(t, tid)
	})
	return tid
}

func cleanupTenant(t *testing.T, id tenant.ID) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	err := asOwner(ctx, id, func(tx pgx.Tx) error {
		for _, stmt := range []string{
			`ALTER TABLE public.wo_status_history DISABLE TRIGGER wo_status_history_append_only`,
			`ALTER TABLE public.approval_actions DISABLE TRIGGER approval_actions_append_only`,
			`ALTER TABLE public.asset_events DISABLE TRIGGER asset_events_append_only`,
			`ALTER TABLE public.audit_log DISABLE TRIGGER audit_log_append_only`,
			`DELETE FROM public.audit_log WHERE tenant_id = public.current_tenant_id()`,
			`ALTER TABLE public.audit_log ENABLE TRIGGER audit_log_append_only`,
			`UPDATE public.work_requests SET work_order_id = NULL WHERE tenant_id = public.current_tenant_id()`,
			`UPDATE public.work_orders SET current_approval_request_id = NULL WHERE tenant_id = public.current_tenant_id()`,
			`UPDATE public.stocktakes SET current_approval_request_id = NULL WHERE tenant_id = public.current_tenant_id()`,
			`UPDATE public.users SET employee_id = NULL WHERE tenant_id = public.current_tenant_id()`,
		} {
			if _, err := tx.Exec(ctx, stmt); err != nil {
				return fmt.Errorf("%s: %w", stmt, err)
			}
		}
		for _, table := range []string{
			"wo_photos", "wo_status_history", "wo_labor", "wo_tools", "wo_parts", "wo_tasks", "work_orders",
		} {
			if _, err := tx.Exec(ctx, `DELETE FROM public.`+table+` WHERE tenant_id = public.current_tenant_id()`); err != nil {
				return fmt.Errorf("%s: %w", table, err)
			}
		}
		for _, kind := range []string{"ACTION", "CAUSE", "SYMPTOM"} {
			if _, err := tx.Exec(ctx, `DELETE FROM public.failure_codes WHERE tenant_id = public.current_tenant_id() AND kind = $1`, kind); err != nil {
				return fmt.Errorf("failure_codes(%s): %w", kind, err)
			}
		}
		for _, table := range []string{
			"stocktake_reconciliations", "stocktake_counts", "stocktake_assignees", "stocktakes",
			"stock_transactions", "stock_balances", "stock_items", "stock_uoms",
			"job_template_tools", "job_template_parts", "job_template_tasks", "job_templates",
			"approval_actions", "approval_request_steps", "approval_requests",
			"approval_delegations", "approval_rule_steps", "approval_rules",
			"work_request_photos", "work_requests",
			"asset_events", "assets",
			"asset_code_counters", "asset_code_formats",
			"asset_categories", "locations", "asset_conditions", "vendors",
			"user_role_assignments", "role_permissions", "roles",
			"employees", "users", "departments", "sites", "companies",
		} {
			if _, err := tx.Exec(ctx, `DELETE FROM public.`+table+` WHERE tenant_id = public.current_tenant_id()`); err != nil {
				return fmt.Errorf("%s: %w", table, err)
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM public.tenants WHERE id = $1::uuid`, id.String()); err != nil {
			return fmt.Errorf("tenants: %w", err)
		}
		for _, enable := range []string{
			`ALTER TABLE public.asset_events ENABLE TRIGGER asset_events_append_only`,
			`ALTER TABLE public.approval_actions ENABLE TRIGGER approval_actions_append_only`,
			`ALTER TABLE public.wo_status_history ENABLE TRIGGER wo_status_history_append_only`,
		} {
			if _, err := tx.Exec(ctx, enable); err != nil {
				return fmt.Errorf("%s: %w", enable, err)
			}
		}
		return nil
	})
	if err != nil {
		t.Errorf("cleanupTenant(%s): %v", id, err)
	}
}

type latencySummary struct {
	Count int
	Min   time.Duration
	P50   time.Duration
	P95   time.Duration
	P99   time.Duration
	Max   time.Duration
}

func computeLatencies(samples []time.Duration) latencySummary {
	if len(samples) == 0 {
		return latencySummary{}
	}
	sorted := slices.Clone(samples)
	slices.Sort(sorted)
	pct := func(p float64) time.Duration {
		idx := int(math.Ceil(p*float64(len(sorted)))) - 1
		if idx < 0 {
			idx = 0
		}
		if idx >= len(sorted) {
			idx = len(sorted) - 1
		}
		return sorted[idx]
	}
	return latencySummary{
		Count: len(sorted),
		Min:   sorted[0],
		P50:   pct(0.50),
		P95:   pct(0.95),
		P99:   pct(0.99),
		Max:   sorted[len(sorted)-1],
	}
}

func (l latencySummary) String() string {
	ms := func(d time.Duration) float64 {
		return float64(d) / float64(time.Millisecond)
	}
	return fmt.Sprintf("n=%d min=%.2fms p50=%.2fms p95=%.2fms p99=%.2fms max=%.2fms",
		l.Count, ms(l.Min), ms(l.P50), ms(l.P95), ms(l.P99), ms(l.Max))
}

func isDeadlock(err error) bool {
	if err == nil {
		return false
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "40P01" {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "40p01") || strings.Contains(msg, "deadlock")
}

func parseMilliQty(s string) (int64, error) {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0, err
	}
	return int64(math.Round(f * 1000)), nil
}

func tenantGrant(perm authz.Permission, dt authz.DataType) authz.Scoped {
	return authz.NewGrants([]authz.Grant{{
		Permission: perm,
		DataScope:  authz.DataScopeAll,
		Scope: authz.Scope{
			Type:           authz.ScopeTenant,
			DepartmentMode: authz.DeptAll,
		},
	}}).Filter(perm, dt)
}

func siteGrant(perm authz.Permission, companyID, siteID uuid.UUID, dt authz.DataType) authz.Scoped {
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
	}}).Filter(perm, dt)
}

// TestStockRaceAndBidirectionalTransferDeadlock validates stock balance conservation
// and deadlock-free bidirectional transfers under 50 concurrent workers.
func TestStockRaceAndBidirectionalTransferDeadlock(t *testing.T) {
	tid := createTestTenant(t, "stock")
	ctx := tenant.WithID(t.Context(), tid)
	store := stock.NewStore(appDB)

	var companyID, site1ID, site2ID, whAID, whBID, actorID uuid.UUID
	if err := asOwner(t.Context(), tid, func(tx pgx.Tx) error {
		if err := tx.QueryRow(t.Context(), `INSERT INTO public.companies (code, name) VALUES ('LT-CO', 'Loadtest Co') RETURNING id`).Scan(&companyID); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(), `INSERT INTO public.sites (company_id, code, name) VALUES ($1, 'S1', 'Site A') RETURNING id`, companyID).Scan(&site1ID); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(), `INSERT INTO public.sites (company_id, code, name) VALUES ($1, 'S2', 'Site B') RETURNING id`, companyID).Scan(&site2ID); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(), `
			INSERT INTO public.locations (company_id, site_id, type, code, name)
			VALUES ($1, $2, 'GUDANG', 'GDG-A', 'Gudang A') RETURNING id`, companyID, site1ID).Scan(&whAID); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(), `
			INSERT INTO public.locations (company_id, site_id, type, code, name)
			VALUES ($1, $2, 'GUDANG', 'GDG-B', 'Gudang B') RETURNING id`, companyID, site2ID).Scan(&whBID); err != nil {
			return err
		}
		return tx.QueryRow(t.Context(), `
			INSERT INTO public.users (idp_issuer, idp_subject, email, display_name, status)
			VALUES ('http://loadtest', 'stock-lt', 'stock.lt@example.test', 'Stock Loadtest', 'active') RETURNING id`).Scan(&actorID)
	}); err != nil {
		t.Fatalf("seed stock fixture: %v", err)
	}

	uoms, err := store.ListUoMs(ctx)
	if err != nil {
		t.Fatalf("ListUoMs: %v", err)
	}
	var pcsID uuid.UUID
	for _, u := range uoms {
		if u.Code == "PCS" {
			pcsID = u.ID
			break
		}
	}
	if pcsID == uuid.Nil {
		t.Fatal("default PCS UoM not found")
	}

	item, err := store.CreateItem(ctx, actorID, stock.CreateItemInput{
		SKU:       "LT-BRG-6205",
		Name:      "Loadtest Bearing 6205",
		BaseUoMID: pcsID,
		Category:  "Mechanical",
		MinStock:  "10.000",
	})
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}

	scope := tenantGrant(authz.StockMove, stock.Data("sb"))
	for _, wh := range []struct {
		id  uuid.UUID
		ref string
	}{
		{whAID, "INIT-A"},
		{whBID, "INIT-B"},
	} {
		if _, err := store.RecordTransaction(ctx, scope, actorID, stock.RecordTransactionInput{
			TxType:              stock.TxIn,
			StockItemID:         item.ID,
			WarehouseLocationID: wh.id,
			Qty:                 "200.000",
			ReferenceNo:         wh.ref,
		}); err != nil {
			t.Fatalf("seed initial stock (%s): %v", wh.ref, err)
		}
	}

	const (
		keluarWorkers = 20
		trfABWorkers  = 15
		trfBAWorkers  = 15
		totalWorkers  = keluarWorkers + trfABWorkers + trfBAWorkers
	)

	var (
		keluarOK    atomic.Int64
		keluarInsuf atomic.Int64
		trfABOK     atomic.Int64
		trfABInsuf  atomic.Int64
		trfBAOK     atomic.Int64
		trfBAInsuf  atomic.Int64
		deadlocks   atomic.Int64
		unexpected  atomic.Int64
		errMu       sync.Mutex
		unexpectedE []error
	)
	latencies := make([]time.Duration, totalWorkers)

	start := make(chan struct{})
	var wg sync.WaitGroup

	runWorker := func(idx int, fn func() error, onOK, onInsuf *atomic.Int64) {
		defer wg.Done()
		<-start
		t0 := time.Now()
		err := fn()
		latencies[idx] = time.Since(t0)
		switch {
		case err == nil:
			onOK.Add(1)
		case errors.Is(err, stock.ErrInsufficientStock):
			onInsuf.Add(1)
		case isDeadlock(err):
			deadlocks.Add(1)
			errMu.Lock()
			unexpectedE = append(unexpectedE, fmt.Errorf("worker %d deadlock: %w", idx, err))
			errMu.Unlock()
		default:
			unexpected.Add(1)
			errMu.Lock()
			unexpectedE = append(unexpectedE, fmt.Errorf("worker %d: %w", idx, err))
			errMu.Unlock()
		}
	}

	workerIdx := 0
	for i := range keluarWorkers {
		idx := workerIdx
		workerIdx++
		ref := fmt.Sprintf("OUT-%02d", i)
		wg.Add(1)
		go runWorker(idx, func() error {
			_, err := store.RecordTransaction(ctx, scope, actorID, stock.RecordTransactionInput{
				TxType:              stock.TxOut,
				StockItemID:         item.ID,
				WarehouseLocationID: whAID,
				Qty:                 "15",
				ReferenceNo:         ref,
			})
			return err
		}, &keluarOK, &keluarInsuf)
	}
	for i := range trfABWorkers {
		idx := workerIdx
		workerIdx++
		ref := fmt.Sprintf("TRF-AB-%02d", i)
		wg.Add(1)
		go runWorker(idx, func() error {
			_, err := store.RecordTransaction(ctx, scope, actorID, stock.RecordTransactionInput{
				TxType:                         stock.TxTransfer,
				StockItemID:                    item.ID,
				WarehouseLocationID:            whAID,
				DestinationWarehouseLocationID: &whBID,
				Qty:                            "5",
				ReferenceNo:                    ref,
			})
			return err
		}, &trfABOK, &trfABInsuf)
	}
	for i := range trfBAWorkers {
		idx := workerIdx
		workerIdx++
		ref := fmt.Sprintf("TRF-BA-%02d", i)
		wg.Add(1)
		go runWorker(idx, func() error {
			_, err := store.RecordTransaction(ctx, scope, actorID, stock.RecordTransactionInput{
				TxType:                         stock.TxTransfer,
				StockItemID:                    item.ID,
				WarehouseLocationID:            whBID,
				DestinationWarehouseLocationID: &whAID,
				Qty:                            "5",
				ReferenceNo:                    ref,
			})
			return err
		}, &trfBAOK, &trfBAInsuf)
	}

	close(start)
	wg.Wait()

	stats := computeLatencies(latencies)
	bals, err := store.ListBalances(ctx, scope, stock.BalanceListFilter{StockItemID: item.ID})
	if err != nil {
		t.Fatalf("ListBalances: %v", err)
	}
	var finalAMilli, finalBMilli int64
	for _, b := range bals.Items {
		q, err := parseMilliQty(b.Qty)
		if err != nil {
			t.Fatalf("parse balance %q: %v", b.Qty, err)
		}
		switch b.WarehouseLocationID {
		case whAID:
			finalAMilli = q
		case whBID:
			finalBMilli = q
		}
	}

	expectedTotalMilli := int64(400_000) - keluarOK.Load()*15_000
	actualTotalMilli := finalAMilli + finalBMilli

	t.Logf("StockRaceAndTransfer latency: %s", stats)
	t.Logf("StockRaceAndTransfer counts: keluar_ok=%d keluar_insuf=%d trfAB_ok=%d trfAB_insuf=%d trfBA_ok=%d trfBA_insuf=%d deadlocks=%d unexpected=%d",
		keluarOK.Load(), keluarInsuf.Load(), trfABOK.Load(), trfABInsuf.Load(), trfBAOK.Load(), trfBAInsuf.Load(), deadlocks.Load(), unexpected.Load())
	t.Logf("StockRaceAndTransfer balances: GDG-A=%.3f GDG-B=%.3f total=%.3f expected=%.3f",
		float64(finalAMilli)/1000, float64(finalBMilli)/1000, float64(actualTotalMilli)/1000, float64(expectedTotalMilli)/1000)

	if deadlocks.Load() != 0 {
		t.Fatalf("deadlocks = %d, want 0; errors=%v", deadlocks.Load(), unexpectedE)
	}
	if unexpected.Load() != 0 {
		t.Fatalf("unexpected errors = %d, want 0; errors=%v", unexpected.Load(), unexpectedE)
	}
	if finalAMilli < 0 || finalBMilli < 0 {
		t.Fatalf("negative final balance: GDG-A=%.3f GDG-B=%.3f", float64(finalAMilli)/1000, float64(finalBMilli)/1000)
	}
	if actualTotalMilli != expectedTotalMilli {
		t.Fatalf("balance conservation violated: finalA+finalB=%.3f, want %.3f",
			float64(actualTotalMilli)/1000, float64(expectedTotalMilli)/1000)
	}
}

// TestStocktakeOfflineBatchSyncBurst validates concurrent idempotent offline scan batch syncs.
func TestStocktakeOfflineBatchSyncBurst(t *testing.T) {
	tid := createTestTenant(t, "stocktake")
	ctx := tenant.WithID(t.Context(), tid)
	store := stocktakes.NewStore(appDB, approvals.NewStore(appDB, nil))

	var (
		companyID  uuid.UUID
		site1ID    uuid.UUID
		locID      uuid.UUID
		deptID     uuid.UUID
		catID      uuid.UUID
		condGoodID uuid.UUID
		managerID  uuid.UUID
		clerkID    uuid.UUID
	)
	const seededAssets = 50
	assetIDs := make([]uuid.UUID, 0, seededAssets)
	assetCodes := make([]string, 0, seededAssets)

	if err := asOwner(t.Context(), tid, func(tx pgx.Tx) error {
		if err := tx.QueryRow(t.Context(), `INSERT INTO public.companies (code, name) VALUES ('ST-CO', 'Stocktake Loadtest Co') RETURNING id`).Scan(&companyID); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(), `INSERT INTO public.sites (company_id, code, name) VALUES ($1, 'S1', 'Site Utama') RETURNING id`, companyID).Scan(&site1ID); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(), `INSERT INTO public.locations (company_id, site_id, type, code, name) VALUES ($1, $2, 'GEDUNG', 'GDG-01', 'Gedung Utama') RETURNING id`, companyID, site1ID).Scan(&locID); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(), `INSERT INTO public.departments (company_id, code, name) VALUES ($1, 'OPS', 'Operations') RETURNING id`, companyID).Scan(&deptID); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(), `INSERT INTO public.asset_categories (code, name) VALUES ('MESIN', 'Mesin') RETURNING id`).Scan(&catID); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(), `SELECT id FROM public.asset_conditions WHERE tenant_id = public.current_tenant_id() AND code = 'BAIK'`).Scan(&condGoodID); err != nil {
			return err
		}
		for i := range seededAssets {
			code := fmt.Sprintf("ST-AST-%03d", i)
			var aid uuid.UUID
			if err := tx.QueryRow(t.Context(), `
				INSERT INTO public.assets (asset_code, name, category_id, company_id, site_id, location_id, department_id, status, condition_id)
				VALUES ($1, $2, $3, $4, $5, $6, $7, 'AKTIF', $8) RETURNING id`,
				code, fmt.Sprintf("Aset Opname %03d", i), catID, companyID, site1ID, locID, deptID, condGoodID).Scan(&aid); err != nil {
				return err
			}
			assetIDs = append(assetIDs, aid)
			assetCodes = append(assetCodes, code)
		}
		if err := tx.QueryRow(t.Context(), `
			INSERT INTO public.users (idp_issuer, idp_subject, email, display_name, status)
			VALUES ('http://loadtest', 'st-mgr', 'st.mgr@example.test', 'Manager Opname', 'active') RETURNING id`).Scan(&managerID); err != nil {
			return err
		}
		return tx.QueryRow(t.Context(), `
			INSERT INTO public.users (idp_issuer, idp_subject, email, display_name, status)
			VALUES ('http://loadtest', 'st-clk', 'st.clk@example.test', 'Petugas Opname', 'active') RETURNING id`).Scan(&clerkID)
	}); err != nil {
		t.Fatalf("seed stocktake fixture: %v", err)
	}

	site1Scope := siteGrant(authz.StocktakeManage, companyID, site1ID, stocktakes.Data("st"))
	created, err := store.Create(ctx, site1Scope, managerID, stocktakes.CreateInput{
		Title:           "Burst Sync Stocktake",
		SiteID:          site1ID,
		LocationID:      &locID,
		CategoryID:      &catID,
		PeriodStart:     "2026-12-01",
		PeriodEnd:       "2026-12-31",
		AssigneeUserIDs: []uuid.UUID{clerkID},
	})
	if err != nil {
		t.Fatalf("Create stocktake: %v", err)
	}
	started, err := store.Start(ctx, site1Scope, managerID, created.ID, created.Version)
	if err != nil {
		t.Fatalf("Start stocktake: %v", err)
	}

	// Snapshot asset versions before burst sync.
	versionsBefore := make(map[uuid.UUID]int32, len(assetIDs))
	if err := asOwner(t.Context(), tid, func(tx pgx.Tx) error {
		rows, err := tx.Query(t.Context(), `SELECT id, version FROM public.assets WHERE tenant_id = public.current_tenant_id()`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			var ver int32
			if err := rows.Scan(&id, &ver); err != nil {
				return err
			}
			versionsBefore[id] = ver
		}
		return rows.Err()
	}); err != nil {
		t.Fatalf("snapshot asset versions: %v", err)
	}

	const (
		workers      = 20
		uniquePerW   = 35
		sharedDupCnt = 15
		batchSize    = uniquePerW + sharedDupCnt
	)
	expectedUniqueTotal := workers*uniquePerW + sharedDupCnt

	baseTime := time.Now().UTC().Truncate(time.Second)
	latencies := make([]time.Duration, workers)
	var (
		totalAccepted  atomic.Int64
		totalDuplicate atomic.Int64
		unexpected     atomic.Int64
		errMu          sync.Mutex
		errs           []error
	)

	start := make(chan struct{})
	var wg sync.WaitGroup
	for w := range workers {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			items := make([]stocktakes.BatchCountItemInput, 0, batchSize)
			for j := range uniquePerW {
				code := assetCodes[(workerID*uniquePerW+j)%len(assetCodes)]
				items = append(items, stocktakes.BatchCountItemInput{
					IdempotencyKey:      fmt.Sprintf("w%02d-u%02d", workerID, j),
					ScannedCode:         code,
					ObservedLocationID:  &locID,
					ObservedConditionID: &condGoodID,
					ScanMethod:          stocktakes.ScanMethodQR,
					ScannedAt:           baseTime.Add(time.Duration(j) * time.Second),
				})
			}
			for j := range sharedDupCnt {
				code := assetCodes[j%len(assetCodes)]
				items = append(items, stocktakes.BatchCountItemInput{
					IdempotencyKey:      fmt.Sprintf("shared-dup-%02d", j),
					ScannedCode:         code,
					ObservedLocationID:  &locID,
					ObservedConditionID: &condGoodID,
					ScanMethod:          stocktakes.ScanMethodManual,
					ScannedAt:           baseTime.Add(time.Duration(uniquePerW+j) * time.Second),
				})
			}

			<-start
			t0 := time.Now()
			res, err := store.RecordCountsBatch(ctx, site1Scope, clerkID, started.ID, stocktakes.BatchCountsInput{Items: items})
			latencies[workerID] = time.Since(t0)
			if err != nil {
				unexpected.Add(1)
				errMu.Lock()
				errs = append(errs, fmt.Errorf("worker %d: %w", workerID, err))
				errMu.Unlock()
				return
			}
			if res.AcceptedCount+res.DuplicateCount != batchSize {
				unexpected.Add(1)
				errMu.Lock()
				errs = append(errs, fmt.Errorf("worker %d: accepted(%d)+duplicate(%d) != %d",
					workerID, res.AcceptedCount, res.DuplicateCount, batchSize))
				errMu.Unlock()
				return
			}
			totalAccepted.Add(int64(res.AcceptedCount))
			totalDuplicate.Add(int64(res.DuplicateCount))
		}(w)
	}

	close(start)
	wg.Wait()

	stats := computeLatencies(latencies)
	var dbRowCount int
	var versionDrift int
	if err := asOwner(t.Context(), tid, func(tx pgx.Tx) error {
		if err := tx.QueryRow(t.Context(), `
			SELECT count(*) FROM public.stocktake_counts
			 WHERE tenant_id = public.current_tenant_id() AND stocktake_id = $1`, started.ID).Scan(&dbRowCount); err != nil {
			return err
		}
		rows, err := tx.Query(t.Context(), `SELECT id, version FROM public.assets WHERE tenant_id = public.current_tenant_id()`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			var ver int32
			if err := rows.Scan(&id, &ver); err != nil {
				return err
			}
			if before, ok := versionsBefore[id]; ok && before != ver {
				versionDrift++
			}
		}
		return rows.Err()
	}); err != nil {
		t.Fatalf("verify stocktake counts and asset versions: %v", err)
	}

	t.Logf("StocktakeBatchSyncBurst latency: %s (SLO p95 <= 500ms)", stats)
	t.Logf("StocktakeBatchSyncBurst counts: accepted=%d duplicate=%d db_rows=%d expected_unique=%d version_drift=%d",
		totalAccepted.Load(), totalDuplicate.Load(), dbRowCount, expectedUniqueTotal, versionDrift)

	if unexpected.Load() != 0 {
		t.Fatalf("unexpected errors = %d: %v", unexpected.Load(), errs)
	}
	if dbRowCount != expectedUniqueTotal {
		t.Fatalf("stocktake_counts row count = %d, want %d", dbRowCount, expectedUniqueTotal)
	}
	if totalAccepted.Load() != int64(expectedUniqueTotal) {
		t.Fatalf("total accepted across batches = %d, want %d", totalAccepted.Load(), expectedUniqueTotal)
	}
	if versionDrift != 0 {
		t.Fatalf("public.assets version changed on %d assets during stocktake sync (ADR-0012 violation)", versionDrift)
	}
	if stats.P95 > 500*time.Millisecond {
		t.Errorf("StocktakeBatchSyncBurst p95 = %s exceeds 500ms SLO", stats.P95)
	}
}

// TestToolReservationContention validates PostgreSQL exclusion constraint enforcement
// when 20 concurrent work orders race to reserve the same serialized tool for overlapping slots.
func TestToolReservationContention(t *testing.T) {
	tid := createTestTenant(t, "tool")
	ctx := tenant.WithID(t.Context(), tid)

	approvalStore := approvals.NewStore(appDB, nil)
	woStore := workorders.NewStore(appDB, approvalStore, nil)
	woStore.RegisterApprovalHook()

	var (
		companyID  uuid.UUID
		site1ID    uuid.UUID
		locID      uuid.UUID
		deptID     uuid.UUID
		catID      uuid.UUID
		assetID    uuid.UUID
		toolID     uuid.UUID
		plannerID  uuid.UUID
		employeeID uuid.UUID
	)
	if err := asOwner(t.Context(), tid, func(tx pgx.Tx) error {
		if err := tx.QueryRow(t.Context(), `INSERT INTO public.companies (code, name) VALUES ('TL-CO', 'Tool Loadtest Co') RETURNING id`).Scan(&companyID); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(), `INSERT INTO public.sites (company_id, code, name) VALUES ($1, 'S1', 'Site Tool') RETURNING id`, companyID).Scan(&site1ID); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(), `INSERT INTO public.locations (company_id, site_id, type, code, name) VALUES ($1, $2, 'RUANGAN', 'RM-01', 'Bengkel') RETURNING id`, companyID, site1ID).Scan(&locID); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(), `INSERT INTO public.departments (company_id, code, name) VALUES ($1, 'MNT', 'Maintenance') RETURNING id`, companyID).Scan(&deptID); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(), `INSERT INTO public.asset_categories (code, name) VALUES ('TOOL', 'Peralatan') RETURNING id`).Scan(&catID); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(), `
			INSERT INTO public.assets (asset_code, name, category_id, company_id, site_id, location_id, department_id, status, is_tool)
			VALUES ('EQ-001', 'Pompa Utama', $1, $2, $3, $4, $5, 'AKTIF', false) RETURNING id`,
			catID, companyID, site1ID, locID, deptID).Scan(&assetID); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(), `
			INSERT INTO public.assets (asset_code, name, category_id, company_id, site_id, location_id, department_id, status, is_tool)
			VALUES ('TL-001', 'Torque Wrench 500Nm', $1, $2, $3, $4, $5, 'IDLE', true) RETURNING id`,
			catID, companyID, site1ID, locID, deptID).Scan(&toolID); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(), `
			INSERT INTO public.users (idp_issuer, idp_subject, email, display_name, status)
			VALUES ('http://loadtest', 'tl-planner', 'tl.planner@example.test', 'Tool Planner', 'active') RETURNING id`).Scan(&plannerID); err != nil {
			return err
		}
		return tx.QueryRow(t.Context(), `
			INSERT INTO public.employees (company_id, site_id, department_id, employee_no, name, position, is_active)
			VALUES ($1, $2, $3, 'EMP-01', 'Teknisi Satu', 'Technician', true) RETURNING id`,
			companyID, site1ID, deptID).Scan(&employeeID)
	}); err != nil {
		t.Fatalf("seed tool fixture: %v", err)
	}

	assetScope := siteGrant(authz.WOCreate, companyID, site1ID, assets.Data("a"))
	woScope := siteGrant(authz.WOCreate, companyID, site1ID, workorders.Data("w"))

	const contenders = 20
	woIDs := make([]uuid.UUID, contenders)
	for i := range contenders {
		wo, err := woStore.Create(ctx, assetScope, plannerID, workorders.CreateInput{
			AssetID:            assetID,
			Title:              fmt.Sprintf("Contention WO %02d", i),
			WOType:             workorders.TypeRepair,
			Priority:           workorders.PriorityHigh,
			IsEmergency:        true,
			EmergencyReason:    "Urgent repair",
			ExecutorType:       workorders.ExecutorInternal,
			AssignedEmployeeID: &employeeID,
		})
		if err != nil {
			t.Fatalf("create wo %d: %v", i, err)
		}
		woIDs[i] = wo.ID
	}

	base := time.Now().UTC().Truncate(time.Hour).Add(2 * time.Hour)
	latencies := make([]time.Duration, contenders)
	var (
		succeeded  atomic.Int64
		conflicts  atomic.Int64
		deadlocks  atomic.Int64
		unexpected atomic.Int64
		errMu      sync.Mutex
		errs       []error
	)

	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range contenders {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			// Overlapping 2-hour windows offset by idx minutes (all overlap [base+19m, base+2h)).
			from := base.Add(time.Duration(idx) * time.Minute)
			until := from.Add(2 * time.Hour)
			<-start
			t0 := time.Now()
			_, err := woStore.ReserveTool(ctx, woScope, plannerID, woIDs[idx], workorders.ReserveToolInput{
				ToolAssetID:   toolID,
				ReservedFrom:  from,
				ReservedUntil: until,
				Notes:         fmt.Sprintf("Contender %02d", idx),
			})
			latencies[idx] = time.Since(t0)
			switch {
			case err == nil:
				succeeded.Add(1)
			case errors.Is(err, workorders.ErrToolConflict):
				conflicts.Add(1)
			case isDeadlock(err):
				deadlocks.Add(1)
				errMu.Lock()
				errs = append(errs, fmt.Errorf("contender %d deadlock: %w", idx, err))
				errMu.Unlock()
			default:
				unexpected.Add(1)
				errMu.Lock()
				errs = append(errs, fmt.Errorf("contender %d: %w", idx, err))
				errMu.Unlock()
			}
		}(i)
	}

	close(start)
	wg.Wait()

	stats := computeLatencies(latencies)
	t.Logf("ToolReservationContention latency: %s", stats)
	t.Logf("ToolReservationContention counts: succeeded=%d conflicts=%d deadlocks=%d unexpected=%d",
		succeeded.Load(), conflicts.Load(), deadlocks.Load(), unexpected.Load())

	if deadlocks.Load() != 0 {
		t.Fatalf("deadlocks = %d, want 0; errors=%v", deadlocks.Load(), errs)
	}
	if unexpected.Load() != 0 {
		t.Fatalf("unexpected errors = %d, want 0; errors=%v", unexpected.Load(), errs)
	}
	if succeeded.Load() != 1 || conflicts.Load() != contenders-1 {
		t.Fatalf("got succeeded=%d conflicts=%d, want succeeded=1 conflicts=%d",
			succeeded.Load(), conflicts.Load(), contenders-1)
	}
}

// TestHighVolumeAssetReadWithRLS seeds 10,000 assets across two isolated tenants
// and benchmarks 200 concurrent filtered RLS reads plus EXPLAIN (ANALYZE, BUFFERS).
func TestHighVolumeAssetReadWithRLS(t *testing.T) {
	tenantA := createTestTenant(t, "hv-a")
	tenantB := createTestTenant(t, "hv-b")

	type tenantRefs struct {
		companyID uuid.UUID
		site1ID   uuid.UUID
		site2ID   uuid.UUID
		loc1ID    uuid.UUID
		loc2ID    uuid.UUID
		deptID    uuid.UUID
		cat1ID    uuid.UUID
		cat2ID    uuid.UUID
		condID    uuid.UUID
	}
	seedRefs := func(tid tenant.ID, tag string) tenantRefs {
		var r tenantRefs
		if err := asOwner(t.Context(), tid, func(tx pgx.Tx) error {
			if err := tx.QueryRow(t.Context(), `INSERT INTO public.companies (code, name) VALUES ($1, $2) RETURNING id`,
				"CO-"+tag, "Company "+tag).Scan(&r.companyID); err != nil {
				return err
			}
			if err := tx.QueryRow(t.Context(), `INSERT INTO public.sites (company_id, code, name) VALUES ($1, 'S1', 'Site One') RETURNING id`, r.companyID).Scan(&r.site1ID); err != nil {
				return err
			}
			if err := tx.QueryRow(t.Context(), `INSERT INTO public.sites (company_id, code, name) VALUES ($1, 'S2', 'Site Two') RETURNING id`, r.companyID).Scan(&r.site2ID); err != nil {
				return err
			}
			if err := tx.QueryRow(t.Context(), `INSERT INTO public.locations (company_id, site_id, type, code, name) VALUES ($1, $2, 'GEDUNG', 'L1', 'Gedung 1') RETURNING id`, r.companyID, r.site1ID).Scan(&r.loc1ID); err != nil {
				return err
			}
			if err := tx.QueryRow(t.Context(), `INSERT INTO public.locations (company_id, site_id, type, code, name) VALUES ($1, $2, 'GEDUNG', 'L2', 'Gedung 2') RETURNING id`, r.companyID, r.site2ID).Scan(&r.loc2ID); err != nil {
				return err
			}
			if err := tx.QueryRow(t.Context(), `INSERT INTO public.departments (company_id, code, name) VALUES ($1, 'OPS', 'Operations') RETURNING id`, r.companyID).Scan(&r.deptID); err != nil {
				return err
			}
			if err := tx.QueryRow(t.Context(), `INSERT INTO public.asset_categories (code, name) VALUES ('MESIN', 'Mesin') RETURNING id`).Scan(&r.cat1ID); err != nil {
				return err
			}
			if err := tx.QueryRow(t.Context(), `INSERT INTO public.asset_categories (code, name) VALUES ('LISTRIK', 'Listrik') RETURNING id`).Scan(&r.cat2ID); err != nil {
				return err
			}
			return tx.QueryRow(t.Context(), `SELECT id FROM public.asset_conditions WHERE tenant_id = public.current_tenant_id() AND code = 'BAIK'`).Scan(&r.condID)
		}); err != nil {
			t.Fatalf("seedRefs(%s): %v", tag, err)
		}
		return r
	}

	refsA := seedRefs(tenantA, "A")
	refsB := seedRefs(tenantB, "B")

	seedStart := time.Now()
	copyAssets := func(tid tenant.ID, r tenantRefs, count int, codePrefix string, nameTemplates []string) {
		tidUUID := uuid.MustParse(tid.String())
		statuses := []string{assets.StatusActive, assets.StatusActive, assets.StatusIdle, assets.StatusRepair}
		rows := make([][]any, count)
		for i := range count {
			siteID, locID := r.site1ID, r.loc1ID
			if i%2 == 1 {
				siteID, locID = r.site2ID, r.loc2ID
			}
			catID := r.cat1ID
			if i%3 == 0 {
				catID = r.cat2ID
			}
			rows[i] = []any{
				tidUUID,
				fmt.Sprintf("%s-%05d", codePrefix, i),
				fmt.Sprintf(nameTemplates[i%len(nameTemplates)], i),
				catID,
				r.companyID,
				siteID,
				locID,
				r.deptID,
				statuses[i%len(statuses)],
				r.condID,
			}
		}
		if err := asOwner(t.Context(), tid, func(tx pgx.Tx) error {
			copied, err := tx.CopyFrom(
				t.Context(),
				pgx.Identifier{"public", "assets"},
				[]string{"tenant_id", "asset_code", "name", "category_id", "company_id", "site_id", "location_id", "department_id", "status", "condition_id"},
				pgx.CopyFromRows(rows),
			)
			if err != nil {
				return err
			}
			if int(copied) != count {
				return fmt.Errorf("copied %d rows, want %d", copied, count)
			}
			return nil
		}); err != nil {
			t.Fatalf("copyAssets(%s): %v", codePrefix, err)
		}
	}

	copyAssets(tenantA, refsA, 8000, "TA", []string{
		"Pompa Sentrifugal Unit %05d",
		"Kompresor Udara Unit %05d",
		"Genset Cadangan Unit %05d",
		"Motor Induksi Unit %05d",
	})
	copyAssets(tenantB, refsB, 2000, "TB", []string{
		"TenantB Rahasia Unit %05d",
		"TenantB Pompa Unit %05d",
	})

	// Update planner statistics so EXPLAIN ANALYZE reflects realistic 10k-row plans.
	if err := asOwner(t.Context(), tenantA, func(tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), `ANALYZE public.assets`)
		return err
	}); err != nil {
		t.Fatalf("ANALYZE public.assets: %v", err)
	}
	t.Logf("Seeded 10,000 assets (8,000 Tenant A + 2,000 Tenant B) in %s", time.Since(seedStart).Round(time.Millisecond))

	assetStore := assets.NewStore(appDB)
	ctxA := tenant.WithID(t.Context(), tenantA)
	scopeA := tenantGrant(authz.AssetRead, assets.Data("a"))

	filters := []assets.Filter{
		{Query: "Pompa", Status: assets.StatusActive, SiteID: refsA.site1ID, Sort: "name", Limit: 25},
		{Query: "TA-00", SiteID: refsA.site2ID, Sort: "code", Desc: true, Limit: 25},
		{Status: assets.StatusIdle, Sort: "created_at", Desc: true, Limit: 50},
		{Query: "Kompresor", Status: assets.StatusActive, Sort: "status", Limit: 25},
		{SiteID: refsA.site1ID, Sort: "name", Offset: 50, Limit: 25},
	}

	const (
		workers      = 40
		queriesPerW  = 5
		totalQueries = workers * queriesPerW
		sloThreshold = 300 * time.Millisecond
	)

	latencies := make([]time.Duration, totalQueries)
	var (
		errCount   atomic.Int64
		leakCount  atomic.Int64
		totalItems atomic.Int64
		errMu      sync.Mutex
		errs       []error
	)

	start := make(chan struct{})
	var wg sync.WaitGroup
	for w := range workers {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			<-start
			for q := range queriesPerW {
				f := filters[(workerID+q)%len(filters)]
				t0 := time.Now()
				page, err := assetStore.List(ctxA, scopeA, f)
				latencies[workerID*queriesPerW+q] = time.Since(t0)
				if err != nil {
					errCount.Add(1)
					errMu.Lock()
					errs = append(errs, fmt.Errorf("w%d/q%d: %w", workerID, q, err))
					errMu.Unlock()
					continue
				}
				totalItems.Add(int64(len(page.Items)))
				for _, item := range page.Items {
					if item.CompanyID != refsA.companyID || strings.HasPrefix(item.Code, "TB-") {
						leakCount.Add(1)
					}
				}
			}
		}(w)
	}

	close(start)
	wg.Wait()

	stats := computeLatencies(latencies)
	t.Logf("HighVolumeAssetReadWithRLS latency: %s (SLO p95 <= 300ms)", stats)
	t.Logf("HighVolumeAssetReadWithRLS summary: queries=%d returned_items=%d errors=%d cross_tenant_leaks=%d",
		totalQueries, totalItems.Load(), errCount.Load(), leakCount.Load())

	// Run EXPLAIN (ANALYZE, BUFFERS) through appDB.InTx so RLS is active as the real app role.
	var planLines []string
	if err := appDB.InTx(ctxA, func(ctx context.Context, tx db.Tx) error {
		rows, err := tx.Query(ctx, `
			EXPLAIN (ANALYZE, BUFFERS)
			SELECT a.id, a.asset_code, a.name, a.status, a.site_id
			  FROM public.assets a
			  JOIN public.asset_categories c ON c.id = a.category_id
			  JOIN public.sites s ON s.id = a.site_id
			  JOIN public.locations l ON l.id = a.location_id
			  JOIN public.departments d ON d.id = a.department_id
			 WHERE (a.asset_code ILIKE $1 OR a.name ILIKE $1)
			   AND a.site_id = $2
			   AND a.status = $3
			 ORDER BY a.name ASC, a.id ASC
			 LIMIT 25 OFFSET 0`,
			"%Pompa%", refsA.site1ID, assets.StatusActive,
		)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var line string
			if err := rows.Scan(&line); err != nil {
				return err
			}
			planLines = append(planLines, line)
		}
		return rows.Err()
	}); err != nil {
		t.Fatalf("EXPLAIN ANALYZE: %v", err)
	}
	t.Logf("EXPLAIN (ANALYZE, BUFFERS) main filtered assets query (RLS active):\n%s", strings.Join(planLines, "\n"))

	if errCount.Load() != 0 {
		t.Fatalf("errors = %d, want 0: %v", errCount.Load(), errs)
	}
	if leakCount.Load() != 0 {
		t.Fatalf("cross-tenant asset leaks = %d, want 0", leakCount.Load())
	}
	if stats.P95 > sloThreshold {
		t.Errorf("HighVolumeAssetReadWithRLS p95 = %s exceeds %s SLO", stats.P95, sloThreshold)
	}
}
