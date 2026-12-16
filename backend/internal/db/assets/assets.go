// Package assets keeps the assets of a tenant, their component tree and
// their history (issue #12, spec 3.3, 3.5, 3.6, ADR-0010, docs/aset.md).
//
// Every read takes the caller's authz.Scoped (an asset belongs to the site
// of its location, the department that bears its cost, and its custodian).
// Writes read the caller's grants from ctx (authz.GrantsFrom) and check them
// against the records they touch inside the transaction, so a request body
// cannot name its way out of scope. Each write adds asset_events (the history
// on the asset page) and one audit_log row (docs/riwayat-audit.md), both in
// the same transaction.
package assets

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/customfields"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/audit"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/categories"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/employees"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/tenantconfig"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/vendors"
)

var (
	// ErrNotFound: no such asset in this tenant, or outside the caller's scope.
	ErrNotFound = errors.New("assets: not found")
	// ErrForbidden: the caller may see the asset but not do this to it.
	ErrForbidden = errors.New("assets: forbidden")
	// ErrVersionConflict: the asset changed since the caller read it.
	ErrVersionConflict = errors.New("assets: record changed since it was read")
	// ErrLocked: a written-off asset can no longer be changed.
	ErrLocked = errors.New("assets: asset is written off")
	// ErrCodeTaken: the generated code already exists (a code that was typed
	// or imported by hand took it).
	ErrCodeTaken = errors.New("assets: asset code already used")
	// ErrAlreadyInstalled: the asset is already a component; remove it first.
	ErrAlreadyInstalled = errors.New("assets: already installed in another asset")
	// ErrNotInstalled: the asset is not a component.
	ErrNotInstalled = errors.New("assets: not installed in any asset")
	// ErrBusy: waited too long for a lock or lost a deadlock. Safe to retry.
	ErrBusy = errors.New("assets: busy, try again")
)

// FieldsError is a request the data cannot take: fields keyed by JSON name,
// with a code each (not_found, inactive, wrong_role, not_allowed, cycle...).
// Custom field problems are keyed "custom_fields.<key>".
type FieldsError struct{ Fields map[string]string }

// Error names the fields and their codes, never values.
func (e *FieldsError) Error() string {
	parts := make([]string, 0, len(e.Fields))
	for field, code := range e.Fields {
		parts = append(parts, field+"="+code)
	}
	slices.Sort(parts)
	return "assets: request not acceptable: " + strings.Join(parts, ", ")
}

func fieldErr(field, code string) error { return &FieldsError{Fields: map[string]string{field: code}} }

const (
	lockTimeout = "5s"
	// DefaultLimit and MaxLimit bound one page of List; MaxOffset keeps a
	// deep page from scanning the whole table.
	DefaultLimit = 25
	MaxLimit     = 100
	MaxOffset    = 100000
	// MaxExport is the most rows one export returns.
	MaxExport = 10000
	// EventLimit bounds one page of ListEvents.
	DefaultEventLimit = 50
	MaxEventLimit     = 200
)

// Event types written by this package.
const (
	EventCreated          = "CREATED"
	EventUpdated          = "UPDATED"
	EventMoved            = "MOVED"
	EventInstalled        = "INSTALLED"
	EventRemoved          = "REMOVED"
	EventConditionChanged = "CONDITION_CHANGED"
	EventStatusChanged    = "STATUS_CHANGED"
	EventCustodianChanged = "CUSTODIAN_CHANGED"
)

// Asset is one serialized unit. The *Name and *Code fields beside the ids
// are for display; vendor contact details are never read here.
type Asset struct {
	ID             uuid.UUID
	Code           string
	Name           string
	CategoryID     uuid.UUID
	CategoryCode   string
	CategoryName   string
	ParentID       *uuid.UUID
	ParentCode     string
	ParentName     string
	CompanyID      uuid.UUID
	SiteID         uuid.UUID
	SiteCode       string
	SiteName       string
	LocationID     uuid.UUID
	LocationName   string
	DepartmentID   uuid.UUID
	DepartmentName string
	CustodianID    *uuid.UUID
	CustodianName  string
	SupplierID     *uuid.UUID
	SupplierName   string
	ServiceID      *uuid.UUID
	ServiceName    string
	Status         string
	ConditionID    *uuid.UUID
	ConditionName  string
	IsTool         bool
	// Cost is sensitive (asset.cost.read): the handler leaves it out for
	// callers who may not see it.
	Cost         *string
	AcquiredAt   *string
	CustomFields map[string]json.RawMessage
	Version      int32
	Components   int
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Event is one entry of an asset's history.
type Event struct {
	ID         uuid.UUID
	Type       string
	ActorID    uuid.UUID
	OccurredAt time.Time
	Data       json.RawMessage
}

// Filter narrows List and Export. The zero value lists everything, first
// page, by name.
type Filter struct {
	Query        string // part of the code or name
	CategoryID   uuid.UUID
	SiteID       uuid.UUID
	LocationID   uuid.UUID
	DepartmentID uuid.UUID
	CustodianID  uuid.UUID
	SupplierID   uuid.UUID
	ServiceID    uuid.UUID
	ConditionID  uuid.UUID
	ParentID     uuid.UUID // the components of one asset
	RootsOnly    bool      // top-level assets only
	Status       string
	IsTool       *bool

	// Sort is one of SortColumns (default "name"); Desc reverses it.
	Sort string
	Desc bool
	// CostScope is what the caller may see the cost of
	// (authz.Filter(AssetCostRead)). Sorting by cost puts the rows outside
	// it last instead of ordering by a number they may not see.
	CostScope authz.Scoped

	// ExportActor, when non-nil on Export, records an asset.exported audit entry
	// in the same transaction without logging sensitive values.
	ExportActor      uuid.UUID
	IncludeValuation bool

	Offset int
	Limit  int // 0: DefaultLimit; capped at MaxLimit
}

// SortColumns maps the sort keys a client may use to columns.
var SortColumns = map[string]string{
	"code":        "a.asset_code",
	"name":        "a.name",
	"status":      "a.status",
	"acquired_at": "a.acquired_at",
	"created_at":  "a.created_at",
	"cost":        "a.acquisition_cost",
}

// Page is one page of assets with the total that matched the filter.
type Page struct {
	Items []Asset
	Total int
}

// EventPage is one page of events, newest first; Next is the cursor of the
// following page, nil on the last one.
type EventPage struct {
	Items []Event
	Next  *uuid.UUID
}

// Store reads and writes assets, always through db.InTx.
type Store struct {
	db *db.DB
}

// NewStore returns a Store.
func NewStore(database *db.DB) *Store { return &Store{db: database} }

// Data names where an asset sits, for authz.Filter: the company and site of
// its location, the department that bears its cost, and its custodian as
// owner. alias is the assets table in the query.
func Data(alias string) authz.DataType {
	return authz.DataType{
		Companies:  []string{alias + ".company_id"},
		Sites:      []string{alias + ".site_id"},
		Department: alias + ".department_id",
		Owner:      alias + ".custodian_employee_id = {me}",
	}
}

// Record is the same for one asset.
func (a Asset) Record() authz.Record {
	return record(a.CompanyID, a.SiteID, a.DepartmentID, a.CustodianID)
}

func record(company, site, department uuid.UUID, custodian *uuid.UUID) authz.Record {
	r := authz.Record{
		CompanyIDs: []uuid.UUID{company}, SiteIDs: []uuid.UUID{site}, DepartmentID: department,
	}
	if custodian != nil {
		r.OwnerEmployeeIDs = []uuid.UUID{*custodian}
	}
	return r
}

const selectAsset = `
SELECT a.id, a.asset_code, a.name,
       a.category_id, c.code, c.name,
       a.parent_asset_id, coalesce(p.asset_code, ''), coalesce(p.name, ''),
       a.company_id, a.site_id, s.code, s.name,
       a.location_id, l.name, a.department_id, d.name,
       a.custodian_employee_id, coalesce(e.name, ''),
       a.supplier_vendor_id, coalesce(sup.name, ''),
       a.service_vendor_id, coalesce(sv.name, ''),
       a.status, a.condition_id, coalesce(cn.name, ''), a.is_tool,
       a.acquisition_cost::text, a.acquired_at::text, a.custom_fields, a.version,
       (SELECT count(*) FROM public.assets ch WHERE ch.site_id = a.site_id AND ch.parent_asset_id = a.id),
       a.created_at, a.updated_at
  FROM public.assets a
  JOIN public.asset_categories c ON c.id = a.category_id
  JOIN public.sites s ON s.id = a.site_id
  JOIN public.locations l ON l.id = a.location_id
  JOIN public.departments d ON d.id = a.department_id
  LEFT JOIN public.assets p ON p.id = a.parent_asset_id
  LEFT JOIN public.employees e ON e.id = a.custodian_employee_id
  LEFT JOIN public.vendors sup ON sup.id = a.supplier_vendor_id
  LEFT JOIN public.vendors sv ON sv.id = a.service_vendor_id
  LEFT JOIN public.asset_conditions cn ON cn.id = a.condition_id`

func scanAsset(row pgx.Row) (Asset, error) {
	var a Asset
	err := row.Scan(&a.ID, &a.Code, &a.Name,
		&a.CategoryID, &a.CategoryCode, &a.CategoryName,
		&a.ParentID, &a.ParentCode, &a.ParentName,
		&a.CompanyID, &a.SiteID, &a.SiteCode, &a.SiteName,
		&a.LocationID, &a.LocationName, &a.DepartmentID, &a.DepartmentName,
		&a.CustodianID, &a.CustodianName,
		&a.SupplierID, &a.SupplierName,
		&a.ServiceID, &a.ServiceName,
		&a.Status, &a.ConditionID, &a.ConditionName, &a.IsTool,
		&a.Cost, &a.AcquiredAt, &a.CustomFields, &a.Version,
		&a.Components, &a.CreatedAt, &a.UpdatedAt)
	return a, err
}

// getByID reads one asset without a scope: only for what a transaction has
// just authorized.
func getByID(ctx context.Context, tx db.Tx, id uuid.UUID) (Asset, error) {
	a, err := scanAsset(tx.QueryRow(ctx, selectAsset+` WHERE a.id = $1`, id))
	if errors.Is(err, db.ErrNoRows) {
		return Asset{}, ErrNotFound
	}
	return a, err
}

// getInScope reads one asset the scope reaches, else ErrNotFound.
func getInScope(ctx context.Context, tx db.Tx, scope authz.Scoped, id uuid.UUID) (Asset, error) {
	args := []any{id}
	cond := scope.SQL(func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	})
	a, err := scanAsset(tx.QueryRow(ctx, selectAsset+` WHERE a.id = $1 AND `+cond, args...))
	if errors.Is(err, db.ErrNoRows) {
		return Asset{}, ErrNotFound
	}
	return a, err
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// query builds the SELECT of List and Export: the filtered, ordered rows from
// offset, and the WHERE part alone for the count.
func query(scope authz.Scoped, f Filter, limit int) (rows, count string, args, countArgs []any) {
	var where []string
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	where = append(where, scope.SQL(arg))
	eq := func(column string, id uuid.UUID) {
		if id != uuid.Nil {
			where = append(where, column+" = "+arg(id))
		}
	}
	if q := strings.Join(strings.Fields(f.Query), " "); q != "" {
		p := arg("%" + likeEscaper.Replace(q) + "%")
		where = append(where, "(a.asset_code ILIKE "+p+" OR a.name ILIKE "+p+")")
	}
	eq("a.category_id", f.CategoryID)
	eq("a.site_id", f.SiteID)
	eq("a.location_id", f.LocationID)
	eq("a.department_id", f.DepartmentID)
	eq("a.custodian_employee_id", f.CustodianID)
	eq("a.supplier_vendor_id", f.SupplierID)
	eq("a.service_vendor_id", f.ServiceID)
	eq("a.condition_id", f.ConditionID)
	eq("a.parent_asset_id", f.ParentID)
	if f.RootsOnly {
		where = append(where, "a.parent_asset_id IS NULL")
	}
	if f.Status != "" {
		where = append(where, "a.status = "+arg(f.Status))
	}
	if f.IsTool != nil {
		where = append(where, "a.is_tool = "+arg(*f.IsTool))
	}
	whereSQL := " WHERE " + strings.Join(where, " AND ")
	countArgs = slices.Clone(args)

	dir := " ASC"
	if f.Desc {
		dir = " DESC"
	}
	var order string
	switch col, ok := SortColumns[f.Sort]; {
	case f.Sort == "cost":
		order = "CASE WHEN " + f.CostScope.SQL(arg) + " THEN a.acquisition_cost END" + dir + " NULLS LAST"
	case ok:
		order = col + dir + " NULLS LAST"
	default:
		order = "a.name" + dir
	}
	rows = `WITH page AS MATERIALIZED (SELECT a.* FROM public.assets a` + whereSQL +
		` ORDER BY ` + order + `, a.id` + dir +
		` LIMIT ` + arg(limit) + ` OFFSET ` + arg(f.Offset) + `) ` +
		strings.Replace(selectAsset, "FROM public.assets a", "FROM page a", 1) +
		` ORDER BY ` + order + `, a.id` + dir
	count = `SELECT count(*) FROM public.assets a` + whereSQL
	return rows, count, args, countArgs
}

func (f Filter) limit() int {
	switch {
	case f.Limit <= 0:
		return DefaultLimit
	case f.Limit > MaxLimit:
		return MaxLimit
	}
	return f.Limit
}

// List returns one page of the assets in scope (authz.Filter over Data("a")).
func (s *Store) List(ctx context.Context, scope authz.Scoped, f Filter) (Page, error) {
	f.Offset = max(0, min(f.Offset, MaxOffset))
	rows, count, args, countArgs := query(scope, f, f.limit())
	var page Page
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		r, err := tx.Query(ctx, rows, args...)
		if err != nil {
			return err
		}
		if page.Items, err = pgx.CollectRows(r, func(r pgx.CollectableRow) (Asset, error) { return scanAsset(r) }); err != nil {
			return err
		}
		return tx.QueryRow(ctx, count, countArgs...).Scan(&page.Total)
	})
	if err != nil {
		return Page{}, wrap(err, "list")
	}
	return page, nil
}

// Export returns up to MaxExport assets in scope, the same rows List would
// show for f without paging. truncated is true when more matched. Callers
// writing CSV must escape formula characters (docs/aset.md).
func (s *Store) Export(ctx context.Context, scope authz.Scoped, f Filter) (items []Asset, truncated bool, err error) {
	f.Offset = 0
	rows, _, args, _ := query(scope, f, MaxExport+1)
	err = s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		r, err := tx.Query(ctx, rows, args...)
		if err != nil {
			return err
		}
		items, err = pgx.CollectRows(r, func(r pgx.CollectableRow) (Asset, error) { return scanAsset(r) })
		if err != nil {
			return err
		}
		if len(items) > MaxExport {
			items, truncated = items[:MaxExport], true
		}
		if f.ExportActor != uuid.Nil {
			if err := audit.Record(ctx, tx, audit.Entry{
				Actor:      f.ExportActor,
				Action:     "asset.exported",
				EntityType: "asset_export",
				EntityID:   f.ExportActor,
				Data: map[string]any{
					"row_count":         len(items),
					"truncated":         truncated,
					"include_valuation": f.IncludeValuation,
					"filtered":          f.Query != "" || f.Status != "" || f.SiteID != uuid.Nil || f.CategoryID != uuid.Nil,
				},
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, false, wrap(err, "export")
	}
	return items, truncated, nil
}

// Get returns one asset in scope, else ErrNotFound.
func (s *Store) Get(ctx context.Context, scope authz.Scoped, id uuid.UUID) (Asset, error) {
	var a Asset
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var err error
		a, err = getInScope(ctx, tx, scope, id)
		return err
	})
	if err != nil {
		return Asset{}, wrap(err, "get")
	}
	return a, nil
}

// GetMany returns all assets in ids that the scope reaches, in a single query.
func (s *Store) GetMany(ctx context.Context, scope authz.Scoped, ids []uuid.UUID) ([]Asset, error) {
	if len(ids) == 0 {
		return []Asset{}, nil
	}
	args := []any{ids}
	cond := scope.SQL(func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	})
	var items []Asset
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		r, err := tx.Query(ctx, selectAsset+` WHERE a.id = ANY($1) AND `+cond, args...)
		if err != nil {
			return err
		}
		items, err = pgx.CollectRows(r, func(r pgx.CollectableRow) (Asset, error) { return scanAsset(r) })
		return err
	})
	if err != nil {
		return nil, wrap(err, "get many")
	}
	return items, nil
}

// ListEvents returns the history of one asset in scope, newest first. after
// is the last event id of the previous page. Errors: ErrNotFound.
func (s *Store) ListEvents(ctx context.Context, scope authz.Scoped, id uuid.UUID, after uuid.UUID, limit int) (EventPage, error) {
	switch {
	case limit <= 0:
		limit = DefaultEventLimit
	case limit > MaxEventLimit:
		limit = MaxEventLimit
	}
	var page EventPage
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if _, err := getInScope(ctx, tx, scope, id); err != nil {
			return err
		}
		args := []any{id}
		arg := func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args))
		}
		q := `SELECT e.id, e.type, e.actor_user_id, e.occurred_at, e.data FROM public.asset_events e WHERE e.asset_id = $1`
		if after != uuid.Nil {
			q += ` AND (e.occurred_at, e.id) < (SELECT x.occurred_at, x.id FROM public.asset_events x WHERE x.id = ` +
				arg(after) + ` AND x.asset_id = $1)`
		}
		q += ` ORDER BY e.occurred_at DESC, e.id DESC LIMIT ` + arg(limit+1)
		rows, err := tx.Query(ctx, q, args...)
		if err != nil {
			return err
		}
		page.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Event, error) {
			var e Event
			err := r.Scan(&e.ID, &e.Type, &e.ActorID, &e.OccurredAt, &e.Data)
			return e, err
		})
		return err
	})
	if err != nil {
		return EventPage{}, wrap(err, "events")
	}
	if len(page.Items) > limit {
		page.Items = page.Items[:limit]
		next := page.Items[limit-1].ID
		page.Next = &next
	}
	return page, nil
}

// inTx is db.InTx with a lock timeout for this transaction only.
func (s *Store) inTx(ctx context.Context, fn func(ctx context.Context, tx db.Tx) error) error {
	return s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('lock_timeout', $1, true)`, lockTimeout); err != nil {
			return err
		}
		return fn(ctx, tx)
	})
}

// place is a location as a new asset needs it.
type place struct {
	company, site uuid.UUID
	siteCode      string
}

// lockLocation checks a location for use by an asset and holds it until the
// transaction ends: it must exist, and neither it nor any ancestor may be
// deactivated (is_active does not cascade down the tree, docs/lokasi.md).
func lockLocation(ctx context.Context, tx db.Tx, id uuid.UUID) (place, error) {
	var p place
	var active bool
	err := tx.QueryRow(ctx, `
		SELECT l.company_id, l.site_id, s.code, l.is_active
		  FROM public.locations l JOIN public.sites s ON s.id = l.site_id
		 WHERE l.id = $1 FOR SHARE OF l`, id).Scan(&p.company, &p.site, &p.siteCode, &active)
	if errors.Is(err, db.ErrNoRows) {
		return place{}, fieldErr("location_id", "not_found")
	}
	if err != nil {
		return place{}, err
	}
	if err := tx.QueryRow(ctx, `
		WITH RECURSIVE up (id, parent_id, is_active, level) AS (
			SELECT l.id, l.parent_location_id, l.is_active, 1 FROM public.locations l WHERE l.id = $1
			UNION ALL
			SELECT l.id, l.parent_location_id, l.is_active, u.level + 1
			  FROM up u JOIN public.locations l ON l.id = u.parent_id WHERE u.level < 32
		)
		SELECT coalesce(bool_and(is_active), false) FROM up`, id).Scan(&active); err != nil {
		return place{}, err
	}
	if !active {
		return place{}, fieldErr("location_id", "inactive")
	}
	return p, nil
}

// lockDepartment checks a department of the given company for use by an
// asset and holds it until the transaction ends.
func lockDepartment(ctx context.Context, tx db.Tx, id, company uuid.UUID) error {
	var active bool
	err := tx.QueryRow(ctx, `SELECT is_active FROM public.departments WHERE id = $1 AND company_id = $2 FOR SHARE`,
		id, company).Scan(&active)
	switch {
	case errors.Is(err, db.ErrNoRows):
		return fieldErr("department_id", "not_found")
	case err != nil:
		return err
	case !active:
		return fieldErr("department_id", "inactive")
	}
	return nil
}

// ref turns what the Lock*ForUse helpers of other modules say into a field
// problem; anything else is not ours to interpret.
func ref(field string, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, employees.ErrNotFound), errors.Is(err, vendors.ErrNotFound),
		errors.Is(err, tenantconfig.ErrNotFound), errors.Is(err, categories.ErrNotFound):
		return fieldErr(field, "not_found")
	case errors.Is(err, employees.ErrInactive), errors.Is(err, vendors.ErrInactive), errors.Is(err, tenantconfig.ErrInactive):
		return fieldErr(field, "inactive")
	case errors.Is(err, vendors.ErrWrongRole):
		return fieldErr(field, "wrong_role")
	}
	return err
}

// refs locks the optional references of in that are new: different from old
// (zero for a new asset). Existing references stay valid even when the
// record they point at was deactivated since.
func refs(ctx context.Context, tx db.Tx, in Input, old Asset) error {
	changed := func(a, b *uuid.UUID) bool { return a != nil && (b == nil || *a != *b) }
	if changed(in.CustodianID, old.CustodianID) {
		if err := ref("custodian_employee_id", employees.LockActive(ctx, tx, *in.CustodianID)); err != nil {
			return err
		}
	}
	if changed(in.SupplierID, old.SupplierID) {
		if err := ref("supplier_vendor_id", vendors.LockForUse(ctx, tx, *in.SupplierID, vendors.RoleSupplier)); err != nil {
			return err
		}
	}
	if changed(in.ServiceID, old.ServiceID) {
		if err := ref("service_vendor_id", vendors.LockForUse(ctx, tx, *in.ServiceID, vendors.RoleService)); err != nil {
			return err
		}
	}
	if changed(in.ConditionID, old.ConditionID) {
		if err := ref("condition_id", tenantconfig.LockConditionForUse(ctx, tx, *in.ConditionID)); err != nil {
			return err
		}
	}
	return nil
}

// customValues validates the custom fields of in against the category
// definitions, which the caller holds locked, and returns the JSON to store.
func customValues(defs []customfields.Def, in Input, stored map[string]json.RawMessage) ([]byte, error) {
	values, problems := customfields.ValidateValues(defs, in.CustomFields, stored)
	if len(problems) > 0 {
		out := make(map[string]string, len(problems))
		for k, v := range problems {
			if k == "_" {
				out["custom_fields"] = v
				continue
			}
			out["custom_fields."+k] = v
		}
		return nil, &FieldsError{Fields: out}
	}
	if values == nil {
		values = map[string]json.RawMessage{}
	}
	return json.Marshal(values)
}

// addEvent appends to the history of an asset, in the transaction that
// changed it.
func addEvent(ctx context.Context, tx db.Tx, asset, actor uuid.UUID, typ string, data map[string]any) error {
	if data == nil {
		data = map[string]any{}
	}
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO public.asset_events (asset_id, type, actor_user_id, data) VALUES ($1, $2, $3, $4)`,
		asset, typ, actor, string(b))
	return err
}

// auditAsset writes the accountability row of an asset change, in the same
// transaction. asset_events is the history people read on the asset page;
// this is the audit log (internal/db/audit).
func auditAsset(ctx context.Context, tx db.Tx, actor, id uuid.UUID, action string, data map[string]any) error {
	return audit.Record(ctx, tx, audit.Entry{
		Actor: actor, Action: action, EntityType: "asset", EntityID: id, Data: data,
	})
}

// Create adds an asset with the next code of the tenant's format. The caller
// needs asset.manage where the asset will sit (the site of its location, its
// department, its custodian), and asset.cost.read to set the cost. Errors:
// ErrForbidden, ErrBusy, ErrCodeTaken, *FieldsError.
func (s *Store) Create(ctx context.Context, actor uuid.UUID, in Input) (Asset, error) {
	var a Asset
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var err error
		a, err = createIn(ctx, tx, actor, in)
		return err
	})
	if err != nil {
		return Asset{}, wrap(err, "create")
	}
	return a, nil
}

// CreateIn is Create inside a transaction the caller owns, for work that
// must commit together with other rows (bulk import). The grants of the
// actor come from ctx (authz.WithGrants) as for Create, and the caller sets
// lock_timeout. Errors are those of Create.
func CreateIn(ctx context.Context, tx db.Tx, actor uuid.UUID, in Input) (Asset, error) {
	a, err := createIn(ctx, tx, actor, in)
	if err != nil {
		return Asset{}, wrap(err, "create")
	}
	return a, nil
}

func createIn(ctx context.Context, tx db.Tx, actor uuid.UUID, in Input) (Asset, error) {
	in = in.Normalize()
	g := authz.GrantsFrom(ctx)
	if in.ParentID != nil {
		if _, err := tx.Exec(ctx, `SELECT public.assets_lock_for_change(public.current_tenant_id())`); err != nil {
			return Asset{}, err
		}
	}
	cat, err := categories.LockForUse(ctx, tx, in.CategoryID)
	if err = ref("category_id", err); err != nil {
		return Asset{}, err
	}
	if !cat.IsActive {
		return Asset{}, fieldErr("category_id", "inactive")
	}
	loc, err := lockLocation(ctx, tx, in.LocationID)
	if err != nil {
		return Asset{}, err
	}
	rec := record(loc.company, loc.site, in.DepartmentID, in.CustodianID)
	if !g.Can(authz.AssetManage, rec) {
		return Asset{}, ErrForbidden
	}
	if in.CostSet && !g.Can(authz.AssetCostRead, rec) {
		return Asset{}, fieldErr("acquisition_cost", "not_allowed")
	}
	if err := lockDepartment(ctx, tx, in.DepartmentID, loc.company); err != nil {
		return Asset{}, err
	}
	if in.ParentID != nil {
		if err := lockParent(ctx, tx, g, *in.ParentID, loc.site); err != nil {
			return Asset{}, err
		}
	}
	if err := refs(ctx, tx, in, Asset{}); err != nil {
		return Asset{}, err
	}
	custom, err := customValues(cat.Fields, in, nil)
	if err != nil {
		return Asset{}, err
	}
	// Last: the counter row stays locked until this transaction ends.
	code, err := tenantconfig.NextAssetCode(ctx, tx, loc.siteCode, cat.Code)
	switch {
	case errors.Is(err, tenantconfig.ErrBadCodePart), errors.Is(err, tenantconfig.ErrCodeTooLong):
		return Asset{}, fieldErr("asset_code", "unavailable")
	case errors.Is(err, tenantconfig.ErrBusy):
		return Asset{}, ErrBusy
	case err != nil:
		return Asset{}, err
	}
	var id uuid.UUID
	if err := tx.QueryRow(ctx, `
		INSERT INTO public.assets (asset_code, name, category_id, parent_asset_id, company_id, site_id, location_id,
		       department_id, custodian_employee_id, supplier_vendor_id, service_vendor_id, status, condition_id,
		       is_tool, acquisition_cost, acquired_at, custom_fields)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15::text::numeric, $16::text::date, $17)
		RETURNING id`,
		code, in.Name, in.CategoryID, in.ParentID, loc.company, loc.site, in.LocationID,
		in.DepartmentID, in.CustodianID, in.SupplierID, in.ServiceID, in.Status, in.ConditionID,
		in.IsTool, in.Cost, in.AcquiredAt, string(custom)).Scan(&id); err != nil {
		return Asset{}, err
	}
	data := map[string]any{"asset_code": code, "location_id": in.LocationID}
	if in.ParentID != nil {
		data["parent_asset_id"] = *in.ParentID
	}
	if err := addEvent(ctx, tx, id, actor, EventCreated, data); err != nil {
		return Asset{}, err
	}
	if err := auditAsset(ctx, tx, actor, id, "asset.created", data); err != nil {
		return Asset{}, err
	}
	return getByID(ctx, tx, id)
}

// lockParent checks that a new component may go under asset id: the caller
// manages it, and it is in the site of the component.
func lockParent(ctx context.Context, tx db.Tx, g authz.Grants, id, site uuid.UUID) error {
	var parentSite uuid.UUID
	var company, dept uuid.UUID
	var custodian *uuid.UUID
	var status string
	err := tx.QueryRow(ctx, `
		SELECT company_id, site_id, department_id, custodian_employee_id, status
		  FROM public.assets WHERE id = $1 FOR SHARE`, id).Scan(&company, &parentSite, &dept, &custodian, &status)
	if errors.Is(err, db.ErrNoRows) {
		return fieldErr("parent_asset_id", "not_found")
	}
	if err != nil {
		return err
	}
	rec := record(company, parentSite, dept, custodian)
	// Outside the caller's scope reads as missing, like any other asset.
	if !g.Can(authz.AssetManage, rec) {
		return fieldErr("parent_asset_id", "not_found")
	}
	if status == StatusWrittenOff {
		return fieldErr("parent_asset_id", "written_off")
	}
	if parentSite != site {
		return fieldErr("parent_asset_id", "different_site")
	}
	return nil
}

// Update replaces the editable fields if the asset is still at version.
// The category and the code never change, and the parent changes only
// through Install and Remove. Moving to another site is refused while the
// asset is a component or has components. Existing references to
// deactivated records stay valid; only changed ones are checked. A cost sent
// needs asset.cost.read, one left out is kept. Errors: ErrNotFound,
// ErrForbidden, ErrVersionConflict, ErrLocked, ErrBusy, *FieldsError.
func (s *Store) Update(ctx context.Context, actor, id uuid.UUID, version int32, in Input) (Asset, error) {
	in = in.Normalize()
	g := authz.GrantsFrom(ctx)
	var a Asset
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		cur, err := getInScope(ctx, tx, g.Filter(authz.AssetManage, Data("a")), id)
		if err != nil {
			return err
		}
		if cur.Version != version {
			return ErrVersionConflict
		}
		if cur.Status == StatusWrittenOff {
			return ErrLocked
		}
		if in.Status != cur.Status && (reserved(in.Status) || reserved(cur.Status)) {
			return fieldErr("status", "not_allowed")
		}

		company, site := cur.CompanyID, cur.SiteID
		if in.LocationID != cur.LocationID {
			loc, err := lockLocation(ctx, tx, in.LocationID)
			if err != nil {
				return err
			}
			company, site = loc.company, loc.site
		}
		rec := record(company, site, in.DepartmentID, in.CustodianID)
		if !g.Can(authz.AssetManage, rec) {
			return ErrForbidden
		}
		cost := cur.Cost
		if in.CostSet {
			if !g.Can(authz.AssetCostRead, cur.Record()) || !g.Can(authz.AssetCostRead, rec) {
				return fieldErr("acquisition_cost", "not_allowed")
			}
			cost = in.Cost
		}
		if in.DepartmentID != cur.DepartmentID || company != cur.CompanyID {
			if err := lockDepartment(ctx, tx, in.DepartmentID, company); err != nil {
				return err
			}
		}
		if err := refs(ctx, tx, in, cur); err != nil {
			return err
		}
		cat, err := categories.LockForUse(ctx, tx, cur.CategoryID)
		if err != nil {
			return err
		}
		custom, err := customValues(cat.Fields, in, cur.CustomFields)
		if err != nil {
			return err
		}

		tag, err := tx.Exec(ctx, `
			UPDATE public.assets
			   SET name = $3, company_id = $4, site_id = $5, location_id = $6, department_id = $7,
			       custodian_employee_id = $8, supplier_vendor_id = $9, service_vendor_id = $10,
			       status = $11, condition_id = $12, is_tool = $13,
			       acquisition_cost = $14::text::numeric, acquired_at = $15::text::date, custom_fields = $16,
			       version = version + 1, updated_at = now()
			 WHERE id = $1 AND version = $2`,
			id, version, in.Name, company, site, in.LocationID, in.DepartmentID,
			in.CustodianID, in.SupplierID, in.ServiceID, in.Status, in.ConditionID, in.IsTool,
			cost, in.AcquiredAt, string(custom))
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrVersionConflict
		}
		types := []string{}
		if err := updateEvents(ctx, tx, actor, cur, in, custom, &types); err != nil {
			return err
		}
		// Event types only: values (the cost above all) stay out of the trail.
		if err := auditAsset(ctx, tx, actor, id, "asset.updated", map[string]any{"events": types}); err != nil {
			return err
		}
		a, err = getByID(ctx, tx, id)
		return err
	})
	if err != nil {
		return Asset{}, wrap(err, "update")
	}
	return a, nil
}

func sameID(a, b *uuid.UUID) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

func samePtr(a, b *string) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

// updateEvents writes what changed: moves, condition, status and custodian
// get their own event; the rest is one UPDATED event naming the fields. The
// cost is never named or valued here: readers of the history may not see it.
func updateEvents(ctx context.Context, tx db.Tx, actor uuid.UUID, cur Asset, in Input, custom []byte, types *[]string) error {
	emit := func(typ string, data map[string]any) error {
		*types = append(*types, typ)
		return addEvent(ctx, tx, cur.ID, actor, typ, data)
	}
	if in.LocationID != cur.LocationID {
		if err := emit(EventMoved,
			map[string]any{"from_location_id": cur.LocationID, "to_location_id": in.LocationID}); err != nil {
			return err
		}
	}
	if !sameID(in.ConditionID, cur.ConditionID) {
		if err := emit(EventConditionChanged,
			map[string]any{"from_condition_id": cur.ConditionID, "to_condition_id": in.ConditionID}); err != nil {
			return err
		}
	}
	if in.Status != cur.Status {
		if err := emit(EventStatusChanged,
			map[string]any{"from": cur.Status, "to": in.Status}); err != nil {
			return err
		}
	}
	if !sameID(in.CustodianID, cur.CustodianID) {
		if err := emit(EventCustodianChanged,
			map[string]any{"from_employee_id": cur.CustodianID, "to_employee_id": in.CustodianID}); err != nil {
			return err
		}
	}
	var fields []string
	add := func(changed bool, name string) {
		if changed {
			fields = append(fields, name)
		}
	}
	add(in.Name != cur.Name, "name")
	add(in.DepartmentID != cur.DepartmentID, "department_id")
	add(!sameID(in.SupplierID, cur.SupplierID), "supplier_vendor_id")
	add(!sameID(in.ServiceID, cur.ServiceID), "service_vendor_id")
	add(in.IsTool != cur.IsTool, "is_tool")
	add(!samePtr(in.AcquiredAt, cur.AcquiredAt), "acquired_at")
	old, err := json.Marshal(cur.CustomFields)
	if err != nil {
		return err
	}
	if cur.CustomFields == nil {
		old = []byte("{}")
	}
	var oldNorm, newNorm map[string]json.RawMessage
	if err := json.Unmarshal(old, &oldNorm); err != nil {
		return err
	}
	if err := json.Unmarshal(custom, &newNorm); err != nil {
		return err
	}
	add(!maps.EqualFunc(oldNorm, newNorm, func(x, y json.RawMessage) bool { return string(x) == string(y) }), "custom_fields")
	if len(fields) > 0 {
		return emit(EventUpdated, map[string]any{"fields": fields})
	}
	return nil
}

// Install puts asset id into asset parentID as a component, if id is still at
// version. Both must be in the same site and manageable by the caller; an
// asset that is already a component must be removed first. Both histories
// get an INSTALLED event. Errors: ErrNotFound, ErrForbidden,
// ErrVersionConflict, ErrLocked, ErrAlreadyInstalled, ErrBusy, *FieldsError
// (parent_asset_id: not_found, different_site, cycle, too_deep).
func (s *Store) Install(ctx context.Context, actor, id uuid.UUID, version int32, parentID uuid.UUID) (Asset, error) {
	g := authz.GrantsFrom(ctx)
	var a Asset
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT public.assets_lock_for_change(public.current_tenant_id())`); err != nil {
			return err
		}
		cur, err := getInScope(ctx, tx, g.Filter(authz.AssetManage, Data("a")), id)
		if err != nil {
			return err
		}
		switch {
		case cur.Version != version:
			return ErrVersionConflict
		case cur.Status == StatusWrittenOff:
			return ErrLocked
		case cur.ParentID != nil:
			return ErrAlreadyInstalled
		case parentID == id:
			return fieldErr("parent_asset_id", "cycle")
		}
		if err := lockParent(ctx, tx, g, parentID, cur.SiteID); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `
			UPDATE public.assets SET parent_asset_id = $3, version = version + 1, updated_at = now()
			 WHERE id = $1 AND version = $2`, id, version, parentID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrVersionConflict
		}
		parent, err := getByID(ctx, tx, parentID)
		if err != nil {
			return err
		}
		if err := addEvent(ctx, tx, id, actor, EventInstalled, map[string]any{
			"role": "component", "parent_asset_id": parentID, "parent_code": parent.Code,
		}); err != nil {
			return err
		}
		if err := addEvent(ctx, tx, parentID, actor, EventInstalled, map[string]any{
			"role": "parent", "component_asset_id": id, "component_code": cur.Code,
		}); err != nil {
			return err
		}
		if err := auditAsset(ctx, tx, actor, id, "asset.installed", map[string]any{"parent_asset_id": parentID}); err != nil {
			return err
		}
		a, err = getByID(ctx, tx, id)
		return err
	})
	if err != nil {
		return Asset{}, wrap(err, "install")
	}
	return a, nil
}

// Remove takes asset id out of its parent, if it is still at version. status
// is the status the removed part gets: "" keeps it, otherwise IDLE or
// DALAM_PERBAIKAN (a part taken off to be repaired). Both histories get a
// REMOVED event. Errors: ErrNotFound, ErrVersionConflict, ErrLocked,
// ErrNotInstalled, ErrBusy, *FieldsError (status).
func (s *Store) Remove(ctx context.Context, actor, id uuid.UUID, version int32, status string) (Asset, error) {
	if status != "" && status != StatusIdle && status != StatusRepair {
		return Asset{}, fieldErr("status", "invalid")
	}
	g := authz.GrantsFrom(ctx)
	var a Asset
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		cur, err := getInScope(ctx, tx, g.Filter(authz.AssetManage, Data("a")), id)
		if err != nil {
			return err
		}
		switch {
		case cur.Version != version:
			return ErrVersionConflict
		case cur.Status == StatusWrittenOff:
			return ErrLocked
		case cur.ParentID == nil:
			return ErrNotInstalled
		case status != "" && status != cur.Status && reserved(cur.Status):
			return fieldErr("status", "not_allowed")
		}
		next := cur.Status
		if status != "" {
			next = status
		}
		tag, err := tx.Exec(ctx, `
			UPDATE public.assets SET parent_asset_id = NULL, status = $3, version = version + 1, updated_at = now()
			 WHERE id = $1 AND version = $2`, id, version, next)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrVersionConflict
		}
		if err := addEvent(ctx, tx, id, actor, EventRemoved, map[string]any{
			"role": "component", "parent_asset_id": *cur.ParentID, "parent_code": cur.ParentCode,
		}); err != nil {
			return err
		}
		if err := addEvent(ctx, tx, *cur.ParentID, actor, EventRemoved, map[string]any{
			"role": "parent", "component_asset_id": id, "component_code": cur.Code,
		}); err != nil {
			return err
		}
		if next != cur.Status {
			if err := addEvent(ctx, tx, id, actor, EventStatusChanged,
				map[string]any{"from": cur.Status, "to": next}); err != nil {
				return err
			}
		}
		if err := auditAsset(ctx, tx, actor, id, "asset.removed", map[string]any{
			"parent_asset_id": *cur.ParentID, "status": next,
		}); err != nil {
			return err
		}
		a, err = getByID(ctx, tx, id)
		return err
	})
	if err != nil {
		return Asset{}, wrap(err, "remove")
	}
	return a, nil
}

// wrap maps database errors to the ones callers act on. PgError's message
// names the constraint but not the row values (those are in Detail, which
// Error() leaves out), so wrapping it does not put data in logs.
func wrap(err error, op string) error {
	switch {
	case errors.Is(err, db.ErrNoRows):
		return ErrNotFound
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrForbidden), errors.Is(err, ErrVersionConflict),
		errors.Is(err, ErrLocked), errors.Is(err, ErrAlreadyInstalled), errors.Is(err, ErrNotInstalled),
		errors.Is(err, ErrBusy), errors.Is(err, ErrCodeTaken):
		return err
	}
	var fe *FieldsError
	if errors.As(err, &fe) {
		return err
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.ConstraintName {
		case "assets_code_key":
			return ErrCodeTaken
		case "assets_no_cycle", "assets_not_own_parent":
			return fieldErr("parent_asset_id", "cycle")
		case "assets_max_depth":
			return fieldErr("parent_asset_id", "too_deep")
		case "assets_parent_fk":
			// Another site while the asset is a component or has some.
			return fieldErr("location_id", "site_locked")
		case "assets_department_fk":
			return fieldErr("department_id", "not_found")
		}
		if pg.Code == "55P03" || pg.Code == "40P01" { // lock_not_available, deadlock_detected
			return fmt.Errorf("%w: %w", ErrBusy, err)
		}
	}
	return fmt.Errorf("assets: %s: %w", op, err)
}
