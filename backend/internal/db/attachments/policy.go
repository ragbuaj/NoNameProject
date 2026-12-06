package attachments

import (
	"net/http"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Limits of an upload. They are enforced three times: when the upload URL is
// requested, by the signed URL itself (exact size and type), and again when
// the server looks at the stored object. The database repeats the list and
// the ceiling (migration 00012).
const (
	MaxPhotoBytes    = 10 << 20
	MaxDocumentBytes = 25 << 20
	// MaxPerAsset keeps one asset from collecting files without end.
	MaxPerAsset  = 50
	maxNameRunes = 100
)

// Kinds.
const (
	KindPhoto    = "PHOTO"
	KindDocument = "DOCUMENT"
)

const (
	typeDocx = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	typeXlsx = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
)

// allowed maps each accepted content type to its kind, the extensions a file
// of that type may carry, and the type http.DetectContentType must report
// for the first bytes. Nothing active is accepted: no SVG, no HTML, no
// scripts, no archives.
var allowed = map[string]struct {
	kind  string
	exts  []string
	sniff string
}{
	"image/jpeg":      {KindPhoto, []string{".jpg", ".jpeg"}, "image/jpeg"},
	"image/png":       {KindPhoto, []string{".png"}, "image/png"},
	"image/webp":      {KindPhoto, []string{".webp"}, "image/webp"},
	"application/pdf": {KindDocument, []string{".pdf"}, "application/pdf"},
	// Office files are zip containers.
	typeDocx: {KindDocument, []string{".docx"}, "application/zip"},
	typeXlsx: {KindDocument, []string{".xlsx"}, "application/zip"},
}

// Kind returns the kind of an accepted content type.
func Kind(contentType string) (string, bool) {
	a, ok := allowed[contentType]
	return a.kind, ok
}

// MaxBytes is the size limit for a kind.
func MaxBytes(kind string) int64 {
	if kind == KindPhoto {
		return MaxPhotoBytes
	}
	return MaxDocumentBytes
}

// SniffOK says whether the first bytes of a stored object are what its
// declared type claims. The client sets the type; this is the server looking.
func SniffOK(contentType string, head []byte) bool {
	a, ok := allowed[contentType]
	return ok && http.DetectContentType(head) == a.sniff
}

// Upload is a validated request for an upload URL.
type Upload struct {
	FileName    string // sanitized
	ContentType string
	Kind        string
	Size        int64
}

// CheckUpload validates what the client says about the file: its name, type
// and size. It returns the field errors, keyed like the API's fields, or the
// Upload to go on with.
func CheckUpload(name, contentType string, size int64) (Upload, map[string]string) {
	errs := map[string]string{}
	a, ok := allowed[contentType]
	switch {
	case !ok:
		errs["content_type"] = "not_allowed"
	case size <= 0:
		errs["size"] = "invalid"
	case size > MaxBytes(a.kind):
		errs["size"] = "too_large"
	}
	clean := SanitizeFileName(name)
	if clean == "" {
		errs["file_name"] = "required"
	} else if ok && !hasExt(clean, a.exts) {
		errs["file_name"] = "extension_mismatch"
	}
	if len(errs) > 0 {
		return Upload{}, errs
	}
	return Upload{FileName: clean, ContentType: contentType, Kind: a.kind, Size: size}, nil
}

func hasExt(name string, exts []string) bool {
	ext := strings.ToLower(path.Ext(name))
	for _, e := range exts {
		if ext == e {
			return true
		}
	}
	return false
}

// SanitizeFileName turns a name sent by a client into one that is safe to
// show and to put in a header: no directories, no control or invisible or
// bidirectional characters, no characters that matter to a shell, a browser
// or a file system. It keeps letters, digits, spaces and . _ - ( ). The
// result is for display only; it is never used as an object key. "" means
// nothing usable was left.
func SanitizeFileName(name string) string {
	if !utf8.ValidString(name) {
		return ""
	}
	// Last path element, for both separators.
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	var b strings.Builder
	space := false
	for _, r := range name {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '.' || r == '_' || r == '-' || r == '(' || r == ')':
			b.WriteRune(r)
			space = false
		case r == ' ' || r == '\t':
			if !space {
				b.WriteByte(' ')
			}
			space = true
		}
		// Everything else (controls, format characters such as U+200B and
		// the bidi overrides, quotes, slashes, <, >, :, *, ?, |) is dropped.
	}
	out := strings.Trim(b.String(), " .")
	if utf8.RuneCountInString(out) > maxNameRunes {
		// Keep the extension: cut the stem.
		ext := path.Ext(out)
		if utf8.RuneCountInString(ext) > 10 {
			ext = ""
		}
		stem := []rune(strings.TrimSuffix(out, ext))
		keep := max(maxNameRunes-utf8.RuneCountInString(ext), 1)
		if len(stem) > keep {
			stem = stem[:keep]
		}
		out = strings.TrimRight(string(stem), " .") + ext
	}
	if out == "" || strings.Trim(out, ".") == "" {
		return ""
	}
	return out
}
