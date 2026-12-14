// Package pm stores preventive maintenance schedules (fixed time, floating time,
// and meter-based) and projects upcoming calendar occurrences (issue #29).
//
// Asset-targeted schedules inherit the asset's site_id and department_id and are
// filtered by authz.Scoped. Category-targeted schedules have NULL site/department:
// they are readable by any caller with a non-empty schedule read scope, and writable
// only when allowCategory is true (tenant-wide pm.manage).
package pm

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math/big"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/audit"
)

const lockTimeout = "5s"

var ilikeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// Store reads and writes preventive maintenance schedules.
type Store struct {
	db   *db.DB
	mu   sync.RWMutex
	jobs DirectEnqueuer
}

// NewStore creates a pm Store.
func NewStore(database *db.DB) *Store {
	return &Store{db: database}
}

// SetJobs attaches the River job enqueuer before periodic workers start.
func (s *Store) SetJobs(enq DirectEnqueuer) {
	s.mu.Lock()
	s.jobs = normalizeDirectEnqueuer(enq)
	s.mu.Unlock()
}

func (s *Store) directEnqueuer() DirectEnqueuer {
	s.mu.RLock()
	enq := s.jobs
	s.mu.RUnlock()
	return enq
}

func normalizeDirectEnqueuer(enq DirectEnqueuer) DirectEnqueuer {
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

func scheduleReadCond(scope authz.Scoped, arg func(any) string) string {
	cond := scope.SQL(arg)
	if cond == "FALSE" {
		return "FALSE"
	}
	if cond == "TRUE" {
		return "TRUE"
	}
	return "(ms.target_type = 'CATEGORY' OR " + cond + ")"
}

const selectSchedule = `
SELECT ms.id, ms.code, ms.name, ms.description,
       ms.target_type,
       ms.asset_id, COALESCE(a.asset_code, ''), COALESCE(a.name, ''),
       ms.category_id, COALESCE(c.name, ''),
       ms.site_id, COALESCE(s.name, ''),
       ms.department_id, COALESCE(d.name, ''),
       ms.job_template_id, jt.code, jt.name,
       ms.trigger_type, ms.interval_value, ms.interval_unit, ms.lead_days,
       ms.anchor_date, ms.next_due_date, ms.last_completed_at,
       ms.meter_id, ms.meter_name, ms.meter_unit,
       ms.meter_interval::text, ms.meter_lead::text,
       ms.last_meter_value::text, ms.next_due_meter::text,
       CASE WHEN ms.trigger_type = 'METER' AND ms.meter_id IS NOT NULL
            THEN COALESCE(lr.value, 0)::numeric(14,2)::text
       END,
       CASE WHEN ms.trigger_type = 'METER' AND ms.meter_id IS NOT NULL AND ms.next_due_meter IS NOT NULL
            THEN (ms.next_due_meter - COALESCE(lr.value, 0))::numeric(14,2)::text
       END,
       ms.priority,
       ms.assigned_employee_id, COALESCE(emp.name, ''),
       ms.vendor_id, COALESCE(v.name, ''),
       ms.is_active,
       (ms.is_active AND (
            (ms.trigger_type IN ('TIME_FIXED', 'TIME_FLOATING') AND ms.next_due_date < CURRENT_DATE)
            OR
            (ms.trigger_type = 'METER' AND ms.meter_id IS NOT NULL AND ms.next_due_meter IS NOT NULL
                AND COALESCE(lr.value, 0) >= ms.next_due_meter)
       )),
       (ms.is_active AND (
            (ms.trigger_type IN ('TIME_FIXED', 'TIME_FLOATING')
                AND ms.next_due_date >= CURRENT_DATE
                AND ms.next_due_date <= CURRENT_DATE + ms.lead_days)
            OR
            (ms.trigger_type = 'METER' AND ms.meter_id IS NOT NULL AND ms.next_due_meter IS NOT NULL
                AND COALESCE(lr.value, 0) < ms.next_due_meter
                AND COALESCE(lr.value, 0) >= (ms.next_due_meter - ms.meter_lead))
       )),
       ms.version,
       ms.created_by, COALESCE(u.display_name, ''),
       ms.created_at, ms.updated_at
  FROM public.maintenance_schedules ms
  JOIN public.job_templates jt ON jt.tenant_id = ms.tenant_id AND jt.id = ms.job_template_id
  JOIN public.users u ON u.tenant_id = ms.tenant_id AND u.id = ms.created_by
  LEFT JOIN public.assets a ON a.tenant_id = ms.tenant_id AND a.id = ms.asset_id
  LEFT JOIN public.sites s ON s.tenant_id = ms.tenant_id AND s.id = ms.site_id
  LEFT JOIN public.departments d ON d.tenant_id = ms.tenant_id AND d.id = ms.department_id
  LEFT JOIN public.asset_categories c ON c.tenant_id = ms.tenant_id AND c.id = ms.category_id
  LEFT JOIN public.employees emp ON emp.tenant_id = ms.tenant_id AND emp.id = ms.assigned_employee_id
  LEFT JOIN public.vendors v ON v.tenant_id = ms.tenant_id AND v.id = ms.vendor_id
  LEFT JOIN LATERAL (
      SELECT mr.value
        FROM public.meter_readings mr
       WHERE mr.tenant_id = ms.tenant_id
         AND mr.meter_id = ms.meter_id
       ORDER BY mr.seq DESC
       LIMIT 1
  ) lr ON ms.meter_id IS NOT NULL`

func scanSchedule(row interface{ Scan(...any) error }) (Schedule, error) {
	var (
		sc           Schedule
		targetType   string
		triggerType  string
		intervalUnit *string
		priority     string
	)
	err := row.Scan(
		&sc.ID, &sc.Code, &sc.Name, &sc.Description,
		&targetType,
		&sc.AssetID, &sc.AssetCode, &sc.AssetName,
		&sc.CategoryID, &sc.CategoryName,
		&sc.SiteID, &sc.SiteName,
		&sc.DepartmentID, &sc.DepartmentName,
		&sc.JobTemplateID, &sc.JobTemplateCode, &sc.JobTemplateName,
		&triggerType, &sc.IntervalValue, &intervalUnit, &sc.LeadDays,
		&sc.AnchorDate, &sc.NextDueDate, &sc.LastCompletedAt,
		&sc.MeterID, &sc.MeterName, &sc.MeterUnit,
		&sc.MeterInterval, &sc.MeterLead,
		&sc.LastMeterValue, &sc.NextDueMeter,
		&sc.CurrentMeterValue, &sc.RemainingMeter,
		&priority,
		&sc.AssignedEmployeeID, &sc.AssignedEmployeeName,
		&sc.VendorID, &sc.VendorName,
		&sc.IsActive, &sc.IsOverdue, &sc.IsDueSoon,
		&sc.Version,
		&sc.CreatedBy, &sc.CreatedByName,
		&sc.CreatedAt, &sc.UpdatedAt,
	)
	if err != nil {
		return Schedule{}, err
	}
	sc.TargetType = TargetType(targetType)
	sc.TriggerType = TriggerType(triggerType)
	sc.Priority = Priority(priority)
	if intervalUnit != nil {
		u := IntervalUnit(*intervalUnit)
		sc.IntervalUnit = &u
	}
	return sc, nil
}

// Get returns one maintenance schedule within the caller's read scope.
func (s *Store) Get(ctx context.Context, scope authz.Scoped, id uuid.UUID) (Schedule, error) {
	var out Schedule
	err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		args := []any{id}
		arg := func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args))
		}
		cond := scheduleReadCond(scope, arg)
		var err error
		out, err = scanSchedule(tx.QueryRow(ctx, selectSchedule+` WHERE ms.id = $1 AND `+cond, args...))
		return err
	})
	if err != nil {
		return Schedule{}, mapPGError(err, "get")
	}
	return out, nil
}

// List returns summary counts and a paginated slice of maintenance schedules within scope.
func (s *Store) List(ctx context.Context, scope authz.Scoped, filter ListFilter) (ListResult, error) {
	if filter.TargetType != "" && !filter.TargetType.Valid() {
		return ListResult{}, fieldErr("target_type", "invalid")
	}
	if filter.TriggerType != "" && !filter.TriggerType.Valid() {
		return ListResult{}, fieldErr("trigger_type", "invalid")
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

	res := ListResult{Items: []Schedule{}}
	err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var sumArgs []any
		sumArg := func(v any) string {
			sumArgs = append(sumArgs, v)
			return fmt.Sprintf("$%d", len(sumArgs))
		}
		sumCond := scheduleReadCond(scope, sumArg)
		if err := tx.QueryRow(ctx, `
			SELECT count(*) FILTER (WHERE ms.is_active),
			       count(*) FILTER (WHERE ms.is_active
			           AND ms.trigger_type IN ('TIME_FIXED', 'TIME_FLOATING')
			           AND ms.next_due_date >= CURRENT_DATE
			           AND ms.next_due_date <= CURRENT_DATE + 7),
			       count(*) FILTER (WHERE ms.is_active AND (
			           (ms.trigger_type IN ('TIME_FIXED', 'TIME_FLOATING') AND ms.next_due_date < CURRENT_DATE)
			           OR (ms.trigger_type = 'METER' AND ms.meter_id IS NOT NULL AND ms.next_due_meter IS NOT NULL
			               AND COALESCE(lr.value, 0) >= ms.next_due_meter)
			       )),
			       count(*) FILTER (WHERE ms.is_active AND ms.trigger_type = 'METER')
			  FROM public.maintenance_schedules ms
			  LEFT JOIN LATERAL (
			      SELECT mr.value
			        FROM public.meter_readings mr
			       WHERE mr.tenant_id = ms.tenant_id
			         AND mr.meter_id = ms.meter_id
			       ORDER BY mr.seq DESC
			       LIMIT 1
			  ) lr ON ms.meter_id IS NOT NULL
			 WHERE `+sumCond, sumArgs...,
		).Scan(
			&res.Summary.TotalActive,
			&res.Summary.DueWithin7Days,
			&res.Summary.Overdue,
			&res.Summary.MeterBased,
		); err != nil {
			return err
		}

		var args []any
		arg := func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args))
		}
		where := []string{scheduleReadCond(scope, arg)}
		if filter.TargetType != "" {
			where = append(where, "ms.target_type = "+arg(string(filter.TargetType)))
		}
		if filter.TriggerType != "" {
			where = append(where, "ms.trigger_type = "+arg(string(filter.TriggerType)))
		}
		if filter.AssetID != uuid.Nil {
			where = append(where, "ms.asset_id = "+arg(filter.AssetID))
		}
		if filter.CategoryID != uuid.Nil {
			where = append(where, "ms.category_id = "+arg(filter.CategoryID))
		}
		if filter.SiteID != uuid.Nil {
			where = append(where, "ms.site_id = "+arg(filter.SiteID))
		}
		if filter.JobTemplateID != uuid.Nil {
			where = append(where, "ms.job_template_id = "+arg(filter.JobTemplateID))
		}
		if filter.ActiveOnly != nil {
			where = append(where, "ms.is_active = "+arg(*filter.ActiveOnly))
		}
		if filter.DueOnly {
			where = append(where, `(ms.is_active AND (
				(ms.trigger_type IN ('TIME_FIXED', 'TIME_FLOATING') AND ms.next_due_date <= CURRENT_DATE + ms.lead_days)
				OR (ms.trigger_type = 'METER' AND ms.meter_id IS NOT NULL AND ms.next_due_meter IS NOT NULL
					AND COALESCE(lr.value, 0) >= (ms.next_due_meter - ms.meter_lead))
			))`)
		}
		if q := strings.TrimSpace(filter.Query); q != "" {
			pattern := "%" + ilikeEscaper.Replace(q) + "%"
			p := arg(pattern)
			where = append(where, fmt.Sprintf(
				`(ms.code ILIKE %s ESCAPE '\' OR ms.name ILIKE %s ESCAPE '\' OR ms.description ILIKE %s ESCAPE '\')`,
				p, p, p,
			))
		}
		whereSQL := " WHERE " + strings.Join(where, " AND ")

		countFrom := `SELECT count(*) FROM public.maintenance_schedules ms`
		if filter.DueOnly {
			countFrom += `
			  LEFT JOIN LATERAL (
			      SELECT mr.value
			        FROM public.meter_readings mr
			       WHERE mr.tenant_id = ms.tenant_id
			         AND mr.meter_id = ms.meter_id
			       ORDER BY mr.seq DESC
			       LIMIT 1
			  ) lr ON ms.meter_id IS NOT NULL`
		}
		countQuery := countFrom + whereSQL
		if err := tx.QueryRow(ctx, countQuery, args...).Scan(&res.Total); err != nil {
			return err
		}
		if res.Total == 0 {
			return nil
		}

		listQuery := selectSchedule + whereSQL +
			" ORDER BY ms.is_active DESC, ms.next_due_date ASC NULLS LAST, ms.id ASC" +
			" LIMIT " + arg(limit) +
			" OFFSET " + arg(filter.Offset)

		rows, err := tx.Query(ctx, listQuery, args...)
		if err != nil {
			return err
		}
		defer rows.Close()

		for rows.Next() {
			sc, err := scanSchedule(rows)
			if err != nil {
				return err
			}
			res.Items = append(res.Items, sc)
		}
		return rows.Err()
	})
	if err != nil {
		return ListResult{}, mapPGError(err, "list")
	}
	return res, nil
}

type resolvedSchedule struct {
	siteID         *uuid.UUID
	departmentID   *uuid.UUID
	nextDueDate    *time.Time
	meterName      string
	meterUnit      string
	lastMeterValue *string
	nextDueMeter   *string
}

func resolveAndLockRefsTx(
	ctx context.Context,
	tx db.Tx,
	scope authz.Scoped,
	allowCategory bool,
	targetType TargetType,
	assetID *uuid.UUID,
	categoryID *uuid.UUID,
	jobTemplateID uuid.UUID,
	triggerType TriggerType,
	anchorDate *time.Time,
	nextDueDate *time.Time,
	meterID *uuid.UUID,
	meterName string,
	meterUnit string,
	meterInterval *string,
	lastMeterValue *string,
	assignedEmployeeID *uuid.UUID,
	vendorID *uuid.UUID,
) (resolvedSchedule, error) {
	if err := lockActiveJobTemplateTx(ctx, tx, jobTemplateID); err != nil {
		return resolvedSchedule{}, err
	}

	var res resolvedSchedule

	switch targetType {
	case TargetAsset:
		siteID, deptID, err := lockAssetInScopeTx(ctx, tx, scope, *assetID)
		if err != nil {
			return resolvedSchedule{}, err
		}
		res.siteID = &siteID
		res.departmentID = &deptID

		if triggerType == TriggerMeter {
			mName, mUnit, latestVal, err := lockAssetMeterTx(ctx, tx, *meterID, *assetID)
			if err != nil {
				return resolvedSchedule{}, err
			}
			res.meterName = mName
			res.meterUnit = mUnit
			baseVal := latestVal
			if lastMeterValue != nil {
				baseVal = *lastMeterValue
			}
			res.lastMeterValue = &baseVal
			nextDue, err := addDecimal(baseVal, *meterInterval)
			if err != nil {
				return resolvedSchedule{}, fieldErr("meter_interval", "invalid")
			}
			res.nextDueMeter = &nextDue
		}

	case TargetCategory:
		if !allowCategory {
			return resolvedSchedule{}, ErrForbidden
		}
		if err := lockActiveCategoryTx(ctx, tx, *categoryID); err != nil {
			return resolvedSchedule{}, err
		}
		if triggerType == TriggerMeter {
			res.meterName = meterName
			res.meterUnit = meterUnit
			if lastMeterValue != nil {
				v := *lastMeterValue
				res.lastMeterValue = &v
				nextDue, err := addDecimal(v, *meterInterval)
				if err != nil {
					return resolvedSchedule{}, fieldErr("meter_interval", "invalid")
				}
				res.nextDueMeter = &nextDue
			} else {
				v := *meterInterval
				res.nextDueMeter = &v
			}
		}
	}

	if triggerType == TriggerTimeFixed || triggerType == TriggerTimeFloating {
		if nextDueDate != nil {
			d := dateOnly(*nextDueDate)
			res.nextDueDate = &d
		} else if anchorDate != nil {
			d := dateOnly(*anchorDate)
			res.nextDueDate = &d
		}
	}

	if assignedEmployeeID != nil {
		if err := lockActiveEmployeeTx(ctx, tx, *assignedEmployeeID); err != nil {
			return resolvedSchedule{}, err
		}
	}
	if vendorID != nil {
		if err := lockActiveVendorTx(ctx, tx, *vendorID); err != nil {
			return resolvedSchedule{}, err
		}
	}

	return res, nil
}

// Create inserts a new preventive maintenance schedule and writes an audit entry.
func (s *Store) Create(
	ctx context.Context,
	scope authz.Scoped,
	allowCategory bool,
	actor uuid.UUID,
	in CreateInput,
) (Schedule, error) {
	if actor == uuid.Nil {
		return Schedule{}, fieldErr("actor", "required")
	}
	if err := in.Validate(); err != nil {
		return Schedule{}, err
	}

	isActive := true
	if in.IsActive != nil {
		isActive = *in.IsActive
	}
	var unitStr *string
	if in.IntervalUnit != nil {
		u := string(*in.IntervalUnit)
		unitStr = &u
	}

	var out Schedule
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		resolved, err := resolveAndLockRefsTx(
			ctx, tx, scope, allowCategory,
			in.TargetType, in.AssetID, in.CategoryID,
			in.JobTemplateID, in.TriggerType,
			in.AnchorDate, in.NextDueDate,
			in.MeterID, in.MeterName, in.MeterUnit,
			in.MeterInterval, in.LastMeterValue,
			in.AssignedEmployeeID, in.VendorID,
		)
		if err != nil {
			return err
		}

		var id uuid.UUID
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.maintenance_schedules (
				code, name, description, target_type,
				asset_id, category_id, site_id, department_id,
				job_template_id, trigger_type, interval_value, interval_unit, lead_days,
				anchor_date, next_due_date,
				meter_id, meter_name, meter_unit,
				meter_interval, meter_lead, last_meter_value, next_due_meter,
				priority, assigned_employee_id, vendor_id, is_active, created_by
			) VALUES (
				$1, $2, $3, $4,
				$5, $6, $7, $8,
				$9, $10, $11, $12, $13,
				$14, $15,
				$16, $17, $18,
				$19::text::numeric, $20::text::numeric, $21::text::numeric, $22::text::numeric,
				$23, $24, $25, $26, $27
			)
			RETURNING id`,
			in.Code, in.Name, in.Description, string(in.TargetType),
			in.AssetID, in.CategoryID, resolved.siteID, resolved.departmentID,
			in.JobTemplateID, string(in.TriggerType), in.IntervalValue, unitStr, *in.LeadDays,
			in.AnchorDate, resolved.nextDueDate,
			in.MeterID, resolved.meterName, resolved.meterUnit,
			in.MeterInterval, in.MeterLead, resolved.lastMeterValue, resolved.nextDueMeter,
			string(in.Priority), in.AssignedEmployeeID, in.VendorID, isActive, actor,
		).Scan(&id); err != nil {
			return err
		}

		auditData := map[string]any{
			"code":            in.Code,
			"name":            in.Name,
			"target_type":     string(in.TargetType),
			"trigger_type":    string(in.TriggerType),
			"job_template_id": in.JobTemplateID.String(),
			"priority":        string(in.Priority),
			"is_active":       isActive,
		}
		if in.AssetID != nil {
			auditData["asset_id"] = in.AssetID.String()
		}
		if in.CategoryID != nil {
			auditData["category_id"] = in.CategoryID.String()
		}
		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "pm_schedule.created",
			EntityType: "pm_schedule",
			EntityID:   id,
			Data:       auditData,
		}); err != nil {
			return err
		}

		out, err = loadByIDTx(ctx, tx, id)
		return err
	})
	if err != nil {
		return Schedule{}, mapPGError(err, "create")
	}
	return out, nil
}

// Update replaces mutable fields of a maintenance schedule using optimistic locking on version.
func (s *Store) Update(
	ctx context.Context,
	scope authz.Scoped,
	allowCategory bool,
	actor uuid.UUID,
	id uuid.UUID,
	in UpdateInput,
) (Schedule, error) {
	if actor == uuid.Nil {
		return Schedule{}, fieldErr("actor", "required")
	}
	if err := in.Validate(); err != nil {
		return Schedule{}, err
	}

	var unitStr *string
	if in.IntervalUnit != nil {
		u := string(*in.IntervalUnit)
		unitStr = &u
	}

	var out Schedule
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		curVersion, _, err := lockScheduleForWriteTx(ctx, tx, scope, allowCategory, id)
		if err != nil {
			return err
		}
		if curVersion != in.Version {
			return ErrVersionConflict
		}

		resolved, err := resolveAndLockRefsTx(
			ctx, tx, scope, allowCategory,
			in.TargetType, in.AssetID, in.CategoryID,
			in.JobTemplateID, in.TriggerType,
			in.AnchorDate, in.NextDueDate,
			in.MeterID, in.MeterName, in.MeterUnit,
			in.MeterInterval, in.LastMeterValue,
			in.AssignedEmployeeID, in.VendorID,
		)
		if err != nil {
			return err
		}

		var newVersion int32
		if err := tx.QueryRow(ctx, `
			UPDATE public.maintenance_schedules
			   SET code = $2,
			       name = $3,
			       description = $4,
			       target_type = $5,
			       asset_id = $6,
			       category_id = $7,
			       site_id = $8,
			       department_id = $9,
			       job_template_id = $10,
			       trigger_type = $11,
			       interval_value = $12,
			       interval_unit = $13,
			       lead_days = $14,
			       anchor_date = $15,
			       next_due_date = $16,
			       meter_id = $17,
			       meter_name = $18,
			       meter_unit = $19,
			       meter_interval = $20::text::numeric,
			       meter_lead = $21::text::numeric,
			       last_meter_value = $22::text::numeric,
			       next_due_meter = $23::text::numeric,
			       priority = $24,
			       assigned_employee_id = $25,
			       vendor_id = $26,
			       version = version + 1,
			       updated_at = now()
			 WHERE id = $1
			RETURNING version`,
			id,
			in.Code, in.Name, in.Description, string(in.TargetType),
			in.AssetID, in.CategoryID, resolved.siteID, resolved.departmentID,
			in.JobTemplateID, string(in.TriggerType), in.IntervalValue, unitStr, *in.LeadDays,
			in.AnchorDate, resolved.nextDueDate,
			in.MeterID, resolved.meterName, resolved.meterUnit,
			in.MeterInterval, in.MeterLead, resolved.lastMeterValue, resolved.nextDueMeter,
			string(in.Priority), in.AssignedEmployeeID, in.VendorID,
		).Scan(&newVersion); err != nil {
			return err
		}

		auditData := map[string]any{
			"code":            in.Code,
			"name":            in.Name,
			"target_type":     string(in.TargetType),
			"trigger_type":    string(in.TriggerType),
			"job_template_id": in.JobTemplateID.String(),
			"priority":        string(in.Priority),
			"version":         newVersion,
		}
		if in.AssetID != nil {
			auditData["asset_id"] = in.AssetID.String()
		}
		if in.CategoryID != nil {
			auditData["category_id"] = in.CategoryID.String()
		}
		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "pm_schedule.updated",
			EntityType: "pm_schedule",
			EntityID:   id,
			Data:       auditData,
		}); err != nil {
			return err
		}

		out, err = loadByIDTx(ctx, tx, id)
		return err
	})
	if err != nil {
		return Schedule{}, mapPGError(err, "update")
	}
	return out, nil
}

// SetActive activates or deactivates a maintenance schedule using optimistic locking on version.
func (s *Store) SetActive(
	ctx context.Context,
	scope authz.Scoped,
	allowCategory bool,
	actor uuid.UUID,
	id uuid.UUID,
	version int32,
	isActive bool,
) (Schedule, error) {
	if actor == uuid.Nil {
		return Schedule{}, fieldErr("actor", "required")
	}
	if version < 1 {
		return Schedule{}, fieldErr("version", "invalid")
	}

	var out Schedule
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		curVersion, code, err := lockScheduleForWriteTx(ctx, tx, scope, allowCategory, id)
		if err != nil {
			return err
		}
		if curVersion != version {
			return ErrVersionConflict
		}

		var newVersion int32
		if err := tx.QueryRow(ctx, `
			UPDATE public.maintenance_schedules
			   SET is_active = $2,
			       version = version + 1,
			       updated_at = now()
			 WHERE id = $1
			RETURNING version`,
			id, isActive,
		).Scan(&newVersion); err != nil {
			return err
		}

		action := "pm_schedule.deactivated"
		if isActive {
			action = "pm_schedule.activated"
		}
		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     action,
			EntityType: "pm_schedule",
			EntityID:   id,
			Data: map[string]any{
				"code":      code,
				"is_active": isActive,
				"version":   newVersion,
			},
		}); err != nil {
			return err
		}

		out, err = loadByIDTx(ctx, tx, id)
		return err
	})
	if err != nil {
		return Schedule{}, mapPGError(err, "set_active")
	}
	return out, nil
}

// Calendar returns scheduled and projected maintenance occurrences within [from, to]
// for active time-based schedules in the caller's read scope, ordered by Date ASC, ScheduleCode ASC.
func (s *Store) Calendar(ctx context.Context, scope authz.Scoped, from, to time.Time) ([]CalendarEvent, error) {
	from = dateOnly(from)
	to = dateOnly(to)
	if to.Before(from) {
		return nil, fieldErr("to", "before_from")
	}

	events := []CalendarEvent{}
	today := dateOnly(time.Now().UTC())

	err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var args []any
		arg := func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args))
		}
		cond := scheduleReadCond(scope, arg)

		rows, err := tx.Query(ctx, `
			SELECT ms.id, ms.code, ms.name, ms.target_type,
			       ms.asset_id, COALESCE(a.asset_code, ''), COALESCE(a.name, ''),
			       COALESCE(s.name, ''), COALESCE(c.name, ''),
			       ms.trigger_type, jt.code, jt.name, ms.priority,
			       ms.interval_value, ms.interval_unit, ms.lead_days,
			       ms.anchor_date, ms.next_due_date
			  FROM public.maintenance_schedules ms
			  JOIN public.job_templates jt ON jt.tenant_id = ms.tenant_id AND jt.id = ms.job_template_id
			  LEFT JOIN public.assets a ON a.tenant_id = ms.tenant_id AND a.id = ms.asset_id
			  LEFT JOIN public.sites s ON s.tenant_id = ms.tenant_id AND s.id = ms.site_id
			  LEFT JOIN public.asset_categories c ON c.tenant_id = ms.tenant_id AND c.id = ms.category_id
			 WHERE `+cond+`
			   AND ms.is_active = true
			   AND ms.trigger_type IN ('TIME_FIXED', 'TIME_FLOATING')`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()

		for rows.Next() {
			var (
				id              uuid.UUID
				code, name      string
				targetTypeStr   string
				assetID         *uuid.UUID
				assetCode       string
				assetName       string
				siteName        string
				categoryName    string
				triggerTypeStr  string
				jtCode, jtName  string
				priorityStr     string
				intervalValue   int32
				intervalUnitStr string
				leadDays        int32
				anchorDate      time.Time
				nextDueDate     time.Time
			)
			if err := rows.Scan(
				&id, &code, &name, &targetTypeStr,
				&assetID, &assetCode, &assetName,
				&siteName, &categoryName,
				&triggerTypeStr, &jtCode, &jtName, &priorityStr,
				&intervalValue, &intervalUnitStr, &leadDays,
				&anchorDate, &nextDueDate,
			); err != nil {
				return err
			}

			triggerType := TriggerType(triggerTypeStr)
			nextDue := dateOnly(nextDueDate)
			leadCutoff := today.AddDate(0, 0, int(leadDays))

			addEvent := func(d time.Time, projected bool) {
				isOverdue := d.Before(today)
				isDueSoon := !isOverdue && !d.After(leadCutoff)
				events = append(events, CalendarEvent{
					ScheduleID:      id,
					ScheduleCode:    code,
					ScheduleName:    name,
					TargetType:      TargetType(targetTypeStr),
					AssetID:         assetID,
					AssetCode:       assetCode,
					AssetName:       assetName,
					SiteName:        siteName,
					CategoryName:    categoryName,
					TriggerType:     triggerType,
					JobTemplateCode: jtCode,
					JobTemplateName: jtName,
					Priority:        Priority(priorityStr),
					Date:            d,
					IsOverdue:       isOverdue,
					IsDueSoon:       isDueSoon,
					IsProjected:     projected,
				})
			}

			switch triggerType {
			case TriggerTimeFloating:
				if !nextDue.Before(from) && !nextDue.After(to) {
					addEvent(nextDue, false)
				}
			case TriggerTimeFixed:
				dates := ProjectFixedOccurrences(anchorDate, nextDue, IntervalUnit(intervalUnitStr), intervalValue, from, to)
				for _, d := range dates {
					addEvent(d, !d.Equal(nextDue))
				}
			}
		}
		return rows.Err()
	})
	if err != nil {
		return nil, mapPGError(err, "calendar")
	}

	slices.SortFunc(events, func(a, b CalendarEvent) int {
		if !a.Date.Equal(b.Date) {
			if a.Date.Before(b.Date) {
				return -1
			}
			return 1
		}
		if c := cmp.Compare(a.ScheduleCode, b.ScheduleCode); c != 0 {
			return c
		}
		return cmp.Compare(a.ScheduleID.String(), b.ScheduleID.String())
	})
	return events, nil
}

func loadByIDTx(ctx context.Context, tx db.Tx, id uuid.UUID) (Schedule, error) {
	return scanSchedule(tx.QueryRow(ctx, selectSchedule+` WHERE ms.id = $1`, id))
}

func lockScheduleForWriteTx(
	ctx context.Context,
	tx db.Tx,
	scope authz.Scoped,
	allowCategory bool,
	id uuid.UUID,
) (version int32, code string, err error) {
	args := []any{id}
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	cond := scheduleReadCond(scope, arg)

	var targetTypeStr string
	if err := tx.QueryRow(ctx, `
		SELECT ms.version, ms.code, ms.target_type
		  FROM public.maintenance_schedules ms
		 WHERE ms.id = $1 AND `+cond+`
		   FOR NO KEY UPDATE`, args...,
	).Scan(&version, &code, &targetTypeStr); err != nil {
		if errors.Is(err, db.ErrNoRows) {
			return 0, "", ErrNotFound
		}
		return 0, "", err
	}
	if TargetType(targetTypeStr) == TargetCategory && !allowCategory {
		return 0, "", ErrForbidden
	}
	return version, code, nil
}

func lockActiveJobTemplateTx(ctx context.Context, tx db.Tx, id uuid.UUID) error {
	var isActive bool
	if err := tx.QueryRow(ctx, `
		SELECT is_active
		  FROM public.job_templates
		 WHERE id = $1
		   FOR SHARE`, id).Scan(&isActive); err != nil {
		if errors.Is(err, db.ErrNoRows) {
			return fieldErr("job_template_id", "not_found")
		}
		return err
	}
	if !isActive {
		return fieldErr("job_template_id", "inactive")
	}
	return nil
}

func lockAssetInScopeTx(ctx context.Context, tx db.Tx, scope authz.Scoped, assetID uuid.UUID) (siteID, deptID uuid.UUID, err error) {
	args := []any{assetID}
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	cond := scope.SQL(arg)

	var status string
	if err := tx.QueryRow(ctx, `
		SELECT ms.site_id, ms.department_id, ms.status
		  FROM public.assets ms
		 WHERE ms.id = $1 AND `+cond+`
		   FOR SHARE`, args...).Scan(&siteID, &deptID, &status); err != nil {
		if errors.Is(err, db.ErrNoRows) {
			return uuid.Nil, uuid.Nil, fieldErr("asset_id", "not_found")
		}
		return uuid.Nil, uuid.Nil, err
	}
	if status == "DIHAPUSKAN" || status == "HILANG" {
		return uuid.Nil, uuid.Nil, fieldErr("asset_id", "invalid_status")
	}
	return siteID, deptID, nil
}

func lockAssetMeterTx(ctx context.Context, tx db.Tx, meterID, assetID uuid.UUID) (name, unit, latestValue string, err error) {
	var meterAssetID uuid.UUID
	if err := tx.QueryRow(ctx, `
		SELECT asset_id, name, unit
		  FROM public.asset_meters
		 WHERE id = $1`, meterID).Scan(&meterAssetID, &name, &unit); err != nil {
		if errors.Is(err, db.ErrNoRows) {
			return "", "", "", fieldErr("meter_id", "not_found")
		}
		return "", "", "", err
	}
	if meterAssetID != assetID {
		return "", "", "", fieldErr("meter_id", "wrong_asset")
	}

	if err := tx.QueryRow(ctx, `
		SELECT value::text
		  FROM public.meter_readings
		 WHERE meter_id = $1
		 ORDER BY seq DESC
		 LIMIT 1`, meterID).Scan(&latestValue); err != nil {
		if errors.Is(err, db.ErrNoRows) {
			latestValue = "0.00"
		} else {
			return "", "", "", err
		}
	}
	return name, unit, latestValue, nil
}

func lockActiveCategoryTx(ctx context.Context, tx db.Tx, id uuid.UUID) error {
	var isActive bool
	if err := tx.QueryRow(ctx, `
		SELECT is_active
		  FROM public.asset_categories
		 WHERE id = $1
		   FOR SHARE`, id).Scan(&isActive); err != nil {
		if errors.Is(err, db.ErrNoRows) {
			return fieldErr("category_id", "not_found")
		}
		return err
	}
	if !isActive {
		return fieldErr("category_id", "inactive")
	}
	return nil
}

func lockActiveEmployeeTx(ctx context.Context, tx db.Tx, id uuid.UUID) error {
	var isActive bool
	if err := tx.QueryRow(ctx, `
		SELECT is_active
		  FROM public.employees
		 WHERE id = $1
		   FOR SHARE`, id).Scan(&isActive); err != nil {
		if errors.Is(err, db.ErrNoRows) {
			return fieldErr("assigned_employee_id", "not_found")
		}
		return err
	}
	if !isActive {
		return fieldErr("assigned_employee_id", "inactive")
	}
	return nil
}

func lockActiveVendorTx(ctx context.Context, tx db.Tx, id uuid.UUID) error {
	var isActive bool
	if err := tx.QueryRow(ctx, `
		SELECT is_active
		  FROM public.vendors
		 WHERE id = $1
		   FOR SHARE`, id).Scan(&isActive); err != nil {
		if errors.Is(err, db.ErrNoRows) {
			return fieldErr("vendor_id", "not_found")
		}
		return err
	}
	if !isActive {
		return fieldErr("vendor_id", "inactive")
	}
	return nil
}

func addDecimal(a, b string) (string, error) {
	ra, ok := new(big.Rat).SetString(strings.TrimSpace(a))
	if !ok {
		return "", fmt.Errorf("invalid decimal %q", a)
	}
	rb, ok := new(big.Rat).SetString(strings.TrimSpace(b))
	if !ok {
		return "", fmt.Errorf("invalid decimal %q", b)
	}
	return new(big.Rat).Add(ra, rb).FloatString(2), nil
}
