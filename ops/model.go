package ops

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/ZhijieGears/report/gen"
	"github.com/ZhijieGears/report/internal/numfmt"
	"github.com/ZhijieGears/report/internal/pdf"
	"github.com/ZhijieGears/report/typeset"
)

// RequestError is a request this Gear can never process: a problem with status 400 and Code. (github.com/ZhijieGears/gearkit/go v0.10.0, errors)
type RequestError struct {
	Code   string
	Detail string
}

func (e *RequestError) Error() string { return e.Detail }

const (
	CodeInvalidDefinition = "report.invalid_definition"
	CodeInvalidData       = "report.invalid_data"
	CodeTooLarge          = "report.too_large"
)

func invalid(pointer, format string, args ...any) error {
	return &RequestError{Code: CodeInvalidDefinition, Detail: pointer + ": " + fmt.Sprintf(format, args...)}
}

// mm is one millimetre in points (ISO 32000-1 8.3.2.3: user space units of 1/72 inch).
const mm = 72 / 25.4

// Limits on untrusted definitions and data (contract/openapi.yaml): the ones the contract cannot state.
const (
	MaxPages        = 10000
	MaxCellText     = 10000
	MaxCrossColumns = 1000
	MaxCrossCells   = 1_000_000
)

type style struct {
	font       *typeset.Font
	size       float64
	color      pdf.Color
	background *pdf.Color
	border     float64
	borderCol  pdf.Color
	sides      string
	align      string
	valign     string
	padding    float64
	spacing    float64
	dir        typeset.Direction
}

func (s style) lineHeight() float64 {
	return s.spacing * typeset.Style{Font: s.font, Size: s.size}.LineHeight()
}

type scope int

const (
	scopeReport scope = iota
	scopeGroup
	scopePage
)

type total struct {
	fn      gen.TotalFn
	field   int
	scope   scope
	group   int
	running bool
}

type part struct {
	text  string
	field int
	total *total
	page  gen.PartPage
}

type barcodeDef struct {
	symbology string
	human     bool
	linear    bool
}

type element struct {
	pointer       string
	kind          gen.ElementKind
	x, y, w, h    float64
	parts         []part
	format        gen.Format
	hasFormat     bool
	style         style
	grow, stretch bool
	barcode       barcodeDef
}

type band struct {
	pointer  string
	height   float64
	elements []element
}

type group struct {
	field                         int
	header, footer                *band
	keepTogether, newPage, repeat bool
}

type column struct {
	name string
	typ  gen.ColumnType
}

// model is a definition checked and resolved against the data's columns and the fonts. (contract/openapi.yaml)
type model struct {
	locale          string
	num             numfmt.Locale
	rtl             bool
	pageW, pageH    float64
	top, bottom     float64
	left, right     float64
	base            style
	columns         []column
	byName          map[string]int
	title, pageHead *band
	colHead         *band
	groups          []group
	detail          *band
	summary         *band
	pageFoot        *band
	cross           *gen.Crosstab
	orphans, widows int
	images          map[string][]byte
	needCount       bool
}

// size is a page size in millimetres: ISO 216 A3, A4, A5 and B5, and ANSI/ASME Y14.1 Letter and Legal.
func size(s gen.PageSize) [2]float64 {
	switch s {
	case gen.PageSizeA3:
		return [2]float64{297, 420}
	case gen.PageSizeA5:
		return [2]float64{148, 210}
	case gen.PageSizeB5:
		return [2]float64{176, 250}
	case gen.PageSizeLetter:
		return [2]float64{215.9, 279.4}
	case gen.PageSizeLegal:
		return [2]float64{215.9, 355.6}
	case gen.PageSizeA4:
	}
	return [2]float64{210, 297}
}

func compile(f *Fonts, req *gen.ReportRequest) (*model, error) {
	d := req.Definition
	m := &model{byName: map[string]int{}, images: req.Images.Or(nil), orphans: d.Orphans.Or(1), widows: d.Widows.Or(1)}
	m.locale = d.Locale.Or("en")
	m.num = numfmt.Resolve(m.locale)
	m.rtl = d.Direction.Or(gen.ReportDirectionLtr) == gen.ReportDirectionRtl
	for i, c := range req.Data.Columns {
		if _, dup := m.byName[c.Name]; dup {
			return nil, &RequestError{Code: CodeInvalidData, Detail: fmt.Sprintf("/data/columns/%d: column %q given twice", i, c.Name)}
		}
		m.byName[c.Name] = i
		m.columns = append(m.columns, column{name: c.Name, typ: c.Type})
	}
	page := d.Page.Or(gen.Page{})
	wh := size(page.Size.Or(gen.PageSizeA4))
	if page.WidthMm.Set != page.HeightMm.Set {
		return nil, invalid("/definition/page", "width_mm and height_mm go together")
	}
	if page.WidthMm.Set {
		wh = [2]float64{page.WidthMm.Value, page.HeightMm.Value}
	}
	if page.Landscape.Or(false) {
		wh[0], wh[1] = wh[1], wh[0]
	}
	m.pageW, m.pageH = wh[0]*mm, wh[1]*mm
	mg := page.MarginsMm.Or(gen.Margins{})
	m.top, m.right, m.bottom, m.left = mg.Top.Or(15)*mm, mg.Right.Or(15)*mm, mg.Bottom.Or(15)*mm, mg.Left.Or(15)*mm
	if m.left+m.right >= m.pageW-mm || m.top+m.bottom >= m.pageH-mm {
		return nil, invalid("/definition/page/margins_mm", "the margins leave no room on the page")
	}
	defStyle := style{size: 9, spacing: 1, align: "start", valign: "top", dir: typeset.LTR}
	if m.rtl {
		defStyle.dir = typeset.RTL
	}
	base, err := resolveStyle(f, defStyle, d.Font, "/definition/font", true)
	if err != nil {
		return nil, err
	}
	m.base = base
	bandOf := func(b gen.OptBand, name string, allowFields bool, kind bandKind) (*band, error) {
		if !b.Set {
			return nil, nil
		}
		return m.band(f, b.Value, "/definition/"+name, kind)
	}
	if m.title, err = bandOf(d.Title, "title", true, kindTitle); err != nil {
		return nil, err
	}
	if m.pageHead, err = bandOf(d.PageHeader, "page_header", false, kindPage); err != nil {
		return nil, err
	}
	if m.colHead, err = bandOf(d.ColumnHeader, "column_header", false, kindPage); err != nil {
		return nil, err
	}
	if m.pageFoot, err = bandOf(d.PageFooter, "page_footer", false, kindPage); err != nil {
		return nil, err
	}
	if m.summary, err = bandOf(d.Summary, "summary", true, kindSummary); err != nil {
		return nil, err
	}
	if d.Crosstab.Set {
		if d.Detail.Set || len(d.Groups) > 0 {
			return nil, invalid("/definition/crosstab", "a crosstab replaces detail and groups; give one or the other")
		}
		ct := d.Crosstab.Value
		m.cross = &ct
		for i, r := range ct.Rows {
			if _, ok := m.byName[r]; !ok {
				return nil, invalid(fmt.Sprintf("/definition/crosstab/rows/%d", i), "no column %q", r)
			}
		}
		if _, ok := m.byName[ct.Column]; !ok {
			return nil, invalid("/definition/crosstab/column", "no column %q", ct.Column)
		}
		if _, err := m.total(ct.Measure, "/definition/crosstab/measure", kindDetail, -1); err != nil {
			return nil, err
		}
	}
	for i, g := range d.Groups {
		p := fmt.Sprintf("/definition/groups/%d", i)
		col, ok := m.byName[g.Field]
		if !ok {
			return nil, invalid(p+"/field", "no column %q", g.Field)
		}
		m.groups = append(m.groups, group{field: col, keepTogether: g.KeepTogether.Or(false), newPage: g.NewPage.Or(false), repeat: g.RepeatHeader.Or(false)})
	}
	for i, g := range d.Groups {
		p := fmt.Sprintf("/definition/groups/%d", i)
		if g.Header.Set {
			if m.groups[i].header, err = m.band(f, g.Header.Value, p+"/header", bandKind{level: i, header: true}); err != nil {
				return nil, err
			}
		}
		if g.Footer.Set {
			if m.groups[i].footer, err = m.band(f, g.Footer.Value, p+"/footer", bandKind{level: i, footer: true}); err != nil {
				return nil, err
			}
		}
	}
	if d.Detail.Set {
		if m.detail, err = m.band(f, d.Detail.Value, "/definition/detail", kindDetail); err != nil {
			return nil, err
		}
	}
	return m, nil
}

// bandKind says where a band is: which values are known when it is laid out. (contract/openapi.yaml)
type bandKind struct {
	page, title, summary, detail bool
	header, footer               bool
	level                        int
}

var (
	kindPage    = bandKind{page: true, level: -1}
	kindTitle   = bandKind{title: true, level: -1}
	kindSummary = bandKind{summary: true, level: -1}
	kindDetail  = bandKind{detail: true, level: -1}
)

func (m *model) band(f *Fonts, b gen.Band, p string, kind bandKind) (*band, error) {
	out := &band{pointer: p, height: b.HeightMm * mm}
	width := m.pageW - m.left - m.right
	for i, e := range b.Elements {
		ep := fmt.Sprintf("%s/elements/%d", p, i)
		el := element{
			pointer: ep, kind: e.Kind.Or(gen.ElementKindText), y: e.YMm * mm, w: e.WidthMm * mm, h: e.HeightMm * mm,
			grow: e.Grow.Or(false), stretch: e.Stretch.Or(false),
		}
		el.x = e.XMm * mm
		if m.rtl {
			el.x = width - el.x - el.w
		}
		if e.Format.Set {
			el.format, el.hasFormat = e.Format.Value, true
		}
		st, err := resolveStyle(f, m.base, e.Style, ep+"/style", false)
		if err != nil {
			return nil, err
		}
		el.style = st
		if kind.page && el.grow {
			return nil, invalid(ep+"/grow", "page headers, page footers and column headers do not grow")
		}
		for j, pt := range e.Value {
			pp := fmt.Sprintf("%s/value/%d", ep, j)
			x, err := m.part(pt, pp, kind)
			if err != nil {
				return nil, err
			}
			el.parts = append(el.parts, x)
		}
		switch el.kind {
		case gen.ElementKindRect, gen.ElementKindLine:
		case gen.ElementKindImage:
			if len(el.parts) != 1 || el.parts[0].total != nil || el.parts[0].page != "" {
				return nil, invalid(ep+"/value", "an image takes one part: a field of an image column or the text naming one of images")
			}
			if x := el.parts[0]; x.field >= 0 && m.columns[x.field].typ != gen.ColumnTypeImage {
				return nil, invalid(ep+"/value/0/field", "column %q is not an image column", m.columns[x.field].name)
			} else if x.field < 0 {
				if _, ok := m.images[x.text]; !ok {
					return nil, invalid(ep+"/value/0/text", "no image %q in images", x.text)
				}
			}
		case gen.ElementKindBarcode:
			if !e.Barcode.Set {
				return nil, invalid(ep+"/barcode", "a barcode element needs barcode")
			}
			s := string(e.Barcode.Value.Symbology)
			el.barcode = barcodeDef{symbology: s, human: e.Barcode.Value.HumanReadable.Or(true), linear: !isMatrix(s)}
			for j, x := range el.parts {
				if x.page == gen.PartPageCount || (x.total != nil && !m.known(x.total, kind)) {
					return nil, invalid(fmt.Sprintf("%s/value/%d", ep, j), "a barcode's value must be known where it is drawn")
				}
			}
		case gen.ElementKindText:
			if el.grow && el.deferred(m, kind) {
				return nil, invalid(ep+"/grow", "a text with a value known only later does not grow")
			}
		}
		out.elements = append(out.elements, el)
	}
	return out, nil
}

func isMatrix(s string) bool {
	switch s {
	case "qr", "datamatrix", "pdf417", "aztec":
		return true
	}
	return false
}

func (m *model) part(p gen.Part, ptr string, kind bandKind) (part, error) {
	n := 0
	out := part{field: -1}
	if p.Text.Set {
		n++
		out.text = p.Text.Value
	}
	if p.Field.Set {
		n++
		c, ok := m.byName[p.Field.Value]
		if !ok {
			return out, invalid(ptr+"/field", "no column %q", p.Field.Value)
		}
		if kind.page {
			return out, invalid(ptr+"/field", "page headers, page footers and column headers show no fields; put the value in a total or a group header")
		}
		out.field = c
	}
	if p.Total.Set {
		n++
		t, err := m.total(p.Total.Value, ptr+"/total", kind, -1)
		if err != nil {
			return out, err
		}
		out.total = t
	}
	if p.Page.Set {
		n++
		out.page = p.Page.Value
		if p.Page.Value == gen.PartPageCount {
			m.needCount = true
		}
	}
	if n != 1 {
		return out, invalid(ptr, "a part has exactly one of text, field, total and page")
	}
	return out, nil
}

func (m *model) total(t gen.Total, ptr string, kind bandKind, _ int) (*total, error) {
	out := &total{fn: t.Fn, field: -1, scope: scopeReport, group: -1, running: t.Running.Or(false)}
	if t.Fn != gen.TotalFnCount {
		if !t.Field.Set {
			return nil, invalid(ptr+"/field", "%s needs a field", t.Fn)
		}
	}
	if t.Field.Set {
		c, ok := m.byName[t.Field.Value]
		if !ok {
			return nil, invalid(ptr+"/field", "no column %q", t.Field.Value)
		}
		typ := m.columns[c].typ
		switch {
		case (t.Fn == gen.TotalFnSum || t.Fn == gen.TotalFnAvg) && typ != gen.ColumnTypeNumber:
			return nil, invalid(ptr+"/field", "%s takes a number column; %q is %s", t.Fn, t.Field.Value, typ)
		case (t.Fn == gen.TotalFnMin || t.Fn == gen.TotalFnMax) && typ != gen.ColumnTypeNumber && typ != gen.ColumnTypeDate && typ != gen.ColumnTypeDatetime:
			return nil, invalid(ptr+"/field", "%s takes a number or date column; %q is %s", t.Fn, t.Field.Value, typ)
		}
		out.field = c
	}
	switch t.Scope.Or(gen.TotalScopeReport) {
	case gen.TotalScopeReport:
	case gen.TotalScopeGroup:
		out.scope = scopeGroup
		if !t.Group.Set {
			return nil, invalid(ptr+"/group", "scope group names its group")
		}
		idx := -1
		for i, g := range m.groups {
			if m.columns[g.field].name == t.Group.Value {
				idx = i
			}
		}
		if idx < 0 {
			return nil, invalid(ptr+"/group", "no group on %q", t.Group.Value)
		}
		out.group = idx
		if kind.page || kind.title || kind.summary || (kind.level >= 0 && kind.level < idx) {
			return nil, invalid(ptr, "a group's total is known only inside that group")
		}
	case gen.TotalScopePage:
		out.scope = scopePage
		if !kind.page {
			return nil, invalid(ptr, "page totals go in page headers, page footers and column headers")
		}
	}
	return out, nil
}

// known reports whether a total's value is final, or wanted as it stands (running), where a band of the kind is
// laid out. A group's total is final in the group's own footer and in footers of groups inside it after it;
// the report's in the summary; the page's in the page footer. (contract/openapi.yaml)
func (m *model) known(t *total, kind bandKind) bool {
	if t.running {
		return true
	}
	switch t.scope {
	case scopeReport:
		return kind.summary
	case scopeGroup:
		return kind.footer && kind.level == t.group
	case scopePage:
	}
	return false
}

// deferred reports whether the element's text is known only after its band is laid out: the page count, or a
// total not yet final (a page header's page total is final at the end of the page, whose footer is laid out then). (contract/openapi.yaml)
func (e element) deferred(m *model, kind bandKind) bool {
	for _, p := range e.parts {
		if p.page == gen.PartPageCount {
			return true
		}
		if p.total != nil && !m.known(p.total, kind) {
			if kind.page && p.total.scope == scopePage && !p.total.running {
				continue
			}
			return true
		}
	}
	return false
}

func resolveStyle(f *Fonts, base style, s gen.OptStyle, p string, root bool) (style, error) {
	out := base
	v := s.Or(gen.Style{})
	family := ""
	if base.font != nil {
		family = base.font.Family
	}
	bold, italic := base.font != nil && base.font.Bold, base.font != nil && base.font.Italic
	if v.FontFamily.Set {
		family = v.FontFamily.Value
	}
	if v.Bold.Set {
		bold = v.Bold.Value
	}
	if v.Italic.Set {
		italic = v.Italic.Value
	}
	if v.FontFamily.Set || v.Bold.Set || v.Italic.Set || root {
		font, ok := f.Family(family, bold, italic)
		if !ok {
			return out, invalid(p+"/font_family", "no bundled font family %q", family)
		}
		out.font = font
	}
	if v.SizePt.Set {
		out.size = v.SizePt.Value
	}
	if v.Color.Set {
		out.color = color(v.Color.Value)
	}
	if v.Background.Set {
		c := color(v.Background.Value)
		out.background = &c
	} else if !root {
		out.background = nil
	}
	out.border = 0
	if v.Border.Set {
		out.border = v.Border.Value.WidthPt.Or(0.5)
		out.borderCol = color(v.Border.Value.Color.Or("#000000"))
		out.sides = v.Border.Value.Sides.Or("tblr")
	}
	if v.Align.Set {
		out.align = string(v.Align.Value)
	}
	if v.Valign.Set {
		out.valign = string(v.Valign.Value)
	}
	if v.PaddingMm.Set {
		out.padding = v.PaddingMm.Value * mm
	}
	if v.LineSpacing.Set {
		out.spacing = v.LineSpacing.Value
	}
	switch v.TextDirection.Or("") {
	case gen.StyleTextDirectionAuto:
		out.dir = typeset.Auto
	case gen.StyleTextDirectionLtr:
		out.dir = typeset.LTR
	case gen.StyleTextDirectionRtl:
		out.dir = typeset.RTL
	}
	return out, nil
}

func color(s string) pdf.Color {
	v, _ := strconv.ParseUint(strings.TrimPrefix(s, "#"), 16, 32)
	return pdf.Color{uint8(v >> 16), uint8(v >> 8), uint8(v)} //nolint:gosec // a 24-bit colour
}
