package vendors

import (
	"net/mail"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Role says what a vendor does for the tenant (spec 3.8).
type Role string

const (
	// RoleSupplier: assets and stock items are bought from them.
	RoleSupplier Role = "SUPPLIER"
	// RoleService: they do work orders from outside.
	RoleService Role = "SERVICE"
)

const (
	maxNameLen        = 200
	maxContactNameLen = 100
	maxEmailLen       = 254
)

// Same rules as the CHECK constraints in 00008_vendors.sql. The tax id is
// not only an Indonesian NPWP: foreign vendors have other formats.
var (
	taxIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9./ -]{0,39}$`)
	phonePattern = regexp.MustCompile(`^[0-9+() .-]{0,30}$`)
)

// Input is what a client may set on a vendor. Tax id and contact may be
// empty.
type Input struct {
	Name         string
	Roles        []Role
	TaxID        string
	ContactName  string
	ContactPhone string
	ContactEmail string
	IsActive     bool
}

// Normalize trims the text, collapses runs of spaces in the name (so one
// vendor is not stored twice), and puts the roles in a fixed order without
// repeats.
func (in Input) Normalize() Input {
	in.Name = strings.Join(strings.Fields(in.Name), " ")
	in.TaxID = strings.TrimSpace(in.TaxID)
	in.ContactName = strings.TrimSpace(in.ContactName)
	in.ContactPhone = strings.TrimSpace(in.ContactPhone)
	in.ContactEmail = strings.TrimSpace(in.ContactEmail)
	roles := slices.Clone(in.Roles)
	// SUPPLIER before SERVICE.
	slices.SortFunc(roles, func(a, b Role) int { return strings.Compare(string(b), string(a)) })
	in.Roles = slices.Compact(roles)
	return in
}

// Validate reports every invalid field after Normalize, keyed by JSON field
// name (contact fields as contact_*). Empty means valid. Codes only: values
// are personal data and must not end up in errors or logs.
func (in Input) Validate() map[string]string {
	in = in.Normalize()
	errs := map[string]string{}
	if in.Name == "" {
		errs["name"] = "required"
	} else if code := textProblem(in.Name, maxNameLen); code != "" {
		errs["name"] = code
	}
	switch {
	case len(in.Roles) == 0:
		errs["roles"] = "required"
	case slices.ContainsFunc(in.Roles, func(r Role) bool { return r != RoleSupplier && r != RoleService }):
		errs["roles"] = "invalid"
	}
	if in.TaxID != "" && !taxIDPattern.MatchString(in.TaxID) {
		errs["tax_id"] = "invalid_format"
	}
	if code := textProblem(in.ContactName, maxContactNameLen); code != "" {
		errs["contact_name"] = code
	}
	if !phonePattern.MatchString(in.ContactPhone) {
		errs["contact_phone"] = "invalid_format"
	}
	if in.ContactEmail != "" && !validEmail(in.ContactEmail) {
		errs["contact_email"] = "invalid_format"
	}
	return errs
}

// validEmail accepts a bare address only, not "Name <a@b>".
func validEmail(s string) bool {
	if textProblem(s, maxEmailLen) != "" {
		return false
	}
	a, err := mail.ParseAddress(s)
	return err == nil && a.Address == s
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

// invisible: control and format characters could make one name look like
// another.
func invisible(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }
