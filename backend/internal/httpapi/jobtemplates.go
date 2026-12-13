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
	"github.com/ragbuaj/NoNameProject/backend/internal/db/jobtemplates"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/organization"
)

// JobTemplates is the store the job template HTTP handlers use
// (*jobtemplates.Store in production, a fake in unit tests).
type JobTemplates interface {
	ListTemplates(ctx context.Context, filter jobtemplates.ListFilter) (jobtemplates.ListResult, error)
	GetTemplate(ctx context.Context, id uuid.UUID) (jobtemplates.TemplateDetail, error)
	CreateTemplate(ctx context.Context, actor uuid.UUID, in jobtemplates.CreateInput) (jobtemplates.TemplateDetail, error)
	UpdateTemplate(ctx context.Context, actor uuid.UUID, id uuid.UUID, in jobtemplates.UpdateInput) (jobtemplates.TemplateDetail, error)
	SetActive(ctx context.Context, actor uuid.UUID, id uuid.UUID, version int32, active bool) (jobtemplates.TemplateDetail, error)
}

var _ JobTemplates = (*jobtemplates.Store)(nil)

// maxJobTemplateBodyBytes allows templates with up to 200 items per section.
const maxJobTemplateBodyBytes = 256 << 10

type jobTemplateHandlers struct {
	store JobTemplates
	log   *slog.Logger
}

func (h jobTemplateHandlers) register(rs *routes) {
	read := heldAny(authz.PMManage, authz.WOCreate, authz.WORead)
	manage := tenantWide(authz.PMManage)

	rs.handle("GET /api/v1/job-templates", read, plain(h.list))
	rs.handle("POST /api/v1/job-templates", manage, h.create)
	rs.handle("GET /api/v1/job-templates/{id}", read, plain(h.get))
	rs.handle("PATCH /api/v1/job-templates/{id}", manage, h.update)
	rs.handle("POST /api/v1/job-templates/{id}/active", manage, h.setActive)
}

// ------------------------------------------------------------------ JSON

type templateTaskJSON struct {
	ID          uuid.UUID `json:"id"`
	TemplateID  uuid.UUID `json:"template_id"`
	Seq         int32     `json:"seq"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type templatePartJSON struct {
	ID          uuid.UUID  `json:"id"`
	TemplateID  uuid.UUID  `json:"template_id"`
	PartName    string     `json:"part_name"`
	PartCode    string     `json:"part_code"`
	StockItemID *uuid.UUID `json:"stock_item_id"`
	PlannedQty  string     `json:"planned_qty"`
	Unit        string     `json:"unit"`
	UnitCost    string     `json:"unit_cost"`
	Notes       string     `json:"notes"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

type templateToolJSON struct {
	ID         uuid.UUID `json:"id"`
	TemplateID uuid.UUID `json:"template_id"`
	ToolName   string    `json:"tool_name"`
	PlannedQty int32     `json:"planned_qty"`
	Notes      string    `json:"notes"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

type templateSummaryJSON struct {
	ID                       uuid.UUID             `json:"id"`
	Code                     string                `json:"code"`
	Name                     string                `json:"name"`
	Description              string                `json:"description"`
	CategoryID               *uuid.UUID            `json:"category_id"`
	CategoryCode             string                `json:"category_code"`
	CategoryName             string                `json:"category_name"`
	WOType                   jobtemplates.WOType   `json:"wo_type"`
	DefaultPriority          jobtemplates.Priority `json:"default_priority"`
	EstimatedDurationMinutes int32                 `json:"estimated_duration_minutes"`
	IsActive                 bool                  `json:"is_active"`
	Version                  int32                 `json:"version"`
	CreatedBy                uuid.UUID             `json:"created_by"`
	CreatedByName            string                `json:"created_by_name"`
	TaskCount                int                   `json:"task_count"`
	PartCount                int                   `json:"part_count"`
	ToolCount                int                   `json:"tool_count"`
	CreatedAt                time.Time             `json:"created_at"`
	UpdatedAt                time.Time             `json:"updated_at"`
}

type templateDetailJSON struct {
	templateSummaryJSON
	Tasks []templateTaskJSON `json:"tasks"`
	Parts []templatePartJSON `json:"parts"`
	Tools []templateToolJSON `json:"tools"`
}

func toTemplateSummaryJSON(t jobtemplates.Template) templateSummaryJSON {
	return templateSummaryJSON{
		ID:                       t.ID,
		Code:                     t.Code,
		Name:                     t.Name,
		Description:              t.Description,
		CategoryID:               t.CategoryID,
		CategoryCode:             t.CategoryCode,
		CategoryName:             t.CategoryName,
		WOType:                   t.WOType,
		DefaultPriority:          t.DefaultPriority,
		EstimatedDurationMinutes: t.EstimatedDurationMinutes,
		IsActive:                 t.IsActive,
		Version:                  t.Version,
		CreatedBy:                t.CreatedBy,
		CreatedByName:            t.CreatedByName,
		TaskCount:                t.TaskCount,
		PartCount:                t.PartCount,
		ToolCount:                t.ToolCount,
		CreatedAt:                t.CreatedAt,
		UpdatedAt:                t.UpdatedAt,
	}
}

func toTemplateDetailJSON(d jobtemplates.TemplateDetail) templateDetailJSON {
	tasks := make([]templateTaskJSON, 0, len(d.Tasks))
	for _, t := range d.Tasks {
		tasks = append(tasks, templateTaskJSON{
			ID:          t.ID,
			TemplateID:  t.TemplateID,
			Seq:         t.Seq,
			Title:       t.Title,
			Description: t.Description,
			CreatedAt:   t.CreatedAt,
			UpdatedAt:   t.UpdatedAt,
		})
	}

	parts := make([]templatePartJSON, 0, len(d.Parts))
	for _, p := range d.Parts {
		parts = append(parts, templatePartJSON{
			ID:          p.ID,
			TemplateID:  p.TemplateID,
			PartName:    p.PartName,
			PartCode:    p.PartCode,
			StockItemID: p.StockItemID,
			PlannedQty:  p.PlannedQty,
			Unit:        p.Unit,
			UnitCost:    p.UnitCost,
			Notes:       p.Notes,
			CreatedAt:   p.CreatedAt,
			UpdatedAt:   p.UpdatedAt,
		})
	}

	tools := make([]templateToolJSON, 0, len(d.Tools))
	for _, tl := range d.Tools {
		tools = append(tools, templateToolJSON{
			ID:         tl.ID,
			TemplateID: tl.TemplateID,
			ToolName:   tl.ToolName,
			PlannedQty: tl.PlannedQty,
			Notes:      tl.Notes,
			CreatedAt:  tl.CreatedAt,
			UpdatedAt:  tl.UpdatedAt,
		})
	}

	return templateDetailJSON{
		templateSummaryJSON: toTemplateSummaryJSON(d.Template),
		Tasks:               tasks,
		Parts:               parts,
		Tools:               tools,
	}
}

// ------------------------------------------------------------------ bodies

type templateTaskInputBody struct {
	Seq         *int32  `json:"seq"`
	Title       *string `json:"title"`
	Description *string `json:"description"`
}

type templatePartInputBody struct {
	PartName    *string `json:"part_name"`
	PartCode    *string `json:"part_code"`
	StockItemID *string `json:"stock_item_id"`
	PlannedQty  *string `json:"planned_qty"`
	Unit        *string `json:"unit"`
	UnitCost    *string `json:"unit_cost"`
	Notes       *string `json:"notes"`
}

type templateToolInputBody struct {
	ToolName   *string `json:"tool_name"`
	PlannedQty *int32  `json:"planned_qty"`
	Notes      *string `json:"notes"`
}

type createJobTemplateBody struct {
	Code                     *string                 `json:"code"`
	Name                     *string                 `json:"name"`
	Description              *string                 `json:"description"`
	CategoryID               *string                 `json:"category_id"`
	WOType                   *string                 `json:"wo_type"`
	DefaultPriority          *string                 `json:"default_priority"`
	EstimatedDurationMinutes *int32                  `json:"estimated_duration_minutes"`
	IsActive                 *bool                   `json:"is_active"`
	Tasks                    []templateTaskInputBody `json:"tasks"`
	Parts                    []templatePartInputBody `json:"parts"`
	Tools                    []templateToolInputBody `json:"tools"`
}

type updateJobTemplateBody struct {
	Version                  *int32                  `json:"version"`
	Code                     *string                 `json:"code"`
	Name                     *string                 `json:"name"`
	Description              *string                 `json:"description"`
	CategoryID               *string                 `json:"category_id"`
	WOType                   *string                 `json:"wo_type"`
	DefaultPriority          *string                 `json:"default_priority"`
	EstimatedDurationMinutes *int32                  `json:"estimated_duration_minutes"`
	Tasks                    []templateTaskInputBody `json:"tasks"`
	Parts                    []templatePartInputBody `json:"parts"`
	Tools                    []templateToolInputBody `json:"tools"`
}

type setJobTemplateActiveBody struct {
	Version  *int32 `json:"version"`
	IsActive *bool  `json:"is_active"`
}

func parseTemplateItemInputs(
	errs organization.FieldErrors,
	tasksBody []templateTaskInputBody,
	partsBody []templatePartInputBody,
	toolsBody []templateToolInputBody,
) ([]jobtemplates.TaskInput, []jobtemplates.PartInput, []jobtemplates.ToolInput) {
	var tasks []jobtemplates.TaskInput
	if len(tasksBody) > jobtemplates.MaxPlanItems {
		errs["tasks"] = "too_many"
	} else {
		tasks = make([]jobtemplates.TaskInput, 0, len(tasksBody))
		for _, t := range tasksBody {
			var seq int32
			if t.Seq != nil {
				seq = *t.Seq
			}
			tasks = append(tasks, jobtemplates.TaskInput{
				Seq:         seq,
				Title:       deref(t.Title),
				Description: deref(t.Description),
			})
		}
	}

	var parts []jobtemplates.PartInput
	if len(partsBody) > jobtemplates.MaxPlanItems {
		errs["parts"] = "too_many"
	} else {
		parts = make([]jobtemplates.PartInput, 0, len(partsBody))
		for i, p := range partsBody {
			parts = append(parts, jobtemplates.PartInput{
				PartName:    deref(p.PartName),
				PartCode:    deref(p.PartCode),
				StockItemID: parseOptionalUUIDField(errs, fmt.Sprintf("parts[%d].stock_item_id", i), p.StockItemID),
				PlannedQty:  deref(p.PlannedQty),
				Unit:        deref(p.Unit),
				UnitCost:    deref(p.UnitCost),
				Notes:       deref(p.Notes),
			})
		}
	}

	var tools []jobtemplates.ToolInput
	if len(toolsBody) > jobtemplates.MaxPlanItems {
		errs["tools"] = "too_many"
	} else {
		tools = make([]jobtemplates.ToolInput, 0, len(toolsBody))
		for _, tl := range toolsBody {
			var qty int32
			if tl.PlannedQty != nil {
				qty = *tl.PlannedQty
			}
			tools = append(tools, jobtemplates.ToolInput{
				ToolName:   deref(tl.ToolName),
				PlannedQty: qty,
				Notes:      deref(tl.Notes),
			})
		}
	}

	return tasks, parts, tools
}

// ---------------------------------------------------------------- handlers

func (h jobTemplateHandlers) list(w http.ResponseWriter, r *http.Request) {
	errs := organization.FieldErrors{}
	q := r.URL.Query()
	var filter jobtemplates.ListFilter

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
	if raw := q.Get("category_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil || id == uuid.Nil {
			errs["category_id"] = "invalid"
		} else {
			filter.CategoryID = id
		}
	}
	if raw := q.Get("wo_type"); raw != "" {
		wt := jobtemplates.WOType(raw)
		if !wt.Valid() {
			errs["wo_type"] = "invalid"
		} else {
			filter.WOType = wt
		}
	}
	if raw := q.Get("active_only"); raw != "" {
		b, err := strconv.ParseBool(raw)
		if err != nil {
			errs["active_only"] = "invalid"
		} else {
			filter.ActiveOnly = &b
		}
	}
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > jobtemplates.MaxListLimit {
			errs["limit"] = "invalid"
		} else {
			filter.Limit = n
		}
	}
	if raw := q.Get("offset"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 || n > jobtemplates.MaxOffset {
			errs["offset"] = "invalid"
		} else {
			filter.Offset = n
		}
	}
	if !validOrReport400(w, errs) {
		return
	}

	res, err := h.store.ListTemplates(r.Context(), filter)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	items := make([]templateSummaryJSON, 0, len(res.Items))
	for _, t := range res.Items {
		items = append(items, toTemplateSummaryJSON(t))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
		"total": res.Total,
	})
}

func (h jobTemplateHandlers) get(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	detail, err := h.store.GetTemplate(r.Context(), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toTemplateDetailJSON(detail))
}

func (h jobTemplateHandlers) create(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	var body createJobTemplateBody
	if !decodeBodyUpTo(w, r, &body, maxJobTemplateBodyBytes) {
		return
	}

	errs := organization.FieldErrors{}
	var in jobtemplates.CreateInput
	in.Code = deref(body.Code)
	in.Name = deref(body.Name)
	in.Description = deref(body.Description)
	in.CategoryID = parseOptionalUUIDField(errs, "category_id", body.CategoryID)
	if body.WOType != nil {
		in.WOType = jobtemplates.WOType(strings.TrimSpace(*body.WOType))
	}
	if body.DefaultPriority != nil {
		in.DefaultPriority = jobtemplates.Priority(strings.TrimSpace(*body.DefaultPriority))
	}
	if body.EstimatedDurationMinutes != nil {
		in.EstimatedDurationMinutes = *body.EstimatedDurationMinutes
	}
	in.IsActive = body.IsActive
	in.Tasks, in.Parts, in.Tools = parseTemplateItemInputs(errs, body.Tasks, body.Parts, body.Tools)

	if err := in.Validate(); err != nil {
		var valErr *jobtemplates.ValidationError
		if errors.As(err, &valErr) {
			errs = merge(errs, organization.FieldErrors(valErr.Fields))
		}
	}
	if !validOrReport(w, errs) {
		return
	}

	detail, err := h.store.CreateTemplate(r.Context(), actor, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toTemplateDetailJSON(detail))
}

func (h jobTemplateHandlers) update(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body updateJobTemplateBody
	if !decodeBodyUpTo(w, r, &body, maxJobTemplateBodyBytes) {
		return
	}

	errs := organization.FieldErrors{}
	requireVersion(errs, body.Version)

	var in jobtemplates.UpdateInput
	if body.Version != nil {
		in.Version = *body.Version
	}
	in.Code = deref(body.Code)
	in.Name = deref(body.Name)
	in.Description = deref(body.Description)
	in.CategoryID = parseOptionalUUIDField(errs, "category_id", body.CategoryID)
	if body.WOType != nil {
		in.WOType = jobtemplates.WOType(strings.TrimSpace(*body.WOType))
	}
	if body.DefaultPriority != nil {
		in.DefaultPriority = jobtemplates.Priority(strings.TrimSpace(*body.DefaultPriority))
	}
	if body.EstimatedDurationMinutes != nil {
		in.EstimatedDurationMinutes = *body.EstimatedDurationMinutes
	}
	in.Tasks, in.Parts, in.Tools = parseTemplateItemInputs(errs, body.Tasks, body.Parts, body.Tools)

	if err := in.Validate(); err != nil {
		var valErr *jobtemplates.ValidationError
		if errors.As(err, &valErr) {
			errs = merge(errs, organization.FieldErrors(valErr.Fields))
		}
	}
	if !validOrReport(w, errs) {
		return
	}

	detail, err := h.store.UpdateTemplate(r.Context(), actor, id, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toTemplateDetailJSON(detail))
}

func (h jobTemplateHandlers) setActive(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body setJobTemplateActiveBody
	if !decodeBody(w, r, &body) {
		return
	}

	errs := organization.FieldErrors{}
	requireVersion(errs, body.Version)
	requireActive(errs, body.IsActive)
	if !validOrReport(w, errs) {
		return
	}

	detail, err := h.store.SetActive(r.Context(), actor, id, *body.Version, *body.IsActive)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toTemplateDetailJSON(detail))
}

func (h jobTemplateHandlers) fail(w http.ResponseWriter, r *http.Request, err error) {
	var valErr *jobtemplates.ValidationError
	switch {
	case errors.Is(err, jobtemplates.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not_found")
	case errors.As(err, &valErr):
		validOrReport(w, organization.FieldErrors(valErr.Fields))
	case errors.Is(err, jobtemplates.ErrValidation):
		writeErr(w, http.StatusUnprocessableEntity, "validation_failed")
	case errors.Is(err, jobtemplates.ErrDuplicateCode):
		writeErr(w, http.StatusConflict, "duplicate_code")
	case errors.Is(err, jobtemplates.ErrVersionConflict):
		writeErr(w, http.StatusConflict, "version_conflict")
	case errors.Is(err, jobtemplates.ErrCategoryNotFound):
		writeErr(w, http.StatusConflict, "category_not_found")
	case errors.Is(err, jobtemplates.ErrCategoryInactive):
		writeErr(w, http.StatusConflict, "category_inactive")
	case errors.Is(err, jobtemplates.ErrBusy):
		w.Header().Set("Retry-After", "1")
		writeErr(w, http.StatusServiceUnavailable, "busy")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		writeErr(w, http.StatusServiceUnavailable, "unavailable")
	default:
		h.log.ErrorContext(r.Context(), "job template request failed",
			slog.String("method", r.Method), slog.String("path", r.URL.Path), slog.Any("error", err))
		writeErr(w, http.StatusInternalServerError, "internal")
	}
}
