// Package meters keeps the meters of assets (operating hours, kilometres) and
// their append-only readings (tables asset_meters and meter_readings,
// migration 00013, docs/meter.md).
//
// A meter follows the data scope of its asset: visible to whoever may read
// the asset, changeable by whoever may manage it. Every method checks that
// against the asset row first, in the same transaction.
//
// Numbers are decimal strings ("1250.50"), never float: they go to and from
// PostgreSQL numeric(14,2) as text, and all arithmetic is done there.
//
// The rule that a reading never goes below the one before it, unless a reset
// with a reason is recorded, lives in the table (see the migration). This
// package takes the asset row lock so that concurrent writers queue instead
// of colliding, and turns what is left of a collision into ErrConflict.
package meters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/assets"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/audit"
)

// MaxPerAsset is how many meters one asset may have.
const MaxPerAsset = 10

// maxFuture is how far ahead of the server clock a reading may be dated
// (clock drift of a phone, not a way to book a future value).
const maxFuture = time.Minute

const lockTimeout = "5s"

// Reading kinds.
const (
	KindReading = "READING"
	KindReset   = "RESET"
)

// Event types written to the asset history.
const (
	EventAdded = "METER_ADDED"
	EventReset = "METER_RESET"
)

var (
	// ErrNotFound: no such asset or meter in this tenant, or outside the
	// caller's scope. The cases look the same on purpose.
	ErrNotFound = errors.New("meters: not found")
	// ErrLocked: a written-off asset takes no new meters or readings.
	ErrLocked = errors.New("meters: asset is written off")
	// ErrTooMany: the asset already has MaxPerAsset meters.
	ErrTooMany = errors.New("meters: too many meters on this asset")
	// ErrNameTaken: the asset already has a meter with this name.
	ErrNameTaken = errors.New("meters: meter name already used on this asset")
	// ErrConflict: another reading of the same meter was recorded first and
	// the database refused this one. Safe to retry after reading again.
	ErrConflict = errors.New("meters: meter changed, read it again")
	// ErrNoReadings: the meter has no reading yet.
	ErrNoReadings = errors.New("meters: meter has no readings")
	// ErrBusy: waited too long for a lock or lost a deadlock. Safe to retry.
	ErrBusy = errors.New("meters: busy, try again")
)

// FieldsError is a request the data cannot take: fields keyed by JSON name,
// with a code each (required, invalid, backwards, future, before_previous,
// no_baseline, too_short, too_long).
type FieldsError struct{ Fields map[string]string }

// Error names the fields and their codes, never values.
func (e *FieldsError) Error() string {
	parts := make([]string, 0, len(e.Fields))
	for field, code := range e.Fields {
		parts = append(parts, field+"="+code)
	}
	slices.Sort(parts)
	return "meters: request not acceptable: " + strings.Join(parts, ", ")
}

func fieldErr(field, code string) error { return &FieldsError{Fields: map[string]string{field: code}} }

// Meter is one meter of an asset, with its newest reading if it has one.
type Meter struct {
	ID        uuid.UUID
	AssetID   uuid.UUID
	Name      string
	Unit      string
	CreatedAt time.Time
	Latest    *Reading
}

// Reading is one entry of a meter's log.
type Reading struct {
	ID         uuid.UUID
	MeterID    uuid.UUID
	Seq        int32
	Kind       string
	Value      string
	Delta      string
	ReadAt     time.Time
	Reason     *string
	RecordedBy uuid.UUID
	RecordedAt time.Time
}

// Accumulation is the usage a meter added over a range of its log.
type Accumulation struct {
	// Total is the sum of the deltas of the readings after FromSeq, up to and
	// including ToSeq, in the unit of the meter.
	Total string
	// FromSeq is the reading the count starts after; 0 means from the start.
	FromSeq int32
	// ToSeq is the newest reading counted (the meter's latest).
	ToSeq int32
	// Resets is how many resets lie in the range. A reset adds nothing to
	// Total; the count is there so a caller can tell the meter was replaced.
	Resets int
}

// Store reads and writes meters, always through db.InTx.
type Store struct {
	db *db.DB
}

// NewStore returns a Store.
func NewStore(database *db.DB) *Store { return &Store{db: database} }

// Input is a new meter. InitialValue, if set, is recorded as its first
// reading (a baseline: it adds nothing to the accumulated usage).
type Input struct {
	Name         string
	Unit         string
	InitialValue string
}

// Normalize trims the text fields.
func (in Input) Normalize() Input {
	in.Name = strings.TrimSpace(in.Name)
	in.Unit = strings.TrimSpace(in.Unit)
	in.InitialValue = strings.TrimSpace(in.InitialValue)
	return in
}

// Validate checks a normalized Input.
func (in Input) Validate() error {
	errs := map[string]string{}
	checkText(errs, "name", in.Name, 60)
	checkText(errs, "unit", in.Unit, 12)
	if in.InitialValue != "" && !ValidValue(in.InitialValue) {
		errs["initial_value"] = "invalid"
	}
	if len(errs) > 0 {
		return &FieldsError{Fields: errs}
	}
	return nil
}

func checkText(errs map[string]string, field, s string, limit int) {
	switch {
	case s == "":
		errs[field] = "required"
	case utf8.RuneCountInString(s) > limit:
		errs[field] = "too_long"
	case strings.IndexFunc(s, unicode.IsControl) >= 0:
		errs[field] = "invalid"
	}
}

var valuePattern = regexp.MustCompile(`^[0-9]{1,12}(\.[0-9]{1,2})?$`)

// ValidValue reports whether s is a meter value: a plain non-negative
// decimal with at most 12 digits before and 2 after the point.
func ValidValue(s string) bool { return valuePattern.MatchString(s) }

// ReadInput is a new reading. ReadAt is when the meter showed the value; nil
// means now.
type ReadInput struct {
	Value  string
	ReadAt *time.Time
}

// ResetInput is a reset: the meter now shows Value, and why.
type ResetInput struct {
	Value  string
	ReadAt *time.Time
	Reason string
}

const readingColumns = `id, meter_id, seq, kind, value::text, delta::text, read_at, reason, recorded_by, recorded_at`

func scanReading(row interface{ Scan(...any) error }) (Reading, error) {
	var r Reading
	err := row.Scan(&r.ID, &r.MeterID, &r.Seq, &r.Kind, &r.Value, &r.Delta, &r.ReadAt, &r.Reason, &r.RecordedBy, &r.RecordedAt)
	return r, err
}

func manageScope(ctx context.Context) authz.Scoped {
	return authz.Filter(ctx, authz.AssetManage, assets.Data("a"))
}

// lockAsset holds the asset row (FOR NO KEY UPDATE) and returns its status.
// All writers of one asset's meters queue here, so each sees the previous
// writer's reading. Fails with ErrNotFound outside the scope.
func lockAsset(ctx context.Context, tx db.Tx, scope authz.Scoped, assetID uuid.UUID) (string, error) {
	args := []any{assetID}
	cond := scope.SQL(func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	})
	var status string
	err := tx.QueryRow(ctx, `SELECT a.status FROM public.assets a WHERE a.id = $1 AND `+cond+` FOR NO KEY UPDATE OF a`, args...).Scan(&status)
	if errors.Is(err, db.ErrNoRows) {
		return "", ErrNotFound
	}
	return status, err
}

func assetInScope(ctx context.Context, tx db.Tx, scope authz.Scoped, assetID uuid.UUID) error {
	args := []any{assetID}
	cond := scope.SQL(func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	})
	var one int
	err := tx.QueryRow(ctx, `SELECT 1 FROM public.assets a WHERE a.id = $1 AND `+cond, args...).Scan(&one)
	if errors.Is(err, db.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// meterOf reads one meter of the asset, else ErrNotFound.
func meterOf(ctx context.Context, tx db.Tx, assetID, meterID uuid.UUID) (Meter, error) {
	var m Meter
	err := tx.QueryRow(ctx, `SELECT id, asset_id, name, unit, created_at FROM public.asset_meters WHERE id = $1 AND asset_id = $2`,
		meterID, assetID).Scan(&m.ID, &m.AssetID, &m.Name, &m.Unit, &m.CreatedAt)
	if errors.Is(err, db.ErrNoRows) {
		return Meter{}, ErrNotFound
	}
	return m, err
}

func (s *Store) inTx(ctx context.Context, fn func(ctx context.Context, tx db.Tx) error) error {
	return s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('lock_timeout', $1, true)`, lockTimeout); err != nil {
			return err
		}
		return fn(ctx, tx)
	})
}

// List returns the meters of an asset the scope reaches, oldest first, each
// with its newest reading.
func (s *Store) List(ctx context.Context, scope authz.Scoped, assetID uuid.UUID) ([]Meter, error) {
	out := []Meter{}
	err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if err := assetInScope(ctx, tx, scope, assetID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT m.id, m.asset_id, m.name, m.unit, m.created_at,
			       r.id, r.meter_id, r.seq, r.kind, r.value::text, r.delta::text, r.read_at, r.reason, r.recorded_by, r.recorded_at
			  FROM public.asset_meters m
			  LEFT JOIN LATERAL (SELECT * FROM public.meter_readings r WHERE r.meter_id = m.id ORDER BY r.seq DESC LIMIT 1) r ON true
			 WHERE m.asset_id = $1
			 ORDER BY m.created_at, m.id`, assetID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var (
				m                  Meter
				id, meterID, by    *uuid.UUID
				seq                *int32
				kind, value, delta *string
				readAt, recordedAt *time.Time
				reason             *string
			)
			if err := rows.Scan(&m.ID, &m.AssetID, &m.Name, &m.Unit, &m.CreatedAt,
				&id, &meterID, &seq, &kind, &value, &delta, &readAt, &reason, &by, &recordedAt); err != nil {
				return err
			}
			if id != nil {
				m.Latest = &Reading{ID: *id, MeterID: *meterID, Seq: *seq, Kind: *kind, Value: *value, Delta: *delta,
					ReadAt: *readAt, Reason: reason, RecordedBy: *by, RecordedAt: *recordedAt}
			}
			out = append(out, m)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, wrap(err)
	}
	return out, nil
}

// Create adds a meter to an asset and, if Input.InitialValue is set, its
// first reading. The caller needs asset.manage on the asset. It writes the
// asset event METER_ADDED and the audit row meter.created in the same
// transaction. Errors: ErrNotFound, ErrLocked, ErrTooMany, ErrNameTaken,
// ErrBusy, *FieldsError.
func (s *Store) Create(ctx context.Context, actor, assetID uuid.UUID, in Input) (Meter, error) {
	in = in.Normalize()
	if err := in.Validate(); err != nil {
		return Meter{}, err
	}
	var m Meter
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		status, err := lockAsset(ctx, tx, manageScope(ctx), assetID)
		if err != nil {
			return err
		}
		if status == assets.StatusWrittenOff {
			return ErrLocked
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM public.asset_meters WHERE asset_id = $1`, assetID).Scan(&n); err != nil {
			return err
		}
		if n >= MaxPerAsset {
			return ErrTooMany
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.asset_meters (asset_id, name, unit, created_by) VALUES ($1, $2, $3, $4)
			RETURNING id, asset_id, name, unit, created_at`, assetID, in.Name, in.Unit, actor).
			Scan(&m.ID, &m.AssetID, &m.Name, &m.Unit, &m.CreatedAt); err != nil {
			return err
		}
		if in.InitialValue != "" {
			r, err := insertReading(ctx, tx, actor, m.ID, KindReading, in.InitialValue, nil, "")
			if err != nil {
				return err
			}
			m.Latest = &r
		}
		return record(ctx, tx, actor, m, EventAdded, "meter.created", map[string]any{"unit": m.Unit})
	})
	if err != nil {
		return Meter{}, wrap(err)
	}
	return m, nil
}

// Record appends a reading. It must not be below the meter's latest value:
// that is a *FieldsError {value: backwards}, and the way to go down is Reset.
// It must not be dated before the latest reading or in the future. Errors:
// ErrNotFound, ErrLocked, ErrConflict, ErrBusy, *FieldsError.
func (s *Store) Record(ctx context.Context, actor, assetID, meterID uuid.UUID, in ReadInput) (Reading, error) {
	in.Value = strings.TrimSpace(in.Value)
	if !ValidValue(in.Value) {
		return Reading{}, fieldErr("value", "invalid")
	}
	var r Reading
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if _, err := lockWritable(ctx, tx, assetID, meterID); err != nil {
			return err
		}
		var err error
		r, err = insertReading(ctx, tx, actor, meterID, KindReading, in.Value, in.ReadAt, "")
		return err
	})
	if err != nil {
		return Reading{}, wrap(err)
	}
	return r, nil
}

// Reset records that the meter now shows Value although that is below its
// latest one (a replaced or rolled-over meter), with the reason. Usage is
// counted from the new value on. It writes the asset event METER_RESET and
// the audit row meter.reset in the same transaction. Errors as Record; a meter
// without any reading has nothing to reset (*FieldsError {value:
// no_baseline}).
func (s *Store) Reset(ctx context.Context, actor, assetID, meterID uuid.UUID, in ResetInput) (Reading, error) {
	in.Value = strings.TrimSpace(in.Value)
	in.Reason = strings.TrimSpace(in.Reason)
	errs := map[string]string{}
	if !ValidValue(in.Value) {
		errs["value"] = "invalid"
	}
	switch n := utf8.RuneCountInString(in.Reason); {
	case in.Reason == "":
		errs["reason"] = "required"
	case n < 3:
		errs["reason"] = "too_short"
	case n > 200:
		errs["reason"] = "too_long"
	case strings.IndexFunc(in.Reason, unicode.IsControl) >= 0:
		errs["reason"] = "invalid"
	}
	if len(errs) > 0 {
		return Reading{}, &FieldsError{Fields: errs}
	}
	var r Reading
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		m, err := lockWritable(ctx, tx, assetID, meterID)
		if err != nil {
			return err
		}
		prev, err := latestOf(ctx, tx, meterID)
		if errors.Is(err, ErrNoReadings) {
			return fieldErr("value", "no_baseline")
		}
		if err != nil {
			return err
		}
		r, err = insertReading(ctx, tx, actor, meterID, KindReset, in.Value, in.ReadAt, in.Reason)
		if err != nil {
			return err
		}
		// The reason stays in the reading; the audit row holds ids and the
		// two values only.
		return record(ctx, tx, actor, m, EventReset, "meter.reset", map[string]any{"from": prev.Value, "to": r.Value, "unit": m.Unit})
	})
	if err != nil {
		return Reading{}, wrap(err)
	}
	return r, nil
}

// lockWritable locks the asset (asset.manage scope), refuses a written-off
// one and returns the meter.
func lockWritable(ctx context.Context, tx db.Tx, assetID, meterID uuid.UUID) (Meter, error) {
	status, err := lockAsset(ctx, tx, manageScope(ctx), assetID)
	if err != nil {
		return Meter{}, err
	}
	if status == assets.StatusWrittenOff {
		return Meter{}, ErrLocked
	}
	return meterOf(ctx, tx, assetID, meterID)
}

// insertReading appends one reading to the log of a meter, in a transaction
// that already holds the asset lock. The database checks the rules again.
func insertReading(ctx context.Context, tx db.Tx, actor, meterID uuid.UUID, kind, value string, readAt *time.Time, reason string) (Reading, error) {
	prev, err := latestOf(ctx, tx, meterID)
	hasPrev := err == nil
	if err != nil && !errors.Is(err, ErrNoReadings) {
		return Reading{}, err
	}

	now := time.Now()
	at := now
	switch {
	case readAt != nil:
		at = *readAt
		if at.After(now.Add(maxFuture)) {
			return Reading{}, fieldErr("read_at", "future")
		}
		if hasPrev && at.Before(prev.ReadAt) {
			return Reading{}, fieldErr("read_at", "before_previous")
		}
	case hasPrev && prev.ReadAt.After(now):
		// The latest one was dated a little ahead; stay in order.
		at = prev.ReadAt
	}

	seq, delta := int32(1), "0"
	var prevSeq *int32
	var prevValue *string
	var prevAt *time.Time
	if hasPrev {
		var below bool
		if err := tx.QueryRow(ctx, `SELECT $1::numeric < $2::numeric, ($1::numeric - $2::numeric)::text`, value, prev.Value).Scan(&below, &delta); err != nil {
			return Reading{}, err
		}
		if kind == KindReading && below {
			return Reading{}, fieldErr("value", "backwards")
		}
		if kind == KindReset {
			delta = "0"
		}
		seq = prev.Seq + 1
		prevSeq, prevValue, prevAt = &prev.Seq, &prev.Value, &prev.ReadAt
	}
	var reasonArg *string
	if kind == KindReset {
		reasonArg = &reason
	}
	return scanReading(tx.QueryRow(ctx, `
		INSERT INTO public.meter_readings
		       (meter_id, seq, kind, value, delta, read_at, reason, prev_seq, prev_value, prev_read_at, recorded_by)
		VALUES ($1, $2, $3, $4::numeric, $5::numeric, $6, $7, $8, $9::numeric, $10, $11)
		RETURNING `+readingColumns,
		meterID, seq, kind, value, delta, at, reasonArg, prevSeq, prevValue, prevAt, actor))
}

// latestOf reads the newest reading of a meter, else ErrNoReadings.
func latestOf(ctx context.Context, tx db.Tx, meterID uuid.UUID) (Reading, error) {
	r, err := scanReading(tx.QueryRow(ctx, `SELECT `+readingColumns+` FROM public.meter_readings WHERE meter_id = $1 ORDER BY seq DESC LIMIT 1`, meterID))
	if errors.Is(err, db.ErrNoRows) {
		return Reading{}, ErrNoReadings
	}
	return r, err
}

// Page is a page of readings, newest first. Next is the Seq to pass as
// before for the following page, nil on the last one.
type Page struct {
	Items []Reading
	Next  *int32
}

// Readings returns the log of a meter the scope reaches, newest first.
// before is the Seq of the last reading of the previous page (0 = from the
// newest); limit is capped at 100 (default 25).
func (s *Store) Readings(ctx context.Context, scope authz.Scoped, assetID, meterID uuid.UUID, before int32, limit int) (Page, error) {
	if limit <= 0 {
		limit = 25
	}
	limit = min(limit, 100)
	page := Page{Items: []Reading{}}
	err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if err := assetInScope(ctx, tx, scope, assetID); err != nil {
			return err
		}
		if _, err := meterOf(ctx, tx, assetID, meterID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT `+readingColumns+` FROM public.meter_readings
			 WHERE meter_id = $1 AND ($2::int = 0 OR seq < $2::int)
			 ORDER BY seq DESC LIMIT $3`, meterID, before, limit+1)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			r, err := scanReading(rows)
			if err != nil {
				return err
			}
			page.Items = append(page.Items, r)
		}
		return rows.Err()
	})
	if err != nil {
		return Page{}, wrap(err)
	}
	if len(page.Items) > limit {
		page.Items = page.Items[:limit]
		next := page.Items[limit-1].Seq
		page.Next = &next
	}
	return page, nil
}

// Since says where an accumulation starts: after the reading with this Seq,
// or after the newest reading taken at or before this time. Exactly one is
// set. A maintenance trigger should anchor on a Seq it stored (for example
// the reading at the last service): a time anchor is only as exact as the
// readings around it.
type Since struct {
	Seq *int32
	At  *time.Time
}

// Latest returns the newest reading of a meter in scope, else ErrNoReadings.
func (s *Store) Latest(ctx context.Context, scope authz.Scoped, assetID, meterID uuid.UUID) (Reading, error) {
	var r Reading
	err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if err := assetInScope(ctx, tx, scope, assetID); err != nil {
			return err
		}
		if _, err := meterOf(ctx, tx, assetID, meterID); err != nil {
			return err
		}
		var err error
		r, err = LatestReading(ctx, tx, meterID)
		return err
	})
	if err != nil {
		return Reading{}, wrap(err)
	}
	return r, nil
}

// Accumulated returns the usage a meter in scope added since the anchor.
func (s *Store) Accumulated(ctx context.Context, scope authz.Scoped, assetID, meterID uuid.UUID, since Since) (Accumulation, error) {
	var acc Accumulation
	err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if err := assetInScope(ctx, tx, scope, assetID); err != nil {
			return err
		}
		if _, err := meterOf(ctx, tx, assetID, meterID); err != nil {
			return err
		}
		var err error
		acc, err = AccumulatedSince(ctx, tx, meterID, since)
		return err
	})
	if err != nil {
		return Accumulation{}, wrap(err)
	}
	return acc, nil
}

// LatestReading is the newest reading of a meter, else ErrNoReadings. It
// runs inside the caller's transaction (db.InTx, so RLS limits it to the
// tenant) and does not check the data scope of the asset: it is for code that
// acts for the system, such as the scheduler of maintenance triggers, which
// has to look at every meter of the tenant.
func LatestReading(ctx context.Context, tx db.Tx, meterID uuid.UUID) (Reading, error) {
	return latestOf(ctx, tx, meterID)
}

// AccumulatedSince sums the usage a meter added after the anchor, up to its
// newest reading. The same rules as LatestReading about the transaction and
// the scope. Errors: ErrNoReadings (nothing logged yet), ErrNotFound (the
// anchor reading does not exist), *FieldsError (no or two anchors).
//
// Usage is the sum of the deltas: the difference between each reading and the
// one before it, except that the first reading and a reset add nothing. So a
// reset never makes the total negative, and the stretch of the meter that was
// replaced or rolled over is not guessed.
func AccumulatedSince(ctx context.Context, tx db.Tx, meterID uuid.UUID, since Since) (Accumulation, error) {
	if (since.Seq == nil) == (since.At == nil) {
		return Accumulation{}, fieldErr("since", "invalid")
	}
	last, err := latestOf(ctx, tx, meterID)
	if err != nil {
		return Accumulation{}, err
	}
	var from int32
	if since.Seq != nil {
		from = *since.Seq
		if from < 0 || from > last.Seq {
			return Accumulation{}, ErrNotFound
		}
	} else if err := tx.QueryRow(ctx, `
		SELECT coalesce((SELECT seq FROM public.meter_readings WHERE meter_id = $1 AND read_at <= $2 ORDER BY read_at DESC, seq DESC LIMIT 1), 0)`,
		meterID, *since.At).Scan(&from); err != nil {
		return Accumulation{}, err
	}
	acc := Accumulation{FromSeq: from, ToSeq: last.Seq}
	err = tx.QueryRow(ctx, `
		SELECT coalesce(sum(delta), 0.00)::text, count(*) FILTER (WHERE kind = 'RESET')
		  FROM public.meter_readings WHERE meter_id = $1 AND seq > $2`, meterID, from).Scan(&acc.Total, &acc.Resets)
	return acc, err
}

// record writes the asset history entry and the audit row of a meter change.
// The reading values are not in the history: the meter log has them.
func record(ctx context.Context, tx db.Tx, actor uuid.UUID, m Meter, event, action string, data map[string]any) error {
	b, err := json.Marshal(map[string]any{"meter_id": m.ID, "name": m.Name})
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO public.asset_events (asset_id, type, actor_user_id, data) VALUES ($1, $2, $3, $4)`,
		m.AssetID, event, actor, string(b)); err != nil {
		return err
	}
	data["asset_id"] = m.AssetID.String()
	return audit.Record(ctx, tx, audit.Entry{
		Actor: actor, Action: action, EntityType: "asset_meter", EntityID: m.ID, Data: data,
	})
}

// wrap maps database errors to the ones callers act on. PgError's message
// names the constraint but not the values (those are in Detail, which Error()
// leaves out).
func wrap(err error) error {
	switch {
	case errors.Is(err, db.ErrNoRows):
		return ErrNotFound
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrLocked), errors.Is(err, ErrTooMany), errors.Is(err, ErrNameTaken),
		errors.Is(err, ErrConflict), errors.Is(err, ErrNoReadings), errors.Is(err, ErrBusy):
		return err
	}
	var fe *FieldsError
	if errors.As(err, &fe) {
		return err
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.ConstraintName {
		case "asset_meters_name_key":
			return ErrNameTaken
		case "meter_readings_one_successor", "meter_readings_seq_key", "meter_readings_prev_fk":
			// Another writer got in between the read and the insert.
			return ErrConflict
		case "meter_readings_monotonic_check":
			return fieldErr("value", "backwards")
		case "meter_readings_time_check":
			return fieldErr("read_at", "before_previous")
		}
		if pg.Code == "55P03" || pg.Code == "40P01" { // lock_not_available, deadlock_detected
			return fmt.Errorf("%w: %w", ErrBusy, err)
		}
	}
	return fmt.Errorf("meters: %w", err)
}
