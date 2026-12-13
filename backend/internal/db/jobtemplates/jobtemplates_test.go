package jobtemplates

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestCreateInputValidateDefaultsAndNormalization(t *testing.T) {
	in := CreateInput{
		Code:        "  PM-GEN-001  ",
		Name:        "  Servis Rutin Genset 500 Jam  ",
		Description: "  Cek oli, filter, dan beban  ",
		Tasks: []TaskInput{
			{Title: "  Periksa level oli  ", Description: "  Pastikan di batas normal  "},
			{Title: "  Ganti filter solar  "},
		},
		Parts: []PartInput{
			{PartName: "  Oli Mesin 15W-40  ", PartCode: "  OLI-15W40  ", PlannedQty: "4.5", UnitCost: "85000"},
		},
		Tools: []ToolInput{
			{ToolName: "  Kunci Filter Oli  "},
		},
	}

	if err := in.Validate(); err != nil {
		t.Fatalf("Validate() unexpected error: %v", err)
	}
	if in.Code != "PM-GEN-001" {
		t.Fatalf("Code = %q, want PM-GEN-001", in.Code)
	}
	if in.Name != "Servis Rutin Genset 500 Jam" {
		t.Fatalf("Name = %q", in.Name)
	}
	if in.WOType != TypeMaintenance {
		t.Fatalf("WOType = %q, want MAINTENANCE", in.WOType)
	}
	if in.DefaultPriority != PriorityMedium {
		t.Fatalf("DefaultPriority = %q, want MEDIUM", in.DefaultPriority)
	}
	if in.Tasks[0].Seq != 1 || in.Tasks[1].Seq != 2 {
		t.Fatalf("auto-assigned task seqs = [%d, %d], want [1, 2]", in.Tasks[0].Seq, in.Tasks[1].Seq)
	}
	if in.Parts[0].PlannedQty != "4.500" || in.Parts[0].Unit != "pcs" || in.Parts[0].UnitCost != "85000.00" {
		t.Fatalf("normalized part = %+v", in.Parts[0])
	}
	if in.Tools[0].PlannedQty != 1 {
		t.Fatalf("default tool planned_qty = %d, want 1", in.Tools[0].PlannedQty)
	}
}

func TestCreateInputValidateErrors(t *testing.T) {
	nilID := uuid.Nil
	in := CreateInput{
		Code:                     "   ",
		Name:                     "Bad\x00Name",
		CategoryID:               &nilID,
		WOType:                   WOType("UNKNOWN"),
		DefaultPriority:          Priority("URGENT"),
		EstimatedDurationMinutes: -5,
		Tasks: []TaskInput{
			{Seq: 1, Title: "Step 1"},
			{Seq: 1, Title: "Step 2"},
		},
		Parts: []PartInput{
			{PartName: "", PlannedQty: "0", UnitCost: "-10", StockItemID: &nilID},
		},
		Tools: []ToolInput{
			{ToolName: "", PlannedQty: MaxToolQty + 1},
		},
	}

	err := in.Validate()
	if !errors.Is(err, ErrValidation) {
		t.Fatalf("Validate() err = %v, want ErrValidation", err)
	}
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected *ValidationError, got %T", err)
	}
	wantFields := []string{
		"code", "name", "category_id", "wo_type", "default_priority",
		"estimated_duration_minutes", "tasks[1].seq",
		"parts[0].part_name", "parts[0].planned_qty", "parts[0].unit_cost", "parts[0].stock_item_id",
		"tools[0].tool_name", "tools[0].planned_qty",
	}
	for _, f := range wantFields {
		if _, ok := ve.Fields[f]; !ok {
			t.Errorf("missing expected validation error on field %q (got %v)", f, ve.Fields)
		}
	}
}

func TestCreateInputValidateMaxPlanItemsShortCircuit(t *testing.T) {
	tasks := make([]TaskInput, MaxPlanItems+1)
	parts := make([]PartInput, MaxPlanItems+1)
	tools := make([]ToolInput, MaxPlanItems+1)

	in := CreateInput{
		Code:  "JT-BIG",
		Name:  "Too Many Items",
		Tasks: tasks,
		Parts: parts,
		Tools: tools,
	}
	err := in.Validate()
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected *ValidationError, got %v", err)
	}
	if ve.Fields["tasks"] != "too_many" || ve.Fields["parts"] != "too_many" || ve.Fields["tools"] != "too_many" {
		t.Fatalf("expected too_many errors, got %v", ve.Fields)
	}
	if len(ve.Fields) != 3 {
		t.Fatalf("expected short-circuit with 3 field errors, got %d: %v", len(ve.Fields), ve.Fields)
	}
}

func TestUpdateInputValidateVersionAndLengths(t *testing.T) {
	in := UpdateInput{
		Version:     0,
		Code:        strings.Repeat("A", maxCodeRunes+1),
		Name:        strings.Repeat("B", maxNameRunes+1),
		Description: strings.Repeat("C", maxDescriptionRunes+1),
	}
	err := in.Validate()
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected *ValidationError, got %v", err)
	}
	for _, f := range []string{"version", "code", "name", "description"} {
		if _, ok := ve.Fields[f]; !ok {
			t.Errorf("missing validation error on %q: %v", f, ve.Fields)
		}
	}
}
