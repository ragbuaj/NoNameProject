package authz

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
)

var (
	coA, coB                = uuid.New(), uuid.New()
	jkSite, bandung         = uuid.New(), uuid.New()
	surabaya                = uuid.New()
	itDept, deptFinance     = uuid.New(), uuid.New()
	employeeMe, employeeBob = uuid.New(), uuid.New()
)

func grant(ds DataScope, s Scope, sites ...uuid.UUID) Grant {
	return Grant{Permission: AssetRead, DataScope: ds, Scope: s, Sites: sites}
}

func atTenant(m DepartmentMode) Scope { return Scope{Type: ScopeTenant, DepartmentMode: m} }

func atSite(company, site uuid.UUID, m DepartmentMode) Scope {
	return Scope{Type: ScopeSite, CompanyID: company, SiteID: site, DepartmentMode: m}
}

// asset is a record of company A at site, owned by dept and custodian.
func asset(site, dept, custodian uuid.UUID) Record {
	return Record{
		CompanyIDs: []uuid.UUID{coA}, SiteIDs: []uuid.UUID{site},
		DepartmentID: dept, OwnerEmployeeIDs: []uuid.UUID{custodian},
	}
}

func TestCanScopeMatrix(t *testing.T) {
	var (
		all       = grant(DataScopeAll, atTenant(DeptAll))
		companyAg = grant(DataScopeAll, Scope{Type: ScopeCompany, CompanyID: coA, DepartmentMode: DeptAll})
		companyBg = grant(DataScopeAll, Scope{Type: ScopeCompany, CompanyID: coB, DepartmentMode: DeptAll})
		jkt       = grant(DataScopeAll, atSite(coA, jkSite, DeptAll), jkSite)
		jktTree   = grant(DataScopeAll, atSite(coA, jkSite, DeptAll), jkSite, bandung)
		itOnly    = grant(DataScopeAll, Scope{Type: ScopeCompany, CompanyID: coA, DepartmentMode: DeptFixed, DepartmentID: itDept})
		follow    = grant(DataScopeAll, atTenant(DeptFollowEmployee))
		own       = grant(DataScopeOwn, atTenant(DeptAll))
		ownJkt    = grant(DataScopeOwn, atSite(coA, jkSite, DeptAll), jkSite)
		me        = Employee{ID: employeeMe, DepartmentID: itDept}
		nobody    = Employee{}
	)
	itAsset := asset(jkSite, itDept, employeeBob)
	stock := Record{CompanyIDs: []uuid.UUID{coA}, SiteIDs: []uuid.UUID{jkSite}} // no department
	transfer := Record{CompanyIDs: []uuid.UUID{coA}, SiteIDs: []uuid.UUID{surabaya, jkSite}, DepartmentID: itDept}
	tenantRecord := Record{}

	tests := []struct {
		name   string
		grants []Grant
		who    Employee
		rec    Record
		want   bool
	}{
		{"no grants", nil, me, itAsset, false},
		{"tenant sees all", []Grant{all}, nobody, itAsset, true},
		{"tenant sees tenant data", []Grant{all}, nobody, tenantRecord, true},
		{"company own company", []Grant{companyAg}, nobody, itAsset, true},
		{"company other company", []Grant{companyBg}, nobody, itAsset, false},
		{"company grant on tenant data", []Grant{companyAg}, nobody, tenantRecord, false},
		{"site grant same site", []Grant{jkt}, nobody, itAsset, true},
		{"site grant other site", []Grant{jkt}, nobody, asset(bandung, itDept, employeeBob), false},
		{"descendants include child", []Grant{jktTree}, nobody, asset(bandung, itDept, employeeBob), true},
		{"site grant on tenant data", []Grant{jkt}, nobody, tenantRecord, false},
		{"fixed department match", []Grant{itOnly}, nobody, itAsset, true},
		{"fixed department mismatch", []Grant{itOnly}, nobody, asset(jkSite, deptFinance, employeeBob), false},
		{"fixed department, data without department", []Grant{itOnly}, nobody, stock, false},
		{"follow employee match", []Grant{follow}, me, itAsset, true},
		{"follow employee mismatch", []Grant{follow}, me, asset(jkSite, deptFinance, employeeBob), false},
		{"follow employee, data without department", []Grant{follow}, me, stock, false},
		{"follow without employee denies", []Grant{follow}, nobody, itAsset, false},
		{"follow without employee, no-department data denies", []Grant{follow}, nobody, stock, false},
		{"own record", []Grant{own}, me, asset(surabaya, itDept, employeeMe), true},
		{"not my record", []Grant{own}, me, itAsset, false},
		{"own without employee", []Grant{own}, nobody, asset(jkSite, itDept, uuid.Nil), false},
		{"own record outside the site", []Grant{ownJkt}, me, asset(surabaya, itDept, employeeMe), false},
		{"transfer visible at origin or destination", []Grant{jkt}, nobody, transfer, true},
		{"cross site: all here, own there", []Grant{jkt, ownJkt}, me, asset(surabaya, itDept, employeeBob), false},
		// Viewer of company A for IT plus own records in Jakarta never adds up
		// to "all departments in Jakarta".
		{"grants do not combine", []Grant{itOnly, ownJkt}, me, asset(jkSite, deptFinance, employeeBob), false},
		{"any one grant is enough", []Grant{itOnly, ownJkt}, me, asset(jkSite, deptFinance, employeeMe), true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			g := NewGrants(tc.grants).WithEmployee(tc.who)
			if got := Can(WithGrants(t.Context(), g), AssetRead, tc.rec); got != tc.want {
				t.Fatalf("Can = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCanDeniesByDefault(t *testing.T) {
	g := NewGrants([]Grant{grant(DataScopeAll, atTenant(DeptAll))})
	if Can(context.Background(), AssetRead, Record{}) {
		t.Fatal("no grants in context must deny")
	}
	if Can(WithGrants(t.Context(), g), AssetManage, Record{}) {
		t.Fatal("another permission must deny")
	}
}

func TestReadableFromSite(t *testing.T) {
	jkt := grant(DataScopeAll, atSite(coA, jkSite, DeptAll), jkSite)
	ctx := WithGrants(t.Context(), NewGrants([]Grant{jkt}))
	company := Record{CompanyIDs: []uuid.UUID{coA}}
	if Can(ctx, AssetRead, company) {
		t.Fatal("a site grant must not cover company-level data")
	}
	company.ReadableFromSite = true
	if !Can(ctx, AssetRead, company) {
		t.Fatal("a site grant reads its own company's context rows")
	}
	company.CompanyIDs = []uuid.UUID{coB}
	if Can(ctx, AssetRead, company) {
		t.Fatal("not another company's")
	}
}

var assetData = DataType{
	Companies: []string{"a.company_id"}, Sites: []string{"a.site_id"},
	Department: "a.department_id", Owner: "a.custodian_id = {me}",
}

func render(s Scoped) (string, []any) {
	var args []any
	sql := s.SQL(func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	})
	return sql, args
}

func TestFilterSQL(t *testing.T) {
	me := Employee{ID: employeeMe, DepartmentID: itDept}
	jkt := grant(DataScopeAll, atSite(coA, jkSite, DeptFollowEmployee), jkSite)
	own := grant(DataScopeOwn, Scope{Type: ScopeCompany, CompanyID: coA, DepartmentMode: DeptAll})
	all := grant(DataScopeAll, atTenant(DeptAll))

	tests := []struct {
		name     string
		grants   []Grant
		who      Employee
		data     DataType
		want     string
		wantArgs int
	}{
		{"no grants", nil, me, assetData, "FALSE", 0},
		{"whole tenant", []Grant{jkt, all}, me, assetData, "TRUE", 0},
		{"site and department", []Grant{jkt}, me, assetData,
			"((a.site_id = ANY($1)) AND a.department_id = $2)", 2},
		{"two grants are OR-ed", []Grant{jkt, own}, me, assetData,
			"(((a.site_id = ANY($1)) AND a.department_id = $2) OR ((a.company_id = $3) AND (a.custodian_id = $4)))", 4},
		{"department grant on data without department", []Grant{jkt}, me,
			DataType{Companies: []string{"s.company_id"}, Sites: []string{"s.site_id"}}, "FALSE", 0},
		{"own grant on data without owner", []Grant{own}, me,
			DataType{Companies: []string{"s.company_id"}}, "FALSE", 0},
		{"own grant without employee", []Grant{own}, Employee{}, assetData, "FALSE", 0},
		{"company grant on tenant data", []Grant{own}, me, DataType{}, "FALSE", 0},
		{"two site columns", []Grant{jkt}, me,
			DataType{Sites: []string{"t.from_site_id", "t.to_site_id"}, Department: "t.department_id"},
			"((t.from_site_id = ANY($1) OR t.to_site_id = ANY($1)) AND t.department_id = $2)", 2},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			g := NewGrants(tc.grants).WithEmployee(tc.who)
			sql, args := render(Filter(WithGrants(t.Context(), g), AssetRead, tc.data))
			if sql != tc.want || len(args) != tc.wantArgs {
				t.Fatalf("SQL = %q (%d args), want %q (%d args)", sql, len(args), tc.want, tc.wantArgs)
			}
		})
	}
}

func TestZeroScopedAndMissingContextMatchNothing(t *testing.T) {
	if sql, _ := render(Scoped{}); sql != "FALSE" {
		t.Fatalf("zero Scoped = %q", sql)
	}
	if sql, _ := render(Filter(context.Background(), AssetRead, assetData)); sql != "FALSE" {
		t.Fatalf("without grants = %q", sql)
	}
}

func TestDataTypeRefusesUnsafeColumns(t *testing.T) {
	g := NewGrants([]Grant{grant(DataScopeAll, atTenant(DeptAll))})
	defer func() {
		if r := recover(); r == nil || !strings.Contains(fmt.Sprint(r), "column") {
			t.Fatalf("recover = %v", r)
		}
	}()
	g.Filter(AssetRead, DataType{Sites: []string{"site_id; DROP TABLE x"}})
}

// A site grant without descendants covers the site but not what is added
// under it later.
func TestCanBelowNeedsDescendants(t *testing.T) {
	site := uuid.New()
	for _, below := range []bool{false, true} {
		g := NewGrants([]Grant{grant(DataScopeAll,
			Scope{Type: ScopeSite, SiteID: site, DepartmentMode: DeptAll, IncludeDescendants: below}, site)})
		p := g.list[0].Permission
		parent := Record{SiteIDs: []uuid.UUID{site}}
		if !g.Can(p, parent) || g.CanBelow(p, parent) != below {
			t.Errorf("descendants=%v: Can = %v, CanBelow = %v", below, g.Can(p, parent), g.CanBelow(p, parent))
		}
		if len(g.list) != 1 {
			t.Fatal("CanBelow changed the grants")
		}
	}
}

func TestScopedOr(t *testing.T) {
	arg := func(any) string { return "$1" }
	one := Scoped{clauses: [][]condition{{{"a = " + argMark, 1}}}}
	for want, got := range map[string]Scoped{
		"FALSE":                  Scoped{}.Or(Scoped{}),
		"((a = $1))":             Scoped{}.Or(one),
		"TRUE":                   one.Or(Scoped{all: true}),
		"((a = $1) OR (a = $1))": one.Or(one),
	} {
		if s := got.SQL(arg); s != want && (want != "((a = $1))" || s != "(a = $1)") {
			t.Errorf("SQL = %q, want %q", s, want)
		}
	}
}

func TestDataTypeRefusesInconsistentDeclarations(t *testing.T) {
	for name, d := range map[string]DataType{
		"owner without {me}":           {Owner: "a.custodian_id IS NOT NULL"},
		"readable from site and sites": {Sites: []string{"site_id"}, ReadableFromSite: true},
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: no panic", name)
				}
			}()
			Grants{}.Filter(OrgRead, d)
		}()
	}
}
