package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/auth"
	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/vendors"
	"github.com/ragbuaj/NoNameProject/backend/internal/storage"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

type fakeVendors struct {
	err        error
	calls      int
	got        vendors.Input
	gotVersion int32
	filter     vendors.Filter
}

var storedVendor = vendors.Vendor{
	ID: companyID, Name: "PT Lift Jaya", Roles: []vendors.Role{vendors.RoleService},
	TaxID: "0123456789012345", ContactName: "Budi", ContactPhone: "021-555", ContactEmail: "budi@lift.test",
	IsActive: true, Version: 1,
}

func (f *fakeVendors) ListVendors(_ context.Context, filter vendors.Filter) (vendors.Page, error) {
	f.calls++
	f.filter = filter
	return vendors.Page{Items: []vendors.Vendor{storedVendor}}, f.err
}
func (f *fakeVendors) GetVendor(context.Context, uuid.UUID) (vendors.Vendor, error) {
	f.calls++
	return storedVendor, f.err
}
func (f *fakeVendors) CreateVendor(_ context.Context, in vendors.Input) (vendors.Vendor, error) {
	f.calls++
	f.got = in
	return storedVendor, f.err
}
func (f *fakeVendors) UpdateVendor(_ context.Context, _ uuid.UUID, v int32, in vendors.Input) (vendors.Vendor, error) {
	f.calls++
	f.got, f.gotVersion = in, v
	return storedVendor, f.err
}
func (f *fakeVendors) DeleteVendor(context.Context, uuid.UUID) error {
	f.calls++
	return f.err
}

func serveVendors(t *testing.T, g authz.Grants, f *fakeVendors, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	quiet := slog.New(slog.DiscardHandler)
	authn := auth.Middleware(
		fixedVerifier{auth.Identity{Subject: "s", Tenant: tenant.MustParse("0b9f1a52-4a43-4a8e-9d55-2d1f2b2c9a01")}},
		fixedResolver{auth.User{ID: actorID}},
		quiet,
	)
	h := NewRouter(fakePinger{}, authn, &fakeOrg{}, &fakeAccess{grants: g}, &fakeEmployees{}, &fakeCategories{}, &fakeLocations{}, f, &fakeTenantConfig{}, &fakeAssets{}, &fakeAttachments{}, &fakeMeters{}, &fakeImports{}, &fakeOnboarding{}, &fakeApprovals{}, &fakeWorkRequests{}, &fakeWorkOrders{}, &fakeJobTemplates{}, &fakePM{}, &fakeTransfers{}, &fakeDisposals{}, &fakeStocktakes{}, &fakeStock{}, storage.NewMemory(), "https://app.test", quiet)
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer x")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

const (
	vendorsPath  = "/api/v1/vendors"
	vendorBodyOK = `{"name":"PT Lift Jaya","roles":["SERVICE"]}`
	vendorPutOK  = `{"name":"PT Lift Jaya","roles":["SERVICE"],"tax_id":"","contact":{"name":"","phone":"","email":""},"is_active":false,"version":3}`
)

// Contact and tax id are personal data: only the jobs that deal with
// vendors see them; viewers and technicians get names and roles.
func TestVendorPermissions(t *testing.T) {
	siteOnly := func(p authz.Permission) authz.Grants {
		return authz.NewGrants([]authz.Grant{{Permission: p, DataScope: authz.DataScopeAll,
			Scope: authz.Scope{Type: authz.ScopeSite, CompanyID: companyID, SiteID: siteID, DepartmentMode: authz.DeptFollowEmployee}, Sites: []uuid.UUID{siteID}}})
	}
	one := vendorsPath + "/" + companyID.String()
	readers := map[authz.Permission]bool{
		authz.MasterdataManage: true, authz.AssetManage: true, authz.StockMove: true, authz.WOCreate: true,
		authz.AssetRead: false, authz.WORead: false,
	}
	secrets := []string{storedVendor.TaxID, storedVendor.ContactName, storedVendor.ContactPhone, storedVendor.ContactEmail, `"contact"`, `"tax_id"`}
	for p, details := range readers {
		for _, path := range []string{vendorsPath, one} {
			rec := serveVendors(t, siteOnly(p), &fakeVendors{}, http.MethodGet, path, "")
			body := rec.Body.String()
			if rec.Code != http.StatusOK || !strings.Contains(body, "PT Lift Jaya") {
				t.Fatalf("read %s with %s = %d %s", path, p, rec.Code, body)
			}
			for _, secret := range secrets {
				if strings.Contains(body, secret) != details {
					t.Errorf("%s with %s: %q shown = %v, want %v", path, p, secret, !details, details)
				}
			}
		}
	}
	writes := []struct{ method, path, body string }{
		{http.MethodPost, vendorsPath, vendorBodyOK},
		{http.MethodPut, one, vendorPutOK},
		{http.MethodDelete, one, ""},
	}
	for _, g := range []authz.Grants{siteOnly(authz.MasterdataManage), tenantGrants(authz.AssetRead, authz.AssetManage, authz.StockMove, authz.WOCreate)} {
		for _, w := range writes {
			f := &fakeVendors{}
			if rec := serveVendors(t, g, f, w.method, w.path, w.body); rec.Code != http.StatusForbidden || f.calls != 0 {
				t.Errorf("%s %s = %d (store calls %d), want 403", w.method, w.path, rec.Code, f.calls)
			}
		}
	}
	if rec := serveVendors(t, tenantGrants(authz.OrgRead), &fakeVendors{}, http.MethodGet, vendorsPath, ""); rec.Code != http.StatusForbidden {
		t.Errorf("unrelated permission = %d, want 403", rec.Code)
	}
}

func TestVendorBodies(t *testing.T) {
	admin := tenantGrants(authz.MasterdataManage)
	one := vendorsPath + "/" + companyID.String()

	f := &fakeVendors{}
	rec := serveVendors(t, admin, f, http.MethodPost, vendorsPath, vendorBodyOK)
	if rec.Code != http.StatusCreated || !f.got.IsActive || !slices.Equal(f.got.Roles, []vendors.Role{vendors.RoleService}) {
		t.Fatalf("create = %d %s, input %+v", rec.Code, rec.Body, f.got)
	}
	if rec := serveVendors(t, admin, f, http.MethodPut, one, vendorPutOK); rec.Code != http.StatusOK || f.gotVersion != 3 || f.got.IsActive {
		t.Fatalf("update = %d %s", rec.Code, rec.Body)
	}
	if rec := serveVendors(t, admin, f, http.MethodDelete, one, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body)
	}

	put := `{"name":"A","roles":["SERVICE"],"is_active":true,"version":1`
	bad := []struct {
		method, path, body, want string
		status                   int
	}{
		{http.MethodPost, vendorsPath, `{}`, `"roles":"required"`, 422},
		{http.MethodPost, vendorsPath, `{"name":"A","roles":[]}`, `"roles":"required"`, 422},
		{http.MethodPost, vendorsPath, `{"name":"A","roles":["BOSS"]}`, `"roles":"invalid"`, 422},
		{http.MethodPost, vendorsPath, `{"name":"A","roles":["SERVICE"],"address":"x"}`, `invalid_json`, 400},
		{http.MethodPost, vendorsPath, `{"name":"A","roles":["SERVICE"],"version":1}`, `"version":"not_allowed"`, 422},
		// Leaving tax_id or a contact field out of a PUT must not wipe it.
		{http.MethodPut, one, put + `}`, `"contact_name":"required"`, 422},
		{http.MethodPut, one, put + `}`, `"tax_id":"required"`, 422},
		{http.MethodPut, one, put + `,"tax_id":"","contact":{"name":"","phone":""}}`, `"contact_email":"required"`, 422},
		{http.MethodGet, vendorsPath + "?role=BOSS", "", `"role":"invalid"`, 400},
		{http.MethodGet, vendorsPath + "?active=yes", "", `"active":"invalid"`, 400},
		{http.MethodGet, vendorsPath + "?cursor=1", "", `"cursor":"invalid"`, 400},
		{http.MethodGet, vendorsPath + "?limit=201", "", `"limit":"invalid"`, 400},
		{http.MethodGet, vendorsPath + "?q=%00", "", `"q":"invalid"`, 400},
	}
	for _, c := range bad {
		f := &fakeVendors{}
		rec := serveVendors(t, admin, f, c.method, c.path, c.body)
		if rec.Code != c.status || !strings.Contains(rec.Body.String(), c.want) || f.calls != 0 {
			t.Errorf("%s %s %s = %d %s", c.method, c.path, c.body, rec.Code, rec.Body)
		}
	}

	f = &fakeVendors{}
	serveVendors(t, admin, f, http.MethodGet, vendorsPath+"?q=lift&role=SERVICE&active=true&limit=10&cursor="+companyID.String(), "")
	if f.filter.Query != "lift" || f.filter.Role != vendors.RoleService || f.filter.Active == nil || !*f.filter.Active ||
		f.filter.Limit != 10 || f.filter.After != companyID {
		t.Errorf("filter = %+v", f.filter)
	}
}

func TestVendorErrorMapping(t *testing.T) {
	cases := []struct {
		err    error
		status int
		want   string
	}{
		{vendors.ErrNotFound, 404, "not_found"},
		{vendors.ErrNameTaken, 409, `"name":"taken"`},
		{vendors.ErrVersionConflict, 409, "version_conflict"},
		{vendors.ErrInUse, 409, "in_use"},
		{vendors.ErrBusy, 503, "busy"},
		{context.DeadlineExceeded, 503, "unavailable"},
		{io.ErrUnexpectedEOF, 500, "internal"},
	}
	for _, c := range cases {
		rec := serveVendors(t, tenantGrants(authz.MasterdataManage), &fakeVendors{err: c.err},
			http.MethodPut, vendorsPath+"/"+companyID.String(), vendorPutOK)
		if rec.Code != c.status || !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("%v = %d %s", c.err, rec.Code, rec.Body)
		}
	}
}
