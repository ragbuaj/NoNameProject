// Package qrlabel draws asset labels: a QR code plus the asset code and name,
// one per cell on a printable sheet (docs/lampiran-label.md).
//
// The QR holds only the address of the asset page, "{base}/assets/{id}": an
// identity, nothing sensitive. Whoever scans it still has to sign in, and
// sees only what their grants allow.
package qrlabel

import (
	"bytes"
	"fmt"
	"html/template"
	"net/url"
	"strings"

	"github.com/google/uuid"
	"rsc.io/qr"
)

// Label is one asset on the sheet.
type Label struct {
	ID   uuid.UUID
	Code string
	Name string
	Site string
}

// AssetURL is what the QR of an asset encodes.
func AssetURL(baseURL string, id uuid.UUID) string {
	return strings.TrimRight(baseURL, "/") + "/assets/" + url.PathEscape(id.String())
}

// SVG draws text as a QR code (medium error correction, quiet zone of 4
// modules). It returns an SVG with no script and no external reference.
func SVG(text string) (string, error) {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return "", fmt.Errorf("qrlabel: encode: %w", err)
	}
	const quiet = 4
	size := code.Size + 2*quiet
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges" role="img" aria-label="Kode QR aset"><rect width="%d" height="%d" fill="#fff"/><path fill="#000" d="`, size, size, size, size)
	for y := range code.Size {
		for x := range code.Size {
			if code.Black(x, y) {
				fmt.Fprintf(&b, "M%d %dh1v1h-1z", x+quiet, y+quiet)
			}
		}
	}
	b.WriteString(`"/></svg>`)
	return b.String(), nil
}

var sheet = template.Must(template.New("sheet").Parse(`<!doctype html>
<html lang="id"><head><meta charset="utf-8"><title>Label aset</title>
<style>
body{margin:0;padding:8mm;font-family:sans-serif}
.grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(60mm,1fr));gap:4mm}
.label{border:.3mm solid #000;padding:3mm;display:flex;gap:3mm;align-items:center;break-inside:avoid}
.label svg{width:24mm;height:24mm;flex:none}
.code{font:bold 4mm monospace;word-break:break-all}
.name{font-size:3.2mm;margin-top:1mm}
.site{font-size:2.8mm;color:#444}
@media print{body{padding:0}}
</style></head><body><div class="grid">
{{range .}}<div class="label">{{.SVG}}<div><div class="code">{{.Code}}</div><div class="name">{{.Name}}</div><div class="site">{{.Site}}</div></div></div>
{{end}}</div></body></html>`))

type cell struct {
	SVG              template.HTML // built by SVG: digits and fixed markup only
	Code, Name, Site string
}

// Sheet renders labels as one printable HTML page. Text is escaped by
// html/template. Serve it with a CSP that forbids scripts.
func Sheet(baseURL string, labels []Label) ([]byte, error) {
	cells := make([]cell, 0, len(labels))
	for _, l := range labels {
		svg, err := SVG(AssetURL(baseURL, l.ID))
		if err != nil {
			return nil, err
		}
		cells = append(cells, cell{SVG: template.HTML(svg), Code: l.Code, Name: l.Name, Site: l.Site}) //nolint:gosec // svg is generated above from numbers only
	}
	var buf bytes.Buffer
	if err := sheet.Execute(&buf, cells); err != nil {
		return nil, fmt.Errorf("qrlabel: render: %w", err)
	}
	return buf.Bytes(), nil
}
