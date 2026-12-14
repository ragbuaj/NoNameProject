package httpapi

import (
	"context"
	"encoding/json"
	"errors"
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
	markReadyErr        error
	rows                map[uuid.UUID]workorders.WorkOrderDetail
	photos              map[uuid.UUID]workorders.Photo
	deletedPending      []uuid.UUID
	report              workorders.EmergencyReport
	lastFilter          workorders.ListFilter
	lastReportFilter    workorders.EmergencyReportFilter
	lastCreate          workorders.CreateInput
	lastUpdate          workorders.UpdatePlanInput
	lastTransition      workorders.TransitionInput
	lastActualPart      workorders.RecordActualPartInput
	lastActualLabor     workorders.RecordActualLaborInput
	lastLaborTimer      workorders.LaborTimerInput
	lastExecution       workorders.UpdateExecutionInput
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

func (f *fakeWorkOrders) ToggleTask(_ context.Context, _ authz.Scoped, actor, woID, taskID uuid.UUID, completed bool) (workorders.TaskResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return workorders.TaskResult{}, f.err
	}
	d, ok := f.rows[woID]
	if !ok {
		return workorders.TaskResult{}, workorders.ErrNotFound
	}
	if d.Status != workorders.StatusDikerjakan {
		return workorders.TaskResult{}, workorders.ErrInvalidStatus
	}
	now := time.Now().UTC()
	for i := range d.Tasks {
		if d.Tasks[i].ID == taskID {
			d.Tasks[i].IsCompleted = completed
			if completed {
				d.Tasks[i].CompletedBy = &actor
				d.Tasks[i].CompletedAt = &now
			} else {
				d.Tasks[i].CompletedBy = nil
				d.Tasks[i].CompletedAt = nil
			}
			d.Tasks[i].UpdatedAt = now
			d.Version++
			d.UpdatedAt = now
			f.rows[woID] = d
			return workorders.TaskResult{Task: d.Tasks[i], WOVersion: d.Version}, nil
		}
	}
	return workorders.TaskResult{}, workorders.ErrTaskNotFound
}

func (f *fakeWorkOrders) RecordActualPart(_ context.Context, _ authz.Scoped, _ uuid.UUID, woID uuid.UUID, in workorders.RecordActualPartInput) (workorders.PartResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastActualPart = in
	if f.err != nil {
		return workorders.PartResult{}, f.err
	}
	d, ok := f.rows[woID]
	if !ok {
		return workorders.PartResult{}, workorders.ErrNotFound
	}
	if d.Status != workorders.StatusDikerjakan {
		return workorders.PartResult{}, workorders.ErrInvalidStatus
	}
	now := time.Now().UTC()
	var actPtr *string
	if in.ComponentAction != "" {
		a := string(in.ComponentAction)
		actPtr = &a
	}
	if in.PartID != nil {
		for i := range d.Parts {
			if d.Parts[i].ID == *in.PartID {
				d.Parts[i].ActualQty = in.ActualQty
				if in.AssetComponentID != nil {
					d.Parts[i].AssetComponentID = in.AssetComponentID
				}
				if actPtr != nil {
					d.Parts[i].ComponentAction = actPtr
					if d.Parts[i].AssetComponentID != nil {
						d.Parts[i].ComponentEventRecorded = true
					}
				}
				if in.Notes != "" {
					d.Parts[i].Notes = in.Notes
				}
				d.Parts[i].UpdatedAt = now
				d.Version++
				d.UpdatedAt = now
				f.rows[woID] = d
				return workorders.PartResult{Part: d.Parts[i], WOVersion: d.Version}, nil
			}
		}
		return workorders.PartResult{}, workorders.ErrPartNotFound
	}
	p := workorders.Part{
		ID:                     uuid.New(),
		WorkOrderID:            woID,
		PartName:               in.PartName,
		PartCode:               in.PartCode,
		StockItemID:            in.StockItemID,
		AssetComponentID:       in.AssetComponentID,
		PlannedQty:             in.ActualQty,
		ActualQty:              in.ActualQty,
		Unit:                   in.Unit,
		UnitCost:               in.UnitCost,
		ComponentAction:        actPtr,
		ComponentEventRecorded: in.AssetComponentID != nil && actPtr != nil,
		Notes:                  in.Notes,
		CreatedAt:              now,
		UpdatedAt:              now,
	}
	d.Parts = append(d.Parts, p)
	d.Version++
	d.UpdatedAt = now
	f.rows[woID] = d
	return workorders.PartResult{Part: p, WOVersion: d.Version}, nil
}

func (f *fakeWorkOrders) RecordActualLabor(_ context.Context, _ authz.Scoped, _ uuid.UUID, woID uuid.UUID, in workorders.RecordActualLaborInput) (workorders.LaborResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastActualLabor = in
	if f.err != nil {
		return workorders.LaborResult{}, f.err
	}
	d, ok := f.rows[woID]
	if !ok {
		return workorders.LaborResult{}, workorders.ErrNotFound
	}
	if d.Status != workorders.StatusDikerjakan {
		return workorders.LaborResult{}, workorders.ErrInvalidStatus
	}
	now := time.Now().UTC()
	if in.LaborID != nil {
		for i := range d.Labor {
			if d.Labor[i].ID == *in.LaborID {
				d.Labor[i].ActualMinutes = in.ActualMinutes
				if in.EmployeeID != nil {
					d.Labor[i].EmployeeID = in.EmployeeID
				}
				if in.RoleLabel != "" {
					d.Labor[i].RoleLabel = in.RoleLabel
				}
				if in.Notes != "" {
					d.Labor[i].Notes = in.Notes
				}
				d.Labor[i].UpdatedAt = now
				d.Version++
				d.UpdatedAt = now
				f.rows[woID] = d
				return workorders.LaborResult{Labor: d.Labor[i], WOVersion: d.Version}, nil
			}
		}
		return workorders.LaborResult{}, workorders.ErrLaborNotFound
	}
	l := workorders.Labor{
		ID:            uuid.New(),
		WorkOrderID:   woID,
		EmployeeID:    in.EmployeeID,
		RoleLabel:     in.RoleLabel,
		ActualMinutes: in.ActualMinutes,
		HourlyRate:    in.HourlyRate,
		Notes:         in.Notes,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	d.Labor = append(d.Labor, l)
	d.Version++
	d.UpdatedAt = now
	f.rows[woID] = d
	return workorders.LaborResult{Labor: l, WOVersion: d.Version}, nil
}

func (f *fakeWorkOrders) ControlLaborTimer(_ context.Context, _ authz.Scoped, _ uuid.UUID, woID uuid.UUID, in workorders.LaborTimerInput) (workorders.LaborResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastLaborTimer = in
	if f.err != nil {
		return workorders.LaborResult{}, f.err
	}
	d, ok := f.rows[woID]
	if !ok {
		return workorders.LaborResult{}, workorders.ErrNotFound
	}
	if d.Status != workorders.StatusDikerjakan {
		return workorders.LaborResult{}, workorders.ErrInvalidStatus
	}
	now := time.Now().UTC()
	idx := -1
	if in.LaborID != nil {
		for i := range d.Labor {
			if d.Labor[i].ID == *in.LaborID {
				idx = i
				break
			}
		}
		if idx == -1 {
			return workorders.LaborResult{}, workorders.ErrLaborNotFound
		}
	} else if len(d.Labor) > 0 {
		idx = 0
	}

	switch in.Action {
	case workorders.TimerActionStart:
		if idx >= 0 {
			if d.Labor[idx].TimerStartedAt != nil {
				return workorders.LaborResult{}, workorders.ErrTimerAlreadyRunning
			}
			d.Labor[idx].TimerStartedAt = &now
			d.Labor[idx].UpdatedAt = now
		} else {
			d.Labor = append(d.Labor, workorders.Labor{
				ID:             uuid.New(),
				WorkOrderID:    woID,
				EmployeeID:     in.EmployeeID,
				TimerStartedAt: &now,
				CreatedAt:      now,
				UpdatedAt:      now,
			})
			idx = len(d.Labor) - 1
		}
	case workorders.TimerActionPause:
		if idx == -1 || d.Labor[idx].TimerStartedAt == nil {
			return workorders.LaborResult{}, workorders.ErrTimerNotRunning
		}
		d.Labor[idx].ActualMinutes++
		d.Labor[idx].TimerStartedAt = nil
		d.Labor[idx].UpdatedAt = now
	}
	d.Version++
	d.UpdatedAt = now
	f.rows[woID] = d
	return workorders.LaborResult{Labor: d.Labor[idx], WOVersion: d.Version}, nil
}

func (f *fakeWorkOrders) CreatePendingPhoto(_ context.Context, _ authz.Scoped, actor, woID uuid.UUID, in workorders.CreatePhotoInput) (workorders.Photo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return workorders.Photo{}, f.err
	}
	d, ok := f.rows[woID]
	if !ok {
		return workorders.Photo{}, workorders.ErrNotFound
	}
	if d.Status != workorders.StatusDikerjakan {
		return workorders.Photo{}, workorders.ErrInvalidStatus
	}
	if f.photos == nil {
		f.photos = map[uuid.UUID]workorders.Photo{}
	}
	p := workorders.Photo{
		ID:          uuid.New(),
		WorkOrderID: woID,
		Phase:       in.Phase,
		FileName:    in.FileName,
		ContentType: in.ContentType,
		SizeBytes:   in.SizeBytes,
		Status:      workorders.PhotoStatusPending,
		UploadedBy:  actor,
		CreatedAt:   time.Now().UTC(),
	}
	f.photos[p.ID] = p
	return p, nil
}

func (f *fakeWorkOrders) MarkPhotoReady(_ context.Context, _ authz.Scoped, _ uuid.UUID, woID, photoID uuid.UUID) (workorders.PhotoResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.markReadyErr != nil {
		return workorders.PhotoResult{}, f.markReadyErr
	}
	if f.err != nil {
		return workorders.PhotoResult{}, f.err
	}
	p, ok := f.photos[photoID]
	if !ok || p.WorkOrderID != woID {
		return workorders.PhotoResult{}, workorders.ErrPhotoNotFound
	}
	d := f.rows[woID]
	if p.Status == workorders.PhotoStatusReady {
		return workorders.PhotoResult{Photo: p, WOVersion: d.Version}, nil
	}
	p.Status = workorders.PhotoStatusReady
	f.photos[photoID] = p
	if d, ok := f.rows[woID]; ok {
		d.Photos = append(d.Photos, p)
		d.Version++
		f.rows[woID] = d
		return workorders.PhotoResult{Photo: p, WOVersion: d.Version}, nil
	}
	return workorders.PhotoResult{Photo: p}, nil
}

func (f *fakeWorkOrders) DeletePendingPhoto(_ context.Context, _ authz.Scoped, woID, photoID uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deletedPending = append(f.deletedPending, photoID)
	p, ok := f.photos[photoID]
	if ok && p.WorkOrderID == woID && p.Status == workorders.PhotoStatusPending {
		delete(f.photos, photoID)
	}
	return nil
}

func (f *fakeWorkOrders) GetPhoto(_ context.Context, _ authz.Scoped, woID, photoID uuid.UUID) (workorders.Photo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return workorders.Photo{}, f.err
	}
	p, ok := f.photos[photoID]
	if !ok || p.WorkOrderID != woID {
		return workorders.Photo{}, workorders.ErrPhotoNotFound
	}
	return p, nil
}

func (f *fakeWorkOrders) UpdateExecution(_ context.Context, _ authz.Scoped, _ uuid.UUID, woID uuid.UUID, in workorders.UpdateExecutionInput) (workorders.WorkOrderDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastExecution = in
	if f.err != nil {
		return workorders.WorkOrderDetail{}, f.err
	}
	d, ok := f.rows[woID]
	if !ok {
		return workorders.WorkOrderDetail{}, workorders.ErrNotFound
	}
	if d.Version != in.Version {
		return workorders.WorkOrderDetail{}, workorders.ErrVersionConflict
	}
	if d.Status != workorders.StatusDikerjakan {
		return workorders.WorkOrderDetail{}, workorders.ErrInvalidStatus
	}
	d.FailureSymptomID = in.FailureSymptomID
	d.FailureCauseID = in.FailureCauseID
	d.FailureActionID = in.FailureActionID
	d.PostWorkConditionID = in.PostWorkConditionID
	d.CompletionNotes = in.CompletionNotes
	d.Version++
	d.UpdatedAt = time.Now().UTC()
	f.rows[woID] = d
	return d, nil
}

func serveWorkOrders(t *testing.T, g authz.Grants, wo *fakeWorkOrders, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	return serveWorkOrdersWithFiles(t, g, wo, storage.NewMemory(), method, path, body)
}

func serveWorkOrdersWithFiles(t *testing.T, g authz.Grants, wo *fakeWorkOrders, files storage.FileStorage, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	quiet := slog.New(slog.DiscardHandler)
	authn := auth.Middleware(
		fixedVerifier{auth.Identity{Subject: "s", Tenant: tenant.MustParse(testTenant)}},
		fixedResolver{auth.User{ID: actorID}},
		quiet,
	)
	h := NewRouter(fakePinger{}, authn, &fakeOrg{}, &fakeAccess{grants: g}, &fakeEmployees{}, &fakeCategories{}, &fakeLocations{},
		&fakeVendors{}, &fakeTenantConfig{}, &fakeAssets{}, &fakeAttachments{}, &fakeMeters{}, &fakeImports{}, &fakeOnboarding{}, &fakeApprovals{}, &fakeWorkRequests{}, wo, &fakeJobTemplates{}, files, "https://app.test", quiet)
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
	for _, want := range []string{`"tools":[]`, `"labor":[]`, `"photos":[]`, `"status_history":[]`, `"allowed_transitions":["MENUNGGU_APPROVAL"]`} {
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
		{"task_not_found", workorders.ErrTaskNotFound, http.StatusNotFound, "not_found", ""},
		{"part_not_found", workorders.ErrPartNotFound, http.StatusNotFound, "not_found", ""},
		{"labor_not_found", workorders.ErrLaborNotFound, http.StatusNotFound, "not_found", ""},
		{"photo_not_found", workorders.ErrPhotoNotFound, http.StatusNotFound, "not_found", ""},
		{"timer_already_running", workorders.ErrTimerAlreadyRunning, http.StatusConflict, "timer_already_running", ""},
		{"timer_not_running", workorders.ErrTimerNotRunning, http.StatusConflict, "timer_not_running", ""},
		{"photo_limit", workorders.ErrPhotoLimit, http.StatusConflict, "photo_limit_reached", ""},
		{"invalid_failure_hierarchy", workorders.ErrInvalidFailureHierarchy, http.StatusConflict, "invalid_failure_hierarchy", ""},
		{"condition_inactive", workorders.ErrConditionInactive, http.StatusConflict, "condition_inactive", ""},
		{"completion_unmet", &workorders.CompletionError{Reasons: []string{"tasks_incomplete", "condition_required"}}, http.StatusConflict, "completion_requirements_unmet", ""},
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

func TestWorkOrdersExecutionRBAC(t *testing.T) {
	wo := &fakeWorkOrders{}
	id := uuid.New()
	tid := uuid.New()
	pid := uuid.New()
	wo.put(workorders.WorkOrderDetail{
		WorkOrder: workorders.WorkOrder{
			ID: id, WONo: "WO-EX-1", AssetID: uuid.New(), Title: "Eksekusi",
			WOType: workorders.TypeRepair, Priority: workorders.PriorityHigh,
			ExecutorType: workorders.ExecutorInternal, Status: workorders.StatusDikerjakan,
			EstimatedCost: "0.00", HoldTimeoutHours: 48, Version: 1,
		},
		Tasks: []workorders.Task{{ID: tid, WorkOrderID: id, Seq: 1, Title: "Cek baut"}},
	})
	wo.photos = map[uuid.UUID]workorders.Photo{
		pid: {ID: pid, WorkOrderID: id, Phase: workorders.PhotoPhaseBefore, FileName: "a.jpg", ContentType: "image/jpeg", SizeBytes: 36, Status: workorders.PhotoStatusReady, UploadedBy: actorID},
	}

	none := authz.Grants{}
	reader := tenantGrants(authz.WORead)
	executor := tenantGrants(authz.WOExecute)

	execCases := []struct {
		method, path, body string
	}{
		{"PATCH", "/api/v1/work-orders/" + id.String() + "/tasks/" + tid.String(), `{"is_completed":true}`},
		{"POST", "/api/v1/work-orders/" + id.String() + "/parts/actual", `{"part_name":"Seal","actual_qty":"1"}`},
		{"POST", "/api/v1/work-orders/" + id.String() + "/labor/actual", `{"actual_minutes":30}`},
		{"POST", "/api/v1/work-orders/" + id.String() + "/labor/timer", `{"action":"START"}`},
		{"POST", "/api/v1/work-orders/" + id.String() + "/photos/upload", `{"phase":"BEFORE","file_name":"a.jpg","content_type":"image/jpeg","size_bytes":36}`},
		{"POST", "/api/v1/work-orders/" + id.String() + "/photos/" + pid.String() + "/complete", `{}`},
		{"PATCH", "/api/v1/work-orders/" + id.String() + "/execution", `{"version":1}`},
	}

	for _, tc := range execCases {
		if rec := serveWorkOrders(t, none, wo, tc.method, tc.path, tc.body); rec.Code != http.StatusForbidden {
			t.Errorf("no grants %s %s = %d, want 403", tc.method, tc.path, rec.Code)
		}
		if rec := serveWorkOrders(t, reader, wo, tc.method, tc.path, tc.body); rec.Code != http.StatusForbidden {
			t.Errorf("wo.read %s %s = %d, want 403", tc.method, tc.path, rec.Code)
		}
	}

	// Photo download requires wo.read, not wo.execute.
	dlPath := "/api/v1/work-orders/" + id.String() + "/photos/" + pid.String() + "/download"
	if rec := serveWorkOrders(t, none, wo, "GET", dlPath, ""); rec.Code != http.StatusForbidden {
		t.Errorf("no grants GET download = %d, want 403", rec.Code)
	}
	if rec := serveWorkOrders(t, executor, wo, "GET", dlPath, ""); rec.Code != http.StatusForbidden {
		t.Errorf("wo.execute only GET download = %d, want 403", rec.Code)
	}
	if rec := serveWorkOrders(t, reader, wo, "GET", dlPath, ""); rec.Code != http.StatusOK {
		t.Errorf("wo.read GET download = %d (%s), want 200", rec.Code, rec.Body.String())
	}
}

func TestWorkOrdersExecutionTaskPartsLaborAndTimer(t *testing.T) {
	wo := &fakeWorkOrders{}
	id := uuid.New()
	taskID := uuid.New()
	partID := uuid.New()
	laborID := uuid.New()
	compID := uuid.New()
	empID := uuid.New()
	wo.put(workorders.WorkOrderDetail{
		WorkOrder: workorders.WorkOrder{
			ID: id, WONo: "WO-EX-2", AssetID: uuid.New(), Title: "Perbaikan Pompa",
			WOType: workorders.TypeRepair, Priority: workorders.PriorityHigh,
			ExecutorType: workorders.ExecutorInternal, Status: workorders.StatusDikerjakan,
			EstimatedCost: "100000.00", HoldTimeoutHours: 48, Version: 1,
		},
		Tasks: []workorders.Task{{ID: taskID, WorkOrderID: id, Seq: 1, Title: "Bongkar casing"}},
		Parts: []workorders.Part{{ID: partID, WorkOrderID: id, PartName: "Seal", PlannedQty: "2.000", ActualQty: "0.000", Unit: "pcs", UnitCost: "50000.00"}},
		Labor: []workorders.Labor{{ID: laborID, WorkOrderID: id, EmployeeID: &empID, RoleLabel: "Teknisi", PlannedMinutes: 60, HourlyRate: "100000.00"}},
	})
	grants := tenantGrants(authz.WOExecute, authz.WORead)

	// 1. Toggle task missing is_completed -> 422.
	rec := serveWorkOrders(t, grants, wo, "PATCH", "/api/v1/work-orders/"+id.String()+"/tasks/"+taskID.String(), `{}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("toggle task empty = %d, want 422", rec.Code)
	}

	// Toggle task true -> 200 { task, version }.
	rec = serveWorkOrders(t, grants, wo, "PATCH", "/api/v1/work-orders/"+id.String()+"/tasks/"+taskID.String(), `{"is_completed":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("toggle task true = %d (%s), want 200", rec.Code, rec.Body.String())
	}
	var taskResp struct {
		Task    woTaskJSON `json:"task"`
		Version int32      `json:"version"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &taskResp); err != nil {
		t.Fatal(err)
	}
	if !taskResp.Task.IsCompleted || taskResp.Task.CompletedBy == nil || taskResp.Version != 2 {
		t.Fatalf("unexpected task response: %+v", taskResp)
	}

	// 2. Record actual part on existing line with component action INSTALL -> 200.
	rec = serveWorkOrders(t, grants, wo, "POST", "/api/v1/work-orders/"+id.String()+"/parts/actual", `{
		"part_id": "`+partID.String()+`",
		"asset_component_id": "`+compID.String()+`",
		"actual_qty": "2",
		"component_action": "INSTALL",
		"notes": "Terpasang rapi"
	}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("record actual part = %d (%s), want 200", rec.Code, rec.Body.String())
	}
	var partResp struct {
		Part    woPartJSON `json:"part"`
		Version int32      `json:"version"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &partResp); err != nil {
		t.Fatal(err)
	}
	if partResp.Part.ActualQty != "2.000" || partResp.Part.ComponentAction == nil || *partResp.Part.ComponentAction != "INSTALL" ||
		!partResp.Part.ComponentEventRecorded || partResp.Version != 3 {
		t.Fatalf("unexpected part response: %+v", partResp)
	}

	// Unplanned part without part_name -> 422.
	rec = serveWorkOrders(t, grants, wo, "POST", "/api/v1/work-orders/"+id.String()+"/parts/actual", `{"actual_qty":"1"}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unplanned part without name = %d, want 422", rec.Code)
	}

	// 3. Record actual labor missing actual_minutes -> 422.
	rec = serveWorkOrders(t, grants, wo, "POST", "/api/v1/work-orders/"+id.String()+"/labor/actual", `{"labor_id":"`+laborID.String()+`"}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("record actual labor missing minutes = %d, want 422", rec.Code)
	}

	// Record actual labor valid -> 200 { labor, version }.
	rec = serveWorkOrders(t, grants, wo, "POST", "/api/v1/work-orders/"+id.String()+"/labor/actual", `{
		"labor_id": "`+laborID.String()+`",
		"actual_minutes": 45,
		"notes": "Selesai lebih cepat"
	}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("record actual labor = %d (%s), want 200", rec.Code, rec.Body.String())
	}
	var laborResp struct {
		Labor   woLaborJSON `json:"labor"`
		Version int32       `json:"version"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &laborResp); err != nil {
		t.Fatal(err)
	}
	if laborResp.Labor.ActualMinutes != 45 || laborResp.Version != 4 {
		t.Fatalf("unexpected labor response: %+v", laborResp)
	}

	// 4. Labor timer START -> 200, second START -> 409 timer_already_running, PAUSE -> 200, second PAUSE -> 409 timer_not_running.
	rec = serveWorkOrders(t, grants, wo, "POST", "/api/v1/work-orders/"+id.String()+"/labor/timer", `{
		"action": "START",
		"labor_id": "`+laborID.String()+`"
	}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("timer start = %d (%s), want 200", rec.Code, rec.Body.String())
	}
	laborResp = struct {
		Labor   woLaborJSON `json:"labor"`
		Version int32       `json:"version"`
	}{}
	if err := json.Unmarshal(rec.Body.Bytes(), &laborResp); err != nil {
		t.Fatal(err)
	}
	if laborResp.Labor.TimerStartedAt == nil || laborResp.Version != 5 {
		t.Fatalf("unexpected timer start response: %+v", laborResp)
	}

	rec = serveWorkOrders(t, grants, wo, "POST", "/api/v1/work-orders/"+id.String()+"/labor/timer", `{
		"action": "START",
		"labor_id": "`+laborID.String()+`"
	}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"timer_already_running"`) {
		t.Fatalf("timer double start = %d %s, want 409 timer_already_running", rec.Code, rec.Body.String())
	}

	rec = serveWorkOrders(t, grants, wo, "POST", "/api/v1/work-orders/"+id.String()+"/labor/timer", `{
		"action": "PAUSE",
		"labor_id": "`+laborID.String()+`"
	}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("timer pause = %d (%s), want 200", rec.Code, rec.Body.String())
	}
	laborResp = struct {
		Labor   woLaborJSON `json:"labor"`
		Version int32       `json:"version"`
	}{}
	if err := json.Unmarshal(rec.Body.Bytes(), &laborResp); err != nil {
		t.Fatal(err)
	}
	if laborResp.Labor.TimerStartedAt != nil || laborResp.Labor.ActualMinutes != 46 || laborResp.Version != 6 {
		t.Fatalf("unexpected timer pause response: %+v", laborResp)
	}

	rec = serveWorkOrders(t, grants, wo, "POST", "/api/v1/work-orders/"+id.String()+"/labor/timer", `{
		"action": "PAUSE",
		"labor_id": "`+laborID.String()+`"
	}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"timer_not_running"`) {
		t.Fatalf("timer double pause = %d %s, want 409 timer_not_running", rec.Code, rec.Body.String())
	}
}

func TestWorkOrdersExecutionPhotos(t *testing.T) {
	grants := tenantGrants(authz.WOExecute, authz.WORead)
	woID := uuid.New()
	jpegBytes := append([]byte{0xff, 0xd8, 0xff, 0xe0}, make([]byte, 32)...)

	newWO := func() *fakeWorkOrders {
		wo := &fakeWorkOrders{}
		wo.put(workorders.WorkOrderDetail{
			WorkOrder: workorders.WorkOrder{
				ID: woID, WONo: "WO-PH-1", AssetID: uuid.New(), Title: "Foto WO",
				WOType: workorders.TypeRepair, Priority: workorders.PriorityMedium,
				ExecutorType: workorders.ExecutorInternal, Status: workorders.StatusDikerjakan,
				EstimatedCost: "0.00", HoldTimeoutHours: 48, Version: 1,
			},
		})
		return wo
	}

	t.Run("rejects invalid phase and non-image content type with 422", func(t *testing.T) {
		wo := newWO()
		rec := serveWorkOrders(t, grants, wo, "POST", "/api/v1/work-orders/"+woID.String()+"/photos/upload", `{
			"phase": "DURING",
			"file_name": "doc.pdf",
			"content_type": "application/pdf",
			"size_bytes": 100
		}`)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("invalid photo upload = %d (%s), want 422", rec.Code, rec.Body.String())
		}
		var errResp errorResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
			t.Fatal(err)
		}
		if errResp.Fields["phase"] != "invalid" || errResp.Fields["content_type"] != "not_allowed" {
			t.Errorf("unexpected fields: %+v", errResp.Fields)
		}
	})

	t.Run("upload, staging put, complete promote, download", func(t *testing.T) {
		wo := newWO()
		files := storage.NewMemory()

		rec := serveWorkOrdersWithFiles(t, grants, wo, files, "POST", "/api/v1/work-orders/"+woID.String()+"/photos/upload", `{
			"phase": "BEFORE",
			"file_name": "sebelum.jpg",
			"content_type": "image/jpeg",
			"size_bytes": 36
		}`)
		if rec.Code != http.StatusCreated {
			t.Fatalf("upload photo = %d (%s), want 201", rec.Code, rec.Body.String())
		}
		var upResp struct {
			Photo     woPhotoJSON `json:"photo"`
			UploadURL string      `json:"upload_url"`
			ExpiresIn int         `json:"expires_in"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &upResp); err != nil {
			t.Fatal(err)
		}
		if upResp.Photo.Phase != workorders.PhotoPhaseBefore || upResp.Photo.Status != workorders.PhotoStatusPending ||
			upResp.Photo.SizeBytes != 36 || upResp.UploadURL == "" || upResp.ExpiresIn != int(storage.UploadTTL.Seconds()) {
			t.Fatalf("unexpected upload response: %+v", upResp)
		}

		// Download pending -> 404.
		rec = serveWorkOrdersWithFiles(t, grants, wo, files, "GET",
			"/api/v1/work-orders/"+woID.String()+"/photos/"+upResp.Photo.ID.String()+"/download", "")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("download pending = %d, want 404", rec.Code)
		}

		// Upload valid JPEG to staging key.
		tid := uuid.MustParse(testTenant)
		stagingKey := storage.WorkOrderPhotoStagingKey(tid, woID, upResp.Photo.ID)
		finalKey := storage.WorkOrderPhotoKey(tid, woID, upResp.Photo.ID)
		files.Put(stagingKey, "image/jpeg", jpegBytes)

		// Complete -> 200 { photo, version } READY, final key created, staging deleted.
		rec = serveWorkOrdersWithFiles(t, grants, wo, files, "POST",
			"/api/v1/work-orders/"+woID.String()+"/photos/"+upResp.Photo.ID.String()+"/complete", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("complete photo = %d (%s), want 200", rec.Code, rec.Body.String())
		}
		var done struct {
			Photo   woPhotoJSON `json:"photo"`
			Version int32       `json:"version"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &done); err != nil {
			t.Fatal(err)
		}
		if done.Photo.Status != workorders.PhotoStatusReady || done.Photo.Phase != workorders.PhotoPhaseBefore || done.Version != 2 {
			t.Fatalf("unexpected completed photo: %+v", done)
		}
		if _, err := files.Stat(t.Context(), finalKey); err != nil {
			t.Errorf("final key missing after promote: %v", err)
		}
		if _, err := files.Stat(t.Context(), stagingKey); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("staging key should be deleted, got err=%v", err)
		}

		// Download READY -> 200 { url, expires_in }.
		rec = serveWorkOrdersWithFiles(t, grants, wo, files, "GET",
			"/api/v1/work-orders/"+woID.String()+"/photos/"+upResp.Photo.ID.String()+"/download", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("download ready = %d (%s), want 200", rec.Code, rec.Body.String())
		}
		var dl struct {
			URL       string `json:"url"`
			ExpiresIn int    `json:"expires_in"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &dl); err != nil {
			t.Fatal(err)
		}
		if dl.URL == "" || dl.ExpiresIn != int(storage.DownloadTTL.Seconds()) {
			t.Fatalf("unexpected download response: %+v", dl)
		}
	})

	t.Run("magic byte mismatch cleans up pending photo and staging object", func(t *testing.T) {
		wo := newWO()
		files := storage.NewMemory()

		rec := serveWorkOrdersWithFiles(t, grants, wo, files, "POST", "/api/v1/work-orders/"+woID.String()+"/photos/upload", `{
			"phase": "AFTER",
			"file_name": "fake.jpg",
			"content_type": "image/jpeg",
			"size_bytes": 36
		}`)
		if rec.Code != http.StatusCreated {
			t.Fatalf("upload photo = %d, want 201", rec.Code)
		}
		var upResp struct {
			Photo woPhotoJSON `json:"photo"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &upResp); err != nil {
			t.Fatal(err)
		}

		tid := uuid.MustParse(testTenant)
		stagingKey := storage.WorkOrderPhotoStagingKey(tid, woID, upResp.Photo.ID)
		finalKey := storage.WorkOrderPhotoKey(tid, woID, upResp.Photo.ID)
		fakeHTML := append([]byte("<html>not-jpeg</html>"), make([]byte, 36-21)...)
		files.Put(stagingKey, "image/jpeg", fakeHTML)

		rec = serveWorkOrdersWithFiles(t, grants, wo, files, "POST",
			"/api/v1/work-orders/"+woID.String()+"/photos/"+upResp.Photo.ID.String()+"/complete", "")
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("magic mismatch complete = %d (%s), want 422", rec.Code, rec.Body.String())
		}
		var errResp errorResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
			t.Fatal(err)
		}
		if errResp.Fields["content_type"] != "content_mismatch" {
			t.Errorf("expected content_type=content_mismatch, got %+v", errResp.Fields)
		}
		if _, err := files.Stat(t.Context(), stagingKey); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("staging key should be deleted on mismatch, got err=%v", err)
		}
		if _, err := files.Stat(t.Context(), finalKey); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("final key should not exist on mismatch, got err=%v", err)
		}
		if len(wo.deletedPending) != 1 || wo.deletedPending[0] != upResp.Photo.ID {
			t.Errorf("expected pending photo %s deleted, got %v", upResp.Photo.ID, wo.deletedPending)
		}
	})

	t.Run("sanitizes file_name and rejects extension mismatch", func(t *testing.T) {
		wo := newWO()
		files := storage.NewMemory()

		// Extension mismatch -> 422 file_name=extension_mismatch.
		rec := serveWorkOrdersWithFiles(t, grants, wo, files, "POST", "/api/v1/work-orders/"+woID.String()+"/photos/upload", `{
			"phase": "BEFORE",
			"file_name": "wrong.png",
			"content_type": "image/jpeg",
			"size_bytes": 36
		}`)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("extension mismatch = %d (%s), want 422", rec.Code, rec.Body.String())
		}
		var errResp errorResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
			t.Fatal(err)
		}
		if errResp.Fields["file_name"] != "extension_mismatch" {
			t.Errorf("expected file_name=extension_mismatch, got %+v", errResp.Fields)
		}

		// Path traversal & unsafe chars sanitized.
		rec = serveWorkOrdersWithFiles(t, grants, wo, files, "POST", "/api/v1/work-orders/"+woID.String()+"/photos/upload", `{
			"phase": "BEFORE",
			"file_name": "../../dir/foto \"1\".jpg",
			"content_type": "image/jpeg",
			"size_bytes": 36
		}`)
		if rec.Code != http.StatusCreated {
			t.Fatalf("sanitized upload = %d (%s), want 201", rec.Code, rec.Body.String())
		}
		var upResp struct {
			Photo woPhotoJSON `json:"photo"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &upResp); err != nil {
			t.Fatal(err)
		}
		if upResp.Photo.FileName != "foto 1.jpg" {
			t.Errorf("sanitized FileName = %q, want %q", upResp.Photo.FileName, "foto 1.jpg")
		}
	})
}

func TestWorkOrdersUpdateExecutionAndCompletionGate(t *testing.T) {
	wo := &fakeWorkOrders{}
	id := uuid.New()
	symptomID := uuid.New()
	causeID := uuid.New()
	actionID := uuid.New()
	condID := uuid.New()
	wo.put(workorders.WorkOrderDetail{
		WorkOrder: workorders.WorkOrder{
			ID: id, WONo: "WO-EX-3", AssetID: uuid.New(), Title: "Overhaul",
			WOType: workorders.TypeRepair, Priority: workorders.PriorityHigh,
			ExecutorType: workorders.ExecutorInternal, Status: workorders.StatusDikerjakan,
			EstimatedCost: "0.00", HoldTimeoutHours: 48, Version: 1,
		},
	})
	grants := tenantGrants(authz.WOExecute, authz.WORead)

	// Invalid failure hierarchy (cause without symptom) -> 409 invalid_failure_hierarchy.
	rec := serveWorkOrders(t, grants, wo, "PATCH", "/api/v1/work-orders/"+id.String()+"/execution", `{
		"version": 1,
		"failure_cause_id": "`+causeID.String()+`"
	}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"invalid_failure_hierarchy"`) {
		t.Fatalf("invalid hierarchy = %d %s, want 409 invalid_failure_hierarchy", rec.Code, rec.Body.String())
	}

	// Valid execution update -> 200 WorkOrderDetail with updated fields.
	rec = serveWorkOrders(t, grants, wo, "PATCH", "/api/v1/work-orders/"+id.String()+"/execution", `{
		"version": 1,
		"failure_symptom_id": "`+symptomID.String()+`",
		"failure_cause_id": "`+causeID.String()+`",
		"failure_action_id": "`+actionID.String()+`",
		"post_work_condition_id": "`+condID.String()+`",
		"completion_notes": "Bearing diganti, getaran normal"
	}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("update execution = %d (%s), want 200", rec.Code, rec.Body.String())
	}
	var detail workOrderDetailJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Version != 2 ||
		detail.FailureSymptomID == nil || *detail.FailureSymptomID != symptomID ||
		detail.FailureCauseID == nil || *detail.FailureCauseID != causeID ||
		detail.FailureActionID == nil || *detail.FailureActionID != actionID ||
		detail.PostWorkConditionID == nil || *detail.PostWorkConditionID != condID ||
		detail.CompletionNotes != "Bearing diganti, getaran normal" {
		t.Fatalf("unexpected execution detail: %+v", detail)
	}

	// Transition to SELESAI returning *workorders.CompletionError -> 409 with reasons.
	wo.err = &workorders.CompletionError{Reasons: []string{"tasks_incomplete", "timer_running", "condition_required"}}
	rec = serveWorkOrders(t, grants, wo, "POST", "/api/v1/work-orders/"+id.String()+"/transition", `{
		"target_status": "SELESAI",
		"version": 2
	}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("completion gate = %d (%s), want 409", rec.Code, rec.Body.String())
	}
	var compResp struct {
		Error   string   `json:"error"`
		Reasons []string `json:"reasons"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &compResp); err != nil {
		t.Fatal(err)
	}
	if compResp.Error != "completion_requirements_unmet" || len(compResp.Reasons) != 3 ||
		compResp.Reasons[0] != "tasks_incomplete" || compResp.Reasons[1] != "timer_running" || compResp.Reasons[2] != "condition_required" {
		t.Fatalf("unexpected completion gate response: %+v", compResp)
	}
}
