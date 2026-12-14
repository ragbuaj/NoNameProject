package stocktakes

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/approvals"
)

var (
	// ErrNotFound: no such stocktake session or site in this tenant, or outside scope.
	ErrNotFound = errors.New("stocktakes: not found")
	// ErrValidation: request payload failed domain validation.
	ErrValidation = errors.New("stocktakes: validation failed")
	// ErrVersionConflict: stocktake changed since it was read.
	ErrVersionConflict = errors.New("stocktakes: version conflict")
	// ErrInvalidStatus: operation is not allowed in the current stocktake status.
	ErrInvalidStatus = errors.New("stocktakes: invalid status for operation")
	// ErrNoApprovalRule: no active approval rule matched this stocktake adjustment.
	ErrNoApprovalRule = errors.New("stocktakes: no matching approval rule")
	// ErrBusy: lock timeout or deadlock; caller may retry.
	ErrBusy = errors.New("stocktakes: busy, try again")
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
	return "stocktakes: validation failed: " + strings.Join(parts, ", ")
}

func (e *ValidationError) Unwrap() error { return ErrValidation }

func fieldErr(field, code string) error {
	return &ValidationError{Fields: map[string]string{field: code}}
}

var fkConstraintFields = map[string]string{
	"stocktakes_company_fk":                      "company_id",
	"stocktakes_site_fk":                         "site_id",
	"stocktakes_location_fk":                     "location_id",
	"stocktakes_category_fk":                     "category_id",
	"stocktakes_created_by_fk":                   "created_by",
	"stocktake_assignees_user_fk":                "assignee_user_ids",
	"stocktake_counts_asset_fk":                  "asset_id",
	"stocktake_counts_location_fk":               "observed_location_id",
	"stocktake_counts_condition_fk":              "observed_condition_id",
	"stocktake_counts_counted_by_fk":             "counted_by",
	"stocktake_reconciliations_asset_fk":         "asset_id",
	"stocktake_reconciliations_expected_loc_fk":  "expected_location_id",
	"stocktake_reconciliations_observed_loc_fk":  "observed_location_id",
	"stocktake_reconciliations_expected_cond_fk": "expected_condition_id",
	"stocktake_reconciliations_observed_cond_fk": "observed_condition_id",
}

func isDomainError(err error) bool {
	return errors.Is(err, ErrNotFound) ||
		errors.Is(err, ErrValidation) ||
		errors.Is(err, ErrVersionConflict) ||
		errors.Is(err, ErrInvalidStatus) ||
		errors.Is(err, ErrNoApprovalRule) ||
		errors.Is(err, ErrBusy)
}

func mapPGError(err error, op string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, db.ErrNoRows) {
		return ErrNotFound
	}
	if errors.Is(err, approvals.ErrNoMatchingRule) {
		return fmt.Errorf("%w: %w", ErrNoApprovalRule, err)
	}
	if errors.Is(err, approvals.ErrBusy) {
		return fmt.Errorf("%w: %w", ErrBusy, err)
	}
	var appValErr *approvals.ValidationError
	if errors.As(err, &appValErr) {
		return &ValidationError{Fields: maps.Clone(appValErr.Fields)}
	}
	if errors.Is(err, approvals.ErrValidation) {
		return fmt.Errorf("%w: %w", ErrValidation, err)
	}
	if isDomainError(err) || errors.Is(err, approvals.ErrAlreadyPending) || errors.Is(err, approvals.ErrSelfApproval) {
		return err
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "55P03", "40P01":
			return fmt.Errorf("%w: %w", ErrBusy, err)
		case "23505":
			return fmt.Errorf("%w: duplicate %s", ErrValidation, pgErr.ConstraintName)
		case "23503":
			if field, ok := fkConstraintFields[pgErr.ConstraintName]; ok {
				return fieldErr(field, "not_found")
			}
			return fmt.Errorf("%w: invalid reference %s", ErrValidation, pgErr.ConstraintName)
		case "23514":
			return fmt.Errorf("%w: constraint %s", ErrValidation, pgErr.ConstraintName)
		}
	}
	return fmt.Errorf("stocktakes: %s: %w", op, err)
}
