package compare

import (
	"encoding/json"
	"fmt"
	"slices"
	"unicode"
)

// shapingMatches compares a candidate's glyphs with HarfBuzz 15.0.0's in the case (tests/sources/harfbuzz/bundled.json):
// every glyph's index, cluster, advance and offsets.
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
	return slices.Equal(g, want)
}

// isSA reports the letters and marks of Thai, Lao, Khmer and Myanmar, the scripts of tests/sources/icu/sa.json
// (Unicode 18.0).
func isSA(r rune) bool {
	return unicode.In(r, unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar) && (unicode.IsLetter(r) || unicode.IsMark(r))
}

// linesAgree compares a candidate's break opportunities between two SA characters with ICU4C 78.3's word boundaries
// there (tests/sources/icu/sa.json): at least 90% of each side's found by the other in the paragraph, as dictionaries
// differ on a few words (typeset/sa_test.go holds the Gear to 97% over each language).
func linesAgree(got any, k map[string]any) bool {
	g, ok := got.([]int)
	if !ok {
		return false
	}
	text := []rune(fmt.Sprint(k["text"]))
	want := map[int]bool{}
	ws, _ := k["breaks"].([]any)
	for _, w := range ws {
		var i int
		if _, err := fmt.Sscan(fmt.Sprint(w), &i); err != nil {
			return false
		}
		want[i] = true
	}
	both, found := 0, 0
	for _, i := range g {
		if i > 0 && i < len(text) && isSA(text[i-1]) && isSA(text[i]) {
			found++
			if want[i] {
				both++
			}
		}
	}
	return both*10 >= found*9 && both*10 >= len(want)*9
}
