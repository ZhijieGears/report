package pdf

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/ZhijieGears/report/typeset"
)

// font is a font used in the document: a Type 0 font over a CIDFontType2 whose CIDs are the glyph indices
// (Identity-H encoding, CIDToGIDMap Identity; ISO 32000-1 9.7.4, 9.7.5), written at the end as a subset of the
// glyphs used with a ToUnicode CMap from the text each glyph showed (ISO 32000-1 9.10.3).
type font struct {
	f      *typeset.Font
	ref    Ref
	name   string
	used   map[typeset.GID]bool
	text   map[typeset.GID]string
	widths map[typeset.GID]int
}

func (d *Doc) font(f *typeset.Font) *font {
	if x, ok := d.fonts[f]; ok {
		return x
	}
	x := &font{f: f, ref: d.Reserve(), used: map[typeset.GID]bool{}, text: map[typeset.GID]string{}, widths: map[typeset.GID]int{}}
	x.name = "F" + strconv.Itoa(len(d.fontList)+1)
	d.fonts[f] = x
	d.fontList = append(d.fontList, x)
	return x
}

// width is a glyph's advance in thousandths of an em, as the font's W array gives it (ISO 32000-1 9.7.4.3).
func (x *font) width(g typeset.GID) int {
	if w, ok := x.widths[g]; ok {
		return w
	}
	w := int(math.Round(float64(x.f.Advance(g)) * 1000 / float64(x.f.Upem())))
	x.widths[g] = w
	return w
}

// use records a glyph and the first text shown with it. (ISO 32000-1 9.10.3: a glyph maps to one text)
func (x *font) use(g typeset.Glyph) {
	x.used[g.ID] = true
	if _, ok := x.text[g.ID]; !ok && g.Text != "" {
		x.text[g.ID] = g.Text
	}
}

func (d *Doc) writeFont(x *font) error {
	glyphs := make([]typeset.GID, 0, len(x.used))
	for g := range x.used {
		glyphs = append(glyphs, g)
	}
	slices.Sort(glyphs)
	program, err := typeset.Subset(x.f, glyphs)
	if err != nil {
		return fmt.Errorf("pdf: font %s: %w", x.f.PostScript, err)
	}
	// ISO 32000-1 9.6.4: a subset's name starts with a tag of six capital letters; here from the glyphs kept, so the
	// same text gives the same name.
	h := sha256.New()
	for _, g := range glyphs {
		h.Write(binary.BigEndian.AppendUint16(nil, g))
	}
	sum := h.Sum(nil)
	tag := make([]byte, 6)
	for i := range tag {
		tag[i] = 'A' + sum[i]%26
	}
	base := string(tag) + "+" + x.f.PostScript
	file, desc, cid, toUni := d.Reserve(), d.Reserve(), d.Reserve(), d.Reserve()
	d.Stream(file, "/Length1 "+strconv.Itoa(len(program)), program, true)
	upem := float64(x.f.Upem())
	scale := func(v int) string { return strconv.Itoa(int(math.Round(float64(v) * 1000 / upem))) }
	bb := x.f.BBox()
	asc, dsc, _ := x.f.Metrics()
	flags := 4 // symbolic: the glyphs are not in the standard Latin set (ISO 32000-1 9.8.2)
	if x.f.Monospaced() {
		flags |= 1
	}
	if x.f.Italic {
		flags |= 64
	}
	d.Object(desc, "<</Type/FontDescriptor/FontName/"+base+"/Flags "+strconv.Itoa(flags)+
		"/FontBBox["+scale(bb[0])+" "+scale(bb[1])+" "+scale(bb[2])+" "+scale(bb[3])+"]/ItalicAngle "+Num(x.f.ItalicAngle())+
		"/Ascent "+scale(asc)+"/Descent "+scale(-dsc)+"/CapHeight "+scale(x.f.CapHeight())+"/StemV 80/FontFile2 "+file.String()+">>")
	var w strings.Builder
	for i := 0; i < len(glyphs); {
		j := i
		var ws []string
		for j < len(glyphs) && glyphs[j] == glyphs[i]+typeset.GID(j-i) {
			ws = append(ws, strconv.Itoa(x.width(glyphs[j])))
			j++
		}
		w.WriteString(strconv.Itoa(int(glyphs[i])) + "[" + strings.Join(ws, " ") + "]")
		i = j
	}
	d.Object(cid, "<</Type/Font/Subtype/CIDFontType2/BaseFont/"+base+"/CIDSystemInfo<</Registry(Adobe)/Ordering(Identity)/Supplement 0>>"+
		"/FontDescriptor "+desc.String()+"/DW 0/W["+w.String()+"]/CIDToGIDMap/Identity>>")
	d.Stream(toUni, "", toUnicode(glyphs, x.text), true)
	d.Object(x.ref, "<</Type/Font/Subtype/Type0/BaseFont/"+base+"/Encoding/Identity-H/DescendantFonts["+cid.String()+"]/ToUnicode "+toUni.String()+">>")
	return nil
}

// toUnicode writes a ToUnicode CMap (ISO 32000-1 9.10.3; Adobe Technical Note #5411) mapping each glyph with text
// to that text in UTF-16BE, at most 100 entries per bfchar block.
func toUnicode(glyphs []typeset.GID, text map[typeset.GID]string) []byte {
	var b strings.Builder
	b.WriteString("/CIDInit/ProcSet findresource begin\n12 dict begin\nbegincmap\n/CIDSystemInfo<</Registry(Adobe)/Ordering(UCS)/Supplement 0>>def\n" +
		"/CMapName/Adobe-Identity-UCS def\n/CMapType 2 def\n1 begincodespacerange\n<0000><FFFF>\nendcodespacerange\n")
	var entries []string
	for _, g := range glyphs {
		t, ok := text[g]
		if !ok {
			continue
		}
		var u strings.Builder
		for _, c := range utf16(t) {
			fmt.Fprintf(&u, "%04X", c)
		}
		entries = append(entries, fmt.Sprintf("<%04X><%s>", g, u.String()))
	}
	for chunk := range slices.Chunk(entries, 100) {
		b.WriteString(strconv.Itoa(len(chunk)) + " beginbfchar\n" + strings.Join(chunk, "\n") + "\nendbfchar\n")
	}
	b.WriteString("endcmap\nCMapName currentdict/CMap defineresource pop\nend\nend\n")
	return []byte(b.String())
}
