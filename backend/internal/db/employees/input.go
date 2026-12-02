package employees

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Same rules as the CHECK constraints in 00005_employees.sql, checked here
// first so the API can say which field is wrong. "/" is allowed because HR
// numbers often look like 2020/001.
var employeeNoPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,49}$`)

const (
	maxNameLen     = 200
	maxPositionLen = 100
)

// Input is what a client may set on an employee. The company is fixed at
// creation and passed separately.
type Input struct {
	SiteID       uuid.UUID
	DepartmentID uuid.UUID
	EmployeeNo   string
	Name         string
	Position     string
	IsActive     bool
}

// Normalize trims the text fields.
func (in Input) Normalize() Input {
	in.EmployeeNo = strings.TrimSpace(in.EmployeeNo)
	in.Name = strings.TrimSpace(in.Name)
	in.Position = strings.TrimSpace(in.Position)
	return in
}

// Validate reports every invalid field after Normalize, keyed by JSON field
// name. Empty means valid.
func (in Input) Validate() map[string]string {
	in = in.Normalize()
	errs := map[string]string{}
	if in.SiteID == uuid.Nil {
		errs["site_id"] = "required"
	}
	if in.DepartmentID == uuid.Nil {
		errs["department_id"] = "required"
	}
	if !employeeNoPattern.MatchString(in.EmployeeNo) {
		errs["employee_no"] = "invalid_format"
	}
	if in.Name == "" {
		errs["name"] = "required"
	} else if code := textProblem(in.Name, maxNameLen); code != "" {
		errs["name"] = code
	}
	if code := textProblem(in.Position, maxPositionLen); code != "" {
		errs["position"] = code
	}
	return errs
}

func textProblem(s string, limit int) string {
	switch {
	case !utf8.ValidString(s) || strings.ContainsFunc(s, invisible):
		return "invalid_characters"
	case utf8.RuneCountInString(s) > limit:
		return "too_long"
	}
	return ""
}

// invisible: control and format characters (zero-width, bidi overrides)
// could make one name look like another, as for role names.
func invisible(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }
