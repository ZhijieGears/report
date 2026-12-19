// Package typeset lays out text for print: it reads TrueType and OpenType fonts, picks a font for every character
// from an ordered collection, resolves bidirectional text (UAX #9, Unicode 18.0), shapes runs with harfrust 0.16.2
// (the HarfBuzz project's Rust port of HarfBuzz) and breaks lines with ICU4X 2.4 (UAX #14 with the dictionaries
// of Khmer, Lao, Myanmar and Thai, Unicode 18.0) in a WebAssembly module (data/typeset/src/lib.rs), and cuts
// subsets of fonts to embed. It knows nothing of reports or PDF: positions are in points, glyphs carry the text
// they show.
package typeset

import (
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf16"
)

// GID is a glyph index of a font. (OpenType 1.9.1)
type GID = uint16

// Font is one face of a font file (OpenType 1.9.1, "Font file"). It is safe for concurrent use.
type Font struct {
	// Family is the typographic family name (name IDs 16, else 1); Bold and Italic its style (OS/2 usWeightClass
	// and fsSelection; OpenType 1.9.1, name and OS/2 tables).
	Family       string
	Bold, Italic bool
	// PostScript is the PostScript name (name ID 6), the name a PDF gives the embedded font (ISO 32000-1 9.6.2).
	PostScript string

	data                 []byte
	tables               map[string][]byte
	upem                 int
	ascent, descent, gap int
	glyphs               int
	glyf                 bool
	cmap                 []cmapRange
}

// cmapRange maps the characters first..last to glyphs: delta added to the character, or glyph for all of them. (OpenType 1.9.1, cmap formats 4 and 12)
type cmapRange struct {
	first, last rune
	delta       int32
	glyph       int32
}

// ErrNotFont is returned for data that is not a TrueType or OpenType font this package reads. (OpenType 1.9.1)
var ErrNotFont = errors.New("typeset: not a TrueType or OpenType font")

// ParseFont reads one font from an sfnt file (OpenType 1.9.1, "Organization of an OpenType font"). The data is
// kept, not copied: it must stay valid, and unchanged, while the font is used (a memory-mapped file is fine).
func ParseFont(data []byte) (*Font, error) {
	tables, err := tableDirectory(data)
	if err != nil {
		return nil, err
	}
	for _, t := range []string{"head", "hhea", "hmtx", "maxp", "cmap"} {
		if len(tables[t]) == 0 {
			return nil, fmt.Errorf("%w: no %s table", ErrNotFont, t)
		}
	}
	f := &Font{data: data, tables: tables}
	head := pad(tables["head"], 54)
	f.upem = int(binary.BigEndian.Uint16(head[18:20]))
	if f.upem == 0 {
		return nil, fmt.Errorf("%w: unitsPerEm is 0", ErrNotFont)
	}
	f.glyphs = int(binary.BigEndian.Uint16(pad(tables["maxp"], 6)[4:6]))
	_, f.glyf = tables["glyf"]
	if f.cmap, err = readCmap(tables["cmap"]); err != nil {
		return nil, err
	}
	hhea := pad(tables["hhea"], 36)
	s16 := func(b []byte, o int) int { return int(int16(binary.BigEndian.Uint16(b[o:]))) } //nolint:gosec // signed FWORDs
	f.ascent, f.descent, f.gap = s16(hhea, 4), -s16(hhea, 6), s16(hhea, 8)
	os2 := tables["OS/2"]
	weight, sel := 400, uint16(0)
	if len(os2) >= 78 {
		weight, sel = int(binary.BigEndian.Uint16(os2[4:6])), binary.BigEndian.Uint16(os2[62:64])
		if sel&(1<<7) != 0 { // USE_TYPO_METRICS (OpenType 1.9.1, OS/2 fsSelection bit 7)
			f.ascent, f.descent, f.gap = s16(os2, 68), -s16(os2, 70), s16(os2, 72)
		}
	}
	if f.ascent+f.descent <= 0 {
		f.ascent, f.descent = f.upem*4/5, f.upem/5
	}
	f.Bold = weight >= 700 || sel&(1<<5) != 0
	f.Italic = sel&1 != 0 || sel&(1<<9) != 0
	names := readNames(tables["name"])
	f.Family = names[16]
	if f.Family == "" {
		f.Family = names[1]
	}
	f.PostScript = postScriptName(names[6])
	if f.PostScript == "" {
		f.PostScript = postScriptName(f.Family)
	}
	return f, nil
}

// Upem is the font's units per em; Glyphs its number of glyphs; Data its file. (OpenType 1.9.1, head and maxp)
func (f *Font) Upem() int    { return f.upem }
func (f *Font) Glyphs() int  { return f.glyphs }
func (f *Font) Data() []byte { return f.data }

// Metrics gives the ascent, descent (positive below the baseline) and line gap in font units (OpenType 1.9.1,
// hhea, or OS/2 with USE_TYPO_METRICS).
func (f *Font) Metrics() (ascent, descent, gap int) { return f.ascent, f.descent, f.gap }

// Has reports whether the font maps the character to a glyph (OpenType 1.9.1, cmap table).
func (f *Font) Has(r rune) bool {
	_, ok := f.Glyph(r)
	return ok
}

// Glyph gives the glyph the cmap table maps the character to (OpenType 1.9.1).
func (f *Font) Glyph(r rune) (GID, bool) {
	i, ok := slices.BinarySearchFunc(f.cmap, r, func(c cmapRange, r rune) int {
		switch {
		case c.last < r:
			return -1
		case c.first > r:
			return 1
		}
		return 0
	})
	if !ok {
		return 0, false
	}
	c := f.cmap[i]
	g := c.glyph
	if g < 0 {
		g = (int32(r) + c.delta) & 0xFFFF
	}
	if g == 0 || int(g) >= f.glyphs {
		return 0, false
	}
	return GID(g), true
}

// Advance gives a glyph's advance width in font units from the hmtx table (OpenType 1.9.1, hmtx: glyphs past
// numberOfHMetrics take the last advance).
func (f *Font) Advance(g GID) int {
	n := int(binary.BigEndian.Uint16(pad(f.tables["hhea"], 36)[34:36]))
	hmtx := f.tables["hmtx"]
	i := min(int(g), n-1)
	if i < 0 || 4*i+2 > len(hmtx) {
		return 0
	}
	return int(binary.BigEndian.Uint16(hmtx[4*i:]))
}

// BBox gives the font's bounding box from the head table (xMin, yMin, xMax, yMax) in font units (OpenType 1.9.1).
func (f *Font) BBox() [4]int {
	h := pad(f.tables["head"], 54)
	s := func(o int) int { return int(int16(binary.BigEndian.Uint16(h[o:]))) } //nolint:gosec // a signed FWORD
	return [4]int{s(36), s(38), s(40), s(42)}
}

// ItalicAngle gives the italic angle of the post table in degrees (OpenType 1.9.1).
func (f *Font) ItalicAngle() float64 {
	p := pad(f.tables["post"], 32)
	return float64(int32(binary.BigEndian.Uint32(p[4:8]))) / 65536 //nolint:gosec // a signed Fixed
}

// CapHeight gives the cap height of OS/2 (version 2 and later) in font units, or the ascent (OpenType 1.9.1).
func (f *Font) CapHeight() int {
	o := f.tables["OS/2"]
	if len(o) >= 90 && binary.BigEndian.Uint16(o) >= 2 {
		return int(int16(binary.BigEndian.Uint16(o[88:90]))) //nolint:gosec // a signed FWORD
	}
	return f.ascent
}

// Monospaced reports post's isFixedPitch (OpenType 1.9.1).
func (f *Font) Monospaced() bool {
	return binary.BigEndian.Uint32(pad(f.tables["post"], 32)[12:16]) != 0
}

// TrueType reports whether the outlines are TrueType (OpenType 1.9.1, glyf table).
func (f *Font) TrueType() bool { return f.glyf }

func pad(b []byte, n int) []byte {
	if len(b) >= n {
		return b
	}
	return append(append([]byte(nil), b...), make([]byte, n-len(b))...)
}

// tableDirectory reads the table records of an sfnt file (OpenType 1.9.1, "Table directory"): tag, offset and
// length, each table checked to lie inside the data.
func tableDirectory(data []byte) (map[string][]byte, error) {
	if len(data) < 12 {
		return nil, ErrNotFont
	}
	switch v := binary.BigEndian.Uint32(data); v {
	case 0x00010000, 0x74727565, 0x4F54544F: // 1.0, 'true', 'OTTO' (OpenType 1.9.1, sfntVersion)
	default:
		return nil, fmt.Errorf("%w: sfnt version %#x", ErrNotFont, v)
	}
	n := int(binary.BigEndian.Uint16(data[4:6]))
	if len(data) < 12+16*n {
		return nil, fmt.Errorf("%w: table directory cut short", ErrNotFont)
	}
	out := make(map[string][]byte, n)
	for i := range n {
		rec := data[12+16*i:]
		off, length := uint64(binary.BigEndian.Uint32(rec[8:12])), uint64(binary.BigEndian.Uint32(rec[12:16]))
		if off+length > uint64(len(data)) {
			return nil, fmt.Errorf("%w: table %q outside the file", ErrNotFont, rec[:4])
		}
		out[string(rec[:4])] = data[off : off+length]
	}
	return out, nil
}

// readCmap reads the Unicode subtable of a cmap table (OpenType 1.9.1, cmap): format 12 for the full repertoire
// (platform 3 encoding 10, or platform 0 encodings 4 and 6), else format 4 (platform 3 encoding 1, or platform 0),
// into sorted ranges; none when the table has neither.
func readCmap(t []byte) ([]cmapRange, error) {
	if len(t) < 4 {
		return nil, fmt.Errorf("%w: cmap cut short", ErrNotFont)
	}
	n := int(binary.BigEndian.Uint16(t[2:4]))
	best, bestRank := -1, 0
	for i := range n {
		r := t[4+8*i:]
		if len(r) < 8 {
			break
		}
		platform, enc := binary.BigEndian.Uint16(r[0:2]), binary.BigEndian.Uint16(r[2:4])
		off := int(binary.BigEndian.Uint32(r[4:8]))
		if off+2 > len(t) {
			continue
		}
		format := binary.BigEndian.Uint16(t[off:])
		rank := 0
		switch {
		case format == 12 && (platform == 3 && enc == 10 || platform == 0 && (enc == 4 || enc == 6)):
			rank = 2
		case format == 4 && (platform == 3 && enc == 1 || platform == 0):
			rank = 1
		}
		if rank > bestRank {
			best, bestRank = off, rank
		}
	}
	if best < 0 {
		// A font without a Unicode subtable of format 4 or 12 maps no character here: it is shaped when asked for
		// (the engine reads its cmap itself) but never taken for a fallback. (OpenType 1.9.1, cmap)
		return nil, nil
	}
	s := t[best:]
	var out []cmapRange
	if bestRank == 2 {
		if len(s) < 16 {
			return nil, fmt.Errorf("%w: cmap format 12 cut short", ErrNotFont)
		}
		groups := int(binary.BigEndian.Uint32(s[12:16]))
		for i := range groups {
			g := s[16+12*i:]
			if len(g) < 12 {
				return nil, fmt.Errorf("%w: cmap format 12 cut short", ErrNotFont)
			}
			first, last, glyph := binary.BigEndian.Uint32(g), binary.BigEndian.Uint32(g[4:]), binary.BigEndian.Uint32(g[8:])
			if first > last || last > 0x10FFFF {
				continue
			}
			out = append(out, cmapRange{first: rune(first), last: rune(last), delta: int32(glyph) - int32(first), glyph: -1}) //nolint:gosec // code points and glyph indices fit
		}
	} else {
		if len(s) < 14 {
			return nil, fmt.Errorf("%w: cmap format 4 cut short", ErrNotFont)
		}
		segs := int(binary.BigEndian.Uint16(s[6:8])) / 2
		if len(s) < 16+8*segs {
			return nil, fmt.Errorf("%w: cmap format 4 cut short", ErrNotFont)
		}
		ends, starts := s[14:], s[16+2*segs:]
		deltas, ranges := s[16+4*segs:], s[16+6*segs:]
		for i := range segs {
			end, start := rune(binary.BigEndian.Uint16(ends[2*i:])), rune(binary.BigEndian.Uint16(starts[2*i:]))
			delta, ro := int32(int16(binary.BigEndian.Uint16(deltas[2*i:]))), int(binary.BigEndian.Uint16(ranges[2*i:])) //nolint:gosec // idDelta is signed
			if start > end || start == 0xFFFF {
				continue
			}
			if ro == 0 {
				out = append(out, cmapRange{first: start, last: end, delta: delta, glyph: -1})
				continue
			}
			// idRangeOffset counts from its own place in the array to the glyph indices of the segment. (OpenType 1.9.1, cmap format 4)
			for c := start; c <= end; c++ {
				at := 16 + 6*segs + 2*i + ro + 2*int(c-start)
				if at+2 > len(s) {
					break
				}
				g := int32(binary.BigEndian.Uint16(s[at:]))
				if g != 0 {
					g = (g + delta) & 0xFFFF
				}
				out = append(out, cmapRange{first: c, last: c, glyph: g})
			}
		}
	}
	slices.SortFunc(out, func(a, b cmapRange) int { return int(a.first - b.first) })
	return out, nil
}

// readNames reads the name table's strings by name ID (OpenType 1.9.1, name): Windows Unicode records (UTF-16BE)
// in English first, else Macintosh Roman ones.
func readNames(t []byte) map[uint16]string {
	out := map[uint16]string{}
	if len(t) < 6 {
		return out
	}
	count, strOff := int(binary.BigEndian.Uint16(t[2:4])), int(binary.BigEndian.Uint16(t[4:6]))
	rank := map[uint16]int{}
	for i := range count {
		r := t[6+12*i:]
		if len(r) < 12 {
			break
		}
		platform, lang, id := binary.BigEndian.Uint16(r[0:2]), binary.BigEndian.Uint16(r[4:6]), binary.BigEndian.Uint16(r[6:8])
		length, off := int(binary.BigEndian.Uint16(r[8:10])), int(binary.BigEndian.Uint16(r[10:12]))
		if strOff+off+length > len(t) {
			continue
		}
		s := t[strOff+off : strOff+off+length]
		var v string
		k := 0
		switch platform {
		case 3, 0:
			u := make([]uint16, len(s)/2)
			for j := range u {
				u[j] = binary.BigEndian.Uint16(s[2*j:])
			}
			v = string(utf16.Decode(u))
			k = 2
			if platform == 3 && lang == 0x0409 { // English (United States), OpenType 1.9.1 name, Windows language IDs
				k = 3
			}
		case 1:
			v, k = string(s), 1
		}
		if k > rank[id] && v != "" {
			out[id], rank[id] = v, k
		}
	}
	return out
}

// postScriptName keeps the printable ASCII of a name but the delimiters PDF names cannot hold (ISO 32000-1
// 7.3.5, 9.6.2).
func postScriptName(s string) string {
	var b strings.Builder
	for _, c := range s {
		if c > 32 && c < 127 && !strings.ContainsRune("/[](){}<>%", c) {
			b.WriteRune(c)
		}
	}
	return b.String()
}
