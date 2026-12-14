package approvals

import (
	"context"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/audit"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

const (
	defaultRequestLimit = 50
	maxRequestLimit     = 200
)

// Enqueuer inserts background jobs inside the caller's database transaction.
// *db.Jobs satisfies this interface.
type Enqueuer interface {
	Enqueue(ctx context.Context, tx db.Tx, args river.JobArgs, opts *river.InsertOpts) error
}

// DecisionHook runs inside the approval decision transaction when a request
// reaches a terminal APPROVED, REJECTED, or CANCELLED state.
type DecisionHook func(ctx context.Context, tx db.Tx, req Request, actor uuid.UUID, note string) error

// Store manages approval rules, delegations, requests, and state transitions.
type Store struct {
	db    *db.DB
	mu    sync.RWMutex
	jobs  Enqueuer
	hooks map[DocumentType]DecisionHook
}

// NewStore creates an approval Store. jobs may be nil when SLA background timers are disabled.
func NewStore(database *db.DB, jobs Enqueuer) *Store {
	return &Store{
		db:    database,
		jobs:  normalizeEnqueuer(jobs),
		hooks: make(map[DocumentType]DecisionHook),
	}
}

// RegisterDecisionHook registers a transactional callback invoked when an
// approval request for docType reaches APPROVED, REJECTED, or CANCELLED.
func (s *Store) RegisterDecisionHook(docType DocumentType, hook DecisionHook) {
	s.mu.Lock()
	if s.hooks == nil {
		s.hooks = make(map[DocumentType]DecisionHook)
	}
	if hook == nil {
		delete(s.hooks, docType)
	} else {
		s.hooks[docType] = hook
	}
	s.mu.Unlock()
}

func (s *Store) decisionHook(docType DocumentType) DecisionHook {
	s.mu.RLock()
	hook := s.hooks[docType]
	s.mu.RUnlock()
	return hook
}

// SetJobs attaches the River job enqueuer before workers or HTTP handlers start.
func (s *Store) SetJobs(enq Enqueuer) {
	s.mu.Lock()
	s.jobs = normalizeEnqueuer(enq)
	s.mu.Unlock()
}

func (s *Store) enqueuer() Enqueuer {
	s.mu.RLock()
	enq := s.jobs
	s.mu.RUnlock()
	return enq
}

func normalizeEnqueuer(enq Enqueuer) Enqueuer {
	if enq == nil {
		return nil
	}
	v := reflect.ValueOf(enq)
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Slice, reflect.Map, reflect.Func, reflect.Chan:
		if v.IsNil() {
			return nil
		}
	}
	return enq
}

func (s *Store) inTx(ctx context.Context, fn func(ctx context.Context, tx db.Tx) error) error {
	return s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('lock_timeout', $1, true)`, lockTimeout); err != nil {
			return err
		}
		return fn(ctx, tx)
	})
}

const requestSelectColumns = `
	id, document_type, document_id, document_ref, round, rule_id, rule_name,
	company_id, site_id, destination_site_id, department_id, category_id, cost::text, priority,
	requester_user_id, document_owner_id, status, current_step_no, total_steps, version,
	submitted_at, decided_at`

const requestStepSelectColumns = `
	id, request_id, step_no, approver_type, role_id, site_mode,
	parent_levels, specific_site_id, user_id, reminder_hours, timeout_hours,
	escalation_type, escalation_role_id, escalation_user_id,
	resolved_site_id, status, activated_at, reminded_at, due_at, decided_at`

const actionSelectColumns = `
	id, request_id, step_no, action, actor_user_id, on_behalf_of_user_id, note, created_at`

// Submit matches an active approval rule, snapshots its steps, activates step 1,
// and enqueues reminder/timeout jobs in one transaction.
func (s *Store) Submit(ctx context.Context, in SubmitInput) (Request, error) {
	if err := in.Validate(); err != nil {
		return Request{}, err
	}

	var out Request
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var err error
		out, err = s.submitTx(ctx, tx, in)
		return err
	})
	if err != nil {
		if isDomainError(err) {
			return Request{}, err
		}
		return Request{}, mapPGError(err, "submit")
	}
	return out, nil
}

// SubmitTx matches an active approval rule, snapshots its steps, activates step 1,
// and enqueues reminder/timeout jobs inside an existing database transaction.
func (s *Store) SubmitTx(ctx context.Context, tx db.Tx, in SubmitInput) (Request, error) {
	if err := in.Validate(); err != nil {
		return Request{}, err
	}
	out, err := s.submitTx(ctx, tx, in)
	if err != nil {
		if isDomainError(err) {
			return Request{}, err
		}
		return Request{}, mapPGError(err, "submit")
	}
	return out, nil
}

func (s *Store) submitTx(ctx context.Context, tx db.Tx, in SubmitInput) (Request, error) {
	if _, err := tx.Exec(ctx, `
		SELECT pg_catalog.pg_advisory_xact_lock(
			pg_catalog.hashtextextended(
				'approval_submit:' || public.current_tenant_id()::text || ':' || $1 || ':' || $2,
				0
			)
		)`,
		string(in.DocumentType), in.DocumentID.String(),
	); err != nil {
		return Request{}, err
	}

	rows, err := tx.Query(ctx, `
		SELECT `+ruleSelectColumns+`
		  FROM public.approval_rules
		 WHERE is_active = true
		   AND document_type = $1
		 ORDER BY priority_order ASC, created_at ASC, id ASC
		   FOR SHARE`,
		string(in.DocumentType))
	if err != nil {
		return Request{}, err
	}
	rules, err := pgx.CollectRows(rows, scanRuleRow)
	if err != nil {
		return Request{}, err
	}
	if len(rules) == 0 {
		return Request{}, ErrNoMatchingRule
	}
	if err := loadRuleSteps(ctx, tx, rules); err != nil {
		return Request{}, err
	}

	var matched *Rule
	for i := range rules {
		if len(rules[i].Steps) > 0 && MatchRule(rules[i], in.DocumentContext) {
			matched = &rules[i]
			break
		}
	}
	if matched == nil {
		return Request{}, ErrNoMatchingRule
	}

	var round int32
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(MAX(round), 0) + 1
		  FROM public.approval_requests
		 WHERE document_type = $1 AND document_id = $2`,
		string(in.DocumentType), in.DocumentID,
	).Scan(&round); err != nil {
		return Request{}, err
	}

	if len(matched.Steps) == 0 || len(matched.Steps) > MaxRuleSteps {
		return Request{}, fieldErr("steps", "invalid_count")
	}
	var totalSteps int32
	for range matched.Steps {
		totalSteps++
	}
	var ownerID *uuid.UUID
	if in.DocumentOwnerID != nil && *in.DocumentOwnerID != uuid.Nil {
		ownerID = in.DocumentOwnerID
	}
	var destSiteID *uuid.UUID
	if in.DestinationSiteID != nil && *in.DestinationSiteID != uuid.Nil {
		destSiteID = in.DestinationSiteID
	}
	req, err := scanRequest(tx.QueryRow(ctx, `
		INSERT INTO public.approval_requests (
			document_type, document_id, document_ref, round, rule_id, rule_name,
			company_id, site_id, destination_site_id, department_id, category_id, cost, priority,
			requester_user_id, document_owner_id, status, current_step_no, total_steps
		) VALUES (
			$1, $2, $3, $4, $5, $6,
			$7, $8, $9, $10, $11, $12::numeric, $13,
			$14, $15, 'PENDING', 1, $16
		)
		RETURNING `+requestSelectColumns,
		string(in.DocumentType),
		in.DocumentID,
		strings.TrimSpace(in.DocumentRef),
		round,
		matched.ID,
		matched.Name,
		in.CompanyID,
		in.SiteID,
		destSiteID,
		in.DepartmentID,
		in.CategoryID,
		trimPtrString(in.Cost),
		priorityPtrString(in.Priority),
		in.RequesterUserID,
		ownerID,
		totalSteps,
	))
	if err != nil {
		return Request{}, err
	}

	for _, st := range matched.Steps {
		if _, err := tx.Exec(ctx, `
			INSERT INTO public.approval_request_steps (
				request_id, step_no, approver_type, role_id, site_mode, parent_levels,
				specific_site_id, user_id, reminder_hours, timeout_hours,
				escalation_type, escalation_role_id, escalation_user_id, status
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, 'WAITING')`,
			req.ID,
			st.StepNo,
			string(st.ApproverType),
			st.RoleID,
			siteModePtrString(st.SiteMode),
			st.ParentLevels,
			st.SpecificSiteID,
			st.UserID,
			st.ReminderHours,
			st.TimeoutHours,
			string(st.EscalationType),
			st.EscalationRoleID,
			st.EscalationUserID,
		); err != nil {
			return Request{}, err
		}
	}

	if err := insertActionTx(ctx, tx, req.ID, 1, ActionSubmitted, &in.RequesterUserID, nil, ""); err != nil {
		return Request{}, err
	}
	if err := audit.Record(ctx, tx, audit.Entry{
		Actor:      in.RequesterUserID,
		Action:     "approval_request.submitted",
		EntityType: "approval_request",
		EntityID:   req.ID,
		Data: map[string]any{
			"document_type": string(in.DocumentType),
			"document_id":   in.DocumentID.String(),
			"rule_id":       matched.ID.String(),
			"round":         round,
			"total_steps":   totalSteps,
		},
	}); err != nil {
		return Request{}, err
	}

	if err := s.activateStepTx(ctx, tx, req, 1); err != nil {
		return Request{}, err
	}

	return loadRequestFullTx(ctx, tx, req.ID)
}

// Approve records an approval decision on the current pending step and advances the workflow.
func (s *Store) Approve(ctx context.Context, actor, requestID uuid.UUID, version int32, note string) (Request, error) {
	if actor == uuid.Nil {
		return Request{}, fieldErr("actor", "required")
	}
	if version < 1 {
		return Request{}, fieldErr("version", "invalid")
	}
	note = strings.TrimSpace(note)
	if len(note) > 2000 {
		return Request{}, fieldErr("note", "too_long")
	}
	if !isValidText(note, true) {
		return Request{}, fieldErr("note", "invalid_characters")
	}

	var out Request
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		req, err := lockRequestTx(ctx, tx, requestID)
		if err != nil {
			return err
		}
		if req.Version != version {
			return ErrVersionConflict
		}
		if req.Status != StatusPending {
			return ErrNotPending
		}
		if req.docContext().IsSelfApprover(actor) {
			return ErrSelfApproval
		}

		step, err := getRequestStepTx(ctx, tx, req.ID, req.CurrentStepNo)
		if err != nil {
			return err
		}
		_, candidates, err := ResolveStepCandidates(ctx, tx, req.docContext(), step)
		if err != nil {
			return err
		}
		cand, ok := findCandidate(candidates, actor)
		if !ok {
			return ErrNotApprover
		}

		if err := insertActionTx(ctx, tx, req.ID, req.CurrentStepNo, ActionApproved, &actor, cand.OnBehalfOfUserID, note); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE public.approval_request_steps
			   SET status = 'APPROVED',
			       decided_at = now()
			 WHERE id = $1`, step.ID); err != nil {
			return err
		}

		auditData := map[string]any{
			"document_type": string(req.DocumentType),
			"document_id":   req.DocumentID.String(),
			"step_no":       req.CurrentStepNo,
		}
		if cand.OnBehalfOfUserID != nil {
			auditData["on_behalf_of_user_id"] = cand.OnBehalfOfUserID.String()
		}

		if req.CurrentStepNo < req.TotalSteps {
			nextStep := req.CurrentStepNo + 1
			if _, err := tx.Exec(ctx, `
				UPDATE public.approval_requests
				   SET current_step_no = $1,
				       version = version + 1
				 WHERE id = $2`, nextStep, req.ID); err != nil {
				return err
			}
			req.CurrentStepNo = nextStep
			req.Version++
			if err := s.activateStepTx(ctx, tx, req, nextStep); err != nil {
				return err
			}
		} else {
			if _, err := tx.Exec(ctx, `
				UPDATE public.approval_requests
				   SET status = 'APPROVED',
				       version = version + 1,
				       decided_at = now()
				 WHERE id = $1`, req.ID); err != nil {
				return err
			}
			auditData["final"] = true
		}

		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "approval_request.approved",
			EntityType: "approval_request",
			EntityID:   req.ID,
			Data:       auditData,
		}); err != nil {
			return err
		}

		out, err = loadRequestFullTx(ctx, tx, req.ID)
		if err != nil {
			return err
		}
		if out.Status == StatusApproved {
			if hook := s.decisionHook(out.DocumentType); hook != nil {
				if err := hook(ctx, tx, out, actor, note); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		if isDomainError(err) {
			return Request{}, err
		}
		return Request{}, mapPGError(err, "approve")
	}
	return out, nil
}

// Reject rejects the current pending step with a mandatory reason note.
func (s *Store) Reject(ctx context.Context, actor, requestID uuid.UUID, version int32, note string) (Request, error) {
	if actor == uuid.Nil {
		return Request{}, fieldErr("actor", "required")
	}
	if version < 1 {
		return Request{}, fieldErr("version", "invalid")
	}
	note = strings.TrimSpace(note)
	if note == "" {
		return Request{}, ErrNoteRequired
	}
	if len(note) > 2000 {
		return Request{}, fieldErr("note", "too_long")
	}
	if !isValidText(note, true) {
		return Request{}, fieldErr("note", "invalid_characters")
	}

	var out Request
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		req, err := lockRequestTx(ctx, tx, requestID)
		if err != nil {
			return err
		}
		if req.Version != version {
			return ErrVersionConflict
		}
		if req.Status != StatusPending {
			return ErrNotPending
		}
		if req.docContext().IsSelfApprover(actor) {
			return ErrSelfApproval
		}

		step, err := getRequestStepTx(ctx, tx, req.ID, req.CurrentStepNo)
		if err != nil {
			return err
		}
		_, candidates, err := ResolveStepCandidates(ctx, tx, req.docContext(), step)
		if err != nil {
			return err
		}
		cand, ok := findCandidate(candidates, actor)
		if !ok {
			return ErrNotApprover
		}

		if err := insertActionTx(ctx, tx, req.ID, req.CurrentStepNo, ActionRejected, &actor, cand.OnBehalfOfUserID, note); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE public.approval_request_steps
			   SET status = 'REJECTED',
			       decided_at = now()
			 WHERE id = $1`, step.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE public.approval_request_steps
			   SET status = 'SKIPPED_CANCELLED'
			 WHERE request_id = $1 AND status = 'WAITING'`, req.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE public.approval_requests
			   SET status = 'REJECTED',
			       version = version + 1,
			       decided_at = now()
			 WHERE id = $1`, req.ID); err != nil {
			return err
		}

		auditData := map[string]any{
			"document_type": string(req.DocumentType),
			"document_id":   req.DocumentID.String(),
			"step_no":       req.CurrentStepNo,
		}
		if cand.OnBehalfOfUserID != nil {
			auditData["on_behalf_of_user_id"] = cand.OnBehalfOfUserID.String()
		}
		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "approval_request.rejected",
			EntityType: "approval_request",
			EntityID:   req.ID,
			Data:       auditData,
		}); err != nil {
			return err
		}

		out, err = loadRequestFullTx(ctx, tx, req.ID)
		if err != nil {
			return err
		}
		if out.Status == StatusRejected {
			if hook := s.decisionHook(out.DocumentType); hook != nil {
				if err := hook(ctx, tx, out, actor, note); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		if isDomainError(err) {
			return Request{}, err
		}
		return Request{}, mapPGError(err, "reject")
	}
	return out, nil
}

// Cancel cancels a pending, escalated, or previously approved request (e.g. material document change).
func (s *Store) Cancel(ctx context.Context, actor, requestID uuid.UUID, note string) (Request, error) {
	if actor == uuid.Nil {
		return Request{}, fieldErr("actor", "required")
	}
	note = strings.TrimSpace(note)
	if len(note) > 2000 {
		return Request{}, fieldErr("note", "too_long")
	}
	if !isValidText(note, true) {
		return Request{}, fieldErr("note", "invalid_characters")
	}

	var out Request
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		req, err := lockRequestTx(ctx, tx, requestID)
		if err != nil {
			return err
		}
		switch req.Status {
		case StatusPending, StatusEscalated, StatusApproved:
		default:
			return ErrNotPending
		}

		if _, err := tx.Exec(ctx, `
			UPDATE public.approval_request_steps
			   SET status = 'SKIPPED_CANCELLED'
			 WHERE request_id = $1 AND status IN ('WAITING', 'PENDING')`, req.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE public.approval_requests
			   SET status = 'CANCELLED',
			       version = version + 1,
			       decided_at = now()
			 WHERE id = $1`, req.ID); err != nil {
			return err
		}
		if err := insertActionTx(ctx, tx, req.ID, req.CurrentStepNo, ActionCancelled, &actor, nil, note); err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "approval_request.cancelled",
			EntityType: "approval_request",
			EntityID:   req.ID,
			Data: map[string]any{
				"document_type":   string(req.DocumentType),
				"document_id":     req.DocumentID.String(),
				"previous_status": string(req.Status),
			},
		}); err != nil {
			return err
		}

		out, err = loadRequestFullTx(ctx, tx, req.ID)
		if err != nil {
			return err
		}
		if out.Status == StatusCancelled {
			if hook := s.decisionHook(out.DocumentType); hook != nil {
				if err := hook(ctx, tx, out, actor, note); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		if isDomainError(err) {
			return Request{}, err
		}
		return Request{}, mapPGError(err, "cancel")
	}
	return out, nil
}

// GetRequest loads one request with its steps and actions if actor is permitted to view it.
func (s *Store) GetRequest(ctx context.Context, actor, id uuid.UUID, isAdmin bool) (Request, error) {
	if !isAdmin && actor == uuid.Nil {
		return Request{}, fieldErr("actor", "required")
	}
	var out Request
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		req, err := loadRequestFullTx(ctx, tx, id)
		if err != nil {
			return err
		}
		if !isAdmin {
			allowed := req.RequesterUserID == actor
			if !allowed {
				for _, a := range req.Actions {
					if a.ActorUserID != nil && *a.ActorUserID == actor {
						allowed = true
						break
					}
					if a.OnBehalfOfUserID != nil && *a.OnBehalfOfUserID == actor {
						allowed = true
						break
					}
				}
			}
			if !allowed && req.Status == StatusPending {
				for _, st := range req.Steps {
					if st.StepNo == req.CurrentStepNo {
						_, candidates, err := ResolveStepCandidates(ctx, tx, req.docContext(), st)
						if err != nil {
							return err
						}
						if _, ok := findCandidate(candidates, actor); ok {
							allowed = true
						}
						break
					}
				}
			}
			if !allowed {
				return ErrForbidden
			}
		}
		out = req
		return nil
	})
	if err != nil {
		if isDomainError(err) {
			return Request{}, err
		}
		return Request{}, mapPGError(err, "get request")
	}
	return out, nil
}

// ListRequests lists approval requests filtered by RequestFilter.
func (s *Store) ListRequests(ctx context.Context, actor uuid.UUID, filter RequestFilter, isAdmin bool) ([]Request, error) {
	if !isAdmin && actor == uuid.Nil {
		return nil, fieldErr("actor", "required")
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = defaultRequestLimit
	}
	if limit > maxRequestLimit {
		limit = maxRequestLimit
	}

	var list []Request
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var (
			args  []any
			where []string
		)
		if !isAdmin {
			args = append(args, actor)
			p := "$" + itoa(len(args))
			where = append(where, "(requester_user_id = "+p+" OR EXISTS (SELECT 1 FROM public.approval_actions aa WHERE aa.request_id = approval_requests.id AND (aa.actor_user_id = "+p+" OR aa.on_behalf_of_user_id = "+p+")))")
		}
		if filter.Status != nil {
			args = append(args, string(*filter.Status))
			where = append(where, "status = $"+itoa(len(args)))
		}
		if filter.DocumentType != nil {
			args = append(args, string(*filter.DocumentType))
			where = append(where, "document_type = $"+itoa(len(args)))
		}
		if filter.DocumentID != nil {
			args = append(args, *filter.DocumentID)
			where = append(where, "document_id = $"+itoa(len(args)))
		}
		args = append(args, limit)
		q := `SELECT ` + requestSelectColumns + ` FROM public.approval_requests`
		if len(where) > 0 {
			q += ` WHERE ` + strings.Join(where, " AND ")
		}
		q += ` ORDER BY submitted_at DESC, id DESC LIMIT $` + itoa(len(args))

		rows, err := tx.Query(ctx, q, args...)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, scanRequestRow)
		return err
	})
	if err != nil {
		return nil, mapPGError(err, "list requests")
	}
	return list, nil
}

// ListInbox returns pending requests where actor is currently an eligible direct or delegate approver.
func (s *Store) ListInbox(ctx context.Context, actor uuid.UUID) ([]InboxItem, error) {
	if actor == uuid.Nil {
		return nil, fieldErr("actor", "required")
	}
	var items []InboxItem
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT `+requestSelectColumns+`
			  FROM public.approval_requests
			 WHERE status = 'PENDING'
			   AND requester_user_id <> $1
			   AND (document_owner_id IS NULL OR document_owner_id <> $1)
			 ORDER BY submitted_at ASC, id ASC
			 LIMIT 200`, actor)
		if err != nil {
			return err
		}
		pending, err := pgx.CollectRows(rows, scanRequestRow)
		if err != nil {
			return err
		}
		for _, req := range pending {
			step, err := getRequestStepTx(ctx, tx, req.ID, req.CurrentStepNo)
			if err != nil {
				return err
			}
			_, candidates, err := ResolveStepCandidates(ctx, tx, req.docContext(), step)
			if err != nil {
				return err
			}
			if cand, ok := findCandidate(candidates, actor); ok {
				full, err := loadRequestFullTx(ctx, tx, req.ID)
				if err != nil {
					return err
				}
				items = append(items, InboxItem{
					Request:          full,
					OnBehalfOfUserID: cand.OnBehalfOfUserID,
				})
			}
		}
		return nil
	})
	if err != nil {
		return nil, mapPGError(err, "list inbox")
	}
	return items, nil
}

func (s *Store) activateStepTx(ctx context.Context, tx db.Tx, req Request, stepNo int32) error {
	step, err := getRequestStepTx(ctx, tx, req.ID, stepNo)
	if err != nil {
		return err
	}
	resolvedSiteID, candidates, err := ResolveStepCandidates(ctx, tx, req.docContext(), step)
	if err != nil {
		return err
	}
	if len(candidates) == 0 {
		if err := insertActionTx(ctx, tx, req.ID, stepNo, ActionEscalated, nil, nil, "no eligible approver"); err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      uuid.Nil,
			Action:     "approval_request.escalated",
			EntityType: "approval_request",
			EntityID:   req.ID,
			Data: map[string]any{
				"step_no": stepNo,
				"reason":  "no_eligible_approver",
			},
		}); err != nil {
			return err
		}
		return s.escalateStepTx(ctx, tx, req, step)
	}

	now := time.Now().UTC()
	var dueAt *time.Time
	if step.TimeoutHours != nil {
		t := now.Add(time.Duration(*step.TimeoutHours) * time.Hour)
		dueAt = &t
	}
	if _, err := tx.Exec(ctx, `
		UPDATE public.approval_request_steps
		   SET resolved_site_id = $1,
		       status = 'PENDING',
		       activated_at = $2,
		       reminded_at = NULL,
		       due_at = $3
		 WHERE id = $4`,
		resolvedSiteID, now, dueAt, step.ID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE public.approval_requests
		   SET current_step_no = $1,
		       status = 'PENDING'
		 WHERE id = $2`, stepNo, req.ID); err != nil {
		return err
	}

	return s.enqueueStepJobsTx(ctx, tx, req.ID, stepNo, req.Round, 0, step.ReminderHours, step.TimeoutHours, now)
}

func (s *Store) escalateStepTx(ctx context.Context, tx db.Tx, req Request, step RequestStep) error {
	var escCount int
	if err := tx.QueryRow(ctx, `
		SELECT count(*)
		  FROM public.approval_actions
		 WHERE request_id = $1 AND step_no = $2 AND action = 'ESCALATED'`,
		req.ID, step.StepNo,
	).Scan(&escCount); err != nil {
		return err
	}
	// Guard against repeated in-place escalation loops on the same step.
	if escCount > 1 {
		return markRequestEscalatedTx(ctx, tx, req.ID, step.ID)
	}

	switch step.EscalationType {
	case EscalateNextStep:
		if _, err := tx.Exec(ctx, `
			UPDATE public.approval_request_steps
			   SET status = 'ESCALATED',
			       decided_at = now()
			 WHERE id = $1`, step.ID); err != nil {
			return err
		}
		if step.StepNo < req.TotalSteps {
			nextStep := step.StepNo + 1
			if _, err := tx.Exec(ctx, `
				UPDATE public.approval_requests
				   SET current_step_no = $1,
				       version = version + 1
				 WHERE id = $2`, nextStep, req.ID); err != nil {
				return err
			}
			req.CurrentStepNo = nextStep
			req.Version++
			return s.activateStepTx(ctx, tx, req, nextStep)
		}
		_, err := tx.Exec(ctx, `
			UPDATE public.approval_requests
			   SET status = 'ESCALATED',
			       version = version + 1
			 WHERE id = $1`, req.ID)
		return err

	case EscalateRole, EscalateUser, EscalateTenantAdmin:
		target, err := buildEscalationStepTx(ctx, tx, step)
		if err != nil {
			return err
		}
		if target == nil {
			return markRequestEscalatedTx(ctx, tx, req.ID, step.ID)
		}
		resolvedSiteID, candidates, err := ResolveStepCandidates(ctx, tx, req.docContext(), *target)
		if err != nil {
			return err
		}
		if len(candidates) == 0 {
			return markRequestEscalatedTx(ctx, tx, req.ID, step.ID)
		}

		now := time.Now().UTC()
		var dueAt *time.Time
		if step.TimeoutHours != nil {
			t := now.Add(time.Duration(*step.TimeoutHours) * time.Hour)
			dueAt = &t
		}
		if _, err := tx.Exec(ctx, `
			UPDATE public.approval_request_steps
			   SET approver_type = $1,
			       role_id = $2,
			       site_mode = $3,
			       parent_levels = NULL,
			       specific_site_id = NULL,
			       user_id = $4,
			       resolved_site_id = $5,
			       status = 'PENDING',
			       activated_at = $6,
			       reminded_at = NULL,
			       due_at = $7
			 WHERE id = $8`,
			string(target.ApproverType),
			target.RoleID,
			siteModePtrString(target.SiteMode),
			target.UserID,
			resolvedSiteID,
			now,
			dueAt,
			step.ID,
		); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE public.approval_requests
			   SET version = version + 1
			 WHERE id = $1`, req.ID); err != nil {
			return err
		}
		return s.enqueueStepJobsTx(ctx, tx, req.ID, step.StepNo, req.Round, escCount, step.ReminderHours, step.TimeoutHours, now)

	default:
		return markRequestEscalatedTx(ctx, tx, req.ID, step.ID)
	}
}

func buildEscalationStepTx(ctx context.Context, tx db.Tx, step RequestStep) (*RequestStep, error) {
	switch step.EscalationType {
	case EscalateRole:
		if step.EscalationRoleID == nil {
			return nil, nil
		}
		mode := SiteModeDocument
		return &RequestStep{
			ApproverType: ApproverRole,
			RoleID:       step.EscalationRoleID,
			SiteMode:     &mode,
		}, nil
	case EscalateUser:
		if step.EscalationUserID == nil {
			return nil, nil
		}
		return &RequestStep{
			ApproverType: ApproverUser,
			UserID:       step.EscalationUserID,
		}, nil
	case EscalateTenantAdmin:
		var roleID uuid.UUID
		err := tx.QueryRow(ctx, `
			SELECT id
			  FROM public.roles
			 WHERE builtin_key = 'tenant_admin'`).Scan(&roleID)
		if errors.Is(err, db.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		mode := SiteModeDocument
		return &RequestStep{
			ApproverType: ApproverRole,
			RoleID:       &roleID,
			SiteMode:     &mode,
		}, nil
	default:
		return nil, nil
	}
}

func markRequestEscalatedTx(ctx context.Context, tx db.Tx, requestID, stepID uuid.UUID) error {
	if _, err := tx.Exec(ctx, `
		UPDATE public.approval_request_steps
		   SET status = 'ESCALATED',
		       decided_at = now()
		 WHERE id = $1`, stepID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		UPDATE public.approval_requests
		   SET status = 'ESCALATED',
		       version = version + 1
		 WHERE id = $1`, requestID)
	return err
}

func (s *Store) enqueueStepJobsTx(
	ctx context.Context,
	tx db.Tx,
	requestID uuid.UUID,
	stepNo int32,
	round int32,
	escalationSeq int,
	reminderHours *int32,
	timeoutHours *int32,
	now time.Time,
) error {
	enq := s.enqueuer()
	if enq == nil {
		return nil
	}
	if reminderHours == nil && timeoutHours == nil {
		return nil
	}
	tj, err := tenant.JobFor(ctx)
	if err != nil {
		return err
	}
	if reminderHours != nil {
		args := ReminderArgs{
			Job:           tj,
			RequestID:     requestID,
			StepNo:        int(stepNo),
			Round:         int(round),
			EscalationSeq: escalationSeq,
		}
		opts := args.InsertOpts()
		opts.ScheduledAt = now.Add(time.Duration(*reminderHours) * time.Hour)
		if err := enq.Enqueue(ctx, tx, args, &opts); err != nil {
			return err
		}
	}
	if timeoutHours != nil {
		args := TimeoutArgs{
			Job:           tj,
			RequestID:     requestID,
			StepNo:        int(stepNo),
			Round:         int(round),
			EscalationSeq: escalationSeq,
		}
		opts := args.InsertOpts()
		opts.ScheduledAt = now.Add(time.Duration(*timeoutHours) * time.Hour)
		if err := enq.Enqueue(ctx, tx, args, &opts); err != nil {
			return err
		}
	}
	return nil
}

func (r Request) docContext() DocumentContext {
	return DocumentContext{
		DocumentType:      r.DocumentType,
		DocumentID:        r.DocumentID,
		DocumentRef:       r.DocumentRef,
		CompanyID:         r.CompanyID,
		SiteID:            r.SiteID,
		DestinationSiteID: r.DestinationSiteID,
		DepartmentID:      r.DepartmentID,
		CategoryID:        r.CategoryID,
		Cost:              r.Cost,
		Priority:          r.Priority,
		RequesterUserID:   r.RequesterUserID,
		DocumentOwnerID:   r.DocumentOwnerID,
	}
}

func lockRequestTx(ctx context.Context, tx db.Tx, id uuid.UUID) (Request, error) {
	return scanRequest(tx.QueryRow(ctx, `
		SELECT `+requestSelectColumns+`
		  FROM public.approval_requests
		 WHERE id = $1
		   FOR UPDATE`, id))
}

func getRequestStepTx(ctx context.Context, tx db.Tx, requestID uuid.UUID, stepNo int32) (RequestStep, error) {
	return scanRequestStep(tx.QueryRow(ctx, `
		SELECT `+requestStepSelectColumns+`
		  FROM public.approval_request_steps
		 WHERE request_id = $1 AND step_no = $2`, requestID, stepNo))
}

func loadRequestFullTx(ctx context.Context, tx db.Tx, id uuid.UUID) (Request, error) {
	req, err := scanRequest(tx.QueryRow(ctx, `
		SELECT `+requestSelectColumns+`
		  FROM public.approval_requests
		 WHERE id = $1`, id))
	if err != nil {
		return Request{}, err
	}
	stepRows, err := tx.Query(ctx, `
		SELECT `+requestStepSelectColumns+`
		  FROM public.approval_request_steps
		 WHERE request_id = $1
		 ORDER BY step_no ASC`, id)
	if err != nil {
		return Request{}, err
	}
	req.Steps, err = pgx.CollectRows(stepRows, scanRequestStepRow)
	if err != nil {
		return Request{}, err
	}

	actionRows, err := tx.Query(ctx, `
		SELECT `+actionSelectColumns+`
		  FROM public.approval_actions
		 WHERE request_id = $1
		 ORDER BY created_at ASC, id ASC`, id)
	if err != nil {
		return Request{}, err
	}
	req.Actions, err = pgx.CollectRows(actionRows, scanActionRow)
	if err != nil {
		return Request{}, err
	}
	return req, nil
}

func insertActionTx(
	ctx context.Context,
	tx db.Tx,
	requestID uuid.UUID,
	stepNo int32,
	action ActionType,
	actor *uuid.UUID,
	onBehalfOf *uuid.UUID,
	note string,
) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO public.approval_actions (
			request_id, step_no, action, actor_user_id, on_behalf_of_user_id, note
		) VALUES ($1, $2, $3, $4, $5, $6)`,
		requestID, stepNo, string(action), actor, onBehalfOf, note)
	return err
}

func findCandidate(candidates []Candidate, actor uuid.UUID) (Candidate, bool) {
	for _, c := range candidates {
		if c.UserID == actor {
			return c, true
		}
	}
	return Candidate{}, false
}

func isDomainError(err error) bool {
	return errors.Is(err, ErrNotFound) ||
		errors.Is(err, ErrValidation) ||
		errors.Is(err, ErrVersionConflict) ||
		errors.Is(err, ErrSelfApproval) ||
		errors.Is(err, ErrNotApprover) ||
		errors.Is(err, ErrNotPending) ||
		errors.Is(err, ErrNoteRequired) ||
		errors.Is(err, ErrNoMatchingRule) ||
		errors.Is(err, ErrAlreadyPending) ||
		errors.Is(err, ErrBusy) ||
		errors.Is(err, ErrForbidden)
}

func scanRequest(row pgx.Row) (Request, error) {
	var (
		r        Request
		docType  string
		priority *string
		status   string
	)
	err := row.Scan(
		&r.ID, &docType, &r.DocumentID, &r.DocumentRef, &r.Round, &r.RuleID, &r.RuleName,
		&r.CompanyID, &r.SiteID, &r.DestinationSiteID, &r.DepartmentID, &r.CategoryID, &r.Cost, &priority,
		&r.RequesterUserID, &r.DocumentOwnerID, &status, &r.CurrentStepNo, &r.TotalSteps, &r.Version,
		&r.SubmittedAt, &r.DecidedAt,
	)
	if err != nil {
		return Request{}, err
	}
	r.DocumentType = DocumentType(docType)
	if priority != nil {
		p := Priority(*priority)
		r.Priority = &p
	}
	r.Status = RequestStatus(status)
	return r, nil
}

func scanRequestRow(row pgx.CollectableRow) (Request, error) {
	return scanRequest(row)
}

func scanRequestStep(row pgx.Row) (RequestStep, error) {
	var (
		st           RequestStep
		approverType string
		siteMode     *string
		escType      string
		status       string
	)
	err := row.Scan(
		&st.ID, &st.RequestID, &st.StepNo, &approverType, &st.RoleID, &siteMode,
		&st.ParentLevels, &st.SpecificSiteID, &st.UserID, &st.ReminderHours, &st.TimeoutHours,
		&escType, &st.EscalationRoleID, &st.EscalationUserID,
		&st.ResolvedSiteID, &status, &st.ActivatedAt, &st.RemindedAt, &st.DueAt, &st.DecidedAt,
	)
	if err != nil {
		return RequestStep{}, err
	}
	st.ApproverType = ApproverType(approverType)
	if siteMode != nil {
		m := SiteMode(*siteMode)
		st.SiteMode = &m
	}
	st.EscalationType = EscalationType(escType)
	st.Status = StepStatus(status)
	return st, nil
}

func scanRequestStepRow(row pgx.CollectableRow) (RequestStep, error) {
	return scanRequestStep(row)
}

func scanActionRow(row pgx.CollectableRow) (Action, error) {
	var (
		a      Action
		action string
	)
	err := row.Scan(
		&a.ID, &a.RequestID, &a.StepNo, &action,
		&a.ActorUserID, &a.OnBehalfOfUserID, &a.Note, &a.CreatedAt,
	)
	if err != nil {
		return Action{}, err
	}
	a.Action = ActionType(action)
	return a, nil
}

func itoa(n int) string {
	return strconv.Itoa(n)
}
