// Package onboarding handles initial tenant setup (first company, root site,
// optional department, default config catalog) and user invitations with
// Keycloak account provisioning (issue #4, spec 4.1).
package onboarding

import (
	"errors"
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/tenantconfig"
)

var (
	// ErrInvalid indicates one or more input fields failed validation.
	ErrInvalid = errors.New("onboarding: invalid input")
	// ErrForbidden indicates the actor lacks the required tenant-wide permission.
	ErrForbidden = errors.New("onboarding: forbidden")
	// ErrNotFound indicates the requested invitation does not exist in this tenant.
	ErrNotFound = errors.New("onboarding: not found")
	// ErrCodeTaken indicates a company, site, or department code already exists.
	ErrCodeTaken = errors.New("onboarding: code already used")
	// ErrSlugTaken indicates a tenant slug is already taken.
	ErrSlugTaken = errors.New("onboarding: tenant slug already used")
	// ErrAlreadyInvited indicates there is already a pending invitation for this email.
	ErrAlreadyInvited = errors.New("onboarding: email already has a pending invitation")
	// ErrEmailTaken indicates the email already exists in the identity provider.
	ErrEmailTaken = errors.New("onboarding: email already registered in identity provider")
	// ErrNotPending indicates an invitation can no longer be revoked.
	ErrNotPending = errors.New("onboarding: invitation is not pending")
	// ErrAlreadyOnboarded indicates the tenant already completed initial setup.
	ErrAlreadyOnboarded = errors.New("onboarding: tenant already onboarded")
	// ErrIdentityNotConfigured indicates Keycloak Admin credentials are not configured.
	ErrIdentityNotConfigured = errors.New("onboarding: identity admin is not configured")
	// ErrIdentityUnavailable indicates Keycloak could not be reached.
	ErrIdentityUnavailable = errors.New("onboarding: identity provider unavailable")
	// ErrBusy indicates a lock timeout or deadlock; safe to retry.
	ErrBusy = errors.New("onboarding: busy, try again")
)

// FieldErrors maps a JSON field name to a stable machine-readable code.
type FieldErrors map[string]string

// ValidationError carries per-field validation codes.
type ValidationError struct {
	Fields FieldErrors
}

func (e *ValidationError) Error() string { return fmt.Sprintf("%v: %v", ErrInvalid, e.Fields) }
func (e *ValidationError) Is(target error) bool {
	return target == ErrInvalid
}

var (
	slugRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	codeRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,49}$`)
)

const (
	maxNameLen  = 200
	maxEmailLen = 320
)

// SetupInput holds the initial organization and asset code format submitted
// through the onboarding wizard (POST /api/v1/onboarding/setup).
type SetupInput struct {
	CompanyCode    string
	CompanyName    string
	SiteCode       string
	SiteName       string
	DepartmentCode string
	DepartmentName string
	AssetFormat    *tenantconfig.Format
}

// Normalize trims whitespace on every field.
func (in SetupInput) Normalize() SetupInput {
	in.CompanyCode = strings.TrimSpace(in.CompanyCode)
	in.CompanyName = strings.TrimSpace(in.CompanyName)
	in.SiteCode = strings.TrimSpace(in.SiteCode)
	in.SiteName = strings.TrimSpace(in.SiteName)
	in.DepartmentCode = strings.TrimSpace(in.DepartmentCode)
	in.DepartmentName = strings.TrimSpace(in.DepartmentName)
	if in.AssetFormat != nil {
		f := *in.AssetFormat
		f.Pattern = strings.TrimSpace(f.Pattern)
		in.AssetFormat = &f
	}
	return in
}

// Validate checks every field after Normalize.
func (in SetupInput) Validate() FieldErrors {
	in = in.Normalize()
	errs := FieldErrors{}

	checkCode(errs, "company_code", in.CompanyCode)
	checkName(errs, "company_name", in.CompanyName)
	checkCode(errs, "site_code", in.SiteCode)
	checkName(errs, "site_name", in.SiteName)

	hasDept := in.DepartmentCode != "" || in.DepartmentName != ""
	if hasDept {
		checkCode(errs, "department_code", in.DepartmentCode)
		checkName(errs, "department_name", in.DepartmentName)
	}

	if in.AssetFormat != nil {
		for k, v := range in.AssetFormat.Validate() {
			errs["asset_code_"+k] = v
		}
	}
	return errs
}

// OnboardTenantInput holds the parameters for platform-level atomic tenant
// creation (cmd/migrate onboard or Go callers).
type OnboardTenantInput struct {
	TenantID     uuid.UUID // optional; generated if uuid.Nil
	Slug         string
	Name         string
	Setup        SetupInput
	AdminIssuer  string
	AdminSubject string
	AdminEmail   string
	AdminName    string
}

// Normalize trims whitespace and lowercases slug/email.
func (in OnboardTenantInput) Normalize() OnboardTenantInput {
	in.Slug = strings.ToLower(strings.TrimSpace(in.Slug))
	in.Name = strings.TrimSpace(in.Name)
	in.Setup = in.Setup.Normalize()
	in.AdminIssuer = strings.TrimRight(strings.TrimSpace(in.AdminIssuer), "/")
	in.AdminSubject = strings.TrimSpace(in.AdminSubject)
	in.AdminEmail = strings.ToLower(strings.TrimSpace(in.AdminEmail))
	in.AdminName = strings.TrimSpace(in.AdminName)
	return in
}

// Validate checks every field for platform tenant onboarding.
func (in OnboardTenantInput) Validate() FieldErrors {
	in = in.Normalize()
	errs := in.Setup.Validate()
	if in.Slug == "" {
		errs["slug"] = "required"
	} else if !slugRe.MatchString(in.Slug) {
		errs["slug"] = "invalid_format"
	}
	checkName(errs, "name", in.Name)

	hasAdmin := in.AdminIssuer != "" || in.AdminSubject != ""
	if hasAdmin {
		if in.AdminIssuer == "" {
			errs["admin_issuer"] = "required"
		}
		if in.AdminSubject == "" {
			errs["admin_subject"] = "required"
		}
		if in.AdminEmail != "" {
			checkEmail(errs, "admin_email", in.AdminEmail)
		}
	}
	return errs
}

// InviteInput holds the payload for inviting a user by email.
type InviteInput struct {
	Email       string
	DisplayName string
	RoleID      uuid.UUID
	Scope       authz.Scope
}

// Normalize trims and lowercases the email.
func (in InviteInput) Normalize() InviteInput {
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	in.DisplayName = strings.TrimSpace(in.DisplayName)
	return in
}

// Validate checks email, display name, role, and scope shape.
func (in InviteInput) Validate() FieldErrors {
	in = in.Normalize()
	errs := FieldErrors{}
	checkEmail(errs, "email", in.Email)
	if in.DisplayName != "" {
		checkName(errs, "display_name", in.DisplayName)
	}
	if in.RoleID == uuid.Nil {
		errs["role_id"] = "required"
	}
	for k, v := range in.Scope.Validate() {
		errs[k] = v
	}
	return errs
}

func checkCode(errs FieldErrors, field, val string) {
	if val == "" {
		errs[field] = "required"
	} else if !codeRe.MatchString(val) {
		errs[field] = "invalid_format"
	}
}

func checkName(errs FieldErrors, field, val string) {
	switch {
	case val == "":
		errs[field] = "required"
	case !utf8.ValidString(val) || strings.ContainsFunc(val, isInvisible):
		errs[field] = "invalid_characters"
	case utf8.RuneCountInString(val) > maxNameLen:
		errs[field] = "too_long"
	}
}

func checkEmail(errs FieldErrors, field, val string) {
	switch {
	case val == "":
		errs[field] = "required"
	case len(val) > maxEmailLen:
		errs[field] = "too_long"
	default:
		addr, err := mail.ParseAddress(val)
		if err != nil || addr.Address != val || !strings.Contains(val, "@") {
			errs[field] = "invalid_email"
			return
		}
		_, domain, ok := strings.Cut(val, "@")
		if !ok || !strings.Contains(domain, ".") || strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") {
			errs[field] = "invalid_email"
		}
	}
}

func isInvisible(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }
