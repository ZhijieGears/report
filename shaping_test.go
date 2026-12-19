package report

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ZhijieGears/report/ops"
	"github.com/ZhijieGears/report/typeset"
)

// bundledFonts reads every font of the installed font raw files by its file name in the archive. (./gear.yaml, data)
func bundledFonts(t *testing.T, dir string) map[string]*typeset.Font {
	t.Helper()
	out := map[string]*typeset.Font{}
	for _, name := range ops.FontFiles {
		b, err := os.ReadFile(filepath.Join(dir, name+".tar"))
		if err != nil {
			t.Fatal(err)
		}
		r := tar.NewReader(bytes.NewReader(b))
		for {
			h, err := r.Next()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			if filepath.Ext(h.Name) != ".ttf" {
				continue
			}
			data, err := io.ReadAll(r)
			if err != nil {
				t.Fatal(err)
			}
			if out[h.Name], err = typeset.ParseFont(data); err != nil {
				t.Fatal(err)
			}
		}
	}
	return out
}

// knownDiffers reads tests/sources/harfbuzz/gotext-differs.json: where go-text/typesetting v0.3.5 is known to
// shape otherwise than HarfBuzz 15.0.0, the glyphs of each and why.
func knownDiffers(t *testing.T) map[string]struct{ HarfBuzz, GoText [][5]int } {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("tests", "sources", "harfbuzz", "gotext-differs.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Differs []struct {
			Text             string
			HarfBuzz, GoText [][5]int
		}
	}
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	out := map[string]struct{ HarfBuzz, GoText [][5]int }{}
	for _, d := range f.Differs {
		out[d.Text] = struct{ HarfBuzz, GoText [][5]int }{d.HarfBuzz, d.GoText}
	}
	return out
}

// TestShapingMatchesHarfBuzz compares typeset's shaping of each text of tests/sources/harfbuzz/bundled.json in the
// bundled fonts with HarfBuzz 15.0.0's (uharfbuzz 0.57.0): every glyph's index, cluster, advance and offsets, the
// known differences excepted exactly.
func TestShapingMatchesHarfBuzz(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("tests", "sources", "harfbuzz", "bundled.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Entries []struct {
			Font, Text, Language, Script string
			Glyphs                       [][5]int
		}
	}
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	differs := knownDiffers(t)
	fonts := bundledFonts(t, dataDir(t))
	ts := typeset.New(typeset.NewCollection())
	for _, e := range f.Entries {
		font := fonts[e.Font]
		if font == nil {
			t.Fatalf("no font %s", e.Font)
		}
		glyphs, err := ts.Shape(font, []rune(e.Text), typeset.ShapeOptions{Script: e.Script, Language: e.Language})
		if err != nil {
			t.Fatal(err)
		}
		var got [][5]int
		for _, g := range glyphs {
			got = append(got, [5]int{int(g.ID), g.Cluster, g.XAdvance, g.XOffset, g.YOffset})
		}
		want := e.Glyphs
		if d, ok := differs[e.Text]; ok {
			i := slices.IndexFunc(want, func(g [5]int) bool { return g == d.HarfBuzz[0] })
			if i < 0 || i+len(d.HarfBuzz) > len(want) || !slices.Equal(want[i:i+len(d.HarfBuzz)], d.HarfBuzz) {
				t.Fatalf("%q: HarfBuzz's glyphs are not the known ones", e.Text)
			}
			want = slices.Concat(want[:i], d.GoText, want[i+len(d.HarfBuzz):])
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s %q:\n got  %v\n want %v", e.Font, e.Text, got, e.Glyphs)
		}
	}
}
