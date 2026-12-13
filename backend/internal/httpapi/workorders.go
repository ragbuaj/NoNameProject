package httpapi

import (
	"context"
	"errors"
	"fmt"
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
	"github.com/ragbuaj/NoNameProject/backend/internal/db/organization"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/workorders"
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
}

var _ WorkOrders = (*workorders.Store)(nil)

// maxWorkOrderBodyBytes allows work plans with up to 200 items per section.
const maxWorkOrderBodyBytes = 256 << 10

type workOrderHandlers struct {
	store WorkOrders
	log   *slog.Logger
}

func (h workOrderHandlers) register(rs *routes) {
	read := held(authz.WORead)
	create := held(authz.WOCreate)
	transition := heldAny(authz.WOCreate, authz.WOExecute)

	rs.handle("GET /api/v1/work-orders", read, plain(h.list))
	rs.handle("GET /api/v1/work-orders/emergency-report", read, plain(h.emergencyReport))
	rs.handle("POST /api/v1/work-orders", create, h.create)
	rs.handle("GET /api/v1/work-orders/{id}", read, plain(h.get))
	rs.handle("PATCH /api/v1/work-orders/{id}", create, h.updatePlan)
	rs.handle("POST /api/v1/work-orders/{id}/submit", create, h.submit)
	rs.handle("POST /api/v1/work-orders/{id}/transition", transition, h.transition)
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
	ID               uuid.UUID  `json:"id"`
	WorkOrderID      uuid.UUID  `json:"work_order_id"`
	PartName         string     `json:"part_name"`
	PartCode         string     `json:"part_code"`
	StockItemID      *uuid.UUID `json:"stock_item_id"`
	AssetComponentID *uuid.UUID `json:"asset_component_id"`
	PlannedQty       string     `json:"planned_qty"`
	Unit             string     `json:"unit"`
	UnitCost         string     `json:"unit_cost"`
	Notes            string     `json:"notes"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

type woToolJSON struct {
	ID          uuid.UUID  `json:"id"`
	WorkOrderID uuid.UUID  `json:"work_order_id"`
	ToolName    string     `json:"tool_name"`
	ToolAssetID *uuid.UUID `json:"tool_asset_id"`
	PlannedQty  int32      `json:"planned_qty"`
	Notes       string     `json:"notes"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

type woLaborJSON struct {
	ID             uuid.UUID  `json:"id"`
	WorkOrderID    uuid.UUID  `json:"work_order_id"`
	EmployeeID     *uuid.UUID `json:"employee_id"`
	EmployeeName   string     `json:"employee_name"`
	RoleLabel      string     `json:"role_label"`
	PlannedMinutes int32      `json:"planned_minutes"`
	HourlyRate     string     `json:"hourly_rate"`
	Notes          string     `json:"notes"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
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
	StatusHistory      []woStatusHistoryJSON `json:"status_history"`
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
		tasks = append(tasks, woTaskJSON{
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
		})
	}

	parts := make([]woPartJSON, 0, len(d.Parts))
	for _, p := range d.Parts {
		parts = append(parts, woPartJSON{
			ID:               p.ID,
			WorkOrderID:      p.WorkOrderID,
			PartName:         p.PartName,
			PartCode:         p.PartCode,
			StockItemID:      p.StockItemID,
			AssetComponentID: p.AssetComponentID,
			PlannedQty:       p.PlannedQty,
			Unit:             p.Unit,
			UnitCost:         p.UnitCost,
			Notes:            p.Notes,
			CreatedAt:        p.CreatedAt,
			UpdatedAt:        p.UpdatedAt,
		})
	}

	tools := make([]woToolJSON, 0, len(d.Tools))
	for _, t := range d.Tools {
		tools = append(tools, woToolJSON{
			ID:          t.ID,
			WorkOrderID: t.WorkOrderID,
			ToolName:    t.ToolName,
			ToolAssetID: t.ToolAssetID,
			PlannedQty:  t.PlannedQty,
			Notes:       t.Notes,
			CreatedAt:   t.CreatedAt,
			UpdatedAt:   t.UpdatedAt,
		})
	}

	labor := make([]woLaborJSON, 0, len(d.Labor))
	for _, l := range d.Labor {
		labor = append(labor, woLaborJSON{
			ID:             l.ID,
			WorkOrderID:    l.WorkOrderID,
			EmployeeID:     l.EmployeeID,
			EmployeeName:   l.EmployeeName,
			RoleLabel:      l.RoleLabel,
			PlannedMinutes: l.PlannedMinutes,
			HourlyRate:     l.HourlyRate,
			Notes:          l.Notes,
			CreatedAt:      l.CreatedAt,
			UpdatedAt:      l.UpdatedAt,
		})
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

func (h workOrderHandlers) fail(w http.ResponseWriter, r *http.Request, err error) {
	var valErr *workorders.ValidationError
	switch {
	case errors.Is(err, workorders.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not_found")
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
