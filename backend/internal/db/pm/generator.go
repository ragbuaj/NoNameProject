package pm

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/audit"
)

// TriggerSource records whether PM work order generation ran from the periodic
// River job or from a manual API trigger.
type TriggerSource string

const (
	TriggerPeriodic TriggerSource = "PERIODIC"
	TriggerManual   TriggerSource = "MANUAL"
)

// Valid reports whether s is a known trigger source.
func (s TriggerSource) Valid() bool {
	return s == TriggerPeriodic || s == TriggerManual
}

// GeneratedWO describes one work order created by GenerateDueWorkOrders.
type GeneratedWO struct {
	ScheduleID   uuid.UUID
	ScheduleCode string
	AssetID      uuid.UUID
	AssetCode    string
	WorkOrderID  uuid.UUID
	WorkOrderNo  string
	DueKey       string
}

// GenerateResult summarizes a PM work order generation pass.
type GenerateResult struct {
	Generated    []GeneratedWO
	SkippedCount int
	CheckedCount int
}

type dueScheduleRow struct {
	id                 uuid.UUID
	code               string
	name               string
	description        string
	targetType         TargetType
	assetID            *uuid.UUID
	categoryID         *uuid.UUID
	jobTemplateID      uuid.UUID
	triggerType        TriggerType
	intervalValue      *int32
	intervalUnit       *IntervalUnit
	nextDueDate        *time.Time
	meterID            *uuid.UUID
	meterName          string
	meterUnit          string
	meterInterval      *string
	meterLead          string
	nextDueMeter       *string
	priority           Priority
	assignedEmployeeID *uuid.UUID
	vendorID           *uuid.UUID
	createdBy          uuid.UUID
}

type dueTarget struct {
	assetID      uuid.UUID
	assetCode    string
	companyID    uuid.UUID
	siteID       uuid.UUID
	departmentID *uuid.UUID
	dueKey       string
	dueDate      *time.Time
	dueMeter     *string
}

type templateTask struct {
	seq         int32
	title       string
	description string
}

type templatePart struct {
	partName    string
	partCode    string
	stockItemID *uuid.UUID
	plannedQty  string
	unit        string
	unitCost    string
	notes       string
}

type templateTool struct {
	toolName   string
	plannedQty int32
	notes      string
}

type loadedTemplate struct {
	name                     string
	description              string
	woType                   string
	defaultPriority          string
	estimatedDurationMinutes int32
	estimatedCost            string
	isActive                 bool
	tasks                    []templateTask
	parts                    []templatePart
	tools                    []templateTool
}

// GenerateDueWorkOrders evaluates active preventive maintenance schedules in the
// current tenant and idempotently generates DRAFT work orders for each due
// (schedule, asset, due_key) tuple.
//
// When scope is nil (background River worker), all active due schedules in the
// tenant are evaluated; when scope is non-nil (manual API trigger), only
// schedules and assets visible within scope are evaluated.
func (s *Store) GenerateDueWorkOrders(
	ctx context.Context,
	scope *authz.Scoped,
	actor uuid.UUID,
	source TriggerSource,
) (GenerateResult, error) {
	if !source.Valid() {
		return GenerateResult{}, fieldErr("triggered_by", "invalid")
	}

	res := GenerateResult{Generated: []GeneratedWO{}}
	now := time.Now().UTC()

	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		schedules, err := lockDueSchedulesTx(ctx, tx, scope)
		if err != nil {
			return err
		}
		if len(schedules) == 0 {
			return nil
		}

		tmplCache := make(map[uuid.UUID]loadedTemplate, len(schedules))

		for _, sched := range schedules {
			tmpl, ok := tmplCache[sched.jobTemplateID]
			if !ok {
				tmpl, err = loadJobTemplateTx(ctx, tx, sched.jobTemplateID)
				if err != nil {
					if errors.Is(err, db.ErrNoRows) {
						continue
					}
					return err
				}
				tmplCache[sched.jobTemplateID] = tmpl
			}
			if !tmpl.isActive {
				continue
			}

			var (
				targets       []dueTarget
				assetCurMeter *big.Rat
				assetNextDue  *big.Rat
				assetInterval *big.Rat
			)

			switch sched.triggerType {
			case TriggerTimeFixed, TriggerTimeFloating:
				if sched.nextDueDate == nil {
					continue
				}
				dueDate := dateOnly(*sched.nextDueDate)
				dueKey := dueDate.Format("2006-01-02")
				targets, err = resolveTimeTargetsTx(ctx, tx, sched, scope, dueDate, dueKey)
				if err != nil {
					return err
				}

			case TriggerMeter:
				targets, assetCurMeter, assetNextDue, assetInterval, err = resolveMeterTargetsTx(ctx, tx, sched, scope)
				if err != nil {
					return err
				}
			}

			if len(targets) == 0 {
				continue
			}

			processedForSched := 0
			for _, t := range targets {
				res.CheckedCount++

				var alreadyExists bool
				if err := tx.QueryRow(ctx, `
					SELECT EXISTS (
						SELECT 1
						  FROM public.pm_generation_runs
						 WHERE schedule_id = $1
						   AND asset_id = $2
						   AND due_key = $3
					)`, sched.id, t.assetID, t.dueKey).Scan(&alreadyExists); err != nil {
					return err
				}
				if alreadyExists {
					res.SkippedCount++
					processedForSched++
					continue
				}

				woNo, err := generateWONo(now)
				if err != nil {
					return fmt.Errorf("pm: generate wo_no: %w", err)
				}

				woID, inserted, err := createGeneratedWOTx(ctx, tx, sched, tmpl, t, woNo, actor, source)
				if err != nil {
					return err
				}
				if !inserted {
					res.SkippedCount++
					processedForSched++
					continue
				}

				processedForSched++
				res.Generated = append(res.Generated, GeneratedWO{
					ScheduleID:   sched.id,
					ScheduleCode: sched.code,
					AssetID:      t.assetID,
					AssetCode:    t.assetCode,
					WorkOrderID:  woID,
					WorkOrderNo:  woNo,
					DueKey:       t.dueKey,
				})
			}

			if processedForSched == 0 {
				continue
			}

			switch sched.triggerType {
			case TriggerTimeFixed:
				// For tenant-wide CATEGORY schedules, only advance next_due_date on a full-tenant
				// run (scope == nil) so a site-scoped manual trigger cannot skip other sites' assets.
				if (sched.targetType == TargetAsset || scope == nil) && sched.nextDueDate != nil && sched.intervalUnit != nil && sched.intervalValue != nil {
					nextDue := AdvanceDate(*sched.nextDueDate, *sched.intervalUnit, *sched.intervalValue)
					if _, err := tx.Exec(ctx, `
						UPDATE public.maintenance_schedules
						   SET next_due_date = $2,
						       version = version + 1,
						       updated_at = now()
						 WHERE id = $1`, sched.id, nextDue); err != nil {
						return err
					}
				}

			case TriggerTimeFloating:
				// Floating schedules keep next_due_date until the generated WO reaches SELESAI.

			case TriggerMeter:
				if sched.targetType == TargetAsset && assetCurMeter != nil && assetNextDue != nil && assetInterval != nil && assetInterval.Sign() > 0 {
					advanced := new(big.Rat).Add(assetNextDue, assetInterval)
					for advanced.Cmp(assetCurMeter) <= 0 {
						advanced.Add(advanced, assetInterval)
					}
					if _, err := tx.Exec(ctx, `
						UPDATE public.maintenance_schedules
						   SET last_meter_value = $2::text::numeric,
						       next_due_meter = $3::text::numeric,
						       version = version + 1,
						       updated_at = now()
						 WHERE id = $1`, sched.id, assetCurMeter.FloatString(2), advanced.FloatString(2)); err != nil {
						return err
					}
				}
			}
		}

		return nil
	})
	if err != nil {
		return GenerateResult{}, mapPGError(err, "generate_due_work_orders")
	}
	return res, nil
}

// AdvanceFloatingOnWOCompleteTx updates the linked maintenance schedule when a
// PM-generated work order transitions to SELESAI. It always sets
// last_completed_at = now(), and for TIME_FLOATING schedules advances
// next_due_date from today's UTC date by the configured interval.
func AdvanceFloatingOnWOCompleteTx(ctx context.Context, tx db.Tx, woID uuid.UUID) error {
	var scheduleID *uuid.UUID
	if err := tx.QueryRow(ctx, `
		SELECT maintenance_schedule_id
		  FROM public.work_orders
		 WHERE id = $1`, woID).Scan(&scheduleID); err != nil {
		if errors.Is(err, db.ErrNoRows) {
			return nil
		}
		return err
	}
	if scheduleID == nil {
		return nil
	}

	var (
		triggerTypeStr string
		intervalUnit   *string
		intervalValue  *int32
	)
	if err := tx.QueryRow(ctx, `
		SELECT trigger_type, interval_unit, interval_value
		  FROM public.maintenance_schedules
		 WHERE id = $1
		   FOR NO KEY UPDATE`, *scheduleID).Scan(&triggerTypeStr, &intervalUnit, &intervalValue); err != nil {
		if errors.Is(err, db.ErrNoRows) {
			return nil
		}
		return err
	}

	if TriggerType(triggerTypeStr) == TriggerTimeFloating && intervalUnit != nil && intervalValue != nil {
		nextDue := AdvanceDate(time.Now().UTC(), IntervalUnit(*intervalUnit), *intervalValue)
		_, err := tx.Exec(ctx, `
			UPDATE public.maintenance_schedules
			   SET last_completed_at = now(),
			       next_due_date = $2,
			       version = version + 1,
			       updated_at = now()
			 WHERE id = $1`, *scheduleID, nextDue)
		return err
	}

	_, err := tx.Exec(ctx, `
		UPDATE public.maintenance_schedules
		   SET last_completed_at = now(),
		       version = version + 1,
		       updated_at = now()
		 WHERE id = $1`, *scheduleID)
	return err
}

func lockDueSchedulesTx(ctx context.Context, tx db.Tx, scope *authz.Scoped) ([]dueScheduleRow, error) {
	var args []any
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}

	where := []string{
		"ms.is_active = true",
		"((ms.trigger_type IN ('TIME_FIXED', 'TIME_FLOATING') AND ms.next_due_date <= CURRENT_DATE + ms.lead_days) OR ms.trigger_type = 'METER')",
	}
	if scope != nil {
		where = append(where, scheduleReadCond(*scope, arg))
	}

	rows, err := tx.Query(ctx, `
		SELECT ms.id, ms.code, ms.name, ms.description,
		       ms.target_type, ms.asset_id, ms.category_id,
		       ms.job_template_id, ms.trigger_type,
		       ms.interval_value, ms.interval_unit, ms.next_due_date,
		       ms.meter_id, ms.meter_name, ms.meter_unit,
		       ms.meter_interval::text, ms.meter_lead::text, ms.next_due_meter::text,
		       ms.priority, ms.assigned_employee_id, ms.vendor_id, ms.created_by
		  FROM public.maintenance_schedules ms
		 WHERE `+strings.Join(where, " AND ")+`
		 ORDER BY ms.id ASC
		   FOR UPDATE SKIP LOCKED`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []dueScheduleRow
	for rows.Next() {
		var (
			r           dueScheduleRow
			targetStr   string
			triggerStr  string
			unitStr     *string
			priorityStr string
		)
		if err := rows.Scan(
			&r.id, &r.code, &r.name, &r.description,
			&targetStr, &r.assetID, &r.categoryID,
			&r.jobTemplateID, &triggerStr,
			&r.intervalValue, &unitStr, &r.nextDueDate,
			&r.meterID, &r.meterName, &r.meterUnit,
			&r.meterInterval, &r.meterLead, &r.nextDueMeter,
			&priorityStr, &r.assignedEmployeeID, &r.vendorID, &r.createdBy,
		); err != nil {
			return nil, err
		}
		r.targetType = TargetType(targetStr)
		r.triggerType = TriggerType(triggerStr)
		r.priority = Priority(priorityStr)
		if unitStr != nil {
			u := IntervalUnit(*unitStr)
			r.intervalUnit = &u
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func loadJobTemplateTx(ctx context.Context, tx db.Tx, templateID uuid.UUID) (loadedTemplate, error) {
	var tmpl loadedTemplate
	if err := tx.QueryRow(ctx, `
		SELECT name, description, wo_type, default_priority, estimated_duration_minutes, is_active
		  FROM public.job_templates
		 WHERE id = $1
		   FOR SHARE`, templateID).Scan(
		&tmpl.name, &tmpl.description, &tmpl.woType, &tmpl.defaultPriority,
		&tmpl.estimatedDurationMinutes, &tmpl.isActive,
	); err != nil {
		return loadedTemplate{}, err
	}

	taskRows, err := tx.Query(ctx, `
		SELECT seq, title, description
		  FROM public.job_template_tasks
		 WHERE template_id = $1
		 ORDER BY seq ASC, id ASC`, templateID)
	if err != nil {
		return loadedTemplate{}, err
	}
	for taskRows.Next() {
		var t templateTask
		if err := taskRows.Scan(&t.seq, &t.title, &t.description); err != nil {
			taskRows.Close()
			return loadedTemplate{}, err
		}
		tmpl.tasks = append(tmpl.tasks, t)
	}
	if err := taskRows.Err(); err != nil {
		taskRows.Close()
		return loadedTemplate{}, err
	}
	taskRows.Close()

	partRows, err := tx.Query(ctx, `
		SELECT part_name, part_code, stock_item_id, planned_qty::text, unit, unit_cost::text, notes
		  FROM public.job_template_parts
		 WHERE template_id = $1
		 ORDER BY created_at ASC, id ASC`, templateID)
	if err != nil {
		return loadedTemplate{}, err
	}
	totalCost := new(big.Rat)
	for partRows.Next() {
		var p templatePart
		if err := partRows.Scan(
			&p.partName, &p.partCode, &p.stockItemID, &p.plannedQty, &p.unit, &p.unitCost, &p.notes,
		); err != nil {
			partRows.Close()
			return loadedTemplate{}, err
		}
		if qty, ok := new(big.Rat).SetString(strings.TrimSpace(p.plannedQty)); ok {
			if cost, ok := new(big.Rat).SetString(strings.TrimSpace(p.unitCost)); ok {
				totalCost.Add(totalCost, new(big.Rat).Mul(qty, cost))
			}
		}
		tmpl.parts = append(tmpl.parts, p)
	}
	if err := partRows.Err(); err != nil {
		partRows.Close()
		return loadedTemplate{}, err
	}
	partRows.Close()
	tmpl.estimatedCost = totalCost.FloatString(2)

	toolRows, err := tx.Query(ctx, `
		SELECT tool_name, planned_qty, notes
		  FROM public.job_template_tools
		 WHERE template_id = $1
		 ORDER BY created_at ASC, id ASC`, templateID)
	if err != nil {
		return loadedTemplate{}, err
	}
	for toolRows.Next() {
		var tl templateTool
		if err := toolRows.Scan(&tl.toolName, &tl.plannedQty, &tl.notes); err != nil {
			toolRows.Close()
			return loadedTemplate{}, err
		}
		tmpl.tools = append(tmpl.tools, tl)
	}
	if err := toolRows.Err(); err != nil {
		toolRows.Close()
		return loadedTemplate{}, err
	}
	toolRows.Close()

	return tmpl, nil
}

func resolveTimeTargetsTx(
	ctx context.Context,
	tx db.Tx,
	sched dueScheduleRow,
	scope *authz.Scoped,
	dueDate time.Time,
	dueKey string,
) ([]dueTarget, error) {
	switch sched.targetType {
	case TargetAsset:
		if sched.assetID == nil {
			return nil, nil
		}
		var (
			t      dueTarget
			status string
		)
		err := tx.QueryRow(ctx, `
			SELECT id, asset_code, company_id, site_id, department_id, status
			  FROM public.assets
			 WHERE id = $1`, *sched.assetID).Scan(
			&t.assetID, &t.assetCode, &t.companyID, &t.siteID, &t.departmentID, &status,
		)
		if errors.Is(err, db.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if status == "DIHAPUSKAN" || status == "HILANG" {
			return nil, nil
		}
		d := dueDate
		t.dueKey = dueKey
		t.dueDate = &d
		return []dueTarget{t}, nil

	case TargetCategory:
		if sched.categoryID == nil {
			return nil, nil
		}
		args := []any{*sched.categoryID}
		arg := func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args))
		}
		where := []string{
			"ms.category_id = $1",
			"ms.status NOT IN ('DIHAPUSKAN', 'HILANG')",
		}
		if scope != nil {
			where = append(where, "("+scope.SQL(arg)+")")
		}
		rows, err := tx.Query(ctx, `
			SELECT ms.id, ms.asset_code, ms.company_id, ms.site_id, ms.department_id
			  FROM public.assets ms
			 WHERE `+strings.Join(where, " AND ")+`
			 ORDER BY ms.id ASC`, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()

		var targets []dueTarget
		for rows.Next() {
			var t dueTarget
			if err := rows.Scan(&t.assetID, &t.assetCode, &t.companyID, &t.siteID, &t.departmentID); err != nil {
				return nil, err
			}
			d := dueDate
			t.dueKey = dueKey
			t.dueDate = &d
			targets = append(targets, t)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return targets, nil

	default:
		return nil, nil
	}
}

func resolveMeterTargetsTx(
	ctx context.Context,
	tx db.Tx,
	sched dueScheduleRow,
	scope *authz.Scoped,
) (targets []dueTarget, assetCurMeter, assetNextDue, assetInterval *big.Rat, err error) {
	if sched.meterInterval == nil {
		return nil, nil, nil, nil, nil
	}
	intervalRat, ok := new(big.Rat).SetString(strings.TrimSpace(*sched.meterInterval))
	if !ok || intervalRat.Sign() <= 0 {
		return nil, nil, nil, nil, nil
	}
	leadRat, ok := new(big.Rat).SetString(strings.TrimSpace(sched.meterLead))
	if !ok || leadRat.Sign() < 0 {
		leadRat = new(big.Rat)
	}

	switch sched.targetType {
	case TargetAsset:
		if sched.assetID == nil || sched.meterID == nil || sched.nextDueMeter == nil {
			return nil, nil, nil, nil, nil
		}
		nextDueRat, ok := new(big.Rat).SetString(strings.TrimSpace(*sched.nextDueMeter))
		if !ok {
			return nil, nil, nil, nil, nil
		}

		var latestVal string
		if err := tx.QueryRow(ctx, `
			SELECT value::text
			  FROM public.meter_readings
			 WHERE meter_id = $1
			 ORDER BY seq DESC
			 LIMIT 1`, *sched.meterID).Scan(&latestVal); err != nil {
			if errors.Is(err, db.ErrNoRows) {
				latestVal = "0.00"
			} else {
				return nil, nil, nil, nil, err
			}
		}
		curRat, ok := new(big.Rat).SetString(strings.TrimSpace(latestVal))
		if !ok {
			return nil, nil, nil, nil, nil
		}

		threshold := new(big.Rat).Sub(nextDueRat, leadRat)
		if curRat.Cmp(threshold) < 0 {
			return nil, nil, nil, nil, nil
		}

		var (
			t      dueTarget
			status string
		)
		err := tx.QueryRow(ctx, `
			SELECT id, asset_code, company_id, site_id, department_id, status
			  FROM public.assets
			 WHERE id = $1`, *sched.assetID).Scan(
			&t.assetID, &t.assetCode, &t.companyID, &t.siteID, &t.departmentID, &status,
		)
		if errors.Is(err, db.ErrNoRows) {
			return nil, nil, nil, nil, nil
		}
		if err != nil {
			return nil, nil, nil, nil, err
		}
		if status == "DIHAPUSKAN" || status == "HILANG" {
			return nil, nil, nil, nil, nil
		}

		dueMeterStr := nextDueRat.FloatString(2)
		t.dueKey = "meter:" + dueMeterStr
		t.dueMeter = &dueMeterStr
		return []dueTarget{t}, curRat, nextDueRat, intervalRat, nil

	case TargetCategory:
		if sched.categoryID == nil {
			return nil, nil, nil, nil, nil
		}
		args := []any{*sched.categoryID, sched.meterName, sched.meterUnit}
		arg := func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args))
		}
		where := []string{
			"ms.category_id = $1",
			"ms.status NOT IN ('DIHAPUSKAN', 'HILANG')",
			"LOWER(am.name) = LOWER($2)",
			"LOWER(am.unit) = LOWER($3)",
		}
		if scope != nil {
			where = append(where, "("+scope.SQL(arg)+")")
		}

		type catMeterCandidate struct {
			target       dueTarget
			currentValue string
		}
		rows, err := tx.Query(ctx, `
			SELECT ms.id, ms.asset_code, ms.company_id, ms.site_id, ms.department_id,
			       COALESCE(lr.value, 0)::numeric(14,2)::text
			  FROM public.assets ms
			  JOIN public.asset_meters am ON am.tenant_id = ms.tenant_id AND am.asset_id = ms.id
			  LEFT JOIN LATERAL (
			      SELECT mr.value
			        FROM public.meter_readings mr
			       WHERE mr.tenant_id = am.tenant_id
			         AND mr.meter_id = am.id
			       ORDER BY mr.seq DESC
			       LIMIT 1
			  ) lr ON true
			 WHERE `+strings.Join(where, " AND ")+`
			 ORDER BY ms.id ASC`, args...)
		if err != nil {
			return nil, nil, nil, nil, err
		}
		var candidates []catMeterCandidate
		for rows.Next() {
			var c catMeterCandidate
			if err := rows.Scan(
				&c.target.assetID, &c.target.assetCode, &c.target.companyID, &c.target.siteID, &c.target.departmentID,
				&c.currentValue,
			); err != nil {
				rows.Close()
				return nil, nil, nil, nil, err
			}
			candidates = append(candidates, c)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, nil, nil, nil, err
		}
		rows.Close()

		for _, c := range candidates {
			curRat, ok := new(big.Rat).SetString(strings.TrimSpace(c.currentValue))
			if !ok {
				continue
			}
			var lastDueStr *string
			if err := tx.QueryRow(ctx, `
				SELECT MAX(due_meter)::text
				  FROM public.pm_generation_runs
				 WHERE schedule_id = $1 AND asset_id = $2`,
				sched.id, c.target.assetID,
			).Scan(&lastDueStr); err != nil {
				return nil, nil, nil, nil, err
			}

			var targetDueRat *big.Rat
			if lastDueStr != nil {
				lastRat, ok := new(big.Rat).SetString(strings.TrimSpace(*lastDueStr))
				if !ok {
					continue
				}
				targetDueRat = new(big.Rat).Add(lastRat, intervalRat)
			} else if sched.nextDueMeter != nil {
				r, ok := new(big.Rat).SetString(strings.TrimSpace(*sched.nextDueMeter))
				if ok {
					targetDueRat = r
				}
			}
			if targetDueRat == nil {
				targetDueRat = new(big.Rat).Set(intervalRat)
			}

			threshold := new(big.Rat).Sub(targetDueRat, leadRat)
			if curRat.Cmp(threshold) < 0 {
				continue
			}

			dueMeterStr := targetDueRat.FloatString(2)
			c.target.dueKey = "meter:" + dueMeterStr
			c.target.dueMeter = &dueMeterStr
			targets = append(targets, c.target)
		}
		return targets, nil, nil, nil, nil

	default:
		return nil, nil, nil, nil, nil
	}
}

func createGeneratedWOTx(
	ctx context.Context,
	tx db.Tx,
	sched dueScheduleRow,
	tmpl loadedTemplate,
	target dueTarget,
	woNo string,
	actor uuid.UUID,
	source TriggerSource,
) (uuid.UUID, bool, error) {
	title := buildPMWorkOrderTitle(sched.name, target.assetCode)
	description := sched.description
	if description == "" {
		description = tmpl.description
	}
	priority := string(sched.priority)
	if priority == "" {
		priority = tmpl.defaultPriority
	}

	executorType := "INTERNAL"
	var (
		assignedEmployeeID *uuid.UUID
		vendorID           *uuid.UUID
	)
	if sched.vendorID != nil {
		executorType = "VENDOR"
		vendorID = sched.vendorID
	} else {
		assignedEmployeeID = sched.assignedEmployeeID
	}

	createdBy := sched.createdBy
	var historyActor *uuid.UUID
	if actor != uuid.Nil {
		createdBy = actor
		a := actor
		historyActor = &a
	}

	var scheduledStart *time.Time
	if target.dueDate != nil {
		d := *target.dueDate
		scheduledStart = &d
	}

	var woID uuid.UUID
	if err := tx.QueryRow(ctx, `
		INSERT INTO public.work_orders (
			wo_no, maintenance_schedule_id, job_template_id,
			asset_id, company_id, site_id, department_id,
			title, description, wo_type, priority, status,
			executor_type, assigned_employee_id, vendor_id,
			scheduled_start, estimated_duration_minutes, estimated_cost,
			created_by
		) VALUES (
			$1, $2, $3,
			$4, $5, $6, $7,
			$8, $9, $10, $11, 'DRAFT',
			$12, $13, $14,
			$15, $16, $17::numeric,
			$18
		)
		RETURNING id`,
		woNo, sched.id, sched.jobTemplateID,
		target.assetID, target.companyID, target.siteID, target.departmentID,
		title, description, tmpl.woType, priority,
		executorType, assignedEmployeeID, vendorID,
		scheduledStart, tmpl.estimatedDurationMinutes, tmpl.estimatedCost,
		createdBy,
	).Scan(&woID); err != nil {
		return uuid.Nil, false, err
	}

	if err := copyTemplateItemsTx(ctx, tx, woID, tmpl); err != nil {
		return uuid.Nil, false, err
	}

	reason := "Dibuat otomatis dari jadwal PM " + sched.code
	if _, err := tx.Exec(ctx, `
		INSERT INTO public.wo_status_history (work_order_id, from_status, to_status, actor_user_id, reason)
		VALUES ($1, NULL, 'DRAFT', $2, $3)`,
		woID, historyActor, reason,
	); err != nil {
		return uuid.Nil, false, err
	}

	var runID uuid.UUID
	if err := tx.QueryRow(ctx, `
		INSERT INTO public.pm_generation_runs (
			schedule_id, asset_id, due_key, work_order_id,
			triggered_by, due_date, due_meter
		) VALUES ($1, $2, $3, $4, $5, $6, $7::text::numeric)
		ON CONFLICT (tenant_id, schedule_id, asset_id, due_key) DO NOTHING
		RETURNING id`,
		sched.id, target.assetID, target.dueKey, woID,
		string(source), target.dueDate, target.dueMeter,
	).Scan(&runID); err != nil {
		if errors.Is(err, db.ErrNoRows) {
			return uuid.Nil, false, nil
		}
		return uuid.Nil, false, err
	}

	if err := audit.Record(ctx, tx, audit.Entry{
		Actor:      actor,
		Action:     "pm_schedule.wo_generated",
		EntityType: "maintenance_schedule",
		EntityID:   sched.id,
		Data: map[string]any{
			"schedule_code": sched.code,
			"work_order_id": woID.String(),
			"wo_no":         woNo,
			"asset_id":      target.assetID.String(),
			"due_key":       target.dueKey,
			"triggered_by":  string(source),
		},
	}); err != nil {
		return uuid.Nil, false, err
	}

	return woID, true, nil
}

func copyTemplateItemsTx(ctx context.Context, tx db.Tx, woID uuid.UUID, tmpl loadedTemplate) error {
	if len(tmpl.tasks) > 0 {
		seqs := make([]int32, len(tmpl.tasks))
		titles := make([]string, len(tmpl.tasks))
		descs := make([]string, len(tmpl.tasks))
		for i, t := range tmpl.tasks {
			seqs[i] = t.seq
			titles[i] = t.title
			descs[i] = t.description
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO public.wo_tasks (work_order_id, seq, title, description)
			SELECT $1, u.seq, u.title, u.description
			  FROM unnest($2::integer[], $3::text[], $4::text[])
			    AS u (seq, title, description)`,
			woID, seqs, titles, descs,
		); err != nil {
			return err
		}
	}

	if len(tmpl.parts) > 0 {
		names := make([]string, len(tmpl.parts))
		codes := make([]string, len(tmpl.parts))
		stockIDs := make([]*uuid.UUID, len(tmpl.parts))
		qtys := make([]string, len(tmpl.parts))
		units := make([]string, len(tmpl.parts))
		costs := make([]string, len(tmpl.parts))
		notes := make([]string, len(tmpl.parts))
		for i, p := range tmpl.parts {
			names[i] = p.partName
			codes[i] = p.partCode
			stockIDs[i] = p.stockItemID
			qtys[i] = p.plannedQty
			units[i] = p.unit
			costs[i] = p.unitCost
			notes[i] = p.notes
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO public.wo_parts (
				work_order_id, part_name, part_code, stock_item_id,
				planned_qty, unit, unit_cost, notes
			)
			SELECT $1, u.part_name, u.part_code, u.stock_item_id,
			       u.planned_qty::numeric, u.unit, u.unit_cost::numeric, u.notes
			  FROM unnest(
				$2::text[], $3::text[], $4::uuid[],
				$5::text[], $6::text[], $7::text[], $8::text[]
			  ) AS u (
				part_name, part_code, stock_item_id,
				planned_qty, unit, unit_cost, notes
			  )`,
			woID, names, codes, stockIDs, qtys, units, costs, notes,
		); err != nil {
			return err
		}
	}

	if len(tmpl.tools) > 0 {
		names := make([]string, len(tmpl.tools))
		qtys := make([]int32, len(tmpl.tools))
		notes := make([]string, len(tmpl.tools))
		for i, t := range tmpl.tools {
			names[i] = t.toolName
			qtys[i] = t.plannedQty
			notes[i] = t.notes
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO public.wo_tools (work_order_id, tool_name, planned_qty, notes)
			SELECT $1, u.tool_name, u.planned_qty, u.notes
			  FROM unnest($2::text[], $3::integer[], $4::text[])
			    AS u (tool_name, planned_qty, notes)`,
			woID, names, qtys, notes,
		); err != nil {
			return err
		}
	}

	return nil
}

func generateWONo(now time.Time) (string, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return fmt.Sprintf("WO-%s-%X", now.UTC().Format("20060102"), b), nil
}

func buildPMWorkOrderTitle(scheduleName, assetCode string) string {
	title := fmt.Sprintf("[PM] %s - %s", strings.TrimSpace(scheduleName), strings.TrimSpace(assetCode))
	if utf8.RuneCountInString(title) <= maxNameRunes {
		return title
	}
	return string([]rune(title)[:maxNameRunes])
}
