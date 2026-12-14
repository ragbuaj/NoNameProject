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
	// ErrTaskNotFound: no such checklist task on this work order.
	ErrTaskNotFound = errors.New("workorders: task not found")
	// ErrPartNotFound: no such part line on this work order.
	ErrPartNotFound = errors.New("workorders: part not found")
	// ErrLaborNotFound: no such labor entry on this work order.
	ErrLaborNotFound = errors.New("workorders: labor entry not found")
	// ErrPhotoNotFound: no such photo on this work order.
	ErrPhotoNotFound = errors.New("workorders: photo not found")
	// ErrPhotoLimit: work order has reached the maximum allowed photo count.
	ErrPhotoLimit = errors.New("workorders: maximum photos per work order reached")
	// ErrTimerAlreadyRunning: labor timer is already running for this entry.
	ErrTimerAlreadyRunning = errors.New("workorders: labor timer is already running")
	// ErrTimerNotRunning: labor timer is not currently running for this entry.
	ErrTimerNotRunning = errors.New("workorders: labor timer is not running")
	// ErrCompletionUnmet: one or more completion requirements are unmet when transitioning to SELESAI.
	ErrCompletionUnmet = errors.New("workorders: completion requirements not met")
	// ErrInvalidFailureHierarchy: failure symptom/cause/action hierarchy is invalid or inactive.
	ErrInvalidFailureHierarchy = errors.New("workorders: invalid failure code hierarchy")
	// ErrConditionInactive: selected post-work asset condition is not active.
	ErrConditionInactive = errors.New("workorders: asset condition is not active")
	// ErrToolNotFound: no such tool reservation row on this work order.
	ErrToolNotFound = errors.New("workorders: tool not found")
	// ErrToolConflict: tool reservation overlaps with an existing active booking.
	ErrToolConflict = errors.New("workorders: tool reservation overlaps with an existing booking")
	// ErrToolAlreadyLoaned: tool asset is currently checked out.
	ErrToolAlreadyLoaned = errors.New("workorders: tool is currently checked out")
	// ErrInvalidToolStatus: tool reservation status does not allow this action.
	ErrInvalidToolStatus = errors.New("workorders: tool reservation status does not allow this action")
)

// CompletionError reports which completion requirements are unmet when transitioning to SELESAI.
type CompletionError struct {
	Reasons []string
}

func (e *CompletionError) Error() string {
	return "workorders: completion requirements not met: " + strings.Join(e.Reasons, ", ")
}

func (e *CompletionError) Unwrap() error { return ErrCompletionUnmet }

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
	"work_orders_work_request_fk":        "work_request_id",
	"work_orders_job_template_fk":        "job_template_id",
	"work_orders_asset_fk":               "asset_id",
	"work_orders_company_fk":             "company_id",
	"work_orders_site_fk":                "site_id",
	"work_orders_department_fk":          "department_id",
	"work_orders_assigned_employee_fk":   "assigned_employee_id",
	"work_orders_vendor_fk":              "vendor_id",
	"work_orders_created_by_fk":          "created_by",
	"wo_parts_asset_component_fk":        "parts.asset_component_id",
	"wo_tools_tool_asset_fk":             "tools.tool_asset_id",
	"wo_labor_employee_fk":               "labor.employee_id",
	"work_orders_failure_symptom_fk":     "failure_symptom_id",
	"work_orders_failure_cause_fk":       "failure_cause_id",
	"work_orders_failure_action_fk":      "failure_action_id",
	"work_orders_post_work_condition_fk": "post_work_condition_id",
	"wo_photos_uploaded_by_fk":           "uploaded_by",
	"wo_tools_borrower_employee_fk":      "borrower_employee_id",
	"wo_tools_checked_out_by_fk":         "checked_out_by",
	"wo_tools_returned_by_fk":            "returned_by",
	"wo_tools_return_condition_fk":       "return_condition_id",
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
		errors.Is(err, ErrBusy) ||
		errors.Is(err, ErrTaskNotFound) ||
		errors.Is(err, ErrPartNotFound) ||
		errors.Is(err, ErrLaborNotFound) ||
		errors.Is(err, ErrPhotoNotFound) ||
		errors.Is(err, ErrPhotoLimit) ||
		errors.Is(err, ErrTimerAlreadyRunning) ||
		errors.Is(err, ErrTimerNotRunning) ||
		errors.Is(err, ErrCompletionUnmet) ||
		errors.Is(err, ErrInvalidFailureHierarchy) ||
		errors.Is(err, ErrConditionInactive) ||
		errors.Is(err, ErrToolNotFound) ||
		errors.Is(err, ErrToolConflict) ||
		errors.Is(err, ErrToolAlreadyLoaned) ||
		errors.Is(err, ErrInvalidToolStatus)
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
		case "23P01":
			if pgErr.ConstraintName == "wo_tools_no_overlap_excl" {
				return ErrToolConflict
			}
			return fmt.Errorf("%w: exclusion %s", ErrValidation, pgErr.ConstraintName)
		case "23505":
			if pgErr.ConstraintName == "work_orders_work_request_uniq" {
				return ErrWorkRequestAlreadyLinked
			}
			if pgErr.ConstraintName == "wo_tools_active_loan_uniq" {
				return ErrToolAlreadyLoaned
			}
			return fmt.Errorf("%w: duplicate %s", ErrValidation, pgErr.ConstraintName)
		case "23503":
			if pgErr.ConstraintName == "assets_parent_fk" {
				return fieldErr("asset_component_id", "different_site")
			}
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
			if pgErr.ConstraintName == "assets_no_cycle" || pgErr.ConstraintName == "assets_not_own_parent" {
				return fieldErr("asset_component_id", "cycle")
			}
			if pgErr.ConstraintName == "assets_max_depth" {
				return fieldErr("asset_component_id", "too_deep")
			}
			return fmt.Errorf("%w: constraint %s", ErrValidation, pgErr.ConstraintName)
		}
	}
	return fmt.Errorf("workorders: %s: %w", op, err)
}
