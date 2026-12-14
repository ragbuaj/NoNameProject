package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/organization"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/pm"
)

// MaintenanceSchedules is the store the preventive maintenance schedule HTTP
// handlers use (*pm.Store in production, a fake in unit tests).
type MaintenanceSchedules interface {
	List(ctx context.Context, scope authz.Scoped, filter pm.ListFilter) (pm.ListResult, error)
	Get(ctx context.Context, scope authz.Scoped, id uuid.UUID) (pm.Schedule, error)
	Create(ctx context.Context, scope authz.Scoped, allowCategory bool, actor uuid.UUID, in pm.CreateInput) (pm.Schedule, error)
	Update(ctx context.Context, scope authz.Scoped, allowCategory bool, actor uuid.UUID, id uuid.UUID, in pm.UpdateInput) (pm.Schedule, error)
	SetActive(ctx context.Context, scope authz.Scoped, allowCategory bool, actor uuid.UUID, id uuid.UUID, version int32, isActive bool) (pm.Schedule, error)
	Calendar(ctx context.Context, scope authz.Scoped, from, to time.Time) ([]pm.CalendarEvent, error)
	GenerateDueWorkOrders(ctx context.Context, scope *authz.Scoped, actor uuid.UUID, source pm.TriggerSource) (pm.GenerateResult, error)
}

var _ MaintenanceSchedules = (*pm.Store)(nil)

const maxCalendarSpanDays = 93

type pmHandlers struct {
	store MaintenanceSchedules
	log   *slog.Logger
}

func (h pmHandlers) register(rs *routes) {
	read := heldAny(authz.PMManage, authz.WORead)
	manage := held(authz.PMManage)

	rs.handle("GET /api/v1/maintenance-schedules", read, plain(h.list))
	rs.handle("GET /api/v1/maintenance-schedules/calendar", read, plain(h.calendar))
	rs.handle("POST /api/v1/maintenance-schedules/generate", manage, h.generate)
	rs.handle("POST /api/v1/maintenance-schedules", manage, h.create)
	rs.handle("GET /api/v1/maintenance-schedules/{id}", read, plain(h.get))
	rs.handle("PATCH /api/v1/maintenance-schedules/{id}", manage, h.update)
	rs.handle("PATCH /api/v1/maintenance-schedules/{id}/active", manage, h.setActive)
}

func pmReadScope(r *http.Request) authz.Scoped {
	g := authz.GrantsFrom(r.Context())
	return g.Filter(authz.PMManage, pm.Data("ms")).Or(g.Filter(authz.WORead, pm.Data("ms")))
}

func pmWriteScope(r *http.Request) (authz.Scoped, bool) {
	g := authz.GrantsFrom(r.Context())
	return g.Filter(authz.PMManage, pm.Data("ms")), g.HasTenantWide(authz.PMManage, authz.DataScopeAll)
}

// ------------------------------------------------------------------ JSON

type pmSummaryJSON struct {
	TotalActive    int `json:"total_active"`
	DueWithin7Days int `json:"due_within_7_days"`
	Overdue        int `json:"overdue"`
	MeterBased     int `json:"meter_based"`
}

type pmScheduleJSON struct {
	ID                   uuid.UUID        `json:"id"`
	Code                 string           `json:"code"`
	Name                 string           `json:"name"`
	Description          string           `json:"description"`
	TargetType           pm.TargetType    `json:"target_type"`
	AssetID              *uuid.UUID       `json:"asset_id"`
	AssetCode            string           `json:"asset_code"`
	AssetName            string           `json:"asset_name"`
	CategoryID           *uuid.UUID       `json:"category_id"`
	CategoryName         string           `json:"category_name"`
	SiteID               *uuid.UUID       `json:"site_id"`
	SiteName             string           `json:"site_name"`
	DepartmentID         *uuid.UUID       `json:"department_id"`
	DepartmentName       string           `json:"department_name"`
	JobTemplateID        uuid.UUID        `json:"job_template_id"`
	JobTemplateCode      string           `json:"job_template_code"`
	JobTemplateName      string           `json:"job_template_name"`
	TriggerType          pm.TriggerType   `json:"trigger_type"`
	IntervalValue        *int32           `json:"interval_value"`
	IntervalUnit         *pm.IntervalUnit `json:"interval_unit"`
	LeadDays             int32            `json:"lead_days"`
	AnchorDate           *string          `json:"anchor_date"`
	NextDueDate          *string          `json:"next_due_date"`
	LastCompletedAt      *time.Time       `json:"last_completed_at"`
	MeterID              *uuid.UUID       `json:"meter_id"`
	MeterName            string           `json:"meter_name"`
	MeterUnit            string           `json:"meter_unit"`
	MeterInterval        *string          `json:"meter_interval"`
	MeterLead            string           `json:"meter_lead"`
	LastMeterValue       *string          `json:"last_meter_value"`
	NextDueMeter         *string          `json:"next_due_meter"`
	CurrentMeterValue    *string          `json:"current_meter_value"`
	RemainingMeter       *string          `json:"remaining_meter"`
	Priority             pm.Priority      `json:"priority"`
	AssignedEmployeeID   *uuid.UUID       `json:"assigned_employee_id"`
	AssignedEmployeeName string           `json:"assigned_employee_name"`
	VendorID             *uuid.UUID       `json:"vendor_id"`
	VendorName           string           `json:"vendor_name"`
	IsActive             bool             `json:"is_active"`
	IsOverdue            bool             `json:"is_overdue"`
	IsDueSoon            bool             `json:"is_due_soon"`
	Version              int32            `json:"version"`
	CreatedBy            uuid.UUID        `json:"created_by"`
	CreatedByName        string           `json:"created_by_name"`
	CreatedAt            time.Time        `json:"created_at"`
	UpdatedAt            time.Time        `json:"updated_at"`
}

type pmCalendarEventJSON struct {
	ScheduleID      uuid.UUID      `json:"schedule_id"`
	ScheduleCode    string         `json:"schedule_code"`
	ScheduleName    string         `json:"schedule_name"`
	TargetType      pm.TargetType  `json:"target_type"`
	AssetID         *uuid.UUID     `json:"asset_id"`
	AssetCode       string         `json:"asset_code"`
	AssetName       string         `json:"asset_name"`
	SiteName        string         `json:"site_name"`
	CategoryName    string         `json:"category_name"`
	TriggerType     pm.TriggerType `json:"trigger_type"`
	JobTemplateCode string         `json:"job_template_code"`
	JobTemplateName string         `json:"job_template_name"`
	Priority        pm.Priority    `json:"priority"`
	Date            string         `json:"date"`
	IsOverdue       bool           `json:"is_overdue"`
	IsDueSoon       bool           `json:"is_due_soon"`
	IsProjected     bool           `json:"is_projected"`
}

func formatDatePtr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.UTC().Format(time.DateOnly)
	return &s
}

func toPMScheduleJSON(sc pm.Schedule) pmScheduleJSON {
	return pmScheduleJSON{
		ID:                   sc.ID,
		Code:                 sc.Code,
		Name:                 sc.Name,
		Description:          sc.Description,
		TargetType:           sc.TargetType,
		AssetID:              sc.AssetID,
		AssetCode:            sc.AssetCode,
		AssetName:            sc.AssetName,
		CategoryID:           sc.CategoryID,
		CategoryName:         sc.CategoryName,
		SiteID:               sc.SiteID,
		SiteName:             sc.SiteName,
		DepartmentID:         sc.DepartmentID,
		DepartmentName:       sc.DepartmentName,
		JobTemplateID:        sc.JobTemplateID,
		JobTemplateCode:      sc.JobTemplateCode,
		JobTemplateName:      sc.JobTemplateName,
		TriggerType:          sc.TriggerType,
		IntervalValue:        sc.IntervalValue,
		IntervalUnit:         sc.IntervalUnit,
		LeadDays:             sc.LeadDays,
		AnchorDate:           formatDatePtr(sc.AnchorDate),
		NextDueDate:          formatDatePtr(sc.NextDueDate),
		LastCompletedAt:      sc.LastCompletedAt,
		MeterID:              sc.MeterID,
		MeterName:            sc.MeterName,
		MeterUnit:            sc.MeterUnit,
		MeterInterval:        sc.MeterInterval,
		MeterLead:            sc.MeterLead,
		LastMeterValue:       sc.LastMeterValue,
		NextDueMeter:         sc.NextDueMeter,
		CurrentMeterValue:    sc.CurrentMeterValue,
		RemainingMeter:       sc.RemainingMeter,
		Priority:             sc.Priority,
		AssignedEmployeeID:   sc.AssignedEmployeeID,
		AssignedEmployeeName: sc.AssignedEmployeeName,
		VendorID:             sc.VendorID,
		VendorName:           sc.VendorName,
		IsActive:             sc.IsActive,
		IsOverdue:            sc.IsOverdue,
		IsDueSoon:            sc.IsDueSoon,
		Version:              sc.Version,
		CreatedBy:            sc.CreatedBy,
		CreatedByName:        sc.CreatedByName,
		CreatedAt:            sc.CreatedAt,
		UpdatedAt:            sc.UpdatedAt,
	}
}

func toPMCalendarEventJSON(e pm.CalendarEvent) pmCalendarEventJSON {
	return pmCalendarEventJSON{
		ScheduleID:      e.ScheduleID,
		ScheduleCode:    e.ScheduleCode,
		ScheduleName:    e.ScheduleName,
		TargetType:      e.TargetType,
		AssetID:         e.AssetID,
		AssetCode:       e.AssetCode,
		AssetName:       e.AssetName,
		SiteName:        e.SiteName,
		CategoryName:    e.CategoryName,
		TriggerType:     e.TriggerType,
		JobTemplateCode: e.JobTemplateCode,
		JobTemplateName: e.JobTemplateName,
		Priority:        e.Priority,
		Date:            e.Date.UTC().Format(time.DateOnly),
		IsOverdue:       e.IsOverdue,
		IsDueSoon:       e.IsDueSoon,
		IsProjected:     e.IsProjected,
	}
}

// ------------------------------------------------------------------ bodies

type createPMBody struct {
	Code               *string `json:"code"`
	Name               *string `json:"name"`
	Description        *string `json:"description"`
	TargetType         *string `json:"target_type"`
	AssetID            *string `json:"asset_id"`
	CategoryID         *string `json:"category_id"`
	JobTemplateID      *string `json:"job_template_id"`
	TriggerType        *string `json:"trigger_type"`
	IntervalValue      *int32  `json:"interval_value"`
	IntervalUnit       *string `json:"interval_unit"`
	LeadDays           *int32  `json:"lead_days"`
	AnchorDate         *string `json:"anchor_date"`
	NextDueDate        *string `json:"next_due_date"`
	MeterID            *string `json:"meter_id"`
	MeterName          *string `json:"meter_name"`
	MeterUnit          *string `json:"meter_unit"`
	MeterInterval      *string `json:"meter_interval"`
	MeterLead          *string `json:"meter_lead"`
	LastMeterValue     *string `json:"last_meter_value"`
	Priority           *string `json:"priority"`
	AssignedEmployeeID *string `json:"assigned_employee_id"`
	VendorID           *string `json:"vendor_id"`
	IsActive           *bool   `json:"is_active"`
}

type updatePMBody struct {
	Version            *int32  `json:"version"`
	Code               *string `json:"code"`
	Name               *string `json:"name"`
	Description        *string `json:"description"`
	TargetType         *string `json:"target_type"`
	AssetID            *string `json:"asset_id"`
	CategoryID         *string `json:"category_id"`
	JobTemplateID      *string `json:"job_template_id"`
	TriggerType        *string `json:"trigger_type"`
	IntervalValue      *int32  `json:"interval_value"`
	IntervalUnit       *string `json:"interval_unit"`
	LeadDays           *int32  `json:"lead_days"`
	AnchorDate         *string `json:"anchor_date"`
	NextDueDate        *string `json:"next_due_date"`
	MeterID            *string `json:"meter_id"`
	MeterName          *string `json:"meter_name"`
	MeterUnit          *string `json:"meter_unit"`
	MeterInterval      *string `json:"meter_interval"`
	MeterLead          *string `json:"meter_lead"`
	LastMeterValue     *string `json:"last_meter_value"`
	Priority           *string `json:"priority"`
	AssignedEmployeeID *string `json:"assigned_employee_id"`
	VendorID           *string `json:"vendor_id"`
}

type setPMActiveBody struct {
	Version  *int32 `json:"version"`
	IsActive *bool  `json:"is_active"`
}

func parseOptionalDateField(errs organization.FieldErrors, field string, raw *string) *time.Time {
	if raw == nil {
		return nil
	}
	s := strings.TrimSpace(*raw)
	if s == "" {
		return nil
	}
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		errs[field] = "invalid"
		return nil
	}
	return &t
}

func parseStrictBoolQuery(raw string) (bool, bool) {
	switch raw {
	case "true":
		return true, true
	case "false":
		return false, true
	default:
		return false, false
	}
}

// ---------------------------------------------------------------- handlers

func (h pmHandlers) list(w http.ResponseWriter, r *http.Request) {
	errs := organization.FieldErrors{}
	q := r.URL.Query()
	var filter pm.ListFilter

	search := q.Get("q")
	if search == "" {
		search = q.Get("search")
	}
	if search != "" {
		if !utf8.ValidString(search) || strings.ContainsRune(search, 0) || utf8.RuneCountInString(search) > 100 {
			errs["q"] = "invalid"
		} else {
			filter.Query = search
		}
	}
	if raw := q.Get("target_type"); raw != "" {
		tt := pm.TargetType(raw)
		if !tt.Valid() {
			errs["target_type"] = "invalid"
		} else {
			filter.TargetType = tt
		}
	}
	if raw := q.Get("trigger_type"); raw != "" {
		tt := pm.TriggerType(raw)
		if !tt.Valid() {
			errs["trigger_type"] = "invalid"
		} else {
			filter.TriggerType = tt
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
	if raw := q.Get("category_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil || id == uuid.Nil {
			errs["category_id"] = "invalid"
		} else {
			filter.CategoryID = id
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
	if raw := q.Get("job_template_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil || id == uuid.Nil {
			errs["job_template_id"] = "invalid"
		} else {
			filter.JobTemplateID = id
		}
	}
	if raw := q.Get("is_active"); raw != "" {
		b, ok := parseStrictBoolQuery(raw)
		if !ok {
			errs["is_active"] = "invalid"
		} else {
			filter.ActiveOnly = &b
		}
	}
	if raw := q.Get("due_only"); raw != "" {
		b, ok := parseStrictBoolQuery(raw)
		if !ok {
			errs["due_only"] = "invalid"
		} else {
			filter.DueOnly = b
		}
	}
	limit := pm.DefaultListLimit
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > pm.MaxListLimit {
			errs["limit"] = "invalid"
		} else {
			filter.Limit = n
			limit = n
		}
	}
	if raw := q.Get("offset"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 || n > pm.MaxOffset {
			errs["offset"] = "invalid"
		} else {
			filter.Offset = n
		}
	}
	if !validOrReport400(w, errs) {
		return
	}

	res, err := h.store.List(r.Context(), pmReadScope(r), filter)
	if err != nil {
		h.fail(w, r, err)
		return
	}

	items := make([]pmScheduleJSON, 0, len(res.Items))
	for _, sc := range res.Items {
		items = append(items, toPMScheduleJSON(sc))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"summary": pmSummaryJSON{
			TotalActive:    res.Summary.TotalActive,
			DueWithin7Days: res.Summary.DueWithin7Days,
			Overdue:        res.Summary.Overdue,
			MeterBased:     res.Summary.MeterBased,
		},
		"items":  items,
		"total":  res.Total,
		"limit":  limit,
		"offset": filter.Offset,
	})
}

func (h pmHandlers) calendar(w http.ResponseWriter, r *http.Request) {
	errs := organization.FieldErrors{}
	q := r.URL.Query()

	now := time.Now().UTC()
	from := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(now.Year(), now.Month()+1, 0, 0, 0, 0, 0, time.UTC)

	if raw := q.Get("from"); raw != "" {
		t, err := time.Parse(time.DateOnly, raw)
		if err != nil {
			errs["from"] = "invalid"
		} else {
			from = t
		}
	}
	if raw := q.Get("to"); raw != "" {
		t, err := time.Parse(time.DateOnly, raw)
		if err != nil {
			errs["to"] = "invalid"
		} else {
			to = t
		}
	}
	if len(errs) == 0 {
		if to.Before(from) {
			errs["to"] = "before_from"
		} else if to.After(from.AddDate(0, 0, maxCalendarSpanDays)) {
			errs["to"] = "span_too_large"
		}
	}
	if !validOrReport400(w, errs) {
		return
	}

	events, err := h.store.Calendar(r.Context(), pmReadScope(r), from, to)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	items := make([]pmCalendarEventJSON, 0, len(events))
	for _, e := range events {
		items = append(items, toPMCalendarEventJSON(e))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"from":  from.Format(time.DateOnly),
		"to":    to.Format(time.DateOnly),
		"items": items,
	})
}

func (h pmHandlers) get(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	sc, err := h.store.Get(r.Context(), pmReadScope(r), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toPMScheduleJSON(sc))
}

func (h pmHandlers) create(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	var body createPMBody
	if !decodeBody(w, r, &body) {
		return
	}

	errs := organization.FieldErrors{}
	var in pm.CreateInput
	in.Code = deref(body.Code)
	in.Name = deref(body.Name)
	in.Description = deref(body.Description)
	if body.TargetType != nil {
		in.TargetType = pm.TargetType(strings.TrimSpace(*body.TargetType))
	}
	in.AssetID = parseOptionalUUIDField(errs, "asset_id", body.AssetID)
	in.CategoryID = parseOptionalUUIDField(errs, "category_id", body.CategoryID)
	if jtID := parseOptionalUUIDField(errs, "job_template_id", body.JobTemplateID); jtID != nil {
		in.JobTemplateID = *jtID
	}
	if body.TriggerType != nil {
		in.TriggerType = pm.TriggerType(strings.TrimSpace(*body.TriggerType))
	}
	in.IntervalValue = body.IntervalValue
	if body.IntervalUnit != nil {
		if s := strings.TrimSpace(*body.IntervalUnit); s != "" {
			u := pm.IntervalUnit(s)
			in.IntervalUnit = &u
		}
	}
	in.LeadDays = body.LeadDays
	in.AnchorDate = parseOptionalDateField(errs, "anchor_date", body.AnchorDate)
	in.NextDueDate = parseOptionalDateField(errs, "next_due_date", body.NextDueDate)
	in.MeterID = parseOptionalUUIDField(errs, "meter_id", body.MeterID)
	in.MeterName = deref(body.MeterName)
	in.MeterUnit = deref(body.MeterUnit)
	in.MeterInterval = body.MeterInterval
	in.MeterLead = deref(body.MeterLead)
	in.LastMeterValue = body.LastMeterValue
	if body.Priority != nil {
		in.Priority = pm.Priority(strings.TrimSpace(*body.Priority))
	}
	in.AssignedEmployeeID = parseOptionalUUIDField(errs, "assigned_employee_id", body.AssignedEmployeeID)
	in.VendorID = parseOptionalUUIDField(errs, "vendor_id", body.VendorID)
	in.IsActive = body.IsActive

	if err := in.Validate(); err != nil {
		var valErr *pm.ValidationError
		if errors.As(err, &valErr) {
			errs = merge(errs, organization.FieldErrors(valErr.Fields))
		}
	}
	if !validOrReport(w, errs) {
		return
	}

	scope, allowCategory := pmWriteScope(r)
	sc, err := h.store.Create(r.Context(), scope, allowCategory, actor, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toPMScheduleJSON(sc))
}

func (h pmHandlers) update(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body updatePMBody
	if !decodeBody(w, r, &body) {
		return
	}

	errs := organization.FieldErrors{}
	requireVersion(errs, body.Version)

	var in pm.UpdateInput
	if body.Version != nil {
		in.Version = *body.Version
	}
	in.Code = deref(body.Code)
	in.Name = deref(body.Name)
	in.Description = deref(body.Description)
	if body.TargetType != nil {
		in.TargetType = pm.TargetType(strings.TrimSpace(*body.TargetType))
	}
	in.AssetID = parseOptionalUUIDField(errs, "asset_id", body.AssetID)
	in.CategoryID = parseOptionalUUIDField(errs, "category_id", body.CategoryID)
	if jtID := parseOptionalUUIDField(errs, "job_template_id", body.JobTemplateID); jtID != nil {
		in.JobTemplateID = *jtID
	}
	if body.TriggerType != nil {
		in.TriggerType = pm.TriggerType(strings.TrimSpace(*body.TriggerType))
	}
	in.IntervalValue = body.IntervalValue
	if body.IntervalUnit != nil {
		if s := strings.TrimSpace(*body.IntervalUnit); s != "" {
			u := pm.IntervalUnit(s)
			in.IntervalUnit = &u
		}
	}
	in.LeadDays = body.LeadDays
	in.AnchorDate = parseOptionalDateField(errs, "anchor_date", body.AnchorDate)
	in.NextDueDate = parseOptionalDateField(errs, "next_due_date", body.NextDueDate)
	in.MeterID = parseOptionalUUIDField(errs, "meter_id", body.MeterID)
	in.MeterName = deref(body.MeterName)
	in.MeterUnit = deref(body.MeterUnit)
	in.MeterInterval = body.MeterInterval
	in.MeterLead = deref(body.MeterLead)
	in.LastMeterValue = body.LastMeterValue
	if body.Priority != nil {
		in.Priority = pm.Priority(strings.TrimSpace(*body.Priority))
	}
	in.AssignedEmployeeID = parseOptionalUUIDField(errs, "assigned_employee_id", body.AssignedEmployeeID)
	in.VendorID = parseOptionalUUIDField(errs, "vendor_id", body.VendorID)

	if err := in.Validate(); err != nil {
		var valErr *pm.ValidationError
		if errors.As(err, &valErr) {
			errs = merge(errs, organization.FieldErrors(valErr.Fields))
		}
	}
	if !validOrReport(w, errs) {
		return
	}

	scope, allowCategory := pmWriteScope(r)
	sc, err := h.store.Update(r.Context(), scope, allowCategory, actor, id, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toPMScheduleJSON(sc))
}

func (h pmHandlers) setActive(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body setPMActiveBody
	if !decodeBody(w, r, &body) {
		return
	}

	errs := organization.FieldErrors{}
	requireVersion(errs, body.Version)
	requireActive(errs, body.IsActive)
	if !validOrReport(w, errs) {
		return
	}

	scope, allowCategory := pmWriteScope(r)
	sc, err := h.store.SetActive(r.Context(), scope, allowCategory, actor, id, *body.Version, *body.IsActive)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toPMScheduleJSON(sc))
}

type pmGeneratedWOJSON struct {
	ScheduleID   uuid.UUID `json:"schedule_id"`
	ScheduleCode string    `json:"schedule_code"`
	AssetID      uuid.UUID `json:"asset_id"`
	AssetCode    string    `json:"asset_code"`
	WorkOrderID  uuid.UUID `json:"work_order_id"`
	WorkOrderNo  string    `json:"work_order_no"`
	DueKey       string    `json:"due_key"`
}

func (h pmHandlers) generate(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	scope, _ := pmWriteScope(r)
	res, err := h.store.GenerateDueWorkOrders(r.Context(), &scope, actor, pm.TriggerManual)
	if err != nil {
		h.fail(w, r, err)
		return
	}

	items := make([]pmGeneratedWOJSON, 0, len(res.Generated))
	for _, g := range res.Generated {
		items = append(items, pmGeneratedWOJSON{
			ScheduleID:   g.ScheduleID,
			ScheduleCode: g.ScheduleCode,
			AssetID:      g.AssetID,
			AssetCode:    g.AssetCode,
			WorkOrderID:  g.WorkOrderID,
			WorkOrderNo:  g.WorkOrderNo,
			DueKey:       g.DueKey,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"generated":       items,
		"generated_count": len(items),
		"skipped_count":   res.SkippedCount,
		"checked_count":   res.CheckedCount,
	})
}

func (h pmHandlers) fail(w http.ResponseWriter, r *http.Request, err error) {
	var valErr *pm.ValidationError
	switch {
	case errors.Is(err, pm.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not_found")
	case errors.Is(err, pm.ErrForbidden):
		writeErr(w, http.StatusForbidden, "forbidden")
	case errors.As(err, &valErr):
		validOrReport(w, organization.FieldErrors(valErr.Fields))
	case errors.Is(err, pm.ErrValidation):
		writeErr(w, http.StatusUnprocessableEntity, "validation_failed")
	case errors.Is(err, pm.ErrCodeTaken):
		writeJSON(w, http.StatusConflict, errorResponse{Error: "code_taken", Fields: organization.FieldErrors{"code": "taken"}})
	case errors.Is(err, pm.ErrVersionConflict):
		writeErr(w, http.StatusConflict, "version_conflict")
	case errors.Is(err, pm.ErrBusy):
		w.Header().Set("Retry-After", "1")
		writeErr(w, http.StatusServiceUnavailable, "busy")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		writeErr(w, http.StatusServiceUnavailable, "unavailable")
	default:
		h.log.ErrorContext(r.Context(), "maintenance schedule request failed",
			slog.String("method", r.Method), slog.String("path", r.URL.Path), slog.Any("error", err))
		writeErr(w, http.StatusInternalServerError, "internal")
	}
}
