package jobtemplates

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ragbuaj/NoNameProject/backend/internal/db"
)

var (
	// ErrNotFound: no such job template in this tenant.
	ErrNotFound = errors.New("jobtemplates: not found")
	// ErrDuplicateCode: another job template in this tenant already uses this code.
	ErrDuplicateCode = errors.New("jobtemplates: code already used")
	// ErrCategoryNotFound: referenced asset category does not exist in this tenant.
	ErrCategoryNotFound = errors.New("jobtemplates: category not found")
	// ErrCategoryInactive: referenced asset category is not active.
	ErrCategoryInactive = errors.New("jobtemplates: category is not active")
	// ErrValidation: request payload failed domain validation.
	ErrValidation = errors.New("jobtemplates: validation failed")
	// ErrVersionConflict: job template changed since it was read.
	ErrVersionConflict = errors.New("jobtemplates: version conflict")
	// ErrBusy: lock timeout or deadlock; caller may retry.
	ErrBusy = errors.New("jobtemplates: busy, try again")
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
	return "jobtemplates: validation failed: " + strings.Join(parts, ", ")
}

func (e *ValidationError) Unwrap() error { return ErrValidation }

func fieldErr(field, code string) error {
	return &ValidationError{Fields: map[string]string{field: code}}
}

func isDomainError(err error) bool {
	return errors.Is(err, ErrNotFound) ||
		errors.Is(err, ErrDuplicateCode) ||
		errors.Is(err, ErrCategoryNotFound) ||
		errors.Is(err, ErrCategoryInactive) ||
		errors.Is(err, ErrValidation) ||
		errors.Is(err, ErrVersionConflict) ||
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
			if pgErr.ConstraintName == "job_templates_code_key" {
				return ErrDuplicateCode
			}
			return fmt.Errorf("%w: duplicate %s", ErrValidation, pgErr.ConstraintName)
		case "23503":
			if pgErr.ConstraintName == "job_templates_category_fk" {
				return ErrCategoryNotFound
			}
			return fmt.Errorf("%w: invalid reference %s", ErrValidation, pgErr.ConstraintName)
		case "23514":
			return fmt.Errorf("%w: constraint %s", ErrValidation, pgErr.ConstraintName)
		}
	}
	return fmt.Errorf("jobtemplates: %s: %w", op, err)
}
