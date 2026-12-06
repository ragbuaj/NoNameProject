package attachments

import (
	"bytes"
	"strings"
	"testing"
)

func TestSanitizeFileName(t *testing.T) {
	for in, want := range map[string]string{
		"foto.jpg":                 "foto.jpg",
		"../../etc/passwd":         "passwd",
		`C:\Users\x\laporan.pdf`:   "laporan.pdf",
		"laporan servis  2026.pdf": "laporan servis 2026.pdf",
		"a\u202Egpj.exe":           "agpj.exe", // right-to-left override is dropped
		"zero\u200Bwidth.png":      "zerowidth.png",
		"nul\x00byte.pdf":          "nulbyte.pdf",
		`"><script>x</script>.pdf`: "script.pdf",
		"  .hidden  ":              "hidden",
		"...":                      "",
		"":                         "",
		"\x00\x01":                 "",
		"nota (1).pdf":             "nota (1).pdf",
		"Faktur_Pembelian-01.docx": "Faktur_Pembelian-01.docx",
		"\xff\xfe.pdf":             "", // not UTF-8
		"a;b&c|d.pdf":              "abcd.pdf",
	} {
		if got := SanitizeFileName(in); got != want {
			t.Errorf("SanitizeFileName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSanitizeFileNameKeepsExtensionWhenTruncating(t *testing.T) {
	got := SanitizeFileName(strings.Repeat("a", 300) + ".pdf")
	if len([]rune(got)) > maxNameRunes || !strings.HasSuffix(got, ".pdf") {
		t.Errorf("got %d runes, suffix %q", len([]rune(got)), got[len(got)-8:])
	}
}

func TestCheckUpload(t *testing.T) {
	tests := []struct {
		name, file, ctype string
		size              int64
		wantField         string // "" = ok
		wantKind          string
	}{
		{"photo", "meja.JPG", "image/jpeg", 1 << 20, "", KindPhoto},
		{"pdf", "manual.pdf", "application/pdf", 20 << 20, "", KindDocument},
		{"svg refused", "x.svg", "image/svg+xml", 10, "content_type", ""},
		{"html refused", "x.html", "text/html", 10, "content_type", ""},
		{"exe as png", "virus.exe", "image/png", 10, "file_name", ""},
		{"empty", "a.png", "image/png", 0, "size", ""},
		{"photo too big", "a.png", "image/png", MaxPhotoBytes + 1, "size", ""},
		{"document too big", "a.pdf", "application/pdf", MaxDocumentBytes + 1, "size", ""},
		{"no usable name", "///", "image/png", 10, "file_name", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			up, errs := CheckUpload(tc.file, tc.ctype, tc.size)
			if tc.wantField == "" {
				if errs != nil || up.Kind != tc.wantKind || up.Size != tc.size {
					t.Fatalf("got %+v, %v", up, errs)
				}
				return
			}
			if _, ok := errs[tc.wantField]; !ok {
				t.Fatalf("errs = %v, want field %s", errs, tc.wantField)
			}
		})
	}
}

func TestSniffOK(t *testing.T) {
	png := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 20)...)
	pdf := []byte("%PDF-1.7\n...")
	zip := []byte("PK\x03\x04" + strings.Repeat("\x00", 30))
	for name, tc := range map[string]struct {
		ctype string
		head  []byte
		want  bool
	}{
		"png ok":           {"image/png", png, true},
		"pdf ok":           {"application/pdf", pdf, true},
		"docx is zip":      {typeDocx, zip, true},
		"html labeled png": {"image/png", []byte("<html><script>alert(1)</script>"), false},
		"png labeled pdf":  {"application/pdf", png, false},
		"exe labeled docx": {typeDocx, append([]byte("MZ"), bytes.Repeat([]byte{0}, 30)...), false},
		"unknown type":     {"text/plain", []byte("hello"), false},
	} {
		if got := SniffOK(tc.ctype, tc.head); got != tc.want {
			t.Errorf("%s: SniffOK = %v, want %v", name, got, tc.want)
		}
	}
}
