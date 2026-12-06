package importfile

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestParseCSV(t *testing.T) {
	data := "\xEF\xBB\xBFname;roles\r\n\"PT; Satu\";SUPPLIER\r\n\r\n=1+1;SERVICE\r\n"
	tab, err := Parse(FormatCSV, []byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(tab.Header, "|"); got != "name|roles" {
		t.Fatalf("header = %q (BOM must go, semicolon must be detected)", got)
	}
	if len(tab.Rows) != 2 || tab.Rows[0].Cells[0] != "PT; Satu" {
		t.Fatalf("rows = %+v", tab.Rows)
	}
	// The blank record still counts for the row number people see.
	if tab.Rows[1].No != 4 {
		t.Errorf("row no = %d, want 4", tab.Rows[1].No)
	}
	// A formula stays the text it is.
	if tab.Rows[1].Cells[0] != "=1+1" {
		t.Errorf("formula cell = %q", tab.Rows[1].Cells[0])
	}
}

func TestParseCSVLimits(t *testing.T) {
	var b strings.Builder
	b.WriteString("a\n")
	for range MaxRows + 1 {
		b.WriteString("x\n")
	}
	if _, err := Parse(FormatCSV, []byte(b.String())); !errors.Is(err, ErrTooManyRows) {
		t.Errorf("too many rows: %v", err)
	}
	wide := strings.Repeat("c,", MaxColumns) + "last\nx\n"
	if _, err := Parse(FormatCSV, []byte(wide)); !errors.Is(err, ErrTooManyColumns) {
		t.Errorf("too many columns: %v", err)
	}
	if _, err := Parse(FormatCSV, []byte("a\n"+strings.Repeat("x", MaxCellRunes+1))); !errors.Is(err, ErrCellTooLong) {
		t.Errorf("long cell: %v", err)
	}
	if _, err := Parse(FormatCSV, make([]byte, MaxFileBytes+1)); !errors.Is(err, ErrTooLarge) {
		t.Errorf("large file: %v", err)
	}
	if _, err := Parse(FormatCSV, []byte("a\x00b\n")); !errors.Is(err, ErrMalformed) {
		t.Errorf("NUL byte: %v", err)
	}
	if _, err := Parse(FormatCSV, []byte("a\n\"open\n")); !errors.Is(err, ErrMalformed) {
		t.Errorf("bad quotes: %v", err)
	}
	if _, err := Parse(FormatCSV, []byte("\n\n")); !errors.Is(err, ErrEmpty) {
		t.Errorf("empty: %v", err)
	}
}

// xlsx builds a workbook in memory from named parts.
func xlsx(t *testing.T, parts map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range parts {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

const contentTypes = `<?xml version="1.0"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"></Types>`

func basicWorkbook(sheet string) map[string]string {
	return map[string]string{
		"[Content_Types].xml": contentTypes,
		"xl/workbook.xml": `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
			<sheets><sheet name="A" sheetId="1" r:id="rId9"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
			<Relationship Id="rId9" Target="worksheets/data.xml"/></Relationships>`,
		"xl/sharedStrings.xml":   `<sst><si><t>name</t></si><si><r><t>PT </t></r><r><t>Satu</t></r></si><si><t>=SUM(A1)</t></si></sst>`,
		"xl/worksheets/data.xml": sheet,
	}
}

func TestParseXLSX(t *testing.T) {
	sheet := `<worksheet><sheetData>
		<row r="1"><c r="A1" t="s"><v>0</v></c><c r="C1" t="inlineStr"><is><t>qty</t></is></c></row>
		<row r="2"><c r="A2" t="s"><v>1</v></c><c r="C2"><v>12</v></c></row>
		<row r="3"><c r="A3" t="s"><v>2</v></c><c r="B3"><f>1+1</f><v>2</v></c></row>
		<row r="4"/>
	</sheetData></worksheet>`
	tab, err := Parse(FormatXLSX, xlsx(t, basicWorkbook(sheet)))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(tab.Header, "|"); got != "name||qty" {
		t.Fatalf("header = %q", got)
	}
	if len(tab.Rows) != 2 {
		t.Fatalf("rows = %+v", tab.Rows)
	}
	if got := tab.Rows[0].Cells; got[0] != "PT Satu" || got[2] != "12" {
		t.Errorf("row 2 = %q", got)
	}
	// The formula is not evaluated or read: its text is a plain string, and the
	// cell with <f> holds only its stored value.
	if got := tab.Rows[1].Cells; got[0] != "=SUM(A1)" || got[1] != "2" {
		t.Errorf("row 3 = %q", got)
	}
	if tab.Rows[1].No != 3 {
		t.Errorf("row no = %d", tab.Rows[1].No)
	}
}

func TestParseXLSXRefusals(t *testing.T) {
	sheet := `<worksheet><sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>x</t></is></c></row></sheetData></worksheet>`

	macro := basicWorkbook(sheet)
	macro["xl/vbaProject.bin"] = "x"
	if _, err := Parse(FormatXLSX, xlsx(t, macro)); !errors.Is(err, ErrMacro) {
		t.Errorf("vba part: %v", err)
	}
	macroCT := basicWorkbook(sheet)
	macroCT["[Content_Types].xml"] = `<Types><Override ContentType="application/vnd.ms-excel.sheet.macroEnabled.main+xml"/></Types>`
	if _, err := Parse(FormatXLSX, xlsx(t, macroCT)); !errors.Is(err, ErrMacro) {
		t.Errorf("macroEnabled content type: %v", err)
	}
	linked := basicWorkbook(sheet)
	linked["xl/externalLinks/externalLink1.xml"] = "x"
	if _, err := Parse(FormatXLSX, xlsx(t, linked)); !errors.Is(err, ErrMacro) {
		t.Errorf("external link: %v", err)
	}
	doctype := basicWorkbook(`<!DOCTYPE x [<!ENTITY a "aaaa">]>` + sheet)
	if _, err := Parse(FormatXLSX, xlsx(t, doctype)); !errors.Is(err, ErrMalformed) {
		t.Errorf("doctype: %v", err)
	}
	if _, err := Parse(FormatXLSX, []byte("not a zip")); !errors.Is(err, ErrMalformed) {
		t.Errorf("not a zip: %v", err)
	}
	if _, err := Parse(FormatXLSX, xlsx(t, map[string]string{"hello.txt": "x"})); !errors.Is(err, ErrMalformed) {
		t.Errorf("not a workbook: %v", err)
	}
	badIndex := basicWorkbook(`<worksheet><sheetData><row><c t="s"><v>99</v></c></row></sheetData></worksheet>`)
	if _, err := Parse(FormatXLSX, xlsx(t, badIndex)); !errors.Is(err, ErrMalformed) {
		t.Errorf("shared string index: %v", err)
	}
}

// A zip bomb: a few KiB on disk, far more than the limit once inflated. It
// must be stopped by counting inflated bytes.
func TestParseXLSXZipBomb(t *testing.T) {
	big := strings.Repeat("A", maxPartBytes+1024)
	parts := basicWorkbook(`<worksheet><sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>` + big + `</t></is></c></row></sheetData></worksheet>`)
	data := xlsx(t, parts)
	if len(data) > MaxFileBytes {
		t.Fatalf("test archive is %d bytes, should compress well below the file limit", len(data))
	}
	if _, err := Parse(FormatXLSX, data); !errors.Is(err, ErrTooLarge) {
		t.Errorf("zip bomb: %v", err)
	}
}

func TestParseXLSXLimits(t *testing.T) {
	var b strings.Builder
	b.WriteString(`<worksheet><sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>h</t></is></c></row>`)
	for i := 2; i <= MaxRows+2; i++ {
		fmt.Fprintf(&b, `<row r="%d"><c r="A%d" t="inlineStr"><is><t>x</t></is></c></row>`, i, i)
	}
	b.WriteString(`</sheetData></worksheet>`)
	if _, err := Parse(FormatXLSX, xlsx(t, basicWorkbook(b.String()))); !errors.Is(err, ErrTooManyRows) {
		t.Errorf("too many rows: %v", err)
	}
	wide := `<worksheet><sheetData><row r="1"><c r="ZZ1" t="inlineStr"><is><t>far</t></is></c></row></sheetData></worksheet>`
	if _, err := Parse(FormatXLSX, xlsx(t, basicWorkbook(wide))); !errors.Is(err, ErrTooManyColumns) {
		t.Errorf("too many columns: %v", err)
	}
}

func TestSniff(t *testing.T) {
	zipHead := []byte("PK\x03\x04rest")
	cases := []struct {
		f    Format
		head []byte
		want bool
	}{
		{FormatXLSX, zipHead, true},
		{FormatXLSX, []byte("a,b\n"), false},
		{FormatCSV, []byte("a,b\n1,2\n"), true},
		{FormatCSV, zipHead, false},
		{FormatCSV, []byte("a\x00b"), false},
		{FormatCSV, []byte("caf\xc3"), true}, // cut in the middle of a character
		{FormatCSV, []byte("\xff\xfe\xfd"), false},
	}
	for _, c := range cases {
		if got := Sniff(c.f, c.head); got != c.want {
			t.Errorf("Sniff(%s, %q) = %v", c.f, c.head, got)
		}
	}
}

func TestSafeCell(t *testing.T) {
	for in, want := range map[string]string{
		"=1+1": "'=1+1", "+62812": "'+62812", "-5": "'-5", "@SUM(A1)": "'@SUM(A1)",
		"\t=x": "'\t=x", "normal": "normal", "": "", "a=b": "a=b", "x\x00y": "xy",
	} {
		if got := SafeCell(in); got != want {
			t.Errorf("SafeCell(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWriteCSVEscapesEveryCell(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteCSV(&buf, [][]string{{"row", "msg"}, {"2", "=cmd|' /C calc'!A0"}}); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.HasPrefix(out, "\xEF\xBB\xBF") || !strings.Contains(out, "'=cmd") || strings.Contains(out, ",=cmd") {
		t.Errorf("output = %q", out)
	}
}
