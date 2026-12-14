//go:build integration

package stock_test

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
	"github.com/ragbuaj/NoNameProject/backend/internal/db/stock"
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
		_, err := tx.Exec(ctx, `INSERT INTO public.tenants (id, slug, name) VALUES ($1, $2, $2)`, tenantA.String(), "stk-a-"+suffix)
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
			`ALTER TABLE public.audit_log DISABLE TRIGGER audit_log_append_only`,
			`DELETE FROM public.audit_log WHERE tenant_id = public.current_tenant_id()`,
			`ALTER TABLE public.audit_log ENABLE TRIGGER audit_log_append_only`,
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
			"stock_transactions", "stock_balances", "stock_items", "stock_uoms",
			"locations", "asset_conditions", "asset_code_formats",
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
	companyID uuid.UUID
	site1ID   uuid.UUID
	site2ID   uuid.UUID
	wh1ID     uuid.UUID
	wh2ID     uuid.UUID
	room1ID   uuid.UUID
	actorID   uuid.UUID
}

func seedFixture(t *testing.T) fixture {
	t.Helper()
	ctx := context.Background()
	var f fixture
	err := asOwner(ctx, tenantA, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO public.companies (code, name) VALUES ('CMP1', 'Company One') RETURNING id`).Scan(&f.companyID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO public.sites (company_id, code, name) VALUES ($1, 'S1', 'Site One') RETURNING id`, f.companyID).Scan(&f.site1ID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO public.sites (company_id, code, name) VALUES ($1, 'S2', 'Site Two') RETURNING id`, f.companyID).Scan(&f.site2ID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.locations (company_id, site_id, type, code, name)
			VALUES ($1, $2, 'GUDANG', 'GDG-01', 'Gudang Utama')
			RETURNING id`, f.companyID, f.site1ID).Scan(&f.wh1ID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.locations (company_id, site_id, type, code, name)
			VALUES ($1, $2, 'GUDANG', 'GDG-02', 'Gudang Site Dua')
			RETURNING id`, f.companyID, f.site2ID).Scan(&f.wh2ID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.locations (company_id, site_id, type, code, name)
			VALUES ($1, $2, 'RUANGAN', 'RM-01', 'Ruang Kontrol')
			RETURNING id`, f.companyID, f.site1ID).Scan(&f.room1ID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.users (idp_issuer, idp_subject, email, display_name, status)
			VALUES ('http://itest', 'stock-admin', 'stock.admin@example.test', 'Stock Admin', 'active')
			RETURNING id`).Scan(&f.actorID); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatalf("seedFixture: %v", err)
	}
	return f
}

func tenantScope() authz.Scoped {
	return authz.NewGrants([]authz.Grant{{
		Permission: authz.StockMove,
		DataScope:  authz.DataScopeAll,
		Scope: authz.Scope{
			Type:           authz.ScopeTenant,
			DepartmentMode: authz.DeptAll,
		},
	}}).Filter(authz.StockMove, stock.Data("sb"))
}

func siteScope(companyID, siteID uuid.UUID) authz.Scoped {
	return authz.NewGrants([]authz.Grant{{
		Permission: authz.StockMove,
		DataScope:  authz.DataScopeAll,
		Scope: authz.Scope{
			Type:           authz.ScopeSite,
			CompanyID:      companyID,
			SiteID:         siteID,
			DepartmentMode: authz.DeptAll,
		},
		Sites: []uuid.UUID{siteID},
	}}).Filter(authz.StockMove, stock.Data("sb"))
}

func TestStockLifecycleAndScopeIsolation(t *testing.T) {
	f := seedFixture(t)
	ctx := tenant.WithID(context.Background(), tenantA)
	store := stock.NewStore(appDB)

	// 1. Lazy seed default 8 UoMs + CreateUoM.
	uoms, err := store.ListUoMs(ctx)
	if err != nil {
		t.Fatalf("ListUoMs: %v", err)
	}
	if len(uoms) != 8 {
		t.Fatalf("len(uoms) = %d, want 8 default UoMs", len(uoms))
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

	customUoM, err := store.CreateUoM(ctx, f.actorID, stock.CreateUoMInput{
		Code: "drum",
		Name: "Drum 200L",
	})
	if err != nil {
		t.Fatalf("CreateUoM: %v", err)
	}
	if customUoM.Code != "DRUM" {
		t.Fatalf("customUoM.Code = %q, want DRUM", customUoM.Code)
	}
	if _, err := store.CreateUoM(ctx, f.actorID, stock.CreateUoMInput{Code: "DRUM", Name: "Dup"}); !errors.Is(err, stock.ErrDuplicate) {
		t.Fatalf("duplicate CreateUoM err = %v, want ErrDuplicate", err)
	}

	// 2. ListWarehouses respects GUDANG type and site scope.
	allWh, err := store.ListWarehouses(ctx, tenantScope())
	if err != nil {
		t.Fatalf("ListWarehouses(tenant): %v", err)
	}
	if len(allWh) != 2 {
		t.Fatalf("len(allWh) = %d, want 2 GUDANG locations", len(allWh))
	}
	site1Wh, err := store.ListWarehouses(ctx, siteScope(f.companyID, f.site1ID))
	if err != nil {
		t.Fatalf("ListWarehouses(site1): %v", err)
	}
	if len(site1Wh) != 1 || site1Wh[0].ID != f.wh1ID {
		t.Fatalf("site1 warehouses = %+v, want only wh1", site1Wh)
	}

	// 3. CreateItem + UpdateItem + version conflict.
	cost := "75000.00"
	item, err := store.CreateItem(ctx, f.actorID, stock.CreateItemInput{
		SKU:             "SP-BRG-6205",
		Name:            "Ball Bearing 6205",
		BaseUoMID:       pcsID,
		Category:        "Mechanical",
		MinStock:        "5.000",
		DefaultUnitCost: &cost,
		Notes:           "Standard bearing",
	})
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}
	if item.Version != 1 || item.BaseUoMCode != "PCS" || item.TotalQty != "0.000" {
		t.Fatalf("unexpected created item: %+v", item)
	}

	updated, err := store.UpdateItem(ctx, f.actorID, item.ID, stock.UpdateItemInput{
		Version:         1,
		SKU:             "SP-BRG-6205",
		Name:            "Ball Bearing 6205-2RS",
		BaseUoMID:       pcsID,
		Category:        "Mechanical",
		MinStock:        "4.000",
		DefaultUnitCost: &cost,
		Notes:           "Sealed bearing",
		IsActive:        true,
	})
	if err != nil {
		t.Fatalf("UpdateItem: %v", err)
	}
	if updated.Version != 2 || updated.Name != "Ball Bearing 6205-2RS" {
		t.Fatalf("unexpected updated item: %+v", updated)
	}
	if _, err := store.UpdateItem(ctx, f.actorID, item.ID, stock.UpdateItemInput{
		Version:   1,
		SKU:       "SP-BRG-6205",
		Name:      "Stale",
		BaseUoMID: pcsID,
		IsActive:  true,
	}); !errors.Is(err, stock.ErrVersionConflict) {
		t.Fatalf("stale UpdateItem err = %v, want ErrVersionConflict", err)
	}

	// 4. Reject non-GUDANG location (RUANGAN).
	if _, err := store.RecordTransaction(ctx, tenantScope(), f.actorID, stock.RecordTransactionInput{
		TxType:              stock.TxIn,
		StockItemID:         item.ID,
		WarehouseLocationID: f.room1ID,
		Qty:                 "10",
	}); !errors.Is(err, stock.ErrNotWarehouse) {
		t.Fatalf("RecordTransaction(RUANGAN) err = %v, want ErrNotWarehouse", err)
	}

	// 5. MASUK 10.500 to wh1.
	txIn, err := store.RecordTransaction(ctx, tenantScope(), f.actorID, stock.RecordTransactionInput{
		TxType:              stock.TxIn,
		StockItemID:         item.ID,
		WarehouseLocationID: f.wh1ID,
		Qty:                 "10.500",
		UnitCost:            &cost,
		ReferenceNo:         "PO-001",
		Notes:               "Initial stock",
	})
	if err != nil {
		t.Fatalf("RecordTransaction(MASUK): %v", err)
	}
	if txIn.QtyDelta != "10.500" || txIn.BalanceAfter != "10.500" {
		t.Fatalf("MASUK delta=%s balance=%s, want 10.500 / 10.500", txIn.QtyDelta, txIn.BalanceAfter)
	}

	// 6. KELUAR 3.000 from wh1 -> balance 7.500.
	txOut, err := store.RecordTransaction(ctx, tenantScope(), f.actorID, stock.RecordTransactionInput{
		TxType:              stock.TxOut,
		StockItemID:         item.ID,
		WarehouseLocationID: f.wh1ID,
		Qty:                 "3",
		ReferenceNo:         "WO-001",
	})
	if err != nil {
		t.Fatalf("RecordTransaction(KELUAR): %v", err)
	}
	if txOut.QtyDelta != "-3.000" || txOut.BalanceAfter != "7.500" {
		t.Fatalf("KELUAR delta=%s balance=%s, want -3.000 / 7.500", txOut.QtyDelta, txOut.BalanceAfter)
	}

	// 7. Over-withdraw -> ErrInsufficientStock.
	if _, err := store.RecordTransaction(ctx, tenantScope(), f.actorID, stock.RecordTransactionInput{
		TxType:              stock.TxOut,
		StockItemID:         item.ID,
		WarehouseLocationID: f.wh1ID,
		Qty:                 "8",
	}); !errors.Is(err, stock.ErrInsufficientStock) {
		t.Fatalf("over-withdraw err = %v, want ErrInsufficientStock", err)
	}

	// 8. TRANSFER 2.500 from wh1 to wh2 -> wh1=5.000, wh2=2.500.
	txTrf, err := store.RecordTransaction(ctx, tenantScope(), f.actorID, stock.RecordTransactionInput{
		TxType:                         stock.TxTransfer,
		StockItemID:                    item.ID,
		WarehouseLocationID:            f.wh1ID,
		DestinationWarehouseLocationID: &f.wh2ID,
		Qty:                            "2.5",
		Notes:                          "Replenish site 2",
	})
	if err != nil {
		t.Fatalf("RecordTransaction(TRANSFER): %v", err)
	}
	if txTrf.QtyDelta != "-2.500" || txTrf.BalanceAfter != "5.000" {
		t.Fatalf("TRANSFER delta=%s balance=%s, want -2.500 / 5.000", txTrf.QtyDelta, txTrf.BalanceAfter)
	}

	// 9. PENYESUAIAN +1.000 and -2.000 on wh1 -> 6.000 -> 4.000.
	txAdjPos, err := store.RecordTransaction(ctx, tenantScope(), f.actorID, stock.RecordTransactionInput{
		TxType:              stock.TxAdjust,
		StockItemID:         item.ID,
		WarehouseLocationID: f.wh1ID,
		Qty:                 "1",
		Notes:               "Found extra unit",
	})
	if err != nil {
		t.Fatalf("RecordTransaction(PENYESUAIAN +1): %v", err)
	}
	if txAdjPos.BalanceAfter != "6.000" {
		t.Fatalf("PENYESUAIAN +1 balance = %s, want 6.000", txAdjPos.BalanceAfter)
	}

	txAdjNeg, err := store.RecordTransaction(ctx, tenantScope(), f.actorID, stock.RecordTransactionInput{
		TxType:              stock.TxAdjust,
		StockItemID:         item.ID,
		WarehouseLocationID: f.wh1ID,
		Qty:                 "-2",
		Notes:               "Damaged units written off",
	})
	if err != nil {
		t.Fatalf("RecordTransaction(PENYESUAIAN -2): %v", err)
	}
	if txAdjNeg.BalanceAfter != "4.000" {
		t.Fatalf("PENYESUAIAN -2 balance = %s, want 4.000", txAdjNeg.BalanceAfter)
	}

	// 10. ListBalances, ListItems, GetItem, ListTransactions & site scope isolation.
	allBal, err := store.ListBalances(ctx, tenantScope(), stock.BalanceListFilter{StockItemID: item.ID})
	if err != nil {
		t.Fatalf("ListBalances(tenant): %v", err)
	}
	if allBal.Total != 2 {
		t.Fatalf("allBal.Total = %d, want 2", allBal.Total)
	}

	site1Bal, err := store.ListBalances(ctx, siteScope(f.companyID, f.site1ID), stock.BalanceListFilter{StockItemID: item.ID})
	if err != nil {
		t.Fatalf("ListBalances(site1): %v", err)
	}
	if site1Bal.Total != 1 || site1Bal.Items[0].WarehouseLocationID != f.wh1ID || site1Bal.Items[0].Qty != "4.000" {
		t.Fatalf("site1Bal = %+v, want 1 row wh1 qty=4.000", site1Bal)
	}

	site2Detail, err := store.GetItem(ctx, siteScope(f.companyID, f.site2ID), item.ID)
	if err != nil {
		t.Fatalf("GetItem(site2): %v", err)
	}
	if site2Detail.TotalQty != "2.500" || len(site2Detail.Balances) != 1 || !site2Detail.IsLowStock {
		t.Fatalf("site2Detail = %+v, want total=2.500, 1 balance, low_stock=true", site2Detail)
	}

	// Site 1 user cannot record a transaction on Site 2 warehouse.
	if _, err := store.RecordTransaction(ctx, siteScope(f.companyID, f.site1ID), f.actorID, stock.RecordTransactionInput{
		TxType:              stock.TxOut,
		StockItemID:         item.ID,
		WarehouseLocationID: f.wh2ID,
		Qty:                 "1",
	}); !errors.Is(err, stock.ErrNotFound) {
		t.Fatalf("cross-site RecordTransaction err = %v, want ErrNotFound", err)
	}

	txList, err := store.ListTransactions(ctx, siteScope(f.companyID, f.site1ID), stock.TransactionListFilter{StockItemID: item.ID})
	if err != nil {
		t.Fatalf("ListTransactions(site1): %v", err)
	}
	if txList.Total != 5 {
		t.Fatalf("txList.Total = %d, want 5", txList.Total)
	}
}
