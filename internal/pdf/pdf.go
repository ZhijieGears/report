// Package pdf writes PDF files as a stream (ISO 32000-1:2008): every page goes out when it is finished, so memory
// stays bounded however many pages there are. Fonts are written at the end as subsets of the glyphs used; content
// that is known only later (the page count, a group's total in its header) is a form XObject a page draws now and
// the end of the file defines. The same calls give the same bytes: no dates, the file ID a hash of the content.
package pdf

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"crypto/sha256"
	"fmt"
	"hash"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/ZhijieGears/report/typeset"
)

// Ref is an indirect object number. (ISO 32000-1 7.3.10)
type Ref int

func (r Ref) String() string { return strconv.Itoa(int(r)) + " 0 R" }

type Doc struct {
	out     *bufio.Writer
	sum     hash.Hash
	n       int64
	offsets []int64
	err     error

	pages     Ref
	kids      []Ref
	fonts     map[*typeset.Font]*font
	fontList  []*font
	images    map[[32]byte]*Image
	undefined int
	producer  string
	// z compresses every stream, reset for each: a new compressor allocates and clears about a megabyte of
	// tables, a tenth of a long report's time (CPU profile of TestBoundedMemory). Its level is zlib's default: on
	// TestBoundedMemory's 2539 pages 13% faster than the best compression for a PDF 1.2% larger (3.65 s against
	// 4.16 s, 3736916 bytes against 3693543, three alternating runs each).
	z    *zlib.Writer
	zbuf bytes.Buffer
	// screen is the optional content group of what is shown and never printed (ScreenOnly), 0 until asked for. (ISO 32000-1 8.11.2)
	screen Ref
}

// New starts a document on w; producer goes into the document information dictionary (ISO 32000-1 14.3.3).
func New(w io.Writer, producer string) *Doc {
	d := &Doc{out: bufio.NewWriterSize(w, 64<<10), sum: sha256.New(), fonts: map[*typeset.Font]*font{}, images: map[[32]byte]*Image{}, producer: producer}
	// ISO 32000-1 7.5.2: a comment of four bytes above 127 after the header marks the file as binary.
	d.write("%PDF-1.7\n%\xe2\xe3\xcf\xd3\n")
	d.pages = d.Reserve()
	return d
}

func (d *Doc) write(s string) {
	if d.err != nil {
		return
	}
	_, d.err = d.out.WriteString(s)
	d.sum.Write([]byte(s))
	d.n += int64(len(s))
}

func (d *Doc) writeBytes(b []byte) {
	if d.err != nil {
		return
	}
	_, d.err = d.out.Write(b)
	d.sum.Write(b)
	d.n += int64(len(b))
}

func (d *Doc) Reserve() Ref {
	d.offsets = append(d.offsets, -1)
	return Ref(len(d.offsets))
}

func (d *Doc) begin(r Ref) {
	d.offsets[r-1] = d.n
	d.write(strconv.Itoa(int(r)) + " 0 obj\n")
}

// Object writes an indirect object. (ISO 32000-1 7.3.10)
func (d *Doc) Object(r Ref, body string) {
	d.begin(r)
	d.write(body)
	d.write("\nendobj\n")
}

// Stream writes a stream object, Flate-compressed (ISO 32000-1 7.4.4) when compress is true; dict holds the
// entries other than Length and Filter.
func (d *Doc) Stream(r Ref, dict string, data []byte, compress bool) {
	if compress {
		d.zbuf.Reset()
		if d.z == nil {
			d.z, _ = zlib.NewWriterLevel(&d.zbuf, zlib.DefaultCompression)
		} else {
			d.z.Reset(&d.zbuf)
		}
		_, _ = d.z.Write(data)
		_ = d.z.Close()
		data = d.zbuf.Bytes()
		dict += "/Filter/FlateDecode"
	}
	d.begin(r)
	d.write("<<" + dict + "/Length " + strconv.Itoa(len(data)) + ">>\nstream\n")
	d.writeBytes(data)
	d.write("\nendstream\nendobj\n")
}

// Num writes a number with at most three decimals, as PDF real numbers are written (ISO 32000-1 7.3.3).
func Num(v float64) string {
	s := strconv.FormatFloat(v, 'f', 3, 64)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	if s == "-0" || s == "" {
		return "0"
	}
	return s
}

// Close writes the fonts, the forms not yet defined, the page tree, the catalog, the cross-reference table and the
// trailer (ISO 32000-1 7.5.4, 7.5.5), and flushes. Forms must have been given their content.
func (d *Doc) Close() error {
	if d.undefined > 0 {
		return fmt.Errorf("pdf: %d forms have no content", d.undefined)
	}
	for _, f := range d.fontList {
		if err := d.writeFont(f); err != nil {
			return err
		}
	}
	kids := make([]string, len(d.kids))
	for i, k := range d.kids {
		kids[i] = k.String()
	}
	d.Object(d.pages, "<</Type/Pages/Kids["+strings.Join(kids, " ")+"]/Count "+strconv.Itoa(len(d.kids))+">>")
	catalog, info := d.Reserve(), d.Reserve()
	oc := ""
	if d.screen != 0 {
		// The usage dictionary says what the group is for; the usage application dictionaries of the default
		// configuration make viewers apply it when printing and viewing (ISO 32000-1 8.11.4.4, 8.11.4.5).
		g := d.screen.String()
		d.Object(d.screen, "<</Type/OCG/Name"+textString("Preview")+"/Usage<</Print<</PrintState/OFF>>/View<</ViewState/ON>>>>>>")
		oc = "/OCProperties<</OCGs[" + g + "]/D<</Order[" + g + "]/ON[" + g + "]/AS[<</Event/Print/OCGs[" + g + "]/Category[/Print]>><</Event/View/OCGs[" + g + "]/Category[/View]>>]>>>>"
	}
	d.Object(catalog, "<</Type/Catalog/Pages "+d.pages.String()+oc+">>")
	d.Object(info, "<</Producer"+textString(d.producer)+">>")
	xref := d.n
	d.write("xref\n0 " + strconv.Itoa(len(d.offsets)+1) + "\n0000000000 65535 f \n")
	for _, o := range d.offsets {
		if o < 0 {
			return fmt.Errorf("pdf: an object was reserved and never written")
		}
		d.write(fmt.Sprintf("%010d 00000 n \n", o))
	}
	// ISO 32000-1 14.4: the file identifier; here the hash of everything before the trailer, so the same content has
	// the same identifier.
	id := fmt.Sprintf("%X", d.sum.Sum(nil)[:16])
	d.write("trailer\n<</Size " + strconv.Itoa(len(d.offsets)+1) + "/Root " + catalog.String() + "/Info " + info.String() +
		"/ID[<" + id + "><" + id + ">]>>\nstartxref\n" + strconv.FormatInt(xref, 10) + "\n%%EOF\n")
	if d.err != nil {
		return d.err
	}
	return d.out.Flush()
}

func (d *Doc) Err() error { return d.err }

func (d *Doc) Pages() int { return len(d.kids) }

// textString writes a text string (ISO 32000-1 7.9.2.2): PDFDocEncoding's ASCII part as a literal string, anything
// else as UTF-16BE with a byte order mark.
func textString(s string) string {
	ascii := true
	for _, r := range s {
		if r < 32 || r > 126 {
			ascii = false
		}
	}
	if ascii {
		r := strings.NewReplacer(`\`, `\\`, `(`, `\(`, `)`, `\)`)
		return "(" + r.Replace(s) + ")"
	}
	var b strings.Builder
	b.WriteString("<FEFF")
	for _, u := range utf16(s) {
		fmt.Fprintf(&b, "%04X", u)
	}
	b.WriteString(">")
	return b.String()
}

func utf16(s string) []uint16 {
	var out []uint16
	for _, r := range s {
		if r >= 0x10000 {
			r -= 0x10000
			out = append(out, uint16(0xD800+(r>>10)), uint16(0xDC00+(r&0x3FF))) //nolint:gosec // surrogates fit 16 bits
		} else {
			out = append(out, uint16(r)) //nolint:gosec // a BMP code point
		}
	}
	return out
}

// Content is a content stream being built (ISO 32000-1 8, 9): a page's or a form's, with the resources it uses.
type Content struct {
	d      *Doc
	buf    bytes.Buffer
	fonts  map[*font]bool
	xobj   map[Ref]string
	fill   string
	stroke string
	// props is true when the content names the optional content group of ScreenOnly. (ISO 32000-1 14.6.2, Properties)
	props bool
}

func (d *Doc) newContent() *Content {
	return &Content{d: d, fonts: map[*font]bool{}, xobj: map[Ref]string{}}
}

func (c *Content) op(s string) { c.buf.WriteString(s); c.buf.WriteByte('\n') }

// Color is an RGB colour with components from 0 to 255. (ISO 32000-1 8.6.4.3, DeviceRGB)
type Color [3]uint8

func (k Color) pdf() string {
	return Num(float64(k[0])/255) + " " + Num(float64(k[1])/255) + " " + Num(float64(k[2])/255)
}

func (c *Content) setFill(k Color) {
	if s := k.pdf() + " rg"; s != c.fill {
		c.op(s)
		c.fill = s
	}
}

func (c *Content) setStroke(k Color, width float64) {
	if s := k.pdf() + " RG " + Num(width) + " w"; s != c.stroke {
		c.op(s)
		c.stroke = s
	}
}

// Rect fills a rectangle (PDF coordinates: origin bottom left, y up, points). (ISO 32000-1 8.3.2.3, default user space)
func (c *Content) Rect(x, y, w, h float64, k Color) {
	c.setFill(k)
	c.op(Num(x) + " " + Num(y) + " " + Num(w) + " " + Num(h) + " re f")
}

// StrokeRect draws a rectangle's outline; Line a straight line. (ISO 32000-1 8.5.3)
func (c *Content) StrokeRect(x, y, w, h, width float64, k Color) {
	c.setStroke(k, width)
	c.op(Num(x) + " " + Num(y) + " " + Num(w) + " " + Num(h) + " re S")
}

func (c *Content) Line(x1, y1, x2, y2, width float64, k Color) {
	c.setStroke(k, width)
	c.op(Num(x1) + " " + Num(y1) + " m " + Num(x2) + " " + Num(y2) + " l S")
}

// Clip intersects the clipping path with a rectangle until the matching Restore; Save and Restore bracket it. (ISO 32000-1 8.5.4)
func (c *Content) Save()    { c.op("q"); c.fill, c.stroke = "", "" }
func (c *Content) Restore() { c.op("Q"); c.fill, c.stroke = "", "" }
func (c *Content) Clip(x, y, w, h float64) {
	c.op(Num(x) + " " + Num(y) + " " + Num(w) + " " + Num(h) + " re W n")
}

// Text draws a line of glyphs with its pen starting at x on the baseline y, at size points. Glyphs are shown with
// TJ (ISO 32000-1 9.4.3), each advance adjusted to the shaped one; a glyph with an offset gets its own text matrix.
func (c *Content) Text(line typeset.Line, x, y, size float64, k Color) {
	if len(line.Glyphs) == 0 {
		return
	}
	c.setFill(k)
	if !line.Plain {
		// ISO 32000-1 14.9.4: the line's text in logical order replaces what its glyphs map to, for right-to-left
		// runs and clusters of several glyphs, whose glyph-by-glyph text would read wrongly.
		c.op("/Span<</ActualText" + textString(line.Text) + ">>BDC")
		defer c.op("EMC")
	}
	c.op("BT")
	var cur *font
	pen := x
	open := false
	var tj strings.Builder
	flush := func() {
		if open {
			tj.WriteString("]TJ")
			c.op(tj.String())
			tj.Reset()
			open = false
		}
	}
	for _, g := range line.Glyphs {
		f := c.d.font(g.Font)
		f.use(g)
		c.fonts[f] = true
		if f != cur {
			flush()
			c.op("/" + f.name + " " + Num(size) + " Tf")
			cur = f
		}
		if g.X != 0 || g.Y != 0 || !open {
			flush()
			c.op("1 0 0 1 " + Num(float64(pen+g.X)) + " " + Num(float64(y+g.Y)) + " Tm")
			tj.WriteString("[")
			open = true
		}
		fmt.Fprintf(&tj, "<%04X>", g.ID)
		w0 := float64(f.width(g.ID))
		if adj := w0 - float64(g.Advance*1000/size); adj > 0.0005 || adj < -0.0005 {
			tj.WriteString(Num(adj))
		}
		if g.X != 0 || g.Y != 0 {
			flush()
		}
		pen += g.Advance
	}
	flush()
	c.op("ET")
}

// ScreenOnly marks what is drawn until EndMarked as shown on screen and not printed: an optional content group
// whose usage is Print OFF and View ON (ISO 32000-1 8.11.2, 8.11.3.2, 8.11.4.4).
func (c *Content) ScreenOnly() {
	if c.d.screen == 0 {
		c.d.screen = c.d.Reserve()
	}
	c.props = true
	c.op("/OC /Preview BDC")
}

// EndMarked ends the marked content ScreenOnly began. (ISO 32000-1 14.6, EMC)
func (c *Content) EndMarked() { c.op("EMC") }

// Draw places a form or image XObject: a form at x, y (its bounding box's origin), an image scaled to w by h. (ISO 32000-1 8.8, Do)
func (c *Content) Draw(x XObject, px, py, w, h float64) {
	name := x.name()
	c.xobj[x.ref()] = name
	if _, ok := x.(*Form); ok {
		c.op("q 1 0 0 1 " + Num(px) + " " + Num(py) + " cm /" + name + " Do Q")
		return
	}
	c.op("q " + Num(w) + " 0 0 " + Num(h) + " " + Num(px) + " " + Num(py) + " cm /" + name + " Do Q")
}

func (c *Content) resources() string {
	var b strings.Builder
	b.WriteString("<<")
	if len(c.fonts) > 0 {
		b.WriteString("/Font<<")
		fs := make([]*font, 0, len(c.fonts))
		for f := range c.fonts {
			fs = append(fs, f)
		}
		slices.SortFunc(fs, func(a, b *font) int { return int(a.ref - b.ref) })
		for _, f := range fs {
			b.WriteString("/" + f.name + " " + f.ref.String())
		}
		b.WriteString(">>")
	}
	if len(c.xobj) > 0 {
		b.WriteString("/XObject<<")
		refs := make([]Ref, 0, len(c.xobj))
		for r := range c.xobj {
			refs = append(refs, r)
		}
		slices.Sort(refs)
		for _, r := range refs {
			b.WriteString("/" + c.xobj[r] + " " + r.String())
		}
		b.WriteString(">>")
	}
	if c.props {
		b.WriteString("/Properties<</Preview " + c.d.screen.String() + ">>")
	}
	b.WriteString(">>")
	return b.String()
}

type Page struct {
	*Content
	w, h float64
}

func (d *Doc) NewPage(w, h float64) *Page { return &Page{Content: d.newContent(), w: w, h: h} }

// Finish writes the page's content stream and page object. (ISO 32000-1 7.7.3.3)
func (p *Page) Finish() {
	d := p.d
	content, page := d.Reserve(), d.Reserve()
	d.Stream(content, "", p.buf.Bytes(), true)
	d.Object(page, "<</Type/Page/Parent "+d.pages.String()+"/MediaBox[0 0 "+Num(p.w)+" "+Num(p.h)+"]/Resources "+p.resources()+"/Contents "+content.String()+">>")
	d.kids = append(d.kids, page)
}

type XObject interface {
	ref() Ref
	name() string
}

// Form is a form XObject (ISO 32000-1 8.10) pages draw before its content is known; Define gives the content.
type Form struct {
	*Content
	r    Ref
	w, h float64
	done bool
}

func (f *Form) ref() Ref      { return f.r }
func (f *Form) name() string  { return "X" + strconv.Itoa(int(f.r)) }
func (i *Image) ref() Ref     { return i.r }
func (i *Image) name() string { return "I" + strconv.Itoa(int(i.r)) }

func (d *Doc) NewForm(w, h float64) *Form {
	d.undefined++
	return &Form{Content: d.newContent(), r: d.Reserve(), w: w, h: h}
}

func (f *Form) Define() {
	f.d.Stream(f.r, "/Type/XObject/Subtype/Form/BBox[0 0 "+Num(f.w)+" "+Num(f.h)+"]/Resources "+f.resources(), f.buf.Bytes(), true)
	if !f.done {
		f.d.undefined--
	}
	f.done = true
	f.buf = bytes.Buffer{}
}
