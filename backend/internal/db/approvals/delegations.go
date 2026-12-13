package approvals

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/audit"
)

const delegationSelectColumns = `
	id, delegator_user_id, delegate_user_id, document_type,
	starts_at, ends_at, reason, status, revoked_at, revoked_by, created_at`

// ListDelegations returns delegations visible to actor (all in tenant if allTenant is true).
func (s *Store) ListDelegations(ctx context.Context, actor uuid.UUID, allTenant bool) ([]Delegation, error) {
	if !allTenant && actor == uuid.Nil {
		return nil, fieldErr("actor", "required")
	}
	var list []Delegation
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var (
			rows pgx.Rows
			err  error
		)
		if allTenant {
			rows, err = tx.Query(ctx, `
				SELECT `+delegationSelectColumns+`
				  FROM public.approval_delegations
				 ORDER BY created_at DESC, id DESC
				 LIMIT 200`)
		} else {
			rows, err = tx.Query(ctx, `
				SELECT `+delegationSelectColumns+`
				  FROM public.approval_delegations
				 WHERE delegator_user_id = $1 OR delegate_user_id = $1
				 ORDER BY created_at DESC, id DESC
				 LIMIT 200`, actor)
		}
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, scanDelegationRow)
		return err
	})
	if err != nil {
		return nil, mapPGError(err, "list delegations")
	}
	return list, nil
}

// CreateDelegation creates a time-bounded delegation with actor as the delegator.
func (s *Store) CreateDelegation(ctx context.Context, actor uuid.UUID, in DelegationInput) (Delegation, error) {
	errs := map[string]string{}
	if actor == uuid.Nil {
		errs["actor"] = "required"
	}
	if in.DelegateUserID == uuid.Nil {
		errs["delegate_user_id"] = "required"
	} else if in.DelegateUserID == actor {
		errs["delegate_user_id"] = "cannot_delegate_to_self"
	}
	if in.DocumentType != nil && !in.DocumentType.Valid() {
		errs["document_type"] = "invalid"
	}
	if in.StartsAt.IsZero() {
		errs["starts_at"] = "required"
	}
	if in.EndsAt.IsZero() {
		errs["ends_at"] = "required"
	}
	if !in.StartsAt.IsZero() && !in.EndsAt.IsZero() && !in.EndsAt.After(in.StartsAt) {
		errs["ends_at"] = "must_be_after_starts_at"
	}
	reason := strings.TrimSpace(in.Reason)
	if len(reason) > 500 {
		errs["reason"] = "too_long"
	} else if !isValidText(reason, true) {
		errs["reason"] = "invalid_characters"
	}
	if len(errs) > 0 {
		return Delegation{}, &ValidationError{Fields: errs}
	}

	var out Delegation
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var status string
		if err := tx.QueryRow(ctx, `SELECT status FROM public.users WHERE id = $1`, in.DelegateUserID).Scan(&status); err != nil {
			if errors.Is(err, db.ErrNoRows) {
				return fieldErr("delegate_user_id", "not_found")
			}
			return err
		}
		if status != "active" {
			return fieldErr("delegate_user_id", "inactive")
		}

		d, err := scanDelegation(tx.QueryRow(ctx, `
			INSERT INTO public.approval_delegations (
				delegator_user_id, delegate_user_id, document_type,
				starts_at, ends_at, reason, status
			) VALUES ($1, $2, $3, $4, $5, $6, 'ACTIVE')
			RETURNING `+delegationSelectColumns,
			actor,
			in.DelegateUserID,
			docTypePtrString(in.DocumentType),
			in.StartsAt,
			in.EndsAt,
			reason,
		))
		if err != nil {
			return err
		}
		auditData := map[string]any{
			"delegator_user_id": actor.String(),
			"delegate_user_id":  in.DelegateUserID.String(),
		}
		if in.DocumentType != nil {
			auditData["document_type"] = string(*in.DocumentType)
		}
		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "approval_delegation.created",
			EntityType: "approval_delegation",
			EntityID:   d.ID,
			Data:       auditData,
		}); err != nil {
			return err
		}
		out = d
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrValidation) {
			return Delegation{}, err
		}
		return Delegation{}, mapPGError(err, "create delegation")
	}
	return out, nil
}

// RevokeDelegation revokes an active delegation. Only the delegator or an admin may revoke it.
func (s *Store) RevokeDelegation(ctx context.Context, actor, id uuid.UUID, isAdmin bool) (Delegation, error) {
	if actor == uuid.Nil {
		return Delegation{}, fieldErr("actor", "required")
	}
	var out Delegation
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		d, err := scanDelegation(tx.QueryRow(ctx, `
			SELECT `+delegationSelectColumns+`
			  FROM public.approval_delegations
			 WHERE id = $1
			   FOR UPDATE`, id))
		if err != nil {
			return err
		}
		if !isAdmin && d.DelegatorUserID != actor {
			return ErrForbidden
		}
		if d.Status != DelegationActive {
			return ErrNotPending
		}

		updated, err := scanDelegation(tx.QueryRow(ctx, `
			UPDATE public.approval_delegations
			   SET status = 'REVOKED',
			       revoked_at = now(),
			       revoked_by = $1
			 WHERE id = $2
			 RETURNING `+delegationSelectColumns, actor, id))
		if err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "approval_delegation.revoked",
			EntityType: "approval_delegation",
			EntityID:   id,
			Data: map[string]any{
				"delegator_user_id": updated.DelegatorUserID.String(),
				"delegate_user_id":  updated.DelegateUserID.String(),
			},
		}); err != nil {
			return err
		}
		out = updated
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrForbidden) || errors.Is(err, ErrNotPending) || errors.Is(err, ErrNotFound) {
			return Delegation{}, err
		}
		return Delegation{}, mapPGError(err, "revoke delegation")
	}
	return out, nil
}

func scanDelegation(row pgx.Row) (Delegation, error) {
	var (
		d       Delegation
		docType *string
		status  string
	)
	err := row.Scan(
		&d.ID, &d.DelegatorUserID, &d.DelegateUserID, &docType,
		&d.StartsAt, &d.EndsAt, &d.Reason, &status,
		&d.RevokedAt, &d.RevokedBy, &d.CreatedAt,
	)
	if err != nil {
		return Delegation{}, err
	}
	if docType != nil {
		dt := DocumentType(*docType)
		d.DocumentType = &dt
	}
	d.Status = DelegationStatus(status)
	return d, nil
}

func scanDelegationRow(row pgx.CollectableRow) (Delegation, error) {
	return scanDelegation(row)
}
