package report

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"

	gearkit "github.com/ZhijieGears/gearkit/go"

	"github.com/ZhijieGears/report/gen"
	"github.com/ZhijieGears/report/ops"
)

func init() {
	rejected = []struct {
		name, path string
		body       any
	}{
		{"no definition", "/report", map[string]any{"data": map[string]any{"columns": []any{map[string]any{"name": "a", "type": "text"}}, "rows": []any{}}}},
		{"a colour that is not #RRGGBB", "/report", reportBody(map[string]any{"font": map[string]any{"color": "red"}}, nil)},
		{"a column type not in the contract", "/report", map[string]any{"definition": map[string]any{}, "data": map[string]any{"columns": []any{map[string]any{"name": "a", "type": "money"}}, "rows": []any{}}}},
		{"more groups than 8", "/report", reportBody(map[string]any{"groups": make([]any, 9)}, nil)},
		{"a sheet that is not an object", "/overprint", map[string]any{"form": map[string]any{"fields": []any{map[string]any{"name": "a", "x_mm": 1, "y_mm": 1, "width_mm": 1, "height_mm": 1}}}, "sheets": []any{"x"}}},
	}
}

func reportBody(def map[string]any, rows []any) map[string]any {
	if rows == nil {
		rows = []any{}
	}
	return map[string]any{"definition": def, "data": map[string]any{"columns": []any{map[string]any{"name": "a", "type": "text"}, map[string]any{"name": "n", "type": "number"}}, "rows": rows}}
}

func textEl(value ...any) map[string]any {
	return map[string]any{"x_mm": 0, "y_mm": 0, "width_mm": 50, "height_mm": 6, "value": value}
}

func band(h float64, els ...any) map[string]any {
	return map[string]any{"height_mm": h, "elements": els}
}

// The problems of a definition or data the Gear cannot use: never retryable, with the code and the place. (contract/openapi.yaml)
func TestProblems(t *testing.T) {
	s := serverWith(t, dataDir(t), gearkit.Config{})
	many := make([]any, ops.MaxPages+1)
	for i := range many {
		many[i] = []any{fmt.Sprint(i), "1"}
	}
	cols := make([]any, ops.MaxCrossColumns+1)
	for i := range cols {
		cols[i] = []any{fmt.Sprint(i), "1"}
	}
	for _, c := range []struct {
		name, path, code, detail string
		body                     any
	}{
		{"a field of no column", "/report", ops.CodeInvalidDefinition, "/definition/detail/elements/0/value/0/field: no column \"x\"", reportBody(map[string]any{"detail": band(6, textEl(map[string]any{"field": "x"}))}, nil)},
		{"a group's total in the title", "/report", ops.CodeInvalidDefinition, "/definition/title/elements/0/value/0/total/group: no group on \"a\"", reportBody(map[string]any{"title": band(6, textEl(map[string]any{"total": map[string]any{"fn": "count", "scope": "group", "group": "a"}})), "groups": []any{map[string]any{"field": "a"}}}, nil)},
		{"a part with two values", "/report", ops.CodeInvalidDefinition, "/definition/detail/elements/0/value/0: a part has exactly one of text, field, total and page", reportBody(map[string]any{"detail": band(6, textEl(map[string]any{"text": "x", "field": "a"}))}, nil)},
		{"a growing text with the page count", "/report", ops.CodeInvalidDefinition, "/definition/summary/elements/0/grow: a text with a value known only later does not grow", reportBody(map[string]any{"summary": band(6, map[string]any{"x_mm": 0, "y_mm": 0, "width_mm": 50, "height_mm": 6, "grow": true, "value": []any{map[string]any{"page": "count"}}})}, nil)},
		{"a font that is not bundled", "/report", ops.CodeInvalidDefinition, "/definition/font/font_family: no bundled font family \"Comic Sans\"", reportBody(map[string]any{"font": map[string]any{"font_family": "Comic Sans"}}, nil)},
		{"a sum of a text column", "/report", ops.CodeInvalidDefinition, "/definition/summary/elements/0/value/0/total/field: sum takes a number column; \"a\" is text", reportBody(map[string]any{"summary": band(6, textEl(map[string]any{"total": map[string]any{"fn": "sum", "field": "a"}}))}, nil)},
		{"a page total in the detail", "/report", ops.CodeInvalidDefinition, "/definition/detail/elements/0/value/0/total: page totals go in page headers, page footers and column headers", reportBody(map[string]any{"detail": band(6, textEl(map[string]any{"total": map[string]any{"fn": "count", "scope": "page"}}))}, nil)},
		{"a number cell that is not a number", "/report", ops.CodeInvalidData, "/data/rows/1/1: column \"n\": not a decimal number", reportBody(map[string]any{"detail": band(6, textEl(map[string]any{"field": "a"}))}, []any{[]any{"x", "1"}, []any{"y", "1,5"}})},
		{"more pages than the limit", "/report", ops.CodeTooLarge, fmt.Sprintf("the report has more than %d pages", ops.MaxPages), reportBody(map[string]any{"detail": band(267, textEl(map[string]any{"field": "a"}))}, many)},
		{"more crosstab columns than the limit", "/report", ops.CodeTooLarge, fmt.Sprintf("the crosstab has more than %d columns", ops.MaxCrossColumns), reportBody(map[string]any{"crosstab": map[string]any{"rows": []any{"n"}, "column": "a", "measure": map[string]any{"fn": "count"}}}, cols)},
		{"a sheet naming no field", "/overprint", ops.CodeInvalidDefinition, "/sheets/0/b: no field \"b\" on the form", map[string]any{"form": map[string]any{"fields": []any{map[string]any{"name": "a", "x_mm": 1, "y_mm": 1, "width_mm": 1, "height_mm": 1}}}, "sheets": []any{map[string]any{"b": "x"}}}},
	} {
		code, ct, body, err := post(s.URL+c.path, c.body)
		var p map[string]any
		_ = json.Unmarshal(body, &p)
		if err != nil || code != http.StatusBadRequest || ct != "application/problem+json" || p["code"] != c.code || p["retryable"] != false || p["detail"] != c.detail {
			t.Errorf("%s: %d %s %s", c.name, code, ct, body)
		}
	}
}

// A report whose time budget (the Gear-Timeout header, milliseconds) runs out answers gear.timeout, which may
// succeed later. (github.com/ZhijieGears/gearkit/go v0.10.0, errors)
func TestDeadline(t *testing.T) {
	s := serverWith(t, dataDir(t), gearkit.Config{})
	rows := make([]any, 100000)
	for i := range rows {
		rows[i] = []any{fmt.Sprintf("row %d", i), "1"}
	}
	b, _ := json.Marshal(reportBody(map[string]any{"detail": band(6, textEl(map[string]any{"field": "a"}))}, rows))
	req, _ := http.NewRequest(http.MethodPost, s.URL+"/report", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Gear-Timeout", "50")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	var p map[string]any
	_ = json.Unmarshal(body, &p)
	if resp.StatusCode != http.StatusGatewayTimeout || p["code"] != gearkit.CodeTimeout || p["retryable"] != true {
		t.Errorf("%d %s", resp.StatusCode, body)
	}
}

// The same request gives the same bytes, from the same Gear and from another one. (contract/openapi.yaml)
func TestSameRequestSameBytes(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("tests", "cases", "renderReport.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f struct{ Cases []struct{ Request any } }
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	dir := dataDir(t)
	first, second := serverWith(t, dir, gearkit.Config{}), serverWith(t, dir, gearkit.Config{})
	for i, c := range f.Cases {
		var pdfs [][]byte
		for _, s := range []string{first.URL, first.URL, second.URL} {
			code, _, body, err := post(s+"/report", c.Request)
			if err != nil || code != http.StatusOK {
				t.Fatalf("case %d: %d %s %v", i, code, body, err)
			}
			pdfs = append(pdfs, body)
		}
		if !bytes.Equal(pdfs[0], pdfs[1]) || !bytes.Equal(pdfs[0], pdfs[2]) {
			t.Errorf("case %d: the same request gave different responses", i)
		}
	}
}

type genRows struct {
	n, i int
	peak uint64
}

func (g *genRows) row(i int) []gen.NilString {
	return []gen.NilString{gen.NewNilString(fmt.Sprintf("group %d", i/50)), gen.NewNilString(fmt.Sprintf("%d.%02d", i%1000, i%100))}
}

func (g *genRows) Next() ([]gen.NilString, bool) {
	if g.i >= g.n {
		return nil, false
	}
	if g.i%5000 == 0 {
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		g.peak = max(g.peak, m.HeapAlloc)
	}
	g.i++
	return g.row(g.i - 1), true
}

func (g *genRows) Peek(k int) ([]gen.NilString, bool) {
	if g.i+k >= g.n {
		return nil, false
	}
	return g.row(g.i + k), true
}

// A report streams: its live heap with 100000 rows (about 2400 pages) is no larger than with 20000, so memory does
// not grow with the rows or pages; the PDF goes to the writer as each page is done. (launchpad gears/README.md section 2.5 and ./README.md)
func TestBoundedMemory(t *testing.T) {
	if testing.Short() {
		t.Skip("renders 120000 rows")
	}
	dir, c := installed(t, gearkit.Config{})
	g, _, err := New(dir, c)
	if err != nil {
		t.Fatal(err)
	}
	env, err := g.env()
	if err != nil {
		t.Fatal(err)
	}
	def := map[string]any{
		"column_header": band(7, textEl(map[string]any{"text": "Group and amount"})),
		"groups":        []any{map[string]any{"field": "a", "header": band(7, textEl(map[string]any{"field": "a"}, map[string]any{"text": " "}, map[string]any{"total": map[string]any{"fn": "sum", "field": "n", "scope": "group", "group": "a"}})), "footer": band(7, textEl(map[string]any{"total": map[string]any{"fn": "sum", "field": "n", "scope": "group", "group": "a"}}))}},
		"detail":        band(6, textEl(map[string]any{"field": "a"}, map[string]any{"text": " "}, map[string]any{"field": "n"})),
		"page_footer":   band(8, textEl(map[string]any{"text": "Page "}, map[string]any{"page": "number"}, map[string]any{"text": " of "}, map[string]any{"page": "count"})),
		"summary":       band(8, textEl(map[string]any{"total": map[string]any{"fn": "sum", "field": "n"}})),
	}
	var peaks []uint64
	for _, n := range []int{20000, 100000} {
		var req gen.ReportRequest
		b, _ := json.Marshal(reportBody(def, nil))
		if err := req.UnmarshalJSON(b); err != nil {
			t.Fatal(err)
		}
		m, err := ops.Compile(env, &req)
		if err != nil {
			t.Fatal(err)
		}
		rows := &genRows{n: n}
		var out countingWriter
		pages, _, err := ops.Render(context.Background(), env, m, rows, &out)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%d rows: %d pages, %d bytes of PDF, live heap at most %d bytes", n, pages, out.n, rows.peak)
		peaks = append(peaks, rows.peak)
	}
	if float64(peaks[1]) > 1.25*float64(peaks[0])+4<<20 {
		t.Errorf("live heap grows with the rows: %d with 20000, %d with 100000", peaks[0], peaks[1])
	}
}

type countingWriter struct{ n int }

func (w *countingWriter) Write(b []byte) (int, error) { w.n += len(b); return len(b), nil }

// Golden overprinting: every field's words read back inside its box moved by the calibration, in millimetres
// from the top left corner, within 0.3 mm; a left-aligned field's first word starts at the box's left edge. (contract/openapi.yaml)
func TestOverprintPositionsInMillimetres(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("tests", "cases", "renderOverprint.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Cases []struct {
			Request gen.OverprintRequest
		}
	}
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	s := serverWith(t, dataDir(t), gearkit.Config{})
	req := f.Cases[0].Request
	code, _, body, err := post(s.URL+"/overprint", req)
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
	const pt = 25.4 / 72
	dx, dy := req.Calibration.Value.OffsetXMm.Value, req.Calibration.Value.OffsetYMm.Value
	for _, w := range pages[0] {
		x0, y0, x1, y1 := w.XMin*pt, w.YMin*pt, w.XMax*pt, w.YMax*pt
		in := false
		for _, fd := range req.Form.Fields {
			bx, by := fd.XMm+dx, fd.YMm+dy
			if x0 >= bx-0.3 && x1 <= bx+fd.WidthMm+0.3 && y0 >= by-0.3 && y1 <= by+fd.HeightMm+0.3 {
				in = true
				if !fd.Comb.Set && fd.Name != "address" && math.Abs(x0-bx) > 0.3 && w.Text == firstWord(fd.Name) {
					t.Errorf("%s starts at %.2f mm, its box at %.2f mm", fd.Name, x0, bx)
				}
			}
		}
		if !in {
			t.Errorf("%q at %.2f,%.2f-%.2f,%.2f mm is in no field's box", w.Text, x0, y0, x1, y1)
		}
	}
}

func firstWord(field string) string {
	return map[string]string{"name": "ACME", "amount": "1234567", "date": "2026-12-19"}[field]
}

// render rasterizes the first page of a PDF with Ghostscript 10 at 10 dpi, as a printer (Printed true: optional
// content whose usage is Print OFF left out) or as a screen, giving the raw PPM through standard output. (Ghostscript 10.06.0, -dPrinted)
func render(t *testing.T, pdf []byte, printed bool) []byte {
	t.Helper()
	in := filepath.Join(t.TempDir(), "in.pdf")
	if err := os.WriteFile(in, pdf, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("gs", "-q", "-dSAFER", "-dBATCH", "-dNOPAUSE", "-sDEVICE=ppmraw", "-r10", "-dFirstPage=1", "-dLastPage=1",
		"-dPrinted="+strconv.FormatBool(printed), "-sOutputFile=-", in)
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	if err := cmd.Run(); err != nil || out.Len() == 0 {
		t.Fatalf("gs: %v: %s", err, errs.String())
	}
	return out.Bytes()
}

// TestPreviewBackgroundIsNotPrinted renders the preview case of renderOverprint.json: on screen the form's
// background shows; printed, the page is the same as without preview (the background's optional content group is
// Print OFF). (ISO 32000-1 8.11.4.4)
func TestPreviewBackgroundIsNotPrinted(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("tests", "cases", "renderOverprint.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Cases []struct {
			Request map[string]any
		}
	}
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	s := serverWith(t, dataDir(t), gearkit.Config{})
	pdfOf := func(req map[string]any) []byte {
		code, _, body, err := post(s.URL+"/overprint", req)
		if err != nil || code != http.StatusOK {
			t.Fatalf("%d %s %v", code, body, err)
		}
		var res struct{ Pdf string }
		if err := json.Unmarshal(body, &res); err != nil {
			t.Fatal(err)
		}
		p, err := base64.StdEncoding.DecodeString(res.Pdf)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	req := f.Cases[1].Request
	if form, _ := req["form"].(map[string]any); req["preview"] != true || form["background"] == nil {
		t.Fatal("case 1 is no longer the preview with a background")
	}
	preview := pdfOf(req)
	delete(req, "preview")
	plain := pdfOf(req)
	if !bytes.Equal(render(t, preview, true), render(t, plain, true)) {
		t.Error("the preview prints otherwise than the same sheets without preview")
	}
	if bytes.Equal(render(t, preview, false), render(t, plain, false)) {
		t.Error("the preview shows no background on screen")
	}
}
