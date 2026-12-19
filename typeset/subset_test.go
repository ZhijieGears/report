package typeset

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

// TestSubsetKeepsIndicesAndComponents cuts a subset of one composite glyph of a TrueType font: the subset parses as
// a font with the same number of glyphs and advances; the glyph, its components and .notdef keep their outlines
// byte for byte (OpenType 1.9.1 glyf, padded to 4 bytes); every other glyph is empty; the file's checksum is
// 0xB1B0AFBA (OpenType 1.9.1 head, checksumAdjustment).
func TestSubsetKeepsIndicesAndComponents(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata", "harfbuzz", "text-rendering-tests", "fonts", "NotoSerifKannada-Regular.ttf"))
	if err != nil {
		t.Fatal(err)
	}
	f, err := ParseFont(b)
	if err != nil {
		t.Fatal(err)
	}
	loca, err := f.loca()
	if err != nil {
		t.Fatal(err)
	}
	glyf := f.tables["glyf"]
	composite := GID(0)
	for g := 1; g < f.glyphs; g++ {
		if len(components(glyf[loca[g]:loca[g+1]])) > 0 {
			composite = GID(g)
			break
		}
	}
	if composite == 0 {
		t.Fatal("no composite glyph in the font")
	}
	keep := map[GID]bool{0: true, composite: true}
	for _, c := range components(glyf[loca[composite]:loca[composite+1]]) {
		keep[c] = true
	}
	sub, err := Subset(f, []GID{composite})
	if err != nil {
		t.Fatal(err)
	}
	if checksum(sub) != 0xB1B0AFBA {
		t.Errorf("file checksum %#x", checksum(sub))
	}
	// The subset has no cmap (a PDF maps glyph indices itself), so it is read table by table.
	tables, err := tableDirectory(sub)
	if err != nil {
		t.Fatal(err)
	}
	s := &Font{tables: tables, glyphs: int(binary.BigEndian.Uint16(tables["maxp"][4:6]))}
	if s.glyphs != f.glyphs {
		t.Fatalf("%d glyphs, the font has %d", s.glyphs, f.glyphs)
	}
	sl, err := s.loca()
	if err != nil {
		t.Fatal(err)
	}
	for g := range f.glyphs {
		got := s.tables["glyf"][sl[g]:sl[g+1]]
		want := glyf[loca[g]:loca[g+1]]
		if !keep[GID(g)] {
			if len(got) != 0 {
				t.Errorf("glyph %d kept", g)
			}
			continue
		}
		if len(got) < len(want) || !bytes.Equal(got[:len(want)], want) || len(got)%4 != 0 {
			t.Errorf("glyph %d: %d bytes, want %d", g, len(got), len(want))
		}
		if s.Advance(GID(g)) != f.Advance(GID(g)) {
			t.Errorf("glyph %d advance %d, want %d", g, s.Advance(GID(g)), f.Advance(GID(g)))
		}
	}
	if binary.BigEndian.Uint16(s.tables["head"][50:52]) != 1 {
		t.Error("loca is not in the long format")
	}
}

// A font with CFF outlines is refused.
func TestSubsetRefusesCFF(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata", "harfbuzz", "text-rendering-tests", "fonts", "TestGSUBOne.otf"))
	if err != nil {
		t.Fatal(err)
	}
	f, err := ParseFont(b)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Subset(f, []GID{1}); err != ErrNotTrueType {
		t.Errorf("got %v", err)
	}
}
