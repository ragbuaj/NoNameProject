package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/auth"
	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/stock"
	"github.com/ragbuaj/NoNameProject/backend/internal/storage"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

type fakeStock struct {
	mu               sync.Mutex
	err              error
	uoms             []stock.UoM
	warehouses       []stock.WarehouseOption
	items            map[uuid.UUID]stock.ItemDetail
	itemSummary      stock.ItemSummary
	balances         []stock.BalanceRow
	transactions     []stock.Transaction
	lastScope        authz.Scoped
	lastItemFilter   stock.ItemListFilter
	lastBalFilter    stock.BalanceListFilter
	lastTxFilter     stock.TransactionListFilter
	lastCreateUoM    stock.CreateUoMInput
	lastCreateItem   stock.CreateItemInput
	lastUpdateItemID uuid.UUID
	lastUpdateItem   stock.UpdateItemInput
	lastRecordTx     stock.RecordTransactionInput
}

func (f *fakeStock) putItem(d stock.ItemDetail) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.items == nil {
		f.items = map[uuid.UUID]stock.ItemDetail{}
	}
	f.items[d.ID] = d
}

func (f *fakeStock) ListUoMs(_ context.Context) ([]stock.UoM, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	out := make([]stock.UoM, len(f.uoms))
	copy(out, f.uoms)
	return out, nil
}

func (f *fakeStock) CreateUoM(_ context.Context, _ uuid.UUID, in stock.CreateUoMInput) (stock.UoM, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastCreateUoM = in
	if f.err != nil {
		return stock.UoM{}, f.err
	}
	now := time.Now().UTC()
	u := stock.UoM{
		ID:        uuid.New(),
		Code:      in.Code,
		Name:      in.Name,
		IsActive:  true,
		CreatedAt: now,
		UpdatedAt: now,
	}
	f.uoms = append(f.uoms, u)
	return u, nil
}

func (f *fakeStock) ListWarehouses(_ context.Context, scope authz.Scoped) ([]stock.WarehouseOption, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastScope = scope
	if f.err != nil {
		return nil, f.err
	}
	out := make([]stock.WarehouseOption, len(f.warehouses))
	copy(out, f.warehouses)
	return out, nil
}

func (f *fakeStock) ListItems(_ context.Context, scope authz.Scoped, filter stock.ItemListFilter) (stock.ItemListResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastScope = scope
	f.lastItemFilter = filter
	if f.err != nil {
		return stock.ItemListResult{}, f.err
	}
	items := make([]stock.Item, 0, len(f.items))
	for _, d := range f.items {
		items = append(items, d.Item)
	}
	return stock.ItemListResult{
		Items:   items,
		Total:   len(items),
		Summary: f.itemSummary,
	}, nil
}

func (f *fakeStock) GetItem(_ context.Context, scope authz.Scoped, id uuid.UUID) (stock.ItemDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastScope = scope
	if f.err != nil {
		return stock.ItemDetail{}, f.err
	}
	d, ok := f.items[id]
	if !ok {
		return stock.ItemDetail{}, stock.ErrNotFound
	}
	return d, nil
}

func (f *fakeStock) CreateItem(_ context.Context, _ uuid.UUID, in stock.CreateItemInput) (stock.Item, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastCreateItem = in
	if f.err != nil {
		return stock.Item{}, f.err
	}
	now := time.Now().UTC()
	item := stock.Item{
		ID:              uuid.New(),
		SKU:             in.SKU,
		Name:            in.Name,
		BaseUoMID:       in.BaseUoMID,
		BaseUoMCode:     "PCS",
		BaseUoMName:     "Pieces",
		Category:        in.Category,
		MinStock:        in.MinStock,
		DefaultUnitCost: in.DefaultUnitCost,
		Notes:           in.Notes,
		IsActive:        true,
		TotalQty:        "0.000",
		WarehouseCount:  0,
		IsLowStock:      false,
		Version:         1,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if f.items == nil {
		f.items = map[uuid.UUID]stock.ItemDetail{}
	}
	f.items[item.ID] = stock.ItemDetail{Item: item}
	return item, nil
}

func (f *fakeStock) UpdateItem(_ context.Context, _ uuid.UUID, id uuid.UUID, in stock.UpdateItemInput) (stock.Item, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastUpdateItemID = id
	f.lastUpdateItem = in
	if f.err != nil {
		return stock.Item{}, f.err
	}
	d, ok := f.items[id]
	if !ok {
		return stock.Item{}, stock.ErrNotFound
	}
	if d.Version != in.Version {
		return stock.Item{}, stock.ErrVersionConflict
	}
	d.SKU = in.SKU
	d.Name = in.Name
	d.BaseUoMID = in.BaseUoMID
	d.Category = in.Category
	d.MinStock = in.MinStock
	d.DefaultUnitCost = in.DefaultUnitCost
	d.Notes = in.Notes
	d.IsActive = in.IsActive
	d.Version++
	d.UpdatedAt = time.Now().UTC()
	f.items[id] = d
	return d.Item, nil
}

func (f *fakeStock) ListBalances(_ context.Context, scope authz.Scoped, filter stock.BalanceListFilter) (stock.BalanceListResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastScope = scope
	f.lastBalFilter = filter
	if f.err != nil {
		return stock.BalanceListResult{}, f.err
	}
	out := make([]stock.BalanceRow, len(f.balances))
	copy(out, f.balances)
	return stock.BalanceListResult{Items: out, Total: len(out)}, nil
}

func (f *fakeStock) ListTransactions(_ context.Context, scope authz.Scoped, filter stock.TransactionListFilter) (stock.TransactionListResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastScope = scope
	f.lastTxFilter = filter
	if f.err != nil {
		return stock.TransactionListResult{}, f.err
	}
	out := make([]stock.Transaction, len(f.transactions))
	copy(out, f.transactions)
	return stock.TransactionListResult{Items: out, Total: len(out)}, nil
}

func (f *fakeStock) RecordTransaction(_ context.Context, scope authz.Scoped, actor uuid.UUID, in stock.RecordTransactionInput) (stock.Transaction, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastScope = scope
	f.lastRecordTx = in
	if f.err != nil {
		return stock.Transaction{}, f.err
	}
	now := time.Now().UTC()
	qtyDelta := in.Qty
	if in.TxType == stock.TxOut || in.TxType == stock.TxTransfer {
		qtyDelta = "-" + in.Qty
	}
	tx := stock.Transaction{
		ID:                             uuid.New(),
		TxNo:                           "STK-2026-ABCDEF",
		TxType:                         in.TxType,
		StockItemID:                    in.StockItemID,
		SKU:                            "FLT-001",
		ItemName:                       "Filter Oli",
		BaseUoMCode:                    "PCS",
		WarehouseLocationID:            in.WarehouseLocationID,
		WarehouseCode:                  "GDG-01",
		WarehouseName:                  "Gudang Utama",
		DestinationWarehouseLocationID: in.DestinationWarehouseLocationID,
		CompanyID:                      companyID,
		SiteID:                         siteID,
		SiteCode:                       "S-A",
		SiteName:                       "Site A",
		VendorID:                       in.VendorID,
		WorkOrderID:                    in.WorkOrderID,
		QtyDelta:                       qtyDelta,
		BalanceAfter:                   "10.000",
		UnitCost:                       in.UnitCost,
		ReferenceNo:                    in.ReferenceNo,
		Notes:                          in.Notes,
		CreatedBy:                      actor,
		CreatedByName:                  "Petugas Gudang",
		CreatedAt:                      now,
	}
	if in.DestinationWarehouseLocationID != nil {
		destSite := uuid.New()
		tx.DestinationWarehouseCode = "GDG-02"
		tx.DestinationWarehouseName = "Gudang Cabang"
		tx.DestinationSiteID = &destSite
		tx.DestinationSiteCode = "S-B"
		tx.DestinationSiteName = "Site B"
	}
	f.transactions = append(f.transactions, tx)
	return tx, nil
}

func stockGrants(perms ...authz.Permission) authz.Grants {
	return tenantGrants(perms...)
}

func doStock(t *testing.T, stk *fakeStock, g authz.Grants, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	quiet := slog.New(slog.DiscardHandler)
	authn := auth.Middleware(
		fixedVerifier{auth.Identity{Subject: "s", Tenant: tenant.MustParse(testTenant)}},
		fixedResolver{auth.User{ID: actorID}},
		quiet,
	)
	h := NewRouter(fakePinger{}, authn, &fakeOrg{}, &fakeAccess{grants: g}, &fakeEmployees{}, &fakeCategories{}, &fakeLocations{},
		&fakeVendors{}, &fakeTenantConfig{}, &fakeAssets{}, &fakeAttachments{}, &fakeMeters{}, &fakeImports{}, &fakeOnboarding{},
		&fakeApprovals{}, &fakeWorkRequests{}, &fakeWorkOrders{}, &fakeJobTemplates{}, &fakePM{}, &fakeTransfers{}, &fakeDisposals{}, &fakeStocktakes{}, stk, storage.NewMemory(), "https://app.test", quiet)
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer x")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestNewRouterPanicsWithoutStock(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected panic when stock store is nil")
		}
	}()
	NewRouter(fakePinger{}, denyAll, &fakeOrg{}, &fakeAccess{}, &fakeEmployees{}, &fakeCategories{}, &fakeLocations{},
		&fakeVendors{}, &fakeTenantConfig{}, &fakeAssets{}, &fakeAttachments{}, &fakeMeters{}, &fakeImports{}, &fakeOnboarding{},
		&fakeApprovals{}, &fakeWorkRequests{}, &fakeWorkOrders{}, &fakeJobTemplates{}, &fakePM{}, &fakeTransfers{}, &fakeDisposals{}, &fakeStocktakes{}, nil, storage.NewMemory(), "https://app.test", slog.New(slog.DiscardHandler))
}

func TestStockUnauthenticated(t *testing.T) {
	quiet := slog.New(slog.DiscardHandler)
	h := NewRouter(fakePinger{}, denyAll, &fakeOrg{}, &fakeAccess{}, &fakeEmployees{}, &fakeCategories{}, &fakeLocations{},
		&fakeVendors{}, &fakeTenantConfig{}, &fakeAssets{}, &fakeAttachments{}, &fakeMeters{}, &fakeImports{}, &fakeOnboarding{},
		&fakeApprovals{}, &fakeWorkRequests{}, &fakeWorkOrders{}, &fakeJobTemplates{}, &fakePM{}, &fakeTransfers{}, &fakeDisposals{}, &fakeStocktakes{}, &fakeStock{}, storage.NewMemory(), "https://app.test", quiet)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/stock/items", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want 401", rec.Code)
	}
}

func TestStockRBAC(t *testing.T) {
	itemID := uuid.New()
	uomID := uuid.New()
	whID := uuid.New()
	destWhID := uuid.New()
	stk := &fakeStock{}
	stk.putItem(stock.ItemDetail{
		Item: stock.Item{
			ID:          itemID,
			SKU:         "FLT-001",
			Name:        "Filter Oli",
			BaseUoMID:   uomID,
			BaseUoMCode: "PCS",
			BaseUoMName: "Pieces",
			MinStock:    "2.000",
			IsActive:    true,
			TotalQty:    "10.000",
			Version:     1,
		},
	})

	reqOnly := stockGrants(authz.StockAdjustRequest)
	for _, path := range []string{
		"/api/v1/stock/uoms",
		"/api/v1/stock/warehouses",
		"/api/v1/stock/items",
		"/api/v1/stock/items/" + itemID.String(),
		"/api/v1/stock/balances",
		"/api/v1/stock/transactions",
	} {
		rec := doStock(t, stk, reqOnly, http.MethodGet, path, "")
		if rec.Code != http.StatusOK {
			t.Errorf("stock.adjust.request GET %s = %d, want 200 (body=%s)", path, rec.Code, rec.Body.String())
		}
	}

	for _, tc := range []struct {
		method, path, body string
	}{
		{http.MethodPost, "/api/v1/stock/uoms", `{"code":"DRUM","name":"Drum"}`},
		{http.MethodPost, "/api/v1/stock/items", fmt.Sprintf(`{"sku":"A-1","name":"Part","base_uom_id":%q}`, uomID)},
		{http.MethodPatch, "/api/v1/stock/items/" + itemID.String(), `{"version":1,"name":"Part 2"}`},
		{http.MethodPost, "/api/v1/stock/transactions", fmt.Sprintf(`{"tx_type":"PENYESUAIAN","stock_item_id":%q,"warehouse_location_id":%q,"qty":"1","notes":"koreksi"}`, itemID, whID)},
	} {
		rec := doStock(t, stk, reqOnly, tc.method, tc.path, tc.body)
		if rec.Code != http.StatusForbidden {
			t.Errorf("stock.adjust.request %s %s = %d, want 403", tc.method, tc.path, rec.Code)
		}
	}

	moveOnly := stockGrants(authz.StockMove)
	adjustOnly := stockGrants(authz.StockAdjust)

	// stock.move allows MASUK, KELUAR, TRANSFER, and forbids PENYESUAIAN.
	for _, tc := range []struct {
		name string
		body string
	}{
		{"MASUK", fmt.Sprintf(`{"tx_type":"MASUK","stock_item_id":%q,"warehouse_location_id":%q,"qty":"5"}`, itemID, whID)},
		{"KELUAR", fmt.Sprintf(`{"tx_type":"KELUAR","stock_item_id":%q,"warehouse_location_id":%q,"qty":"2"}`, itemID, whID)},
		{"TRANSFER", fmt.Sprintf(`{"tx_type":"TRANSFER","stock_item_id":%q,"warehouse_location_id":%q,"destination_warehouse_location_id":%q,"qty":"1"}`, itemID, whID, destWhID)},
	} {
		rec := doStock(t, stk, moveOnly, http.MethodPost, "/api/v1/stock/transactions", tc.body)
		if rec.Code != http.StatusCreated {
			t.Errorf("stock.move POST %s = %d, want 201 (body=%s)", tc.name, rec.Code, rec.Body.String())
		}
		rec = doStock(t, stk, adjustOnly, http.MethodPost, "/api/v1/stock/transactions", tc.body)
		if rec.Code != http.StatusForbidden {
			t.Errorf("stock.adjust POST %s = %d, want 403", tc.name, rec.Code)
		}
	}

	adjustBody := fmt.Sprintf(`{"tx_type":"PENYESUAIAN","stock_item_id":%q,"warehouse_location_id":%q,"qty":"-1","notes":"selisih opname"}`, itemID, whID)
	if rec := doStock(t, stk, moveOnly, http.MethodPost, "/api/v1/stock/transactions", adjustBody); rec.Code != http.StatusForbidden {
		t.Errorf("stock.move POST PENYESUAIAN = %d, want 403", rec.Code)
	}
	if rec := doStock(t, stk, adjustOnly, http.MethodPost, "/api/v1/stock/transactions", adjustBody); rec.Code != http.StatusCreated {
		t.Errorf("stock.adjust POST PENYESUAIAN = %d, want 201 (body=%s)", rec.Code, rec.Body.String())
	}

	// Verify scope is built from the exact permission matching tx_type.
	siteMove := uuid.New()
	siteAdjust := uuid.New()
	splitGrants := authz.NewGrants([]authz.Grant{
		{
			Permission: authz.StockMove,
			DataScope:  authz.DataScopeAll,
			Scope:      authz.Scope{Type: authz.ScopeSite, CompanyID: companyID, SiteID: siteMove, DepartmentMode: authz.DeptAll},
			Sites:      []uuid.UUID{siteMove},
		},
		{
			Permission: authz.StockAdjust,
			DataScope:  authz.DataScopeAll,
			Scope:      authz.Scope{Type: authz.ScopeSite, CompanyID: companyID, SiteID: siteAdjust, DepartmentMode: authz.DeptAll},
			Sites:      []uuid.UUID{siteAdjust},
		},
	})

	rec := doStock(t, stk, splitGrants, http.MethodPost, "/api/v1/stock/transactions", adjustBody)
	if rec.Code != http.StatusCreated {
		t.Fatalf("splitGrants PENYESUAIAN = %d, want 201", rec.Code)
	}
	var adjustArgs []any
	stk.lastScope.SQL(func(v any) string { adjustArgs = append(adjustArgs, v); return "?" })
	if !containsUUID(adjustArgs, siteAdjust) || containsUUID(adjustArgs, siteMove) {
		t.Errorf("PENYESUAIAN scope args = %v, want siteAdjust=%s only", adjustArgs, siteAdjust)
	}

	masukBody := fmt.Sprintf(`{"tx_type":"MASUK","stock_item_id":%q,"warehouse_location_id":%q,"qty":"3"}`, itemID, whID)
	rec = doStock(t, stk, splitGrants, http.MethodPost, "/api/v1/stock/transactions", masukBody)
	if rec.Code != http.StatusCreated {
		t.Fatalf("splitGrants MASUK = %d, want 201", rec.Code)
	}
	var moveArgs []any
	stk.lastScope.SQL(func(v any) string { moveArgs = append(moveArgs, v); return "?" })
	if !containsUUID(moveArgs, siteMove) || containsUUID(moveArgs, siteAdjust) {
		t.Errorf("MASUK scope args = %v, want siteMove=%s only", moveArgs, siteMove)
	}
}

func containsUUID(args []any, target uuid.UUID) bool {
	for _, a := range args {
		switch v := a.(type) {
		case uuid.UUID:
			if v == target {
				return true
			}
		case []uuid.UUID:
			for _, id := range v {
				if id == target {
					return true
				}
			}
		}
	}
	return false
}

func TestStockUoMsAndWarehouses(t *testing.T) {
	now := time.Date(2026, 4, 18, 10, 0, 0, 0, time.UTC)
	whID := uuid.New()
	stk := &fakeStock{
		uoms: []stock.UoM{
			{ID: uuid.New(), Code: "PCS", Name: "Pieces", IsActive: true, CreatedAt: now, UpdatedAt: now},
		},
		warehouses: []stock.WarehouseOption{
			{ID: whID, Code: "GDG-01", Name: "Gudang Utama", SiteID: siteID, SiteCode: "S-A", SiteName: "Site A", CompanyID: companyID},
		},
	}
	g := stockGrants(authz.StockMove)

	rec := doStock(t, stk, g, http.MethodGet, "/api/v1/stock/uoms", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /uoms = %d, want 200", rec.Code)
	}
	var uomResp struct {
		Items []stockUoMJSON `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &uomResp); err != nil {
		t.Fatal(err)
	}
	if len(uomResp.Items) != 1 || uomResp.Items[0].Code != "PCS" {
		t.Errorf("uoms = %+v, want 1 item PCS", uomResp.Items)
	}

	rec = doStock(t, stk, g, http.MethodPost, "/api/v1/stock/uoms", `{"code":"drum","name":"Drum 200L"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /uoms = %d, want 201 (body=%s)", rec.Code, rec.Body.String())
	}
	if stk.lastCreateUoM.Code != "DRUM" {
		t.Errorf("normalized code = %q, want DRUM", stk.lastCreateUoM.Code)
	}

	rec = doStock(t, stk, g, http.MethodPost, "/api/v1/stock/uoms", `{"code":"123","name":""}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid POST /uoms = %d, want 422", rec.Code)
	}

	rec = doStock(t, stk, g, http.MethodGet, "/api/v1/stock/warehouses", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /warehouses = %d, want 200", rec.Code)
	}
	var whResp struct {
		Items []stockWarehouseJSON `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &whResp); err != nil {
		t.Fatal(err)
	}
	if len(whResp.Items) != 1 || whResp.Items[0].ID != whID || whResp.Items[0].SiteCode != "S-A" {
		t.Errorf("warehouses = %+v, want 1 warehouse %s", whResp.Items, whID)
	}
}

func TestStockItemsCRUD(t *testing.T) {
	uomID := uuid.New()
	whID := uuid.New()
	cost := "75000.00"
	now := time.Date(2026, 4, 18, 10, 0, 0, 0, time.UTC)

	stk := &fakeStock{
		itemSummary: stock.ItemSummary{
			TotalItems:     3,
			ActiveItems:    2,
			LowStockItems:  1,
			WarehouseCount: 2,
		},
	}
	g := stockGrants(authz.StockMove)

	// Create item
	createBody := fmt.Sprintf(`{"sku":"FLT-001","name":"Filter Oli","base_uom_id":%q,"category":"Filter","min_stock":"5","default_unit_cost":"75000.00","notes":"OEM"}`, uomID)
	rec := doStock(t, stk, g, http.MethodPost, "/api/v1/stock/items", createBody)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /items = %d, want 201 (body=%s)", rec.Code, rec.Body.String())
	}
	var created stockItemJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.SKU != "FLT-001" || created.DefaultUnitCost == nil || *created.DefaultUnitCost != cost {
		t.Errorf("created item = %+v", created)
	}

	// Attach a warehouse balance and verify GET /items/{id}
	d := stk.items[created.ID]
	d.Balances = []stock.ItemBalance{{
		WarehouseLocationID: whID,
		WarehouseCode:       "GDG-01",
		WarehouseName:       "Gudang Utama",
		SiteID:              siteID,
		SiteCode:            "S-A",
		SiteName:            "Site A",
		CompanyID:           companyID,
		Qty:                 "4.000",
		UpdatedAt:           now,
	}}
	stk.putItem(d)

	rec = doStock(t, stk, g, http.MethodGet, "/api/v1/stock/items/"+created.ID.String(), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /items/{id} = %d, want 200", rec.Code)
	}
	var detail stockItemDetailJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.ID != created.ID || len(detail.Balances) != 1 || detail.Balances[0].Qty != "4.000" {
		t.Errorf("detail = %+v", detail)
	}

	// List items with query params
	rec = doStock(t, stk, g, http.MethodGet, "/api/v1/stock/items?q=Filter&category=Filter&only_active=true&low_stock_only=true&limit=25&offset=5", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /items = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}
	if stk.lastItemFilter.Query != "Filter" || stk.lastItemFilter.Category != "Filter" ||
		stk.lastItemFilter.OnlyActive == nil || !*stk.lastItemFilter.OnlyActive ||
		!stk.lastItemFilter.LowStockOnly || stk.lastItemFilter.Limit != 25 || stk.lastItemFilter.Offset != 5 {
		t.Errorf("list filter = %+v", stk.lastItemFilter)
	}
	var listResp struct {
		Items   []stockItemJSON      `json:"items"`
		Total   int                  `json:"total"`
		Summary stockItemSummaryJSON `json:"summary"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if listResp.Total != 1 || listResp.Summary.TotalItems != 3 || listResp.Summary.LowStockItems != 1 || listResp.Summary.WarehouseCount != 2 {
		t.Errorf("list resp = %+v", listResp)
	}

	// Invalid query param -> 400
	if rec := doStock(t, stk, g, http.MethodGet, "/api/v1/stock/items?only_active=maybe", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("invalid only_active = %d, want 400", rec.Code)
	}

	// PATCH without sku/base_uom_id/default_unit_cost preserves existing values
	rec = doStock(t, stk, g, http.MethodPatch, "/api/v1/stock/items/"+created.ID.String(), `{"version":1,"name":"Filter Oli HD","min_stock":"10"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH /items/{id} = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}
	if stk.lastUpdateItem.SKU != "FLT-001" || stk.lastUpdateItem.BaseUoMID != uomID || stk.lastUpdateItem.Name != "Filter Oli HD" {
		t.Errorf("preserved update input = %+v", stk.lastUpdateItem)
	}
	if stk.lastUpdateItem.DefaultUnitCost == nil || *stk.lastUpdateItem.DefaultUnitCost != cost {
		t.Errorf("expected default_unit_cost preserved as %s, got %v", cost, stk.lastUpdateItem.DefaultUnitCost)
	}

	// PATCH with explicit default_unit_cost: null clears it and is_active: false deactivates it
	rec = doStock(t, stk, g, http.MethodPatch, "/api/v1/stock/items/"+created.ID.String(), `{"version":2,"name":"Filter Oli HD","default_unit_cost":null,"is_active":false}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH clear cost = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}
	if stk.lastUpdateItem.DefaultUnitCost != nil || stk.lastUpdateItem.IsActive {
		t.Errorf("expected nil cost & inactive, got cost=%v active=%v", stk.lastUpdateItem.DefaultUnitCost, stk.lastUpdateItem.IsActive)
	}
}

func TestStockBalancesAndTransactionsList(t *testing.T) {
	itemID := uuid.New()
	whID := uuid.New()
	woID := uuid.New()
	now := time.Date(2026, 4, 18, 10, 0, 0, 0, time.UTC)

	stk := &fakeStock{
		balances: []stock.BalanceRow{{
			ID:                  uuid.New(),
			StockItemID:         itemID,
			SKU:                 "FLT-001",
			ItemName:            "Filter Oli",
			Category:            "Filter",
			BaseUoMCode:         "PCS",
			MinStock:            "5.000",
			WarehouseLocationID: whID,
			WarehouseCode:       "GDG-01",
			WarehouseName:       "Gudang Utama",
			SiteID:              siteID,
			SiteCode:            "S-A",
			SiteName:            "Site A",
			CompanyID:           companyID,
			Qty:                 "3.000",
			IsLowStock:          true,
			UpdatedAt:           now,
		}},
		transactions: []stock.Transaction{{
			ID:                  uuid.New(),
			TxNo:                "STK-2026-000001",
			TxType:              stock.TxOut,
			StockItemID:         itemID,
			SKU:                 "FLT-001",
			ItemName:            "Filter Oli",
			BaseUoMCode:         "PCS",
			WarehouseLocationID: whID,
			WarehouseCode:       "GDG-01",
			WarehouseName:       "Gudang Utama",
			CompanyID:           companyID,
			SiteID:              siteID,
			SiteCode:            "S-A",
			SiteName:            "Site A",
			WorkOrderID:         &woID,
			WorkOrderNo:         "WO-2026-001",
			QtyDelta:            "-2.000",
			BalanceAfter:        "3.000",
			CreatedBy:           actorID,
			CreatedByName:       "Teknisi",
			CreatedAt:           now,
		}},
	}
	g := stockGrants(authz.StockMove)

	balPath := fmt.Sprintf("/api/v1/stock/balances?stock_item_id=%s&warehouse_location_id=%s&site_id=%s&low_stock_only=true&q=Filter&limit=10&offset=0", itemID, whID, siteID)
	rec := doStock(t, stk, g, http.MethodGet, balPath, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /balances = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}
	if stk.lastBalFilter.StockItemID != itemID || stk.lastBalFilter.WarehouseLocationID != whID || !stk.lastBalFilter.LowStockOnly {
		t.Errorf("balance filter = %+v", stk.lastBalFilter)
	}
	var balResp struct {
		Items []stockBalanceRowJSON `json:"items"`
		Total int                   `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &balResp); err != nil {
		t.Fatal(err)
	}
	if balResp.Total != 1 || len(balResp.Items) != 1 || !balResp.Items[0].IsLowStock {
		t.Errorf("balResp = %+v", balResp)
	}

	txPath := fmt.Sprintf("/api/v1/stock/transactions?stock_item_id=%s&warehouse_location_id=%s&site_id=%s&tx_type=KELUAR&work_order_id=%s&q=FLT&limit=10&offset=0", itemID, whID, siteID, woID)
	rec = doStock(t, stk, g, http.MethodGet, txPath, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /transactions = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}
	if stk.lastTxFilter.TxType != stock.TxOut || stk.lastTxFilter.WorkOrderID != woID {
		t.Errorf("tx filter = %+v", stk.lastTxFilter)
	}
	var txResp struct {
		Items []stockTransactionJSON `json:"items"`
		Total int                    `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &txResp); err != nil {
		t.Fatal(err)
	}
	if txResp.Total != 1 || len(txResp.Items) != 1 || txResp.Items[0].WorkOrderNo != "WO-2026-001" {
		t.Errorf("txResp = %+v", txResp)
	}

	if rec := doStock(t, stk, g, http.MethodGet, "/api/v1/stock/transactions?tx_type=UNKNOWN", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("invalid tx_type = %d, want 400", rec.Code)
	}
	if rec := doStock(t, stk, g, http.MethodGet, "/api/v1/stock/balances?site_id=not-a-uuid", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("invalid site_id = %d, want 400", rec.Code)
	}
}

func TestStockRecordTransactionValidation(t *testing.T) {
	itemID := uuid.New()
	whID := uuid.New()
	g := stockGrants(authz.StockMove, authz.StockAdjust)
	stk := &fakeStock{}

	cases := []struct {
		name      string
		body      string
		wantField string
	}{
		{
			name:      "missing tx_type",
			body:      fmt.Sprintf(`{"stock_item_id":%q,"warehouse_location_id":%q,"qty":"1"}`, itemID, whID),
			wantField: "tx_type",
		},
		{
			name:      "transfer missing destination",
			body:      fmt.Sprintf(`{"tx_type":"TRANSFER","stock_item_id":%q,"warehouse_location_id":%q,"qty":"1"}`, itemID, whID),
			wantField: "destination_warehouse_location_id",
		},
		{
			name:      "transfer same warehouse",
			body:      fmt.Sprintf(`{"tx_type":"TRANSFER","stock_item_id":%q,"warehouse_location_id":%q,"destination_warehouse_location_id":%q,"qty":"1"}`, itemID, whID, whID),
			wantField: "destination_warehouse_location_id",
		},
		{
			name:      "adjust missing notes",
			body:      fmt.Sprintf(`{"tx_type":"PENYESUAIAN","stock_item_id":%q,"warehouse_location_id":%q,"qty":"-1"}`, itemID, whID),
			wantField: "notes",
		},
		{
			name:      "masuk negative qty",
			body:      fmt.Sprintf(`{"tx_type":"MASUK","stock_item_id":%q,"warehouse_location_id":%q,"qty":"-5"}`, itemID, whID),
			wantField: "qty",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := doStock(t, stk, g, http.MethodPost, "/api/v1/stock/transactions", tc.body)
			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want 422 (body=%s)", rec.Code, rec.Body.String())
			}
			var got struct {
				Error  string            `json:"error"`
				Fields map[string]string `json:"fields"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if got.Fields[tc.wantField] == "" {
				t.Errorf("fields = %v, want key %q", got.Fields, tc.wantField)
			}
		})
	}
}

func TestStockErrorMapping(t *testing.T) {
	itemID := uuid.New()
	whID := uuid.New()
	g := stockGrants(authz.StockMove, authz.StockAdjust)
	body := fmt.Sprintf(`{"tx_type":"KELUAR","stock_item_id":%q,"warehouse_location_id":%q,"qty":"5"}`, itemID, whID)

	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
		wantRetry  string
	}{
		{"not found", stock.ErrNotFound, http.StatusNotFound, "not_found", ""},
		{"duplicate", stock.ErrDuplicate, http.StatusConflict, "duplicate", ""},
		{"version conflict", stock.ErrVersionConflict, http.StatusConflict, "version_conflict", ""},
		{"insufficient stock", stock.ErrInsufficientStock, http.StatusConflict, "insufficient_stock", ""},
		{"not warehouse", stock.ErrNotWarehouse, http.StatusUnprocessableEntity, "not_warehouse", ""},
		{"validation error", &stock.ValidationError{Fields: map[string]string{"qty": "invalid_format"}}, http.StatusUnprocessableEntity, "validation_failed", ""},
		{"busy", stock.ErrBusy, http.StatusServiceUnavailable, "busy", "1"},
		{"deadline exceeded", context.DeadlineExceeded, http.StatusServiceUnavailable, "unavailable", ""},
		{"internal", errors.New("boom"), http.StatusInternalServerError, "internal", ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stk := &fakeStock{err: tc.err}
			rec := doStock(t, stk, g, http.MethodPost, "/api/v1/stock/transactions", body)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body=%s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
			var got struct {
				Error string `json:"error"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if got.Error != tc.wantCode {
				t.Errorf("error = %q, want %q", got.Error, tc.wantCode)
			}
			if tc.wantRetry != "" && rec.Header().Get("Retry-After") != tc.wantRetry {
				t.Errorf("Retry-After = %q, want %q", rec.Header().Get("Retry-After"), tc.wantRetry)
			}
		})
	}
}
