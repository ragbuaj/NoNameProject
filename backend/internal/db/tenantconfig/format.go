package tenantconfig

import (
	"regexp"
	"strconv"
	"strings"
)

// The tokens an asset code format may contain. Keep in step with the CHECK
// on asset_code_formats in 00009_tenant_config.sql.
const (
	TokenSite     = "{SITE}"
	TokenCategory = "{KATEGORI}"
	TokenNumber   = "{NO}"
)

const (
	// DefaultFormat and DefaultWidth apply to a tenant that configured
	// nothing, for example "HQ-IT-0001".
	DefaultFormat = TokenSite + "-" + TokenCategory + "-" + TokenNumber
	DefaultWidth  = 4

	maxFormatLen = 60
	maxWidth     = 10
	// MaxCodeLen is the longest asset code the generator will produce.
	MaxCodeLen = 100
)

var (
	formatPattern = regexp.MustCompile(`^[A-Za-z0-9._/{}-]{1,60}$`)
	braces        = regexp.MustCompile(`\{[^{}]*\}`)
	// The same shape as company, site and category codes.
	partPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,49}$`)
)

// Format says how an asset code is built: literal text and tokens, with the
// running number padded with zeros to NoWidth digits.
type Format struct {
	Pattern string
	NoWidth int
}

// DefaultAssetFormat is the format of a tenant without a configured one.
func DefaultAssetFormat() Format { return Format{Pattern: DefaultFormat, NoWidth: DefaultWidth} }

// Validate reports every invalid field, keyed by JSON field name, as codes
// only. Empty means valid.
func (f Format) Validate() map[string]string {
	errs := map[string]string{}
	switch {
	case f.Pattern == "":
		errs["format"] = "required"
	case len(f.Pattern) > maxFormatLen:
		errs["format"] = "too_long"
	case !formatPattern.MatchString(f.Pattern):
		errs["format"] = "invalid_characters"
	default:
		if code := tokenProblem(f.Pattern); code != "" {
			errs["format"] = code
		}
	}
	if f.NoWidth < 1 || f.NoWidth > maxWidth {
		errs["no_width"] = "out_of_range"
	}
	return errs
}

func tokenProblem(pattern string) string {
	for _, tok := range braces.FindAllString(pattern, -1) {
		switch tok {
		case TokenSite, TokenCategory, TokenNumber:
		default:
			return "unknown_token"
		}
	}
	// Braces left over after the known groups: "{SITE", "}", "{{NO}}".
	if rest := braces.ReplaceAllString(pattern, ""); strings.ContainsAny(rest, "{}") {
		return "unbalanced_braces"
	}
	switch strings.Count(pattern, TokenNumber) {
	case 0:
		return "number_required"
	case 1:
		return ""
	default:
		return "number_repeated"
	}
}

// ValidPart reports whether s may stand for {SITE} or {KATEGORI}: the same
// shape as the site and category codes themselves.
func ValidPart(s string) bool { return partPattern.MatchString(s) }

// Prefix is the code with site and category filled in and {NO} left, for
// example "HQ-IT-{NO}". It is the key of the running number. f must be
// valid, and site and category must pass ValidPart.
func (f Format) Prefix(site, category string) string {
	return strings.NewReplacer(TokenSite, site, TokenCategory, category).Replace(f.Pattern)
}

// Render builds the asset code for running number no (>= 1).
func (f Format) Render(site, category string, no int64) string {
	digits := strconv.FormatInt(no, 10)
	if pad := f.NoWidth - len(digits); pad > 0 {
		digits = strings.Repeat("0", pad) + digits
	}
	return strings.Replace(f.Prefix(site, category), TokenNumber, digits, 1)
}
