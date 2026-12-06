package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/assets"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/meters"
)

// Meters is the meter store the handlers use (*meters.Store in production, a
// fake in unit tests).
type Meters interface {
	List(ctx context.Context, scope authz.Scoped, assetID uuid.UUID) ([]meters.Meter, error)
	Create(ctx context.Context, actor, assetID uuid.UUID, in meters.Input) (meters.Meter, error)
	Record(ctx context.Context, actor, assetID, meterID uuid.UUID, in meters.ReadInput) (meters.Reading, error)
	Reset(ctx context.Context, actor, assetID, meterID uuid.UUID, in meters.ResetInput) (meters.Reading, error)
	Readings(ctx context.Context, scope authz.Scoped, assetID, meterID uuid.UUID, before int32, limit int) (meters.Page, error)
}

// meterHandlers serves the meters of an asset. Reading follows asset.read and
// writing follows asset.manage, both over the asset the meter belongs to: the
// store resolves the asset in that scope first.
type meterHandlers struct {
	store Meters
	log   *slog.Logger
}

func (h meterHandlers) register(rs *routes) {
	read := held(authz.AssetRead)
	manage := held(authz.AssetManage)

	rs.handle("GET /api/v1/assets/{id}/meters", read, plain(h.list))
	rs.handle("POST /api/v1/assets/{id}/meters", manage, h.create)
	rs.handle("GET /api/v1/assets/{id}/meters/{meterId}/readings", read, plain(h.readings))
	rs.handle("POST /api/v1/assets/{id}/meters/{meterId}/readings", manage, h.record)
	rs.handle("POST /api/v1/assets/{id}/meters/{meterId}/reset", manage, h.reset)
}

type readingJSON struct {
	ID         uuid.UUID `json:"id"`
	Seq        int32     `json:"seq"`
	Kind       string    `json:"kind"`
	Value      string    `json:"value"`
	Delta      string    `json:"delta"`
	ReadAt     time.Time `json:"read_at"`
	Reason     *string   `json:"reason,omitempty"`
	RecordedBy uuid.UUID `json:"recorded_by"`
	RecordedAt time.Time `json:"recorded_at"`
}

func readingView(r meters.Reading) readingJSON {
	return readingJSON{ID: r.ID, Seq: r.Seq, Kind: r.Kind, Value: r.Value, Delta: r.Delta, ReadAt: r.ReadAt,
		Reason: r.Reason, RecordedBy: r.RecordedBy, RecordedAt: r.RecordedAt}
}

type meterJSON struct {
	ID        uuid.UUID    `json:"id"`
	Name      string       `json:"name"`
	Unit      string       `json:"unit"`
	CreatedAt time.Time    `json:"created_at"`
	Latest    *readingJSON `json:"latest"`
}

func meterView(m meters.Meter) meterJSON {
	out := meterJSON{ID: m.ID, Name: m.Name, Unit: m.Unit, CreatedAt: m.CreatedAt}
	if m.Latest != nil {
		v := readingView(*m.Latest)
		out.Latest = &v
	}
	return out
}

func meterID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("meterId"))
	if err != nil || id == uuid.Nil {
		writeErr(w, http.StatusNotFound, "not_found")
		return uuid.Nil, false
	}
	return id, true
}

func (h meterHandlers) list(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	items, err := h.store.List(r.Context(), assetReadScope(r.Context()), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := make([]meterJSON, 0, len(items))
	for _, m := range items {
		out = append(out, meterView(m))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

type createMeterBody struct {
	Name         string `json:"name"`
	Unit         string `json:"unit"`
	InitialValue string `json:"initial_value"`
}

func (h meterHandlers) create(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var b createMeterBody
	if !decodeBody(w, r, &b) {
		return
	}
	m, err := h.store.Create(r.Context(), actor, id, meters.Input{Name: b.Name, Unit: b.Unit, InitialValue: b.InitialValue})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, meterView(m))
}

type recordBody struct {
	Value  string     `json:"value"`
	ReadAt *time.Time `json:"read_at"`
}

func (h meterHandlers) record(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	mid, ok := meterID(w, r)
	if !ok {
		return
	}
	var b recordBody
	if !decodeBody(w, r, &b) {
		return
	}
	rd, err := h.store.Record(r.Context(), actor, id, mid, meters.ReadInput{Value: b.Value, ReadAt: b.ReadAt})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, readingView(rd))
}

type resetBody struct {
	Value  string     `json:"value"`
	Reason string     `json:"reason"`
	ReadAt *time.Time `json:"read_at"`
}

func (h meterHandlers) reset(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	mid, ok := meterID(w, r)
	if !ok {
		return
	}
	var b resetBody
	if !decodeBody(w, r, &b) {
		return
	}
	rd, err := h.store.Reset(r.Context(), actor, id, mid, meters.ResetInput{Value: b.Value, Reason: b.Reason, ReadAt: b.ReadAt})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, readingView(rd))
}

func (h meterHandlers) readings(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	mid, ok := meterID(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	errs := map[string]string{}
	var before int32
	if raw := q.Get("cursor"); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 32)
		if err != nil || n <= 0 {
			errs["cursor"] = "invalid"
		}
		before = int32(n) //nolint:gosec // parsed with bitSize 32
	}
	limit := 0
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 100 {
			errs["limit"] = "invalid"
		}
		limit = n
	}
	if len(errs) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, errorResponse{Error: "validation_failed", Fields: errs})
		return
	}
	page, err := h.store.Readings(r.Context(), assetReadScope(r.Context()), id, mid, before, limit)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	items := make([]readingJSON, 0, len(page.Items))
	for _, rd := range page.Items {
		items = append(items, readingView(rd))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "next_cursor": page.Next})
}

func (h meterHandlers) fail(w http.ResponseWriter, r *http.Request, err error) {
	var fe *meters.FieldsError
	switch {
	case errors.As(err, &fe):
		writeJSON(w, http.StatusUnprocessableEntity, errorResponse{Error: "validation_failed", Fields: fe.Fields})
	case errors.Is(err, meters.ErrNotFound), errors.Is(err, assets.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not_found")
	case errors.Is(err, meters.ErrLocked):
		writeErr(w, http.StatusConflict, "locked")
	case errors.Is(err, meters.ErrTooMany):
		writeErr(w, http.StatusConflict, "too_many_meters")
	case errors.Is(err, meters.ErrNameTaken):
		writeErr(w, http.StatusConflict, "meter_name_taken")
	case errors.Is(err, meters.ErrConflict):
		writeErr(w, http.StatusConflict, "meter_changed")
	case errors.Is(err, meters.ErrBusy):
		w.Header().Set("Retry-After", "1")
		writeErr(w, http.StatusServiceUnavailable, "busy")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		writeErr(w, http.StatusServiceUnavailable, "unavailable")
	default:
		h.log.ErrorContext(r.Context(), "meter request failed",
			slog.String("method", r.Method), slog.String("path", r.URL.Path), slog.Any("error", err))
		writeErr(w, http.StatusInternalServerError, "internal")
	}
}
