package typeset

import (
	"encoding/binary"
	"errors"
	"slices"
)

var ErrNotTrueType = errors.New("typeset: only TrueType (glyf) outlines can be subset")

// Subset writes a TrueType font with the outlines of the glyphs given, of the composite glyphs' components and of
// glyph 0 (.notdef), every glyph keeping its index: the others are empty (a zero-length loca entry, OpenType 1.9.1
// loca). Content written before the subset is cut can so name glyphs by their indices in the full font, and a PDF
// maps them one to one (ISO 32000-1 9.7.4.2, CIDToGIDMap Identity). The tables are those a PDF viewer reads from an
// embedded TrueType font (ISO 32000-1 9.9: head, hhea, hmtx, loca, glyf, maxp, and cvt, fpgm, prep for hinting),
// with OS/2; loca is in the long format.
func Subset(f *Font, glyphs []GID) ([]byte, error) {
	if !f.glyf {
		return nil, ErrNotTrueType
	}
	loca, err := f.loca()
	if err != nil {
		return nil, err
	}
	glyf := f.tables["glyf"]
	keep := make([]bool, f.glyphs)
	var todo []GID
	add := func(g GID) {
		if int(g) < len(keep) && !keep[g] {
			keep[g] = true
			todo = append(todo, g)
		}
	}
	add(0)
	for _, g := range glyphs {
		add(g)
	}
	for len(todo) > 0 {
		g := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		for _, c := range components(glyf[loca[g]:loca[g+1]]) {
			add(c)
		}
	}
	var newGlyf []byte
	newLoca := make([]byte, 0, 4*(f.glyphs+1))
	for g := range f.glyphs {
		newLoca = binary.BigEndian.AppendUint32(newLoca, uint32(len(newGlyf))) //nolint:gosec // a subset is smaller than the font
		if keep[g] {
			newGlyf = append(newGlyf, glyf[loca[g]:loca[g+1]]...)
			for len(newGlyf)%4 != 0 {
				newGlyf = append(newGlyf, 0)
			}
		}
	}
	newLoca = binary.BigEndian.AppendUint32(newLoca, uint32(len(newGlyf))) //nolint:gosec // as above
	head := slices.Clone(pad(f.tables["head"], 54))
	binary.BigEndian.PutUint32(head[8:12], 0)  // checkSumAdjustment, set below (OpenType 1.9.1, head table)
	binary.BigEndian.PutUint16(head[50:52], 1) // indexToLocFormat: long (OpenType 1.9.1, head table)
	tables := map[string][]byte{"head": head, "hhea": f.tables["hhea"], "hmtx": f.tables["hmtx"], "maxp": f.tables["maxp"], "loca": newLoca, "glyf": newGlyf}
	for _, t := range []string{"cvt ", "fpgm", "prep", "OS/2"} {
		if b, ok := f.tables[t]; ok {
			tables[t] = b
		}
	}
	return writeSfnt(tables), nil
}

// loca reads the glyph offsets (OpenType 1.9.1 loca: short offsets are halved), checked to be in order and inside
// glyf.
func (f *Font) loca() ([]uint32, error) {
	l := f.tables["loca"]
	long := binary.BigEndian.Uint16(pad(f.tables["head"], 54)[50:52]) == 1
	out := make([]uint32, f.glyphs+1)
	glyf := uint32(len(f.tables["glyf"])) //nolint:gosec // tables are smaller than 4 GiB
	for i := range out {
		if long {
			if 4*i+4 > len(l) {
				return nil, errors.New("typeset: loca table cut short")
			}
			out[i] = binary.BigEndian.Uint32(l[4*i:])
		} else {
			if 2*i+2 > len(l) {
				return nil, errors.New("typeset: loca table cut short")
			}
			out[i] = 2 * uint32(binary.BigEndian.Uint16(l[2*i:]))
		}
		if out[i] > glyf || (i > 0 && out[i] < out[i-1]) {
			return nil, errors.New("typeset: loca offsets out of order or past glyf")
		}
	}
	return out, nil
}

// components gives the glyphs a composite glyph is made of (OpenType 1.9.1 glyf, "Composite glyph description":
// flags, glyphIndex, then arguments and a transformation whose sizes the flags give).
func components(g []byte) []GID {
	if len(g) < 10 || int16(binary.BigEndian.Uint16(g)) >= 0 { //nolint:gosec // numberOfContours is signed
		return nil
	}
	var out []GID
	for o := 10; o+4 <= len(g); {
		flags := binary.BigEndian.Uint16(g[o:])
		out = append(out, binary.BigEndian.Uint16(g[o+2:]))
		o += 4
		if flags&0x0001 != 0 { // ARG_1_AND_2_ARE_WORDS (OpenType 1.9.1, glyf table)
			o += 4
		} else {
			o += 2
		}
		switch {
		case flags&0x0008 != 0: // WE_HAVE_A_SCALE (OpenType 1.9.1)
			o += 2
		case flags&0x0040 != 0: // WE_HAVE_AN_X_AND_Y_SCALE (OpenType 1.9.1)
			o += 4
		case flags&0x0080 != 0: // WE_HAVE_A_TWO_BY_TWO (OpenType 1.9.1)
			o += 8
		}
		if flags&0x0020 == 0 { // MORE_COMPONENTS (OpenType 1.9.1)
			break
		}
	}
	return out
}

// writeSfnt writes an sfnt file (OpenType 1.9.1, "Organization of an OpenType font"): the table directory in tag
// order, each table 4-byte aligned with its checksum, and head's checkSumAdjustment making the file's sum
// 0xB1B0AFBA.
func writeSfnt(tables map[string][]byte) []byte {
	tags := make([]string, 0, len(tables))
	for t := range tables {
		tags = append(tags, t)
	}
	slices.Sort(tags)
	n := len(tags)
	entry := 1
	for entry*2 <= n {
		entry *= 2
	}
	sel := 0
	for 1<<(sel+1) <= entry {
		sel++
	}
	out := binary.BigEndian.AppendUint32(nil, 0x00010000)
	out = binary.BigEndian.AppendUint16(out, uint16(n)) //nolint:gosec // a handful of tables
	out = binary.BigEndian.AppendUint16(out, uint16(entry*16))
	out = binary.BigEndian.AppendUint16(out, uint16(sel))
	out = binary.BigEndian.AppendUint16(out, uint16(n*16-entry*16)) //nolint:gosec // as above
	off := 12 + 16*n
	headAt := 0
	var body []byte
	for _, t := range tags {
		b := tables[t]
		if t == "head" {
			headAt = off + len(body)
		}
		out = append(out, t...)
		out = binary.BigEndian.AppendUint32(out, checksum(b))
		out = binary.BigEndian.AppendUint32(out, uint32(off+len(body))) //nolint:gosec // smaller than the font
		out = binary.BigEndian.AppendUint32(out, uint32(len(b)))        //nolint:gosec // as above
		body = append(body, b...)
		for len(body)%4 != 0 {
			body = append(body, 0)
		}
	}
	out = append(out, body...)
	binary.BigEndian.PutUint32(out[headAt+8:], 0xB1B0AFBA-checksum(out))
	return out
}

func checksum(b []byte) uint32 {
	var sum uint32
	for i := 0; i < len(b); i += 4 {
		var w [4]byte
		copy(w[:], b[i:])
		sum += binary.BigEndian.Uint32(w[:])
	}
	return sum
}
