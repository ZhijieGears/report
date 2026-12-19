// Package tdewolff subsets with tdewolff/font (v0.0.0-20261010204837-88a7f6b56918, the one tdewolff/canvas uses):
// ParseSFNT, SFNT.Subset with the tables a PDF needs (KeepPDFTables), the glyphs renumbered in the order given.
package tdewolff

import (
	"sync"

	"github.com/tdewolff/font"

	"github.com/ZhijieGears/report/bench/adapt/fonts"
	"github.com/ZhijieGears/report/bench/adapt/own"
	"github.com/ZhijieGears/report/typeset"
)

var parsed sync.Map

func read(name string) *font.SFNT {
	if f, ok := parsed.Load(name); ok {
		return f.(*font.SFNT) //nolint:forcetypeassert // the map holds only fonts
	}
	files, err := fonts.Files()
	if err != nil {
		panic(err)
	}
	f, err := font.ParseSFNT(files[name], 0)
	if err != nil {
		panic(err)
	}
	parsed.Store(name, f)
	return f
}

type in struct {
	font   *font.SFNT
	glyphs []uint16
	index  map[typeset.GID]typeset.GID
}

// Prepare reads the case's font (outside the timing, as typeset.ParseFont is for the own candidate). (github.com/ZhijieGears/devkit/go v0.17.0 bench: preparation is not timed)
func Prepare(c map[string]any) any {
	x := in{font: read(own.Str(c, "font")), glyphs: []uint16{0}, index: map[typeset.GID]typeset.GID{0: 0}}
	for _, g := range own.Glyphs(c) {
		if _, ok := x.index[g]; !ok {
			x.index[g] = typeset.GID(len(x.glyphs)) //nolint:gosec // fewer glyphs than the font's
			x.glyphs = append(x.glyphs, uint16(g))
		}
	}
	return x
}

func Run(v any) any {
	x, ok := v.(in)
	if !ok {
		return nil
	}
	sub, err := x.font.Subset(x.glyphs, font.SubsetOptions{Tables: font.KeepPDFTables})
	if err != nil {
		return nil
	}
	return own.Subsetted{Font: sub.Write(), Index: func(g typeset.GID) typeset.GID { return x.index[g] }}
}
