package ops

import (
	"context"
	"encoding/base64"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/ZhijieGears/report/gen"
	"github.com/ZhijieGears/report/internal/numfmt"
	"github.com/ZhijieGears/report/internal/pdf"
	"github.com/ZhijieGears/report/typeset"
)

// Barcoder encodes barcodes: the barcode Gear's encodeLinear and encodeMatrix. ok is false for a value the
// symbology cannot encode. (github.com/ZhijieGears/barcode contract/openapi.yaml)
type Barcoder interface {
	Linear(ctx context.Context, symbology, value string) (modules string, text string, quiet [2]int, ok bool, err error)
	Matrix(ctx context.Context, symbology, value string) (rows []string, quiet int, ok bool, err error)
}

type Env struct {
	Fonts   *Fonts
	Barcode Barcoder
	Dates   DateFormatter
}

// drawable draws something at the top left corner (x, top) of its block, in PDF coordinates. (ISO 32000-1 8.3.2.3: y up)
type drawable func(c *pdf.Content, x, top float64)

type block struct {
	height  float64
	draws   []drawable
	keep    bool
	newPage bool
	detail  row
	// repeat >= 0 makes the block the header repeated at the top of following pages for that nesting level, until
	// a block with end at that level or above is placed. (contract/openapi.yaml)
	repeat, end int
}

func (b *block) draw(c *pdf.Content, x, top float64) {
	for _, d := range b.draws {
		d(c, x, top)
	}
}

// warnings collects the report's warnings, each code once with its details. (contract/openapi.yaml)
type warnings struct {
	order   []string
	details map[string][]string
	missing []rune
}

func (w *warnings) add(code, detail string) {
	if w.details == nil {
		w.details = map[string][]string{}
	}
	if _, ok := w.details[code]; !ok {
		w.order = append(w.order, code)
	}
	if len(w.details[code]) < 20 && !slices.Contains(w.details[code], detail) {
		w.details[code] = append(w.details[code], detail)
	}
}

func (w *warnings) addMissing(rs []rune) {
	for _, r := range rs {
		if !slices.Contains(w.missing, r) {
			w.missing = append(w.missing, r)
		}
	}
}

func (w *warnings) list() []gen.Warning {
	out := []gen.Warning{}
	if len(w.missing) > 0 {
		var b strings.Builder
		for i, r := range w.missing {
			if i > 0 {
				b.WriteString(" ")
			}
			fmt.Fprintf(&b, "U+%04X", r)
		}
		out = append(out, gen.Warning{Code: "missing_glyph", Detail: b.String()})
	}
	for _, c := range w.order {
		out = append(out, gen.Warning{Code: c, Detail: strings.Join(w.details[c], "; ")})
	}
	return out
}

type eval struct {
	kind    bandKind
	row     row
	report  *acc
	groups  []*acc
	page    *acc
	pageNo  int
	pages   int
	counted bool
}

type layouter struct {
	ctx      context.Context
	env      Env
	m        *model
	doc      *pdf.Doc
	f        *formatter
	warn     *warnings
	maxBand  float64
	deferred *deferrals
	// err is the first error of the typesetting engine; the band being laid out fails with it.
	err error
}

// typeset lays out a text; an engine error is kept in l.err and gives no lines.
func (l *layouter) typeset(s string, st typeset.Style, dir typeset.Direction, width float64) typeset.Text {
	if l.err != nil {
		return typeset.Text{}
	}
	t, err := l.env.Fonts.TS.Layout(l.ctx, s, st, dir, width)
	if err != nil {
		l.err = err
	}
	return t
}

// deferrals are the texts drawn into forms when their values become known. (ISO 32000-1 8.10)
type deferrals struct {
	end    []func() error
	page   []func() error
	groups [][]func() error
}

func (l *layouter) text(e element, ev eval) (string, error) {
	var b strings.Builder
	for _, p := range e.parts {
		s, err := l.partText(e, p, ev)
		if err != nil {
			return "", err
		}
		b.WriteString(s)
	}
	return b.String(), nil
}

func (l *layouter) partText(e element, p part, ev eval) (string, error) {
	m := l.m
	switch {
	case p.field >= 0:
		v, _ := ev.row.cell(p.field)
		if m.columns[p.field].typ == gen.ColumnTypeImage {
			return "", nil
		}
		return l.f.format(v, m.columns[p.field].typ, e)
	case p.total != nil:
		a := ev.report
		switch p.total.scope {
		case scopeReport:
		case scopeGroup:
			a = ev.groups[p.total.group]
		case scopePage:
			a = ev.page
		}
		v, ok := a.value(p.total, avgDecimals(e))
		if !ok {
			return "", nil
		}
		return l.f.format(v, m.typeOf(p), e)
	case p.page == gen.PartPageNumber:
		return m.num.Format(decimal.NewFromInt(int64(ev.pageNo)), numfmt.Options{Decimals: 0}), nil
	case p.page == gen.PartPageCount:
		return m.num.Format(decimal.NewFromInt(int64(ev.pages)), numfmt.Options{Decimals: 0}), nil
	}
	return p.text, nil
}

// layoutBand lays out one instance of a band. Text elements whose values are known later are drawn as forms, to
// be defined when the values are known (see defer). (contract/openapi.yaml)
func (l *layouter) layoutBand(b *band, ev eval) (*block, error) {
	out := &block{repeat: -1, end: -1}
	type placed struct {
		e     element
		h     float64
		lines []typeset.Line
		clip  bool
		form  *pdf.Form
	}
	var els []placed
	height := b.height
	for _, e := range b.elements {
		p := placed{e: e, h: e.h}
		if e.kind == gen.ElementKindText {
			if e.deferred(l.m, ev.kind) {
				form := l.doc.NewForm(e.w, e.h)
				p.form = form
				evLater := ev
				l.later(e, ev, func() error {
					evLater.pages = l.doc.Pages()
					s, err := l.text(e, evLater)
					if err != nil {
						return err
					}
					lines, _ := l.lines(e, s, e.h)
					if l.err != nil {
						return l.err
					}
					l.drawText(form.Content, e, lines, 0, e.h, e.h)
					form.Define()
					return nil
				})
			} else {
				s, err := l.text(e, ev)
				if err != nil {
					return nil, err
				}
				var need float64
				p.lines, need = l.lines(e, s, e.h)
				if e.grow && need > e.h {
					p.h = need
				}
			}
		}
		height = max(height, e.y+p.h)
		els = append(els, p)
	}
	if l.err != nil {
		return nil, l.err
	}
	if height > l.maxBand {
		height = l.maxBand
		l.warn.add("text_clipped", b.pointer+": the band is taller than a page")
	}
	out.height = height
	for _, p := range els {
		e, h := p.e, p.h
		if e.stretch {
			h = height - e.y
		}
		h = min(h, height-e.y)
		switch e.kind {
		case gen.ElementKindText:
			lines, form := p.lines, p.form
			out.draws = append(out.draws, func(c *pdf.Content, x, top float64) {
				l.box(c, e, x+e.x, top-e.y, h)
				if form != nil {
					c.Draw(form, x+e.x, top-e.y-e.h, e.w, e.h)
					return
				}
				l.drawText(c, e, lines, x+e.x, top-e.y, h)
			})
			if form == nil && l.overflows(e, p.lines, h) {
				l.warn.add("text_clipped", e.pointer)
			}
		case gen.ElementKindRect:
			out.draws = append(out.draws, func(c *pdf.Content, x, top float64) { l.box(c, e, x+e.x, top-e.y, h) })
		case gen.ElementKindLine:
			w := e.style.border
			if w == 0 {
				w = 0.5
			}
			out.draws = append(out.draws, func(c *pdf.Content, x, top float64) {
				x0, x1 := x+e.x, x+e.x+e.w
				if l.m.rtl {
					x0, x1 = x1, x0
				}
				c.Line(x0, top-e.y, x1, top-e.y-e.h, w, e.style.borderCol)
			})
		case gen.ElementKindImage:
			d, err := l.image(e, ev)
			if err != nil {
				return nil, err
			}
			if d != nil {
				out.draws = append(out.draws, func(c *pdf.Content, x, top float64) { d(c, x+e.x, top-e.y, h) })
			}
		case gen.ElementKindBarcode:
			d, err := l.barcode(e, ev, h)
			if err != nil {
				return nil, err
			}
			if d != nil {
				out.draws = append(out.draws, func(c *pdf.Content, x, top float64) { d(c, x+e.x, top-e.y) })
			}
		}
	}
	return out, nil
}

// later files a deferred text by when its values are final: the page count and the report's totals at the end of
// the report; a group's totals at the end of the outermost such group's instance; the page's at the end of the page. (contract/openapi.yaml)
func (l *layouter) later(e element, ev eval, f func() error) {
	g := -1
	for _, p := range e.parts {
		switch {
		case p.page == gen.PartPageCount, p.total != nil && !p.total.running && p.total.scope == scopeReport:
			l.deferred.end = append(l.deferred.end, f)
			return
		case p.total != nil && !p.total.running && p.total.scope == scopeGroup && !l.m.known(p.total, ev.kind):
			if g < 0 || p.total.group < g {
				g = p.total.group
			}
		}
	}
	if g >= 0 {
		l.deferred.groups[g] = append(l.deferred.groups[g], f)
		return
	}
	l.deferred.page = append(l.deferred.page, f)
}

func (l *layouter) lines(e element, s string, _ float64) ([]typeset.Line, float64) {
	st := e.style
	t := l.typeset(s, typeset.Style{Font: st.font, Size: st.size, Language: l.m.locale}, st.dir, e.w-2*st.padding)
	l.warn.addMissing(t.Missing)
	if s == "" {
		return nil, 0
	}
	return t.Lines, float64(len(t.Lines))*st.lineHeight() + 2*st.padding
}

func (l *layouter) overflows(e element, lines []typeset.Line, h float64) bool {
	return float64(len(lines))*e.style.lineHeight()+2*e.style.padding > h+0.01
}

// box draws an element's background and border. (contract/openapi.yaml)
func (l *layouter) box(c *pdf.Content, e element, x, top, h float64) {
	st := e.style
	if st.background != nil {
		c.Rect(x, top-h, e.w, h, *st.background)
	}
	if st.border > 0 {
		sides := st.sides
		if strings.Count(sides, "") == 5 && strings.ContainsAny(sides, "t") && strings.ContainsAny(sides, "b") && strings.ContainsAny(sides, "l") && strings.ContainsAny(sides, "r") {
			c.StrokeRect(x, top-h, e.w, h, st.border, st.borderCol)
			return
		}
		left, right := "l", "r"
		if l.m.rtl {
			left, right = "r", "l"
		}
		if strings.Contains(sides, "t") {
			c.Line(x, top, x+e.w, top, st.border, st.borderCol)
		}
		if strings.Contains(sides, "b") {
			c.Line(x, top-h, x+e.w, top-h, st.border, st.borderCol)
		}
		if strings.Contains(sides, left) {
			c.Line(x, top, x, top-h, st.border, st.borderCol)
		}
		if strings.Contains(sides, right) {
			c.Line(x+e.w, top, x+e.w, top-h, st.border, st.borderCol)
		}
	}
}

// drawText draws the lines in the box at (x, top) of height h: aligned, vertically placed, lines past the box's
// height left out. Each line box is the font's line height times the spacing, the baseline centred in it as CSS
// places it (half the leading above, half below: CSS 2.1 section 10.8.1).
func (l *layouter) drawText(c *pdf.Content, e element, lines []typeset.Line, x, top, h float64) {
	if len(lines) == 0 {
		return
	}
	st := e.style
	lh := st.lineHeight()
	ts := typeset.Style{Font: st.font, Size: st.size}
	fit := len(lines)
	for fit > 0 && float64(fit)*lh+2*st.padding > h+0.01 {
		fit--
	}
	if fit == 0 {
		fit = 1
	}
	used := float64(fit) * lh
	y := top - st.padding
	switch st.valign {
	case "middle":
		y -= (h - 2*st.padding - used) / 2
	case "bottom":
		y -= h - 2*st.padding - used
	}
	half := (lh - ts.Ascent() - ts.Descent()) / 2
	clip := fit < len(lines) || slices.ContainsFunc(lines[:fit], func(ln typeset.Line) bool { return ln.Width > e.w-2*st.padding+0.01 })
	if clip {
		c.Save()
		c.Clip(x, top-h, e.w, h)
	}
	for i, ln := range lines[:fit] {
		base := y - float64(i)*lh - half - ts.Ascent()
		lx := x + st.padding
		free := e.w - 2*st.padding - ln.Width
		switch st.align {
		case "center":
			lx += free / 2
		case "right":
			lx += free
		case "end":
			if !ln.RTL {
				lx += free
			}
		case "start":
			if ln.RTL {
				lx += free
			}
		}
		c.Text(ln, lx, base, st.size, st.color)
	}
	if clip {
		c.Restore()
	}
}

// image draws an image element: the image of an image column's cell, or of images by name, scaled to fit its box
// and centred. (contract/openapi.yaml)
func (l *layouter) image(e element, ev eval) (func(c *pdf.Content, x, top, h float64), error) {
	p := e.parts[0]
	var data []byte
	if p.field >= 0 {
		v, ok := ev.row.cell(p.field)
		if !ok {
			return nil, nil
		}
		b, err := base64.StdEncoding.DecodeString(v)
		if err != nil {
			l.warn.add("image", e.pointer+": not base64")
			return nil, nil
		}
		data = b
	} else {
		data = l.m.images[p.text]
	}
	im, err := l.doc.Image(data)
	if err != nil {
		l.warn.add("image", e.pointer+": "+err.Error())
		return nil, nil
	}
	return func(c *pdf.Content, x, top, h float64) {
		w := e.w
		s := min(w/float64(im.W), h/float64(im.H))
		iw, ih := float64(im.W)*s, float64(im.H)*s
		c.Draw(im, x+(w-iw)/2, top-h+(h-ih)/2, iw, ih)
	}, nil
}

// barcode draws a barcode element filling its box: a linear code's modules across the width, its text below
// when human readable; a matrix code's modules square, as large as fits, centred. Quiet zones are left blank. (contract/openapi.yaml)
func (l *layouter) barcode(e element, ev eval, h float64) (func(c *pdf.Content, x, top float64), error) {
	value, err := l.text(e, ev)
	if err != nil || value == "" {
		return nil, err
	}
	dark := e.style.color
	if e.barcode.linear {
		modules, text, quiet, ok, err := l.env.Barcode.Linear(l.ctx, e.barcode.symbology, value)
		if err != nil {
			return nil, err
		}
		if !ok {
			l.warn.add("barcode", e.pointer+": "+strconv.Quote(value))
			return nil, nil
		}
		var line []typeset.Line
		textH := 0.0
		if e.barcode.human && text != "" {
			st := e.style
			t := l.typeset(text, typeset.Style{Font: st.font, Size: st.size, Language: l.m.locale}, typeset.LTR, 0)
			if len(t.Lines) > 0 {
				line = t.Lines[:1]
			}
			textH = st.lineHeight()
		}
		if l.err != nil {
			return nil, l.err
		}
		n := float64(quiet[0] + len(modules) + quiet[1])
		mw := e.w / n
		barH := max(h-textH, 0)
		return func(c *pdf.Content, x, top float64) {
			for i := 0; i < len(modules); {
				if modules[i] != '1' {
					i++
					continue
				}
				j := i
				for j < len(modules) && modules[j] == '1' {
					j++
				}
				c.Rect(x+float64(float64(quiet[0]+i)*mw), top-barH, float64(float64(j-i)*mw), barH, dark)
				i = j
			}
			if line != nil {
				st := e.style
				ts := typeset.Style{Font: st.font, Size: st.size}
				c.Text(line[0], x+(e.w-line[0].Width)/2, top-barH-(st.lineHeight()-ts.Ascent()-ts.Descent())/2-ts.Ascent(), st.size, dark)
			}
		}, nil
	}
	rows, quiet, ok, err := l.env.Barcode.Matrix(l.ctx, e.barcode.symbology, value)
	if err != nil {
		return nil, err
	}
	if !ok || len(rows) == 0 {
		l.warn.add("barcode", e.pointer+": "+strconv.Quote(value))
		return nil, nil
	}
	cols := float64(len(rows[0]) + 2*quiet)
	nr := float64(len(rows) + 2*quiet)
	s := min(e.w/cols, h/nr)
	ox, oy := (e.w-s*cols)/2+float64(quiet)*s, (h-s*nr)/2+float64(quiet)*s
	return func(c *pdf.Content, x, top float64) {
		for r, rowBits := range rows {
			for i := 0; i < len(rowBits); {
				if rowBits[i] != '1' {
					i++
					continue
				}
				j := i
				for j < len(rowBits) && rowBits[j] == '1' {
					j++
				}
				c.Rect(x+ox+float64(float64(i)*s), top-oy-float64(float64(r+1)*s), float64(float64(j-i)*s), s, dark)
				i = j
			}
		}
	}, nil
}

// avgDecimals is how many decimals an average is computed to: the format's (two by default), two more for a
// percentage, which is the value times 100. (contract/openapi.yaml)
func avgDecimals(e element) int {
	d := 2
	if e.hasFormat && e.format.Decimals.Set {
		d = e.format.Decimals.Value
	}
	if e.hasFormat && e.format.Style.Or("") == gen.FormatStylePercent {
		d += 2
	}
	return d
}
