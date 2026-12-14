package workorders

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/attachments"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/audit"
)

// TaskResult returns an updated checklist task and the new parent work order version.
type TaskResult struct {
	Task      Task
	WOVersion int32
}

// RecordActualPartInput records actual part usage on an existing or unplanned work order part line.
type RecordActualPartInput struct {
	PartID           *uuid.UUID
	PartName         string
	PartCode         string
	StockItemID      *uuid.UUID
	AssetComponentID *uuid.UUID
	ActualQty        string
	Unit             string
	UnitCost         string
	ComponentAction  ComponentAction
	Notes            string
}

// Validate normalizes and validates RecordActualPartInput.
func (in *RecordActualPartInput) Validate() error {
	fields := map[string]string{}

	if in.PartID != nil && *in.PartID == uuid.Nil {
		fields["part_id"] = "invalid"
	}

	in.PartName = strings.TrimSpace(in.PartName)
	if in.PartID == nil {
		switch {
		case in.PartName == "":
			fields["part_name"] = "required"
		case !isValidText(in.PartName, false):
			fields["part_name"] = "invalid_characters"
		case utf8.RuneCountInString(in.PartName) > maxTitleRunes:
			fields["part_name"] = "too_long"
		}
	} else if in.PartName != "" {
		switch {
		case !isValidText(in.PartName, false):
			fields["part_name"] = "invalid_characters"
		case utf8.RuneCountInString(in.PartName) > maxTitleRunes:
			fields["part_name"] = "too_long"
		}
	}

	in.PartCode = strings.TrimSpace(in.PartCode)
	if in.PartCode != "" {
		switch {
		case !isValidText(in.PartCode, false):
			fields["part_code"] = "invalid_characters"
		case utf8.RuneCountInString(in.PartCode) > maxPartCodeRunes:
			fields["part_code"] = "too_long"
		}
	}

	if in.StockItemID != nil && *in.StockItemID == uuid.Nil {
		fields["stock_item_id"] = "invalid"
	}
	if in.AssetComponentID != nil && *in.AssetComponentID == uuid.Nil {
		fields["asset_component_id"] = "invalid"
	}

	if in.PartID == nil {
		if _, normQty, ok := parseQty(in.ActualQty); !ok {
			fields["actual_qty"] = "invalid"
		} else {
			in.ActualQty = normQty
		}
	} else {
		if _, normQty, ok := parseNonNegativeQty(in.ActualQty); !ok {
			fields["actual_qty"] = "invalid"
		} else {
			in.ActualQty = normQty
		}
	}

	in.Unit = strings.TrimSpace(in.Unit)
	if in.Unit == "" {
		if in.PartID == nil {
			in.Unit = "pcs"
		}
	} else if !isValidText(in.Unit, false) {
		fields["unit"] = "invalid_characters"
	} else if utf8.RuneCountInString(in.Unit) > maxUnitRunes {
		fields["unit"] = "too_long"
	}

	costStr := strings.TrimSpace(in.UnitCost)
	if costStr == "" {
		if in.PartID == nil {
			in.UnitCost = "0.00"
		}
	} else if _, normCost, ok := parseMoney(costStr); !ok {
		fields["unit_cost"] = "invalid"
	} else {
		in.UnitCost = normCost
	}

	if in.ComponentAction != "" && !in.ComponentAction.Valid() {
		fields["component_action"] = "invalid"
	}
	if in.PartID == nil && in.ComponentAction != "" && in.AssetComponentID == nil {
		fields["asset_component_id"] = "required"
	}

	in.Notes = strings.TrimSpace(in.Notes)
	if in.Notes != "" {
		switch {
		case !isValidText(in.Notes, true):
			fields["notes"] = "invalid_characters"
		case utf8.RuneCountInString(in.Notes) > maxNotesRunes:
			fields["notes"] = "too_long"
		}
	}

	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	return nil
}

// PartResult returns an updated or created part line and the new parent work order version.
type PartResult struct {
	Part      Part
	WOVersion int32
}

// RecordActualLaborInput records manual actual labor minutes on an existing or new labor line.
type RecordActualLaborInput struct {
	LaborID       *uuid.UUID
	EmployeeID    *uuid.UUID
	RoleLabel     string
	ActualMinutes int32
	HourlyRate    string
	Notes         string
}

// Validate normalizes and validates RecordActualLaborInput.
func (in *RecordActualLaborInput) Validate() error {
	fields := map[string]string{}

	if in.LaborID != nil && *in.LaborID == uuid.Nil {
		fields["labor_id"] = "invalid"
	}
	if in.EmployeeID != nil && *in.EmployeeID == uuid.Nil {
		fields["employee_id"] = "invalid"
	}

	in.RoleLabel = strings.TrimSpace(in.RoleLabel)
	if in.RoleLabel != "" {
		switch {
		case !isValidText(in.RoleLabel, false):
			fields["role_label"] = "invalid_characters"
		case utf8.RuneCountInString(in.RoleLabel) > maxRoleLabelRunes:
			fields["role_label"] = "too_long"
		}
	}

	switch {
	case in.ActualMinutes < 0:
		fields["actual_minutes"] = "invalid"
	case in.ActualMinutes > MaxEstimatedDuration:
		fields["actual_minutes"] = "out_of_range"
	}

	rateStr := strings.TrimSpace(in.HourlyRate)
	if rateStr == "" {
		if in.LaborID == nil {
			in.HourlyRate = "0.00"
		}
	} else if _, normRate, ok := parseMoney(rateStr); !ok {
		fields["hourly_rate"] = "invalid"
	} else {
		in.HourlyRate = normRate
	}

	in.Notes = strings.TrimSpace(in.Notes)
	if in.Notes != "" {
		switch {
		case !isValidText(in.Notes, true):
			fields["notes"] = "invalid_characters"
		case utf8.RuneCountInString(in.Notes) > maxNotesRunes:
			fields["notes"] = "too_long"
		}
	}

	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	return nil
}

// LaborResult returns an updated or created labor line and the new parent work order version.
type LaborResult struct {
	Labor     Labor
	WOVersion int32
}

// LaborTimerInput starts or pauses a labor execution timer on a work order.
type LaborTimerInput struct {
	Action     TimerAction
	LaborID    *uuid.UUID
	EmployeeID *uuid.UUID
}

// Validate validates LaborTimerInput.
func (in *LaborTimerInput) Validate() error {
	fields := map[string]string{}
	if !in.Action.Valid() {
		fields["action"] = "invalid"
	}
	if in.LaborID != nil && *in.LaborID == uuid.Nil {
		fields["labor_id"] = "invalid"
	}
	if in.EmployeeID != nil && *in.EmployeeID == uuid.Nil {
		fields["employee_id"] = "invalid"
	}
	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	return nil
}

// PhotoResult returns a verified photo and the parent work order version.
type PhotoResult struct {
	Photo     Photo
	WOVersion int32
}

// CreatePhotoInput holds metadata for reserving a PENDING work order evidence photo.
type CreatePhotoInput struct {
	Phase       PhotoPhase
	FileName    string
	ContentType string
	SizeBytes   int64
}

// Validate normalizes and validates CreatePhotoInput.
func (in *CreatePhotoInput) Validate() error {
	fields := map[string]string{}
	if !in.Phase.Valid() {
		fields["phase"] = "invalid"
	}

	in.FileName = attachments.SanitizeFileName(in.FileName)
	if in.FileName == "" {
		fields["file_name"] = "required"
	}

	in.ContentType = strings.TrimSpace(in.ContentType)
	exts, allowedCT := allowedPhotoContentTypes[in.ContentType]
	if !allowedCT {
		fields["content_type"] = "not_allowed"
	} else if in.FileName != "" {
		ext := strings.ToLower(path.Ext(in.FileName))
		if !slices.Contains(exts, ext) {
			fields["file_name"] = "extension_mismatch"
		}
	}

	switch {
	case in.SizeBytes <= 0:
		fields["size_bytes"] = "invalid"
	case in.SizeBytes > MaxPhotoBytes:
		fields["size_bytes"] = "too_large"
	}

	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	return nil
}

// UpdateExecutionInput updates failure classification, post-work asset condition, and completion notes.
type UpdateExecutionInput struct {
	Version             int32
	FailureSymptomID    *uuid.UUID
	FailureCauseID      *uuid.UUID
	FailureActionID     *uuid.UUID
	PostWorkConditionID *uuid.UUID
	CompletionNotes     string
}

// Validate normalizes and validates UpdateExecutionInput.
func (in *UpdateExecutionInput) Validate() error {
	fields := map[string]string{}
	if in.Version < 1 {
		fields["version"] = "invalid"
	}
	if in.FailureSymptomID != nil && *in.FailureSymptomID == uuid.Nil {
		fields["failure_symptom_id"] = "invalid"
	}
	if in.FailureCauseID != nil && *in.FailureCauseID == uuid.Nil {
		fields["failure_cause_id"] = "invalid"
	}
	if in.FailureActionID != nil && *in.FailureActionID == uuid.Nil {
		fields["failure_action_id"] = "invalid"
	}
	if in.PostWorkConditionID != nil && *in.PostWorkConditionID == uuid.Nil {
		fields["post_work_condition_id"] = "invalid"
	}

	in.CompletionNotes = strings.TrimSpace(in.CompletionNotes)
	if in.CompletionNotes != "" {
		switch {
		case !isValidText(in.CompletionNotes, true):
			fields["completion_notes"] = "invalid_characters"
		case utf8.RuneCountInString(in.CompletionNotes) > maxCompletionNotesRunes:
			fields["completion_notes"] = "too_long"
		}
	}

	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	if in.FailureCauseID != nil && in.FailureSymptomID == nil {
		return ErrInvalidFailureHierarchy
	}
	if in.FailureActionID != nil && in.FailureCauseID == nil {
		return ErrInvalidFailureHierarchy
	}
	return nil
}

func scanPhoto(row interface{ Scan(...any) error }) (Photo, error) {
	var (
		p      Photo
		phase  string
		status string
	)
	err := row.Scan(
		&p.ID, &p.WorkOrderID, &phase, &p.FileName, &p.ContentType,
		&p.SizeBytes, &status, &p.UploadedBy, &p.CreatedAt,
	)
	if err != nil {
		return Photo{}, err
	}
	p.Phase = PhotoPhase(phase)
	p.Status = PhotoStatus(status)
	return p, nil
}

func scanPart(row interface{ Scan(...any) error }) (Part, error) {
	var p Part
	err := row.Scan(
		&p.ID, &p.WorkOrderID, &p.PartName, &p.PartCode, &p.StockItemID, &p.AssetComponentID,
		&p.PlannedQty, &p.ActualQty, &p.Unit, &p.UnitCost,
		&p.ComponentAction, &p.ComponentEventRecorded, &p.Notes, &p.CreatedAt, &p.UpdatedAt,
	)
	return p, err
}

func loadLaborByIDTx(ctx context.Context, tx db.Tx, laborID uuid.UUID) (Labor, error) {
	var l Labor
	err := tx.QueryRow(ctx, `
		SELECT l.id, l.work_order_id, l.employee_id, COALESCE(e.name, ''), l.role_label,
		       l.planned_minutes, l.actual_minutes, l.timer_started_at, l.hourly_rate::text,
		       l.notes, l.created_at, l.updated_at
		  FROM public.wo_labor l
		  LEFT JOIN public.employees e ON e.id = l.employee_id
		 WHERE l.id = $1`, laborID).Scan(
		&l.ID, &l.WorkOrderID, &l.EmployeeID, &l.EmployeeName, &l.RoleLabel,
		&l.PlannedMinutes, &l.ActualMinutes, &l.TimerStartedAt, &l.HourlyRate,
		&l.Notes, &l.CreatedAt, &l.UpdatedAt,
	)
	return l, err
}

func bumpWorkOrderVersionTx(ctx context.Context, tx db.Tx, woID uuid.UUID) (int32, error) {
	var version int32
	err := tx.QueryRow(ctx, `
		UPDATE public.work_orders
		   SET version = version + 1,
		       updated_at = now()
		 WHERE id = $1
		RETURNING version`, woID).Scan(&version)
	return version, err
}

func insertAssetEventTx(ctx context.Context, tx db.Tx, assetID, actor uuid.UUID, eventType string, data map[string]any) error {
	if data == nil {
		data = map[string]any{}
	}
	payload, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO public.asset_events (asset_id, type, actor_user_id, data)
		VALUES ($1, $2, $3, $4)`,
		assetID, eventType, actor, string(payload))
	return err
}

// ToggleTask marks a checklist task completed or incomplete on an in-progress work order.
func (s *Store) ToggleTask(ctx context.Context, scope authz.Scoped, actor, woID, taskID uuid.UUID, completed bool) (TaskResult, error) {
	if actor == uuid.Nil {
		return TaskResult{}, fieldErr("actor", "required")
	}

	var res TaskResult
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		locked, err := lockWorkOrderForUpdateTx(ctx, tx, scope, woID)
		if err != nil {
			return err
		}
		if locked.status != StatusDikerjakan {
			return ErrInvalidStatus
		}

		var task Task
		if completed {
			err = tx.QueryRow(ctx, `
				UPDATE public.wo_tasks
				   SET is_completed = true,
				       completed_by = $3,
				       completed_at = now(),
				       updated_at = now()
				 WHERE id = $1 AND work_order_id = $2
				RETURNING id, work_order_id, seq, title, description, is_completed,
				          completed_by, completed_at, created_at, updated_at`,
				taskID, woID, actor,
			).Scan(
				&task.ID, &task.WorkOrderID, &task.Seq, &task.Title, &task.Description,
				&task.IsCompleted, &task.CompletedBy, &task.CompletedAt, &task.CreatedAt, &task.UpdatedAt,
			)
		} else {
			err = tx.QueryRow(ctx, `
				UPDATE public.wo_tasks
				   SET is_completed = false,
				       completed_by = NULL,
				       completed_at = NULL,
				       updated_at = now()
				 WHERE id = $1 AND work_order_id = $2
				RETURNING id, work_order_id, seq, title, description, is_completed,
				          completed_by, completed_at, created_at, updated_at`,
				taskID, woID,
			).Scan(
				&task.ID, &task.WorkOrderID, &task.Seq, &task.Title, &task.Description,
				&task.IsCompleted, &task.CompletedBy, &task.CompletedAt, &task.CreatedAt, &task.UpdatedAt,
			)
		}
		if err != nil {
			if errors.Is(err, db.ErrNoRows) {
				return ErrTaskNotFound
			}
			return err
		}

		newVer, err := bumpWorkOrderVersionTx(ctx, tx, woID)
		if err != nil {
			return err
		}

		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "work_order.task_toggled",
			EntityType: "work_order",
			EntityID:   woID,
			Data: map[string]any{
				"wo_no":        locked.woNo,
				"task_id":      task.ID.String(),
				"is_completed": completed,
			},
		}); err != nil {
			return err
		}

		res = TaskResult{Task: task, WOVersion: newVer}
		return nil
	})
	if err != nil {
		return TaskResult{}, mapPGError(err, "toggle_task")
	}
	return res, nil
}

// RecordActualPart updates an existing part line or inserts an unplanned part line during execution.
// When AssetComponentID and ComponentAction (INSTALL/REMOVE) are set, it updates the component's
// parent_asset_id and records INSTALLED/REMOVED events on both component and parent assets.
func (s *Store) RecordActualPart(ctx context.Context, scope authz.Scoped, actor, woID uuid.UUID, in RecordActualPartInput) (PartResult, error) {
	if actor == uuid.Nil {
		return PartResult{}, fieldErr("actor", "required")
	}
	if err := in.Validate(); err != nil {
		return PartResult{}, err
	}

	var res PartResult
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		// Acquire tenant asset tree lock BEFORE locking work_orders/assets to maintain canonical lock order.
		if in.ComponentAction != "" {
			if _, err := tx.Exec(ctx, `SELECT public.assets_lock_for_change(public.current_tenant_id())`); err != nil {
				return err
			}
		}

		locked, err := lockWorkOrderForUpdateTx(ctx, tx, scope, woID)
		if err != nil {
			return err
		}
		if locked.status != StatusDikerjakan {
			return ErrInvalidStatus
		}

		var (
			existing        Part
			effectiveCompID *uuid.UUID
			effectiveAction *string
			alreadyRecorded bool
		)

		if in.PartID != nil {
			existing, err = scanPart(tx.QueryRow(ctx, `
				SELECT id, work_order_id, part_name, part_code, stock_item_id, asset_component_id,
				       planned_qty::text, actual_qty::text, unit, unit_cost::text,
				       component_action, component_event_recorded, notes, created_at, updated_at
				  FROM public.wo_parts
				 WHERE id = $1 AND work_order_id = $2
				   FOR UPDATE`, *in.PartID, woID))
			if err != nil {
				if errors.Is(err, db.ErrNoRows) {
					return ErrPartNotFound
				}
				return err
			}
			effectiveCompID = existing.AssetComponentID
			if in.AssetComponentID != nil {
				effectiveCompID = in.AssetComponentID
			}
			effectiveAction = existing.ComponentAction
			if in.ComponentAction != "" {
				act := string(in.ComponentAction)
				effectiveAction = &act
			}
			alreadyRecorded = existing.ComponentEventRecorded
			if alreadyRecorded {
				if (in.AssetComponentID != nil && !uuidPtrEqual(in.AssetComponentID, existing.AssetComponentID)) ||
					(in.ComponentAction != "" && (existing.ComponentAction == nil || string(in.ComponentAction) != *existing.ComponentAction)) {
					return fieldErr("component_action", "already_recorded")
				}
			}
		} else {
			effectiveCompID = in.AssetComponentID
			if in.ComponentAction != "" {
				act := string(in.ComponentAction)
				effectiveAction = &act
			}
		}

		if effectiveAction != nil && effectiveCompID == nil {
			return fieldErr("asset_component_id", "required")
		}

		recordComponentEvent := effectiveCompID != nil && in.ComponentAction != "" && !alreadyRecorded
		var (
			compCode   string
			parentCode string
		)
		if effectiveCompID != nil && (in.PartID == nil || in.AssetComponentID != nil || recordComponentEvent) {
			var (
				compCompanyID uuid.UUID
				compSiteID    uuid.UUID
				compStatus    string
				compParentID  *uuid.UUID
			)
			err := tx.QueryRow(ctx, `
				SELECT company_id, site_id, status, asset_code, parent_asset_id
				  FROM public.assets
				 WHERE id = $1
				   FOR UPDATE`, *effectiveCompID).Scan(&compCompanyID, &compSiteID, &compStatus, &compCode, &compParentID)
			if err != nil {
				if errors.Is(err, db.ErrNoRows) {
					return fieldErr("asset_component_id", "not_found")
				}
				return err
			}
			if compCompanyID != locked.companyID {
				return fieldErr("asset_component_id", "not_found")
			}
			if compSiteID != locked.siteID {
				return fieldErr("asset_component_id", "different_site")
			}
			if compStatus == "DIHAPUSKAN" {
				return fieldErr("asset_component_id", "invalid")
			}
			if recordComponentEvent {
				if *effectiveCompID == locked.assetID {
					return fieldErr("asset_component_id", "cycle")
				}
				switch in.ComponentAction {
				case ComponentActionInstall:
					if compParentID != nil {
						return fieldErr("asset_component_id", "already_installed")
					}
				case ComponentActionRemove:
					if compParentID == nil || *compParentID != locked.assetID {
						return fieldErr("asset_component_id", "not_installed")
					}
				}
				if err := tx.QueryRow(ctx, `SELECT asset_code FROM public.assets WHERE id = $1 FOR SHARE`, locked.assetID).Scan(&parentCode); err != nil {
					return err
				}
			}
		}

		eventRecorded := alreadyRecorded
		if recordComponentEvent {
			switch in.ComponentAction {
			case ComponentActionInstall:
				if _, err := tx.Exec(ctx, `
					UPDATE public.assets
					   SET parent_asset_id = $2,
					       version = version + 1,
					       updated_at = now()
					 WHERE id = $1`, *effectiveCompID, locked.assetID); err != nil {
					return err
				}
				if err := insertAssetEventTx(ctx, tx, *effectiveCompID, actor, "INSTALLED", map[string]any{
					"role":            "component",
					"parent_asset_id": locked.assetID.String(),
					"parent_code":     parentCode,
					"work_order_id":   woID.String(),
				}); err != nil {
					return err
				}
				if err := insertAssetEventTx(ctx, tx, locked.assetID, actor, "INSTALLED", map[string]any{
					"role":               "parent",
					"component_asset_id": effectiveCompID.String(),
					"component_code":     compCode,
					"work_order_id":      woID.String(),
				}); err != nil {
					return err
				}
				eventRecorded = true

			case ComponentActionRemove:
				if _, err := tx.Exec(ctx, `
					UPDATE public.assets
					   SET parent_asset_id = NULL,
					       version = version + 1,
					       updated_at = now()
					 WHERE id = $1`, *effectiveCompID); err != nil {
					return err
				}
				if err := insertAssetEventTx(ctx, tx, *effectiveCompID, actor, "REMOVED", map[string]any{
					"role":            "component",
					"parent_asset_id": locked.assetID.String(),
					"parent_code":     parentCode,
					"work_order_id":   woID.String(),
				}); err != nil {
					return err
				}
				if err := insertAssetEventTx(ctx, tx, locked.assetID, actor, "REMOVED", map[string]any{
					"role":               "parent",
					"component_asset_id": effectiveCompID.String(),
					"component_code":     compCode,
					"work_order_id":      woID.String(),
				}); err != nil {
					return err
				}
				eventRecorded = true
			}
		}

		var part Part
		if in.PartID != nil {
			partName := existing.PartName
			if in.PartName != "" {
				partName = in.PartName
			}
			partCode := existing.PartCode
			if in.PartCode != "" {
				partCode = in.PartCode
			}
			stockID := existing.StockItemID
			if in.StockItemID != nil {
				stockID = in.StockItemID
			}
			unit := existing.Unit
			if in.Unit != "" {
				unit = in.Unit
			}
			unitCost := existing.UnitCost
			if in.UnitCost != "" {
				unitCost = in.UnitCost
			}
			notes := existing.Notes
			if in.Notes != "" {
				notes = in.Notes
			}

			part, err = scanPart(tx.QueryRow(ctx, `
				UPDATE public.wo_parts
				   SET part_name = $3,
				       part_code = $4,
				       stock_item_id = $5,
				       asset_component_id = $6,
				       actual_qty = $7::numeric,
				       unit = $8,
				       unit_cost = $9::numeric,
				       component_action = $10,
				       component_event_recorded = $11,
				       notes = $12,
				       updated_at = now()
				 WHERE id = $1 AND work_order_id = $2
				RETURNING id, work_order_id, part_name, part_code, stock_item_id, asset_component_id,
				          planned_qty::text, actual_qty::text, unit, unit_cost::text,
				          component_action, component_event_recorded, notes, created_at, updated_at`,
				*in.PartID, woID, partName, partCode, stockID, effectiveCompID,
				in.ActualQty, unit, unitCost, effectiveAction, eventRecorded, notes,
			))
			if err != nil {
				return err
			}
		} else {
			part, err = scanPart(tx.QueryRow(ctx, `
				INSERT INTO public.wo_parts (
					work_order_id, part_name, part_code, stock_item_id, asset_component_id,
					planned_qty, actual_qty, unit, unit_cost,
					component_action, component_event_recorded, notes
				) VALUES (
					$1, $2, $3, $4, $5,
					$6::numeric, $6::numeric, $7, $8::numeric,
					$9, $10, $11
				)
				RETURNING id, work_order_id, part_name, part_code, stock_item_id, asset_component_id,
				          planned_qty::text, actual_qty::text, unit, unit_cost::text,
				          component_action, component_event_recorded, notes, created_at, updated_at`,
				woID, in.PartName, in.PartCode, in.StockItemID, effectiveCompID,
				in.ActualQty, in.Unit, in.UnitCost,
				effectiveAction, eventRecorded, in.Notes,
			))
			if err != nil {
				return err
			}
		}

		newVer, err := bumpWorkOrderVersionTx(ctx, tx, woID)
		if err != nil {
			return err
		}

		auditData := map[string]any{
			"wo_no":      locked.woNo,
			"part_id":    part.ID.String(),
			"actual_qty": part.ActualQty,
		}
		if effectiveAction != nil {
			auditData["component_action"] = *effectiveAction
		}
		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "work_order.part_recorded",
			EntityType: "work_order",
			EntityID:   woID,
			Data:       auditData,
		}); err != nil {
			return err
		}

		res = PartResult{Part: part, WOVersion: newVer}
		return nil
	})
	if err != nil {
		return PartResult{}, mapPGError(err, "record_actual_part")
	}
	return res, nil
}

func validateEmployeeActiveInCompanyTx(ctx context.Context, tx db.Tx, companyID, empID uuid.UUID) error {
	var (
		active       bool
		empCompanyID uuid.UUID
	)
	err := tx.QueryRow(ctx, `
		SELECT is_active, company_id
		  FROM public.employees
		 WHERE id = $1
		   FOR SHARE`, empID).Scan(&active, &empCompanyID)
	switch {
	case errors.Is(err, db.ErrNoRows):
		return fieldErr("employee_id", "not_found")
	case err != nil:
		return err
	case empCompanyID != companyID:
		return fieldErr("employee_id", "not_found")
	case !active:
		return ErrEmployeeInactive
	}
	return nil
}

// RecordActualLabor updates an existing labor entry or creates a new actual labor row during execution.
func (s *Store) RecordActualLabor(ctx context.Context, scope authz.Scoped, actor, woID uuid.UUID, in RecordActualLaborInput) (LaborResult, error) {
	if actor == uuid.Nil {
		return LaborResult{}, fieldErr("actor", "required")
	}
	if err := in.Validate(); err != nil {
		return LaborResult{}, err
	}

	var res LaborResult
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		locked, err := lockWorkOrderForUpdateTx(ctx, tx, scope, woID)
		if err != nil {
			return err
		}
		if locked.status != StatusDikerjakan {
			return ErrInvalidStatus
		}

		if in.EmployeeID != nil {
			if err := validateEmployeeActiveInCompanyTx(ctx, tx, locked.companyID, *in.EmployeeID); err != nil {
				return err
			}
		}

		var laborID uuid.UUID
		if in.LaborID != nil {
			var (
				curEmpID      *uuid.UUID
				curRoleLabel  string
				curHourlyRate string
				curNotes      string
			)
			err := tx.QueryRow(ctx, `
				SELECT employee_id, role_label, hourly_rate::text, notes
				  FROM public.wo_labor
				 WHERE id = $1 AND work_order_id = $2
				   FOR UPDATE`, *in.LaborID, woID).Scan(&curEmpID, &curRoleLabel, &curHourlyRate, &curNotes)
			if err != nil {
				if errors.Is(err, db.ErrNoRows) {
					return ErrLaborNotFound
				}
				return err
			}

			empID := curEmpID
			if in.EmployeeID != nil {
				empID = in.EmployeeID
			}
			roleLabel := curRoleLabel
			if in.RoleLabel != "" {
				roleLabel = in.RoleLabel
			}
			hourlyRate := curHourlyRate
			if in.HourlyRate != "" {
				hourlyRate = in.HourlyRate
			}
			notes := curNotes
			if in.Notes != "" {
				notes = in.Notes
			}

			if _, err := tx.Exec(ctx, `
				UPDATE public.wo_labor
				   SET employee_id = $3,
				       role_label = $4,
				       actual_minutes = $5,
				       hourly_rate = $6::numeric,
				       notes = $7,
				       updated_at = now()
				 WHERE id = $1 AND work_order_id = $2`,
				*in.LaborID, woID, empID, roleLabel, in.ActualMinutes, hourlyRate, notes,
			); err != nil {
				return err
			}
			laborID = *in.LaborID
		} else {
			if err := tx.QueryRow(ctx, `
				INSERT INTO public.wo_labor (
					work_order_id, employee_id, role_label, planned_minutes, actual_minutes, hourly_rate, notes
				) VALUES ($1, $2, $3, 0, $4, $5::numeric, $6)
				RETURNING id`,
				woID, in.EmployeeID, in.RoleLabel, in.ActualMinutes, in.HourlyRate, in.Notes,
			).Scan(&laborID); err != nil {
				return err
			}
		}

		newVer, err := bumpWorkOrderVersionTx(ctx, tx, woID)
		if err != nil {
			return err
		}

		labor, err := loadLaborByIDTx(ctx, tx, laborID)
		if err != nil {
			return err
		}

		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "work_order.labor_recorded",
			EntityType: "work_order",
			EntityID:   woID,
			Data: map[string]any{
				"wo_no":          locked.woNo,
				"labor_id":       labor.ID.String(),
				"actual_minutes": labor.ActualMinutes,
			},
		}); err != nil {
			return err
		}

		res = LaborResult{Labor: labor, WOVersion: newVer}
		return nil
	})
	if err != nil {
		return LaborResult{}, mapPGError(err, "record_actual_labor")
	}
	return res, nil
}

// ControlLaborTimer starts or pauses the execution timer on a work order labor row.
func (s *Store) ControlLaborTimer(ctx context.Context, scope authz.Scoped, actor, woID uuid.UUID, in LaborTimerInput) (LaborResult, error) {
	if actor == uuid.Nil {
		return LaborResult{}, fieldErr("actor", "required")
	}
	if err := in.Validate(); err != nil {
		return LaborResult{}, err
	}

	var res LaborResult
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		locked, err := lockWorkOrderForUpdateTx(ctx, tx, scope, woID)
		if err != nil {
			return err
		}
		if locked.status != StatusDikerjakan {
			return ErrInvalidStatus
		}

		empID := in.EmployeeID
		if in.LaborID == nil && empID == nil {
			var linkedEmpID *uuid.UUID
			if err := tx.QueryRow(ctx, `SELECT employee_id FROM public.users WHERE id = $1`, actor).Scan(&linkedEmpID); err != nil && !errors.Is(err, db.ErrNoRows) {
				return err
			}
			empID = linkedEmpID
		}

		var (
			laborID        uuid.UUID
			actualMinutes  int32
			timerStartedAt *time.Time
		)

		switch in.Action {
		case TimerActionStart:
			var found bool
			if in.LaborID != nil {
				err = tx.QueryRow(ctx, `
					SELECT id, actual_minutes, timer_started_at
					  FROM public.wo_labor
					 WHERE id = $1 AND work_order_id = $2
					   FOR UPDATE`, *in.LaborID, woID).Scan(&laborID, &actualMinutes, &timerStartedAt)
				if errors.Is(err, db.ErrNoRows) {
					return ErrLaborNotFound
				}
				if err != nil {
					return err
				}
				found = true
			} else if empID != nil {
				err = tx.QueryRow(ctx, `
					SELECT id, actual_minutes, timer_started_at
					  FROM public.wo_labor
					 WHERE work_order_id = $1 AND employee_id = $2
					 ORDER BY created_at ASC, id ASC
					 LIMIT 1
					   FOR UPDATE`, woID, *empID).Scan(&laborID, &actualMinutes, &timerStartedAt)
				if err != nil && !errors.Is(err, db.ErrNoRows) {
					return err
				}
				found = err == nil
			} else {
				err = tx.QueryRow(ctx, `
					SELECT id, actual_minutes, timer_started_at
					  FROM public.wo_labor
					 WHERE work_order_id = $1 AND employee_id IS NULL
					 ORDER BY created_at ASC, id ASC
					 LIMIT 1
					   FOR UPDATE`, woID).Scan(&laborID, &actualMinutes, &timerStartedAt)
				if err != nil && !errors.Is(err, db.ErrNoRows) {
					return err
				}
				found = err == nil
			}

			if found {
				if timerStartedAt != nil {
					return ErrTimerAlreadyRunning
				}
				if _, err := tx.Exec(ctx, `
					UPDATE public.wo_labor
					   SET timer_started_at = now(),
					       updated_at = now()
					 WHERE id = $1`, laborID); err != nil {
					return err
				}
			} else {
				if empID != nil {
					if err := validateEmployeeActiveInCompanyTx(ctx, tx, locked.companyID, *empID); err != nil {
						return err
					}
				}
				if err := tx.QueryRow(ctx, `
					INSERT INTO public.wo_labor (
						work_order_id, employee_id, planned_minutes, actual_minutes, timer_started_at
					) VALUES ($1, $2, 0, 0, now())
					RETURNING id`, woID, empID).Scan(&laborID); err != nil {
					return err
				}
			}

		case TimerActionPause:
			if in.LaborID != nil {
				err = tx.QueryRow(ctx, `
					SELECT id, actual_minutes, timer_started_at
					  FROM public.wo_labor
					 WHERE id = $1 AND work_order_id = $2
					   FOR UPDATE`, *in.LaborID, woID).Scan(&laborID, &actualMinutes, &timerStartedAt)
				if errors.Is(err, db.ErrNoRows) {
					return ErrLaborNotFound
				}
				if err != nil {
					return err
				}
			} else if empID != nil {
				err = tx.QueryRow(ctx, `
					SELECT id, actual_minutes, timer_started_at
					  FROM public.wo_labor
					 WHERE work_order_id = $1 AND employee_id = $2
					 ORDER BY (timer_started_at IS NOT NULL) DESC, created_at ASC, id ASC
					 LIMIT 1
					   FOR UPDATE`, woID, *empID).Scan(&laborID, &actualMinutes, &timerStartedAt)
				if errors.Is(err, db.ErrNoRows) {
					return ErrTimerNotRunning
				}
				if err != nil {
					return err
				}
			} else {
				err = tx.QueryRow(ctx, `
					SELECT id, actual_minutes, timer_started_at
					  FROM public.wo_labor
					 WHERE work_order_id = $1 AND timer_started_at IS NOT NULL
					 ORDER BY created_at ASC, id ASC
					 LIMIT 1
					   FOR UPDATE`, woID).Scan(&laborID, &actualMinutes, &timerStartedAt)
				if errors.Is(err, db.ErrNoRows) {
					return ErrTimerNotRunning
				}
				if err != nil {
					return err
				}
			}

			if timerStartedAt == nil {
				return ErrTimerNotRunning
			}
			elapsed := int64(math.Round(time.Since(*timerStartedAt).Minutes()))
			if elapsed < 1 {
				elapsed = 1
			}
			nextActual := int64(actualMinutes) + elapsed
			if nextActual > MaxEstimatedDuration {
				nextActual = MaxEstimatedDuration
			}

			if _, err := tx.Exec(ctx, `
				UPDATE public.wo_labor
				   SET actual_minutes = $2,
				       timer_started_at = NULL,
				       updated_at = now()
				 WHERE id = $1`, laborID, int32(nextActual)); err != nil { //nolint:gosec // bounded by MaxEstimatedDuration (525600)
				return err
			}
		}

		newVer, err := bumpWorkOrderVersionTx(ctx, tx, woID)
		if err != nil {
			return err
		}

		labor, err := loadLaborByIDTx(ctx, tx, laborID)
		if err != nil {
			return err
		}

		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "work_order.labor_timer",
			EntityType: "work_order",
			EntityID:   woID,
			Data: map[string]any{
				"wo_no":        locked.woNo,
				"labor_id":     labor.ID.String(),
				"timer_action": string(in.Action),
			},
		}); err != nil {
			return err
		}

		res = LaborResult{Labor: labor, WOVersion: newVer}
		return nil
	})
	if err != nil {
		return LaborResult{}, mapPGError(err, "control_labor_timer")
	}
	return res, nil
}

// CreatePendingPhoto reserves a PENDING BEFORE/AFTER photo slot on an in-progress work order.
func (s *Store) CreatePendingPhoto(ctx context.Context, scope authz.Scoped, actor, woID uuid.UUID, in CreatePhotoInput) (Photo, error) {
	if actor == uuid.Nil {
		return Photo{}, fieldErr("actor", "required")
	}
	if err := in.Validate(); err != nil {
		return Photo{}, err
	}

	var out Photo
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		locked, err := lockWorkOrderForUpdateTx(ctx, tx, scope, woID)
		if err != nil {
			return err
		}
		if locked.status != StatusDikerjakan {
			return ErrInvalidStatus
		}

		var count int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM public.wo_photos WHERE work_order_id = $1`, woID).Scan(&count); err != nil {
			return err
		}
		if count >= MaxPhotosPerWO {
			return ErrPhotoLimit
		}

		out, err = scanPhoto(tx.QueryRow(ctx, `
			INSERT INTO public.wo_photos (
				work_order_id, phase, file_name, content_type, size_bytes, status, uploaded_by
			) VALUES ($1, $2, $3, $4, $5, 'PENDING', $6)
			RETURNING id, work_order_id, phase, file_name, content_type, size_bytes, status, uploaded_by, created_at`,
			woID, string(in.Phase), in.FileName, in.ContentType, in.SizeBytes, actor,
		))
		return err
	})
	if err != nil {
		return Photo{}, mapPGError(err, "create_pending_photo")
	}
	return out, nil
}

// MarkPhotoReady marks a PENDING work order photo as READY after object storage verification.
func (s *Store) MarkPhotoReady(ctx context.Context, scope authz.Scoped, actor, woID, photoID uuid.UUID) (PhotoResult, error) {
	if actor == uuid.Nil {
		return PhotoResult{}, fieldErr("actor", "required")
	}

	var out PhotoResult
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		locked, err := lockWorkOrderForUpdateTx(ctx, tx, scope, woID)
		if err != nil {
			return err
		}

		cur, err := scanPhoto(tx.QueryRow(ctx, `
			SELECT id, work_order_id, phase, file_name, content_type, size_bytes, status, uploaded_by, created_at
			  FROM public.wo_photos
			 WHERE id = $1 AND work_order_id = $2
			   FOR UPDATE`, photoID, woID))
		if err != nil {
			if errors.Is(err, db.ErrNoRows) {
				return ErrPhotoNotFound
			}
			return err
		}
		if cur.Status == PhotoStatusReady {
			out = PhotoResult{Photo: cur, WOVersion: locked.version}
			return nil
		}
		if locked.status != StatusDikerjakan {
			return ErrInvalidStatus
		}

		photo, err := scanPhoto(tx.QueryRow(ctx, `
			UPDATE public.wo_photos
			   SET status = 'READY'
			 WHERE id = $1 AND work_order_id = $2 AND status = 'PENDING'
			RETURNING id, work_order_id, phase, file_name, content_type, size_bytes, status, uploaded_by, created_at`,
			photoID, woID))
		if err != nil {
			return err
		}

		newVer, err := bumpWorkOrderVersionTx(ctx, tx, woID)
		if err != nil {
			return err
		}

		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "work_order_photo.uploaded",
			EntityType: "work_order_photo",
			EntityID:   photo.ID,
			Data: map[string]any{
				"work_order_id": photo.WorkOrderID.String(),
				"phase":         string(photo.Phase),
				"content_type":  photo.ContentType,
				"size_bytes":    photo.SizeBytes,
			},
		}); err != nil {
			return err
		}

		out = PhotoResult{Photo: photo, WOVersion: newVer}
		return nil
	})
	if err != nil {
		return PhotoResult{}, mapPGError(err, "mark_photo_ready")
	}
	return out, nil
}

// DeletePendingPhoto removes a PENDING photo record on a visible work order, leaving READY photos untouched.
func (s *Store) DeletePendingPhoto(ctx context.Context, scope authz.Scoped, woID, photoID uuid.UUID) error {
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		args := []any{photoID, woID}
		cond := scope.SQL(func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args))
		})
		_, err := tx.Exec(ctx, `
			DELETE FROM public.wo_photos
			 WHERE id = $1
			   AND work_order_id = $2
			   AND status = 'PENDING'
			   AND EXISTS (SELECT 1 FROM public.work_orders w WHERE w.id = $2 AND (`+cond+`))`,
			args...)
		return err
	})
	if err != nil {
		return mapPGError(err, "delete_pending_photo")
	}
	return nil
}

// GetPhoto returns one photo (PENDING or READY) belonging to a work order visible within scope.
func (s *Store) GetPhoto(ctx context.Context, scope authz.Scoped, woID, photoID uuid.UUID) (Photo, error) {
	var out Photo
	err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		args := []any{woID}
		cond := scope.SQL(func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args))
		})
		var one int
		if err := tx.QueryRow(ctx, `SELECT 1 FROM public.work_orders w WHERE w.id = $1 AND (`+cond+`)`, args...).Scan(&one); err != nil {
			if errors.Is(err, db.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}

		var err error
		out, err = scanPhoto(tx.QueryRow(ctx, `
			SELECT id, work_order_id, phase, file_name, content_type, size_bytes, status, uploaded_by, created_at
			  FROM public.wo_photos
			 WHERE id = $1 AND work_order_id = $2`, photoID, woID))
		if errors.Is(err, db.ErrNoRows) {
			return ErrPhotoNotFound
		}
		return err
	})
	if err != nil {
		return Photo{}, mapPGError(err, "get_photo")
	}
	return out, nil
}

// UpdateExecution saves failure codes, post-work asset condition, and completion notes on an in-progress work order.
func (s *Store) UpdateExecution(ctx context.Context, scope authz.Scoped, actor, woID uuid.UUID, in UpdateExecutionInput) (WorkOrderDetail, error) {
	if actor == uuid.Nil {
		return WorkOrderDetail{}, fieldErr("actor", "required")
	}
	if err := in.Validate(); err != nil {
		return WorkOrderDetail{}, err
	}

	var out WorkOrderDetail
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		locked, err := lockWorkOrderForUpdateTx(ctx, tx, scope, woID)
		if err != nil {
			return err
		}
		if locked.version != in.Version {
			return ErrVersionConflict
		}
		if locked.status != StatusDikerjakan {
			return ErrInvalidStatus
		}

		if err := validateFailureHierarchyTx(ctx, tx, in.FailureSymptomID, in.FailureCauseID, in.FailureActionID); err != nil {
			return err
		}

		if in.PostWorkConditionID != nil {
			var active bool
			err := tx.QueryRow(ctx, `
				SELECT is_active
				  FROM public.asset_conditions
				 WHERE id = $1
				   FOR SHARE`, *in.PostWorkConditionID).Scan(&active)
			switch {
			case errors.Is(err, db.ErrNoRows):
				return fieldErr("post_work_condition_id", "not_found")
			case err != nil:
				return err
			case !active:
				return ErrConditionInactive
			}
		}

		if _, err := tx.Exec(ctx, `
			UPDATE public.work_orders
			   SET failure_symptom_id = $2,
			       failure_cause_id = $3,
			       failure_action_id = $4,
			       post_work_condition_id = $5,
			       completion_notes = $6,
			       version = version + 1,
			       updated_at = now()
			 WHERE id = $1`,
			woID, in.FailureSymptomID, in.FailureCauseID, in.FailureActionID,
			in.PostWorkConditionID, in.CompletionNotes,
		); err != nil {
			return err
		}

		auditData := map[string]any{
			"wo_no": locked.woNo,
		}
		if in.FailureSymptomID != nil {
			auditData["failure_symptom_id"] = in.FailureSymptomID.String()
		}
		if in.FailureCauseID != nil {
			auditData["failure_cause_id"] = in.FailureCauseID.String()
		}
		if in.FailureActionID != nil {
			auditData["failure_action_id"] = in.FailureActionID.String()
		}
		if in.PostWorkConditionID != nil {
			auditData["post_work_condition_id"] = in.PostWorkConditionID.String()
		}
		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "work_order.execution_updated",
			EntityType: "work_order",
			EntityID:   woID,
			Data:       auditData,
		}); err != nil {
			return err
		}

		out, err = loadDetailTx(ctx, tx, woID)
		return err
	})
	if err != nil {
		return WorkOrderDetail{}, mapPGError(err, "update_execution")
	}
	return out, nil
}

func validateFailureHierarchyTx(ctx context.Context, tx db.Tx, symptomID, causeID, actionID *uuid.UUID) error {
	if causeID != nil && symptomID == nil {
		return ErrInvalidFailureHierarchy
	}
	if actionID != nil && causeID == nil {
		return ErrInvalidFailureHierarchy
	}

	checkCode := func(id uuid.UUID, wantKind string, wantParent *uuid.UUID) error {
		var (
			kind     string
			parentID *uuid.UUID
			isActive bool
		)
		err := tx.QueryRow(ctx, `
			SELECT kind, parent_id, is_active
			  FROM public.failure_codes
			 WHERE id = $1
			   FOR SHARE`, id).Scan(&kind, &parentID, &isActive)
		if errors.Is(err, db.ErrNoRows) {
			return ErrInvalidFailureHierarchy
		}
		if err != nil {
			return err
		}
		if !isActive || kind != wantKind || !uuidPtrEqual(parentID, wantParent) {
			return ErrInvalidFailureHierarchy
		}
		return nil
	}

	if symptomID != nil {
		if err := checkCode(*symptomID, "SYMPTOM", nil); err != nil {
			return err
		}
	}
	if causeID != nil {
		if err := checkCode(*causeID, "CAUSE", symptomID); err != nil {
			return err
		}
	}
	if actionID != nil {
		if err := checkCode(*actionID, "ACTION", causeID); err != nil {
			return err
		}
	}
	return nil
}

func checkCompletionRequirementsTx(ctx context.Context, tx db.Tx, woID uuid.UUID, postWorkConditionID *uuid.UUID) ([]string, error) {
	var reasons []string

	var hasIncompleteTasks bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			  FROM public.wo_tasks
			 WHERE work_order_id = $1 AND is_completed = false
		)`, woID).Scan(&hasIncompleteTasks); err != nil {
		return nil, err
	}
	if hasIncompleteTasks {
		reasons = append(reasons, "tasks_incomplete")
	}

	var hasRunningTimer bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			  FROM public.wo_labor
			 WHERE work_order_id = $1 AND timer_started_at IS NOT NULL
		)`, woID).Scan(&hasRunningTimer); err != nil {
		return nil, err
	}
	if hasRunningTimer {
		reasons = append(reasons, "timer_running")
	}

	if postWorkConditionID == nil {
		reasons = append(reasons, "condition_required")
	}

	return reasons, nil
}

func applyPostWorkConditionTx(ctx context.Context, tx db.Tx, woID, assetID, conditionID, actor uuid.UUID) error {
	var curConditionID *uuid.UUID
	if err := tx.QueryRow(ctx, `
		SELECT condition_id
		  FROM public.assets
		 WHERE id = $1
		   FOR UPDATE`, assetID).Scan(&curConditionID); err != nil {
		return err
	}
	if uuidPtrEqual(curConditionID, &conditionID) {
		return nil
	}
	if _, err := tx.Exec(ctx, `
		UPDATE public.assets
		   SET condition_id = $2,
		       version = version + 1,
		       updated_at = now()
		 WHERE id = $1`, assetID, conditionID); err != nil {
		return err
	}
	return insertAssetEventTx(ctx, tx, assetID, actor, "CONDITION_CHANGED", map[string]any{
		"from_condition_id": curConditionID,
		"to_condition_id":   conditionID,
		"work_order_id":     woID.String(),
	})
}
