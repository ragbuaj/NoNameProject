package approvals

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ragbuaj/NoNameProject/backend/internal/db"
)

// ResolveStepCandidates resolves the eligible direct and delegated approvers for a step.
// The document requester is always excluded (self-approval prohibition).
func ResolveStepCandidates(ctx context.Context, tx db.Tx, doc DocumentContext, step RequestStep) (*uuid.UUID, []Candidate, error) {
	var (
		resolvedSiteID *uuid.UUID
		baseUsers      []uuid.UUID
		err            error
	)

	switch step.ApproverType {
	case ApproverUser:
		if step.UserID == nil {
			return nil, nil, nil
		}
		baseUsers, err = resolveActiveUserTx(ctx, tx, *step.UserID)
		if err != nil {
			return nil, nil, err
		}
	case ApproverRole:
		if step.RoleID == nil || step.SiteMode == nil {
			return nil, nil, nil
		}
		targetSite, found, err := resolveSiteIDTx(ctx, tx, doc.SiteID, doc.DestinationSiteID, *step.SiteMode, step.ParentLevels, step.SpecificSiteID)
		if err != nil {
			return nil, nil, err
		}
		if !found {
			return nil, nil, nil
		}
		resolvedSiteID = &targetSite
		baseUsers, err = resolveRoleUsersTx(ctx, tx, *step.RoleID, targetSite, doc.DepartmentID)
		if err != nil {
			return nil, nil, err
		}
	default:
		return nil, nil, nil
	}

	candidates, err := expandWithDelegatesTx(ctx, tx, doc, baseUsers)
	if err != nil {
		return resolvedSiteID, nil, err
	}
	return resolvedSiteID, candidates, nil
}

func resolveSiteIDTx(
	ctx context.Context,
	tx db.Tx,
	docSiteID uuid.UUID,
	destinationSiteID *uuid.UUID,
	mode SiteMode,
	parentLevels *int32,
	specificSiteID *uuid.UUID,
) (uuid.UUID, bool, error) {
	switch mode {
	case SiteModeDocument:
		return docSiteID, true, nil
	case SiteModeDestination:
		if destinationSiteID == nil || *destinationSiteID == uuid.Nil {
			return uuid.Nil, false, nil
		}
		return *destinationSiteID, true, nil
	case SiteModeSpecific:
		if specificSiteID == nil || *specificSiteID == uuid.Nil {
			return uuid.Nil, false, nil
		}
		return *specificSiteID, true, nil
	case SiteModeParent:
		if parentLevels == nil || *parentLevels < 1 {
			return uuid.Nil, false, nil
		}
		var ancestorID uuid.UUID
		err := tx.QueryRow(ctx, `
			SELECT ancestor_id
			  FROM public.site_paths
			 WHERE descendant_id = $1 AND depth = $2`,
			docSiteID, *parentLevels,
		).Scan(&ancestorID)
		if errors.Is(err, db.ErrNoRows) {
			return uuid.Nil, false, nil
		}
		if err != nil {
			return uuid.Nil, false, fmt.Errorf("resolve parent site: %w", err)
		}
		return ancestorID, true, nil
	default:
		return uuid.Nil, false, nil
	}
}

func resolveActiveUserTx(ctx context.Context, tx db.Tx, userID uuid.UUID) ([]uuid.UUID, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `
		SELECT id
		  FROM public.users
		 WHERE id = $1 AND status = 'active'`, userID).Scan(&id)
	if errors.Is(err, db.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("resolve active user: %w", err)
	}
	return []uuid.UUID{id}, nil
}

func resolveRoleUsersTx(
	ctx context.Context,
	tx db.Tx,
	roleID uuid.UUID,
	targetSiteID uuid.UUID,
	departmentID *uuid.UUID,
) ([]uuid.UUID, error) {
	var companyID uuid.UUID
	err := tx.QueryRow(ctx, `
		SELECT company_id
		  FROM public.sites
		 WHERE id = $1 AND is_active = true`, targetSiteID).Scan(&companyID)
	if errors.Is(err, db.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("lookup target site company: %w", err)
	}

	rows, err := tx.Query(ctx, `
		SELECT DISTINCT u.id
		  FROM public.user_role_assignments a
		  JOIN public.users u ON u.id = a.user_id AND u.status = 'active'
		  LEFT JOIN public.employees e ON e.id = u.employee_id AND e.is_active = true
		 WHERE a.role_id = $1
		   AND (
		         a.scope_type = 'TENANT'
		      OR (a.scope_type = 'COMPANY' AND a.company_id = $2)
		      OR (a.scope_type = 'SITE' AND a.site_id = $3)
		      OR (a.scope_type = 'SITE' AND a.include_descendants AND EXISTS (
		            SELECT 1
		              FROM public.site_paths p
		             WHERE p.ancestor_id = a.site_id
		               AND p.descendant_id = $3
		         ))
		   )
		   AND (
		         a.department_mode = 'ALL'
		      OR ($4::uuid IS NOT NULL AND a.department_mode = 'FIXED' AND a.department_id = $4)
		      OR ($4::uuid IS NOT NULL AND a.department_mode = 'FOLLOW_EMPLOYEE' AND e.department_id = $4)
		   )
		 ORDER BY u.id`,
		roleID, companyID, targetSiteID, departmentID,
	)
	if err != nil {
		return nil, fmt.Errorf("resolve role users: %w", err)
	}
	users, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, fmt.Errorf("collect role users: %w", err)
	}
	return users, nil
}

func expandWithDelegatesTx(ctx context.Context, tx db.Tx, doc DocumentContext, baseUsers []uuid.UUID) ([]Candidate, error) {
	if len(baseUsers) == 0 {
		return nil, nil
	}

	direct := make([]uuid.UUID, 0, len(baseUsers))
	seen := make(map[uuid.UUID]struct{}, len(baseUsers))
	candidates := make([]Candidate, 0, len(baseUsers))

	for _, uid := range baseUsers {
		if doc.IsSelfApprover(uid) {
			continue
		}
		if _, ok := seen[uid]; ok {
			continue
		}
		seen[uid] = struct{}{}
		direct = append(direct, uid)
		candidates = append(candidates, Candidate{UserID: uid})
	}
	if len(direct) == 0 {
		return nil, nil
	}

	rows, err := tx.Query(ctx, `
		SELECT d.delegate_user_id, d.delegator_user_id
		  FROM public.approval_delegations d
		  JOIN public.users u ON u.id = d.delegate_user_id AND u.status = 'active'
		 WHERE d.status = 'ACTIVE'
		   AND d.starts_at <= now()
		   AND d.ends_at > now()
		   AND d.delegator_user_id = ANY($1)
		   AND (d.document_type IS NULL OR d.document_type = $2)
		 ORDER BY d.created_at ASC, d.id ASC`,
		direct, string(doc.DocumentType),
	)
	if err != nil {
		return nil, fmt.Errorf("resolve delegates: %w", err)
	}
	type pair struct {
		delegate  uuid.UUID
		delegator uuid.UUID
	}
	pairs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (pair, error) {
		var p pair
		err := r.Scan(&p.delegate, &p.delegator)
		return p, err
	})
	if err != nil {
		return nil, fmt.Errorf("collect delegates: %w", err)
	}

	for _, p := range pairs {
		if doc.IsSelfApprover(p.delegate) {
			continue
		}
		if _, ok := seen[p.delegate]; ok {
			continue
		}
		seen[p.delegate] = struct{}{}
		delegator := p.delegator
		candidates = append(candidates, Candidate{
			UserID:           p.delegate,
			OnBehalfOfUserID: &delegator,
		})
	}
	return candidates, nil
}
