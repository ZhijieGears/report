package typeset

import (
	"slices"
	"strings"
	"sync"
	"unicode"

		"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/harfbuzz"
	"github.com/go-text/typesetting/language"
	"github.com/go-text/typesetting/segmenter"

	"github.com/ZhijieGears/report/typeset/internal/bidi"
)

// Collection is the ordered set of fonts text is set in: a character the requested font lacks takes the first font
// of the collection that has it, preferring one of the same boldness and slant.
type Collection struct {
	fonts []*Font
}

func NewCollection(fonts ...*Font) *Collection { return &Collection{fonts: slices.Clone(fonts)} }

func (c *Collection) Fonts() []*Font { return c.fonts }

// Find gives the font of a family (compared without case) whose style is closest to the one asked: the same
// boldness and slant, then the same boldness, then the same slant, then any (CSS Fonts Level 4 section 5.2 orders
// the fallback by style the same way).
func (c *Collection) Find(family string, bold, italic bool) *Font {
	var best *Font
	bestScore := -1
	for _, f := range c.fonts {
		if !strings.EqualFold(f.Family, family) {
			continue
		}
		score := 0
		if f.Bold == bold {
			score += 2
		}
		if f.Italic == italic {
			score++
		}
		if score > bestScore {
			best, bestScore = f, score
		}
	}
	return best
}

// Covers reports whether some font of the collection has the character.
func (c *Collection) Covers(r rune) bool {
	return slices.ContainsFunc(c.fonts, func(f *Font) bool { return f.Has(r) })
}

// Direction is the base direction of a paragraph (UAX #9 P2, P3 for Auto: the first strong character decides).
type Direction int

const (
	Auto Direction = iota
	LTR
	RTL
)

// Style is the font, size in points and language of a text. The language (BCP 47) selects the localized forms of
// the font for shaping (OpenType language systems).
type Style struct {
	Font     *Font
	Size     float64
	Language string
}

// Ascent, Descent and LineHeight are the requested font's metrics at the size, in points: a line of the text is
// LineHeight high with its baseline Ascent below its top, whichever fallback fonts the line uses, so lines are
// evenly spaced.
func (s Style) Ascent() float64 { return float64(s.Font.ascent) * s.Size / float64(s.Font.upem) }
func (s Style) Descent() float64 {
	return float64(s.Font.descent) * s.Size / float64(s.Font.upem)
}

func (s Style) LineHeight() float64 {
	return float64(s.Font.ascent+s.Font.descent+s.Font.gap) * s.Size / float64(s.Font.upem)
}

// Glyph is one glyph of a laid out line, in visual order. X and Y offset it from the pen position (Y up), Advance
// moves the pen; all in points. Text is the text the glyph's cluster stands for, on one glyph of each cluster and ""
// on the others, so that the text of a line can be recovered (ISO 32000-1 9.10, ToUnicode).
type Glyph struct {
	Font    *Font
	ID      GID
	Advance float64
	X, Y    float64
	Text    string
}

// Line is one line of a paragraph: its glyphs in visual order from the left, its width (trailing white space left
// out: it hangs, UAX #14 section 2), and whether its paragraph is right-to-left.
type Line struct {
	Glyphs []Glyph
	Width  float64
	RTL    bool
	// Text is the line's characters in logical order, trailing white space left out. Plain is true when the glyphs
	// read back as that text in visual order: every cluster one glyph, nothing right-to-left.
	Text  string
	Plain bool
}

// Text is a laid out text: its lines, and the characters no font of the collection has (shown as the .notdef glyph
// of the requested font), each once in the order met.
type Text struct {
	Lines   []Line
	Missing []rune
}

// Width is the width of the widest line.
func (t Text) Width() float64 {
	w := 0.0
	for _, l := range t.Lines {
		w = max(w, l.Width)
	}
	return w
}

// Typesetter lays out text in the fonts of a collection. It is safe for concurrent use.
type Typesetter struct {
	col  *Collection
	pool sync.Pool
}

func New(c *Collection) *Typesetter {
	t := &Typesetter{col: c}
	t.pool.New = func() any { return &shaper{t: t, fonts: map[*Font]*harfbuzz.Font{}, buf: harfbuzz.NewBuffer()} }
	return t
}

func (t *Typesetter) Collection() *Collection { return t.col }

// Layout sets text in the style: one paragraph per mandatory break (UAX #14 classes BK, CR, LF, NL), each broken
// into lines no wider than width points where the text allows (width <= 0: no breaking but the mandatory ones).
func (t *Typesetter) Layout(text string, st Style, dir Direction, width float64) Text {
	s := t.pool.Get().(*shaper) //nolint:forcetypeassert // the pool holds only shapers
	defer t.pool.Put(s)
	return s.layout(text, st, dir, width)
}

type shaper struct {
	t     *Typesetter
	fonts map[*Font]*harfbuzz.Font
	buf   *harfbuzz.Buffer
	bidi  bidi.Paragraph
	seg   segmenter.Segmenter
	graph segmenter.Segmenter

	runes  []rune
	levels []bidi.Level
	fontOf []*Font
	script []language.Script
	adv    []float64
	brk    []bool
}

func (s *shaper) hb(f *Font) *harfbuzz.Font {
	h, ok := s.fonts[f]
	if !ok {
		h = harfbuzz.NewFont(font.NewFace(f.font))
		s.fonts[f] = h
	}
	return h
}

// item is a run of characters with one bidi level, script and font, shaped as one: glyphs in visual order.
type item struct {
	start, end int
	level      bidi.Level
	glyphs     []shaped
}

// shaped is a glyph with the index in the paragraph of the first character of its cluster.
type shaped struct {
	Glyph
	cluster int
}

func (s *shaper) layout(text string, st Style, dir Direction, width float64) Text {
	var out Text
	all := []rune(strings.ReplaceAll(text, "\t", " "))
	missing := map[rune]bool{}
	paraStart := 0
	var breaks []int
	for _, b := range s.lineBreaks(all) {
		breaks = append(breaks, b.At-paraStart)
		if !b.Mandatory && b.At < len(all) {
			continue
		}
		para := all[paraStart:b.At]
		if b.Mandatory {
			for len(para) > 0 && isBreakClass(para[len(para)-1]) {
				para = para[:len(para)-1]
			}
		}
		for i := range breaks {
			breaks[i] = min(breaks[i], len(para))
		}
		out.Lines = append(out.Lines, s.paragraph(para, breaks, st, dir, width, missing, &out.Missing)...)
		paraStart, breaks = b.At, nil
	}
	if len(all) == 0 || isBreakClass(all[len(all)-1]) {
		out.Lines = append(out.Lines, Line{RTL: dir == RTL, Plain: true})
	}
	return out
}

// Break is a line break opportunity of UAX #14: a line may end before text[At]; Mandatory after a hard line break.
type Break struct {
	At        int
	Mandatory bool
}

// LineBreaks gives the line break opportunities of a text by UAX #14 (go-text/typesetting v0.3.5 segmenter, which
// passes Unicode 17.0's LineBreakTest.txt); the end of the text is always one.
func LineBreaks(text []rune) []Break {
	var s shaper
	return s.lineBreaks(text)
}

func (s *shaper) lineBreaks(text []rune) []Break {
	s.seg.Init(text)
	it := s.seg.LineIterator()
	var out []Break
	for it.Next() {
		l := it.Line()
		out = append(out, Break{At: l.Offset + len(l.Text), Mandatory: l.IsMandatoryBreak})
	}
	return out
}

// isBreakClass reports the characters of UAX #14 classes BK, CR, LF and NL.
func isBreakClass(r rune) bool {
	switch r {
	case '\n', '\r', '\v', '\f', 0x85, 0x2028, 0x2029:
		return true
	}
	return false
}

// baseLevel is the paragraph embedding level (UAX #9 P2, P3): the first character of class L, R or AL outside
// isolates decides; none gives the default.
func baseLevel(p []rune, dir Direction) bidi.Direction {
	switch dir {
	case LTR:
		return bidi.LeftToRight
	case RTL:
		return bidi.RightToLeft
	}
	depth := 0
	for _, r := range p {
		class, _ := bidi.LookupBidiClass(r)
		switch class {
		case bidi.BD_LRI, bidi.BD_RLI, bidi.BD_FSI:
			depth++
		case bidi.BD_PDI:
			if depth > 0 {
				depth--
			}
		case bidi.BD_L:
			if depth == 0 {
				return bidi.LeftToRight
			}
		case bidi.BD_R, bidi.BD_AL:
			if depth == 0 {
				return bidi.RightToLeft
			}
		}
	}
	return bidi.LeftToRight
}

func (s *shaper) paragraph(p []rune, breaks []int, st Style, dir Direction, width float64, missing map[rune]bool, order *[]rune) []Line {
	base := baseLevel(p, dir)
	rtl := base == bidi.RightToLeft
	if len(p) == 0 {
		return []Line{{RTL: rtl, Plain: true}}
	}
	n := len(p)
	s.runes = p
	s.levels = s.levels[:0]
	runs := s.bidi.Segment(p, base)
	s.levels = append(s.levels, runs.Levels()...)
	s.itemize(st, missing, order)
	items := s.items(0, n, st, true)
	s.adv = slices.Grow(s.adv[:0], n)[:n]
	clear(s.adv)
	total := 0.0
	for _, it := range items {
		for _, g := range it.glyphs {
			total += g.Advance
		}
	}
	if width <= 0 || total <= width {
		return []Line{s.line(items, 0, n, rtl)}
	}
	for _, it := range items {
		s.accumulate(it)
	}
	var lines []Line
	start := 0
	for start < n {
		end := s.fill(start, breaks, width)
		lines = append(lines, s.line(s.items(start, end, st, false), start, end, rtl))
		start = end
	}
	return lines
}

// accumulate adds each glyph's advance to the first character of its cluster.
func (s *shaper) accumulate(it item) {
	for _, g := range it.glyphs {
		s.adv[g.cluster] += g.Advance
	}
}

// fill gives the end of the line starting at start: the last break opportunity whose text, trailing white space
// left out, fits in width; the first opportunity when none fits, cut at grapheme cluster boundaries (UAX #29) when
// even that does not fit.
func (s *shaper) fill(start int, breaks []int, width float64) int {
	w := 0.0
	end := start
	for _, b := range breaks {
		if b <= start {
			continue
		}
		seg := 0.0
		for i := end; i < b; i++ {
			seg += s.adv[i]
		}
		if w+s.visible(end, b, seg) > width {
			if end > start {
				return end
			}
			return s.cut(start, b, width)
		}
		w += seg
		end = b
	}
	return end
}

// visible is the width of p[from:to], whose advances add up to all, without its trailing white space.
func (s *shaper) visible(from, to int, all float64) float64 {
	for to > from && unicode.IsSpace(s.runes[to-1]) {
		to--
		all -= s.adv[to]
	}
	return all
}

func (s *shaper) cut(start, end int, width float64) int {
	s.graph.Init(s.runes[start:end])
	it := s.graph.GraphemeIterator()
	w, last := 0.0, start
	for it.Next() {
		g := it.Grapheme()
		gw := 0.0
		for i := start + g.Offset; i < start+g.Offset+len(g.Text); i++ {
			gw += s.adv[i]
		}
		if w+gw > width && last > start {
			return last
		}
		w += gw
		last = start + g.Offset + len(g.Text)
	}
	return last
}

// itemize gives every character of the paragraph its script (UAX #24; Common and Inherited characters take the
// script around them) and font.
func (s *shaper) itemize(st Style, missing map[rune]bool, order *[]rune) {
	p := s.runes
	n := len(p)
	s.script = slices.Grow(s.script[:0], n)[:n]
	s.fontOf = slices.Grow(s.fontOf[:0], n)[:n]
	last := language.Script(0)
	for i, r := range p {
		sc := language.LookupScript(r)
		if sc == language.Common || sc == language.Inherited || sc == language.Unknown {
			sc = last
		} else {
			last = sc
		}
		s.script[i] = sc
	}
	next := language.Common
	for i := n - 1; i >= 0; i-- {
		if s.script[i] == 0 {
			s.script[i] = next
		} else {
			next = s.script[i]
		}
	}
	var prev *Font
	for i, r := range p {
		f := s.pick(r, st.Font, prev)
		if f == nil {
			f = st.Font
			if prev != nil {
				f = prev
			}
			if !ignorable(r) && !missing[r] {
				missing[r] = true
				*order = append(*order, r)
			}
		}
		s.fontOf[i] = f
		prev = f
	}
}

// ignorable reports characters a font need not have: controls, format characters (bidi marks, joiners) and
// variation selectors, which shaping hides (Unicode 17.0 section 5.21, Default_Ignorable_Code_Point).
func ignorable(r rune) bool {
	return unicode.Is(unicode.Cc, r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Variation_Selector, r) || r == ' '
}

// pick chooses the font of a character: the previous character's font for white space, marks and other
// characters without a script of their own when it has them (so a run does not change fonts at every space), else
// the requested font, else the collection's first font with the same style, else its first font with it.
func (s *shaper) pick(r rune, want, prev *Font) *Font {
	if prev != nil && (unicode.IsSpace(r) || unicode.In(r, unicode.Mn, unicode.Me, unicode.Mc) || ignorable(r) ||
		language.LookupScript(r) == language.Common) && (prev.Has(r) || ignorable(r)) {
		return prev
	}
	if want.Has(r) {
		return want
	}
	if ignorable(r) {
		return want
	}
	var any *Font
	for _, f := range s.t.col.fonts {
		if !f.Has(r) {
			continue
		}
		if f.Bold == want.Bold && f.Italic == want.Italic {
			return f
		}
		if any == nil {
			any = f
		}
	}
	return any
}

// items shapes p[start:end] in runs of one level, script and font. whole is true when the range is the paragraph:
// the shaper then sees the text around each run as context (HarfBuzz hb_buffer_add_utf32); a line is shaped alone,
// so a word cut across lines takes its forms at the cut.
func (s *shaper) items(start, end int, st Style, whole bool) []item {
	var out []item
	text := s.runes
	if !whole {
		text = s.runes[start:end]
	}
	off := 0
	if !whole {
		off = start
	}
	for i := start; i < end; {
		j := i + 1
		for j < end && s.levels[j] == s.levels[i] && s.script[j] == s.script[i] && s.fontOf[j] == s.fontOf[i] {
			j++
		}
		it := item{start: i, end: j, level: s.levels[i]}
		it.glyphs = s.shape(text, i-off, j-off, off, s.levels[i], s.script[i], s.fontOf[i], st)
		out = append(out, it)
		i = j
	}
	return out
}

// shape runs HarfBuzz's shaping over text[from:to] at the font's units per em, then scales the positions to
// points; clusters are indices into the paragraph (off is where text starts in it).
func (s *shaper) shape(text []rune, from, to, off int, level bidi.Level, sc language.Script, f *Font, st Style) []shaped {
	dir := LTR
	if level%2 == 1 {
		dir = RTL
	}
	s.run(f, text, from, to, dir, sc, language.NewLanguage(st.Language), nil, 0, true)
	b := s.buf
	scale := st.Size / float64(f.upem)
	out := make([]shaped, len(b.Info))
	for i, info := range b.Info {
		pos := b.Pos[i]
		out[i] = shaped{Glyph: Glyph{
			Font: f, ID: GID(info.Glyph), //nolint:gosec // glyph indices of a font fit 16 bits
			Advance: float64(float64(pos.XAdvance) * scale),
			X:       float64(float64(pos.XOffset) * scale),
			Y:       float64(float64(pos.YOffset) * scale),
		}, cluster: info.Cluster + off}
	}
	return out
}

// run shapes text[from:to] with the rest of text as context (HarfBuzz hb_buffer_add_utf32) into s.buf, by
// go-text/typesetting v0.3.5's port of HarfBuzz. scale 0 is the font's units per em, so positions are font units.
func (s *shaper) run(f *Font, text []rune, from, to int, dir Direction, sc language.Script, lang language.Language, features []harfbuzz.Feature, scale int32, removeIgnorables bool) {
	b := s.buf
	b.Clear()
	switch dir {
	case LTR:
		b.Props.Direction = harfbuzz.LeftToRight
	case RTL:
		b.Props.Direction = harfbuzz.RightToLeft
	}
	b.Props.Script = sc
	b.Props.Language = lang
	if removeIgnorables {
		b.Flags = harfbuzz.RemoveDefaultIgnorables
	}
	b.AddRunes(text, from, to-from)
	b.GuessSegmentProperties()
	h := s.hb(f)
	h.XScale, h.YScale = int32(f.upem), int32(f.upem) //nolint:gosec // units per em fit 16 bits
	if scale > 0 {
		h.XScale, h.YScale = scale, scale
	}
	b.Shape(h, features)
}

// ShapeOptions are the settings of one run for Shape: its direction (Auto guesses it from the script), script
// (ISO 15924, "" guesses it from the text), language (BCP 47), OpenType features in HarfBuzz's syntax ("liga",
// "-kern", "test=2") and scale (0: the font's units per em); RemoveIgnorables drops default ignorable characters
// instead of showing them as invisible glyphs.
type ShapeOptions struct {
	Direction        Direction
	Script           string
	Language         string
	Features         []string
	Scale            int
	RemoveIgnorables bool
}

// ShapedGlyph is a glyph of a shaped run, in visual order: its index, the index in the text of the first
// character of its cluster, and its advance and offset at the run's scale.
type ShapedGlyph struct {
	ID                 GID
	Cluster            int
	XAdvance, YAdvance int
	XOffset, YOffset   int
}

// Shape shapes text in one font, as one run: what Layout does for each run of one font, script and direction.
func (t *Typesetter) Shape(f *Font, text []rune, o ShapeOptions) ([]ShapedGlyph, error) {
	var features []harfbuzz.Feature
	for _, s := range o.Features {
		ft, err := harfbuzz.ParseFeature(s)
		if err != nil {
			return nil, err
		}
		features = append(features, ft)
	}
	var sc language.Script
	if o.Script != "" {
		var err error
		if sc, err = language.ParseScript(o.Script); err != nil {
			return nil, err
		}
	}
	s := t.pool.Get().(*shaper) //nolint:forcetypeassert // the pool holds only shapers
	defer t.pool.Put(s)
	s.run(f, text, 0, len(text), o.Direction, sc, language.NewLanguage(o.Language), features, int32(o.Scale), o.RemoveIgnorables) //nolint:gosec // a scale fits 32 bits
	out := make([]ShapedGlyph, len(s.buf.Info))
	for i, info := range s.buf.Info {
		p := s.buf.Pos[i]
		out[i] = ShapedGlyph{ID: GID(info.Glyph), Cluster: info.Cluster, XAdvance: int(p.XAdvance), YAdvance: int(p.YAdvance), XOffset: int(p.XOffset), YOffset: int(p.YOffset)} //nolint:gosec // as above
	}
	return out, nil
}

// line assembles a line from the items of p[start:end] in logical order: cluster texts, offsets, trailing white
// space dropped (it hangs, and UAX #9 L1 puts it at the paragraph level, so it never shows), then the items
// reordered for display (UAX #9 L2: from the highest level to the lowest odd one, every run at that level or higher
// reversed).
func (s *shaper) line(items []item, start, end int, rtl bool) Line {
	trim := end
	for trim > start && unicode.IsSpace(s.runes[trim-1]) {
		trim--
	}
	var vis []item
	for _, it := range items {
		var gs []shaped
		bounds := make([]int, 0, len(it.glyphs)+1)
		for _, g := range it.glyphs {
			bounds = append(bounds, g.cluster)
		}
		slices.Sort(bounds)
		bounds = append(slices.Compact(bounds), it.end)
		done := map[int]bool{}
		for _, g := range it.glyphs {
			c := g.cluster
			if c >= trim {
				continue
			}
			g.Text = ""
			if !done[c] {
				done[c] = true
				k, _ := slices.BinarySearch(bounds, c)
				g.Text = string(s.runes[c:min(bounds[k+1], trim)])
			}
			gs = append(gs, g)
		}
		if len(gs) > 0 {
			vis = append(vis, item{start: it.start, end: it.end, level: it.level, glyphs: gs})
		}
	}
	reorder(vis)
	l := Line{RTL: rtl, Text: string(s.runes[start:trim]), Plain: true}
	for _, it := range vis {
		if it.level%2 == 1 {
			l.Plain = false
		}
		for i, g := range it.glyphs {
			if g.Text == "" || (i+1 < len(it.glyphs) && it.glyphs[i+1].cluster == g.cluster) {
				l.Plain = false
			}
		}
	}
	for _, it := range vis {
		for _, g := range it.glyphs {
			l.Width += g.Advance
			l.Glyphs = append(l.Glyphs, g.Glyph)
		}
	}
	return l
}

func reorder(items []item) {
	levels := make([]int, len(items))
	for i, it := range items {
		levels[i] = int(it.level)
	}
	order := VisualOrder(levels)
	vis := make([]item, len(items))
	for i, k := range order {
		vis[i] = items[k]
	}
	copy(items, vis)
}

// VisualOrder gives the order runs (or characters) of the given embedding levels are shown in, from the left
// (UAX #9 L2: from the highest level to the lowest odd one, every sequence at that level or higher reversed).
func VisualOrder(levels []int) []int {
	order := make([]int, len(levels))
	for i := range order {
		order[i] = i
	}
	hi, lo := 0, 127
	for _, l := range levels {
		hi = max(hi, l)
		if l%2 == 1 {
			lo = min(lo, l)
		}
	}
	for lvl := hi; lvl >= lo && lvl > 0; lvl-- {
		for i := 0; i < len(order); {
			if levels[order[i]] < lvl {
				i++
				continue
			}
			j := i
			for j < len(order) && levels[order[j]] >= lvl {
				j++
			}
			slices.Reverse(order[i:j])
			i = j
		}
	}
	return order
}

// Levels resolves the embedding level of each character of one paragraph (UAX #9 up to L1, the paragraph taken as
// one line; ./internal/bidi), and gives whether the paragraph is right-to-left (P2, P3 for Auto).
func Levels(text []rune, dir Direction) ([]int, bool) {
	base := baseLevel(text, dir)
	var p bidi.Paragraph
	runs := p.Segment(text, base)
	out := make([]int, 0, len(text))
	for _, l := range runs.Levels() {
		out = append(out, int(l))
	}
	return out, base == bidi.RightToLeft
}

// Graphemes splits text into its extended grapheme clusters (UAX #29), the units a cut or a comb cell takes whole.
func Graphemes(text string) []string {
	var seg segmenter.Segmenter
	rs := []rune(text)
	seg.Init(rs)
	it := seg.GraphemeIterator()
	var out []string
	for it.Next() {
		out = append(out, string(it.Grapheme().Text))
	}
	return out
}
