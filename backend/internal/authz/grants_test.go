package authz

import (
	"testing"

	"github.com/google/uuid"
)

var (
	companyA = uuid.MustParse("0198a000-0000-7000-8000-00000000000a")
	companyB = uuid.MustParse("0198a000-0000-7000-8000-00000000000b")
	kanwil   = uuid.MustParse("0198a000-0000-7000-8000-000000000101") // parent of cabang
	cabang   = uuid.MustParse("0198a000-0000-7000-8000-000000000102")
	jakarta  = uuid.MustParse("0198a000-0000-7000-8000-000000000103")
	deptIT   = uuid.MustParse("0198a000-0000-7000-8000-000000000201")
	deptFin  = uuid.MustParse("0198a000-0000-7000-8000-000000000202")
)

func tenantScope() Scope { return Scope{Type: ScopeTenant, DepartmentMode: DeptAll} }

func siteScope(site uuid.UUID, desc bool) Scope {
	return Scope{Type: ScopeSite, CompanyID: companyA, SiteID: site, IncludeDescendants: desc, DepartmentMode: DeptAll}
}

func TestCanGrant(t *testing.T) {
	kanwilTree := Grant{Permission: AssetRead, DataScope: DataScopeAll, Scope: siteScope(kanwil, true), Sites: []uuid.UUID{kanwil, cabang}}
	kanwilOnly := Grant{Permission: AssetRead, DataScope: DataScopeAll, Scope: siteScope(kanwil, false), Sites: []uuid.UUID{kanwil}}
	companyIT := Grant{Permission: AssetRead, DataScope: DataScopeAll,
		Scope: Scope{Type: ScopeCompany, CompanyID: companyA, DepartmentMode: DeptFixed, DepartmentID: deptIT}}
	ownWO := Grant{Permission: WOExecute, DataScope: DataScopeOwn, Scope: tenantScope()}
	follow := Grant{Permission: AssetRead, DataScope: DataScopeAll,
		Scope: Scope{Type: ScopeTenant, DepartmentMode: DeptFollowEmployee}}

	tests := []struct {
		name   string
		have   []Grant
		perm   Permission
		ds     DataScope
		target Scope
		want   bool
	}{
		{"nothing held", nil, AssetRead, DataScopeAll, siteScope(cabang, false), false},
		{"site with descendants covers child", []Grant{kanwilTree}, AssetRead, DataScopeAll, siteScope(cabang, false), true},
		{"site with descendants covers child with descendants", []Grant{kanwilTree}, AssetRead, DataScopeAll, siteScope(cabang, true), true},
		{"site alone does not cover its subtree", []Grant{kanwilOnly}, AssetRead, DataScopeAll, siteScope(kanwil, true), false},
		{"site alone covers itself", []Grant{kanwilOnly}, AssetRead, DataScopeAll, siteScope(kanwil, false), true},
		{"site does not cover another site", []Grant{kanwilTree}, AssetRead, DataScopeAll, siteScope(jakarta, false), false},
		{"site does not cover its company", []Grant{kanwilTree}, AssetRead, DataScopeAll,
			Scope{Type: ScopeCompany, CompanyID: companyA, DepartmentMode: DeptAll}, false},
		{"several sites never add up to a company", []Grant{kanwilTree, {Permission: AssetRead, DataScope: DataScopeAll, Scope: siteScope(jakarta, false), Sites: []uuid.UUID{jakarta}}},
			AssetRead, DataScopeAll, Scope{Type: ScopeCompany, CompanyID: companyA, DepartmentMode: DeptAll}, false},
		{"other permission does not count", []Grant{kanwilTree}, AssetManage, DataScopeAll, siteScope(cabang, false), false},
		{"fixed department covers same department", []Grant{companyIT}, AssetRead, DataScopeAll,
			Scope{Type: ScopeSite, CompanyID: companyA, SiteID: cabang, DepartmentMode: DeptFixed, DepartmentID: deptIT}, true},
		{"fixed department does not cover another", []Grant{companyIT}, AssetRead, DataScopeAll,
			Scope{Type: ScopeSite, CompanyID: companyA, SiteID: cabang, DepartmentMode: DeptFixed, DepartmentID: deptFin}, false},
		{"fixed department does not cover all departments", []Grant{companyIT}, AssetRead, DataScopeAll,
			Scope{Type: ScopeCompany, CompanyID: companyA, DepartmentMode: DeptAll}, false},
		{"fixed department does not cover follow-employee", []Grant{companyIT}, AssetRead, DataScopeAll,
			Scope{Type: ScopeCompany, CompanyID: companyA, DepartmentMode: DeptFollowEmployee}, false},
		{"company does not cover another company", []Grant{companyIT}, AssetRead, DataScopeAll,
			Scope{Type: ScopeCompany, CompanyID: companyB, DepartmentMode: DeptFixed, DepartmentID: deptIT}, false},
		{"follow-employee grant covers nothing", []Grant{follow}, AssetRead, DataScopeAll,
			Scope{Type: ScopeTenant, DepartmentMode: DeptFollowEmployee}, false},
		{"OWN does not cover ALL", []Grant{ownWO}, WOExecute, DataScopeAll, tenantScope(), false},
		{"OWN covers OWN", []Grant{ownWO}, WOExecute, DataScopeOwn, tenantScope(), true},
		{"Admin Tenant grants what it lacks", []Grant{{Permission: RoleManage, DataScope: DataScopeAll, BuiltinKey: BuiltinTenantAdmin, Scope: tenantScope()}},
			WOExecute, DataScopeAll, siteScope(cabang, true), true},
		{"Admin Tenant role at a company is no admin", []Grant{{Permission: AssetRead, DataScope: DataScopeAll, BuiltinKey: BuiltinTenantAdmin,
			Scope: Scope{Type: ScopeCompany, CompanyID: companyA, DepartmentMode: DeptAll}, Sites: []uuid.UUID{kanwil}}},
			WOExecute, DataScopeAll, siteScope(kanwil, false), false},
		{"unknown permission never", []Grant{{Permission: RoleManage, DataScope: DataScopeAll, BuiltinKey: BuiltinTenantAdmin, Scope: tenantScope()}},
			"platform.support", DataScopeAll, tenantScope(), false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := NewGrants(tc.have).CanGrant(tc.perm, tc.ds, tc.target); got != tc.want {
				t.Fatalf("CanGrant = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCanGrantInRoleNeedsTenantWide(t *testing.T) {
	site := NewGrants([]Grant{{Permission: AssetRead, DataScope: DataScopeAll, Scope: siteScope(kanwil, true), Sites: []uuid.UUID{kanwil}}})
	if site.CanGrantInRole(AssetRead, DataScopeAll) {
		t.Fatal("a site-scoped grant must not let the user put the permission into a role")
	}
	tenant := NewGrants([]Grant{{Permission: AssetRead, DataScope: DataScopeAll, Scope: tenantScope()}})
	if !tenant.CanGrantInRole(AssetRead, DataScopeOwn) || !tenant.CanGrantInRole(AssetRead, DataScopeAll) {
		t.Fatal("a tenant-wide grant must allow the permission in a role")
	}
}

func TestAtSiteKeepsGrantsApart(t *testing.T) {
	g := NewGrants([]Grant{
		{Permission: AssetRead, DataScope: DataScopeAll, Scope: siteScope(kanwil, true), Sites: []uuid.UUID{kanwil, cabang}},
		{Permission: AssetRead, DataScope: DataScopeAll,
			Scope: Scope{Type: ScopeCompany, CompanyID: companyA, DepartmentMode: DeptFixed, DepartmentID: deptIT}, Sites: []uuid.UUID{kanwil, cabang, jakarta}},
		{Permission: AssetManage, DataScope: DataScopeAll, Scope: tenantScope()},
	})
	if n := len(g.AtSite(AssetRead, cabang)); n != 2 {
		t.Fatalf("AtSite(cabang) = %d grants, want 2", n)
	}
	got := g.AtSite(AssetRead, jakarta)
	if len(got) != 1 || got[0].Scope.DepartmentMode != DeptFixed {
		t.Fatalf("AtSite(jakarta) = %+v, want only the IT grant", got)
	}
	if len(g.AtSite(AssetManage, uuid.New())) != 1 {
		t.Fatal("a tenant grant must cover any site")
	}
	if len(g.AtSite(WOCreate, cabang)) != 0 {
		t.Fatal("an ungranted permission must give nothing")
	}
	if len(g.For(AssetRead)) != 2 {
		t.Fatal("For must return one grant per assignment")
	}
	if (Grants{}).Has(AssetRead) {
		t.Fatal("zero Grants must deny")
	}
}

func TestHasTenantWide(t *testing.T) {
	g := NewGrants([]Grant{
		{Permission: RoleManage, DataScope: DataScopeAll, Scope: Scope{Type: ScopeTenant, DepartmentMode: DeptFollowEmployee}},
		{Permission: UserManage, DataScope: DataScopeAll, Scope: tenantScope()},
	})
	if g.HasTenantWide(RoleManage, DataScopeAll) {
		t.Fatal("a department-filtered tenant grant is not tenant-wide")
	}
	if !g.HasTenantWide(UserManage, DataScopeAll) {
		t.Fatal("want tenant-wide user.manage")
	}
}

func TestScopeValidate(t *testing.T) {
	tests := []struct {
		name  string
		scope Scope
		field string
		code  string
	}{
		{"tenant ok", tenantScope(), "", ""},
		{"site ok", siteScope(cabang, true), "", ""},
		{"tenant with site", Scope{Type: ScopeTenant, SiteID: cabang, DepartmentMode: DeptAll}, "scope_id", "not_allowed"},
		{"tenant with descendants", Scope{Type: ScopeTenant, IncludeDescendants: true, DepartmentMode: DeptAll}, "include_descendants", "not_allowed"},
		{"company without id", Scope{Type: ScopeCompany, DepartmentMode: DeptAll}, "scope_id", "required"},
		{"company with descendants", Scope{Type: ScopeCompany, CompanyID: companyA, IncludeDescendants: true, DepartmentMode: DeptAll}, "include_descendants", "not_allowed"},
		{"site without id", Scope{Type: ScopeSite, DepartmentMode: DeptAll}, "scope_id", "required"},
		{"unknown type", Scope{Type: "REGION", DepartmentMode: DeptAll}, "scope_type", "invalid"},
		{"fixed without department", Scope{Type: ScopeCompany, CompanyID: companyA, DepartmentMode: DeptFixed}, "department_id", "required"},
		{"fixed at tenant", Scope{Type: ScopeTenant, DepartmentMode: DeptFixed, DepartmentID: deptIT}, "department_id", "needs_company_scope"},
		{"all with department", Scope{Type: ScopeCompany, CompanyID: companyA, DepartmentMode: DeptAll, DepartmentID: deptIT}, "department_id", "not_allowed"},
		{"follow with department", Scope{Type: ScopeCompany, CompanyID: companyA, DepartmentMode: DeptFollowEmployee, DepartmentID: deptIT}, "department_id", "not_allowed"},
		{"unknown mode", Scope{Type: ScopeTenant, DepartmentMode: "SOME"}, "department_mode", "invalid"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			errs := tc.scope.Validate()
			if tc.field == "" {
				if len(errs) != 0 {
					t.Fatalf("errs = %v, want none", errs)
				}
				return
			}
			if errs[tc.field] != tc.code {
				t.Fatalf("errs = %v, want %s=%s", errs, tc.field, tc.code)
			}
		})
	}
}

func TestCatalogIsConsistent(t *testing.T) {
	seen := map[Permission]bool{}
	for _, p := range Catalog {
		if seen[p.Code] {
			t.Errorf("duplicate %s", p.Code)
		}
		seen[p.Code] = true
		if p.Label == "" || p.Group == "" {
			t.Errorf("%s needs a group and label", p.Code)
		}
		if p.Sensitive && p.HasDataScope {
			t.Errorf("%s: sensitive permissions are tenant-level and have no data scope", p.Code)
		}
	}
	if !DataScopeAll.Covers(DataScopeOwn) || DataScopeOwn.Covers(DataScopeAll) || DataScope("X").Covers(DataScopeOwn) {
		t.Fatal("data scope ordering is wrong")
	}
}
