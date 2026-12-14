package transfers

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
	// ErrNotFound: no such transfer or asset in this tenant, or outside scope.
	ErrNotFound = errors.New("transfers: not found")
	// ErrValidation: request payload failed domain validation.
	ErrValidation = errors.New("transfers: validation failed")
	// ErrVersionConflict: transfer changed since it was read.
	ErrVersionConflict = errors.New("transfers: version conflict")
	// ErrInvalidStatus: operation is not allowed in the current transfer status.
	ErrInvalidStatus = errors.New("transfers: invalid status for operation")
	// ErrNoApprovalRule: no active approval rule matched this transfer.
	ErrNoApprovalRule = errors.New("transfers: no matching approval rule")
	// ErrAssetInActiveTransfer: one or more assets are already in an active transfer.
	ErrAssetInActiveTransfer = errors.New("transfers: asset is already in an active transfer")
	// ErrSameSite: origin and destination site must be different.
	ErrSameSite = errors.New("transfers: origin and destination site must differ")
	// ErrBusy: lock timeout or deadlock; caller may retry.
	ErrBusy = errors.New("transfers: busy, try again")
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
	return "transfers: validation failed: " + strings.Join(parts, ", ")
}

func (e *ValidationError) Unwrap() error { return ErrValidation }

func fieldErr(field, code string) error {
	return &ValidationError{Fields: map[string]string{field: code}}
}

var fkConstraintFields = map[string]string{
	"transfers_company_fk":                 "company_id",
	"transfers_from_site_fk":               "from_site_id",
	"transfers_to_site_fk":                 "to_site_id",
	"transfers_to_location_fk":             "to_location_id",
	"transfers_to_department_fk":           "to_department_id",
	"transfers_to_custodian_fk":            "to_custodian_employee_id",
	"transfers_department_fk":              "department_id",
	"transfers_requested_by_fk":            "requested_by",
	"transfers_shipped_by_fk":              "shipped_by",
	"transfers_received_by_fk":             "received_by",
	"transfer_lines_transfer_fk":           "transfer_id",
	"transfer_lines_asset_fk":              "lines.asset_id",
	"transfer_lines_from_location_fk":      "lines.from_location_id",
	"transfer_lines_from_department_fk":    "lines.from_department_id",
	"transfer_lines_from_custodian_fk":     "lines.from_custodian_employee_id",
	"transfer_lines_shipped_condition_fk":  "line_conditions.shipped_condition_id",
	"transfer_lines_received_condition_fk": "line_conditions.received_condition_id",
}

func isDomainError(err error) bool {
	return errors.Is(err, ErrNotFound) ||
		errors.Is(err, ErrValidation) ||
		errors.Is(err, ErrVersionConflict) ||
		errors.Is(err, ErrInvalidStatus) ||
		errors.Is(err, ErrNoApprovalRule) ||
		errors.Is(err, ErrAssetInActiveTransfer) ||
		errors.Is(err, ErrSameSite) ||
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
			if pgErr.ConstraintName == "transfers_different_sites_check" {
				return ErrSameSite
			}
			return fmt.Errorf("%w: constraint %s", ErrValidation, pgErr.ConstraintName)
		}
	}
	return fmt.Errorf("transfers: %s: %w", op, err)
}
