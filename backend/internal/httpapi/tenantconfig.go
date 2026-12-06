package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/organization"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/tenantconfig"
)

// TenantConfig is the store the tenant configuration handlers use
// (*tenantconfig.Store in production, a fake in unit tests).
type TenantConfig interface {
	GetAssetCodeFormat(ctx context.Context) (tenantconfig.FormatConfig, error)
	PutAssetCodeFormat(ctx context.Context, version int32, f tenantconfig.Format) (tenantconfig.FormatConfig, error)

	ListConditions(ctx context.Context, active *bool) ([]tenantconfig.Condition, error)
	GetCondition(ctx context.Context, id uuid.UUID) (tenantconfig.Condition, error)
	CreateCondition(ctx context.Context, in tenantconfig.ConditionInput) (tenantconfig.Condition, error)
	UpdateCondition(ctx context.Context, id uuid.UUID, version int32, in tenantconfig.ConditionInput) (tenantconfig.Condition, error)
	DeleteCondition(ctx context.Context, id uuid.UUID) error

	ListFailureCodes(ctx context.Context, f tenantconfig.FailureCodeFilter) ([]tenantconfig.FailureCode, error)
	GetFailureCode(ctx context.Context, id uuid.UUID) (tenantconfig.FailureCode, error)
	CreateFailureCode(ctx context.Context, in tenantconfig.FailureCodeInput) (tenantconfig.FailureCode, error)
	UpdateFailureCode(ctx context.Context, id uuid.UUID, version int32, in tenantconfig.FailureCodeInput) (tenantconfig.FailureCode, error)
	DeleteFailureCode(ctx context.Context, id uuid.UUID) error
}

// tenantConfigHandlers serves the tenant configuration (docs/konfigurasi-tenant.md).
// It is tenant-level reference data (spec 3.9): the jobs that use it may
// read it, and only tenant.settings.manage over the whole tenant changes it.
type tenantConfigHandlers struct {
	store TenantConfig
	log   *slog.Logger
}

func (h tenantConfigHandlers) register(rs *routes) {
	manage := tenantWide(authz.TenantSettingsManage)
	formatRead := heldAny(authz.AssetRead, authz.AssetManage, authz.TenantSettingsManage)
	conditionRead := heldAny(authz.AssetRead, authz.AssetManage, authz.WORead, authz.DamageReportCreate, authz.TenantSettingsManage)
	failureRead := heldAny(authz.DamageReportCreate, authz.WORead, authz.WOCreate, authz.WOExecute, authz.TenantSettingsManage)

	rs.handle("GET /api/v1/asset-code-format", formatRead, plain(h.getFormat))
	rs.handle("PUT /api/v1/asset-code-format", manage, plain(h.putFormat))
	rs.handle("POST /api/v1/asset-code-format/preview", manage, plain(h.previewFormat))

	rs.handle("GET /api/v1/asset-conditions", conditionRead, plain(h.listConditions))
	rs.handle("POST /api/v1/asset-conditions", manage, plain(h.createCondition))
	rs.handle("GET /api/v1/asset-conditions/{id}", conditionRead, plain(h.getCondition))
	rs.handle("PUT /api/v1/asset-conditions/{id}", manage, plain(h.updateCondition))
	rs.handle("DELETE /api/v1/asset-conditions/{id}", manage, plain(h.deleteCondition))

	rs.handle("GET /api/v1/failure-codes", failureRead, plain(h.listFailureCodes))
	rs.handle("POST /api/v1/failure-codes", manage, plain(h.createFailureCode))
	rs.handle("GET /api/v1/failure-codes/{id}", failureRead, plain(h.getFailureCode))
	rs.handle("PUT /api/v1/failure-codes/{id}", manage, plain(h.updateFailureCode))
	rs.handle("DELETE /api/v1/failure-codes/{id}", manage, plain(h.deleteFailureCode))
}

// --- asset code format ---

type formatJSON struct {
	Format     string `json:"format"`
	NoWidth    int    `json:"no_width"`
	Version    int32  `json:"version"`
	Configured bool   `json:"configured"`
	// Example is the first code the format gives, for sample site HQ and
	// category IT, so the screen can show what the admin is getting.
	Example string `json:"example"`
}

const (
	sampleSite     = "HQ"
	sampleCategory = "IT"
)

func formatView(c tenantconfig.FormatConfig) formatJSON {
	return formatJSON{
		Format: c.Format.Pattern, NoWidth: c.Format.NoWidth, Version: c.Version, Configured: c.Configured,
		Example: c.Format.Render(sampleSite, sampleCategory, 1),
	}
}

type formatBody struct {
	Format  *string `json:"format"`
	NoWidth *int    `json:"no_width"`
	Version *int32  `json:"version"`
}

func formatInput(b formatBody) (tenantconfig.Format, organization.FieldErrors) {
	f := tenantconfig.Format{Pattern: deref(b.Format)}
	errs := organization.FieldErrors{}
	if b.NoWidth == nil {
		errs["no_width"] = "required"
	} else {
		f.NoWidth = *b.NoWidth
	}
	for k, v := range f.Validate() {
		errs[k] = v
	}
	return f, errs
}

func (h tenantConfigHandlers) getFormat(w http.ResponseWriter, r *http.Request) {
	c, err := h.store.GetAssetCodeFormat(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, formatView(c))
}

// putFormat: version 0 means "still the default"; later versions are >= 1.
func (h tenantConfigHandlers) putFormat(w http.ResponseWriter, r *http.Request) {
	var b formatBody
	if !decodeBody(w, r, &b) {
		return
	}
	f, errs := formatInput(b)
	switch {
	case b.Version == nil:
		errs["version"] = "required"
	case *b.Version < 0:
		errs["version"] = "invalid"
	}
	if !validOrReport(w, errs) {
		return
	}
	c, err := h.store.PutAssetCodeFormat(r.Context(), *b.Version, f)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, formatView(c))
}

type previewBody struct {
	Format       *string `json:"format"`
	NoWidth      *int    `json:"no_width"`
	SiteCode     *string `json:"site_code"`
	CategoryCode *string `json:"category_code"`
}

// previewFormat shows the first code a draft format would give, without
// saving it. It needs no store: the same Format.Render the generator uses.
func (h tenantConfigHandlers) previewFormat(w http.ResponseWriter, r *http.Request) {
	var b previewBody
	if !decodeBody(w, r, &b) {
		return
	}
	f, errs := formatInput(formatBody{Format: b.Format, NoWidth: b.NoWidth})
	site, category := sampleSite, sampleCategory
	if b.SiteCode != nil {
		site = *b.SiteCode
	}
	if b.CategoryCode != nil {
		category = *b.CategoryCode
	}
	if !tenantconfig.ValidPart(site) {
		errs["site_code"] = "invalid_format"
	}
	if !tenantconfig.ValidPart(category) {
		errs["category_code"] = "invalid_format"
	}
	if !validOrReport(w, errs) {
		return
	}
	code := f.Render(site, category, 1)
	if len(code) > tenantconfig.MaxCodeLen {
		errs["format"] = "code_too_long"
		validOrReport(w, errs)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"code": code, "next": f.Render(site, category, 2)})
}

// --- conditions ---

type conditionJSON struct {
	ID        uuid.UUID `json:"id"`
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	Severity  int       `json:"severity"`
	IsActive  bool      `json:"is_active"`
	Version   int32     `json:"version"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func conditionView(c tenantconfig.Condition) conditionJSON {
	return conditionJSON{c.ID, c.Code, c.Name, c.Severity, c.IsActive, c.Version, c.CreatedAt, c.UpdatedAt}
}

// conditionBody: pointers so that a PUT leaving a field out cannot wipe it.
// Code is accepted on create only; DisallowUnknownFields is not enough
// (one struct), so update refuses it explicitly.
type conditionBody struct {
	Code     *string `json:"code"`
	Name     *string `json:"name"`
	Severity *int    `json:"severity"`
	IsActive *bool   `json:"is_active"`
	Version  *int32  `json:"version"`
}

func conditionInput(b conditionBody, withCode bool) (tenantconfig.ConditionInput, organization.FieldErrors) {
	in := tenantconfig.ConditionInput{Code: deref(b.Code), Name: deref(b.Name), IsActive: b.IsActive == nil || *b.IsActive}
	if b.Severity != nil {
		in.Severity = *b.Severity
	}
	errs := organization.FieldErrors(in.Validate(withCode))
	if b.Severity == nil {
		errs["severity"] = "required"
	}
	if b.Name == nil {
		errs["name"] = "required"
	}
	return in, errs
}

func (h tenantConfigHandlers) listConditions(w http.ResponseWriter, r *http.Request) {
	active, errs := activeParam(r)
	if !validOrReport400(w, errs) {
		return
	}
	items, err := h.store.ListConditions(r.Context(), active)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": mapSlice(items, conditionView)})
}

func (h tenantConfigHandlers) getCondition(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	c, err := h.store.GetCondition(r.Context(), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, conditionView(c))
}

func (h tenantConfigHandlers) createCondition(w http.ResponseWriter, r *http.Request) {
	var b conditionBody
	if !decodeBody(w, r, &b) {
		return
	}
	in, errs := conditionInput(b, true)
	if b.Version != nil {
		errs["version"] = "not_allowed"
	}
	if !validOrReport(w, errs) {
		return
	}
	c, err := h.store.CreateCondition(r.Context(), in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, conditionView(c))
}

func (h tenantConfigHandlers) updateCondition(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var b conditionBody
	if !decodeBody(w, r, &b) {
		return
	}
	in, errs := conditionInput(b, false)
	if b.Code != nil {
		errs["code"] = "not_allowed"
	}
	requireVersion(errs, b.Version)
	requireActive(errs, b.IsActive)
	if !validOrReport(w, errs) {
		return
	}
	c, err := h.store.UpdateCondition(r.Context(), id, *b.Version, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, conditionView(c))
}

func (h tenantConfigHandlers) deleteCondition(w http.ResponseWriter, r *http.Request) {
	h.remove(w, r, h.store.DeleteCondition)
}

// --- failure codes ---

type failureCodeJSON struct {
	ID        uuid.UUID         `json:"id"`
	Kind      tenantconfig.Kind `json:"kind"`
	ParentID  *uuid.UUID        `json:"parent_id"`
	Code      string            `json:"code"`
	Name      string            `json:"name"`
	IsActive  bool              `json:"is_active"`
	Version   int32             `json:"version"`
	CreatedAt time.Time         `json:"created_at"`
	UpdatedAt time.Time         `json:"updated_at"`
}

func failureCodeView(f tenantconfig.FailureCode) failureCodeJSON {
	return failureCodeJSON{f.ID, f.Kind, f.ParentID, f.Code, f.Name, f.IsActive, f.Version, f.CreatedAt, f.UpdatedAt}
}

type failureCodeBody struct {
	Kind     *tenantconfig.Kind `json:"kind"`
	ParentID *uuid.UUID         `json:"parent_id"`
	Code     *string            `json:"code"`
	Name     *string            `json:"name"`
	IsActive *bool              `json:"is_active"`
	Version  *int32             `json:"version"`
}

func failureCodeInput(b failureCodeBody, onCreate bool) (tenantconfig.FailureCodeInput, organization.FieldErrors) {
	in := tenantconfig.FailureCodeInput{
		ParentID: b.ParentID, Code: deref(b.Code), Name: deref(b.Name), IsActive: b.IsActive == nil || *b.IsActive,
	}
	if b.Kind != nil {
		in.Kind = *b.Kind
	}
	errs := organization.FieldErrors(in.Validate(onCreate))
	if b.Code == nil {
		errs["code"] = "required"
	}
	if b.Name == nil {
		errs["name"] = "required"
	}
	return in, errs
}

func (h tenantConfigHandlers) listFailureCodes(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var f tenantconfig.FailureCodeFilter
	active, errs := activeParam(r)
	f.Active = active
	switch k := tenantconfig.Kind(q.Get("kind")); k {
	case "", tenantconfig.KindSymptom, tenantconfig.KindCause, tenantconfig.KindAction:
		f.Kind = k
	default:
		errs["kind"] = "invalid"
	}
	if raw := q.Get("parent_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil || id == uuid.Nil {
			errs["parent_id"] = "invalid"
		}
		f.ParentID = &id
	}
	if !validOrReport400(w, errs) {
		return
	}
	items, err := h.store.ListFailureCodes(r.Context(), f)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": mapSlice(items, failureCodeView)})
}

func (h tenantConfigHandlers) getFailureCode(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	f, err := h.store.GetFailureCode(r.Context(), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, failureCodeView(f))
}

func (h tenantConfigHandlers) createFailureCode(w http.ResponseWriter, r *http.Request) {
	var b failureCodeBody
	if !decodeBody(w, r, &b) {
		return
	}
	in, errs := failureCodeInput(b, true)
	if b.Version != nil {
		errs["version"] = "not_allowed"
	}
	if !validOrReport(w, errs) {
		return
	}
	f, err := h.store.CreateFailureCode(r.Context(), in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, failureCodeView(f))
}

// updateFailureCode: where a code hangs (kind, parent) is fixed on create.
func (h tenantConfigHandlers) updateFailureCode(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var b failureCodeBody
	if !decodeBody(w, r, &b) {
		return
	}
	in, errs := failureCodeInput(b, false)
	if b.Kind != nil {
		errs["kind"] = "not_allowed"
	}
	if b.ParentID != nil {
		errs["parent_id"] = "not_allowed"
	}
	requireVersion(errs, b.Version)
	requireActive(errs, b.IsActive)
	if !validOrReport(w, errs) {
		return
	}
	f, err := h.store.UpdateFailureCode(r.Context(), id, *b.Version, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, failureCodeView(f))
}

func (h tenantConfigHandlers) deleteFailureCode(w http.ResponseWriter, r *http.Request) {
	h.remove(w, r, h.store.DeleteFailureCode)
}

// --- shared ---

func (h tenantConfigHandlers) remove(w http.ResponseWriter, r *http.Request, del func(context.Context, uuid.UUID) error) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := del(r.Context(), id); err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func activeParam(r *http.Request) (*bool, organization.FieldErrors) {
	errs := organization.FieldErrors{}
	switch raw := r.URL.Query().Get("active"); raw {
	case "":
		return nil, errs
	case "true", "false":
		active := raw == "true"
		return &active, errs
	}
	errs["active"] = "invalid"
	return nil, errs
}

// validOrReport400: a bad query string is a 400, not a 422 body error.
func validOrReport400(w http.ResponseWriter, errs organization.FieldErrors) bool {
	if len(errs) == 0 {
		return true
	}
	writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid_request", Fields: errs})
	return false
}

func (h tenantConfigHandlers) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, tenantconfig.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not_found")
	case errors.Is(err, tenantconfig.ErrCodeTaken):
		writeJSON(w, http.StatusConflict, errorResponse{Error: "code_taken", Fields: organization.FieldErrors{"code": "taken"}})
	case errors.Is(err, tenantconfig.ErrVersionConflict):
		writeErr(w, http.StatusConflict, "version_conflict")
	case errors.Is(err, tenantconfig.ErrInUse):
		writeErr(w, http.StatusConflict, "in_use")
	case errors.Is(err, tenantconfig.ErrBadParent):
		writeJSON(w, http.StatusUnprocessableEntity, errorResponse{Error: "validation_failed", Fields: organization.FieldErrors{"parent_id": "invalid"}})
	case errors.Is(err, tenantconfig.ErrBusy):
		w.Header().Set("Retry-After", "1")
		writeErr(w, http.StatusServiceUnavailable, "busy")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		writeErr(w, http.StatusServiceUnavailable, "unavailable")
	default:
		h.log.ErrorContext(r.Context(), "tenant config request failed",
			slog.String("method", r.Method), slog.String("path", r.URL.Path), slog.Any("error", err))
		writeErr(w, http.StatusInternalServerError, "internal")
	}
}
