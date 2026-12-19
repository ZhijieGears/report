package typeset

import (
	"context"
	"encoding/binary"
	"slices"
	"strings"
	"unicode"

	"github.com/go-text/typesetting/segmenter"

	"github.com/ZhijieGears/report/typeset/internal/bidi"
)

// Collection is the ordered set of fonts text is set in: a character the requested font lacks takes the first font
// of the collection that has it, preferring one of the same boldness and slant (CSS Fonts Level 4 section 5.2 falls
// back in the same way).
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

// Direction is the base direction of a paragraph (UAX #9 P2 and P3 for Auto: the first strong character decides;
// Unicode 18.0).
type Direction int

const (
	Auto Direction = iota
	LTR
	RTL
)

// Style is the font, size in points and language of a text. The language (BCP 47) selects the localized forms of
// the font for shaping (OpenType 1.9.1, the GSUB and GPOS language systems).
type Style struct {
	Font     *Font
	Size     float64
	Language string
}

// Ascent, Descent and LineHeight are the requested font's metrics at the size, in points: a line of the text is
// LineHeight high with its baseline Ascent below its top, whichever fallback fonts the line uses, so lines are
// evenly spaced (OpenType 1.9.1, hhea; CSS 2.1 section 10.8.1 for the line box).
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
	// read back as that text in visual order: every cluster one glyph, nothing right-to-left (ISO 32000-1 14.9.4 needs
	// ActualText otherwise).
	Text  string
	Plain bool
}

type Text struct {
	Lines   []Line
	Missing []rune
}

func (t Text) Width() float64 {
	w := 0.0
	for _, l := range t.Lines {
		w = max(w, l.Width)
	}
	return w
}

type Typesetter struct {
	col *Collection
	e   *Engine
}

func New(c *Collection, e *Engine) *Typesetter { return &Typesetter{col: c, e: e} }

func (t *Typesetter) Collection() *Collection { return t.col }

// Layout sets text in the style: one paragraph per mandatory break (UAX #14 classes BK, CR, LF and NL), each broken
// into lines no wider than width points where the text allows (width <= 0: no breaking but the mandatory ones;
// Unicode 18.0).
func (t *Typesetter) Layout(ctx context.Context, text string, st Style, dir Direction, width float64) (Text, error) {
	return run(ctx, t.e, func(s *session) (Text, error) {
		l := &layout{t: t, s: s, missing: map[rune]bool{}}
		return l.run(text, st, dir, width)
	})
}

type layout struct {
	t       *Typesetter
	s       *session
	missing map[rune]bool
	order   []rune

	runes  []rune
	levels []int
	fontOf []*Font
	script []uint32
	adv    []float64
}

type item struct {
	start, end int
	level      int
	glyphs     []shaped
}

// shaped is a glyph with the index in the paragraph of the first character of its cluster. (harfrust 0.16.2 clusters)
type shaped struct {
	Glyph
	cluster int
}

func (l *layout) run(text string, st Style, dir Direction, width float64) (Text, error) {
	var out Text
	all := []rune(strings.ReplaceAll(text, "\t", " "))
	start := 0
	for i := 0; i <= len(all); i++ {
		if i < len(all) && !isBreakClass(all[i]) {
			continue
		}
		lines, err := l.paragraph(all[start:i], st, dir, width)
		if err != nil {
			return out, err
		}
		out.Lines = append(out.Lines, lines...)
		if i+1 < len(all) && all[i] == '\r' && all[i+1] == '\n' {
			i++
		}
		start = i + 1
	}
	out.Missing = l.order
	return out, nil
}

// isBreakClass reports the characters of UAX #14 classes BK, CR, LF and NL (Unicode 18.0).
func isBreakClass(r rune) bool {
	switch r {
	case '\n', '\r', '\v', '\f', 0x85, 0x2028, 0x2029:
		return true
	}
	return false
}

// baseLevel is the paragraph embedding level (UAX #9 P2, P3, Unicode 18.0): the first character of class L, R or AL
// outside isolates decides; none gives the default.
func baseLevel(p []rune, dir Direction) bidi.Direction {
	switch dir {
	case LTR:
		return bidi.LeftToRight
	case RTL:
		return bidi.RightToLeft
	case Auto:
	}
	depth := 0
	for _, r := range p {
		class, _ := bidi.LookupBidiClass(r)
		switch class { //nolint:exhaustive // rule P2 looks only at L, R, AL and isolates (UAX #9 for Unicode 18.0)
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

func (l *layout) paragraph(p []rune, st Style, dir Direction, width float64) ([]Line, error) {
	base := baseLevel(p, dir)
	rtl := base == bidi.RightToLeft
	if len(p) == 0 {
		return []Line{{RTL: rtl, Plain: true}}, nil
	}
	n := len(p)
	l.runes = p
	var para bidi.Paragraph
	runs := para.Segment(p, base)
	l.levels = l.levels[:0]
	for _, v := range runs.Levels() {
		l.levels = append(l.levels, int(v))
	}
	if err := l.s.put(p); err != nil {
		return nil, err
	}
	if err := l.itemize(st); err != nil {
		return nil, err
	}
	items, err := l.items(0, n, st, true)
	if err != nil {
		return nil, err
	}
	total := 0.0
	for _, it := range items {
		for _, g := range it.glyphs {
			total += g.Advance
		}
	}
	if width <= 0 || total <= width {
		return []Line{l.line(items, 0, n, rtl)}, nil
	}
	l.adv = slices.Grow(l.adv[:0], n)[:n]
	clear(l.adv)
	for _, it := range items {
		for _, g := range it.glyphs {
			l.adv[g.cluster] += g.Advance
		}
	}
	breaks, err := l.s.breaks(p)
	if err != nil {
		return nil, err
	}
	var lines []Line
	for start := 0; start < n; {
		end, err := l.fill(start, breaks, width)
		if err != nil {
			return nil, err
		}
		if err := l.s.put(p[start:end]); err != nil {
			return nil, err
		}
		its, err := l.items(start, end, st, false)
		if err != nil {
			return nil, err
		}
		lines = append(lines, l.line(its, start, end, rtl))
		start = end
		if start < n {
			if err := l.s.put(p); err != nil {
				return nil, err
			}
		}
	}
	return lines, nil
}

// Breaks gives the line break opportunities of a text, each the index a line may start at, the end last: the rules
// of UAX #14 (go-text/typesetting v0.3.5 segmenter), and inside each run of characters of class SA (Khmer, Lao,
// Myanmar, Thai and the other Southeast Asian scripts, which UAX #14 leaves to dictionaries) ICU4X 2.4's
// dictionaries.
func (t *Typesetter) Breaks(ctx context.Context, text []rune) ([]int, error) {
	return run(ctx, t.e, func(s *session) ([]int, error) { return s.breaks(text) })
}

func (s *session) breaks(text []rune) ([]int, error) {
	out := LineBreaks(text)
	if !slices.ContainsFunc(text, isSA) {
		return out, nil
	}
	// One call for the whole text, of which only the breaks between two SA characters are taken: a call per run
	// of SA characters cost 58 µs a paragraph of the Universal Declaration of Human Rights against ICU4X's native
	// 10 µs (bench/results/2026-12-19-fb86b15).
	if err := s.put(text); err != nil {
		return nil, err
	}
	raw, err := s.call("ts_breaks", 1, uint64(s.text.P), uint64(s.n)) //nolint:gosec // a pointer and a count
	if err != nil {
		return nil, err
	}
	for _, v := range raw {
		if i := int(v); i > 0 && i < len(text) && isSA(text[i-1]) && isSA(text[i]) {
			out = append(out, i)
		}
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// isSA reports the letters and marks of the scripts of UAX #14 class SA (Unicode 18.0, LineBreak.txt): Thai, Lao,
// Myanmar, Khmer, Tai Le, New Tai Lue, Tai Tham and Tai Viet.
func isSA(r rune) bool {
	return unicode.In(r, unicode.Thai, unicode.Lao, unicode.Myanmar, unicode.Khmer, unicode.Tai_Le, unicode.New_Tai_Lue, unicode.Tai_Tham, unicode.Tai_Viet) &&
		(unicode.IsLetter(r) || unicode.IsMark(r))
}

// fill gives the end of the line starting at start: the last break opportunity whose text, trailing white space
// left out, fits in width; the first opportunity when none fits, cut at grapheme cluster boundaries (UAX #29,
// Unicode 18.0) when even that does not fit. Trailing white space hangs (UAX #14 section 2).
func (l *layout) fill(start int, breaks []int, width float64) (int, error) {
	w := 0.0
	end := start
	for _, b := range breaks {
		if b <= start {
			continue
		}
		seg := 0.0
		for i := end; i < b; i++ {
			seg += l.adv[i]
		}
		if w+l.visible(end, b, seg) > width {
			if end > start {
				return end, nil
			}
			return l.cut(start, b, width)
		}
		w += seg
		end = b
	}
	return end, nil
}

// visible is the width of p[from:to], whose advances add up to all, without its trailing white space. (UAX #14 section 2, Unicode 18.0)
func (l *layout) visible(from, to int, all float64) float64 {
	for to > from && unicode.IsSpace(l.runes[to-1]) {
		to--
		all -= l.adv[to]
	}
	return all
}

func (l *layout) cut(start, end int, width float64) (int, error) {
	w, last := 0.0, start
	for _, g := range graphemes(l.runes[start:end]) {
		gw := 0.0
		for i := start + g[0]; i < start+g[1]; i++ {
			gw += l.adv[i]
		}
		if w+gw > width && last > start {
			return last, nil
		}
		w += gw
		last = start + g[1]
	}
	return last, nil
}

// graphemes gives the extended grapheme clusters of a text as [start, end) (UAX #29, go-text/typesetting v0.3.5
// segmenter).
func graphemes(text []rune) [][2]int {
	var seg segmenter.Segmenter
	seg.Init(text)
	it := seg.GraphemeIterator()
	var out [][2]int
	for it.Next() {
		g := it.Grapheme()
		out = append(out, [2]int{g.Offset, g.Offset + len(g.Text)})
	}
	return out
}

// Graphemes splits text into its extended grapheme clusters (UAX #29), the units a cut or a comb cell takes whole. (Unicode 18.0)
func Graphemes(text string) []string {
	rs := []rune(text)
	var out []string
	for _, g := range graphemes(rs) {
		out = append(out, string(rs[g[0]:g[1]]))
	}
	return out
}

// LineBreaks gives the line break opportunities of a text by the rules of UAX #14 alone (go-text/typesetting v0.3.5
// segmenter; class SA taken as AL): the indices of the characters a line may start at, after the first, and the
// end.
func LineBreaks(text []rune) []int {
	var seg segmenter.Segmenter
	seg.Init(text)
	it := seg.LineIterator()
	var out []int
	for it.Next() {
		x := it.Line()
		out = append(out, x.Offset+len(x.Text))
	}
	return out
}

// itemize gives every character of the paragraph its script (UAX #24 by ICU4X 2.4, Unicode 18.0; Common and
// Inherited characters take the script around them) and font.
func (l *layout) itemize(st Style) error {
	raw, err := l.s.call("ts_scripts", 1, uint64(l.s.text.P), uint64(l.s.n)) //nolint:gosec // a pointer and a count
	if err != nil {
		return err
	}
	n := len(l.runes)
	l.script = slices.Grow(l.script[:0], n)[:n]
	for i, v := range raw {
		l.script[i] = uint32(v) //nolint:gosec // an ISO 15924 tag
	}
	l.fontOf = slices.Grow(l.fontOf[:0], n)[:n]
	var prev *Font
	for i, r := range l.runes {
		f := l.pick(r, st.Font, prev)
		if f == nil {
			f = st.Font
			if prev != nil {
				f = prev
			}
			if !ignorable(r) && !l.missing[r] {
				l.missing[r] = true
				l.order = append(l.order, r)
			}
		}
		l.fontOf[i] = f
		prev = f
	}
	return nil
}

// ignorable reports characters a font need not have: controls, format characters (bidi marks, joiners) and
// variation selectors, which shaping hides (Unicode 18.0 section 5.21, Default_Ignorable_Code_Point), and space.
func ignorable(r rune) bool {
	return unicode.Is(unicode.Cc, r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Variation_Selector, r) || r == ' '
}

// pick chooses the font of a character: the previous character's font for white space, marks and punctuation when
// it has them (so a run does not change fonts at every space), else the requested font, else the collection's
// first font with the same style, else its first font with it (CSS Fonts Level 4 section 5.2 orders style matching
// likewise).
func (l *layout) pick(r rune, want, prev *Font) *Font {
	if prev != nil && (unicode.IsSpace(r) || unicode.In(r, unicode.Mn, unicode.Me, unicode.Mc, unicode.P, unicode.Nd) || ignorable(r)) &&
		(prev.Has(r) || ignorable(r)) {
		return prev
	}
	if want.Has(r) || ignorable(r) {
		return want
	}
	var any *Font
	for _, f := range l.t.col.fonts {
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

// items shapes p[start:end] in runs of one level, script and font. whole is true when the range is the paragraph
// written in the engine: each run is shaped with the text around it as context (HarfBuzz's pre- and post-context,
// harfrust 0.16.2 Buffer::set_pre_context); a line is written alone, so a word cut across lines takes its forms at
// the cut.
func (l *layout) items(start, end int, st Style, whole bool) ([]item, error) {
	var out []item
	off := 0
	if !whole {
		off = start
	}
	for i := start; i < end; {
		j := i + 1
		for j < end && l.levels[j] == l.levels[i] && l.script[j] == l.script[i] && l.fontOf[j] == l.fontOf[i] {
			j++
		}
		dir := LTR
		if l.levels[i]%2 == 1 {
			dir = RTL
		}
		raw, err := l.s.shape(l.fontOf[i], i-off, j-off, dir, l.script[i], st.Language, "", 0, true)
		if err != nil {
			return nil, err
		}
		f := l.fontOf[i]
		scale := st.Size / float64(f.upem)
		gs := make([]shaped, len(raw)/5)
		for k := range gs {
			g := raw[5*k : 5*k+5]
			gs[k] = shaped{Glyph: Glyph{
				Font: f, ID: GID(g[0]), //nolint:gosec // glyph indices of a font fit 16 bits
				Advance: float64(float64(g[2]) * scale), X: float64(float64(g[3]) * scale), Y: float64(float64(g[4]) * scale),
			}, cluster: int(g[1]) + off}
		}
		out = append(out, item{start: i, end: j, level: l.levels[i], glyphs: gs})
		i = j
	}
	return out, nil
}

// line assembles a line from the items of p[start:end] in logical order: cluster texts, trailing white space dropped
// (it hangs, and UAX #9 rule L1 puts it at the paragraph level, so it never shows), then the items reordered for
// display (UAX #9 rule L2, Unicode 18.0).
func (l *layout) line(items []item, start, end int, rtl bool) Line {
	trim := end
	for trim > start && unicode.IsSpace(l.runes[trim-1]) {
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
				g.Text = string(l.runes[c:min(bounds[k+1], trim)])
			}
			gs = append(gs, g)
		}
		if len(gs) > 0 {
			vis = append(vis, item{start: it.start, end: it.end, level: it.level, glyphs: gs})
		}
	}
	levels := make([]int, len(vis))
	for i, it := range vis {
		levels[i] = it.level
	}
	out := Line{RTL: rtl, Text: string(l.runes[start:trim]), Plain: true}
	for _, k := range VisualOrder(levels) {
		it := vis[k]
		if it.level%2 == 1 {
			out.Plain = false
		}
		for i, g := range it.glyphs {
			if g.Text == "" || (i+1 < len(it.glyphs) && it.glyphs[i+1].cluster == g.cluster) {
				out.Plain = false
			}
			out.Width += g.Advance
			out.Glyphs = append(out.Glyphs, g.Glyph)
		}
	}
	return out
}

// VisualOrder gives the order runs (or characters) of the given embedding levels are shown in, from the left
// (UAX #9 rule L2, Unicode 18.0: from the highest level to the lowest odd one, every sequence at that level or
// higher reversed).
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

// Levels resolves the embedding level of each character (UAX #9 up to rule L1, each paragraph taken as one line,
// Unicode 18.0; ./internal/bidi), the text split into paragraphs after each paragraph separator (class B, rule P1),
// and gives whether the first paragraph is right-to-left (P2, P3 for Auto).
func Levels(text []rune, dir Direction) ([]int, bool) {
	out := make([]int, 0, len(text))
	first := true
	rtl := false
	for start := 0; start < len(text); {
		end := start
		for end < len(text) {
			c, _ := bidi.LookupBidiClass(text[end])
			end++
			if c == bidi.BD_B {
				break
			}
		}
		base := baseLevel(text[start:end], dir)
		if first {
			rtl, first = base == bidi.RightToLeft, false
		}
		var p bidi.Paragraph
		runs := p.Segment(text[start:end], base)
		for _, l := range runs.Levels() {
			out = append(out, int(l))
		}
		// The segmenter leaves out the separator ending the paragraph; rule L1 gives it the paragraph's level (UAX #9,
		// Unicode 18.0).
		for len(out) < end {
			lvl := 0
			if base == bidi.RightToLeft {
				lvl = 1
			}
			out = append(out, lvl)
		}
		start = end
	}
	if len(text) == 0 {
		rtl = baseLevel(text, dir) == bidi.RightToLeft
	}
	return out, rtl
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
// character of its cluster, and its advance and offset at the run's scale. (harfrust 0.16.2)
type ShapedGlyph struct {
	ID                 GID
	Cluster            int
	XAdvance, YAdvance int
	XOffset, YOffset   int
}

// Shape shapes text in one font, as one run: what Layout does for each run of one font, script and direction. (harfrust 0.16.2)
func (t *Typesetter) Shape(ctx context.Context, f *Font, text []rune, o ShapeOptions) ([]ShapedGlyph, error) {
	var script uint32
	if len(o.Script) == 4 {
		script = binary.BigEndian.Uint32([]byte(o.Script))
	}
	return run(ctx, t.e, func(s *session) ([]ShapedGlyph, error) {
		if err := s.put(text); err != nil {
			return nil, err
		}
		raw, err := s.shape(f, 0, len(text), o.Direction, script, o.Language, strings.Join(o.Features, ","), o.Scale, o.RemoveIgnorables)
		if err != nil {
			return nil, err
		}
		out := make([]ShapedGlyph, len(raw)/5)
		for k := range out {
			g := raw[5*k : 5*k+5]
			out[k] = ShapedGlyph{ID: GID(g[0]), Cluster: int(g[1]), XAdvance: int(g[2]), XOffset: int(g[3]), YOffset: int(g[4])} //nolint:gosec // a glyph index
		}
		return out, nil
	})
}
