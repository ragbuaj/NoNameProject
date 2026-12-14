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
	"github.com/ragbuaj/NoNameProject/backend/internal/db/organization"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/stocktakes"
)

const maxBatchBodyBytes = 1 << 20 // 1 MiB for up to 200 offline-queued scan items

// Stocktakes is the store the stocktake HTTP handlers use
// (*stocktakes.Store in production, a fake in unit tests).
type Stocktakes interface {
	List(ctx context.Context, scope authz.Scoped, filter stocktakes.ListFilter) (stocktakes.ListResult, error)
	Get(ctx context.Context, scope authz.Scoped, id uuid.UUID) (stocktakes.StocktakeDetail, error)
	Create(ctx context.Context, scope authz.Scoped, actor uuid.UUID, in stocktakes.CreateInput) (stocktakes.StocktakeDetail, error)
	Start(ctx context.Context, scope authz.Scoped, actor, id uuid.UUID, version int32) (stocktakes.StocktakeDetail, error)
	Cancel(ctx context.Context, scope authz.Scoped, actor, id uuid.UUID, version int32) (stocktakes.StocktakeDetail, error)
	ListCounts(ctx context.Context, scope authz.Scoped, stocktakeID uuid.UUID, filter stocktakes.CountListFilter) (stocktakes.CountListResult, error)
	RecordCountsBatch(ctx context.Context, scope authz.Scoped, actor, id uuid.UUID, in stocktakes.BatchCountsInput) (stocktakes.BatchCountsResult, error)
	Reconcile(ctx context.Context, scope authz.Scoped, actor, id uuid.UUID, version int32) (stocktakes.StocktakeDetail, error)
	ListReconciliations(ctx context.Context, scope authz.Scoped, stocktakeID uuid.UUID, filter stocktakes.ReconciliationListFilter) (stocktakes.ReconciliationListResult, error)
	UpdateReconciliation(ctx context.Context, scope authz.Scoped, actor, stocktakeID, recID uuid.UUID, in stocktakes.UpdateReconciliationInput) (stocktakes.ReconciliationItem, error)
	SubmitApproval(ctx context.Context, scope authz.Scoped, actor, id uuid.UUID, version int32) (stocktakes.StocktakeDetail, error)
}

var _ Stocktakes = (*stocktakes.Store)(nil)

type stocktakeHandlers struct {
	store Stocktakes
	log   *slog.Logger
}

func (h stocktakeHandlers) register(rs *routes) {
	read := heldAny(authz.StocktakeManage, authz.StocktakeCount)
	manage := held(authz.StocktakeManage)
	count := heldAny(authz.StocktakeCount, authz.StocktakeManage)

	rs.handle("GET /api/v1/stocktakes", read, plain(h.list))
	rs.handle("POST /api/v1/stocktakes", manage, h.create)
	rs.handle("GET /api/v1/stocktakes/{id}", read, plain(h.get))
	rs.handle("POST /api/v1/stocktakes/{id}/start", manage, h.start)
	rs.handle("POST /api/v1/stocktakes/{id}/cancel", manage, h.cancel)
	rs.handle("GET /api/v1/stocktakes/{id}/counts", read, plain(h.listCounts))
	rs.handle("POST /api/v1/stocktakes/{id}/counts/batch", count, h.recordCountsBatch)
	rs.handle("POST /api/v1/stocktakes/{id}/reconcile", manage, h.reconcile)
	rs.handle("GET /api/v1/stocktakes/{id}/reconciliations", read, plain(h.listReconciliations))
	rs.handle("PATCH /api/v1/stocktakes/{id}/reconciliations/{recId}", manage, h.updateReconciliation)
	rs.handle("POST /api/v1/stocktakes/{id}/submit-approval", manage, h.submitApproval)
}

func stocktakeReadScope(r *http.Request) authz.Scoped {
	g := authz.GrantsFrom(r.Context())
	return g.Filter(authz.StocktakeManage, stocktakes.Data("st")).
		Or(g.Filter(authz.StocktakeCount, stocktakes.Data("st")))
}

func stocktakeManageScope(r *http.Request) authz.Scoped {
	return authz.GrantsFrom(r.Context()).Filter(authz.StocktakeManage, stocktakes.Data("st"))
}

func stocktakeCountScope(r *http.Request) authz.Scoped {
	g := authz.GrantsFrom(r.Context())
	return g.Filter(authz.StocktakeCount, stocktakes.Data("st")).
		Or(g.Filter(authz.StocktakeManage, stocktakes.Data("st")))
}

// ------------------------------------------------------------------ JSON

type stocktakeSummaryJSON struct {
	TotalDraft       int `json:"total_draft"`
	TotalRunning     int `json:"total_running"`
	TotalReconciling int `json:"total_reconciling"`
	TotalCompleted   int `json:"total_completed"`
}

type stocktakeAssigneeJSON struct {
	ID          uuid.UUID `json:"id"`
	UserID      uuid.UUID `json:"user_id"`
	DisplayName string    `json:"display_name"`
	Email       string    `json:"email"`
	CreatedAt   time.Time `json:"created_at"`
}

type stocktakeJSON struct {
	ID                       uuid.UUID         `json:"id"`
	SessionNo                string            `json:"session_no"`
	Title                    string            `json:"title"`
	CompanyID                uuid.UUID         `json:"company_id"`
	SiteID                   uuid.UUID         `json:"site_id"`
	SiteCode                 string            `json:"site_code"`
	SiteName                 string            `json:"site_name"`
	LocationID               *uuid.UUID        `json:"location_id"`
	LocationName             string            `json:"location_name"`
	CategoryID               *uuid.UUID        `json:"category_id"`
	CategoryName             string            `json:"category_name"`
	Status                   stocktakes.Status `json:"status"`
	PeriodStart              string            `json:"period_start"`
	PeriodEnd                string            `json:"period_end"`
	Notes                    string            `json:"notes"`
	ExpectedCount            int               `json:"expected_count"`
	CountedCount             int               `json:"counted_count"`
	RegisteredCount          int               `json:"registered_count"`
	UnregisteredCount        int               `json:"unregistered_count"`
	AssigneeCount            int               `json:"assignee_count"`
	CurrentApprovalRequestID *uuid.UUID        `json:"current_approval_request_id"`
	CreatedBy                uuid.UUID         `json:"created_by"`
	CreatedByName            string            `json:"created_by_name"`
	StartedAt                *time.Time        `json:"started_at"`
	ReconciliationStartedAt  *time.Time        `json:"reconciliation_started_at"`
	CompletedAt              *time.Time        `json:"completed_at"`
	Version                  int32             `json:"version"`
	CreatedAt                time.Time         `json:"created_at"`
	UpdatedAt                time.Time         `json:"updated_at"`
}

type stocktakeDetailJSON struct {
	stocktakeJSON
	Assignees []stocktakeAssigneeJSON `json:"assignees"`
}

type stocktakeCountItemJSON struct {
	ID                    uuid.UUID             `json:"id"`
	StocktakeID           uuid.UUID             `json:"stocktake_id"`
	IdempotencyKey        string                `json:"idempotency_key"`
	ScannedCode           string                `json:"scanned_code"`
	AssetID               *uuid.UUID            `json:"asset_id"`
	AssetCode             string                `json:"asset_code"`
	AssetName             string                `json:"asset_name"`
	AssetStatus           string                `json:"asset_status"`
	AssetSiteID           *uuid.UUID            `json:"asset_site_id"`
	AssetLocationID       *uuid.UUID            `json:"asset_location_id"`
	AssetLocationName     string                `json:"asset_location_name"`
	ObservedLocationID    *uuid.UUID            `json:"observed_location_id"`
	ObservedLocationName  string                `json:"observed_location_name"`
	ObservedConditionID   *uuid.UUID            `json:"observed_condition_id"`
	ObservedConditionCode string                `json:"observed_condition_code"`
	ObservedConditionName string                `json:"observed_condition_name"`
	ScanMethod            stocktakes.ScanMethod `json:"scan_method"`
	ScannedAt             time.Time             `json:"scanned_at"`
	SyncedAt              time.Time             `json:"synced_at"`
	CountedBy             uuid.UUID             `json:"counted_by"`
	CountedByName         string                `json:"counted_by_name"`
	Notes                 string                `json:"notes"`
}

type stocktakeBatchItemResultJSON struct {
	IdempotencyKey string                      `json:"idempotency_key"`
	CountID        uuid.UUID                   `json:"count_id"`
	Outcome        stocktakes.BatchItemOutcome `json:"outcome"`
	AssetID        *uuid.UUID                  `json:"asset_id"`
	AssetCode      string                      `json:"asset_code"`
	AssetName      string                      `json:"asset_name"`
	Registered     bool                        `json:"registered"`
}

type stocktakeBatchCountsResultJSON struct {
	Items          []stocktakeBatchItemResultJSON `json:"items"`
	AcceptedCount  int                            `json:"accepted_count"`
	DuplicateCount int                            `json:"duplicate_count"`
}

type reconciliationSummaryJSON struct {
	TotalMatched       int `json:"total_matched"`
	TotalMoved         int `json:"total_moved"`
	TotalMissing       int `json:"total_missing"`
	TotalUnregistered  int `json:"total_unregistered"`
	TotalConditionDiff int `json:"total_condition_diff"`
	TotalActionable    int `json:"total_actionable"`
}

type reconciliationItemJSON struct {
	ID                    uuid.UUID                 `json:"id"`
	StocktakeID           uuid.UUID                 `json:"stocktake_id"`
	AssetID               *uuid.UUID                `json:"asset_id"`
	AssetCode             string                    `json:"asset_code"`
	AssetName             string                    `json:"asset_name"`
	AssetStatus           string                    `json:"asset_status"`
	CountID               *uuid.UUID                `json:"count_id"`
	ScannedCode           string                    `json:"scanned_code"`
	FindingType           stocktakes.FindingType    `json:"finding_type"`
	ExpectedLocationID    *uuid.UUID                `json:"expected_location_id"`
	ExpectedLocationName  string                    `json:"expected_location_name"`
	ObservedLocationID    *uuid.UUID                `json:"observed_location_id"`
	ObservedLocationName  string                    `json:"observed_location_name"`
	ExpectedConditionID   *uuid.UUID                `json:"expected_condition_id"`
	ExpectedConditionCode string                    `json:"expected_condition_code"`
	ExpectedConditionName string                    `json:"expected_condition_name"`
	ObservedConditionID   *uuid.UUID                `json:"observed_condition_id"`
	ObservedConditionCode string                    `json:"observed_condition_code"`
	ObservedConditionName string                    `json:"observed_condition_name"`
	ProposedAction        stocktakes.ProposedAction `json:"proposed_action"`
	ProposedPayload       map[string]any            `json:"proposed_payload"`
	ResolutionNotes       string                    `json:"resolution_notes"`
	AppliedAt             *time.Time                `json:"applied_at"`
	AppliedResult         map[string]any            `json:"applied_result"`
	CreatedAt             time.Time                 `json:"created_at"`
	UpdatedAt             time.Time                 `json:"updated_at"`
}

func toStocktakeJSON(st stocktakes.Stocktake) stocktakeJSON {
	return stocktakeJSON{
		ID:                       st.ID,
		SessionNo:                st.SessionNo,
		Title:                    st.Title,
		CompanyID:                st.CompanyID,
		SiteID:                   st.SiteID,
		SiteCode:                 st.SiteCode,
		SiteName:                 st.SiteName,
		LocationID:               st.LocationID,
		LocationName:             st.LocationName,
		CategoryID:               st.CategoryID,
		CategoryName:             st.CategoryName,
		Status:                   st.Status,
		PeriodStart:              st.PeriodStart,
		PeriodEnd:                st.PeriodEnd,
		Notes:                    st.Notes,
		ExpectedCount:            st.ExpectedCount,
		CountedCount:             st.CountedCount,
		RegisteredCount:          st.RegisteredCount,
		UnregisteredCount:        st.UnregisteredCount,
		AssigneeCount:            st.AssigneeCount,
		CurrentApprovalRequestID: st.CurrentApprovalRequestID,
		CreatedBy:                st.CreatedBy,
		CreatedByName:            st.CreatedByName,
		StartedAt:                st.StartedAt,
		ReconciliationStartedAt:  st.ReconciliationStartedAt,
		CompletedAt:              st.CompletedAt,
		Version:                  st.Version,
		CreatedAt:                st.CreatedAt,
		UpdatedAt:                st.UpdatedAt,
	}
}

func toStocktakeDetailJSON(d stocktakes.StocktakeDetail) stocktakeDetailJSON {
	assignees := make([]stocktakeAssigneeJSON, 0, len(d.Assignees))
	for _, a := range d.Assignees {
		assignees = append(assignees, stocktakeAssigneeJSON{
			ID:          a.ID,
			UserID:      a.UserID,
			DisplayName: a.DisplayName,
			Email:       a.Email,
			CreatedAt:   a.CreatedAt,
		})
	}
	return stocktakeDetailJSON{
		stocktakeJSON: toStocktakeJSON(d.Stocktake),
		Assignees:     assignees,
	}
}

func toStocktakeCountItemJSON(c stocktakes.CountItem) stocktakeCountItemJSON {
	return stocktakeCountItemJSON{
		ID:                    c.ID,
		StocktakeID:           c.StocktakeID,
		IdempotencyKey:        c.IdempotencyKey,
		ScannedCode:           c.ScannedCode,
		AssetID:               c.AssetID,
		AssetCode:             c.AssetCode,
		AssetName:             c.AssetName,
		AssetStatus:           c.AssetStatus,
		AssetSiteID:           c.AssetSiteID,
		AssetLocationID:       c.AssetLocationID,
		AssetLocationName:     c.AssetLocationName,
		ObservedLocationID:    c.ObservedLocationID,
		ObservedLocationName:  c.ObservedLocationName,
		ObservedConditionID:   c.ObservedConditionID,
		ObservedConditionCode: c.ObservedConditionCode,
		ObservedConditionName: c.ObservedConditionName,
		ScanMethod:            c.ScanMethod,
		ScannedAt:             c.ScannedAt,
		SyncedAt:              c.SyncedAt,
		CountedBy:             c.CountedBy,
		CountedByName:         c.CountedByName,
		Notes:                 c.Notes,
	}
}

func toStocktakeBatchCountsResultJSON(res stocktakes.BatchCountsResult) stocktakeBatchCountsResultJSON {
	items := make([]stocktakeBatchItemResultJSON, 0, len(res.Items))
	for _, item := range res.Items {
		items = append(items, stocktakeBatchItemResultJSON{
			IdempotencyKey: item.IdempotencyKey,
			CountID:        item.CountID,
			Outcome:        item.Outcome,
			AssetID:        item.AssetID,
			AssetCode:      item.AssetCode,
			AssetName:      item.AssetName,
			Registered:     item.Registered,
		})
	}
	return stocktakeBatchCountsResultJSON{
		Items:          items,
		AcceptedCount:  res.AcceptedCount,
		DuplicateCount: res.DuplicateCount,
	}
}

func toReconciliationItemJSON(item stocktakes.ReconciliationItem) reconciliationItemJSON {
	proposedPayload := item.ProposedPayload
	if proposedPayload == nil {
		proposedPayload = map[string]any{}
	}
	appliedResult := item.AppliedResult
	if appliedResult == nil {
		appliedResult = map[string]any{}
	}
	return reconciliationItemJSON{
		ID:                    item.ID,
		StocktakeID:           item.StocktakeID,
		AssetID:               item.AssetID,
		AssetCode:             item.AssetCode,
		AssetName:             item.AssetName,
		AssetStatus:           item.AssetStatus,
		CountID:               item.CountID,
		ScannedCode:           item.ScannedCode,
		FindingType:           item.FindingType,
		ExpectedLocationID:    item.ExpectedLocationID,
		ExpectedLocationName:  item.ExpectedLocationName,
		ObservedLocationID:    item.ObservedLocationID,
		ObservedLocationName:  item.ObservedLocationName,
		ExpectedConditionID:   item.ExpectedConditionID,
		ExpectedConditionCode: item.ExpectedConditionCode,
		ExpectedConditionName: item.ExpectedConditionName,
		ObservedConditionID:   item.ObservedConditionID,
		ObservedConditionCode: item.ObservedConditionCode,
		ObservedConditionName: item.ObservedConditionName,
		ProposedAction:        item.ProposedAction,
		ProposedPayload:       proposedPayload,
		ResolutionNotes:       item.ResolutionNotes,
		AppliedAt:             item.AppliedAt,
		AppliedResult:         appliedResult,
		CreatedAt:             item.CreatedAt,
		UpdatedAt:             item.UpdatedAt,
	}
}

// ------------------------------------------------------------------ bodies

type createStocktakeBody struct {
	Title           *string  `json:"title"`
	SiteID          *string  `json:"site_id"`
	LocationID      *string  `json:"location_id"`
	CategoryID      *string  `json:"category_id"`
	PeriodStart     *string  `json:"period_start"`
	PeriodEnd       *string  `json:"period_end"`
	Notes           *string  `json:"notes"`
	AssigneeUserIDs []string `json:"assignee_user_ids"`
}

type stocktakeVersionBody struct {
	Version *int32 `json:"version"`
}

type batchCountItemBody struct {
	IdempotencyKey      *string `json:"idempotency_key"`
	ScannedCode         *string `json:"scanned_code"`
	ObservedLocationID  *string `json:"observed_location_id"`
	ObservedConditionID *string `json:"observed_condition_id"`
	ScanMethod          *string `json:"scan_method"`
	ScannedAt           *string `json:"scanned_at"`
	Notes               *string `json:"notes"`
}

type batchCountsBody struct {
	Items []batchCountItemBody `json:"items"`
}

type updateReconciliationBody struct {
	ProposedAction  *string        `json:"proposed_action"`
	ResolutionNotes *string        `json:"resolution_notes"`
	ProposedPayload map[string]any `json:"proposed_payload"`
}

// ---------------------------------------------------------------- handlers

func (h stocktakeHandlers) list(w http.ResponseWriter, r *http.Request) {
	errs := organization.FieldErrors{}
	q := r.URL.Query()
	var filter stocktakes.ListFilter

	if raw := q.Get("status"); raw != "" {
		st := stocktakes.Status(raw)
		if !st.Valid() {
			errs["status"] = "invalid"
		} else {
			filter.Status = st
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
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > stocktakes.MaxListLimit {
			errs["limit"] = "invalid"
		} else {
			filter.Limit = n
		}
	}
	if raw := q.Get("offset"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 || n > stocktakes.MaxOffset {
			errs["offset"] = "invalid"
		} else {
			filter.Offset = n
		}
	}
	if !validOrReport400(w, errs) {
		return
	}

	res, err := h.store.List(r.Context(), stocktakeReadScope(r), filter)
	if err != nil {
		h.fail(w, r, err)
		return
	}

	items := make([]stocktakeJSON, 0, len(res.Items))
	for _, st := range res.Items {
		items = append(items, toStocktakeJSON(st))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
		"total": res.Total,
		"summary": stocktakeSummaryJSON{
			TotalDraft:       res.Summary.TotalDraft,
			TotalRunning:     res.Summary.TotalRunning,
			TotalReconciling: res.Summary.TotalReconciling,
			TotalCompleted:   res.Summary.TotalCompleted,
		},
	})
}

func (h stocktakeHandlers) get(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	d, err := h.store.Get(r.Context(), stocktakeReadScope(r), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toStocktakeDetailJSON(d))
}

func (h stocktakeHandlers) create(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	var body createStocktakeBody
	if !decodeBody(w, r, &body) {
		return
	}

	errs := organization.FieldErrors{}
	var in stocktakes.CreateInput
	in.Title = deref(body.Title)
	if id := parseOptionalUUIDField(errs, "site_id", body.SiteID); id != nil {
		in.SiteID = *id
	}
	in.LocationID = parseOptionalUUIDField(errs, "location_id", body.LocationID)
	in.CategoryID = parseOptionalUUIDField(errs, "category_id", body.CategoryID)
	in.PeriodStart = deref(body.PeriodStart)
	in.PeriodEnd = deref(body.PeriodEnd)
	in.Notes = deref(body.Notes)

	if len(body.AssigneeUserIDs) > 0 {
		ids := make([]uuid.UUID, 0, len(body.AssigneeUserIDs))
		invalid := false
		for _, raw := range body.AssigneeUserIDs {
			id, err := uuid.Parse(strings.TrimSpace(raw))
			if err != nil || id == uuid.Nil {
				invalid = true
				break
			}
			ids = append(ids, id)
		}
		if invalid {
			errs["assignee_user_ids"] = "invalid"
		} else {
			in.AssigneeUserIDs = ids
		}
	}

	if err := in.Validate(); err != nil {
		var valErr *stocktakes.ValidationError
		if errors.As(err, &valErr) {
			errs = merge(errs, organization.FieldErrors(valErr.Fields))
		}
	}
	if !validOrReport(w, errs) {
		return
	}

	d, err := h.store.Create(r.Context(), stocktakeManageScope(r), actor, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toStocktakeDetailJSON(d))
}

func (h stocktakeHandlers) start(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body stocktakeVersionBody
	if !decodeBody(w, r, &body) {
		return
	}

	errs := organization.FieldErrors{}
	requireVersion(errs, body.Version)
	if !validOrReport(w, errs) {
		return
	}

	d, err := h.store.Start(r.Context(), stocktakeManageScope(r), actor, id, *body.Version)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toStocktakeDetailJSON(d))
}

func (h stocktakeHandlers) cancel(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body stocktakeVersionBody
	if !decodeBody(w, r, &body) {
		return
	}

	errs := organization.FieldErrors{}
	requireVersion(errs, body.Version)
	if !validOrReport(w, errs) {
		return
	}

	d, err := h.store.Cancel(r.Context(), stocktakeManageScope(r), actor, id, *body.Version)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toStocktakeDetailJSON(d))
}

func (h stocktakeHandlers) listCounts(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}

	errs := organization.FieldErrors{}
	q := r.URL.Query()
	var filter stocktakes.CountListFilter

	if raw := q.Get("registered"); raw != "" {
		switch raw {
		case "true":
			v := true
			filter.RegisteredOnly = &v
		case "false":
			v := false
			filter.RegisteredOnly = &v
		default:
			errs["registered"] = "invalid"
		}
	}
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
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > stocktakes.MaxListLimit {
			errs["limit"] = "invalid"
		} else {
			filter.Limit = n
		}
	}
	if raw := q.Get("offset"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 || n > stocktakes.MaxOffset {
			errs["offset"] = "invalid"
		} else {
			filter.Offset = n
		}
	}
	if !validOrReport400(w, errs) {
		return
	}

	res, err := h.store.ListCounts(r.Context(), stocktakeReadScope(r), id, filter)
	if err != nil {
		h.fail(w, r, err)
		return
	}

	items := make([]stocktakeCountItemJSON, 0, len(res.Items))
	for _, c := range res.Items {
		items = append(items, toStocktakeCountItemJSON(c))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
		"total": res.Total,
	})
}

func (h stocktakeHandlers) recordCountsBatch(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body batchCountsBody
	if !decodeBodyUpTo(w, r, &body, maxBatchBodyBytes) {
		return
	}

	errs := organization.FieldErrors{}
	in := stocktakes.BatchCountsInput{
		Items: make([]stocktakes.BatchCountItemInput, len(body.Items)),
	}
	for i, raw := range body.Items {
		prefix := fmt.Sprintf("items[%d].", i)
		item := stocktakes.BatchCountItemInput{
			IdempotencyKey:      deref(raw.IdempotencyKey),
			ScannedCode:         deref(raw.ScannedCode),
			ObservedLocationID:  parseOptionalUUIDField(errs, prefix+"observed_location_id", raw.ObservedLocationID),
			ObservedConditionID: parseOptionalUUIDField(errs, prefix+"observed_condition_id", raw.ObservedConditionID),
			ScanMethod:          stocktakes.ScanMethod(strings.TrimSpace(deref(raw.ScanMethod))),
			Notes:               deref(raw.Notes),
		}
		if t := parseOptionalTimeField(errs, prefix+"scanned_at", raw.ScannedAt); t != nil {
			item.ScannedAt = *t
		}
		in.Items[i] = item
	}

	if err := in.Validate(); err != nil {
		var valErr *stocktakes.ValidationError
		if errors.As(err, &valErr) {
			errs = merge(errs, organization.FieldErrors(valErr.Fields))
		}
	}
	if !validOrReport(w, errs) {
		return
	}

	res, err := h.store.RecordCountsBatch(r.Context(), stocktakeCountScope(r), actor, id, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toStocktakeBatchCountsResultJSON(res))
}

func pathRecID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("recId"))
	if err != nil || id == uuid.Nil {
		writeErr(w, http.StatusNotFound, "not_found")
		return uuid.Nil, false
	}
	return id, true
}

func (h stocktakeHandlers) reconcile(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body stocktakeVersionBody
	if !decodeBody(w, r, &body) {
		return
	}

	errs := organization.FieldErrors{}
	requireVersion(errs, body.Version)
	if !validOrReport(w, errs) {
		return
	}

	d, err := h.store.Reconcile(r.Context(), stocktakeManageScope(r), actor, id, *body.Version)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toStocktakeDetailJSON(d))
}

func (h stocktakeHandlers) listReconciliations(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}

	errs := organization.FieldErrors{}
	q := r.URL.Query()
	var filter stocktakes.ReconciliationListFilter

	if raw := q.Get("finding_type"); raw != "" {
		ft := stocktakes.FindingType(raw)
		if !ft.Valid() {
			errs["finding_type"] = "invalid"
		} else {
			filter.FindingType = ft
		}
	}
	if raw := q.Get("action"); raw != "" {
		act := stocktakes.ProposedAction(raw)
		if !act.Valid() {
			errs["action"] = "invalid"
		} else {
			filter.Action = act
		}
	}
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > stocktakes.MaxListLimit {
			errs["limit"] = "invalid"
		} else {
			filter.Limit = n
		}
	}
	if raw := q.Get("offset"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 || n > stocktakes.MaxOffset {
			errs["offset"] = "invalid"
		} else {
			filter.Offset = n
		}
	}
	if !validOrReport400(w, errs) {
		return
	}

	res, err := h.store.ListReconciliations(r.Context(), stocktakeReadScope(r), id, filter)
	if err != nil {
		h.fail(w, r, err)
		return
	}

	items := make([]reconciliationItemJSON, 0, len(res.Items))
	for _, item := range res.Items {
		items = append(items, toReconciliationItemJSON(item))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
		"total": res.Total,
		"summary": reconciliationSummaryJSON{
			TotalMatched:       res.Summary.TotalMatched,
			TotalMoved:         res.Summary.TotalMoved,
			TotalMissing:       res.Summary.TotalMissing,
			TotalUnregistered:  res.Summary.TotalUnregistered,
			TotalConditionDiff: res.Summary.TotalConditionDiff,
			TotalActionable:    res.Summary.TotalActionable,
		},
	})
}

func (h stocktakeHandlers) updateReconciliation(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	recID, ok := pathRecID(w, r)
	if !ok {
		return
	}
	var body updateReconciliationBody
	if !decodeBody(w, r, &body) {
		return
	}

	errs := organization.FieldErrors{}
	in := stocktakes.UpdateReconciliationInput{
		ProposedAction:  stocktakes.ProposedAction(strings.TrimSpace(deref(body.ProposedAction))),
		ResolutionNotes: deref(body.ResolutionNotes),
		ProposedPayload: body.ProposedPayload,
	}
	if err := in.Validate(); err != nil {
		var valErr *stocktakes.ValidationError
		if errors.As(err, &valErr) {
			errs = merge(errs, organization.FieldErrors(valErr.Fields))
		}
	}
	if !validOrReport(w, errs) {
		return
	}

	item, err := h.store.UpdateReconciliation(r.Context(), stocktakeManageScope(r), actor, id, recID, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toReconciliationItemJSON(item))
}

func (h stocktakeHandlers) submitApproval(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body stocktakeVersionBody
	if !decodeBody(w, r, &body) {
		return
	}

	errs := organization.FieldErrors{}
	requireVersion(errs, body.Version)
	if !validOrReport(w, errs) {
		return
	}

	d, err := h.store.SubmitApproval(r.Context(), stocktakeManageScope(r), actor, id, *body.Version)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toStocktakeDetailJSON(d))
}

func (h stocktakeHandlers) fail(w http.ResponseWriter, r *http.Request, err error) {
	var valErr *stocktakes.ValidationError
	switch {
	case errors.Is(err, stocktakes.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not_found")
	case errors.As(err, &valErr):
		validOrReport(w, organization.FieldErrors(valErr.Fields))
	case errors.Is(err, stocktakes.ErrValidation):
		writeErr(w, http.StatusUnprocessableEntity, "validation_failed")
	case errors.Is(err, stocktakes.ErrVersionConflict):
		writeErr(w, http.StatusConflict, "version_conflict")
	case errors.Is(err, stocktakes.ErrInvalidStatus):
		writeErr(w, http.StatusConflict, "invalid_status")
	case errors.Is(err, stocktakes.ErrNoApprovalRule):
		writeErr(w, http.StatusConflict, "no_approval_rule")
	case errors.Is(err, approvals.ErrAlreadyPending):
		writeErr(w, http.StatusConflict, "already_pending")
	case errors.Is(err, approvals.ErrSelfApproval):
		writeErr(w, http.StatusForbidden, "self_approval_forbidden")
	case errors.Is(err, stocktakes.ErrBusy):
		w.Header().Set("Retry-After", "1")
		writeErr(w, http.StatusServiceUnavailable, "busy")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		writeErr(w, http.StatusServiceUnavailable, "unavailable")
	default:
		h.log.ErrorContext(r.Context(), "stocktake request failed",
			slog.String("method", r.Method), slog.String("path", r.URL.Path), slog.Any("error", err))
		writeErr(w, http.StatusInternalServerError, "internal")
	}
}
