package authz

import (
	"slices"

	"github.com/google/uuid"
)

// ScopeType is the organization level of a role assignment.
type ScopeType string

const (
	ScopeTenant  ScopeType = "TENANT"
	ScopeCompany ScopeType = "COMPANY"
	ScopeSite    ScopeType = "SITE"
)

// DepartmentMode narrows an assignment to departments (ADR-0016, ADR-0017).
type DepartmentMode string

const (
	// DeptAll: every department, and data without a department.
	DeptAll DepartmentMode = "ALL"
	// DeptFixed: one department of the scope's company.
	DeptFixed DepartmentMode = "FIXED"
	// DeptFollowEmployee: the department of the employee linked to the
	// user, read when the grant is applied (#10, after employees in #7).
	// A user without a linked employee gets no department, so such a grant
	// allows nothing (deny by default), never every department.
	DeptFollowEmployee DepartmentMode = "FOLLOW_EMPLOYEE"
)

// Scope is where an assignment applies.
type Scope struct {
	Type ScopeType
	// CompanyID is set for COMPANY and SITE (the site's company).
	CompanyID uuid.UUID
	// SiteID is set for SITE.
	SiteID uuid.UUID
	// IncludeDescendants (SITE only): also every site below SiteID,
	// including sites added later.
	IncludeDescendants bool
	DepartmentMode     DepartmentMode
	// DepartmentID is set for DeptFixed.
	DepartmentID uuid.UUID
}

// TenantWide reports whether the scope covers the whole tenant: every
// company, site, and department. Sensitive permissions need it.
func (s Scope) TenantWide() bool {
	return s.Type == ScopeTenant && s.DepartmentMode == DeptAll
}

// Validate checks the shape of s (the same rules as the CHECK constraints
// of user_role_assignments) and returns problems keyed by JSON field.
// CompanyID of a SITE scope is not checked: it is looked up from the site.
func (s Scope) Validate() map[string]string {
	errs := map[string]string{}
	switch s.Type {
	case ScopeTenant:
		if s.CompanyID != uuid.Nil || s.SiteID != uuid.Nil {
			errs["scope_id"] = "not_allowed"
		}
		if s.IncludeDescendants {
			errs["include_descendants"] = "not_allowed"
		}
	case ScopeCompany:
		if s.CompanyID == uuid.Nil {
			errs["scope_id"] = "required"
		}
		if s.IncludeDescendants {
			errs["include_descendants"] = "not_allowed"
		}
	case ScopeSite:
		if s.SiteID == uuid.Nil {
			errs["scope_id"] = "required"
		}
	default:
		errs["scope_type"] = "invalid"
	}
	switch s.DepartmentMode {
	case DeptAll, DeptFollowEmployee:
		if s.DepartmentID != uuid.Nil {
			errs["department_id"] = "not_allowed"
		}
	case DeptFixed:
		switch {
		case s.DepartmentID == uuid.Nil:
			errs["department_id"] = "required"
		case s.Type == ScopeTenant:
			// A department belongs to one company (ADR-0016).
			errs["department_id"] = "needs_company_scope"
		}
	default:
		errs["department_mode"] = "invalid"
	}
	return errs
}

// Grant is one permission a user holds through one assignment. Grants are
// kept per assignment on purpose: the department filter and data scope of
// one assignment must never be combined with the sites of another (Viewer
// of a whole company for department IT plus Supervisor of Jakarta for all
// departments does not mean "all departments everywhere").
type Grant struct {
	Permission   Permission
	DataScope    DataScope
	AssignmentID uuid.UUID
	RoleID       uuid.UUID
	// BuiltinKey is the role's builtin_key, "" for a custom role.
	BuiltinKey string
	Scope      Scope
	// Sites the organization scope covered when the grants were loaded:
	// the site, plus its descendants from site_paths when
	// IncludeDescendants; every site of the company for COMPANY. nil for
	// TENANT, which covers every site. #10 filters COMPANY grants by
	// company_id rather than this list.
	Sites []uuid.UUID
}

// CoversSite reports whether the grant's organization scope includes site.
func (g Grant) CoversSite(site uuid.UUID) bool {
	return g.Scope.Type == ScopeTenant || slices.Contains(g.Sites, site)
}

// Grants is everything a user may do: the union of all their assignments
// (ADR-0015). The zero value grants nothing (deny by default).
type Grants struct {
	list     []Grant
	employee Employee
}

// WithEmployee returns g for a user whose account is linked to the active
// employee e; FOLLOW_EMPLOYEE and "only my own" grants are read against it.
func (g Grants) WithEmployee(e Employee) Grants {
	g.employee = e
	return g
}

// Employee is the linked active employee, zero when there is none.
func (g Grants) Employee() Employee { return g.employee }

// NewGrants wraps the grants loaded for one user. Grants is shared by
// every request that reads a cached entry, so it keeps its own deep copy
// and hands out copies too.
func NewGrants(list []Grant) Grants { return Grants{list: cloneGrants(list)} }

func cloneGrants(list []Grant) []Grant {
	out := slices.Clone(list)
	for i := range out {
		out[i].Sites = slices.Clone(out[i].Sites)
	}
	return out
}

// All returns a copy of every grant.
func (g Grants) All() []Grant { return cloneGrants(g.list) }

// For returns every grant of p, one per assignment that holds it. #10
// turns each into one OR-ed clause (organization AND department AND
// ownership) of a list filter.
func (g Grants) For(p Permission) []Grant {
	var out []Grant
	for _, x := range g.list {
		if x.Permission == p {
			out = append(out, x)
		}
	}
	return cloneGrants(out)
}

// Has reports whether p is granted anywhere, at any scope.
func (g Grants) Has(p Permission) bool {
	return slices.ContainsFunc(g.list, func(x Grant) bool { return x.Permission == p })
}

// HasTenantWide reports whether p is granted over the whole tenant with at
// least data scope ds. Tenant-level actions (managing roles, users,
// approval rules) check this.
func (g Grants) HasTenantWide(p Permission, ds DataScope) bool {
	return slices.ContainsFunc(g.list, func(x Grant) bool {
		return x.Permission == p && x.Scope.TenantWide() && x.DataScope.Covers(ds)
	})
}

// IsTenantAdmin reports whether the user holds the built-in Admin Tenant
// role over the whole tenant.
func (g Grants) IsTenantAdmin() bool {
	return slices.ContainsFunc(g.list, func(x Grant) bool {
		return x.BuiltinKey == BuiltinTenantAdmin && x.Scope.TenantWide()
	})
}

// AtSite returns the grants of p whose organization scope includes site.
// #10 authz.Can still applies each grant's department mode and data scope
// to the record; any one matching grant allows the action.
func (g Grants) AtSite(p Permission, site uuid.UUID) []Grant {
	var out []Grant
	for _, x := range g.list {
		if x.Permission == p && x.CoversSite(site) {
			out = append(out, x)
		}
	}
	return cloneGrants(out)
}

// CanGrant reports whether the user may give p with data scope ds to
// someone else at target ("a user cannot give a permission they do not
// have", spec 3.9). A single grant of p must cover target in organization,
// department, and data scope; pieces of different assignments never add up.
//
// The built-in Admin Tenant (tenant-wide) may grant every catalog
// permission: it is the top role and its contents are locked, so nothing it
// grants escalates past it, and the spec gives it no wo.execute even though
// it must be able to assign Teknisi. A duplicate of Admin Tenant is a custom
// role and does not get this exception.
func (g Grants) CanGrant(p Permission, ds DataScope, target Scope) bool {
	if _, ok := Lookup(p); !ok {
		return false
	}
	if g.IsTenantAdmin() {
		return true
	}
	return slices.ContainsFunc(g.list, func(x Grant) bool {
		return x.Permission == p && x.DataScope.Covers(ds) &&
			coversDepartment(x.Scope, target) && x.coversScope(target)
	})
}

// CanGrantInRole reports whether the user may put p with data scope ds into
// a role definition. A role can later be assigned anywhere, so this needs p
// over the whole tenant (or Admin Tenant).
func (g Grants) CanGrantInRole(p Permission, ds DataScope) bool {
	return g.CanGrant(p, ds, Scope{Type: ScopeTenant, DepartmentMode: DeptAll})
}

// coversScope reports whether the grant's organization scope includes
// every site target can ever reach, also sites added later.
func (g Grant) coversScope(target Scope) bool {
	switch g.Scope.Type {
	case ScopeTenant:
		return true
	case ScopeCompany:
		return (target.Type == ScopeCompany || target.Type == ScopeSite) && target.CompanyID == g.Scope.CompanyID
	case ScopeSite:
		// Sites added later under target's site are covered only if the
		// grant also follows descendants.
		return target.Type == ScopeSite && slices.Contains(g.Sites, target.SiteID) &&
			(!target.IncludeDescendants || g.Scope.IncludeDescendants)
	default:
		return false
	}
}

// coversDepartment: an unfiltered grant covers any department filter; a
// fixed department covers only the same fixed department. FOLLOW_EMPLOYEE
// can follow an employee into any department, so it needs an unfiltered
// grant, and a FOLLOW_EMPLOYEE grant covers nothing.
func coversDepartment(have, target Scope) bool {
	switch have.DepartmentMode {
	case DeptAll:
		return true
	case DeptFixed:
		return target.DepartmentMode == DeptFixed && target.DepartmentID == have.DepartmentID
	default:
		return false
	}
}
