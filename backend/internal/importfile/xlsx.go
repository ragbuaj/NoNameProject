package importfile

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Limits on what an XLSX may inflate to. They are checked on the bytes
// actually read, not on the sizes the archive claims.
const (
	maxZipEntries = 200
	maxPartBytes  = 32 << 20
	maxTotalBytes = 64 << 20
)

// inflateBudget is what is left of maxTotalBytes.
type inflateBudget struct{ left int64 }

func (b *inflateBudget) read(f *zip.File) ([]byte, error) {
	limit := max(min(int64(maxPartBytes), b.left), 0)
	if f.UncompressedSize64 > uint64(limit) { // nolint:gosec // limit is clamped to >= 0 above
		return nil, ErrTooLarge
	}
	rc, err := f.Open()
	if err != nil {
		return nil, fmt.Errorf("%w: zip part", ErrMalformed)
	}
	defer func() { _ = rc.Close() }()
	data, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil {
		return nil, fmt.Errorf("%w: zip part", ErrMalformed)
	}
	if int64(len(data)) > limit {
		return nil, ErrTooLarge
	}
	b.left -= int64(len(data))
	return data, nil
}

// macroParts are parts a plain data workbook does not have. Their presence
// means macros, ActiveX, embedded objects, or links to other files.
var macroParts = []string{"vbaproject", "xl/macrosheets/", "xl/dialogsheets/", "xl/embeddings/", "xl/activex/", "xl/externallinks/", "xl/ctrlprops/"}

func parseXLSX(data []byte) (Table, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return Table{}, fmt.Errorf("%w: not a zip archive", ErrMalformed)
	}
	if len(zr.File) > maxZipEntries {
		return Table{}, fmt.Errorf("%w: too many parts", ErrMalformed)
	}
	parts := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		lower := strings.ToLower(f.Name)
		for _, m := range macroParts {
			if strings.Contains(lower, m) {
				return Table{}, ErrMacro
			}
		}
		if _, dup := parts[f.Name]; dup {
			return Table{}, fmt.Errorf("%w: duplicate part", ErrMalformed)
		}
		parts[f.Name] = f
	}
	budget := &inflateBudget{left: maxTotalBytes}

	if f := parts["[Content_Types].xml"]; f != nil {
		ct, err := budget.read(f)
		if err != nil {
			return Table{}, err
		}
		if bytes.Contains(bytes.ToLower(ct), []byte("macroenabled")) {
			return Table{}, ErrMacro
		}
	} else {
		return Table{}, fmt.Errorf("%w: not a workbook", ErrMalformed)
	}

	sheetPath, err := firstSheetPath(parts, budget)
	if err != nil {
		return Table{}, err
	}
	var shared []string
	if f := parts["xl/sharedStrings.xml"]; f != nil {
		raw, err := budget.read(f)
		if err != nil {
			return Table{}, err
		}
		if shared, err = readSharedStrings(raw); err != nil {
			return Table{}, err
		}
	}
	f := parts[sheetPath]
	if f == nil {
		return Table{}, fmt.Errorf("%w: sheet missing", ErrMalformed)
	}
	raw, err := budget.read(f)
	if err != nil {
		return Table{}, err
	}
	return readSheet(raw, shared)
}

// newDecoder refuses DOCTYPE and entity tricks: Go does not expand custom
// entities, and a document type declaration is not valid in OOXML.
func newDecoder(raw []byte) *xml.Decoder {
	d := xml.NewDecoder(bytes.NewReader(raw))
	d.Strict = true
	return d
}

var errDirective = fmt.Errorf("%w: xml directive", ErrMalformed)

// next returns the next token, refusing a directive (<!DOCTYPE ...>).
func next(d *xml.Decoder) (xml.Token, error) {
	tok, err := d.Token()
	if err != nil {
		return nil, err
	}
	if _, ok := tok.(xml.Directive); ok {
		return nil, errDirective
	}
	return tok, nil
}

func xmlErr(err error) error {
	if errors.Is(err, io.EOF) || errors.Is(err, ErrMalformed) || errors.Is(err, ErrTooManyRows) ||
		errors.Is(err, ErrTooManyColumns) || errors.Is(err, ErrCellTooLong) {
		return err
	}
	return fmt.Errorf("%w: xml", ErrMalformed)
}

// firstSheetPath finds the part of the first sheet through workbook.xml and
// its relationships; a workbook without them falls back to sheet1.
func firstSheetPath(parts map[string]*zip.File, b *inflateBudget) (string, error) {
	const fallback = "xl/worksheets/sheet1.xml"
	wb, rels := parts["xl/workbook.xml"], parts["xl/_rels/workbook.xml.rels"]
	if wb == nil || rels == nil {
		return fallback, nil
	}
	wbRaw, err := b.read(wb)
	if err != nil {
		return "", err
	}
	var rid string
	d := newDecoder(wbRaw)
	for rid == "" {
		tok, err := next(d)
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return "", xmlErr(err)
		}
		if se, ok := tok.(xml.StartElement); ok && se.Name.Local == "sheet" {
			for _, a := range se.Attr {
				if a.Name.Local == "id" {
					rid = a.Value
				}
			}
			break
		}
	}
	if rid == "" {
		return fallback, nil
	}
	relRaw, err := b.read(rels)
	if err != nil {
		return "", err
	}
	d = newDecoder(relRaw)
	for {
		tok, err := next(d)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return fallback, nil
			}
			return "", xmlErr(err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "Relationship" {
			continue
		}
		var id, target string
		for _, a := range se.Attr {
			switch a.Name.Local {
			case "Id":
				id = a.Value
			case "Target":
				target = a.Value
			}
		}
		if id != rid || target == "" {
			continue
		}
		if strings.HasPrefix(target, "/") {
			return strings.TrimPrefix(path.Clean(target), "/"), nil
		}
		return path.Join("xl", target), nil
	}
}

// readSharedStrings returns the table of strings cells point at. Text is
// the concatenation of the <t> runs of an item; phonetic hints are skipped.
func readSharedStrings(raw []byte) ([]string, error) {
	var out []string
	d := newDecoder(raw)
	var cur strings.Builder
	inSI, inT, phonetic := false, false, 0
	for {
		tok, err := next(d)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return out, nil
			}
			return nil, xmlErr(err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "si":
				inSI = true
				cur.Reset()
			case "rPh":
				phonetic++
			case "t":
				inT = inSI && phonetic == 0
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "si":
				inSI = false
				out = append(out, cur.String())
				if len(out) > MaxRows*MaxColumns*4 {
					return nil, ErrTooLarge
				}
			case "rPh":
				phonetic--
			case "t":
				inT = false
			}
		case xml.CharData:
			if inT {
				if cur.Len()+len(t) > MaxCellRunes*4 {
					return nil, ErrCellTooLong
				}
				cur.Write(t)
			}
		}
	}
}

// colIndex turns the letters of a cell reference ("C7" -> 2). -1 if there
// are none.
func colIndex(ref string) int {
	col := 0
	n := 0
	for _, r := range ref {
		if r < 'A' || r > 'Z' {
			break
		}
		col = col*26 + int(r-'A') + 1
		n++
		if n > 3 {
			return MaxColumns + 1
		}
	}
	if n == 0 {
		return -1
	}
	return col - 1
}

// readSheet reads cell values as text. A formula's <f> is skipped: only the
// value stored next to it is read.
func readSheet(raw []byte, shared []string) (Table, error) {
	var t Table
	d := newDecoder(raw)

	var (
		rowNo, lastRow int
		cells          []string
		rowHasData     bool
		col, lastCol   int
		cellType       string
		val            strings.Builder
		inV, inIS, inT bool
		skip           int // depth inside <f>, <extLst>, phonetic runs
	)
	flushRow := func() error {
		defer func() { cells, rowHasData = nil, false }()
		if !rowHasData {
			return nil
		}
		for len(cells) > 0 && cells[len(cells)-1] == "" {
			cells = cells[:len(cells)-1]
		}
		if t.Header == nil {
			t.Header = cells
			return nil
		}
		if len(t.Rows) >= MaxRows {
			return ErrTooManyRows
		}
		t.Rows = append(t.Rows, Row{No: rowNo, Cells: cells})
		return nil
	}

	for {
		tok, err := next(d)
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return Table{}, xmlErr(err)
		}
		switch e := tok.(type) {
		case xml.StartElement:
			if skip > 0 {
				skip++
				continue
			}
			switch e.Name.Local {
			case "f", "extLst", "rPh":
				skip = 1
			case "row":
				rowNo = lastRow + 1
				for _, a := range e.Attr {
					if a.Name.Local == "r" {
						if n, err := strconv.Atoi(a.Value); err == nil && n > 0 {
							rowNo = n
						}
					}
				}
				lastRow = rowNo
				cells, rowHasData, lastCol = nil, false, -1
			case "c":
				col = lastCol + 1
				cellType = ""
				val.Reset()
				for _, a := range e.Attr {
					switch a.Name.Local {
					case "r":
						if c := colIndex(a.Value); c >= 0 {
							col = c
						}
					case "t":
						cellType = a.Value
					}
				}
				lastCol = col
			case "v":
				inV = true
			case "is":
				inIS = true
			case "t":
				inT = inIS
			}
		case xml.EndElement:
			if skip > 0 {
				skip--
				continue
			}
			switch e.Name.Local {
			case "v":
				inV = false
			case "is":
				inIS = false
			case "t":
				inT = false
			case "c":
				text, err := cellText(cellType, val.String(), shared)
				if err != nil {
					return Table{}, err
				}
				text = strings.TrimSpace(text)
				if text == "" {
					continue
				}
				if col >= MaxColumns {
					return Table{}, ErrTooManyColumns
				}
				if utf8.RuneCountInString(text) > MaxCellRunes {
					return Table{}, ErrCellTooLong
				}
				for len(cells) <= col {
					cells = append(cells, "")
				}
				cells[col] = text
				rowHasData = true
			case "row":
				if err := flushRow(); err != nil {
					return Table{}, err
				}
			}
		case xml.CharData:
			if skip == 0 && (inV || inT) {
				if val.Len()+len(e) > MaxCellRunes*4 {
					return Table{}, ErrCellTooLong
				}
				val.Write(e)
			}
		}
	}
	return t, nil
}

// cellText turns a stored value into text by the cell type: s = shared
// string, b = boolean, everything else (numbers, inline and formula
// strings, errors, ISO dates) is the text as stored.
func cellText(typ, v string, shared []string) (string, error) {
	switch typ {
	case "s":
		i, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil || i < 0 || i >= len(shared) {
			return "", fmt.Errorf("%w: shared string index", ErrMalformed)
		}
		return shared[i], nil
	case "b":
		if strings.TrimSpace(v) == "1" {
			return "true", nil
		}
		return "false", nil
	}
	return v, nil
}
