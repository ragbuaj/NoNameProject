package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/auth"
	"github.com/ragbuaj/NoNameProject/backend/internal/storage"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

// denyAll stands in for the auth middleware and refuses every request.
func denyAll(http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	})
}

func TestEveryAPIPathRequiresAuth(t *testing.T) {
	h := NewRouter(fakePinger{}, denyAll, &fakeOrg{}, &fakeAccess{}, &fakeEmployees{}, &fakeCategories{}, &fakeLocations{}, &fakeVendors{}, &fakeTenantConfig{}, &fakeAssets{}, &fakeAttachments{}, &fakeMeters{}, &fakeImports{}, &fakeOnboarding{}, &fakeApprovals{}, &fakeWorkRequests{}, &fakeWorkOrders{}, &fakeJobTemplates{}, &fakePM{}, &fakeTransfers{}, &fakeDisposals{}, &fakeStocktakes{}, &fakeStock{}, storage.NewMemory(), "https://app.test", slog.New(slog.DiscardHandler))
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/me"},
		{http.MethodGet, "/api/"},
		{http.MethodGet, "/api/v1/does-not-exist"},
		{http.MethodPost, "/api/v1/me"},
		{http.MethodDelete, "/api/v2/anything"},
		{http.MethodGet, "/api/v1/work-orders"},
		{http.MethodGet, "/api/v1/work-orders/emergency-report"},
		{http.MethodPost, "/api/v1/work-orders"},
		{http.MethodGet, "/api/v1/work-orders/00000000-0000-0000-0000-000000000001"},
		{http.MethodPatch, "/api/v1/work-orders/00000000-0000-0000-0000-000000000001"},
		{http.MethodPost, "/api/v1/work-orders/00000000-0000-0000-0000-000000000001/submit"},
		{http.MethodPost, "/api/v1/work-orders/00000000-0000-0000-0000-000000000001/transition"},
		{http.MethodPatch, "/api/v1/work-orders/00000000-0000-0000-0000-000000000001/tasks/00000000-0000-0000-0000-000000000002"},
		{http.MethodPost, "/api/v1/work-orders/00000000-0000-0000-0000-000000000001/parts/actual"},
		{http.MethodPost, "/api/v1/work-orders/00000000-0000-0000-0000-000000000001/labor/actual"},
		{http.MethodPost, "/api/v1/work-orders/00000000-0000-0000-0000-000000000001/labor/timer"},
		{http.MethodPost, "/api/v1/work-orders/00000000-0000-0000-0000-000000000001/photos/upload"},
		{http.MethodPost, "/api/v1/work-orders/00000000-0000-0000-0000-000000000001/photos/00000000-0000-0000-0000-000000000002/complete"},
		{http.MethodGet, "/api/v1/work-orders/00000000-0000-0000-0000-000000000001/photos/00000000-0000-0000-0000-000000000002/download"},
		{http.MethodPatch, "/api/v1/work-orders/00000000-0000-0000-0000-000000000001/execution"},
		{http.MethodGet, "/api/v1/job-templates"},
		{http.MethodPost, "/api/v1/job-templates"},
		{http.MethodGet, "/api/v1/job-templates/00000000-0000-0000-0000-000000000001"},
		{http.MethodPatch, "/api/v1/job-templates/00000000-0000-0000-0000-000000000001"},
		{http.MethodPost, "/api/v1/job-templates/00000000-0000-0000-0000-000000000001/active"},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), tc.method, tc.path, nil))
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s: status = %d, want 401", tc.method, tc.path, rec.Code)
		}
	}
}

type fixedVerifier struct{ id auth.Identity }

func (f fixedVerifier) Verify(context.Context, string) (auth.Identity, error) { return f.id, nil }

type fixedResolver struct{ u auth.User }

func (f fixedResolver) Resolve(context.Context, auth.Identity) (auth.User, error) { return f.u, nil }

func TestMeReturnsSignedInUser(t *testing.T) {
	tid := tenant.MustParse("0b9f1a52-4a43-4a8e-9d55-2d1f2b2c9a01")
	uid := uuid.MustParse("11111111-2222-4333-8444-555555555555")
	quiet := slog.New(slog.DiscardHandler)
	authn := auth.Middleware(
		fixedVerifier{auth.Identity{Subject: "s", Tenant: tid}},
		fixedResolver{auth.User{ID: uid, Email: "alice@demo-a.test", DisplayName: "Alice"}},
		quiet,
	)
	h := NewRouter(fakePinger{}, authn, &fakeOrg{}, &fakeAccess{}, &fakeEmployees{}, &fakeCategories{}, &fakeLocations{}, &fakeVendors{}, &fakeTenantConfig{}, &fakeAssets{}, &fakeAttachments{}, &fakeMeters{}, &fakeImports{}, &fakeOnboarding{}, &fakeApprovals{}, &fakeWorkRequests{}, &fakeWorkOrders{}, &fakeJobTemplates{}, &fakePM{}, &fakeTransfers{}, &fakeDisposals{}, &fakeStocktakes{}, &fakeStock{}, storage.NewMemory(), "https://app.test", quiet)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/me", nil)
	req.Header.Set("Authorization", "Bearer x")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["id"] != uid.String() || got["tenant_id"] != tid.String() || got["email"] != "alice@demo-a.test" || got["employee_id"] != nil {
		t.Fatalf("body = %v", got)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", cc)
	}
}
