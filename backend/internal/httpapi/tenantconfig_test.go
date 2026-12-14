package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/auth"
	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/tenantconfig"
	"github.com/ragbuaj/NoNameProject/backend/internal/storage"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

type fakeTenantConfig struct {
	err        error
	calls      int
	gotFormat  tenantconfig.Format
	gotVersion int32
	gotCond    tenantconfig.ConditionInput
	gotFailure tenantconfig.FailureCodeInput
	gotFilter  tenantconfig.FailureCodeFilter
}

var (
	storedCondition = tenantconfig.Condition{ID: companyID, Code: "BAIK", Name: "Baik", IsActive: true, Version: 1}
	storedFailure   = tenantconfig.FailureCode{ID: companyID, Kind: tenantconfig.KindSymptom, Code: "G01", Name: "Mati total", IsActive: true, Version: 1}
)

func (f *fakeTenantConfig) GetAssetCodeFormat(context.Context) (tenantconfig.FormatConfig, error) {
	f.calls++
	return tenantconfig.FormatConfig{Format: tenantconfig.DefaultAssetFormat()}, f.err
}
func (f *fakeTenantConfig) PutAssetCodeFormat(_ context.Context, v int32, fm tenantconfig.Format) (tenantconfig.FormatConfig, error) {
	f.calls++
	f.gotVersion, f.gotFormat = v, fm
	return tenantconfig.FormatConfig{Format: fm, Version: v + 1, Configured: true}, f.err
}
func (f *fakeTenantConfig) ListConditions(context.Context, *bool) ([]tenantconfig.Condition, error) {
	f.calls++
	return []tenantconfig.Condition{storedCondition}, f.err
}
func (f *fakeTenantConfig) GetCondition(context.Context, uuid.UUID) (tenantconfig.Condition, error) {
	f.calls++
	return storedCondition, f.err
}
func (f *fakeTenantConfig) CreateCondition(_ context.Context, in tenantconfig.ConditionInput) (tenantconfig.Condition, error) {
	f.calls++
	f.gotCond = in
	return storedCondition, f.err
}
func (f *fakeTenantConfig) UpdateCondition(_ context.Context, _ uuid.UUID, v int32, in tenantconfig.ConditionInput) (tenantconfig.Condition, error) {
	f.calls++
	f.gotCond, f.gotVersion = in, v
	return storedCondition, f.err
}
func (f *fakeTenantConfig) DeleteCondition(context.Context, uuid.UUID) error {
	f.calls++
	return f.err
}
func (f *fakeTenantConfig) ListFailureCodes(_ context.Context, fl tenantconfig.FailureCodeFilter) ([]tenantconfig.FailureCode, error) {
	f.calls++
	f.gotFilter = fl
	return []tenantconfig.FailureCode{storedFailure}, f.err
}
func (f *fakeTenantConfig) GetFailureCode(context.Context, uuid.UUID) (tenantconfig.FailureCode, error) {
	f.calls++
	return storedFailure, f.err
}
func (f *fakeTenantConfig) CreateFailureCode(_ context.Context, in tenantconfig.FailureCodeInput) (tenantconfig.FailureCode, error) {
	f.calls++
	f.gotFailure = in
	return storedFailure, f.err
}
func (f *fakeTenantConfig) UpdateFailureCode(_ context.Context, _ uuid.UUID, v int32, in tenantconfig.FailureCodeInput) (tenantconfig.FailureCode, error) {
	f.calls++
	f.gotFailure, f.gotVersion = in, v
	return storedFailure, f.err
}
func (f *fakeTenantConfig) DeleteFailureCode(context.Context, uuid.UUID) error {
	f.calls++
	return f.err
}

func serveConfig(t *testing.T, g authz.Grants, f *fakeTenantConfig, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	quiet := slog.New(slog.DiscardHandler)
	authn := auth.Middleware(
		fixedVerifier{auth.Identity{Subject: "s", Tenant: tenant.MustParse("0b9f1a52-4a43-4a8e-9d55-2d1f2b2c9a01")}},
		fixedResolver{auth.User{ID: actorID}},
		quiet,
	)
	h := NewRouter(fakePinger{}, authn, &fakeOrg{}, &fakeAccess{grants: g}, &fakeEmployees{}, &fakeCategories{}, &fakeLocations{}, &fakeVendors{}, f, &fakeAssets{}, &fakeAttachments{}, &fakeMeters{}, &fakeImports{}, &fakeOnboarding{}, &fakeApprovals{}, &fakeWorkRequests{}, &fakeWorkOrders{}, &fakeJobTemplates{}, &fakePM{}, &fakeTransfers{}, &fakeDisposals{}, &fakeStocktakes{}, &fakeStock{}, storage.NewMemory(), "https://app.test", quiet)
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer x")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

var errBoom = errors.New("boom: secret detail")

const (
	formatPath    = "/api/v1/asset-code-format"
	conditionPath = "/api/v1/asset-conditions"
	failurePath   = "/api/v1/failure-codes"
)

// Readers are the jobs that use the setting; only tenant.settings.manage
// over the whole tenant changes it.
func TestTenantConfigPermissions(t *testing.T) {
	siteOnly := func(p authz.Permission) authz.Grants {
		return authz.NewGrants([]authz.Grant{{Permission: p, DataScope: authz.DataScopeAll,
			Scope: authz.Scope{Type: authz.ScopeSite, CompanyID: companyID, SiteID: siteID, DepartmentMode: authz.DeptFollowEmployee}, Sites: []uuid.UUID{siteID}}})
	}
	id := "/" + companyID.String()
	reads := []struct {
		path string
		ok   []authz.Permission
	}{
		{formatPath, []authz.Permission{authz.AssetRead, authz.AssetManage, authz.TenantSettingsManage}},
		{conditionPath, []authz.Permission{authz.AssetRead, authz.WORead, authz.DamageReportCreate, authz.TenantSettingsManage}},
		{conditionPath + id, []authz.Permission{authz.AssetRead, authz.TenantSettingsManage}},
		{failurePath, []authz.Permission{authz.DamageReportCreate, authz.WOExecute, authz.TenantSettingsManage}},
		{failurePath + id, []authz.Permission{authz.WORead, authz.TenantSettingsManage}},
	}
	for _, rd := range reads {
		for _, p := range rd.ok {
			if rec := serveConfig(t, siteOnly(p), &fakeTenantConfig{}, http.MethodGet, rd.path, ""); rec.Code != http.StatusOK {
				t.Errorf("GET %s with %s = %d, want 200", rd.path, p, rec.Code)
			}
		}
		for _, p := range []authz.Permission{authz.StockMove, authz.OrgRead} {
			if rec := serveConfig(t, siteOnly(p), &fakeTenantConfig{}, http.MethodGet, rd.path, ""); rec.Code != http.StatusForbidden {
				t.Errorf("GET %s with %s = %d, want 403", rd.path, p, rec.Code)
			}
		}
	}
	writes := []struct{ method, path, body string }{
		{http.MethodPut, formatPath, `{"format":"{SITE}-{NO}","no_width":4,"version":0}`},
		{http.MethodPost, formatPath + "/preview", `{"format":"{SITE}-{NO}","no_width":4}`},
		{http.MethodPost, conditionPath, `{"code":"BAIK","name":"Baik","severity":0}`},
		{http.MethodPut, conditionPath + id, `{"name":"Baik","severity":0,"is_active":true,"version":1}`},
		{http.MethodDelete, conditionPath + id, ""},
		{http.MethodPost, failurePath, `{"kind":"SYMPTOM","code":"G01","name":"Mati total"}`},
		{http.MethodPut, failurePath + id, `{"code":"G01","name":"Mati total","is_active":true,"version":1}`},
		{http.MethodDelete, failurePath + id, ""},
	}
	for _, w := range writes {
		f := &fakeTenantConfig{}
		// Held at one site, or another permission tenant-wide: refused.
		for _, g := range []authz.Grants{siteOnly(authz.TenantSettingsManage), tenantGrants(authz.MasterdataManage, authz.AssetManage)} {
			if rec := serveConfig(t, g, f, w.method, w.path, w.body); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s without tenant-wide settings = %d, want 403", w.method, w.path, rec.Code)
			}
		}
		if f.calls != 0 {
			t.Errorf("%s %s reached the store while refused", w.method, w.path)
		}
		if rec := serveConfig(t, tenantGrants(authz.TenantSettingsManage), f, w.method, w.path, w.body); rec.Code >= 300 {
			t.Errorf("%s %s as settings admin = %d %s", w.method, w.path, rec.Code, rec.Body)
		}
	}
}

func TestAssetCodeFormatEndpoints(t *testing.T) {
	g := tenantGrants(authz.TenantSettingsManage)

	rec := serveConfig(t, g, &fakeTenantConfig{}, http.MethodGet, formatPath, "")
	if !strings.Contains(rec.Body.String(), `"example":"HQ-IT-0001"`) || !strings.Contains(rec.Body.String(), `"configured":false`) {
		t.Errorf("get = %d %s", rec.Code, rec.Body)
	}

	f := &fakeTenantConfig{}
	rec = serveConfig(t, g, f, http.MethodPut, formatPath, `{"format":"{KATEGORI}/{NO}","no_width":6,"version":0}`)
	if rec.Code != http.StatusOK || f.gotFormat.Pattern != "{KATEGORI}/{NO}" || f.gotFormat.NoWidth != 6 || f.gotVersion != 0 {
		t.Errorf("put = %d %s, got %+v v%d", rec.Code, rec.Body, f.gotFormat, f.gotVersion)
	}

	for name, body := range map[string]string{
		"no number":      `{"format":"{SITE}","no_width":4,"version":0}`,
		"unknown token":  `{"format":"{TAHUN}-{NO}","no_width":4,"version":0}`,
		"missing width":  `{"format":"{NO}","version":0}`,
		"missing ver":    `{"format":"{NO}","no_width":4}`,
		"negative ver":   `{"format":"{NO}","no_width":4,"version":-1}`,
		"width too big":  `{"format":"{NO}","no_width":11,"version":0}`,
		"unknown field":  `{"format":"{NO}","no_width":4,"version":0,"x":1}`,
		"preview broken": ``,
	} {
		f := &fakeTenantConfig{}
		rec := serveConfig(t, g, f, http.MethodPut, formatPath, body)
		if rec.Code != http.StatusUnprocessableEntity && rec.Code != http.StatusBadRequest || f.calls != 0 {
			t.Errorf("%s: put = %d (store calls %d), want a 4xx without reaching the store", name, rec.Code, f.calls)
		}
	}

	rec = serveConfig(t, g, &fakeTenantConfig{}, http.MethodPost, formatPath+"/preview", `{"format":"{SITE}-{KATEGORI}-{NO}","no_width":3,"site_code":"JKT","category_code":"AC"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"code":"JKT-AC-001"`) || !strings.Contains(rec.Body.String(), `"next":"JKT-AC-002"`) {
		t.Errorf("preview = %d %s", rec.Code, rec.Body)
	}
	rec = serveConfig(t, g, &fakeTenantConfig{}, http.MethodPost, formatPath+"/preview", `{"format":"{NO}","no_width":3,"site_code":"A B"}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("preview with a bad site code = %d", rec.Code)
	}
}

func TestConditionEndpoints(t *testing.T) {
	g := tenantGrants(authz.TenantSettingsManage)
	f := &fakeTenantConfig{}
	rec := serveConfig(t, g, f, http.MethodPost, conditionPath, `{"code":"PERLU_CEK","name":"Perlu  cek","severity":1}`)
	if rec.Code != http.StatusCreated || f.gotCond.Code != "PERLU_CEK" || f.gotCond.Severity != 1 || !f.gotCond.IsActive {
		t.Errorf("create = %d %s, got %+v", rec.Code, rec.Body, f.gotCond)
	}
	for name, body := range map[string]string{
		"lowercase code": `{"code":"baik","name":"Baik","severity":0}`,
		"no name":        `{"code":"BAIK","severity":0}`,
		"no severity":    `{"code":"BAIK","name":"Baik"}`,
		"severity 101":   `{"code":"BAIK","name":"Baik","severity":101}`,
		"with version":   `{"code":"BAIK","name":"Baik","severity":0,"version":1}`,
	} {
		f := &fakeTenantConfig{}
		if rec := serveConfig(t, g, f, http.MethodPost, conditionPath, body); rec.Code != http.StatusUnprocessableEntity || f.calls != 0 {
			t.Errorf("create %s = %d (calls %d), want 422", name, rec.Code, f.calls)
		}
	}
	one := conditionPath + "/" + companyID.String()
	for name, body := range map[string]string{
		"code in update": `{"code":"X","name":"Baik","severity":0,"is_active":true,"version":1}`,
		"no version":     `{"name":"Baik","severity":0,"is_active":true}`,
		"no is_active":   `{"name":"Baik","severity":0,"version":1}`,
	} {
		f := &fakeTenantConfig{}
		if rec := serveConfig(t, g, f, http.MethodPut, one, body); rec.Code != http.StatusUnprocessableEntity || f.calls != 0 {
			t.Errorf("update %s = %d (calls %d), want 422", name, rec.Code, f.calls)
		}
	}
	f = &fakeTenantConfig{}
	rec = serveConfig(t, g, f, http.MethodPut, one, `{"name":"Baik","severity":0,"is_active":false,"version":4}`)
	if rec.Code != http.StatusOK || f.gotVersion != 4 || f.gotCond.IsActive {
		t.Errorf("update = %d %s", rec.Code, rec.Body)
	}
	if rec := serveConfig(t, g, &fakeTenantConfig{}, http.MethodGet, conditionPath+"?active=maybe", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("bad active filter = %d", rec.Code)
	}
}

func TestFailureCodeEndpoints(t *testing.T) {
	g := tenantGrants(authz.TenantSettingsManage)
	parent := uuid.NewString()
	f := &fakeTenantConfig{}
	rec := serveConfig(t, g, f, http.MethodPost, failurePath, `{"kind":"CAUSE","parent_id":"`+parent+`","code":"C1","name":"Kabel putus"}`)
	if rec.Code != http.StatusCreated || f.gotFailure.Kind != tenantconfig.KindCause || f.gotFailure.ParentID == nil || f.gotFailure.ParentID.String() != parent {
		t.Errorf("create = %d %s, got %+v", rec.Code, rec.Body, f.gotFailure)
	}
	for name, body := range map[string]string{
		"symptom with parent": `{"kind":"SYMPTOM","parent_id":"` + parent + `","code":"G1","name":"x"}`,
		"cause no parent":     `{"kind":"CAUSE","code":"C1","name":"x"}`,
		"bad kind":            `{"kind":"OTHER","code":"C1","name":"x"}`,
		"no kind":             `{"code":"C1","name":"x"}`,
		"no code":             `{"kind":"SYMPTOM","name":"x"}`,
	} {
		f := &fakeTenantConfig{}
		if rec := serveConfig(t, g, f, http.MethodPost, failurePath, body); rec.Code != http.StatusUnprocessableEntity || f.calls != 0 {
			t.Errorf("create %s = %d (calls %d), want 422", name, rec.Code, f.calls)
		}
	}
	one := failurePath + "/" + companyID.String()
	for name, body := range map[string]string{
		"kind in update":   `{"kind":"CAUSE","code":"G1","name":"x","is_active":true,"version":1}`,
		"parent in update": `{"parent_id":"` + parent + `","code":"G1","name":"x","is_active":true,"version":1}`,
	} {
		f := &fakeTenantConfig{}
		if rec := serveConfig(t, g, f, http.MethodPut, one, body); rec.Code != http.StatusUnprocessableEntity || f.calls != 0 {
			t.Errorf("update %s = %d (calls %d), want 422", name, rec.Code, f.calls)
		}
	}
	f = &fakeTenantConfig{}
	if rec := serveConfig(t, g, f, http.MethodGet, failurePath+"?kind=CAUSE&parent_id="+parent+"&active=true", ""); rec.Code != http.StatusOK ||
		f.gotFilter.Kind != tenantconfig.KindCause || f.gotFilter.ParentID == nil || f.gotFilter.Active == nil || !*f.gotFilter.Active {
		t.Errorf("filtered list = %d, filter %+v", rec.Code, f.gotFilter)
	}
	for _, q := range []string{"?kind=x", "?parent_id=nope", "?active=2"} {
		if rec := serveConfig(t, g, &fakeTenantConfig{}, http.MethodGet, failurePath+q, ""); rec.Code != http.StatusBadRequest {
			t.Errorf("list %s = %d, want 400", q, rec.Code)
		}
	}
}

func TestTenantConfigErrors(t *testing.T) {
	g := tenantGrants(authz.TenantSettingsManage)
	one := failurePath + "/" + companyID.String()
	cases := []struct {
		err    error
		status int
		code   string
	}{
		{tenantconfig.ErrNotFound, http.StatusNotFound, "not_found"},
		{tenantconfig.ErrCodeTaken, http.StatusConflict, "code_taken"},
		{tenantconfig.ErrVersionConflict, http.StatusConflict, "version_conflict"},
		{tenantconfig.ErrInUse, http.StatusConflict, "in_use"},
		{tenantconfig.ErrBadParent, http.StatusUnprocessableEntity, "validation_failed"},
		{tenantconfig.ErrBusy, http.StatusServiceUnavailable, "busy"},
		{context.Canceled, http.StatusServiceUnavailable, "unavailable"},
		{context.DeadlineExceeded, http.StatusServiceUnavailable, "unavailable"},
	}
	for _, c := range cases {
		rec := serveConfig(t, g, &fakeTenantConfig{err: c.err}, http.MethodDelete, one, "")
		if rec.Code != c.status || !strings.Contains(rec.Body.String(), c.code) {
			t.Errorf("%v = %d %s, want %d %s", c.err, rec.Code, rec.Body, c.status, c.code)
		}
	}
	if rec := serveConfig(t, g, &fakeTenantConfig{err: errBoom}, http.MethodGet, failurePath, ""); rec.Code != http.StatusInternalServerError ||
		strings.Contains(rec.Body.String(), "boom") {
		t.Errorf("unexpected error = %d %s, want a bare 500", rec.Code, rec.Body)
	}
}
