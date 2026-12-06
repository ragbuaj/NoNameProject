package qrlabel

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestAssetURLHoldsOnlyTheID(t *testing.T) {
	id := uuid.New()
	if got, want := AssetURL("https://app.example.test/", id), "https://app.example.test/assets/"+id.String(); got != want {
		t.Errorf("AssetURL = %q, want %q", got, want)
	}
}

func TestSVGIsSelfContained(t *testing.T) {
	svg, err := SVG("https://app.example.test/assets/x")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(svg, "<svg ") || !strings.HasSuffix(svg, "</svg>") || strings.Contains(svg, "<script") || strings.Contains(svg, "href") {
		t.Errorf("unexpected svg: %.120s", svg)
	}
}

func TestSheetEscapesText(t *testing.T) {
	out, err := Sheet("https://app.example.test", []Label{
		{ID: uuid.New(), Code: "AST-1", Name: `<script>alert(1)</script>`, Site: `"><img src=x>`},
		{ID: uuid.New(), Code: "AST-2", Name: "Laptop", Site: "Pusat"},
	})
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if strings.Contains(s, "<script>") || strings.Contains(s, "<img") {
		t.Error("name or site not escaped")
	}
	if strings.Count(s, `class="label"`) != 2 || !strings.Contains(s, "AST-2") {
		t.Error("labels missing")
	}
}
