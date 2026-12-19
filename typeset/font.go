// Package typeset lays out text for print: it reads TrueType and OpenType fonts, picks a font for every character
// from an ordered collection, shapes runs with HarfBuzz's algorithm (go-text/typesetting v0.3.5, a port of
// HarfBuzz to Go), resolves bidirectional text (UAX #9), breaks paragraphs into lines (UAX #14, UAX #29 for
// breaks inside a word that does not fit) and cuts subsets of TrueType fonts to embed. It knows nothing of
// reports or PDF: positions are in points, glyphs carry the text they show.
package typeset

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"

	"github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
)

type GID = uint16

// Font is one face of a font file. It is safe for concurrent use; the caches the shaper needs are per Shaper. (OpenType 1.9.1, "Font file")
type Font struct {
	// Family is the typographic family name (OpenType name IDs 16, else 1); Bold and Italic its style. (OpenType 1.9.1, name table)
	Family       string
	Bold, Italic bool
	// PostScript is the PostScript name (name ID 6), the name a PDF gives the embedded font. (ISO 32000-1 9.6.2)
	PostScript string

	font   *font.Font
	data   []byte
	tables map[string][]byte
	upem   int
	// ascent and descent (positive below the baseline) and the line gap, in font units: the typographic metrics
	// of OS/2 when USE_TYPO_METRICS is set, else those of hhea (OpenType 1.9.1, OS/2 fsSelection bit 7).
	ascent, descent, gap int
	glyphs               int
	glyf                 bool
}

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
	ld, err := ot.NewLoader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrNotFont, err)
	}
	f, err := font.NewFont(ld)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrNotFont, err)
	}
	if f.Upem() == 0 {
		return nil, fmt.Errorf("%w: unitsPerEm is 0", ErrNotFont)
	}
	desc := f.Describe()
	out := &Font{
		Family: desc.Family, Bold: desc.Aspect.Weight >= font.WeightBold, Italic: desc.Aspect.Style == font.StyleItalic,
		font: f, data: data, tables: tables, upem: int(f.Upem()),
		glyphs: int(binary.BigEndian.Uint16(pad(tables["maxp"], 6)[4:6])),
	}
	_, out.glyf = tables["glyf"]
	out.PostScript = postScriptName(tables["name"])
	if out.PostScript == "" {
		out.PostScript = strings.ReplaceAll(out.Family, " ", "")
	}
	ext, ok := font.NewFace(f).FontHExtents()
	if !ok {
		return nil, fmt.Errorf("%w: no horizontal metrics", ErrNotFont)
	}
	out.ascent, out.descent, out.gap = int(ext.Ascender), -int(ext.Descender), int(ext.LineGap)
	if out.ascent+out.descent <= 0 {
		out.ascent, out.descent = out.upem*4/5, out.upem/5
	}
	return out, nil
}

func (f *Font) Upem() int   { return f.upem }
func (f *Font) Glyphs() int { return f.glyphs }

// Metrics gives the ascent, descent (positive below the baseline) and line gap in font units. (OpenType 1.9.1, hhea and OS/2)
func (f *Font) Metrics() (ascent, descent, gap int) { return f.ascent, f.descent, f.gap }

// Has reports whether the font maps the character to a glyph (its cmap table). (OpenType 1.9.1, cmap table)
func (f *Font) Has(r rune) bool {
	_, ok := f.font.NominalGlyph(r)
	return ok
}

// Glyph gives the glyph the cmap table maps the character to. (OpenType 1.9.1)
func (f *Font) Glyph(r rune) (GID, bool) {
	g, ok := f.font.NominalGlyph(r)
	return GID(g), ok //nolint:gosec // glyph indices of a font fit 16 bits (OpenType 1.9.1, maxp numGlyphs)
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

// GlyphName gives a glyph's name from the post table, or "" when the font has none. (OpenType 1.9.1)
func (f *Font) GlyphName(g GID) string { return f.font.GlyphName(font.GID(g)) }

// BBox gives the font's bounding box from the head table (xMin, yMin, xMax, yMax) in font units.
func (f *Font) BBox() [4]int {
	h := pad(f.tables["head"], 54)
	s := func(o int) int { return int(int16(binary.BigEndian.Uint16(h[o:]))) } //nolint:gosec // a signed FWORD
	return [4]int{s(36), s(38), s(40), s(42)}
}

// ItalicAngle gives the italic angle of the post table in degrees; CapHeight the cap height of OS/2 (version 2 and
// later) in font units, or the ascent; Monospaced whether post says so. (OpenType 1.9.1)
func (f *Font) ItalicAngle() float64 {
	p := pad(f.tables["post"], 32)
	return float64(int32(binary.BigEndian.Uint32(p[4:8]))) / 65536 //nolint:gosec // a signed Fixed
}

func (f *Font) CapHeight() int {
	o := f.tables["OS/2"]
	if len(o) >= 90 && binary.BigEndian.Uint16(o) >= 2 {
		return int(int16(binary.BigEndian.Uint16(o[88:90]))) //nolint:gosec // a signed FWORD
	}
	return f.ascent
}

func (f *Font) Monospaced() bool {
	return binary.BigEndian.Uint32(pad(f.tables["post"], 32)[12:16]) != 0
}

// TrueType reports whether the outlines are TrueType (glyf), the ones Subset cuts. (OpenType 1.9.1, glyf table)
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

// postScriptName reads name ID 6 (OpenType 1.9.1, name table): the Windows Unicode record (UTF-16BE), else the
// Macintosh Roman one. Characters outside printable ASCII are dropped, as PDF base font names are ASCII (ISO
// 32000-1 9.6.2).
func postScriptName(t []byte) string {
	if len(t) < 6 {
		return ""
	}
	count, strOff := int(binary.BigEndian.Uint16(t[2:4])), int(binary.BigEndian.Uint16(t[4:6]))
	var mac string
	for i := range count {
		r := t[6+12*i:]
		if len(r) < 12 {
			break
		}
		platform, id := binary.BigEndian.Uint16(r[0:2]), binary.BigEndian.Uint16(r[6:8])
		length, off := int(binary.BigEndian.Uint16(r[8:10])), int(binary.BigEndian.Uint16(r[10:12]))
		if id != 6 || strOff+off+length > len(t) {
			continue
		}
		s := t[strOff+off : strOff+off+length]
		switch platform {
		case 3, 0:
			var b strings.Builder
			for j := 0; j+1 < len(s); j += 2 {
				if c := binary.BigEndian.Uint16(s[j:]); c > 32 && c < 127 && c != '/' && c != '[' && c != ']' && c != '(' && c != ')' && c != '<' && c != '>' && c != '{' && c != '}' && c != '%' {
					b.WriteByte(byte(c))
				}
			}
			if b.Len() > 0 {
				return b.String()
			}
		case 1:
			mac = string(s)
		}
	}
	return mac
}
