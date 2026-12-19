package report

import (
	"archive/tar"
	"context"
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

// engine compiles the installed typeset.wasm (gear.yaml data) for a test.
func engine(t *testing.T, dir string) *typeset.Engine {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "typeset.wasm"))
	if err != nil {
		t.Fatal(err)
	}
	e, err := typeset.NewEngine(b, 1, typeset.Dictionary)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.Close(context.Background()) })
	return e
}

// TestShapingMatchesHarfBuzz compares typeset's shaping of each text of tests/sources/harfbuzz/bundled.json in the
// bundled fonts with HarfBuzz 15.0.0's (uharfbuzz 0.57.0): every glyph's index, cluster, advance and offsets.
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
	dir := dataDir(t)
	fonts := bundledFonts(t, dir)
	ts := typeset.New(typeset.NewCollection(), engine(t, dir))
	for _, e := range f.Entries {
		font := fonts[e.Font]
		if font == nil {
			t.Fatalf("no font %s", e.Font)
		}
		glyphs, err := ts.Shape(context.Background(), font, []rune(e.Text), typeset.ShapeOptions{Script: e.Script, Language: e.Language})
		if err != nil {
			t.Fatal(err)
		}
		var got [][5]int
		for _, g := range glyphs {
			got = append(got, [5]int{int(g.ID), g.Cluster, g.XAdvance, g.XOffset, g.YOffset})
		}
		want := e.Glyphs
		if !slices.Equal(got, want) {
			t.Errorf("%s %q:\n got  %v\n want %v", e.Font, e.Text, got, e.Glyphs)
		}
	}
}
