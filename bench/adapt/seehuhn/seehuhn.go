// Package seehuhn subsets fonts with seehuhn.de/go/sfnt v0.8.0: Read, Subset (the glyphs renumbered in the order
// given, .notdef first) and Write. It also checks a subset: SubsetMatches.
package seehuhn

import (
	"bytes"
	"sync"

	"seehuhn.de/go/membudget"
	"seehuhn.de/go/sfnt"
	"seehuhn.de/go/sfnt/glyph"

	"github.com/ZhijieGears/report/bench/adapt/fonts"
	"github.com/ZhijieGears/report/bench/adapt/own"
	"github.com/ZhijieGears/report/typeset"
)

type in struct {
	font   *sfnt.Font
	glyphs []glyph.ID
	index  map[typeset.GID]typeset.GID
}

var parsed sync.Map

func read(name string) *sfnt.Font {
	if f, ok := parsed.Load(name); ok {
		return f.(*sfnt.Font) //nolint:forcetypeassert // the map holds only fonts
	}
	files, err := fonts.Files()
	if err != nil {
		panic(err)
	}
	f, err := sfnt.Read(bytes.NewReader(files[name]), membudget.New(1<<32))
	if err != nil {
		panic(err)
	}
	parsed.Store(name, f)
	return f
}

// Prepare reads the case's font (outside the timing, as typeset.ParseFont is for the own candidate). (github.com/ZhijieGears/devkit/go v0.17.0 bench: preparation is not timed)
func Prepare(c map[string]any) any {
	gs := own.Glyphs(c)
	x := in{font: read(own.Str(c, "font")), glyphs: []glyph.ID{0}, index: map[typeset.GID]typeset.GID{0: 0}}
	for _, g := range gs {
		if _, ok := x.index[g]; !ok {
			x.index[g] = typeset.GID(len(x.glyphs))
			x.glyphs = append(x.glyphs, glyph.ID(g))
		}
	}
	return x
}

func Run(v any) any {
	x, ok := v.(in)
	if !ok {
		return nil
	}
	sub, err := x.font.Subset(x.glyphs)
	if err != nil {
		return nil
	}
	var b bytes.Buffer
	if _, err := sub.Write(&b); err != nil {
		return nil
	}
	return own.Subsetted{Font: b.Bytes(), Index: func(g typeset.GID) typeset.GID { return x.index[g] }}
}

// SubsetMatches checks a subset with seehuhn.de/go/sfnt v0.8.0's reader: every glyph the case asks for has, where
// the subset put it, the advance width and bounding box it has in the full font (a composite glyph's box needs its
// components).
func SubsetMatches(got any, c map[string]any) bool {
	s, ok := got.(own.Subsetted)
	if !ok {
		return false
	}
	sub, err := sfnt.Read(bytes.NewReader(s.Font), membudget.New(1<<30))
	if err != nil {
		return false
	}
	full := read(own.Str(c, "font"))
	for _, g := range own.Glyphs(c) {
		ng := glyph.ID(s.Index(g))
		if int(ng) >= sub.NumGlyphs() || sub.GlyphWidth(ng) != full.GlyphWidth(glyph.ID(g)) || sub.GlyphBBox(ng) != full.GlyphBBox(glyph.ID(g)) {
			return false
		}
	}
	return true
}
