// Package importfile reads the spreadsheets people upload for a bulk import
// (issue #16, docs/import.md) and writes the CSV files that go back to them.
//
// Uploads are untrusted, so parsing is defensive:
//
//   - size, row, column, and cell limits are checked while reading, never
//     after the whole file is in memory;
//   - an XLSX is read with archive/zip and encoding/xml only. Nothing is
//     extracted to disk, nothing is evaluated, no macro or external link is
//     followed, and the bytes of every part are counted as they are
//     inflated, so a zip bomb stops at the limit instead of at its header;
//   - a cell is always text. A formula is never calculated: only the value
//     the file stored for it is read, and a CSV cell such as "=1+1" is just
//     those characters;
//   - on the way out (CSV for download) every cell that a spreadsheet could
//     read as a formula is neutralized (SafeCell).
package importfile

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Limits of one import file.
const (
	MaxFileBytes = 5 << 20
	MaxRows      = 2000
	MaxColumns   = 80
	MaxCellRunes = 1000
)

// Format is the kind of file an import comes in.
type Format string

const (
	FormatCSV  Format = "CSV"
	FormatXLSX Format = "XLSX"
)

// ContentType is the content type an upload of this format must declare.
func (f Format) ContentType() string {
	if f == FormatXLSX {
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	}
	return "text/csv"
}

// FormatOfContentType maps a declared content type to a Format.
func FormatOfContentType(ct string) (Format, bool) {
	switch ct {
	case FormatXLSX.ContentType():
		return FormatXLSX, true
	case "text/csv":
		return FormatCSV, true
	}
	return "", false
}

// Why a file is refused. The text is for logs; callers show their own wording
// per error.
var (
	ErrTooLarge       = errors.New("importfile: file too large")
	ErrTooManyRows    = errors.New("importfile: too many rows")
	ErrTooManyColumns = errors.New("importfile: too many columns")
	ErrCellTooLong    = errors.New("importfile: a cell is too long")
	ErrMalformed      = errors.New("importfile: not a readable spreadsheet")
	ErrMacro          = errors.New("importfile: workbook has macros or embedded objects")
	ErrEmpty          = errors.New("importfile: no rows")
	ErrFormatMismatch = errors.New("importfile: content does not match the declared type")
)

// Row is one data row. No is the row as the person sees it in the sheet
// (the header is row 1, so the first data row is 2); for a CSV it is the
// line the record starts on.
type Row struct {
	No    int
	Cells []string
}

// Table is a parsed sheet: the header, then the non-blank rows.
type Table struct {
	Header []string
	Rows   []Row
}

// Sniff reports whether the first bytes of a file are what the declared
// format says. A CSV is text without NUL bytes; an XLSX is a ZIP archive.
func Sniff(f Format, head []byte) bool {
	switch f {
	case FormatXLSX:
		return bytes.HasPrefix(head, []byte("PK\x03\x04"))
	case FormatCSV:
		return !bytes.HasPrefix(head, []byte("PK")) && !bytes.Contains(head, []byte{0}) && utf8TextPrefix(head)
	}
	return false
}

// utf8TextPrefix: valid UTF-8, allowing a character cut off at the end of
// the sample.
func utf8TextPrefix(b []byte) bool {
	for i := len(b) - 1; i >= 0 && i >= len(b)-3; i-- {
		if utf8.RuneStart(b[i]) {
			if !utf8.FullRune(b[i:]) {
				b = b[:i]
			}
			break
		}
	}
	return utf8.Valid(b)
}

// Parse reads data as format. It returns the first sheet of a workbook.
func Parse(f Format, data []byte) (Table, error) {
	if len(data) > MaxFileBytes {
		return Table{}, ErrTooLarge
	}
	var t Table
	var err error
	switch f {
	case FormatCSV:
		t, err = parseCSV(data)
	case FormatXLSX:
		t, err = parseXLSX(data)
	default:
		return Table{}, fmt.Errorf("%w: format %q", ErrMalformed, f)
	}
	if err != nil {
		return Table{}, err
	}
	if len(t.Header) == 0 {
		return Table{}, ErrEmpty
	}
	return t, nil
}

func parseCSV(data []byte) (Table, error) {
	data = bytes.TrimPrefix(data, []byte("\xEF\xBB\xBF"))
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return Table{}, ErrMalformed
	}
	r := csv.NewReader(bytes.NewReader(data))
	r.Comma = detectComma(data)
	r.FieldsPerRecord = -1
	r.ReuseRecord = false

	var t Table
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			// The csv error names a line and a column, never the value.
			return Table{}, fmt.Errorf("%w: csv syntax", ErrMalformed)
		}
		no, _ := r.FieldPos(0) // the line the record starts on, as a spreadsheet shows it
		cells, err := cleanCells(rec)
		if err != nil {
			return Table{}, err
		}
		if blank(cells) {
			continue
		}
		if t.Header == nil {
			t.Header = cells
			continue
		}
		if len(t.Rows) >= MaxRows {
			return Table{}, ErrTooManyRows
		}
		t.Rows = append(t.Rows, Row{No: no, Cells: cells})
	}
	return t, nil
}

// detectComma picks ";" over "," when the header line has more of them: Excel
// in Indonesian locales saves CSV with semicolons. Quoted text is skipped.
func detectComma(data []byte) rune {
	line, _, _ := bytes.Cut(data, []byte("\n"))
	var commas, semis int
	inQuote := false
	for _, b := range line {
		switch {
		case b == '"':
			inQuote = !inQuote
		case inQuote:
		case b == ',':
			commas++
		case b == ';':
			semis++
		}
	}
	if semis > commas {
		return ';'
	}
	return ','
}

// cleanCells trims cells and enforces the column and cell limits.
func cleanCells(rec []string) ([]string, error) {
	// Trailing empty cells are padding (Excel exports them); only a filled
	// cell can make a row too wide.
	end := len(rec)
	for end > 0 && strings.TrimSpace(rec[end-1]) == "" {
		end--
	}
	if end > MaxColumns {
		return nil, ErrTooManyColumns
	}
	out := make([]string, end)
	for i := range out {
		c := strings.TrimSpace(rec[i])
		if utf8.RuneCountInString(c) > MaxCellRunes {
			return nil, ErrCellTooLong
		}
		out[i] = c
	}
	return out, nil
}

func blank(cells []string) bool {
	for _, c := range cells {
		if c != "" {
			return false
		}
	}
	return true
}

// SafeCell neutralizes a cell for a CSV or spreadsheet file that people will
// open in Excel: text that starts like a formula (= + - @, or a tab or
// carriage return that some versions skip) gets a leading apostrophe, which
// Excel shows as plain text. Control characters are dropped.
func SafeCell(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '\t' || r == '\r' || r == '\n' {
			return r
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	if s == "" {
		return s
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + s
	}
	return s
}

// WriteCSV writes records as a CSV that Excel opens correctly (UTF-8 with a
// byte order mark, CRLF line ends). Every cell goes through SafeCell.
func WriteCSV(w io.Writer, records [][]string) error {
	if _, err := w.Write([]byte("\xEF\xBB\xBF")); err != nil {
		return err
	}
	cw := csv.NewWriter(w)
	cw.UseCRLF = true
	for _, rec := range records {
		safe := make([]string, len(rec))
		for i, c := range rec {
			safe[i] = SafeCell(c)
		}
		if err := cw.Write(safe); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}
