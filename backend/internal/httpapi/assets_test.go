package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/auth"
	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/assets"
	"github.com/ragbuaj/NoNameProject/backend/internal/storage"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

type fakeAssets struct {
	err        error
	calls      int
	got        assets.Input
	gotVersion int32
	gotParent  uuid.UUID
	gotStatus  string
	filter     assets.Filter
	items      []assets.Asset
	truncated  bool
}

var (
	assetID    = uuid.MustParse("0b9f1a52-4a43-4a8e-9d55-2d1f2b2c9a77")
	deptID     = uuid.MustParse("0b9f1a52-4a43-4a8e-9d55-2d1f2b2c9a78")
	storedCost = "1500000.50"
)

func storedAsset() assets.Asset {
	return assets.Asset{
		ID: assetID, Code: "HQ-IT-0001", Name: "Laptop", CategoryID: companyID, CategoryCode: "IT", CategoryName: "TI",
		CompanyID: companyID, SiteID: siteID, SiteCode: "HQ", SiteName: "Pusat", LocationID: companyID,
		LocationName: "Gudang", DepartmentID: deptID, DepartmentName: "IT", Status: assets.StatusActive,
		Cost: &storedCost, Version: 2,
	}
}

func (f *fakeAssets) List(_ context.Context, _ authz.Scoped, filter assets.Filter) (assets.Page, error) {
	f.calls++
	f.filter = filter
	return assets.Page{Items: []assets.Asset{storedAsset()}, Total: 1}, f.err
}
func (f *fakeAssets) Export(_ context.Context, _ authz.Scoped, filter assets.Filter) ([]assets.Asset, bool, error) {
	f.calls++
	f.filter = filter
	return f.items, f.truncated, f.err
}
func (f *fakeAssets) Get(context.Context, authz.Scoped, uuid.UUID) (assets.Asset, error) {
	f.calls++
	return storedAsset(), f.err
}
func (f *fakeAssets) ListEvents(context.Context, authz.Scoped, uuid.UUID, uuid.UUID, int) (assets.EventPage, error) {
	f.calls++
	return assets.EventPage{Items: []assets.Event{{ID: assetID, Type: "CREATED", Data: json.RawMessage(`{}`)}}}, f.err
}
func (f *fakeAssets) Create(_ context.Context, _ uuid.UUID, in assets.Input) (assets.Asset, error) {
	f.calls++
	f.got = in
	return storedAsset(), f.err
}
func (f *fakeAssets) Update(_ context.Context, _, _ uuid.UUID, v int32, in assets.Input) (assets.Asset, error) {
	f.calls++
	f.got, f.gotVersion = in, v
	return storedAsset(), f.err
}
func (f *fakeAssets) Install(_ context.Context, _, _ uuid.UUID, v int32, parent uuid.UUID) (assets.Asset, error) {
	f.calls++
	f.gotVersion, f.gotParent = v, parent
	return storedAsset(), f.err
}
func (f *fakeAssets) Remove(_ context.Context, _, _ uuid.UUID, v int32, status string) (assets.Asset, error) {
	f.calls++
	f.gotVersion, f.gotStatus = v, status
	return storedAsset(), f.err
}

func serveAssets(t *testing.T, g authz.Grants, f *fakeAssets, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	quiet := slog.New(slog.DiscardHandler)
	authn := auth.Middleware(
		fixedVerifier{auth.Identity{Subject: "s", Tenant: tenant.MustParse("0b9f1a52-4a43-4a8e-9d55-2d1f2b2c9a01")}},
		fixedResolver{auth.User{ID: actorID}},
		quiet,
	)
	h := NewRouter(fakePinger{}, authn, &fakeOrg{}, &fakeAccess{grants: g}, &fakeEmployees{}, &fakeCategories{}, &fakeLocations{}, &fakeVendors{}, &fakeTenantConfig{}, f, &fakeAttachments{}, &fakeMeters{}, &fakeImports{}, &fakeOnboarding{}, &fakeApprovals{}, &fakeWorkRequests{}, &fakeWorkOrders{}, &fakeJobTemplates{}, &fakePM{}, &fakeTransfers{}, &fakeDisposals{}, &fakeStocktakes{}, &fakeStock{}, storage.NewMemory(), "https://app.test", quiet)
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer x")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

const (
	assetsPath = "/api/v1/assets"
	assetPost  = `{"name":"Laptop","category_id":"` + "0b9f1a52-4a43-4a8e-9d55-2d1f2b2c9a01" + `","location_id":"0b9f1a52-4a43-4a8e-9d55-2d1f2b2c9a02","department_id":"0b9f1a52-4a43-4a8e-9d55-2d1f2b2c9a78"}`
	assetPut   = `{"name":"Laptop","location_id":"0b9f1a52-4a43-4a8e-9d55-2d1f2b2c9a02","department_id":"0b9f1a52-4a43-4a8e-9d55-2d1f2b2c9a78",` +
		`"custodian_employee_id":null,"supplier_vendor_id":null,"service_vendor_id":null,"condition_id":null,` +
		`"status":"AKTIF","is_tool":false,"acquired_at":null,"custom_fields":{},"version":2}`
)

// Reading needs asset.read, writing asset.manage; neither implies the other.
func TestAssetPermissions(t *testing.T) {
	one := assetsPath + "/" + assetID.String()
	reads := []struct{ method, path, body string }{
		{http.MethodGet, assetsPath, ""},
		{http.MethodGet, assetsPath + "/export", ""},
		{http.MethodGet, one, ""},
		{http.MethodGet, one + "/events", ""},
	}
	writes := []struct{ method, path, body string }{
		{http.MethodPost, assetsPath, assetPost},
		{http.MethodPut, one, assetPut},
		{http.MethodPost, one + "/install", `{"parent_asset_id":"` + companyID.String() + `","version":2}`},
		{http.MethodPost, one + "/remove", `{"version":2}`},
	}
	for _, r := range reads {
		f := &fakeAssets{}
		if rec := serveAssets(t, tenantGrants(authz.AssetManage), f, r.method, r.path, r.body); rec.Code != http.StatusForbidden || f.calls != 0 {
			t.Errorf("%s %s with asset.manage only = %d (store calls %d), want 403", r.method, r.path, rec.Code, f.calls)
		}
		if rec := serveAssets(t, tenantGrants(authz.AssetRead), &fakeAssets{}, r.method, r.path, r.body); rec.Code != http.StatusOK {
			t.Errorf("%s %s with asset.read = %d, want 200: %s", r.method, r.path, rec.Code, rec.Body)
		}
	}
	for _, w := range writes {
		f := &fakeAssets{}
		if rec := serveAssets(t, tenantGrants(authz.AssetRead), f, w.method, w.path, w.body); rec.Code != http.StatusForbidden || f.calls != 0 {
			t.Errorf("%s %s with asset.read only = %d (store calls %d), want 403", w.method, w.path, rec.Code, f.calls)
		}
		if rec := serveAssets(t, tenantGrants(authz.AssetManage), &fakeAssets{}, w.method, w.path, w.body); rec.Code >= 400 {
			t.Errorf("%s %s with asset.manage = %d, want success: %s", w.method, w.path, rec.Code, rec.Body)
		}
	}
}

// The cost is sensitive (spec 3.9, layer 4): left out entirely, not null,
// for callers without asset.cost.read.
func TestAssetCostIsHiddenWithoutPermission(t *testing.T) {
	one := assetsPath + "/" + assetID.String()
	for _, path := range []string{assetsPath, one} {
		body := serveAssets(t, tenantGrants(authz.AssetRead), &fakeAssets{}, http.MethodGet, path, "").Body.String()
		if strings.Contains(body, "acquisition_cost") || strings.Contains(body, storedCost) {
			t.Errorf("GET %s without asset.cost.read shows the cost: %s", path, body)
		}
		body = serveAssets(t, tenantGrants(authz.AssetRead, authz.AssetCostRead), &fakeAssets{}, http.MethodGet, path, "").Body.String()
		if !strings.Contains(body, `"acquisition_cost":"1500000.50"`) {
			t.Errorf("GET %s with asset.cost.read hides the cost: %s", path, body)
		}
	}
}

func TestAssetCreateBody(t *testing.T) {
	tests := []struct {
		name, body string
		want       int
		field      string
	}{
		{"ok", assetPost, http.StatusCreated, ""},
		{"no name", `{"category_id":"0b9f1a52-4a43-4a8e-9d55-2d1f2b2c9a01","location_id":"0b9f1a52-4a43-4a8e-9d55-2d1f2b2c9a02","department_id":"0b9f1a52-4a43-4a8e-9d55-2d1f2b2c9a78"}`, http.StatusUnprocessableEntity, "name"},
		{"no category", `{"name":"x","location_id":"0b9f1a52-4a43-4a8e-9d55-2d1f2b2c9a02","department_id":"0b9f1a52-4a43-4a8e-9d55-2d1f2b2c9a78"}`, http.StatusUnprocessableEntity, "category_id"},
		{"bad cost", strings.Replace(assetPost, `"name"`, `"acquisition_cost":"1e3","name"`, 1), http.StatusUnprocessableEntity, "acquisition_cost"},
		{"negative cost", strings.Replace(assetPost, `"name"`, `"acquisition_cost":"-5","name"`, 1), http.StatusUnprocessableEntity, "acquisition_cost"},
		{"bad date", strings.Replace(assetPost, `"name"`, `"acquired_at":"2026-02-30","name"`, 1), http.StatusUnprocessableEntity, "acquired_at"},
		{"bad status", strings.Replace(assetPost, `"name"`, `"status":"BASI","name"`, 1), http.StatusUnprocessableEntity, "status"},
		{"version on create", strings.Replace(assetPost, `"name"`, `"version":1,"name"`, 1), http.StatusUnprocessableEntity, "version"},
		{"unknown field", strings.Replace(assetPost, `"name"`, `"asset_code":"X-1","name"`, 1), http.StatusBadRequest, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeAssets{}
			rec := serveAssets(t, tenantGrants(authz.AssetManage), f, http.MethodPost, assetsPath, tt.body)
			if rec.Code != tt.want {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tt.want, rec.Body)
			}
			if tt.field != "" && !strings.Contains(rec.Body.String(), `"`+tt.field+`"`) {
				t.Errorf("body %s does not name %s", rec.Body, tt.field)
			}
			if tt.want != http.StatusCreated && f.calls != 0 {
				t.Error("an invalid request reached the store")
			}
		})
	}
}

// A PUT must say everything it means: leaving a field out cannot clear it,
// and the category and parent are not editable.
func TestAssetUpdateBody(t *testing.T) {
	one := assetsPath + "/" + assetID.String()
	tests := []struct{ name, body, field string }{
		{"no version", strings.Replace(assetPut, `,"version":2`, "", 1), "version"},
		{"no custodian", strings.Replace(assetPut, `"custodian_employee_id":null,`, "", 1), "custodian_employee_id"},
		{"no custom fields", strings.Replace(assetPut, `"custom_fields":{},`, "", 1), "custom_fields"},
		{"no status", strings.Replace(assetPut, `"status":"AKTIF",`, "", 1), "status"},
		{"category", strings.Replace(assetPut, `"name"`, `"category_id":"`+companyID.String()+`","name"`, 1), "category_id"},
		{"parent", strings.Replace(assetPut, `"name"`, `"parent_asset_id":"`+companyID.String()+`","name"`, 1), "parent_asset_id"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeAssets{}
			rec := serveAssets(t, tenantGrants(authz.AssetManage), f, http.MethodPut, one, tt.body)
			if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `"`+tt.field+`"`) || f.calls != 0 {
				t.Errorf("= %d %s (store calls %d), want 422 naming %s", rec.Code, rec.Body, f.calls, tt.field)
			}
		})
	}

	// The cost is optional on PUT: left out means kept, sent (even null) means set.
	f := &fakeAssets{}
	if rec := serveAssets(t, tenantGrants(authz.AssetManage), f, http.MethodPut, one, assetPut); rec.Code != http.StatusOK || f.got.CostSet || f.gotVersion != 2 {
		t.Errorf("PUT without cost = %d, CostSet %v, version %d", rec.Code, f.got.CostSet, f.gotVersion)
	}
	f = &fakeAssets{}
	withCost := strings.Replace(assetPut, `"name"`, `"acquisition_cost":"10.5","name"`, 1)
	if rec := serveAssets(t, tenantGrants(authz.AssetManage), f, http.MethodPut, one, withCost); rec.Code != http.StatusOK || !f.got.CostSet || f.got.Cost == nil || *f.got.Cost != "10.5" {
		t.Errorf("PUT with cost = %d, got %+v", rec.Code, f.got)
	}
}

func TestAssetListQuery(t *testing.T) {
	bad := []string{"sort=cost", "sort=owner", "order=sideways", "status=BASI", "limit=0", "limit=101", "offset=-1",
		"offset=100001", "category_id=abc", "is_tool=maybe", "roots=maybe", "q=%00",
		"roots=true&parent_id=" + companyID.String()}
	for _, q := range bad {
		f := &fakeAssets{}
		if rec := serveAssets(t, tenantGrants(authz.AssetRead), f, http.MethodGet, assetsPath+"?"+q, ""); rec.Code != http.StatusBadRequest || f.calls != 0 {
			t.Errorf("?%s = %d (store calls %d), want 400", q, rec.Code, f.calls)
		}
	}

	f := &fakeAssets{}
	q := "?q=laptop&status=AKTIF&sort=cost&order=desc&limit=10&offset=20&is_tool=true&roots=true&category_id=" + companyID.String()
	if rec := serveAssets(t, tenantGrants(authz.AssetRead, authz.AssetCostRead), f, http.MethodGet, assetsPath+q, ""); rec.Code != http.StatusOK {
		t.Fatalf("valid query = %d: %s", rec.Code, rec.Body)
	}
	got := f.filter
	if got.Query != "laptop" || got.Status != "AKTIF" || got.Sort != "cost" || !got.Desc || got.Limit != 10 || got.Offset != 20 ||
		got.IsTool == nil || !*got.IsTool || !got.RootsOnly || got.CategoryID != companyID {
		t.Errorf("filter = %+v", got)
	}
}

// Whatever the names say, a cell never starts a formula in a spreadsheet.
func TestAssetExportEscapesFormulas(t *testing.T) {
	evil := storedAsset()
	evil.Name = `=HYPERLINK("http://evil.test","klik")`
	evil.CustodianName = "+cmd|' /C calc'!A0"
	evil.LocationName = "@SUM(1+1)"
	evil.SupplierName = "-2+3"
	evil.DepartmentName = "\t=1+1"
	f := &fakeAssets{items: []assets.Asset{evil}, truncated: true}
	rec := serveAssets(t, tenantGrants(authz.AssetRead, authz.AssetCostRead), f, http.MethodGet, assetsPath+"/export?q=x", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("export = %d: %s", rec.Code, rec.Body)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/csv") {
		t.Errorf("Content-Type = %q", ct)
	}
	if rec.Header().Get("X-Export-Truncated") != "true" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("headers = %v", rec.Header())
	}
	body := strings.TrimPrefix(rec.Body.String(), "\xEF\xBB\xBF")
	for _, raw := range []string{`=HYPERLINK`, `+cmd`, `@SUM`, `-2+3`, "\t=1+1"} {
		for _, line := range strings.Split(body, "\n") {
			for _, cell := range strings.Split(line, ",") {
				if strings.HasPrefix(strings.Trim(cell, `"`), raw) {
					t.Errorf("a cell starts with %q: %s", raw, line)
				}
			}
		}
	}
	if !strings.Contains(body, `'=HYPERLINK`) || !strings.Contains(body, "Nilai perolehan") || !strings.Contains(body, storedCost) {
		t.Errorf("export is missing the escaped cell or the cost: %s", body)
	}

	// Without the cost permission the column does not exist at all.
	rec = serveAssets(t, tenantGrants(authz.AssetRead), &fakeAssets{items: []assets.Asset{storedAsset()}}, http.MethodGet, assetsPath+"/export", "")
	if strings.Contains(rec.Body.String(), "Nilai perolehan") || strings.Contains(rec.Body.String(), storedCost) {
		t.Errorf("export without asset.cost.read shows the cost: %s", rec.Body)
	}
}

func TestCSVSafe(t *testing.T) {
	for in, want := range map[string]string{
		"": "", "Laptop": "Laptop", "=1+1": "'=1+1", "+1": "'+1", "-1": "'-1", "@x": "'@x",
		"\tx": "'\tx", "\rx": "'\rx", "a=b": "a=b", "1.5": "1.5",
	} {
		if got := csvSafe(in); got != want {
			t.Errorf("csvSafe(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAssetErrorsMap(t *testing.T) {
	one := assetsPath + "/" + assetID.String()
	tests := []struct {
		err  error
		want int
		code string
	}{
		{assets.ErrNotFound, http.StatusNotFound, "not_found"},
		{assets.ErrForbidden, http.StatusForbidden, "forbidden"},
		{assets.ErrVersionConflict, http.StatusConflict, "version_conflict"},
		{assets.ErrLocked, http.StatusConflict, "locked"},
		{assets.ErrCodeTaken, http.StatusConflict, "code_taken"},
		{assets.ErrAlreadyInstalled, http.StatusConflict, "already_installed"},
		{assets.ErrNotInstalled, http.StatusConflict, "not_installed"},
		{assets.ErrBusy, http.StatusServiceUnavailable, "busy"},
		{&assets.FieldsError{Fields: map[string]string{"location_id": "inactive"}}, http.StatusUnprocessableEntity, "location_id"},
		{errors.New("boom"), http.StatusInternalServerError, "internal"},
	}
	for _, tt := range tests {
		rec := serveAssets(t, tenantGrants(authz.AssetManage), &fakeAssets{err: tt.err}, http.MethodPut, one, assetPut)
		if rec.Code != tt.want || !strings.Contains(rec.Body.String(), tt.code) {
			t.Errorf("%v = %d %s, want %d with %q", tt.err, rec.Code, rec.Body, tt.want, tt.code)
		}
		if strings.Contains(rec.Body.String(), "boom") {
			t.Error("an internal error text reached the client")
		}
	}
}

func TestAssetInstallAndRemoveBodies(t *testing.T) {
	one := assetsPath + "/" + assetID.String()
	g := tenantGrants(authz.AssetManage)
	for path, body := range map[string]string{
		one + "/install": `{"version":2}`,
		one + "/remove":  `{}`,
	} {
		if rec := serveAssets(t, g, &fakeAssets{}, http.MethodPost, path, body); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("POST %s %s = %d, want 422", path, body, rec.Code)
		}
	}
	if rec := serveAssets(t, g, &fakeAssets{}, http.MethodPost, one+"/remove", `{"version":2,"status":"HILANG"}`); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("remove with a reserved status = %d, want 422", rec.Code)
	}
	f := &fakeAssets{}
	if rec := serveAssets(t, g, f, http.MethodPost, one+"/remove", `{"version":4,"status":"DALAM_PERBAIKAN"}`); rec.Code != http.StatusOK || f.gotVersion != 4 || f.gotStatus != assets.StatusRepair {
		t.Errorf("remove = %d, version %d, status %q", rec.Code, f.gotVersion, f.gotStatus)
	}
	f = &fakeAssets{}
	if rec := serveAssets(t, g, f, http.MethodPost, one+"/install", `{"version":4,"parent_asset_id":"`+companyID.String()+`"}`); rec.Code != http.StatusOK || f.gotParent != companyID {
		t.Errorf("install = %d, parent %s", rec.Code, f.gotParent)
	}
}
