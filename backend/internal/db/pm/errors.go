package pm

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ragbuaj/NoNameProject/backend/internal/db"
)

var (
	// ErrNotFound: no such maintenance schedule in this tenant, or outside the caller's scope.
	ErrNotFound = errors.New("pm: not found")
	// ErrForbidden: the caller lacks permission for this schedule operation (e.g., category-level write).
	ErrForbidden = errors.New("pm: forbidden")
	// ErrVersionConflict: schedule changed since it was read.
	ErrVersionConflict = errors.New("pm: version conflict")
	// ErrCodeTaken: another schedule in this tenant already uses this code.
	ErrCodeTaken = errors.New("pm: code already used")
	// ErrValidation: request payload failed domain validation.
	ErrValidation = errors.New("pm: validation failed")
	// ErrBusy: lock timeout or deadlock; caller may retry.
	ErrBusy = errors.New("pm: busy, try again")
)

// ValidationError carries field-level validation codes and wraps ErrValidation.
type ValidationError struct {
	Fields map[string]string
}

func (e *ValidationError) Error() string {
	parts := make([]string, 0, len(e.Fields))
	for field, code := range e.Fields {
		parts = append(parts, field+"="+code)
	}
	slices.Sort(parts)
	return "pm: validation failed: " + strings.Join(parts, ", ")
}

func (e *ValidationError) Unwrap() error { return ErrValidation }

func fieldErr(field, code string) error {
	return &ValidationError{Fields: map[string]string{field: code}}
}

func isDomainError(err error) bool {
	return errors.Is(err, ErrNotFound) ||
		errors.Is(err, ErrForbidden) ||
		errors.Is(err, ErrVersionConflict) ||
		errors.Is(err, ErrCodeTaken) ||
		errors.Is(err, ErrValidation) ||
		errors.Is(err, ErrBusy)
}

func mapPGError(err error, op string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, db.ErrNoRows) {
		return ErrNotFound
	}
	if isDomainError(err) {
		return err
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "55P03", "40P01":
			return fmt.Errorf("%w: %w", ErrBusy, err)
		case "23505":
			if pgErr.ConstraintName == "maintenance_schedules_code_key" {
				return ErrCodeTaken
			}
			return fmt.Errorf("%w: duplicate %s", ErrValidation, pgErr.ConstraintName)
		case "23503":
			return fmt.Errorf("%w: invalid reference %s", ErrValidation, pgErr.ConstraintName)
		case "23514":
			return fmt.Errorf("%w: constraint %s", ErrValidation, pgErr.ConstraintName)
		}
	}
	return fmt.Errorf("pm: %s: %w", op, err)
}
