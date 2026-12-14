package db

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// unscoped lists the reads that take no authz.Scoped, each with the reason.
// A new entry is a decision: say who may call it and where that is checked.
var unscoped = map[string]string{
	"access.ListRoles":                "tenant-level data; route needs tenant-wide role.manage",
	"access.GetRole":                  "tenant-level data; route needs tenant-wide role.manage",
	"access.ListAssignments":          "tenant-level data; route needs tenant-wide role.manage",
	"access.ListUsers":                "tenant-level data; route needs tenant-wide role.manage",
	"categories.ListCategories":       "tenant-level reference data; route needs asset.read, asset.manage, or masterdata.manage",
	"categories.GetCategory":          "tenant-level reference data; route needs asset.read, asset.manage, or masterdata.manage",
	"vendors.ListVendors":             "tenant-level reference data; route needs a read permission, httpapi redacts contact and tax id",
	"vendors.GetVendor":               "tenant-level reference data; route needs a read permission, httpapi redacts contact and tax id",
	"tenantconfig.GetAssetCodeFormat": "tenant-level reference data; route needs asset.read, asset.manage, or tenant.settings.manage",
	"tenantconfig.ListConditions":     "tenant-level reference data; route needs a read permission of the jobs that use conditions",
	"tenantconfig.GetCondition":       "tenant-level reference data; route needs a read permission of the jobs that use conditions",
	"tenantconfig.ListFailureCodes":   "tenant-level reference data; route needs a damage report or work order permission",
	"tenantconfig.GetFailureCode":     "tenant-level reference data; route needs a damage report or work order permission",
	"employees.LinkableUsers":         "accounts are tenant-level; route needs tenant-wide user.manage",
	"onboarding.GetStatus":            "tenant-level onboarding summary; route needs tenant-wide tenant.settings.manage",
	"onboarding.ListInvitations":      "tenant-level user invitations; route needs tenant-wide user.manage",
	"approvals.ListRules":             "tenant-level approval matrix; route needs tenant-wide approval_rule.manage",
	"approvals.GetRule":               "tenant-level approval matrix; route needs tenant-wide approval_rule.manage",
	"approvals.ListDelegations":       "actor-scoped to delegator/delegate, or tenant-wide when route verifies approval_rule.manage",
	"approvals.GetRequest":            "actor-scoped to requester/approver/delegate, or tenant-wide when route verifies approval_rule.manage",
	"approvals.ListRequests":          "actor-scoped to requester/approver/delegate, or tenant-wide when route verifies approval_rule.manage",
	"approvals.ListInbox":             "actor-scoped to pending requests where the signed-in user is an eligible approver or delegate",
	"jobtemplates.ListTemplates":      "tenant-level reference data; route needs work_order.read, work_order.manage, or masterdata.manage",
	"jobtemplates.GetTemplate":        "tenant-level reference data; route needs work_order.read, work_order.manage, or masterdata.manage",
	"stock.ListUoMs":                  "tenant-level reference data; route needs stock.read, stock.manage, or masterdata.manage",
	"db.ListActivePMTenantIDs":        "periodic River cross-tenant dispatcher; returns only tenant UUIDs with active PM schedules via SECURITY DEFINER helper, never called from HTTP handlers",
}

var readName = regexp.MustCompile(`^(List|Get|Search|Find|Count|Export)|^(SiteSubtree|LinkableUsers)$`)

// Business data is read only through methods that take the caller's scope
// (authz.Filter), so a new list or search query cannot skip it.
func TestReadsTakeAScope(t *testing.T) {
	fset := token.NewFileSet()
	seen := map[string]bool{}
	checked := 0
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || !fn.Name.IsExported() || !readName.MatchString(fn.Name.Name) {
				continue
			}
			name := file.Name.Name + "." + fn.Name.Name
			checked++
			if _, ok := unscoped[name]; ok {
				seen[name] = true
				continue
			}
			if !takesScope(fn) {
				t.Errorf("%s: %s must take an authz.Scoped, or be listed in unscoped with a reason", fset.Position(fn.Pos()), name)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked < 10 {
		t.Fatalf("only %d reads found; is the walk looking in the right place?", checked)
	}
	for name := range unscoped {
		if !seen[name] {
			t.Errorf("unscoped lists %s, which does not exist", name)
		}
	}
}

func takesScope(fn *ast.FuncDecl) bool {
	for _, p := range fn.Type.Params.List {
		if sel, ok := p.Type.(*ast.SelectorExpr); ok && sel.Sel.Name == "Scoped" {
			if x, ok := sel.X.(*ast.Ident); ok && x.Name == "authz" {
				return true
			}
		}
	}
	return false
}
