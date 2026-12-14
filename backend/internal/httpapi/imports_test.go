package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/auth"
	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/imports"
	"github.com/ragbuaj/NoNameProject/backend/internal/storage"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

type fakeImports struct {
	err   error
	calls int
	kind  imports.Kind
	skip  bool
	rows  imports.RowFilter
}

var storedImport = imports.Job{
	ID: companyID, Kind: imports.KindVendor, Status: imports.StatusValidated, FileName: "vendor.csv",
	Format: "csv", SizeBytes: 120, TotalRows: 3, ValidRows: 2, ErrorRows: 1, CreatedAt: time.Unix(1700000000, 0).UTC(),
}

func (f *fakeImports) Begin(_ context.Context, _ authz.Grants, _ uuid.UUID, kind imports.Kind, _, _ string, _ int64) (imports.Upload, error) {
	f.calls++
	f.kind = kind
	return imports.Upload{Job: storedImport, URL: "https://files.test/put", Method: http.MethodPut,
		Headers: map[string]string{"Content-Type": "text/csv"}}, f.err
}
func (f *fakeImports) StartValidation(context.Context, authz.Grants, uuid.UUID, uuid.UUID) (imports.Job, error) {
	f.calls++
	return storedImport, f.err
}
func (f *fakeImports) StartApply(_ context.Context, _ authz.Grants, _, _ uuid.UUID, skip bool) (imports.Job, error) {
	f.calls++
	f.skip = skip
	return storedImport, f.err
}
func (f *fakeImports) ImportOf(context.Context, uuid.UUID, uuid.UUID) (imports.Job, error) {
	f.calls++
	return storedImport, f.err
}
func (f *fakeImports) RecentOf(context.Context, uuid.UUID) ([]imports.Job, error) {
	f.calls++
	return []imports.Job{storedImport}, f.err
}
func (f *fakeImports) ResultRowsOf(_ context.Context, _, _ uuid.UUID, filter imports.RowFilter) (imports.RowPage, error) {
	f.calls++
	f.rows = filter
	return imports.RowPage{Items: []imports.Row{{No: 3, Status: imports.RowError,
		Errors: []imports.RowProblem{{Column: "name", Code: "required"}}}}}, f.err
}
func (f *fakeImports) WriteResult(_ context.Context, _, _ uuid.UUID, w io.Writer) error {
	f.calls++
	_, _ = io.WriteString(w, "nomor_baris,status\r\n3,GAGAL\r\n")
	return f.err
}

func serveImports(t *testing.T, g authz.Grants, f *fakeImports, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	quiet := slog.New(slog.DiscardHandler)
	authn := auth.Middleware(
		fixedVerifier{auth.Identity{Subject: "s", Tenant: tenant.MustParse("0b9f1a52-4a43-4a8e-9d55-2d1f2b2c9a01")}},
		fixedResolver{auth.User{ID: actorID}},
		quiet,
	)
	h := NewRouter(fakePinger{}, authn, &fakeOrg{}, &fakeAccess{grants: g}, &fakeEmployees{}, &fakeCategories{}, &fakeLocations{}, &fakeVendors{}, &fakeTenantConfig{}, &fakeAssets{}, &fakeAttachments{}, &fakeMeters{}, f, &fakeOnboarding{}, &fakeApprovals{}, &fakeWorkRequests{}, &fakeWorkOrders{}, &fakeJobTemplates{}, &fakePM{}, &fakeTransfers{}, &fakeDisposals{}, &fakeStocktakes{}, &fakeStock{}, storage.NewMemory(), "https://app.test", quiet)
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer x")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

const (
	importsPath  = "/api/v1/imports"
	importBodyOK = `{"kind":"VENDOR","file_name":"vendor.csv","content_type":"text/csv","size":120}`
)

func TestImportsNeedAManagePermission(t *testing.T) {
	one := importsPath + "/" + companyID.String()
	cases := []struct{ method, path, body string }{
		{http.MethodGet, "/api/v1/import-templates/VENDOR", ""},
		{http.MethodGet, importsPath, ""},
		{http.MethodPost, importsPath, importBodyOK},
		{http.MethodGet, one, ""},
		{http.MethodPost, one + "/validate", ""},
		{http.MethodGet, one + "/rows", ""},
		{http.MethodPost, one + "/apply", `{}`},
		{http.MethodGet, one + "/result", ""},
	}
	for _, c := range cases {
		f := &fakeImports{}
		if rec := serveImports(t, tenantGrants(authz.AssetRead, authz.OrgRead), f, c.method, c.path, c.body); rec.Code != http.StatusForbidden || f.calls != 0 {
			t.Errorf("%s %s without manage = %d (service calls %d), want 403", c.method, c.path, rec.Code, f.calls)
		}
		for _, p := range []authz.Permission{authz.AssetManage, authz.LocationManage, authz.MasterdataManage} {
			if rec := serveImports(t, tenantGrants(p), &fakeImports{}, c.method, c.path, c.body); rec.Code == http.StatusForbidden && c.path != "/api/v1/import-templates/VENDOR" || rec.Code >= 500 {
				t.Errorf("%s %s with %s = %d, want it to pass the route rule", c.method, c.path, p, rec.Code)
			}
		}
	}
}

// The route lets in any manager; the kind decides what a user may import.
func TestImportTemplateByKind(t *testing.T) {
	rec := serveImports(t, tenantGrants(authz.MasterdataManage), &fakeImports{}, http.MethodGet, "/api/v1/import-templates/VENDOR", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Disposition"), "template-VENDOR.csv") {
		t.Fatalf("vendor template = %d %v", rec.Code, rec.Header())
	}
	if !strings.Contains(rec.Body.String(), "name") {
		t.Errorf("template has no name column: %q", rec.Body.String())
	}
	if rec := serveImports(t, tenantGrants(authz.LocationManage), &fakeImports{}, http.MethodGet, "/api/v1/import-templates/VENDOR", ""); rec.Code != http.StatusForbidden {
		t.Errorf("vendor template with location.manage only = %d, want 403", rec.Code)
	}
	if rec := serveImports(t, tenantGrants(authz.AssetManage), &fakeImports{}, http.MethodGet, "/api/v1/import-templates/ASSET", ""); rec.Code != http.StatusOK {
		t.Errorf("asset template with asset.manage = %d, want 200", rec.Code)
	}
	for _, kind := range []string{"STOCK", "stock"} {
		rec := serveImports(t, tenantGrants(authz.MasterdataManage), &fakeImports{}, http.MethodGet, "/api/v1/import-templates/"+kind, "")
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "not_available_yet") {
			t.Errorf("template %s = %d %s, want 400 not_available_yet", kind, rec.Code, rec.Body.String())
		}
	}
	if rec := serveImports(t, tenantGrants(authz.MasterdataManage), &fakeImports{}, http.MethodGet, "/api/v1/import-templates/NOPE", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown kind = %d, want 400", rec.Code)
	}
}

func TestCreateImport(t *testing.T) {
	g := tenantGrants(authz.MasterdataManage)
	f := &fakeImports{}
	rec := serveImports(t, g, f, http.MethodPost, importsPath, importBodyOK)
	if rec.Code != http.StatusCreated || f.kind != imports.KindVendor {
		t.Fatalf("create = %d kind %q: %s", rec.Code, f.kind, rec.Body.String())
	}
	if body := rec.Body.String(); !strings.Contains(body, `"url":"https://files.test/put"`) || !strings.Contains(body, `"status":"VALIDATED"`) {
		t.Errorf("create body = %s", body)
	}

	for name, c := range map[string]struct {
		body string
		want int
	}{
		"stock":        {`{"kind":"STOCK","file_name":"a.csv","content_type":"text/csv","size":1}`, http.StatusUnprocessableEntity},
		"missing kind": {`{"file_name":"a.csv","content_type":"text/csv","size":1}`, http.StatusUnprocessableEntity},
		"missing size": {`{"kind":"VENDOR","file_name":"a.csv","content_type":"text/csv"}`, http.StatusUnprocessableEntity},
		"unknown key":  {`{"kind":"VENDOR","file_name":"a.csv","content_type":"text/csv","size":1,"x":1}`, http.StatusBadRequest},
	} {
		f := &fakeImports{}
		if rec := serveImports(t, g, f, http.MethodPost, importsPath, c.body); rec.Code != c.want || f.calls != 0 {
			t.Errorf("%s = %d (service calls %d), want %d", name, rec.Code, f.calls, c.want)
		}
	}
	rec = serveImports(t, g, &fakeImports{}, http.MethodPost, importsPath, `{"kind":"STOCK","file_name":"a.csv","content_type":"text/csv","size":1}`)
	if !strings.Contains(rec.Body.String(), "not_available_yet") {
		t.Errorf("stock error = %s, want not_available_yet", rec.Body.String())
	}
}

func TestImportErrorsMapToStatuses(t *testing.T) {
	g := tenantGrants(authz.MasterdataManage)
	one := importsPath + "/" + companyID.String()
	for _, c := range []struct {
		err  error
		want int
	}{
		{imports.ErrNotFound, http.StatusNotFound},
		{imports.ErrForbidden, http.StatusForbidden},
		{imports.ErrInvalid, http.StatusBadRequest},
		{imports.ErrWrongState, http.StatusConflict},
		{imports.ErrHasErrors, http.StatusConflict},
		{imports.ErrNothingToApply, http.StatusConflict},
		{&imports.FileError{Code: "too_large"}, http.StatusUnprocessableEntity},
		{imports.ErrBusy, http.StatusServiceUnavailable},
		{io.ErrUnexpectedEOF, http.StatusInternalServerError},
	} {
		if rec := serveImports(t, g, &fakeImports{err: c.err}, http.MethodGet, one, ""); rec.Code != c.want {
			t.Errorf("%v = %d, want %d", c.err, rec.Code, c.want)
		}
	}
}

func TestImportApplyAndRows(t *testing.T) {
	g := tenantGrants(authz.MasterdataManage)
	one := importsPath + "/" + companyID.String()

	f := &fakeImports{}
	if rec := serveImports(t, g, f, http.MethodPost, one+"/apply", `{"skip_error_rows":true}`); rec.Code != http.StatusAccepted || !f.skip {
		t.Errorf("apply = %d skip %v", rec.Code, f.skip)
	}
	f = &fakeImports{}
	if rec := serveImports(t, g, f, http.MethodPost, one+"/apply", `{}`); rec.Code != http.StatusAccepted || f.skip {
		t.Errorf("apply without flag = %d skip %v", rec.Code, f.skip)
	}

	f = &fakeImports{}
	rec := serveImports(t, g, f, http.MethodGet, one+"/rows?status=ERROR&cursor=2&limit=50", "")
	if rec.Code != http.StatusOK || f.rows != (imports.RowFilter{Status: "ERROR", After: 2, Limit: 50}) {
		t.Fatalf("rows = %d filter %+v", rec.Code, f.rows)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"row":3`) || !strings.Contains(body, `"code":"required"`) || !strings.Contains(body, `"message"`) {
		t.Errorf("rows body = %s", body)
	}
	for _, q := range []string{"?status=NOPE", "?cursor=-1", "?cursor=x", "?limit=0", "?limit=100000"} {
		if rec := serveImports(t, g, &fakeImports{}, http.MethodGet, one+"/rows"+q, ""); rec.Code != http.StatusBadRequest {
			t.Errorf("rows%s = %d, want 400", q, rec.Code)
		}
	}
}

func TestImportResultIsADownload(t *testing.T) {
	rec := serveImports(t, tenantGrants(authz.MasterdataManage), &fakeImports{}, http.MethodGet, importsPath+"/"+companyID.String()+"/result", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("result = %d", rec.Code)
	}
	h := rec.Header()
	if !strings.HasPrefix(h.Get("Content-Type"), "text/csv") || !strings.Contains(h.Get("Content-Disposition"), "attachment") ||
		h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Cache-Control") != "no-store" {
		t.Errorf("result headers = %v", h)
	}
}
