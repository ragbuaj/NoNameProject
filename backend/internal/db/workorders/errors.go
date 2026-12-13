package workorders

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
	// ErrNotFound: no such work order, asset, or work request in this tenant, or outside scope.
	ErrNotFound = errors.New("workorders: not found")
	// ErrValidation: request payload failed domain validation.
	ErrValidation = errors.New("workorders: validation failed")
	// ErrVersionConflict: work order changed since it was read.
	ErrVersionConflict = errors.New("workorders: version conflict")
	// ErrInvalidStatus: operation is not allowed in the current work order status.
	ErrInvalidStatus = errors.New("workorders: invalid status for operation")
	// ErrInvalidTransition: requested status transition is not allowed by the state machine.
	ErrInvalidTransition = errors.New("workorders: invalid status transition")
	// ErrApprovalControlled: transition is governed by the approval workflow and cannot be invoked directly.
	ErrApprovalControlled = errors.New("workorders: transition is controlled by approval workflow")
	// ErrReasonRequired: placing a work order on hold requires a non-empty reason.
	ErrReasonRequired = errors.New("workorders: reason is required")
	// ErrWorkRequestNotVerified: a work order can only be created from a VERIFIED work request.
	ErrWorkRequestNotVerified = errors.New("workorders: work request is not verified")
	// ErrWorkRequestAlreadyLinked: the work request is already linked to another work order.
	ErrWorkRequestAlreadyLinked = errors.New("workorders: work request is already linked to a work order")
	// ErrWorkRequestAssetMismatch: the work request belongs to a different asset.
	ErrWorkRequestAssetMismatch = errors.New("workorders: work request asset does not match")
	// ErrEmployeeInactive: an inactive employee cannot be assigned to a work order.
	ErrEmployeeInactive = errors.New("workorders: employee is not active")
	// ErrVendorInactive: an inactive vendor cannot be assigned to a work order.
	ErrVendorInactive = errors.New("workorders: vendor is not active")
	// ErrVendorWrongRole: the vendor does not have the SERVICE role.
	ErrVendorWrongRole = errors.New("workorders: vendor does not have SERVICE role")
	// ErrNoApprovalRule: no active approval rule matched this work order.
	ErrNoApprovalRule = errors.New("workorders: no matching approval rule")
	// ErrApprovalEscalated: approval request was immediately escalated because no eligible approver exists.
	ErrApprovalEscalated = errors.New("workorders: approval escalated with no eligible approvers")
	// ErrRetroactiveApprovalRequired: emergency work order cannot be closed before retroactive approval is approved.
	ErrRetroactiveApprovalRequired = errors.New("workorders: retroactive approval required before closing")
	// ErrTemplateNotFound: referenced job template does not exist in this tenant.
	ErrTemplateNotFound = errors.New("workorders: job template not found")
	// ErrTemplateInactive: referenced job template is not active.
	ErrTemplateInactive = errors.New("workorders: job template is not active")
	// ErrForbidden: caller is not allowed to perform this operation.
	ErrForbidden = errors.New("workorders: forbidden")
	// ErrBusy: lock timeout or deadlock; caller may retry.
	ErrBusy = errors.New("workorders: busy, try again")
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
	return "workorders: validation failed: " + strings.Join(parts, ", ")
}

func (e *ValidationError) Unwrap() error { return ErrValidation }

func fieldErr(field, code string) error {
	return &ValidationError{Fields: map[string]string{field: code}}
}

var fkConstraintFields = map[string]string{
	"work_orders_work_request_fk":      "work_request_id",
	"work_orders_job_template_fk":      "job_template_id",
	"work_orders_asset_fk":             "asset_id",
	"work_orders_company_fk":           "company_id",
	"work_orders_site_fk":              "site_id",
	"work_orders_department_fk":        "department_id",
	"work_orders_assigned_employee_fk": "assigned_employee_id",
	"work_orders_vendor_fk":            "vendor_id",
	"work_orders_created_by_fk":        "created_by",
	"wo_parts_asset_component_fk":      "parts.asset_component_id",
	"wo_tools_tool_asset_fk":           "tools.tool_asset_id",
	"wo_labor_employee_fk":             "labor.employee_id",
}

func isDomainError(err error) bool {
	return errors.Is(err, ErrNotFound) ||
		errors.Is(err, ErrValidation) ||
		errors.Is(err, ErrVersionConflict) ||
		errors.Is(err, ErrInvalidStatus) ||
		errors.Is(err, ErrInvalidTransition) ||
		errors.Is(err, ErrApprovalControlled) ||
		errors.Is(err, ErrReasonRequired) ||
		errors.Is(err, ErrWorkRequestNotVerified) ||
		errors.Is(err, ErrWorkRequestAlreadyLinked) ||
		errors.Is(err, ErrWorkRequestAssetMismatch) ||
		errors.Is(err, ErrEmployeeInactive) ||
		errors.Is(err, ErrVendorInactive) ||
		errors.Is(err, ErrVendorWrongRole) ||
		errors.Is(err, ErrNoApprovalRule) ||
		errors.Is(err, ErrApprovalEscalated) ||
		errors.Is(err, ErrRetroactiveApprovalRequired) ||
		errors.Is(err, ErrTemplateNotFound) ||
		errors.Is(err, ErrTemplateInactive) ||
		errors.Is(err, ErrForbidden) ||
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
	if isDomainError(err) || errors.Is(err, approvals.ErrAlreadyPending) {
		return err
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "55P03", "40P01":
			return fmt.Errorf("%w: %w", ErrBusy, err)
		case "23505":
			if pgErr.ConstraintName == "work_orders_work_request_uniq" {
				return ErrWorkRequestAlreadyLinked
			}
			return fmt.Errorf("%w: duplicate %s", ErrValidation, pgErr.ConstraintName)
		case "23503":
			if field, ok := fkConstraintFields[pgErr.ConstraintName]; ok {
				return fieldErr(field, "not_found")
			}
			return fmt.Errorf("%w: invalid reference %s", ErrValidation, pgErr.ConstraintName)
		case "23514":
			if pgErr.ConstraintName == "work_orders_hold_reason_check" {
				return ErrReasonRequired
			}
			if pgErr.ConstraintName == "work_orders_emergency_close_check" {
				return ErrRetroactiveApprovalRequired
			}
			return fmt.Errorf("%w: constraint %s", ErrValidation, pgErr.ConstraintName)
		}
	}
	return fmt.Errorf("workorders: %s: %w", op, err)
}
