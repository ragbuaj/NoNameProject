package vendors

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

func TestNormalize(t *testing.T) {
	got := Input{
		Name: "  PT   Lift \t Jaya ", Roles: []Role{RoleService, RoleSupplier, RoleService},
		TaxID: " 01.234.567.8-901.000 ", ContactEmail: " a@b.test ",
	}.Normalize()
	if got.Name != "PT Lift Jaya" || got.TaxID != "01.234.567.8-901.000" || got.ContactEmail != "a@b.test" {
		t.Errorf("text = %+v", got)
	}
	if !slices.Equal(got.Roles, []Role{RoleSupplier, RoleService}) {
		t.Errorf("roles = %v", got.Roles)
	}
}

func TestValidate(t *testing.T) {
	ok := Input{Name: "PT Lift Jaya", Roles: []Role{RoleService}}
	cases := []struct {
		name   string
		change func(*Input)
		want   map[string]string
	}{
		{"minimal", func(*Input) {}, map[string]string{}},
		{"full", func(in *Input) {
			in.TaxID, in.ContactName, in.ContactPhone, in.ContactEmail = "0123456789012345", "Budi", "+62 (21) 555-01", "budi@lift.test"
		}, map[string]string{}},
		{"no name", func(in *Input) { in.Name = "  " }, map[string]string{"name": "required"}},
		{"long name", func(in *Input) { in.Name = strings.Repeat("a", 201) }, map[string]string{"name": "too_long"}},
		{"zero width", func(in *Input) { in.Name = "PT\u200bLift" }, map[string]string{"name": "invalid_characters"}},
		{"no role", func(in *Input) { in.Roles = nil }, map[string]string{"roles": "required"}},
		{"unknown role", func(in *Input) { in.Roles = []Role{"OWNER"} }, map[string]string{"roles": "invalid"}},
		{"tax id", func(in *Input) { in.TaxID = "<x>" }, map[string]string{"tax_id": "invalid_format"}},
		{"contact name", func(in *Input) { in.ContactName = strings.Repeat("a", 101) }, map[string]string{"contact_name": "too_long"}},
		{"phone", func(in *Input) { in.ContactPhone = "call me" }, map[string]string{"contact_phone": "invalid_format"}},
		{"email", func(in *Input) { in.ContactEmail = "budi" }, map[string]string{"contact_email": "invalid_format"}},
		{"email with name", func(in *Input) { in.ContactEmail = "Budi <b@x.test>" }, map[string]string{"contact_email": "invalid_format"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := ok
			c.change(&in)
			if got := in.Validate(); !maps.Equal(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}
