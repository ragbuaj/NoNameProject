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
	"github.com/ragbuaj/NoNameProject/backend/internal/db/stocktakes"
	"github.com/ragbuaj/NoNameProject/backend/internal/storage"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

type fakeStocktakes struct {
	mu              sync.Mutex
	err             error
	rows            map[uuid.UUID]stocktakes.StocktakeDetail
	counts          map[uuid.UUID][]stocktakes.CountItem
	reconciliations map[uuid.UUID][]stocktakes.ReconciliationItem
	recSummary      stocktakes.ReconciliationSummary
	summary         stocktakes.Summary
	batchRes        stocktakes.BatchCountsResult
	lastReadScope   authz.Scoped
	lastManageScope authz.Scoped
	lastCountScope  authz.Scoped
	lastFilter      stocktakes.ListFilter
	lastCountFilter stocktakes.CountListFilter
	lastRecFilter   stocktakes.ReconciliationListFilter
	lastCreate      stocktakes.CreateInput
	lastBatch       stocktakes.BatchCountsInput
	lastRecUpdate   stocktakes.UpdateReconciliationInput
	lastRecUpdateID uuid.UUID
	lastVersion     int32
}

func (f *fakeStocktakes) put(d stocktakes.StocktakeDetail) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.rows == nil {
		f.rows = map[uuid.UUID]stocktakes.StocktakeDetail{}
	}
	f.rows[d.ID] = d
}

func (f *fakeStocktakes) List(_ context.Context, scope authz.Scoped, filter stocktakes.ListFilter) (stocktakes.ListResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastReadScope = scope
	f.lastFilter = filter
	if f.err != nil {
		return stocktakes.ListResult{}, f.err
	}
	items := make([]stocktakes.Stocktake, 0, len(f.rows))
	for _, d := range f.rows {
		items = append(items, d.Stocktake)
	}
	return stocktakes.ListResult{
		Items:   items,
		Total:   len(items),
		Summary: f.summary,
	}, nil
}

func (f *fakeStocktakes) Get(_ context.Context, scope authz.Scoped, id uuid.UUID) (stocktakes.StocktakeDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastReadScope = scope
	if f.err != nil {
		return stocktakes.StocktakeDetail{}, f.err
	}
	d, ok := f.rows[id]
	if !ok {
		return stocktakes.StocktakeDetail{}, stocktakes.ErrNotFound
	}
	return d, nil
}

func (f *fakeStocktakes) Create(_ context.Context, scope authz.Scoped, actor uuid.UUID, in stocktakes.CreateInput) (stocktakes.StocktakeDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastManageScope = scope
	f.lastCreate = in
	if f.err != nil {
		return stocktakes.StocktakeDetail{}, f.err
	}
	now := time.Now().UTC()
	id := uuid.New()
	assignees := make([]stocktakes.Assignee, 0, len(in.AssigneeUserIDs))
	for _, uid := range in.AssigneeUserIDs {
		assignees = append(assignees, stocktakes.Assignee{
			ID:          uuid.New(),
			UserID:      uid,
			DisplayName: "Counter",
			Email:       "counter@example.test",
			CreatedAt:   now,
		})
	}
	d := stocktakes.StocktakeDetail{
		Stocktake: stocktakes.Stocktake{
			ID:            id,
			SessionNo:     "OPN-20260418-ABCD1234",
			Title:         in.Title,
			CompanyID:     companyID,
			SiteID:        in.SiteID,
			SiteCode:      "S-A",
			SiteName:      "Site A",
			LocationID:    in.LocationID,
			CategoryID:    in.CategoryID,
			Status:        stocktakes.StatusDraft,
			PeriodStart:   in.PeriodStart,
			PeriodEnd:     in.PeriodEnd,
			Notes:         in.Notes,
			AssigneeCount: len(assignees),
			CreatedBy:     actor,
			CreatedByName: "Manager",
			Version:       1,
			CreatedAt:     now,
			UpdatedAt:     now,
		},
		Assignees: assignees,
	}
	if f.rows == nil {
		f.rows = map[uuid.UUID]stocktakes.StocktakeDetail{}
	}
	f.rows[id] = d
	return d, nil
}

func (f *fakeStocktakes) Start(_ context.Context, scope authz.Scoped, _ uuid.UUID, id uuid.UUID, version int32) (stocktakes.StocktakeDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastManageScope = scope
	f.lastVersion = version
	if f.err != nil {
		return stocktakes.StocktakeDetail{}, f.err
	}
	d, ok := f.rows[id]
	if !ok {
		return stocktakes.StocktakeDetail{}, stocktakes.ErrNotFound
	}
	if d.Version != version {
		return stocktakes.StocktakeDetail{}, stocktakes.ErrVersionConflict
	}
	now := time.Now().UTC()
	d.Status = stocktakes.StatusBerjalan
	d.StartedAt = &now
	d.ExpectedCount = 12
	d.Version++
	f.rows[id] = d
	return d, nil
}

func (f *fakeStocktakes) Cancel(_ context.Context, scope authz.Scoped, _ uuid.UUID, id uuid.UUID, version int32) (stocktakes.StocktakeDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastManageScope = scope
	f.lastVersion = version
	if f.err != nil {
		return stocktakes.StocktakeDetail{}, f.err
	}
	d, ok := f.rows[id]
	if !ok {
		return stocktakes.StocktakeDetail{}, stocktakes.ErrNotFound
	}
	if d.Version != version {
		return stocktakes.StocktakeDetail{}, stocktakes.ErrVersionConflict
	}
	d.Status = stocktakes.StatusDibatalkan
	d.Version++
	f.rows[id] = d
	return d, nil
}

func (f *fakeStocktakes) ListCounts(_ context.Context, scope authz.Scoped, stocktakeID uuid.UUID, filter stocktakes.CountListFilter) (stocktakes.CountListResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastReadScope = scope
	f.lastCountFilter = filter
	if f.err != nil {
		return stocktakes.CountListResult{}, f.err
	}
	if _, ok := f.rows[stocktakeID]; !ok {
		return stocktakes.CountListResult{}, stocktakes.ErrNotFound
	}
	items := f.counts[stocktakeID]
	return stocktakes.CountListResult{
		Items: items,
		Total: len(items),
	}, nil
}

func (f *fakeStocktakes) RecordCountsBatch(_ context.Context, scope authz.Scoped, _ uuid.UUID, id uuid.UUID, in stocktakes.BatchCountsInput) (stocktakes.BatchCountsResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastCountScope = scope
	f.lastBatch = in
	if f.err != nil {
		return stocktakes.BatchCountsResult{}, f.err
	}
	if _, ok := f.rows[id]; !ok {
		return stocktakes.BatchCountsResult{}, stocktakes.ErrNotFound
	}
	if len(f.batchRes.Items) > 0 {
		return f.batchRes, nil
	}
	items := make([]stocktakes.BatchItemResult, 0, len(in.Items))
	for _, it := range in.Items {
		aid := uuid.New()
		items = append(items, stocktakes.BatchItemResult{
			IdempotencyKey: it.IdempotencyKey,
			CountID:        uuid.New(),
			Outcome:        stocktakes.OutcomeAccepted,
			AssetID:        &aid,
			AssetCode:      "AST-001",
			AssetName:      "Generator",
			Registered:     true,
		})
	}
	return stocktakes.BatchCountsResult{
		Items:          items,
		AcceptedCount:  len(items),
		DuplicateCount: 0,
	}, nil
}

func (f *fakeStocktakes) Reconcile(_ context.Context, scope authz.Scoped, _ uuid.UUID, id uuid.UUID, version int32) (stocktakes.StocktakeDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastManageScope = scope
	f.lastVersion = version
	if f.err != nil {
		return stocktakes.StocktakeDetail{}, f.err
	}
	d, ok := f.rows[id]
	if !ok {
		return stocktakes.StocktakeDetail{}, stocktakes.ErrNotFound
	}
	if d.Version != version {
		return stocktakes.StocktakeDetail{}, stocktakes.ErrVersionConflict
	}
	now := time.Now().UTC()
	d.Status = stocktakes.StatusRekonsiliasi
	d.ReconciliationStartedAt = &now
	d.Version++
	f.rows[id] = d
	return d, nil
}

func (f *fakeStocktakes) ListReconciliations(_ context.Context, scope authz.Scoped, stocktakeID uuid.UUID, filter stocktakes.ReconciliationListFilter) (stocktakes.ReconciliationListResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastReadScope = scope
	f.lastRecFilter = filter
	if f.err != nil {
		return stocktakes.ReconciliationListResult{}, f.err
	}
	if _, ok := f.rows[stocktakeID]; !ok {
		return stocktakes.ReconciliationListResult{}, stocktakes.ErrNotFound
	}
	items := f.reconciliations[stocktakeID]
	return stocktakes.ReconciliationListResult{
		Items:   items,
		Total:   len(items),
		Summary: f.recSummary,
	}, nil
}

func (f *fakeStocktakes) UpdateReconciliation(_ context.Context, scope authz.Scoped, _ uuid.UUID, stocktakeID, recID uuid.UUID, in stocktakes.UpdateReconciliationInput) (stocktakes.ReconciliationItem, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastManageScope = scope
	f.lastRecUpdateID = recID
	f.lastRecUpdate = in
	if f.err != nil {
		return stocktakes.ReconciliationItem{}, f.err
	}
	if _, ok := f.rows[stocktakeID]; !ok {
		return stocktakes.ReconciliationItem{}, stocktakes.ErrNotFound
	}
	items := f.reconciliations[stocktakeID]
	for i := range items {
		if items[i].ID == recID {
			items[i].ProposedAction = in.ProposedAction
			items[i].ResolutionNotes = in.ResolutionNotes
			if in.ProposedPayload != nil {
				items[i].ProposedPayload = in.ProposedPayload
			}
			items[i].UpdatedAt = time.Now().UTC()
			f.reconciliations[stocktakeID] = items
			return items[i], nil
		}
	}
	return stocktakes.ReconciliationItem{}, stocktakes.ErrNotFound
}

func (f *fakeStocktakes) SubmitApproval(_ context.Context, scope authz.Scoped, _ uuid.UUID, id uuid.UUID, version int32) (stocktakes.StocktakeDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastManageScope = scope
	f.lastVersion = version
	if f.err != nil {
		return stocktakes.StocktakeDetail{}, f.err
	}
	d, ok := f.rows[id]
	if !ok {
		return stocktakes.StocktakeDetail{}, stocktakes.ErrNotFound
	}
	if d.Version != version {
		return stocktakes.StocktakeDetail{}, stocktakes.ErrVersionConflict
	}
	reqID := uuid.New()
	d.Status = stocktakes.StatusMenungguApproval
	d.CurrentApprovalRequestID = &reqID
	d.Version++
	f.rows[id] = d
	return d, nil
}

func serveStocktakes(t *testing.T, g authz.Grants, st *fakeStocktakes, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	quiet := slog.New(slog.DiscardHandler)
	authn := auth.Middleware(
		fixedVerifier{auth.Identity{Subject: "s", Tenant: tenant.MustParse(testTenant)}},
		fixedResolver{auth.User{ID: actorID}},
		quiet,
	)
	h := NewRouter(fakePinger{}, authn, &fakeOrg{}, &fakeAccess{grants: g}, &fakeEmployees{}, &fakeCategories{}, &fakeLocations{},
		&fakeVendors{}, &fakeTenantConfig{}, &fakeAssets{}, &fakeAttachments{}, &fakeMeters{}, &fakeImports{}, &fakeOnboarding{},
		&fakeApprovals{}, &fakeWorkRequests{}, &fakeWorkOrders{}, &fakeJobTemplates{}, &fakePM{}, &fakeTransfers{}, &fakeDisposals{}, st, &fakeStock{}, storage.NewMemory(), "https://app.test", quiet)
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer x")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestNewRouterPanicsWithoutStocktakes(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected panic when stocktakes store is nil")
		}
	}()
	NewRouter(fakePinger{}, denyAll, &fakeOrg{}, &fakeAccess{}, &fakeEmployees{}, &fakeCategories{}, &fakeLocations{},
		&fakeVendors{}, &fakeTenantConfig{}, &fakeAssets{}, &fakeAttachments{}, &fakeMeters{}, &fakeImports{}, &fakeOnboarding{},
		&fakeApprovals{}, &fakeWorkRequests{}, &fakeWorkOrders{}, &fakeJobTemplates{}, &fakePM{}, &fakeTransfers{}, &fakeDisposals{}, nil, &fakeStock{}, storage.NewMemory(), "https://app.test", slog.New(slog.DiscardHandler))
}

func TestStocktakesUnauthenticated(t *testing.T) {
	quiet := slog.New(slog.DiscardHandler)
	h := NewRouter(fakePinger{}, denyAll, &fakeOrg{}, &fakeAccess{}, &fakeEmployees{}, &fakeCategories{}, &fakeLocations{},
		&fakeVendors{}, &fakeTenantConfig{}, &fakeAssets{}, &fakeAttachments{}, &fakeMeters{}, &fakeImports{}, &fakeOnboarding{},
		&fakeApprovals{}, &fakeWorkRequests{}, &fakeWorkOrders{}, &fakeJobTemplates{}, &fakePM{}, &fakeTransfers{}, &fakeDisposals{}, &fakeStocktakes{}, &fakeStock{}, storage.NewMemory(), "https://app.test", quiet)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), "GET", "/api/v1/stocktakes", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want 401", rec.Code)
	}
}

func TestStocktakesRBAC(t *testing.T) {
	id := uuid.New()
	siteID := uuid.New()
	st := &fakeStocktakes{}
	st.put(stocktakes.StocktakeDetail{
		Stocktake: stocktakes.Stocktake{
			ID:          id,
			SessionNo:   "OPN-20260418-0001",
			Title:       "Q2 Audit",
			CompanyID:   companyID,
			SiteID:      siteID,
			Status:      stocktakes.StatusDraft,
			PeriodStart: "2026-04-01",
			PeriodEnd:   "2026-04-30",
			Version:     1,
		},
	})

	createBody := fmt.Sprintf(`{"title":"Q2 Audit","site_id":"%s","period_start":"2026-04-01","period_end":"2026-04-30"}`, siteID)
	batchBody := `{"items":[{"idempotency_key":"k1","scanned_code":"AST-001","scan_method":"QR","scanned_at":"2026-04-18T10:00:00Z"}]}`
	recID := uuid.New()
	patchRecBody := `{"proposed_action":"IGNORE","resolution_notes":"Verified"}`

	// Counter role (stocktake.count only): can read and submit batch counts, cannot create/start/cancel/reconcile/update/submit-approval.
	counterGrants := tenantGrants(authz.StocktakeCount)
	for _, tc := range []struct {
		method, path, body string
		want               int
	}{
		{"GET", "/api/v1/stocktakes", "", http.StatusOK},
		{"GET", "/api/v1/stocktakes/" + id.String(), "", http.StatusOK},
		{"GET", "/api/v1/stocktakes/" + id.String() + "/counts", "", http.StatusOK},
		{"GET", "/api/v1/stocktakes/" + id.String() + "/reconciliations", "", http.StatusOK},
		{"POST", "/api/v1/stocktakes/" + id.String() + "/counts/batch", batchBody, http.StatusOK},
		{"POST", "/api/v1/stocktakes", createBody, http.StatusForbidden},
		{"POST", "/api/v1/stocktakes/" + id.String() + "/start", `{"version":1}`, http.StatusForbidden},
		{"POST", "/api/v1/stocktakes/" + id.String() + "/cancel", `{"version":1}`, http.StatusForbidden},
		{"POST", "/api/v1/stocktakes/" + id.String() + "/reconcile", `{"version":1}`, http.StatusForbidden},
		{"PATCH", "/api/v1/stocktakes/" + id.String() + "/reconciliations/" + recID.String(), patchRecBody, http.StatusForbidden},
		{"POST", "/api/v1/stocktakes/" + id.String() + "/submit-approval", `{"version":1}`, http.StatusForbidden},
	} {
		rec := serveStocktakes(t, counterGrants, st, tc.method, tc.path, tc.body)
		if rec.Code != tc.want {
			t.Errorf("counter %s %s = %d %s, want %d", tc.method, tc.path, rec.Code, rec.Body.String(), tc.want)
		}
	}

	// Unrelated permission (asset.read): forbidden on all endpoints.
	otherGrants := tenantGrants(authz.AssetRead)
	for _, tc := range []struct{ method, path string }{
		{"GET", "/api/v1/stocktakes"},
		{"POST", "/api/v1/stocktakes"},
		{"GET", "/api/v1/stocktakes/" + id.String()},
		{"POST", "/api/v1/stocktakes/" + id.String() + "/start"},
		{"POST", "/api/v1/stocktakes/" + id.String() + "/cancel"},
		{"GET", "/api/v1/stocktakes/" + id.String() + "/counts"},
		{"POST", "/api/v1/stocktakes/" + id.String() + "/counts/batch"},
		{"POST", "/api/v1/stocktakes/" + id.String() + "/reconcile"},
		{"GET", "/api/v1/stocktakes/" + id.String() + "/reconciliations"},
		{"PATCH", "/api/v1/stocktakes/" + id.String() + "/reconciliations/" + recID.String()},
		{"POST", "/api/v1/stocktakes/" + id.String() + "/submit-approval"},
	} {
		rec := serveStocktakes(t, otherGrants, st, tc.method, tc.path, `{}`)
		if rec.Code != http.StatusForbidden {
			t.Errorf("unrelated %s %s = %d, want 403", tc.method, tc.path, rec.Code)
		}
	}
}

func TestStocktakesLifecycleAndJSONShape(t *testing.T) {
	siteID := uuid.New()
	locID := uuid.New()
	catID := uuid.New()
	assigneeID := uuid.New()
	st := &fakeStocktakes{
		summary: stocktakes.Summary{
			TotalDraft:       1,
			TotalRunning:     2,
			TotalReconciling: 3,
			TotalCompleted:   4,
		},
	}
	grants := tenantGrants(authz.StocktakeManage)

	// 1. Create -> 201
	createBody := fmt.Sprintf(`{
		"title": "Warehouse Audit",
		"site_id": "%s",
		"location_id": "%s",
		"category_id": "%s",
		"period_start": "2026-05-01",
		"period_end": "2026-05-15",
		"notes": "Quarterly check",
		"assignee_user_ids": ["%s"]
	}`, siteID, locID, catID, assigneeID)
	rec := serveStocktakes(t, grants, st, "POST", "/api/v1/stocktakes", createBody)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s, want 201", rec.Code, rec.Body.String())
	}

	var created map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("unmarshal create: %v", err)
	}
	for _, key := range []string{
		"id", "session_no", "title", "company_id", "site_id", "site_code", "site_name",
		"location_id", "location_name", "category_id", "category_name", "status",
		"period_start", "period_end", "notes", "expected_count", "counted_count",
		"registered_count", "unregistered_count", "assignee_count",
		"current_approval_request_id", "created_by", "created_by_name",
		"started_at", "reconciliation_started_at", "completed_at",
		"version", "created_at", "updated_at", "assignees",
	} {
		if _, ok := created[key]; !ok {
			t.Errorf("create response missing key %q", key)
		}
	}
	id := created["id"].(string)
	assignees, ok := created["assignees"].([]any)
	if !ok || len(assignees) != 1 {
		t.Fatalf("assignees = %#v, want 1 item", created["assignees"])
	}

	// 2. List -> 200 with items, total, summary
	rec = serveStocktakes(t, grants, st, "GET", "/api/v1/stocktakes?status=DRAFT&site_id="+siteID.String()+"&q=Warehouse&limit=20&offset=5", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d %s, want 200", rec.Code, rec.Body.String())
	}
	if st.lastFilter.Status != stocktakes.StatusDraft || st.lastFilter.SiteID != siteID || st.lastFilter.Query != "Warehouse" || st.lastFilter.Limit != 20 || st.lastFilter.Offset != 5 {
		t.Errorf("unexpected list filter: %+v", st.lastFilter)
	}
	var listResp struct {
		Items   []map[string]any     `json:"items"`
		Total   int                  `json:"total"`
		Summary stocktakeSummaryJSON `json:"summary"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("unmarshal list: %v", err)
	}
	if listResp.Total != 1 || len(listResp.Items) != 1 {
		t.Fatalf("list total=%d len=%d, want 1", listResp.Total, len(listResp.Items))
	}
	if listResp.Summary.TotalDraft != 1 || listResp.Summary.TotalRunning != 2 || listResp.Summary.TotalReconciling != 3 || listResp.Summary.TotalCompleted != 4 {
		t.Errorf("unexpected summary: %+v", listResp.Summary)
	}

	// 3. Start -> 200
	rec = serveStocktakes(t, grants, st, "POST", "/api/v1/stocktakes/"+id+"/start", `{"version":1}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("start = %d %s, want 200", rec.Code, rec.Body.String())
	}
	if st.lastVersion != 1 {
		t.Errorf("start version = %d, want 1", st.lastVersion)
	}

	// 4. RecordCountsBatch -> 200 (default scan_method to QR when omitted)
	obsLoc := uuid.New()
	obsCond := uuid.New()
	batchBody := fmt.Sprintf(`{
		"items": [
			{
				"idempotency_key": "scan-001",
				"scanned_code": "https://app.test/assets/%s",
				"observed_location_id": "%s",
				"observed_condition_id": "%s",
				"scanned_at": "2026-05-02T08:30:00Z",
				"notes": "Good condition"
			}
		]
	}`, uuid.New(), obsLoc, obsCond)
	rec = serveStocktakes(t, grants, st, "POST", "/api/v1/stocktakes/"+id+"/counts/batch", batchBody)
	if rec.Code != http.StatusOK {
		t.Fatalf("batch = %d %s, want 200", rec.Code, rec.Body.String())
	}
	if len(st.lastBatch.Items) != 1 || st.lastBatch.Items[0].ScanMethod != stocktakes.ScanMethodQR {
		t.Fatalf("batch input = %+v, want 1 item with ScanMethod=QR", st.lastBatch)
	}
	var batchResp struct {
		Items          []stocktakeBatchItemResultJSON `json:"items"`
		AcceptedCount  int                            `json:"accepted_count"`
		DuplicateCount int                            `json:"duplicate_count"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &batchResp); err != nil {
		t.Fatalf("unmarshal batch: %v", err)
	}
	if batchResp.AcceptedCount != 1 || batchResp.DuplicateCount != 0 || len(batchResp.Items) != 1 || !batchResp.Items[0].Registered {
		t.Errorf("unexpected batch response: %+v", batchResp)
	}

	// 5. ListCounts -> 200 with registered filter & full CountItemJSON shape
	parsedID := uuid.MustParse(id)
	assetID := uuid.New()
	now := time.Now().UTC()
	st.counts = map[uuid.UUID][]stocktakes.CountItem{
		parsedID: {
			{
				ID:                    uuid.New(),
				StocktakeID:           parsedID,
				IdempotencyKey:        "scan-001",
				ScannedCode:           "AST-001",
				AssetID:               &assetID,
				AssetCode:             "AST-001",
				AssetName:             "Generator",
				AssetStatus:           "AKTIF",
				AssetSiteID:           &siteID,
				AssetLocationID:       &locID,
				AssetLocationName:     "Hall A",
				ObservedLocationID:    &obsLoc,
				ObservedLocationName:  "Hall B",
				ObservedConditionID:   &obsCond,
				ObservedConditionCode: "BAIK",
				ObservedConditionName: "Good",
				ScanMethod:            stocktakes.ScanMethodQR,
				ScannedAt:             now,
				SyncedAt:              now,
				CountedBy:             actorID,
				CountedByName:         "Counter",
				Notes:                 "Checked",
			},
		},
	}
	rec = serveStocktakes(t, grants, st, "GET", "/api/v1/stocktakes/"+id+"/counts?registered=true&q=AST&limit=10&offset=0", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("listCounts = %d %s, want 200", rec.Code, rec.Body.String())
	}
	if st.lastCountFilter.RegisteredOnly == nil || !*st.lastCountFilter.RegisteredOnly || st.lastCountFilter.Query != "AST" || st.lastCountFilter.Limit != 10 {
		t.Errorf("unexpected count filter: %+v", st.lastCountFilter)
	}
	var countsResp struct {
		Items []map[string]any `json:"items"`
		Total int              `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &countsResp); err != nil {
		t.Fatalf("unmarshal counts: %v", err)
	}
	if countsResp.Total != 1 || len(countsResp.Items) != 1 {
		t.Fatalf("counts total=%d len=%d, want 1", countsResp.Total, len(countsResp.Items))
	}
	for _, key := range []string{
		"id", "stocktake_id", "idempotency_key", "scanned_code", "asset_id",
		"asset_code", "asset_name", "asset_status", "asset_site_id",
		"asset_location_id", "asset_location_name", "observed_location_id",
		"observed_location_name", "observed_condition_id", "observed_condition_code",
		"observed_condition_name", "scan_method", "scanned_at", "synced_at",
		"counted_by", "counted_by_name", "notes",
	} {
		if _, ok := countsResp.Items[0][key]; !ok {
			t.Errorf("count item missing key %q", key)
		}
	}

	// 6. Cancel -> 200
	rec = serveStocktakes(t, grants, st, "POST", "/api/v1/stocktakes/"+id+"/cancel", `{"version":2}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("cancel = %d %s, want 200", rec.Code, rec.Body.String())
	}
}

func TestStocktakesQueryValidation(t *testing.T) {
	grants := tenantGrants(authz.StocktakeManage)
	id := uuid.New()

	listCases := []struct {
		name  string
		query string
		field string
	}{
		{"bad status", "?status=UNKNOWN", "status"},
		{"bad site_id", "?site_id=not-a-uuid", "site_id"},
		{"zero site_id", "?site_id=" + uuid.Nil.String(), "site_id"},
		{"limit zero", "?limit=0", "limit"},
		{"limit too large", "?limit=999", "limit"},
		{"negative offset", "?offset=-1", "offset"},
		{"q too long", "?q=" + strings.Repeat("a", 101), "q"},
	}
	for _, tc := range listCases {
		t.Run("list/"+tc.name, func(t *testing.T) {
			rec := serveStocktakes(t, grants, &fakeStocktakes{}, "GET", "/api/v1/stocktakes"+tc.query, "")
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d %s, want 400", rec.Code, rec.Body.String())
			}
			var body struct {
				Fields map[string]string `json:"fields"`
			}
			_ = json.Unmarshal(rec.Body.Bytes(), &body)
			if body.Fields[tc.field] == "" {
				t.Errorf("missing field error %q in %v", tc.field, body.Fields)
			}
		})
	}

	countCases := []struct {
		name  string
		query string
		field string
	}{
		{"bad registered", "?registered=yes", "registered"},
		{"limit zero", "?limit=0", "limit"},
		{"negative offset", "?offset=-1", "offset"},
		{"q too long", "?q=" + strings.Repeat("b", 101), "q"},
	}
	for _, tc := range countCases {
		t.Run("counts/"+tc.name, func(t *testing.T) {
			rec := serveStocktakes(t, grants, &fakeStocktakes{}, "GET", "/api/v1/stocktakes/"+id.String()+"/counts"+tc.query, "")
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d %s, want 400", rec.Code, rec.Body.String())
			}
			var body struct {
				Fields map[string]string `json:"fields"`
			}
			_ = json.Unmarshal(rec.Body.Bytes(), &body)
			if body.Fields[tc.field] == "" {
				t.Errorf("missing field error %q in %v", tc.field, body.Fields)
			}
		})
	}
}

func TestStocktakesBodyValidation(t *testing.T) {
	grants := tenantGrants(authz.StocktakeManage)
	id := uuid.New()

	// Unknown field -> 400 invalid_json
	rec := serveStocktakes(t, grants, &fakeStocktakes{}, "POST", "/api/v1/stocktakes", `{"unknown_field":1}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown field = %d %s, want 400", rec.Code, rec.Body.String())
	}

	// Empty create body -> 422 with required fields
	rec = serveStocktakes(t, grants, &fakeStocktakes{}, "POST", "/api/v1/stocktakes", `{}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty create = %d %s, want 422", rec.Code, rec.Body.String())
	}
	var errResp struct {
		Fields map[string]string `json:"fields"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &errResp)
	for _, f := range []string{"title", "site_id", "period_start", "period_end"} {
		if errResp.Fields[f] != "required" {
			t.Errorf("fields[%q] = %q, want required", f, errResp.Fields[f])
		}
	}

	// Invalid UUIDs & date range
	rec = serveStocktakes(t, grants, &fakeStocktakes{}, "POST", "/api/v1/stocktakes", `{
		"title": "Audit",
		"site_id": "bad",
		"location_id": "bad",
		"category_id": "bad",
		"period_start": "2026-05-10",
		"period_end": "2026-05-01",
		"assignee_user_ids": ["bad"]
	}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid create = %d %s, want 422", rec.Code, rec.Body.String())
	}
	errResp.Fields = nil
	_ = json.Unmarshal(rec.Body.Bytes(), &errResp)
	for _, f := range []string{"site_id", "location_id", "category_id", "period_end", "assignee_user_ids"} {
		if errResp.Fields[f] == "" {
			t.Errorf("expected error for field %q in %v", f, errResp.Fields)
		}
	}

	// Missing version on start / cancel
	for _, suffix := range []string{"/start", "/cancel"} {
		rec = serveStocktakes(t, grants, &fakeStocktakes{}, "POST", "/api/v1/stocktakes/"+id.String()+suffix, `{}`)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s missing version = %d %s, want 422", suffix, rec.Code, rec.Body.String())
		}
	}

	// Empty batch items -> 422
	rec = serveStocktakes(t, grants, &fakeStocktakes{}, "POST", "/api/v1/stocktakes/"+id.String()+"/counts/batch", `{"items":[]}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty batch = %d %s, want 422", rec.Code, rec.Body.String())
	}

	// Invalid batch item fields -> 422 with indexed field names
	rec = serveStocktakes(t, grants, &fakeStocktakes{}, "POST", "/api/v1/stocktakes/"+id.String()+"/counts/batch", `{
		"items": [
			{
				"idempotency_key": "",
				"scanned_code": "",
				"observed_location_id": "bad-uuid",
				"observed_condition_id": "bad-uuid",
				"scan_method": "NFC",
				"scanned_at": "not-a-timestamp"
			}
		]
	}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid batch item = %d %s, want 422", rec.Code, rec.Body.String())
	}
	errResp.Fields = nil
	_ = json.Unmarshal(rec.Body.Bytes(), &errResp)
	for _, f := range []string{
		"items[0].idempotency_key",
		"items[0].scanned_code",
		"items[0].observed_location_id",
		"items[0].observed_condition_id",
		"items[0].scan_method",
		"items[0].scanned_at",
	} {
		if errResp.Fields[f] == "" {
			t.Errorf("expected error for field %q in %v", f, errResp.Fields)
		}
	}
}

func TestStocktakesErrorMapping(t *testing.T) {
	grants := tenantGrants(authz.StocktakeManage)

	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
		wantRetry  string
	}{
		{"not found", stocktakes.ErrNotFound, http.StatusNotFound, "not_found", ""},
		{"validation error", &stocktakes.ValidationError{Fields: map[string]string{"site_id": "not_found"}}, http.StatusUnprocessableEntity, "validation_failed", ""},
		{"generic validation", stocktakes.ErrValidation, http.StatusUnprocessableEntity, "validation_failed", ""},
		{"version conflict", stocktakes.ErrVersionConflict, http.StatusConflict, "version_conflict", ""},
		{"invalid status", stocktakes.ErrInvalidStatus, http.StatusConflict, "invalid_status", ""},
		{"no approval rule", stocktakes.ErrNoApprovalRule, http.StatusConflict, "no_approval_rule", ""},
		{"already pending", approvals.ErrAlreadyPending, http.StatusConflict, "already_pending", ""},
		{"self approval", approvals.ErrSelfApproval, http.StatusForbidden, "self_approval_forbidden", ""},
		{"busy", stocktakes.ErrBusy, http.StatusServiceUnavailable, "busy", "1"},
		{"canceled", context.Canceled, http.StatusServiceUnavailable, "unavailable", ""},
		{"deadline", context.DeadlineExceeded, http.StatusServiceUnavailable, "unavailable", ""},
		{"internal", errors.New("boom"), http.StatusInternalServerError, "internal", ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := serveStocktakes(t, grants, &fakeStocktakes{err: tc.err}, "GET", "/api/v1/stocktakes", "")
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d %s, want %d", rec.Code, rec.Body.String(), tc.wantStatus)
			}
			var body struct {
				Error string `json:"error"`
			}
			_ = json.Unmarshal(rec.Body.Bytes(), &body)
			if body.Error != tc.wantCode {
				t.Errorf("error = %q, want %q", body.Error, tc.wantCode)
			}
			if tc.wantRetry != "" && rec.Header().Get("Retry-After") != tc.wantRetry {
				t.Errorf("Retry-After = %q, want %q", rec.Header().Get("Retry-After"), tc.wantRetry)
			}
		})
	}
}

func TestStocktakesReconciliationAndApprovalJSONShape(t *testing.T) {
	id := uuid.New()
	siteID := uuid.New()
	assetID := uuid.New()
	countID := uuid.New()
	expLocID := uuid.New()
	obsLocID := uuid.New()
	expCondID := uuid.New()
	obsCondID := uuid.New()
	recID := uuid.New()
	now := time.Now().UTC()

	st := &fakeStocktakes{
		recSummary: stocktakes.ReconciliationSummary{
			TotalMatched:       5,
			TotalMoved:         2,
			TotalMissing:       1,
			TotalUnregistered:  1,
			TotalConditionDiff: 1,
			TotalActionable:    4,
		},
		reconciliations: map[uuid.UUID][]stocktakes.ReconciliationItem{
			id: {
				{
					ID:                    recID,
					StocktakeID:           id,
					AssetID:               &assetID,
					AssetCode:             "AST-010",
					AssetName:             "Compressor",
					AssetStatus:           "AKTIF",
					CountID:               &countID,
					ScannedCode:           "AST-010",
					FindingType:           stocktakes.FindingMoved,
					ExpectedLocationID:    &expLocID,
					ExpectedLocationName:  "Hall A",
					ObservedLocationID:    &obsLocID,
					ObservedLocationName:  "Hall B",
					ExpectedConditionID:   &expCondID,
					ExpectedConditionCode: "BAIK",
					ExpectedConditionName: "Good",
					ObservedConditionID:   &obsCondID,
					ObservedConditionCode: "BAIK",
					ObservedConditionName: "Good",
					ProposedAction:        stocktakes.ActionMoveLocation,
					ProposedPayload:       nil, // verify serialized as {}
					ResolutionNotes:       "",
					AppliedAt:             nil,
					AppliedResult:         nil, // verify serialized as {}
					CreatedAt:             now,
					UpdatedAt:             now,
				},
			},
		},
	}
	st.put(stocktakes.StocktakeDetail{
		Stocktake: stocktakes.Stocktake{
			ID:          id,
			SessionNo:   "OPN-20260418-REC1",
			Title:       "Warehouse Audit",
			CompanyID:   companyID,
			SiteID:      siteID,
			Status:      stocktakes.StatusBerjalan,
			PeriodStart: "2026-04-01",
			PeriodEnd:   "2026-04-30",
			Version:     2,
			CreatedAt:   now,
			UpdatedAt:   now,
		},
	})
	grants := tenantGrants(authz.StocktakeManage)

	// 1. POST /reconcile -> 200 REKONSILIASI
	rec := serveStocktakes(t, grants, st, "POST", "/api/v1/stocktakes/"+id.String()+"/reconcile", `{"version":2}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("reconcile = %d %s, want 200", rec.Code, rec.Body.String())
	}
	if st.lastVersion != 2 {
		t.Errorf("reconcile version = %d, want 2", st.lastVersion)
	}
	var reconciled map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &reconciled); err != nil {
		t.Fatalf("unmarshal reconcile: %v", err)
	}
	if reconciled["status"] != string(stocktakes.StatusRekonsiliasi) {
		t.Errorf("status = %v, want %s", reconciled["status"], stocktakes.StatusRekonsiliasi)
	}

	// 2. GET /reconciliations -> 200 with filters, summary, and full ReconciliationItemJSON shape
	rec = serveStocktakes(t, grants, st, "GET",
		"/api/v1/stocktakes/"+id.String()+"/reconciliations?finding_type=PINDAH_LOKASI&action=MOVE_LOCATION&limit=25&offset=5", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("listReconciliations = %d %s, want 200", rec.Code, rec.Body.String())
	}
	if st.lastRecFilter.FindingType != stocktakes.FindingMoved ||
		st.lastRecFilter.Action != stocktakes.ActionMoveLocation ||
		st.lastRecFilter.Limit != 25 ||
		st.lastRecFilter.Offset != 5 {
		t.Errorf("unexpected reconciliation filter: %+v", st.lastRecFilter)
	}
	var listResp struct {
		Items   []map[string]any          `json:"items"`
		Total   int                       `json:"total"`
		Summary reconciliationSummaryJSON `json:"summary"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("unmarshal listReconciliations: %v", err)
	}
	if listResp.Total != 1 || len(listResp.Items) != 1 {
		t.Fatalf("reconciliations total=%d len=%d, want 1", listResp.Total, len(listResp.Items))
	}
	if listResp.Summary.TotalMatched != 5 ||
		listResp.Summary.TotalMoved != 2 ||
		listResp.Summary.TotalMissing != 1 ||
		listResp.Summary.TotalUnregistered != 1 ||
		listResp.Summary.TotalConditionDiff != 1 ||
		listResp.Summary.TotalActionable != 4 {
		t.Errorf("unexpected reconciliation summary: %+v", listResp.Summary)
	}
	item := listResp.Items[0]
	for _, key := range []string{
		"id", "stocktake_id", "asset_id", "asset_code", "asset_name", "asset_status",
		"count_id", "scanned_code", "finding_type",
		"expected_location_id", "expected_location_name",
		"observed_location_id", "observed_location_name",
		"expected_condition_id", "expected_condition_code", "expected_condition_name",
		"observed_condition_id", "observed_condition_code", "observed_condition_name",
		"proposed_action", "proposed_payload", "resolution_notes",
		"applied_at", "applied_result", "created_at", "updated_at",
	} {
		if _, ok := item[key]; !ok {
			t.Errorf("reconciliation item missing key %q", key)
		}
	}
	if payload, ok := item["proposed_payload"].(map[string]any); !ok || payload == nil {
		t.Errorf("proposed_payload = %#v, want non-nil JSON object {}", item["proposed_payload"])
	}
	if applied, ok := item["applied_result"].(map[string]any); !ok || applied == nil {
		t.Errorf("applied_result = %#v, want non-nil JSON object {}", item["applied_result"])
	}

	// 3. PATCH /reconciliations/{recId} -> 200
	patchBody := `{"proposed_action":"IGNORE","resolution_notes":"Temporary relocation","proposed_payload":{"reason":"maintenance"}}`
	rec = serveStocktakes(t, grants, st, "PATCH", "/api/v1/stocktakes/"+id.String()+"/reconciliations/"+recID.String(), patchBody)
	if rec.Code != http.StatusOK {
		t.Fatalf("updateReconciliation = %d %s, want 200", rec.Code, rec.Body.String())
	}
	if st.lastRecUpdateID != recID || st.lastRecUpdate.ProposedAction != stocktakes.ActionIgnore || st.lastRecUpdate.ResolutionNotes != "Temporary relocation" {
		t.Errorf("unexpected update input: id=%s in=%+v", st.lastRecUpdateID, st.lastRecUpdate)
	}
	var updated map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
		t.Fatalf("unmarshal updateReconciliation: %v", err)
	}
	if updated["proposed_action"] != string(stocktakes.ActionIgnore) || updated["resolution_notes"] != "Temporary relocation" {
		t.Errorf("unexpected updated item: %+v", updated)
	}

	// 4. POST /submit-approval -> 200 MENUNGGU_APPROVAL
	rec = serveStocktakes(t, grants, st, "POST", "/api/v1/stocktakes/"+id.String()+"/submit-approval", `{"version":3}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("submitApproval = %d %s, want 200", rec.Code, rec.Body.String())
	}
	if st.lastVersion != 3 {
		t.Errorf("submitApproval version = %d, want 3", st.lastVersion)
	}
	var submitted map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &submitted); err != nil {
		t.Fatalf("unmarshal submitApproval: %v", err)
	}
	if submitted["status"] != string(stocktakes.StatusMenungguApproval) {
		t.Errorf("status = %v, want %s", submitted["status"], stocktakes.StatusMenungguApproval)
	}
	if submitted["current_approval_request_id"] == nil {
		t.Errorf("expected current_approval_request_id to be set")
	}
}

func TestStocktakesReconciliationValidation(t *testing.T) {
	grants := tenantGrants(authz.StocktakeManage)
	id := uuid.New()
	recID := uuid.New()

	// Query validation on GET /reconciliations
	queryCases := []struct {
		name  string
		query string
		field string
	}{
		{"bad finding_type", "?finding_type=UNKNOWN", "finding_type"},
		{"bad action", "?action=DELETE_ASSET", "action"},
		{"limit zero", "?limit=0", "limit"},
		{"limit too large", "?limit=999", "limit"},
		{"negative offset", "?offset=-1", "offset"},
	}
	for _, tc := range queryCases {
		t.Run("query/"+tc.name, func(t *testing.T) {
			rec := serveStocktakes(t, grants, &fakeStocktakes{}, "GET", "/api/v1/stocktakes/"+id.String()+"/reconciliations"+tc.query, "")
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d %s, want 400", rec.Code, rec.Body.String())
			}
			var body struct {
				Fields map[string]string `json:"fields"`
			}
			_ = json.Unmarshal(rec.Body.Bytes(), &body)
			if body.Fields[tc.field] == "" {
				t.Errorf("missing field error %q in %v", tc.field, body.Fields)
			}
		})
	}

	// Invalid recId path param -> 404
	rec := serveStocktakes(t, grants, &fakeStocktakes{}, "PATCH", "/api/v1/stocktakes/"+id.String()+"/reconciliations/not-a-uuid", `{"proposed_action":"IGNORE"}`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("invalid recId = %d %s, want 404", rec.Code, rec.Body.String())
	}

	// Missing version on /reconcile and /submit-approval -> 422
	for _, suffix := range []string{"/reconcile", "/submit-approval"} {
		rec = serveStocktakes(t, grants, &fakeStocktakes{}, "POST", "/api/v1/stocktakes/"+id.String()+suffix, `{}`)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s missing version = %d %s, want 422", suffix, rec.Code, rec.Body.String())
		}
	}

	// Unknown field on PATCH /reconciliations/{recId} -> 400
	rec = serveStocktakes(t, grants, &fakeStocktakes{}, "PATCH", "/api/v1/stocktakes/"+id.String()+"/reconciliations/"+recID.String(), `{"unknown":true}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown field on patch = %d %s, want 400", rec.Code, rec.Body.String())
	}

	// Invalid proposed_action & proposed_payload on PATCH -> 422
	rec = serveStocktakes(t, grants, &fakeStocktakes{}, "PATCH", "/api/v1/stocktakes/"+id.String()+"/reconciliations/"+recID.String(), `{"proposed_action":"INVALID"}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid proposed_action = %d %s, want 422", rec.Code, rec.Body.String())
	}
	var errResp struct {
		Fields map[string]string `json:"fields"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &errResp)
	if errResp.Fields["proposed_action"] != "invalid" {
		t.Errorf("fields[proposed_action] = %q, want invalid", errResp.Fields["proposed_action"])
	}

	rec = serveStocktakes(t, grants, &fakeStocktakes{}, "PATCH", "/api/v1/stocktakes/"+id.String()+"/reconciliations/"+recID.String(), `{
		"proposed_action": "REGISTER_ASSET",
		"proposed_payload": {"category_id": "not-a-uuid"}
	}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid proposed_payload = %d %s, want 422", rec.Code, rec.Body.String())
	}
	errResp.Fields = nil
	_ = json.Unmarshal(rec.Body.Bytes(), &errResp)
	if errResp.Fields["proposed_payload.category_id"] != "invalid" {
		t.Errorf("fields[proposed_payload.category_id] = %q, want invalid", errResp.Fields["proposed_payload.category_id"])
	}
}
