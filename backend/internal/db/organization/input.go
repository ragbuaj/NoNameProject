package organization

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Same rules as the CHECK constraints in 00003_organization.sql, checked
// here first so the API can say which field is wrong.
var codePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,49}$`)

const maxNameLen = 200

// FieldErrors maps a JSON field name to a problem code (invalid_format,
// required, too_long, invalid_characters, invalid); the web app turns the
// code into text. Empty means valid.
type FieldErrors map[string]string

// CompanyInput is what a client may set on a company.
type CompanyInput struct {
	Code     string
	Name     string
	IsActive bool
}

// SiteInput is what a client may set on a site. The company is fixed at
// creation and passed separately.
type SiteInput struct {
	ParentSiteID *uuid.UUID
	Code         string
	Name         string
	IsActive     bool
}

// DepartmentInput is what a client may set on a department.
type DepartmentInput struct {
	Code     string
	Name     string
	IsActive bool
}

// Normalize trims the text fields.
func (in CompanyInput) Normalize() CompanyInput {
	in.Code, in.Name = strings.TrimSpace(in.Code), strings.TrimSpace(in.Name)
	return in
}

// Normalize trims the text fields.
func (in SiteInput) Normalize() SiteInput {
	in.Code, in.Name = strings.TrimSpace(in.Code), strings.TrimSpace(in.Name)
	return in
}

// Normalize trims the text fields.
func (in DepartmentInput) Normalize() DepartmentInput {
	in.Code, in.Name = strings.TrimSpace(in.Code), strings.TrimSpace(in.Name)
	return in
}

// Validate reports every invalid field after Normalize.
func (in CompanyInput) Validate() FieldErrors {
	in = in.Normalize()
	return validateCodeName(in.Code, in.Name)
}

// Validate reports every invalid field after Normalize.
func (in SiteInput) Validate() FieldErrors {
	in = in.Normalize()
	errs := validateCodeName(in.Code, in.Name)
	if in.ParentSiteID != nil && *in.ParentSiteID == uuid.Nil {
		errs["parent_site_id"] = "invalid"
	}
	return errs
}

// Validate reports every invalid field after Normalize.
func (in DepartmentInput) Validate() FieldErrors {
	in = in.Normalize()
	return validateCodeName(in.Code, in.Name)
}

func validateCodeName(code, name string) FieldErrors {
	errs := FieldErrors{}
	if !codePattern.MatchString(code) {
		errs["code"] = "invalid_format"
	}
	switch n := utf8.RuneCountInString(name); {
	case n == 0:
		errs["name"] = "required"
	case n > maxNameLen:
		errs["name"] = "too_long"
	case !utf8.ValidString(name) || strings.ContainsFunc(name, unicode.IsControl):
		errs["name"] = "invalid_characters"
	}
	return errs
}
