package tenantconfig

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ragbuaj/NoNameProject/backend/internal/db"
)

// Kind is the level of a failure code: a symptom has causes, a cause has
// actions (spec 5).
type Kind string

const (
	KindSymptom Kind = "SYMPTOM"
	KindCause   Kind = "CAUSE"
	KindAction  Kind = "ACTION"
)

// parentKind is the level a code of this kind hangs under; "" for symptoms.
func (k Kind) parentKind() Kind {
	switch k {
	case KindCause:
		return KindSymptom
	case KindAction:
		return KindCause
	}
	return ""
}

var failureCodePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,29}$`)

const (
	maxFailureNameLen = 200
	// MaxFailureCodes bounds one ListFailureCodes answer. A tenant's whole
	// catalogue is meant to fit in one page of the admin screen.
	MaxFailureCodes = 5000
)

// FailureCode is one node of the symptom -> cause -> action catalogue.
type FailureCode struct {
	ID        uuid.UUID
	Kind      Kind
	ParentID  *uuid.UUID
	Code      string
	Name      string
	IsActive  bool
	Version   int32
	CreatedAt time.Time
	UpdatedAt time.Time
}

// FailureCodeFilter narrows ListFailureCodes. The zero value lists all.
type FailureCodeFilter struct {
	Kind     Kind       // "": any
	ParentID *uuid.UUID // nil: any
	Active   *bool      // nil: both
}

// FailureCodeInput is what a client may set. Kind and ParentID are used on
// create only: where a code hangs never changes.
type FailureCodeInput struct {
	Kind     Kind
	ParentID *uuid.UUID
	Code     string
	Name     string
	IsActive bool
}

// Normalize trims and collapses spaces.
func (in FailureCodeInput) Normalize() FailureCodeInput {
	in.Code = strings.TrimSpace(in.Code)
	in.Name = strings.Join(strings.Fields(in.Name), " ")
	return in
}

// Validate reports every invalid field after Normalize, as codes only.
// onCreate also checks the kind and parent.
func (in FailureCodeInput) Validate(onCreate bool) map[string]string {
	in = in.Normalize()
	errs := map[string]string{}
	if !failureCodePattern.MatchString(in.Code) {
		errs["code"] = "invalid_format"
	}
	if code := nameProblem(in.Name, maxFailureNameLen); code != "" {
		errs["name"] = code
	}
	if onCreate {
		switch in.Kind {
		case KindSymptom:
			if in.ParentID != nil {
				errs["parent_id"] = "not_allowed"
			}
		case KindCause, KindAction:
			if in.ParentID == nil || *in.ParentID == uuid.Nil {
				errs["parent_id"] = "required"
			}
		default:
			errs["kind"] = "invalid"
		}
	}
	return errs
}

const failureColumns = `id, kind, parent_id, code, name, is_active, version, created_at, updated_at`

func scanFailureCode(row pgx.Row) (FailureCode, error) {
	var f FailureCode
	var kind string
	err := row.Scan(&f.ID, &kind, &f.ParentID, &f.Code, &f.Name, &f.IsActive, &f.Version, &f.CreatedAt, &f.UpdatedAt)
	f.Kind = Kind(kind)
	return f, err
}

// ListFailureCodes returns the catalogue (at most MaxFailureCodes), symptoms
// first, then causes, then actions, each ordered by code.
func (s *Store) ListFailureCodes(ctx context.Context, f FailureCodeFilter) ([]FailureCode, error) {
	out := []FailureCode{}
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT `+failureColumns+` FROM public.failure_codes
			 WHERE ($1::text = '' OR kind = $1)
			   AND ($2::uuid IS NULL OR parent_id = $2)
			   AND ($3::boolean IS NULL OR is_active = $3)
			 ORDER BY CASE kind WHEN 'SYMPTOM' THEN 0 WHEN 'CAUSE' THEN 1 ELSE 2 END, code, id
			 LIMIT $4`, string(f.Kind), f.ParentID, f.Active, MaxFailureCodes)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (FailureCode, error) { return scanFailureCode(r) })
		return err
	})
	if err != nil {
		return nil, wrap(err, "list failure codes")
	}
	return out, nil
}

// GetFailureCode returns one failure code, else ErrNotFound.
func (s *Store) GetFailureCode(ctx context.Context, id uuid.UUID) (FailureCode, error) {
	var f FailureCode
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var err error
		f, err = scanFailureCode(tx.QueryRow(ctx, `SELECT `+failureColumns+` FROM public.failure_codes WHERE id = $1`, id))
		return err
	})
	if err != nil {
		return FailureCode{}, wrap(err, "get failure code")
	}
	return f, nil
}

// CreateFailureCode inserts a failure code under its parent. in must be
// valid. Errors: ErrCodeTaken (same code under the same parent),
// ErrBadParent.
func (s *Store) CreateFailureCode(ctx context.Context, in FailureCodeInput) (FailureCode, error) {
	in = in.Normalize()
	var parentKind *string
	if pk := in.Kind.parentKind(); pk != "" {
		s := string(pk)
		parentKind = &s
	}
	var f FailureCode
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var err error
		f, err = scanFailureCode(tx.QueryRow(ctx, `
			INSERT INTO public.failure_codes (kind, parent_id, parent_kind, code, name, is_active)
			VALUES ($1, $2, $3, $4, $5, $6) RETURNING `+failureColumns,
			string(in.Kind), in.ParentID, parentKind, in.Code, in.Name, in.IsActive))
		return err
	})
	if errors.Is(err, errParentFK) || isFKViolation(err) {
		return FailureCode{}, ErrBadParent
	}
	if err != nil {
		return FailureCode{}, wrap(err, "create failure code")
	}
	return f, nil
}

// UpdateFailureCode replaces code, name and active flag if the record is
// still at version. Errors: ErrNotFound, ErrVersionConflict, ErrCodeTaken,
// ErrBusy.
func (s *Store) UpdateFailureCode(ctx context.Context, id uuid.UUID, version int32, in FailureCodeInput) (FailureCode, error) {
	in = in.Normalize()
	var f FailureCode
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var err error
		f, err = scanFailureCode(tx.QueryRow(ctx, `
			UPDATE public.failure_codes
			   SET code = $1, name = $2, is_active = $3, version = version + 1, updated_at = now()
			 WHERE id = $4 AND version = $5
			RETURNING `+failureColumns, in.Code, in.Name, in.IsActive, id, version))
		if !errors.Is(err, db.ErrNoRows) {
			return err
		}
		return missingOrConflict(ctx, tx, `SELECT EXISTS (SELECT 1 FROM public.failure_codes WHERE id = $1)`, id)
	})
	if err != nil {
		return FailureCode{}, wrap(err, "update failure code")
	}
	return f, nil
}

// DeleteFailureCode removes a failure code with no children that nothing
// points at. Errors: ErrNotFound, ErrInUse, ErrBusy.
func (s *Store) DeleteFailureCode(ctx context.Context, id uuid.UUID) error {
	return s.deleteByID(ctx, "failure_codes", id)
}
