package httpapi

import (
	"go/ast"
	"go/parser"
	"go/token"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/auth"
	"github.com/ragbuaj/NoNameProject/backend/internal/storage"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

// selfRoutes are the only routes open to any signed-in user. Adding one here
// is a deliberate decision: it must expose nothing but the caller's own data.
var selfRoutes = []string{
	"GET /api/v1/me",
	"GET /api/v1/me/permissions",
	"GET /api/v1/approval-delegations",
	"POST /api/v1/approval-delegations",
	"POST /api/v1/approval-delegations/{id}/revoke",
	"GET /api/v1/approvals/inbox",
	"GET /api/v1/approvals/requests",
	"GET /api/v1/approvals/requests/{id}",
	"POST /api/v1/approvals/requests/{id}/approve",
	"POST /api/v1/approvals/requests/{id}/reject",
}

func registeredRoutes() []registered {
	return apiRoutes(&fakeOrg{}, &fakeAccess{}, &fakeEmployees{}, &fakeCategories{}, &fakeLocations{}, &fakeVendors{}, &fakeTenantConfig{}, &fakeAssets{}, &fakeAttachments{}, &fakeMeters{}, &fakeImports{}, &fakeOnboarding{}, &fakeApprovals{}, &fakeWorkRequests{}, &fakeWorkOrders{}, &fakeJobTemplates{}, &fakePM{}, &fakeTransfers{}, &fakeDisposals{}, &fakeStocktakes{}, &fakeStock{}, storage.NewMemory(), "https://app.test", slog.New(slog.DiscardHandler)).list
}

// Every registered route refuses a user without grants, so a new route
// cannot be added without a permission rule.
func TestEveryRouteDeniesWithoutGrants(t *testing.T) {
	quiet := slog.New(slog.DiscardHandler)
	authn := auth.Middleware(
		fixedVerifier{auth.Identity{Subject: "s", Tenant: tenant.MustParse("0b9f1a52-4a43-4a8e-9d55-2d1f2b2c9a01")}},
		fixedResolver{auth.User{ID: actorID}},
		quiet,
	)
	org, emp, cat, loc, ven := &fakeOrg{}, &fakeEmployees{}, &fakeCategories{}, &fakeLocations{}, &fakeVendors{}
	h := NewRouter(fakePinger{}, authn, org, &fakeAccess{}, emp, cat, loc, ven, &fakeTenantConfig{}, &fakeAssets{}, &fakeAttachments{}, &fakeMeters{}, &fakeImports{}, &fakeOnboarding{}, &fakeApprovals{}, &fakeWorkRequests{}, &fakeWorkOrders{}, &fakeJobTemplates{}, &fakePM{}, &fakeTransfers{}, &fakeDisposals{}, &fakeStocktakes{}, &fakeStock{}, storage.NewMemory(), "https://app.test", quiet)
	list := registeredRoutes()
	if len(list) < 30 {
		t.Fatalf("only %d routes registered; is the registry bypassed?", len(list))
	}
	for _, rt := range list {
		method, path, _ := strings.Cut(rt.pattern, " ")
		if slices.Contains(selfRoutes, rt.pattern) != rt.rule.self {
			t.Errorf("%s: self = %v; update selfRoutes only on purpose", rt.pattern, rt.rule.self)
		}
		if rt.rule.self {
			continue
		}
		path = strings.ReplaceAll(path, "{id}", uuid.NewString())
		req := httptest.NewRequestWithContext(t.Context(), method, path+"?company_id="+companyID.String(), strings.NewReader(`{}`))
		req.Header.Set("Authorization", "Bearer x")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s without grants = %d, want 403", rt.pattern, rec.Code)
		}
	}
	if cat.calls != 0 || loc.calls != 0 {
		t.Errorf("the category store was reached %d times", cat.calls)
	}
	if ven.calls != 0 {
		t.Errorf("the vendor store was reached %d times", ven.calls)
	}
	if emp.calls != 0 {
		t.Errorf("the employee store was reached %d times", emp.calls)
	}
}

// Routes are registered only through routes.handle. The exceptions: the
// handle method itself, the /api/ not-found answer, and the health checks.
func TestRoutesAreRegisteredWithARule(t *testing.T) {
	files, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, f := range files {
		name := f.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") || name == "routes.go" {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) != 2 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || (sel.Sel.Name != "Handle" && sel.Sel.Name != "HandleFunc") {
				return true
			}
			pattern := ""
			if lit, ok := call.Args[0].(*ast.BasicLit); ok {
				pattern, _ = strconv.Unquote(lit.Value)
			}
			allowed := (name == "api.go" && pattern == "/api/") ||
				(name == "health.go" && (pattern == "/api/" || pattern == "GET /healthz" || pattern == "GET /readyz"))
			if !allowed {
				t.Errorf("%s: register %q with routes.handle and a rule", fset.Position(call.Pos()), pattern)
			}
			return true
		})
	}
}
