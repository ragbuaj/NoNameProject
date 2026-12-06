package tenantconfig

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ragbuaj/NoNameProject/backend/internal/db"
)

var conditionCodePattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,29}$`)

const maxConditionNameLen = 100

// Condition is one entry of the asset condition list (spec 3.6).
type Condition struct {
	ID        uuid.UUID
	Code      string
	Name      string
	Severity  int // 0 is the best; bigger is worse
	IsActive  bool
	Version   int32
	CreatedAt time.Time
	UpdatedAt time.Time
}

// ConditionInput is what a client may set. Code is only used on create:
// it is the stable key assets and reports use, so it never changes.
type ConditionInput struct {
	Code     string
	Name     string
	Severity int
	IsActive bool
}

// Normalize trims and collapses spaces in the name.
func (in ConditionInput) Normalize() ConditionInput {
	in.Code = strings.TrimSpace(in.Code)
	in.Name = strings.Join(strings.Fields(in.Name), " ")
	return in
}

// Validate reports every invalid field after Normalize, as codes only.
// withCode is false for an update, where the code is not editable.
func (in ConditionInput) Validate(withCode bool) map[string]string {
	in = in.Normalize()
	errs := map[string]string{}
	if withCode && !conditionCodePattern.MatchString(in.Code) {
		errs["code"] = "invalid_format"
	}
	if code := nameProblem(in.Name, maxConditionNameLen); code != "" {
		errs["name"] = code
	}
	if in.Severity < 0 || in.Severity > 100 {
		errs["severity"] = "out_of_range"
	}
	return errs
}

func nameProblem(name string, limit int) string {
	switch {
	case name == "":
		return "required"
	case !utf8.ValidString(name) || strings.ContainsFunc(name, invisible):
		return "invalid_characters"
	case utf8.RuneCountInString(name) > limit:
		return "too_long"
	}
	return ""
}

// invisible: control and format characters could make one name look like
// another.
func invisible(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }

const conditionColumns = `id, code, name, severity, is_active, version, created_at, updated_at`

func scanCondition(row pgx.Row) (Condition, error) {
	var c Condition
	var severity int16
	err := row.Scan(&c.ID, &c.Code, &c.Name, &severity, &c.IsActive, &c.Version, &c.CreatedAt, &c.UpdatedAt)
	c.Severity = int(severity)
	return c, err
}

// ListConditions returns every condition, best first. The list is short
// (a handful per tenant), so there is no paging.
func (s *Store) ListConditions(ctx context.Context, active *bool) ([]Condition, error) {
	out := []Condition{}
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+conditionColumns+` FROM public.asset_conditions
			WHERE $1::boolean IS NULL OR is_active = $1 ORDER BY severity, code`, active)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Condition, error) { return scanCondition(r) })
		return err
	})
	if err != nil {
		return nil, wrap(err, "list conditions")
	}
	return out, nil
}

// GetCondition returns one condition, else ErrNotFound.
func (s *Store) GetCondition(ctx context.Context, id uuid.UUID) (Condition, error) {
	var c Condition
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var err error
		c, err = scanCondition(tx.QueryRow(ctx, `SELECT `+conditionColumns+` FROM public.asset_conditions WHERE id = $1`, id))
		return err
	})
	if err != nil {
		return Condition{}, wrap(err, "get condition")
	}
	return c, nil
}

// CreateCondition inserts a condition. in must be valid. Errors: ErrCodeTaken.
func (s *Store) CreateCondition(ctx context.Context, in ConditionInput) (Condition, error) {
	in = in.Normalize()
	var c Condition
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var err error
		c, err = scanCondition(tx.QueryRow(ctx, `
			INSERT INTO public.asset_conditions (code, name, severity, is_active) VALUES ($1, $2, $3, $4)
			RETURNING `+conditionColumns, in.Code, in.Name, in.Severity, in.IsActive))
		return err
	})
	if err != nil {
		return Condition{}, wrap(err, "create condition")
	}
	return c, nil
}

// UpdateCondition replaces name, severity and active flag if the condition
// is still at version. Deactivating leaves existing references as they are.
// Errors: ErrNotFound, ErrVersionConflict, ErrBusy.
func (s *Store) UpdateCondition(ctx context.Context, id uuid.UUID, version int32, in ConditionInput) (Condition, error) {
	in = in.Normalize()
	var c Condition
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var err error
		c, err = scanCondition(tx.QueryRow(ctx, `
			UPDATE public.asset_conditions
			   SET name = $1, severity = $2, is_active = $3, version = version + 1, updated_at = now()
			 WHERE id = $4 AND version = $5
			RETURNING `+conditionColumns, in.Name, in.Severity, in.IsActive, id, version))
		if !errors.Is(err, db.ErrNoRows) {
			return err
		}
		return missingOrConflict(ctx, tx, `SELECT EXISTS (SELECT 1 FROM public.asset_conditions WHERE id = $1)`, id)
	})
	if err != nil {
		return Condition{}, wrap(err, "update condition")
	}
	return c, nil
}

// DeleteCondition removes a condition nothing points at, for one entered by
// mistake. Errors: ErrNotFound, ErrInUse, ErrBusy.
func (s *Store) DeleteCondition(ctx context.Context, id uuid.UUID) error {
	return s.deleteByID(ctx, "asset_conditions", id)
}

// LockConditionForUse is the check for every NEW reference to a condition
// (asset, damage report, work order result): it fails for an unknown or
// deactivated one and holds the row until the caller's transaction ends.
// Existing references stay valid. The caller sets lock_timeout. Errors:
// ErrNotFound, ErrInactive.
func LockConditionForUse(ctx context.Context, tx db.Tx, id uuid.UUID) error {
	var active bool
	if err := tx.QueryRow(ctx, `SELECT is_active FROM public.asset_conditions WHERE id = $1 FOR SHARE`, id).Scan(&active); err != nil {
		return wrap(err, "lock condition")
	}
	if !active {
		return ErrInactive
	}
	return nil
}

// missingOrConflict tells a stale version from a missing row after an
// UPDATE ... WHERE version = $n matched nothing. query takes the id.
func missingOrConflict(ctx context.Context, tx db.Tx, query string, id uuid.UUID) error {
	var exists bool
	if err := tx.QueryRow(ctx, query, id).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return ErrVersionConflict
	}
	return ErrNotFound
}

// deleteByID deletes one row of table (a constant, never client input).
func (s *Store) deleteByID(ctx context.Context, table string, id uuid.UUID) error {
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM public.`+table+` WHERE id = $1`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return nil
	})
	if isFKViolation(err) {
		return ErrInUse
	}
	if err != nil {
		return wrap(err, "delete")
	}
	return nil
}
