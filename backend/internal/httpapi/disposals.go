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
	"github.com/ragbuaj/NoNameProject/backend/internal/db/approvals"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/assets"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/disposals"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/organization"
)

// Disposals is the store the asset disposal HTTP handlers use
// (*disposals.Store in production, a fake in unit tests).
type Disposals interface {
	List(ctx context.Context, scope authz.Scoped, filter disposals.ListFilter) (disposals.ListResult, error)
	Get(ctx context.Context, scope authz.Scoped, id uuid.UUID) (disposals.Disposal, error)
	Create(ctx context.Context, assetScope authz.Scoped, actor uuid.UUID, in disposals.CreateInput) (disposals.Disposal, error)
	Submit(ctx context.Context, scope authz.Scoped, actor, id uuid.UUID, version int32) (disposals.Disposal, error)
	Cancel(ctx context.Context, scope authz.Scoped, actor, id uuid.UUID, version int32) (disposals.Disposal, error)
}

var _ Disposals = (*disposals.Store)(nil)

type disposalHandlers struct {
	store Disposals
	log   *slog.Logger
}

func (h disposalHandlers) register(rs *routes) {
	read := heldAny(authz.AssetDisposalRequest, authz.AssetManage, authz.AssetRead)
	write := heldAny(authz.AssetDisposalRequest, authz.AssetManage)

	rs.handle("GET /api/v1/disposals", read, plain(h.list))
	rs.handle("POST /api/v1/disposals", write, h.create)
	rs.handle("GET /api/v1/disposals/{id}", read, plain(h.get))
	rs.handle("POST /api/v1/disposals/{id}/submit", write, h.submit)
	rs.handle("POST /api/v1/disposals/{id}/cancel", write, h.cancel)
}

func disposalReadScope(r *http.Request) authz.Scoped {
	g := authz.GrantsFrom(r.Context())
	return g.Filter(authz.AssetDisposalRequest, disposals.Data("d")).
		Or(g.Filter(authz.AssetManage, disposals.Data("d"))).
		Or(g.Filter(authz.AssetRead, disposals.Data("d")))
}

func disposalCreateAssetScope(r *http.Request) authz.Scoped {
	g := authz.GrantsFrom(r.Context())
	return g.Filter(authz.AssetDisposalRequest, assets.Data("a")).
		Or(g.Filter(authz.AssetManage, assets.Data("a")))
}

func disposalWriteScope(r *http.Request) authz.Scoped {
	g := authz.GrantsFrom(r.Context())
	return g.Filter(authz.AssetDisposalRequest, disposals.Data("d")).
		Or(g.Filter(authz.AssetManage, disposals.Data("d")))
}

// ------------------------------------------------------------------ JSON

type disposalSummaryJSON struct {
	TotalDraft    int `json:"total_draft"`
	TotalPending  int `json:"total_pending"`
	TotalApproved int `json:"total_approved"`
	TotalRejected int `json:"total_rejected"`
}

type disposalJSON struct {
	ID                       uuid.UUID                 `json:"id"`
	DisposalNo               string                    `json:"disposal_no"`
	CompanyID                uuid.UUID                 `json:"company_id"`
	SiteID                   uuid.UUID                 `json:"site_id"`
	SiteCode                 string                    `json:"site_code"`
	SiteName                 string                    `json:"site_name"`
	DepartmentID             uuid.UUID                 `json:"department_id"`
	DepartmentName           string                    `json:"department_name"`
	AssetID                  uuid.UUID                 `json:"asset_id"`
	AssetCode                string                    `json:"asset_code"`
	AssetName                string                    `json:"asset_name"`
	AssetStatus              string                    `json:"asset_status"`
	CategoryID               uuid.UUID                 `json:"category_id"`
	CategoryName             string                    `json:"category_name"`
	LocationName             string                    `json:"location_name"`
	AcquisitionCost          *string                   `json:"acquisition_cost,omitempty"`
	ComponentCount           int                       `json:"component_count"`
	Method                   disposals.Method          `json:"method"`
	ComponentAction          disposals.ComponentAction `json:"component_action"`
	Status                   disposals.Status          `json:"status"`
	Reason                   string                    `json:"reason"`
	ProceedsAmount           *string                   `json:"proceeds_amount,omitempty"`
	RecipientName            string                    `json:"recipient_name"`
	DisposalDate             *string                   `json:"disposal_date"`
	CurrentApprovalRequestID *uuid.UUID                `json:"current_approval_request_id"`
	RequestedBy              uuid.UUID                 `json:"requested_by"`
	RequestedByName          string                    `json:"requested_by_name"`
	SubmittedAt              *time.Time                `json:"submitted_at"`
	ApprovedAt               *time.Time                `json:"approved_at"`
	CompletedAt              *time.Time                `json:"completed_at"`
	Version                  int32                     `json:"version"`
	CreatedAt                time.Time                 `json:"created_at"`
	UpdatedAt                time.Time                 `json:"updated_at"`
}

// disposalView renders disposals for the caller in ctx. Monetary fields
// (acquisition_cost, proceeds_amount) are redacted (nil and omitted) for
// records where the caller lacks asset.cost.read (spec 3.9, layer 4).
func disposalView(ctx context.Context) func(disposals.Disposal) disposalJSON {
	g := authz.GrantsFrom(ctx)
	return func(d disposals.Disposal) disposalJSON {
		out := disposalJSON{
			ID:                       d.ID,
			DisposalNo:               d.DisposalNo,
			CompanyID:                d.CompanyID,
			SiteID:                   d.SiteID,
			SiteCode:                 d.SiteCode,
			SiteName:                 d.SiteName,
			DepartmentID:             d.DepartmentID,
			DepartmentName:           d.DepartmentName,
			AssetID:                  d.AssetID,
			AssetCode:                d.AssetCode,
			AssetName:                d.AssetName,
			AssetStatus:              d.AssetStatus,
			CategoryID:               d.CategoryID,
			CategoryName:             d.CategoryName,
			LocationName:             d.LocationName,
			ComponentCount:           d.ComponentCount,
			Method:                   d.Method,
			ComponentAction:          d.ComponentAction,
			Status:                   d.Status,
			Reason:                   d.Reason,
			RecipientName:            d.RecipientName,
			DisposalDate:             d.DisposalDate,
			CurrentApprovalRequestID: d.CurrentApprovalRequestID,
			RequestedBy:              d.RequestedBy,
			RequestedByName:          d.RequestedByName,
			SubmittedAt:              d.SubmittedAt,
			ApprovedAt:               d.ApprovedAt,
			CompletedAt:              d.CompletedAt,
			Version:                  d.Version,
			CreatedAt:                d.CreatedAt,
			UpdatedAt:                d.UpdatedAt,
		}
		if g.Can(authz.AssetCostRead, authz.Record{
			CompanyIDs:   []uuid.UUID{d.CompanyID},
			SiteIDs:      []uuid.UUID{d.SiteID},
			DepartmentID: d.DepartmentID,
		}) {
			out.AcquisitionCost = d.AcquisitionCost
			out.ProceedsAmount = d.ProceedsAmount
		}
		return out
	}
}

// ------------------------------------------------------------------ bodies

type createDisposalBody struct {
	AssetID         *string `json:"asset_id"`
	Method          *string `json:"method"`
	ComponentAction *string `json:"component_action"`
	Reason          *string `json:"reason"`
	ProceedsAmount  *string `json:"proceeds_amount"`
	RecipientName   *string `json:"recipient_name"`
	DisposalDate    *string `json:"disposal_date"`
}

type disposalVersionBody struct {
	Version *int32 `json:"version"`
}

// ---------------------------------------------------------------- handlers

func (h disposalHandlers) list(w http.ResponseWriter, r *http.Request) {
	errs := organization.FieldErrors{}
	q := r.URL.Query()
	var filter disposals.ListFilter

	if raw := q.Get("status"); raw != "" {
		st := disposals.Status(raw)
		if !st.Valid() {
			errs["status"] = "invalid"
		} else {
			filter.Status = st
		}
	}
	if raw := q.Get("method"); raw != "" {
		m := disposals.Method(raw)
		if !m.Valid() {
			errs["method"] = "invalid"
		} else {
			filter.Method = m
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
	if raw := q.Get("asset_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil || id == uuid.Nil {
			errs["asset_id"] = "invalid"
		} else {
			filter.AssetID = id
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
	limit := disposals.DefaultListLimit
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > disposals.MaxListLimit {
			errs["limit"] = "invalid"
		} else {
			filter.Limit = n
			limit = n
		}
	}
	if raw := q.Get("offset"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 || n > disposals.MaxOffset {
			errs["offset"] = "invalid"
		} else {
			filter.Offset = n
		}
	}
	if !validOrReport400(w, errs) {
		return
	}

	res, err := h.store.List(r.Context(), disposalReadScope(r), filter)
	if err != nil {
		h.fail(w, r, err)
		return
	}

	render := disposalView(r.Context())
	items := make([]disposalJSON, 0, len(res.Items))
	for _, d := range res.Items {
		items = append(items, render(d))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"summary": disposalSummaryJSON{
			TotalDraft:    res.Summary.TotalDraft,
			TotalPending:  res.Summary.TotalPending,
			TotalApproved: res.Summary.TotalApproved,
			TotalRejected: res.Summary.TotalRejected,
		},
		"items":  items,
		"total":  res.Total,
		"limit":  limit,
		"offset": filter.Offset,
	})
}

func (h disposalHandlers) get(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	d, err := h.store.Get(r.Context(), disposalReadScope(r), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, disposalView(r.Context())(d))
}

func (h disposalHandlers) create(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	var body createDisposalBody
	if !decodeBody(w, r, &body) {
		return
	}

	errs := organization.FieldErrors{}
	var in disposals.CreateInput
	if id := parseOptionalUUIDField(errs, "asset_id", body.AssetID); id != nil {
		in.AssetID = *id
	}
	in.Method = disposals.Method(deref(body.Method))
	in.ComponentAction = disposals.ComponentAction(deref(body.ComponentAction))
	in.Reason = deref(body.Reason)
	in.ProceedsAmount = body.ProceedsAmount
	in.RecipientName = deref(body.RecipientName)
	in.DisposalDate = body.DisposalDate

	if err := in.Validate(); err != nil {
		var valErr *disposals.ValidationError
		if errors.As(err, &valErr) {
			errs = merge(errs, organization.FieldErrors(valErr.Fields))
		}
	}
	if !validOrReport(w, errs) {
		return
	}

	d, err := h.store.Create(r.Context(), disposalCreateAssetScope(r), actor, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, disposalView(r.Context())(d))
}

func (h disposalHandlers) submit(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body disposalVersionBody
	if !decodeBody(w, r, &body) {
		return
	}

	errs := organization.FieldErrors{}
	requireVersion(errs, body.Version)
	if !validOrReport(w, errs) {
		return
	}

	d, err := h.store.Submit(r.Context(), disposalWriteScope(r), actor, id, *body.Version)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, disposalView(r.Context())(d))
}

func (h disposalHandlers) cancel(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body disposalVersionBody
	if !decodeBody(w, r, &body) {
		return
	}

	errs := organization.FieldErrors{}
	requireVersion(errs, body.Version)
	if !validOrReport(w, errs) {
		return
	}

	d, err := h.store.Cancel(r.Context(), disposalWriteScope(r), actor, id, *body.Version)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, disposalView(r.Context())(d))
}

func (h disposalHandlers) fail(w http.ResponseWriter, r *http.Request, err error) {
	var valErr *disposals.ValidationError
	switch {
	case errors.Is(err, disposals.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not_found")
	case errors.As(err, &valErr):
		validOrReport(w, organization.FieldErrors(valErr.Fields))
	case errors.Is(err, disposals.ErrValidation):
		writeErr(w, http.StatusUnprocessableEntity, "validation_failed")
	case errors.Is(err, disposals.ErrVersionConflict):
		writeErr(w, http.StatusConflict, "version_conflict")
	case errors.Is(err, disposals.ErrInvalidStatus):
		writeErr(w, http.StatusConflict, "invalid_status")
	case errors.Is(err, disposals.ErrNoApprovalRule):
		writeErr(w, http.StatusConflict, "no_approval_rule")
	case errors.Is(err, disposals.ErrAssetAlreadyDisposed):
		writeErr(w, http.StatusConflict, "asset_already_disposed")
	case errors.Is(err, disposals.ErrAssetInActiveDisposal):
		writeErr(w, http.StatusConflict, "asset_in_active_disposal")
	case errors.Is(err, approvals.ErrAlreadyPending):
		writeErr(w, http.StatusConflict, "already_pending")
	case errors.Is(err, approvals.ErrSelfApproval):
		writeErr(w, http.StatusForbidden, "self_approval_forbidden")
	case errors.Is(err, disposals.ErrBusy):
		w.Header().Set("Retry-After", "1")
		writeErr(w, http.StatusServiceUnavailable, "busy")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		writeErr(w, http.StatusServiceUnavailable, "unavailable")
	default:
		h.log.ErrorContext(r.Context(), "disposal request failed",
			slog.String("method", r.Method), slog.String("path", r.URL.Path), slog.Any("error", err))
		writeErr(w, http.StatusInternalServerError, "internal")
	}
}
