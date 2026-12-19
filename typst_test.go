package report

import (
	"encoding/base64"
	"encoding/json"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	gearkit "github.com/ZhijieGears/gearkit/go"
)

// TestMatchesTypst lays out the case "grouped" and compares it with Typst 0.15.1's layout of the same report
// (tests/sources/typst/grouped.json, from grouped.typ, which tests/make writes): the same pages with the same words
// in the same order, each word's left edge within 0.5 pt and its baseline (the box's bottom) within 1 pt. The
// tolerances cover how the two place a line in its box, not where a row goes: a row is 6 mm, 17 pt.
func TestMatchesTypst(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("tests", "sources", "typst", "grouped.json"))
	if err != nil {
		t.Fatal(err)
	}
	var ref struct {
		Pages [][]struct {
			Text string
			Box  [4]float64
		}
	}
	if err := json.Unmarshal(b, &ref); err != nil {
		t.Fatal(err)
	}
	f := readCases(t, filepath.Join("tests", "cases", "renderReport.json"))
	var req any
	for _, c := range f.Cases {
		if c["note"] == grouped {
			req = c["request"]
		}
	}
	s := serverWith(t, dataDir(t), gearkit.Config{})
	code, _, body, err := post(s.URL+"/report", req)
	if err != nil || code != http.StatusOK {
		t.Fatalf("%d %s %v", code, body, err)
	}
	var res struct{ Pdf string }
	_ = json.Unmarshal(body, &res)
	pdf, _ := base64.StdEncoding.DecodeString(res.Pdf)
	pages, err := pdfWords(pdf)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != len(ref.Pages) {
		t.Fatalf("%d pages, Typst %d", len(pages), len(ref.Pages))
	}
	for p := range pages {
		got, want := pages[p], ref.Pages[p]
		if len(got) != len(want) {
			t.Errorf("page %d: %d words, Typst %d", p+1, len(got), len(want))
			continue
		}
		for i, w := range got {
			r := want[i]
			if w.Text != r.Text || math.Abs(w.XMin-r.Box[0]) > 0.5 || math.Abs(w.YMax-r.Box[3]) > 1 {
				t.Errorf("page %d word %d: %q at %.2f,%.2f; Typst %q at %.2f,%.2f", p+1, i, w.Text, w.XMin, w.YMax, r.Text, r.Box[0], r.Box[3])
			}
		}
	}
}
