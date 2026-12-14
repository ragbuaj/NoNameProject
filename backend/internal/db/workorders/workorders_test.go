package workorders

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

func TestStateMachineTransitions(t *testing.T) {
	allowed := []struct {
		from Status
		to   Status
	}{
		{StatusDraft, StatusMenungguApproval},
		{StatusMenungguApproval, StatusDisetujui},
		{StatusMenungguApproval, StatusDraft},
		{StatusDisetujui, StatusDijadwalkan},
		{StatusDisetujui, StatusMenungguApproval},
		{StatusDijadwalkan, StatusDikerjakan},
		{StatusDijadwalkan, StatusMenungguApproval},
		{StatusDikerjakan, StatusSelesai},
		{StatusDikerjakan, StatusDitunda},
		{StatusDitunda, StatusDikerjakan},
		{StatusSelesai, StatusDitutup},
	}

	allStatuses := []Status{
		StatusDraft,
		StatusMenungguApproval,
		StatusDisetujui,
		StatusDijadwalkan,
		StatusDikerjakan,
		StatusDitunda,
		StatusSelesai,
		StatusDitutup,
	}

	allowedSet := make(map[[2]Status]bool, len(allowed))
	for _, a := range allowed {
		allowedSet[[2]Status{a.from, a.to}] = true
	}

	for _, from := range allStatuses {
		if !from.Valid() {
			t.Fatalf("expected %s to be valid", from)
		}
		for _, to := range allStatuses {
			want := allowedSet[[2]Status{from, to}]
			if got := CanTransition(from, to); got != want {
				t.Errorf("CanTransition(%s, %s) = %v, want %v", from, to, got, want)
			}
		}
	}

	if got := AllowedTransitions(StatusDitutup); len(got) != 0 {
		t.Errorf("DITUTUP should have no outgoing transitions, got %v", got)
	}

	// Ensure AllowedTransitions returns a defensive copy.
	next := AllowedTransitions(StatusDraft)
	if !slices.Equal(next, []Status{StatusMenungguApproval}) {
		t.Fatalf("unexpected DRAFT transitions: %v", next)
	}
	next[0] = StatusDitutup
	if !CanTransition(StatusDraft, StatusMenungguApproval) {
		t.Fatal("mutating AllowedTransitions result corrupted state machine")
	}
}

func TestIsMaterialChange(t *testing.T) {
	approvedCost := "1000.00"
	vendorA := uuid.New()
	vendorB := uuid.New()
	compA := uuid.New()
	toolA := uuid.New()
	empA := uuid.New()

	base := WorkOrderDetail{
		WorkOrder: WorkOrder{
			Priority:              PriorityMedium,
			ExecutorType:          ExecutorInternal,
			EstimatedCost:         "1000.00",
			ApprovedEstimatedCost: &approvedCost,
		},
		Parts: []Part{
			{
				PartName:         "Bearing 6205",
				PartCode:         "BRG-6205",
				AssetComponentID: &compA,
				PlannedQty:       "2.000",
				UnitCost:         "100.00",
			},
		},
		Tools: []Tool{
			{
				ToolName:    "Torque Wrench",
				ToolAssetID: &toolA,
				PlannedQty:  1,
			},
		},
		Labor: []Labor{
			{
				EmployeeID:     &empA,
				RoleLabel:      "Technician",
				PlannedMinutes: 120,
				HourlyRate:     "50.00",
			},
		},
	}

	clone := func(d WorkOrderDetail) WorkOrderDetail {
		out := d
		out.Parts = slices.Clone(d.Parts)
		out.Tools = slices.Clone(d.Tools)
		out.Labor = slices.Clone(d.Labor)
		return out
	}

	t.Run("identical plan is not material", func(t *testing.T) {
		after := clone(base)
		if IsMaterialChange(base, after) {
			t.Fatal("expected identical plan not to trigger material change")
		}
	})

	t.Run("lower cost and lower priority is not material", func(t *testing.T) {
		after := clone(base)
		after.EstimatedCost = "900.00"
		after.Priority = PriorityLow
		if IsMaterialChange(base, after) {
			t.Fatal("expected lower cost/priority not to trigger material change")
		}
	})

	t.Run("exact decimal cost increase by 0.01 is material", func(t *testing.T) {
		after := clone(base)
		after.EstimatedCost = "1000.01"
		if !IsMaterialChange(base, after) {
			t.Fatal("expected +0.01 cost increase to trigger material change")
		}
	})

	t.Run("exact large decimal cost increase is material", func(t *testing.T) {
		bigApproved := "99999999999999.00"
		b := clone(base)
		b.EstimatedCost = bigApproved
		b.ApprovedEstimatedCost = &bigApproved
		a := clone(b)
		a.EstimatedCost = "99999999999999.01"
		if !IsMaterialChange(b, a) {
			t.Fatal("expected exact big.Rat comparison to detect 0.01 increase on large decimal")
		}
	})

	t.Run("priority escalation is material", func(t *testing.T) {
		after := clone(base)
		after.Priority = PriorityHigh
		if !IsMaterialChange(base, after) {
			t.Fatal("expected priority increase to trigger material change")
		}
	})

	t.Run("executor type change is material", func(t *testing.T) {
		after := clone(base)
		after.ExecutorType = ExecutorVendor
		after.VendorID = &vendorA
		if !IsMaterialChange(base, after) {
			t.Fatal("expected executor type change to trigger material change")
		}
	})

	t.Run("vendor change is material", func(t *testing.T) {
		b := clone(base)
		b.ExecutorType = ExecutorVendor
		b.VendorID = &vendorA
		a := clone(b)
		a.VendorID = &vendorB
		if !IsMaterialChange(b, a) {
			t.Fatal("expected vendor change to trigger material change")
		}
	})

	t.Run("added part is material", func(t *testing.T) {
		after := clone(base)
		after.Parts = append(after.Parts, Part{
			PartName:   "Seal Kit",
			PlannedQty: "1.000",
			UnitCost:   "0.00",
		})
		if !IsMaterialChange(base, after) {
			t.Fatal("expected added part to trigger material change")
		}
	})

	t.Run("increased part qty is material", func(t *testing.T) {
		after := clone(base)
		after.Parts[0].PlannedQty = "2.500"
		if !IsMaterialChange(base, after) {
			t.Fatal("expected increased part qty to trigger material change")
		}
	})

	t.Run("increased part unit cost is material", func(t *testing.T) {
		after := clone(base)
		after.Parts[0].UnitCost = "105.00"
		if !IsMaterialChange(base, after) {
			t.Fatal("expected increased part unit cost to trigger material change")
		}
	})

	t.Run("added tool is material", func(t *testing.T) {
		after := clone(base)
		after.Tools = append(after.Tools, Tool{
			ToolName:   "Multimeter",
			PlannedQty: 1,
		})
		if !IsMaterialChange(base, after) {
			t.Fatal("expected added tool to trigger material change")
		}
	})

	t.Run("increased labor minutes is material", func(t *testing.T) {
		after := clone(base)
		after.Labor[0].PlannedMinutes = 150
		if !IsMaterialChange(base, after) {
			t.Fatal("expected increased labor minutes to trigger material change")
		}
	})

	t.Run("increased labor hourly rate is material", func(t *testing.T) {
		after := clone(base)
		after.Labor[0].HourlyRate = "60.00"
		if !IsMaterialChange(base, after) {
			t.Fatal("expected increased labor hourly rate to trigger material change")
		}
	})

	t.Run("wo_type, emergency, duration, assigned employee, task edit, part unit, new labor are material", func(t *testing.T) {
		after := clone(base)
		after.WOType = TypeMaintenance
		if !IsMaterialChange(base, after) {
			t.Fatal("expected WOType change to be material")
		}

		after = clone(base)
		after.IsEmergency = true
		if !IsMaterialChange(base, after) {
			t.Fatal("expected IsEmergency change to be material")
		}

		after = clone(base)
		after.EstimatedDurationMinutes = 60
		if !IsMaterialChange(base, after) {
			t.Fatal("expected EstimatedDurationMinutes increase to be material")
		}

		otherEmp := uuid.New()
		after = clone(base)
		after.AssignedEmployeeID = &otherEmp
		if !IsMaterialChange(base, after) {
			t.Fatal("expected AssignedEmployeeID change to be material")
		}

		after = clone(base)
		after.Tasks = []Task{{Seq: 1, Title: "New task"}}
		if !IsMaterialChange(base, after) {
			t.Fatal("expected added task to be material")
		}

		after = clone(base)
		after.Parts[0].Unit = "box"
		if !IsMaterialChange(base, after) {
			t.Fatal("expected part unit change to be material")
		}

		after = clone(base)
		after.Labor = []Labor{{EmployeeID: &otherEmp, RoleLabel: "Technician", PlannedMinutes: 60, HourlyRate: "50.00"}}
		if !IsMaterialChange(base, after) {
			t.Fatal("expected new labor employee line to be material")
		}
	})
}

func TestCreateInputValidation(t *testing.T) {
	assetID := uuid.New()
	empID := uuid.New()
	vendorID := uuid.New()
	now := time.Now().UTC()
	earlier := now.Add(-time.Hour)

	t.Run("valid minimal input applies defaults", func(t *testing.T) {
		in := CreateInput{
			AssetID: assetID,
			Title:   "  Ganti Bearing Pompa  ",
			WOType:  TypeRepair,
			Tasks:   []TaskInput{{Title: "Bongkar casing"}},
			Parts:   []PartInput{{PartName: "Bearing 6205", PlannedQty: "2"}},
			Tools:   []ToolInput{{ToolName: "Puller"}},
		}
		if err := in.Validate(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if in.Priority != PriorityMedium {
			t.Errorf("Priority = %s, want MEDIUM", in.Priority)
		}
		if in.ExecutorType != ExecutorInternal {
			t.Errorf("ExecutorType = %s, want INTERNAL", in.ExecutorType)
		}
		if in.EstimatedCost != "0.00" {
			t.Errorf("EstimatedCost = %s, want 0.00", in.EstimatedCost)
		}
		if in.HoldTimeoutHours != DefaultHoldTimeoutHours {
			t.Errorf("HoldTimeoutHours = %d, want %d", in.HoldTimeoutHours, DefaultHoldTimeoutHours)
		}
		if in.Tasks[0].Seq != 1 {
			t.Errorf("Tasks[0].Seq = %d, want 1", in.Tasks[0].Seq)
		}
		if in.Parts[0].PlannedQty != "2.000" || in.Parts[0].Unit != "pcs" || in.Parts[0].UnitCost != "0.00" {
			t.Errorf("unexpected normalized part: %+v", in.Parts[0])
		}
		if in.Tools[0].PlannedQty != 1 {
			t.Errorf("Tools[0].PlannedQty = %d, want 1", in.Tools[0].PlannedQty)
		}
	})

	t.Run("rejects executor mismatch and bad schedule", func(t *testing.T) {
		in := CreateInput{
			AssetID:            assetID,
			Title:              "Servis",
			WOType:             TypeMaintenance,
			ExecutorType:       ExecutorInternal,
			AssignedEmployeeID: &empID,
			VendorID:           &vendorID,
			ScheduledStart:     &now,
			ScheduledEnd:       &earlier,
			EstimatedCost:      "-10",
		}
		err := in.Validate()
		if !errors.Is(err, ErrValidation) {
			t.Fatalf("expected ErrValidation, got %v", err)
		}
		var ve *ValidationError
		if !errors.As(err, &ve) {
			t.Fatalf("expected *ValidationError, got %T", err)
		}
		for _, k := range []string{"vendor_id", "scheduled_end", "estimated_cost"} {
			if _, ok := ve.Fields[k]; !ok {
				t.Errorf("expected validation error for %q, got %v", k, ve.Fields)
			}
		}
	})

	t.Run("rejects duplicate task seq and zero part qty", func(t *testing.T) {
		in := CreateInput{
			AssetID: assetID,
			Title:   "Inspeksi",
			WOType:  TypeInspection,
			Tasks: []TaskInput{
				{Seq: 1, Title: "Step A"},
				{Seq: 1, Title: "Step B"},
			},
			Parts: []PartInput{
				{PartName: "Oli", PlannedQty: "0"},
			},
		}
		err := in.Validate()
		var ve *ValidationError
		if !errors.As(err, &ve) {
			t.Fatalf("expected *ValidationError, got %v", err)
		}
		if ve.Fields["tasks[1].seq"] != "duplicate" {
			t.Errorf("expected duplicate seq error, got %v", ve.Fields)
		}
		if ve.Fields["parts[0].planned_qty"] != "invalid" {
			t.Errorf("expected invalid planned_qty error, got %v", ve.Fields)
		}
	})

	t.Run("defaults estimated_cost from plan total and rejects below_plan_total", func(t *testing.T) {
		in := CreateInput{
			AssetID: assetID,
			Title:   "Overhaul",
			WOType:  TypeRepair,
			Parts:   []PartInput{{PartName: "Seal", PlannedQty: "2", UnitCost: "50000"}},
			Labor:   []LaborInput{{RoleLabel: "Tech", PlannedMinutes: 90, HourlyRate: "100000"}},
		}
		if err := in.Validate(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if in.EstimatedCost != "250000.00" {
			t.Fatalf("EstimatedCost = %s, want 250000.00", in.EstimatedCost)
		}

		inLow := CreateInput{
			AssetID:       assetID,
			Title:         "Overhaul",
			WOType:        TypeRepair,
			EstimatedCost: "200000.00",
			Parts:         []PartInput{{PartName: "Seal", PlannedQty: "2", UnitCost: "50000"}},
			Labor:         []LaborInput{{RoleLabel: "Tech", PlannedMinutes: 90, HourlyRate: "100000"}},
		}
		err := inLow.Validate()
		var ve *ValidationError
		if !errors.As(err, &ve) || ve.Fields["estimated_cost"] != "below_plan_total" {
			t.Fatalf("expected estimated_cost=below_plan_total, got %v", err)
		}
	})

	t.Run("caps tool qty and labor minutes", func(t *testing.T) {
		in := CreateInput{
			AssetID: assetID,
			Title:   "Overhaul",
			WOType:  TypeRepair,
			Tools:   []ToolInput{{ToolName: "Wrench", PlannedQty: MaxToolQty + 1}},
			Labor:   []LaborInput{{RoleLabel: "Tech", PlannedMinutes: MaxEstimatedDuration + 1}},
		}
		err := in.Validate()
		var ve *ValidationError
		if !errors.As(err, &ve) {
			t.Fatalf("expected ValidationError, got %v", err)
		}
		if ve.Fields["tools[0].planned_qty"] != "out_of_range" {
			t.Errorf("expected tools[0].planned_qty=out_of_range, got %v", ve.Fields)
		}
		if ve.Fields["labor[0].planned_minutes"] != "out_of_range" {
			t.Errorf("expected labor[0].planned_minutes=out_of_range, got %v", ve.Fields)
		}
	})
}

func TestHoldTimeoutArgs(t *testing.T) {
	args := HoldTimeoutArgs{
		Job:         tenant.Job{TenantID: tenant.MustParse(uuid.NewString())},
		WorkOrderID: uuid.New(),
		HoldSeq:     2,
	}
	if args.Kind() != "wo_hold_timeout" {
		t.Fatalf("Kind() = %q, want wo_hold_timeout", args.Kind())
	}
	opts := args.InsertOpts()
	if opts.MaxAttempts != workerMaxAttempts || !opts.UniqueOpts.ByArgs {
		t.Fatalf("unexpected InsertOpts: %+v", opts)
	}
}

func TestRetroactiveStatusValid(t *testing.T) {
	for _, s := range []RetroactiveStatus{RetroRequired, RetroPending, RetroApproved, RetroRejected} {
		if !s.Valid() {
			t.Errorf("expected %s to be valid", s)
		}
	}
	for _, s := range []RetroactiveStatus{"", "UNKNOWN", "DRAFT"} {
		if s.Valid() {
			t.Errorf("expected %q to be invalid", s)
		}
	}
}

func TestCreateInputEmergencyValidation(t *testing.T) {
	assetID := uuid.New()

	t.Run("emergency requires reason", func(t *testing.T) {
		in := CreateInput{
			AssetID:     assetID,
			Title:       "Perbaikan Darurat",
			WOType:      TypeRepair,
			IsEmergency: true,
		}
		err := in.Validate()
		var ve *ValidationError
		if !errors.As(err, &ve) || ve.Fields["emergency_reason"] != "required" {
			t.Fatalf("expected emergency_reason=required, got %v", err)
		}
	})

	t.Run("emergency reason too long or control chars", func(t *testing.T) {
		inLong := CreateInput{
			AssetID:         assetID,
			Title:           "Perbaikan Darurat",
			WOType:          TypeRepair,
			IsEmergency:     true,
			EmergencyReason: strings.Repeat("a", maxReasonRunes+1),
		}
		err := inLong.Validate()
		var ve *ValidationError
		if !errors.As(err, &ve) || ve.Fields["emergency_reason"] != "too_long" {
			t.Fatalf("expected emergency_reason=too_long, got %v", err)
		}

		inCtrl := CreateInput{
			AssetID:         assetID,
			Title:           "Perbaikan Darurat",
			WOType:          TypeRepair,
			IsEmergency:     true,
			EmergencyReason: "alasan\x07invalid",
		}
		err = inCtrl.Validate()
		ve = nil
		if !errors.As(err, &ve) || ve.Fields["emergency_reason"] != "invalid_characters" {
			t.Fatalf("expected emergency_reason=invalid_characters, got %v", err)
		}
	})

	t.Run("normal WO rejects emergency_reason", func(t *testing.T) {
		in := CreateInput{
			AssetID:         assetID,
			Title:           "Perbaikan Normal",
			WOType:          TypeRepair,
			IsEmergency:     false,
			EmergencyReason: "Tidak boleh diisi",
		}
		err := in.Validate()
		var ve *ValidationError
		if !errors.As(err, &ve) || ve.Fields["emergency_reason"] != "forbidden_for_normal" {
			t.Fatalf("expected emergency_reason=forbidden_for_normal, got %v", err)
		}
	})

	t.Run("valid emergency input trims reason", func(t *testing.T) {
		in := CreateInput{
			AssetID:         assetID,
			Title:           "Perbaikan Darurat",
			WOType:          TypeRepair,
			IsEmergency:     true,
			EmergencyReason: "  Pipa uap bocor  ",
		}
		if err := in.Validate(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if in.EmergencyReason != "Pipa uap bocor" {
			t.Fatalf("EmergencyReason = %q, want trimmed", in.EmergencyReason)
		}
	})
}

func TestCalcRatioPct(t *testing.T) {
	cases := []struct {
		emg, total int
		want       float64
	}{
		{0, 0, 0},
		{0, 5, 0},
		{1, 3, 33.33},
		{2, 3, 66.67},
		{1, 4, 25},
		{3, 3, 100},
	}
	for _, tc := range cases {
		if got := calcRatioPct(tc.emg, tc.total); got != tc.want {
			t.Errorf("calcRatioPct(%d, %d) = %v, want %v", tc.emg, tc.total, got, tc.want)
		}
	}
}

func TestCreateInputValidateBeforeTemplate(t *testing.T) {
	assetID := uuid.New()
	templateID := uuid.New()

	t.Run("allows omitted template-defaulted fields without mutating them", func(t *testing.T) {
		in := CreateInput{
			AssetID:       assetID,
			JobTemplateID: &templateID,
			Title:         "  PM Pompa Bulanan  ",
		}
		if err := in.ValidateBeforeTemplate(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if in.Title != "PM Pompa Bulanan" {
			t.Errorf("Title = %q, want trimmed", in.Title)
		}
		if in.WOType != "" {
			t.Errorf("WOType = %q, want empty", in.WOType)
		}
		if in.Priority != "" {
			t.Errorf("Priority = %q, want empty", in.Priority)
		}
		if in.EstimatedCost != "" {
			t.Errorf("EstimatedCost = %q, want empty", in.EstimatedCost)
		}
		if in.HoldTimeoutHours != 0 {
			t.Errorf("HoldTimeoutHours = %d, want 0", in.HoldTimeoutHours)
		}

		// Simulate template hydration followed by full Validate().
		in.WOType = TypeMaintenance
		in.Priority = PriorityHigh
		in.Parts = []PartInput{
			{PartName: "Seal Kit", PlannedQty: "2", UnitCost: "75000"},
		}
		if err := in.Validate(); err != nil {
			t.Fatalf("post-template Validate() error: %v", err)
		}
		if in.EstimatedCost != "150000.00" {
			t.Errorf("EstimatedCost = %q, want 150000.00", in.EstimatedCost)
		}
		if in.HoldTimeoutHours != DefaultHoldTimeoutHours {
			t.Errorf("HoldTimeoutHours = %d, want %d", in.HoldTimeoutHours, DefaultHoldTimeoutHours)
		}
		if in.ExecutorType != ExecutorInternal {
			t.Errorf("ExecutorType = %q, want %q", in.ExecutorType, ExecutorInternal)
		}
	})

	t.Run("rejects invalid explicit fields and executor mismatches before template", func(t *testing.T) {
		vendorID := uuid.New()
		in := CreateInput{
			AssetID:          assetID,
			JobTemplateID:    &templateID,
			Title:            "PM Pompa",
			WOType:           WOType("BOGUS"),
			Priority:         Priority("BOGUS"),
			EstimatedCost:    "-10",
			HoldTimeoutHours: MaxHoldTimeoutHours + 1,
			VendorID:         &vendorID,
		}
		err := in.ValidateBeforeTemplate()
		var ve *ValidationError
		if !errors.As(err, &ve) {
			t.Fatalf("expected ValidationError, got %v", err)
		}
		for field, want := range map[string]string{
			"wo_type":            "invalid",
			"priority":           "invalid",
			"estimated_cost":     "invalid",
			"hold_timeout_hours": "out_of_range",
			"vendor_id":          "forbidden_for_internal",
		} {
			if ve.Fields[field] != want {
				t.Errorf("Fields[%q] = %q, want %q (all: %+v)", field, ve.Fields[field], want, ve.Fields)
			}
		}
	})
}

func TestExecutionEnumsAndCompletionError(t *testing.T) {
	if !PhotoPhaseBefore.Valid() || !PhotoPhaseAfter.Valid() || PhotoPhase("DURING").Valid() {
		t.Fatal("unexpected PhotoPhase.Valid result")
	}
	if !ComponentActionInstall.Valid() || !ComponentActionRemove.Valid() || ComponentAction("SWAP").Valid() {
		t.Fatal("unexpected ComponentAction.Valid result")
	}
	if !TimerActionStart.Valid() || !TimerActionPause.Valid() || TimerAction("STOP").Valid() {
		t.Fatal("unexpected TimerAction.Valid result")
	}

	ce := &CompletionError{Reasons: []string{"tasks_incomplete", "condition_required"}}
	if !errors.Is(ce, ErrCompletionUnmet) {
		t.Fatalf("CompletionError must unwrap to ErrCompletionUnmet")
	}
	if !strings.Contains(ce.Error(), "tasks_incomplete") || !strings.Contains(ce.Error(), "condition_required") {
		t.Fatalf("unexpected CompletionError string: %q", ce.Error())
	}
}

func TestRecordActualPartInputValidation(t *testing.T) {
	partID := uuid.New()

	t.Run("unplanned part requires name and positive qty and applies defaults", func(t *testing.T) {
		in := RecordActualPartInput{
			PartName:  "  Seal O-Ring  ",
			ActualQty: "2.5",
		}
		if err := in.Validate(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if in.PartName != "Seal O-Ring" || in.ActualQty != "2.500" || in.Unit != "pcs" || in.UnitCost != "0.00" {
			t.Fatalf("unexpected normalized input: %+v", in)
		}

		bad := RecordActualPartInput{ActualQty: "0"}
		err := bad.Validate()
		var ve *ValidationError
		if !errors.As(err, &ve) || ve.Fields["part_name"] != "required" || ve.Fields["actual_qty"] != "invalid" {
			t.Fatalf("expected part_name=required and actual_qty=invalid, got %v", err)
		}
	})

	t.Run("planned part allows zero actual_qty and rejects invalid component_action", func(t *testing.T) {
		in := RecordActualPartInput{
			PartID:    &partID,
			ActualQty: "0",
		}
		if err := in.Validate(); err != nil {
			t.Fatalf("unexpected error for zero actual_qty on existing part: %v", err)
		}
		if in.ActualQty != "0.000" {
			t.Fatalf("ActualQty = %q, want 0.000", in.ActualQty)
		}

		bad := RecordActualPartInput{
			PartID:          &partID,
			ActualQty:       "1",
			ComponentAction: ComponentAction("BOGUS"),
		}
		err := bad.Validate()
		var ve *ValidationError
		if !errors.As(err, &ve) || ve.Fields["component_action"] != "invalid" {
			t.Fatalf("expected component_action=invalid, got %v", err)
		}
	})

	t.Run("unplanned part with component_action requires asset_component_id", func(t *testing.T) {
		bad := RecordActualPartInput{
			PartName:        "Motor",
			ActualQty:       "1",
			ComponentAction: ComponentActionInstall,
		}
		err := bad.Validate()
		var ve *ValidationError
		if !errors.As(err, &ve) || ve.Fields["asset_component_id"] != "required" {
			t.Fatalf("expected asset_component_id=required, got %v", err)
		}
	})
}

func TestRecordActualLaborAndTimerValidation(t *testing.T) {
	in := RecordActualLaborInput{
		RoleLabel:     "  Teknisi Listrik  ",
		ActualMinutes: 45,
	}
	if err := in.Validate(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if in.RoleLabel != "Teknisi Listrik" || in.HourlyRate != "0.00" {
		t.Fatalf("unexpected normalized labor: %+v", in)
	}

	badLabor := RecordActualLaborInput{ActualMinutes: MaxEstimatedDuration + 1, HourlyRate: "-5"}
	err := badLabor.Validate()
	var ve *ValidationError
	if !errors.As(err, &ve) || ve.Fields["actual_minutes"] != "out_of_range" || ve.Fields["hourly_rate"] != "invalid" {
		t.Fatalf("unexpected labor validation error: %v", err)
	}

	badTimer := LaborTimerInput{Action: TimerAction("INVALID")}
	err = badTimer.Validate()
	ve = nil
	if !errors.As(err, &ve) || ve.Fields["action"] != "invalid" {
		t.Fatalf("expected action=invalid, got %v", err)
	}
}

func TestCreatePhotoInputValidation(t *testing.T) {
	ok := CreatePhotoInput{
		Phase:       PhotoPhaseBefore,
		FileName:    "  before.jpg  ",
		ContentType: "image/jpeg",
		SizeBytes:   1024,
	}
	if err := ok.Validate(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ok.FileName != "before.jpg" {
		t.Fatalf("FileName = %q, want trimmed", ok.FileName)
	}

	bad := CreatePhotoInput{
		Phase:       PhotoPhase("DURING"),
		FileName:    "",
		ContentType: "application/pdf",
		SizeBytes:   MaxPhotoBytes + 1,
	}
	err := bad.Validate()
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected ValidationError, got %v", err)
	}
	for field, want := range map[string]string{
		"phase":        "invalid",
		"file_name":    "required",
		"content_type": "not_allowed",
		"size_bytes":   "too_large",
	} {
		if ve.Fields[field] != want {
			t.Errorf("Fields[%q] = %q, want %q", field, ve.Fields[field], want)
		}
	}

	mismatch := CreatePhotoInput{
		Phase:       PhotoPhaseAfter,
		FileName:    "../dir/photo.png",
		ContentType: "image/jpeg",
		SizeBytes:   512,
	}
	err = mismatch.Validate()
	ve = nil
	if !errors.As(err, &ve) || ve.Fields["file_name"] != "extension_mismatch" {
		t.Fatalf("expected file_name=extension_mismatch, got %v", err)
	}
	if mismatch.FileName != "photo.png" {
		t.Errorf("expected sanitized FileName photo.png, got %q", mismatch.FileName)
	}
}

func TestUpdateExecutionInputValidation(t *testing.T) {
	symID := uuid.New()
	causeID := uuid.New()
	actID := uuid.New()

	if err := (&UpdateExecutionInput{Version: 1, FailureCauseID: &causeID}).Validate(); !errors.Is(err, ErrInvalidFailureHierarchy) {
		t.Fatalf("cause without symptom = %v, want ErrInvalidFailureHierarchy", err)
	}
	if err := (&UpdateExecutionInput{Version: 1, FailureSymptomID: &symID, FailureActionID: &actID}).Validate(); !errors.Is(err, ErrInvalidFailureHierarchy) {
		t.Fatalf("action without cause = %v, want ErrInvalidFailureHierarchy", err)
	}
	ok := UpdateExecutionInput{
		Version:          1,
		FailureSymptomID: &symID,
		FailureCauseID:   &causeID,
		FailureActionID:  &actID,
		CompletionNotes:  "  Bearing diganti dan diuji normal  ",
	}
	if err := ok.Validate(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ok.CompletionNotes != "Bearing diganti dan diuji normal" {
		t.Fatalf("CompletionNotes = %q, want trimmed", ok.CompletionNotes)
	}
}
