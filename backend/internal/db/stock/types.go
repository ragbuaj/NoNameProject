package stock

import (
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
)

// TxType is the movement category of a stock ledger entry.
type TxType string

const (
	TxIn       TxType = "MASUK"
	TxOut      TxType = "KELUAR"
	TxTransfer TxType = "TRANSFER"
	TxAdjust   TxType = "PENYESUAIAN"
)

// Valid reports whether t is a known stock transaction type.
func (t TxType) Valid() bool {
	switch t {
	case TxIn, TxOut, TxTransfer, TxAdjust:
		return true
	default:
		return false
	}
}

// Limits and defaults.
const (
	DefaultListLimit = 50
	MaxListLimit     = 200
	MaxOffset        = 100000

	maxUoMNameRunes     = 60
	maxSKURunes         = 64
	maxItemNameRunes    = 200
	maxCategoryRunes    = 100
	maxReferenceNoRunes = 100
	maxNotesRunes       = 2000
)

var (
	uomCodeRE   = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,19}$`)
	qtyNonNegRE = regexp.MustCompile(`^[0-9]{1,11}(\.[0-9]{1,3})?$`)
	qtySignedRE = regexp.MustCompile(`^-?[0-9]{1,11}(\.[0-9]{1,3})?$`)
	costRE      = regexp.MustCompile(`^[0-9]{1,16}(\.[0-9]{1,2})?$`)
)

// Data names the scope columns on stock balances, stock transactions, and warehouse locations for authz.Filter.
func Data(alias string) authz.DataType {
	return authz.DataType{
		Companies: []string{alias + ".company_id"},
		Sites:     []string{alias + ".site_id"},
	}
}

// UoM is a tenant-level unit of measure for spare parts.
type UoM struct {
	ID        uuid.UUID
	Code      string
	Name      string
	IsActive  bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

// CreateUoMInput creates a new unit of measure.
type CreateUoMInput struct {
	Code string
	Name string
}

// Validate normalizes and validates CreateUoMInput.
func (in *CreateUoMInput) Validate() error {
	fields := map[string]string{}

	in.Code = strings.ToUpper(strings.TrimSpace(in.Code))
	if in.Code == "" {
		fields["code"] = "required"
	} else if !uomCodeRE.MatchString(in.Code) {
		fields["code"] = "invalid_format"
	}

	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		fields["name"] = "required"
	} else if utf8.RuneCountInString(in.Name) > maxUoMNameRunes {
		fields["name"] = "too_long"
	} else if !isValidText(in.Name, false) {
		fields["name"] = "invalid_characters"
	}

	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	return nil
}

// Item is a spare part master record enriched with base UoM and visible-scope balance totals.
type Item struct {
	ID              uuid.UUID
	SKU             string
	Name            string
	BaseUoMID       uuid.UUID
	BaseUoMCode     string
	BaseUoMName     string
	Category        string
	MinStock        string
	DefaultUnitCost *string
	Notes           string
	IsActive        bool
	TotalQty        string
	WarehouseCount  int
	IsLowStock      bool
	Version         int32
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// ItemBalance is one warehouse balance entry belonging to a stock item.
type ItemBalance struct {
	WarehouseLocationID uuid.UUID
	WarehouseCode       string
	WarehouseName       string
	SiteID              uuid.UUID
	SiteCode            string
	SiteName            string
	CompanyID           uuid.UUID
	Qty                 string
	UpdatedAt           time.Time
}

// ItemDetail is a stock item plus its per-warehouse balances visible within scope.
type ItemDetail struct {
	Item
	Balances []ItemBalance
}

// ItemSummary holds aggregate counts for the stock item list.
type ItemSummary struct {
	TotalItems     int
	ActiveItems    int
	LowStockItems  int
	WarehouseCount int
}

// ItemListFilter narrows ListItems.
type ItemListFilter struct {
	Query        string
	Category     string
	OnlyActive   *bool
	LowStockOnly bool
	Limit        int
	Offset       int
}

// ItemListResult is a paginated list of stock items plus summary counters.
type ItemListResult struct {
	Items   []Item
	Total   int
	Summary ItemSummary
}

// CreateItemInput creates a new spare part master item.
type CreateItemInput struct {
	SKU             string
	Name            string
	BaseUoMID       uuid.UUID
	Category        string
	MinStock        string
	DefaultUnitCost *string
	Notes           string
}

// Validate normalizes and validates CreateItemInput.
func (in *CreateItemInput) Validate() error {
	fields := map[string]string{}

	in.SKU = strings.TrimSpace(in.SKU)
	if in.SKU == "" {
		fields["sku"] = "required"
	} else if utf8.RuneCountInString(in.SKU) > maxSKURunes {
		fields["sku"] = "too_long"
	} else if !isValidText(in.SKU, false) {
		fields["sku"] = "invalid_characters"
	}

	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		fields["name"] = "required"
	} else if utf8.RuneCountInString(in.Name) > maxItemNameRunes {
		fields["name"] = "too_long"
	} else if !isValidText(in.Name, false) {
		fields["name"] = "invalid_characters"
	}

	if in.BaseUoMID == uuid.Nil {
		fields["base_uom_id"] = "required"
	}

	in.Category = strings.TrimSpace(in.Category)
	if utf8.RuneCountInString(in.Category) > maxCategoryRunes {
		fields["category"] = "too_long"
	} else if !isValidText(in.Category, false) {
		fields["category"] = "invalid_characters"
	}

	in.MinStock = strings.TrimSpace(in.MinStock)
	if in.MinStock == "" {
		in.MinStock = "0"
	} else if !qtyNonNegRE.MatchString(in.MinStock) {
		fields["min_stock"] = "invalid_format"
	}

	if in.DefaultUnitCost != nil {
		trimmed := strings.TrimSpace(*in.DefaultUnitCost)
		if trimmed == "" {
			in.DefaultUnitCost = nil
		} else if !costRE.MatchString(trimmed) {
			fields["default_unit_cost"] = "invalid_format"
		} else {
			in.DefaultUnitCost = &trimmed
		}
	}

	in.Notes = strings.TrimSpace(in.Notes)
	if utf8.RuneCountInString(in.Notes) > maxNotesRunes {
		fields["notes"] = "too_long"
	} else if !isValidText(in.Notes, true) {
		fields["notes"] = "invalid_characters"
	}

	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	return nil
}

// UpdateItemInput updates an existing spare part master item with optimistic locking.
type UpdateItemInput struct {
	Version         int32
	SKU             string
	Name            string
	BaseUoMID       uuid.UUID
	Category        string
	MinStock        string
	DefaultUnitCost *string
	Notes           string
	IsActive        bool
}

// Validate normalizes and validates UpdateItemInput.
func (in *UpdateItemInput) Validate() error {
	fields := map[string]string{}

	if in.Version < 1 {
		fields["version"] = "invalid"
	}

	in.SKU = strings.TrimSpace(in.SKU)
	if in.SKU == "" {
		fields["sku"] = "required"
	} else if utf8.RuneCountInString(in.SKU) > maxSKURunes {
		fields["sku"] = "too_long"
	} else if !isValidText(in.SKU, false) {
		fields["sku"] = "invalid_characters"
	}

	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		fields["name"] = "required"
	} else if utf8.RuneCountInString(in.Name) > maxItemNameRunes {
		fields["name"] = "too_long"
	} else if !isValidText(in.Name, false) {
		fields["name"] = "invalid_characters"
	}

	if in.BaseUoMID == uuid.Nil {
		fields["base_uom_id"] = "required"
	}

	in.Category = strings.TrimSpace(in.Category)
	if utf8.RuneCountInString(in.Category) > maxCategoryRunes {
		fields["category"] = "too_long"
	} else if !isValidText(in.Category, false) {
		fields["category"] = "invalid_characters"
	}

	in.MinStock = strings.TrimSpace(in.MinStock)
	if in.MinStock == "" {
		in.MinStock = "0"
	} else if !qtyNonNegRE.MatchString(in.MinStock) {
		fields["min_stock"] = "invalid_format"
	}

	if in.DefaultUnitCost != nil {
		trimmed := strings.TrimSpace(*in.DefaultUnitCost)
		if trimmed == "" {
			in.DefaultUnitCost = nil
		} else if !costRE.MatchString(trimmed) {
			fields["default_unit_cost"] = "invalid_format"
		} else {
			in.DefaultUnitCost = &trimmed
		}
	}

	in.Notes = strings.TrimSpace(in.Notes)
	if utf8.RuneCountInString(in.Notes) > maxNotesRunes {
		fields["notes"] = "too_long"
	} else if !isValidText(in.Notes, true) {
		fields["notes"] = "invalid_characters"
	}

	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	return nil
}

// BalanceRow is an enriched per-warehouse stock balance row.
type BalanceRow struct {
	ID                  uuid.UUID
	StockItemID         uuid.UUID
	SKU                 string
	ItemName            string
	Category            string
	BaseUoMCode         string
	MinStock            string
	WarehouseLocationID uuid.UUID
	WarehouseCode       string
	WarehouseName       string
	SiteID              uuid.UUID
	SiteCode            string
	SiteName            string
	CompanyID           uuid.UUID
	Qty                 string
	IsLowStock          bool
	UpdatedAt           time.Time
}

// BalanceListFilter narrows ListBalances.
type BalanceListFilter struct {
	StockItemID         uuid.UUID
	WarehouseLocationID uuid.UUID
	SiteID              uuid.UUID
	LowStockOnly        bool
	Query               string
	Limit               int
	Offset              int
}

// BalanceListResult is a paginated list of warehouse balances.
type BalanceListResult struct {
	Items []BalanceRow
	Total int
}

// Transaction is an enriched immutable stock movement ledger entry.
type Transaction struct {
	ID                             uuid.UUID
	TxNo                           string
	TxType                         TxType
	StockItemID                    uuid.UUID
	SKU                            string
	ItemName                       string
	BaseUoMCode                    string
	WarehouseLocationID            uuid.UUID
	WarehouseCode                  string
	WarehouseName                  string
	DestinationWarehouseLocationID *uuid.UUID
	DestinationWarehouseCode       string
	DestinationWarehouseName       string
	CompanyID                      uuid.UUID
	SiteID                         uuid.UUID
	SiteCode                       string
	SiteName                       string
	DestinationSiteID              *uuid.UUID
	DestinationSiteCode            string
	DestinationSiteName            string
	VendorID                       *uuid.UUID
	VendorName                     string
	WorkOrderID                    *uuid.UUID
	WorkOrderNo                    string
	QtyDelta                       string
	BalanceAfter                   string
	UnitCost                       *string
	ReferenceNo                    string
	Notes                          string
	CreatedBy                      uuid.UUID
	CreatedByName                  string
	CreatedAt                      time.Time
}

// TransactionListFilter narrows ListTransactions.
type TransactionListFilter struct {
	StockItemID         uuid.UUID
	WarehouseLocationID uuid.UUID
	SiteID              uuid.UUID
	TxType              TxType
	WorkOrderID         uuid.UUID
	Query               string
	Limit               int
	Offset              int
}

// TransactionListResult is a paginated list of stock transactions.
type TransactionListResult struct {
	Items []Transaction
	Total int
}

// RecordTransactionInput records a stock movement (MASUK, KELUAR, TRANSFER, or PENYESUAIAN).
type RecordTransactionInput struct {
	TxType                         TxType
	StockItemID                    uuid.UUID
	WarehouseLocationID            uuid.UUID
	DestinationWarehouseLocationID *uuid.UUID
	VendorID                       *uuid.UUID
	WorkOrderID                    *uuid.UUID
	Qty                            string
	UnitCost                       *string
	ReferenceNo                    string
	Notes                          string
}

// Validate normalizes and validates RecordTransactionInput.
func (in *RecordTransactionInput) Validate() error {
	fields := map[string]string{}

	if in.TxType == "" {
		fields["tx_type"] = "required"
	} else if !in.TxType.Valid() {
		fields["tx_type"] = "invalid"
	}

	if in.StockItemID == uuid.Nil {
		fields["stock_item_id"] = "required"
	}

	if in.WarehouseLocationID == uuid.Nil {
		fields["warehouse_location_id"] = "required"
	}

	if in.TxType == TxTransfer {
		if in.DestinationWarehouseLocationID == nil || *in.DestinationWarehouseLocationID == uuid.Nil {
			fields["destination_warehouse_location_id"] = "required"
		} else if *in.DestinationWarehouseLocationID == in.WarehouseLocationID {
			fields["destination_warehouse_location_id"] = "same_warehouse"
		}
	} else if in.DestinationWarehouseLocationID != nil && *in.DestinationWarehouseLocationID != uuid.Nil {
		fields["destination_warehouse_location_id"] = "not_allowed"
	}

	in.Qty = strings.TrimSpace(in.Qty)
	if in.Qty == "" {
		fields["qty"] = "required"
	} else if in.TxType == TxAdjust {
		if !qtySignedRE.MatchString(in.Qty) {
			fields["qty"] = "invalid_format"
		} else if isZeroDecimal(in.Qty) {
			fields["qty"] = "must_be_nonzero"
		}
	} else if in.TxType.Valid() {
		if !qtyNonNegRE.MatchString(in.Qty) {
			fields["qty"] = "invalid_format"
		} else if isZeroDecimal(in.Qty) {
			fields["qty"] = "must_be_positive"
		}
	}

	if in.UnitCost != nil {
		trimmed := strings.TrimSpace(*in.UnitCost)
		if trimmed == "" {
			in.UnitCost = nil
		} else if !costRE.MatchString(trimmed) {
			fields["unit_cost"] = "invalid_format"
		} else {
			in.UnitCost = &trimmed
		}
	}

	in.ReferenceNo = strings.TrimSpace(in.ReferenceNo)
	if utf8.RuneCountInString(in.ReferenceNo) > maxReferenceNoRunes {
		fields["reference_no"] = "too_long"
	} else if !isValidText(in.ReferenceNo, false) {
		fields["reference_no"] = "invalid_characters"
	}

	in.Notes = strings.TrimSpace(in.Notes)
	if in.TxType == TxAdjust && in.Notes == "" {
		fields["notes"] = "required"
	} else if utf8.RuneCountInString(in.Notes) > maxNotesRunes {
		fields["notes"] = "too_long"
	} else if !isValidText(in.Notes, true) {
		fields["notes"] = "invalid_characters"
	}

	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	return nil
}

// WarehouseOption is an active GUDANG location available for stock operations.
type WarehouseOption struct {
	ID        uuid.UUID
	Code      string
	Name      string
	SiteID    uuid.UUID
	SiteCode  string
	SiteName  string
	CompanyID uuid.UUID
}

func isZeroDecimal(s string) bool {
	hasDigit := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= '0' && c <= '9' {
			hasDigit = true
			if c != '0' {
				return false
			}
		}
	}
	return hasDigit
}

func isValidText(s string, allowMultiline bool) bool {
	if !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if r == 0 {
			return false
		}
		if allowMultiline && (r == '\n' || r == '\r' || r == '\t') {
			continue
		}
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}
