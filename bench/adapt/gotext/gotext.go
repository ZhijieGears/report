// Package gotext shapes with go-text/typesetting v0.3.5's port of HarfBuzz (harfbuzz.Buffer.Shape) and breaks lines
// with its segmenter (UAX #14 rules, class SA taken as AL): the Gear's implementation before the engine module.
package gotext

import (
	"bytes"
	"sync"

	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/harfbuzz"
	"github.com/go-text/typesetting/language"
	"github.com/go-text/typesetting/segmenter"

	"github.com/ZhijieGears/report/bench/adapt/fonts"
	"github.com/ZhijieGears/report/bench/adapt/own"
)

var parsed sync.Map

func read(name string) *font.Font {
	if f, ok := parsed.Load(name); ok {
		return f.(*font.Font) //nolint:forcetypeassert // the map holds only fonts
	}
	files, err := fonts.Files()
	if err != nil {
		panic(err)
	}
	face, err := font.ParseTTF(bytes.NewReader(files[name]))
	if err != nil {
		panic(err)
	}
	parsed.Store(name, face.Font)
	return face.Font
}

type shapeIn struct {
	font *harfbuzz.Font
	upem int32
	text []rune
	lang language.Language
	buf  *harfbuzz.Buffer
}

// PrepareShape reads the case's font into a shaping font (outside the timing, as the own candidate's font is
// parsed once). (github.com/ZhijieGears/devkit/go v0.17.0 bench: preparation is not timed)
func PrepareShape(c map[string]any) any {
	f := read(own.Str(c, "font"))
	return shapeIn{
		font: harfbuzz.NewFont(font.NewFace(f)), upem: int32(f.Upem()), text: []rune(own.Str(c, "text")),
		lang: language.NewLanguage(own.Str(c, "language")), buf: harfbuzz.NewBuffer(),
	}
}

// ShapeRun shapes at the font's units per em, direction and script guessed, giving per glyph index, cluster,
// advance and offsets as tests/sources/harfbuzz/bundled.json writes them.
func ShapeRun(in any) any {
	s, ok := in.(shapeIn)
	if !ok {
		return nil
	}
	b := s.buf
	b.Clear()
	b.Props.Language = s.lang
	b.AddRunes(s.text, 0, len(s.text))
	b.GuessSegmentProperties()
	s.font.XScale, s.font.YScale = s.upem, s.upem
	b.Shape(s.font, nil)
	out := make([][5]int, len(b.Info))
	for i, info := range b.Info {
		p := b.Pos[i]
		out[i] = [5]int{int(info.Glyph), info.Cluster, int(p.XAdvance), int(p.XOffset), int(p.YOffset)}
	}
	return out
}

// PrepareBreaks takes the case's text; BreaksRun gives its line break opportunities. (go-text/typesetting v0.3.5 segmenter)
func PrepareBreaks(c map[string]any) any { return []rune(own.Str(c, "text")) }

func BreaksRun(in any) any {
	text, ok := in.([]rune)
	if !ok {
		return nil
	}
	var seg segmenter.Segmenter
	seg.Init(text)
	it := seg.LineIterator()
	var out []int
	for it.Next() {
		l := it.Line()
		out = append(out, l.Offset+len(l.Text))
	}
	return out
}
