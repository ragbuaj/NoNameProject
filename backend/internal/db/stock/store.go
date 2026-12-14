// Package stock stores spare part UoMs, master items, per-warehouse balances,
// and the immutable stock movement ledger (issue #22, ADR-0010, ADR-0014, ADR-0019).
package stock

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/audit"
)

const lockTimeout = "5s"

var ilikeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// Store manages spare part UoMs, items, warehouse balances, and stock transactions.
// Scoped methods expect authz.Scoped built with Data("sb").
type Store struct {
	db *db.DB
}

// NewStore creates a stock Store.
func NewStore(d *db.DB) *Store {
	return &Store{db: d}
}

func (s *Store) inTx(ctx context.Context, fn func(ctx context.Context, tx db.Tx) error) error {
	return s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('lock_timeout', $1, true)`, lockTimeout); err != nil {
			return err
		}
		return fn(ctx, tx)
	})
}

func generateTxNo(now time.Time) (string, error) {
	var b [3]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return fmt.Sprintf("STK-%s-%06X", now.UTC().Format("2006"), b), nil
}

// ListUoMs returns all units of measure for the current tenant, lazily seeding
// the 8 default UoMs when the tenant has none yet.
func (s *Store) ListUoMs(ctx context.Context) ([]UoM, error) {
	out := []UoM{}
	err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var hasAny bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM public.stock_uoms)`).Scan(&hasAny); err != nil {
			return err
		}
		if !hasAny {
			if _, err := tx.Exec(ctx, `
				INSERT INTO public.stock_uoms (code, name)
				VALUES
					('PCS',   'Pieces'),
					('UNIT',  'Unit'),
					('SET',   'Set'),
					('LITER', 'Liter'),
					('METER', 'Meter'),
					('KG',    'Kilogram'),
					('BOX',   'Box'),
					('ROLL',  'Roll')
				ON CONFLICT (tenant_id, code) DO NOTHING`); err != nil {
				return err
			}
		}

		rows, err := tx.Query(ctx, `
			SELECT id, code, name, is_active, created_at, updated_at
			  FROM public.stock_uoms
			 ORDER BY code ASC`)
		if err != nil {
			return err
		}
		defer rows.Close()

		for rows.Next() {
			var u UoM
			if err := rows.Scan(&u.ID, &u.Code, &u.Name, &u.IsActive, &u.CreatedAt, &u.UpdatedAt); err != nil {
				return err
			}
			out = append(out, u)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, mapPGError(err, "list_uoms")
	}
	return out, nil
}

// CreateUoM adds a new unit of measure to the current tenant.
func (s *Store) CreateUoM(ctx context.Context, actor uuid.UUID, in CreateUoMInput) (UoM, error) {
	if actor == uuid.Nil {
		return UoM{}, fieldErr("actor", "required")
	}
	if err := in.Validate(); err != nil {
		return UoM{}, err
	}

	var out UoM
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.stock_uoms (code, name)
			VALUES ($1, $2)
			RETURNING id, code, name, is_active, created_at, updated_at`,
			in.Code, in.Name,
		).Scan(&out.ID, &out.Code, &out.Name, &out.IsActive, &out.CreatedAt, &out.UpdatedAt); err != nil {
			return err
		}

		return audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "stock_uom.created",
			EntityType: "stock_uom",
			EntityID:   out.ID,
			Data: map[string]any{
				"code": out.Code,
				"name": out.Name,
			},
		})
	})
	if err != nil {
		return UoM{}, mapPGError(err, "create_uom")
	}
	return out, nil
}

// ListWarehouses returns active GUDANG locations visible within scope.
func (s *Store) ListWarehouses(ctx context.Context, scope authz.Scoped) ([]WarehouseOption, error) {
	out := []WarehouseOption{}
	err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var args []any
		cond := scope.SQL(func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args))
		})

		rows, err := tx.Query(ctx, `
			SELECT sb.id, sb.code, sb.name, sb.site_id, s.code, s.name, sb.company_id
			  FROM public.locations sb
			  JOIN public.sites s ON s.id = sb.site_id
			 WHERE sb.type = 'GUDANG'
			   AND sb.is_active = true
			   AND (`+cond+`)
			 ORDER BY s.code ASC, sb.code ASC`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()

		for rows.Next() {
			var w WarehouseOption
			if err := rows.Scan(&w.ID, &w.Code, &w.Name, &w.SiteID, &w.SiteCode, &w.SiteName, &w.CompanyID); err != nil {
				return err
			}
			out = append(out, w)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, mapPGError(err, "list_warehouses")
	}
	return out, nil
}

func scanItem(row interface{ Scan(...any) error }) (Item, error) {
	var item Item
	err := row.Scan(
		&item.ID, &item.SKU, &item.Name,
		&item.BaseUoMID, &item.BaseUoMCode, &item.BaseUoMName,
		&item.Category, &item.MinStock, &item.DefaultUnitCost,
		&item.Notes, &item.IsActive,
		&item.TotalQty, &item.WarehouseCount, &item.IsLowStock,
		&item.Version, &item.CreatedAt, &item.UpdatedAt,
	)
	if err != nil {
		return Item{}, err
	}
	return item, nil
}

// ListItems returns paginated spare part master items with balances aggregated across visible warehouses.
func (s *Store) ListItems(ctx context.Context, scope authz.Scoped, filter ItemListFilter) (ItemListResult, error) {
	if filter.Offset < 0 || filter.Offset > MaxOffset {
		return ItemListResult{}, fieldErr("offset", "invalid")
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = DefaultListLimit
	}
	if limit > MaxListLimit {
		limit = MaxListLimit
	}

	res := ItemListResult{Items: []Item{}}
	err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var baseArgs []any
		baseArg := func(v any) string {
			baseArgs = append(baseArgs, v)
			return fmt.Sprintf("$%d", len(baseArgs))
		}
		scopeCond := scope.SQL(baseArg)

		cte := `
			WITH visible_balances AS (
				SELECT sb.stock_item_id,
				       COALESCE(SUM(sb.qty), 0)::numeric(14,3) AS total_qty,
				       COUNT(*) FILTER (WHERE sb.qty > 0)::integer AS warehouse_count
				  FROM public.stock_balances sb
				 WHERE (` + scopeCond + `)
				 GROUP BY sb.stock_item_id
			)`

		baseWhere := []string{"1=1"}
		if cat := strings.TrimSpace(filter.Category); cat != "" {
			baseWhere = append(baseWhere, "si.category = "+baseArg(cat))
		}
		if q := strings.TrimSpace(filter.Query); q != "" {
			pattern := "%" + ilikeEscaper.Replace(q) + "%"
			p := baseArg(pattern)
			baseWhere = append(baseWhere, fmt.Sprintf(
				`(si.sku ILIKE %s ESCAPE '\' OR si.name ILIKE %s ESCAPE '\' OR si.category ILIKE %s ESCAPE '\' OR si.notes ILIKE %s ESCAPE '\')`,
				p, p, p, p,
			))
		}
		baseWhereSQL := " WHERE " + strings.Join(baseWhere, " AND ")

		if err := tx.QueryRow(ctx, cte+`
			SELECT COUNT(*),
			       COUNT(*) FILTER (WHERE si.is_active),
			       COUNT(*) FILTER (WHERE si.is_active AND si.min_stock > 0 AND COALESCE(vb.total_qty, 0) <= si.min_stock)
			  FROM public.stock_items si
			  LEFT JOIN visible_balances vb ON vb.stock_item_id = si.id`+baseWhereSQL, baseArgs...).Scan(
			&res.Summary.TotalItems,
			&res.Summary.ActiveItems,
			&res.Summary.LowStockItems,
		); err != nil {
			return err
		}

		var whArgs []any
		whCond := scope.SQL(func(v any) string {
			whArgs = append(whArgs, v)
			return fmt.Sprintf("$%d", len(whArgs))
		})
		if err := tx.QueryRow(ctx, `
			SELECT COUNT(*)
			  FROM public.locations sb
			 WHERE sb.type = 'GUDANG'
			   AND sb.is_active = true
			   AND (`+whCond+`)`, whArgs...).Scan(&res.Summary.WarehouseCount); err != nil {
			return err
		}

		args := make([]any, len(baseArgs))
		copy(args, baseArgs)
		arg := func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args))
		}
		where := slices.Clone(baseWhere)
		if filter.OnlyActive != nil {
			where = append(where, "si.is_active = "+arg(*filter.OnlyActive))
		}
		if filter.LowStockOnly {
			where = append(where, "si.is_active AND si.min_stock > 0 AND COALESCE(vb.total_qty, 0) <= si.min_stock")
		}
		whereSQL := " WHERE " + strings.Join(where, " AND ")

		if err := tx.QueryRow(ctx, cte+`
			SELECT COUNT(*)
			  FROM public.stock_items si
			  LEFT JOIN visible_balances vb ON vb.stock_item_id = si.id`+whereSQL, args...).Scan(&res.Total); err != nil {
			return err
		}
		if res.Total == 0 {
			return nil
		}

		rows, err := tx.Query(ctx, cte+`
			SELECT si.id, si.sku, si.name,
			       si.base_uom_id, u.code, u.name,
			       si.category, si.min_stock::text, si.default_unit_cost::text,
			       si.notes, si.is_active,
			       COALESCE(vb.total_qty, 0)::numeric(14,3)::text,
			       COALESCE(vb.warehouse_count, 0),
			       (si.is_active AND si.min_stock > 0 AND COALESCE(vb.total_qty, 0) <= si.min_stock),
			       si.version, si.created_at, si.updated_at
			  FROM public.stock_items si
			  JOIN public.stock_uoms u ON u.id = si.base_uom_id
			  LEFT JOIN visible_balances vb ON vb.stock_item_id = si.id`+whereSQL+`
			 ORDER BY si.sku ASC, si.id ASC
			 LIMIT `+arg(limit)+` OFFSET `+arg(filter.Offset), args...)
		if err != nil {
			return err
		}
		defer rows.Close()

		for rows.Next() {
			item, err := scanItem(rows)
			if err != nil {
				return err
			}
			res.Items = append(res.Items, item)
		}
		return rows.Err()
	})
	if err != nil {
		return ItemListResult{}, mapPGError(err, "list_items")
	}
	return res, nil
}

// GetItem returns one stock item along with its per-warehouse balances visible within scope.
func (s *Store) GetItem(ctx context.Context, scope authz.Scoped, id uuid.UUID) (ItemDetail, error) {
	var out ItemDetail
	err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		args := []any{id}
		scopeCond := scope.SQL(func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args))
		})

		item, err := scanItem(tx.QueryRow(ctx, `
			WITH visible_balances AS (
				SELECT sb.stock_item_id,
				       COALESCE(SUM(sb.qty), 0)::numeric(14,3) AS total_qty,
				       COUNT(*) FILTER (WHERE sb.qty > 0)::integer AS warehouse_count
				  FROM public.stock_balances sb
				 WHERE sb.stock_item_id = $1 AND (`+scopeCond+`)
				 GROUP BY sb.stock_item_id
			)
			SELECT si.id, si.sku, si.name,
			       si.base_uom_id, u.code, u.name,
			       si.category, si.min_stock::text, si.default_unit_cost::text,
			       si.notes, si.is_active,
			       COALESCE(vb.total_qty, 0)::numeric(14,3)::text,
			       COALESCE(vb.warehouse_count, 0),
			       (si.is_active AND si.min_stock > 0 AND COALESCE(vb.total_qty, 0) <= si.min_stock),
			       si.version, si.created_at, si.updated_at
			  FROM public.stock_items si
			  JOIN public.stock_uoms u ON u.id = si.base_uom_id
			  LEFT JOIN visible_balances vb ON vb.stock_item_id = si.id
			 WHERE si.id = $1`, args...))
		if err != nil {
			return err
		}

		balArgs := []any{id}
		balCond := scope.SQL(func(v any) string {
			balArgs = append(balArgs, v)
			return fmt.Sprintf("$%d", len(balArgs))
		})
		rows, err := tx.Query(ctx, `
			SELECT sb.warehouse_location_id, l.code, l.name,
			       sb.site_id, s.code, s.name,
			       sb.company_id, sb.qty::text, sb.updated_at
			  FROM public.stock_balances sb
			  JOIN public.locations l ON l.id = sb.warehouse_location_id
			  JOIN public.sites s ON s.id = sb.site_id
			 WHERE sb.stock_item_id = $1 AND (`+balCond+`)
			 ORDER BY s.code ASC, l.code ASC`, balArgs...)
		if err != nil {
			return err
		}
		defer rows.Close()

		balances := []ItemBalance{}
		for rows.Next() {
			var b ItemBalance
			if err := rows.Scan(
				&b.WarehouseLocationID, &b.WarehouseCode, &b.WarehouseName,
				&b.SiteID, &b.SiteCode, &b.SiteName,
				&b.CompanyID, &b.Qty, &b.UpdatedAt,
			); err != nil {
				return err
			}
			balances = append(balances, b)
		}
		if err := rows.Err(); err != nil {
			return err
		}

		out = ItemDetail{Item: item, Balances: balances}
		return nil
	})
	if err != nil {
		return ItemDetail{}, mapPGError(err, "get_item")
	}
	return out, nil
}

func loadItemUnscopedTx(ctx context.Context, tx db.Tx, id uuid.UUID) (Item, error) {
	return scanItem(tx.QueryRow(ctx, `
		SELECT si.id, si.sku, si.name,
		       si.base_uom_id, u.code, u.name,
		       si.category, si.min_stock::text, si.default_unit_cost::text,
		       si.notes, si.is_active,
		       COALESCE((SELECT SUM(sb.qty) FROM public.stock_balances sb WHERE sb.stock_item_id = si.id), 0)::numeric(14,3)::text,
		       COALESCE((SELECT COUNT(*) FROM public.stock_balances sb WHERE sb.stock_item_id = si.id AND sb.qty > 0), 0)::integer,
		       (si.is_active AND si.min_stock > 0 AND COALESCE((SELECT SUM(sb.qty) FROM public.stock_balances sb WHERE sb.stock_item_id = si.id), 0) <= si.min_stock),
		       si.version, si.created_at, si.updated_at
		  FROM public.stock_items si
		  JOIN public.stock_uoms u ON u.id = si.base_uom_id
		 WHERE si.id = $1`, id))
}

// CreateItem creates a new spare part master item.
func (s *Store) CreateItem(ctx context.Context, actor uuid.UUID, in CreateItemInput) (Item, error) {
	if actor == uuid.Nil {
		return Item{}, fieldErr("actor", "required")
	}
	if err := in.Validate(); err != nil {
		return Item{}, err
	}

	var out Item
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var uomExists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM public.stock_uoms WHERE id = $1)`, in.BaseUoMID).Scan(&uomExists); err != nil {
			return err
		}
		if !uomExists {
			return fieldErr("base_uom_id", "not_found")
		}

		var itemID uuid.UUID
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.stock_items (
				sku, name, base_uom_id, category, min_stock, default_unit_cost, notes
			) VALUES (
				$1, $2, $3, $4, $5::numeric(14,3), $6::numeric(18,2), $7
			)
			RETURNING id`,
			in.SKU, in.Name, in.BaseUoMID, in.Category, in.MinStock, in.DefaultUnitCost, in.Notes,
		).Scan(&itemID); err != nil {
			return err
		}

		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "stock_item.created",
			EntityType: "stock_item",
			EntityID:   itemID,
			Data: map[string]any{
				"sku":         in.SKU,
				"name":        in.Name,
				"base_uom_id": in.BaseUoMID.String(),
				"category":    in.Category,
				"min_stock":   in.MinStock,
			},
		}); err != nil {
			return err
		}

		var err error
		out, err = loadItemUnscopedTx(ctx, tx, itemID)
		return err
	})
	if err != nil {
		return Item{}, mapPGError(err, "create_item")
	}
	return out, nil
}

// UpdateItem updates a spare part master item using optimistic concurrency control.
func (s *Store) UpdateItem(ctx context.Context, actor, id uuid.UUID, in UpdateItemInput) (Item, error) {
	if actor == uuid.Nil {
		return Item{}, fieldErr("actor", "required")
	}
	if err := in.Validate(); err != nil {
		return Item{}, err
	}

	var out Item
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var currentVersion int32
		if err := tx.QueryRow(ctx, `
			SELECT version
			  FROM public.stock_items
			 WHERE id = $1
			   FOR NO KEY UPDATE`, id).Scan(&currentVersion); err != nil {
			return err
		}
		if currentVersion != in.Version {
			return ErrVersionConflict
		}

		var uomExists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM public.stock_uoms WHERE id = $1)`, in.BaseUoMID).Scan(&uomExists); err != nil {
			return err
		}
		if !uomExists {
			return fieldErr("base_uom_id", "not_found")
		}

		if _, err := tx.Exec(ctx, `
			UPDATE public.stock_items
			   SET sku = $2,
			       name = $3,
			       base_uom_id = $4,
			       category = $5,
			       min_stock = $6::numeric(14,3),
			       default_unit_cost = $7::numeric(18,2),
			       notes = $8,
			       is_active = $9,
			       version = version + 1,
			       updated_at = now()
			 WHERE id = $1`,
			id, in.SKU, in.Name, in.BaseUoMID, in.Category,
			in.MinStock, in.DefaultUnitCost, in.Notes, in.IsActive,
		); err != nil {
			return err
		}

		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "stock_item.updated",
			EntityType: "stock_item",
			EntityID:   id,
			Data: map[string]any{
				"sku":       in.SKU,
				"name":      in.Name,
				"category":  in.Category,
				"min_stock": in.MinStock,
				"is_active": in.IsActive,
			},
		}); err != nil {
			return err
		}

		var err error
		out, err = loadItemUnscopedTx(ctx, tx, id)
		return err
	})
	if err != nil {
		return Item{}, mapPGError(err, "update_item")
	}
	return out, nil
}

// ListBalances returns paginated per-warehouse stock balances visible within scope.
func (s *Store) ListBalances(ctx context.Context, scope authz.Scoped, filter BalanceListFilter) (BalanceListResult, error) {
	if filter.Offset < 0 || filter.Offset > MaxOffset {
		return BalanceListResult{}, fieldErr("offset", "invalid")
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = DefaultListLimit
	}
	if limit > MaxListLimit {
		limit = MaxListLimit
	}

	res := BalanceListResult{Items: []BalanceRow{}}
	err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var args []any
		arg := func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args))
		}

		where := []string{"(" + scope.SQL(arg) + ")"}
		if filter.StockItemID != uuid.Nil {
			where = append(where, "sb.stock_item_id = "+arg(filter.StockItemID))
		}
		if filter.WarehouseLocationID != uuid.Nil {
			where = append(where, "sb.warehouse_location_id = "+arg(filter.WarehouseLocationID))
		}
		if filter.SiteID != uuid.Nil {
			where = append(where, "sb.site_id = "+arg(filter.SiteID))
		}
		if filter.LowStockOnly {
			where = append(where, "si.is_active AND si.min_stock > 0 AND sb.qty <= si.min_stock")
		}
		if q := strings.TrimSpace(filter.Query); q != "" {
			pattern := "%" + ilikeEscaper.Replace(q) + "%"
			p := arg(pattern)
			where = append(where, fmt.Sprintf(
				`(si.sku ILIKE %s ESCAPE '\' OR si.name ILIKE %s ESCAPE '\' OR l.code ILIKE %s ESCAPE '\' OR l.name ILIKE %s ESCAPE '\' OR s.code ILIKE %s ESCAPE '\' OR s.name ILIKE %s ESCAPE '\')`,
				p, p, p, p, p, p,
			))
		}
		whereSQL := " WHERE " + strings.Join(where, " AND ")

		const fromJoin = `
			  FROM public.stock_balances sb
			  JOIN public.stock_items si ON si.id = sb.stock_item_id
			  JOIN public.stock_uoms u ON u.id = si.base_uom_id
			  JOIN public.locations l ON l.id = sb.warehouse_location_id
			  JOIN public.sites s ON s.id = sb.site_id`

		if err := tx.QueryRow(ctx, `SELECT COUNT(*)`+fromJoin+whereSQL, args...).Scan(&res.Total); err != nil {
			return err
		}
		if res.Total == 0 {
			return nil
		}

		rows, err := tx.Query(ctx, `
			SELECT sb.id, sb.stock_item_id, si.sku, si.name, si.category, u.code, si.min_stock::text,
			       sb.warehouse_location_id, l.code, l.name,
			       sb.site_id, s.code, s.name, sb.company_id,
			       sb.qty::text,
			       (si.is_active AND si.min_stock > 0 AND sb.qty <= si.min_stock),
			       sb.updated_at`+fromJoin+whereSQL+`
			 ORDER BY s.code ASC, l.code ASC, si.sku ASC
			 LIMIT `+arg(limit)+` OFFSET `+arg(filter.Offset), args...)
		if err != nil {
			return err
		}
		defer rows.Close()

		for rows.Next() {
			var r BalanceRow
			if err := rows.Scan(
				&r.ID, &r.StockItemID, &r.SKU, &r.ItemName, &r.Category, &r.BaseUoMCode, &r.MinStock,
				&r.WarehouseLocationID, &r.WarehouseCode, &r.WarehouseName,
				&r.SiteID, &r.SiteCode, &r.SiteName, &r.CompanyID,
				&r.Qty, &r.IsLowStock, &r.UpdatedAt,
			); err != nil {
				return err
			}
			res.Items = append(res.Items, r)
		}
		return rows.Err()
	})
	if err != nil {
		return BalanceListResult{}, mapPGError(err, "list_balances")
	}
	return res, nil
}

const selectTransaction = `
SELECT sb.id, sb.tx_no, sb.tx_type,
       sb.stock_item_id, si.sku, si.name, u.code,
       sb.warehouse_location_id, wl.code, wl.name,
       sb.destination_warehouse_location_id, COALESCE(dwl.code, ''), COALESCE(dwl.name, ''),
       sb.company_id,
       sb.site_id, s.code, s.name,
       sb.destination_site_id, COALESCE(ds.code, ''), COALESCE(ds.name, ''),
       sb.vendor_id, COALESCE(v.name, ''),
       sb.work_order_id, COALESCE(wo.wo_no, ''),
       sb.qty_delta::text, sb.balance_after::text, sb.unit_cost::text,
       sb.reference_no, sb.notes,
       sb.created_by, COALESCE(cu.display_name, ''),
       sb.created_at
  FROM public.stock_transactions sb
  JOIN public.stock_items si ON si.id = sb.stock_item_id
  JOIN public.stock_uoms u ON u.id = si.base_uom_id
  JOIN public.locations wl ON wl.id = sb.warehouse_location_id
  JOIN public.sites s ON s.id = sb.site_id
  LEFT JOIN public.locations dwl ON dwl.id = sb.destination_warehouse_location_id
  LEFT JOIN public.sites ds ON ds.id = sb.destination_site_id
  LEFT JOIN public.vendors v ON v.id = sb.vendor_id
  LEFT JOIN public.work_orders wo ON wo.id = sb.work_order_id
  JOIN public.users cu ON cu.id = sb.created_by`

func scanTransaction(row interface{ Scan(...any) error }) (Transaction, error) {
	var (
		t      Transaction
		txType string
	)
	err := row.Scan(
		&t.ID, &t.TxNo, &txType,
		&t.StockItemID, &t.SKU, &t.ItemName, &t.BaseUoMCode,
		&t.WarehouseLocationID, &t.WarehouseCode, &t.WarehouseName,
		&t.DestinationWarehouseLocationID, &t.DestinationWarehouseCode, &t.DestinationWarehouseName,
		&t.CompanyID,
		&t.SiteID, &t.SiteCode, &t.SiteName,
		&t.DestinationSiteID, &t.DestinationSiteCode, &t.DestinationSiteName,
		&t.VendorID, &t.VendorName,
		&t.WorkOrderID, &t.WorkOrderNo,
		&t.QtyDelta, &t.BalanceAfter, &t.UnitCost,
		&t.ReferenceNo, &t.Notes,
		&t.CreatedBy, &t.CreatedByName,
		&t.CreatedAt,
	)
	if err != nil {
		return Transaction{}, err
	}
	t.TxType = TxType(txType)
	return t, nil
}

// ListTransactions returns paginated stock movement ledger entries visible within scope, newest first.
func (s *Store) ListTransactions(ctx context.Context, scope authz.Scoped, filter TransactionListFilter) (TransactionListResult, error) {
	if filter.TxType != "" && !filter.TxType.Valid() {
		return TransactionListResult{}, fieldErr("tx_type", "invalid")
	}
	if filter.Offset < 0 || filter.Offset > MaxOffset {
		return TransactionListResult{}, fieldErr("offset", "invalid")
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = DefaultListLimit
	}
	if limit > MaxListLimit {
		limit = MaxListLimit
	}

	res := TransactionListResult{Items: []Transaction{}}
	err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var args []any
		arg := func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args))
		}

		where := []string{"(" + scope.SQL(arg) + ")"}
		if filter.StockItemID != uuid.Nil {
			where = append(where, "sb.stock_item_id = "+arg(filter.StockItemID))
		}
		if filter.WarehouseLocationID != uuid.Nil {
			where = append(where, "sb.warehouse_location_id = "+arg(filter.WarehouseLocationID))
		}
		if filter.SiteID != uuid.Nil {
			where = append(where, "sb.site_id = "+arg(filter.SiteID))
		}
		if filter.TxType != "" {
			where = append(where, "sb.tx_type = "+arg(string(filter.TxType)))
		}
		if filter.WorkOrderID != uuid.Nil {
			where = append(where, "sb.work_order_id = "+arg(filter.WorkOrderID))
		}
		if q := strings.TrimSpace(filter.Query); q != "" {
			pattern := "%" + ilikeEscaper.Replace(q) + "%"
			p := arg(pattern)
			where = append(where, fmt.Sprintf(
				`(sb.tx_no ILIKE %s ESCAPE '\' OR si.sku ILIKE %s ESCAPE '\' OR si.name ILIKE %s ESCAPE '\' OR sb.reference_no ILIKE %s ESCAPE '\' OR sb.notes ILIKE %s ESCAPE '\')`,
				p, p, p, p, p,
			))
		}
		whereSQL := " WHERE " + strings.Join(where, " AND ")

		if err := tx.QueryRow(ctx, `
			SELECT COUNT(*)
			  FROM public.stock_transactions sb
			  JOIN public.stock_items si ON si.id = sb.stock_item_id`+whereSQL, args...).Scan(&res.Total); err != nil {
			return err
		}
		if res.Total == 0 {
			return nil
		}

		rows, err := tx.Query(ctx, selectTransaction+whereSQL+`
			 ORDER BY sb.created_at DESC, sb.id DESC
			 LIMIT `+arg(limit)+` OFFSET `+arg(filter.Offset), args...)
		if err != nil {
			return err
		}
		defer rows.Close()

		for rows.Next() {
			t, err := scanTransaction(rows)
			if err != nil {
				return err
			}
			res.Items = append(res.Items, t)
		}
		return rows.Err()
	})
	if err != nil {
		return TransactionListResult{}, mapPGError(err, "list_transactions")
	}
	return res, nil
}

type warehouseTarget struct {
	warehouseID uuid.UUID
	companyID   uuid.UUID
	siteID      uuid.UUID
}

// RecordTransaction atomically validates, locks balances in deterministic order,
// updates per-warehouse quantities, appends an immutable stock_transactions row,
// and writes an audit entry.
func (s *Store) RecordTransaction(ctx context.Context, scope authz.Scoped, actor uuid.UUID, in RecordTransactionInput) (Transaction, error) {
	if actor == uuid.Nil {
		return Transaction{}, fieldErr("actor", "required")
	}
	if err := in.Validate(); err != nil {
		return Transaction{}, err
	}

	txNo, err := generateTxNo(time.Now())
	if err != nil {
		return Transaction{}, fmt.Errorf("stock: generate tx_no: %w", err)
	}

	var out Transaction
	err = s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var (
			itemSKU    string
			itemActive bool
		)
		if err := tx.QueryRow(ctx, `
			SELECT sku, is_active
			  FROM public.stock_items
			 WHERE id = $1`, in.StockItemID).Scan(&itemSKU, &itemActive); err != nil {
			if errors.Is(err, db.ErrNoRows) {
				return fieldErr("stock_item_id", "not_found")
			}
			return err
		}
		if !itemActive {
			return fieldErr("stock_item_id", "inactive")
		}

		// Verify source warehouse exists in scope, is active, and has type = 'GUDANG'.
		srcArgs := []any{in.WarehouseLocationID}
		srcCond := scope.SQL(func(v any) string {
			srcArgs = append(srcArgs, v)
			return fmt.Sprintf("$%d", len(srcArgs))
		})
		var (
			srcType   string
			srcActive bool
			srcTarget = warehouseTarget{warehouseID: in.WarehouseLocationID}
		)
		if err := tx.QueryRow(ctx, `
			SELECT sb.type, sb.is_active, sb.company_id, sb.site_id
			  FROM public.locations sb
			 WHERE sb.id = $1 AND (`+srcCond+`)`, srcArgs...).Scan(
			&srcType, &srcActive, &srcTarget.companyID, &srcTarget.siteID,
		); err != nil {
			return err
		}
		if srcType != "GUDANG" {
			return ErrNotWarehouse
		}
		if !srcActive {
			return fieldErr("warehouse_location_id", "inactive")
		}

		targets := []warehouseTarget{srcTarget}
		var destTarget *warehouseTarget

		if in.TxType == TxTransfer {
			var (
				destType   string
				destActive bool
				dt         = warehouseTarget{warehouseID: *in.DestinationWarehouseLocationID}
			)
			if err := tx.QueryRow(ctx, `
				SELECT l.type, l.is_active, l.company_id, l.site_id
				  FROM public.locations l
				 WHERE l.id = $1`, dt.warehouseID).Scan(
				&destType, &destActive, &dt.companyID, &dt.siteID,
			); err != nil {
				if errors.Is(err, db.ErrNoRows) {
					return fieldErr("destination_warehouse_location_id", "not_found")
				}
				return err
			}
			if destType != "GUDANG" {
				return ErrNotWarehouse
			}
			if !destActive {
				return fieldErr("destination_warehouse_location_id", "inactive")
			}
			destTarget = &dt
			targets = append(targets, dt)
			// Lock balance rows in deterministic warehouse_location_id order to prevent deadlocks.
			slices.SortFunc(targets, func(a, b warehouseTarget) int {
				return strings.Compare(a.warehouseID.String(), b.warehouseID.String())
			})
		}

		for _, target := range targets {
			if _, err := tx.Exec(ctx, `
				INSERT INTO public.stock_balances (
					stock_item_id, warehouse_location_id, company_id, site_id, qty
				) VALUES ($1, $2, $3, $4, 0)
				ON CONFLICT (tenant_id, stock_item_id, warehouse_location_id) DO NOTHING`,
				in.StockItemID, target.warehouseID, target.companyID, target.siteID,
			); err != nil {
				return err
			}
			var lockedQty string
			if err := tx.QueryRow(ctx, `
				SELECT qty::text
				  FROM public.stock_balances
				 WHERE stock_item_id = $1 AND warehouse_location_id = $2
				   FOR UPDATE`,
				in.StockItemID, target.warehouseID,
			).Scan(&lockedQty); err != nil {
				return err
			}
		}

		sourceDelta := in.Qty
		switch in.TxType {
		case TxOut, TxTransfer:
			sourceDelta = "-" + in.Qty
		}

		var wouldBeNegative bool
		if err := tx.QueryRow(ctx, `
			SELECT (qty + $3::numeric(14,3)) < 0
			  FROM public.stock_balances
			 WHERE stock_item_id = $1 AND warehouse_location_id = $2`,
			in.StockItemID, srcTarget.warehouseID, sourceDelta,
		).Scan(&wouldBeNegative); err != nil {
			return err
		}
		if wouldBeNegative {
			return ErrInsufficientStock
		}

		var balanceAfter string
		if err := tx.QueryRow(ctx, `
			UPDATE public.stock_balances
			   SET qty = qty + $3::numeric(14,3),
			       updated_at = now()
			 WHERE stock_item_id = $1 AND warehouse_location_id = $2
			RETURNING qty::text`,
			in.StockItemID, srcTarget.warehouseID, sourceDelta,
		).Scan(&balanceAfter); err != nil {
			return err
		}

		var destSiteID *uuid.UUID
		if destTarget != nil {
			if _, err := tx.Exec(ctx, `
				UPDATE public.stock_balances
				   SET qty = qty + $3::numeric(14,3),
				       updated_at = now()
				 WHERE stock_item_id = $1 AND warehouse_location_id = $2`,
				in.StockItemID, destTarget.warehouseID, in.Qty,
			); err != nil {
				return err
			}
			destSiteID = &destTarget.siteID
		}

		var txID uuid.UUID
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.stock_transactions (
				tx_no, tx_type, stock_item_id, warehouse_location_id,
				destination_warehouse_location_id, company_id, site_id, destination_site_id,
				vendor_id, work_order_id, qty_delta, balance_after, unit_cost,
				reference_no, notes, created_by
			) VALUES (
				$1, $2, $3, $4,
				$5, $6, $7, $8,
				$9, $10, $11::numeric(14,3), $12::numeric(14,3), $13::numeric(18,2),
				$14, $15, $16
			)
			RETURNING id`,
			txNo, string(in.TxType), in.StockItemID, srcTarget.warehouseID,
			in.DestinationWarehouseLocationID, srcTarget.companyID, srcTarget.siteID, destSiteID,
			in.VendorID, in.WorkOrderID, sourceDelta, balanceAfter, in.UnitCost,
			in.ReferenceNo, in.Notes, actor,
		).Scan(&txID); err != nil {
			return err
		}

		auditData := map[string]any{
			"tx_no":                 txNo,
			"tx_type":               string(in.TxType),
			"stock_item_id":         in.StockItemID.String(),
			"sku":                   itemSKU,
			"warehouse_location_id": srcTarget.warehouseID.String(),
			"qty_delta":             sourceDelta,
			"balance_after":         balanceAfter,
		}
		if destTarget != nil {
			auditData["destination_warehouse_location_id"] = destTarget.warehouseID.String()
		}
		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "stock.transaction_recorded",
			EntityType: "stock_transaction",
			EntityID:   txID,
			Data:       auditData,
		}); err != nil {
			return err
		}

		var err error
		out, err = scanTransaction(tx.QueryRow(ctx, selectTransaction+` WHERE sb.id = $1`, txID))
		return err
	})
	if err != nil {
		return Transaction{}, mapPGError(err, "record_transaction")
	}
	return out, nil
}
