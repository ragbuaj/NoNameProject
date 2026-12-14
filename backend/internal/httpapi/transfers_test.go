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
	"github.com/ragbuaj/NoNameProject/backend/internal/db/transfers"
	"github.com/ragbuaj/NoNameProject/backend/internal/storage"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

type fakeTransfers struct {
	mu              sync.Mutex
	err             error
	rows            map[uuid.UUID]transfers.TransferDetail
	summary         transfers.Summary
	lastReadScope   authz.Scoped
	lastCreateScope authz.Scoped
	lastOriginScope authz.Scoped
	lastDestScope   authz.Scoped
	lastFilter      transfers.ListFilter
	lastCreate      transfers.CreateInput
	lastShip        transfers.ShipInput
	lastReceive     transfers.ReceiveInput
	lastVersion     int32
}

func (f *fakeTransfers) put(d transfers.TransferDetail) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.rows == nil {
		f.rows = map[uuid.UUID]transfers.TransferDetail{}
	}
	f.rows[d.ID] = d
}

func (f *fakeTransfers) List(_ context.Context, scope authz.Scoped, filter transfers.ListFilter) (transfers.ListResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastReadScope = scope
	f.lastFilter = filter
	if f.err != nil {
		return transfers.ListResult{}, f.err
	}
	items := make([]transfers.Transfer, 0, len(f.rows))
	for _, d := range f.rows {
		items = append(items, d.Transfer)
	}
	return transfers.ListResult{
		Items:   items,
		Total:   len(items),
		Summary: f.summary,
	}, nil
}

func (f *fakeTransfers) Get(_ context.Context, scope authz.Scoped, id uuid.UUID) (transfers.TransferDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastReadScope = scope
	if f.err != nil {
		return transfers.TransferDetail{}, f.err
	}
	d, ok := f.rows[id]
	if !ok {
		return transfers.TransferDetail{}, transfers.ErrNotFound
	}
	return d, nil
}

func (f *fakeTransfers) Create(_ context.Context, assetScope authz.Scoped, actor uuid.UUID, in transfers.CreateInput) (transfers.TransferDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastCreateScope = assetScope
	f.lastCreate = in
	if f.err != nil {
		return transfers.TransferDetail{}, f.err
	}
	now := time.Now().UTC()
	id := uuid.New()
	lines := make([]transfers.TransferLine, len(in.Lines))
	for i, ln := range in.Lines {
		lines[i] = transfers.TransferLine{
			ID:               uuid.New(),
			TransferID:       id,
			AssetID:          ln.AssetID,
			AssetCode:        fmt.Sprintf("AST-%03d", i+1),
			AssetName:        "Genset 100kVA",
			AssetStatus:      "AKTIF",
			FromLocationID:   uuid.New(),
			FromLocationName: "Gudang A",
			FromDepartmentID: uuid.New(),
			Notes:            ln.Notes,
			CreatedAt:        now,
		}
	}
	d := transfers.TransferDetail{
		Transfer: transfers.Transfer{
			ID:                    id,
			TransferNo:            "MUT-20260418-ABCD1234",
			CompanyID:             companyID,
			FromSiteID:            uuid.New(),
			FromSiteCode:          "S-A",
			FromSiteName:          "Site A",
			ToSiteID:              in.ToSiteID,
			ToSiteCode:            "S-B",
			ToSiteName:            "Site B",
			ToLocationID:          in.ToLocationID,
			ToLocationName:        "Gudang B",
			ToDepartmentID:        in.ToDepartmentID,
			ToCustodianEmployeeID: in.ToCustodianEmployeeID,
			Status:                transfers.StatusDraft,
			Reason:                in.Reason,
			RequestedBy:           actor,
			RequestedByName:       "Pemohon",
			LineCount:             len(lines),
			Version:               1,
			CreatedAt:             now,
			UpdatedAt:             now,
		},
		Lines: lines,
	}
	if f.rows == nil {
		f.rows = map[uuid.UUID]transfers.TransferDetail{}
	}
	f.rows[id] = d
	return d, nil
}

func (f *fakeTransfers) Submit(_ context.Context, originScope authz.Scoped, _ uuid.UUID, id uuid.UUID, version int32) (transfers.TransferDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastOriginScope = originScope
	f.lastVersion = version
	if f.err != nil {
		return transfers.TransferDetail{}, f.err
	}
	d, ok := f.rows[id]
	if !ok {
		return transfers.TransferDetail{}, transfers.ErrNotFound
	}
	if d.Version != version {
		return transfers.TransferDetail{}, transfers.ErrVersionConflict
	}
	now := time.Now().UTC()
	reqID := uuid.New()
	d.Status = transfers.StatusDiajukan
	d.CurrentApprovalRequestID = &reqID
	d.SubmittedAt = &now
	d.Version++
	d.UpdatedAt = now
	f.rows[id] = d
	return d, nil
}

func (f *fakeTransfers) Ship(_ context.Context, originScope authz.Scoped, actor, id uuid.UUID, in transfers.ShipInput) (transfers.TransferDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastOriginScope = originScope
	f.lastShip = in
	if f.err != nil {
		return transfers.TransferDetail{}, f.err
	}
	d, ok := f.rows[id]
	if !ok {
		return transfers.TransferDetail{}, transfers.ErrNotFound
	}
	if d.Version != in.Version {
		return transfers.TransferDetail{}, transfers.ErrVersionConflict
	}
	now := time.Now().UTC()
	d.Status = transfers.StatusDalamPerjalanan
	d.ShippingRef = in.ShippingRef
	d.ShippedAt = &now
	d.ShippedBy = &actor
	d.Version++
	d.UpdatedAt = now
	f.rows[id] = d
	return d, nil
}

func (f *fakeTransfers) Receive(_ context.Context, destScope authz.Scoped, actor, id uuid.UUID, in transfers.ReceiveInput) (transfers.TransferDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastDestScope = destScope
	f.lastReceive = in
	if f.err != nil {
		return transfers.TransferDetail{}, f.err
	}
	d, ok := f.rows[id]
	if !ok {
		return transfers.TransferDetail{}, transfers.ErrNotFound
	}
	if d.Version != in.Version {
		return transfers.TransferDetail{}, transfers.ErrVersionConflict
	}
	now := time.Now().UTC()
	d.Status = transfers.StatusDiterima
	d.HandoverNotes = in.HandoverNotes
	d.ReceivedAt = &now
	d.ReceivedBy = &actor
	d.Version++
	d.UpdatedAt = now
	f.rows[id] = d
	return d, nil
}

func (f *fakeTransfers) Cancel(_ context.Context, originScope authz.Scoped, _ uuid.UUID, id uuid.UUID, version int32) (transfers.TransferDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastOriginScope = originScope
	f.lastVersion = version
	if f.err != nil {
		return transfers.TransferDetail{}, f.err
	}
	d, ok := f.rows[id]
	if !ok {
		return transfers.TransferDetail{}, transfers.ErrNotFound
	}
	if d.Version != version {
		return transfers.TransferDetail{}, transfers.ErrVersionConflict
	}
	d.Status = transfers.StatusDibatalkan
	d.Version++
	d.UpdatedAt = time.Now().UTC()
	f.rows[id] = d
	return d, nil
}

func serveTransfers(t *testing.T, g authz.Grants, tr *fakeTransfers, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	quiet := slog.New(slog.DiscardHandler)
	authn := auth.Middleware(
		fixedVerifier{auth.Identity{Subject: "s", Tenant: tenant.MustParse(testTenant)}},
		fixedResolver{auth.User{ID: actorID}},
		quiet,
	)
	h := NewRouter(fakePinger{}, authn, &fakeOrg{}, &fakeAccess{grants: g}, &fakeEmployees{}, &fakeCategories{}, &fakeLocations{},
		&fakeVendors{}, &fakeTenantConfig{}, &fakeAssets{}, &fakeAttachments{}, &fakeMeters{}, &fakeImports{}, &fakeOnboarding{},
		&fakeApprovals{}, &fakeWorkRequests{}, &fakeWorkOrders{}, &fakeJobTemplates{}, &fakePM{}, tr, &fakeDisposals{}, &fakeStocktakes{}, &fakeStock{}, storage.NewMemory(), "https://app.test", quiet)
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer x")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func transferSiteGrants(siteID uuid.UUID, perms ...authz.Permission) authz.Grants {
	list := make([]authz.Grant, len(perms))
	for i, p := range perms {
		list[i] = authz.Grant{
			Permission: p,
			DataScope:  authz.DataScopeAll,
			Scope: authz.Scope{
				Type:           authz.ScopeSite,
				CompanyID:      companyID,
				SiteID:         siteID,
				DepartmentMode: authz.DeptAll,
			},
			Sites: []uuid.UUID{siteID},
		}
	}
	return authz.NewGrants(list)
}

func renderScopeSQL(s authz.Scoped) string {
	n := 0
	return s.SQL(func(any) string {
		n++
		return fmt.Sprintf("$%d", n)
	})
}

func TestTransfersRBAC(t *testing.T) {
	tr := &fakeTransfers{}
	id := uuid.New()
	tr.put(transfers.TransferDetail{
		Transfer: transfers.Transfer{
			ID:         id,
			TransferNo: "MUT-20260418-0001",
			Status:     transfers.StatusDraft,
			Version:    1,
		},
	})

	reqGrant := tenantGrants(authz.AssetTransferRequest)
	manageGrant := tenantGrants(authz.AssetManage)
	readGrant := tenantGrants(authz.AssetRead)
	unrelated := tenantGrants(authz.WORead)
	none := authz.Grants{}

	createBody := fmt.Sprintf(`{"to_site_id":%q,"to_location_id":%q,"reason":"Relokasi","lines":[{"asset_id":%q}]}`,
		uuid.NewString(), uuid.NewString(), uuid.NewString())
	verBody := `{"version":1}`

	cases := []struct {
		name   string
		grants authz.Grants
		method string
		path   string
		body   string
		want   int
	}{
		{"list with asset.read", readGrant, "GET", "/api/v1/transfers", "", http.StatusOK},
		{"list with asset.manage", manageGrant, "GET", "/api/v1/transfers", "", http.StatusOK},
		{"list with asset.transfer.request", reqGrant, "GET", "/api/v1/transfers", "", http.StatusOK},
		{"list with unrelated", unrelated, "GET", "/api/v1/transfers", "", http.StatusForbidden},
		{"list with none", none, "GET", "/api/v1/transfers", "", http.StatusForbidden},

		{"get with asset.read", readGrant, "GET", "/api/v1/transfers/" + id.String(), "", http.StatusOK},
		{"get with unrelated", unrelated, "GET", "/api/v1/transfers/" + id.String(), "", http.StatusForbidden},

		{"create with asset.read forbidden", readGrant, "POST", "/api/v1/transfers", createBody, http.StatusForbidden},
		{"create with asset.transfer.request", reqGrant, "POST", "/api/v1/transfers", createBody, http.StatusCreated},
		{"create with asset.manage", manageGrant, "POST", "/api/v1/transfers", createBody, http.StatusCreated},

		{"submit with asset.read forbidden", readGrant, "POST", "/api/v1/transfers/" + id.String() + "/submit", verBody, http.StatusForbidden},
		{"ship with asset.read forbidden", readGrant, "POST", "/api/v1/transfers/" + id.String() + "/ship", verBody, http.StatusForbidden},
		{"receive with asset.read forbidden", readGrant, "POST", "/api/v1/transfers/" + id.String() + "/receive", verBody, http.StatusForbidden},
		{"cancel with asset.read forbidden", readGrant, "POST", "/api/v1/transfers/" + id.String() + "/cancel", verBody, http.StatusForbidden},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := serveTransfers(t, tc.grants, tr, tc.method, tc.path, tc.body)
			if rec.Code != tc.want {
				t.Fatalf("%s %s = %d %s, want %d", tc.method, tc.path, rec.Code, rec.Body.String(), tc.want)
			}
		})
	}
}

func TestTransfersLifecycleAndScopes(t *testing.T) {
	tr := &fakeTransfers{
		summary: transfers.Summary{
			TotalDraft:     2,
			TotalPending:   1,
			TotalApproved:  3,
			TotalInTransit: 1,
			TotalReceived:  4,
		},
	}
	originSite := uuid.New()
	destSite := uuid.New()
	destLoc := uuid.New()
	destDept := uuid.New()
	destCust := uuid.New()
	assetID := uuid.New()
	shipCondID := uuid.New()
	recvCondID := uuid.New()

	originGrants := transferSiteGrants(originSite, authz.AssetTransferRequest)
	destGrants := transferSiteGrants(destSite, authz.AssetManage)

	// 1. Create
	createPayload := fmt.Sprintf(`{
		"to_site_id": %q,
		"to_location_id": %q,
		"to_department_id": %q,
		"to_custodian_employee_id": %q,
		"reason": "Pemindahan genset ke cabang",
		"lines": [{"asset_id": %q, "notes": "Kabel lengkap"}]
	}`, destSite, destLoc, destDept, destCust, assetID)
	rec := serveTransfers(t, originGrants, tr, "POST", "/api/v1/transfers", createPayload)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	var created transferDetailJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.Status != transfers.StatusDraft || created.Version != 1 || len(created.Lines) != 1 {
		t.Fatalf("unexpected created transfer: %+v", created)
	}
	if sql := renderScopeSQL(tr.lastCreateScope); !strings.Contains(sql, "a.site_id") {
		t.Errorf("create scope SQL = %q, want a.site_id", sql)
	}

	// 2. Get + invalid path ID
	rec = serveTransfers(t, originGrants, tr, "GET", "/api/v1/transfers/"+created.ID.String(), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get = %d %s", rec.Code, rec.Body.String())
	}
	if sql := renderScopeSQL(tr.lastReadScope); !strings.Contains(sql, "t.from_site_id") || !strings.Contains(sql, "t.to_site_id") {
		t.Errorf("read scope SQL = %q, want both t.from_site_id and t.to_site_id", sql)
	}
	rec = serveTransfers(t, originGrants, tr, "GET", "/api/v1/transfers/not-a-uuid", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("get invalid id = %d, want 404", rec.Code)
	}

	// 3. List with filters
	listPath := fmt.Sprintf("/api/v1/transfers?status=DRAFT&from_site_id=%s&to_site_id=%s&site_id=%s&direction=outgoing&q=genset&limit=25&offset=10",
		originSite, destSite, originSite)
	rec = serveTransfers(t, originGrants, tr, "GET", listPath, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d %s", rec.Code, rec.Body.String())
	}
	var listResp struct {
		Summary transferSummaryJSON `json:"summary"`
		Items   []transferJSON      `json:"items"`
		Total   int                 `json:"total"`
		Limit   int                 `json:"limit"`
		Offset  int                 `json:"offset"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if listResp.Summary.TotalDraft != 2 || listResp.Summary.TotalReceived != 4 || listResp.Limit != 25 || listResp.Offset != 10 {
		t.Fatalf("unexpected list response: %+v", listResp)
	}
	if tr.lastFilter.Status != transfers.StatusDraft ||
		tr.lastFilter.FromSiteID != originSite ||
		tr.lastFilter.ToSiteID != destSite ||
		tr.lastFilter.SiteID != originSite ||
		tr.lastFilter.Direction != transfers.DirectionOutgoing ||
		tr.lastFilter.Query != "genset" ||
		tr.lastFilter.Limit != 25 ||
		tr.lastFilter.Offset != 10 {
		t.Fatalf("unexpected filter: %+v", tr.lastFilter)
	}

	// 4. Submit (origin scope)
	rec = serveTransfers(t, originGrants, tr, "POST", "/api/v1/transfers/"+created.ID.String()+"/submit", `{"version":1}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("submit = %d %s", rec.Code, rec.Body.String())
	}
	if sql := renderScopeSQL(tr.lastOriginScope); !strings.Contains(sql, "t.from_site_id") || strings.Contains(sql, "t.to_site_id") {
		t.Errorf("submit scope SQL = %q, want origin-only t.from_site_id", sql)
	}

	// 5. Ship (origin scope)
	shipPayload := fmt.Sprintf(`{"version":2,"shipping_ref":"SJ-001","line_conditions":[{"asset_id":%q,"shipped_condition_id":%q}]}`,
		assetID, shipCondID)
	rec = serveTransfers(t, originGrants, tr, "POST", "/api/v1/transfers/"+created.ID.String()+"/ship", shipPayload)
	if rec.Code != http.StatusOK {
		t.Fatalf("ship = %d %s", rec.Code, rec.Body.String())
	}
	if tr.lastShip.ShippingRef != "SJ-001" || len(tr.lastShip.LineConditions) != 1 || tr.lastShip.LineConditions[0].ShippedConditionID == nil || *tr.lastShip.LineConditions[0].ShippedConditionID != shipCondID {
		t.Fatalf("unexpected ship input: %+v", tr.lastShip)
	}
	if sql := renderScopeSQL(tr.lastOriginScope); !strings.Contains(sql, "t.from_site_id") || strings.Contains(sql, "t.to_site_id") {
		t.Errorf("ship scope SQL = %q, want origin-only t.from_site_id", sql)
	}

	// 6. Receive (destination scope)
	receivePayload := fmt.Sprintf(`{"version":3,"handover_notes":"Diterima utuh","line_conditions":[{"asset_id":%q,"received_condition_id":%q,"notes":"Baik"}]}`,
		assetID, recvCondID)
	rec = serveTransfers(t, destGrants, tr, "POST", "/api/v1/transfers/"+created.ID.String()+"/receive", receivePayload)
	if rec.Code != http.StatusOK {
		t.Fatalf("receive = %d %s", rec.Code, rec.Body.String())
	}
	if tr.lastReceive.HandoverNotes != "Diterima utuh" || len(tr.lastReceive.LineConditions) != 1 || tr.lastReceive.LineConditions[0].ReceivedConditionID == nil || *tr.lastReceive.LineConditions[0].ReceivedConditionID != recvCondID {
		t.Fatalf("unexpected receive input: %+v", tr.lastReceive)
	}
	if sql := renderScopeSQL(tr.lastDestScope); !strings.Contains(sql, "t.to_site_id") || strings.Contains(sql, "t.from_site_id") {
		t.Errorf("receive scope SQL = %q, want destination-only t.to_site_id", sql)
	}

	// 7. Cancel (origin scope)
	cancelID := uuid.New()
	tr.put(transfers.TransferDetail{
		Transfer: transfers.Transfer{ID: cancelID, Status: transfers.StatusDraft, Version: 1},
	})
	rec = serveTransfers(t, originGrants, tr, "POST", "/api/v1/transfers/"+cancelID.String()+"/cancel", `{"version":1}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("cancel = %d %s", rec.Code, rec.Body.String())
	}
	if sql := renderScopeSQL(tr.lastOriginScope); !strings.Contains(sql, "t.from_site_id") || strings.Contains(sql, "t.to_site_id") {
		t.Errorf("cancel scope SQL = %q, want origin-only t.from_site_id", sql)
	}
}

func TestTransfersQueryValidation(t *testing.T) {
	grants := tenantGrants(authz.AssetRead)
	cases := []struct {
		name  string
		query string
		field string
	}{
		{"invalid status", "?status=UNKNOWN", "status"},
		{"invalid from_site_id", "?from_site_id=bad", "from_site_id"},
		{"invalid to_site_id", "?to_site_id=bad", "to_site_id"},
		{"invalid site_id", "?site_id=bad", "site_id"},
		{"invalid direction", "?direction=sideways", "direction"},
		{"direction without site_id", "?direction=incoming", "site_id"},
		{"limit zero", "?limit=0", "limit"},
		{"limit over max", "?limit=201", "limit"},
		{"negative offset", "?offset=-1", "offset"},
		{"q too long", "?q=" + strings.Repeat("a", 101), "q"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := serveTransfers(t, grants, &fakeTransfers{}, "GET", "/api/v1/transfers"+tc.query, "")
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

func TestTransfersBodyValidation(t *testing.T) {
	grants := tenantGrants(authz.AssetTransferRequest)
	id := uuid.New()

	// Unknown field -> 400 invalid_json
	rec := serveTransfers(t, grants, &fakeTransfers{}, "POST", "/api/v1/transfers", `{"unknown_field":1}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown field = %d %s, want 400", rec.Code, rec.Body.String())
	}

	// Empty create body -> 422 with required fields
	rec = serveTransfers(t, grants, &fakeTransfers{}, "POST", "/api/v1/transfers", `{}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty create = %d %s, want 422", rec.Code, rec.Body.String())
	}
	var errResp errorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"to_site_id", "to_location_id", "reason", "lines"} {
		if errResp.Fields[field] == "" {
			t.Errorf("missing validation error for %q: %+v", field, errResp.Fields)
		}
	}

	// Invalid UUID in create body
	rec = serveTransfers(t, grants, &fakeTransfers{}, "POST", "/api/v1/transfers",
		`{"to_site_id":"bad","to_location_id":"bad","reason":"ok","lines":[{"asset_id":"bad"}]}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid uuids = %d %s, want 422", rec.Code, rec.Body.String())
	}
	errResp = errorResponse{}
	_ = json.Unmarshal(rec.Body.Bytes(), &errResp)
	if errResp.Fields["to_site_id"] != "invalid" || errResp.Fields["lines[0].asset_id"] != "invalid" {
		t.Errorf("unexpected fields: %+v", errResp.Fields)
	}

	// Missing version on submit/ship/receive/cancel
	for _, suffix := range []string{"/submit", "/ship", "/receive", "/cancel"} {
		rec = serveTransfers(t, grants, &fakeTransfers{}, "POST", "/api/v1/transfers/"+id.String()+suffix, `{}`)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s missing version = %d %s, want 422", suffix, rec.Code, rec.Body.String())
		}
	}
}

func TestTransfersErrorMapping(t *testing.T) {
	grants := tenantGrants(authz.AssetTransferRequest)
	id := uuid.New()

	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantError  string
		wantField  string
		wantRetry  string
	}{
		{"not found", transfers.ErrNotFound, http.StatusNotFound, "not_found", "", ""},
		{"validation error", &transfers.ValidationError{Fields: map[string]string{"to_location_id": "different_site"}}, http.StatusUnprocessableEntity, "validation_failed", "to_location_id", ""},
		{"same site", transfers.ErrSameSite, http.StatusUnprocessableEntity, "validation_failed", "to_site_id", ""},
		{"generic validation", transfers.ErrValidation, http.StatusUnprocessableEntity, "validation_failed", "", ""},
		{"version conflict", transfers.ErrVersionConflict, http.StatusConflict, "version_conflict", "", ""},
		{"invalid status", transfers.ErrInvalidStatus, http.StatusConflict, "invalid_status", "", ""},
		{"no approval rule", transfers.ErrNoApprovalRule, http.StatusConflict, "no_approval_rule", "", ""},
		{"asset in active transfer", transfers.ErrAssetInActiveTransfer, http.StatusConflict, "asset_in_active_transfer", "", ""},
		{"busy", transfers.ErrBusy, http.StatusServiceUnavailable, "busy", "", "1"},
		{"deadline exceeded", context.DeadlineExceeded, http.StatusServiceUnavailable, "unavailable", "", ""},
		{"unexpected", errors.New("boom"), http.StatusInternalServerError, "internal", "", ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := serveTransfers(t, grants, &fakeTransfers{err: tc.err}, "GET", "/api/v1/transfers/"+id.String(), "")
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
