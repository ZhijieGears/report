package ops

import (
	"bytes"
	"context"
	"fmt"
	"strings"

	"github.com/ZhijieGears/report/gen"
	"github.com/ZhijieGears/report/internal/numfmt"
	"github.com/ZhijieGears/report/internal/pdf"
	"github.com/ZhijieGears/report/typeset"
)

// RenderOverprint writes one page per sheet with each field's value in its box (contract/openapi.yaml,
// renderOverprint).
func RenderOverprint(ctx context.Context, env Env, req *gen.OverprintRequest) (*gen.OverprintResult, error) {
	form := req.Form
	locale := req.Locale.Or("en")
	m := &model{locale: locale, num: numfmt.Resolve(locale), pageW: form.WidthMm.Or(210) * mm, pageH: form.HeightMm.Or(297) * mm}
	base, err := resolveStyle(env.Fonts, style{size: 10, spacing: 1, align: "start", valign: "middle", dir: typeset.Auto}, gen.OptStyle{}, "/form", true)
	if err != nil {
		return nil, err
	}
	m.base = base
	cal := req.Calibration.Or(gen.Calibration{})
	dx, dy := cal.OffsetXMm.Or(0)*mm, cal.OffsetYMm.Or(0)*mm
	type field struct {
		f gen.Field
		e element
	}
	var fields []field
	names := map[string]bool{}
	for i, f := range form.Fields {
		p := fmt.Sprintf("/form/fields/%d", i)
		if names[f.Name] {
			return nil, invalid(p+"/name", "field %q given twice", f.Name)
		}
		names[f.Name] = true
		st, err := resolveStyle(env.Fonts, base, f.Style, p+"/style", false)
		if err != nil {
			return nil, err
		}
		fields = append(fields, field{f: f, e: element{pointer: p, kind: gen.ElementKindText, x: f.XMm*mm + dx, y: f.YMm*mm + dy, w: f.WidthMm * mm, h: f.HeightMm * mm, style: st}})
	}
	for i, sheet := range req.Sheets {
		for name := range sheet {
			if !names[name] {
				return nil, invalid(fmt.Sprintf("/sheets/%d/%s", i, name), "no field %q on the form", name)
			}
		}
	}
	var buf bytes.Buffer
	doc := pdf.New(&buf, "report")
	warn := &warnings{}
	l := &layouter{ctx: ctx, env: env, m: m, doc: doc, warn: warn}
	var bg *pdf.Image
	if req.Preview.Or(false) && len(form.Background) > 0 {
		if bg, err = doc.Image(form.Background); err != nil {
			return nil, invalid("/form/background", "%v", err)
		}
	}
	out := &gen.OverprintResult{Sheets: []gen.OverprintResultSheetsItem{}}
	for i, sheet := range req.Sheets {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		page := doc.NewPage(m.pageW, m.pageH)
		if bg != nil {
			page.ScreenOnly()
			page.Draw(bg, 0, 0, m.pageW, m.pageH)
			page.EndMarked()
		}
		var results []gen.FieldResult
		for _, f := range fields {
			r := l.fit(page.Content, f.f, f.e, sheet[f.f.Name])
			if l.err != nil {
				return nil, l.err
			}
			if r.Clipped {
				warn.add("text_clipped", fmt.Sprintf("/sheets/%d/%s", i, f.f.Name))
			}
			results = append(results, r)
		}
		page.Finish()
		out.Sheets = append(out.Sheets, gen.OverprintResultSheetsItem{Fields: results})
	}
	if err := doc.Close(); err != nil {
		return nil, err
	}
	out.Pdf, out.Pages, out.Warnings = buf.Bytes(), doc.Pages(), warn.list()
	return out, nil
}

// step is the size step of shrinking, in points. (contract/openapi.yaml)
const step = 0.5

// fit sets a field's value in its box as the field's fit says and draws it. (contract/openapi.yaml)
func (l *layouter) fit(c *pdf.Content, f gen.Field, e element, value string) gen.FieldResult {
	res := gen.FieldResult{Name: f.Name, SizePt: e.style.size, Lines: []string{}}
	if value == "" {
		return res
	}
	x, top := e.x, l.m.pageH-e.y
	avail := e.w - 2*e.style.padding
	minSize := f.MinSizePt.Or(6)
	layout := func(st style, s string, width float64) typeset.Text {
		t := l.typeset(s, typeset.Style{Font: st.font, Size: st.size, Language: l.m.locale}, st.dir, width)
		l.warn.addMissing(t.Missing)
		return t
	}
	if f.Comb.Set {
		n := f.Comb.Value
		gs := typeset.Graphemes(strings.ReplaceAll(value, "\n", " "))
		if len(gs) > n {
			gs, res.Clipped = gs[:n], true
		}
		cw := e.w / float64(n)
		for i, g := range gs {
			cell := e
			cell.w = cw
			cell.style.align = "center"
			cell.style.padding = 0
			cx := x + float64(i)*cw
			if l.m.rtl {
				cx = x + e.w - float64(i+1)*cw
			}
			t := layout(cell.style, g, 0)
			l.drawText(c, cell, t.Lines[:1], cx, top, e.h)
		}
		res.Lines = []string{strings.Join(gs, "")}
		return res
	}
	st := e.style
	fits := func(t typeset.Text, st style, wrap bool) bool {
		if !wrap && (len(t.Lines) > 1 || t.Width() > avail+0.001) {
			return false
		}
		return float64(len(t.Lines))*st.lineHeight()+2*st.padding <= e.h+0.001
	}
	fitMode := f.Fit.Or(gen.FieldFitShrink)
	wrap := fitMode == gen.FieldFitWrap
	width := 0.0
	if wrap {
		width = avail
	}
	t := layout(st, value, width)
	if fitMode != gen.FieldFitTruncate {
		for !fits(t, st, wrap) && st.size-step >= minSize-0.0001 {
			st.size -= step
			t = layout(st, value, width)
		}
	}
	if !fits(t, st, wrap) {
		res.Clipped = true
		t = l.cut(st, value, width, avail, e.h, wrap, layout)
	}
	e.style = st
	res.SizePt = st.size
	for _, ln := range t.Lines {
		res.Lines = append(res.Lines, ln.Text)
	}
	l.drawText(c, e, t.Lines, x, top, e.h)
	return res
}

// cut keeps of the text what fits: the lines that fit the height and, on one line, the most grapheme clusters
// that fit the width. (Unicode 17.0, UAX #29 grapheme clusters)
func (l *layouter) cut(st style, value string, width, avail, h float64, wrap bool, layout func(style, string, float64) typeset.Text) typeset.Text {
	if wrap {
		t := layout(st, value, width)
		n := int((h - 2*st.padding + 0.001) / st.lineHeight())
		t.Lines = t.Lines[:max(0, min(n, len(t.Lines)))]
		return t
	}
	gs := typeset.Graphemes(strings.SplitN(value, "\n", 2)[0])
	lo, hi := 0, len(gs)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if t := layout(st, strings.Join(gs[:mid], ""), 0); t.Width() <= avail+0.001 {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	t := layout(st, strings.Join(gs[:lo], ""), 0)
	if st.lineHeight()+2*st.padding > h+0.001 {
		t.Lines = nil
	}
	return t
}
