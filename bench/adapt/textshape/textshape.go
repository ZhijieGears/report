// Package textshape shapes and subsets with boxesandglue/textshape v0.0.23, a pure Go port of HarfBuzz's shaper and
// subsetter (ot.Shaper, subset.CreatePlan with FlagRetainGIDs).
package textshape

import (
	"sync"

	"github.com/boxesandglue/textshape/ot"
	"github.com/boxesandglue/textshape/subset"

	"github.com/ZhijieGears/report/bench/adapt/fonts"
	"github.com/ZhijieGears/report/bench/adapt/own"
	"github.com/ZhijieGears/report/typeset"
)

var parsed sync.Map

func read(name string) *ot.Font {
	if f, ok := parsed.Load(name); ok {
		return f.(*ot.Font) //nolint:forcetypeassert // the map holds only fonts
	}
	files, err := fonts.Files()
	if err != nil {
		panic(err)
	}
	f, err := ot.ParseFont(files[name], 0)
	if err != nil {
		panic(err)
	}
	parsed.Store(name, f)
	return f
}

var shapers sync.Map

func shaper(name string) *ot.Shaper {
	if s, ok := shapers.Load(name); ok {
		return s.(*ot.Shaper) //nolint:forcetypeassert // the map holds only shapers
	}
	s, err := ot.NewShaper(read(name))
	if err != nil {
		panic(err)
	}
	shapers.Store(name, s)
	return s
}

type shapeIn struct {
	sh   *ot.Shaper
	text string
	lang string
}

// PrepareShape makes the case's font's shaper (outside the timing, as the own candidate's font is parsed once).
// (github.com/ZhijieGears/devkit/go v0.17.0 bench: preparation is not timed)
func PrepareShape(c map[string]any) any {
	return shapeIn{sh: shaper(own.Str(c, "font")), text: own.Str(c, "text"), lang: own.Str(c, "language")}
}

// ShapeRun shapes at the font's units per em, direction and script guessed, giving per glyph index, cluster (a code
// point index, as textshape's Buffer.AddString counts them), advance and offsets. (textshape v0.0.23)
func ShapeRun(in any) any {
	s, ok := in.(shapeIn)
	if !ok {
		return nil
	}
	buf := ot.NewBuffer()
	buf.AddString(s.text)
	buf.LanguageCandidates = ot.LanguageToTag(s.lang)
	buf.GuessSegmentProperties()
	s.sh.Shape(buf, nil)
	out := make([][5]int, len(buf.Info))
	for i, info := range buf.Info {
		p := buf.Pos[i]
		out[i] = [5]int{int(info.GlyphID), info.Cluster, int(p.XAdvance), int(p.XOffset), int(p.YOffset)}
	}
	return out
}

type subsetIn struct {
	font   *ot.Font
	glyphs []typeset.GID
}

// PrepareSubset reads the case's font (outside the timing, as typeset.ParseFont is for the own candidate). (github.com/ZhijieGears/devkit/go v0.17.0 bench: preparation is not timed)
func PrepareSubset(c map[string]any) any {
	return subsetIn{font: read(own.Str(c, "font")), glyphs: own.Glyphs(c)}
}

// SubsetRun keeps the glyphs at their indices without hinting or layout tables, as a PDF embeds them. (ISO 32000-1 9.9)
func SubsetRun(in any) any {
	s, ok := in.(subsetIn)
	if !ok {
		return nil
	}
	input := subset.NewInput()
	input.Flags = subset.FlagRetainGIDs | subset.FlagNoHinting | subset.FlagDropLayoutTables
	for _, g := range s.glyphs {
		input.AddGlyph(ot.GlyphID(g))
	}
	plan, err := subset.CreatePlan(s.font, input)
	if err != nil {
		return nil
	}
	b, err := plan.Execute()
	if err != nil {
		return nil
	}
	return own.Subsetted{Font: b, Index: func(g typeset.GID) typeset.GID { return g }}
}
