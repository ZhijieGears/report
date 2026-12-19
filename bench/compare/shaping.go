package compare

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/ZhijieGears/report/bench/adapt/fonts"
)

// differs reads tests/sources/harfbuzz/gotext-differs.json: where go-text/typesetting v0.3.5 shapes otherwise than
// HarfBuzz 15.0.0, the glyphs of each.
var differs = sync.OnceValue(func() map[string][2][][5]int {
	b, err := os.ReadFile(filepath.Join(fonts.Root(), "tests", "sources", "harfbuzz", "gotext-differs.json"))
	if err != nil {
		panic(err)
	}
	var f struct {
		Differs []struct {
			Text             string
			HarfBuzz, GoText [][5]int
		}
	}
	if err := json.Unmarshal(b, &f); err != nil {
		panic(err)
	}
	out := map[string][2][][5]int{}
	for _, d := range f.Differs {
		out[d.Text] = [2][][5]int{d.HarfBuzz, d.GoText}
	}
	return out
})

// shapingMatches compares a candidate's glyphs with HarfBuzz 15.0.0's in the case; the known glyphs of go-text's
// difference count as equal to HarfBuzz's (tests/sources/harfbuzz/gotext-differs.json).
func shapingMatches(got any, k map[string]any) bool {
	g, ok := got.([][5]int)
	if !ok {
		return false
	}
	var want [][5]int
	b, _ := json.Marshal(k["glyphs"])
	if err := json.Unmarshal(b, &want); err != nil {
		return false
	}
	if slices.Equal(g, want) {
		return true
	}
	d, ok := differs()[fmt.Sprint(k["text"])]
	if !ok {
		return false
	}
	i := slices.IndexFunc(want, func(x [5]int) bool { return x == d[0][0] })
	if i < 0 || i+len(d[0]) > len(want) {
		return false
	}
	return slices.Equal(g, slices.Concat(want[:i], d[1], want[i+len(d[0]):]))
}
