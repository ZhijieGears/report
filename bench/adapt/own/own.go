// Package own runs the Gear's own implementation of the bench's parts: typeset's shaping (harfrust 0.16.2 in the
// engine module typeset.wasm, data/typeset), subsetting (typeset/subset.go) and line breaking (UAX #14 rules with
// ICU4X 2.4's dictionaries for SA runs).
package own

import (
	"context"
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
	f, err := fonts.Font(Str(c, "font"))
	if err != nil {
		panic(err)
	}
	e, err := fonts.Engine()
	if err != nil {
		panic(err)
	}
	return shapeIn{
		ts: typeset.New(typeset.NewCollection(), e), font: f, text: []rune(Str(c, "text")),
		opt: typeset.ShapeOptions{Script: Str(c, "script"), Language: Str(c, "language")},
	}
}

func Str(c map[string]any, k string) string {
	s, ok := c[k].(string)
	if !ok {
		panic(fmt.Sprintf("case field %s is not a text: %v", k, c[k]))
	}
	return s
}

func ShapeRun(in any) any {
	s, ok := in.(shapeIn)
	if !ok {
		return nil
	}
	gs, err := s.ts.Shape(context.Background(), s.font, s.text, s.opt)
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

func PrepareSubset(c map[string]any) any {
	f, err := fonts.Font(Str(c, "font"))
	if err != nil {
		panic(err)
	}
	return subsetIn{font: f, glyphs: Glyphs(c)}
}

func SubsetRun(in any) any {
	s, ok := in.(subsetIn)
	if !ok {
		return nil
	}
	b, err := typeset.Subset(s.font, s.glyphs)
	if err != nil {
		return nil
	}
	return Subsetted{Font: b, Index: func(g typeset.GID) typeset.GID { return g }}
}

type Subsetted struct {
	Font  []byte
	Index func(typeset.GID) typeset.GID
}

func Glyphs(c map[string]any) []typeset.GID {
	var out []typeset.GID
	gs, ok := c["glyphs"].([]any)
	if !ok {
		panic("case field glyphs is not a list")
	}
	for _, g := range gs {
		n, err := strconv.Atoi(fmt.Sprint(g))
		if err != nil {
			panic(err)
		}
		out = append(out, typeset.GID(n))
	}
	return out
}

type breakIn struct {
	ts   *typeset.Typesetter
	text []rune
}

// PrepareBreaks takes the case's text; BreaksRun gives its line break opportunities (typeset.Typesetter.Breaks). (bench/cases: tests/sources/icu/sa.json)
func PrepareBreaks(c map[string]any) any {
	e, err := fonts.Engine()
	if err != nil {
		panic(err)
	}
	return breakIn{ts: typeset.New(typeset.NewCollection(), e), text: []rune(Str(c, "text"))}
}

func BreaksRun(in any) any {
	b, ok := in.(breakIn)
	if !ok {
		return nil
	}
	out, err := b.ts.Breaks(context.Background(), b.text)
	if err != nil {
		return nil
	}
	return out
}
