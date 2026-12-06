package tenantconfig

import "testing"

func TestFormatValidate(t *testing.T) {
	tests := []struct {
		name    string
		in      Format
		field   string // "": valid
		wantErr string
	}{
		{"default", DefaultAssetFormat(), "", ""},
		{"literal and number", Format{"AST/{NO}", 6}, "", ""},
		{"empty", Format{"", 4}, "format", "required"},
		{"no number", Format{"{SITE}-{KATEGORI}", 4}, "format", "number_required"},
		{"number twice", Format{"{NO}-{NO}", 4}, "format", "number_repeated"},
		{"unknown token", Format{"{SITE}-{TAHUN}-{NO}", 4}, "format", "unknown_token"},
		{"lowercase token", Format{"{site}-{NO}", 4}, "format", "unknown_token"},
		{"unbalanced", Format{"{SITE-{NO}", 4}, "format", "unbalanced_braces"},
		{"stray brace", Format{"{NO}}", 4}, "format", "unbalanced_braces"},
		{"nested", Format{"{{NO}}", 4}, "format", "unbalanced_braces"},
		{"space", Format{"A B-{NO}", 4}, "format", "invalid_characters"},
		{"too long", Format{"{NO}AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", 4}, "format", "too_long"},
		{"width zero", Format{"{NO}", 0}, "no_width", "out_of_range"},
		{"width big", Format{"{NO}", 11}, "no_width", "out_of_range"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			errs := tt.in.Validate()
			if tt.field == "" {
				if len(errs) != 0 {
					t.Fatalf("Validate = %v, want valid", errs)
				}
				return
			}
			if errs[tt.field] != tt.wantErr {
				t.Fatalf("Validate = %v, want %s=%s", errs, tt.field, tt.wantErr)
			}
		})
	}
}

func TestRender(t *testing.T) {
	tests := []struct {
		f    Format
		no   int64
		want string
	}{
		{DefaultAssetFormat(), 1, "HQ-IT-0001"},
		{DefaultAssetFormat(), 12345, "HQ-IT-12345"}, // wider than the padding: never cut
		{Format{"{KATEGORI}{NO}", 3}, 7, "IT007"},
		{Format{"A/{SITE}/{SITE}-{NO}", 1}, 9, "A/HQ/HQ-9"},
	}
	for _, tt := range tests {
		if got := tt.f.Render("HQ", "IT", tt.no); got != tt.want {
			t.Errorf("%+v no=%d = %q, want %q", tt.f, tt.no, got, tt.want)
		}
	}
	if got := DefaultAssetFormat().Prefix("HQ", "IT"); got != "HQ-IT-{NO}" {
		t.Errorf("Prefix = %q", got)
	}
}

func TestValidPart(t *testing.T) {
	for s, want := range map[string]bool{"HQ": true, "it.2": true, "": false, "-A": false, "A B": false, "{NO}": false, "A\n": false} {
		if got := ValidPart(s); got != want {
			t.Errorf("ValidPart(%q) = %v, want %v", s, got, want)
		}
	}
}
