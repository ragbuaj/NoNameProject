package httpapi

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/assets"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/organization"
)

// Assets is the asset store the handlers use (*assets.Store in production,
// a fake in unit tests).
type Assets interface {
	List(ctx context.Context, scope authz.Scoped, f assets.Filter) (assets.Page, error)
	Export(ctx context.Context, scope authz.Scoped, f assets.Filter) ([]assets.Asset, bool, error)
	Get(ctx context.Context, scope authz.Scoped, id uuid.UUID) (assets.Asset, error)
	ListEvents(ctx context.Context, scope authz.Scoped, id uuid.UUID, after uuid.UUID, limit int) (assets.EventPage, error)
	Create(ctx context.Context, actor uuid.UUID, in assets.Input) (assets.Asset, error)
	Update(ctx context.Context, actor, id uuid.UUID, version int32, in assets.Input) (assets.Asset, error)
	Install(ctx context.Context, actor, id uuid.UUID, version int32, parentID uuid.UUID) (assets.Asset, error)
	Remove(ctx context.Context, actor, id uuid.UUID, version int32, status string) (assets.Asset, error)
}

// maxAssetBodyBytes: an asset carries up to 64 KB of custom fields.
const maxAssetBodyBytes = 96 << 10

// assetHandlers serves /api/v1/assets. Reads are limited to what the caller's
// asset.read grants reach (site of the location, department, custodian);
// writes check asset.manage on the records they touch inside the store.
type assetHandlers struct {
	store Assets
	log   *slog.Logger
}

func (h assetHandlers) register(rs *routes) {
	read := held(authz.AssetRead)
	manage := held(authz.AssetManage)

	rs.handle("GET /api/v1/assets", read, plain(h.list))
	rs.handle("GET /api/v1/assets/export", read, h.export)
	rs.handle("POST /api/v1/assets", manage, h.create)
	rs.handle("GET /api/v1/assets/{id}", read, plain(h.get))
	rs.handle("PUT /api/v1/assets/{id}", manage, h.update)
	rs.handle("GET /api/v1/assets/{id}/events", read, plain(h.events))
	rs.handle("POST /api/v1/assets/{id}/install", manage, h.install)
	rs.handle("POST /api/v1/assets/{id}/remove", manage, h.remove)
}

type assetRefJSON struct {
	ID   uuid.UUID `json:"id"`
	Code string    `json:"code,omitempty"`
	Name string    `json:"name"`
}

type assetJSON struct {
	ID             uuid.UUID                  `json:"id"`
	Code           string                     `json:"asset_code"`
	Name           string                     `json:"name"`
	Category       assetRefJSON               `json:"category"`
	Parent         *assetRefJSON              `json:"parent,omitempty"`
	CompanyID      uuid.UUID                  `json:"company_id"`
	Site           assetRefJSON               `json:"site"`
	Location       assetRefJSON               `json:"location"`
	Department     assetRefJSON               `json:"department"`
	Custodian      *assetRefJSON              `json:"custodian,omitempty"`
	Supplier       *assetRefJSON              `json:"supplier,omitempty"`
	ServiceVendor  *assetRefJSON              `json:"service_vendor,omitempty"`
	Status         string                     `json:"status"`
	Condition      *assetRefJSON              `json:"condition,omitempty"`
	IsTool         bool                       `json:"is_tool"`
	Cost           *string                    `json:"acquisition_cost,omitempty"`
	AcquiredAt     *string                    `json:"acquired_at"`
	CustomFields   map[string]json.RawMessage `json:"custom_fields"`
	Version        int32                      `json:"version"`
	ComponentCount int                        `json:"component_count"`
	CreatedAt      time.Time                  `json:"created_at"`
	UpdatedAt      time.Time                  `json:"updated_at"`
}

func optRef(id *uuid.UUID, name string) *assetRefJSON {
	if id == nil {
		return nil
	}
	return &assetRefJSON{ID: *id, Name: name}
}

// assetView renders assets for the caller in ctx. The cost is left out
// entirely (not null) for assets the caller may not see the cost of, so a
// client cannot mistake "hidden" for "none" (spec 3.9, layer 4).
func assetView(ctx context.Context) func(assets.Asset) assetJSON {
	g := authz.GrantsFrom(ctx)
	return func(a assets.Asset) assetJSON {
		out := assetJSON{
			ID: a.ID, Code: a.Code, Name: a.Name,
			Category:   assetRefJSON{ID: a.CategoryID, Code: a.CategoryCode, Name: a.CategoryName},
			CompanyID:  a.CompanyID,
			Site:       assetRefJSON{ID: a.SiteID, Code: a.SiteCode, Name: a.SiteName},
			Location:   assetRefJSON{ID: a.LocationID, Name: a.LocationName},
			Department: assetRefJSON{ID: a.DepartmentID, Name: a.DepartmentName},
			Custodian:  optRef(a.CustodianID, a.CustodianName), Supplier: optRef(a.SupplierID, a.SupplierName),
			ServiceVendor: optRef(a.ServiceID, a.ServiceName), Condition: optRef(a.ConditionID, a.ConditionName),
			Status: a.Status, IsTool: a.IsTool, AcquiredAt: a.AcquiredAt, CustomFields: a.CustomFields,
			Version: a.Version, ComponentCount: a.Components, CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
		}
		if a.ParentID != nil {
			out.Parent = &assetRefJSON{ID: *a.ParentID, Code: a.ParentCode, Name: a.ParentName}
		}
		if out.CustomFields == nil {
			out.CustomFields = map[string]json.RawMessage{}
		}
		if g.Can(authz.AssetCostRead, a.Record()) {
			out.Cost = a.Cost
		}
		return out
	}
}

// optionalString tells a JSON field that is absent (Set false) from one that
// is null (Set true, Value nil).
type optionalString struct {
	Set   bool
	Value *string
}

func (o *optionalString) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		o.Value = nil
		return nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	o.Value = &s
	return nil
}

// assetBody: optional fields tell absent from null, so that a PUT leaving
// a field out cannot wipe it.
type assetBody struct {
	Name         *string                     `json:"name"`
	CategoryID   *uuid.UUID                  `json:"category_id"`
	ParentID     *uuid.UUID                  `json:"parent_asset_id"`
	LocationID   *uuid.UUID                  `json:"location_id"`
	DepartmentID *uuid.UUID                  `json:"department_id"`
	CustodianID  optionalUUID                `json:"custodian_employee_id"`
	SupplierID   optionalUUID                `json:"supplier_vendor_id"`
	ServiceID    optionalUUID                `json:"service_vendor_id"`
	ConditionID  optionalUUID                `json:"condition_id"`
	Status       *string                     `json:"status"`
	IsTool       *bool                       `json:"is_tool"`
	Cost         optionalString              `json:"acquisition_cost"`
	AcquiredAt   optionalString              `json:"acquired_at"`
	CustomFields *map[string]json.RawMessage `json:"custom_fields"`
	Version      *int32                      `json:"version"`
}

func assetInput(b assetBody, creating bool) (assets.Input, organization.FieldErrors) {
	in := assets.Input{
		Name: deref(b.Name), Status: deref(b.Status), IsTool: b.IsTool != nil && *b.IsTool,
		CustodianID: b.CustodianID.Value, SupplierID: b.SupplierID.Value, ServiceID: b.ServiceID.Value,
		ConditionID: b.ConditionID.Value, CostSet: b.Cost.Set, Cost: b.Cost.Value, AcquiredAt: b.AcquiredAt.Value,
		ParentID: b.ParentID,
	}
	if b.CategoryID != nil {
		in.CategoryID = *b.CategoryID
	}
	if b.LocationID != nil {
		in.LocationID = *b.LocationID
	}
	if b.DepartmentID != nil {
		in.DepartmentID = *b.DepartmentID
	}
	if b.CustomFields != nil {
		in.CustomFields = *b.CustomFields
	}
	errs := organization.FieldErrors(in.Validate(creating))
	if b.Name == nil {
		errs["name"] = "required"
	}
	return in, errs
}

// requireAll: PUT replaces the record, so a field left out must not quietly
// erase what is stored. The cost is the one exception, for callers who may
// not see it: left out means kept.
func requireAll(errs organization.FieldErrors, b assetBody) {
	required := map[string]bool{
		"location_id": b.LocationID != nil, "department_id": b.DepartmentID != nil, "status": b.Status != nil,
		"is_tool": b.IsTool != nil, "custom_fields": b.CustomFields != nil,
		"custodian_employee_id": b.CustodianID.Set, "supplier_vendor_id": b.SupplierID.Set,
		"service_vendor_id": b.ServiceID.Set, "condition_id": b.ConditionID.Set, "acquired_at": b.AcquiredAt.Set,
	}
	for field, ok := range required {
		if !ok {
			errs[field] = "required"
		}
	}
	requireVersion(errs, b.Version)
	if b.CategoryID != nil {
		errs["category_id"] = "not_allowed"
	}
	if b.ParentID != nil {
		errs["parent_asset_id"] = "not_allowed"
	}
}

// assetFilter reads the list and export query. Paging is read by the list
// handler only.
func assetFilter(r *http.Request, canSortCost bool) (assets.Filter, organization.FieldErrors) {
	q := r.URL.Query()
	var f assets.Filter
	errs := organization.FieldErrors{}
	ids := map[string]*uuid.UUID{
		"category_id": &f.CategoryID, "site_id": &f.SiteID, "location_id": &f.LocationID,
		"department_id": &f.DepartmentID, "custodian_id": &f.CustodianID, "supplier_id": &f.SupplierID,
		"service_vendor_id": &f.ServiceID, "condition_id": &f.ConditionID, "parent_id": &f.ParentID,
	}
	for key, dst := range ids {
		if raw := q.Get(key); raw != "" {
			id, err := uuid.Parse(raw)
			if err != nil || id == uuid.Nil {
				errs[key] = "invalid"
			}
			*dst = id
		}
	}
	f.Query = q.Get("q")
	// A NUL byte or broken UTF-8 would be refused by the database as a 500.
	if !utf8.ValidString(f.Query) || strings.ContainsRune(f.Query, 0) || utf8.RuneCountInString(f.Query) > maxQueryLen {
		errs["q"] = "invalid"
	}
	switch s := q.Get("status"); s {
	case "", assets.StatusOrdered, assets.StatusActive, assets.StatusRepair, assets.StatusIdle,
		assets.StatusLoaned, assets.StatusLost, assets.StatusWrittenOff:
		f.Status = s
	default:
		errs["status"] = "invalid"
	}
	switch raw := q.Get("is_tool"); raw {
	case "":
	case "true", "false":
		v := raw == "true"
		f.IsTool = &v
	default:
		errs["is_tool"] = "invalid"
	}
	switch raw := q.Get("roots"); raw {
	case "", "false":
	case "true":
		f.RootsOnly = true
	default:
		errs["roots"] = "invalid"
	}
	if f.RootsOnly && f.ParentID != uuid.Nil {
		errs["roots"] = "invalid"
	}
	if s := q.Get("sort"); s != "" {
		if _, ok := assets.SortColumns[s]; !ok || (s == "cost" && !canSortCost) {
			errs["sort"] = "invalid"
		}
		f.Sort = s
	}
	switch q.Get("order") {
	case "", "asc":
	case "desc":
		f.Desc = true
	default:
		errs["order"] = "invalid"
	}
	return f, errs
}

func (h assetHandlers) list(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	g := authz.GrantsFrom(ctx)
	f, errs := assetFilter(r, g.Has(authz.AssetCostRead))
	q := r.URL.Query()
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > assets.MaxLimit {
			errs["limit"] = "invalid"
		}
		f.Limit = n
	}
	if raw := q.Get("offset"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 || n > assets.MaxOffset {
			errs["offset"] = "invalid"
		}
		f.Offset = n
	}
	if len(errs) > 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid_request", Fields: errs})
		return
	}
	f.CostScope = authz.Filter(ctx, authz.AssetCostRead, assets.Data("a"))
	page, err := h.store.List(ctx, authz.Filter(ctx, authz.AssetRead, assets.Data("a")), f)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	limit := f.Limit
	if limit == 0 {
		limit = assets.DefaultLimit
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": mapSlice(page.Items, assetView(ctx)), "total": page.Total, "limit": limit, "offset": f.Offset,
	})
}

func (h assetHandlers) get(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	a, err := h.store.Get(ctx, authz.Filter(ctx, authz.AssetRead, assets.Data("a")), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, assetView(ctx)(a))
}

type eventJSON struct {
	ID         uuid.UUID       `json:"id"`
	Type       string          `json:"type"`
	ActorID    uuid.UUID       `json:"actor_user_id"`
	OccurredAt time.Time       `json:"occurred_at"`
	Data       json.RawMessage `json:"data"`
}

func (h assetHandlers) events(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	errs := organization.FieldErrors{}
	var after uuid.UUID
	if raw := q.Get("cursor"); raw != "" {
		var err error
		if after, err = uuid.Parse(raw); err != nil || after == uuid.Nil {
			errs["cursor"] = "invalid"
		}
	}
	limit := 0
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > assets.MaxEventLimit {
			errs["limit"] = "invalid"
		}
		limit = n
	}
	if len(errs) > 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid_request", Fields: errs})
		return
	}
	ctx := r.Context()
	page, err := h.store.ListEvents(ctx, authz.Filter(ctx, authz.AssetRead, assets.Data("a")), id, after, limit)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	items := mapSlice(page.Items, func(e assets.Event) eventJSON {
		return eventJSON{ID: e.ID, Type: e.Type, ActorID: e.ActorID, OccurredAt: e.OccurredAt, Data: e.Data}
	})
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "next_cursor": page.Next})
}

func (h assetHandlers) create(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	var b assetBody
	if !decodeBodyUpTo(w, r, &b, maxAssetBodyBytes) {
		return
	}
	in, errs := assetInput(b, true)
	if b.Version != nil {
		errs["version"] = "not_allowed"
	}
	if !validOrReport(w, errs) {
		return
	}
	a, err := h.store.Create(r.Context(), actor, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, assetView(r.Context())(a))
}

func (h assetHandlers) update(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var b assetBody
	if !decodeBodyUpTo(w, r, &b, maxAssetBodyBytes) {
		return
	}
	in, errs := assetInput(b, false)
	requireAll(errs, b)
	if !validOrReport(w, errs) {
		return
	}
	a, err := h.store.Update(r.Context(), actor, id, *b.Version, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, assetView(r.Context())(a))
}

type installBody struct {
	ParentID *uuid.UUID `json:"parent_asset_id"`
	Version  *int32     `json:"version"`
}

func (h assetHandlers) install(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var b installBody
	if !decodeBody(w, r, &b) {
		return
	}
	errs := organization.FieldErrors{}
	if b.ParentID == nil || *b.ParentID == uuid.Nil {
		errs["parent_asset_id"] = "required"
	}
	requireVersion(errs, b.Version)
	if !validOrReport(w, errs) {
		return
	}
	a, err := h.store.Install(r.Context(), actor, id, *b.Version, *b.ParentID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, assetView(r.Context())(a))
}

type removeBody struct {
	Status  *string `json:"status"`
	Version *int32  `json:"version"`
}

func (h assetHandlers) remove(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var b removeBody
	if !decodeBody(w, r, &b) {
		return
	}
	errs := organization.FieldErrors{}
	requireVersion(errs, b.Version)
	if st := deref(b.Status); st != "" && st != assets.StatusIdle && st != assets.StatusRepair {
		errs["status"] = "invalid"
	}
	if !validOrReport(w, errs) {
		return
	}
	a, err := h.store.Remove(r.Context(), actor, id, *b.Version, deref(b.Status))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, assetView(r.Context())(a))
}

// export writes the assets of the current filter as CSV: at most
// assets.MaxExport rows, X-Export-Truncated says when there were more. The
// cost column is there only for callers who may see costs, and empty for the
// assets they may not.
func (h assetHandlers) export(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	ctx := r.Context()
	g := authz.GrantsFrom(ctx)
	f, errs := assetFilter(r, g.Has(authz.AssetCostRead))
	if len(errs) > 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid_request", Fields: errs})
		return
	}
	f.CostScope = authz.Filter(ctx, authz.AssetCostRead, assets.Data("a"))
	f.ExportActor = actor
	f.IncludeValuation = g.Has(authz.AssetCostRead)
	items, truncated, err := h.store.Export(ctx, authz.Filter(ctx, authz.AssetRead, assets.Data("a")), f)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	withCost := g.Has(authz.AssetCostRead)
	header := []string{"Kode", "Nama", "Kategori", "Status", "Kondisi", "Site", "Lokasi", "Departemen",
		"Custodian", "Supplier", "Vendor servis", "Induk", "Alat", "Tanggal perolehan"}
	if withCost {
		header = append(header, "Nilai perolehan")
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="aset.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if truncated {
		w.Header().Set("X-Export-Truncated", "true")
	}
	// A byte order mark makes Excel read the file as UTF-8.
	_, _ = w.Write([]byte{0xEF, 0xBB, 0xBF})
	cw := csv.NewWriter(w)
	write := func(row []string) {
		out := make([]string, len(row))
		for i, cell := range row {
			out[i] = csvSafe(cell)
		}
		_ = cw.Write(out)
	}
	write(header)
	for _, a := range items {
		tool := "Tidak"
		if a.IsTool {
			tool = "Ya"
		}
		row := []string{a.Code, a.Name, a.CategoryName, a.Status, a.ConditionName, a.SiteName, a.LocationName,
			a.DepartmentName, a.CustodianName, a.SupplierName, a.ServiceName, a.ParentCode, tool, deref(a.AcquiredAt)}
		if withCost {
			cost := ""
			if g.Can(authz.AssetCostRead, a.Record()) {
				cost = deref(a.Cost)
			}
			row = append(row, cost)
		}
		write(row)
	}
	cw.Flush()
}

// csvSafe stops a spreadsheet from running a cell as a formula: a value that
// starts with =, +, -, @, a tab or a carriage return gets a leading quote
// (OWASP, CSV injection). Names come from users, so every text cell goes
// through this.
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func (h assetHandlers) fail(w http.ResponseWriter, r *http.Request, err error) {
	var fe *assets.FieldsError
	switch {
	case errors.As(err, &fe):
		writeJSON(w, http.StatusUnprocessableEntity, errorResponse{Error: "validation_failed", Fields: fe.Fields})
	case errors.Is(err, assets.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not_found")
	case errors.Is(err, assets.ErrForbidden):
		writeErr(w, http.StatusForbidden, "forbidden")
	case errors.Is(err, assets.ErrVersionConflict):
		writeErr(w, http.StatusConflict, "version_conflict")
	case errors.Is(err, assets.ErrLocked):
		writeErr(w, http.StatusConflict, "locked")
	case errors.Is(err, assets.ErrCodeTaken):
		writeErr(w, http.StatusConflict, "code_taken")
	case errors.Is(err, assets.ErrAlreadyInstalled):
		writeErr(w, http.StatusConflict, "already_installed")
	case errors.Is(err, assets.ErrNotInstalled):
		writeErr(w, http.StatusConflict, "not_installed")
	case errors.Is(err, assets.ErrBusy):
		w.Header().Set("Retry-After", "1")
		writeErr(w, http.StatusServiceUnavailable, "busy")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		writeErr(w, http.StatusServiceUnavailable, "unavailable")
	default:
		h.log.ErrorContext(r.Context(), "asset request failed",
			slog.String("method", r.Method), slog.String("path", r.URL.Path), slog.Any("error", err))
		writeErr(w, http.StatusInternalServerError, "internal")
	}
}
