package onboarding

import (
	"testing"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/tenantconfig"
)

func TestSetupInputValidate(t *testing.T) {
	valid := SetupInput{
		CompanyCode:    "PT-MAJU",
		CompanyName:    "PT Maju Jaya",
		SiteCode:       "HQ",
		SiteName:       "Kantor Pusat",
		DepartmentCode: "IT",
		DepartmentName: "Teknologi Informasi",
		AssetFormat:    &tenantconfig.Format{Pattern: "{SITE}-{KATEGORI}-{NO}", NoWidth: 4},
	}
	if errs := valid.Validate(); len(errs) != 0 {
		t.Fatalf("valid input got errors: %v", errs)
	}

	// Missing required fields.
	empty := SetupInput{}
	errs := empty.Validate()
	for _, k := range []string{"company_code", "company_name", "site_code", "site_name"} {
		if errs[k] != "required" {
			t.Errorf("errs[%q] = %q, want required", k, errs[k])
		}
	}

	// Partial department fails.
	halfDept := valid
	halfDept.DepartmentName = ""
	if errs := halfDept.Validate(); errs["department_name"] != "required" {
		t.Errorf("half department errs = %v, want department_name=required", errs)
	}

	// Invalid asset code format fails.
	badFmt := valid
	badFmt.AssetFormat = &tenantconfig.Format{Pattern: "{SITE}-{KATEGORI}", NoWidth: 4}
	if errs := badFmt.Validate(); errs["asset_code_format"] != "number_required" {
		t.Errorf("bad format errs = %v, want asset_code_format=number_required", errs)
	}
}

func TestOnboardTenantInputValidate(t *testing.T) {
	in := OnboardTenantInput{
		Slug: "  PT-Maju-01 ",
		Name: "PT Maju Jaya",
		Setup: SetupInput{
			CompanyCode: "PTMJ",
			CompanyName: "PT Maju Jaya",
			SiteCode:    "HQ",
			SiteName:    "Kantor Pusat",
		},
		AdminIssuer:  "http://localhost:8180/realms/nonameproject",
		AdminSubject: "user-sub-1",
		AdminEmail:   "Admin@Example.Test",
		AdminName:    "Budi Santoso",
	}
	norm := in.Normalize()
	if norm.Slug != "pt-maju-01" {
		t.Errorf("normalized slug = %q, want pt-maju-01", norm.Slug)
	}
	if norm.AdminEmail != "admin@example.test" {
		t.Errorf("normalized email = %q, want admin@example.test", norm.AdminEmail)
	}
	if errs := norm.Validate(); len(errs) != 0 {
		t.Fatalf("valid onboard input got errors: %v", errs)
	}

	badSlug := in
	badSlug.Slug = "-bad-"
	if errs := badSlug.Validate(); errs["slug"] != "invalid_format" {
		t.Errorf("bad slug errs = %v, want slug=invalid_format", errs)
	}
}

func TestInviteInputValidate(t *testing.T) {
	valid := InviteInput{
		Email:       "  Andi@Example.Test ",
		DisplayName: "Andi Pratama",
		RoleID:      uuid.New(),
		Scope: authz.Scope{
			Type:           authz.ScopeTenant,
			DepartmentMode: authz.DeptAll,
		},
	}
	norm := valid.Normalize()
	if norm.Email != "andi@example.test" {
		t.Errorf("normalized email = %q", norm.Email)
	}
	if errs := norm.Validate(); len(errs) != 0 {
		t.Fatalf("valid invite got errors: %v", errs)
	}

	bad := InviteInput{
		Email: "not-an-email",
		Scope: authz.Scope{Type: authz.ScopeCompany, DepartmentMode: authz.DeptAll},
	}
	errs := bad.Validate()
	if errs["email"] != "invalid_email" {
		t.Errorf("errs[email] = %q, want invalid_email", errs["email"])
	}
	if errs["role_id"] != "required" {
		t.Errorf("errs[role_id] = %q, want required", errs["role_id"])
	}
	if errs["scope_id"] != "required" {
		t.Errorf("errs[scope_id] = %q, want required", errs["scope_id"])
	}
}
