package disposals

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
	// ErrNotFound: no such disposal or asset in this tenant, or outside scope.
	ErrNotFound = errors.New("disposals: not found")
	// ErrValidation: request payload failed domain validation.
	ErrValidation = errors.New("disposals: validation failed")
	// ErrVersionConflict: disposal changed since it was read.
	ErrVersionConflict = errors.New("disposals: version conflict")
	// ErrInvalidStatus: operation is not allowed in the current disposal status.
	ErrInvalidStatus = errors.New("disposals: invalid status for operation")
	// ErrNoApprovalRule: no active approval rule matched this disposal.
	ErrNoApprovalRule = errors.New("disposals: no matching approval rule")
	// ErrAssetAlreadyDisposed: target asset is already written off (DIHAPUSKAN).
	ErrAssetAlreadyDisposed = errors.New("disposals: asset is already disposed")
	// ErrAssetInActiveDisposal: target asset already has an active disposal request.
	ErrAssetInActiveDisposal = errors.New("disposals: asset already has an active disposal")
	// ErrBusy: lock timeout or deadlock; caller may retry.
	ErrBusy = errors.New("disposals: busy, try again")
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
	return "disposals: validation failed: " + strings.Join(parts, ", ")
}

func (e *ValidationError) Unwrap() error { return ErrValidation }

func fieldErr(field, code string) error {
	return &ValidationError{Fields: map[string]string{field: code}}
}

var fkConstraintFields = map[string]string{
	"disposals_company_fk":      "company_id",
	"disposals_site_fk":         "site_id",
	"disposals_department_fk":   "department_id",
	"disposals_asset_fk":        "asset_id",
	"disposals_requested_by_fk": "requested_by",
}

func isDomainError(err error) bool {
	return errors.Is(err, ErrNotFound) ||
		errors.Is(err, ErrValidation) ||
		errors.Is(err, ErrVersionConflict) ||
		errors.Is(err, ErrInvalidStatus) ||
		errors.Is(err, ErrNoApprovalRule) ||
		errors.Is(err, ErrAssetAlreadyDisposed) ||
		errors.Is(err, ErrAssetInActiveDisposal) ||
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
	return fmt.Errorf("disposals: %s: %w", op, err)
}
