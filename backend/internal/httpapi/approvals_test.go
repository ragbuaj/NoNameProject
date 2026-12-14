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
	"github.com/ragbuaj/NoNameProject/backend/internal/db/approvals"
	"github.com/ragbuaj/NoNameProject/backend/internal/storage"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

type fakeApprovals struct {
	rules       []approvals.Rule
	rule        approvals.Rule
	delegations []approvals.Delegation
	delegation  approvals.Delegation
	inbox       []approvals.InboxItem
	requests    []approvals.Request
	request     approvals.Request
	err         error
	calls       int

	lastRuleFilter    approvals.RuleFilter
	lastRuleInput     approvals.RuleInput
	lastRuleVersion   int32
	lastAllTenant     bool
	lastDelegationIn  approvals.DelegationInput
	lastRevokeAdmin   bool
	lastRequestFilter approvals.RequestFilter
	lastRequestAdmin  bool
	lastDecisionVer   int32
	lastDecisionNote  string
}

func (f *fakeApprovals) ListRules(_ context.Context, filter approvals.RuleFilter) ([]approvals.Rule, error) {
	f.calls++
	f.lastRuleFilter = filter
	return f.rules, f.err
}

func (f *fakeApprovals) GetRule(_ context.Context, _ uuid.UUID) (approvals.Rule, error) {
	f.calls++
	return f.rule, f.err
}

func (f *fakeApprovals) CreateRule(_ context.Context, _ uuid.UUID, in approvals.RuleInput) (approvals.Rule, error) {
	f.calls++
	f.lastRuleInput = in
	return f.rule, f.err
}

func (f *fakeApprovals) UpdateRule(_ context.Context, _, _ uuid.UUID, version int32, in approvals.RuleInput) (approvals.Rule, error) {
	f.calls++
	f.lastRuleVersion = version
	f.lastRuleInput = in
	return f.rule, f.err
}

func (f *fakeApprovals) DeleteRule(_ context.Context, _, _ uuid.UUID) error {
	f.calls++
	return f.err
}

func (f *fakeApprovals) ListDelegations(_ context.Context, _ uuid.UUID, allTenant bool) ([]approvals.Delegation, error) {
	f.calls++
	f.lastAllTenant = allTenant
	return f.delegations, f.err
}

func (f *fakeApprovals) CreateDelegation(_ context.Context, _ uuid.UUID, in approvals.DelegationInput) (approvals.Delegation, error) {
	f.calls++
	f.lastDelegationIn = in
	return f.delegation, f.err
}

func (f *fakeApprovals) RevokeDelegation(_ context.Context, _, _ uuid.UUID, isAdmin bool) (approvals.Delegation, error) {
	f.calls++
	f.lastRevokeAdmin = isAdmin
	return f.delegation, f.err
}

func (f *fakeApprovals) ListInbox(_ context.Context, _ uuid.UUID) ([]approvals.InboxItem, error) {
	f.calls++
	return f.inbox, f.err
}

func (f *fakeApprovals) ListRequests(_ context.Context, _ uuid.UUID, filter approvals.RequestFilter, isAdmin bool) ([]approvals.Request, error) {
	f.calls++
	f.lastRequestFilter = filter
	f.lastRequestAdmin = isAdmin
	return f.requests, f.err
}

func (f *fakeApprovals) GetRequest(_ context.Context, _, _ uuid.UUID, isAdmin bool) (approvals.Request, error) {
	f.calls++
	f.lastRequestAdmin = isAdmin
	return f.request, f.err
}

func (f *fakeApprovals) Approve(_ context.Context, _, _ uuid.UUID, version int32, note string) (approvals.Request, error) {
	f.calls++
	f.lastDecisionVer = version
	f.lastDecisionNote = note
	return f.request, f.err
}

func (f *fakeApprovals) Reject(_ context.Context, _, _ uuid.UUID, version int32, note string) (approvals.Request, error) {
	f.calls++
	f.lastDecisionVer = version
	f.lastDecisionNote = note
	return f.request, f.err
}

func approvalsRouter(g authz.Grants, app Approvals) http.Handler {
	quiet := slog.New(slog.DiscardHandler)
	authn := auth.Middleware(
		fixedVerifier{auth.Identity{Subject: "user-sub", Tenant: tenant.MustParse("0b9f1a52-4a43-4a8e-9d55-2d1f2b2c9a01")}},
		fixedResolver{auth.User{ID: actorID}},
		quiet,
	)
	return NewRouter(fakePinger{}, authn, &fakeOrg{}, &fakeAccess{grants: g}, &fakeEmployees{}, &fakeCategories{}, &fakeLocations{}, &fakeVendors{}, &fakeTenantConfig{}, &fakeAssets{}, &fakeAttachments{}, &fakeMeters{}, &fakeImports{}, &fakeOnboarding{}, app, &fakeWorkRequests{}, &fakeWorkOrders{}, &fakeJobTemplates{}, &fakePM{}, &fakeTransfers{}, &fakeDisposals{}, &fakeStocktakes{}, &fakeStock{}, storage.NewMemory(), "https://app.test", quiet)
}

func TestApprovalAuthAndRBAC(t *testing.T) {
	quiet := slog.New(slog.DiscardHandler)
	noAuth := NewRouter(fakePinger{}, denyAll, &fakeOrg{}, &fakeAccess{}, &fakeEmployees{}, &fakeCategories{}, &fakeLocations{}, &fakeVendors{}, &fakeTenantConfig{}, &fakeAssets{}, &fakeAttachments{}, &fakeMeters{}, &fakeImports{}, &fakeOnboarding{}, &fakeApprovals{}, &fakeWorkRequests{}, &fakeWorkOrders{}, &fakeJobTemplates{}, &fakePM{}, &fakeTransfers{}, &fakeDisposals{}, &fakeStocktakes{}, &fakeStock{}, storage.NewMemory(), "https://app.test", quiet)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/approval-rules", nil)
	rec := httptest.NewRecorder()
	noAuth.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated approval-rules = %d, want 401", rec.Code)
	}

	// Signed-in user without approval_rule.manage cannot reach /approval-rules,
	// but can reach self routes (inbox, requests, delegations).
	fa := &fakeApprovals{}
	hUser := approvalsRouter(authz.Grants{}, fa)

	req = httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/approval-rules", nil)
	req.Header.Set("Authorization", "Bearer tok")
	rec = httptest.NewRecorder()
	hUser.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin GET approval-rules = %d, want 403", rec.Code)
	}

	for _, path := range []string{"/api/v1/approvals/inbox", "/api/v1/approvals/requests", "/api/v1/approval-delegations"} {
		req = httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer tok")
		rec = httptest.NewRecorder()
		hUser.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("signed-in GET %s = %d: %s", path, rec.Code, rec.Body.String())
		}
	}
}

func TestApprovalRulesCRUD(t *testing.T) {
	ruleID := uuid.New()
	roleID := uuid.New()
	mode := approvals.SiteModeDocument
	now := time.Now().UTC()
	sample := approvals.Rule{
		ID:            ruleID,
		Name:          "WO > 5jt",
		DocumentType:  approvals.DocWorkOrder,
		PriorityOrder: 10,
		IsActive:      true,
		Version:       1,
		CreatedBy:     actorID,
		CreatedAt:     now,
		UpdatedAt:     now,
		Steps: []approvals.RuleStep{
			{
				ID:             uuid.New(),
				RuleID:         ruleID,
				StepNo:         1,
				ApproverType:   approvals.ApproverRole,
				RoleID:         &roleID,
				SiteMode:       &mode,
				EscalationType: approvals.EscalateNextStep,
			},
		},
	}

	fa := &fakeApprovals{rules: []approvals.Rule{sample}, rule: sample}
	h := approvalsRouter(tenantGrants(authz.ApprovalRuleManage), fa)

	// GET list with filters
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/approval-rules?document_type=WORK_ORDER&is_active=true", nil)
	req.Header.Set("Authorization", "Bearer tok")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET list = %d: %s", rec.Code, rec.Body.String())
	}
	if fa.lastRuleFilter.DocumentType == nil || *fa.lastRuleFilter.DocumentType != approvals.DocWorkOrder {
		t.Errorf("filter document_type = %v", fa.lastRuleFilter.DocumentType)
	}
	if fa.lastRuleFilter.IsActive == nil || !*fa.lastRuleFilter.IsActive {
		t.Errorf("filter is_active = %v", fa.lastRuleFilter.IsActive)
	}

	// GET list invalid query -> 400
	req = httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/approval-rules?document_type=NOPE", nil)
	req.Header.Set("Authorization", "Bearer tok")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid filter = %d, want 400", rec.Code)
	}

	// POST validation failure -> 422
	req = httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/approval-rules", strings.NewReader(`{"name":"","document_type":"WORK_ORDER"}`))
	req.Header.Set("Authorization", "Bearer tok")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `"validation_failed"`) {
		t.Fatalf("invalid create = %d: %s", rec.Code, rec.Body.String())
	}

	// POST success -> 201
	createBody := `{"name":"WO > 5jt","document_type":"WORK_ORDER","priority_order":10,"steps":[{"step_no":1,"approver_type":"ROLE","role_id":"` + roleID.String() + `","site_mode":"DOCUMENT_SITE"}]}`
	req = httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/approval-rules", strings.NewReader(createBody))
	req.Header.Set("Authorization", "Bearer tok")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d: %s", rec.Code, rec.Body.String())
	}
	if fa.lastRuleInput.Name != "WO > 5jt" || len(fa.lastRuleInput.Steps) != 1 {
		t.Errorf("lastRuleInput = %+v", fa.lastRuleInput)
	}

	// GET by id -> 200 and invalid id -> 404
	req = httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/approval-rules/"+ruleID.String(), nil)
	req.Header.Set("Authorization", "Bearer tok")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("get = %d: %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/approval-rules/not-a-uuid", nil)
	req.Header.Set("Authorization", "Bearer tok")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("bad uuid = %d, want 404", rec.Code)
	}

	// PATCH success -> 200
	patchBody := `{"name":"WO > 5jt v2","document_type":"WORK_ORDER","priority_order":10,"is_active":true,"version":1,"steps":[{"step_no":1,"approver_type":"ROLE","role_id":"` + roleID.String() + `","site_mode":"DOCUMENT_SITE"}]}`
	req = httptest.NewRequestWithContext(t.Context(), http.MethodPatch, "/api/v1/approval-rules/"+ruleID.String(), strings.NewReader(patchBody))
	req.Header.Set("Authorization", "Bearer tok")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || fa.lastRuleVersion != 1 {
		t.Fatalf("patch = %d (ver=%d): %s", rec.Code, fa.lastRuleVersion, rec.Body.String())
	}

	// PATCH version conflict -> 409
	fa.err = approvals.ErrVersionConflict
	req = httptest.NewRequestWithContext(t.Context(), http.MethodPatch, "/api/v1/approval-rules/"+ruleID.String(), strings.NewReader(patchBody))
	req.Header.Set("Authorization", "Bearer tok")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"version_conflict"`) {
		t.Fatalf("patch conflict = %d: %s", rec.Code, rec.Body.String())
	}

	// DELETE -> 204
	fa.err = nil
	req = httptest.NewRequestWithContext(t.Context(), http.MethodDelete, "/api/v1/approval-rules/"+ruleID.String(), nil)
	req.Header.Set("Authorization", "Bearer tok")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete = %d, want 204", rec.Code)
	}
}

func TestApprovalDelegations(t *testing.T) {
	delID := uuid.New()
	delegateID := uuid.New()
	now := time.Now().UTC()
	sample := approvals.Delegation{
		ID:              delID,
		DelegatorUserID: actorID,
		DelegateUserID:  delegateID,
		StartsAt:        now,
		EndsAt:          now.Add(48 * time.Hour),
		Reason:          "Cuti tahunan",
		Status:          approvals.DelegationActive,
		CreatedAt:       now,
	}

	fa := &fakeApprovals{delegations: []approvals.Delegation{sample}, delegation: sample}
	hUser := approvalsRouter(authz.Grants{}, fa)
	hAdmin := approvalsRouter(tenantGrants(authz.ApprovalRuleManage), fa)

	// Non-admin GET own -> 200 with allTenant=false
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/approval-delegations", nil)
	req.Header.Set("Authorization", "Bearer tok")
	rec := httptest.NewRecorder()
	hUser.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || fa.lastAllTenant {
		t.Fatalf("non-admin list = %d (all=%v): %s", rec.Code, fa.lastAllTenant, rec.Body.String())
	}

	// Non-admin GET ?all=true -> 403
	req = httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/approval-delegations?all=true", nil)
	req.Header.Set("Authorization", "Bearer tok")
	rec = httptest.NewRecorder()
	hUser.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin list all=true = %d, want 403", rec.Code)
	}

	// Admin GET ?all=true -> 200 with allTenant=true
	req = httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/approval-delegations?all=true", nil)
	req.Header.Set("Authorization", "Bearer tok")
	rec = httptest.NewRecorder()
	hAdmin.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !fa.lastAllTenant {
		t.Fatalf("admin list all=true = %d (all=%v): %s", rec.Code, fa.lastAllTenant, rec.Body.String())
	}

	// POST create -> 201
	body := `{"delegate_user_id":"` + delegateID.String() + `","starts_at":"` + now.Format(time.RFC3339) + `","ends_at":"` + now.Add(48*time.Hour).Format(time.RFC3339) + `","reason":"Cuti"}`
	req = httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/approval-delegations", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer tok")
	rec = httptest.NewRecorder()
	hUser.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create delegation = %d: %s", rec.Code, rec.Body.String())
	}

	// POST create invalid period -> 422
	badBody := `{"delegate_user_id":"` + delegateID.String() + `","starts_at":"` + now.Add(2*time.Hour).Format(time.RFC3339) + `","ends_at":"` + now.Format(time.RFC3339) + `"}`
	req = httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/approval-delegations", strings.NewReader(badBody))
	req.Header.Set("Authorization", "Bearer tok")
	rec = httptest.NewRecorder()
	hUser.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad period = %d, want 422", rec.Code)
	}

	// POST revoke as non-admin -> isAdmin=false
	req = httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/approval-delegations/"+delID.String()+"/revoke", nil)
	req.Header.Set("Authorization", "Bearer tok")
	rec = httptest.NewRecorder()
	hUser.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || fa.lastRevokeAdmin {
		t.Fatalf("user revoke = %d (isAdmin=%v): %s", rec.Code, fa.lastRevokeAdmin, rec.Body.String())
	}

	// POST revoke as admin -> isAdmin=true
	req = httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/approval-delegations/"+delID.String()+"/revoke", nil)
	req.Header.Set("Authorization", "Bearer tok")
	rec = httptest.NewRecorder()
	hAdmin.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !fa.lastRevokeAdmin {
		t.Fatalf("admin revoke = %d (isAdmin=%v): %s", rec.Code, fa.lastRevokeAdmin, rec.Body.String())
	}
}

func TestApprovalInboxRequestsAndDecisions(t *testing.T) {
	reqID := uuid.New()
	docID := uuid.New()
	delegatorID := uuid.New()
	now := time.Now().UTC()
	sampleReq := approvals.Request{
		ID:              reqID,
		DocumentType:    approvals.DocWorkOrder,
		DocumentID:      docID,
		DocumentRef:     "WO-2026-0001",
		Round:           1,
		RuleName:        "WO > 5jt",
		CompanyID:       companyID,
		SiteID:          siteID,
		RequesterUserID: uuid.New(),
		Status:          approvals.StatusPending,
		CurrentStepNo:   1,
		TotalSteps:      2,
		Version:         1,
		SubmittedAt:     now,
	}

	fa := &fakeApprovals{
		inbox:    []approvals.InboxItem{{Request: sampleReq, OnBehalfOfUserID: &delegatorID}},
		requests: []approvals.Request{sampleReq},
		request:  sampleReq,
	}
	h := approvalsRouter(authz.Grants{}, fa)

	// GET inbox -> 200 with on_behalf_of_user_id
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/approvals/inbox", nil)
	req.Header.Set("Authorization", "Bearer tok")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("inbox = %d: %s", rec.Code, rec.Body.String())
	}
	var inboxResp struct {
		Items []inboxItemJSON `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &inboxResp); err != nil {
		t.Fatal(err)
	}
	if len(inboxResp.Items) != 1 || inboxResp.Items[0].OnBehalfOfUserID == nil || *inboxResp.Items[0].OnBehalfOfUserID != delegatorID {
		t.Errorf("unexpected inbox response: %+v", inboxResp.Items)
	}

	// GET request detail -> 200
	req = httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/approvals/requests/"+reqID.String(), nil)
	req.Header.Set("Authorization", "Bearer tok")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || fa.lastRequestAdmin {
		t.Fatalf("get request = %d (isAdmin=%v): %s", rec.Code, fa.lastRequestAdmin, rec.Body.String())
	}

	// POST approve -> 200
	req = httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/approvals/requests/"+reqID.String()+"/approve", strings.NewReader(`{"version":1,"note":"OK"}`))
	req.Header.Set("Authorization", "Bearer tok")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || fa.lastDecisionVer != 1 || fa.lastDecisionNote != "OK" {
		t.Fatalf("approve = %d (ver=%d note=%q): %s", rec.Code, fa.lastDecisionVer, fa.lastDecisionNote, rec.Body.String())
	}

	// Approve error mappings
	errCases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
		wantRetry  string
	}{
		{"self_approval", approvals.ErrSelfApproval, http.StatusForbidden, "self_approval_forbidden", ""},
		{"not_approver", approvals.ErrNotApprover, http.StatusForbidden, "forbidden", ""},
		{"validation", approvals.ErrValidation, http.StatusUnprocessableEntity, "validation_failed", ""},
		{"version_conflict", approvals.ErrVersionConflict, http.StatusConflict, "version_conflict", ""},
		{"not_pending", approvals.ErrNotPending, http.StatusConflict, "not_pending", ""},
		{"busy", approvals.ErrBusy, http.StatusServiceUnavailable, "busy", "1"},
		{"deadline", context.DeadlineExceeded, http.StatusServiceUnavailable, "unavailable", ""},
	}
	for _, tc := range errCases {
		t.Run("approve_"+tc.name, func(t *testing.T) {
			fa.err = tc.err
			r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/approvals/requests/"+reqID.String()+"/approve", strings.NewReader(`{"version":1}`))
			r.Header.Set("Authorization", "Bearer tok")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tc.wantStatus || !strings.Contains(w.Body.String(), `"`+tc.wantCode+`"`) {
				t.Fatalf("got %d %s, want %d %q", w.Code, w.Body.String(), tc.wantStatus, tc.wantCode)
			}
			if tc.wantRetry != "" && w.Header().Get("Retry-After") != tc.wantRetry {
				t.Errorf("Retry-After = %q, want %q", w.Header().Get("Retry-After"), tc.wantRetry)
			}
		})
	}

	// POST reject without note -> 422
	fa.err = nil
	req = httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/approvals/requests/"+reqID.String()+"/reject", strings.NewReader(`{"version":1,"note":"   "}`))
	req.Header.Set("Authorization", "Bearer tok")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `"note":"required"`) {
		t.Fatalf("reject empty note = %d: %s", rec.Code, rec.Body.String())
	}

	// POST reject with note -> 200
	req = httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/approvals/requests/"+reqID.String()+"/reject", strings.NewReader(`{"version":1,"note":"Anggaran belum disetujui"}`))
	req.Header.Set("Authorization", "Bearer tok")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || fa.lastDecisionNote != "Anggaran belum disetujui" {
		t.Fatalf("reject ok = %d: %s", rec.Code, rec.Body.String())
	}
}
