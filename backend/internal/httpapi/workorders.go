package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/approvals"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/assets"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/attachments"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/organization"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/workorders"
	"github.com/ragbuaj/NoNameProject/backend/internal/storage"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

// WorkOrders is the store the work order HTTP handlers use
// (*workorders.Store in production, a fake in unit tests).
type WorkOrders interface {
	Create(ctx context.Context, scope authz.Scoped, actor uuid.UUID, in workorders.CreateInput) (workorders.WorkOrderDetail, error)
	List(ctx context.Context, scope authz.Scoped, filter workorders.ListFilter) (workorders.ListResult, error)
	Get(ctx context.Context, scope authz.Scoped, id uuid.UUID) (workorders.WorkOrderDetail, error)
	EmergencyReport(ctx context.Context, scope authz.Scoped, filter workorders.EmergencyReportFilter) (workorders.EmergencyReport, error)
	UpdatePlan(ctx context.Context, scope authz.Scoped, actor uuid.UUID, id uuid.UUID, in workorders.UpdatePlanInput) (workorders.UpdatePlanResult, error)
	Submit(ctx context.Context, scope authz.Scoped, actor uuid.UUID, id uuid.UUID, version int32) (workorders.WorkOrderDetail, error)
	Transition(ctx context.Context, scope authz.Scoped, actor uuid.UUID, id uuid.UUID, in workorders.TransitionInput) (workorders.WorkOrderDetail, error)
	ToggleTask(ctx context.Context, scope authz.Scoped, actor, woID, taskID uuid.UUID, completed bool) (workorders.TaskResult, error)
	RecordActualPart(ctx context.Context, scope authz.Scoped, actor, woID uuid.UUID, in workorders.RecordActualPartInput) (workorders.PartResult, error)
	RecordActualLabor(ctx context.Context, scope authz.Scoped, actor, woID uuid.UUID, in workorders.RecordActualLaborInput) (workorders.LaborResult, error)
	ControlLaborTimer(ctx context.Context, scope authz.Scoped, actor, woID uuid.UUID, in workorders.LaborTimerInput) (workorders.LaborResult, error)
	CreatePendingPhoto(ctx context.Context, scope authz.Scoped, actor, woID uuid.UUID, in workorders.CreatePhotoInput) (workorders.Photo, error)
	MarkPhotoReady(ctx context.Context, scope authz.Scoped, actor, woID, photoID uuid.UUID) (workorders.PhotoResult, error)
	DeletePendingPhoto(ctx context.Context, scope authz.Scoped, woID, photoID uuid.UUID) error
	GetPhoto(ctx context.Context, scope authz.Scoped, woID, photoID uuid.UUID) (workorders.Photo, error)
	UpdateExecution(ctx context.Context, scope authz.Scoped, actor, woID uuid.UUID, in workorders.UpdateExecutionInput) (workorders.WorkOrderDetail, error)
	ReserveTool(ctx context.Context, scope authz.Scoped, actor, woID uuid.UUID, in workorders.ReserveToolInput) (workorders.ToolResult, error)
	CancelToolReservation(ctx context.Context, scope authz.Scoped, actor, woID, toolID uuid.UUID) (workorders.ToolResult, error)
	CheckoutTool(ctx context.Context, scope authz.Scoped, actor, woID, toolID uuid.UUID, in workorders.CheckoutToolInput) (workorders.ToolResult, error)
	ReturnTool(ctx context.Context, scope authz.Scoped, actor, woID, toolID uuid.UUID, in workorders.ReturnToolInput) (workorders.ToolResult, error)
	ListToolLoans(ctx context.Context, scope authz.Scoped, filter workorders.ToolLoanFilter) (workorders.ToolLoanListResult, error)
	ListToolSchedule(ctx context.Context, scope authz.Scoped, toolAssetID uuid.UUID, filter workorders.ToolScheduleFilter) ([]workorders.ToolScheduleEntry, error)
}

var _ WorkOrders = (*workorders.Store)(nil)

// maxWorkOrderBodyBytes allows work plans with up to 200 items per section.
const maxWorkOrderBodyBytes = 256 << 10

type workOrderHandlers struct {
	store WorkOrders
	files storage.FileStorage
	log   *slog.Logger
}

func (h workOrderHandlers) register(rs *routes) {
	read := held(authz.WORead)
	create := held(authz.WOCreate)
	execute := held(authz.WOExecute)
	transition := heldAny(authz.WOCreate, authz.WOExecute)
	toolSchedule := heldAny(authz.WORead, authz.WOCreate, authz.WOExecute)

	rs.handle("GET /api/v1/work-orders", read, plain(h.list))
	rs.handle("GET /api/v1/work-orders/emergency-report", read, plain(h.emergencyReport))
	rs.handle("GET /api/v1/work-orders/tools/loans", read, plain(h.listToolLoans))
	rs.handle("GET /api/v1/work-orders/tools/{toolAssetId}/schedule", toolSchedule, plain(h.listToolSchedule))
	rs.handle("POST /api/v1/work-orders", create, h.create)
	rs.handle("GET /api/v1/work-orders/{id}", read, plain(h.get))
	rs.handle("PATCH /api/v1/work-orders/{id}", create, h.updatePlan)
	rs.handle("POST /api/v1/work-orders/{id}/submit", create, h.submit)
	rs.handle("POST /api/v1/work-orders/{id}/transition", transition, h.transition)
	rs.handle("PATCH /api/v1/work-orders/{id}/tasks/{taskId}", execute, h.toggleTask)
	rs.handle("POST /api/v1/work-orders/{id}/parts/actual", execute, h.recordActualPart)
	rs.handle("POST /api/v1/work-orders/{id}/labor/actual", execute, h.recordActualLabor)
	rs.handle("POST /api/v1/work-orders/{id}/labor/timer", execute, h.controlLaborTimer)
	rs.handle("POST /api/v1/work-orders/{id}/photos/upload", execute, h.uploadPhoto)
	rs.handle("POST /api/v1/work-orders/{id}/photos/{photoId}/complete", execute, h.completePhoto)
	rs.handle("GET /api/v1/work-orders/{id}/photos/{photoId}/download", read, plain(h.downloadPhoto))
	rs.handle("PATCH /api/v1/work-orders/{id}/execution", execute, h.updateExecution)
	rs.handle("POST /api/v1/work-orders/{id}/tools/reserve", transition, h.reserveTool)
	rs.handle("POST /api/v1/work-orders/{id}/tools/{toolId}/cancel", transition, h.cancelToolReservation)
	rs.handle("POST /api/v1/work-orders/{id}/tools/{toolId}/checkout", transition, h.checkoutTool)
	rs.handle("POST /api/v1/work-orders/{id}/tools/{toolId}/return", transition, h.returnTool)
}

// ------------------------------------------------------------------ JSON

type woTaskJSON struct {
	ID          uuid.UUID  `json:"id"`
	WorkOrderID uuid.UUID  `json:"work_order_id"`
	Seq         int32      `json:"seq"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	IsCompleted bool       `json:"is_completed"`
	CompletedBy *uuid.UUID `json:"completed_by"`
	CompletedAt *time.Time `json:"completed_at"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

type woPartJSON struct {
	ID                     uuid.UUID  `json:"id"`
	WorkOrderID            uuid.UUID  `json:"work_order_id"`
	PartName               string     `json:"part_name"`
	PartCode               string     `json:"part_code"`
	StockItemID            *uuid.UUID `json:"stock_item_id"`
	AssetComponentID       *uuid.UUID `json:"asset_component_id"`
	PlannedQty             string     `json:"planned_qty"`
	ActualQty              string     `json:"actual_qty"`
	Unit                   string     `json:"unit"`
	UnitCost               string     `json:"unit_cost"`
	ComponentAction        *string    `json:"component_action"`
	ComponentEventRecorded bool       `json:"component_event_recorded"`
	Notes                  string     `json:"notes"`
	CreatedAt              time.Time  `json:"created_at"`
	UpdatedAt              time.Time  `json:"updated_at"`
}

type woToolJSON struct {
	ID                  uuid.UUID             `json:"id"`
	WorkOrderID         uuid.UUID             `json:"work_order_id"`
	ToolName            string                `json:"tool_name"`
	ToolAssetID         *uuid.UUID            `json:"tool_asset_id"`
	ToolAssetCode       string                `json:"tool_asset_code"`
	ToolAssetName       string                `json:"tool_asset_name"`
	PlannedQty          int32                 `json:"planned_qty"`
	Status              workorders.ToolStatus `json:"status"`
	ReservedFrom        *time.Time            `json:"reserved_from"`
	ReservedUntil       *time.Time            `json:"reserved_until"`
	BorrowerEmployeeID  *uuid.UUID            `json:"borrower_employee_id"`
	BorrowerName        string                `json:"borrower_name"`
	CheckedOutAt        *time.Time            `json:"checked_out_at"`
	CheckedOutBy        *uuid.UUID            `json:"checked_out_by"`
	ReturnedAt          *time.Time            `json:"returned_at"`
	ReturnedBy          *uuid.UUID            `json:"returned_by"`
	ReturnConditionID   *uuid.UUID            `json:"return_condition_id"`
	ReturnConditionName string                `json:"return_condition_name"`
	ReturnNotes         string                `json:"return_notes"`
	Notes               string                `json:"notes"`
	CreatedAt           time.Time             `json:"created_at"`
	UpdatedAt           time.Time             `json:"updated_at"`
}

type woLaborJSON struct {
	ID             uuid.UUID  `json:"id"`
	WorkOrderID    uuid.UUID  `json:"work_order_id"`
	EmployeeID     *uuid.UUID `json:"employee_id"`
	EmployeeName   string     `json:"employee_name"`
	RoleLabel      string     `json:"role_label"`
	PlannedMinutes int32      `json:"planned_minutes"`
	ActualMinutes  int32      `json:"actual_minutes"`
	TimerStartedAt *time.Time `json:"timer_started_at"`
	HourlyRate     string     `json:"hourly_rate"`
	Notes          string     `json:"notes"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

type woPhotoJSON struct {
	ID          uuid.UUID              `json:"id"`
	WorkOrderID uuid.UUID              `json:"work_order_id"`
	Phase       workorders.PhotoPhase  `json:"phase"`
	FileName    string                 `json:"file_name"`
	ContentType string                 `json:"content_type"`
	SizeBytes   int64                  `json:"size_bytes"`
	Status      workorders.PhotoStatus `json:"status"`
	UploadedBy  uuid.UUID              `json:"uploaded_by"`
	CreatedAt   time.Time              `json:"created_at"`
}

type woStatusHistoryJSON struct {
	ID          uuid.UUID          `json:"id"`
	WorkOrderID uuid.UUID          `json:"work_order_id"`
	FromStatus  *workorders.Status `json:"from_status"`
	ToStatus    workorders.Status  `json:"to_status"`
	ActorUserID *uuid.UUID         `json:"actor_user_id"`
	ActorName   string             `json:"actor_name"`
	Reason      string             `json:"reason"`
	CreatedAt   time.Time          `json:"created_at"`
}

type workOrderJSON struct {
	ID                        uuid.UUID                     `json:"id"`
	WONo                      string                        `json:"wo_no"`
	WorkRequestID             *uuid.UUID                    `json:"work_request_id"`
	JobTemplateID             *uuid.UUID                    `json:"job_template_id"`
	JobTemplateCode           string                        `json:"job_template_code"`
	JobTemplateName           string                        `json:"job_template_name"`
	AssetID                   uuid.UUID                     `json:"asset_id"`
	AssetCode                 string                        `json:"asset_code"`
	AssetName                 string                        `json:"asset_name"`
	CompanyID                 uuid.UUID                     `json:"company_id"`
	SiteID                    uuid.UUID                     `json:"site_id"`
	SiteName                  string                        `json:"site_name"`
	DepartmentID              *uuid.UUID                    `json:"department_id"`
	DepartmentName            string                        `json:"department_name"`
	Title                     string                        `json:"title"`
	Description               string                        `json:"description"`
	WOType                    workorders.WOType             `json:"wo_type"`
	Priority                  workorders.Priority           `json:"priority"`
	IsEmergency               bool                          `json:"is_emergency"`
	EmergencyReason           string                        `json:"emergency_reason"`
	RetroactiveApprovalStatus *workorders.RetroactiveStatus `json:"retroactive_approval_status"`
	RetroactiveSubmittedAt    *time.Time                    `json:"retroactive_submitted_at"`
	RetroactiveApprovedAt     *time.Time                    `json:"retroactive_approved_at"`
	Status                    workorders.Status             `json:"status"`
	ExecutorType              workorders.ExecutorType       `json:"executor_type"`
	AssignedEmployeeID        *uuid.UUID                    `json:"assigned_employee_id"`
	AssignedEmployeeName      string                        `json:"assigned_employee_name"`
	VendorID                  *uuid.UUID                    `json:"vendor_id"`
	VendorName                string                        `json:"vendor_name"`
	ScheduledStart            *time.Time                    `json:"scheduled_start"`
	ScheduledEnd              *time.Time                    `json:"scheduled_end"`
	EstimatedDurationMinutes  int32                         `json:"estimated_duration_minutes"`
	EstimatedCost             string                        `json:"estimated_cost"`
	ApprovedEstimatedCost     *string                       `json:"approved_estimated_cost"`
	CurrentApprovalRequestID  *uuid.UUID                    `json:"current_approval_request_id"`
	HoldReason                string                        `json:"hold_reason"`
	HoldTimeoutHours          int32                         `json:"hold_timeout_hours"`
	HoldDueAt                 *time.Time                    `json:"hold_due_at"`
	HoldEscalatedAt           *time.Time                    `json:"hold_escalated_at"`
	FailureSymptomID          *uuid.UUID                    `json:"failure_symptom_id"`
	FailureSymptomCode        string                        `json:"failure_symptom_code"`
	FailureSymptomName        string                        `json:"failure_symptom_name"`
	FailureCauseID            *uuid.UUID                    `json:"failure_cause_id"`
	FailureCauseCode          string                        `json:"failure_cause_code"`
	FailureCauseName          string                        `json:"failure_cause_name"`
	FailureActionID           *uuid.UUID                    `json:"failure_action_id"`
	FailureActionCode         string                        `json:"failure_action_code"`
	FailureActionName         string                        `json:"failure_action_name"`
	PostWorkConditionID       *uuid.UUID                    `json:"post_work_condition_id"`
	PostWorkConditionCode     string                        `json:"post_work_condition_code"`
	PostWorkConditionName     string                        `json:"post_work_condition_name"`
	CompletionNotes           string                        `json:"completion_notes"`
	StartedAt                 *time.Time                    `json:"started_at"`
	CompletedAt               *time.Time                    `json:"completed_at"`
	CreatedBy                 uuid.UUID                     `json:"created_by"`
	CreatedByName             string                        `json:"created_by_name"`
	Version                   int32                         `json:"version"`
	CreatedAt                 time.Time                     `json:"created_at"`
	UpdatedAt                 time.Time                     `json:"updated_at"`
}

type workOrderDetailJSON struct {
	workOrderJSON
	AllowedTransitions []workorders.Status   `json:"allowed_transitions"`
	Tasks              []woTaskJSON          `json:"tasks"`
	Parts              []woPartJSON          `json:"parts"`
	Tools              []woToolJSON          `json:"tools"`
	Labor              []woLaborJSON         `json:"labor"`
	Photos             []woPhotoJSON         `json:"photos"`
	StatusHistory      []woStatusHistoryJSON `json:"status_history"`
}

func toWOTaskJSON(t workorders.Task) woTaskJSON {
	return woTaskJSON{
		ID:          t.ID,
		WorkOrderID: t.WorkOrderID,
		Seq:         t.Seq,
		Title:       t.Title,
		Description: t.Description,
		IsCompleted: t.IsCompleted,
		CompletedBy: t.CompletedBy,
		CompletedAt: t.CompletedAt,
		CreatedAt:   t.CreatedAt,
		UpdatedAt:   t.UpdatedAt,
	}
}

func toWOPartJSON(p workorders.Part) woPartJSON {
	return woPartJSON{
		ID:                     p.ID,
		WorkOrderID:            p.WorkOrderID,
		PartName:               p.PartName,
		PartCode:               p.PartCode,
		StockItemID:            p.StockItemID,
		AssetComponentID:       p.AssetComponentID,
		PlannedQty:             p.PlannedQty,
		ActualQty:              p.ActualQty,
		Unit:                   p.Unit,
		UnitCost:               p.UnitCost,
		ComponentAction:        p.ComponentAction,
		ComponentEventRecorded: p.ComponentEventRecorded,
		Notes:                  p.Notes,
		CreatedAt:              p.CreatedAt,
		UpdatedAt:              p.UpdatedAt,
	}
}

func toWOToolJSON(t workorders.Tool) woToolJSON {
	return woToolJSON{
		ID:                  t.ID,
		WorkOrderID:         t.WorkOrderID,
		ToolName:            t.ToolName,
		ToolAssetID:         t.ToolAssetID,
		ToolAssetCode:       t.ToolAssetCode,
		ToolAssetName:       t.ToolAssetName,
		PlannedQty:          t.PlannedQty,
		Status:              t.Status,
		ReservedFrom:        t.ReservedFrom,
		ReservedUntil:       t.ReservedUntil,
		BorrowerEmployeeID:  t.BorrowerEmployeeID,
		BorrowerName:        t.BorrowerName,
		CheckedOutAt:        t.CheckedOutAt,
		CheckedOutBy:        t.CheckedOutBy,
		ReturnedAt:          t.ReturnedAt,
		ReturnedBy:          t.ReturnedBy,
		ReturnConditionID:   t.ReturnConditionID,
		ReturnConditionName: t.ReturnConditionName,
		ReturnNotes:         t.ReturnNotes,
		Notes:               t.Notes,
		CreatedAt:           t.CreatedAt,
		UpdatedAt:           t.UpdatedAt,
	}
}

func toWOLaborJSON(l workorders.Labor) woLaborJSON {
	return woLaborJSON{
		ID:             l.ID,
		WorkOrderID:    l.WorkOrderID,
		EmployeeID:     l.EmployeeID,
		EmployeeName:   l.EmployeeName,
		RoleLabel:      l.RoleLabel,
		PlannedMinutes: l.PlannedMinutes,
		ActualMinutes:  l.ActualMinutes,
		TimerStartedAt: l.TimerStartedAt,
		HourlyRate:     l.HourlyRate,
		Notes:          l.Notes,
		CreatedAt:      l.CreatedAt,
		UpdatedAt:      l.UpdatedAt,
	}
}

func toWOPhotoJSON(p workorders.Photo) woPhotoJSON {
	return woPhotoJSON{
		ID:          p.ID,
		WorkOrderID: p.WorkOrderID,
		Phase:       p.Phase,
		FileName:    p.FileName,
		ContentType: p.ContentType,
		SizeBytes:   p.SizeBytes,
		Status:      p.Status,
		UploadedBy:  p.UploadedBy,
		CreatedAt:   p.CreatedAt,
	}
}

func toWorkOrderJSON(w workorders.WorkOrder) workOrderJSON {
	return workOrderJSON{
		ID:                        w.ID,
		WONo:                      w.WONo,
		WorkRequestID:             w.WorkRequestID,
		JobTemplateID:             w.JobTemplateID,
		JobTemplateCode:           w.JobTemplateCode,
		JobTemplateName:           w.JobTemplateName,
		AssetID:                   w.AssetID,
		AssetCode:                 w.AssetCode,
		AssetName:                 w.AssetName,
		CompanyID:                 w.CompanyID,
		SiteID:                    w.SiteID,
		SiteName:                  w.SiteName,
		DepartmentID:              w.DepartmentID,
		DepartmentName:            w.DepartmentName,
		Title:                     w.Title,
		Description:               w.Description,
		WOType:                    w.WOType,
		Priority:                  w.Priority,
		IsEmergency:               w.IsEmergency,
		EmergencyReason:           w.EmergencyReason,
		RetroactiveApprovalStatus: w.RetroactiveApprovalStatus,
		RetroactiveSubmittedAt:    w.RetroactiveSubmittedAt,
		RetroactiveApprovedAt:     w.RetroactiveApprovedAt,
		Status:                    w.Status,
		ExecutorType:              w.ExecutorType,
		AssignedEmployeeID:        w.AssignedEmployeeID,
		AssignedEmployeeName:      w.AssignedEmployeeName,
		VendorID:                  w.VendorID,
		VendorName:                w.VendorName,
		ScheduledStart:            w.ScheduledStart,
		ScheduledEnd:              w.ScheduledEnd,
		EstimatedDurationMinutes:  w.EstimatedDurationMinutes,
		EstimatedCost:             w.EstimatedCost,
		ApprovedEstimatedCost:     w.ApprovedEstimatedCost,
		CurrentApprovalRequestID:  w.CurrentApprovalRequestID,
		HoldReason:                w.HoldReason,
		HoldTimeoutHours:          w.HoldTimeoutHours,
		HoldDueAt:                 w.HoldDueAt,
		HoldEscalatedAt:           w.HoldEscalatedAt,
		FailureSymptomID:          w.FailureSymptomID,
		FailureSymptomCode:        w.FailureSymptomCode,
		FailureSymptomName:        w.FailureSymptomName,
		FailureCauseID:            w.FailureCauseID,
		FailureCauseCode:          w.FailureCauseCode,
		FailureCauseName:          w.FailureCauseName,
		FailureActionID:           w.FailureActionID,
		FailureActionCode:         w.FailureActionCode,
		FailureActionName:         w.FailureActionName,
		PostWorkConditionID:       w.PostWorkConditionID,
		PostWorkConditionCode:     w.PostWorkConditionCode,
		PostWorkConditionName:     w.PostWorkConditionName,
		CompletionNotes:           w.CompletionNotes,
		StartedAt:                 w.StartedAt,
		CompletedAt:               w.CompletedAt,
		CreatedBy:                 w.CreatedBy,
		CreatedByName:             w.CreatedByName,
		Version:                   w.Version,
		CreatedAt:                 w.CreatedAt,
		UpdatedAt:                 w.UpdatedAt,
	}
}

func toWorkOrderDetailJSON(d workorders.WorkOrderDetail) workOrderDetailJSON {
	allowed := workorders.AllowedTransitions(d.Status)
	if allowed == nil {
		allowed = []workorders.Status{}
	}

	tasks := make([]woTaskJSON, 0, len(d.Tasks))
	for _, t := range d.Tasks {
		tasks = append(tasks, toWOTaskJSON(t))
	}

	parts := make([]woPartJSON, 0, len(d.Parts))
	for _, p := range d.Parts {
		parts = append(parts, toWOPartJSON(p))
	}

	tools := make([]woToolJSON, 0, len(d.Tools))
	for _, t := range d.Tools {
		tools = append(tools, toWOToolJSON(t))
	}

	labor := make([]woLaborJSON, 0, len(d.Labor))
	for _, l := range d.Labor {
		labor = append(labor, toWOLaborJSON(l))
	}

	photos := make([]woPhotoJSON, 0, len(d.Photos))
	for _, p := range d.Photos {
		photos = append(photos, toWOPhotoJSON(p))
	}

	history := make([]woStatusHistoryJSON, 0, len(d.StatusHistory))
	for _, h := range d.StatusHistory {
		history = append(history, woStatusHistoryJSON{
			ID:          h.ID,
			WorkOrderID: h.WorkOrderID,
			FromStatus:  h.FromStatus,
			ToStatus:    h.ToStatus,
			ActorUserID: h.ActorUserID,
			ActorName:   h.ActorName,
			Reason:      h.Reason,
			CreatedAt:   h.CreatedAt,
		})
	}

	return workOrderDetailJSON{
		workOrderJSON:      toWorkOrderJSON(d.WorkOrder),
		AllowedTransitions: allowed,
		Tasks:              tasks,
		Parts:              parts,
		Tools:              tools,
		Labor:              labor,
		Photos:             photos,
		StatusHistory:      history,
	}
}

// ------------------------------------------------------------------ bodies

type woTaskInputBody struct {
	Seq         *int32  `json:"seq"`
	Title       *string `json:"title"`
	Description *string `json:"description"`
}

type woPartInputBody struct {
	PartName         *string `json:"part_name"`
	PartCode         *string `json:"part_code"`
	StockItemID      *string `json:"stock_item_id"`
	AssetComponentID *string `json:"asset_component_id"`
	PlannedQty       *string `json:"planned_qty"`
	Unit             *string `json:"unit"`
	UnitCost         *string `json:"unit_cost"`
	Notes            *string `json:"notes"`
}

type woToolInputBody struct {
	ToolName    *string `json:"tool_name"`
	ToolAssetID *string `json:"tool_asset_id"`
	PlannedQty  *int32  `json:"planned_qty"`
	Notes       *string `json:"notes"`
}

type woLaborInputBody struct {
	EmployeeID     *string `json:"employee_id"`
	RoleLabel      *string `json:"role_label"`
	PlannedMinutes *int32  `json:"planned_minutes"`
	HourlyRate     *string `json:"hourly_rate"`
	Notes          *string `json:"notes"`
}

type createWorkOrderBody struct {
	WorkRequestID            *string            `json:"work_request_id"`
	JobTemplateID            *string            `json:"job_template_id"`
	AssetID                  *string            `json:"asset_id"`
	Title                    *string            `json:"title"`
	Description              *string            `json:"description"`
	WOType                   *string            `json:"wo_type"`
	Priority                 *string            `json:"priority"`
	IsEmergency              *bool              `json:"is_emergency"`
	EmergencyReason          *string            `json:"emergency_reason"`
	ExecutorType             *string            `json:"executor_type"`
	AssignedEmployeeID       *string            `json:"assigned_employee_id"`
	VendorID                 *string            `json:"vendor_id"`
	ScheduledStart           *string            `json:"scheduled_start"`
	ScheduledEnd             *string            `json:"scheduled_end"`
	EstimatedDurationMinutes *int32             `json:"estimated_duration_minutes"`
	EstimatedCost            *string            `json:"estimated_cost"`
	HoldTimeoutHours         *int32             `json:"hold_timeout_hours"`
	Tasks                    []woTaskInputBody  `json:"tasks"`
	Parts                    []woPartInputBody  `json:"parts"`
	Tools                    []woToolInputBody  `json:"tools"`
	Labor                    []woLaborInputBody `json:"labor"`
}

type updateWorkOrderPlanBody struct {
	Version                  *int32             `json:"version"`
	Title                    *string            `json:"title"`
	Description              *string            `json:"description"`
	WOType                   *string            `json:"wo_type"`
	Priority                 *string            `json:"priority"`
	IsEmergency              *bool              `json:"is_emergency"`
	EmergencyReason          *string            `json:"emergency_reason"`
	ExecutorType             *string            `json:"executor_type"`
	AssignedEmployeeID       *string            `json:"assigned_employee_id"`
	VendorID                 *string            `json:"vendor_id"`
	ScheduledStart           *string            `json:"scheduled_start"`
	ScheduledEnd             *string            `json:"scheduled_end"`
	EstimatedDurationMinutes *int32             `json:"estimated_duration_minutes"`
	EstimatedCost            *string            `json:"estimated_cost"`
	HoldTimeoutHours         *int32             `json:"hold_timeout_hours"`
	Tasks                    []woTaskInputBody  `json:"tasks"`
	Parts                    []woPartInputBody  `json:"parts"`
	Tools                    []woToolInputBody  `json:"tools"`
	Labor                    []woLaborInputBody `json:"labor"`
}

type submitWorkOrderBody struct {
	Version *int32 `json:"version"`
}

type transitionWorkOrderBody struct {
	TargetStatus     *string `json:"target_status"`
	Version          *int32  `json:"version"`
	Reason           *string `json:"reason"`
	ScheduledStart   *string `json:"scheduled_start"`
	ScheduledEnd     *string `json:"scheduled_end"`
	HoldTimeoutHours *int32  `json:"hold_timeout_hours"`
}

type toggleTaskBody struct {
	IsCompleted *bool `json:"is_completed"`
}

type recordActualPartBody struct {
	PartID           *string `json:"part_id"`
	PartName         *string `json:"part_name"`
	PartCode         *string `json:"part_code"`
	StockItemID      *string `json:"stock_item_id"`
	AssetComponentID *string `json:"asset_component_id"`
	ActualQty        *string `json:"actual_qty"`
	Unit             *string `json:"unit"`
	UnitCost         *string `json:"unit_cost"`
	ComponentAction  *string `json:"component_action"`
	Notes            *string `json:"notes"`
}

type recordActualLaborBody struct {
	LaborID       *string `json:"labor_id"`
	EmployeeID    *string `json:"employee_id"`
	RoleLabel     *string `json:"role_label"`
	ActualMinutes *int32  `json:"actual_minutes"`
	HourlyRate    *string `json:"hourly_rate"`
	Notes         *string `json:"notes"`
}

type controlLaborTimerBody struct {
	Action     *string `json:"action"`
	LaborID    *string `json:"labor_id"`
	EmployeeID *string `json:"employee_id"`
}

type uploadWOPhotoBody struct {
	Phase       *string `json:"phase"`
	FileName    *string `json:"file_name"`
	ContentType *string `json:"content_type"`
	SizeBytes   *int64  `json:"size_bytes"`
}

type updateExecutionBody struct {
	Version             *int32  `json:"version"`
	FailureSymptomID    *string `json:"failure_symptom_id"`
	FailureCauseID      *string `json:"failure_cause_id"`
	FailureActionID     *string `json:"failure_action_id"`
	PostWorkConditionID *string `json:"post_work_condition_id"`
	CompletionNotes     *string `json:"completion_notes"`
}

type reserveToolBody struct {
	ToolID             *string `json:"tool_id"`
	ToolAssetID        *string `json:"tool_asset_id"`
	ToolName           *string `json:"tool_name"`
	PlannedQty         *int32  `json:"planned_qty"`
	ReservedFrom       *string `json:"reserved_from"`
	ReservedUntil      *string `json:"reserved_until"`
	BorrowerEmployeeID *string `json:"borrower_employee_id"`
	Notes              *string `json:"notes"`
}

type checkoutToolBody struct {
	BorrowerEmployeeID *string `json:"borrower_employee_id"`
	Notes              *string `json:"notes"`
}

type returnToolBody struct {
	ReturnConditionID *string `json:"return_condition_id"`
	ReturnNotes       *string `json:"return_notes"`
}

func parseOptionalUUIDField(errs organization.FieldErrors, field string, raw *string) *uuid.UUID {
	if raw == nil {
		return nil
	}
	s := strings.TrimSpace(*raw)
	if s == "" {
		return nil
	}
	id, err := uuid.Parse(s)
	if err != nil || id == uuid.Nil {
		errs[field] = "invalid"
		return nil
	}
	return &id
}

func parseOptionalTimeField(errs organization.FieldErrors, field string, raw *string) *time.Time {
	if raw == nil {
		return nil
	}
	s := strings.TrimSpace(*raw)
	if s == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		errs[field] = "invalid"
		return nil
	}
	return &t
}

func parsePlanInputs(
	errs organization.FieldErrors,
	tasksBody []woTaskInputBody,
	partsBody []woPartInputBody,
	toolsBody []woToolInputBody,
	laborBody []woLaborInputBody,
) ([]workorders.TaskInput, []workorders.PartInput, []workorders.ToolInput, []workorders.LaborInput) {
	var tasks []workorders.TaskInput
	if len(tasksBody) > workorders.MaxPlanItems {
		errs["tasks"] = "too_many"
	} else {
		tasks = make([]workorders.TaskInput, 0, len(tasksBody))
		for _, t := range tasksBody {
			var seq int32
			if t.Seq != nil {
				seq = *t.Seq
			}
			tasks = append(tasks, workorders.TaskInput{
				Seq:         seq,
				Title:       deref(t.Title),
				Description: deref(t.Description),
			})
		}
	}

	var parts []workorders.PartInput
	if len(partsBody) > workorders.MaxPlanItems {
		errs["parts"] = "too_many"
	} else {
		parts = make([]workorders.PartInput, 0, len(partsBody))
		for i, p := range partsBody {
			parts = append(parts, workorders.PartInput{
				PartName:         deref(p.PartName),
				PartCode:         deref(p.PartCode),
				StockItemID:      parseOptionalUUIDField(errs, fmt.Sprintf("parts[%d].stock_item_id", i), p.StockItemID),
				AssetComponentID: parseOptionalUUIDField(errs, fmt.Sprintf("parts[%d].asset_component_id", i), p.AssetComponentID),
				PlannedQty:       deref(p.PlannedQty),
				Unit:             deref(p.Unit),
				UnitCost:         deref(p.UnitCost),
				Notes:            deref(p.Notes),
			})
		}
	}

	var tools []workorders.ToolInput
	if len(toolsBody) > workorders.MaxPlanItems {
		errs["tools"] = "too_many"
	} else {
		tools = make([]workorders.ToolInput, 0, len(toolsBody))
		for i, t := range toolsBody {
			var qty int32
			if t.PlannedQty != nil {
				qty = *t.PlannedQty
			}
			tools = append(tools, workorders.ToolInput{
				ToolName:    deref(t.ToolName),
				ToolAssetID: parseOptionalUUIDField(errs, fmt.Sprintf("tools[%d].tool_asset_id", i), t.ToolAssetID),
				PlannedQty:  qty,
				Notes:       deref(t.Notes),
			})
		}
	}

	var labor []workorders.LaborInput
	if len(laborBody) > workorders.MaxPlanItems {
		errs["labor"] = "too_many"
	} else {
		labor = make([]workorders.LaborInput, 0, len(laborBody))
		for i, l := range laborBody {
			var mins int32
			if l.PlannedMinutes != nil {
				mins = *l.PlannedMinutes
			}
			labor = append(labor, workorders.LaborInput{
				EmployeeID:     parseOptionalUUIDField(errs, fmt.Sprintf("labor[%d].employee_id", i), l.EmployeeID),
				RoleLabel:      deref(l.RoleLabel),
				PlannedMinutes: mins,
				HourlyRate:     deref(l.HourlyRate),
				Notes:          deref(l.Notes),
			})
		}
	}

	return tasks, parts, tools, labor
}

// ---------------------------------------------------------------- handlers

func (h workOrderHandlers) list(w http.ResponseWriter, r *http.Request) {
	errs := organization.FieldErrors{}
	q := r.URL.Query()
	var filter workorders.ListFilter

	if raw := q.Get("status"); raw != "" {
		st := workorders.Status(raw)
		if !st.Valid() {
			errs["status"] = "invalid"
		} else {
			filter.Status = st
		}
	}
	if raw := q.Get("priority"); raw != "" {
		p := workorders.Priority(raw)
		if !p.Valid() {
			errs["priority"] = "invalid"
		} else {
			filter.Priority = p
		}
	}
	if raw := q.Get("wo_type"); raw != "" {
		wt := workorders.WOType(raw)
		if !wt.Valid() {
			errs["wo_type"] = "invalid"
		} else {
			filter.WOType = wt
		}
	}
	if raw := q.Get("executor_type"); raw != "" {
		et := workorders.ExecutorType(raw)
		if !et.Valid() {
			errs["executor_type"] = "invalid"
		} else {
			filter.ExecutorType = et
		}
	}
	if raw := q.Get("asset_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil || id == uuid.Nil {
			errs["asset_id"] = "invalid"
		} else {
			filter.AssetID = id
		}
	}
	if raw := q.Get("site_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil || id == uuid.Nil {
			errs["site_id"] = "invalid"
		} else {
			filter.SiteID = id
		}
	}
	if raw := q.Get("work_request_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil || id == uuid.Nil {
			errs["work_request_id"] = "invalid"
		} else {
			filter.WorkRequestID = id
		}
	}
	if raw := q.Get("assigned_employee_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil || id == uuid.Nil {
			errs["assigned_employee_id"] = "invalid"
		} else {
			filter.AssignedEmployeeID = id
		}
	}
	if raw := q.Get("vendor_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil || id == uuid.Nil {
			errs["vendor_id"] = "invalid"
		} else {
			filter.VendorID = id
		}
	}
	if raw := q.Get("is_emergency"); raw != "" {
		b, err := strconv.ParseBool(raw)
		if err != nil {
			errs["is_emergency"] = "invalid"
		} else {
			filter.IsEmergency = &b
		}
	}
	if raw := q.Get("retroactive_approval_status"); raw != "" {
		rs := workorders.RetroactiveStatus(raw)
		if !rs.Valid() {
			errs["retroactive_approval_status"] = "invalid"
		} else {
			filter.RetroactiveApprovalStatus = rs
		}
	}
	search := q.Get("search")
	if search == "" {
		search = q.Get("q")
	}
	if search != "" {
		if !utf8.ValidString(search) || strings.ContainsRune(search, 0) || utf8.RuneCountInString(search) > 100 {
			errs["search"] = "invalid"
		} else {
			filter.Query = search
		}
	}
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > workorders.MaxListLimit {
			errs["limit"] = "invalid"
		} else {
			filter.Limit = n
		}
	}
	if raw := q.Get("offset"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 || n > workorders.MaxOffset {
			errs["offset"] = "invalid"
		} else {
			filter.Offset = n
		}
	}
	if !validOrReport400(w, errs) {
		return
	}

	ctx := r.Context()
	scope := authz.Filter(ctx, authz.WORead, workorders.Data("w"))
	res, err := h.store.List(ctx, scope, filter)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	items := make([]workOrderJSON, 0, len(res.Items))
	for _, wo := range res.Items {
		items = append(items, toWorkOrderJSON(wo))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
		"total": res.Total,
	})
}

type emergencyReportSummaryJSON struct {
	TotalEmergency      int     `json:"total_emergency"`
	TotalAllWO          int     `json:"total_all_wo"`
	EmergencyRatioPct   float64 `json:"emergency_ratio_pct"`
	RequiredRetroactive int     `json:"required_retroactive"`
	PendingRetroactive  int     `json:"pending_retroactive"`
	ApprovedRetroactive int     `json:"approved_retroactive"`
	RejectedRetroactive int     `json:"rejected_retroactive"`
}

type emergencySiteSummaryJSON struct {
	SiteID              uuid.UUID `json:"site_id"`
	SiteName            string    `json:"site_name"`
	EmergencyCount      int       `json:"emergency_count"`
	TotalWOCount        int       `json:"total_wo_count"`
	EmergencyRatioPct   float64   `json:"emergency_ratio_pct"`
	RequiredRetroactive int       `json:"required_retroactive"`
	PendingRetroactive  int       `json:"pending_retroactive"`
	ApprovedRetroactive int       `json:"approved_retroactive"`
	RejectedRetroactive int       `json:"rejected_retroactive"`
}

type emergencyReportJSON struct {
	Summary emergencyReportSummaryJSON `json:"summary"`
	BySite  []emergencySiteSummaryJSON `json:"by_site"`
	Items   []workOrderJSON            `json:"items"`
	Total   int                        `json:"total"`
}

func (h workOrderHandlers) emergencyReport(w http.ResponseWriter, r *http.Request) {
	errs := organization.FieldErrors{}
	q := r.URL.Query()
	var filter workorders.EmergencyReportFilter

	if raw := q.Get("site_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil || id == uuid.Nil {
			errs["site_id"] = "invalid"
		} else {
			filter.SiteID = id
		}
	}
	if raw := q.Get("from"); raw != "" {
		t, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			errs["from"] = "invalid"
		} else {
			filter.From = &t
		}
	}
	if raw := q.Get("to"); raw != "" {
		t, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			errs["to"] = "invalid"
		} else {
			filter.To = &t
		}
	}
	if filter.From != nil && filter.To != nil && filter.To.Before(*filter.From) {
		errs["to"] = "before_from"
	}
	if raw := q.Get("retroactive_approval_status"); raw != "" {
		rs := workorders.RetroactiveStatus(raw)
		if !rs.Valid() {
			errs["retroactive_approval_status"] = "invalid"
		} else {
			filter.RetroactiveApprovalStatus = rs
		}
	}
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > workorders.MaxListLimit {
			errs["limit"] = "invalid"
		} else {
			filter.Limit = n
		}
	}
	if raw := q.Get("offset"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 || n > workorders.MaxOffset {
			errs["offset"] = "invalid"
		} else {
			filter.Offset = n
		}
	}
	if !validOrReport400(w, errs) {
		return
	}

	ctx := r.Context()
	scope := authz.Filter(ctx, authz.WORead, workorders.Data("w"))
	rep, err := h.store.EmergencyReport(ctx, scope, filter)
	if err != nil {
		h.fail(w, r, err)
		return
	}

	bySite := make([]emergencySiteSummaryJSON, 0, len(rep.BySite))
	for _, s := range rep.BySite {
		bySite = append(bySite, emergencySiteSummaryJSON{
			SiteID:              s.SiteID,
			SiteName:            s.SiteName,
			EmergencyCount:      s.EmergencyCount,
			TotalWOCount:        s.TotalWOCount,
			EmergencyRatioPct:   s.EmergencyRatioPct,
			RequiredRetroactive: s.RequiredRetroactive,
			PendingRetroactive:  s.PendingRetroactive,
			ApprovedRetroactive: s.ApprovedRetroactive,
			RejectedRetroactive: s.RejectedRetroactive,
		})
	}
	items := make([]workOrderJSON, 0, len(rep.Items))
	for _, wo := range rep.Items {
		items = append(items, toWorkOrderJSON(wo))
	}
	writeJSON(w, http.StatusOK, emergencyReportJSON{
		Summary: emergencyReportSummaryJSON{
			TotalEmergency:      rep.Summary.TotalEmergency,
			TotalAllWO:          rep.Summary.TotalAllWO,
			EmergencyRatioPct:   rep.Summary.EmergencyRatioPct,
			RequiredRetroactive: rep.Summary.RequiredRetroactive,
			PendingRetroactive:  rep.Summary.PendingRetroactive,
			ApprovedRetroactive: rep.Summary.ApprovedRetroactive,
			RejectedRetroactive: rep.Summary.RejectedRetroactive,
		},
		BySite: bySite,
		Items:  items,
		Total:  rep.Total,
	})
}

func (h workOrderHandlers) create(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	var body createWorkOrderBody
	if !decodeBodyUpTo(w, r, &body, maxWorkOrderBodyBytes) {
		return
	}

	errs := organization.FieldErrors{}
	var in workorders.CreateInput

	if body.AssetID == nil || strings.TrimSpace(*body.AssetID) == "" {
		errs["asset_id"] = "required"
	} else if parsed, err := uuid.Parse(strings.TrimSpace(*body.AssetID)); err != nil || parsed == uuid.Nil {
		errs["asset_id"] = "invalid"
	} else {
		in.AssetID = parsed
	}
	in.WorkRequestID = parseOptionalUUIDField(errs, "work_request_id", body.WorkRequestID)
	in.JobTemplateID = parseOptionalUUIDField(errs, "job_template_id", body.JobTemplateID)
	in.Title = deref(body.Title)
	in.Description = deref(body.Description)
	if body.WOType != nil {
		in.WOType = workorders.WOType(strings.TrimSpace(*body.WOType))
	}
	if body.Priority != nil && strings.TrimSpace(*body.Priority) != "" {
		in.Priority = workorders.Priority(strings.TrimSpace(*body.Priority))
	}
	if body.IsEmergency != nil {
		in.IsEmergency = *body.IsEmergency
	}
	in.EmergencyReason = deref(body.EmergencyReason)
	if body.ExecutorType != nil && strings.TrimSpace(*body.ExecutorType) != "" {
		in.ExecutorType = workorders.ExecutorType(strings.TrimSpace(*body.ExecutorType))
	}
	in.AssignedEmployeeID = parseOptionalUUIDField(errs, "assigned_employee_id", body.AssignedEmployeeID)
	in.VendorID = parseOptionalUUIDField(errs, "vendor_id", body.VendorID)
	in.ScheduledStart = parseOptionalTimeField(errs, "scheduled_start", body.ScheduledStart)
	in.ScheduledEnd = parseOptionalTimeField(errs, "scheduled_end", body.ScheduledEnd)
	if body.EstimatedDurationMinutes != nil {
		in.EstimatedDurationMinutes = *body.EstimatedDurationMinutes
	}
	in.EstimatedCost = deref(body.EstimatedCost)
	if body.HoldTimeoutHours != nil {
		in.HoldTimeoutHours = *body.HoldTimeoutHours
	}
	in.Tasks, in.Parts, in.Tools, in.Labor = parsePlanInputs(errs, body.Tasks, body.Parts, body.Tools, body.Labor)

	var validateErr error
	if in.JobTemplateID != nil {
		validateErr = in.ValidateBeforeTemplate()
	} else {
		validateErr = in.Validate()
	}
	if validateErr != nil {
		var valErr *workorders.ValidationError
		if errors.As(validateErr, &valErr) {
			errs = merge(errs, organization.FieldErrors(valErr.Fields))
		}
	}
	if !validOrReport(w, errs) {
		return
	}

	ctx := r.Context()
	scope := authz.Filter(ctx, authz.WOCreate, assets.Data("a"))
	detail, err := h.store.Create(ctx, scope, actor, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toWorkOrderDetailJSON(detail))
}

func (h workOrderHandlers) get(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	scope := authz.Filter(ctx, authz.WORead, workorders.Data("w"))
	detail, err := h.store.Get(ctx, scope, id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toWorkOrderDetailJSON(detail))
}

func (h workOrderHandlers) updatePlan(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body updateWorkOrderPlanBody
	if !decodeBodyUpTo(w, r, &body, maxWorkOrderBodyBytes) {
		return
	}

	errs := organization.FieldErrors{}
	requireVersion(errs, body.Version)

	var in workorders.UpdatePlanInput
	if body.Version != nil {
		in.Version = *body.Version
	}
	in.Title = deref(body.Title)
	in.Description = deref(body.Description)
	if body.WOType != nil {
		in.WOType = workorders.WOType(strings.TrimSpace(*body.WOType))
	}
	if body.Priority != nil && strings.TrimSpace(*body.Priority) != "" {
		in.Priority = workorders.Priority(strings.TrimSpace(*body.Priority))
	}
	if body.IsEmergency != nil {
		in.IsEmergency = *body.IsEmergency
	}
	if body.ExecutorType != nil && strings.TrimSpace(*body.ExecutorType) != "" {
		in.ExecutorType = workorders.ExecutorType(strings.TrimSpace(*body.ExecutorType))
	}
	in.AssignedEmployeeID = parseOptionalUUIDField(errs, "assigned_employee_id", body.AssignedEmployeeID)
	in.VendorID = parseOptionalUUIDField(errs, "vendor_id", body.VendorID)
	in.ScheduledStart = parseOptionalTimeField(errs, "scheduled_start", body.ScheduledStart)
	in.ScheduledEnd = parseOptionalTimeField(errs, "scheduled_end", body.ScheduledEnd)
	if body.EstimatedDurationMinutes != nil {
		in.EstimatedDurationMinutes = *body.EstimatedDurationMinutes
	}
	in.EstimatedCost = deref(body.EstimatedCost)
	if body.HoldTimeoutHours != nil {
		in.HoldTimeoutHours = *body.HoldTimeoutHours
	}
	in.Tasks, in.Parts, in.Tools, in.Labor = parsePlanInputs(errs, body.Tasks, body.Parts, body.Tools, body.Labor)

	if err := in.Validate(); err != nil {
		var valErr *workorders.ValidationError
		if errors.As(err, &valErr) {
			errs = merge(errs, organization.FieldErrors(valErr.Fields))
		}
	}
	if !validOrReport(w, errs) {
		return
	}

	ctx := r.Context()
	scope := authz.Filter(ctx, authz.WOCreate, workorders.Data("w"))
	res, err := h.store.UpdatePlan(ctx, scope, actor, id, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"work_order":           toWorkOrderDetailJSON(res.WorkOrder),
		"reapproval_triggered": res.ReapprovalTriggered,
	})
}

func (h workOrderHandlers) submit(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body submitWorkOrderBody
	if !decodeBody(w, r, &body) {
		return
	}
	errs := organization.FieldErrors{}
	requireVersion(errs, body.Version)
	if !validOrReport(w, errs) {
		return
	}

	ctx := r.Context()
	scope := authz.Filter(ctx, authz.WOCreate, workorders.Data("w"))
	detail, err := h.store.Submit(ctx, scope, actor, id, *body.Version)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toWorkOrderDetailJSON(detail))
}

func (h workOrderHandlers) transition(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body transitionWorkOrderBody
	if !decodeBody(w, r, &body) {
		return
	}

	errs := organization.FieldErrors{}
	requireVersion(errs, body.Version)

	var target workorders.Status
	if body.TargetStatus == nil || strings.TrimSpace(*body.TargetStatus) == "" {
		errs["target_status"] = "required"
	} else {
		target = workorders.Status(strings.TrimSpace(*body.TargetStatus))
		if !target.Valid() {
			errs["target_status"] = "invalid"
		}
	}

	var in workorders.TransitionInput
	if body.Version != nil {
		in.Version = *body.Version
	}
	in.ToStatus = target
	in.Reason = deref(body.Reason)
	in.ScheduledStart = parseOptionalTimeField(errs, "scheduled_start", body.ScheduledStart)
	in.ScheduledEnd = parseOptionalTimeField(errs, "scheduled_end", body.ScheduledEnd)
	if body.HoldTimeoutHours != nil {
		in.HoldTimeoutHours = *body.HoldTimeoutHours
	}
	if err := in.Validate(); err != nil {
		var valErr *workorders.ValidationError
		if errors.As(err, &valErr) {
			delete(valErr.Fields, "to_status")
			errs = merge(errs, organization.FieldErrors(valErr.Fields))
		}
	}
	if !validOrReport(w, errs) {
		return
	}

	ctx := r.Context()
	g := authz.GrantsFrom(ctx)
	var scope authz.Scoped
	switch target {
	case workorders.StatusDijadwalkan, workorders.StatusDitutup:
		if !g.Has(authz.WOCreate) {
			writeErr(w, http.StatusForbidden, "forbidden")
			return
		}
		scope = g.Filter(authz.WOCreate, workorders.Data("w"))
	case workorders.StatusDikerjakan, workorders.StatusDitunda, workorders.StatusSelesai:
		if !g.Has(authz.WOExecute) {
			writeErr(w, http.StatusForbidden, "forbidden")
			return
		}
		scope = g.Filter(authz.WOExecute, workorders.Data("w"))
	default:
		scope = g.Filter(authz.WOCreate, workorders.Data("w")).Or(g.Filter(authz.WOExecute, workorders.Data("w")))
	}

	detail, err := h.store.Transition(ctx, scope, actor, id, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toWorkOrderDetailJSON(detail))
}

// --------------------------------------------------------------- execution

func taskID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("taskId"))
	if err != nil || id == uuid.Nil {
		writeErr(w, http.StatusNotFound, "not_found")
		return uuid.Nil, false
	}
	return id, true
}

func workOrderPhotoKey(ctx context.Context, woID, pid uuid.UUID) (string, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return "", err
	}
	tenantID, err := uuid.Parse(tid.String())
	if err != nil {
		return "", err
	}
	key := storage.WorkOrderPhotoKey(tenantID, woID, pid)
	if err := storage.CheckKey(tenantID, key); err != nil {
		return "", err
	}
	return key, nil
}

func workOrderPhotoStagingKey(ctx context.Context, woID, pid uuid.UUID) (string, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return "", err
	}
	tenantID, err := uuid.Parse(tid.String())
	if err != nil {
		return "", err
	}
	key := storage.WorkOrderPhotoStagingKey(tenantID, woID, pid)
	if err := storage.CheckKey(tenantID, key); err != nil {
		return "", err
	}
	return key, nil
}

func (h workOrderHandlers) toggleTask(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	tid, ok := taskID(w, r)
	if !ok {
		return
	}
	var body toggleTaskBody
	if !decodeBody(w, r, &body) {
		return
	}
	errs := organization.FieldErrors{}
	if body.IsCompleted == nil {
		errs["is_completed"] = "required"
	}
	if !validOrReport(w, errs) {
		return
	}

	ctx := r.Context()
	scope := authz.Filter(ctx, authz.WOExecute, workorders.Data("w"))
	res, err := h.store.ToggleTask(ctx, scope, actor, id, tid, *body.IsCompleted)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"task":    toWOTaskJSON(res.Task),
		"version": res.WOVersion,
	})
}

func (h workOrderHandlers) recordActualPart(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body recordActualPartBody
	if !decodeBody(w, r, &body) {
		return
	}

	errs := organization.FieldErrors{}
	var in workorders.RecordActualPartInput
	in.PartID = parseOptionalUUIDField(errs, "part_id", body.PartID)
	in.PartName = deref(body.PartName)
	in.PartCode = deref(body.PartCode)
	in.StockItemID = parseOptionalUUIDField(errs, "stock_item_id", body.StockItemID)
	in.AssetComponentID = parseOptionalUUIDField(errs, "asset_component_id", body.AssetComponentID)
	in.ActualQty = deref(body.ActualQty)
	in.Unit = deref(body.Unit)
	in.UnitCost = deref(body.UnitCost)
	if body.ComponentAction != nil && strings.TrimSpace(*body.ComponentAction) != "" {
		in.ComponentAction = workorders.ComponentAction(strings.TrimSpace(*body.ComponentAction))
	}
	in.Notes = deref(body.Notes)

	if err := in.Validate(); err != nil {
		var valErr *workorders.ValidationError
		if errors.As(err, &valErr) {
			errs = merge(errs, organization.FieldErrors(valErr.Fields))
		}
	}
	if !validOrReport(w, errs) {
		return
	}

	ctx := r.Context()
	scope := authz.Filter(ctx, authz.WOExecute, workorders.Data("w"))
	res, err := h.store.RecordActualPart(ctx, scope, actor, id, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"part":    toWOPartJSON(res.Part),
		"version": res.WOVersion,
	})
}

func (h workOrderHandlers) recordActualLabor(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body recordActualLaborBody
	if !decodeBody(w, r, &body) {
		return
	}

	errs := organization.FieldErrors{}
	var in workorders.RecordActualLaborInput
	in.LaborID = parseOptionalUUIDField(errs, "labor_id", body.LaborID)
	in.EmployeeID = parseOptionalUUIDField(errs, "employee_id", body.EmployeeID)
	in.RoleLabel = deref(body.RoleLabel)
	if body.ActualMinutes == nil {
		errs["actual_minutes"] = "required"
	} else {
		in.ActualMinutes = *body.ActualMinutes
	}
	in.HourlyRate = deref(body.HourlyRate)
	in.Notes = deref(body.Notes)

	if err := in.Validate(); err != nil {
		var valErr *workorders.ValidationError
		if errors.As(err, &valErr) {
			if body.ActualMinutes == nil {
				delete(valErr.Fields, "actual_minutes")
			}
			errs = merge(errs, organization.FieldErrors(valErr.Fields))
		}
	}
	if !validOrReport(w, errs) {
		return
	}

	ctx := r.Context()
	scope := authz.Filter(ctx, authz.WOExecute, workorders.Data("w"))
	res, err := h.store.RecordActualLabor(ctx, scope, actor, id, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"labor":   toWOLaborJSON(res.Labor),
		"version": res.WOVersion,
	})
}

func (h workOrderHandlers) controlLaborTimer(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body controlLaborTimerBody
	if !decodeBody(w, r, &body) {
		return
	}

	errs := organization.FieldErrors{}
	var in workorders.LaborTimerInput
	if body.Action == nil || strings.TrimSpace(*body.Action) == "" {
		errs["action"] = "required"
	} else {
		in.Action = workorders.TimerAction(strings.TrimSpace(*body.Action))
	}
	in.LaborID = parseOptionalUUIDField(errs, "labor_id", body.LaborID)
	in.EmployeeID = parseOptionalUUIDField(errs, "employee_id", body.EmployeeID)

	if err := in.Validate(); err != nil {
		var valErr *workorders.ValidationError
		if errors.As(err, &valErr) {
			if errs["action"] == "required" {
				delete(valErr.Fields, "action")
			}
			errs = merge(errs, organization.FieldErrors(valErr.Fields))
		}
	}
	if !validOrReport(w, errs) {
		return
	}

	ctx := r.Context()
	scope := authz.Filter(ctx, authz.WOExecute, workorders.Data("w"))
	res, err := h.store.ControlLaborTimer(ctx, scope, actor, id, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"labor":   toWOLaborJSON(res.Labor),
		"version": res.WOVersion,
	})
}

func (h workOrderHandlers) uploadPhoto(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body uploadWOPhotoBody
	if !decodeBody(w, r, &body) {
		return
	}

	errs := organization.FieldErrors{}
	var in workorders.CreatePhotoInput
	if body.Phase != nil {
		in.Phase = workorders.PhotoPhase(strings.TrimSpace(*body.Phase))
	}
	if !in.Phase.Valid() {
		errs["phase"] = "invalid"
	}

	fileName := deref(body.FileName)
	contentType := strings.TrimSpace(deref(body.ContentType))
	var sizeBytes int64
	if body.SizeBytes != nil {
		sizeBytes = *body.SizeBytes
	}

	up, upErrs := attachments.CheckUpload(fileName, contentType, sizeBytes)
	if len(upErrs) > 0 {
		if v, ok := upErrs["size"]; ok {
			upErrs["size_bytes"] = v
			delete(upErrs, "size")
		}
		errs = merge(errs, organization.FieldErrors(upErrs))
	}
	if len(upErrs) == 0 && up.Kind != attachments.KindPhoto {
		errs["content_type"] = "not_allowed"
	} else if _, hasCT := upErrs["content_type"]; !hasCT {
		if kind, ok := attachments.Kind(contentType); !ok || kind != attachments.KindPhoto {
			errs["content_type"] = "not_allowed"
		}
	}
	if sizeBytes <= 0 {
		errs["size_bytes"] = "invalid"
	} else if sizeBytes > workorders.MaxPhotoBytes {
		errs["size_bytes"] = "too_large"
	}
	if !validOrReport(w, errs) {
		return
	}

	in.FileName = up.FileName
	in.ContentType = up.ContentType
	in.SizeBytes = up.Size
	if err := in.Validate(); err != nil {
		var valErr *workorders.ValidationError
		if errors.As(err, &valErr) {
			errs = merge(errs, organization.FieldErrors(valErr.Fields))
		}
	}
	if !validOrReport(w, errs) {
		return
	}

	ctx := r.Context()
	scope := authz.Filter(ctx, authz.WOExecute, workorders.Data("w"))
	photo, err := h.store.CreatePendingPhoto(ctx, scope, actor, id, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	stagingKey, err := workOrderPhotoStagingKey(ctx, id, photo.ID)
	if err == nil {
		var p storage.Presigned
		p, err = h.files.PresignUpload(ctx, stagingKey, storage.UploadOptions{
			ContentType: photo.ContentType,
			Size:        photo.SizeBytes,
		})
		if err == nil {
			writeJSON(w, http.StatusCreated, map[string]any{
				"photo":      toWOPhotoJSON(photo),
				"upload_url": p.URL,
				"expires_in": int(storage.UploadTTL.Seconds()),
			})
			return
		}
	}
	_ = h.store.DeletePendingPhoto(context.WithoutCancel(ctx), scope, id, photo.ID)
	h.fail(w, r, err)
}

func (h workOrderHandlers) completePhoto(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	pid, ok := photoID(w, r)
	if !ok {
		return
	}

	ctx := r.Context()
	scope := authz.Filter(ctx, authz.WOExecute, workorders.Data("w"))
	writePhotoReady := func() {
		res, merr := h.store.MarkPhotoReady(ctx, scope, actor, id, pid)
		if merr != nil {
			h.fail(w, r, merr)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"photo":   toWOPhotoJSON(res.Photo),
			"version": res.WOVersion,
		})
	}

	photo, err := h.store.GetPhoto(ctx, scope, id, pid)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if photo.Status == workorders.PhotoStatusReady {
		writePhotoReady()
		return
	}

	finalKey, err := workOrderPhotoKey(ctx, id, pid)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	stagingKey, err := workOrderPhotoStagingKey(ctx, id, pid)
	if err != nil {
		h.fail(w, r, err)
		return
	}

	reject := func(field, code string) {
		_ = h.files.Delete(context.WithoutCancel(ctx), stagingKey)
		_ = h.store.DeletePendingPhoto(context.WithoutCancel(ctx), scope, id, pid)
		writeJSON(w, http.StatusUnprocessableEntity, errorResponse{
			Error:  "validation_failed",
			Fields: organization.FieldErrors{field: code},
		})
	}
	handleMissingStaging := func() {
		cur, gerr := h.store.GetPhoto(ctx, scope, id, pid)
		switch {
		case gerr == nil && cur.Status == workorders.PhotoStatusReady:
			writePhotoReady()
		case errors.Is(gerr, workorders.ErrNotFound), errors.Is(gerr, workorders.ErrPhotoNotFound):
			writeErr(w, http.StatusNotFound, "not_found")
		case gerr != nil:
			h.fail(w, r, gerr)
		default:
			writeJSON(w, http.StatusUnprocessableEntity, errorResponse{
				Error:  "validation_failed",
				Fields: organization.FieldErrors{"file": "not_uploaded"},
			})
		}
	}
	handlePreconditionFailed := func() {
		cur, gerr := h.store.GetPhoto(ctx, scope, id, pid)
		switch {
		case gerr == nil && cur.Status == workorders.PhotoStatusReady:
			writePhotoReady()
		case errors.Is(gerr, workorders.ErrNotFound), errors.Is(gerr, workorders.ErrPhotoNotFound):
			writeErr(w, http.StatusNotFound, "not_found")
		case gerr != nil:
			h.fail(w, r, gerr)
		default:
			writeErr(w, http.StatusConflict, "file_changed")
		}
	}

	info, err := h.files.Stat(ctx, stagingKey)
	switch {
	case errors.Is(err, storage.ErrNotFound):
		handleMissingStaging()
		return
	case err != nil:
		h.fail(w, r, err)
		return
	case info.Size != photo.SizeBytes:
		reject("size_bytes", "mismatch")
		return
	case info.ContentType != photo.ContentType:
		reject("content_type", "mismatch")
		return
	}
	etag := info.ETag

	head, err := h.files.Head(ctx, stagingKey, 512, etag)
	switch {
	case errors.Is(err, storage.ErrNotFound):
		handleMissingStaging()
		return
	case errors.Is(err, storage.ErrPreconditionFailed):
		handlePreconditionFailed()
		return
	case err != nil:
		h.fail(w, r, err)
		return
	}
	if !attachments.SniffOK(photo.ContentType, head) {
		reject("content_type", "content_mismatch")
		return
	}

	if err := h.files.Copy(ctx, stagingKey, finalKey, etag); err != nil {
		switch {
		case errors.Is(err, storage.ErrNotFound):
			handleMissingStaging()
		case errors.Is(err, storage.ErrPreconditionFailed):
			handlePreconditionFailed()
		default:
			h.fail(w, r, err)
		}
		return
	}

	res, err := h.store.MarkPhotoReady(ctx, scope, actor, id, pid)
	if err != nil {
		if errors.Is(err, workorders.ErrInvalidStatus) {
			_ = h.files.Delete(context.WithoutCancel(ctx), finalKey)
			_ = h.files.Delete(context.WithoutCancel(ctx), stagingKey)
			_ = h.store.DeletePendingPhoto(context.WithoutCancel(ctx), scope, id, pid)
			h.fail(w, r, err)
			return
		}
		cur, gerr := h.store.GetPhoto(context.WithoutCancel(ctx), scope, id, pid)
		if errors.Is(gerr, workorders.ErrNotFound) || errors.Is(gerr, workorders.ErrPhotoNotFound) ||
			(gerr == nil && cur.Status == workorders.PhotoStatusPending) {
			_ = h.files.Delete(context.WithoutCancel(ctx), finalKey)
		}
		h.fail(w, r, err)
		return
	}
	_ = h.files.Delete(context.WithoutCancel(ctx), stagingKey)
	writeJSON(w, http.StatusOK, map[string]any{
		"photo":   toWOPhotoJSON(res.Photo),
		"version": res.WOVersion,
	})
}

func (h workOrderHandlers) downloadPhoto(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	pid, ok := photoID(w, r)
	if !ok {
		return
	}

	ctx := r.Context()
	scope := authz.Filter(ctx, authz.WORead, workorders.Data("w"))
	photo, err := h.store.GetPhoto(ctx, scope, id, pid)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if photo.Status != workorders.PhotoStatusReady {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	key, err := workOrderPhotoKey(ctx, id, pid)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	p, err := h.files.PresignDownload(ctx, key, storage.DownloadOptions{
		ContentType: photo.ContentType,
		Disposition: "inline",
		FileName:    photo.FileName,
	})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"url":        p.URL,
		"expires_in": int(storage.DownloadTTL.Seconds()),
	})
}

func (h workOrderHandlers) updateExecution(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body updateExecutionBody
	if !decodeBody(w, r, &body) {
		return
	}

	errs := organization.FieldErrors{}
	requireVersion(errs, body.Version)

	var in workorders.UpdateExecutionInput
	if body.Version != nil {
		in.Version = *body.Version
	}
	in.FailureSymptomID = parseOptionalUUIDField(errs, "failure_symptom_id", body.FailureSymptomID)
	in.FailureCauseID = parseOptionalUUIDField(errs, "failure_cause_id", body.FailureCauseID)
	in.FailureActionID = parseOptionalUUIDField(errs, "failure_action_id", body.FailureActionID)
	in.PostWorkConditionID = parseOptionalUUIDField(errs, "post_work_condition_id", body.PostWorkConditionID)
	in.CompletionNotes = deref(body.CompletionNotes)

	validateErr := in.Validate()
	if validateErr != nil {
		var valErr *workorders.ValidationError
		if errors.As(validateErr, &valErr) {
			errs = merge(errs, organization.FieldErrors(valErr.Fields))
		}
	}
	if !validOrReport(w, errs) {
		return
	}
	if validateErr != nil {
		h.fail(w, r, validateErr)
		return
	}

	ctx := r.Context()
	scope := authz.Filter(ctx, authz.WOExecute, workorders.Data("w"))
	detail, err := h.store.UpdateExecution(ctx, scope, actor, id, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toWorkOrderDetailJSON(detail))
}

// ------------------------------------------------------------ tool loans

type toolLoanSummaryJSON struct {
	TotalLoaned   int `json:"total_loaned"`
	TotalOverdue  int `json:"total_overdue"`
	TotalReserved int `json:"total_reserved"`
}

type toolLoanItemJSON struct {
	woToolJSON
	WorkOrderNo     string            `json:"work_order_no"`
	WorkOrderTitle  string            `json:"work_order_title"`
	WorkOrderStatus workorders.Status `json:"work_order_status"`
	SiteID          uuid.UUID         `json:"site_id"`
	SiteName        string            `json:"site_name"`
	IsOverdue       bool              `json:"is_overdue"`
}

type toolLoanListJSON struct {
	Summary toolLoanSummaryJSON `json:"summary"`
	Items   []toolLoanItemJSON  `json:"items"`
	Total   int                 `json:"total"`
	Limit   int                 `json:"limit"`
	Offset  int                 `json:"offset"`
}

type toolScheduleEntryJSON struct {
	ID            uuid.UUID             `json:"id"`
	WorkOrderID   uuid.UUID             `json:"work_order_id"`
	WorkOrderNo   string                `json:"work_order_no"`
	Status        workorders.ToolStatus `json:"status"`
	ReservedFrom  time.Time             `json:"reserved_from"`
	ReservedUntil time.Time             `json:"reserved_until"`
}

func toolPathID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("toolId"))
	if err != nil || id == uuid.Nil {
		writeErr(w, http.StatusNotFound, "not_found")
		return uuid.Nil, false
	}
	return id, true
}

func toolAssetPathID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("toolAssetId"))
	if err != nil || id == uuid.Nil {
		writeErr(w, http.StatusNotFound, "not_found")
		return uuid.Nil, false
	}
	return id, true
}

func woToolScope(ctx context.Context) authz.Scoped {
	g := authz.GrantsFrom(ctx)
	return g.Filter(authz.WOCreate, workorders.Data("w")).Or(g.Filter(authz.WOExecute, workorders.Data("w")))
}

func decodeOptionalBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	if r.Body == nil || r.ContentLength == 0 {
		return true
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return true
		}
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeErr(w, http.StatusRequestEntityTooLarge, "body_too_large")
			return false
		}
		writeErr(w, http.StatusBadRequest, "invalid_json")
		return false
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		writeErr(w, http.StatusBadRequest, "invalid_json")
		return false
	}
	return true
}

func (h workOrderHandlers) listToolLoans(w http.ResponseWriter, r *http.Request) {
	errs := organization.FieldErrors{}
	q := r.URL.Query()
	filter := workorders.ToolLoanFilter{
		Status: workorders.ToolStatusLoaned,
		Limit:  workorders.DefaultListLimit,
	}

	if raw := q.Get("status"); raw != "" {
		if raw == "ALL" {
			filter.Status = ""
		} else {
			st := workorders.ToolStatus(raw)
			if !st.Valid() {
				errs["status"] = "invalid"
			} else {
				filter.Status = st
			}
		}
	}
	if raw := q.Get("tool_asset_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil || id == uuid.Nil {
			errs["tool_asset_id"] = "invalid"
		} else {
			filter.ToolAssetID = id
		}
	}
	if raw := q.Get("site_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil || id == uuid.Nil {
			errs["site_id"] = "invalid"
		} else {
			filter.SiteID = id
		}
	}
	if raw := q.Get("overdue_only"); raw != "" {
		switch raw {
		case "true":
			filter.OverdueOnly = true
		case "false":
			filter.OverdueOnly = false
		default:
			errs["overdue_only"] = "invalid"
		}
	}
	if search := q.Get("q"); search != "" {
		if !utf8.ValidString(search) || strings.ContainsRune(search, 0) || utf8.RuneCountInString(search) > 100 {
			errs["q"] = "invalid"
		} else {
			filter.Query = search
		}
	}
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > workorders.MaxListLimit {
			errs["limit"] = "invalid"
		} else {
			filter.Limit = n
		}
	}
	if raw := q.Get("offset"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 || n > workorders.MaxOffset {
			errs["offset"] = "invalid"
		} else {
			filter.Offset = n
		}
	}
	if !validOrReport400(w, errs) {
		return
	}

	ctx := r.Context()
	scope := authz.Filter(ctx, authz.WORead, workorders.Data("wo"))
	res, err := h.store.ListToolLoans(ctx, scope, filter)
	if err != nil {
		h.fail(w, r, err)
		return
	}

	items := make([]toolLoanItemJSON, 0, len(res.Items))
	for _, it := range res.Items {
		items = append(items, toolLoanItemJSON{
			woToolJSON:      toWOToolJSON(it.Tool),
			WorkOrderNo:     it.WorkOrderNo,
			WorkOrderTitle:  it.WorkOrderTitle,
			WorkOrderStatus: it.WorkOrderStatus,
			SiteID:          it.SiteID,
			SiteName:        it.SiteName,
			IsOverdue:       it.IsOverdue,
		})
	}
	writeJSON(w, http.StatusOK, toolLoanListJSON{
		Summary: toolLoanSummaryJSON{
			TotalLoaned:   res.Summary.TotalLoaned,
			TotalOverdue:  res.Summary.TotalOverdue,
			TotalReserved: res.Summary.TotalReserved,
		},
		Items:  items,
		Total:  res.Total,
		Limit:  filter.Limit,
		Offset: filter.Offset,
	})
}

func (h workOrderHandlers) listToolSchedule(w http.ResponseWriter, r *http.Request) {
	assetID, ok := toolAssetPathID(w, r)
	if !ok {
		return
	}

	errs := organization.FieldErrors{}
	q := r.URL.Query()
	var filter workorders.ToolScheduleFilter

	if raw := q.Get("from"); raw != "" {
		t, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			errs["from"] = "invalid"
		} else {
			filter.From = &t
		}
	}
	if raw := q.Get("to"); raw != "" {
		t, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			errs["to"] = "invalid"
		} else {
			filter.To = &t
		}
	}
	if filter.From != nil && filter.To != nil && !filter.To.After(*filter.From) {
		errs["to"] = "must_be_after_from"
	}
	if !validOrReport400(w, errs) {
		return
	}

	ctx := r.Context()
	g := authz.GrantsFrom(ctx)
	woScope := g.Filter(authz.WORead, workorders.Data("wo")).
		Or(g.Filter(authz.WOCreate, workorders.Data("wo"))).
		Or(g.Filter(authz.WOExecute, workorders.Data("wo")))
	entries, err := h.store.ListToolSchedule(ctx, woScope, assetID, filter)
	if err != nil {
		h.fail(w, r, err)
		return
	}

	items := make([]toolScheduleEntryJSON, 0, len(entries))
	for _, e := range entries {
		items = append(items, toolScheduleEntryJSON{
			ID:            e.ID,
			WorkOrderID:   e.WorkOrderID,
			WorkOrderNo:   e.WorkOrderNo,
			Status:        e.Status,
			ReservedFrom:  e.ReservedFrom,
			ReservedUntil: e.ReservedUntil,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
	})
}

func (h workOrderHandlers) reserveTool(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	woID, ok := pathID(w, r)
	if !ok {
		return
	}
	var body reserveToolBody
	if !decodeBody(w, r, &body) {
		return
	}

	errs := organization.FieldErrors{}
	var in workorders.ReserveToolInput
	in.ToolID = parseOptionalUUIDField(errs, "tool_id", body.ToolID)
	if body.ToolAssetID == nil || strings.TrimSpace(*body.ToolAssetID) == "" {
		errs["tool_asset_id"] = "required"
	} else if parsed, err := uuid.Parse(strings.TrimSpace(*body.ToolAssetID)); err != nil || parsed == uuid.Nil {
		errs["tool_asset_id"] = "invalid"
	} else {
		in.ToolAssetID = parsed
	}
	in.ToolName = deref(body.ToolName)
	if body.PlannedQty != nil {
		in.PlannedQty = *body.PlannedQty
	}
	if body.ReservedFrom == nil || strings.TrimSpace(*body.ReservedFrom) == "" {
		errs["reserved_from"] = "required"
	} else if parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(*body.ReservedFrom)); err != nil {
		errs["reserved_from"] = "invalid"
	} else {
		in.ReservedFrom = parsed
	}
	if body.ReservedUntil == nil || strings.TrimSpace(*body.ReservedUntil) == "" {
		errs["reserved_until"] = "required"
	} else if parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(*body.ReservedUntil)); err != nil {
		errs["reserved_until"] = "invalid"
	} else {
		in.ReservedUntil = parsed
	}
	in.BorrowerEmployeeID = parseOptionalUUIDField(errs, "borrower_employee_id", body.BorrowerEmployeeID)
	in.Notes = deref(body.Notes)

	if err := in.Validate(); err != nil {
		var valErr *workorders.ValidationError
		if errors.As(err, &valErr) {
			errs = merge(errs, organization.FieldErrors(valErr.Fields))
		}
	}
	if !validOrReport(w, errs) {
		return
	}

	ctx := r.Context()
	scope := woToolScope(ctx)
	res, err := h.store.ReserveTool(ctx, scope, actor, woID, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	status := http.StatusOK
	if in.ToolID == nil {
		status = http.StatusCreated
	}
	writeJSON(w, status, map[string]any{
		"tool":    toWOToolJSON(res.Tool),
		"version": res.Version,
	})
}

func (h workOrderHandlers) cancelToolReservation(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	woID, ok := pathID(w, r)
	if !ok {
		return
	}
	tid, ok := toolPathID(w, r)
	if !ok {
		return
	}

	ctx := r.Context()
	scope := woToolScope(ctx)
	res, err := h.store.CancelToolReservation(ctx, scope, actor, woID, tid)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"tool":    toWOToolJSON(res.Tool),
		"version": res.Version,
	})
}

func (h workOrderHandlers) checkoutTool(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	woID, ok := pathID(w, r)
	if !ok {
		return
	}
	tid, ok := toolPathID(w, r)
	if !ok {
		return
	}
	var body checkoutToolBody
	if !decodeOptionalBody(w, r, &body) {
		return
	}

	errs := organization.FieldErrors{}
	var in workorders.CheckoutToolInput
	in.BorrowerEmployeeID = parseOptionalUUIDField(errs, "borrower_employee_id", body.BorrowerEmployeeID)
	in.Notes = deref(body.Notes)

	if err := in.Validate(); err != nil {
		var valErr *workorders.ValidationError
		if errors.As(err, &valErr) {
			errs = merge(errs, organization.FieldErrors(valErr.Fields))
		}
	}
	if !validOrReport(w, errs) {
		return
	}

	ctx := r.Context()
	scope := woToolScope(ctx)
	res, err := h.store.CheckoutTool(ctx, scope, actor, woID, tid, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"tool":    toWOToolJSON(res.Tool),
		"version": res.Version,
	})
}

func (h workOrderHandlers) returnTool(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	woID, ok := pathID(w, r)
	if !ok {
		return
	}
	tid, ok := toolPathID(w, r)
	if !ok {
		return
	}
	var body returnToolBody
	if !decodeOptionalBody(w, r, &body) {
		return
	}

	errs := organization.FieldErrors{}
	var in workorders.ReturnToolInput
	in.ReturnConditionID = parseOptionalUUIDField(errs, "return_condition_id", body.ReturnConditionID)
	in.ReturnNotes = deref(body.ReturnNotes)

	if err := in.Validate(); err != nil {
		var valErr *workorders.ValidationError
		if errors.As(err, &valErr) {
			errs = merge(errs, organization.FieldErrors(valErr.Fields))
		}
	}
	if !validOrReport(w, errs) {
		return
	}

	ctx := r.Context()
	scope := woToolScope(ctx)
	res, err := h.store.ReturnTool(ctx, scope, actor, woID, tid, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"tool":    toWOToolJSON(res.Tool),
		"version": res.Version,
	})
}

func (h workOrderHandlers) fail(w http.ResponseWriter, r *http.Request, err error) {
	var (
		valErr  *workorders.ValidationError
		compErr *workorders.CompletionError
	)
	switch {
	case errors.Is(err, workorders.ErrNotFound),
		errors.Is(err, workorders.ErrTaskNotFound),
		errors.Is(err, workorders.ErrPartNotFound),
		errors.Is(err, workorders.ErrLaborNotFound),
		errors.Is(err, workorders.ErrPhotoNotFound),
		errors.Is(err, workorders.ErrToolNotFound):
		writeErr(w, http.StatusNotFound, "not_found")
	case errors.As(err, &compErr):
		reasons := compErr.Reasons
		if reasons == nil {
			reasons = []string{}
		}
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":   "completion_requirements_unmet",
			"reasons": reasons,
		})
	case errors.As(err, &valErr):
		validOrReport(w, organization.FieldErrors(valErr.Fields))
	case errors.Is(err, workorders.ErrValidation):
		writeErr(w, http.StatusUnprocessableEntity, "validation_failed")
	case errors.Is(err, workorders.ErrInvalidTransition):
		writeErr(w, http.StatusBadRequest, "invalid_transition")
	case errors.Is(err, workorders.ErrReasonRequired):
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "reason_required", Fields: organization.FieldErrors{"reason": "required"}})
	case errors.Is(err, workorders.ErrForbidden):
		writeErr(w, http.StatusForbidden, "forbidden")
	case errors.Is(err, workorders.ErrVersionConflict):
		writeErr(w, http.StatusConflict, "version_conflict")
	case errors.Is(err, workorders.ErrInvalidStatus):
		writeErr(w, http.StatusConflict, "invalid_status")
	case errors.Is(err, workorders.ErrToolConflict):
		writeErr(w, http.StatusConflict, "tool_reservation_conflict")
	case errors.Is(err, workorders.ErrToolAlreadyLoaned):
		writeErr(w, http.StatusConflict, "tool_already_loaned")
	case errors.Is(err, workorders.ErrInvalidToolStatus):
		writeErr(w, http.StatusConflict, "invalid_tool_status")
	case errors.Is(err, workorders.ErrTimerAlreadyRunning):
		writeErr(w, http.StatusConflict, "timer_already_running")
	case errors.Is(err, workorders.ErrTimerNotRunning):
		writeErr(w, http.StatusConflict, "timer_not_running")
	case errors.Is(err, workorders.ErrPhotoLimit):
		writeErr(w, http.StatusConflict, "photo_limit_reached")
	case errors.Is(err, workorders.ErrInvalidFailureHierarchy):
		writeErr(w, http.StatusConflict, "invalid_failure_hierarchy")
	case errors.Is(err, workorders.ErrConditionInactive):
		writeErr(w, http.StatusConflict, "condition_inactive")
	case errors.Is(err, workorders.ErrApprovalControlled):
		writeErr(w, http.StatusConflict, "approval_controlled")
	case errors.Is(err, workorders.ErrWorkRequestNotVerified):
		writeErr(w, http.StatusConflict, "work_request_not_verified")
	case errors.Is(err, workorders.ErrWorkRequestAlreadyLinked):
		writeErr(w, http.StatusConflict, "work_request_already_linked")
	case errors.Is(err, workorders.ErrWorkRequestAssetMismatch):
		writeErr(w, http.StatusConflict, "work_request_asset_mismatch")
	case errors.Is(err, workorders.ErrNoApprovalRule):
		writeErr(w, http.StatusConflict, "no_approval_rule")
	case errors.Is(err, workorders.ErrApprovalEscalated):
		writeErr(w, http.StatusConflict, "approval_escalated")
	case errors.Is(err, workorders.ErrRetroactiveApprovalRequired):
		writeErr(w, http.StatusConflict, "retroactive_approval_required")
	case errors.Is(err, workorders.ErrTemplateNotFound):
		writeErr(w, http.StatusConflict, "template_not_found")
	case errors.Is(err, workorders.ErrTemplateInactive):
		writeErr(w, http.StatusConflict, "template_inactive")
	case errors.Is(err, workorders.ErrEmployeeInactive):
		writeErr(w, http.StatusConflict, "employee_inactive")
	case errors.Is(err, workorders.ErrVendorInactive):
		writeErr(w, http.StatusConflict, "vendor_inactive")
	case errors.Is(err, workorders.ErrVendorWrongRole):
		writeErr(w, http.StatusConflict, "vendor_wrong_role")
	case errors.Is(err, approvals.ErrAlreadyPending):
		writeErr(w, http.StatusConflict, "approval_already_pending")
	case errors.Is(err, workorders.ErrBusy):
		w.Header().Set("Retry-After", "1")
		writeErr(w, http.StatusServiceUnavailable, "busy")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		writeErr(w, http.StatusServiceUnavailable, "unavailable")
	default:
		h.log.ErrorContext(r.Context(), "work order request failed",
			slog.String("method", r.Method), slog.String("path", r.URL.Path), slog.Any("error", err))
		writeErr(w, http.StatusInternalServerError, "internal")
	}
}
