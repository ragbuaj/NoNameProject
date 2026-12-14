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
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/auth"
	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/approvals"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/disposals"
	"github.com/ragbuaj/NoNameProject/backend/internal/storage"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

type fakeDisposals struct {
	mu              sync.Mutex
	err             error
	rows            map[uuid.UUID]disposals.Disposal
	summary         disposals.Summary
	lastReadScope   authz.Scoped
	lastCreateScope authz.Scoped
	lastWriteScope  authz.Scoped
	lastFilter      disposals.ListFilter
	lastCreate      disposals.CreateInput
	lastVersion     int32
}

func (f *fakeDisposals) put(d disposals.Disposal) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.rows == nil {
		f.rows = map[uuid.UUID]disposals.Disposal{}
	}
	f.rows[d.ID] = d
}

func (f *fakeDisposals) List(_ context.Context, scope authz.Scoped, filter disposals.ListFilter) (disposals.ListResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastReadScope = scope
	f.lastFilter = filter
	if f.err != nil {
		return disposals.ListResult{}, f.err
	}
	items := make([]disposals.Disposal, 0, len(f.rows))
	for _, d := range f.rows {
		items = append(items, d)
	}
	return disposals.ListResult{
		Items:   items,
		Total:   len(items),
		Summary: f.summary,
	}, nil
}

func (f *fakeDisposals) Get(_ context.Context, scope authz.Scoped, id uuid.UUID) (disposals.Disposal, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastReadScope = scope
	if f.err != nil {
		return disposals.Disposal{}, f.err
	}
	d, ok := f.rows[id]
	if !ok {
		return disposals.Disposal{}, disposals.ErrNotFound
	}
	return d, nil
}

func (f *fakeDisposals) Create(_ context.Context, assetScope authz.Scoped, actor uuid.UUID, in disposals.CreateInput) (disposals.Disposal, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastCreateScope = assetScope
	f.lastCreate = in
	if f.err != nil {
		return disposals.Disposal{}, f.err
	}
	now := time.Now().UTC()
	id := uuid.New()
	acqCost := "25000000.00"
	d := disposals.Disposal{
		ID:              id,
		DisposalNo:      "DSP-20260418-ABCD1234",
		CompanyID:       companyID,
		SiteID:          uuid.New(),
		SiteCode:        "S-A",
		SiteName:        "Site A",
		DepartmentID:    uuid.New(),
		DepartmentName:  "Operations",
		AssetID:         in.AssetID,
		AssetCode:       "AST-001",
		AssetName:       "Genset 100kVA",
		AssetStatus:     "AKTIF",
		CategoryID:      uuid.New(),
		CategoryName:    "Mesin",
		LocationName:    "Gudang A",
		AcquisitionCost: &acqCost,
		ComponentCount:  2,
		Method:          in.Method,
		ComponentAction: in.ComponentAction,
		Status:          disposals.StatusDraft,
		Reason:          in.Reason,
		ProceedsAmount:  in.ProceedsAmount,
		RecipientName:   in.RecipientName,
		DisposalDate:    in.DisposalDate,
		RequestedBy:     actor,
		RequestedByName: "Pemohon",
		Version:         1,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if f.rows == nil {
		f.rows = map[uuid.UUID]disposals.Disposal{}
	}
	f.rows[id] = d
	return d, nil
}

func (f *fakeDisposals) Submit(_ context.Context, scope authz.Scoped, _ uuid.UUID, id uuid.UUID, version int32) (disposals.Disposal, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastWriteScope = scope
	f.lastVersion = version
	if f.err != nil {
		return disposals.Disposal{}, f.err
	}
	d, ok := f.rows[id]
	if !ok {
		return disposals.Disposal{}, disposals.ErrNotFound
	}
	if d.Version != version {
		return disposals.Disposal{}, disposals.ErrVersionConflict
	}
	now := time.Now().UTC()
	reqID := uuid.New()
	d.Status = disposals.StatusDiajukan
	d.CurrentApprovalRequestID = &reqID
	d.SubmittedAt = &now
	d.Version++
	d.UpdatedAt = now
	f.rows[id] = d
	return d, nil
}

func (f *fakeDisposals) Cancel(_ context.Context, scope authz.Scoped, _ uuid.UUID, id uuid.UUID, version int32) (disposals.Disposal, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastWriteScope = scope
	f.lastVersion = version
	if f.err != nil {
		return disposals.Disposal{}, f.err
	}
	d, ok := f.rows[id]
	if !ok {
		return disposals.Disposal{}, disposals.ErrNotFound
	}
	if d.Version != version {
		return disposals.Disposal{}, disposals.ErrVersionConflict
	}
	d.Status = disposals.StatusDibatalkan
	d.Version++
	d.UpdatedAt = time.Now().UTC()
	f.rows[id] = d
	return d, nil
}

func serveDisposals(t *testing.T, g authz.Grants, disp *fakeDisposals, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	quiet := slog.New(slog.DiscardHandler)
	authn := auth.Middleware(
		fixedVerifier{auth.Identity{Subject: "s", Tenant: tenant.MustParse(testTenant)}},
		fixedResolver{auth.User{ID: actorID}},
		quiet,
	)
	h := NewRouter(fakePinger{}, authn, &fakeOrg{}, &fakeAccess{grants: g}, &fakeEmployees{}, &fakeCategories{}, &fakeLocations{},
		&fakeVendors{}, &fakeTenantConfig{}, &fakeAssets{}, &fakeAttachments{}, &fakeMeters{}, &fakeImports{}, &fakeOnboarding{},
		&fakeApprovals{}, &fakeWorkRequests{}, &fakeWorkOrders{}, &fakeJobTemplates{}, &fakePM{}, &fakeTransfers{}, disp, &fakeStocktakes{}, &fakeStock{}, storage.NewMemory(), "https://app.test", quiet)
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer x")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestDisposalsRBAC(t *testing.T) {
	disp := &fakeDisposals{}
	id := uuid.New()
	disp.put(disposals.Disposal{
		ID:              id,
		DisposalNo:      "DSP-20260418-0001",
		CompanyID:       companyID,
		SiteID:          uuid.New(),
		DepartmentID:    uuid.New(),
		Method:          disposals.MethodScrapped,
		ComponentAction: disposals.ComponentDisposeWithParent,
		Status:          disposals.StatusDraft,
		Version:         1,
	})

	reqGrant := tenantGrants(authz.AssetDisposalRequest)
	manageGrant := tenantGrants(authz.AssetManage)
	readGrant := tenantGrants(authz.AssetRead)
	unrelated := tenantGrants(authz.WORead)
	none := authz.Grants{}

	createBody := fmt.Sprintf(`{"asset_id":%q,"method":"SCRAPPED","reason":"Rusak total"}`, uuid.NewString())
	verBody := `{"version":1}`

	cases := []struct {
		name   string
		grants authz.Grants
		method string
		path   string
		body   string
		want   int
	}{
		{"list with asset.read", readGrant, "GET", "/api/v1/disposals", "", http.StatusOK},
		{"list with asset.manage", manageGrant, "GET", "/api/v1/disposals", "", http.StatusOK},
		{"list with asset.disposal.request", reqGrant, "GET", "/api/v1/disposals", "", http.StatusOK},
		{"list with unrelated", unrelated, "GET", "/api/v1/disposals", "", http.StatusForbidden},
		{"list with none", none, "GET", "/api/v1/disposals", "", http.StatusForbidden},

		{"get with asset.read", readGrant, "GET", "/api/v1/disposals/" + id.String(), "", http.StatusOK},
		{"get with unrelated", unrelated, "GET", "/api/v1/disposals/" + id.String(), "", http.StatusForbidden},

		{"create with asset.read forbidden", readGrant, "POST", "/api/v1/disposals", createBody, http.StatusForbidden},
		{"create with asset.disposal.request", reqGrant, "POST", "/api/v1/disposals", createBody, http.StatusCreated},
		{"create with asset.manage", manageGrant, "POST", "/api/v1/disposals", createBody, http.StatusCreated},

		{"submit with asset.read forbidden", readGrant, "POST", "/api/v1/disposals/" + id.String() + "/submit", verBody, http.StatusForbidden},
		{"cancel with asset.read forbidden", readGrant, "POST", "/api/v1/disposals/" + id.String() + "/cancel", verBody, http.StatusForbidden},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := serveDisposals(t, tc.grants, disp, tc.method, tc.path, tc.body)
			if rec.Code != tc.want {
				t.Fatalf("%s %s = %d %s, want %d", tc.method, tc.path, rec.Code, rec.Body.String(), tc.want)
			}
		})
	}
}

func TestDisposalsLifecycleAndScopes(t *testing.T) {
	disp := &fakeDisposals{
		summary: disposals.Summary{
			TotalDraft:    2,
			TotalPending:  1,
			TotalApproved: 3,
			TotalRejected: 1,
		},
	}
	siteID := uuid.New()
	assetID := uuid.New()
	siteGrants := transferSiteGrants(siteID, authz.AssetDisposalRequest)

	// 1. Create
	createPayload := fmt.Sprintf(`{
		"asset_id": %q,
		"method": "SOLD",
		"component_action": "DETACH_IDLE",
		"reason": "Melebihi umur ekonomis",
		"proceeds_amount": "5000000.00",
		"recipient_name": "PT Pembeli Aset",
		"disposal_date": "2026-04-20"
	}`, assetID)
	rec := serveDisposals(t, siteGrants, disp, "POST", "/api/v1/disposals", createPayload)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	var created disposalJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.Status != disposals.StatusDraft || created.Version != 1 || created.Method != disposals.MethodSold || created.ComponentAction != disposals.ComponentDetachIdle {
		t.Fatalf("unexpected created disposal: %+v", created)
	}
	if created.DisposalDate == nil || *created.DisposalDate != "2026-04-20" {
		t.Fatalf("disposal_date = %v, want 2026-04-20", created.DisposalDate)
	}
	if sql := renderScopeSQL(disp.lastCreateScope); !strings.Contains(sql, "a.site_id") {
		t.Errorf("create scope SQL = %q, want a.site_id", sql)
	}

	// 2. Get + invalid path ID
	rec = serveDisposals(t, siteGrants, disp, "GET", "/api/v1/disposals/"+created.ID.String(), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get = %d %s", rec.Code, rec.Body.String())
	}
	if sql := renderScopeSQL(disp.lastReadScope); !strings.Contains(sql, "d.site_id") {
		t.Errorf("read scope SQL = %q, want d.site_id", sql)
	}
	rec = serveDisposals(t, siteGrants, disp, "GET", "/api/v1/disposals/not-a-uuid", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("get invalid id = %d, want 404", rec.Code)
	}

	// 3. List with filters
	listPath := fmt.Sprintf("/api/v1/disposals?status=DRAFT&method=SOLD&site_id=%s&asset_id=%s&q=genset&limit=25&offset=10",
		siteID, assetID)
	rec = serveDisposals(t, siteGrants, disp, "GET", listPath, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d %s", rec.Code, rec.Body.String())
	}
	var listResp struct {
		Summary disposalSummaryJSON `json:"summary"`
		Items   []disposalJSON      `json:"items"`
		Total   int                 `json:"total"`
		Limit   int                 `json:"limit"`
		Offset  int                 `json:"offset"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if listResp.Summary.TotalDraft != 2 || listResp.Summary.TotalApproved != 3 || listResp.Limit != 25 || listResp.Offset != 10 {
		t.Fatalf("unexpected list response: %+v", listResp)
	}
	if disp.lastFilter.Status != disposals.StatusDraft ||
		disp.lastFilter.Method != disposals.MethodSold ||
		disp.lastFilter.SiteID != siteID ||
		disp.lastFilter.AssetID != assetID ||
		disp.lastFilter.Query != "genset" ||
		disp.lastFilter.Limit != 25 ||
		disp.lastFilter.Offset != 10 {
		t.Fatalf("unexpected filter: %+v", disp.lastFilter)
	}

	// 4. Submit
	rec = serveDisposals(t, siteGrants, disp, "POST", "/api/v1/disposals/"+created.ID.String()+"/submit", `{"version":1}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("submit = %d %s", rec.Code, rec.Body.String())
	}
	if sql := renderScopeSQL(disp.lastWriteScope); !strings.Contains(sql, "d.site_id") {
		t.Errorf("submit scope SQL = %q, want d.site_id", sql)
	}

	// 5. Cancel
	cancelID := uuid.New()
	disp.put(disposals.Disposal{
		ID:              cancelID,
		CompanyID:       companyID,
		SiteID:          siteID,
		DepartmentID:    uuid.New(),
		Method:          disposals.MethodScrapped,
		ComponentAction: disposals.ComponentDisposeWithParent,
		Status:          disposals.StatusDraft,
		Version:         1,
	})
	rec = serveDisposals(t, siteGrants, disp, "POST", "/api/v1/disposals/"+cancelID.String()+"/cancel", `{"version":1}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("cancel = %d %s", rec.Code, rec.Body.String())
	}
	if sql := renderScopeSQL(disp.lastWriteScope); !strings.Contains(sql, "d.site_id") {
		t.Errorf("cancel scope SQL = %q, want d.site_id", sql)
	}
}

func TestDisposalsCostRedaction(t *testing.T) {
	siteA := uuid.New()
	siteB := uuid.New()
	deptA := uuid.New()
	deptB := uuid.New()
	acqA := "15000000.00"
	procA := "3500000.00"
	acqB := "22000000.00"
	procB := "4100000.00"

	idA := uuid.New()
	idB := uuid.New()
	disp := &fakeDisposals{}
	disp.put(disposals.Disposal{
		ID:              idA,
		DisposalNo:      "DSP-A",
		CompanyID:       companyID,
		SiteID:          siteA,
		DepartmentID:    deptA,
		AcquisitionCost: &acqA,
		ProceedsAmount:  &procA,
		Method:          disposals.MethodSold,
		ComponentAction: disposals.ComponentDisposeWithParent,
		Status:          disposals.StatusDraft,
		Version:         1,
	})
	disp.put(disposals.Disposal{
		ID:              idB,
		DisposalNo:      "DSP-B",
		CompanyID:       companyID,
		SiteID:          siteB,
		DepartmentID:    deptB,
		AcquisitionCost: &acqB,
		ProceedsAmount:  &procB,
		Method:          disposals.MethodSold,
		ComponentAction: disposals.ComponentDisposeWithParent,
		Status:          disposals.StatusDraft,
		Version:         1,
	})

	// 1. Without asset.cost.read -> redacted on GET list and GET by id
	noCost := tenantGrants(authz.AssetRead)
	for _, path := range []string{"/api/v1/disposals", "/api/v1/disposals/" + idA.String()} {
		body := serveDisposals(t, noCost, disp, "GET", path, "").Body.String()
		if strings.Contains(body, "acquisition_cost") || strings.Contains(body, "proceeds_amount") ||
			strings.Contains(body, acqA) || strings.Contains(body, procA) {
			t.Errorf("GET %s without asset.cost.read leaked monetary fields: %s", path, body)
		}
	}

	// 2. With tenant-wide asset.cost.read -> present on GET list and GET by id
	withCost := tenantGrants(authz.AssetRead, authz.AssetCostRead)
	for _, path := range []string{"/api/v1/disposals", "/api/v1/disposals/" + idA.String()} {
		body := serveDisposals(t, withCost, disp, "GET", path, "").Body.String()
		if !strings.Contains(body, `"acquisition_cost":"15000000.00"`) || !strings.Contains(body, `"proceeds_amount":"3500000.00"`) {
			t.Errorf("GET %s with asset.cost.read hid monetary fields: %s", path, body)
		}
	}

	// 3. Per-record redaction: tenant-wide asset.read + siteA-only asset.cost.read
	mixedGrants := authz.NewGrants([]authz.Grant{
		{
			Permission: authz.AssetRead,
			DataScope:  authz.DataScopeAll,
			Scope:      authz.Scope{Type: authz.ScopeTenant, DepartmentMode: authz.DeptAll},
		},
		{
			Permission: authz.AssetCostRead,
			DataScope:  authz.DataScopeAll,
			Scope:      authz.Scope{Type: authz.ScopeSite, CompanyID: companyID, SiteID: siteA, DepartmentMode: authz.DeptAll},
			Sites:      []uuid.UUID{siteA},
		},
	})
	rec := serveDisposals(t, mixedGrants, disp, "GET", "/api/v1/disposals", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("mixed list = %d %s", rec.Code, rec.Body.String())
	}
	var listResp struct {
		Items []disposalJSON `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Items) != 2 {
		t.Fatalf("items = %d, want 2", len(listResp.Items))
	}
	for _, item := range listResp.Items {
		switch item.ID {
		case idA:
			if item.AcquisitionCost == nil || *item.AcquisitionCost != acqA || item.ProceedsAmount == nil || *item.ProceedsAmount != procA {
				t.Errorf("site A record should expose costs, got acq=%v proc=%v", item.AcquisitionCost, item.ProceedsAmount)
			}
		case idB:
			if item.AcquisitionCost != nil || item.ProceedsAmount != nil {
				t.Errorf("site B record should redact costs, got acq=%v proc=%v", item.AcquisitionCost, item.ProceedsAmount)
			}
		}
	}
}

func TestDisposalsQueryValidation(t *testing.T) {
	grants := tenantGrants(authz.AssetRead)
	cases := []struct {
		name  string
		query string
		field string
	}{
		{"invalid status", "?status=UNKNOWN", "status"},
		{"invalid method", "?method=BURNED", "method"},
		{"invalid site_id", "?site_id=bad", "site_id"},
		{"invalid asset_id", "?asset_id=bad", "asset_id"},
		{"limit zero", "?limit=0", "limit"},
		{"limit over max", "?limit=201", "limit"},
		{"negative offset", "?offset=-1", "offset"},
		{"offset over max", "?offset=100001", "offset"},
		{"q too long", "?q=" + strings.Repeat("a", 101), "q"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := serveDisposals(t, grants, &fakeDisposals{}, "GET", "/api/v1/disposals"+tc.query, "")
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d %s, want 400", rec.Code, rec.Body.String())
			}
			var got errorResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if got.Error != "invalid_request" || got.Fields[tc.field] == "" {
				t.Fatalf("got %+v, want invalid_request with field %q", got, tc.field)
			}
		})
	}
}

func TestDisposalsBodyValidation(t *testing.T) {
	grants := tenantGrants(authz.AssetDisposalRequest)
	id := uuid.New()

	// Unknown field -> 400 invalid_json
	rec := serveDisposals(t, grants, &fakeDisposals{}, "POST", "/api/v1/disposals", `{"unknown_field":1}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown field = %d %s, want 400", rec.Code, rec.Body.String())
	}

	// Empty create body -> 422 with required fields
	rec = serveDisposals(t, grants, &fakeDisposals{}, "POST", "/api/v1/disposals", `{}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty create = %d %s, want 422", rec.Code, rec.Body.String())
	}
	var errResp errorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"asset_id", "method", "reason"} {
		if errResp.Fields[field] == "" {
			t.Errorf("missing validation error for %q: %+v", field, errResp.Fields)
		}
	}

	// Invalid field values in create body
	rec = serveDisposals(t, grants, &fakeDisposals{}, "POST", "/api/v1/disposals", `{
		"asset_id": "bad",
		"method": "INVALID",
		"component_action": "INVALID",
		"reason": "ok",
		"proceeds_amount": "-100",
		"disposal_date": "2026-02-30"
	}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid create fields = %d %s, want 422", rec.Code, rec.Body.String())
	}
	errResp = errorResponse{}
	_ = json.Unmarshal(rec.Body.Bytes(), &errResp)
	for _, field := range []string{"asset_id", "method", "component_action", "proceeds_amount", "disposal_date"} {
		if errResp.Fields[field] == "" {
			t.Errorf("expected field error for %q, got %+v", field, errResp.Fields)
		}
	}

	// Missing version on submit/cancel
	for _, suffix := range []string{"/submit", "/cancel"} {
		rec = serveDisposals(t, grants, &fakeDisposals{}, "POST", "/api/v1/disposals/"+id.String()+suffix, `{}`)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s missing version = %d %s, want 422", suffix, rec.Code, rec.Body.String())
		}
	}
}

func TestDisposalsErrorMapping(t *testing.T) {
	grants := tenantGrants(authz.AssetDisposalRequest)
	id := uuid.New()

	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantError  string
		wantField  string
		wantRetry  string
	}{
		{"not found", disposals.ErrNotFound, http.StatusNotFound, "not_found", "", ""},
		{"validation error", &disposals.ValidationError{Fields: map[string]string{"asset_id": "currently_loaned"}}, http.StatusUnprocessableEntity, "validation_failed", "asset_id", ""},
		{"generic validation", disposals.ErrValidation, http.StatusUnprocessableEntity, "validation_failed", "", ""},
		{"version conflict", disposals.ErrVersionConflict, http.StatusConflict, "version_conflict", "", ""},
		{"invalid status", disposals.ErrInvalidStatus, http.StatusConflict, "invalid_status", "", ""},
		{"no approval rule", disposals.ErrNoApprovalRule, http.StatusConflict, "no_approval_rule", "", ""},
		{"asset already disposed", disposals.ErrAssetAlreadyDisposed, http.StatusConflict, "asset_already_disposed", "", ""},
		{"asset in active disposal", disposals.ErrAssetInActiveDisposal, http.StatusConflict, "asset_in_active_disposal", "", ""},
		{"already pending", approvals.ErrAlreadyPending, http.StatusConflict, "already_pending", "", ""},
		{"self approval", approvals.ErrSelfApproval, http.StatusForbidden, "self_approval_forbidden", "", ""},
		{"busy", disposals.ErrBusy, http.StatusServiceUnavailable, "busy", "", "1"},
		{"deadline exceeded", context.DeadlineExceeded, http.StatusServiceUnavailable, "unavailable", "", ""},
		{"unexpected", errors.New("boom"), http.StatusInternalServerError, "internal", "", ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := serveDisposals(t, grants, &fakeDisposals{err: tc.err}, "GET", "/api/v1/disposals/"+id.String(), "")
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d %s, want %d", rec.Code, rec.Body.String(), tc.wantStatus)
			}
			var got errorResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if got.Error != tc.wantError {
				t.Errorf("error = %q, want %q", got.Error, tc.wantError)
			}
			if tc.wantField != "" && got.Fields[tc.wantField] == "" {
				t.Errorf("expected field error %q, got %+v", tc.wantField, got.Fields)
			}
			if tc.wantRetry != "" && rec.Header().Get("Retry-After") != tc.wantRetry {
				t.Errorf("Retry-After = %q, want %q", rec.Header().Get("Retry-After"), tc.wantRetry)
			}
		})
	}
}
