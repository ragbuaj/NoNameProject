package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/auth"
	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/locations"
	"github.com/ragbuaj/NoNameProject/backend/internal/storage"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

// fakeLocations has one location in siteID of companyID. It does not apply
// scopes (the integration tests do); outOfScope makes reads find nothing.
type fakeLocations struct {
	err        error
	outOfScope bool
	writes     int
	calls      int
}

var locationID = uuid.MustParse("018f3c5e-0000-7000-8000-00000000000a")

func (f *fakeLocations) GetSite(_ context.Context, _ authz.Scoped, id uuid.UUID) (locations.Site, error) {
	f.calls++
	if f.outOfScope {
		return locations.Site{}, locations.ErrSiteNotFound
	}
	return locations.Site{ID: id, CompanyID: companyID}, nil
}

func (f *fakeLocations) ListLocations(context.Context, authz.Scoped, uuid.UUID) ([]locations.Location, error) {
	f.calls++
	return []locations.Location{{ID: locationID, CompanyID: companyID, SiteID: siteID, Type: locations.TypeRoom, Version: 1}}, f.err
}

func (f *fakeLocations) GetLocation(_ context.Context, _ authz.Scoped, id uuid.UUID) (locations.Location, error) {
	f.calls++
	if f.outOfScope {
		return locations.Location{}, locations.ErrNotFound
	}
	return locations.Location{ID: id, CompanyID: companyID, SiteID: siteID, Type: locations.TypeRoom, Version: 1}, nil
}

func (f *fakeLocations) CreateLocation(_ context.Context, site uuid.UUID, in locations.Input) (locations.Location, error) {
	f.calls++
	f.writes++
	return locations.Location{ID: locationID, SiteID: site, Type: in.Type, Code: in.Code, Version: 1}, f.err
}

func (f *fakeLocations) UpdateLocation(_ context.Context, id uuid.UUID, v int32, in locations.Input) (locations.Location, error) {
	f.calls++
	f.writes++
	return locations.Location{ID: id, Type: in.Type, Code: in.Code, Version: v + 1}, f.err
}

func (f *fakeLocations) DeleteLocation(context.Context, uuid.UUID) error {
	f.calls++
	f.writes++
	return f.err
}

func serveLocations(t *testing.T, g authz.Grants, f *fakeLocations, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	quiet := slog.New(slog.DiscardHandler)
	authn := auth.Middleware(
		fixedVerifier{auth.Identity{Subject: "s", Tenant: tenant.MustParse("0b9f1a52-4a43-4a8e-9d55-2d1f2b2c9a01")}},
		fixedResolver{auth.User{ID: actorID}},
		quiet,
	)
	h := NewRouter(fakePinger{}, authn, &fakeOrg{}, &fakeAccess{grants: g}, &fakeEmployees{}, &fakeCategories{}, f, &fakeVendors{}, &fakeTenantConfig{}, &fakeAssets{}, &fakeAttachments{}, &fakeMeters{}, &fakeImports{}, &fakeOnboarding{}, &fakeApprovals{}, &fakeWorkRequests{}, &fakeWorkOrders{}, &fakeJobTemplates{}, &fakePM{}, &fakeTransfers{}, &fakeDisposals{}, &fakeStocktakes{}, &fakeStock{}, storage.NewMemory(), "https://app.test", quiet)
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer x")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func siteGrants(p authz.Permission, site uuid.UUID) authz.Grants {
	return authz.NewGrants([]authz.Grant{{Permission: p, DataScope: authz.DataScopeAll,
		Scope: authz.Scope{Type: authz.ScopeSite, CompanyID: companyID, SiteID: site, DepartmentMode: authz.DeptAll}, Sites: []uuid.UUID{site}}})
}

const locationsPath = "/api/v1/locations"

type request struct{ method, path, body string }

// locationWrites is one valid POST, PUT, and DELETE.
func locationWrites() []request {
	one := locationsPath + "/" + locationID.String()
	return []request{
		{http.MethodPost, locationsPath, `{"site_id":"` + siteID.String() + `","parent_location_id":null,"type":"GUDANG","code":"G1","name":"Gudang"}`},
		{http.MethodPut, one, `{"parent_location_id":null,"type":"RUANGAN","code":"R1","name":"Ruang","is_active":true,"version":1}`},
		{http.MethodDelete, one, ""},
	}
}

// A site manager (location.manage at their site) writes there and nowhere
// else; org.read only reads.
func TestLocationPermissions(t *testing.T) {
	for _, w := range locationWrites() {
		f := &fakeLocations{}
		if rec := serveLocations(t, siteGrants(authz.LocationManage, siteID), f, w.method, w.path, w.body); rec.Code >= 300 || f.writes != 1 {
			t.Errorf("%s with the site grant = %d, writes %d", w.method, rec.Code, f.writes)
		}
		for name, g := range map[string]authz.Grants{
			"other site":    siteGrants(authz.LocationManage, uuid.New()),
			"org.read only": siteGrants(authz.OrgRead, siteID),
		} {
			f := &fakeLocations{}
			if rec := serveLocations(t, g, f, w.method, w.path, w.body); rec.Code != http.StatusForbidden || f.writes != 0 {
				t.Errorf("%s with %s = %d, writes %d, want 403", w.method, name, rec.Code, f.writes)
			}
		}
	}
	for _, p := range []authz.Permission{authz.OrgRead, authz.LocationManage} {
		for _, path := range []string{locationsPath + "?site_id=" + siteID.String(), locationsPath + "/" + locationID.String()} {
			if rec := serveLocations(t, siteGrants(p, siteID), &fakeLocations{}, http.MethodGet, path, ""); rec.Code != http.StatusOK {
				t.Errorf("GET %s with %s = %d", path, p, rec.Code)
			}
		}
	}
}

func TestLocationOutOfScopeIsNotFound(t *testing.T) {
	g := tenantGrants(authz.OrgRead, authz.LocationManage)
	for _, w := range locationWrites() {
		f := &fakeLocations{outOfScope: true}
		want := http.StatusNotFound
		if w.method == http.MethodPost {
			want = http.StatusUnprocessableEntity // the site named in the body
		}
		if rec := serveLocations(t, g, f, w.method, w.path, w.body); rec.Code != want || f.writes != 0 {
			t.Errorf("%s out of scope = %d, writes %d, want %d", w.method, rec.Code, f.writes, want)
		}
	}
}

func TestLocationValidation(t *testing.T) {
	g := tenantGrants(authz.OrgRead, authz.LocationManage)
	one := locationsPath + "/" + locationID.String()
	cases := []struct {
		method, path, body string
		status             int
		want               string
	}{
		{http.MethodGet, locationsPath, "", 400, `"site_id":"required"`},
		{http.MethodGet, locationsPath + "?site_id=x", "", 400, `"site_id":"invalid"`},
		{http.MethodPost, locationsPath, `{"code":"A","name":"A"}`, 422, `"type":"required"`},
		{http.MethodPost, locationsPath, `{"code":"A","name":"A","type":"RAK"}`, 422, `"type":"invalid"`},
		{http.MethodPost, locationsPath, `{"code":"A","name":"A","type":"AREA"}`, 422, `"site_id":"required"`},
		{http.MethodPut, one, `{"code":"A","name":"A","type":"AREA","is_active":true,"version":1}`, 422, `"parent_location_id":"required"`},
		{http.MethodPut, one, `{"code":"A","name":"A","type":"AREA","parent_location_id":null,"version":1}`, 422, `"is_active":"required"`},
		{http.MethodPut, one, `{"code":"A","name":"A","type":"AREA","parent_location_id":null,"is_active":true,"version":1,"site_id":"` + siteID.String() + `"}`, 422, `"site_id":"not_allowed"`},
		// The derived column is not a client field.
		{http.MethodPut, one, `{"warehouse_location_id":null}`, 400, "invalid_json"},
	}
	for _, c := range cases {
		f := &fakeLocations{}
		rec := serveLocations(t, g, f, c.method, c.path, c.body)
		if rec.Code != c.status || !strings.Contains(rec.Body.String(), c.want) || f.writes != 0 {
			t.Errorf("%s %s %s = %d %s", c.method, c.path, c.body, rec.Code, rec.Body)
		}
	}
}

func TestLocationStoreErrors(t *testing.T) {
	g := tenantGrants(authz.LocationManage)
	put := locationWrites()[1]
	for _, c := range []struct {
		err    error
		status int
		want   string
	}{
		{locations.ErrCycle, 422, `"parent_location_id":"cycle"`},
		{locations.ErrTooDeep, 422, `"parent_location_id":"too_deep"`},
		{locations.ErrInvalidParent, 422, `"parent_location_id":"not_found"`},
		{locations.ErrCodeTaken, 409, "code_taken"},
		{locations.ErrVersionConflict, 409, "version_conflict"},
		{locations.ErrInUse, 409, "in_use"},
		{locations.ErrBusy, 503, "busy"},
		{context.Canceled, 503, "unavailable"},
		{http.ErrBodyNotAllowed, 500, "internal"},
	} {
		rec := serveLocations(t, g, &fakeLocations{err: c.err}, put.method, put.path, put.body)
		if rec.Code != c.status || !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("%v = %s %s", c.err, strconv.Itoa(rec.Code), rec.Body)
		}
	}
}
