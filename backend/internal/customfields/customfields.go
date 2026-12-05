// Package customfields defines the extra fields a tenant puts on its records
// (spec 4.1: "No. Rangka", "MAC Address") and checks the values stored in a
// custom_fields jsonb column against them. It does not touch the database:
// definitions live with their owner (asset_categories.fields), values with
// the record (assets.custom_fields). Rules: docs/kategori-aset.md.
//
// Definitions may change while values exist, so:
//   - a field is never removed, only archived, and its key and type never
//     change (CheckChange), so a stored value keeps its meaning;
//   - archived values are kept and cannot be edited;
//   - a stored value that no longer passes (a removed option) is accepted as
//     long as the write does not change it;
//   - a field made required applies from the next write of each record.
package customfields

import (
	"bytes"
	"encoding/json"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Type is the kind of value a field holds.
type Type string

// The field types. The JSON value of each: string, number, "YYYY-MM-DD",
// one of Options, boolean.
const (
	TypeText    Type = "text"
	TypeNumber  Type = "number"
	TypeDate    Type = "date"
	TypeChoice  Type = "choice"
	TypeBoolean Type = "boolean"
)

// Def describes one field. Key is the property name in custom_fields.
type Def struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Type     Type     `json:"type"`
	Required bool     `json:"required"`
	Options  []string `json:"options,omitempty"`
	Archived bool     `json:"archived,omitempty"`
}

// Limits. MaxFields counts archived fields too.
const (
	MaxFields   = 50
	MaxOptions  = 100
	maxLabelLen = 100
	maxTextLen  = 500
	// maxDefsBytes bounds the stored JSON of one category's definitions, so
	// a list of categories stays small.
	maxDefsBytes = 64 << 10
	// maxDigits: a browser keeps 15 significant digits exactly.
	maxDigits = 15
	// maxDecimals: smaller fractions are written as 1e-7 by browsers.
	maxDecimals = 6
)

var (
	keyPattern    = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)
	numberPattern = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?$`)
)

// reservedKeys pass keyPattern but name members every JavaScript object
// already has.
var reservedKeys = map[string]bool{"constructor": true, "prototype": true}

// Normalize returns a copy with labels and options trimmed.
func Normalize(defs []Def) []Def {
	out := make([]Def, len(defs))
	for i, d := range defs {
		d.Key, d.Label = strings.TrimSpace(d.Key), strings.TrimSpace(d.Label)
		if len(d.Options) == 0 {
			d.Options = nil
		} else {
			options := make([]string, len(d.Options))
			for j, o := range d.Options {
				options[j] = strings.TrimSpace(o)
			}
			d.Options = options
		}
		out[i] = d
	}
	return out
}

// ValidateDefs reports the problems of normalized definitions, keyed
// "fields" or "fields.<index>.<property>". nil means valid.
func ValidateDefs(defs []Def) map[string]string {
	if len(defs) > MaxFields {
		return map[string]string{"fields": "too_many"}
	}
	if encoded, err := json.Marshal(defs); err != nil || len(encoded) > maxDefsBytes {
		return map[string]string{"fields": "too_large"}
	}
	var errs map[string]string
	seen := map[string]bool{}
	for i, d := range defs {
		report := func(property, code string) {
			if errs == nil {
				errs = map[string]string{}
			}
			errs["fields."+strconv.Itoa(i)+"."+property] = code
		}
		switch {
		case !keyPattern.MatchString(d.Key):
			report("key", "invalid_format")
		case reservedKeys[d.Key]:
			report("key", "reserved")
		case seen[d.Key]:
			report("key", "duplicate")
		}
		seen[d.Key] = true
		if d.Label == "" {
			report("label", "required")
		} else if code := textProblem(d.Label, maxLabelLen); code != "" {
			report("label", code)
		}
		switch d.Type {
		case TypeChoice:
			if code := optionsProblem(d.Options); code != "" {
				report("options", code)
			}
		case TypeText, TypeNumber, TypeDate, TypeBoolean:
			if len(d.Options) > 0 {
				report("options", "not_allowed")
			}
		default:
			report("type", "invalid")
		}
	}
	return errs
}

func optionsProblem(options []string) string {
	switch {
	case len(options) == 0:
		return "required"
	case len(options) > MaxOptions:
		return "too_many"
	}
	seen := map[string]bool{}
	for _, o := range options {
		if o == "" || textProblem(o, maxLabelLen) != "" {
			return "invalid"
		}
		if seen[o] {
			return "duplicate"
		}
		seen[o] = true
	}
	return ""
}

// CheckChange reports why next may not replace old: a field disappeared
// ("fields": "removed") or changed type ("immutable"). A new key is a new
// field, so renaming a key shows up as a removal.
func CheckChange(old, next []Def) map[string]string {
	errs := map[string]string{}
	for _, o := range old {
		i := slices.IndexFunc(next, func(n Def) bool { return n.Key == o.Key })
		switch {
		case i < 0:
			errs["fields"] = "removed"
		case next[i].Type != o.Type:
			errs["fields."+strconv.Itoa(i)+".type"] = "immutable"
		}
	}
	if len(errs) == 0 {
		return nil
	}
	return errs
}

// ValidateValues checks input, the whole custom_fields object a client sends,
// against defs. previous is the stored object (nil for a new record). It
// returns the object to store, or the problems keyed by field key and no
// object. Empty values (absent, null, blank string) are not stored. An
// input with more keys than a category can have is reported once, under "_"
// (never a field key), instead of key by key.
//
// The definitions must not change between this check and the write: lock
// their owner in the same transaction (categories.LockForUse).
func ValidateValues(defs []Def, input, previous map[string]json.RawMessage) (map[string]json.RawMessage, map[string]string) {
	if len(input) > MaxFields {
		return nil, map[string]string{"_": "too_many"}
	}
	out := map[string]json.RawMessage{}
	errs := map[string]string{}
	known := map[string]bool{}
	for _, d := range defs {
		known[d.Key] = true
		raw, old := input[d.Key], previous[d.Key]
		if d.Archived {
			if !isEmpty(raw) && !sameValue(raw, old) {
				errs[d.Key] = "archived"
			}
			if !isEmpty(old) {
				out[d.Key] = old
			}
			continue
		}
		value, code := checkValue(d, raw)
		if code != "" && !isEmpty(old) && sameValue(raw, old) {
			value, code = old, ""
		}
		switch {
		case code != "":
			errs[d.Key] = code
		case value != nil:
			out[d.Key] = value
		case d.Required:
			errs[d.Key] = "required"
		}
	}
	for key := range input {
		if !known[key] {
			errs[key] = "unknown"
		}
	}
	if len(errs) > 0 {
		return nil, errs
	}
	return out, nil
}

// checkValue returns the value to store (nil when empty) or a problem code.
func checkValue(d Def, raw json.RawMessage) (json.RawMessage, string) {
	if isEmpty(raw) {
		return nil, ""
	}
	v, ok := decode(raw)
	if !ok {
		return nil, "invalid"
	}
	switch d.Type {
	case TypeNumber:
		n, ok := v.(json.Number)
		if !ok || !validNumber(n.String()) {
			return nil, "invalid"
		}
		return json.RawMessage(n.String()), ""
	case TypeBoolean:
		b, ok := v.(bool)
		if !ok {
			return nil, "invalid"
		}
		return json.RawMessage(strconv.FormatBool(b)), ""
	}
	s, ok := v.(string)
	if !ok {
		return nil, "invalid"
	}
	if s = strings.TrimSpace(s); s == "" {
		return nil, ""
	}
	switch d.Type {
	case TypeText:
		if code := textProblem(s, maxTextLen); code != "" {
			return nil, code
		}
	case TypeDate:
		if t, err := time.Parse(time.DateOnly, s); err != nil || t.Year() < 1 {
			return nil, "invalid"
		}
	case TypeChoice:
		if !slices.Contains(d.Options, s) {
			return nil, "invalid"
		}
	default:
		return nil, "invalid"
	}
	out, err := json.Marshal(s)
	if err != nil {
		return nil, "invalid"
	}
	return out, ""
}

func validNumber(s string) bool {
	if !numberPattern.MatchString(s) {
		return false
	}
	if _, fraction, _ := strings.Cut(s, "."); len(fraction) > maxDecimals {
		return false
	}
	digits := strings.TrimLeft(strings.NewReplacer("-", "", ".", "").Replace(s), "0")
	return len(digits) <= maxDigits && len(s) <= maxDigits+3
}

func decode(raw json.RawMessage) (any, bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, false
	}
	return v, true
}

func isEmpty(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return true
	}
	v, ok := decode(raw)
	if !ok {
		return false
	}
	s, isString := v.(string)
	return v == nil || (isString && strings.TrimSpace(s) == "")
}

// sameValue compares two scalar JSON values, ignoring how they are written.
// Objects and arrays are never a stored value, so never the same.
func sameValue(a, b json.RawMessage) bool {
	x, okx := decode(a)
	y, oky := decode(b)
	if !okx || !oky {
		return false
	}
	switch v := x.(type) {
	case string, bool:
		return x == y
	case json.Number:
		// 1.50 and 1.5 are the same number. The shape check keeps a huge
		// exponent from ever being expanded.
		w, ok := y.(json.Number)
		if !ok || !validNumber(v.String()) || !validNumber(w.String()) {
			return ok && v == w
		}
		p, okp := new(big.Rat).SetString(v.String())
		q, okq := new(big.Rat).SetString(w.String())
		return okp && okq && p.Cmp(q) == 0
	}
	return false
}

// textProblem rejects over-long text and control or format characters
// (zero-width, bidi overrides), as for names elsewhere.
func textProblem(s string, limit int) string {
	invisible := func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }
	switch {
	case !utf8.ValidString(s) || strings.ContainsFunc(s, invisible):
		return "invalid_characters"
	case utf8.RuneCountInString(s) > limit:
		return "too_long"
	}
	return ""
}
