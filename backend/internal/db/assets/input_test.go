package assets

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func valid() Input {
	return Input{Name: "Laptop", CategoryID: uuid.New(), LocationID: uuid.New(), DepartmentID: uuid.New()}
}

func strOf[T any](v T) *T { return &v }

func TestValidate(t *testing.T) {
	zero := uuid.Nil
	tests := []struct {
		name     string
		mutate   func(*Input)
		creating bool
		field    string // expected error field, "" means valid
		code     string
	}{
		{"valid", func(*Input) {}, true, "", ""},
		{"name missing", func(in *Input) { in.Name = "  " }, true, "name", "required"},
		{"name has zero width space", func(in *Input) { in.Name = "Lap" + string(rune(0x200b)) + "top" }, true, "name", "invalid_characters"},
		{"name too long", func(in *Input) { in.Name = strings.Repeat("a", maxNameLen+1) }, true, "name", "too_long"},
		{"category required on create", func(in *Input) { in.CategoryID = uuid.Nil }, true, "category_id", "required"},
		{"category ignored on update", func(in *Input) { in.CategoryID = uuid.Nil }, false, "", ""},
		{"location required", func(in *Input) { in.LocationID = uuid.Nil }, true, "location_id", "required"},
		{"department required", func(in *Input) { in.DepartmentID = uuid.Nil }, true, "department_id", "required"},
		{"nil custodian", func(in *Input) { in.CustodianID = &zero }, true, "custodian_employee_id", "invalid"},
		{"unknown status", func(in *Input) { in.Status = "RUSAK" }, true, "status", "invalid"},
		{"cost ok", func(in *Input) { in.Cost = strOf("1500000.50") }, true, "", ""},
		{"cost negative", func(in *Input) { in.Cost = strOf("-1") }, true, "acquisition_cost", "invalid_format"},
		{"cost exponent", func(in *Input) { in.Cost = strOf("1e3") }, true, "acquisition_cost", "invalid_format"},
		{"cost three decimals", func(in *Input) { in.Cost = strOf("1.234") }, true, "acquisition_cost", "invalid_format"},
		{"date ok", func(in *Input) { in.AcquiredAt = strOf("2026-02-28") }, true, "", ""},
		{"date impossible", func(in *Input) { in.AcquiredAt = strOf("2026-02-30") }, true, "acquired_at", "invalid_format"},
		{"date not padded", func(in *Input) { in.AcquiredAt = strOf("2026-2-3") }, true, "acquired_at", "invalid_format"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := valid()
			tt.mutate(&in)
			errs := in.Validate(tt.creating)
			if tt.field == "" {
				if len(errs) != 0 {
					t.Fatalf("errors = %v, want none", errs)
				}
				return
			}
			if errs[tt.field] != tt.code {
				t.Errorf("errors = %v, want %s=%s", errs, tt.field, tt.code)
			}
		})
	}
}

func TestNormalizeDefaultsStatusAndCollapsesSpaces(t *testing.T) {
	got := Input{Name: "  Mesin   Bubut  "}.Normalize()
	if got.Name != "Mesin Bubut" || got.Status != StatusActive {
		t.Errorf("Normalize = %q, %q", got.Name, got.Status)
	}
}

func TestReservedStatuses(t *testing.T) {
	for _, s := range []string{StatusRepair, StatusLoaned, StatusLost, StatusWrittenOff} {
		if !reserved(s) {
			t.Errorf("%s should be reserved", s)
		}
	}
	for _, s := range []string{StatusOrdered, StatusActive, StatusIdle} {
		if reserved(s) {
			t.Errorf("%s should be settable by hand", s)
		}
	}
}
