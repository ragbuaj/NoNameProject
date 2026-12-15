package workorders

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/assets"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/audit"
)

// ReserveToolInput reserves a serialized tool asset for a work order during [ReservedFrom, ReservedUntil).
// If ToolID is set, the existing RENCANA row on the work order is upgraded to DIPESAN.
type ReserveToolInput struct {
	ToolID             *uuid.UUID
	ToolAssetID        uuid.UUID
	ToolName           string
	PlannedQty         int32
	ReservedFrom       time.Time
	ReservedUntil      time.Time
	BorrowerEmployeeID *uuid.UUID
	Notes              string
}

// Validate normalizes and validates ReserveToolInput.
func (in *ReserveToolInput) Validate() error {
	fields := map[string]string{}

	if in.ToolID != nil && *in.ToolID == uuid.Nil {
		fields["tool_id"] = "invalid"
	}
	if in.ToolAssetID == uuid.Nil {
		fields["tool_asset_id"] = "required"
	}

	in.ToolName = strings.TrimSpace(in.ToolName)
	if in.ToolName != "" {
		switch {
		case !isValidText(in.ToolName, false):
			fields["tool_name"] = "invalid_characters"
		case utf8.RuneCountInString(in.ToolName) > maxTitleRunes:
			fields["tool_name"] = "too_long"
		}
	}

	switch {
	case in.PlannedQty < 0:
		fields["planned_qty"] = "invalid"
	case in.PlannedQty > MaxToolQty:
		fields["planned_qty"] = "out_of_range"
	}

	if in.ReservedFrom.IsZero() {
		fields["reserved_from"] = "required"
	}
	if in.ReservedUntil.IsZero() {
		fields["reserved_until"] = "required"
	}
	if !in.ReservedFrom.IsZero() && !in.ReservedUntil.IsZero() && !in.ReservedUntil.After(in.ReservedFrom) {
		fields["reserved_until"] = "must_be_after_from"
	}

	if in.BorrowerEmployeeID != nil && *in.BorrowerEmployeeID == uuid.Nil {
		fields["borrower_employee_id"] = "invalid"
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

// CheckoutToolInput checks out a reserved tool to a borrower for work order execution.
type CheckoutToolInput struct {
	BorrowerEmployeeID *uuid.UUID
	Notes              string
}

// Validate normalizes and validates CheckoutToolInput.
func (in *CheckoutToolInput) Validate() error {
	fields := map[string]string{}

	if in.BorrowerEmployeeID != nil && *in.BorrowerEmployeeID == uuid.Nil {
		fields["borrower_employee_id"] = "invalid"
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

// ReturnToolInput records the return of a checked-out tool, optionally updating its asset condition.
type ReturnToolInput struct {
	ReturnConditionID *uuid.UUID
	ReturnNotes       string
}

// Validate normalizes and validates ReturnToolInput.
func (in *ReturnToolInput) Validate() error {
	fields := map[string]string{}

	if in.ReturnConditionID != nil && *in.ReturnConditionID == uuid.Nil {
		fields["return_condition_id"] = "invalid"
	}

	in.ReturnNotes = strings.TrimSpace(in.ReturnNotes)
	if in.ReturnNotes != "" {
		switch {
		case !isValidText(in.ReturnNotes, true):
			fields["return_notes"] = "invalid_characters"
		case utf8.RuneCountInString(in.ReturnNotes) > maxNotesRunes:
			fields["return_notes"] = "too_long"
		}
	}

	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	return nil
}

// ToolResult returns an updated tool reservation/loan row and the new parent work order version.
type ToolResult struct {
	Tool    Tool
	Version int32
}

// ToolLoanFilter narrows tool loan tracking queries across work orders.
type ToolLoanFilter struct {
	Status      ToolStatus
	ToolAssetID uuid.UUID
	SiteID      uuid.UUID
	OverdueOnly bool
	Query       string
	Limit       int
	Offset      int
}

// ToolLoanItem is a tool reservation/loan row enriched with its parent work order and overdue status.
type ToolLoanItem struct {
	Tool
	WorkOrderNo     string
	WorkOrderTitle  string
	WorkOrderStatus Status
	SiteID          uuid.UUID
	SiteName        string
	IsOverdue       bool
}

// ToolLoanSummary aggregates active tool loan and reservation counts within the caller's scope.
type ToolLoanSummary struct {
	TotalLoaned   int
	TotalOverdue  int
	TotalReserved int
}

// ToolLoanListResult holds the scoped summary and a paginated slice of tool loan items.
type ToolLoanListResult struct {
	Summary ToolLoanSummary
	Items   []ToolLoanItem
	Total   int
}

// ToolScheduleFilter bounds a tool asset's reservation schedule query.
type ToolScheduleFilter struct {
	From *time.Time
	To   *time.Time
}

// ToolScheduleEntry is one active reservation or loan slot for a tool asset.
type ToolScheduleEntry struct {
	ID            uuid.UUID
	WorkOrderID   uuid.UUID
	WorkOrderNo   string
	Status        ToolStatus
	ReservedFrom  time.Time
	ReservedUntil time.Time
}

const selectTool = `
SELECT wt.id, wt.work_order_id, wt.tool_name, wt.tool_asset_id,
       COALESCE(a.asset_code, ''), COALESCE(a.name, ''),
       wt.planned_qty, wt.status, wt.reserved_from, wt.reserved_until,
       wt.borrower_employee_id, COALESCE(emp.name, ''),
       wt.checked_out_at, wt.checked_out_by,
       wt.returned_at, wt.returned_by,
       wt.return_condition_id, COALESCE(rc.name, ''), wt.return_notes,
       wt.notes, wt.created_at, wt.updated_at
  FROM public.wo_tools wt
  LEFT JOIN public.assets a ON a.tenant_id = wt.tenant_id AND a.id = wt.tool_asset_id
  LEFT JOIN public.employees emp ON emp.tenant_id = wt.tenant_id AND emp.id = wt.borrower_employee_id
  LEFT JOIN public.asset_conditions rc ON rc.tenant_id = wt.tenant_id AND rc.id = wt.return_condition_id`

func scanTool(row interface{ Scan(...any) error }) (Tool, error) {
	var (
		t      Tool
		status string
	)
	err := row.Scan(
		&t.ID, &t.WorkOrderID, &t.ToolName, &t.ToolAssetID,
		&t.ToolAssetCode, &t.ToolAssetName,
		&t.PlannedQty, &status, &t.ReservedFrom, &t.ReservedUntil,
		&t.BorrowerEmployeeID, &t.BorrowerName,
		&t.CheckedOutAt, &t.CheckedOutBy,
		&t.ReturnedAt, &t.ReturnedBy,
		&t.ReturnConditionID, &t.ReturnConditionName, &t.ReturnNotes,
		&t.Notes, &t.CreatedAt, &t.UpdatedAt,
	)
	if err != nil {
		return Tool{}, err
	}
	t.Status = ToolStatus(status)
	return t, nil
}

func loadToolByIDTx(ctx context.Context, tx db.Tx, toolID uuid.UUID) (Tool, error) {
	return scanTool(tx.QueryRow(ctx, selectTool+` WHERE wt.id = $1`, toolID))
}

type lockedToolWO struct {
	companyID          uuid.UUID
	siteID             uuid.UUID
	woNo               string
	status             Status
	assignedEmployeeID *uuid.UUID
}

func lockWorkOrderForToolTx(ctx context.Context, tx db.Tx, scope authz.Scoped, id uuid.UUID) (lockedToolWO, error) {
	args := []any{id}
	cond := scope.SQL(func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	})
	var (
		locked    lockedToolWO
		statusStr string
	)
	err := tx.QueryRow(ctx, `
		SELECT w.company_id, w.site_id, w.wo_no, w.status, w.assigned_employee_id
		  FROM public.work_orders w
		 WHERE w.id = $1 AND (`+cond+`)
		   FOR NO KEY UPDATE OF w`, args...).Scan(
		&locked.companyID, &locked.siteID, &locked.woNo, &statusStr, &locked.assignedEmployeeID,
	)
	if err != nil {
		if errors.Is(err, db.ErrNoRows) {
			return lockedToolWO{}, ErrNotFound
		}
		return lockedToolWO{}, err
	}
	locked.status = Status(statusStr)
	return locked, nil
}

func validateBorrowerEmployeeTx(ctx context.Context, tx db.Tx, empID uuid.UUID) error {
	var active bool
	err := tx.QueryRow(ctx, `
		SELECT is_active
		  FROM public.employees
		 WHERE id = $1
		   FOR SHARE`, empID).Scan(&active)
	switch {
	case errors.Is(err, db.ErrNoRows):
		return fieldErr("borrower_employee_id", "not_found")
	case err != nil:
		return err
	case !active:
		return fieldErr("borrower_employee_id", "inactive")
	}
	return nil
}

// ReserveTool creates or upgrades a work order tool reservation for [ReservedFrom, ReservedUntil).
// Overlapping active bookings on the same tool asset are rejected by PostgreSQL exclusion constraint
// wo_tools_no_overlap_excl and mapped to ErrToolConflict.
func (s *Store) ReserveTool(ctx context.Context, scope authz.Scoped, actor, woID uuid.UUID, in ReserveToolInput) (ToolResult, error) {
	if actor == uuid.Nil {
		return ToolResult{}, fieldErr("actor", "required")
	}
	if err := in.Validate(); err != nil {
		return ToolResult{}, err
	}

	var res ToolResult
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		locked, err := lockWorkOrderForToolTx(ctx, tx, scope, woID)
		if err != nil {
			return err
		}
		if locked.status == StatusSelesai || locked.status == StatusDitutup {
			return ErrInvalidStatus
		}

		var (
			assetName   string
			assetStatus string
			isTool      bool
		)
		err = tx.QueryRow(ctx, `
			SELECT name, status, is_tool
			  FROM public.assets
			 WHERE id = $1
			   FOR NO KEY UPDATE`, in.ToolAssetID).Scan(&assetName, &assetStatus, &isTool)
		if err != nil {
			if errors.Is(err, db.ErrNoRows) {
				return fieldErr("tool_asset_id", "not_found")
			}
			return err
		}
		if !isTool {
			return fieldErr("tool_asset_id", "not_a_tool")
		}
		if assetStatus == assets.StatusLost || assetStatus == assets.StatusWrittenOff {
			return fieldErr("tool_asset_id", "unavailable")
		}

		if in.BorrowerEmployeeID != nil {
			if err := validateBorrowerEmployeeTx(ctx, tx, *in.BorrowerEmployeeID); err != nil {
				return err
			}
		}

		var toolID uuid.UUID
		if in.ToolID != nil {
			var (
				curStatus   string
				curToolName string
				curQty      int32
				curNotes    string
			)
			err := tx.QueryRow(ctx, `
				SELECT status, tool_name, planned_qty, notes
				  FROM public.wo_tools
				 WHERE id = $1 AND work_order_id = $2
				   FOR NO KEY UPDATE`, *in.ToolID, woID).Scan(&curStatus, &curToolName, &curQty, &curNotes)
			if err != nil {
				if errors.Is(err, db.ErrNoRows) {
					return ErrToolNotFound
				}
				return err
			}
			if ToolStatus(curStatus) != ToolStatusPlanned {
				return ErrInvalidToolStatus
			}

			toolName := curToolName
			if in.ToolName != "" {
				toolName = in.ToolName
			} else if strings.TrimSpace(toolName) == "" {
				toolName = assetName
			}
			qty := curQty
			if in.PlannedQty > 0 {
				qty = in.PlannedQty
			}
			notes := curNotes
			if in.Notes != "" {
				notes = in.Notes
			}

			if _, err := tx.Exec(ctx, `
				UPDATE public.wo_tools
				   SET tool_name = $3,
				       tool_asset_id = $4,
				       planned_qty = $5,
				       status = 'DIPESAN',
				       reserved_from = $6,
				       reserved_until = $7,
				       borrower_employee_id = $8,
				       notes = $9,
				       updated_at = now()
				 WHERE id = $1 AND work_order_id = $2`,
				*in.ToolID, woID, toolName, in.ToolAssetID, qty,
				in.ReservedFrom, in.ReservedUntil, in.BorrowerEmployeeID, notes,
			); err != nil {
				return err
			}
			toolID = *in.ToolID
		} else {
			toolName := in.ToolName
			if toolName == "" {
				toolName = assetName
			}
			qty := in.PlannedQty
			if qty <= 0 {
				qty = 1
			}
			if err := tx.QueryRow(ctx, `
				INSERT INTO public.wo_tools (
					work_order_id, tool_name, tool_asset_id, planned_qty,
					status, reserved_from, reserved_until, borrower_employee_id, notes
				) VALUES ($1, $2, $3, $4, 'DIPESAN', $5, $6, $7, $8)
				RETURNING id`,
				woID, toolName, in.ToolAssetID, qty,
				in.ReservedFrom, in.ReservedUntil, in.BorrowerEmployeeID, in.Notes,
			).Scan(&toolID); err != nil {
				return err
			}
		}

		newVer, err := bumpWorkOrderVersionTx(ctx, tx, woID)
		if err != nil {
			return err
		}

		tool, err := loadToolByIDTx(ctx, tx, toolID)
		if err != nil {
			return err
		}

		auditData := map[string]any{
			"wo_no":          locked.woNo,
			"tool_id":        tool.ID.String(),
			"tool_asset_id":  in.ToolAssetID.String(),
			"reserved_from":  in.ReservedFrom.UTC().Format(time.RFC3339),
			"reserved_until": in.ReservedUntil.UTC().Format(time.RFC3339),
		}
		if in.BorrowerEmployeeID != nil {
			auditData["borrower_employee_id"] = in.BorrowerEmployeeID.String()
		}
		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "wo_tool.reserved",
			EntityType: "work_order",
			EntityID:   woID,
			Data:       auditData,
		}); err != nil {
			return err
		}

		res = ToolResult{Tool: tool, Version: newVer}
		return nil
	})
	if err != nil {
		return ToolResult{}, mapPGError(err, "reserve_tool")
	}
	return res, nil
}

// CancelToolReservation cancels an active DIPESAN tool reservation, freeing the time slot.
func (s *Store) CancelToolReservation(ctx context.Context, scope authz.Scoped, actor, woID, toolID uuid.UUID) (ToolResult, error) {
	if actor == uuid.Nil {
		return ToolResult{}, fieldErr("actor", "required")
	}

	var res ToolResult
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		locked, err := lockWorkOrderForToolTx(ctx, tx, scope, woID)
		if err != nil {
			return err
		}

		var (
			curStatus   string
			toolAssetID *uuid.UUID
		)
		err = tx.QueryRow(ctx, `
			SELECT status, tool_asset_id
			  FROM public.wo_tools
			 WHERE id = $1 AND work_order_id = $2
			   FOR NO KEY UPDATE`, toolID, woID).Scan(&curStatus, &toolAssetID)
		if err != nil {
			if errors.Is(err, db.ErrNoRows) {
				return ErrToolNotFound
			}
			return err
		}
		if ToolStatus(curStatus) != ToolStatusReserved {
			return ErrInvalidToolStatus
		}

		if _, err := tx.Exec(ctx, `
			UPDATE public.wo_tools
			   SET status = 'DIBATALKAN',
			       updated_at = now()
			 WHERE id = $1 AND work_order_id = $2`, toolID, woID); err != nil {
			return err
		}

		newVer, err := bumpWorkOrderVersionTx(ctx, tx, woID)
		if err != nil {
			return err
		}

		tool, err := loadToolByIDTx(ctx, tx, toolID)
		if err != nil {
			return err
		}

		auditData := map[string]any{
			"wo_no":   locked.woNo,
			"tool_id": toolID.String(),
		}
		if toolAssetID != nil {
			auditData["tool_asset_id"] = toolAssetID.String()
		}
		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "wo_tool.cancelled",
			EntityType: "work_order",
			EntityID:   woID,
			Data:       auditData,
		}); err != nil {
			return err
		}

		res = ToolResult{Tool: tool, Version: newVer}
		return nil
	})
	if err != nil {
		return ToolResult{}, mapPGError(err, "cancel_tool_reservation")
	}
	return res, nil
}

// CheckoutTool transitions a DIPESAN tool reservation to DIPINJAM, sets the tool asset status
// to DIPINJAM, and records a STATUS_CHANGED event on the asset.
func (s *Store) CheckoutTool(ctx context.Context, scope authz.Scoped, actor, woID, toolID uuid.UUID, in CheckoutToolInput) (ToolResult, error) {
	if actor == uuid.Nil {
		return ToolResult{}, fieldErr("actor", "required")
	}
	if err := in.Validate(); err != nil {
		return ToolResult{}, err
	}

	var res ToolResult
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		locked, err := lockWorkOrderForToolTx(ctx, tx, scope, woID)
		if err != nil {
			return err
		}
		switch locked.status {
		case StatusDijadwalkan, StatusDikerjakan, StatusDitunda:
		default:
			return ErrInvalidStatus
		}

		var (
			curStatus     string
			toolAssetID   *uuid.UUID
			curBorrowerID *uuid.UUID
			curNotes      string
		)
		err = tx.QueryRow(ctx, `
			SELECT status, tool_asset_id, borrower_employee_id, notes
			  FROM public.wo_tools
			 WHERE id = $1 AND work_order_id = $2
			   FOR NO KEY UPDATE`, toolID, woID).Scan(&curStatus, &toolAssetID, &curBorrowerID, &curNotes)
		if err != nil {
			if errors.Is(err, db.ErrNoRows) {
				return ErrToolNotFound
			}
			return err
		}
		if ToolStatus(curStatus) != ToolStatusReserved || toolAssetID == nil {
			return ErrInvalidToolStatus
		}

		var (
			assetStatus string
			isTool      bool
		)
		err = tx.QueryRow(ctx, `
			SELECT status, is_tool
			  FROM public.assets
			 WHERE id = $1
			   FOR NO KEY UPDATE`, *toolAssetID).Scan(&assetStatus, &isTool)
		if err != nil {
			if errors.Is(err, db.ErrNoRows) {
				return fieldErr("tool_asset_id", "not_found")
			}
			return err
		}
		if !isTool {
			return fieldErr("tool_asset_id", "not_a_tool")
		}
		if assetStatus == assets.StatusLoaned {
			return ErrToolAlreadyLoaned
		}
		switch assetStatus {
		case assets.StatusActive, assets.StatusIdle, assets.StatusOrdered:
		default:
			return fieldErr("tool_asset_id", "unavailable")
		}

		borrowerID := curBorrowerID
		if in.BorrowerEmployeeID != nil {
			if err := validateBorrowerEmployeeTx(ctx, tx, *in.BorrowerEmployeeID); err != nil {
				return err
			}
			borrowerID = in.BorrowerEmployeeID
		} else if borrowerID == nil {
			borrowerID = locked.assignedEmployeeID
		}

		notes := curNotes
		if in.Notes != "" {
			notes = in.Notes
		}

		if _, err := tx.Exec(ctx, `
			UPDATE public.wo_tools
			   SET status = 'DIPINJAM',
			       previous_asset_status = $3,
			       borrower_employee_id = $4,
			       checked_out_at = now(),
			       checked_out_by = $5,
			       notes = $6,
			       updated_at = now()
			 WHERE id = $1 AND work_order_id = $2`,
			toolID, woID, assetStatus, borrowerID, actor, notes,
		); err != nil {
			return err
		}

		if _, err := tx.Exec(ctx, `
			UPDATE public.assets
			   SET status = $2,
			       version = version + 1,
			       updated_at = now()
			 WHERE id = $1`, *toolAssetID, assets.StatusLoaned); err != nil {
			return err
		}

		if err := insertAssetEventTx(ctx, tx, *toolAssetID, actor, assets.EventStatusChanged, map[string]any{
			"from":          assetStatus,
			"to":            assets.StatusLoaned,
			"work_order_id": woID.String(),
			"wo_tool_id":    toolID.String(),
		}); err != nil {
			return err
		}

		newVer, err := bumpWorkOrderVersionTx(ctx, tx, woID)
		if err != nil {
			return err
		}

		tool, err := loadToolByIDTx(ctx, tx, toolID)
		if err != nil {
			return err
		}

		auditData := map[string]any{
			"wo_no":                 locked.woNo,
			"tool_id":               toolID.String(),
			"tool_asset_id":         toolAssetID.String(),
			"previous_asset_status": assetStatus,
		}
		if borrowerID != nil {
			auditData["borrower_employee_id"] = borrowerID.String()
		}
		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "wo_tool.checked_out",
			EntityType: "work_order",
			EntityID:   woID,
			Data:       auditData,
		}); err != nil {
			return err
		}

		res = ToolResult{Tool: tool, Version: newVer}
		return nil
	})
	if err != nil {
		return ToolResult{}, mapPGError(err, "checkout_tool")
	}
	return res, nil
}

// ReturnTool transitions a DIPINJAM tool loan to DIKEMBALIKAN, restores the tool asset's
// previous status (and optionally updates its condition), and records asset history events.
// Allowed regardless of work order status (including SELESAI and DITUTUP) so borrowed tools
// can always be returned.
func (s *Store) ReturnTool(ctx context.Context, scope authz.Scoped, actor, woID, toolID uuid.UUID, in ReturnToolInput) (ToolResult, error) {
	if actor == uuid.Nil {
		return ToolResult{}, fieldErr("actor", "required")
	}
	if err := in.Validate(); err != nil {
		return ToolResult{}, err
	}

	var res ToolResult
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		locked, err := lockWorkOrderForToolTx(ctx, tx, scope, woID)
		if err != nil {
			return err
		}

		var (
			curStatus       string
			toolAssetID     *uuid.UUID
			prevAssetStatus string
		)
		err = tx.QueryRow(ctx, `
			SELECT status, tool_asset_id, previous_asset_status
			  FROM public.wo_tools
			 WHERE id = $1 AND work_order_id = $2
			   FOR NO KEY UPDATE`, toolID, woID).Scan(&curStatus, &toolAssetID, &prevAssetStatus)
		if err != nil {
			if errors.Is(err, db.ErrNoRows) {
				return ErrToolNotFound
			}
			return err
		}
		if ToolStatus(curStatus) != ToolStatusLoaned || toolAssetID == nil {
			return ErrInvalidToolStatus
		}

		var (
			curAssetStatus string
			curConditionID *uuid.UUID
		)
		err = tx.QueryRow(ctx, `
			SELECT status, condition_id
			  FROM public.assets
			 WHERE id = $1
			   FOR NO KEY UPDATE`, *toolAssetID).Scan(&curAssetStatus, &curConditionID)
		if err != nil {
			if errors.Is(err, db.ErrNoRows) {
				return fieldErr("tool_asset_id", "not_found")
			}
			return err
		}

		if in.ReturnConditionID != nil {
			var condExists int
			err := tx.QueryRow(ctx, `
				SELECT 1
				  FROM public.asset_conditions
				 WHERE id = $1
				   FOR SHARE`, *in.ReturnConditionID).Scan(&condExists)
			if err != nil {
				if errors.Is(err, db.ErrNoRows) {
					return fieldErr("return_condition_id", "not_found")
				}
				return err
			}
		}

		restoredStatus := prevAssetStatus
		if restoredStatus == "" {
			restoredStatus = assets.StatusActive
		}

		conditionChanged := in.ReturnConditionID != nil && !uuidPtrEqual(curConditionID, in.ReturnConditionID)
		if in.ReturnConditionID != nil {
			if _, err := tx.Exec(ctx, `
				UPDATE public.assets
				   SET status = $2,
				       condition_id = $3,
				       version = version + 1,
				       updated_at = now()
				 WHERE id = $1`, *toolAssetID, restoredStatus, *in.ReturnConditionID); err != nil {
				return err
			}
		} else {
			if _, err := tx.Exec(ctx, `
				UPDATE public.assets
				   SET status = $2,
				       version = version + 1,
				       updated_at = now()
				 WHERE id = $1`, *toolAssetID, restoredStatus); err != nil {
				return err
			}
		}

		if err := insertAssetEventTx(ctx, tx, *toolAssetID, actor, assets.EventStatusChanged, map[string]any{
			"from":          curAssetStatus,
			"to":            restoredStatus,
			"work_order_id": woID.String(),
			"wo_tool_id":    toolID.String(),
		}); err != nil {
			return err
		}
		if conditionChanged {
			if err := insertAssetEventTx(ctx, tx, *toolAssetID, actor, assets.EventConditionChanged, map[string]any{
				"from_condition_id": curConditionID,
				"to_condition_id":   *in.ReturnConditionID,
				"work_order_id":     woID.String(),
				"wo_tool_id":        toolID.String(),
			}); err != nil {
				return err
			}
		}

		if _, err := tx.Exec(ctx, `
			UPDATE public.wo_tools
			   SET status = 'DIKEMBALIKAN',
			       returned_at = now(),
			       returned_by = $3,
			       return_condition_id = $4,
			       return_notes = $5,
			       updated_at = now()
			 WHERE id = $1 AND work_order_id = $2`,
			toolID, woID, actor, in.ReturnConditionID, in.ReturnNotes,
		); err != nil {
			return err
		}

		newVer, err := bumpWorkOrderVersionTx(ctx, tx, woID)
		if err != nil {
			return err
		}

		tool, err := loadToolByIDTx(ctx, tx, toolID)
		if err != nil {
			return err
		}

		auditData := map[string]any{
			"wo_no":           locked.woNo,
			"tool_id":         toolID.String(),
			"tool_asset_id":   toolAssetID.String(),
			"restored_status": restoredStatus,
		}
		if in.ReturnConditionID != nil {
			auditData["return_condition_id"] = in.ReturnConditionID.String()
		}
		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "wo_tool.returned",
			EntityType: "work_order",
			EntityID:   woID,
			Data:       auditData,
		}); err != nil {
			return err
		}

		res = ToolResult{Tool: tool, Version: newVer}
		return nil
	})
	if err != nil {
		return ToolResult{}, mapPGError(err, "return_tool")
	}
	return res, nil
}

// ListToolLoans returns a summary and paginated list of tool reservations/loans visible within scope.
// The caller must build scope using Data("wo") so SQL predicates target the work_orders alias wo.
func (s *Store) ListToolLoans(ctx context.Context, scope authz.Scoped, filter ToolLoanFilter) (ToolLoanListResult, error) {
	if filter.Status != "" && !filter.Status.Valid() {
		return ToolLoanListResult{}, fieldErr("status", "invalid")
	}
	if filter.Offset < 0 || filter.Offset > MaxOffset {
		return ToolLoanListResult{}, fieldErr("offset", "invalid")
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = DefaultListLimit
	}
	if limit > MaxListLimit {
		limit = MaxListLimit
	}

	res := ToolLoanListResult{Items: []ToolLoanItem{}}
	err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var baseArgs []any
		baseArg := func(v any) string {
			baseArgs = append(baseArgs, v)
			return fmt.Sprintf("$%d", len(baseArgs))
		}

		baseWhere := []string{"(" + scope.SQL(baseArg) + ")"}
		if filter.SiteID != uuid.Nil {
			baseWhere = append(baseWhere, "wo.site_id = "+baseArg(filter.SiteID))
		}
		if filter.ToolAssetID != uuid.Nil {
			baseWhere = append(baseWhere, "wt.tool_asset_id = "+baseArg(filter.ToolAssetID))
		}
		baseWhereSQL := " WHERE " + strings.Join(baseWhere, " AND ")

		if err := tx.QueryRow(ctx, `
			SELECT COUNT(*) FILTER (WHERE wt.status = 'DIPINJAM') AS total_loaned,
			       COUNT(*) FILTER (WHERE wt.status = 'DIPINJAM' AND wt.reserved_until < now()) AS total_overdue,
			       COUNT(*) FILTER (WHERE wt.status = 'DIPESAN') AS total_reserved
			  FROM public.wo_tools wt
			  JOIN public.work_orders wo ON wo.tenant_id = wt.tenant_id AND wo.id = wt.work_order_id`+baseWhereSQL,
			baseArgs...,
		).Scan(&res.Summary.TotalLoaned, &res.Summary.TotalOverdue, &res.Summary.TotalReserved); err != nil {
			return err
		}

		itemArgs := make([]any, len(baseArgs))
		copy(itemArgs, baseArgs)
		itemArg := func(v any) string {
			itemArgs = append(itemArgs, v)
			return fmt.Sprintf("$%d", len(itemArgs))
		}
		itemWhere := slices.Clone(baseWhere)

		if filter.OverdueOnly {
			itemWhere = append(itemWhere, "wt.status = 'DIPINJAM' AND wt.reserved_until < now()")
		} else if filter.Status != "" {
			itemWhere = append(itemWhere, "wt.status = "+itemArg(string(filter.Status)))
		} else {
			itemWhere = append(itemWhere, "wt.status IN ('DIPESAN', 'DIPINJAM')")
		}

		hasSearch := false
		if q := strings.TrimSpace(filter.Query); q != "" {
			hasSearch = true
			p := itemArg("%" + ilikeEscaper.Replace(q) + "%")
			itemWhere = append(itemWhere, fmt.Sprintf(
				`(wo.wo_no ILIKE %s ESCAPE '\' OR wo.title ILIKE %s ESCAPE '\' OR wt.tool_name ILIKE %s ESCAPE '\' OR COALESCE(a.asset_code, '') ILIKE %s ESCAPE '\' OR COALESCE(a.name, '') ILIKE %s ESCAPE '\' OR COALESCE(emp.name, '') ILIKE %s ESCAPE '\')`,
				p, p, p, p, p, p,
			))
		}

		itemWhereSQL := " WHERE " + strings.Join(itemWhere, " AND ")

		countQuery := `
			SELECT count(*)
			  FROM public.wo_tools wt
			  JOIN public.work_orders wo ON wo.tenant_id = wt.tenant_id AND wo.id = wt.work_order_id`
		if hasSearch {
			countQuery += `
			  LEFT JOIN public.assets a ON a.tenant_id = wt.tenant_id AND a.id = wt.tool_asset_id
			  LEFT JOIN public.employees emp ON emp.tenant_id = wt.tenant_id AND emp.id = wt.borrower_employee_id`
		}
		countQuery += itemWhereSQL
		if err := tx.QueryRow(ctx, countQuery, itemArgs...).Scan(&res.Total); err != nil {
			return err
		}
		if res.Total == 0 {
			return nil
		}

		listQuery := `
			SELECT wt.id, wt.work_order_id, wt.tool_name, wt.tool_asset_id,
			       COALESCE(a.asset_code, ''), COALESCE(a.name, ''),
			       wt.planned_qty, wt.status, wt.reserved_from, wt.reserved_until,
			       wt.borrower_employee_id, COALESCE(emp.name, ''),
			       wt.checked_out_at, wt.checked_out_by,
			       wt.returned_at, wt.returned_by,
			       wt.return_condition_id, COALESCE(rc.name, ''), wt.return_notes,
			       wt.notes, wt.created_at, wt.updated_at,
			       wo.wo_no, wo.title, wo.status, wo.site_id, s.name,
			       (wt.status = 'DIPINJAM' AND wt.reserved_until < now()) AS is_overdue
			  FROM public.wo_tools wt
			  JOIN public.work_orders wo ON wo.tenant_id = wt.tenant_id AND wo.id = wt.work_order_id
			  JOIN public.sites s ON s.tenant_id = wo.tenant_id AND s.id = wo.site_id
			  LEFT JOIN public.assets a ON a.tenant_id = wt.tenant_id AND a.id = wt.tool_asset_id
			  LEFT JOIN public.employees emp ON emp.tenant_id = wt.tenant_id AND emp.id = wt.borrower_employee_id
			  LEFT JOIN public.asset_conditions rc ON rc.tenant_id = wt.tenant_id AND rc.id = wt.return_condition_id` +
			itemWhereSQL +
			` ORDER BY (wt.status = 'DIPINJAM' AND wt.reserved_until < now()) DESC, wt.reserved_until ASC NULLS LAST, wt.id ASC` +
			` LIMIT ` + itemArg(limit) +
			` OFFSET ` + itemArg(filter.Offset)

		rows, err := tx.Query(ctx, listQuery, itemArgs...)
		if err != nil {
			return err
		}
		defer rows.Close()

		for rows.Next() {
			var (
				item       ToolLoanItem
				toolStatus string
				woStatus   string
			)
			if err := rows.Scan(
				&item.ID, &item.WorkOrderID, &item.ToolName, &item.ToolAssetID,
				&item.ToolAssetCode, &item.ToolAssetName,
				&item.PlannedQty, &toolStatus, &item.ReservedFrom, &item.ReservedUntil,
				&item.BorrowerEmployeeID, &item.BorrowerName,
				&item.CheckedOutAt, &item.CheckedOutBy,
				&item.ReturnedAt, &item.ReturnedBy,
				&item.ReturnConditionID, &item.ReturnConditionName, &item.ReturnNotes,
				&item.Notes, &item.CreatedAt, &item.UpdatedAt,
				&item.WorkOrderNo, &item.WorkOrderTitle, &woStatus, &item.SiteID, &item.SiteName,
				&item.IsOverdue,
			); err != nil {
				return err
			}
			item.Status = ToolStatus(toolStatus)
			item.WorkOrderStatus = Status(woStatus)
			res.Items = append(res.Items, item)
		}
		return rows.Err()
	})
	if err != nil {
		return ToolLoanListResult{}, mapPGError(err, "list_tool_loans")
	}
	return res, nil
}

// ListToolSchedule returns active reservations and loans (DIPESAN, DIPINJAM) for a tool asset
// overlapping [From, To], ordered by reserved_from ASC.
// The caller must build scope using Data("wo"); bookings outside the caller's WO read scope
// still return their busy time window (to prevent double booking) with WorkOrderNo masked.
func (s *Store) ListToolSchedule(ctx context.Context, scope authz.Scoped, toolAssetID uuid.UUID, filter ToolScheduleFilter) ([]ToolScheduleEntry, error) {
	if toolAssetID == uuid.Nil {
		return nil, fieldErr("tool_asset_id", "required")
	}
	if filter.From != nil && filter.To != nil && filter.To.Before(*filter.From) {
		return nil, fieldErr("to", "before_from")
	}

	entries := []ToolScheduleEntry{}
	err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var exists int
		if err := tx.QueryRow(ctx, `SELECT 1 FROM public.assets WHERE id = $1`, toolAssetID).Scan(&exists); err != nil {
			if errors.Is(err, db.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}

		args := []any{toolAssetID}
		arg := func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args))
		}
		woVisibleCond := scope.SQL(arg)

		where := []string{
			"wt.tool_asset_id = $1",
			"wt.status IN ('DIPESAN', 'DIPINJAM')",
			"wt.reserved_from IS NOT NULL",
			"wt.reserved_until IS NOT NULL",
		}
		if filter.From != nil {
			where = append(where, "wt.reserved_until > "+arg(*filter.From))
		}
		if filter.To != nil {
			where = append(where, "wt.reserved_from < "+arg(*filter.To))
		}

		rows, err := tx.Query(ctx, `
			SELECT wt.id,
			       CASE WHEN (`+woVisibleCond+`) THEN wt.work_order_id ELSE '00000000-0000-0000-0000-000000000000'::uuid END,
			       CASE WHEN (`+woVisibleCond+`) THEN wo.wo_no ELSE '' END,
			       wt.status, wt.reserved_from, wt.reserved_until
			  FROM public.wo_tools wt
			  JOIN public.work_orders wo ON wo.tenant_id = wt.tenant_id AND wo.id = wt.work_order_id
			 WHERE `+strings.Join(where, " AND ")+`
			 ORDER BY wt.reserved_from ASC, wt.id ASC`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()

		for rows.Next() {
			var (
				e         ToolScheduleEntry
				statusStr string
			)
			if err := rows.Scan(&e.ID, &e.WorkOrderID, &e.WorkOrderNo, &statusStr, &e.ReservedFrom, &e.ReservedUntil); err != nil {
				return err
			}
			e.Status = ToolStatus(statusStr)
			entries = append(entries, e)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, mapPGError(err, "list_tool_schedule")
	}
	return entries, nil
}
