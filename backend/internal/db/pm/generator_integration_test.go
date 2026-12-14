//go:build integration

package pm_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/jobtemplates"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/pm"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

func TestGenerateDueWorkOrdersAndIdempotency(t *testing.T) {
	ctxB := tenant.WithID(context.Background(), tenantB)
	f := seedFixture(t, tenantB)
	store := pm.NewStore(appDB)
	fullScope := tenantScope()

	// Create a rich job template with tasks, parts, and tools so we verify copying.
	jtStore := jobtemplates.NewStore(appDB)
	richTmpl, err := jtStore.CreateTemplate(ctxB, f.userID, jobtemplates.CreateInput{
		Code:                     "JT-GEN-01",
		Name:                     "Overhaul Genset Lengkap",
		Description:              "Prosedur standar servis berkala genset",
		CategoryID:               &f.categoryID,
		WOType:                   jobtemplates.TypeMaintenance,
		DefaultPriority:          jobtemplates.PriorityMedium,
		EstimatedDurationMinutes: 120,
		Tasks: []jobtemplates.TaskInput{
			{Seq: 1, Title: "Periksa oli mesin", Description: "Cek level dan warna oli"},
			{Seq: 2, Title: "Ganti filter udara", Description: "Pasang filter baru"},
		},
		Parts: []jobtemplates.PartInput{
			{PartName: "Filter Oli", PartCode: "FLT-01", PlannedQty: "2", Unit: "pcs", UnitCost: "75000.00"},
		},
		Tools: []jobtemplates.ToolInput{
			{ToolName: "Kunci Torsi", PlannedQty: 1, Notes: "Kalibrasi aktif"},
		},
	})
	if err != nil {
		t.Fatalf("create rich job template: %v", err)
	}

	today := time.Now().UTC().Truncate(24 * time.Hour)

	// 1. TIME_FIXED schedule due today (interval 14 days).
	fixedDue := today
	fixedSched, err := store.Create(ctxB, fullScope, true, f.userID, pm.CreateInput{
		Code:          "PM-GEN-FIX-01",
		Name:          "Servis 2 Mingguan Genset 1",
		TargetType:    pm.TargetAsset,
		AssetID:       uuidPtr(f.asset1ID),
		JobTemplateID: richTmpl.ID,
		TriggerType:   pm.TriggerTimeFixed,
		IntervalValue: int32Ptr(14),
		IntervalUnit:  unitPtr(pm.UnitDay),
		LeadDays:      int32Ptr(3),
		AnchorDate:    timePtr(fixedDue),
		Priority:      pm.PriorityHigh,
	})
	if err != nil {
		t.Fatalf("Create TIME_FIXED: %v", err)
	}

	// 2. TIME_FLOATING schedule due today (interval 30 days).
	floatDue := today
	floatSched, err := store.Create(ctxB, fullScope, true, f.userID, pm.CreateInput{
		Code:          "PM-GEN-FLT-01",
		Name:          "Servis Bulanan Floating Genset 2",
		TargetType:    pm.TargetAsset,
		AssetID:       uuidPtr(f.asset2ID),
		JobTemplateID: richTmpl.ID,
		TriggerType:   pm.TriggerTimeFloating,
		IntervalValue: int32Ptr(30),
		IntervalUnit:  unitPtr(pm.UnitDay),
		LeadDays:      int32Ptr(3),
		AnchorDate:    timePtr(floatDue),
		Priority:      pm.PriorityCritical,
	})
	if err != nil {
		t.Fatalf("Create TIME_FLOATING: %v", err)
	}

	// 3. METER schedule (latest reading 1000.00, interval 500, lead 50 -> next_due_meter 1500.00).
	meterSched, err := store.Create(ctxB, fullScope, true, f.userID, pm.CreateInput{
		Code:          "PM-GEN-MTR-01",
		Name:          "Servis 500 Jam Genset 1",
		TargetType:    pm.TargetAsset,
		AssetID:       uuidPtr(f.asset1ID),
		JobTemplateID: richTmpl.ID,
		TriggerType:   pm.TriggerMeter,
		MeterID:       uuidPtr(f.meter1ID),
		MeterInterval: strPtr("500"),
		MeterLead:     "50",
		Priority:      pm.PriorityMedium,
	})
	if err != nil {
		t.Fatalf("Create METER: %v", err)
	}
	// Record reading 1460.00 (>= 1500 - 50 = 1450) so meter schedule is due.
	if err := asOwner(ctxB, tenantB, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctxB, `
			INSERT INTO public.meter_readings (meter_id, seq, kind, value, delta, read_at, prev_seq, prev_value, prev_read_at, recorded_by)
			SELECT meter_id, 2, 'READING', 1460.00, 460.00, now(), seq, value, read_at, $2
			  FROM public.meter_readings
			 WHERE tenant_id = public.current_tenant_id() AND meter_id = $1 AND seq = 1`,
			f.meter1ID, f.userID,
		)
		return err
	}); err != nil {
		t.Fatalf("insert reading 1460: %v", err)
	}

	// 4. CATEGORY TIME_FIXED schedule due today -> covers both asset1 and asset2.
	catSched, err := store.Create(ctxB, fullScope, true, f.userID, pm.CreateInput{
		Code:          "PM-GEN-CAT-01",
		Name:          "Inspeksi Kategori Genset",
		TargetType:    pm.TargetCategory,
		CategoryID:    uuidPtr(f.categoryID),
		JobTemplateID: richTmpl.ID,
		TriggerType:   pm.TriggerTimeFixed,
		IntervalValue: int32Ptr(30),
		IntervalUnit:  unitPtr(pm.UnitDay),
		LeadDays:      int32Ptr(5),
		AnchorDate:    timePtr(today),
		Priority:      pm.PriorityLow,
	})
	if err != nil {
		t.Fatalf("Create CATEGORY TIME_FIXED: %v", err)
	}

	// Verify ListActivePMTenantIDs includes tenantB.
	activeTenants, err := appDB.ListActivePMTenantIDs(context.Background())
	if err != nil {
		t.Fatalf("ListActivePMTenantIDs: %v", err)
	}
	if !slices.Contains(activeTenants, tenantB) {
		t.Fatalf("ListActivePMTenantIDs = %v, want to contain %s", activeTenants, tenantB)
	}

	// First periodic run: expects 5 WOs total:
	// - 1 from fixedSched (asset1)
	// - 1 from floatSched (asset2)
	// - 1 from meterSched (asset1)
	// - 2 from catSched (asset1, asset2)
	res1, err := store.GenerateDueWorkOrders(ctxB, nil, uuid.Nil, pm.TriggerPeriodic)
	if err != nil {
		t.Fatalf("GenerateDueWorkOrders (run 1): %v", err)
	}
	if len(res1.Generated) != 5 || res1.SkippedCount != 0 || res1.CheckedCount != 5 {
		t.Fatalf("run 1 result = generated:%d skipped:%d checked:%d, want 5/0/5",
			len(res1.Generated), res1.SkippedCount, res1.CheckedCount)
	}

	// Inspect one generated WO (from fixedSched) to verify template tasks/parts/tools, status, cost, and history.
	var fixedWOID, floatWOID uuid.UUID
	for _, g := range res1.Generated {
		if g.ScheduleID == fixedSched.ID {
			fixedWOID = g.WorkOrderID
		}
		if g.ScheduleID == floatSched.ID {
			floatWOID = g.WorkOrderID
		}
	}
	if fixedWOID == uuid.Nil || floatWOID == uuid.Nil {
		t.Fatalf("missing expected generated WOs: fixed=%s float=%s", fixedWOID, floatWOID)
	}

	if err := appDB.InTx(ctxB, func(ctx context.Context, tx db.Tx) error {
		var (
			status       string
			estCost      string
			estDuration  int32
			schedID      *uuid.UUID
			createdBy    uuid.UUID
			taskCount    int
			partCount    int
			toolCount    int
			historyCount int
		)
		if err := tx.QueryRow(ctx, `
			SELECT status, estimated_cost::text, estimated_duration_minutes, maintenance_schedule_id, created_by
			  FROM public.work_orders WHERE id = $1`, fixedWOID).Scan(
			&status, &estCost, &estDuration, &schedID, &createdBy,
		); err != nil {
			return err
		}
		if status != "DRAFT" || estCost != "150000.00" || estDuration != 120 ||
			schedID == nil || *schedID != fixedSched.ID || createdBy != f.userID {
			t.Fatalf("unexpected generated WO header: status=%s cost=%s dur=%d sched=%v createdBy=%s",
				status, estCost, estDuration, schedID, createdBy)
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM public.wo_tasks WHERE work_order_id = $1`, fixedWOID).Scan(&taskCount); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM public.wo_parts WHERE work_order_id = $1`, fixedWOID).Scan(&partCount); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM public.wo_tools WHERE work_order_id = $1`, fixedWOID).Scan(&toolCount); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM public.wo_status_history WHERE work_order_id = $1`, fixedWOID).Scan(&historyCount); err != nil {
			return err
		}
		if taskCount != 2 || partCount != 1 || toolCount != 1 || historyCount != 1 {
			t.Fatalf("unexpected WO items: tasks=%d parts=%d tools=%d history=%d, want 2/1/1/1",
				taskCount, partCount, toolCount, historyCount)
		}
		return nil
	}); err != nil {
		t.Fatalf("verify generated WO: %v", err)
	}

	// Verify schedule advancement after run 1:
	// - fixedSched: advanced by 14 days
	// - floatSched: unchanged (still today)
	// - meterSched: last_meter_value = 1460.00, next_due_meter = 2000.00
	// - catSched: advanced by 30 days
	gotFixed, err := store.Get(ctxB, fullScope, fixedSched.ID)
	if err != nil {
		t.Fatalf("Get fixedSched: %v", err)
	}
	wantFixedNext := today.AddDate(0, 0, 14)
	if gotFixed.NextDueDate == nil || !gotFixed.NextDueDate.Equal(wantFixedNext) {
		t.Fatalf("fixedSched.NextDueDate = %v, want %v", gotFixed.NextDueDate, wantFixedNext)
	}

	gotFloat, err := store.Get(ctxB, fullScope, floatSched.ID)
	if err != nil {
		t.Fatalf("Get floatSched: %v", err)
	}
	if gotFloat.NextDueDate == nil || !gotFloat.NextDueDate.Equal(today) {
		t.Fatalf("floatSched.NextDueDate = %v, want unchanged %v", gotFloat.NextDueDate, today)
	}

	gotMeter, err := store.Get(ctxB, fullScope, meterSched.ID)
	if err != nil {
		t.Fatalf("Get meterSched: %v", err)
	}
	if gotMeter.LastMeterValue == nil || *gotMeter.LastMeterValue != "1460.00" ||
		gotMeter.NextDueMeter == nil || *gotMeter.NextDueMeter != "2000.00" {
		t.Fatalf("meterSched after gen = last:%v next:%v, want 1460.00 / 2000.00",
			gotMeter.LastMeterValue, gotMeter.NextDueMeter)
	}

	gotCat, err := store.Get(ctxB, fullScope, catSched.ID)
	if err != nil {
		t.Fatalf("Get catSched: %v", err)
	}
	wantCatNext := today.AddDate(0, 0, 30)
	if gotCat.NextDueDate == nil || !gotCat.NextDueDate.Equal(wantCatNext) {
		t.Fatalf("catSched.NextDueDate = %v, want %v", gotCat.NextDueDate, wantCatNext)
	}

	// Second run immediately: idempotent!
	// - fixedSched, catSched, meterSched are no longer due
	// - floatSched is still due (same due_key) -> skipped via pm_generation_runs!
	res2, err := store.GenerateDueWorkOrders(ctxB, nil, uuid.Nil, pm.TriggerPeriodic)
	if err != nil {
		t.Fatalf("GenerateDueWorkOrders (run 2): %v", err)
	}
	if len(res2.Generated) != 0 || res2.SkippedCount != 1 {
		t.Fatalf("run 2 result = generated:%d skipped:%d, want 0/1", len(res2.Generated), res2.SkippedCount)
	}

	// Verify AdvanceFloatingOnWOCompleteTx advances floatSched when floatWO completes.
	if err := appDB.InTx(ctxB, func(ctx context.Context, tx db.Tx) error {
		return pm.AdvanceFloatingOnWOCompleteTx(ctx, tx, floatWOID)
	}); err != nil {
		t.Fatalf("AdvanceFloatingOnWOCompleteTx: %v", err)
	}
	gotFloatAfterComplete, err := store.Get(ctxB, fullScope, floatSched.ID)
	if err != nil {
		t.Fatalf("Get floatSched after complete: %v", err)
	}
	wantFloatNext := today.AddDate(0, 0, 30)
	if gotFloatAfterComplete.LastCompletedAt == nil ||
		gotFloatAfterComplete.NextDueDate == nil ||
		!gotFloatAfterComplete.NextDueDate.Equal(wantFloatNext) {
		t.Fatalf("floatSched after complete = lastCompleted:%v nextDue:%v, want non-nil / %v",
			gotFloatAfterComplete.LastCompletedAt, gotFloatAfterComplete.NextDueDate, wantFloatNext)
	}
}
