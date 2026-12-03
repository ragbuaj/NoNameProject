package authz

// This file is the one place that decides what a grant reaches: Can for one
// record, Filter for a list query. Both apply the same rules (layers 2 and 3
// of ADR-0017); the tenant (layer 1) is Row-Level Security. Per grant:
// organization AND department AND ownership; any one grant is enough, and
// pieces of different grants never add up. How to use it: docs/authz.md.

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"
)

// Employee is the active employee linked to a user. The zero value means
// "none": FOLLOW_EMPLOYEE and "only my own" grants then reach nothing.
type Employee struct {
	ID           uuid.UUID
	DepartmentID uuid.UUID
}

// Record is where one piece of data belongs (spec 3.9, the site and
// department table). The zero value is tenant-level data (categories, roles):
// only tenant-wide grants reach it.
type Record struct {
	// CompanyIDs and SiteIDs: usually one each; a transfer names origin and
	// destination. Empty SiteIDs means company-level data.
	// Leave SiteIDs empty (not a zero id) for data without a site.
	CompanyIDs []uuid.UUID
	SiteIDs    []uuid.UUID
	// DepartmentID is uuid.Nil for data without a department (stock, stocktake
	// sessions, locations): department-filtered grants never reach it.
	DepartmentID uuid.UUID
	// OwnerEmployeeIDs: custodian, assigned technicians, reporter or
	// requester. Empty: "only my own" grants never reach the record.
	OwnerEmployeeIDs []uuid.UUID
	// ReadableFromSite marks company-level rows that a site grant of that
	// company may read as context (the company and its departments). Set it
	// only when checking a read permission.
	ReadableFromSite bool
}

// DataType names the columns of a list query that hold what Record holds. The
// zero value is tenant-level data. Declare one per query, next to the
// repository; column names are code constants, never input.
type DataType struct {
	Companies []string
	Sites     []string
	// Department: "" for data without a department.
	Department string
	// Owner is the "only my own" condition with {me} standing for the
	// caller's employee id, e.g. "a.custodian_id = {me}" or an EXISTS over
	// the assignment table. "" for data without an owner.
	Owner string
	// ReadableFromSite: see Record.
	ReadableFromSite bool
}

type grantsKey struct{}

// WithGrants puts what the caller may do into ctx. The HTTP route guard does
// it for requests; a background job acting for a user does it with
// access.Resolver.Grants.
func WithGrants(ctx context.Context, g Grants) context.Context {
	return context.WithValue(ctx, grantsKey{}, g)
}

// GrantsFrom returns the grants in ctx; without any, nothing is allowed.
func GrantsFrom(ctx context.Context) Grants {
	g, _ := ctx.Value(grantsKey{}).(Grants)
	return g
}

// Can reports whether the caller in ctx may do action on record.
func Can(ctx context.Context, action Permission, record Record) bool {
	return GrantsFrom(ctx).Can(action, record)
}

// Filter returns the condition that limits a list of t to what the caller in
// ctx may do action on. Pass it to the repository.
func Filter(ctx context.Context, action Permission, t DataType) Scoped {
	return GrantsFrom(ctx).Filter(action, t)
}

// Can is Can for grants already at hand, e.g. loaded fresh inside a write
// transaction.
func (g Grants) Can(p Permission, r Record) bool {
	return slices.ContainsFunc(g.list, func(x Grant) bool {
		return x.Permission == p && x.reachesPlace(r) && g.reachesDepartment(x, r) && g.reachesOwner(x, r)
	})
}

func (g Grant) reachesPlace(r Record) bool {
	switch g.Scope.Type {
	case ScopeTenant:
		return true
	case ScopeCompany:
		return slices.Contains(r.CompanyIDs, g.Scope.CompanyID)
	case ScopeSite:
		// A record naming another company is not this site, whatever site
		// id it carries (it may come from a request body).
		if len(r.CompanyIDs) > 0 && !slices.Contains(r.CompanyIDs, g.Scope.CompanyID) {
			return false
		}
		if len(r.SiteIDs) == 0 {
			return r.ReadableFromSite && len(r.CompanyIDs) > 0
		}
		return slices.ContainsFunc(r.SiteIDs, func(s uuid.UUID) bool { return slices.Contains(g.Sites, s) })
	default:
		return false
	}
}

// department returns the department x is limited to. ok is false when x can
// reach nothing; limited is false when x covers every department.
func (g Grants) department(x Grant) (dept uuid.UUID, limited, ok bool) {
	switch x.Scope.DepartmentMode {
	case DeptAll:
		return uuid.Nil, false, true
	case DeptFixed:
		dept = x.Scope.DepartmentID
	case DeptFollowEmployee:
		dept = g.employee.DepartmentID
	}
	return dept, true, dept != uuid.Nil
}

func (g Grants) reachesDepartment(x Grant, r Record) bool {
	dept, limited, ok := g.department(x)
	return ok && (!limited || r.DepartmentID == dept)
}

func (g Grants) reachesOwner(x Grant, r Record) bool {
	switch x.DataScope {
	case DataScopeAll:
		return true
	case DataScopeOwn:
		return g.employee.ID != uuid.Nil && slices.Contains(r.OwnerEmployeeIDs, g.employee.ID)
	default:
		return false
	}
}

// Scoped is the condition Filter built. The zero value matches nothing, so a
// repository called without a real filter returns no rows.
type Scoped struct {
	all     bool
	clauses [][]condition
}

// condition is SQL with one argument in place of {arg}.
type condition struct {
	sql   string
	value any
}

const argMark = "{arg}"

var columnName = regexp.MustCompile(`^([a-z_][a-z0-9_]*\.)?[a-z_][a-z0-9_]*$`)

// Filter is Filter for grants already at hand.
func (g Grants) Filter(p Permission, t DataType) Scoped {
	for _, c := range slices.Concat(t.Companies, t.Sites, []string{t.Department}) {
		if c != "" && !columnName.MatchString(c) {
			panic("authz: invalid column name " + c)
		}
	}
	if t.Owner != "" && !strings.Contains(t.Owner, "{me}") {
		panic("authz: Owner condition without {me}: " + t.Owner)
	}
	// Can decides ReadableFromSite per row, Filter per query: with site
	// columns they would disagree.
	if t.ReadableFromSite && len(t.Sites) > 0 {
		panic("authz: ReadableFromSite is for data without site columns")
	}
	var out Scoped
	for _, x := range g.list {
		if x.Permission != p {
			continue
		}
		clause, ok := g.clause(x, t)
		if !ok {
			continue
		}
		if len(clause) == 0 {
			return Scoped{all: true}
		}
		out.clauses = append(out.clauses, clause)
	}
	return out
}

// clause is the AND-ed conditions of one grant; ok is false when the grant
// reaches no row of t, and an empty clause reaches every row.
func (g Grants) clause(x Grant, t DataType) (out []condition, ok bool) {
	anyOf := func(columns []string, op string, value any) bool {
		if len(columns) == 0 {
			return false
		}
		parts := make([]string, len(columns))
		for i, c := range columns {
			parts[i] = c + op
		}
		out = append(out, condition{"(" + strings.Join(parts, " OR ") + ")", value})
		return true
	}

	switch x.Scope.Type {
	case ScopeTenant:
		ok = true
	case ScopeCompany:
		ok = anyOf(t.Companies, " = "+argMark, x.Scope.CompanyID)
	case ScopeSite:
		switch {
		case len(t.Sites) > 0:
			ok = anyOf(t.Sites, " = ANY("+argMark+")", slices.Clone(x.Sites))
		case t.ReadableFromSite:
			ok = anyOf(t.Companies, " = "+argMark, x.Scope.CompanyID)
		}
	}
	if !ok {
		return nil, false
	}

	dept, limited, ok := g.department(x)
	switch {
	case !ok, limited && t.Department == "":
		return nil, false
	case limited:
		out = append(out, condition{t.Department + " = " + argMark, dept})
	}

	switch x.DataScope {
	case DataScopeAll:
	case DataScopeOwn:
		if t.Owner == "" || g.employee.ID == uuid.Nil {
			return nil, false
		}
		out = append(out, condition{"(" + strings.ReplaceAll(t.Owner, "{me}", argMark) + ")", g.employee.ID})
	default:
		return nil, false
	}
	return out, true
}

// SQL renders the condition for a WHERE clause, adding its values through
// arg, which returns the placeholder ("$3") of the value it was given. AND it
// with the query's own conditions.
func (s Scoped) SQL(arg func(any) string) string {
	if s.all {
		return "TRUE"
	}
	if len(s.clauses) == 0 {
		return "FALSE"
	}
	grants := make([]string, len(s.clauses))
	for i, clause := range s.clauses {
		parts := make([]string, len(clause))
		for j, c := range clause {
			parts[j] = strings.ReplaceAll(c.sql, argMark, arg(c.value))
		}
		grants[i] = "(" + strings.Join(parts, " AND ") + ")"
	}
	if len(grants) == 1 {
		return grants[0]
	}
	return "(" + strings.Join(grants, " OR ") + ")"
}

// Or is the union of two filters, e.g. rows the caller may read or manage.
func (s Scoped) Or(other Scoped) Scoped {
	if s.all || other.all {
		return Scoped{all: true}
	}
	return Scoped{clauses: slices.Concat(s.clauses, other.clauses)}
}

// CanBelow reports whether the caller may do p on something new under the
// site of parent: the grant must also cover sites added later there, so a
// site grant without "with descendants" is not enough.
func (g Grants) CanBelow(p Permission, parent Record) bool {
	g.list = slices.DeleteFunc(slices.Clone(g.list), func(x Grant) bool {
		return x.Scope.Type == ScopeSite && !x.Scope.IncludeDescendants
	})
	return g.Can(p, parent)
}
