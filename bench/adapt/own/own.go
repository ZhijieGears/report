// Package own runs the Gear's own implementation of the bench's parts: typeset's shaping (go-text/typesetting
// v0.3.5's port of HarfBuzz) and subsetting.
package own

import (
	"fmt"
	"strconv"

	"github.com/ZhijieGears/report/bench/adapt/fonts"
	"github.com/ZhijieGears/report/typeset"
)

type shapeIn struct {
	ts   *typeset.Typesetter
	font *typeset.Font
	text []rune
	opt  typeset.ShapeOptions
}

// PrepareShape finds the case's font and options; ShapeRun shapes, giving per glyph index, cluster, advance and
// offsets, as tests/sources/harfbuzz/bundled.json writes them.
func PrepareShape(c map[string]any) any {
	f, err := fonts.Font(c["font"].(string))
	if err != nil {
		panic(err)
	}
	return shapeIn{ts: typeset.New(typeset.NewCollection()), font: f, text: []rune(c["text"].(string)),
		opt: typeset.ShapeOptions{Script: c["script"].(string), Language: c["language"].(string)}}
}

func ShapeRun(in any) any {
	s := in.(shapeIn)
	gs, err := s.ts.Shape(s.font, s.text, s.opt)
	if err != nil {
		return nil
	}
	out := make([][5]int, len(gs))
	for i, g := range gs {
		out[i] = [5]int{int(g.ID), g.Cluster, g.XAdvance, g.XOffset, g.YOffset}
	}
	return out
}

type subsetIn struct {
	font   *typeset.Font
	glyphs []typeset.GID
}

// PrepareSubset finds the case's font and glyphs; SubsetRun cuts the subset (glyph indices kept).
func PrepareSubset(c map[string]any) any {
	f, err := fonts.Font(c["font"].(string))
	if err != nil {
		panic(err)
	}
	return subsetIn{font: f, glyphs: Glyphs(c)}
}

func SubsetRun(in any) any {
	s := in.(subsetIn)
	b, err := typeset.Subset(s.font, s.glyphs)
	if err != nil {
		return nil
	}
	return Subsetted{Font: b, Index: func(g typeset.GID) typeset.GID { return g }}
}

// Subsetted is a subset and where each glyph of the full font went in it.
type Subsetted struct {
	Font  []byte
	Index func(typeset.GID) typeset.GID
}

// Glyphs reads a subset case's glyph indices.
func Glyphs(c map[string]any) []typeset.GID {
	var out []typeset.GID
	for _, g := range c["glyphs"].([]any) {
		n, err := strconv.Atoi(fmt.Sprint(g))
		if err != nil {
			panic(err)
		}
		out = append(out, typeset.GID(n))
	}
	return out
}
