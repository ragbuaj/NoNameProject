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
	"github.com/ragbuaj/NoNameProject/backend/internal/db/transfers"
)

// Transfers is the store the cross-site asset transfer HTTP handlers use
// (*transfers.Store in production, a fake in unit tests).
type Transfers interface {
	List(ctx context.Context, scope authz.Scoped, filter transfers.ListFilter) (transfers.ListResult, error)
	Get(ctx context.Context, scope authz.Scoped, id uuid.UUID) (transfers.TransferDetail, error)
	Create(ctx context.Context, assetScope authz.Scoped, actor uuid.UUID, in transfers.CreateInput) (transfers.TransferDetail, error)
	Submit(ctx context.Context, originScope authz.Scoped, actor, id uuid.UUID, version int32) (transfers.TransferDetail, error)
	Ship(ctx context.Context, originScope authz.Scoped, actor, id uuid.UUID, in transfers.ShipInput) (transfers.TransferDetail, error)
	Receive(ctx context.Context, destScope authz.Scoped, actor, id uuid.UUID, in transfers.ReceiveInput) (transfers.TransferDetail, error)
	Cancel(ctx context.Context, originScope authz.Scoped, actor, id uuid.UUID, version int32) (transfers.TransferDetail, error)
}

var _ Transfers = (*transfers.Store)(nil)

// maxTransferBodyBytes allows up to MaxLines (50) lines with notes and handover text.
const maxTransferBodyBytes = 128 << 10

type transferHandlers struct {
	store Transfers
	log   *slog.Logger
}

func (h transferHandlers) register(rs *routes) {
	read := heldAny(authz.AssetTransferRequest, authz.AssetManage, authz.AssetRead)
	write := heldAny(authz.AssetTransferRequest, authz.AssetManage)

	rs.handle("GET /api/v1/transfers", read, plain(h.list))
	rs.handle("POST /api/v1/transfers", write, h.create)
	rs.handle("GET /api/v1/transfers/{id}", read, plain(h.get))
	rs.handle("POST /api/v1/transfers/{id}/submit", write, h.submit)
	rs.handle("POST /api/v1/transfers/{id}/ship", write, h.ship)
	rs.handle("POST /api/v1/transfers/{id}/receive", write, h.receive)
	rs.handle("POST /api/v1/transfers/{id}/cancel", write, h.cancel)
}

func transferReadScope(r *http.Request) authz.Scoped {
	g := authz.GrantsFrom(r.Context())
	return g.Filter(authz.AssetTransferRequest, transfers.Data("t")).
		Or(g.Filter(authz.AssetManage, transfers.Data("t"))).
		Or(g.Filter(authz.AssetRead, transfers.Data("t")))
}

func transferCreateAssetScope(r *http.Request) authz.Scoped {
	g := authz.GrantsFrom(r.Context())
	return g.Filter(authz.AssetTransferRequest, assets.Data("a")).
		Or(g.Filter(authz.AssetManage, assets.Data("a")))
}

func transferOriginScope(r *http.Request) authz.Scoped {
	g := authz.GrantsFrom(r.Context())
	return g.Filter(authz.AssetTransferRequest, transfers.OriginData("t")).
		Or(g.Filter(authz.AssetManage, transfers.OriginData("t")))
}

func transferDestinationScope(r *http.Request) authz.Scoped {
	g := authz.GrantsFrom(r.Context())
	return g.Filter(authz.AssetTransferRequest, transfers.DestinationData("t")).
		Or(g.Filter(authz.AssetManage, transfers.DestinationData("t")))
}

// ------------------------------------------------------------------ JSON

type transferSummaryJSON struct {
	TotalDraft     int `json:"total_draft"`
	TotalPending   int `json:"total_pending"`
	TotalApproved  int `json:"total_approved"`
	TotalInTransit int `json:"total_in_transit"`
	TotalReceived  int `json:"total_received"`
}

type transferJSON struct {
	ID                       uuid.UUID        `json:"id"`
	TransferNo               string           `json:"transfer_no"`
	CompanyID                uuid.UUID        `json:"company_id"`
	FromSiteID               uuid.UUID        `json:"from_site_id"`
	FromSiteCode             string           `json:"from_site_code"`
	FromSiteName             string           `json:"from_site_name"`
	ToSiteID                 uuid.UUID        `json:"to_site_id"`
	ToSiteCode               string           `json:"to_site_code"`
	ToSiteName               string           `json:"to_site_name"`
	ToLocationID             uuid.UUID        `json:"to_location_id"`
	ToLocationName           string           `json:"to_location_name"`
	ToDepartmentID           *uuid.UUID       `json:"to_department_id"`
	ToDepartmentName         string           `json:"to_department_name"`
	ToCustodianEmployeeID    *uuid.UUID       `json:"to_custodian_employee_id"`
	ToCustodianName          string           `json:"to_custodian_name"`
	DepartmentID             *uuid.UUID       `json:"department_id"`
	DepartmentName           string           `json:"department_name"`
	Status                   transfers.Status `json:"status"`
	Reason                   string           `json:"reason"`
	ShippingRef              string           `json:"shipping_ref"`
	HandoverNotes            string           `json:"handover_notes"`
	CurrentApprovalRequestID *uuid.UUID       `json:"current_approval_request_id"`
	RequestedBy              uuid.UUID        `json:"requested_by"`
	RequestedByName          string           `json:"requested_by_name"`
	SubmittedAt              *time.Time       `json:"submitted_at"`
	ApprovedAt               *time.Time       `json:"approved_at"`
	ShippedAt                *time.Time       `json:"shipped_at"`
	ShippedBy                *uuid.UUID       `json:"shipped_by"`
	ShippedByName            string           `json:"shipped_by_name"`
	ReceivedAt               *time.Time       `json:"received_at"`
	ReceivedBy               *uuid.UUID       `json:"received_by"`
	ReceivedByName           string           `json:"received_by_name"`
	LineCount                int              `json:"line_count"`
	Version                  int32            `json:"version"`
	CreatedAt                time.Time        `json:"created_at"`
	UpdatedAt                time.Time        `json:"updated_at"`
}

type transferLineJSON struct {
	ID                      uuid.UUID  `json:"id"`
	TransferID              uuid.UUID  `json:"transfer_id"`
	AssetID                 uuid.UUID  `json:"asset_id"`
	AssetCode               string     `json:"asset_code"`
	AssetName               string     `json:"asset_name"`
	AssetStatus             string     `json:"asset_status"`
	ComponentCount          int        `json:"component_count"`
	FromLocationID          uuid.UUID  `json:"from_location_id"`
	FromLocationName        string     `json:"from_location_name"`
	FromDepartmentID        uuid.UUID  `json:"from_department_id"`
	FromDepartmentName      string     `json:"from_department_name"`
	FromCustodianEmployeeID *uuid.UUID `json:"from_custodian_employee_id"`
	FromCustodianName       string     `json:"from_custodian_name"`
	ShippedConditionID      *uuid.UUID `json:"shipped_condition_id"`
	ShippedConditionName    string     `json:"shipped_condition_name"`
	ReceivedConditionID     *uuid.UUID `json:"received_condition_id"`
	ReceivedConditionName   string     `json:"received_condition_name"`
	Notes                   string     `json:"notes"`
	CreatedAt               time.Time  `json:"created_at"`
}

type transferDetailJSON struct {
	transferJSON
	Lines []transferLineJSON `json:"lines"`
}

func toTransferJSON(tr transfers.Transfer) transferJSON {
	return transferJSON{
		ID:                       tr.ID,
		TransferNo:               tr.TransferNo,
		CompanyID:                tr.CompanyID,
		FromSiteID:               tr.FromSiteID,
		FromSiteCode:             tr.FromSiteCode,
		FromSiteName:             tr.FromSiteName,
		ToSiteID:                 tr.ToSiteID,
		ToSiteCode:               tr.ToSiteCode,
		ToSiteName:               tr.ToSiteName,
		ToLocationID:             tr.ToLocationID,
		ToLocationName:           tr.ToLocationName,
		ToDepartmentID:           tr.ToDepartmentID,
		ToDepartmentName:         tr.ToDepartmentName,
		ToCustodianEmployeeID:    tr.ToCustodianEmployeeID,
		ToCustodianName:          tr.ToCustodianName,
		DepartmentID:             tr.DepartmentID,
		DepartmentName:           tr.DepartmentName,
		Status:                   tr.Status,
		Reason:                   tr.Reason,
		ShippingRef:              tr.ShippingRef,
		HandoverNotes:            tr.HandoverNotes,
		CurrentApprovalRequestID: tr.CurrentApprovalRequestID,
		RequestedBy:              tr.RequestedBy,
		RequestedByName:          tr.RequestedByName,
		SubmittedAt:              tr.SubmittedAt,
		ApprovedAt:               tr.ApprovedAt,
		ShippedAt:                tr.ShippedAt,
		ShippedBy:                tr.ShippedBy,
		ShippedByName:            tr.ShippedByName,
		ReceivedAt:               tr.ReceivedAt,
		ReceivedBy:               tr.ReceivedBy,
		ReceivedByName:           tr.ReceivedByName,
		LineCount:                tr.LineCount,
		Version:                  tr.Version,
		CreatedAt:                tr.CreatedAt,
		UpdatedAt:                tr.UpdatedAt,
	}
}

func toTransferDetailJSON(d transfers.TransferDetail) transferDetailJSON {
	lines := make([]transferLineJSON, 0, len(d.Lines))
	for _, ln := range d.Lines {
		lines = append(lines, transferLineJSON{
			ID:                      ln.ID,
			TransferID:              ln.TransferID,
			AssetID:                 ln.AssetID,
			AssetCode:               ln.AssetCode,
			AssetName:               ln.AssetName,
			AssetStatus:             ln.AssetStatus,
			ComponentCount:          ln.ComponentCount,
			FromLocationID:          ln.FromLocationID,
			FromLocationName:        ln.FromLocationName,
			FromDepartmentID:        ln.FromDepartmentID,
			FromDepartmentName:      ln.FromDepartmentName,
			FromCustodianEmployeeID: ln.FromCustodianEmployeeID,
			FromCustodianName:       ln.FromCustodianName,
			ShippedConditionID:      ln.ShippedConditionID,
			ShippedConditionName:    ln.ShippedConditionName,
			ReceivedConditionID:     ln.ReceivedConditionID,
			ReceivedConditionName:   ln.ReceivedConditionName,
			Notes:                   ln.Notes,
			CreatedAt:               ln.CreatedAt,
		})
	}
	return transferDetailJSON{
		transferJSON: toTransferJSON(d.Transfer),
		Lines:        lines,
	}
}

// ------------------------------------------------------------------ bodies

type createTransferLineBody struct {
	AssetID *string `json:"asset_id"`
	Notes   *string `json:"notes"`
}

type createTransferBody struct {
	ToSiteID              *string                  `json:"to_site_id"`
	ToLocationID          *string                  `json:"to_location_id"`
	ToDepartmentID        *string                  `json:"to_department_id"`
	ToCustodianEmployeeID *string                  `json:"to_custodian_employee_id"`
	Reason                *string                  `json:"reason"`
	Lines                 []createTransferLineBody `json:"lines"`
}

type transferVersionBody struct {
	Version *int32 `json:"version"`
}

type shipLineConditionBody struct {
	AssetID            *string `json:"asset_id"`
	ShippedConditionID *string `json:"shipped_condition_id"`
}

type shipTransferBody struct {
	Version        *int32                  `json:"version"`
	ShippingRef    *string                 `json:"shipping_ref"`
	LineConditions []shipLineConditionBody `json:"line_conditions"`
}

type receiveLineConditionBody struct {
	AssetID             *string `json:"asset_id"`
	ReceivedConditionID *string `json:"received_condition_id"`
	Notes               *string `json:"notes"`
}

type receiveTransferBody struct {
	Version        *int32                     `json:"version"`
	HandoverNotes  *string                    `json:"handover_notes"`
	LineConditions []receiveLineConditionBody `json:"line_conditions"`
}

// ---------------------------------------------------------------- handlers

func (h transferHandlers) list(w http.ResponseWriter, r *http.Request) {
	errs := organization.FieldErrors{}
	q := r.URL.Query()
	var filter transfers.ListFilter

	if raw := q.Get("status"); raw != "" {
		st := transfers.Status(raw)
		if !st.Valid() {
			errs["status"] = "invalid"
		} else {
			filter.Status = st
		}
	}
	if raw := q.Get("from_site_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil || id == uuid.Nil {
			errs["from_site_id"] = "invalid"
		} else {
			filter.FromSiteID = id
		}
	}
	if raw := q.Get("to_site_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil || id == uuid.Nil {
			errs["to_site_id"] = "invalid"
		} else {
			filter.ToSiteID = id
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
	if raw := q.Get("direction"); raw != "" {
		dir := transfers.Direction(raw)
		if !dir.Valid() {
			errs["direction"] = "invalid"
		} else {
			filter.Direction = dir
			if filter.SiteID == uuid.Nil && errs["site_id"] == "" {
				errs["site_id"] = "required"
			}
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
	limit := transfers.DefaultListLimit
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > transfers.MaxListLimit {
			errs["limit"] = "invalid"
		} else {
			filter.Limit = n
			limit = n
		}
	}
	if raw := q.Get("offset"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 || n > transfers.MaxOffset {
			errs["offset"] = "invalid"
		} else {
			filter.Offset = n
		}
	}
	if !validOrReport400(w, errs) {
		return
	}

	res, err := h.store.List(r.Context(), transferReadScope(r), filter)
	if err != nil {
		h.fail(w, r, err)
		return
	}

	items := make([]transferJSON, 0, len(res.Items))
	for _, tr := range res.Items {
		items = append(items, toTransferJSON(tr))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"summary": transferSummaryJSON{
			TotalDraft:     res.Summary.TotalDraft,
			TotalPending:   res.Summary.TotalPending,
			TotalApproved:  res.Summary.TotalApproved,
			TotalInTransit: res.Summary.TotalInTransit,
			TotalReceived:  res.Summary.TotalReceived,
		},
		"items":  items,
		"total":  res.Total,
		"limit":  limit,
		"offset": filter.Offset,
	})
}

func (h transferHandlers) get(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	d, err := h.store.Get(r.Context(), transferReadScope(r), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toTransferDetailJSON(d))
}

func (h transferHandlers) create(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	var body createTransferBody
	if !decodeBodyUpTo(w, r, &body, maxTransferBodyBytes) {
		return
	}

	errs := organization.FieldErrors{}
	var in transfers.CreateInput
	if id := parseOptionalUUIDField(errs, "to_site_id", body.ToSiteID); id != nil {
		in.ToSiteID = *id
	}
	if id := parseOptionalUUIDField(errs, "to_location_id", body.ToLocationID); id != nil {
		in.ToLocationID = *id
	}
	in.ToDepartmentID = parseOptionalUUIDField(errs, "to_department_id", body.ToDepartmentID)
	in.ToCustodianEmployeeID = parseOptionalUUIDField(errs, "to_custodian_employee_id", body.ToCustodianEmployeeID)
	in.Reason = deref(body.Reason)

	if len(body.Lines) > transfers.MaxLines {
		errs["lines"] = "too_many"
	} else {
		in.Lines = make([]transfers.CreateLineInput, len(body.Lines))
		for i, ln := range body.Lines {
			prefix := fmt.Sprintf("lines[%d]", i)
			if id := parseOptionalUUIDField(errs, prefix+".asset_id", ln.AssetID); id != nil {
				in.Lines[i].AssetID = *id
			}
			in.Lines[i].Notes = deref(ln.Notes)
		}
	}

	if err := in.Validate(); err != nil {
		var valErr *transfers.ValidationError
		if errors.As(err, &valErr) {
			errs = merge(errs, organization.FieldErrors(valErr.Fields))
		}
	}
	if !validOrReport(w, errs) {
		return
	}

	d, err := h.store.Create(r.Context(), transferCreateAssetScope(r), actor, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toTransferDetailJSON(d))
}

func (h transferHandlers) submit(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body transferVersionBody
	if !decodeBody(w, r, &body) {
		return
	}

	errs := organization.FieldErrors{}
	requireVersion(errs, body.Version)
	if !validOrReport(w, errs) {
		return
	}

	d, err := h.store.Submit(r.Context(), transferOriginScope(r), actor, id, *body.Version)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toTransferDetailJSON(d))
}

func (h transferHandlers) ship(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body shipTransferBody
	if !decodeBodyUpTo(w, r, &body, maxTransferBodyBytes) {
		return
	}

	errs := organization.FieldErrors{}
	requireVersion(errs, body.Version)

	var in transfers.ShipInput
	if body.Version != nil {
		in.Version = *body.Version
	}
	in.ShippingRef = deref(body.ShippingRef)
	if len(body.LineConditions) > transfers.MaxLines {
		errs["line_conditions"] = "too_many"
	} else {
		in.LineConditions = make([]transfers.ShipLineCondition, len(body.LineConditions))
		for i, lc := range body.LineConditions {
			prefix := fmt.Sprintf("line_conditions[%d]", i)
			if aid := parseOptionalUUIDField(errs, prefix+".asset_id", lc.AssetID); aid != nil {
				in.LineConditions[i].AssetID = *aid
			}
			in.LineConditions[i].ShippedConditionID = parseOptionalUUIDField(errs, prefix+".shipped_condition_id", lc.ShippedConditionID)
		}
	}

	if err := in.Validate(); err != nil {
		var valErr *transfers.ValidationError
		if errors.As(err, &valErr) {
			errs = merge(errs, organization.FieldErrors(valErr.Fields))
		}
	}
	if !validOrReport(w, errs) {
		return
	}

	d, err := h.store.Ship(r.Context(), transferOriginScope(r), actor, id, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toTransferDetailJSON(d))
}

func (h transferHandlers) receive(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body receiveTransferBody
	if !decodeBodyUpTo(w, r, &body, maxTransferBodyBytes) {
		return
	}

	errs := organization.FieldErrors{}
	requireVersion(errs, body.Version)

	var in transfers.ReceiveInput
	if body.Version != nil {
		in.Version = *body.Version
	}
	in.HandoverNotes = deref(body.HandoverNotes)
	if len(body.LineConditions) > transfers.MaxLines {
		errs["line_conditions"] = "too_many"
	} else {
		in.LineConditions = make([]transfers.ReceiveLineCondition, len(body.LineConditions))
		for i, lc := range body.LineConditions {
			prefix := fmt.Sprintf("line_conditions[%d]", i)
			if aid := parseOptionalUUIDField(errs, prefix+".asset_id", lc.AssetID); aid != nil {
				in.LineConditions[i].AssetID = *aid
			}
			in.LineConditions[i].ReceivedConditionID = parseOptionalUUIDField(errs, prefix+".received_condition_id", lc.ReceivedConditionID)
			in.LineConditions[i].Notes = deref(lc.Notes)
		}
	}

	if err := in.Validate(); err != nil {
		var valErr *transfers.ValidationError
		if errors.As(err, &valErr) {
			errs = merge(errs, organization.FieldErrors(valErr.Fields))
		}
	}
	if !validOrReport(w, errs) {
		return
	}

	d, err := h.store.Receive(r.Context(), transferDestinationScope(r), actor, id, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toTransferDetailJSON(d))
}

func (h transferHandlers) cancel(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body transferVersionBody
	if !decodeBody(w, r, &body) {
		return
	}

	errs := organization.FieldErrors{}
	requireVersion(errs, body.Version)
	if !validOrReport(w, errs) {
		return
	}

	d, err := h.store.Cancel(r.Context(), transferOriginScope(r), actor, id, *body.Version)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toTransferDetailJSON(d))
}

func (h transferHandlers) fail(w http.ResponseWriter, r *http.Request, err error) {
	var valErr *transfers.ValidationError
	switch {
	case errors.Is(err, transfers.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not_found")
	case errors.As(err, &valErr):
		validOrReport(w, organization.FieldErrors(valErr.Fields))
	case errors.Is(err, transfers.ErrSameSite):
		validOrReport(w, organization.FieldErrors{"to_site_id": "same_site"})
	case errors.Is(err, transfers.ErrValidation):
		writeErr(w, http.StatusUnprocessableEntity, "validation_failed")
	case errors.Is(err, transfers.ErrVersionConflict):
		writeErr(w, http.StatusConflict, "version_conflict")
	case errors.Is(err, transfers.ErrInvalidStatus):
		writeErr(w, http.StatusConflict, "invalid_status")
	case errors.Is(err, transfers.ErrNoApprovalRule):
		writeErr(w, http.StatusConflict, "no_approval_rule")
	case errors.Is(err, transfers.ErrAssetInActiveTransfer):
		writeErr(w, http.StatusConflict, "asset_in_active_transfer")
	case errors.Is(err, approvals.ErrAlreadyPending):
		writeErr(w, http.StatusConflict, "already_pending")
	case errors.Is(err, approvals.ErrSelfApproval):
		writeErr(w, http.StatusForbidden, "self_approval_forbidden")
	case errors.Is(err, transfers.ErrBusy):
		w.Header().Set("Retry-After", "1")
		writeErr(w, http.StatusServiceUnavailable, "busy")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		writeErr(w, http.StatusServiceUnavailable, "unavailable")
	default:
		h.log.ErrorContext(r.Context(), "transfer request failed",
			slog.String("method", r.Method), slog.String("path", r.URL.Path), slog.Any("error", err))
		writeErr(w, http.StatusInternalServerError, "internal")
	}
}
