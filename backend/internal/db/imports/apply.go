package imports

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/customfields"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/assets"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/audit"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/categories"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/employees"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/locations"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/tenantconfig"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/vendors"
)

// transient reports a failure that says nothing about the row (a lock that
// could not be taken, a cancelled context): the job retries instead of
// marking the row.
func transient(err error) bool {
	if errors.Is(err, assets.ErrBusy) || errors.Is(err, vendors.ErrBusy) || errors.Is(err, locations.ErrBusy) ||
		errors.Is(err, employees.ErrBusy) || errors.Is(err, tenantconfig.ErrBusy) || errors.Is(err, categories.ErrBusy) ||
		errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var pg *pgconn.PgError
	return errors.As(err, &pg) && (pg.Code == "55P03" || pg.Code == "40P01")
}

// one returns the id a query finds, if any.
func one(ctx context.Context, tx db.Tx, sql string, args ...any) (uuid.UUID, bool, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, sql, args...).Scan(&id)
	if errors.Is(err, db.ErrNoRows) {
		return uuid.Nil, false, nil
	}
	return id, err == nil, err
}

// cached is one for reference data that cannot change while the import runs
// in a way that matters; only hits are kept.
func (e *env) cached(ctx context.Context, tx db.Tx, key, sql string, args ...any) (uuid.UUID, bool, error) {
	if id, ok := e.cache[key]; ok {
		return id, true, nil
	}
	id, ok, err := one(ctx, tx, sql, args...)
	if ok {
		if e.cache == nil {
			e.cache = map[string]uuid.UUID{}
		}
		e.cache[key] = id
	}
	return id, ok, err
}

func (e *env) company(ctx context.Context, tx db.Tx, code string) (uuid.UUID, bool, error) {
	return e.cached(ctx, tx, "company:"+code, `SELECT id FROM public.companies WHERE code = $1`, code)
}

func (e *env) site(ctx context.Context, tx db.Tx, company uuid.UUID, code string) (uuid.UUID, bool, error) {
	return e.cached(ctx, tx, "site:"+company.String()+":"+code,
		`SELECT id FROM public.sites WHERE company_id = $1 AND code = $2`, company, code)
}

func (e *env) department(ctx context.Context, tx db.Tx, company uuid.UUID, code string) (uuid.UUID, bool, error) {
	return e.cached(ctx, tx, "dept:"+company.String()+":"+code,
		`SELECT id FROM public.departments WHERE company_id = $1 AND code = $2`, company, code)
}

func (e *env) category(ctx context.Context, tx db.Tx, code string) (uuid.UUID, bool, error) {
	return e.cached(ctx, tx, "category:"+code, `SELECT id FROM public.asset_categories WHERE code = $1`, code)
}

func (e *env) condition(ctx context.Context, tx db.Tx, code string) (uuid.UUID, bool, error) {
	return e.cached(ctx, tx, "condition:"+code, `SELECT id FROM public.asset_conditions WHERE code = $1`, code)
}

// location is not cached: a location import creates them while it runs.
func location(ctx context.Context, tx db.Tx, site uuid.UUID, code string) (uuid.UUID, bool, error) {
	return one(ctx, tx, `SELECT id FROM public.locations WHERE site_id = $1 AND code = $2`, site, code)
}

// place resolves company_code and site_code. Either missing is reported on
// its column; the ids come back zero.
func (e *env) place(ctx context.Context, tx db.Tx, col *collector, c cells) (company, site uuid.UUID, err error) {
	if c["company_code"] == "" || c["site_code"] == "" {
		col.require(c, "company_code", "site_code")
		return uuid.Nil, uuid.Nil, nil
	}
	company, ok, err := e.company(ctx, tx, c["company_code"])
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	if !ok {
		col.add("company_code", "not_found")
		return uuid.Nil, uuid.Nil, nil
	}
	site, ok, err = e.site(ctx, tx, company, c["site_code"])
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	if !ok {
		col.add("site_code", "not_found")
		return company, uuid.Nil, nil
	}
	return company, site, nil
}

// orPlaceholder gives validation an id when a lookup already failed, so the
// domain's "required" does not repeat the "not_found" the row already has.
func orPlaceholder(id uuid.UUID) uuid.UUID {
	if id == uuid.Nil {
		return uuid.New()
	}
	return id
}

func importAudit(ctx context.Context, tx db.Tx, e *env, action, entity string, id uuid.UUID) error {
	return audit.Record(ctx, tx, audit.Entry{
		Actor: e.actor, Action: action, EntityType: entity, EntityID: id,
		Data: map[string]any{"import_id": e.importID.String()},
	})
}

// --- vendors ----------------------------------------------------------

func parseRoles(s string) []vendors.Role {
	var out []vendors.Role
	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r == '|' || r == ';' || r == ',' || r == '/' }) {
		if part = upper(part); part != "" {
			out = append(out, vendors.Role(part))
		}
	}
	return out
}

func applyVendor(ctx context.Context, tx db.Tx, e *env, c cells) (uuid.UUID, []RowProblem, error) {
	var col collector
	active, ok := parseBool(c["is_active"], true)
	if !ok {
		col.add("is_active", "invalid")
	}
	in := vendors.Input{
		Name: c["name"], Roles: parseRoles(c["roles"]), TaxID: c["tax_id"], ContactName: c["contact_name"],
		ContactPhone: c["contact_phone"], ContactEmail: c["contact_email"], IsActive: active,
	}
	col.fields(in.Validate(), nil)
	if col.any() {
		return uuid.Nil, col.list, nil
	}
	v, err := vendors.CreateIn(ctx, tx, in)
	switch {
	case errors.Is(err, vendors.ErrNameTaken):
		col.add("name", "name_taken")
		return uuid.Nil, col.list, nil
	case err != nil:
		return uuid.Nil, nil, err
	}
	return v.ID, nil, importAudit(ctx, tx, e, "vendor.created", "vendor", v.ID)
}

// --- locations ---------------------------------------------------------

var locationColumns = map[string]string{"parent_location_id": "parent_code"}

func applyLocation(ctx context.Context, tx db.Tx, e *env, c cells) (uuid.UUID, []RowProblem, error) {
	var col collector
	company, site, err := e.place(ctx, tx, &col, c)
	if err != nil {
		return uuid.Nil, nil, err
	}
	var parent *uuid.UUID
	if pc := c["parent_code"]; pc != "" && site != uuid.Nil {
		id, ok, err := location(ctx, tx, site, pc)
		if err != nil {
			return uuid.Nil, nil, err
		}
		if !ok {
			col.add("parent_code", "not_found")
		}
		parent = &id
	}
	active, ok := parseBool(c["is_active"], true)
	if !ok {
		col.add("is_active", "invalid")
	}
	in := locations.Input{ParentLocationID: parent, Type: upper(c["type"]), Code: c["code"], Name: c["name"], IsActive: active}
	col.fields(in.Validate(), locationColumns)
	if col.any() {
		return uuid.Nil, col.list, nil
	}
	if !e.grants.Can(authz.LocationManage, locations.Site{ID: site, CompanyID: company}.Record()) {
		col.add("site_code", "forbidden")
		return uuid.Nil, col.list, nil
	}
	l, err := locations.CreateIn(ctx, tx, site, in)
	switch {
	case errors.Is(err, locations.ErrCodeTaken):
		col.add("code", "code_taken")
	case errors.Is(err, locations.ErrInvalidParent):
		col.add("parent_code", "invalid_parent")
	case errors.Is(err, locations.ErrTooDeep):
		col.add("parent_code", "too_deep")
	case errors.Is(err, locations.ErrCycle):
		col.add("parent_code", "cycle")
	case errors.Is(err, locations.ErrSiteNotFound):
		col.add("site_code", "not_found")
	case err != nil:
		return uuid.Nil, nil, err
	default:
		return l.ID, nil, importAudit(ctx, tx, e, "location.created", "location", l.ID)
	}
	return uuid.Nil, col.list, nil
}

// --- employees ---------------------------------------------------------

var employeeColumns = map[string]string{"site_id": "site_code", "department_id": "department_code"}

func applyEmployee(ctx context.Context, tx db.Tx, e *env, c cells) (uuid.UUID, []RowProblem, error) {
	var col collector
	company, site, err := e.place(ctx, tx, &col, c)
	if err != nil {
		return uuid.Nil, nil, err
	}
	var dept uuid.UUID
	switch {
	case c["department_code"] == "":
		col.add("department_code", "required")
	case company != uuid.Nil:
		id, ok, err := e.department(ctx, tx, company, c["department_code"])
		if err != nil {
			return uuid.Nil, nil, err
		}
		if !ok {
			col.add("department_code", "not_found")
		}
		dept = id
	}
	active, ok := parseBool(c["is_active"], true)
	if !ok {
		col.add("is_active", "invalid")
	}
	in := employees.Input{
		SiteID: orPlaceholder(site), DepartmentID: orPlaceholder(dept), EmployeeNo: c["employee_no"],
		Name: c["name"], Position: c["position"], IsActive: active,
	}
	col.fields(in.Validate(), employeeColumns)
	if col.any() {
		return uuid.Nil, col.list, nil
	}
	emp, err := employees.CreateIn(ctx, tx, e.grants, e.actor, company, in)
	switch {
	case errors.Is(err, employees.ErrForbidden):
		col.add("site_code", "forbidden")
	case errors.Is(err, employees.ErrCompanyNotFound):
		col.add("company_code", "not_found")
	case errors.Is(err, employees.ErrSiteNotFound):
		col.add("site_code", "not_found")
	case errors.Is(err, employees.ErrDepartmentNotFound):
		col.add("department_code", "not_found")
	case errors.Is(err, employees.ErrNumberTaken):
		col.add("employee_no", "number_taken")
	case err != nil:
		return uuid.Nil, nil, err
	default:
		return emp.ID, nil, nil // employees.CreateIn writes the audit row
	}
	return uuid.Nil, col.list, nil
}

// --- assets ------------------------------------------------------------

var assetColumns = map[string]string{
	"category_id": "category_code", "location_id": "location_code", "department_id": "department_code",
	"custodian_employee_id": "custodian_employee_no", "supplier_vendor_id": "supplier_name",
	"service_vendor_id": "service_vendor_name", "condition_id": "condition_code", "asset_code": "category_code",
}

var (
	excelSerial = regexp.MustCompile(`^[0-9]{5}(\.[0-9]+)?$`)
	isoDateTime = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}[T ]`)
)

// normalizeDate turns what a spreadsheet may hold in a date cell into
// YYYY-MM-DD: an Excel serial number (days since 1899-12-30) or a timestamp.
// Anything else is returned as it is, for the domain to refuse.
func normalizeDate(s string) string {
	switch {
	case excelSerial.MatchString(s):
		days, _ := strconv.ParseFloat(s, 64)
		if days >= 20000 && days < 80000 {
			return time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC).AddDate(0, 0, int(days)).Format(time.DateOnly)
		}
	case isoDateTime.MatchString(s):
		return s[:10]
	}
	return s
}

// customValues turns the cf_ cells into the JSON each field type expects. A
// cell that does not fit its type is passed as text, which the validation of
// custom fields then refuses.
func customValues(defs []customfields.Def, c cells) map[string]json.RawMessage {
	byKey := make(map[string]customfields.Def, len(defs))
	for _, d := range defs {
		byKey[d.Key] = d
	}
	out := map[string]json.RawMessage{}
	for name, v := range c {
		key, ok := strings.CutPrefix(name, customPrefix)
		if !ok || v == "" {
			continue
		}
		raw, _ := json.Marshal(v)
		switch byKey[key].Type {
		case customfields.TypeNumber:
			if json.Valid([]byte(v)) && v[0] != '"' && v[0] != '[' && v[0] != '{' && v != "true" && v != "false" && v != "null" {
				raw = json.RawMessage(v)
			}
		case customfields.TypeBoolean:
			if b, ok := parseBool(v, false); ok && v != "" {
				raw = json.RawMessage(strconv.FormatBool(b))
			}
		case customfields.TypeDate:
			raw, _ = json.Marshal(normalizeDate(v))
		}
		out[key] = raw
	}
	return out
}

func applyAsset(ctx context.Context, tx db.Tx, e *env, c cells) (uuid.UUID, []RowProblem, error) {
	var col collector
	col.require(c, "category_code", "location_code", "department_code")
	company, site, err := e.place(ctx, tx, &col, c)
	if err != nil {
		return uuid.Nil, nil, err
	}

	lookup := func(cellName string, find func() (uuid.UUID, bool, error)) (uuid.UUID, error) {
		if c[cellName] == "" {
			return uuid.Nil, nil
		}
		id, ok, err := find()
		if err == nil && !ok {
			col.add(cellName, "not_found")
		}
		return id, err
	}
	var (
		loc, dept, catID uuid.UUID
		defs             []customfields.Def
	)
	if site != uuid.Nil {
		if loc, err = lookup("location_code", func() (uuid.UUID, bool, error) { return location(ctx, tx, site, c["location_code"]) }); err != nil {
			return uuid.Nil, nil, err
		}
	}
	if company != uuid.Nil {
		if dept, err = lookup("department_code", func() (uuid.UUID, bool, error) { return e.department(ctx, tx, company, c["department_code"]) }); err != nil {
			return uuid.Nil, nil, err
		}
	}
	if catID, err = lookup("category_code", func() (uuid.UUID, bool, error) { return e.category(ctx, tx, c["category_code"]) }); err != nil {
		return uuid.Nil, nil, err
	}
	if catID != uuid.Nil {
		cat, err := categories.LockForUse(ctx, tx, catID)
		if err != nil {
			return uuid.Nil, nil, err
		}
		defs = cat.Fields
	}

	var custodian, supplier, service, condition *uuid.UUID
	opt := func(cellName string, find func() (uuid.UUID, bool, error)) (*uuid.UUID, error) {
		id, err := lookup(cellName, find)
		if err != nil || id == uuid.Nil {
			return nil, err
		}
		return &id, nil
	}
	if company != uuid.Nil {
		if custodian, err = opt("custodian_employee_no", func() (uuid.UUID, bool, error) {
			return one(ctx, tx, `SELECT id FROM public.employees WHERE company_id = $1 AND employee_no = $2`, company, c["custodian_employee_no"])
		}); err != nil {
			return uuid.Nil, nil, err
		}
	}
	vendorByName := func(cellName string) (*uuid.UUID, error) {
		name := strings.ToLower(strings.Join(strings.Fields(c[cellName]), " "))
		return opt(cellName, func() (uuid.UUID, bool, error) {
			return one(ctx, tx, `SELECT id FROM public.vendors WHERE name_key = $1`, name)
		})
	}
	if supplier, err = vendorByName("supplier_name"); err != nil {
		return uuid.Nil, nil, err
	}
	if service, err = vendorByName("service_vendor_name"); err != nil {
		return uuid.Nil, nil, err
	}
	if condition, err = opt("condition_code", func() (uuid.UUID, bool, error) { return e.condition(ctx, tx, c["condition_code"]) }); err != nil {
		return uuid.Nil, nil, err
	}

	isTool, ok := parseBool(c["is_tool"], false)
	if !ok {
		col.add("is_tool", "invalid")
	}
	in := assets.Input{
		Name: c["name"], CategoryID: orPlaceholder(catID), LocationID: orPlaceholder(loc), DepartmentID: orPlaceholder(dept),
		CustodianID: custodian, SupplierID: supplier, ServiceID: service, ConditionID: condition,
		Status: upper(c["status"]), IsTool: isTool, CustomFields: customValues(defs, c),
	}
	if v := c["acquisition_cost"]; v != "" {
		in.CostSet, in.Cost = true, &v
	}
	if v := c["acquired_at"]; v != "" {
		d := normalizeDate(v)
		in.AcquiredAt = &d
	}
	col.fields(in.Validate(true), assetColumns)
	if col.any() {
		return uuid.Nil, col.list, nil
	}

	a, err := assets.CreateIn(ctx, tx, e.actor, in)
	var fe *assets.FieldsError
	switch {
	case errors.As(err, &fe):
		col.fields(fe.Fields, assetColumns)
	case errors.Is(err, assets.ErrForbidden):
		col.add("location_code", "forbidden")
	case errors.Is(err, assets.ErrCodeTaken):
		col.add("category_code", "code_taken")
	case err != nil:
		return uuid.Nil, nil, err
	default:
		return a.ID, nil, nil // assets.CreateIn writes the event and the audit row
	}
	return uuid.Nil, col.list, nil
}
