package attachments

import (
	"archive/zip"
	"bytes"
	"cmp"
	"encoding/xml"
	"errors"
	"io"
	"slices"
	"strings"
)

const (
	maxOOXMLEntries        = 2000
	maxOOXMLSingleBytes    = 32 << 20
	maxOOXMLTotalBytes     = 100 << 20
	maxOOXMLRatioThreshold = 1 << 20
	maxOOXMLRatio          = 100
)

// dangerousOOXMLPaths are archive paths that indicate macros, ActiveX
// controls, embedded objects, or external links.
var dangerousOOXMLPaths = []string{
	"vbaproject",
	"activex/",
	"embeddings/",
	"macrosheets/",
	"dialogsheets/",
	"externallinks/",
	"ctrlprops/",
}

// dangerousOOXMLContentMarkers are content-type or relationship markers for
// macro-enabled or active Office content.
var dangerousOOXMLContentMarkers = []string{
	"macroenabled",
	"vbaproject",
	"activex",
	"oleobject",
	"macrosheet",
	"dialogsheet",
}

// IsOOXML reports whether contentType is an OOXML document type (.docx or .xlsx).
func IsOOXML(contentType string) bool {
	return contentType == typeDocx || contentType == typeXlsx
}

type zipDataRange struct {
	start uint64
	end   uint64
}

// ValidateOOXML verifies that data is a safe, well-formed OOXML archive
// matching contentType (.docx or .xlsx). It rejects arbitrary ZIPs, type
// mismatches, zip bombs, overlapping entries, path traversal entries,
// macros/active content, dangerous external relationships, and XML
// DOCTYPE/ENTITY declarations.
func ValidateOOXML(contentType string, data []byte) bool {
	if !IsOOXML(contentType) {
		return false
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return false
	}
	if len(zr.File) == 0 || len(zr.File) > maxOOXMLEntries {
		return false
	}

	archiveSize := uint64(len(data))
	seen := make(map[string]struct{}, len(zr.File))
	ranges := make([]zipDataRange, 0, len(zr.File))
	var (
		declaredTotal    uint64
		contentTypesFile *zip.File
		hasWordDoc       bool
		hasWorkbook      bool
	)

	for _, f := range zr.File {
		if !safeZipPath(f.Name) {
			return false
		}
		lower := strings.ToLower(f.Name)
		if _, dup := seen[lower]; dup {
			return false
		}
		seen[lower] = struct{}{}

		if isDangerousOOXMLPath(lower) {
			return false
		}
		if f.UncompressedSize64 > maxOOXMLSingleBytes {
			return false
		}
		comp := min(f.CompressedSize64, archiveSize)
		if exceedsRatio(f.UncompressedSize64, comp) {
			return false
		}
		if f.UncompressedSize64 > maxOOXMLTotalBytes-declaredTotal {
			return false
		}
		declaredTotal += f.UncompressedSize64

		off, err := f.DataOffset()
		if err != nil || off < 0 {
			return false
		}
		if f.CompressedSize64 > 0 {
			uoff := uint64(off)
			if uoff > archiveSize || f.CompressedSize64 > archiveSize-uoff {
				return false
			}
			ranges = append(ranges, zipDataRange{start: uoff, end: uoff + f.CompressedSize64})
		}

		switch f.Name {
		case "[Content_Types].xml":
			contentTypesFile = f
		case "word/document.xml":
			hasWordDoc = true
		case "xl/workbook.xml":
			hasWorkbook = true
		}
	}

	if hasOverlappingRanges(ranges) {
		return false
	}
	if contentTypesFile == nil {
		return false
	}
	switch contentType {
	case typeDocx:
		if !hasWordDoc {
			return false
		}
	case typeXlsx:
		if !hasWorkbook {
			return false
		}
	default:
		return false
	}

	remaining := int64(maxOOXMLTotalBytes)
	var totalOut uint64
	archiveDenom := max(archiveSize, uint64(1))

	// Parse and validate [Content_Types].xml first so XML extensions and
	// overrides declared there are also parsed as XML.
	ctLimit := min(int64(maxOOXMLSingleBytes), remaining)
	ctRaw, ok := readZipEntryBounded(contentTypesFile, ctLimit)
	if !ok {
		return false
	}
	if exceedsRatio(uint64(len(ctRaw)), min(contentTypesFile.CompressedSize64, archiveSize)) {
		return false
	}
	remaining -= int64(len(ctRaw))
	totalOut += uint64(len(ctRaw))
	if exceedsRatio(totalOut, archiveDenom) {
		return false
	}
	if !safeOOXMLPart("[content_types].xml", ctRaw) {
		return false
	}
	xmlExts, xmlOverrides := collectXMLContentTypes(ctRaw)

	for _, f := range zr.File {
		if f == contentTypesFile || strings.HasSuffix(f.Name, "/") {
			continue
		}
		limit := min(int64(maxOOXMLSingleBytes), remaining)
		comp := min(f.CompressedSize64, archiveSize)
		lower := strings.ToLower(f.Name)
		if isXMLPart(lower, xmlExts, xmlOverrides) {
			raw, ok := readZipEntryBounded(f, limit)
			if !ok {
				return false
			}
			if exceedsRatio(uint64(len(raw)), comp) {
				return false
			}
			remaining -= int64(len(raw))
			totalOut += uint64(len(raw))
			if exceedsRatio(totalOut, archiveDenom) {
				return false
			}
			if !safeOOXMLPart(lower, raw) {
				return false
			}
			continue
		}
		n, ok := discardZipEntryBounded(f, limit)
		if !ok || n < 0 {
			return false
		}
		un := uint64(n)
		if exceedsRatio(un, comp) {
			return false
		}
		remaining -= n
		totalOut += un
		if exceedsRatio(totalOut, archiveDenom) {
			return false
		}
	}

	return true
}

func hasOverlappingRanges(ranges []zipDataRange) bool {
	if len(ranges) < 2 {
		return false
	}
	slices.SortFunc(ranges, func(a, b zipDataRange) int {
		if c := cmp.Compare(a.start, b.start); c != 0 {
			return c
		}
		return cmp.Compare(a.end, b.end)
	})
	for i := 1; i < len(ranges); i++ {
		if ranges[i].start < ranges[i-1].end {
			return true
		}
	}
	return false
}

func safeZipPath(name string) bool {
	if name == "" || strings.HasPrefix(name, "/") || strings.ContainsAny(name, "\\\x00") {
		return false
	}
	trimmed := strings.TrimSuffix(name, "/")
	if trimmed == "" {
		return false
	}
	for _, seg := range strings.Split(trimmed, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

func isDangerousOOXMLPath(lower string) bool {
	for _, p := range dangerousOOXMLPaths {
		if strings.Contains(lower, p) {
			return true
		}
	}
	return strings.HasSuffix(lower, ".bin")
}

func exceedsRatio(uncompressed, compressed uint64) bool {
	if uncompressed <= maxOOXMLRatioThreshold {
		return false
	}
	return compressed == 0 || uncompressed/compressed > maxOOXMLRatio
}

func isXMLContentType(ct string) bool {
	ct = strings.ToLower(strings.TrimSpace(ct))
	if semi := strings.IndexByte(ct, ';'); semi >= 0 {
		ct = strings.TrimSpace(ct[:semi])
	}
	return ct == "application/xml" ||
		ct == "text/xml" ||
		strings.HasSuffix(ct, "+xml") ||
		strings.Contains(ct, "vml")
}

func collectXMLContentTypes(raw []byte) (xmlExts, xmlOverrides map[string]struct{}) {
	xmlExts = map[string]struct{}{}
	xmlOverrides = map[string]struct{}{}
	dec := xml.NewDecoder(bytes.NewReader(raw))
	dec.Strict = true
	dec.CharsetReader = nil
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch {
		case strings.EqualFold(se.Name.Local, "Default"):
			var ext, ct string
			for _, a := range se.Attr {
				switch {
				case strings.EqualFold(a.Name.Local, "Extension"):
					ext = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(a.Value)), ".")
				case strings.EqualFold(a.Name.Local, "ContentType"):
					ct = a.Value
				}
			}
			if ext != "" && isXMLContentType(ct) {
				xmlExts[ext] = struct{}{}
			}
		case strings.EqualFold(se.Name.Local, "Override"):
			var partName, ct string
			for _, a := range se.Attr {
				switch {
				case strings.EqualFold(a.Name.Local, "PartName"):
					partName = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(a.Value)), "/")
				case strings.EqualFold(a.Name.Local, "ContentType"):
					ct = a.Value
				}
			}
			if partName != "" && isXMLContentType(ct) {
				xmlOverrides[partName] = struct{}{}
			}
		}
	}
	return xmlExts, xmlOverrides
}

func isXMLPart(lower string, xmlExts, xmlOverrides map[string]struct{}) bool {
	if lower == "[content_types].xml" ||
		lower == "_rels/.rels" ||
		strings.HasSuffix(lower, ".xml") ||
		strings.HasSuffix(lower, ".rels") ||
		strings.HasSuffix(lower, ".vml") ||
		strings.HasSuffix(lower, ".rdf") {
		return true
	}
	if _, ok := xmlOverrides[lower]; ok {
		return true
	}
	if dot := strings.LastIndexByte(lower, '.'); dot >= 0 && dot+1 < len(lower) {
		if _, ok := xmlExts[lower[dot+1:]]; ok {
			return true
		}
	}
	return false
}

func readZipEntryBounded(f *zip.File, limit int64) ([]byte, bool) {
	rc, err := f.Open()
	if err != nil {
		return nil, false
	}
	defer func() { _ = rc.Close() }()
	raw, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil || int64(len(raw)) > limit {
		return nil, false
	}
	return raw, true
}

func discardZipEntryBounded(f *zip.File, limit int64) (int64, bool) {
	rc, err := f.Open()
	if err != nil {
		return 0, false
	}
	defer func() { _ = rc.Close() }()
	n, err := io.Copy(io.Discard, io.LimitReader(rc, limit+1))
	if err != nil || n > limit {
		return 0, false
	}
	return n, true
}

func safeOOXMLPart(lower string, raw []byte) bool {
	if bytes.IndexByte(raw, 0) >= 0 {
		return false
	}
	dec := xml.NewDecoder(bytes.NewReader(raw))
	dec.Strict = true
	dec.CharsetReader = nil
	isRels := strings.HasSuffix(lower, ".rels")

	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return true
		}
		if err != nil {
			return false
		}
		switch t := tok.(type) {
		case xml.Directive:
			return false
		case xml.StartElement:
			for _, a := range t.Attr {
				val := strings.ToLower(a.Value)
				for _, m := range dangerousOOXMLContentMarkers {
					if strings.Contains(val, m) {
						return false
					}
				}
			}
			if isRels && strings.EqualFold(t.Name.Local, "Relationship") {
				if !safeRelationshipElement(t.Attr) {
					return false
				}
			}
		}
	}
}

func safeRelationshipElement(attrs []xml.Attr) bool {
	var targetMode, relType, target string
	for _, a := range attrs {
		switch {
		case strings.EqualFold(a.Name.Local, "TargetMode"):
			targetMode = strings.TrimSpace(a.Value)
		case strings.EqualFold(a.Name.Local, "Type"):
			relType = strings.TrimSpace(a.Value)
		case strings.EqualFold(a.Name.Local, "Target"):
			target = strings.TrimSpace(a.Value)
		}
	}
	if strings.EqualFold(targetMode, "external") {
		if !strings.HasSuffix(strings.ToLower(relType), "/hyperlink") {
			return false
		}
		lt := strings.ToLower(target)
		if !strings.HasPrefix(lt, "http://") && !strings.HasPrefix(lt, "https://") && !strings.HasPrefix(lt, "mailto:") {
			return false
		}
	}
	return true
}
