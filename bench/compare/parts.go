package compare

import (
	"fmt"
	"slices"

	"github.com/ZhijieGears/devkit/go/bench"

	"github.com/ZhijieGears/report/bench/adapt/gotext"
	"github.com/ZhijieGears/report/bench/adapt/own"
	"github.com/ZhijieGears/report/bench/adapt/seehuhn"
	"github.com/ZhijieGears/report/bench/adapt/tdewolff"
	"github.com/ZhijieGears/report/bench/adapt/textshape"
	"github.com/ZhijieGears/report/bench/cases"
	"github.com/ZhijieGears/report/internal/casejson"
)

const Own = "自己写"

type Candidate struct {
	Name      string
	Footprint string
	Prepare   func(c map[string]any) any
	Run       func(in any) any
}

func (c Candidate) Input(k map[string]any) any {
	if c.Prepare == nil {
		return k
	}
	return c.Prepare(k)
}

type Part struct {
	Name       string
	Input      []string
	Candidates []Candidate
	Check      func(got any, k map[string]any) bool
}

// Parts: shaping compares the glyphs with HarfBuzz 15.0.0's (shapingMatches); subset checks the outlines kept;
// lines compares the break opportunities inside SA runs with ICU4C's (linesAgree). harfrust (shaping), subsetter
// (subset) and ICU4X natively (lines) are measured natively (bench/native.yaml).
var Parts = []Part{
	{Name: "shaping", Check: shapingMatches, Candidates: []Candidate{
		{Name: "harfrust@wasm", Footprint: "own-shaping", Prepare: own.PrepareShape, Run: own.ShapeRun},
		{Name: "go-text/typesetting", Footprint: "gotext-shaping", Prepare: gotext.PrepareShape, Run: gotext.ShapeRun},
		{Name: "textshape", Footprint: "textshape-shaping", Prepare: textshape.PrepareShape, Run: textshape.ShapeRun},
	}},
	{Name: "subset", Check: seehuhn.SubsetMatches, Candidates: []Candidate{
		{Name: Own, Footprint: "own-subset", Prepare: own.PrepareSubset, Run: own.SubsetRun},
		{Name: "seehuhn sfnt", Footprint: "seehuhn-subset", Prepare: seehuhn.Prepare, Run: seehuhn.Run},
		{Name: "textshape", Footprint: "textshape-subset", Prepare: textshape.PrepareSubset, Run: textshape.SubsetRun},
		{Name: "tdewolff/font", Footprint: "tdewolff-subset", Prepare: tdewolff.Prepare, Run: tdewolff.Run},
	}},
	{Name: "lines", Check: linesAgree, Candidates: []Candidate{
		{Name: Own, Footprint: "own-lines", Prepare: own.PrepareBreaks, Run: own.BreaksRun},
		{Name: "go-text/typesetting", Footprint: "gotext-lines", Prepare: gotext.PrepareBreaks, Run: gotext.BreaksRun},
	}},
}

func Find(names []string) ([]Part, error) {
	if len(names) == 0 {
		return Parts, nil
	}
	var out []Part
	for _, n := range names {
		i := slices.IndexFunc(Parts, func(p Part) bool { return p.Name == n })
		if i < 0 {
			return nil, fmt.Errorf("no part named %q", n)
		}
		out = append(out, Parts[i])
	}
	return out, nil
}

func (p Part) Cases(root string) ([]map[string]any, []string, error) {
	src, err := cases.Of(p.Name)
	if err != nil {
		return nil, nil, err
	}
	return src.Read(p.Name, root)
}

func (p Part) BenchCandidates(cs []map[string]any) []bench.Candidate {
	var out []bench.Candidate
	for i, c := range p.Candidates {
		if c.Footprint == "" {
			continue
		}
		b := bench.Candidate{Index: i, Calls: make([]func(), len(cs))}
		for j, k := range cs {
			in := c.Input(k)
			b.Calls[j] = func() { c.Run(in) }
		}
		out = append(out, b)
	}
	return out
}

func (p Part) Passes(c Candidate, in any, k map[string]any, echo []string) (pass bool) {
	defer func() {
		if recover() != nil {
			pass = false
		}
	}()
	if p.Check != nil {
		return p.Check(c.Run(in), k)
	}
	return casejson.Matches(c.Run(in), k, p.Input, echo)
}
