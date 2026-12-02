package employees

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestInputValidate(t *testing.T) {
	ok := Input{SiteID: uuid.New(), DepartmentID: uuid.New(), EmployeeNo: "2020/001", Name: " Budi ", Position: ""}
	if errs := ok.Validate(); len(errs) != 0 {
		t.Fatalf("valid input = %v", errs)
	}
	cases := []struct {
		name, field, code string
		change            func(*Input)
	}{
		{"no site", "site_id", "required", func(in *Input) { in.SiteID = uuid.Nil }},
		{"no department", "department_id", "required", func(in *Input) { in.DepartmentID = uuid.Nil }},
		{"bad number", "employee_no", "invalid_format", func(in *Input) { in.EmployeeNo = "/1" }},
		{"blank name", "name", "required", func(in *Input) { in.Name = "  " }},
		{"long name", "name", "too_long", func(in *Input) { in.Name = strings.Repeat("a", 201) }},
		{"bidi override", "name", "invalid_characters", func(in *Input) { in.Name = "Bu\u202edi" }},
		{"zero width", "position", "invalid_characters", func(in *Input) { in.Position = "St\u200baf" }},
		{"long position", "position", "too_long", func(in *Input) { in.Position = strings.Repeat("a", 101) }},
	}
	for _, c := range cases {
		in := ok
		c.change(&in)
		if got := in.Validate()[c.field]; got != c.code {
			t.Errorf("%s: %s = %q, want %q", c.name, c.field, got, c.code)
		}
	}
}
