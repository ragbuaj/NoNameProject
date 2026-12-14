package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/auth"
	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/meters"
	"github.com/ragbuaj/NoNameProject/backend/internal/storage"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

var testMeterID = uuid.MustParse("0b9f1a52-4a43-4a8e-9d55-2d1f2b2c9b01")

// fakeMeters answers with canned data. It cannot judge a value against the
// log (the real store and the database do, and are tested against
// PostgreSQL); err stands for whatever the store refuses with.
type fakeMeters struct {
	err   error
	calls int
	got   struct {
		input meters.Input
		read  meters.ReadInput
		reset meters.ResetInput
		page  int32
		limit int
	}
}

func (f *fakeMeters) reading() meters.Reading {
	return meters.Reading{ID: uuid.New(), MeterID: testMeterID, Seq: 2, Kind: meters.KindReading, Value: "1250.50", Delta: "50.50",
		ReadAt: time.Date(2026, 3, 15, 1, 0, 0, 0, time.UTC), RecordedBy: actorID, RecordedAt: time.Date(2026, 3, 15, 1, 0, 1, 0, time.UTC)}
}

func (f *fakeMeters) List(context.Context, authz.Scoped, uuid.UUID) ([]meters.Meter, error) {
	f.calls++
	r := f.reading()
	return []meters.Meter{{ID: testMeterID, AssetID: assetID, Name: "Jam operasi", Unit: "jam", Latest: &r}, {ID: uuid.New(), AssetID: assetID, Name: "Odometer", Unit: "km"}}, f.err
}

func (f *fakeMeters) Create(_ context.Context, _, assetID uuid.UUID, in meters.Input) (meters.Meter, error) {
	f.calls++
	f.got.input = in
	return meters.Meter{ID: testMeterID, AssetID: assetID, Name: in.Name, Unit: in.Unit}, f.err
}

func (f *fakeMeters) Record(_ context.Context, _, _, _ uuid.UUID, in meters.ReadInput) (meters.Reading, error) {
	f.calls++
	f.got.read = in
	return f.reading(), f.err
}

func (f *fakeMeters) Reset(_ context.Context, _, _, _ uuid.UUID, in meters.ResetInput) (meters.Reading, error) {
	f.calls++
	f.got.reset = in
	r := f.reading()
	r.Kind = meters.KindReset
	return r, f.err
}

func (f *fakeMeters) Readings(_ context.Context, _ authz.Scoped, _, _ uuid.UUID, before int32, limit int) (meters.Page, error) {
	f.calls++
	f.got.page, f.got.limit = before, limit
	next := int32(1)
	return meters.Page{Items: []meters.Reading{f.reading()}, Next: &next}, f.err
}

func serveMeters(t *testing.T, g authz.Grants, f *fakeMeters, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	quiet := slog.New(slog.DiscardHandler)
	authn := auth.Middleware(
		fixedVerifier{auth.Identity{Subject: "s", Tenant: tenant.MustParse(testTenant)}},
		fixedResolver{auth.User{ID: actorID}},
		quiet,
	)
	h := NewRouter(fakePinger{}, authn, &fakeOrg{}, &fakeAccess{grants: g}, &fakeEmployees{}, &fakeCategories{}, &fakeLocations{},
		&fakeVendors{}, &fakeTenantConfig{}, &fakeAssets{}, &fakeAttachments{}, f, &fakeImports{}, &fakeOnboarding{}, &fakeApprovals{}, &fakeWorkRequests{}, &fakeWorkOrders{}, &fakeJobTemplates{}, &fakePM{}, &fakeTransfers{}, &fakeDisposals{}, &fakeStocktakes{}, &fakeStock{}, storage.NewMemory(), "https://app.test", quiet)
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer x")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func meterPath(suffix string) string { return assetsPath + "/" + assetID.String() + "/meters" + suffix }

// Reading needs asset.read, writing asset.manage; neither implies the other.
func TestMeterPermissions(t *testing.T) {
	mid := "/" + testMeterID.String()
	reads := []struct{ method, path, body string }{
		{http.MethodGet, meterPath(""), ""},
		{http.MethodGet, meterPath(mid + "/readings"), ""},
	}
	writes := []struct{ method, path, body string }{
		{http.MethodPost, meterPath(""), `{"name":"Jam operasi","unit":"jam"}`},
		{http.MethodPost, meterPath(mid + "/readings"), `{"value":"10"}`},
		{http.MethodPost, meterPath(mid + "/reset"), `{"value":"0","reason":"meter diganti"}`},
	}
	for _, r := range reads {
		f := &fakeMeters{}
		if rec := serveMeters(t, tenantGrants(authz.AssetManage), f, r.method, r.path, r.body); rec.Code != http.StatusForbidden || f.calls != 0 {
			t.Errorf("%s %s with asset.manage only = %d (store calls %d), want 403", r.method, r.path, rec.Code, f.calls)
		}
		if rec := serveMeters(t, tenantGrants(authz.AssetRead), &fakeMeters{}, r.method, r.path, r.body); rec.Code != http.StatusOK {
			t.Errorf("%s %s with asset.read = %d, want 200: %s", r.method, r.path, rec.Code, rec.Body)
		}
	}
	for _, w := range writes {
		f := &fakeMeters{}
		if rec := serveMeters(t, tenantGrants(authz.AssetRead), f, w.method, w.path, w.body); rec.Code != http.StatusForbidden || f.calls != 0 {
			t.Errorf("%s %s with asset.read only = %d (store calls %d), want 403", w.method, w.path, rec.Code, f.calls)
		}
		if rec := serveMeters(t, tenantGrants(authz.AssetManage), &fakeMeters{}, w.method, w.path, w.body); rec.Code != http.StatusCreated {
			t.Errorf("%s %s with asset.manage = %d, want 201: %s", w.method, w.path, rec.Code, rec.Body)
		}
	}
}

func TestMeterListShowsLatestAndDecimalStrings(t *testing.T) {
	rec := serveMeters(t, tenantGrants(authz.AssetRead), &fakeMeters{}, http.MethodGet, meterPath(""), "")
	var out struct {
		Items []struct {
			Name   string `json:"name"`
			Unit   string `json:"unit"`
			Latest *struct {
				Value string `json:"value"`
				Delta string `json:"delta"`
			} `json:"latest"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Items) != 2 || out.Items[0].Latest == nil || out.Items[0].Latest.Value != "1250.50" || out.Items[0].Latest.Delta != "50.50" {
		t.Fatalf("body = %s", rec.Body)
	}
	if out.Items[1].Latest != nil {
		t.Errorf("a meter without readings has latest = %+v, want null", out.Items[1].Latest)
	}
}

func TestMeterWritesPassTheBodyToTheStore(t *testing.T) {
	f := &fakeMeters{}
	g := tenantGrants(authz.AssetManage)
	serveMeters(t, g, f, http.MethodPost, meterPath(""), `{"name":"Odometer","unit":"km","initial_value":"100.5"}`)
	if f.got.input != (meters.Input{Name: "Odometer", Unit: "km", InitialValue: "100.5"}) {
		t.Errorf("input = %+v", f.got.input)
	}
	serveMeters(t, g, f, http.MethodPost, meterPath("/"+testMeterID.String()+"/readings"), `{"value":"1250.50","read_at":"2026-03-15T01:00:00Z"}`)
	if f.got.read.Value != "1250.50" || f.got.read.ReadAt == nil || !f.got.read.ReadAt.Equal(time.Date(2026, 3, 15, 1, 0, 0, 0, time.UTC)) {
		t.Errorf("read = %+v", f.got.read)
	}
	serveMeters(t, g, f, http.MethodPost, meterPath("/"+testMeterID.String()+"/reset"), `{"value":"0","reason":"meter diganti"}`)
	if f.got.reset.Value != "0" || f.got.reset.Reason != "meter diganti" {
		t.Errorf("reset = %+v", f.got.reset)
	}
}

// A value must be a string: a JSON number would pass through float64.
func TestMeterValueMustBeAString(t *testing.T) {
	f := &fakeMeters{}
	rec := serveMeters(t, tenantGrants(authz.AssetManage), f, http.MethodPost, meterPath("/"+testMeterID.String()+"/readings"), `{"value":1250.5}`)
	if rec.Code != http.StatusBadRequest || f.calls != 0 {
		t.Errorf("status = %d (store calls %d), want 400", rec.Code, f.calls)
	}
}

func TestMeterErrorsMapToStatuses(t *testing.T) {
	tests := map[string]struct {
		err    error
		status int
		code   string
	}{
		"backwards":   {&meters.FieldsError{Fields: map[string]string{"value": "backwards"}}, http.StatusUnprocessableEntity, "validation_failed"},
		"not found":   {meters.ErrNotFound, http.StatusNotFound, "not_found"},
		"written off": {meters.ErrLocked, http.StatusConflict, "locked"},
		"too many":    {meters.ErrTooMany, http.StatusConflict, "too_many_meters"},
		"name taken":  {meters.ErrNameTaken, http.StatusConflict, "meter_name_taken"},
		"raced":       {meters.ErrConflict, http.StatusConflict, "meter_changed"},
		"busy":        {meters.ErrBusy, http.StatusServiceUnavailable, "busy"},
		"timeout":     {context.DeadlineExceeded, http.StatusServiceUnavailable, "unavailable"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			rec := serveMeters(t, tenantGrants(authz.AssetManage), &fakeMeters{err: tc.err}, http.MethodPost, meterPath("/"+testMeterID.String()+"/readings"), `{"value":"1"}`)
			if rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.code) {
				t.Errorf("status = %d body %s, want %d %s", rec.Code, rec.Body, tc.status, tc.code)
			}
		})
	}
}

func TestMeterIDsThatCannotExistAre404(t *testing.T) {
	f := &fakeMeters{}
	if rec := serveMeters(t, tenantGrants(authz.AssetRead), f, http.MethodGet, meterPath("/not-a-uuid/readings"), ""); rec.Code != http.StatusNotFound || f.calls != 0 {
		t.Errorf("status = %d (calls %d), want 404", rec.Code, f.calls)
	}
}

func TestMeterReadingsPaging(t *testing.T) {
	g := tenantGrants(authz.AssetRead)
	f := &fakeMeters{}
	rec := serveMeters(t, g, f, http.MethodGet, meterPath("/"+testMeterID.String()+"/readings?cursor=7&limit=10"), "")
	if rec.Code != http.StatusOK || f.got.page != 7 || f.got.limit != 10 || !strings.Contains(rec.Body.String(), `"next_cursor":1`) {
		t.Errorf("status = %d page %d limit %d body %s", rec.Code, f.got.page, f.got.limit, rec.Body)
	}
	for _, q := range []string{"cursor=0", "cursor=abc", "cursor=-1", "limit=0", "limit=101", "limit=x"} {
		if rec := serveMeters(t, g, &fakeMeters{}, http.MethodGet, meterPath("/"+testMeterID.String()+"/readings?"+q), ""); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("?%s = %d, want 422", q, rec.Code)
		}
	}
}
