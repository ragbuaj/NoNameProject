package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/organization"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/stock"
)

// Stock is the store the spare part stock HTTP handlers use
// (*stock.Store in production, a fake in unit tests).
type Stock interface {
	ListUoMs(ctx context.Context) ([]stock.UoM, error)
	CreateUoM(ctx context.Context, actor uuid.UUID, in stock.CreateUoMInput) (stock.UoM, error)
	ListWarehouses(ctx context.Context, scope authz.Scoped) ([]stock.WarehouseOption, error)
	ListItems(ctx context.Context, scope authz.Scoped, filter stock.ItemListFilter) (stock.ItemListResult, error)
	GetItem(ctx context.Context, scope authz.Scoped, id uuid.UUID) (stock.ItemDetail, error)
	CreateItem(ctx context.Context, actor uuid.UUID, in stock.CreateItemInput) (stock.Item, error)
	UpdateItem(ctx context.Context, actor, id uuid.UUID, in stock.UpdateItemInput) (stock.Item, error)
	ListBalances(ctx context.Context, scope authz.Scoped, filter stock.BalanceListFilter) (stock.BalanceListResult, error)
	ListTransactions(ctx context.Context, scope authz.Scoped, filter stock.TransactionListFilter) (stock.TransactionListResult, error)
	RecordTransaction(ctx context.Context, scope authz.Scoped, actor uuid.UUID, in stock.RecordTransactionInput) (stock.Transaction, error)
}

var _ Stock = (*stock.Store)(nil)

type stockHandlers struct {
	store Stock
	log   *slog.Logger
}

func (h stockHandlers) register(rs *routes) {
	read := heldAny(authz.StockMove, authz.StockAdjust, authz.StockAdjustRequest)
	write := heldAny(authz.StockMove, authz.StockAdjust)

	rs.handle("GET /api/v1/stock/uoms", read, plain(h.listUoMs))
	rs.handle("POST /api/v1/stock/uoms", write, h.createUoM)
	rs.handle("GET /api/v1/stock/warehouses", read, plain(h.listWarehouses))
	rs.handle("GET /api/v1/stock/items", read, plain(h.listItems))
	rs.handle("POST /api/v1/stock/items", write, h.createItem)
	rs.handle("GET /api/v1/stock/items/{id}", read, plain(h.getItem))
	rs.handle("PATCH /api/v1/stock/items/{id}", write, h.updateItem)
	rs.handle("GET /api/v1/stock/balances", read, plain(h.listBalances))
	rs.handle("GET /api/v1/stock/transactions", read, plain(h.listTransactions))
	rs.handle("POST /api/v1/stock/transactions", write, h.recordTransaction)
}

func stockReadScope(r *http.Request) authz.Scoped {
	g := authz.GrantsFrom(r.Context())
	return g.Filter(authz.StockMove, stock.Data("sb")).
		Or(g.Filter(authz.StockAdjust, stock.Data("sb"))).
		Or(g.Filter(authz.StockAdjustRequest, stock.Data("sb")))
}

// ------------------------------------------------------------------ JSON

type stockUoMJSON struct {
	ID        uuid.UUID `json:"id"`
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	IsActive  bool      `json:"is_active"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type stockWarehouseJSON struct {
	ID        uuid.UUID `json:"id"`
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	SiteID    uuid.UUID `json:"site_id"`
	SiteCode  string    `json:"site_code"`
	SiteName  string    `json:"site_name"`
	CompanyID uuid.UUID `json:"company_id"`
}

type stockItemSummaryJSON struct {
	TotalItems     int `json:"total_items"`
	ActiveItems    int `json:"active_items"`
	LowStockItems  int `json:"low_stock_items"`
	WarehouseCount int `json:"warehouse_count"`
}

type stockItemJSON struct {
	ID              uuid.UUID `json:"id"`
	SKU             string    `json:"sku"`
	Name            string    `json:"name"`
	BaseUoMID       uuid.UUID `json:"base_uom_id"`
	BaseUoMCode     string    `json:"base_uom_code"`
	BaseUoMName     string    `json:"base_uom_name"`
	Category        string    `json:"category"`
	MinStock        string    `json:"min_stock"`
	DefaultUnitCost *string   `json:"default_unit_cost"`
	Notes           string    `json:"notes"`
	IsActive        bool      `json:"is_active"`
	TotalQty        string    `json:"total_qty"`
	WarehouseCount  int       `json:"warehouse_count"`
	IsLowStock      bool      `json:"is_low_stock"`
	Version         int32     `json:"version"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type stockItemBalanceJSON struct {
	WarehouseLocationID uuid.UUID `json:"warehouse_location_id"`
	WarehouseCode       string    `json:"warehouse_code"`
	WarehouseName       string    `json:"warehouse_name"`
	SiteID              uuid.UUID `json:"site_id"`
	SiteCode            string    `json:"site_code"`
	SiteName            string    `json:"site_name"`
	CompanyID           uuid.UUID `json:"company_id"`
	Qty                 string    `json:"qty"`
	UpdatedAt           time.Time `json:"updated_at"`
}

type stockItemDetailJSON struct {
	stockItemJSON
	Balances []stockItemBalanceJSON `json:"balances"`
}

type stockBalanceRowJSON struct {
	ID                  uuid.UUID `json:"id"`
	StockItemID         uuid.UUID `json:"stock_item_id"`
	SKU                 string    `json:"sku"`
	ItemName            string    `json:"item_name"`
	Category            string    `json:"category"`
	BaseUoMCode         string    `json:"base_uom_code"`
	MinStock            string    `json:"min_stock"`
	WarehouseLocationID uuid.UUID `json:"warehouse_location_id"`
	WarehouseCode       string    `json:"warehouse_code"`
	WarehouseName       string    `json:"warehouse_name"`
	SiteID              uuid.UUID `json:"site_id"`
	SiteCode            string    `json:"site_code"`
	SiteName            string    `json:"site_name"`
	CompanyID           uuid.UUID `json:"company_id"`
	Qty                 string    `json:"qty"`
	IsLowStock          bool      `json:"is_low_stock"`
	UpdatedAt           time.Time `json:"updated_at"`
}

type stockTransactionJSON struct {
	ID                             uuid.UUID    `json:"id"`
	TxNo                           string       `json:"tx_no"`
	TxType                         stock.TxType `json:"tx_type"`
	StockItemID                    uuid.UUID    `json:"stock_item_id"`
	SKU                            string       `json:"sku"`
	ItemName                       string       `json:"item_name"`
	BaseUoMCode                    string       `json:"base_uom_code"`
	WarehouseLocationID            uuid.UUID    `json:"warehouse_location_id"`
	WarehouseCode                  string       `json:"warehouse_code"`
	WarehouseName                  string       `json:"warehouse_name"`
	DestinationWarehouseLocationID *uuid.UUID   `json:"destination_warehouse_location_id"`
	DestinationWarehouseCode       string       `json:"destination_warehouse_code"`
	DestinationWarehouseName       string       `json:"destination_warehouse_name"`
	CompanyID                      uuid.UUID    `json:"company_id"`
	SiteID                         uuid.UUID    `json:"site_id"`
	SiteCode                       string       `json:"site_code"`
	SiteName                       string       `json:"site_name"`
	DestinationSiteID              *uuid.UUID   `json:"destination_site_id"`
	DestinationSiteCode            string       `json:"destination_site_code"`
	DestinationSiteName            string       `json:"destination_site_name"`
	VendorID                       *uuid.UUID   `json:"vendor_id"`
	VendorName                     string       `json:"vendor_name"`
	WorkOrderID                    *uuid.UUID   `json:"work_order_id"`
	WorkOrderNo                    string       `json:"work_order_no"`
	QtyDelta                       string       `json:"qty_delta"`
	BalanceAfter                   string       `json:"balance_after"`
	UnitCost                       *string      `json:"unit_cost"`
	ReferenceNo                    string       `json:"reference_no"`
	Notes                          string       `json:"notes"`
	CreatedBy                      uuid.UUID    `json:"created_by"`
	CreatedByName                  string       `json:"created_by_name"`
	CreatedAt                      time.Time    `json:"created_at"`
}

func toStockUoMJSON(u stock.UoM) stockUoMJSON {
	return stockUoMJSON{
		ID:        u.ID,
		Code:      u.Code,
		Name:      u.Name,
		IsActive:  u.IsActive,
		CreatedAt: u.CreatedAt,
		UpdatedAt: u.UpdatedAt,
	}
}

func toStockWarehouseJSON(w stock.WarehouseOption) stockWarehouseJSON {
	return stockWarehouseJSON{
		ID:        w.ID,
		Code:      w.Code,
		Name:      w.Name,
		SiteID:    w.SiteID,
		SiteCode:  w.SiteCode,
		SiteName:  w.SiteName,
		CompanyID: w.CompanyID,
	}
}

func toStockItemJSON(item stock.Item) stockItemJSON {
	return stockItemJSON{
		ID:              item.ID,
		SKU:             item.SKU,
		Name:            item.Name,
		BaseUoMID:       item.BaseUoMID,
		BaseUoMCode:     item.BaseUoMCode,
		BaseUoMName:     item.BaseUoMName,
		Category:        item.Category,
		MinStock:        item.MinStock,
		DefaultUnitCost: item.DefaultUnitCost,
		Notes:           item.Notes,
		IsActive:        item.IsActive,
		TotalQty:        item.TotalQty,
		WarehouseCount:  item.WarehouseCount,
		IsLowStock:      item.IsLowStock,
		Version:         item.Version,
		CreatedAt:       item.CreatedAt,
		UpdatedAt:       item.UpdatedAt,
	}
}

func toStockItemDetailJSON(d stock.ItemDetail) stockItemDetailJSON {
	balances := make([]stockItemBalanceJSON, 0, len(d.Balances))
	for _, b := range d.Balances {
		balances = append(balances, stockItemBalanceJSON{
			WarehouseLocationID: b.WarehouseLocationID,
			WarehouseCode:       b.WarehouseCode,
			WarehouseName:       b.WarehouseName,
			SiteID:              b.SiteID,
			SiteCode:            b.SiteCode,
			SiteName:            b.SiteName,
			CompanyID:           b.CompanyID,
			Qty:                 b.Qty,
			UpdatedAt:           b.UpdatedAt,
		})
	}
	return stockItemDetailJSON{
		stockItemJSON: toStockItemJSON(d.Item),
		Balances:      balances,
	}
}

func toStockBalanceRowJSON(b stock.BalanceRow) stockBalanceRowJSON {
	return stockBalanceRowJSON{
		ID:                  b.ID,
		StockItemID:         b.StockItemID,
		SKU:                 b.SKU,
		ItemName:            b.ItemName,
		Category:            b.Category,
		BaseUoMCode:         b.BaseUoMCode,
		MinStock:            b.MinStock,
		WarehouseLocationID: b.WarehouseLocationID,
		WarehouseCode:       b.WarehouseCode,
		WarehouseName:       b.WarehouseName,
		SiteID:              b.SiteID,
		SiteCode:            b.SiteCode,
		SiteName:            b.SiteName,
		CompanyID:           b.CompanyID,
		Qty:                 b.Qty,
		IsLowStock:          b.IsLowStock,
		UpdatedAt:           b.UpdatedAt,
	}
}

func toStockTransactionJSON(t stock.Transaction) stockTransactionJSON {
	return stockTransactionJSON{
		ID:                             t.ID,
		TxNo:                           t.TxNo,
		TxType:                         t.TxType,
		StockItemID:                    t.StockItemID,
		SKU:                            t.SKU,
		ItemName:                       t.ItemName,
		BaseUoMCode:                    t.BaseUoMCode,
		WarehouseLocationID:            t.WarehouseLocationID,
		WarehouseCode:                  t.WarehouseCode,
		WarehouseName:                  t.WarehouseName,
		DestinationWarehouseLocationID: t.DestinationWarehouseLocationID,
		DestinationWarehouseCode:       t.DestinationWarehouseCode,
		DestinationWarehouseName:       t.DestinationWarehouseName,
		CompanyID:                      t.CompanyID,
		SiteID:                         t.SiteID,
		SiteCode:                       t.SiteCode,
		SiteName:                       t.SiteName,
		DestinationSiteID:              t.DestinationSiteID,
		DestinationSiteCode:            t.DestinationSiteCode,
		DestinationSiteName:            t.DestinationSiteName,
		VendorID:                       t.VendorID,
		VendorName:                     t.VendorName,
		WorkOrderID:                    t.WorkOrderID,
		WorkOrderNo:                    t.WorkOrderNo,
		QtyDelta:                       t.QtyDelta,
		BalanceAfter:                   t.BalanceAfter,
		UnitCost:                       t.UnitCost,
		ReferenceNo:                    t.ReferenceNo,
		Notes:                          t.Notes,
		CreatedBy:                      t.CreatedBy,
		CreatedByName:                  t.CreatedByName,
		CreatedAt:                      t.CreatedAt,
	}
}

// ------------------------------------------------------------------ bodies

type createStockUoMBody struct {
	Code *string `json:"code"`
	Name *string `json:"name"`
}

type createStockItemBody struct {
	SKU             *string `json:"sku"`
	Name            *string `json:"name"`
	BaseUoMID       *string `json:"base_uom_id"`
	Category        *string `json:"category"`
	MinStock        *string `json:"min_stock"`
	DefaultUnitCost *string `json:"default_unit_cost"`
	Notes           *string `json:"notes"`
}

type updateStockItemBody struct {
	Version         *int32         `json:"version"`
	SKU             *string        `json:"sku"`
	Name            *string        `json:"name"`
	BaseUoMID       *string        `json:"base_uom_id"`
	Category        *string        `json:"category"`
	MinStock        *string        `json:"min_stock"`
	DefaultUnitCost optionalString `json:"default_unit_cost"`
	Notes           *string        `json:"notes"`
	IsActive        *bool          `json:"is_active"`
}

type recordStockTransactionBody struct {
	TxType                         *string `json:"tx_type"`
	StockItemID                    *string `json:"stock_item_id"`
	WarehouseLocationID            *string `json:"warehouse_location_id"`
	DestinationWarehouseLocationID *string `json:"destination_warehouse_location_id"`
	VendorID                       *string `json:"vendor_id"`
	WorkOrderID                    *string `json:"work_order_id"`
	Qty                            *string `json:"qty"`
	UnitCost                       *string `json:"unit_cost"`
	ReferenceNo                    *string `json:"reference_no"`
	Notes                          *string `json:"notes"`
}

// ---------------------------------------------------------------- handlers

func (h stockHandlers) listUoMs(w http.ResponseWriter, r *http.Request) {
	uoms, err := h.store.ListUoMs(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	items := make([]stockUoMJSON, 0, len(uoms))
	for _, u := range uoms {
		items = append(items, toStockUoMJSON(u))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h stockHandlers) createUoM(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	var body createStockUoMBody
	if !decodeBody(w, r, &body) {
		return
	}

	errs := organization.FieldErrors{}
	in := stock.CreateUoMInput{
		Code: deref(body.Code),
		Name: deref(body.Name),
	}
	if err := in.Validate(); err != nil {
		var valErr *stock.ValidationError
		if errors.As(err, &valErr) {
			errs = merge(errs, organization.FieldErrors(valErr.Fields))
		}
	}
	if !validOrReport(w, errs) {
		return
	}

	u, err := h.store.CreateUoM(r.Context(), actor, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toStockUoMJSON(u))
}

func (h stockHandlers) listWarehouses(w http.ResponseWriter, r *http.Request) {
	warehouses, err := h.store.ListWarehouses(r.Context(), stockReadScope(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	items := make([]stockWarehouseJSON, 0, len(warehouses))
	for _, wh := range warehouses {
		items = append(items, toStockWarehouseJSON(wh))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h stockHandlers) listItems(w http.ResponseWriter, r *http.Request) {
	errs := organization.FieldErrors{}
	q := r.URL.Query()
	var filter stock.ItemListFilter

	search := q.Get("q")
	if search == "" {
		search = q.Get("search")
	}
	if search != "" {
		if !utf8.ValidString(search) || strings.ContainsRune(search, 0) || utf8.RuneCountInString(search) > 100 {
			errs["q"] = "invalid"
		} else {
			filter.Query = search
		}
	}
	if cat := q.Get("category"); cat != "" {
		if !utf8.ValidString(cat) || strings.ContainsRune(cat, 0) || utf8.RuneCountInString(cat) > 100 {
			errs["category"] = "invalid"
		} else {
			filter.Category = cat
		}
	}
	if raw := q.Get("only_active"); raw != "" {
		switch raw {
		case "true":
			v := true
			filter.OnlyActive = &v
		case "false":
			v := false
			filter.OnlyActive = &v
		default:
			errs["only_active"] = "invalid"
		}
	}
	if raw := q.Get("low_stock_only"); raw != "" {
		switch raw {
		case "true":
			filter.LowStockOnly = true
		case "false":
			filter.LowStockOnly = false
		default:
			errs["low_stock_only"] = "invalid"
		}
	}
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > stock.MaxListLimit {
			errs["limit"] = "invalid"
		} else {
			filter.Limit = n
		}
	}
	if raw := q.Get("offset"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 || n > stock.MaxOffset {
			errs["offset"] = "invalid"
		} else {
			filter.Offset = n
		}
	}
	if !validOrReport400(w, errs) {
		return
	}

	res, err := h.store.ListItems(r.Context(), stockReadScope(r), filter)
	if err != nil {
		h.fail(w, r, err)
		return
	}

	items := make([]stockItemJSON, 0, len(res.Items))
	for _, item := range res.Items {
		items = append(items, toStockItemJSON(item))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
		"total": res.Total,
		"summary": stockItemSummaryJSON{
			TotalItems:     res.Summary.TotalItems,
			ActiveItems:    res.Summary.ActiveItems,
			LowStockItems:  res.Summary.LowStockItems,
			WarehouseCount: res.Summary.WarehouseCount,
		},
	})
}

func (h stockHandlers) createItem(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	var body createStockItemBody
	if !decodeBody(w, r, &body) {
		return
	}

	errs := organization.FieldErrors{}
	in := stock.CreateItemInput{
		SKU:             deref(body.SKU),
		Name:            deref(body.Name),
		Category:        deref(body.Category),
		MinStock:        deref(body.MinStock),
		DefaultUnitCost: body.DefaultUnitCost,
		Notes:           deref(body.Notes),
	}
	if id := parseOptionalUUIDField(errs, "base_uom_id", body.BaseUoMID); id != nil {
		in.BaseUoMID = *id
	}
	if err := in.Validate(); err != nil {
		var valErr *stock.ValidationError
		if errors.As(err, &valErr) {
			errs = merge(errs, organization.FieldErrors(valErr.Fields))
		}
	}
	if !validOrReport(w, errs) {
		return
	}

	item, err := h.store.CreateItem(r.Context(), actor, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toStockItemJSON(item))
}

func (h stockHandlers) getItem(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	d, err := h.store.GetItem(r.Context(), stockReadScope(r), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toStockItemDetailJSON(d))
}

func (h stockHandlers) updateItem(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body updateStockItemBody
	if !decodeBody(w, r, &body) {
		return
	}

	errs := organization.FieldErrors{}
	requireVersion(errs, body.Version)
	if body.Name == nil || strings.TrimSpace(*body.Name) == "" {
		errs["name"] = "required"
	}
	parsedUoM := parseOptionalUUIDField(errs, "base_uom_id", body.BaseUoMID)
	if !validOrReport(w, errs) {
		return
	}

	in := stock.UpdateItemInput{
		Version: *body.Version,
		Name:    deref(body.Name),
	}

	needExisting := body.SKU == nil || body.BaseUoMID == nil || body.Category == nil ||
		body.MinStock == nil || !body.DefaultUnitCost.Set || body.Notes == nil || body.IsActive == nil
	if needExisting {
		existing, err := h.store.GetItem(r.Context(), stockReadScope(r), id)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		in.SKU = existing.SKU
		in.BaseUoMID = existing.BaseUoMID
		in.Category = existing.Category
		in.MinStock = existing.MinStock
		in.DefaultUnitCost = existing.DefaultUnitCost
		in.Notes = existing.Notes
		in.IsActive = existing.IsActive
	}

	if body.SKU != nil {
		in.SKU = *body.SKU
	}
	if body.BaseUoMID != nil {
		if parsedUoM != nil {
			in.BaseUoMID = *parsedUoM
		} else {
			in.BaseUoMID = uuid.Nil
		}
	}
	if body.Category != nil {
		in.Category = *body.Category
	}
	if body.MinStock != nil {
		in.MinStock = *body.MinStock
	}
	if body.DefaultUnitCost.Set {
		in.DefaultUnitCost = body.DefaultUnitCost.Value
	}
	if body.Notes != nil {
		in.Notes = *body.Notes
	}
	if body.IsActive != nil {
		in.IsActive = *body.IsActive
	}

	if err := in.Validate(); err != nil {
		var valErr *stock.ValidationError
		if errors.As(err, &valErr) {
			errs = merge(errs, organization.FieldErrors(valErr.Fields))
		}
	}
	if !validOrReport(w, errs) {
		return
	}

	item, err := h.store.UpdateItem(r.Context(), actor, id, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toStockItemJSON(item))
}

func (h stockHandlers) listBalances(w http.ResponseWriter, r *http.Request) {
	errs := organization.FieldErrors{}
	q := r.URL.Query()
	var filter stock.BalanceListFilter

	if raw := q.Get("stock_item_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil || id == uuid.Nil {
			errs["stock_item_id"] = "invalid"
		} else {
			filter.StockItemID = id
		}
	}
	if raw := q.Get("warehouse_location_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil || id == uuid.Nil {
			errs["warehouse_location_id"] = "invalid"
		} else {
			filter.WarehouseLocationID = id
		}
	}
	if raw := q.Get("site_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil || id == uuid.Nil {
			errs["site_id"] = "invalid"
		} else {
			filter.SiteID = id
		}
	}
	if raw := q.Get("low_stock_only"); raw != "" {
		switch raw {
		case "true":
			filter.LowStockOnly = true
		case "false":
			filter.LowStockOnly = false
		default:
			errs["low_stock_only"] = "invalid"
		}
	}
	search := q.Get("q")
	if search == "" {
		search = q.Get("search")
	}
	if search != "" {
		if !utf8.ValidString(search) || strings.ContainsRune(search, 0) || utf8.RuneCountInString(search) > 100 {
			errs["q"] = "invalid"
		} else {
			filter.Query = search
		}
	}
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > stock.MaxListLimit {
			errs["limit"] = "invalid"
		} else {
			filter.Limit = n
		}
	}
	if raw := q.Get("offset"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 || n > stock.MaxOffset {
			errs["offset"] = "invalid"
		} else {
			filter.Offset = n
		}
	}
	if !validOrReport400(w, errs) {
		return
	}

	res, err := h.store.ListBalances(r.Context(), stockReadScope(r), filter)
	if err != nil {
		h.fail(w, r, err)
		return
	}

	items := make([]stockBalanceRowJSON, 0, len(res.Items))
	for _, b := range res.Items {
		items = append(items, toStockBalanceRowJSON(b))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
		"total": res.Total,
	})
}

func (h stockHandlers) listTransactions(w http.ResponseWriter, r *http.Request) {
	errs := organization.FieldErrors{}
	q := r.URL.Query()
	var filter stock.TransactionListFilter

	if raw := q.Get("stock_item_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil || id == uuid.Nil {
			errs["stock_item_id"] = "invalid"
		} else {
			filter.StockItemID = id
		}
	}
	if raw := q.Get("warehouse_location_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil || id == uuid.Nil {
			errs["warehouse_location_id"] = "invalid"
		} else {
			filter.WarehouseLocationID = id
		}
	}
	if raw := q.Get("site_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil || id == uuid.Nil {
			errs["site_id"] = "invalid"
		} else {
			filter.SiteID = id
		}
	}
	if raw := q.Get("tx_type"); raw != "" {
		tt := stock.TxType(raw)
		if !tt.Valid() {
			errs["tx_type"] = "invalid"
		} else {
			filter.TxType = tt
		}
	}
	if raw := q.Get("work_order_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil || id == uuid.Nil {
			errs["work_order_id"] = "invalid"
		} else {
			filter.WorkOrderID = id
		}
	}
	search := q.Get("q")
	if search == "" {
		search = q.Get("search")
	}
	if search != "" {
		if !utf8.ValidString(search) || strings.ContainsRune(search, 0) || utf8.RuneCountInString(search) > 100 {
			errs["q"] = "invalid"
		} else {
			filter.Query = search
		}
	}
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > stock.MaxListLimit {
			errs["limit"] = "invalid"
		} else {
			filter.Limit = n
		}
	}
	if raw := q.Get("offset"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 || n > stock.MaxOffset {
			errs["offset"] = "invalid"
		} else {
			filter.Offset = n
		}
	}
	if !validOrReport400(w, errs) {
		return
	}

	res, err := h.store.ListTransactions(r.Context(), stockReadScope(r), filter)
	if err != nil {
		h.fail(w, r, err)
		return
	}

	items := make([]stockTransactionJSON, 0, len(res.Items))
	for _, t := range res.Items {
		items = append(items, toStockTransactionJSON(t))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
		"total": res.Total,
	})
}

func (h stockHandlers) recordTransaction(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	var body recordStockTransactionBody
	if !decodeBody(w, r, &body) {
		return
	}

	txType := stock.TxType(strings.TrimSpace(deref(body.TxType)))
	g := authz.GrantsFrom(r.Context())
	var scope authz.Scoped
	switch txType {
	case stock.TxAdjust:
		if !g.Has(authz.StockAdjust) {
			writeErr(w, http.StatusForbidden, "forbidden")
			return
		}
		scope = g.Filter(authz.StockAdjust, stock.Data("sb"))
	case stock.TxIn, stock.TxOut, stock.TxTransfer:
		if !g.Has(authz.StockMove) {
			writeErr(w, http.StatusForbidden, "forbidden")
			return
		}
		scope = g.Filter(authz.StockMove, stock.Data("sb"))
	}

	errs := organization.FieldErrors{}
	in := stock.RecordTransactionInput{
		TxType:                         txType,
		DestinationWarehouseLocationID: parseOptionalUUIDField(errs, "destination_warehouse_location_id", body.DestinationWarehouseLocationID),
		VendorID:                       parseOptionalUUIDField(errs, "vendor_id", body.VendorID),
		WorkOrderID:                    parseOptionalUUIDField(errs, "work_order_id", body.WorkOrderID),
		Qty:                            deref(body.Qty),
		UnitCost:                       body.UnitCost,
		ReferenceNo:                    deref(body.ReferenceNo),
		Notes:                          deref(body.Notes),
	}
	if id := parseOptionalUUIDField(errs, "stock_item_id", body.StockItemID); id != nil {
		in.StockItemID = *id
	}
	if id := parseOptionalUUIDField(errs, "warehouse_location_id", body.WarehouseLocationID); id != nil {
		in.WarehouseLocationID = *id
	}

	if err := in.Validate(); err != nil {
		var valErr *stock.ValidationError
		if errors.As(err, &valErr) {
			errs = merge(errs, organization.FieldErrors(valErr.Fields))
		}
	}
	if !validOrReport(w, errs) {
		return
	}

	tx, err := h.store.RecordTransaction(r.Context(), scope, actor, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toStockTransactionJSON(tx))
}

func (h stockHandlers) fail(w http.ResponseWriter, r *http.Request, err error) {
	var valErr *stock.ValidationError
	switch {
	case errors.Is(err, stock.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not_found")
	case errors.As(err, &valErr):
		validOrReport(w, organization.FieldErrors(valErr.Fields))
	case errors.Is(err, stock.ErrValidation):
		writeErr(w, http.StatusUnprocessableEntity, "validation_failed")
	case errors.Is(err, stock.ErrDuplicate):
		writeErr(w, http.StatusConflict, "duplicate")
	case errors.Is(err, stock.ErrVersionConflict):
		writeErr(w, http.StatusConflict, "version_conflict")
	case errors.Is(err, stock.ErrInsufficientStock):
		writeErr(w, http.StatusConflict, "insufficient_stock")
	case errors.Is(err, stock.ErrNotWarehouse):
		writeErr(w, http.StatusUnprocessableEntity, "not_warehouse")
	case errors.Is(err, stock.ErrBusy):
		w.Header().Set("Retry-After", "1")
		writeErr(w, http.StatusServiceUnavailable, "busy")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		writeErr(w, http.StatusServiceUnavailable, "unavailable")
	default:
		h.log.ErrorContext(r.Context(), "stock request failed",
			slog.String("method", r.Method), slog.String("path", r.URL.Path), slog.Any("error", err))
		writeErr(w, http.StatusInternalServerError, "internal")
	}
}
