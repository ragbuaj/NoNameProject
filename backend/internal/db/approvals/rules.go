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

const ruleSelectColumns = `
	id, name, document_type, min_cost::text, max_cost::text,
	site_id, category_id, priority, priority_order, is_active,
	version, created_by, created_at, updated_at`

const ruleStepSelectColumns = `
	id, rule_id, step_no, approver_type, role_id, site_mode,
	parent_levels, specific_site_id, user_id, reminder_hours,
	timeout_hours, escalation_type, escalation_role_id, escalation_user_id`

// ListRules returns approval rules in priority order with their ordered steps.
func (s *Store) ListRules(ctx context.Context, filter RuleFilter) ([]Rule, error) {
	var rules []Rule
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var (
			args  []any
			where []string
		)
		if filter.DocumentType != nil {
			args = append(args, string(*filter.DocumentType))
			where = append(where, "document_type = $"+itoa(len(args)))
		}
		if filter.IsActive != nil {
			args = append(args, *filter.IsActive)
			where = append(where, "is_active = $"+itoa(len(args)))
		}
		q := `SELECT ` + ruleSelectColumns + ` FROM public.approval_rules`
		if len(where) > 0 {
			q += ` WHERE ` + strings.Join(where, " AND ")
		}
		q += ` ORDER BY priority_order ASC, created_at ASC, id ASC`

		rows, err := tx.Query(ctx, q, args...)
		if err != nil {
			return err
		}
		rules, err = pgx.CollectRows(rows, scanRuleRow)
		if err != nil {
			return err
		}
		if len(rules) == 0 {
			return nil
		}
		return loadRuleSteps(ctx, tx, rules)
	})
	if err != nil {
		return nil, mapPGError(err, "list rules")
	}
	return rules, nil
}

// GetRule returns a single approval rule and its steps.
func (s *Store) GetRule(ctx context.Context, id uuid.UUID) (Rule, error) {
	var r Rule
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var err error
		r, err = getRuleTx(ctx, tx, id)
		return err
	})
	if err != nil {
		return Rule{}, mapPGError(err, "get rule")
	}
	return r, nil
}

// CreateRule validates and creates an approval rule and its steps atomically.
func (s *Store) CreateRule(ctx context.Context, actor uuid.UUID, in RuleInput) (Rule, error) {
	if actor == uuid.Nil {
		return Rule{}, fieldErr("actor", "required")
	}
	if err := in.Validate(); err != nil {
		return Rule{}, err
	}

	var out Rule
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var ruleID uuid.UUID
		err := tx.QueryRow(ctx, `
			INSERT INTO public.approval_rules (
				name, document_type, min_cost, max_cost, site_id, category_id,
				priority, priority_order, is_active, created_by
			) VALUES ($1, $2, $3::numeric, $4::numeric, $5, $6, $7, $8, $9, $10)
			RETURNING id`,
			strings.TrimSpace(in.Name),
			string(in.DocumentType),
			trimPtrString(in.MinCost),
			trimPtrString(in.MaxCost),
			in.SiteID,
			in.CategoryID,
			priorityPtrString(in.Priority),
			in.PriorityOrder,
			in.IsActive,
			actor,
		).Scan(&ruleID)
		if err != nil {
			return err
		}
		if err := insertRuleStepsTx(ctx, tx, ruleID, in.Steps); err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "approval_rule.created",
			EntityType: "approval_rule",
			EntityID:   ruleID,
			Data: map[string]any{
				"document_type":  string(in.DocumentType),
				"priority_order": in.PriorityOrder,
				"is_active":      in.IsActive,
				"step_count":     len(in.Steps),
			},
		}); err != nil {
			return err
		}
		out, err = getRuleTx(ctx, tx, ruleID)
		return err
	})
	if err != nil {
		return Rule{}, mapPGError(err, "create rule")
	}
	return out, nil
}

// UpdateRule replaces an approval rule and its steps with optimistic version checking.
func (s *Store) UpdateRule(ctx context.Context, actor, id uuid.UUID, version int32, in RuleInput) (Rule, error) {
	if actor == uuid.Nil {
		return Rule{}, fieldErr("actor", "required")
	}
	if version < 1 {
		return Rule{}, fieldErr("version", "invalid")
	}
	if err := in.Validate(); err != nil {
		return Rule{}, err
	}

	var out Rule
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE public.approval_rules
			   SET name = $1,
			       document_type = $2,
			       min_cost = $3::numeric,
			       max_cost = $4::numeric,
			       site_id = $5,
			       category_id = $6,
			       priority = $7,
			       priority_order = $8,
			       is_active = $9,
			       version = version + 1,
			       updated_at = now()
			 WHERE id = $10 AND version = $11`,
			strings.TrimSpace(in.Name),
			string(in.DocumentType),
			trimPtrString(in.MinCost),
			trimPtrString(in.MaxCost),
			in.SiteID,
			in.CategoryID,
			priorityPtrString(in.Priority),
			in.PriorityOrder,
			in.IsActive,
			id,
			version,
		)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			var exists bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM public.approval_rules WHERE id = $1)`, id).Scan(&exists); err != nil {
				return err
			}
			if exists {
				return ErrVersionConflict
			}
			return ErrNotFound
		}

		if _, err := tx.Exec(ctx, `DELETE FROM public.approval_rule_steps WHERE rule_id = $1`, id); err != nil {
			return err
		}
		if err := insertRuleStepsTx(ctx, tx, id, in.Steps); err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "approval_rule.updated",
			EntityType: "approval_rule",
			EntityID:   id,
			Data: map[string]any{
				"document_type":  string(in.DocumentType),
				"priority_order": in.PriorityOrder,
				"is_active":      in.IsActive,
				"step_count":     len(in.Steps),
				"version":        version + 1,
			},
		}); err != nil {
			return err
		}
		out, err = getRuleTx(ctx, tx, id)
		return err
	})
	if err != nil {
		if errors.Is(err, ErrVersionConflict) || errors.Is(err, ErrNotFound) {
			return Rule{}, err
		}
		return Rule{}, mapPGError(err, "update rule")
	}
	return out, nil
}

// DeleteRule removes an approval rule and its steps without affecting historical request snapshots.
func (s *Store) DeleteRule(ctx context.Context, actor, id uuid.UUID) error {
	if actor == uuid.Nil {
		return fieldErr("actor", "required")
	}
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var docType string
		err := tx.QueryRow(ctx, `
			DELETE FROM public.approval_rules
			 WHERE id = $1
			 RETURNING document_type`, id).Scan(&docType)
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "approval_rule.deleted",
			EntityType: "approval_rule",
			EntityID:   id,
			Data: map[string]any{
				"document_type": docType,
			},
		})
	})
	if err != nil {
		return mapPGError(err, "delete rule")
	}
	return nil
}

func getRuleTx(ctx context.Context, tx db.Tx, id uuid.UUID) (Rule, error) {
	r, err := scanRule(tx.QueryRow(ctx, `SELECT `+ruleSelectColumns+` FROM public.approval_rules WHERE id = $1`, id))
	if err != nil {
		return Rule{}, err
	}
	rows, err := tx.Query(ctx, `
		SELECT `+ruleStepSelectColumns+`
		  FROM public.approval_rule_steps
		 WHERE rule_id = $1
		 ORDER BY step_no ASC`, id)
	if err != nil {
		return Rule{}, err
	}
	r.Steps, err = pgx.CollectRows(rows, scanRuleStepRow)
	if err != nil {
		return Rule{}, err
	}
	return r, nil
}

func loadRuleSteps(ctx context.Context, tx db.Tx, rules []Rule) error {
	ids := make([]uuid.UUID, len(rules))
	idx := make(map[uuid.UUID]int, len(rules))
	for i, r := range rules {
		ids[i] = r.ID
		idx[r.ID] = i
	}
	rows, err := tx.Query(ctx, `
		SELECT `+ruleStepSelectColumns+`
		  FROM public.approval_rule_steps
		 WHERE rule_id = ANY($1)
		 ORDER BY rule_id, step_no ASC`, ids)
	if err != nil {
		return err
	}
	steps, err := pgx.CollectRows(rows, scanRuleStepRow)
	if err != nil {
		return err
	}
	for _, st := range steps {
		if i, ok := idx[st.RuleID]; ok {
			rules[i].Steps = append(rules[i].Steps, st)
		}
	}
	return nil
}

func insertRuleStepsTx(ctx context.Context, tx db.Tx, ruleID uuid.UUID, steps []RuleStepInput) error {
	for _, st := range steps {
		esc := st.EscalationType
		if esc == "" {
			esc = EscalateNextStep
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO public.approval_rule_steps (
				rule_id, step_no, approver_type, role_id, site_mode, parent_levels,
				specific_site_id, user_id, reminder_hours, timeout_hours,
				escalation_type, escalation_role_id, escalation_user_id
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
			ruleID,
			st.StepNo,
			string(st.ApproverType),
			st.RoleID,
			siteModePtrString(st.SiteMode),
			st.ParentLevels,
			st.SpecificSiteID,
			st.UserID,
			st.ReminderHours,
			st.TimeoutHours,
			string(esc),
			st.EscalationRoleID,
			st.EscalationUserID,
		); err != nil {
			return err
		}
	}
	return nil
}

func scanRule(row pgx.Row) (Rule, error) {
	var (
		r        Rule
		docType  string
		priority *string
	)
	err := row.Scan(
		&r.ID, &r.Name, &docType, &r.MinCost, &r.MaxCost,
		&r.SiteID, &r.CategoryID, &priority, &r.PriorityOrder, &r.IsActive,
		&r.Version, &r.CreatedBy, &r.CreatedAt, &r.UpdatedAt,
	)
	if err != nil {
		return Rule{}, err
	}
	r.DocumentType = DocumentType(docType)
	if priority != nil {
		p := Priority(*priority)
		r.Priority = &p
	}
	return r, nil
}

func scanRuleRow(row pgx.CollectableRow) (Rule, error) {
	return scanRule(row)
}

func scanRuleStepRow(row pgx.CollectableRow) (RuleStep, error) {
	var (
		st           RuleStep
		approverType string
		siteMode     *string
		escType      string
	)
	err := row.Scan(
		&st.ID, &st.RuleID, &st.StepNo, &approverType, &st.RoleID, &siteMode,
		&st.ParentLevels, &st.SpecificSiteID, &st.UserID, &st.ReminderHours,
		&st.TimeoutHours, &escType, &st.EscalationRoleID, &st.EscalationUserID,
	)
	if err != nil {
		return RuleStep{}, err
	}
	st.ApproverType = ApproverType(approverType)
	if siteMode != nil {
		m := SiteMode(*siteMode)
		st.SiteMode = &m
	}
	st.EscalationType = EscalationType(escType)
	return st, nil
}

func priorityPtrString(p *Priority) *string {
	if p == nil {
		return nil
	}
	s := string(*p)
	return &s
}

func siteModePtrString(m *SiteMode) *string {
	if m == nil {
		return nil
	}
	s := string(*m)
	return &s
}

func docTypePtrString(d *DocumentType) *string {
	if d == nil {
		return nil
	}
	s := string(*d)
	return &s
}
