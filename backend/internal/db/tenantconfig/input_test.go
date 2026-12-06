package tenantconfig

import (
	"testing"

	"github.com/google/uuid"
)

func TestConditionValidate(t *testing.T) {
	ok := ConditionInput{Code: "BAIK", Name: "  Baik   sekali ", Severity: 0}
	if errs := ok.Validate(true); len(errs) != 0 {
		t.Fatalf("valid input: %v", errs)
	}
	if got := ok.Normalize().Name; got != "Baik sekali" {
		t.Errorf("Normalize name = %q", got)
	}
	bad := ConditionInput{Code: "baik", Name: "", Severity: 101}
	errs := bad.Validate(true)
	for field, want := range map[string]string{"code": "invalid_format", "name": "required", "severity": "out_of_range"} {
		if errs[field] != want {
			t.Errorf("%s = %q, want %q", field, errs[field], want)
		}
	}
	// On update the code is not editable, so it is not checked.
	if errs := (ConditionInput{Name: "Baik"}).Validate(false); len(errs) != 0 {
		t.Errorf("update without code: %v", errs)
	}
	if errs := (ConditionInput{Code: "BAIK", Name: "a\u200bb"}).Validate(true); errs["name"] != "invalid_characters" {
		t.Errorf("zero width space: %v", errs)
	}
}

func TestFailureCodeValidate(t *testing.T) {
	parent := uuid.New()
	tests := []struct {
		name  string
		in    FailureCodeInput
		field string
		want  string
	}{
		{"symptom", FailureCodeInput{Kind: KindSymptom, Code: "G01", Name: "Mati total"}, "", ""},
		{"cause", FailureCodeInput{Kind: KindCause, ParentID: &parent, Code: "C1", Name: "Kabel putus"}, "", ""},
		{"symptom with parent", FailureCodeInput{Kind: KindSymptom, ParentID: &parent, Code: "G01", Name: "x"}, "parent_id", "not_allowed"},
		{"action without parent", FailureCodeInput{Kind: KindAction, Code: "A1", Name: "x"}, "parent_id", "required"},
		{"bad kind", FailureCodeInput{Kind: "OTHER", Code: "A1", Name: "x"}, "kind", "invalid"},
		{"bad code", FailureCodeInput{Kind: KindSymptom, Code: "A 1", Name: "x"}, "code", "invalid_format"},
		{"empty name", FailureCodeInput{Kind: KindSymptom, Code: "A1"}, "name", "required"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			errs := tt.in.Validate(true)
			if tt.field == "" {
				if len(errs) != 0 {
					t.Fatalf("errs = %v", errs)
				}
				return
			}
			if errs[tt.field] != tt.want {
				t.Fatalf("errs = %v, want %s=%s", errs, tt.field, tt.want)
			}
		})
	}
	// Kind and parent are fixed after create, so update does not check them.
	if errs := (FailureCodeInput{Code: "G01", Name: "x"}).Validate(false); len(errs) != 0 {
		t.Errorf("update: %v", errs)
	}
}
