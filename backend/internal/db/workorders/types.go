package workorders

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
)

// WOType classifies the kind of maintenance or repair work.
type WOType string

const (
	TypeRepair      WOType = "REPAIR"
	TypeMaintenance WOType = "MAINTENANCE"
	TypeInspection  WOType = "INSPECTION"
	TypeCalibration WOType = "CALIBRATION"
)

// Valid reports whether t is a known work order type.
func (t WOType) Valid() bool {
	switch t {
	case TypeRepair, TypeMaintenance, TypeInspection, TypeCalibration:
		return true
	default:
		return false
	}
}

// Priority is the urgency / priority level of a work order.
type Priority string

const (
	PriorityLow      Priority = "LOW"
	PriorityMedium   Priority = "MEDIUM"
	PriorityHigh     Priority = "HIGH"
	PriorityCritical Priority = "CRITICAL"
)

// Valid reports whether p is a known priority value.
func (p Priority) Valid() bool {
	switch p {
	case PriorityLow, PriorityMedium, PriorityHigh, PriorityCritical:
		return true
	default:
		return false
	}
}

func priorityRank(p Priority) int {
	switch p {
	case PriorityLow:
		return 1
	case PriorityMedium:
		return 2
	case PriorityHigh:
		return 3
	case PriorityCritical:
		return 4
	default:
		return 0
	}
}

// ExecutorType determines whether work is executed internally or by an external vendor.
type ExecutorType string

const (
	ExecutorInternal ExecutorType = "INTERNAL"
	ExecutorVendor   ExecutorType = "VENDOR"
)

// Valid reports whether e is a known executor type.
func (e ExecutorType) Valid() bool {
	return e == ExecutorInternal || e == ExecutorVendor
}

// Limits and defaults.
const (
	DefaultListLimit        = 50
	MaxListLimit            = 200
	MaxOffset               = 100000
	DefaultHoldTimeoutHours = 48
	MaxHoldTimeoutHours     = 720
	MaxEstimatedDuration    = 525600
	MaxPlanItems            = 200
	MaxToolQty              = 10000
	MaxPhotosPerWO          = 10
	MaxPhotoBytes           = 10 << 20

	maxTitleRunes           = 200
	maxDescriptionRunes     = 4000
	maxCompletionNotesRunes = 4000
	maxTaskDescRunes        = 2000
	maxNotesRunes           = 1000
	maxReasonRunes          = 1000
	maxPartCodeRunes        = 64
	maxUnitRunes            = 32
	maxRoleLabelRunes       = 120
	maxFileNameRunes        = 100
)

// PhotoPhase classifies whether a work order photo was taken before or after execution.
type PhotoPhase string

const (
	PhotoPhaseBefore PhotoPhase = "BEFORE"
	PhotoPhaseAfter  PhotoPhase = "AFTER"
)

// Valid reports whether p is a known photo phase.
func (p PhotoPhase) Valid() bool {
	return p == PhotoPhaseBefore || p == PhotoPhaseAfter
}

// PhotoStatus tracks whether a work order photo upload has been verified in storage.
type PhotoStatus string

const (
	PhotoStatusPending PhotoStatus = "PENDING"
	PhotoStatusReady   PhotoStatus = "READY"
)

// ComponentAction records whether a serialized component was installed into or removed from the target asset.
type ComponentAction string

const (
	ComponentActionInstall ComponentAction = "INSTALL"
	ComponentActionRemove  ComponentAction = "REMOVE"
)

// Valid reports whether a is a known component action.
func (a ComponentAction) Valid() bool {
	return a == ComponentActionInstall || a == ComponentActionRemove
}

// TimerAction controls the labor execution timer.
type TimerAction string

const (
	TimerActionStart TimerAction = "START"
	TimerActionPause TimerAction = "PAUSE"
)

// Valid reports whether a is a known timer action.
func (a TimerAction) Valid() bool {
	return a == TimerActionStart || a == TimerActionPause
}

// ToolStatus tracks the reservation and loan lifecycle of a tool line on a work order.
type ToolStatus string

const (
	ToolStatusPlanned   ToolStatus = "RENCANA"
	ToolStatusReserved  ToolStatus = "DIPESAN"
	ToolStatusLoaned    ToolStatus = "DIPINJAM"
	ToolStatusReturned  ToolStatus = "DIKEMBALIKAN"
	ToolStatusCancelled ToolStatus = "DIBATALKAN"
)

// Valid reports whether s is a known tool status.
func (s ToolStatus) Valid() bool {
	switch s {
	case ToolStatusPlanned, ToolStatusReserved, ToolStatusLoaned, ToolStatusReturned, ToolStatusCancelled:
		return true
	default:
		return false
	}
}

var allowedPhotoContentTypes = map[string][]string{
	"image/jpeg": {".jpg", ".jpeg"},
	"image/png":  {".png"},
	"image/webp": {".webp"},
}

var (
	moneyRE = regexp.MustCompile(`^[0-9]{1,16}(\.[0-9]{1,2})?$`)
	qtyRE   = regexp.MustCompile(`^[0-9]{1,11}(\.[0-9]{1,3})?$`)
)

// Data names the scope columns on work_orders for authz.Filter.
func Data(alias string) authz.DataType {
	return authz.DataType{
		Companies:  []string{alias + ".company_id"},
		Sites:      []string{alias + ".site_id"},
		Department: alias + ".department_id",
		Owner:      "(" + alias + ".assigned_employee_id = {me} OR EXISTS (SELECT 1 FROM public.wo_labor wl WHERE wl.tenant_id = " + alias + ".tenant_id AND wl.work_order_id = " + alias + ".id AND wl.employee_id = {me}))",
	}
}

// WorkOrder is the header record of a work order.
type WorkOrder struct {
	ID                        uuid.UUID
	WONo                      string
	WorkRequestID             *uuid.UUID
	JobTemplateID             *uuid.UUID
	JobTemplateCode           string
	JobTemplateName           string
	AssetID                   uuid.UUID
	AssetCode                 string
	AssetName                 string
	CompanyID                 uuid.UUID
	SiteID                    uuid.UUID
	SiteName                  string
	DepartmentID              *uuid.UUID
	DepartmentName            string
	Title                     string
	Description               string
	WOType                    WOType
	Priority                  Priority
	IsEmergency               bool
	EmergencyReason           string
	RetroactiveApprovalStatus *RetroactiveStatus
	RetroactiveSubmittedAt    *time.Time
	RetroactiveApprovedAt     *time.Time
	Status                    Status
	ExecutorType              ExecutorType
	AssignedEmployeeID        *uuid.UUID
	AssignedEmployeeName      string
	VendorID                  *uuid.UUID
	VendorName                string
	ScheduledStart            *time.Time
	ScheduledEnd              *time.Time
	EstimatedDurationMinutes  int32
	EstimatedCost             string
	ApprovedEstimatedCost     *string
	ApprovedPlanHash          *string
	CurrentApprovalRequestID  *uuid.UUID
	HoldReason                string
	HoldTimeoutHours          int32
	HoldDueAt                 *time.Time
	HoldEscalatedAt           *time.Time
	HoldSeq                   int32
	FailureSymptomID          *uuid.UUID
	FailureSymptomCode        string
	FailureSymptomName        string
	FailureCauseID            *uuid.UUID
	FailureCauseCode          string
	FailureCauseName          string
	FailureActionID           *uuid.UUID
	FailureActionCode         string
	FailureActionName         string
	PostWorkConditionID       *uuid.UUID
	PostWorkConditionCode     string
	PostWorkConditionName     string
	CompletionNotes           string
	StartedAt                 *time.Time
	CompletedAt               *time.Time
	CreatedBy                 uuid.UUID
	CreatedByName             string
	Version                   int32
	CreatedAt                 time.Time
	UpdatedAt                 time.Time
}

// Task is one checklist item in a work order plan.
type Task struct {
	ID          uuid.UUID
	WorkOrderID uuid.UUID
	Seq         int32
	Title       string
	Description string
	IsCompleted bool
	CompletedBy *uuid.UUID
	CompletedAt *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Part is one planned or actual spare part / material line on a work order.
type Part struct {
	ID                     uuid.UUID
	WorkOrderID            uuid.UUID
	PartName               string
	PartCode               string
	StockItemID            *uuid.UUID
	AssetComponentID       *uuid.UUID
	PlannedQty             string
	ActualQty              string
	Unit                   string
	UnitCost               string
	ComponentAction        *string
	ComponentEventRecorded bool
	Notes                  string
	CreatedAt              time.Time
	UpdatedAt              time.Time
}

// Tool is one planned, reserved, or loaned tool or equipment line on a work order.
type Tool struct {
	ID                  uuid.UUID
	WorkOrderID         uuid.UUID
	ToolName            string
	ToolAssetID         *uuid.UUID
	ToolAssetCode       string
	ToolAssetName       string
	PlannedQty          int32
	Status              ToolStatus
	ReservedFrom        *time.Time
	ReservedUntil       *time.Time
	BorrowerEmployeeID  *uuid.UUID
	BorrowerName        string
	CheckedOutAt        *time.Time
	CheckedOutBy        *uuid.UUID
	ReturnedAt          *time.Time
	ReturnedBy          *uuid.UUID
	ReturnConditionID   *uuid.UUID
	ReturnConditionName string
	ReturnNotes         string
	Notes               string
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

// Labor is one planned or actual labor allocation line on a work order.
type Labor struct {
	ID             uuid.UUID
	WorkOrderID    uuid.UUID
	EmployeeID     *uuid.UUID
	EmployeeName   string
	RoleLabel      string
	PlannedMinutes int32
	ActualMinutes  int32
	TimerStartedAt *time.Time
	HourlyRate     string
	Notes          string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// Photo is a before/after evidence image attached to a work order.
type Photo struct {
	ID          uuid.UUID
	WorkOrderID uuid.UUID
	Phase       PhotoPhase
	FileName    string
	ContentType string
	SizeBytes   int64
	Status      PhotoStatus
	UploadedBy  uuid.UUID
	CreatedAt   time.Time
}

// StatusHistory is one immutable status transition entry.
type StatusHistory struct {
	ID          uuid.UUID
	WorkOrderID uuid.UUID
	FromStatus  *Status
	ToStatus    Status
	ActorUserID *uuid.UUID
	ActorName   string
	Reason      string
	CreatedAt   time.Time
}

// WorkOrderDetail is a work order with its full plan, execution photos, and status history.
type WorkOrderDetail struct {
	WorkOrder
	Tasks         []Task
	Parts         []Part
	Tools         []Tool
	Labor         []Labor
	Photos        []Photo
	StatusHistory []StatusHistory
}

// ListFilter narrows WorkOrder listing queries.
type ListFilter struct {
	Status                    Status
	WOType                    WOType
	Priority                  Priority
	ExecutorType              ExecutorType
	AssetID                   uuid.UUID
	SiteID                    uuid.UUID
	WorkRequestID             uuid.UUID
	AssignedEmployeeID        uuid.UUID
	VendorID                  uuid.UUID
	IsEmergency               *bool
	RetroactiveApprovalStatus RetroactiveStatus
	Query                     string
	Limit                     int
	Offset                    int
}

// EmergencyReportFilter narrows emergency work order audit report queries.
type EmergencyReportFilter struct {
	SiteID                    uuid.UUID
	From                      *time.Time
	To                        *time.Time
	RetroactiveApprovalStatus RetroactiveStatus
	Limit                     int
	Offset                    int
}

// EmergencyReportSummary aggregates emergency work order counts and ratio across the scoped set.
type EmergencyReportSummary struct {
	TotalEmergency      int
	TotalAllWO          int
	EmergencyRatioPct   float64
	RequiredRetroactive int
	PendingRetroactive  int
	ApprovedRetroactive int
	RejectedRetroactive int
}

// EmergencySiteSummary aggregates emergency work order counts and ratio for a single site.
type EmergencySiteSummary struct {
	SiteID              uuid.UUID
	SiteName            string
	EmergencyCount      int
	TotalWOCount        int
	EmergencyRatioPct   float64
	RequiredRetroactive int
	PendingRetroactive  int
	ApprovedRetroactive int
	RejectedRetroactive int
}

// EmergencyReport is the emergency work order audit report.
type EmergencyReport struct {
	Summary EmergencyReportSummary
	BySite  []EmergencySiteSummary
	Items   []WorkOrder
	Total   int
}

// ListResult is a paginated slice of work orders and the total matching count.
type ListResult struct {
	Items []WorkOrder
	Total int
}

// TaskInput is one checklist item when creating or updating a work plan.
type TaskInput struct {
	Seq         int32
	Title       string
	Description string
}

// PartInput is one planned part line when creating or updating a work plan.
type PartInput struct {
	PartName         string
	PartCode         string
	StockItemID      *uuid.UUID
	AssetComponentID *uuid.UUID
	PlannedQty       string
	Unit             string
	UnitCost         string
	Notes            string
}

// ToolInput is one planned tool line when creating or updating a work plan.
type ToolInput struct {
	ToolName    string
	ToolAssetID *uuid.UUID
	PlannedQty  int32
	Notes       string
}

// LaborInput is one planned labor line when creating or updating a work plan.
type LaborInput struct {
	EmployeeID     *uuid.UUID
	RoleLabel      string
	PlannedMinutes int32
	HourlyRate     string
	Notes          string
}

// CreateInput holds fields for creating a new work order (DRAFT for normal, DIKERJAKAN for emergency).
type CreateInput struct {
	WorkRequestID            *uuid.UUID
	JobTemplateID            *uuid.UUID
	AssetID                  uuid.UUID
	Title                    string
	Description              string
	WOType                   WOType
	Priority                 Priority
	IsEmergency              bool
	EmergencyReason          string
	ExecutorType             ExecutorType
	AssignedEmployeeID       *uuid.UUID
	VendorID                 *uuid.UUID
	ScheduledStart           *time.Time
	ScheduledEnd             *time.Time
	EstimatedDurationMinutes int32
	EstimatedCost            string
	HoldTimeoutHours         int32
	Tasks                    []TaskInput
	Parts                    []PartInput
	Tools                    []ToolInput
	Labor                    []LaborInput
}

// UpdatePlanInput holds fields for updating a work order header and plan items.
type UpdatePlanInput struct {
	Version                  int32
	Title                    string
	Description              string
	WOType                   WOType
	Priority                 Priority
	IsEmergency              bool
	ExecutorType             ExecutorType
	AssignedEmployeeID       *uuid.UUID
	VendorID                 *uuid.UUID
	ScheduledStart           *time.Time
	ScheduledEnd             *time.Time
	EstimatedDurationMinutes int32
	EstimatedCost            string
	HoldTimeoutHours         int32
	Tasks                    []TaskInput
	Parts                    []PartInput
	Tools                    []ToolInput
	Labor                    []LaborInput
}

// UpdatePlanResult reports the updated work order and whether a material change triggered re-approval.
type UpdatePlanResult struct {
	WorkOrder           WorkOrderDetail
	ReapprovalTriggered bool
}

// TransitionInput requests a lifecycle transition on a work order.
type TransitionInput struct {
	Version          int32
	ToStatus         Status
	Reason           string
	ScheduledStart   *time.Time
	ScheduledEnd     *time.Time
	HoldTimeoutHours int32
}

// Validate normalizes and validates CreateInput.
func (in *CreateInput) Validate() error {
	return in.validateCreate(false)
}

// ValidateBeforeTemplate validates CreateInput before a job template is applied.
// It allows template-defaulted fields (wo_type, priority, estimated_cost) to be
// omitted without mutating empty defaults or running cost reconciliation yet.
func (in *CreateInput) ValidateBeforeTemplate() error {
	return in.validateCreate(true)
}

func (in *CreateInput) validateCreate(allowTemplateDefaults bool) error {
	fields := map[string]string{}

	if in.AssetID == uuid.Nil {
		fields["asset_id"] = "required"
	}
	if in.WorkRequestID != nil && *in.WorkRequestID == uuid.Nil {
		fields["work_request_id"] = "invalid"
	}
	if in.JobTemplateID != nil && *in.JobTemplateID == uuid.Nil {
		fields["job_template_id"] = "invalid"
	}

	in.EmergencyReason = strings.TrimSpace(in.EmergencyReason)
	if in.IsEmergency {
		switch {
		case in.EmergencyReason == "":
			fields["emergency_reason"] = "required"
		case !isValidText(in.EmergencyReason, true):
			fields["emergency_reason"] = "invalid_characters"
		case utf8.RuneCountInString(in.EmergencyReason) > maxReasonRunes:
			fields["emergency_reason"] = "too_long"
		}
	} else if in.EmergencyReason != "" {
		fields["emergency_reason"] = "forbidden_for_normal"
	}

	costProvided := strings.TrimSpace(in.EstimatedCost) != ""
	validateHeaderFields(
		fields,
		&in.Title, &in.Description, &in.WOType, &in.Priority,
		&in.ExecutorType, in.AssignedEmployeeID, in.VendorID,
		in.ScheduledStart, in.ScheduledEnd,
		in.EstimatedDurationMinutes, &in.EstimatedCost, &in.HoldTimeoutHours,
		!allowTemplateDefaults, allowTemplateDefaults,
	)
	validatePlanItems(fields, in.Tasks, in.Parts, in.Tools, in.Labor)
	if !allowTemplateDefaults {
		reconcileEstimatedCost(fields, &in.EstimatedCost, costProvided, in.Parts, in.Labor)
	}

	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	return nil
}

// Validate normalizes and validates UpdatePlanInput.
func (in *UpdatePlanInput) Validate() error {
	fields := map[string]string{}

	if in.Version < 1 {
		fields["version"] = "invalid"
	}

	costProvided := strings.TrimSpace(in.EstimatedCost) != ""
	validateHeaderFields(
		fields,
		&in.Title, &in.Description, &in.WOType, &in.Priority,
		&in.ExecutorType, in.AssignedEmployeeID, in.VendorID,
		in.ScheduledStart, in.ScheduledEnd,
		in.EstimatedDurationMinutes, &in.EstimatedCost, &in.HoldTimeoutHours, false, false,
	)
	validatePlanItems(fields, in.Tasks, in.Parts, in.Tools, in.Labor)
	reconcileEstimatedCost(fields, &in.EstimatedCost, costProvided, in.Parts, in.Labor)

	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	return nil
}

// Validate normalizes and validates TransitionInput.
func (in *TransitionInput) Validate() error {
	fields := map[string]string{}

	if in.Version < 1 {
		fields["version"] = "invalid"
	}
	if !in.ToStatus.Valid() {
		fields["to_status"] = "invalid"
	}

	in.Reason = strings.TrimSpace(in.Reason)
	if in.Reason != "" {
		switch {
		case !isValidText(in.Reason, true):
			fields["reason"] = "invalid_characters"
		case utf8.RuneCountInString(in.Reason) > maxReasonRunes:
			fields["reason"] = "too_long"
		}
	}

	if in.ScheduledStart != nil && in.ScheduledEnd != nil && in.ScheduledEnd.Before(*in.ScheduledStart) {
		fields["scheduled_end"] = "before_start"
	}
	if in.HoldTimeoutHours < 0 || in.HoldTimeoutHours > MaxHoldTimeoutHours {
		fields["hold_timeout_hours"] = "out_of_range"
	}

	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	return nil
}

func validateHeaderFields(
	fields map[string]string,
	title *string,
	description *string,
	woType *WOType,
	priority *Priority,
	executorType *ExecutorType,
	assignedEmployeeID *uuid.UUID,
	vendorID *uuid.UUID,
	scheduledStart *time.Time,
	scheduledEnd *time.Time,
	estimatedDuration int32,
	estimatedCost *string,
	holdTimeoutHours *int32,
	defaultHoldTimeout bool,
	allowTemplateDefaults bool,
) {
	*title = strings.TrimSpace(*title)
	switch {
	case *title == "":
		fields["title"] = "required"
	case !isValidText(*title, false):
		fields["title"] = "invalid_characters"
	case utf8.RuneCountInString(*title) > maxTitleRunes:
		fields["title"] = "too_long"
	}

	*description = strings.TrimSpace(*description)
	if *description != "" {
		switch {
		case !isValidText(*description, true):
			fields["description"] = "invalid_characters"
		case utf8.RuneCountInString(*description) > maxDescriptionRunes:
			fields["description"] = "too_long"
		}
	}

	if allowTemplateDefaults {
		if *woType != "" && !woType.Valid() {
			fields["wo_type"] = "invalid"
		}
	} else if !woType.Valid() {
		fields["wo_type"] = "invalid"
	}

	if *priority == "" {
		if !allowTemplateDefaults {
			*priority = PriorityMedium
		}
	} else if !priority.Valid() {
		fields["priority"] = "invalid"
	}

	effectiveExec := *executorType
	if effectiveExec == "" {
		effectiveExec = ExecutorInternal
		if !allowTemplateDefaults {
			*executorType = ExecutorInternal
		}
	} else if !effectiveExec.Valid() {
		fields["executor_type"] = "invalid"
	}

	if assignedEmployeeID != nil && *assignedEmployeeID == uuid.Nil {
		fields["assigned_employee_id"] = "invalid"
	}
	if vendorID != nil && *vendorID == uuid.Nil {
		fields["vendor_id"] = "invalid"
	}
	if effectiveExec == ExecutorInternal && vendorID != nil {
		fields["vendor_id"] = "forbidden_for_internal"
	}
	if effectiveExec == ExecutorVendor && assignedEmployeeID != nil {
		fields["assigned_employee_id"] = "forbidden_for_vendor"
	}

	if scheduledStart != nil && scheduledEnd != nil && scheduledEnd.Before(*scheduledStart) {
		fields["scheduled_end"] = "before_start"
	}

	if estimatedDuration < 0 || estimatedDuration > MaxEstimatedDuration {
		fields["estimated_duration_minutes"] = "out_of_range"
	}

	trimmedCost := strings.TrimSpace(*estimatedCost)
	if trimmedCost == "" {
		if !allowTemplateDefaults {
			*estimatedCost = "0.00"
		}
	} else if _, norm, ok := parseMoney(trimmedCost); !ok {
		fields["estimated_cost"] = "invalid"
	} else {
		*estimatedCost = norm
	}

	if *holdTimeoutHours == 0 && defaultHoldTimeout {
		*holdTimeoutHours = DefaultHoldTimeoutHours
	} else if *holdTimeoutHours < 0 || *holdTimeoutHours > MaxHoldTimeoutHours {
		fields["hold_timeout_hours"] = "out_of_range"
	}
}

func validatePlanItems(
	fields map[string]string,
	tasks []TaskInput,
	parts []PartInput,
	tools []ToolInput,
	labor []LaborInput,
) {
	if len(tasks) > MaxPlanItems {
		fields["tasks"] = "too_many"
	} else {
		seenSeq := make(map[int32]bool, len(tasks))
		for i := range tasks {
			if tasks[i].Seq == 0 {
				tasks[i].Seq = int32(i + 1) //nolint:gosec // bounded by MaxPlanItems (200)
			}
			if tasks[i].Seq < 1 {
				fields[fmt.Sprintf("tasks[%d].seq", i)] = "invalid"
			} else if seenSeq[tasks[i].Seq] {
				fields[fmt.Sprintf("tasks[%d].seq", i)] = "duplicate"
			} else {
				seenSeq[tasks[i].Seq] = true
			}

			tasks[i].Title = strings.TrimSpace(tasks[i].Title)
			switch {
			case tasks[i].Title == "":
				fields[fmt.Sprintf("tasks[%d].title", i)] = "required"
			case !isValidText(tasks[i].Title, false):
				fields[fmt.Sprintf("tasks[%d].title", i)] = "invalid_characters"
			case utf8.RuneCountInString(tasks[i].Title) > maxTitleRunes:
				fields[fmt.Sprintf("tasks[%d].title", i)] = "too_long"
			}

			tasks[i].Description = strings.TrimSpace(tasks[i].Description)
			if tasks[i].Description != "" {
				switch {
				case !isValidText(tasks[i].Description, true):
					fields[fmt.Sprintf("tasks[%d].description", i)] = "invalid_characters"
				case utf8.RuneCountInString(tasks[i].Description) > maxTaskDescRunes:
					fields[fmt.Sprintf("tasks[%d].description", i)] = "too_long"
				}
			}
		}
	}

	if len(parts) > MaxPlanItems {
		fields["parts"] = "too_many"
	} else {
		for i := range parts {
			parts[i].PartName = strings.TrimSpace(parts[i].PartName)
			switch {
			case parts[i].PartName == "":
				fields[fmt.Sprintf("parts[%d].part_name", i)] = "required"
			case !isValidText(parts[i].PartName, false):
				fields[fmt.Sprintf("parts[%d].part_name", i)] = "invalid_characters"
			case utf8.RuneCountInString(parts[i].PartName) > maxTitleRunes:
				fields[fmt.Sprintf("parts[%d].part_name", i)] = "too_long"
			}

			parts[i].PartCode = strings.TrimSpace(parts[i].PartCode)
			if parts[i].PartCode != "" {
				switch {
				case !isValidText(parts[i].PartCode, false):
					fields[fmt.Sprintf("parts[%d].part_code", i)] = "invalid_characters"
				case utf8.RuneCountInString(parts[i].PartCode) > maxPartCodeRunes:
					fields[fmt.Sprintf("parts[%d].part_code", i)] = "too_long"
				}
			}

			if parts[i].StockItemID != nil && *parts[i].StockItemID == uuid.Nil {
				fields[fmt.Sprintf("parts[%d].stock_item_id", i)] = "invalid"
			}
			if parts[i].AssetComponentID != nil && *parts[i].AssetComponentID == uuid.Nil {
				fields[fmt.Sprintf("parts[%d].asset_component_id", i)] = "invalid"
			}

			if _, normQty, ok := parseQty(parts[i].PlannedQty); !ok {
				fields[fmt.Sprintf("parts[%d].planned_qty", i)] = "invalid"
			} else {
				parts[i].PlannedQty = normQty
			}

			parts[i].Unit = strings.TrimSpace(parts[i].Unit)
			if parts[i].Unit == "" {
				parts[i].Unit = "pcs"
			} else if !isValidText(parts[i].Unit, false) {
				fields[fmt.Sprintf("parts[%d].unit", i)] = "invalid_characters"
			} else if utf8.RuneCountInString(parts[i].Unit) > maxUnitRunes {
				fields[fmt.Sprintf("parts[%d].unit", i)] = "too_long"
			}

			costStr := strings.TrimSpace(parts[i].UnitCost)
			if costStr == "" {
				parts[i].UnitCost = "0.00"
			} else if _, normCost, ok := parseMoney(costStr); !ok {
				fields[fmt.Sprintf("parts[%d].unit_cost", i)] = "invalid"
			} else {
				parts[i].UnitCost = normCost
			}

			parts[i].Notes = strings.TrimSpace(parts[i].Notes)
			if parts[i].Notes != "" {
				switch {
				case !isValidText(parts[i].Notes, true):
					fields[fmt.Sprintf("parts[%d].notes", i)] = "invalid_characters"
				case utf8.RuneCountInString(parts[i].Notes) > maxNotesRunes:
					fields[fmt.Sprintf("parts[%d].notes", i)] = "too_long"
				}
			}
		}
	}

	if len(tools) > MaxPlanItems {
		fields["tools"] = "too_many"
	} else {
		for i := range tools {
			tools[i].ToolName = strings.TrimSpace(tools[i].ToolName)
			switch {
			case tools[i].ToolName == "":
				fields[fmt.Sprintf("tools[%d].tool_name", i)] = "required"
			case !isValidText(tools[i].ToolName, false):
				fields[fmt.Sprintf("tools[%d].tool_name", i)] = "invalid_characters"
			case utf8.RuneCountInString(tools[i].ToolName) > maxTitleRunes:
				fields[fmt.Sprintf("tools[%d].tool_name", i)] = "too_long"
			}

			if tools[i].ToolAssetID != nil && *tools[i].ToolAssetID == uuid.Nil {
				fields[fmt.Sprintf("tools[%d].tool_asset_id", i)] = "invalid"
			}
			if tools[i].PlannedQty == 0 {
				tools[i].PlannedQty = 1
			}
			switch {
			case tools[i].PlannedQty < 1:
				fields[fmt.Sprintf("tools[%d].planned_qty", i)] = "invalid"
			case tools[i].PlannedQty > MaxToolQty:
				fields[fmt.Sprintf("tools[%d].planned_qty", i)] = "out_of_range"
			}

			tools[i].Notes = strings.TrimSpace(tools[i].Notes)
			if tools[i].Notes != "" {
				switch {
				case !isValidText(tools[i].Notes, true):
					fields[fmt.Sprintf("tools[%d].notes", i)] = "invalid_characters"
				case utf8.RuneCountInString(tools[i].Notes) > maxNotesRunes:
					fields[fmt.Sprintf("tools[%d].notes", i)] = "too_long"
				}
			}
		}
	}

	if len(labor) > MaxPlanItems {
		fields["labor"] = "too_many"
	} else {
		for i := range labor {
			if labor[i].EmployeeID != nil && *labor[i].EmployeeID == uuid.Nil {
				fields[fmt.Sprintf("labor[%d].employee_id", i)] = "invalid"
			}

			labor[i].RoleLabel = strings.TrimSpace(labor[i].RoleLabel)
			if labor[i].RoleLabel != "" {
				switch {
				case !isValidText(labor[i].RoleLabel, false):
					fields[fmt.Sprintf("labor[%d].role_label", i)] = "invalid_characters"
				case utf8.RuneCountInString(labor[i].RoleLabel) > maxRoleLabelRunes:
					fields[fmt.Sprintf("labor[%d].role_label", i)] = "too_long"
				}
			}
			switch {
			case labor[i].PlannedMinutes < 0:
				fields[fmt.Sprintf("labor[%d].planned_minutes", i)] = "invalid"
			case labor[i].PlannedMinutes > MaxEstimatedDuration:
				fields[fmt.Sprintf("labor[%d].planned_minutes", i)] = "out_of_range"
			}

			rateStr := strings.TrimSpace(labor[i].HourlyRate)
			if rateStr == "" {
				labor[i].HourlyRate = "0.00"
			} else if _, normRate, ok := parseMoney(rateStr); !ok {
				fields[fmt.Sprintf("labor[%d].hourly_rate", i)] = "invalid"
			} else {
				labor[i].HourlyRate = normRate
			}

			labor[i].Notes = strings.TrimSpace(labor[i].Notes)
			if labor[i].Notes != "" {
				switch {
				case !isValidText(labor[i].Notes, true):
					fields[fmt.Sprintf("labor[%d].notes", i)] = "invalid_characters"
				case utf8.RuneCountInString(labor[i].Notes) > maxNotesRunes:
					fields[fmt.Sprintf("labor[%d].notes", i)] = "too_long"
				}
			}
		}
	}
}

func computePlanTotalCost(parts []PartInput, labor []LaborInput) *big.Rat {
	total := new(big.Rat)
	for _, p := range parts {
		qty, _, okQ := parseQty(p.PlannedQty)
		cost, _, okC := parseMoney(p.UnitCost)
		if okQ && okC {
			total.Add(total, new(big.Rat).Mul(qty, cost))
		}
	}
	sixty := big.NewRat(60, 1)
	for _, l := range labor {
		if l.PlannedMinutes < 0 || l.PlannedMinutes > MaxEstimatedDuration {
			continue
		}
		rate, _, okR := parseMoney(l.HourlyRate)
		if okR {
			line := new(big.Rat).Mul(big.NewRat(int64(l.PlannedMinutes), 1), rate)
			line.Quo(line, sixty)
			total.Add(total, line)
		}
	}
	return total
}

func reconcileEstimatedCost(fields map[string]string, estimatedCost *string, costProvided bool, parts []PartInput, labor []LaborInput) {
	if _, hasErr := fields["estimated_cost"]; hasErr {
		return
	}
	if len(parts) > MaxPlanItems || len(labor) > MaxPlanItems {
		return
	}
	planTotal := computePlanTotalCost(parts, labor)
	planTotalStr := planTotal.FloatString(2)
	if !costProvided {
		*estimatedCost = planTotalStr
		return
	}
	providedRat := parseRatOrZero(*estimatedCost)
	planTotalRounded := parseRatOrZero(planTotalStr)
	if providedRat.Cmp(planTotalRounded) < 0 {
		fields["estimated_cost"] = "below_plan_total"
	}
}

// parseMoney parses a non-negative decimal with up to 2 fractional digits into an exact *big.Rat.
func parseMoney(s string) (*big.Rat, string, bool) {
	s = strings.TrimSpace(s)
	if !moneyRE.MatchString(s) {
		return nil, "", false
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok || r.Sign() < 0 {
		return nil, "", false
	}
	return r, r.FloatString(2), true
}

// parseQty parses a strictly positive decimal with up to 3 fractional digits into an exact *big.Rat.
func parseQty(s string) (*big.Rat, string, bool) {
	s = strings.TrimSpace(s)
	if !qtyRE.MatchString(s) {
		return nil, "", false
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok || r.Sign() <= 0 {
		return nil, "", false
	}
	return r, r.FloatString(3), true
}

// parseNonNegativeQty parses a non-negative decimal with up to 3 fractional digits into an exact *big.Rat.
func parseNonNegativeQty(s string) (*big.Rat, string, bool) {
	s = strings.TrimSpace(s)
	if !qtyRE.MatchString(s) {
		return nil, "", false
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok || r.Sign() < 0 {
		return nil, "", false
	}
	return r, r.FloatString(3), true
}

func parseRatOrZero(s string) *big.Rat {
	r, ok := new(big.Rat).SetString(strings.TrimSpace(s))
	if !ok {
		return new(big.Rat)
	}
	return r
}

func uuidPtrEqual(a, b *uuid.UUID) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

// IsMaterialChange reports whether editing a work order plan after approval introduces
// a material scope, cost, executor, priority, task, part, tool, or labor change requiring re-approval.
func IsMaterialChange(before, after WorkOrderDetail) bool {
	baselineCost := before.EstimatedCost
	if before.ApprovedEstimatedCost != nil {
		baselineCost = *before.ApprovedEstimatedCost
	}
	if parseRatOrZero(after.EstimatedCost).Cmp(parseRatOrZero(baselineCost)) > 0 {
		return true
	}

	if after.WOType != before.WOType {
		return true
	}
	if after.IsEmergency != before.IsEmergency {
		return true
	}
	if after.EstimatedDurationMinutes > before.EstimatedDurationMinutes {
		return true
	}
	if priorityRank(after.Priority) > priorityRank(before.Priority) {
		return true
	}

	if after.ExecutorType != before.ExecutorType ||
		!uuidPtrEqual(after.VendorID, before.VendorID) ||
		!uuidPtrEqual(after.AssignedEmployeeID, before.AssignedEmployeeID) {
		return true
	}

	if tasksChanged(before.Tasks, after.Tasks) {
		return true
	}
	if partsIncreased(before.Parts, after.Parts) {
		return true
	}
	if toolsIncreased(before.Tools, after.Tools) {
		return true
	}
	if laborIncreased(before.Labor, after.Labor) {
		return true
	}
	return false
}

func tasksChanged(before, after []Task) bool {
	beforeBySeq := make(map[int32]Task, len(before))
	for _, t := range before {
		beforeBySeq[t.Seq] = t
	}
	for _, t := range after {
		prev, ok := beforeBySeq[t.Seq]
		if !ok {
			return true
		}
		if strings.TrimSpace(t.Title) != strings.TrimSpace(prev.Title) ||
			strings.TrimSpace(t.Description) != strings.TrimSpace(prev.Description) {
			return true
		}
	}
	return false
}

type partAgg struct {
	qty     *big.Rat
	maxCost *big.Rat
}

func partKey(p Part) string {
	var stock, comp string
	if p.StockItemID != nil {
		stock = p.StockItemID.String()
	}
	if p.AssetComponentID != nil {
		comp = p.AssetComponentID.String()
	}
	return strings.Join([]string{
		stock,
		comp,
		strings.ToLower(strings.TrimSpace(p.PartCode)),
		strings.ToLower(strings.TrimSpace(p.PartName)),
		strings.ToLower(strings.TrimSpace(p.Unit)),
	}, "\x00")
}

func partsIncreased(before, after []Part) bool {
	beforeMap := make(map[string]*partAgg, len(before))
	beforeTotalCost := new(big.Rat)
	for _, p := range before {
		k := partKey(p)
		qty := parseRatOrZero(p.PlannedQty)
		cost := parseRatOrZero(p.UnitCost)
		beforeTotalCost.Add(beforeTotalCost, new(big.Rat).Mul(qty, cost))
		agg, ok := beforeMap[k]
		if !ok {
			beforeMap[k] = &partAgg{qty: qty, maxCost: cost}
			continue
		}
		agg.qty.Add(agg.qty, qty)
		if cost.Cmp(agg.maxCost) > 0 {
			agg.maxCost = cost
		}
	}

	afterMap := make(map[string]*partAgg, len(after))
	afterTotalCost := new(big.Rat)
	for _, p := range after {
		k := partKey(p)
		qty := parseRatOrZero(p.PlannedQty)
		cost := parseRatOrZero(p.UnitCost)
		afterTotalCost.Add(afterTotalCost, new(big.Rat).Mul(qty, cost))
		agg, ok := afterMap[k]
		if !ok {
			afterMap[k] = &partAgg{qty: qty, maxCost: cost}
			continue
		}
		agg.qty.Add(agg.qty, qty)
		if cost.Cmp(agg.maxCost) > 0 {
			agg.maxCost = cost
		}
	}

	if afterTotalCost.Cmp(beforeTotalCost) > 0 {
		return true
	}
	for k, a := range afterMap {
		b, ok := beforeMap[k]
		if !ok {
			return true
		}
		if a.qty.Cmp(b.qty) > 0 || a.maxCost.Cmp(b.maxCost) > 0 {
			return true
		}
	}
	return false
}

func toolKey(t Tool) string {
	if t.ToolAssetID != nil {
		return "asset:" + t.ToolAssetID.String()
	}
	return "name:" + strings.ToLower(strings.TrimSpace(t.ToolName))
}

func toolsIncreased(before, after []Tool) bool {
	beforeMap := make(map[string]int64, len(before))
	for _, t := range before {
		beforeMap[toolKey(t)] += int64(t.PlannedQty)
	}
	afterMap := make(map[string]int64, len(after))
	for _, t := range after {
		afterMap[toolKey(t)] += int64(t.PlannedQty)
	}
	for k, qty := range afterMap {
		prev, ok := beforeMap[k]
		if !ok || qty > prev {
			return true
		}
	}
	return false
}

type laborAgg struct {
	minutes int64
	maxRate *big.Rat
}

func laborKey(l Labor) string {
	emp := ""
	if l.EmployeeID != nil {
		emp = l.EmployeeID.String()
	}
	return emp + "\x00" + strings.ToLower(strings.TrimSpace(l.RoleLabel))
}

func laborIncreased(before, after []Labor) bool {
	sixty := big.NewRat(60, 1)
	var beforeMin, afterMin int64
	beforeCost := new(big.Rat)
	afterCost := new(big.Rat)
	beforeMap := make(map[string]*laborAgg, len(before))
	afterMap := make(map[string]*laborAgg, len(after))

	for _, l := range before {
		beforeMin += int64(l.PlannedMinutes)
		mins := big.NewRat(int64(l.PlannedMinutes), 1)
		rate := parseRatOrZero(l.HourlyRate)
		lineCost := new(big.Rat).Mul(mins, rate)
		lineCost.Quo(lineCost, sixty)
		beforeCost.Add(beforeCost, lineCost)

		k := laborKey(l)
		agg, ok := beforeMap[k]
		if !ok {
			beforeMap[k] = &laborAgg{minutes: int64(l.PlannedMinutes), maxRate: rate}
			continue
		}
		agg.minutes += int64(l.PlannedMinutes)
		if rate.Cmp(agg.maxRate) > 0 {
			agg.maxRate = rate
		}
	}
	for _, l := range after {
		afterMin += int64(l.PlannedMinutes)
		mins := big.NewRat(int64(l.PlannedMinutes), 1)
		rate := parseRatOrZero(l.HourlyRate)
		lineCost := new(big.Rat).Mul(mins, rate)
		lineCost.Quo(lineCost, sixty)
		afterCost.Add(afterCost, lineCost)

		k := laborKey(l)
		agg, ok := afterMap[k]
		if !ok {
			afterMap[k] = &laborAgg{minutes: int64(l.PlannedMinutes), maxRate: rate}
			continue
		}
		agg.minutes += int64(l.PlannedMinutes)
		if rate.Cmp(agg.maxRate) > 0 {
			agg.maxRate = rate
		}
	}
	if afterMin > beforeMin || afterCost.Cmp(beforeCost) > 0 {
		return true
	}
	for k, a := range afterMap {
		b, ok := beforeMap[k]
		if !ok {
			return true
		}
		if a.minutes > b.minutes || a.maxRate.Cmp(b.maxRate) > 0 {
			return true
		}
	}
	return false
}

// computePlanHash returns a deterministic SHA-256 hex digest of the approved work plan snapshot.
func computePlanHash(wo WorkOrderDetail) (string, error) {
	type partSnap struct {
		Key        string `json:"k"`
		PlannedQty string `json:"q"`
		UnitCost   string `json:"c"`
	}
	type toolSnap struct {
		Key        string `json:"k"`
		PlannedQty int32  `json:"q"`
	}
	type laborSnap struct {
		EmployeeID     string `json:"e"`
		RoleLabel      string `json:"r"`
		PlannedMinutes int32  `json:"m"`
		HourlyRate     string `json:"h"`
	}

	parts := make([]partSnap, 0, len(wo.Parts))
	for _, p := range wo.Parts {
		parts = append(parts, partSnap{
			Key:        partKey(p),
			PlannedQty: parseRatOrZero(p.PlannedQty).FloatString(3),
			UnitCost:   parseRatOrZero(p.UnitCost).FloatString(2),
		})
	}
	sort.Slice(parts, func(i, j int) bool {
		if parts[i].Key != parts[j].Key {
			return parts[i].Key < parts[j].Key
		}
		if parts[i].PlannedQty != parts[j].PlannedQty {
			return parts[i].PlannedQty < parts[j].PlannedQty
		}
		return parts[i].UnitCost < parts[j].UnitCost
	})

	tools := make([]toolSnap, 0, len(wo.Tools))
	for _, t := range wo.Tools {
		tools = append(tools, toolSnap{
			Key:        toolKey(t),
			PlannedQty: t.PlannedQty,
		})
	}
	sort.Slice(tools, func(i, j int) bool {
		if tools[i].Key != tools[j].Key {
			return tools[i].Key < tools[j].Key
		}
		return tools[i].PlannedQty < tools[j].PlannedQty
	})

	labor := make([]laborSnap, 0, len(wo.Labor))
	for _, l := range wo.Labor {
		emp := ""
		if l.EmployeeID != nil {
			emp = l.EmployeeID.String()
		}
		labor = append(labor, laborSnap{
			EmployeeID:     emp,
			RoleLabel:      strings.TrimSpace(l.RoleLabel),
			PlannedMinutes: l.PlannedMinutes,
			HourlyRate:     parseRatOrZero(l.HourlyRate).FloatString(2),
		})
	}
	sort.Slice(labor, func(i, j int) bool {
		if labor[i].EmployeeID != labor[j].EmployeeID {
			return labor[i].EmployeeID < labor[j].EmployeeID
		}
		if labor[i].RoleLabel != labor[j].RoleLabel {
			return labor[i].RoleLabel < labor[j].RoleLabel
		}
		if labor[i].PlannedMinutes != labor[j].PlannedMinutes {
			return labor[i].PlannedMinutes < labor[j].PlannedMinutes
		}
		return labor[i].HourlyRate < labor[j].HourlyRate
	})

	vendor := ""
	if wo.VendorID != nil {
		vendor = wo.VendorID.String()
	}
	payload := struct {
		Priority      Priority     `json:"priority"`
		ExecutorType  ExecutorType `json:"executor_type"`
		VendorID      string       `json:"vendor_id"`
		EstimatedCost string       `json:"estimated_cost"`
		Parts         []partSnap   `json:"parts"`
		Tools         []toolSnap   `json:"tools"`
		Labor         []laborSnap  `json:"labor"`
	}{
		Priority:      wo.Priority,
		ExecutorType:  wo.ExecutorType,
		VendorID:      vendor,
		EstimatedCost: parseRatOrZero(wo.EstimatedCost).FloatString(2),
		Parts:         parts,
		Tools:         tools,
		Labor:         labor,
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("workorders: marshal plan hash: %w", err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

func isValidText(s string, allowMultiline bool) bool {
	if !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if r == 0 {
			return false
		}
		if allowMultiline && (r == '\n' || r == '\r' || r == '\t') {
			continue
		}
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}
