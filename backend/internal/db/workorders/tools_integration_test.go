//go:build integration

package workorders_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/approvals"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/assets"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/workorders"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

func seedToolAsset(t *testing.T, tid tenant.ID, f fixture, code, name, status string, isTool bool) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := asOwner(t.Context(), tid, func(tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), `
			INSERT INTO public.assets (
				asset_code, name, category_id, company_id, site_id, location_id, department_id,
				status, is_tool
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
			RETURNING id`,
			code, name, f.catID, f.companyID, f.site1ID, f.loc1ID, f.deptID, status, isTool,
		).Scan(&id)
	}); err != nil {
		t.Fatalf("seedToolAsset(%s): %v", code, err)
	}
	return id
}

func seedOtherCondition(t *testing.T, tid tenant.ID) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	tag := uuid.NewString()[:8]
	if err := asOwner(t.Context(), tid, func(tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), `
			INSERT INTO public.asset_conditions (code, name, severity, is_active)
			VALUES ($1, $2, 99, true)
			RETURNING id`,
			"RUSAK_"+strings.ToUpper(tag), "Rusak Ringan "+tag,
		).Scan(&id)
	}); err != nil {
		t.Fatalf("seedOtherCondition: %v", err)
	}
	return id
}

func TestToolReservationsOverlapCancelCheckoutReturn(t *testing.T) {
	ctx := tenant.WithID(t.Context(), tenantA)
	f := seedFixture(t, tenantA)
	tag := uuid.NewString()[:8]

	approvalStore := approvals.NewStore(appDB, nil)
	woStore := workorders.NewStore(appDB, approvalStore, nil)
	woStore.RegisterApprovalHook()

	assetScope1 := siteScope(authz.WOCreate, f.companyID, f.site1ID, assets.Data("a"))
	woScope1 := siteScope(authz.WOCreate, f.companyID, f.site1ID, workorders.Data("w"))

	toolID := seedToolAsset(t, tenantA, f, "TL-"+tag, "Torque Wrench 200Nm", assets.StatusIdle, true)
	nonToolID := seedToolAsset(t, tenantA, f, "NTL-"+tag, "Meja Kerja", assets.StatusActive, false)
	condRusakID := seedOtherCondition(t, tenantA)

	// Create two emergency WOs (immediately DIKERJAKAN so checkout is allowed).
	wo1, err := woStore.Create(ctx, assetScope1, f.plannerID, workorders.CreateInput{
		AssetID:            f.asset1ID,
		Title:              "Perbaikan Pompa 1",
		WOType:             workorders.TypeRepair,
		Priority:           workorders.PriorityHigh,
		IsEmergency:        true,
		EmergencyReason:    "Kebocoran darurat",
		ExecutorType:       workorders.ExecutorInternal,
		AssignedEmployeeID: &f.employeeID,
		Tools: []workorders.ToolInput{{
			ToolName:   "Torque Wrench",
			PlannedQty: 1,
		}},
	})
	if err != nil {
		t.Fatalf("create wo1: %v", err)
	}
	wo2, err := woStore.Create(ctx, assetScope1, f.plannerID, workorders.CreateInput{
		AssetID:         f.asset1ID,
		Title:           "Perbaikan Pompa 2",
		WOType:          workorders.TypeRepair,
		Priority:        workorders.PriorityMedium,
		IsEmergency:     true,
		EmergencyReason: "Getaran tinggi",
		ExecutorType:    workorders.ExecutorInternal,
	})
	if err != nil {
		t.Fatalf("create wo2: %v", err)
	}

	base := time.Now().UTC().Truncate(time.Hour).Add(2 * time.Hour)
	t0 := base
	t1 := base.Add(2 * time.Hour)
	t2 := base.Add(4 * time.Hour)

	// 1. Non-tool asset rejected with *ValidationError (tool_asset_id=not_a_tool).
	_, err = woStore.ReserveTool(ctx, woScope1, f.plannerID, wo1.ID, workorders.ReserveToolInput{
		ToolAssetID:   nonToolID,
		ReservedFrom:  t0,
		ReservedUntil: t1,
	})
	var valErr *workorders.ValidationError
	if !errors.As(err, &valErr) || valErr.Fields["tool_asset_id"] != "not_a_tool" {
		t.Fatalf("expected tool_asset_id=not_a_tool, got %v", err)
	}

	// 2. Reserve upgrading existing RENCANA row on wo1 for [t0, t1).
	plannedToolID := wo1.Tools[0].ID
	r1, err := woStore.ReserveTool(ctx, woScope1, f.plannerID, wo1.ID, workorders.ReserveToolInput{
		ToolID:        &plannedToolID,
		ToolAssetID:   toolID,
		ReservedFrom:  t0,
		ReservedUntil: t1,
		Notes:         "Butuh torsi presisi",
	})
	if err != nil {
		t.Fatalf("reserve r1: %v", err)
	}
	if r1.Tool.ID != plannedToolID || r1.Tool.Status != workorders.ToolStatusReserved {
		t.Fatalf("unexpected r1: %+v", r1.Tool)
	}
	if r1.Tool.ToolAssetCode != "TL-"+tag {
		t.Fatalf("expected ToolAssetCode TL-%s, got %q", tag, r1.Tool.ToolAssetCode)
	}

	// 3. Overlapping reservation on wo2 rejected with ErrToolConflict (DB exclusion constraint).
	_, err = woStore.ReserveTool(ctx, woScope1, f.plannerID, wo2.ID, workorders.ReserveToolInput{
		ToolAssetID:   toolID,
		ReservedFrom:  t0.Add(30 * time.Minute),
		ReservedUntil: t1.Add(30 * time.Minute),
	})
	if !errors.Is(err, workorders.ErrToolConflict) {
		t.Fatalf("expected ErrToolConflict on overlap, got %v", err)
	}

	// 4. Adjacent non-overlapping reservation [t1, t2) on wo2 succeeds.
	r2, err := woStore.ReserveTool(ctx, woScope1, f.plannerID, wo2.ID, workorders.ReserveToolInput{
		ToolAssetID:   toolID,
		ReservedFrom:  t1,
		ReservedUntil: t2,
	})
	if err != nil {
		t.Fatalf("reserve adjacent r2: %v", err)
	}
	if r2.Tool.Status != workorders.ToolStatusReserved {
		t.Fatalf("expected DIPESAN, got %s", r2.Tool.Status)
	}

	// 5. ListToolSchedule returns both slots ordered by reserved_from ASC.
	schedFrom := t0.Add(-time.Hour)
	schedTo := t2.Add(time.Hour)
	woReadScope1 := siteScope(authz.WORead, f.companyID, f.site1ID, workorders.Data("wo"))
	sched, err := woStore.ListToolSchedule(ctx, woReadScope1, toolID, workorders.ToolScheduleFilter{
		From: &schedFrom,
		To:   &schedTo,
	})
	if err != nil {
		t.Fatalf("ListToolSchedule: %v", err)
	}
	if len(sched) != 2 || sched[0].ID != r1.Tool.ID || sched[1].ID != r2.Tool.ID {
		t.Fatalf("unexpected schedule: %+v", sched)
	}

	// 6. Cancel r2 frees [t1, t2); a new reservation on that slot succeeds.
	cancelled, err := woStore.CancelToolReservation(ctx, woScope1, f.plannerID, wo2.ID, r2.Tool.ID)
	if err != nil {
		t.Fatalf("CancelToolReservation: %v", err)
	}
	if cancelled.Tool.Status != workorders.ToolStatusCancelled {
		t.Fatalf("expected DIBATALKAN, got %s", cancelled.Tool.Status)
	}
	r2New, err := woStore.ReserveTool(ctx, woScope1, f.plannerID, wo2.ID, workorders.ReserveToolInput{
		ToolAssetID:   toolID,
		ReservedFrom:  t1,
		ReservedUntil: t2,
	})
	if err != nil {
		t.Fatalf("re-reserve after cancel: %v", err)
	}

	// 7. Checkout r1 sets asset status to DIPINJAM, records STATUS_CHANGED event, defaults borrower to WO assigned employee.
	co1, err := woStore.CheckoutTool(ctx, woScope1, f.plannerID, wo1.ID, r1.Tool.ID, workorders.CheckoutToolInput{})
	if err != nil {
		t.Fatalf("CheckoutTool r1: %v", err)
	}
	if co1.Tool.Status != workorders.ToolStatusLoaned || co1.Tool.CheckedOutAt == nil || co1.Tool.BorrowerEmployeeID == nil || *co1.Tool.BorrowerEmployeeID != f.employeeID {
		t.Fatalf("unexpected checkout result: %+v", co1.Tool)
	}

	var assetStatus string
	var statusEventCount int
	if err := asOwner(t.Context(), tenantA, func(tx pgx.Tx) error {
		if err := tx.QueryRow(t.Context(),
			`SELECT status FROM public.assets WHERE tenant_id = public.current_tenant_id() AND id = $1`,
			toolID,
		).Scan(&assetStatus); err != nil {
			return err
		}
		return tx.QueryRow(t.Context(),
			`SELECT count(*) FROM public.asset_events WHERE tenant_id = public.current_tenant_id() AND asset_id = $1 AND type = 'STATUS_CHANGED'`,
			toolID,
		).Scan(&statusEventCount)
	}); err != nil {
		t.Fatalf("verify asset after checkout: %v", err)
	}
	if assetStatus != assets.StatusLoaned {
		t.Fatalf("expected asset status DIPINJAM, got %s", assetStatus)
	}
	if statusEventCount != 1 {
		t.Fatalf("expected 1 STATUS_CHANGED event, got %d", statusEventCount)
	}

	// 8. Double checkout of the same tool asset on r2New is rejected with ErrToolAlreadyLoaned.
	_, err = woStore.CheckoutTool(ctx, woScope1, f.plannerID, wo2.ID, r2New.Tool.ID, workorders.CheckoutToolInput{})
	if !errors.Is(err, workorders.ErrToolAlreadyLoaned) {
		t.Fatalf("expected ErrToolAlreadyLoaned on double checkout, got %v", err)
	}

	// 9. Return r1 restores previous asset status (IDLE), updates condition, and emits STATUS_CHANGED + CONDITION_CHANGED.
	ret1, err := woStore.ReturnTool(ctx, woScope1, f.plannerID, wo1.ID, r1.Tool.ID, workorders.ReturnToolInput{
		ReturnConditionID: &condRusakID,
		ReturnNotes:       "Gagang sedikit tergores",
	})
	if err != nil {
		t.Fatalf("ReturnTool r1: %v", err)
	}
	if ret1.Tool.Status != workorders.ToolStatusReturned || ret1.Tool.ReturnedAt == nil || ret1.Tool.ReturnConditionID == nil || *ret1.Tool.ReturnConditionID != condRusakID {
		t.Fatalf("unexpected return result: %+v", ret1.Tool)
	}

	var (
		restoredStatus string
		restoredCondID *uuid.UUID
		condEventCount int
	)
	if err := asOwner(t.Context(), tenantA, func(tx pgx.Tx) error {
		if err := tx.QueryRow(t.Context(),
			`SELECT status, condition_id FROM public.assets WHERE tenant_id = public.current_tenant_id() AND id = $1`,
			toolID,
		).Scan(&restoredStatus, &restoredCondID); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(),
			`SELECT count(*) FROM public.asset_events WHERE tenant_id = public.current_tenant_id() AND asset_id = $1 AND type = 'STATUS_CHANGED'`,
			toolID,
		).Scan(&statusEventCount); err != nil {
			return err
		}
		return tx.QueryRow(t.Context(),
			`SELECT count(*) FROM public.asset_events WHERE tenant_id = public.current_tenant_id() AND asset_id = $1 AND type = 'CONDITION_CHANGED'`,
			toolID,
		).Scan(&condEventCount)
	}); err != nil {
		t.Fatalf("verify asset after return: %v", err)
	}
	if restoredStatus != assets.StatusIdle {
		t.Fatalf("expected restored asset status IDLE, got %s", restoredStatus)
	}
	if restoredCondID == nil || *restoredCondID != condRusakID {
		t.Fatalf("expected restored condition_id %s, got %v", condRusakID, restoredCondID)
	}
	if statusEventCount != 2 || condEventCount != 1 {
		t.Fatalf("expected 2 STATUS_CHANGED and 1 CONDITION_CHANGED events, got %d and %d", statusEventCount, condEventCount)
	}

	// 10. Return freed the [t0, t1) slot: another reservation on [t0, t1) now succeeds.
	if _, err := woStore.ReserveTool(ctx, woScope1, f.plannerID, wo2.ID, workorders.ReserveToolInput{
		ToolAssetID:   toolID,
		ReservedFrom:  t0,
		ReservedUntil: t1,
	}); err != nil {
		t.Fatalf("re-reserve slot freed by return: %v", err)
	}
}

func TestListToolLoansOverdueSummaryAndScope(t *testing.T) {
	ctx := tenant.WithID(t.Context(), tenantA)
	f := seedFixture(t, tenantA)
	tag := uuid.NewString()[:8]

	approvalStore := approvals.NewStore(appDB, nil)
	woStore := workorders.NewStore(appDB, approvalStore, nil)

	assetScope1 := siteScope(authz.WOCreate, f.companyID, f.site1ID, assets.Data("a"))
	assetScope2 := siteScope(authz.WOCreate, f.companyID, f.site2ID, assets.Data("a"))
	woScope1 := siteScope(authz.WOCreate, f.companyID, f.site1ID, workorders.Data("w"))
	woScope2 := siteScope(authz.WOCreate, f.companyID, f.site2ID, workorders.Data("w"))
	loanScope1 := siteScope(authz.WORead, f.companyID, f.site1ID, workorders.Data("wo"))
	loanScope2 := siteScope(authz.WORead, f.companyID, f.site2ID, workorders.Data("wo"))

	toolOverdueID := seedToolAsset(t, tenantA, f, "TLO-"+tag, "Multimeter Fluke", assets.StatusActive, true)
	toolActiveID := seedToolAsset(t, tenantA, f, "TLA-"+tag, "Thermal Camera", assets.StatusActive, true)
	toolSite2ID := seedToolAsset(t, tenantA, f, "TLS2-"+tag, "Vibration Meter", assets.StatusActive, true)

	wo1, err := woStore.Create(ctx, assetScope1, f.plannerID, workorders.CreateInput{
		AssetID:         f.asset1ID,
		Title:           "WO Site 1",
		WOType:          workorders.TypeRepair,
		Priority:        workorders.PriorityHigh,
		IsEmergency:     true,
		EmergencyReason: "Urgent",
		ExecutorType:    workorders.ExecutorInternal,
	})
	if err != nil {
		t.Fatalf("create wo1: %v", err)
	}
	wo2, err := woStore.Create(ctx, assetScope2, f.plannerID, workorders.CreateInput{
		AssetID:         f.asset2ID,
		Title:           "WO Site 2",
		WOType:          workorders.TypeRepair,
		Priority:        workorders.PriorityMedium,
		IsEmergency:     true,
		EmergencyReason: "Urgent 2",
		ExecutorType:    workorders.ExecutorInternal,
	})
	if err != nil {
		t.Fatalf("create wo2: %v", err)
	}

	now := time.Now().UTC()
	// Overdue loan on site 1: reserved_until in the past.
	rOverdue, err := woStore.ReserveTool(ctx, woScope1, f.plannerID, wo1.ID, workorders.ReserveToolInput{
		ToolAssetID:   toolOverdueID,
		ReservedFrom:  now.Add(-4 * time.Hour),
		ReservedUntil: now.Add(-1 * time.Hour),
	})
	if err != nil {
		t.Fatalf("reserve overdue: %v", err)
	}
	if _, err := woStore.CheckoutTool(ctx, woScope1, f.plannerID, wo1.ID, rOverdue.Tool.ID, workorders.CheckoutToolInput{}); err != nil {
		t.Fatalf("checkout overdue: %v", err)
	}

	// Future reservation on site 1 (DIPESAN).
	rReserved, err := woStore.ReserveTool(ctx, woScope1, f.plannerID, wo1.ID, workorders.ReserveToolInput{
		ToolAssetID:   toolActiveID,
		ReservedFrom:  now.Add(1 * time.Hour),
		ReservedUntil: now.Add(3 * time.Hour),
	})
	if err != nil {
		t.Fatalf("reserve future: %v", err)
	}

	// Loan on site 2 (must not leak into site 1 scope).
	rSite2, err := woStore.ReserveTool(ctx, woScope2, f.plannerID, wo2.ID, workorders.ReserveToolInput{
		ToolAssetID:   toolSite2ID,
		ReservedFrom:  now.Add(-1 * time.Hour),
		ReservedUntil: now.Add(2 * time.Hour),
	})
	if err != nil {
		t.Fatalf("reserve site2: %v", err)
	}
	if _, err := woStore.CheckoutTool(ctx, woScope2, f.plannerID, wo2.ID, rSite2.Tool.ID, workorders.CheckoutToolInput{}); err != nil {
		t.Fatalf("checkout site2: %v", err)
	}

	// Site 1 scope sees only site 1 items: 1 loaned (overdue), 1 reserved.
	list1, err := woStore.ListToolLoans(ctx, loanScope1, workorders.ToolLoanFilter{SiteID: f.site1ID})
	if err != nil {
		t.Fatalf("ListToolLoans site1: %v", err)
	}
	if list1.Summary.TotalLoaned != 1 || list1.Summary.TotalOverdue != 1 || list1.Summary.TotalReserved != 1 {
		t.Fatalf("unexpected site1 summary: %+v", list1.Summary)
	}
	if list1.Total != 2 || len(list1.Items) != 2 {
		t.Fatalf("expected 2 items on site1, got total=%d len=%d", list1.Total, len(list1.Items))
	}
	// Overdue loan must be ordered first.
	if list1.Items[0].ID != rOverdue.Tool.ID || !list1.Items[0].IsOverdue {
		t.Fatalf("expected overdue item first, got %+v", list1.Items[0])
	}
	if list1.Items[1].ID != rReserved.Tool.ID || list1.Items[1].IsOverdue {
		t.Fatalf("expected reserved item second, got %+v", list1.Items[1])
	}

	// OverdueOnly filter returns only the overdue item.
	overdueOnly, err := woStore.ListToolLoans(ctx, loanScope1, workorders.ToolLoanFilter{
		SiteID:      f.site1ID,
		OverdueOnly: true,
	})
	if err != nil {
		t.Fatalf("ListToolLoans overdueOnly: %v", err)
	}
	if overdueOnly.Total != 1 || len(overdueOnly.Items) != 1 || overdueOnly.Items[0].ID != rOverdue.Tool.ID {
		t.Fatalf("unexpected overdueOnly: %+v", overdueOnly)
	}

	// Site 2 scope sees only site 2 loan.
	list2, err := woStore.ListToolLoans(ctx, loanScope2, workorders.ToolLoanFilter{})
	if err != nil {
		t.Fatalf("ListToolLoans site2: %v", err)
	}
	if list2.Summary.TotalLoaned != 1 || list2.Summary.TotalOverdue != 0 || list2.Summary.TotalReserved != 0 {
		t.Fatalf("unexpected site2 summary: %+v", list2.Summary)
	}
	if list2.Total != 1 || list2.Items[0].ID != rSite2.Tool.ID {
		t.Fatalf("unexpected site2 items: %+v", list2.Items)
	}
}
