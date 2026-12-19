package typeset_test

import (
	"bufio"
	"compress/gzip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ZhijieGears/report/typeset"
)

// ucdTest reads a test file of the Unicode Character Database 18.0.0 (typeset/testdata/unicode, gzip-compressed,
// Unicode License v3 in typeset/testdata/unicode/LICENSE.txt), giving its lines without comments.
func ucdTest(t *testing.T, name string) []string {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", "unicode", name+"-18.0.0.txt.gz"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(z)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	var out []string
	for sc.Scan() {
		if line := sc.Text(); strings.TrimSpace(line) != "" && !strings.HasPrefix(line, "#") {
			out = append(out, line)
		}
	}
	return out
}

// boundaries reads a line of LineBreakTest or GraphemeBreakTest: ÷ marks a boundary, × none; the start of the text
// is left out. (Unicode 18.0)
func boundaries(t *testing.T, line string) ([]rune, []int) {
	t.Helper()
	line, _, _ = strings.Cut(line, "#")
	var text []rune
	var want []int
	for _, f := range strings.Fields(line) {
		switch f {
		case "÷":
			if len(text) > 0 {
				want = append(want, len(text))
			}
		case "×":
		default:
			v, err := strconv.ParseUint(f, 16, 32)
			if err != nil {
				t.Fatal(err)
			}
			text = append(text, rune(v))
		}
	}
	return text, want
}

// known reads typeset/testdata/unicode/known-differences.txt: the lines of a test file where go-text/typesetting
// v0.3.5's segmenter, which implements the rules of Unicode 17.0, answers otherwise than Unicode 18.0's test.
func known(t *testing.T, test string) map[string]bool {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "unicode", "known-differences.txt"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for line := range strings.Lines(string(b)) {
		if name, l, ok := strings.Cut(strings.TrimRight(line, "\n"), "\t"); ok && name == test {
			out[l] = true
		}
	}
	return out
}

// TestLineBreakTest checks LineBreaks against every line of UAX #14's LineBreakTest-18.0.0.txt; the known
// differences must differ, and nothing else. (Unicode 18.0)
func TestLineBreakTest(t *testing.T) {
	lines := ucdTest(t, "LineBreakTest")
	differs := known(t, "LineBreakTest")
	for _, line := range lines {
		text, want := boundaries(t, line)
		got := typeset.LineBreaks(text)
		key, _, _ := strings.Cut(line, "#")
		if slices.Equal(got, want) == differs[strings.TrimSpace(key)] {
			t.Errorf("%s: got %v, want %v (known to differ: %v)", line, got, want, differs[strings.TrimSpace(key)])
		}
	}
	if len(lines) < 10000 {
		t.Errorf("only %d tests read", len(lines))
	}
}

// TestGraphemeBreakTest checks Graphemes against every line of UAX #29's GraphemeBreakTest-18.0.0.txt; the known
// differences must differ, and nothing else. (Unicode 18.0)
func TestGraphemeBreakTest(t *testing.T) {
	lines := ucdTest(t, "GraphemeBreakTest")
	differs := known(t, "GraphemeBreakTest")
	for _, line := range lines {
		text, want := boundaries(t, line)
		gs := typeset.Graphemes(string(text))
		var got []int
		n := 0
		for _, g := range gs {
			n += len([]rune(g))
			got = append(got, n)
		}
		key, _, _ := strings.Cut(line, "#")
		if slices.Equal(got, want) == differs[strings.TrimSpace(key)] {
			t.Errorf("%s: got %v, want %v (known to differ: %v)", line, got, want, differs[strings.TrimSpace(key)])
		}
	}
	if len(lines) < 500 {
		t.Errorf("only %d tests read", len(lines))
	}
}

// visual gives the visual order of the characters whose level the test gives (x: removed by rule X9). (UAX #9, Unicode 18.0)
func visual(levels []int, keep func(int) bool) []int {
	var kept, kl []int
	for i, l := range levels {
		if keep(i) {
			kept = append(kept, i)
			kl = append(kl, l)
		}
	}
	var out []int
	for _, k := range typeset.VisualOrder(kl) {
		out = append(out, kept[k])
	}
	return out
}

// TestBidiCharacterTest checks Levels and VisualOrder against every line of UAX #9's BidiCharacterTest-18.0.0.txt:
// the characters, the paragraph direction (0 LTR, 1 RTL, 2 auto), the resolved paragraph level, each character's
// level (x: removed by rule X9) and the visual order of the characters not removed. (Unicode 18.0)
func TestBidiCharacterTest(t *testing.T) {
	lines := ucdTest(t, "BidiCharacterTest")
	for _, line := range lines {
		f := strings.Split(line, ";")
		var text []rune
		for _, c := range strings.Fields(f[0]) {
			v, _ := strconv.ParseUint(c, 16, 32)
			text = append(text, rune(v))
		}
		levels, rtl := typeset.Levels(text, []typeset.Direction{typeset.LTR, typeset.RTL, typeset.Auto}[f[1][0]-'0'])
		want := strings.Fields(f[3])
		bad := rtl != (f[2] == "1")
		for i, l := range want {
			if v, err := strconv.Atoi(l); err == nil && levels[i] != v {
				bad = true
			}
		}
		var got []string
		for _, i := range visual(levels, func(i int) bool { return want[i] != "x" }) {
			got = append(got, strconv.Itoa(i))
		}
		if bad || strings.Join(got, " ") != strings.TrimSpace(f[4]) {
			t.Errorf("%s: levels %v, order %v", line, levels, got)
		}
	}
	if len(lines) < 10000 {
		t.Errorf("only %d tests read", len(lines))
	}
}

// classRunes stands for each Bidi_Class of BidiTest.txt (UAX #9, Unicode 18.0) a character of that class.
var classRunes = map[string]rune{
	"L": 'a', "R": 0x05D0, "EN": '0', "ES": '+', "ET": '#', "AN": 0x0661, "CS": '.', "B": 0x2029, "S": '\t',
	"WS": ' ', "ON": '!', "BN": 0x00AD, "NSM": 0x0300, "AL": 0x0608, "LRO": 0x202D, "RLO": 0x202E, "LRE": 0x202A,
	"RLE": 0x202B, "PDF": 0x202C, "LRI": 0x2066, "RLI": 0x2067, "FSI": 0x2068, "PDI": 0x2069,
}

// TestBidiTest checks Levels and VisualOrder against every case of UAX #9's BidiTest-18.0.0.txt: sequences of
// classes, the paragraph directions each applies to (bit 1 auto, 2 LTR, 4 RTL), the levels (@Levels, x removed by
// X9) and the visual order (@Reorder). (Unicode 18.0)
func TestBidiTest(t *testing.T) {
	var levels []string
	var reorder string
	n := 0
	for _, line := range ucdTest(t, "BidiTest") {
		if v, ok := strings.CutPrefix(line, "@Levels:"); ok {
			levels = strings.Fields(v)
			continue
		}
		if v, ok := strings.CutPrefix(line, "@Reorder:"); ok {
			reorder = strings.Join(strings.Fields(v), " ")
			continue
		}
		if strings.HasPrefix(line, "@") {
			continue
		}
		classes, bits, _ := strings.Cut(line, ";")
		set, err := strconv.Atoi(strings.TrimSpace(bits))
		if err != nil {
			t.Fatal(err)
		}
		var text []rune
		for _, c := range strings.Fields(classes) {
			text = append(text, classRunes[c])
		}
		for bit, dir := range map[int]typeset.Direction{1: typeset.Auto, 2: typeset.LTR, 4: typeset.RTL} {
			if set&bit == 0 {
				continue
			}
			n++
			got, _ := typeset.Levels(text, dir)
			bad := false
			for i, l := range levels {
				if v, err := strconv.Atoi(l); err == nil && got[i] != v {
					bad = true
				}
			}
			var order []string
			for _, i := range visual(got, func(i int) bool { return levels[i] != "x" }) {
				order = append(order, strconv.Itoa(i))
			}
			if bad || strings.Join(order, " ") != reorder {
				t.Errorf("%s (direction %d): levels %v want %v, order %v want %s", classes, dir, got, levels, order, reorder)
			}
		}
	}
	if n < 100000 {
		t.Errorf("only %d tests run", n)
	}
}
