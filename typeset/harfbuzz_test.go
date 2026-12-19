package typeset_test

import (
	"bufio"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	gofont "github.com/go-text/typesetting/font"

	"github.com/ZhijieGears/report/typeset"
)

// TestHarfBuzzSuites runs shaping tests of HarfBuzz's test suite (github.com/harfbuzz/harfbuzz test/shape/data, as
// go-text/typesetting-utils keeps them): the Adobe OpenType test suite (aots, Apache-2.0) in full and those of
// Unicode's text-rendering-tests (Apache-2.0, with Noto fonts under the OFL) that test GSUB, GPOS, kern, cmap and
// Indic and Balinese shaping. Left out: variable fonts (GPOS-5: reports set static fonts) and the files HarfBuzz
// itself disables (DISABLED there: rounding, non-Unicode cmaps). Each line is font;options;characters;expected
// glyphs, as hb-shape writes them: names or indices, absolute positions @x,y when not zero. Selected from go-text/typesetting-utils v0.0.0-20260419141703-4ffe8874dabc (harfbuzz/harfbuzz_reference).
func TestHarfBuzzSuites(t *testing.T) {
	ts := typeset.New(typeset.NewCollection(), engine(t))
	files, _ := filepath.Glob(filepath.Join("testdata", "harfbuzz", "*", "tests", "*.tests"))
	if len(files) == 0 {
		t.Fatal("no test files")
	}
	fonts := map[string]*typeset.Font{}
	names := map[string]*gofont.Font{}
	n := 0
	for _, path := range files {
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		sc := bufio.NewScanner(f)
		line := 0
		for sc.Scan() {
			line++
			l := sc.Text()
			if l == "" || strings.HasPrefix(l, "#") || strings.HasPrefix(l, "@") {
				continue
			}
			parts := strings.Split(l, ";")
			if len(parts) != 4 {
				t.Fatalf("%s:%d: %q", path, line, l)
			}
			fontPath := filepath.Join(filepath.Dir(path), parts[0])
			font, ok := fonts[fontPath]
			if !ok {
				b, err := os.ReadFile(fontPath)
				if err != nil {
					t.Fatal(err)
				}
				if font, err = typeset.ParseFont(b); err != nil {
					t.Fatalf("%s: %v", fontPath, err)
				}
				fonts[fontPath] = font
				face, err := gofont.ParseTTF(bytes.NewReader(b))
				if err != nil {
					t.Fatalf("%s: %v", fontPath, err)
				}
				names[fontPath] = face.Font
			}
			o, withNames, positions := options(parts[1])
			var text []rune
			for _, u := range strings.Split(parts[2], ",") {
				v, err := strconv.ParseUint(strings.TrimPrefix(u, "U+"), 16, 32)
				if err != nil {
					t.Fatalf("%s:%d: %v", path, line, err)
				}
				text = append(text, rune(v))
			}
			glyphs, err := ts.Shape(context.Background(), font, text, o)
			if err != nil {
				t.Fatalf("%s:%d: %v", path, line, err)
			}
			if got := serialize(names[fontPath], glyphs, withNames, positions); got != parts[3] && parts[3] != "*" {
				t.Errorf("%s:%d: got %s, want %s", path, line, got, parts[3])
			}
			n++
		}
		_ = f.Close()
	}
	t.Logf("%d shaping tests", n)
}

// options reads hb-shape's options: --features, --font-size (the scale), --remove-default-ignorables, and whether
// glyphs are written by name and with positions. (as go-text/typesetting v0.3.5 harfbuzz/harfbuzz_shape_input_test.go reads them)
func options(s string) (typeset.ShapeOptions, bool, bool) {
	o := typeset.ShapeOptions{}
	names, positions := true, true
	for _, f := range strings.Fields(s) {
		k, v, _ := strings.Cut(f, "=")
		switch k {
		case "--features":
			o.Features = append(o.Features, strings.Split(strings.Trim(v, `"`), ",")...)
		case "--font-size":
			o.Scale, _ = strconv.Atoi(v)
		case "--remove-default-ignorables":
			o.RemoveIgnorables = true
		case "--no-glyph-names":
			names = false
		case "--no-positions":
			positions = false
		}
	}
	return o, names, positions
}

// serialize writes glyphs as hb-shape does with --ned and --no-clusters: absolute positions (pen plus offset)
// after @ unless both are 0. (as go-text/typesetting v0.3.5 harfbuzz/harfbuzz_shape_test.go writes them)
func serialize(f *gofont.Font, glyphs []typeset.ShapedGlyph, names, positions bool) string {
	var b strings.Builder
	b.WriteString("[")
	x, y := 0, 0
	for i, g := range glyphs {
		if i > 0 {
			b.WriteString("|")
		}
		if name := f.GlyphName(gofont.GID(g.ID)); names && name != "" {
			b.WriteString(name)
		} else if names {
			// hb-shape names a glyph the font gives no name gid<index>. (go-text/typesetting v0.3.5 harfbuzz/harfbuzz_shape_test.go)
			b.WriteString("gid" + strconv.Itoa(int(g.ID)))
		} else {
			b.WriteString(strconv.Itoa(int(g.ID)))
		}
		if positions {
			if px, py := x+g.XOffset, y+g.YOffset; px != 0 || py != 0 {
				b.WriteString("@" + strconv.Itoa(px) + "," + strconv.Itoa(py))
			}
		}
		x += g.XAdvance
		y += g.YAdvance
	}
	b.WriteString("]")
	return b.String()
}
