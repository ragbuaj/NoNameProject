package customfields

import (
	"encoding/json"
	"maps"
	"strconv"
	"strings"
	"testing"
)

func defs() []Def {
	return []Def{
		{Key: "chassis_no", Label: "No. Rangka", Type: TypeText, Required: true},
		{Key: "engine_cc", Label: "Isi silinder", Type: TypeNumber},
		{Key: "stnk_until", Label: "STNK berlaku", Type: TypeDate},
		{Key: "fuel", Label: "Bahan bakar", Type: TypeChoice, Options: []string{"Bensin", "Solar"}},
		{Key: "insured", Label: "Diasuransikan", Type: TypeBoolean, Required: true},
		{Key: "old_code", Label: "Kode lama", Type: TypeText, Required: true, Archived: true},
	}
}

func raw(t *testing.T, s string) map[string]json.RawMessage {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func asText(m map[string]json.RawMessage) string {
	b, _ := json.Marshal(m)
	return string(b)
}

func TestValidateValues(t *testing.T) {
	const ok = `"chassis_no":"MH1","insured":false`
	tests := []struct {
		name     string
		input    string
		previous string
		want     string // stored object, when valid
		errs     map[string]string
	}{
		{name: "all types", input: `{"chassis_no":" MH1 ","engine_cc":149.5,"stnk_until":"2027-02-28","fuel":"Solar","insured":true}`,
			want: `{"chassis_no":"MH1","engine_cc":149.5,"fuel":"Solar","insured":true,"stnk_until":"2027-02-28"}`},
		{name: "empty values are dropped", input: `{` + ok + `,"engine_cc":null,"fuel":""}`,
			want: `{"chassis_no":"MH1","insured":false}`},
		{name: "required", input: `{"chassis_no":"  "}`,
			errs: map[string]string{"chassis_no": "required", "insured": "required"}},
		{name: "wrong types", input: `{"chassis_no":1,"engine_cc":"12","stnk_until":"2027-02-30","fuel":"Listrik","insured":"ya"}`,
			errs: map[string]string{"chassis_no": "invalid", "engine_cc": "invalid", "stnk_until": "invalid", "fuel": "invalid", "insured": "invalid"}},
		{name: "number shapes", input: `{` + ok + `,"engine_cc":1e3}`, errs: map[string]string{"engine_cc": "invalid"}},
		{name: "number too precise for the browser", input: `{` + ok + `,"engine_cc":1234567890.123456}`, errs: map[string]string{"engine_cc": "invalid"}},
		{name: "too many decimals", input: `{` + ok + `,"engine_cc":0.0000001}`, errs: map[string]string{"engine_cc": "invalid"}},
		{name: "nested value", input: `{"chassis_no":{"a":1},"insured":true}`, errs: map[string]string{"chassis_no": "invalid"}},
		{name: "hidden characters", input: `{"chassis_no":"a\u202eb","insured":true}`, errs: map[string]string{"chassis_no": "invalid_characters"}},
		{name: "too long", input: `{"chassis_no":"` + strings.Repeat("a", maxTextLen+1) + `","insured":true}`, errs: map[string]string{"chassis_no": "too_long"}},
		{name: "unknown key", input: `{` + ok + `,"nope":1}`, errs: map[string]string{"nope": "unknown"}},
		{name: "archived value is kept", input: `{` + ok + `}`, previous: `{"old_code":"X1"}`,
			want: `{"chassis_no":"MH1","insured":false,"old_code":"X1"}`},
		{name: "archived value may be echoed", input: `{` + ok + `,"old_code":"X1"}`, previous: `{"old_code":"X1"}`,
			want: `{"chassis_no":"MH1","insured":false,"old_code":"X1"}`},
		{name: "archived value cannot change", input: `{` + ok + `,"old_code":"X2"}`, previous: `{"old_code":"X1"}`,
			errs: map[string]string{"old_code": "archived"}},
		{name: "archived number written differently is unchanged", input: `{` + ok + `,"old_code":1.5}`, previous: `{"old_code":1.50}`,
			want: `{"chassis_no":"MH1","insured":false,"old_code":1.50}`},
		{name: "removed option stays while unchanged", input: `{` + ok + `,"fuel":"Gas"}`, previous: `{"fuel":"Gas"}`,
			want: `{"chassis_no":"MH1","fuel":"Gas","insured":false}`},
		{name: "removed option cannot be newly picked", input: `{` + ok + `,"fuel":"Gas"}`, previous: `{"fuel":"Bensin"}`,
			errs: map[string]string{"fuel": "invalid"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var prev map[string]json.RawMessage
			if tt.previous != "" {
				prev = raw(t, tt.previous)
			}
			got, errs := ValidateValues(defs(), raw(t, tt.input), prev)
			if !maps.Equal(errs, tt.errs) {
				t.Fatalf("errors = %v, want %v", errs, tt.errs)
			}
			if len(tt.errs) == 0 {
				if asText(got) != tt.want {
					t.Errorf("values = %s, want %s", asText(got), tt.want)
				}
			} else if got != nil {
				t.Errorf("values = %s with errors, want nil", asText(got))
			}
		})
	}
}

func TestValidateDefs(t *testing.T) {
	text := func(key string) Def { return Def{Key: key, Label: "L", Type: TypeText} }
	choice := func(opts ...string) []Def {
		return []Def{{Key: "c", Label: "L", Type: TypeChoice, Options: opts}}
	}
	tests := []struct {
		name string
		defs []Def
		errs map[string]string
	}{
		{name: "valid", defs: defs()},
		{name: "none", defs: nil},
		{name: "bad key", defs: []Def{text("No Rangka")}, errs: map[string]string{"fields.0.key": "invalid_format"}},
		{name: "duplicate key", defs: []Def{text("a"), text("a")}, errs: map[string]string{"fields.1.key": "duplicate"}},
		{name: "label and type", defs: []Def{{Key: "a", Type: "money"}}, errs: map[string]string{"fields.0.label": "required", "fields.0.type": "invalid"}},
		{name: "choice without options", defs: choice(), errs: map[string]string{"fields.0.options": "required"}},
		{name: "blank option", defs: choice(" "), errs: map[string]string{"fields.0.options": "invalid"}},
		{name: "duplicate option", defs: choice("A", " A "), errs: map[string]string{"fields.0.options": "duplicate"}},
		{name: "options on text", defs: []Def{{Key: "a", Label: "L", Type: TypeText, Options: []string{"x"}}}, errs: map[string]string{"fields.0.options": "not_allowed"}},
		{name: "reserved key", defs: []Def{text("constructor")}, errs: map[string]string{"fields.0.key": "reserved"}},
		{name: "too large", defs: bigDefs(), errs: map[string]string{"fields": "too_large"}},
		{name: "too many", defs: make([]Def, MaxFields+1), errs: map[string]string{"fields": "too_many"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ValidateDefs(Normalize(tt.defs)); !maps.Equal(got, tt.errs) {
				t.Errorf("errors = %v, want %v", got, tt.errs)
			}
		})
	}
}

func bigDefs() []Def {
	var options []string
	for i := range MaxOptions {
		options = append(options, strconv.Itoa(i)+strings.Repeat("x", 90))
	}
	out := make([]Def, 10)
	for i := range out {
		out[i] = Def{Key: "k" + strconv.Itoa(i), Label: "L", Type: TypeChoice, Options: options}
	}
	return out
}

func TestTooManyInputKeys(t *testing.T) {
	input := map[string]json.RawMessage{}
	for i := range MaxFields + 1 {
		input["k"+strconv.Itoa(i)] = json.RawMessage(`1`)
	}
	_, errs := ValidateValues(defs(), input, nil)
	if want := map[string]string{"_": "too_many"}; !maps.Equal(errs, want) {
		t.Errorf("errors = %v, want %v", errs, want)
	}
}

func TestCheckChange(t *testing.T) {
	old := defs()
	changed := defs()
	changed[0].Label, changed[0].Required = "Nomor rangka", false
	changed[3].Options = []string{"Solar"}
	changed = append(changed, Def{Key: "new", Label: "Baru", Type: TypeText, Required: true})
	if errs := CheckChange(old, changed); len(errs) != 0 {
		t.Errorf("allowed changes rejected: %v", errs)
	}

	retyped := defs()
	retyped[1].Type = TypeText
	if got, want := CheckChange(old, retyped), map[string]string{"fields.1.type": "immutable"}; !maps.Equal(got, want) {
		t.Errorf("retype = %v, want %v", got, want)
	}
	if got, want := CheckChange(old, old[1:]), map[string]string{"fields": "removed"}; !maps.Equal(got, want) {
		t.Errorf("remove = %v, want %v", got, want)
	}
}
