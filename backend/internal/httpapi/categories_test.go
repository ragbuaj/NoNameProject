package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/auth"
	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/customfields"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/categories"
	"github.com/ragbuaj/NoNameProject/backend/internal/storage"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

type fakeCategories struct {
	err        error
	calls      int
	got        categories.Input
	gotVersion int32
}

func (f *fakeCategories) ListCategories(context.Context) ([]categories.Category, error) {
	f.calls++
	return []categories.Category{{ID: companyID, Code: "VEH", Name: "Kendaraan", Version: 1}}, f.err
}
func (f *fakeCategories) GetCategory(_ context.Context, id uuid.UUID) (categories.Category, error) {
	f.calls++
	return categories.Category{ID: id, Code: "VEH", Version: 1}, f.err
}
func (f *fakeCategories) CreateCategory(_ context.Context, in categories.Input) (categories.Category, error) {
	f.calls++
	f.got = in
	return categories.Category{ID: companyID, Code: in.Code, Name: in.Name, Fields: in.Fields, Version: 1}, f.err
}
func (f *fakeCategories) UpdateCategory(_ context.Context, id uuid.UUID, v int32, in categories.Input) (categories.Category, error) {
	f.calls++
	f.got, f.gotVersion = in, v
	return categories.Category{ID: id, Code: in.Code, Fields: in.Fields, Version: v + 1}, f.err
}
func (f *fakeCategories) DeleteCategory(context.Context, uuid.UUID) error {
	f.calls++
	return f.err
}

func serveCategories(t *testing.T, g authz.Grants, f *fakeCategories, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	quiet := slog.New(slog.DiscardHandler)
	authn := auth.Middleware(
		fixedVerifier{auth.Identity{Subject: "s", Tenant: tenant.MustParse("0b9f1a52-4a43-4a8e-9d55-2d1f2b2c9a01")}},
		fixedResolver{auth.User{ID: actorID}},
		quiet,
	)
	h := NewRouter(fakePinger{}, authn, &fakeOrg{}, &fakeAccess{grants: g}, &fakeEmployees{}, f, &fakeLocations{}, &fakeVendors{}, &fakeTenantConfig{}, &fakeAssets{}, &fakeAttachments{}, &fakeMeters{}, &fakeImports{}, &fakeOnboarding{}, &fakeApprovals{}, &fakeWorkRequests{}, &fakeWorkOrders{}, &fakeJobTemplates{}, &fakePM{}, &fakeTransfers{}, &fakeDisposals{}, &fakeStocktakes{}, &fakeStock{}, storage.NewMemory(), "https://app.test", quiet)
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer x")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

const (
	categoriesPath = "/api/v1/asset-categories"
	categoryBodyOK = `{"code":"VEH","name":"Kendaraan","fields":[{"key":"chassis_no","label":" No. Rangka ","type":"text","required":true}]}`
	categoryPutOK  = `{"code":"VEH","name":"Kendaraan","is_active":true,"version":3,"fields":[]}`
)

// Anyone working with assets reads categories, at any scope; only
// masterdata.manage over the whole tenant changes them.
func TestCategoryPermissions(t *testing.T) {
	siteOnly := func(p authz.Permission) authz.Grants {
		return authz.NewGrants([]authz.Grant{{Permission: p, DataScope: authz.DataScopeAll,
			Scope: authz.Scope{Type: authz.ScopeSite, CompanyID: companyID, SiteID: siteID, DepartmentMode: authz.DeptFollowEmployee}, Sites: []uuid.UUID{siteID}}})
	}
	one := categoriesPath + "/" + companyID.String()
	for _, p := range []authz.Permission{authz.AssetRead, authz.AssetManage, authz.MasterdataManage} {
		for _, path := range []string{categoriesPath, one} {
			if rec := serveCategories(t, siteOnly(p), &fakeCategories{}, http.MethodGet, path, ""); rec.Code != http.StatusOK {
				t.Errorf("read %s with %s = %d", path, p, rec.Code)
			}
		}
	}
	writes := []struct{ method, path, body string }{
		{http.MethodPost, categoriesPath, categoryBodyOK},
		{http.MethodPut, one, categoryPutOK},
		{http.MethodDelete, one, ""},
	}
	for _, g := range []authz.Grants{siteOnly(authz.MasterdataManage), tenantGrants(authz.AssetRead, authz.AssetManage)} {
		for _, w := range writes {
			f := &fakeCategories{}
			if rec := serveCategories(t, g, f, w.method, w.path, w.body); rec.Code != http.StatusForbidden || f.calls != 0 {
				t.Errorf("%s %s = %d (store calls %d), want 403", w.method, w.path, rec.Code, f.calls)
			}
		}
	}
	if rec := serveCategories(t, tenantGrants(authz.OrgRead), &fakeCategories{}, http.MethodGet, categoriesPath, ""); rec.Code != http.StatusForbidden {
		t.Errorf("unrelated permission = %d, want 403", rec.Code)
	}
}

func TestCategoryBodies(t *testing.T) {
	admin := tenantGrants(authz.MasterdataManage)
	one := categoriesPath + "/" + companyID.String()

	f := &fakeCategories{}
	rec := serveCategories(t, admin, f, http.MethodPost, categoriesPath, categoryBodyOK)
	if rec.Code != http.StatusCreated || !f.got.IsActive || len(f.got.Fields) != 1 || f.got.Fields[0].Type != customfields.TypeText {
		t.Fatalf("create = %d %s, input %+v", rec.Code, rec.Body, f.got)
	}
	if rec := serveCategories(t, admin, f, http.MethodPut, one, categoryPutOK); rec.Code != http.StatusOK || f.gotVersion != 3 {
		t.Fatalf("update = %d %s", rec.Code, rec.Body)
	}
	if rec := serveCategories(t, admin, f, http.MethodGet, one, ""); !strings.Contains(rec.Body.String(), `"fields":[]`) {
		t.Errorf("no fields must be an empty array: %s", rec.Body)
	}

	bad := []struct {
		method, path, body, want string
		status                   int
	}{
		{http.MethodPost, categoriesPath, `{}`, `"code":"required"`, 422},
		{http.MethodPost, categoriesPath, `{"code":"A","name":"B","fields":[{"key":"x","label":"X","type":"money"}]}`, `"fields.0.type":"invalid"`, 422},
		{http.MethodPost, categoriesPath, `{"code":"A","name":"B","fields":[{"key":"x","label":"X","type":"text","extra":1}]}`, `invalid_json`, 400},
		{http.MethodPost, categoriesPath, `{"code":"A","name":"B","version":1}`, `"version":"not_allowed"`, 422},
		// Leaving fields out of a PUT must not drop the definitions.
		{http.MethodPut, one, `{"code":"A","name":"B","is_active":true,"version":1}`, `"fields":"required"`, 422},
		{http.MethodPost, categoriesPath, `{"code":"A","name":"` + strings.Repeat("a", maxCategoryBodyBytes) + `"}`, `body_too_large`, 413},
	}
	for _, c := range bad {
		f := &fakeCategories{}
		rec := serveCategories(t, admin, f, c.method, c.path, c.body)
		if rec.Code != c.status || !strings.Contains(rec.Body.String(), c.want) || f.calls != 0 {
			t.Errorf("%s %.60s = %d %s", c.method, c.body, rec.Code, rec.Body)
		}
	}
}

func TestCategoryErrorMapping(t *testing.T) {
	cases := []struct {
		err    error
		status int
		want   string
	}{
		{categories.ErrNotFound, 404, "not_found"},
		{categories.ErrCodeTaken, 409, `"code":"taken"`},
		{categories.ErrVersionConflict, 409, "version_conflict"},
		{categories.ErrInUse, 409, "in_use"},
		{categories.ErrLimit, 409, "limit_reached"},
		{categories.ErrBusy, 503, "busy"},
		{&categories.FieldsError{Fields: map[string]string{"fields": "removed"}}, 422, `"fields":"removed"`},
		{io.ErrUnexpectedEOF, 500, "internal"},
	}
	for _, c := range cases {
		rec := serveCategories(t, tenantGrants(authz.MasterdataManage), &fakeCategories{err: c.err},
			http.MethodPut, categoriesPath+"/"+companyID.String(), categoryPutOK)
		if rec.Code != c.status || !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("%v = %d %s", c.err, rec.Code, rec.Body)
		}
	}
}
