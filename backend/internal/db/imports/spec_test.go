package imports

import (
	"strings"
	"testing"
)

func TestHeader(t *testing.T) {
	vendor := specs[KindVendor]
	asset := specs[KindAsset]
	cases := []struct {
		name  string
		spec  spec
		names []string
		code  string
	}{
		{"ok", vendor, []string{"name", "roles"}, ""},
		{"case and spaces", vendor, []string{" Name ", "ROLES", "tax_id"}, ""},
		{"blank columns are skipped", vendor, []string{"name", "", "roles"}, ""},
		{"missing required", vendor, []string{"name"}, "missing_column"},
		{"unknown", vendor, []string{"name", "roles", "salary"}, "unknown_column"},
		{"duplicate", vendor, []string{"name", "roles", "NAME"}, "duplicate_column"},
		{"custom field on assets", asset, append(requiredNames(asset), "cf_warna"), ""},
		{"custom field on vendors", vendor, []string{"name", "roles", "cf_warna"}, "unknown_column"},
		{"bare prefix", asset, append(requiredNames(asset), "cf_"), "unknown_column"},
	}
	for _, c := range cases {
		_, code := header(c.spec, c.names)
		if code != c.code {
			t.Errorf("%s: code = %q, want %q", c.name, code, c.code)
		}
	}
}

func requiredNames(s spec) []string {
	var out []string
	for _, c := range s.columns {
		if c.Required {
			out = append(out, c.Name)
		}
	}
	return out
}

func TestNormalizeDate(t *testing.T) {
	for in, want := range map[string]string{
		"2025-03-31":          "2025-03-31",
		"2025-03-31T00:00:00": "2025-03-31",
		"45747":               "2025-03-31", // Excel serial number
		"45747.0":             "2025-03-31",
		"31/03/2025":          "31/03/2025", // left as is: the validation rejects it
		"12":                  "12",         // too small to be a date serial
		"":                    "",
	} {
		if got := normalizeDate(in); got != want {
			t.Errorf("normalizeDate(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseBool(t *testing.T) {
	for _, in := range []string{"true", "TRUE", "1", "ya", "Y", "aktif"} {
		if v, ok := parseBool(in, false); !ok || !v {
			t.Errorf("parseBool(%q) = %v, %v, want true", in, v, ok)
		}
	}
	for _, in := range []string{"false", "0", "tidak", "N", "nonaktif"} {
		if v, ok := parseBool(in, true); !ok || v {
			t.Errorf("parseBool(%q) = %v, %v, want false", in, v, ok)
		}
	}
	if v, ok := parseBool("", true); !ok || !v {
		t.Errorf("blank keeps the default: %v, %v", v, ok)
	}
	if _, ok := parseBool("mungkin", false); ok {
		t.Error("parseBool accepted a word that is neither")
	}
}

func TestParseKind(t *testing.T) {
	for in, want := range map[string]Kind{"ASSET": KindAsset, "vendor": KindVendor, "Employee": KindEmployee, "location": KindLocation} {
		if got, ok := ParseKind(in); !ok || got != want {
			t.Errorf("ParseKind(%q) = %q, %v", in, got, ok)
		}
	}
	// Stock has no module yet: it is not a kind (docs/import.md).
	for _, in := range []string{"STOCK", "stock", "", "x"} {
		if _, ok := ParseKind(in); ok {
			t.Errorf("ParseKind(%q) accepted", in)
		}
	}
}

// The code of a problem is all a result row carries; the message is a fixed
// text, never built from the cell.
func TestMessages(t *testing.T) {
	for _, code := range []string{"required", "not_found", "unexpected"} {
		if m := Message(code); m == code || m == "" {
			t.Errorf("Message(%q) = %q, want a text", code, m)
		}
	}
	if Message("kode_baru") != "kode_baru" {
		t.Error("an unknown code should come back as it is")
	}
	for code, m := range failureMessages {
		if strings.Contains(m, "%") {
			t.Errorf("failure message %q has a format verb", code)
		}
	}
}

func TestEveryKindHasATemplateThatItsOwnHeaderAccepts(t *testing.T) {
	for _, k := range Kinds {
		rows := Template(k)
		if len(rows) == 0 {
			t.Fatalf("%s: no template", k)
		}
		if _, code := header(specs[k], rows[0]); code != "" {
			t.Errorf("%s: its own template header is refused: %s", k, code)
		}
		if len(Columns(k)) != len(rows[0]) {
			t.Errorf("%s: %d columns, template has %d", k, len(Columns(k)), len(rows[0]))
		}
	}
}
