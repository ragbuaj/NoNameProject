package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/auth"
	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/organization"
	"github.com/ragbuaj/NoNameProject/backend/internal/storage"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

// fakeOrg records the last call and returns err (or a canned record).
type fakeOrg struct {
	err error
	// readErr is what Get* return; version is the current version of a read site.
	readErr error
	version int32

	gotCompanyID uuid.UUID
	gotVersion   int32
	gotCompany   organization.CompanyInput
	gotSite      organization.SiteInput
	gotDept      organization.DepartmentInput
}

var (
	companyID = uuid.MustParse("0190a000-0000-7000-8000-000000000001")
	siteID    = uuid.MustParse("0190a000-0000-7000-8000-000000000002")
	parentID  = uuid.MustParse("0190a000-0000-7000-8000-000000000003")
	stamp     = time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
)

func (f *fakeOrg) ListCompanies(context.Context, authz.Scoped) ([]organization.Company, error) {
	return []organization.Company{{ID: companyID, Code: "PT-A", Name: "PT A", IsActive: true, Version: 1, CreatedAt: stamp, UpdatedAt: stamp}}, f.err
}
func (f *fakeOrg) GetCompany(_ context.Context, _ authz.Scoped, id uuid.UUID) (organization.Company, error) {
	return organization.Company{ID: id, Code: "PT-A", Name: "PT A", Version: 1}, f.readErr
}
func (f *fakeOrg) CreateCompany(_ context.Context, in organization.CompanyInput) (organization.Company, error) {
	f.gotCompany = in
	return organization.Company{ID: companyID, Code: in.Code, Name: in.Name, IsActive: in.IsActive, Version: 1}, f.err
}
func (f *fakeOrg) UpdateCompany(_ context.Context, id uuid.UUID, v int32, in organization.CompanyInput) (organization.Company, error) {
	f.gotVersion, f.gotCompany = v, in
	return organization.Company{ID: id, Code: in.Code, Name: in.Name, Version: v + 1}, f.err
}
func (f *fakeOrg) DeleteCompany(context.Context, uuid.UUID) error { return f.err }

func (f *fakeOrg) ListSites(_ context.Context, _ authz.Scoped, c uuid.UUID) ([]organization.Site, error) {
	f.gotCompanyID = c
	return []organization.Site{
		{ID: parentID, CompanyID: c, Code: "KP", Name: "Kantor Pusat", Version: 1},
		{ID: siteID, CompanyID: c, ParentSiteID: &parentID, Code: "CB", Name: "Cabang", Version: 1},
	}, f.err
}
func (f *fakeOrg) GetSite(_ context.Context, _ authz.Scoped, id uuid.UUID) (organization.Site, error) {
	return organization.Site{ID: id, CompanyID: companyID, Version: f.version}, f.readErr
}
func (f *fakeOrg) CreateSite(_ context.Context, c uuid.UUID, in organization.SiteInput) (organization.Site, error) {
	f.gotCompanyID, f.gotSite = c, in
	return organization.Site{ID: siteID, CompanyID: c, ParentSiteID: in.ParentSiteID, Code: in.Code, Name: in.Name, Version: 1}, f.err
}
func (f *fakeOrg) UpdateSite(_ context.Context, id uuid.UUID, v int32, in organization.SiteInput) (organization.Site, error) {
	f.gotVersion, f.gotSite = v, in
	return organization.Site{ID: id, CompanyID: companyID, ParentSiteID: in.ParentSiteID, Version: v + 1}, f.err
}
func (f *fakeOrg) DeleteSite(context.Context, uuid.UUID) error { return f.err }
func (f *fakeOrg) SiteSubtree(_ context.Context, _ authz.Scoped, id uuid.UUID) ([]uuid.UUID, error) {
	return []uuid.UUID{id, siteID}, f.err
}

func (f *fakeOrg) ListDepartments(_ context.Context, _ authz.Scoped, c uuid.UUID) ([]organization.Department, error) {
	f.gotCompanyID = c
	return nil, f.err
}
func (f *fakeOrg) GetDepartment(_ context.Context, _ authz.Scoped, id uuid.UUID) (organization.Department, error) {
	return organization.Department{ID: id}, f.readErr
}
func (f *fakeOrg) CreateDepartment(_ context.Context, c uuid.UUID, in organization.DepartmentInput) (organization.Department, error) {
	f.gotCompanyID, f.gotDept = c, in
	return organization.Department{ID: siteID, CompanyID: c, Code: in.Code, Name: in.Name, Version: 1}, f.err
}
func (f *fakeOrg) UpdateDepartment(_ context.Context, id uuid.UUID, v int32, in organization.DepartmentInput) (organization.Department, error) {
	f.gotVersion, f.gotDept = v, in
	return organization.Department{ID: id, Version: v + 1}, f.err
}
func (f *fakeOrg) DeleteDepartment(context.Context, uuid.UUID) error { return f.err }

// serve sends one signed-in request through the real router.
func serve(t *testing.T, org Organization, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	quiet := slog.New(slog.DiscardHandler)
	authn := auth.Middleware(
		fixedVerifier{auth.Identity{Subject: "s", Tenant: tenant.MustParse("0b9f1a52-4a43-4a8e-9d55-2d1f2b2c9a01")}},
		fixedResolver{auth.User{ID: uuid.New()}},
		quiet,
	)
	h := NewRouter(fakePinger{}, authn, org, &fakeAccess{grants: tenantGrants(authz.OrgRead, authz.OrgManage)}, &fakeEmployees{}, &fakeCategories{}, &fakeLocations{}, &fakeVendors{}, &fakeTenantConfig{}, &fakeAssets{}, &fakeAttachments{}, &fakeMeters{}, &fakeImports{}, &fakeOnboarding{}, &fakeApprovals{}, &fakeWorkRequests{}, &fakeWorkOrders{}, &fakeJobTemplates{}, &fakePM{}, &fakeTransfers{}, &fakeDisposals{}, &fakeStocktakes{}, &fakeStock{}, storage.NewMemory(), "https://app.test", quiet)
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer x")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decode(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("body %q: %v", rec.Body.String(), err)
	}
	return got
}

func TestOrganizationRoutesRequireAuth(t *testing.T) {
	h := NewRouter(fakePinger{}, denyAll, &fakeOrg{}, &fakeAccess{}, &fakeEmployees{}, &fakeCategories{}, &fakeLocations{}, &fakeVendors{}, &fakeTenantConfig{}, &fakeAssets{}, &fakeAttachments{}, &fakeMeters{}, &fakeImports{}, &fakeOnboarding{}, &fakeApprovals{}, &fakeWorkRequests{}, &fakeWorkOrders{}, &fakeJobTemplates{}, &fakePM{}, &fakeTransfers{}, &fakeDisposals{}, &fakeStocktakes{}, &fakeStock{}, storage.NewMemory(), "https://app.test", slog.New(slog.DiscardHandler))
	for _, p := range []string{"/api/v1/companies", "/api/v1/sites?company_id=" + companyID.String(), "/api/v1/departments"} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, p, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("GET %s = %d, want 401", p, rec.Code)
		}
	}
}

func TestListSitesReturnsFlatTree(t *testing.T) {
	f := &fakeOrg{}
	rec := serve(t, f, http.MethodGet, "/api/v1/sites?company_id="+companyID.String(), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	if f.gotCompanyID != companyID {
		t.Fatalf("company = %v", f.gotCompanyID)
	}
	items := decode(t, rec)["items"].([]any)
	root, child := items[0].(map[string]any), items[1].(map[string]any)
	if root["parent_site_id"] != nil || child["parent_site_id"] != parentID.String() {
		t.Fatalf("items = %v", items)
	}
}

func TestEmptyListIsArray(t *testing.T) {
	rec := serve(t, &fakeOrg{}, http.MethodGet, "/api/v1/departments?company_id="+companyID.String(), "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Fatalf("got %d %s, want 200 with items []", rec.Code, rec.Body)
	}
}

func TestListNeedsCompanyID(t *testing.T) {
	for _, p := range []string{"/api/v1/sites", "/api/v1/departments?company_id=nope"} {
		rec := serve(t, &fakeOrg{}, http.MethodGet, p, "")
		if rec.Code != http.StatusBadRequest {
			t.Errorf("GET %s = %d, want 400", p, rec.Code)
		}
		if got := decode(t, rec); got["error"] != "invalid_request" {
			t.Errorf("GET %s body = %v", p, got)
		}
	}
}

func TestCreateCompanyDefaultsToActive(t *testing.T) {
	f := &fakeOrg{}
	rec := serve(t, f, http.MethodPost, "/api/v1/companies", `{"code":"PT-A","name":"PT Maju Jaya"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	if !f.gotCompany.IsActive || f.gotCompany.Code != "PT-A" || f.gotCompany.Name != "PT Maju Jaya" {
		t.Fatalf("input = %+v", f.gotCompany)
	}
}

func TestValidationErrors(t *testing.T) {
	tests := []struct {
		name, method, path, body string
		fields                   map[string]string
	}{
		{"missing fields", http.MethodPost, "/api/v1/companies", `{}`,
			map[string]string{"code": "required", "name": "required"}},
		{"bad code and long name", http.MethodPost, "/api/v1/companies", `{"code":"a b","name":"` + strings.Repeat("x", 201) + `"}`,
			map[string]string{"code": "invalid_format", "name": "too_long"}},
		{"blank name", http.MethodPost, "/api/v1/companies", `{"code":"A","name":"   "}`,
			map[string]string{"name": "required"}},
		{"control character", http.MethodPost, "/api/v1/departments", `{"company_id":"` + companyID.String() + `","code":"IT","name":"I\u0007T"}`,
			map[string]string{"name": "invalid_characters"}},
		{"version on create", http.MethodPost, "/api/v1/companies", `{"code":"A","name":"A","version":3}`,
			map[string]string{"version": "not_allowed"}},
		{"site needs company", http.MethodPost, "/api/v1/sites", `{"code":"A","name":"A"}`,
			map[string]string{"company_id": "required"}},
		{"update needs version", http.MethodPut, "/api/v1/companies/" + companyID.String(), `{"code":"A","name":"A"}`,
			map[string]string{"version": "required"}},
		{"site company is fixed", http.MethodPut, "/api/v1/sites/" + siteID.String(), `{"company_id":"` + companyID.String() + `","parent_site_id":null,"code":"A","name":"A","is_active":true,"version":1}`,
			map[string]string{"company_id": "not_allowed"}},
		// PUT replaces the record: leaving a field out must not move the
		// site to the root or re-activate it.
		{"site update needs parent and active", http.MethodPut, "/api/v1/sites/" + siteID.String(), `{"code":"A","name":"A","version":1}`,
			map[string]string{"parent_site_id": "required", "is_active": "required"}},
		{"department update needs active", http.MethodPut, "/api/v1/departments/" + siteID.String(), `{"code":"A","name":"A","version":1}`,
			map[string]string{"is_active": "required"}},
		{"nil parent id", http.MethodPost, "/api/v1/sites", `{"company_id":"` + companyID.String() + `","parent_site_id":"00000000-0000-0000-0000-000000000000","code":"A","name":"A"}`,
			map[string]string{"parent_site_id": "invalid"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := serve(t, &fakeOrg{}, tt.method, tt.path, tt.body)
			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want 422: %s", rec.Code, rec.Body)
			}
			got := decode(t, rec)
			if got["error"] != "validation_failed" {
				t.Fatalf("error = %v", got["error"])
			}
			fields := got["fields"].(map[string]any)
			for k, v := range tt.fields {
				if fields[k] != v {
					t.Errorf("fields[%s] = %v, want %s (all: %v)", k, fields[k], v, fields)
				}
			}
		})
	}
}

func TestMalformedBodies(t *testing.T) {
	tests := []struct {
		name, body string
		status     int
		code       string
	}{
		{"not json", `{`, 400, "invalid_json"},
		{"unknown field", `{"code":"A","name":"A","tenant_id":"x"}`, 400, "invalid_json"},
		{"two objects", `{"code":"A","name":"A"}{}`, 400, "invalid_json"},
		{"wrong type", `{"code":1,"name":"A"}`, 400, "invalid_json"},
		{"too large", `{"code":"A","name":"` + strings.Repeat("x", maxBodyBytes) + `"}`, 413, "body_too_large"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := serve(t, &fakeOrg{}, http.MethodPost, "/api/v1/companies", tt.body)
			if rec.Code != tt.status || decode(t, rec)["error"] != tt.code {
				t.Fatalf("got %d %s, want %d %s", rec.Code, rec.Body, tt.status, tt.code)
			}
		})
	}
}

func TestStoreErrorsMapToStatus(t *testing.T) {
	upd := `{"parent_site_id":"` + parentID.String() + `","code":"A","name":"A","is_active":true,"version":2}`
	tests := []struct {
		err    error
		status int
		code   string
		field  string
	}{
		{organization.ErrNotFound, 404, "not_found", ""},
		{organization.ErrVersionConflict, 409, "version_conflict", ""},
		{organization.ErrCodeTaken, 409, "code_taken", "code"},
		{organization.ErrCycle, 422, "validation_failed", "parent_site_id"},
		{organization.ErrInvalidParent, 422, "validation_failed", "parent_site_id"},
		{organization.ErrInUse, 409, "in_use", ""},
		{organization.ErrBusy, 503, "busy", ""},
		{errors.New("database exploded: secret detail"), 500, "internal", ""},
	}
	for _, tt := range tests {
		t.Run(tt.code+"/"+tt.err.Error(), func(t *testing.T) {
			rec := serve(t, &fakeOrg{err: tt.err, version: 2}, http.MethodPut, "/api/v1/sites/"+siteID.String(), upd)
			if rec.Code != tt.status {
				t.Fatalf("status = %d, want %d", rec.Code, tt.status)
			}
			if strings.Contains(rec.Body.String(), "secret") {
				t.Fatalf("internal error text leaked: %s", rec.Body)
			}
			got := decode(t, rec)
			if got["error"] != tt.code {
				t.Fatalf("error = %v, want %s", got["error"], tt.code)
			}
			if tt.field != "" {
				if _, ok := got["fields"].(map[string]any)[tt.field]; !ok {
					t.Fatalf("fields = %v, want %s", got["fields"], tt.field)
				}
			}
		})
	}
}

func TestWrappedBusyIsRetryable(t *testing.T) {
	err := fmt.Errorf("organization: update site: %w", organization.ErrBusy)
	rec := serve(t, &fakeOrg{err: err}, http.MethodDelete, "/api/v1/sites/"+siteID.String(), "")
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("got %d Retry-After=%q, want 503 with Retry-After", rec.Code, rec.Header().Get("Retry-After"))
	}
}

func TestMissingCompanyIsFieldError(t *testing.T) {
	rec := serve(t, &fakeOrg{err: organization.ErrCompanyNotFound}, http.MethodPost, "/api/v1/sites",
		`{"company_id":"`+companyID.String()+`","code":"A","name":"A"}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d", rec.Code)
	}
	if f := decode(t, rec)["fields"].(map[string]any); f["company_id"] != "not_found" {
		t.Fatalf("fields = %v", f)
	}
}

func TestUpdateSiteMovesUnderParent(t *testing.T) {
	f := &fakeOrg{version: 2}
	rec := serve(t, f, http.MethodPut, "/api/v1/sites/"+siteID.String(),
		`{"parent_site_id":"`+parentID.String()+`","code":"CB","name":"Cabang","is_active":true,"version":2}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	if f.gotSite.ParentSiteID == nil || *f.gotSite.ParentSiteID != parentID {
		t.Fatalf("parent = %v, want %v", f.gotSite.ParentSiteID, parentID)
	}
}

func TestUpdateSitePassesVersionAndParent(t *testing.T) {
	f := &fakeOrg{version: 4}
	rec := serve(t, f, http.MethodPut, "/api/v1/sites/"+siteID.String(),
		`{"parent_site_id":null,"code":"CB","name":"Cabang","is_active":false,"version":4}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	if f.gotVersion != 4 || f.gotSite.ParentSiteID != nil || f.gotSite.IsActive {
		t.Fatalf("version %d input %+v", f.gotVersion, f.gotSite)
	}
}

func TestBadPathIDIsNotFound(t *testing.T) {
	for _, p := range []string{"/api/v1/companies/not-a-uuid", "/api/v1/sites/00000000-0000-0000-0000-000000000000/subtree"} {
		if rec := serve(t, &fakeOrg{}, http.MethodGet, p, ""); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", p, rec.Code)
		}
	}
}

func TestDeleteAndSubtree(t *testing.T) {
	if rec := serve(t, &fakeOrg{}, http.MethodDelete, "/api/v1/departments/"+siteID.String(), ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete = %d", rec.Code)
	}
	rec := serve(t, &fakeOrg{}, http.MethodGet, "/api/v1/sites/"+parentID.String()+"/subtree", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("subtree = %d", rec.Code)
	}
	if ids := decode(t, rec)["site_ids"].([]any); len(ids) != 2 || ids[0] != parentID.String() {
		t.Fatalf("site_ids = %v", ids)
	}
}

// Writes that change what grants reach drop the cached grants; failed ones
// leave the cache alone.
func TestSiteWritesInvalidateGrants(t *testing.T) {
	quiet := slog.New(slog.DiscardHandler)
	authn := auth.Middleware(
		fixedVerifier{auth.Identity{Subject: "s", Tenant: tenant.MustParse("0b9f1a52-4a43-4a8e-9d55-2d1f2b2c9a01")}},
		fixedResolver{auth.User{ID: uuid.New()}},
		quiet,
	)
	for _, c := range []struct {
		err  error
		want int
	}{{nil, 1}, {organization.ErrInUse, 0}} {
		acc := &fakeAccess{grants: tenantGrants(authz.OrgRead, authz.OrgManage)}
		h := NewRouter(fakePinger{}, authn, &fakeOrg{err: c.err}, acc, &fakeEmployees{}, &fakeCategories{}, &fakeLocations{}, &fakeVendors{}, &fakeTenantConfig{}, &fakeAssets{}, &fakeAttachments{}, &fakeMeters{}, &fakeImports{}, &fakeOnboarding{}, &fakeApprovals{}, &fakeWorkRequests{}, &fakeWorkOrders{}, &fakeJobTemplates{}, &fakePM{}, &fakeTransfers{}, &fakeDisposals{}, &fakeStocktakes{}, &fakeStock{}, storage.NewMemory(), "https://app.test", quiet)
		req := httptest.NewRequestWithContext(t.Context(), http.MethodDelete, "/api/v1/sites/"+uuid.NewString(), nil)
		req.Header.Set("Authorization", "Bearer x")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if acc.invalidated != c.want {
			t.Errorf("err %v: %d %s, invalidated %d, want %d", c.err, rec.Code, rec.Body, acc.invalidated, c.want)
		}
	}
}
