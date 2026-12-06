package imports

import (
	"context"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
)

// Column is one column of a template.
type Column struct {
	Name     string
	Required bool
}

// customPrefix starts the columns that fill an asset's custom fields:
// cf_<key of the field in its category>.
const customPrefix = "cf_"

// spec is what differs between kinds: the columns, who may import, and how
// one row becomes a record.
type spec struct {
	columns []Column
	// custom: the file may have cf_<key> columns besides the fixed ones.
	custom bool
	// allowed is the coarse permission (the route's), checked again by the
	// workers with the grants as they are then.
	allowed func(authz.Grants) bool
	// lockAuthz: the kind reads grants and must hold the tenant
	// authorization lock first (employees, see employees.Store.write).
	lockAuthz bool
	apply     func(ctx context.Context, tx db.Tx, e *env, c cells) (uuid.UUID, []RowProblem, error)
}

var specs = map[Kind]spec{
	KindVendor: {
		columns: []Column{
			{"name", true}, {"roles", true}, {"tax_id", false}, {"contact_name", false},
			{"contact_phone", false}, {"contact_email", false}, {"is_active", false},
		},
		allowed: func(g authz.Grants) bool { return g.HasTenantWide(authz.MasterdataManage, authz.DataScopeAll) },
		apply:   applyVendor,
	},
	KindLocation: {
		columns: []Column{
			{"company_code", true}, {"site_code", true}, {"parent_code", false}, {"type", true},
			{"code", true}, {"name", true}, {"is_active", false},
		},
		allowed: func(g authz.Grants) bool { return g.Has(authz.LocationManage) },
		apply:   applyLocation,
	},
	KindEmployee: {
		columns: []Column{
			{"company_code", true}, {"site_code", true}, {"department_code", true}, {"employee_no", true},
			{"name", true}, {"position", false}, {"is_active", false},
		},
		allowed:   func(g authz.Grants) bool { return g.Has(authz.MasterdataManage) },
		lockAuthz: true,
		apply:     applyEmployee,
	},
	KindAsset: {
		columns: []Column{
			{"name", true}, {"category_code", true}, {"company_code", true}, {"site_code", true},
			{"location_code", true}, {"department_code", true}, {"status", false},
			{"custodian_employee_no", false}, {"supplier_name", false}, {"service_vendor_name", false},
			{"condition_code", false}, {"is_tool", false}, {"acquisition_cost", false}, {"acquired_at", false},
		},
		custom:  true,
		allowed: func(g authz.Grants) bool { return g.Has(authz.AssetManage) },
		apply:   applyAsset,
	},
}

// Allowed reports whether the grants let the user import kind.
func Allowed(k Kind, g authz.Grants) bool {
	s, ok := specs[k]
	return ok && s.allowed(g)
}

// Columns returns the template columns of a kind.
func Columns(k Kind) []Column { return slices.Clone(specs[k].columns) }

// Template returns the rows of the downloadable template: the header only,
// so there is no example row that could be created by mistake.
func Template(k Kind) [][]string {
	s := specs[k]
	head := make([]string, len(s.columns))
	for i, c := range s.columns {
		head[i] = c.Name
	}
	return [][]string{head}
}

// header maps the column names of a file to their positions, or says why the
// header cannot be used.
func header(s spec, names []string) (map[string]int, string) {
	idx := make(map[string]int, len(names))
	known := make(map[string]bool, len(s.columns))
	for _, c := range s.columns {
		known[c.Name] = true
	}
	for i, raw := range names {
		name := strings.ToLower(strings.TrimSpace(raw))
		switch {
		case name == "":
			continue
		case hasKey(idx, name):
			return nil, "duplicate_column"
		case !known[name] && (!s.custom || !strings.HasPrefix(name, customPrefix) || len(name) <= len(customPrefix)):
			return nil, "unknown_column"
		}
		idx[name] = i
	}
	for _, c := range s.columns {
		if _, ok := idx[c.Name]; c.Required && !ok {
			return nil, "missing_column"
		}
	}
	return idx, ""
}

func hasKey(m map[string]int, k string) bool { _, ok := m[k]; return ok }

// cells are the values of one row by column name, trimmed.
type cells map[string]string

func rowCells(idx map[string]int, raw []string) cells {
	c := make(cells, len(idx))
	for name, i := range idx {
		if i < len(raw) {
			c[name] = strings.TrimSpace(raw[i])
		} else {
			c[name] = ""
		}
	}
	return c
}

// collector gathers the problems of one row, one per column.
type collector struct {
	list []RowProblem
	seen map[string]bool
}

func (c *collector) add(column, code string) {
	if c.seen == nil {
		c.seen = map[string]bool{}
	}
	if c.seen[column] {
		return
	}
	c.seen[column] = true
	c.list = append(c.list, RowProblem{Column: column, Code: code})
}

// fields adds the problems a domain Validate or a *FieldsError reported,
// translating a field name to the column that holds it.
func (c *collector) fields(fields map[string]string, column map[string]string) {
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		c.add(columnOf(k, column), fields[k])
	}
}

func columnOf(field string, column map[string]string) string {
	if col, ok := column[field]; ok {
		return col
	}
	if key, ok := strings.CutPrefix(field, "custom_fields."); ok {
		return customPrefix + key
	}
	return field
}

func (c *collector) any() bool { return len(c.list) > 0 }

// require adds "required" for each blank cell among names.
func (c *collector) require(cl cells, names ...string) {
	for _, n := range names {
		if cl[n] == "" {
			c.add(n, "required")
		}
	}
}

// parseBool reads a yes/no cell. A blank cell is def.
func parseBool(s string, def bool) (value, ok bool) {
	switch strings.ToLower(s) {
	case "":
		return def, true
	case "true", "1", "ya", "yes", "y", "aktif":
		return true, true
	case "false", "0", "tidak", "no", "n", "nonaktif":
		return false, true
	}
	return false, false
}

// env is what applying a row needs besides the row.
type env struct {
	actor    uuid.UUID
	importID uuid.UUID
	grants   authz.Grants
	// cache of reference data that does not change during an import:
	// company, site, department, category, and condition ids by code.
	cache map[string]uuid.UUID
}
