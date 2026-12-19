package cases

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ZhijieGears/report/bench/adapt/fonts"
	"github.com/ZhijieGears/report/internal/casejson"
	"github.com/ZhijieGears/report/typeset"
)

type Source struct {
	File     string
	Select   func(c map[string]any) bool
	Generate func() []map[string]any
}

// Sources: shaping takes the texts of tests/sources/harfbuzz/bundled.json with HarfBuzz 15.0.0's glyphs; subset
// cuts, from each bundled font, the glyphs of a sample text in its script (and for Noto Sans SC the 3000 first
// ideographs it maps), as a report's page or document uses them; lines takes the paragraphs of
// tests/sources/icu/sa.json (the Universal Declaration of Human Rights in Thai, Lao, Khmer and Myanmar) that have
// ICU4C 78.3 word boundaries inside their SA runs, with those boundaries.
var Sources = map[string]Source{
	"shaping": {Generate: shapingCases},
	"subset":  {Generate: subsetCases},
	"lines":   {Generate: linesCases},
}

func linesCases() []map[string]any {
	b, err := os.ReadFile(filepath.Join(fonts.Root(), "tests", "sources", "icu", "sa.json"))
	if err != nil {
		panic(err)
	}
	var f struct{ Paragraphs []map[string]any }
	if err := json.Unmarshal(b, &f); err != nil {
		panic(err)
	}
	// A paragraph without a break inside its SA runs (a heading of one word) tests nothing. (tests/sources/icu/sa.json)
	var out []map[string]any
	for _, p := range f.Paragraphs {
		if bs, _ := p["breaks"].([]any); len(bs) > 0 {
			out = append(out, p)
		}
	}
	return out
}

func shapingCases() []map[string]any {
	b, err := os.ReadFile(filepath.Join(fonts.Root(), "tests", "sources", "harfbuzz", "bundled.json"))
	if err != nil {
		panic(err)
	}
	var f struct{ Entries []map[string]any }
	if err := json.Unmarshal(b, &f); err != nil {
		panic(err)
	}
	return f.Entries
}

var samples = map[string]string{
	"LiberationSans-Regular.ttf":     "The quick brown fox jumps over the lazy dog 0123456789 ÀÉÎÕÜ àéîõü ß Привет Γειά €$£¥%&()[]",
	"LiberationSans-Bold.ttf":        "Total Subtotal Page of 0123456789,.-",
	"LiberationSerif-Regular.ttf":    "Pack my box with five dozen liquor jugs 0123456789",
	"LiberationMono-Regular.ttf":     "INV-2026-0001 12:30 ABCDEFGHIJKLMNOPQRSTUVWXYZ",
	"NotoSansArabic-Regular.ttf":     "مرحبا بالعالم فاتورة رقم ١٢٣ الإجمالي",
	"NotoSansHebrew-Regular.ttf":     "שלום עולם חשבונית סך הכל",
	"NotoSansThai-Regular.ttf":       "สวัสดีครับ ใบแจ้งหนี้ รวมทั้งหมด",
	"NotoSansDevanagari-Regular.ttf": "नमस्ते दुनिया चालान कुल योग",
}

func subsetCases() []map[string]any {
	files, err := fonts.Files()
	if err != nil {
		panic(err)
	}
	var out []map[string]any
	for _, name := range []string{"LiberationSans-Regular.ttf", "LiberationSans-Bold.ttf", "LiberationSerif-Regular.ttf", "LiberationMono-Regular.ttf", "NotoSansArabic-Regular.ttf", "NotoSansHebrew-Regular.ttf", "NotoSansThai-Regular.ttf", "NotoSansDevanagari-Regular.ttf", "NotoSansSC-Regular.ttf"} {
		// Parsed here and dropped, so the cases leave no font behind for the candidates' footprints. (github.com/ZhijieGears/devkit/go v0.17.0 bench.Footprint leaves the cases out)
		f, err := typeset.ParseFont(files[name])
		if err != nil {
			panic(err)
		}
		var glyphs []any
		seen := map[uint16]bool{}
		add := func(r rune) {
			if g, ok := f.Glyph(r); ok && !seen[g] {
				seen[g] = true
				glyphs = append(glyphs, json.Number(fmt.Sprint(g)))
			}
		}
		if name == "NotoSansSC-Regular.ttf" {
			for r := rune(0x4E00); len(glyphs) < 3000; r++ {
				add(r)
			}
		} else {
			for _, r := range samples[name] {
				add(r)
			}
		}
		out = append(out, map[string]any{"font": name, "glyphs": glyphs})
	}
	return out
}

func Of(part string) (Source, error) {
	s, ok := Sources[part]
	if !ok {
		return Source{}, fmt.Errorf("no case source for part %q in bench/cases", part)
	}
	return s, nil
}

func (s Source) Read(part, root string) ([]map[string]any, []string, error) {
	var out []map[string]any
	var echo []string
	if s.File != "" {
		b, err := os.ReadFile(filepath.Join(root, "tests", "cases", s.File))
		if err != nil {
			return nil, nil, err
		}
		var f struct {
			Echo  []string         `json:"echo"`
			Cases []map[string]any `json:"cases"`
		}
		if err := casejson.Decode(b, &f); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", s.File, err)
		}
		echo = f.Echo
		for _, c := range f.Cases {
			c = casejson.ForBuild(c)
			if s.Select == nil || s.Select(c) {
				out = append(out, c)
			}
		}
	}
	if s.Generate != nil {
		out = append(out, s.Generate()...)
	}
	if len(out) == 0 {
		return nil, nil, fmt.Errorf("%s: no cases selected from the file %q and none generated", part, s.File)
	}
	return out, echo, nil
}
