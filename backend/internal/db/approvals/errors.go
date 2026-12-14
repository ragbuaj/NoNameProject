package approvals

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ragbuaj/NoNameProject/backend/internal/db"
)

var (
	// ErrNotFound: no such approval record in this tenant.
	ErrNotFound = errors.New("approvals: not found")
	// ErrValidation: request payload failed domain validation.
	ErrValidation = errors.New("approvals: validation failed")
	// ErrVersionConflict: record changed since it was read.
	ErrVersionConflict = errors.New("approvals: version conflict")
	// ErrSelfApproval: requester cannot approve or reject their own request.
	ErrSelfApproval = errors.New("approvals: requester cannot approve own request")
	// ErrNotApprover: actor is not an eligible direct or delegate approver for the current step.
	ErrNotApprover = errors.New("approvals: actor is not an eligible approver")
	// ErrNotPending: approval request is not in a pending state for this action.
	ErrNotPending = errors.New("approvals: request is not pending")
	// ErrNoteRequired: rejection requires a non-empty note.
	ErrNoteRequired = errors.New("approvals: rejection note is required")
	// ErrNoMatchingRule: no active approval rule matched the submitted document.
	ErrNoMatchingRule = errors.New("approvals: no matching active rule")
	// ErrAlreadyPending: document already has an active pending or escalated approval request.
	ErrAlreadyPending = errors.New("approvals: document already has an active approval request")
	// ErrBusy: lock timeout or deadlock; caller may retry.
	ErrBusy = errors.New("approvals: busy, try again")
	// ErrForbidden: caller is not allowed to perform this operation.
	ErrForbidden = errors.New("approvals: forbidden")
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
	return "approvals: validation failed: " + strings.Join(parts, ", ")
}

func (e *ValidationError) Unwrap() error { return ErrValidation }

func fieldErr(field, code string) error {
	return &ValidationError{Fields: map[string]string{field: code}}
}

var fkConstraintFields = map[string]string{
	"approval_rules_site_fk":                 "site_id",
	"approval_rules_category_fk":             "category_id",
	"approval_rules_created_by_fk":           "created_by",
	"approval_rule_steps_rule_fk":            "rule_id",
	"approval_rule_steps_role_fk":            "steps.role_id",
	"approval_rule_steps_specific_site_fk":   "steps.specific_site_id",
	"approval_rule_steps_user_fk":            "steps.user_id",
	"approval_rule_steps_escalation_role_fk": "steps.escalation_role_id",
	"approval_rule_steps_escalation_user_fk": "steps.escalation_user_id",
	"approval_delegations_delegator_fk":      "delegator_user_id",
	"approval_delegations_delegate_fk":       "delegate_user_id",
	"approval_delegations_revoked_by_fk":     "revoked_by",
	"approval_requests_company_fk":           "company_id",
	"approval_requests_site_fk":              "site_id",
	"approval_requests_destination_site_fk":  "destination_site_id",
	"approval_requests_department_fk":        "department_id",
	"approval_requests_category_fk":          "category_id",
	"approval_requests_requester_fk":         "requester_user_id",
	"approval_request_steps_request_fk":      "request_id",
	"approval_actions_request_fk":            "request_id",
	"approval_actions_actor_fk":              "actor_user_id",
	"approval_actions_on_behalf_of_fk":       "on_behalf_of_user_id",
}

func mapPGError(err error, op string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, db.ErrNoRows) {
		return ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "55P03", "40P01":
			return fmt.Errorf("%w: %w", ErrBusy, pgErr)
		case "23505":
			if pgErr.ConstraintName == "approval_requests_active_doc_key" {
				return ErrAlreadyPending
			}
			return fmt.Errorf("%w: duplicate %s", ErrValidation, pgErr.ConstraintName)
		case "23503":
			if field, ok := fkConstraintFields[pgErr.ConstraintName]; ok {
				return fieldErr(field, "not_found")
			}
			return fmt.Errorf("%w: invalid reference %s", ErrValidation, pgErr.ConstraintName)
		case "23514":
			if pgErr.ConstraintName == "approval_actions_reject_note_check" {
				return ErrNoteRequired
			}
			return fmt.Errorf("%w: constraint %s", ErrValidation, pgErr.ConstraintName)
		}
	}
	return fmt.Errorf("approvals: %s: %w", op, err)
}
