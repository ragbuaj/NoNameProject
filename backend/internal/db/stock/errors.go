package stock

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ragbuaj/NoNameProject/backend/internal/db"
)

var (
	// ErrNotFound: no such stock item, UoM, warehouse, or transaction in this tenant, or outside scope.
	ErrNotFound = errors.New("stock: not found")
	// ErrDuplicate: unique constraint violated (e.g. UoM code or item SKU).
	ErrDuplicate = errors.New("stock: duplicate")
	// ErrValidation: request payload failed domain validation.
	ErrValidation = errors.New("stock: validation failed")
	// ErrVersionConflict: stock item changed since it was read.
	ErrVersionConflict = errors.New("stock: version conflict")
	// ErrInsufficientStock: requested withdrawal or negative adjustment exceeds available balance.
	ErrInsufficientStock = errors.New("stock: insufficient stock")
	// ErrNotWarehouse: target location exists but is not of type GUDANG.
	ErrNotWarehouse = errors.New("stock: location is not a warehouse (GUDANG)")
	// ErrBusy: lock timeout or deadlock; caller may retry.
	ErrBusy = errors.New("stock: busy, try again")
)

// ValidationError carries field-level validation codes and wraps ErrValidation.
type ValidationError struct {
	Fields map[string]string
}

func (e *ValidationError) Error() string {
	parts := make([]string, 0, len(e.Fields))
	for field, code := range e.Fields {
		parts = append(parts, field+"="+code)
	}
	slices.Sort(parts)
	return "stock: validation failed: " + strings.Join(parts, ", ")
}

func (e *ValidationError) Unwrap() error { return ErrValidation }

func fieldErr(field, code string) error {
	return &ValidationError{Fields: map[string]string{field: code}}
}

var fkConstraintFields = map[string]string{
	"stock_items_base_uom_fk":              "base_uom_id",
	"stock_balances_item_fk":               "stock_item_id",
	"stock_balances_warehouse_fk":          "warehouse_location_id",
	"stock_balances_company_fk":            "company_id",
	"stock_balances_site_fk":               "site_id",
	"stock_transactions_item_fk":           "stock_item_id",
	"stock_transactions_warehouse_fk":      "warehouse_location_id",
	"stock_transactions_dest_warehouse_fk": "destination_warehouse_location_id",
	"stock_transactions_company_fk":        "company_id",
	"stock_transactions_site_fk":           "site_id",
	"stock_transactions_vendor_fk":         "vendor_id",
	"stock_transactions_work_order_fk":     "work_order_id",
	"stock_transactions_created_by_fk":     "created_by",
}

func isDomainError(err error) bool {
	return errors.Is(err, ErrNotFound) ||
		errors.Is(err, ErrDuplicate) ||
		errors.Is(err, ErrValidation) ||
		errors.Is(err, ErrVersionConflict) ||
		errors.Is(err, ErrInsufficientStock) ||
		errors.Is(err, ErrNotWarehouse) ||
		errors.Is(err, ErrBusy)
}

func mapPGError(err error, op string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, db.ErrNoRows) {
		return ErrNotFound
	}
	if isDomainError(err) {
		return err
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "55P03", "40P01":
			return fmt.Errorf("%w: %w", ErrBusy, err)
		case "23505":
			return fmt.Errorf("%w: %s", ErrDuplicate, pgErr.ConstraintName)
		case "23503":
			if field, ok := fkConstraintFields[pgErr.ConstraintName]; ok {
				return fieldErr(field, "not_found")
			}
			return fmt.Errorf("%w: invalid reference %s", ErrValidation, pgErr.ConstraintName)
		case "23514":
			if pgErr.ConstraintName == "stock_balances_qty_nonneg" {
				return ErrInsufficientStock
			}
			return fmt.Errorf("%w: constraint %s", ErrValidation, pgErr.ConstraintName)
		}
	}
	return fmt.Errorf("stock: %s: %w", op, err)
}
