package httpapi

import (
	"context"
	"encoding/json"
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
	"github.com/ragbuaj/NoNameProject/backend/internal/db/workorders"
	"github.com/ragbuaj/NoNameProject/backend/internal/storage"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

type fakeWorkOrders struct {
	mu                  sync.Mutex
	err                 error
	rows                map[uuid.UUID]workorders.WorkOrderDetail
	report              workorders.EmergencyReport
	lastFilter          workorders.ListFilter
	lastReportFilter    workorders.EmergencyReportFilter
	lastCreate          workorders.CreateInput
	lastUpdate          workorders.UpdatePlanInput
	lastTransition      workorders.TransitionInput
	reapprovalTriggered bool
}

func (f *fakeWorkOrders) put(d workorders.WorkOrderDetail) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.rows == nil {
		f.rows = map[uuid.UUID]workorders.WorkOrderDetail{}
	}
	f.rows[d.ID] = d
}

func (f *fakeWorkOrders) Create(_ context.Context, _ authz.Scoped, actor uuid.UUID, in workorders.CreateInput) (workorders.WorkOrderDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastCreate = in
	if f.err != nil {
		return workorders.WorkOrderDetail{}, f.err
	}
	now := time.Now().UTC()
	id := uuid.New()
	initStatus := workorders.StatusDraft
	var retroStatus *workorders.RetroactiveStatus
	if in.IsEmergency {
		initStatus = workorders.StatusDikerjakan
		rs := workorders.RetroRequired
		retroStatus = &rs
	}
	var jtCode, jtName string
	if in.JobTemplateID != nil {
		jtCode = "TPL-001"
		jtName = "Preventive Pompa"
	}
	d := workorders.WorkOrderDetail{
		WorkOrder: workorders.WorkOrder{
			ID:                        id,
			WONo:                      "WO-20260401-ABCD1234",
			WorkRequestID:             in.WorkRequestID,
			JobTemplateID:             in.JobTemplateID,
			JobTemplateCode:           jtCode,
			JobTemplateName:           jtName,
			AssetID:                   in.AssetID,
			AssetCode:                 "AST-001",
			AssetName:                 "Pompa Air",
			CompanyID:                 companyID,
			SiteID:                    uuid.New(),
			SiteName:                  "Site Utama",
			Title:                     in.Title,
			Description:               in.Description,
			WOType:                    in.WOType,
			Priority:                  in.Priority,
			IsEmergency:               in.IsEmergency,
			EmergencyReason:           in.EmergencyReason,
			RetroactiveApprovalStatus: retroStatus,
			Status:                    initStatus,
			ExecutorType:              in.ExecutorType,
			AssignedEmployeeID:        in.AssignedEmployeeID,
			VendorID:                  in.VendorID,
			ScheduledStart:            in.ScheduledStart,
			ScheduledEnd:              in.ScheduledEnd,
			EstimatedDurationMinutes:  in.EstimatedDurationMinutes,
			EstimatedCost:             in.EstimatedCost,
			HoldTimeoutHours:          in.HoldTimeoutHours,
			CreatedBy:                 actor,
			CreatedByName:             "Planner",
			Version:                   1,
			CreatedAt:                 now,
			UpdatedAt:                 now,
		},
	}
	for _, t := range in.Tasks {
		d.Tasks = append(d.Tasks, workorders.Task{
			ID: uuid.New(), WorkOrderID: id, Seq: t.Seq, Title: t.Title, Description: t.Description, CreatedAt: now, UpdatedAt: now,
		})
	}
	for _, p := range in.Parts {
		d.Parts = append(d.Parts, workorders.Part{
			ID: uuid.New(), WorkOrderID: id, PartName: p.PartName, PartCode: p.PartCode,
			PlannedQty: p.PlannedQty, Unit: p.Unit, UnitCost: p.UnitCost, Notes: p.Notes, CreatedAt: now, UpdatedAt: now,
		})
	}
	for _, t := range in.Tools {
		d.Tools = append(d.Tools, workorders.Tool{
			ID: uuid.New(), WorkOrderID: id, ToolName: t.ToolName, PlannedQty: t.PlannedQty, Notes: t.Notes, CreatedAt: now, UpdatedAt: now,
		})
	}
	for _, l := range in.Labor {
		d.Labor = append(d.Labor, workorders.Labor{
			ID: uuid.New(), WorkOrderID: id, EmployeeID: l.EmployeeID, RoleLabel: l.RoleLabel,
			PlannedMinutes: l.PlannedMinutes, HourlyRate: l.HourlyRate, Notes: l.Notes, CreatedAt: now, UpdatedAt: now,
		})
	}
	if f.rows == nil {
		f.rows = map[uuid.UUID]workorders.WorkOrderDetail{}
	}
	f.rows[id] = d
	return d, nil
}

func (f *fakeWorkOrders) List(_ context.Context, _ authz.Scoped, filter workorders.ListFilter) (workorders.ListResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastFilter = filter
	if f.err != nil {
		return workorders.ListResult{}, f.err
	}
	items := make([]workorders.WorkOrder, 0, len(f.rows))
	for _, d := range f.rows {
		items = append(items, d.WorkOrder)
	}
	return workorders.ListResult{Items: items, Total: len(items)}, nil
}

func (f *fakeWorkOrders) Get(_ context.Context, _ authz.Scoped, id uuid.UUID) (workorders.WorkOrderDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return workorders.WorkOrderDetail{}, f.err
	}
	d, ok := f.rows[id]
	if !ok {
		return workorders.WorkOrderDetail{}, workorders.ErrNotFound
	}
	return d, nil
}

func (f *fakeWorkOrders) EmergencyReport(_ context.Context, _ authz.Scoped, filter workorders.EmergencyReportFilter) (workorders.EmergencyReport, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastReportFilter = filter
	if f.err != nil {
		return workorders.EmergencyReport{}, f.err
	}
	return f.report, nil
}

func (f *fakeWorkOrders) UpdatePlan(_ context.Context, _ authz.Scoped, _ uuid.UUID, id uuid.UUID, in workorders.UpdatePlanInput) (workorders.UpdatePlanResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastUpdate = in
	if f.err != nil {
		return workorders.UpdatePlanResult{}, f.err
	}
	d, ok := f.rows[id]
	if !ok {
		return workorders.UpdatePlanResult{}, workorders.ErrNotFound
	}
	if d.Version != in.Version {
		return workorders.UpdatePlanResult{}, workorders.ErrVersionConflict
	}
	d.Title = in.Title
	d.Description = in.Description
	d.WOType = in.WOType
	d.Priority = in.Priority
	d.ExecutorType = in.ExecutorType
	d.EstimatedCost = in.EstimatedCost
	d.Version++
	d.UpdatedAt = time.Now().UTC()
	if f.reapprovalTriggered {
		d.Status = workorders.StatusMenungguApproval
	}
	f.rows[id] = d
	return workorders.UpdatePlanResult{
		WorkOrder:           d,
		ReapprovalTriggered: f.reapprovalTriggered,
	}, nil
}

func (f *fakeWorkOrders) Submit(_ context.Context, _ authz.Scoped, _ uuid.UUID, id uuid.UUID, version int32) (workorders.WorkOrderDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return workorders.WorkOrderDetail{}, f.err
	}
	d, ok := f.rows[id]
	if !ok {
		return workorders.WorkOrderDetail{}, workorders.ErrNotFound
	}
	if d.Version != version {
		return workorders.WorkOrderDetail{}, workorders.ErrVersionConflict
	}
	if d.Status != workorders.StatusDraft {
		return workorders.WorkOrderDetail{}, workorders.ErrInvalidStatus
	}
	reqID := uuid.New()
	d.Status = workorders.StatusMenungguApproval
	d.CurrentApprovalRequestID = &reqID
	d.Version++
	d.UpdatedAt = time.Now().UTC()
	f.rows[id] = d
	return d, nil
}

func (f *fakeWorkOrders) Transition(_ context.Context, _ authz.Scoped, _ uuid.UUID, id uuid.UUID, in workorders.TransitionInput) (workorders.WorkOrderDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastTransition = in
	if f.err != nil {
		return workorders.WorkOrderDetail{}, f.err
	}
	d, ok := f.rows[id]
	if !ok {
		return workorders.WorkOrderDetail{}, workorders.ErrNotFound
	}
	if d.Version != in.Version {
		return workorders.WorkOrderDetail{}, workorders.ErrVersionConflict
	}
	if in.ToStatus == workorders.StatusMenungguApproval ||
		(d.Status == workorders.StatusMenungguApproval && (in.ToStatus == workorders.StatusDisetujui || in.ToStatus == workorders.StatusDraft)) {
		return workorders.WorkOrderDetail{}, workorders.ErrApprovalControlled
	}
	if !workorders.CanTransition(d.Status, in.ToStatus) {
		return workorders.WorkOrderDetail{}, workorders.ErrInvalidTransition
	}
	if in.ToStatus == workorders.StatusDitunda && strings.TrimSpace(in.Reason) == "" {
		return workorders.WorkOrderDetail{}, workorders.ErrReasonRequired
	}
	d.Status = in.ToStatus
	if in.ToStatus == workorders.StatusDijadwalkan {
		d.ScheduledStart = in.ScheduledStart
		d.ScheduledEnd = in.ScheduledEnd
	}
	if in.ToStatus == workorders.StatusDitunda {
		d.HoldReason = in.Reason
		if in.HoldTimeoutHours > 0 {
			d.HoldTimeoutHours = in.HoldTimeoutHours
		}
	}
	d.Version++
	d.UpdatedAt = time.Now().UTC()
	f.rows[id] = d
	return d, nil
}

func serveWorkOrders(t *testing.T, g authz.Grants, wo *fakeWorkOrders, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	quiet := slog.New(slog.DiscardHandler)
	authn := auth.Middleware(
		fixedVerifier{auth.Identity{Subject: "s", Tenant: tenant.MustParse(testTenant)}},
		fixedResolver{auth.User{ID: actorID}},
		quiet,
	)
	h := NewRouter(fakePinger{}, authn, &fakeOrg{}, &fakeAccess{grants: g}, &fakeEmployees{}, &fakeCategories{}, &fakeLocations{},
		&fakeVendors{}, &fakeTenantConfig{}, &fakeAssets{}, &fakeAttachments{}, &fakeMeters{}, &fakeImports{}, &fakeOnboarding{}, &fakeApprovals{}, &fakeWorkRequests{}, wo, &fakeJobTemplates{}, storage.NewMemory(), "https://app.test", quiet)
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer x")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestWorkOrdersRBAC(t *testing.T) {
	wo := &fakeWorkOrders{}
	id := uuid.New()
	wo.put(workorders.WorkOrderDetail{
		WorkOrder: workorders.WorkOrder{
			ID: id, WONo: "WO-1", AssetID: uuid.New(), Title: "Ganti bearing",
			WOType: workorders.TypeRepair, Priority: workorders.PriorityHigh,
			ExecutorType: workorders.ExecutorInternal, Status: workorders.StatusDisetujui,
			EstimatedCost: "100000.00", HoldTimeoutHours: 48, Version: 1,
		},
	})

	reader := tenantGrants(authz.WORead)
	creator := tenantGrants(authz.WOCreate)
	executor := tenantGrants(authz.WOExecute)

	// Reader (wo.read only) can list, report, and get; forbidden on create, patch, submit, transition.
	if rec := serveWorkOrders(t, reader, wo, "GET", "/api/v1/work-orders", ""); rec.Code != http.StatusOK {
		t.Fatalf("reader GET list = %d, want 200", rec.Code)
	}
	if rec := serveWorkOrders(t, reader, wo, "GET", "/api/v1/work-orders/emergency-report", ""); rec.Code != http.StatusOK {
		t.Fatalf("reader GET emergency-report = %d, want 200", rec.Code)
	}
	if rec := serveWorkOrders(t, creator, wo, "GET", "/api/v1/work-orders/emergency-report", ""); rec.Code != http.StatusForbidden {
		t.Errorf("creator without wo.read GET emergency-report = %d, want 403", rec.Code)
	}
	if rec := serveWorkOrders(t, reader, wo, "GET", "/api/v1/work-orders/"+id.String(), ""); rec.Code != http.StatusOK {
		t.Fatalf("reader GET detail = %d, want 200", rec.Code)
	}
	if rec := serveWorkOrders(t, reader, wo, "POST", "/api/v1/work-orders", `{}`); rec.Code != http.StatusForbidden {
		t.Errorf("reader POST create = %d, want 403", rec.Code)
	}
	if rec := serveWorkOrders(t, reader, wo, "PATCH", "/api/v1/work-orders/"+id.String(), `{}`); rec.Code != http.StatusForbidden {
		t.Errorf("reader PATCH = %d, want 403", rec.Code)
	}
	if rec := serveWorkOrders(t, reader, wo, "POST", "/api/v1/work-orders/"+id.String()+"/submit", `{"version":1}`); rec.Code != http.StatusForbidden {
		t.Errorf("reader POST submit = %d, want 403", rec.Code)
	}
	if rec := serveWorkOrders(t, reader, wo, "POST", "/api/v1/work-orders/"+id.String()+"/transition", `{"target_status":"DIJADWALKAN","version":1}`); rec.Code != http.StatusForbidden {
		t.Errorf("reader POST transition = %d, want 403", rec.Code)
	}

	// Creator (wo.create only) can transition to DIJADWALKAN, forbidden on DIKERJAKAN/DITUNDA/SELESAI.
	if rec := serveWorkOrders(t, creator, wo, "POST", "/api/v1/work-orders/"+id.String()+"/transition", `{"target_status":"DIJADWALKAN","version":1}`); rec.Code != http.StatusOK {
		t.Fatalf("creator transition DIJADWALKAN = %d (%s), want 200", rec.Code, rec.Body.String())
	}
	for _, st := range []string{"DIKERJAKAN", "DITUNDA", "SELESAI"} {
		rec := serveWorkOrders(t, creator, wo, "POST", "/api/v1/work-orders/"+id.String()+"/transition", `{"target_status":"`+st+`","version":2,"reason":"x"}`)
		if rec.Code != http.StatusForbidden {
			t.Errorf("creator transition %s = %d, want 403", st, rec.Code)
		}
	}

	// Executor (wo.execute only) can transition to DIKERJAKAN, forbidden on DIJADWALKAN/DITUTUP.
	if rec := serveWorkOrders(t, executor, wo, "POST", "/api/v1/work-orders/"+id.String()+"/transition", `{"target_status":"DIKERJAKAN","version":2}`); rec.Code != http.StatusOK {
		t.Fatalf("executor transition DIKERJAKAN = %d (%s), want 200", rec.Code, rec.Body.String())
	}
	for _, st := range []string{"DIJADWALKAN", "DITUTUP"} {
		rec := serveWorkOrders(t, executor, wo, "POST", "/api/v1/work-orders/"+id.String()+"/transition", `{"target_status":"`+st+`","version":3}`)
		if rec.Code != http.StatusForbidden {
			t.Errorf("executor transition %s = %d, want 403", st, rec.Code)
		}
	}
}

func TestWorkOrdersCreateListGet(t *testing.T) {
	wo := &fakeWorkOrders{}
	grants := tenantGrants(authz.WORead, authz.WOCreate)
	assetID := uuid.New()
	siteID := uuid.New()
	wrID := uuid.New()

	// Validation error on empty payload -> 422 with fields.
	rec := serveWorkOrders(t, grants, wo, "POST", "/api/v1/work-orders", `{}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty create = %d, want 422", rec.Code)
	}
	var errResp errorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
		t.Fatal(err)
	}
	if errResp.Fields["asset_id"] != "required" || errResp.Fields["title"] != "required" || errResp.Fields["wo_type"] != "invalid" {
		t.Errorf("unexpected fields: %+v", errResp.Fields)
	}

	// Invalid RFC3339 scheduled_start -> 422 with field error.
	rec = serveWorkOrders(t, grants, wo, "POST", "/api/v1/work-orders", `{
		"asset_id": "`+assetID.String()+`",
		"title": "Overhaul Pompa",
		"wo_type": "REPAIR",
		"scheduled_start": "not-a-date"
	}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad scheduled_start = %d, want 422", rec.Code)
	}
	errResp = errorResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
		t.Fatal(err)
	}
	if errResp.Fields["scheduled_start"] != "invalid" {
		t.Errorf("expected scheduled_start=invalid, got %+v", errResp.Fields)
	}

	// Valid create returns 201 with non-nil slices and allowed_transitions.
	rec = serveWorkOrders(t, grants, wo, "POST", "/api/v1/work-orders", `{
		"asset_id": "`+assetID.String()+`",
		"title": "Overhaul Pompa",
		"description": "Ganti seal dan bearing",
		"wo_type": "REPAIR",
		"priority": "HIGH",
		"estimated_cost": "250000.00",
		"tasks": [{"title": "Bongkar casing"}],
		"parts": [{"part_name": "Mechanical Seal", "planned_qty": "2", "unit_cost": "50000"}]
	}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d (%s), want 201", rec.Code, rec.Body.String())
	}
	bodyStr := rec.Body.String()
	for _, want := range []string{`"tools":[]`, `"labor":[]`, `"status_history":[]`, `"allowed_transitions":["MENUNGGU_APPROVAL"]`} {
		if !strings.Contains(bodyStr, want) {
			t.Errorf("expected %s in create response: %s", want, bodyStr)
		}
	}
	var created workOrderDetailJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.Status != workorders.StatusDraft || len(created.Tasks) != 1 || len(created.Parts) != 1 {
		t.Fatalf("unexpected created detail: %+v", created)
	}

	// Get by ID -> 200.
	rec = serveWorkOrders(t, grants, wo, "GET", "/api/v1/work-orders/"+created.ID.String(), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get = %d, want 200", rec.Code)
	}

	// Get unknown ID -> 404.
	rec = serveWorkOrders(t, grants, wo, "GET", "/api/v1/work-orders/"+uuid.NewString(), "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("get unknown = %d, want 404", rec.Code)
	}

	// List with filters -> 200 with items and total.
	rec = serveWorkOrders(t, grants, wo, "GET",
		"/api/v1/work-orders?status=DRAFT&priority=HIGH&wo_type=REPAIR&asset_id="+assetID.String()+
			"&site_id="+siteID.String()+"&work_request_id="+wrID.String()+"&search=pompa&limit=20&offset=5", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d (%s), want 200", rec.Code, rec.Body.String())
	}
	if wo.lastFilter.Status != workorders.StatusDraft ||
		wo.lastFilter.Priority != workorders.PriorityHigh ||
		wo.lastFilter.WOType != workorders.TypeRepair ||
		wo.lastFilter.AssetID != assetID ||
		wo.lastFilter.SiteID != siteID ||
		wo.lastFilter.WorkRequestID != wrID ||
		wo.lastFilter.Query != "pompa" ||
		wo.lastFilter.Limit != 20 ||
		wo.lastFilter.Offset != 5 {
		t.Errorf("unexpected filter: %+v", wo.lastFilter)
	}
	var listResp struct {
		Items []workOrderJSON `json:"items"`
		Total int             `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if listResp.Total != 1 || len(listResp.Items) != 1 {
		t.Errorf("unexpected list response: %+v", listResp)
	}

	// Invalid query params -> 400.
	rec = serveWorkOrders(t, grants, wo, "GET", "/api/v1/work-orders?status=BOGUS&limit=999&offset=-1", "")
	if rec.Code != http.StatusBadRequest {
		t.Errorf("invalid list query = %d, want 400", rec.Code)
	}
}

func TestWorkOrdersUpdatePlanSubmitAndTransition(t *testing.T) {
	wo := &fakeWorkOrders{}
	grants := tenantGrants(authz.WORead, authz.WOCreate, authz.WOExecute)
	id := uuid.New()
	wo.put(workorders.WorkOrderDetail{
		WorkOrder: workorders.WorkOrder{
			ID: id, WONo: "WO-2", AssetID: uuid.New(), Title: "Inspeksi Panel",
			WOType: workorders.TypeInspection, Priority: workorders.PriorityMedium,
			ExecutorType: workorders.ExecutorInternal, Status: workorders.StatusDraft,
			EstimatedCost: "100000.00", HoldTimeoutHours: 48, Version: 1,
		},
	})

	// UpdatePlan with reapproval_triggered=true.
	wo.reapprovalTriggered = true
	rec := serveWorkOrders(t, grants, wo, "PATCH", "/api/v1/work-orders/"+id.String(), `{
		"version": 1,
		"title": "Inspeksi Panel Utama",
		"wo_type": "INSPECTION",
		"priority": "HIGH",
		"estimated_cost": "500000.00"
	}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("updatePlan = %d (%s), want 200", rec.Code, rec.Body.String())
	}
	var updResp struct {
		WorkOrder           workOrderDetailJSON `json:"work_order"`
		ReapprovalTriggered bool                `json:"reapproval_triggered"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &updResp); err != nil {
		t.Fatal(err)
	}
	if !updResp.ReapprovalTriggered || updResp.WorkOrder.Status != workorders.StatusMenungguApproval || updResp.WorkOrder.Version != 2 {
		t.Fatalf("unexpected updatePlan response: %+v", updResp)
	}

	// Approval-controlled transition from MENUNGGU_APPROVAL -> 409 approval_controlled.
	rec = serveWorkOrders(t, grants, wo, "POST", "/api/v1/work-orders/"+id.String()+"/transition",
		`{"target_status":"DISETUJUI","version":2}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"approval_controlled"`) {
		t.Fatalf("approval controlled = %d %s, want 409 approval_controlled", rec.Code, rec.Body.String())
	}

	// Reset to DRAFT to test Submit.
	d := wo.rows[id]
	d.Status = workorders.StatusDraft
	wo.put(d)

	rec = serveWorkOrders(t, grants, wo, "POST", "/api/v1/work-orders/"+id.String()+"/submit", `{"version":2}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("submit = %d (%s), want 200", rec.Code, rec.Body.String())
	}

	// Move to DIKERJAKAN and test DITUNDA requires reason -> 400 reason_required.
	d = wo.rows[id]
	d.Status = workorders.StatusDikerjakan
	wo.put(d)

	rec = serveWorkOrders(t, grants, wo, "POST", "/api/v1/work-orders/"+id.String()+"/transition",
		`{"target_status":"DITUNDA","version":3}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"reason_required"`) {
		t.Fatalf("hold without reason = %d %s, want 400 reason_required", rec.Code, rec.Body.String())
	}

	// DITUNDA with reason -> 200.
	rec = serveWorkOrders(t, grants, wo, "POST", "/api/v1/work-orders/"+id.String()+"/transition",
		`{"target_status":"DITUNDA","version":3,"reason":"Menunggu spare part","hold_timeout_hours":72}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("hold with reason = %d (%s), want 200", rec.Code, rec.Body.String())
	}
	if wo.lastTransition.HoldTimeoutHours != 72 || wo.lastTransition.Reason != "Menunggu spare part" {
		t.Errorf("unexpected transition input: %+v", wo.lastTransition)
	}

	// Version conflict -> 409 version_conflict.
	rec = serveWorkOrders(t, grants, wo, "POST", "/api/v1/work-orders/"+id.String()+"/transition",
		`{"target_status":"DIKERJAKAN","version":1}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"version_conflict"`) {
		t.Fatalf("version conflict = %d %s, want 409 version_conflict", rec.Code, rec.Body.String())
	}
}

func TestWorkOrdersErrorMapping(t *testing.T) {
	grants := tenantGrants(authz.WORead, authz.WOCreate)
	id := uuid.New()

	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
		retryAfter string
	}{
		{"not_found", workorders.ErrNotFound, http.StatusNotFound, "not_found", ""},
		{"validation", workorders.ErrValidation, http.StatusUnprocessableEntity, "validation_failed", ""},
		{"validation_fields", &workorders.ValidationError{Fields: map[string]string{"title": "required"}}, http.StatusUnprocessableEntity, "validation_failed", ""},
		{"invalid_transition", workorders.ErrInvalidTransition, http.StatusBadRequest, "invalid_transition", ""},
		{"reason_required", workorders.ErrReasonRequired, http.StatusBadRequest, "reason_required", ""},
		{"forbidden", workorders.ErrForbidden, http.StatusForbidden, "forbidden", ""},
		{"version_conflict", workorders.ErrVersionConflict, http.StatusConflict, "version_conflict", ""},
		{"invalid_status", workorders.ErrInvalidStatus, http.StatusConflict, "invalid_status", ""},
		{"approval_controlled", workorders.ErrApprovalControlled, http.StatusConflict, "approval_controlled", ""},
		{"wr_not_verified", workorders.ErrWorkRequestNotVerified, http.StatusConflict, "work_request_not_verified", ""},
		{"wr_already_linked", workorders.ErrWorkRequestAlreadyLinked, http.StatusConflict, "work_request_already_linked", ""},
		{"wr_asset_mismatch", workorders.ErrWorkRequestAssetMismatch, http.StatusConflict, "work_request_asset_mismatch", ""},
		{"no_approval_rule", workorders.ErrNoApprovalRule, http.StatusConflict, "no_approval_rule", ""},
		{"approval_escalated", workorders.ErrApprovalEscalated, http.StatusConflict, "approval_escalated", ""},
		{"retroactive_approval_required", workorders.ErrRetroactiveApprovalRequired, http.StatusConflict, "retroactive_approval_required", ""},
		{"template_not_found", workorders.ErrTemplateNotFound, http.StatusConflict, "template_not_found", ""},
		{"template_inactive", workorders.ErrTemplateInactive, http.StatusConflict, "template_inactive", ""},
		{"employee_inactive", workorders.ErrEmployeeInactive, http.StatusConflict, "employee_inactive", ""},
		{"vendor_inactive", workorders.ErrVendorInactive, http.StatusConflict, "vendor_inactive", ""},
		{"vendor_wrong_role", workorders.ErrVendorWrongRole, http.StatusConflict, "vendor_wrong_role", ""},
		{"busy", workorders.ErrBusy, http.StatusServiceUnavailable, "busy", "1"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wo := &fakeWorkOrders{err: tc.err}
			rec := serveWorkOrders(t, grants, wo, "GET", "/api/v1/work-orders/"+id.String(), "")
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body=%s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), `"`+tc.wantCode+`"`) {
				t.Errorf("body = %s, want code %q", rec.Body.String(), tc.wantCode)
			}
			if tc.retryAfter != "" && rec.Header().Get("Retry-After") != tc.retryAfter {
				t.Errorf("Retry-After = %q, want %q", rec.Header().Get("Retry-After"), tc.retryAfter)
			}
		})
	}
}

func TestWorkOrdersEmergencyAndReport(t *testing.T) {
	wo := &fakeWorkOrders{}
	grants := tenantGrants(authz.WORead, authz.WOCreate)
	assetID := uuid.New()
	siteID := uuid.New()

	// Emergency create without emergency_reason -> 422.
	rec := serveWorkOrders(t, grants, wo, "POST", "/api/v1/work-orders", `{
		"asset_id": "`+assetID.String()+`",
		"title": "Perbaikan Darurat Trafo",
		"wo_type": "REPAIR",
		"is_emergency": true
	}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("emergency without reason = %d (%s), want 422", rec.Code, rec.Body.String())
	}
	var errResp errorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
		t.Fatal(err)
	}
	if errResp.Fields["emergency_reason"] != "required" {
		t.Errorf("expected emergency_reason=required, got %+v", errResp.Fields)
	}

	// Normal create with emergency_reason -> 422.
	rec = serveWorkOrders(t, grants, wo, "POST", "/api/v1/work-orders", `{
		"asset_id": "`+assetID.String()+`",
		"title": "Perbaikan Rutin",
		"wo_type": "REPAIR",
		"is_emergency": false,
		"emergency_reason": "Tidak seharusnya diisi"
	}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("normal with emergency_reason = %d (%s), want 422", rec.Code, rec.Body.String())
	}
	errResp = errorResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
		t.Fatal(err)
	}
	if errResp.Fields["emergency_reason"] != "forbidden_for_normal" {
		t.Errorf("expected emergency_reason=forbidden_for_normal, got %+v", errResp.Fields)
	}

	// Valid emergency create -> 201 DIKERJAKAN + REQUIRED.
	rec = serveWorkOrders(t, grants, wo, "POST", "/api/v1/work-orders", `{
		"asset_id": "`+assetID.String()+`",
		"title": "Perbaikan Darurat Trafo",
		"wo_type": "REPAIR",
		"priority": "CRITICAL",
		"is_emergency": true,
		"emergency_reason": "Trafo utama overheat, risiko kebakaran"
	}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("emergency create = %d (%s), want 201", rec.Code, rec.Body.String())
	}
	var created workOrderDetailJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if !created.IsEmergency ||
		created.Status != workorders.StatusDikerjakan ||
		created.EmergencyReason != "Trafo utama overheat, risiko kebakaran" ||
		created.RetroactiveApprovalStatus == nil ||
		*created.RetroactiveApprovalStatus != workorders.RetroRequired {
		t.Fatalf("unexpected emergency create detail: %+v", created)
	}

	// List filters is_emergency and retroactive_approval_status.
	rec = serveWorkOrders(t, grants, wo, "GET", "/api/v1/work-orders?is_emergency=true&retroactive_approval_status=REQUIRED", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list emergency = %d (%s), want 200", rec.Code, rec.Body.String())
	}
	if wo.lastFilter.IsEmergency == nil || !*wo.lastFilter.IsEmergency || wo.lastFilter.RetroactiveApprovalStatus != workorders.RetroRequired {
		t.Errorf("unexpected list filter: %+v", wo.lastFilter)
	}
	rec = serveWorkOrders(t, grants, wo, "GET", "/api/v1/work-orders?retroactive_approval_status=BOGUS", "")
	if rec.Code != http.StatusBadRequest {
		t.Errorf("invalid retroactive_approval_status in list = %d, want 400", rec.Code)
	}

	// Empty emergency report always serializes empty slices as [].
	rec = serveWorkOrders(t, grants, wo, "GET", "/api/v1/work-orders/emergency-report", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("empty emergency report = %d (%s), want 200", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"by_site":[]`) || !strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Errorf("expected empty arrays in report response: %s", rec.Body.String())
	}

	// Report with full query params and populated data.
	fromStr := "2026-04-01T00:00:00Z"
	toStr := "2026-04-30T23:59:59Z"
	retroPending := workorders.RetroPending
	wo.report = workorders.EmergencyReport{
		Summary: workorders.EmergencyReportSummary{
			TotalEmergency:      2,
			TotalAllWO:          5,
			EmergencyRatioPct:   40,
			RequiredRetroactive: 1,
			PendingRetroactive:  1,
		},
		BySite: []workorders.EmergencySiteSummary{
			{
				SiteID:              siteID,
				SiteName:            "Site Utama",
				EmergencyCount:      2,
				TotalWOCount:        5,
				EmergencyRatioPct:   40,
				RequiredRetroactive: 1,
				PendingRetroactive:  1,
			},
		},
		Items: []workorders.WorkOrder{
			{
				ID:                        uuid.New(),
				WONo:                      "WO-20260401-EMG00001",
				AssetID:                   assetID,
				CompanyID:                 companyID,
				SiteID:                    siteID,
				SiteName:                  "Site Utama",
				Title:                     "Perbaikan Darurat",
				WOType:                    workorders.TypeRepair,
				Priority:                  workorders.PriorityCritical,
				IsEmergency:               true,
				EmergencyReason:           "Kebocoran pipa utama",
				RetroactiveApprovalStatus: &retroPending,
				Status:                    workorders.StatusDikerjakan,
				ExecutorType:              workorders.ExecutorInternal,
				EstimatedCost:             "150000.00",
				HoldTimeoutHours:          48,
				Version:                   2,
			},
		},
		Total: 1,
	}
	rec = serveWorkOrders(t, grants, wo, "GET",
		"/api/v1/work-orders/emergency-report?site_id="+siteID.String()+
			"&from="+fromStr+"&to="+toStr+"&retroactive_approval_status=PENDING&limit=10&offset=5", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("emergency report = %d (%s), want 200", rec.Code, rec.Body.String())
	}
	if wo.lastReportFilter.SiteID != siteID ||
		wo.lastReportFilter.From == nil || wo.lastReportFilter.To == nil ||
		wo.lastReportFilter.RetroactiveApprovalStatus != workorders.RetroPending ||
		wo.lastReportFilter.Limit != 10 || wo.lastReportFilter.Offset != 5 {
		t.Errorf("unexpected report filter: %+v", wo.lastReportFilter)
	}
	var repResp emergencyReportJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &repResp); err != nil {
		t.Fatal(err)
	}
	if repResp.Summary.TotalEmergency != 2 || repResp.Summary.EmergencyRatioPct != 40 ||
		len(repResp.BySite) != 1 || len(repResp.Items) != 1 || repResp.Total != 1 {
		t.Fatalf("unexpected report response: %+v", repResp)
	}

	// Invalid report query params -> 400.
	rec = serveWorkOrders(t, grants, wo, "GET",
		"/api/v1/work-orders/emergency-report?from=2026-04-30T00:00:00Z&to=2026-04-01T00:00:00Z&retroactive_approval_status=BAD", "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid report query = %d, want 400", rec.Code)
	}
}

func TestWorkOrdersCreateWithJobTemplate(t *testing.T) {
	wo := &fakeWorkOrders{}
	grants := tenantGrants(authz.WORead, authz.WOCreate)
	assetID := uuid.New()
	templateID := uuid.New()

	// Invalid job_template_id -> 422.
	rec := serveWorkOrders(t, grants, wo, "POST", "/api/v1/work-orders", `{
		"asset_id": "`+assetID.String()+`",
		"job_template_id": "not-a-uuid",
		"title": "PM Pompa",
		"wo_type": "MAINTENANCE"
	}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad job_template_id = %d (%s), want 422", rec.Code, rec.Body.String())
	}
	var errResp errorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
		t.Fatal(err)
	}
	if errResp.Fields["job_template_id"] != "invalid" {
		t.Errorf("expected job_template_id=invalid, got %+v", errResp.Fields)
	}

	// Valid job_template_id -> 201 and echoed in JSON.
	rec = serveWorkOrders(t, grants, wo, "POST", "/api/v1/work-orders", `{
		"asset_id": "`+assetID.String()+`",
		"job_template_id": "`+templateID.String()+`",
		"title": "PM Pompa Bulanan",
		"wo_type": "MAINTENANCE"
	}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create with template = %d (%s), want 201", rec.Code, rec.Body.String())
	}
	if wo.lastCreate.JobTemplateID == nil || *wo.lastCreate.JobTemplateID != templateID {
		t.Fatalf("lastCreate.JobTemplateID = %v, want %s", wo.lastCreate.JobTemplateID, templateID)
	}
	var created workOrderDetailJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.JobTemplateID == nil || *created.JobTemplateID != templateID ||
		created.JobTemplateCode != "TPL-001" || created.JobTemplateName != "Preventive Pompa" {
		t.Fatalf("unexpected template fields in response: %+v", created)
	}

	// Valid job_template_id with omitted wo_type, priority, estimated_cost, tasks, parts, tools -> 201
	// and preserves empty fields so the store applies template defaults and cost reconciliation.
	rec = serveWorkOrders(t, grants, wo, "POST", "/api/v1/work-orders", `{
		"asset_id": "`+assetID.String()+`",
		"job_template_id": "`+templateID.String()+`",
		"title": "PM Pompa dari Template"
	}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create with template defaults = %d (%s), want 201", rec.Code, rec.Body.String())
	}
	if wo.lastCreate.JobTemplateID == nil || *wo.lastCreate.JobTemplateID != templateID {
		t.Fatalf("lastCreate.JobTemplateID = %v, want %s", wo.lastCreate.JobTemplateID, templateID)
	}
	if wo.lastCreate.WOType != "" || wo.lastCreate.Priority != "" || wo.lastCreate.EstimatedCost != "" {
		t.Errorf("expected empty template-defaulted fields, got wo_type=%q priority=%q estimated_cost=%q",
			wo.lastCreate.WOType, wo.lastCreate.Priority, wo.lastCreate.EstimatedCost)
	}
	if len(wo.lastCreate.Tasks) != 0 || len(wo.lastCreate.Parts) != 0 || len(wo.lastCreate.Tools) != 0 {
		t.Errorf("expected empty plan slices, got tasks=%d parts=%d tools=%d",
			len(wo.lastCreate.Tasks), len(wo.lastCreate.Parts), len(wo.lastCreate.Tools))
	}
}
