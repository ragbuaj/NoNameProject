// Package workorders stores maintenance and repair work orders, their work plans
// (tasks, parts, tools, labor), lifecycle state machine transitions, approval hooks,
// and hold-timeout escalation workers.
package workorders

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/approvals"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/audit"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/pm"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/vendors"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

const lockTimeout = "5s"

// Store manages work orders, work plans, approval integration, and status transitions.
type Store struct {
	db        *db.DB
	approvals *approvals.Store
	mu        sync.RWMutex
	jobs      approvals.Enqueuer
}

// NewStore creates a workorders Store. jobs may be nil when hold-timeout timers are disabled.
func NewStore(database *db.DB, approvalStore *approvals.Store, jobs approvals.Enqueuer) *Store {
	return &Store{
		db:        database,
		approvals: approvalStore,
		jobs:      normalizeEnqueuer(jobs),
	}
}

// SetJobs attaches the River job enqueuer before workers or HTTP handlers start.
func (s *Store) SetJobs(enq approvals.Enqueuer) {
	s.mu.Lock()
	s.jobs = normalizeEnqueuer(enq)
	s.mu.Unlock()
}

func (s *Store) enqueuer() approvals.Enqueuer {
	s.mu.RLock()
	enq := s.jobs
	s.mu.RUnlock()
	return enq
}

func normalizeEnqueuer(enq approvals.Enqueuer) approvals.Enqueuer {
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

// RegisterApprovalHook registers OnApprovalDecision on the approval store for WORK_ORDER and EMERGENCY_WO documents.
func (s *Store) RegisterApprovalHook() {
	if s.approvals == nil {
		return
	}
	s.approvals.RegisterDecisionHook(approvals.DocWorkOrder, s.OnApprovalDecision)
	s.approvals.RegisterDecisionHook(approvals.DocEmergencyWO, s.OnApprovalDecision)
}

func (s *Store) inTx(ctx context.Context, fn func(ctx context.Context, tx db.Tx) error) error {
	return s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('lock_timeout', $1, true)`, lockTimeout); err != nil {
			return err
		}
		return fn(ctx, tx)
	})
}

const selectWorkOrder = `
SELECT w.id, w.wo_no, w.work_request_id,
       w.job_template_id, COALESCE(jt.code, ''), COALESCE(jt.name, ''),
       w.asset_id, a.asset_code, a.name,
       w.company_id, w.site_id, s.name, w.department_id, COALESCE(d.name, ''),
       w.title, w.description, w.wo_type, w.priority,
       w.is_emergency, w.emergency_reason, w.retroactive_approval_status,
       w.retroactive_submitted_at, w.retroactive_approved_at, w.status,
       w.executor_type, w.assigned_employee_id, COALESCE(emp.name, ''),
       w.vendor_id, COALESCE(v.name, ''),
       w.scheduled_start, w.scheduled_end, w.estimated_duration_minutes,
       w.estimated_cost::text, w.approved_estimated_cost::text, w.approved_plan_hash,
       w.current_approval_request_id,
       w.hold_reason, w.hold_timeout_hours, w.hold_due_at, w.hold_escalated_at, w.hold_seq,
       w.failure_symptom_id, COALESCE(fs.code, ''), COALESCE(fs.name, ''),
       w.failure_cause_id, COALESCE(fc.code, ''), COALESCE(fc.name, ''),
       w.failure_action_id, COALESCE(fa.code, ''), COALESCE(fa.name, ''),
       w.post_work_condition_id, COALESCE(pwc.code, ''), COALESCE(pwc.name, ''),
       w.completion_notes, w.started_at, w.completed_at,
       w.created_by, COALESCE(u.display_name, ''),
       w.version, w.created_at, w.updated_at
  FROM public.work_orders w
  JOIN public.assets a ON a.id = w.asset_id
  JOIN public.sites s ON s.id = w.site_id
  JOIN public.users u ON u.id = w.created_by
  LEFT JOIN public.job_templates jt ON jt.tenant_id = w.tenant_id AND jt.id = w.job_template_id
  LEFT JOIN public.departments d ON d.tenant_id = w.tenant_id AND d.id = w.department_id
  LEFT JOIN public.employees emp ON emp.id = w.assigned_employee_id
  LEFT JOIN public.vendors v ON v.id = w.vendor_id
  LEFT JOIN public.failure_codes fs ON fs.tenant_id = w.tenant_id AND fs.id = w.failure_symptom_id
  LEFT JOIN public.failure_codes fc ON fc.tenant_id = w.tenant_id AND fc.id = w.failure_cause_id
  LEFT JOIN public.failure_codes fa ON fa.tenant_id = w.tenant_id AND fa.id = w.failure_action_id
  LEFT JOIN public.asset_conditions pwc ON pwc.tenant_id = w.tenant_id AND pwc.id = w.post_work_condition_id`

func scanWorkOrder(row interface{ Scan(...any) error }) (WorkOrder, error) {
	var (
		wo           WorkOrder
		woType       string
		priority     string
		retroStr     *string
		status       string
		executorType string
	)
	err := row.Scan(
		&wo.ID, &wo.WONo, &wo.WorkRequestID,
		&wo.JobTemplateID, &wo.JobTemplateCode, &wo.JobTemplateName,
		&wo.AssetID, &wo.AssetCode, &wo.AssetName,
		&wo.CompanyID, &wo.SiteID, &wo.SiteName, &wo.DepartmentID, &wo.DepartmentName,
		&wo.Title, &wo.Description, &woType, &priority,
		&wo.IsEmergency, &wo.EmergencyReason, &retroStr,
		&wo.RetroactiveSubmittedAt, &wo.RetroactiveApprovedAt, &status,
		&executorType, &wo.AssignedEmployeeID, &wo.AssignedEmployeeName,
		&wo.VendorID, &wo.VendorName,
		&wo.ScheduledStart, &wo.ScheduledEnd, &wo.EstimatedDurationMinutes,
		&wo.EstimatedCost, &wo.ApprovedEstimatedCost, &wo.ApprovedPlanHash,
		&wo.CurrentApprovalRequestID,
		&wo.HoldReason, &wo.HoldTimeoutHours, &wo.HoldDueAt, &wo.HoldEscalatedAt, &wo.HoldSeq,
		&wo.FailureSymptomID, &wo.FailureSymptomCode, &wo.FailureSymptomName,
		&wo.FailureCauseID, &wo.FailureCauseCode, &wo.FailureCauseName,
		&wo.FailureActionID, &wo.FailureActionCode, &wo.FailureActionName,
		&wo.PostWorkConditionID, &wo.PostWorkConditionCode, &wo.PostWorkConditionName,
		&wo.CompletionNotes, &wo.StartedAt, &wo.CompletedAt,
		&wo.CreatedBy, &wo.CreatedByName,
		&wo.Version, &wo.CreatedAt, &wo.UpdatedAt,
	)
	if err != nil {
		return WorkOrder{}, err
	}
	wo.WOType = WOType(woType)
	wo.Priority = Priority(priority)
	if retroStr != nil {
		rs := RetroactiveStatus(*retroStr)
		wo.RetroactiveApprovalStatus = &rs
	}
	wo.Status = Status(status)
	wo.ExecutorType = ExecutorType(executorType)
	return wo, nil
}

func generateWONo(now time.Time) (string, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return fmt.Sprintf("WO-%s-%X", now.UTC().Format("20060102"), b), nil
}

var ilikeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// Create creates a new work order in DRAFT status with its initial work plan.
func (s *Store) Create(ctx context.Context, scope authz.Scoped, actor uuid.UUID, in CreateInput) (WorkOrderDetail, error) {
	if actor == uuid.Nil {
		return WorkOrderDetail{}, fieldErr("actor", "required")
	}
	if in.JobTemplateID != nil {
		if err := in.ValidateBeforeTemplate(); err != nil {
			return WorkOrderDetail{}, err
		}
	} else {
		if err := in.Validate(); err != nil {
			return WorkOrderDetail{}, err
		}
	}

	woNo, err := generateWONo(time.Now())
	if err != nil {
		return WorkOrderDetail{}, fmt.Errorf("workorders: generate wo_no: %w", err)
	}

	var out WorkOrderDetail
	err = s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if in.JobTemplateID != nil {
			if err := applyJobTemplateTx(ctx, tx, *in.JobTemplateID, &in); err != nil {
				return err
			}
			if err := in.Validate(); err != nil {
				return err
			}
		}

		args := []any{in.AssetID}
		cond := scope.SQL(func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args))
		})

		var companyID, siteID uuid.UUID
		var departmentID *uuid.UUID
		if err := tx.QueryRow(ctx, `
			SELECT a.company_id, a.site_id, a.department_id
			  FROM public.assets a
			 WHERE a.id = $1 AND `+cond+`
			   FOR SHARE OF a`, args...).Scan(&companyID, &siteID, &departmentID); err != nil {
			if errors.Is(err, db.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}

		if in.WorkRequestID != nil {
			wrArgs := []any{*in.WorkRequestID}
			wrCond := scope.SQL(func(v any) string {
				wrArgs = append(wrArgs, v)
				return fmt.Sprintf("$%d", len(wrArgs))
			})
			var (
				wrAssetID     uuid.UUID
				wrStatus      string
				wrWorkOrderID *uuid.UUID
			)
			if err := tx.QueryRow(ctx, `
				SELECT r.asset_id, r.status, r.work_order_id
				  FROM public.work_requests r
				  JOIN public.assets a ON a.id = r.asset_id
				 WHERE r.id = $1 AND (`+wrCond+`)
				   FOR UPDATE OF r`, wrArgs...).Scan(&wrAssetID, &wrStatus, &wrWorkOrderID); err != nil {
				if errors.Is(err, db.ErrNoRows) {
					return ErrNotFound
				}
				return err
			}
			if wrAssetID != in.AssetID {
				return ErrWorkRequestAssetMismatch
			}
			if wrStatus != "VERIFIED" {
				return ErrWorkRequestNotVerified
			}
			if wrWorkOrderID != nil {
				return ErrWorkRequestAlreadyLinked
			}
		}

		if err := validateExecutorTx(ctx, tx, companyID, in.AssignedEmployeeID, in.VendorID); err != nil {
			return err
		}
		if err := validatePlanRefsTx(ctx, tx, companyID, in.Parts, in.Tools, in.Labor); err != nil {
			return err
		}

		initialStatus := StatusDraft
		var retroStatus *string
		historyReason := ""
		auditAction := "work_order.created"
		if in.IsEmergency {
			initialStatus = StatusDikerjakan
			rs := string(RetroRequired)
			retroStatus = &rs
			historyReason = in.EmergencyReason
			auditAction = "work_order.emergency_created"
		}

		var id uuid.UUID
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.work_orders (
				wo_no, work_request_id, job_template_id, asset_id, company_id, site_id, department_id,
				title, description, wo_type, priority,
				is_emergency, emergency_reason, retroactive_approval_status, status, started_at,
				executor_type, assigned_employee_id, vendor_id,
				scheduled_start, scheduled_end, estimated_duration_minutes,
				estimated_cost, hold_timeout_hours, created_by
			) VALUES (
				$1, $2, $3, $4, $5, $6, $7,
				$8, $9, $10, $11,
				$12, $13, $14, $15, CASE WHEN $12 THEN now() ELSE NULL END,
				$16, $17, $18,
				$19, $20, $21,
				$22::numeric, $23, $24
			)
			RETURNING id`,
			woNo, in.WorkRequestID, in.JobTemplateID, in.AssetID, companyID, siteID, departmentID,
			in.Title, in.Description, string(in.WOType), string(in.Priority),
			in.IsEmergency, in.EmergencyReason, retroStatus, string(initialStatus),
			string(in.ExecutorType), in.AssignedEmployeeID, in.VendorID,
			in.ScheduledStart, in.ScheduledEnd, in.EstimatedDurationMinutes,
			in.EstimatedCost, in.HoldTimeoutHours, actor,
		).Scan(&id); err != nil {
			return err
		}

		if in.WorkRequestID != nil {
			if _, err := tx.Exec(ctx, `
				UPDATE public.work_requests
				   SET work_order_id = $2,
				       version = version + 1,
				       updated_at = now()
				 WHERE id = $1`,
				*in.WorkRequestID, id,
			); err != nil {
				return err
			}
		}

		if err := insertPlanItemsTx(ctx, tx, id, in.Tasks, in.Parts, in.Tools, in.Labor); err != nil {
			return err
		}

		if err := insertHistoryTx(ctx, tx, id, nil, initialStatus, &actor, historyReason); err != nil {
			return err
		}

		auditData := map[string]any{
			"wo_no":         woNo,
			"asset_id":      in.AssetID.String(),
			"wo_type":       string(in.WOType),
			"priority":      string(in.Priority),
			"executor_type": string(in.ExecutorType),
			"is_emergency":  in.IsEmergency,
		}
		if in.WorkRequestID != nil {
			auditData["work_request_id"] = in.WorkRequestID.String()
		}
		if in.JobTemplateID != nil {
			auditData["job_template_id"] = in.JobTemplateID.String()
		}
		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     auditAction,
			EntityType: "work_order",
			EntityID:   id,
			Data:       auditData,
		}); err != nil {
			return err
		}

		out, err = loadDetailTx(ctx, tx, id)
		return err
	})
	if err != nil {
		return WorkOrderDetail{}, mapPGError(err, "create")
	}
	return out, nil
}

// List returns paginated work orders visible within scope, newest first.
func (s *Store) List(ctx context.Context, scope authz.Scoped, filter ListFilter) (ListResult, error) {
	if filter.Status != "" && !filter.Status.Valid() {
		return ListResult{}, fieldErr("status", "invalid")
	}
	if filter.WOType != "" && !filter.WOType.Valid() {
		return ListResult{}, fieldErr("wo_type", "invalid")
	}
	if filter.Priority != "" && !filter.Priority.Valid() {
		return ListResult{}, fieldErr("priority", "invalid")
	}
	if filter.ExecutorType != "" && !filter.ExecutorType.Valid() {
		return ListResult{}, fieldErr("executor_type", "invalid")
	}
	if filter.RetroactiveApprovalStatus != "" && !filter.RetroactiveApprovalStatus.Valid() {
		return ListResult{}, fieldErr("retroactive_approval_status", "invalid")
	}
	if filter.Offset < 0 || filter.Offset > MaxOffset {
		return ListResult{}, fieldErr("offset", "invalid")
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = DefaultListLimit
	}
	if limit > MaxListLimit {
		limit = MaxListLimit
	}

	res := ListResult{Items: []WorkOrder{}}
	err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var args []any
		arg := func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args))
		}

		where := []string{"(" + scope.SQL(arg) + ")"}
		if filter.Status != "" {
			where = append(where, "w.status = "+arg(string(filter.Status)))
		}
		if filter.WOType != "" {
			where = append(where, "w.wo_type = "+arg(string(filter.WOType)))
		}
		if filter.Priority != "" {
			where = append(where, "w.priority = "+arg(string(filter.Priority)))
		}
		if filter.ExecutorType != "" {
			where = append(where, "w.executor_type = "+arg(string(filter.ExecutorType)))
		}
		if filter.AssetID != uuid.Nil {
			where = append(where, "w.asset_id = "+arg(filter.AssetID))
		}
		if filter.SiteID != uuid.Nil {
			where = append(where, "w.site_id = "+arg(filter.SiteID))
		}
		if filter.WorkRequestID != uuid.Nil {
			where = append(where, "w.work_request_id = "+arg(filter.WorkRequestID))
		}
		if filter.AssignedEmployeeID != uuid.Nil {
			where = append(where, "w.assigned_employee_id = "+arg(filter.AssignedEmployeeID))
		}
		if filter.VendorID != uuid.Nil {
			where = append(where, "w.vendor_id = "+arg(filter.VendorID))
		}
		if filter.IsEmergency != nil {
			where = append(where, "w.is_emergency = "+arg(*filter.IsEmergency))
		}
		if filter.RetroactiveApprovalStatus != "" {
			where = append(where, "w.retroactive_approval_status = "+arg(string(filter.RetroactiveApprovalStatus)))
		}
		hasSearch := false
		if q := strings.TrimSpace(filter.Query); q != "" {
			hasSearch = true
			pattern := "%" + ilikeEscaper.Replace(q) + "%"
			p := arg(pattern)
			where = append(where, fmt.Sprintf(
				`(w.wo_no ILIKE %s ESCAPE '\' OR w.title ILIKE %s ESCAPE '\' OR a.asset_code ILIKE %s ESCAPE '\' OR a.name ILIKE %s ESCAPE '\')`,
				p, p, p, p,
			))
		}

		whereSQL := " WHERE " + strings.Join(where, " AND ")
		countQuery := `SELECT count(*) FROM public.work_orders w`
		if hasSearch {
			countQuery += ` JOIN public.assets a ON a.id = w.asset_id`
		}
		countQuery += whereSQL
		if err := tx.QueryRow(ctx, countQuery, args...).Scan(&res.Total); err != nil {
			return err
		}
		if res.Total == 0 {
			return nil
		}

		listQuery := selectWorkOrder + whereSQL +
			" ORDER BY w.created_at DESC, w.id DESC" +
			" LIMIT " + arg(limit) +
			" OFFSET " + arg(filter.Offset)

		rows, err := tx.Query(ctx, listQuery, args...)
		if err != nil {
			return err
		}
		defer rows.Close()

		for rows.Next() {
			wo, err := scanWorkOrder(rows)
			if err != nil {
				return err
			}
			res.Items = append(res.Items, wo)
		}
		return rows.Err()
	})
	if err != nil {
		return ListResult{}, mapPGError(err, "list")
	}
	return res, nil
}

// Get returns one work order detail visible within scope.
func (s *Store) Get(ctx context.Context, scope authz.Scoped, id uuid.UUID) (WorkOrderDetail, error) {
	var out WorkOrderDetail
	err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		args := []any{id}
		cond := scope.SQL(func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args))
		})
		wo, err := scanWorkOrder(tx.QueryRow(ctx, selectWorkOrder+` WHERE w.id = $1 AND (`+cond+`)`, args...))
		if err != nil {
			return err
		}
		out, err = loadDetailChildrenTx(ctx, tx, wo)
		return err
	})
	if err != nil {
		return WorkOrderDetail{}, mapPGError(err, "get")
	}
	return out, nil
}

func calcRatioPct(emergency, total int) float64 {
	if total <= 0 {
		return 0
	}
	return math.Round(float64(emergency)*10000/float64(total)) / 100
}

// EmergencyReport returns aggregate emergency work order metrics (overall and per-site)
// and a paginated list of matching emergency work orders visible within scope.
func (s *Store) EmergencyReport(ctx context.Context, scope authz.Scoped, filter EmergencyReportFilter) (EmergencyReport, error) {
	if filter.RetroactiveApprovalStatus != "" && !filter.RetroactiveApprovalStatus.Valid() {
		return EmergencyReport{}, fieldErr("retroactive_approval_status", "invalid")
	}
	if filter.From != nil && filter.To != nil && filter.To.Before(*filter.From) {
		return EmergencyReport{}, fieldErr("to", "before_from")
	}
	if filter.Offset < 0 || filter.Offset > MaxOffset {
		return EmergencyReport{}, fieldErr("offset", "invalid")
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = DefaultListLimit
	}
	if limit > MaxListLimit {
		limit = MaxListLimit
	}

	report := EmergencyReport{
		BySite: []EmergencySiteSummary{},
		Items:  []WorkOrder{},
	}
	err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var baseArgs []any
		baseArg := func(v any) string {
			baseArgs = append(baseArgs, v)
			return fmt.Sprintf("$%d", len(baseArgs))
		}

		baseWhere := []string{"(" + scope.SQL(baseArg) + ")"}
		if filter.SiteID != uuid.Nil {
			baseWhere = append(baseWhere, "w.site_id = "+baseArg(filter.SiteID))
		}
		if filter.From != nil {
			baseWhere = append(baseWhere, "w.created_at >= "+baseArg(*filter.From))
		}
		if filter.To != nil {
			baseWhere = append(baseWhere, "w.created_at <= "+baseArg(*filter.To))
		}
		baseWhereSQL := " WHERE " + strings.Join(baseWhere, " AND ")

		siteRows, err := tx.Query(ctx, `
			SELECT w.site_id, s.name,
			       COUNT(*) FILTER (WHERE w.is_emergency) AS emergency_count,
			       COUNT(*) AS total_wo_count,
			       COUNT(*) FILTER (WHERE w.is_emergency AND w.retroactive_approval_status = 'REQUIRED') AS required_retro,
			       COUNT(*) FILTER (WHERE w.is_emergency AND w.retroactive_approval_status = 'PENDING') AS pending_retro,
			       COUNT(*) FILTER (WHERE w.is_emergency AND w.retroactive_approval_status = 'APPROVED') AS approved_retro,
			       COUNT(*) FILTER (WHERE w.is_emergency AND w.retroactive_approval_status = 'REJECTED') AS rejected_retro
			  FROM public.work_orders w
			  JOIN public.sites s ON s.id = w.site_id`+baseWhereSQL+`
			 GROUP BY w.site_id, s.name
			 ORDER BY emergency_count DESC, s.name ASC`, baseArgs...)
		if err != nil {
			return err
		}
		for siteRows.Next() {
			var site EmergencySiteSummary
			if err := siteRows.Scan(
				&site.SiteID, &site.SiteName,
				&site.EmergencyCount, &site.TotalWOCount,
				&site.RequiredRetroactive, &site.PendingRetroactive,
				&site.ApprovedRetroactive, &site.RejectedRetroactive,
			); err != nil {
				siteRows.Close()
				return err
			}
			site.EmergencyRatioPct = calcRatioPct(site.EmergencyCount, site.TotalWOCount)
			report.BySite = append(report.BySite, site)
			report.Summary.TotalEmergency += site.EmergencyCount
			report.Summary.TotalAllWO += site.TotalWOCount
			report.Summary.RequiredRetroactive += site.RequiredRetroactive
			report.Summary.PendingRetroactive += site.PendingRetroactive
			report.Summary.ApprovedRetroactive += site.ApprovedRetroactive
			report.Summary.RejectedRetroactive += site.RejectedRetroactive
		}
		if err := siteRows.Err(); err != nil {
			siteRows.Close()
			return err
		}
		siteRows.Close()
		report.Summary.EmergencyRatioPct = calcRatioPct(report.Summary.TotalEmergency, report.Summary.TotalAllWO)

		itemArgs := make([]any, len(baseArgs))
		copy(itemArgs, baseArgs)
		itemArg := func(v any) string {
			itemArgs = append(itemArgs, v)
			return fmt.Sprintf("$%d", len(itemArgs))
		}
		itemWhere := append(slices.Clone(baseWhere), "w.is_emergency = true")
		if filter.RetroactiveApprovalStatus != "" {
			itemWhere = append(itemWhere, "w.retroactive_approval_status = "+itemArg(string(filter.RetroactiveApprovalStatus)))
		}
		itemWhereSQL := " WHERE " + strings.Join(itemWhere, " AND ")

		if err := tx.QueryRow(ctx, `SELECT count(*) FROM public.work_orders w`+itemWhereSQL, itemArgs...).Scan(&report.Total); err != nil {
			return err
		}
		if report.Total == 0 {
			return nil
		}

		listQuery := selectWorkOrder + itemWhereSQL +
			" ORDER BY w.created_at DESC, w.id DESC" +
			" LIMIT " + itemArg(limit) +
			" OFFSET " + itemArg(filter.Offset)
		rows, err := tx.Query(ctx, listQuery, itemArgs...)
		if err != nil {
			return err
		}
		defer rows.Close()

		for rows.Next() {
			wo, err := scanWorkOrder(rows)
			if err != nil {
				return err
			}
			report.Items = append(report.Items, wo)
		}
		return rows.Err()
	})
	if err != nil {
		return EmergencyReport{}, mapPGError(err, "emergency_report")
	}
	return report, nil
}

// UpdatePlan updates header fields and replaces the work plan items.
// For normal work orders: allowed in DRAFT, DISETUJUI, and DIJADWALKAN (material changes
// in DISETUJUI or DIJADWALKAN trigger re-approval).
// For emergency work orders: allowed in DIKERJAKAN, DITUNDA, and SELESAI while retroactive
// approval is REQUIRED or REJECTED; does not alter operational status or trigger WORK_ORDER re-approval.
func (s *Store) UpdatePlan(ctx context.Context, scope authz.Scoped, actor uuid.UUID, id uuid.UUID, in UpdatePlanInput) (UpdatePlanResult, error) {
	if actor == uuid.Nil {
		return UpdatePlanResult{}, fieldErr("actor", "required")
	}
	if err := in.Validate(); err != nil {
		return UpdatePlanResult{}, err
	}

	var res UpdatePlanResult
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		locked, err := lockWorkOrderAndSubmitTx(ctx, tx, scope, id)
		if err != nil {
			return err
		}
		if locked.version != in.Version {
			return ErrVersionConflict
		}

		needsMaterialCheck := false
		if locked.isEmergency {
			switch locked.status {
			case StatusDikerjakan, StatusDitunda, StatusSelesai:
			default:
				return ErrInvalidStatus
			}
			if locked.retroactiveStatus == nil ||
				(*locked.retroactiveStatus != RetroRequired && *locked.retroactiveStatus != RetroRejected) {
				return ErrInvalidStatus
			}
		} else {
			switch locked.status {
			case StatusDraft, StatusDisetujui, StatusDijadwalkan:
			default:
				return ErrInvalidStatus
			}
			needsMaterialCheck = locked.status == StatusDisetujui || locked.status == StatusDijadwalkan
		}

		var before WorkOrderDetail
		if needsMaterialCheck {
			before, err = loadDetailTx(ctx, tx, id)
			if err != nil {
				return err
			}
		}

		if err := validateExecutorTx(ctx, tx, locked.companyID, in.AssignedEmployeeID, in.VendorID); err != nil {
			return err
		}
		if err := validatePlanRefsTx(ctx, tx, locked.companyID, in.Parts, in.Tools, in.Labor); err != nil {
			return err
		}

		inExecution := locked.status == StatusDikerjakan || locked.status == StatusDitunda || locked.status == StatusSelesai
		if inExecution {
			var hasRunningTimer bool
			if err := tx.QueryRow(ctx, `
				SELECT EXISTS (
					SELECT 1
					  FROM public.wo_labor
					 WHERE work_order_id = $1 AND timer_started_at IS NOT NULL
				)`, id).Scan(&hasRunningTimer); err != nil {
				return err
			}
			if hasRunningTimer {
				return ErrTimerAlreadyRunning
			}
		}

		holdTimeout := in.HoldTimeoutHours
		if holdTimeout == 0 {
			holdTimeout = locked.holdTimeoutHours
		}

		if _, err := tx.Exec(ctx, `
			UPDATE public.work_orders
			   SET title = $2,
			       description = $3,
			       wo_type = $4,
			       priority = $5,
			       executor_type = $6,
			       assigned_employee_id = $7,
			       vendor_id = $8,
			       scheduled_start = $9,
			       scheduled_end = $10,
			       estimated_duration_minutes = $11,
			       estimated_cost = $12::numeric,
			       hold_timeout_hours = $13,
			       version = version + 1,
			       updated_at = now()
			 WHERE id = $1`,
			id,
			in.Title,
			in.Description,
			string(in.WOType),
			string(in.Priority),
			string(in.ExecutorType),
			in.AssignedEmployeeID,
			in.VendorID,
			in.ScheduledStart,
			in.ScheduledEnd,
			in.EstimatedDurationMinutes,
			in.EstimatedCost,
			holdTimeout,
		); err != nil {
			return err
		}

		if inExecution {
			var tasksToInsert []TaskInput
			if locked.status != StatusSelesai {
				if _, err := tx.Exec(ctx, `DELETE FROM public.wo_tasks WHERE work_order_id = $1 AND NOT is_completed`, id); err != nil {
					return err
				}
				var maxSeq int32
				if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(seq), 0) FROM public.wo_tasks WHERE work_order_id = $1`, id).Scan(&maxSeq); err != nil {
					return err
				}
				if len(in.Tasks) > 0 {
					tasksToInsert = make([]TaskInput, len(in.Tasks))
					for i, t := range in.Tasks {
						t.Seq += maxSeq
						tasksToInsert[i] = t
					}
				}
			}
			if _, err := tx.Exec(ctx, `DELETE FROM public.wo_parts WHERE work_order_id = $1 AND actual_qty = 0 AND NOT component_event_recorded`, id); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM public.wo_tools WHERE work_order_id = $1 AND status = 'RENCANA'`, id); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM public.wo_labor WHERE work_order_id = $1 AND actual_minutes = 0 AND timer_started_at IS NULL`, id); err != nil {
				return err
			}
			if err := insertPlanItemsTx(ctx, tx, id, tasksToInsert, in.Parts, in.Tools, in.Labor); err != nil {
				return err
			}
		} else {
			for _, table := range []string{"wo_tasks", "wo_parts", "wo_labor"} {
				if _, err := tx.Exec(ctx, `DELETE FROM public.`+table+` WHERE work_order_id = $1`, id); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx, `DELETE FROM public.wo_tools WHERE work_order_id = $1 AND status = 'RENCANA'`, id); err != nil {
				return err
			}
			if err := insertPlanItemsTx(ctx, tx, id, in.Tasks, in.Parts, in.Tools, in.Labor); err != nil {
				return err
			}
		}

		after, err := loadDetailTx(ctx, tx, id)
		if err != nil {
			return err
		}

		reapprovalTriggered := false
		if needsMaterialCheck && IsMaterialChange(before, after) {
			if !CanTransition(before.Status, StatusMenungguApproval) {
				return ErrInvalidTransition
			}
			if s.approvals == nil {
				return ErrNoApprovalRule
			}
			req, err := s.submitApprovalTx(ctx, tx, after.WorkOrder, approvals.DocWorkOrder, actor)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				UPDATE public.work_orders
				   SET status = 'MENUNGGU_APPROVAL',
				       current_approval_request_id = $2,
				       updated_at = now()
				 WHERE id = $1`, id, req.ID); err != nil {
				return err
			}
			from := before.Status
			if err := insertHistoryTx(ctx, tx, id, &from, StatusMenungguApproval, &actor, "material plan change"); err != nil {
				return err
			}
			reapprovalTriggered = true
		}

		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "work_order.plan_updated",
			EntityType: "work_order",
			EntityID:   id,
			Data: map[string]any{
				"wo_no":                after.WONo,
				"reapproval_triggered": reapprovalTriggered,
			},
		}); err != nil {
			return err
		}

		finalDetail := after
		if reapprovalTriggered {
			finalDetail, err = loadDetailTx(ctx, tx, id)
			if err != nil {
				return err
			}
		}
		res = UpdatePlanResult{
			WorkOrder:           finalDetail,
			ReapprovalTriggered: reapprovalTriggered,
		}
		return nil
	})
	if err != nil {
		return UpdatePlanResult{}, mapPGError(err, "update_plan")
	}
	return res, nil
}

// Submit submits a normal DRAFT work order for WORK_ORDER approval, or submits an emergency
// work order (in DIKERJAKAN/DITUNDA/SELESAI with REQUIRED or REJECTED retroactive status)
// for retroactive EMERGENCY_WO approval inside the same database transaction.
func (s *Store) Submit(ctx context.Context, scope authz.Scoped, actor uuid.UUID, id uuid.UUID, version int32) (WorkOrderDetail, error) {
	if actor == uuid.Nil {
		return WorkOrderDetail{}, fieldErr("actor", "required")
	}
	if version < 1 {
		return WorkOrderDetail{}, fieldErr("version", "invalid")
	}

	var out WorkOrderDetail
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		locked, err := lockWorkOrderAndSubmitTx(ctx, tx, scope, id)
		if err != nil {
			return err
		}
		if locked.version != version {
			return ErrVersionConflict
		}

		if locked.isEmergency {
			switch locked.status {
			case StatusDikerjakan, StatusDitunda, StatusSelesai:
			default:
				return ErrInvalidStatus
			}
			if locked.retroactiveStatus == nil ||
				(*locked.retroactiveStatus != RetroRequired && *locked.retroactiveStatus != RetroRejected) {
				return ErrInvalidStatus
			}
			if s.approvals == nil {
				return ErrNoApprovalRule
			}

			wo, err := scanWorkOrder(tx.QueryRow(ctx, selectWorkOrder+` WHERE w.id = $1`, id))
			if err != nil {
				return err
			}
			req, err := s.submitApprovalTx(ctx, tx, wo, approvals.DocEmergencyWO, actor)
			if err != nil {
				return err
			}

			if _, err := tx.Exec(ctx, `
				UPDATE public.work_orders
				   SET retroactive_approval_status = 'PENDING',
				       current_approval_request_id = $2,
				       retroactive_submitted_at = now(),
				       version = version + 1,
				       updated_at = now()
				 WHERE id = $1`, id, req.ID); err != nil {
				return err
			}
			if err := audit.Record(ctx, tx, audit.Entry{
				Actor:      actor,
				Action:     "work_order.retroactive_submitted",
				EntityType: "work_order",
				EntityID:   id,
				Data: map[string]any{
					"wo_no":               wo.WONo,
					"approval_request_id": req.ID.String(),
				},
			}); err != nil {
				return err
			}

			out, err = loadDetailTx(ctx, tx, id)
			return err
		}

		if locked.status != StatusDraft {
			return ErrInvalidStatus
		}
		if !CanTransition(locked.status, StatusMenungguApproval) {
			return ErrInvalidTransition
		}
		if s.approvals == nil {
			return ErrNoApprovalRule
		}

		wo, err := scanWorkOrder(tx.QueryRow(ctx, selectWorkOrder+` WHERE w.id = $1`, id))
		if err != nil {
			return err
		}
		req, err := s.submitApprovalTx(ctx, tx, wo, approvals.DocWorkOrder, actor)
		if err != nil {
			return err
		}

		if _, err := tx.Exec(ctx, `
			UPDATE public.work_orders
			   SET status = 'MENUNGGU_APPROVAL',
			       current_approval_request_id = $2,
			       version = version + 1,
			       updated_at = now()
			 WHERE id = $1`, id, req.ID); err != nil {
			return err
		}

		from := StatusDraft
		if err := insertHistoryTx(ctx, tx, id, &from, StatusMenungguApproval, &actor, ""); err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "work_order.submitted",
			EntityType: "work_order",
			EntityID:   id,
			Data: map[string]any{
				"wo_no":               wo.WONo,
				"approval_request_id": req.ID.String(),
			},
		}); err != nil {
			return err
		}

		out, err = loadDetailTx(ctx, tx, id)
		return err
	})
	if err != nil {
		return WorkOrderDetail{}, mapPGError(err, "submit")
	}
	return out, nil
}

// Transition advances a work order through non-approval lifecycle transitions.
// Transitions governed by the approval engine return ErrApprovalControlled.
func (s *Store) Transition(ctx context.Context, scope authz.Scoped, actor uuid.UUID, id uuid.UUID, in TransitionInput) (WorkOrderDetail, error) {
	if actor == uuid.Nil {
		return WorkOrderDetail{}, fieldErr("actor", "required")
	}
	if err := in.Validate(); err != nil {
		return WorkOrderDetail{}, err
	}

	var out WorkOrderDetail
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if in.ToStatus == StatusSelesai {
			if _, err := tx.Exec(ctx, `SELECT public.assets_lock_for_change(public.current_tenant_id())`); err != nil {
				return err
			}
		}
		locked, err := lockWorkOrderAndSubmitTx(ctx, tx, scope, id)
		if err != nil {
			return err
		}
		if locked.version != in.Version {
			return ErrVersionConflict
		}

		if locked.status == StatusMenungguApproval && (in.ToStatus == StatusDisetujui || in.ToStatus == StatusDraft) {
			return ErrApprovalControlled
		}
		if in.ToStatus == StatusMenungguApproval {
			return ErrApprovalControlled
		}
		if !CanTransition(locked.status, in.ToStatus) {
			return ErrInvalidTransition
		}
		if in.ToStatus == StatusDitutup && locked.isEmergency {
			if locked.retroactiveStatus == nil || *locked.retroactiveStatus != RetroApproved {
				return ErrRetroactiveApprovalRequired
			}
		}

		switch in.ToStatus {
		case StatusDijadwalkan:
			start := locked.scheduledStart
			end := locked.scheduledEnd
			if in.ScheduledStart != nil {
				start = in.ScheduledStart
			}
			if in.ScheduledEnd != nil {
				end = in.ScheduledEnd
			}
			if start != nil && end != nil && end.Before(*start) {
				return fieldErr("scheduled_end", "before_start")
			}
			if _, err := tx.Exec(ctx, `
				UPDATE public.work_orders
				   SET status = 'DIJADWALKAN',
				       scheduled_start = $2,
				       scheduled_end = $3,
				       version = version + 1,
				       updated_at = now()
				 WHERE id = $1`, id, start, end); err != nil {
				return err
			}

		case StatusDitunda:
			if in.Reason == "" {
				return ErrReasonRequired
			}
			timeoutHours := in.HoldTimeoutHours
			if timeoutHours == 0 {
				timeoutHours = locked.holdTimeoutHours
			}
			if timeoutHours == 0 {
				timeoutHours = DefaultHoldTimeoutHours
			}
			now := time.Now().UTC()
			dueAt := now.Add(time.Duration(timeoutHours) * time.Hour)
			nextSeq := locked.holdSeq + 1

			if _, err := tx.Exec(ctx, `
				UPDATE public.work_orders
				   SET status = 'DITUNDA',
				       hold_reason = $2,
				       hold_timeout_hours = $3,
				       hold_due_at = $4,
				       hold_escalated_at = NULL,
				       hold_seq = $5,
				       version = version + 1,
				       updated_at = now()
				 WHERE id = $1`, id, in.Reason, timeoutHours, dueAt, nextSeq); err != nil {
				return err
			}
			if err := s.enqueueHoldTimeoutTx(ctx, tx, id, nextSeq, dueAt); err != nil {
				return err
			}

		case StatusDikerjakan:
			if locked.status == StatusDitunda {
				if _, err := tx.Exec(ctx, `
					UPDATE public.work_orders
					   SET status = 'DIKERJAKAN',
					       started_at = COALESCE(started_at, now()),
					       hold_due_at = NULL,
					       version = version + 1,
					       updated_at = now()
					 WHERE id = $1`, id); err != nil {
					return err
				}
			} else {
				if _, err := tx.Exec(ctx, `
					UPDATE public.work_orders
					   SET status = 'DIKERJAKAN',
					       started_at = COALESCE(started_at, now()),
					       version = version + 1,
					       updated_at = now()
					 WHERE id = $1`, id); err != nil {
					return err
				}
			}

		case StatusSelesai:
			reasons, err := checkCompletionRequirementsTx(ctx, tx, id, locked.postWorkConditionID)
			if err != nil {
				return err
			}
			if len(reasons) > 0 {
				return &CompletionError{Reasons: reasons}
			}
			if _, err := tx.Exec(ctx, `
				UPDATE public.work_orders
				   SET status = 'SELESAI',
				       completed_at = now(),
				       version = version + 1,
				       updated_at = now()
				 WHERE id = $1`, id); err != nil {
				return err
			}
			if err := applyPostWorkConditionTx(ctx, tx, id, locked.assetID, *locked.postWorkConditionID, actor); err != nil {
				return err
			}
			if err := pm.AdvanceFloatingOnWOCompleteTx(ctx, tx, id); err != nil {
				return err
			}

		default:
			if _, err := tx.Exec(ctx, `
				UPDATE public.work_orders
				   SET status = $2,
				       version = version + 1,
				       updated_at = now()
				 WHERE id = $1`, id, string(in.ToStatus)); err != nil {
				return err
			}
		}

		from := locked.status
		if err := insertHistoryTx(ctx, tx, id, &from, in.ToStatus, &actor, in.Reason); err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "work_order.status_changed",
			EntityType: "work_order",
			EntityID:   id,
			Data: map[string]any{
				"wo_no":       locked.woNo,
				"from_status": string(from),
				"to_status":   string(in.ToStatus),
			},
		}); err != nil {
			return err
		}

		out, err = loadDetailTx(ctx, tx, id)
		return err
	})
	if err != nil {
		return WorkOrderDetail{}, mapPGError(err, "transition")
	}
	return out, nil
}

// OnApprovalDecision is the transactional hook invoked by the approval engine when
// a WORK_ORDER or EMERGENCY_WO approval request reaches APPROVED, REJECTED, or CANCELLED.
func (s *Store) OnApprovalDecision(ctx context.Context, tx db.Tx, req approvals.Request, actor uuid.UUID, note string) error {
	var (
		woNo         string
		statusStr    string
		isEmergency  bool
		retroStr     *string
		currentReqID *uuid.UUID
		createdBy    uuid.UUID
	)
	err := tx.QueryRow(ctx, `
		SELECT wo_no, status, is_emergency, retroactive_approval_status,
		       current_approval_request_id, created_by
		  FROM public.work_orders
		 WHERE id = $1
		   FOR UPDATE`, req.DocumentID).Scan(&woNo, &statusStr, &isEmergency, &retroStr, &currentReqID, &createdBy)
	if errors.Is(err, db.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}

	if req.DocumentType == approvals.DocEmergencyWO {
		if !isEmergency {
			return nil
		}
		if currentReqID == nil || *currentReqID != req.ID {
			return nil
		}
		if retroStr == nil || RetroactiveStatus(*retroStr) != RetroPending {
			return nil
		}
		if (req.Status == approvals.StatusApproved || req.Status == approvals.StatusRejected) &&
			involvesSelfApproval(req, actor, createdBy) {
			return approvals.ErrSelfApproval
		}

		switch req.Status {
		case approvals.StatusApproved:
			detail, err := loadDetailTx(ctx, tx, req.DocumentID)
			if err != nil {
				return err
			}
			planHash, err := computePlanHash(detail)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				UPDATE public.work_orders
				   SET retroactive_approval_status = 'APPROVED',
				       retroactive_approved_at = now(),
				       approved_estimated_cost = estimated_cost,
				       approved_plan_hash = $2,
				       version = version + 1,
				       updated_at = now()
				 WHERE id = $1`, req.DocumentID, planHash); err != nil {
				return err
			}
			return audit.Record(ctx, tx, audit.Entry{
				Actor:      actor,
				Action:     "work_order.retroactive_approved",
				EntityType: "work_order",
				EntityID:   req.DocumentID,
				Data: map[string]any{
					"wo_no":               woNo,
					"approval_request_id": req.ID.String(),
				},
			})

		case approvals.StatusRejected:
			if _, err := tx.Exec(ctx, `
				UPDATE public.work_orders
				   SET retroactive_approval_status = 'REJECTED',
				       approved_estimated_cost = NULL,
				       approved_plan_hash = NULL,
				       version = version + 1,
				       updated_at = now()
				 WHERE id = $1`, req.DocumentID); err != nil {
				return err
			}
			return audit.Record(ctx, tx, audit.Entry{
				Actor:      actor,
				Action:     "work_order.retroactive_rejected",
				EntityType: "work_order",
				EntityID:   req.DocumentID,
				Data: map[string]any{
					"wo_no":               woNo,
					"approval_request_id": req.ID.String(),
				},
			})

		case approvals.StatusCancelled:
			if _, err := tx.Exec(ctx, `
				UPDATE public.work_orders
				   SET retroactive_approval_status = 'REQUIRED',
				       approved_estimated_cost = NULL,
				       approved_plan_hash = NULL,
				       version = version + 1,
				       updated_at = now()
				 WHERE id = $1`, req.DocumentID); err != nil {
				return err
			}
			return audit.Record(ctx, tx, audit.Entry{
				Actor:      actor,
				Action:     "work_order.retroactive_cancelled",
				EntityType: "work_order",
				EntityID:   req.DocumentID,
				Data: map[string]any{
					"wo_no":               woNo,
					"approval_request_id": req.ID.String(),
				},
			})

		default:
			return nil
		}
	}

	curStatus := Status(statusStr)
	if curStatus != StatusMenungguApproval {
		return nil
	}
	if currentReqID == nil || *currentReqID != req.ID {
		return nil
	}

	if (req.Status == approvals.StatusApproved || req.Status == approvals.StatusRejected) &&
		involvesSelfApproval(req, actor, createdBy) {
		return approvals.ErrSelfApproval
	}

	switch req.Status {
	case approvals.StatusApproved:
		if !CanTransition(curStatus, StatusDisetujui) {
			return ErrInvalidTransition
		}
		detail, err := loadDetailTx(ctx, tx, req.DocumentID)
		if err != nil {
			return err
		}
		planHash, err := computePlanHash(detail)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE public.work_orders
			   SET status = 'DISETUJUI',
			       approved_estimated_cost = estimated_cost,
			       approved_plan_hash = $2,
			       version = version + 1,
			       updated_at = now()
			 WHERE id = $1`, req.DocumentID, planHash); err != nil {
			return err
		}
		from := StatusMenungguApproval
		if err := insertHistoryTx(ctx, tx, req.DocumentID, &from, StatusDisetujui, &actor, note); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "work_order.approved",
			EntityType: "work_order",
			EntityID:   req.DocumentID,
			Data: map[string]any{
				"wo_no":               woNo,
				"approval_request_id": req.ID.String(),
			},
		})

	case approvals.StatusRejected:
		if !CanTransition(curStatus, StatusDraft) {
			return ErrInvalidTransition
		}
		if _, err := tx.Exec(ctx, `
			UPDATE public.work_orders
			   SET status = 'DRAFT',
			       approved_estimated_cost = NULL,
			       approved_plan_hash = NULL,
			       version = version + 1,
			       updated_at = now()
			 WHERE id = $1`, req.DocumentID); err != nil {
			return err
		}
		from := StatusMenungguApproval
		if err := insertHistoryTx(ctx, tx, req.DocumentID, &from, StatusDraft, &actor, note); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "work_order.rejected",
			EntityType: "work_order",
			EntityID:   req.DocumentID,
			Data: map[string]any{
				"wo_no":               woNo,
				"approval_request_id": req.ID.String(),
			},
		})

	case approvals.StatusCancelled:
		if !CanTransition(curStatus, StatusDraft) {
			return ErrInvalidTransition
		}
		if _, err := tx.Exec(ctx, `
			UPDATE public.work_orders
			   SET status = 'DRAFT',
			       approved_estimated_cost = NULL,
			       approved_plan_hash = NULL,
			       version = version + 1,
			       updated_at = now()
			 WHERE id = $1`, req.DocumentID); err != nil {
			return err
		}
		from := StatusMenungguApproval
		var actorPtr *uuid.UUID
		if actor != uuid.Nil {
			actorPtr = &actor
		}
		if err := insertHistoryTx(ctx, tx, req.DocumentID, &from, StatusDraft, actorPtr, note); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "work_order.approval_cancelled",
			EntityType: "work_order",
			EntityID:   req.DocumentID,
			Data: map[string]any{
				"wo_no":               woNo,
				"approval_request_id": req.ID.String(),
			},
		})

	default:
		return nil
	}
}

func involvesSelfApproval(req approvals.Request, actor, createdBy uuid.UUID) bool {
	if createdBy == uuid.Nil {
		return false
	}
	if actor != uuid.Nil && actor == createdBy {
		return true
	}
	for _, a := range req.Actions {
		if a.Action != approvals.ActionApproved && a.Action != approvals.ActionRejected {
			continue
		}
		if a.ActorUserID != nil && *a.ActorUserID == createdBy {
			return true
		}
		if a.OnBehalfOfUserID != nil && *a.OnBehalfOfUserID == createdBy {
			return true
		}
	}
	return false
}

func lockApprovalSubmitTx(ctx context.Context, tx db.Tx, docType approvals.DocumentType, id uuid.UUID) error {
	_, err := tx.Exec(ctx, `
		SELECT pg_catalog.pg_advisory_xact_lock(
			pg_catalog.hashtextextended(
				'approval_submit:' || public.current_tenant_id()::text || ':' || $1 || ':' || $2,
				0
			)
		)`,
		string(docType), id.String(),
	)
	return err
}

func lockWorkOrderAndSubmitTx(ctx context.Context, tx db.Tx, scope authz.Scoped, id uuid.UUID) (lockedWorkOrder, error) {
	args := []any{id}
	cond := scope.SQL(func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	})
	var isEmergency bool
	err := tx.QueryRow(ctx, `SELECT w.is_emergency FROM public.work_orders w WHERE w.id = $1 AND (`+cond+`)`, args...).Scan(&isEmergency)
	if err != nil {
		if errors.Is(err, db.ErrNoRows) {
			return lockedWorkOrder{}, ErrNotFound
		}
		return lockedWorkOrder{}, err
	}
	docType := approvals.DocWorkOrder
	if isEmergency {
		docType = approvals.DocEmergencyWO
	}
	if err := lockApprovalSubmitTx(ctx, tx, docType, id); err != nil {
		return lockedWorkOrder{}, err
	}
	return lockWorkOrderForUpdateTx(ctx, tx, scope, id)
}

func (s *Store) submitApprovalTx(ctx context.Context, tx db.Tx, wo WorkOrder, docType approvals.DocumentType, actor uuid.UUID) (approvals.Request, error) {
	var categoryID uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT category_id FROM public.assets WHERE id = $1`, wo.AssetID).Scan(&categoryID); err != nil {
		return approvals.Request{}, err
	}
	cost := wo.EstimatedCost
	prio := approvals.Priority(wo.Priority)
	ownerID := wo.CreatedBy
	req, err := s.approvals.SubmitTx(ctx, tx, approvals.SubmitInput{
		DocumentContext: approvals.DocumentContext{
			DocumentType:    docType,
			DocumentID:      wo.ID,
			DocumentRef:     wo.WONo,
			CompanyID:       wo.CompanyID,
			SiteID:          wo.SiteID,
			DepartmentID:    wo.DepartmentID,
			CategoryID:      &categoryID,
			Cost:            &cost,
			Priority:        &prio,
			RequesterUserID: actor,
			DocumentOwnerID: &ownerID,
		},
	})
	if err != nil {
		return approvals.Request{}, err
	}
	if req.Status != approvals.StatusPending {
		return approvals.Request{}, ErrApprovalEscalated
	}
	return req, nil
}

func (s *Store) enqueueHoldTimeoutTx(ctx context.Context, tx db.Tx, workOrderID uuid.UUID, holdSeq int32, dueAt time.Time) error {
	enq := s.enqueuer()
	if enq == nil {
		return nil
	}
	tj, err := tenant.JobFor(ctx)
	if err != nil {
		return err
	}
	args := HoldTimeoutArgs{
		Job:         tj,
		WorkOrderID: workOrderID,
		HoldSeq:     holdSeq,
	}
	opts := args.InsertOpts()
	opts.ScheduledAt = dueAt
	return enq.Enqueue(ctx, tx, args, &opts)
}

type lockedWorkOrder struct {
	companyID           uuid.UUID
	siteID              uuid.UUID
	assetID             uuid.UUID
	woNo                string
	isEmergency         bool
	retroactiveStatus   *RetroactiveStatus
	status              Status
	version             int32
	scheduledStart      *time.Time
	scheduledEnd        *time.Time
	holdTimeoutHours    int32
	holdSeq             int32
	postWorkConditionID *uuid.UUID
}

func lockWorkOrderForUpdateTx(ctx context.Context, tx db.Tx, scope authz.Scoped, id uuid.UUID) (lockedWorkOrder, error) {
	args := []any{id}
	cond := scope.SQL(func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	})
	var (
		locked    lockedWorkOrder
		retroStr  *string
		statusStr string
	)
	err := tx.QueryRow(ctx, `
		SELECT w.company_id, w.site_id, w.asset_id, w.wo_no, w.is_emergency, w.retroactive_approval_status,
		       w.status, w.version, w.scheduled_start, w.scheduled_end,
		       w.hold_timeout_hours, w.hold_seq, w.post_work_condition_id
		  FROM public.work_orders w
		 WHERE w.id = $1 AND (`+cond+`)
		   FOR UPDATE OF w`, args...).Scan(
		&locked.companyID, &locked.siteID, &locked.assetID, &locked.woNo, &locked.isEmergency, &retroStr,
		&statusStr, &locked.version,
		&locked.scheduledStart, &locked.scheduledEnd,
		&locked.holdTimeoutHours, &locked.holdSeq, &locked.postWorkConditionID,
	)
	if err != nil {
		if errors.Is(err, db.ErrNoRows) {
			return lockedWorkOrder{}, ErrNotFound
		}
		return lockedWorkOrder{}, err
	}
	if retroStr != nil {
		rs := RetroactiveStatus(*retroStr)
		locked.retroactiveStatus = &rs
	}
	locked.status = Status(statusStr)
	return locked, nil
}

func validateExecutorTx(ctx context.Context, tx db.Tx, companyID uuid.UUID, assignedEmployeeID, vendorID *uuid.UUID) error {
	if assignedEmployeeID != nil {
		var (
			active       bool
			empCompanyID uuid.UUID
		)
		err := tx.QueryRow(ctx, `
			SELECT is_active, company_id
			  FROM public.employees
			 WHERE id = $1
			   FOR SHARE`, *assignedEmployeeID).Scan(&active, &empCompanyID)
		switch {
		case errors.Is(err, db.ErrNoRows):
			return fieldErr("assigned_employee_id", "not_found")
		case err != nil:
			return err
		case empCompanyID != companyID:
			return fieldErr("assigned_employee_id", "not_found")
		case !active:
			return ErrEmployeeInactive
		}
	}
	if vendorID != nil {
		if err := vendors.LockForUse(ctx, tx, *vendorID, vendors.RoleService); err != nil {
			switch {
			case errors.Is(err, vendors.ErrNotFound):
				return fieldErr("vendor_id", "not_found")
			case errors.Is(err, vendors.ErrInactive):
				return ErrVendorInactive
			case errors.Is(err, vendors.ErrWrongRole):
				return ErrVendorWrongRole
			default:
				return err
			}
		}
	}
	return nil
}

func validatePlanRefsTx(ctx context.Context, tx db.Tx, companyID uuid.UUID, parts []PartInput, tools []ToolInput, labor []LaborInput) error {
	empSeen := make(map[uuid.UUID]struct{}, len(labor))
	empIDs := make([]uuid.UUID, 0, len(labor))
	for i := range labor {
		if labor[i].EmployeeID != nil {
			id := *labor[i].EmployeeID
			if _, ok := empSeen[id]; !ok {
				empSeen[id] = struct{}{}
				empIDs = append(empIDs, id)
			}
		}
	}
	if len(empIDs) > 0 {
		slices.SortFunc(empIDs, func(a, b uuid.UUID) int {
			return cmp.Compare(a.String(), b.String())
		})
		type empRow struct {
			active    bool
			companyID uuid.UUID
		}
		empMap := make(map[uuid.UUID]empRow, len(empIDs))
		rows, err := tx.Query(ctx, `
			SELECT id, is_active, company_id
			  FROM public.employees
			 WHERE id = ANY($1)
			 ORDER BY id
			   FOR SHARE`, empIDs)
		if err != nil {
			return err
		}
		for rows.Next() {
			var (
				id  uuid.UUID
				row empRow
			)
			if err := rows.Scan(&id, &row.active, &row.companyID); err != nil {
				rows.Close()
				return err
			}
			empMap[id] = row
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()

		for i := range labor {
			if labor[i].EmployeeID == nil {
				continue
			}
			row, ok := empMap[*labor[i].EmployeeID]
			if !ok || row.companyID != companyID {
				return fieldErr(fmt.Sprintf("labor[%d].employee_id", i), "not_found")
			}
			if !row.active {
				return ErrEmployeeInactive
			}
		}
	}

	assetSeen := make(map[uuid.UUID]struct{}, len(parts)+len(tools))
	assetIDs := make([]uuid.UUID, 0, len(parts)+len(tools))
	for i := range parts {
		if parts[i].AssetComponentID != nil {
			id := *parts[i].AssetComponentID
			if _, ok := assetSeen[id]; !ok {
				assetSeen[id] = struct{}{}
				assetIDs = append(assetIDs, id)
			}
		}
	}
	for i := range tools {
		if tools[i].ToolAssetID != nil {
			id := *tools[i].ToolAssetID
			if _, ok := assetSeen[id]; !ok {
				assetSeen[id] = struct{}{}
				assetIDs = append(assetIDs, id)
			}
		}
	}
	if len(assetIDs) > 0 {
		slices.SortFunc(assetIDs, func(a, b uuid.UUID) int {
			return cmp.Compare(a.String(), b.String())
		})
		type assetRow struct {
			companyID uuid.UUID
			status    string
			isTool    bool
		}
		assetMap := make(map[uuid.UUID]assetRow, len(assetIDs))
		rows, err := tx.Query(ctx, `
			SELECT id, company_id, status, is_tool
			  FROM public.assets
			 WHERE id = ANY($1)
			 ORDER BY id
			   FOR SHARE`, assetIDs)
		if err != nil {
			return err
		}
		for rows.Next() {
			var (
				id  uuid.UUID
				row assetRow
			)
			if err := rows.Scan(&id, &row.companyID, &row.status, &row.isTool); err != nil {
				rows.Close()
				return err
			}
			assetMap[id] = row
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()

		for i := range parts {
			if parts[i].AssetComponentID == nil {
				continue
			}
			row, ok := assetMap[*parts[i].AssetComponentID]
			if !ok || row.companyID != companyID {
				return fieldErr(fmt.Sprintf("parts[%d].asset_component_id", i), "not_found")
			}
			if row.status == "DIHAPUSKAN" {
				return fieldErr(fmt.Sprintf("parts[%d].asset_component_id", i), "invalid")
			}
		}
		for i := range tools {
			if tools[i].ToolAssetID == nil {
				continue
			}
			row, ok := assetMap[*tools[i].ToolAssetID]
			if !ok || row.companyID != companyID {
				return fieldErr(fmt.Sprintf("tools[%d].tool_asset_id", i), "not_found")
			}
			if row.status == "DIHAPUSKAN" || !row.isTool {
				return fieldErr(fmt.Sprintf("tools[%d].tool_asset_id", i), "invalid")
			}
		}
	}
	return nil
}

func insertPlanItemsTx(
	ctx context.Context,
	tx db.Tx,
	workOrderID uuid.UUID,
	tasks []TaskInput,
	parts []PartInput,
	tools []ToolInput,
	labor []LaborInput,
) error {
	if len(tasks) > 0 {
		seqs := make([]int32, len(tasks))
		titles := make([]string, len(tasks))
		descs := make([]string, len(tasks))
		for i, t := range tasks {
			seqs[i] = t.Seq
			titles[i] = t.Title
			descs[i] = t.Description
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO public.wo_tasks (work_order_id, seq, title, description)
			SELECT $1, u.seq, u.title, u.description
			  FROM unnest($2::integer[], $3::text[], $4::text[])
			    AS u (seq, title, description)`,
			workOrderID, seqs, titles, descs,
		); err != nil {
			return err
		}
	}
	if len(parts) > 0 {
		names := make([]string, len(parts))
		codes := make([]string, len(parts))
		stockIDs := make([]*uuid.UUID, len(parts))
		compIDs := make([]*uuid.UUID, len(parts))
		qtys := make([]string, len(parts))
		units := make([]string, len(parts))
		costs := make([]string, len(parts))
		notes := make([]string, len(parts))
		for i, p := range parts {
			names[i] = p.PartName
			codes[i] = p.PartCode
			stockIDs[i] = p.StockItemID
			compIDs[i] = p.AssetComponentID
			qtys[i] = p.PlannedQty
			units[i] = p.Unit
			costs[i] = p.UnitCost
			notes[i] = p.Notes
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO public.wo_parts (
				work_order_id, part_name, part_code, stock_item_id, asset_component_id,
				planned_qty, unit, unit_cost, notes
			)
			SELECT $1, u.part_name, u.part_code, u.stock_item_id, u.asset_component_id,
			       u.planned_qty::numeric, u.unit, u.unit_cost::numeric, u.notes
			  FROM unnest(
				$2::text[], $3::text[], $4::uuid[], $5::uuid[],
				$6::text[], $7::text[], $8::text[], $9::text[]
			  ) AS u (
				part_name, part_code, stock_item_id, asset_component_id,
				planned_qty, unit, unit_cost, notes
			  )`,
			workOrderID, names, codes, stockIDs, compIDs, qtys, units, costs, notes,
		); err != nil {
			return err
		}
	}
	if len(tools) > 0 {
		names := make([]string, len(tools))
		assetIDs := make([]*uuid.UUID, len(tools))
		qtys := make([]int32, len(tools))
		notes := make([]string, len(tools))
		for i, t := range tools {
			names[i] = t.ToolName
			assetIDs[i] = t.ToolAssetID
			qtys[i] = t.PlannedQty
			notes[i] = t.Notes
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO public.wo_tools (work_order_id, tool_name, tool_asset_id, planned_qty, notes)
			SELECT $1, u.tool_name, u.tool_asset_id, u.planned_qty, u.notes
			  FROM unnest($2::text[], $3::uuid[], $4::integer[], $5::text[])
			    AS u (tool_name, tool_asset_id, planned_qty, notes)`,
			workOrderID, names, assetIDs, qtys, notes,
		); err != nil {
			return err
		}
	}
	if len(labor) > 0 {
		empIDs := make([]*uuid.UUID, len(labor))
		roles := make([]string, len(labor))
		mins := make([]int32, len(labor))
		rates := make([]string, len(labor))
		notes := make([]string, len(labor))
		for i, l := range labor {
			empIDs[i] = l.EmployeeID
			roles[i] = l.RoleLabel
			mins[i] = l.PlannedMinutes
			rates[i] = l.HourlyRate
			notes[i] = l.Notes
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO public.wo_labor (work_order_id, employee_id, role_label, planned_minutes, hourly_rate, notes)
			SELECT $1, u.employee_id, u.role_label, u.planned_minutes, u.hourly_rate::numeric, u.notes
			  FROM unnest($2::uuid[], $3::text[], $4::integer[], $5::text[], $6::text[])
			    AS u (employee_id, role_label, planned_minutes, hourly_rate, notes)`,
			workOrderID, empIDs, roles, mins, rates, notes,
		); err != nil {
			return err
		}
	}
	return nil
}

func insertHistoryTx(
	ctx context.Context,
	tx db.Tx,
	workOrderID uuid.UUID,
	from *Status,
	to Status,
	actor *uuid.UUID,
	reason string,
) error {
	var fromStr *string
	if from != nil {
		s := string(*from)
		fromStr = &s
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO public.wo_status_history (work_order_id, from_status, to_status, actor_user_id, reason)
		VALUES ($1, $2, $3, $4, $5)`,
		workOrderID, fromStr, string(to), actor, reason)
	return err
}

func loadDetailTx(ctx context.Context, tx db.Tx, id uuid.UUID) (WorkOrderDetail, error) {
	wo, err := scanWorkOrder(tx.QueryRow(ctx, selectWorkOrder+` WHERE w.id = $1`, id))
	if err != nil {
		return WorkOrderDetail{}, err
	}
	return loadDetailChildrenTx(ctx, tx, wo)
}

func loadDetailChildrenTx(ctx context.Context, tx db.Tx, wo WorkOrder) (WorkOrderDetail, error) {
	detail := WorkOrderDetail{
		WorkOrder:     wo,
		Tasks:         []Task{},
		Parts:         []Part{},
		Tools:         []Tool{},
		Labor:         []Labor{},
		Photos:        []Photo{},
		StatusHistory: []StatusHistory{},
	}

	taskRows, err := tx.Query(ctx, `
		SELECT id, work_order_id, seq, title, description, is_completed,
		       completed_by, completed_at, created_at, updated_at
		  FROM public.wo_tasks
		 WHERE work_order_id = $1
		 ORDER BY seq ASC, id ASC`, wo.ID)
	if err != nil {
		return WorkOrderDetail{}, err
	}
	defer taskRows.Close()
	for taskRows.Next() {
		var t Task
		if err := taskRows.Scan(
			&t.ID, &t.WorkOrderID, &t.Seq, &t.Title, &t.Description,
			&t.IsCompleted, &t.CompletedBy, &t.CompletedAt, &t.CreatedAt, &t.UpdatedAt,
		); err != nil {
			return WorkOrderDetail{}, err
		}
		detail.Tasks = append(detail.Tasks, t)
	}
	if err := taskRows.Err(); err != nil {
		return WorkOrderDetail{}, err
	}

	partRows, err := tx.Query(ctx, `
		SELECT id, work_order_id, part_name, part_code, stock_item_id, asset_component_id,
		       planned_qty::text, actual_qty::text, unit, unit_cost::text,
		       component_action, component_event_recorded, notes, created_at, updated_at
		  FROM public.wo_parts
		 WHERE work_order_id = $1
		 ORDER BY created_at ASC, id ASC`, wo.ID)
	if err != nil {
		return WorkOrderDetail{}, err
	}
	defer partRows.Close()
	for partRows.Next() {
		var p Part
		if err := partRows.Scan(
			&p.ID, &p.WorkOrderID, &p.PartName, &p.PartCode, &p.StockItemID, &p.AssetComponentID,
			&p.PlannedQty, &p.ActualQty, &p.Unit, &p.UnitCost,
			&p.ComponentAction, &p.ComponentEventRecorded, &p.Notes, &p.CreatedAt, &p.UpdatedAt,
		); err != nil {
			return WorkOrderDetail{}, err
		}
		detail.Parts = append(detail.Parts, p)
	}
	if err := partRows.Err(); err != nil {
		return WorkOrderDetail{}, err
	}

	toolRows, err := tx.Query(ctx, selectTool+`
		 WHERE wt.work_order_id = $1
		 ORDER BY wt.created_at ASC, wt.id ASC`, wo.ID)
	if err != nil {
		return WorkOrderDetail{}, err
	}
	defer toolRows.Close()
	for toolRows.Next() {
		t, err := scanTool(toolRows)
		if err != nil {
			return WorkOrderDetail{}, err
		}
		detail.Tools = append(detail.Tools, t)
	}
	if err := toolRows.Err(); err != nil {
		return WorkOrderDetail{}, err
	}

	laborRows, err := tx.Query(ctx, `
		SELECT l.id, l.work_order_id, l.employee_id, COALESCE(e.name, ''), l.role_label,
		       l.planned_minutes, l.actual_minutes, l.timer_started_at, l.hourly_rate::text,
		       l.notes, l.created_at, l.updated_at
		  FROM public.wo_labor l
		  LEFT JOIN public.employees e ON e.id = l.employee_id
		 WHERE l.work_order_id = $1
		 ORDER BY l.created_at ASC, l.id ASC`, wo.ID)
	if err != nil {
		return WorkOrderDetail{}, err
	}
	defer laborRows.Close()
	for laborRows.Next() {
		var l Labor
		if err := laborRows.Scan(
			&l.ID, &l.WorkOrderID, &l.EmployeeID, &l.EmployeeName, &l.RoleLabel,
			&l.PlannedMinutes, &l.ActualMinutes, &l.TimerStartedAt, &l.HourlyRate,
			&l.Notes, &l.CreatedAt, &l.UpdatedAt,
		); err != nil {
			return WorkOrderDetail{}, err
		}
		detail.Labor = append(detail.Labor, l)
	}
	if err := laborRows.Err(); err != nil {
		return WorkOrderDetail{}, err
	}

	photoRows, err := tx.Query(ctx, `
		SELECT id, work_order_id, phase, file_name, content_type, size_bytes, status, uploaded_by, created_at
		  FROM public.wo_photos
		 WHERE work_order_id = $1 AND status = 'READY'
		 ORDER BY created_at ASC, id ASC`, wo.ID)
	if err != nil {
		return WorkOrderDetail{}, err
	}
	defer photoRows.Close()
	for photoRows.Next() {
		p, err := scanPhoto(photoRows)
		if err != nil {
			return WorkOrderDetail{}, err
		}
		detail.Photos = append(detail.Photos, p)
	}
	if err := photoRows.Err(); err != nil {
		return WorkOrderDetail{}, err
	}

	histRows, err := tx.Query(ctx, `
		SELECT h.id, h.work_order_id, h.from_status, h.to_status, h.actor_user_id,
		       COALESCE(u.display_name, ''), h.reason, h.created_at
		  FROM public.wo_status_history h
		  LEFT JOIN public.users u ON u.id = h.actor_user_id
		 WHERE h.work_order_id = $1
		 ORDER BY h.created_at ASC, h.id ASC`, wo.ID)
	if err != nil {
		return WorkOrderDetail{}, err
	}
	defer histRows.Close()
	for histRows.Next() {
		var (
			h       StatusHistory
			fromStr *string
			toStr   string
		)
		if err := histRows.Scan(
			&h.ID, &h.WorkOrderID, &fromStr, &toStr, &h.ActorUserID,
			&h.ActorName, &h.Reason, &h.CreatedAt,
		); err != nil {
			return WorkOrderDetail{}, err
		}
		if fromStr != nil {
			fs := Status(*fromStr)
			h.FromStatus = &fs
		}
		h.ToStatus = Status(toStr)
		detail.StatusHistory = append(detail.StatusHistory, h)
	}
	if err := histRows.Err(); err != nil {
		return WorkOrderDetail{}, err
	}

	return detail, nil
}

func applyJobTemplateTx(ctx context.Context, tx db.Tx, templateID uuid.UUID, in *CreateInput) error {
	var (
		description     string
		woType          string
		defaultPriority string
		estDuration     int32
		isActive        bool
	)
	if err := tx.QueryRow(ctx, `
		SELECT description, wo_type, default_priority, estimated_duration_minutes, is_active
		  FROM public.job_templates
		 WHERE id = $1
		   FOR SHARE`, templateID).Scan(&description, &woType, &defaultPriority, &estDuration, &isActive); err != nil {
		if errors.Is(err, db.ErrNoRows) {
			return ErrTemplateNotFound
		}
		return err
	}
	if !isActive {
		return ErrTemplateInactive
	}

	if strings.TrimSpace(in.Description) == "" {
		in.Description = description
	}
	if in.WOType == "" {
		in.WOType = WOType(woType)
	}
	if in.Priority == "" {
		in.Priority = Priority(defaultPriority)
	}
	if in.EstimatedDurationMinutes == 0 {
		in.EstimatedDurationMinutes = estDuration
	}

	if len(in.Tasks) == 0 {
		rows, err := tx.Query(ctx, `
			SELECT seq, title, description
			  FROM public.job_template_tasks
			 WHERE template_id = $1
			 ORDER BY seq ASC, id ASC`, templateID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var t TaskInput
			if err := rows.Scan(&t.Seq, &t.Title, &t.Description); err != nil {
				return err
			}
			in.Tasks = append(in.Tasks, t)
		}
		if err := rows.Err(); err != nil {
			return err
		}
	}

	if len(in.Parts) == 0 {
		rows, err := tx.Query(ctx, `
			SELECT part_name, part_code, stock_item_id, planned_qty::text, unit, unit_cost::text, notes
			  FROM public.job_template_parts
			 WHERE template_id = $1
			 ORDER BY created_at ASC, id ASC`, templateID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p PartInput
			if err := rows.Scan(
				&p.PartName, &p.PartCode, &p.StockItemID, &p.PlannedQty, &p.Unit, &p.UnitCost, &p.Notes,
			); err != nil {
				return err
			}
			in.Parts = append(in.Parts, p)
		}
		if err := rows.Err(); err != nil {
			return err
		}
	}

	if len(in.Tools) == 0 {
		rows, err := tx.Query(ctx, `
			SELECT tool_name, planned_qty, notes
			  FROM public.job_template_tools
			 WHERE template_id = $1
			 ORDER BY created_at ASC, id ASC`, templateID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var tl ToolInput
			if err := rows.Scan(&tl.ToolName, &tl.PlannedQty, &tl.Notes); err != nil {
				return err
			}
			in.Tools = append(in.Tools, tl)
		}
		if err := rows.Err(); err != nil {
			return err
		}
	}

	return nil
}
