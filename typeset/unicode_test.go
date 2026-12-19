package typeset

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// ucdTest opens a test file of the Unicode Character Database that go-text/typesetting v0.3.5 ships (Unicode 17.0.0,
// under the Unicode License v3), from the module's directory.
func ucdTest(t *testing.T, rel string) *bufio.Scanner {
	t.Helper()
	dir, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/go-text/typesetting").Output()
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(filepath.Join(strings.TrimSpace(string(dir)), rel))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	return sc
}

// TestLineBreakTest checks LineBreaks against every line of UAX #14's LineBreakTest-17.0.0.txt: ÷ marks a break
// opportunity, × none; the start of the text is not one. (Unicode 17.0)
func TestLineBreakTest(t *testing.T) {
	sc := ucdTest(t, "segmenter/test/LineBreakTest.txt")
	n := 0
	for sc.Scan() {
		line, _, _ := strings.Cut(sc.Text(), "#")
		if strings.TrimSpace(line) == "" {
			continue
		}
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
		var got []int
		for _, b := range LineBreaks(text) {
			got = append(got, b.At)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: got %v, want %v", line, got, want)
		}
		n++
	}
	if n < 10000 {
		t.Errorf("only %d tests read", n)
	}
}

// TestBidiCharacterTest checks Levels and VisualOrder against every line of UAX #9's BidiCharacterTest-17.0.0.txt:
// the characters, the paragraph direction (0 LTR, 1 RTL, 2 auto), the resolved paragraph level, each character's
// level (x: removed by rule X9) and the visual order of the characters not removed. (Unicode 17.0)
func TestBidiCharacterTest(t *testing.T) {
	sc := ucdTest(t, "bidi/test/BidiCharacterTest.txt")
	n := 0
	for sc.Scan() {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, ";")
		var text []rune
		for _, c := range strings.Fields(f[0]) {
			v, _ := strconv.ParseUint(c, 16, 32)
			text = append(text, rune(v))
		}
		dir := []Direction{LTR, RTL, Auto}[f[1][0]-'0']
		levels, rtl := Levels(text, dir)
		if want := f[2] == "1"; rtl != want {
			t.Errorf("%s: paragraph right-to-left %v", line, rtl)
			continue
		}
		var kept, keptLevels []int
		bad := false
		for i, l := range strings.Fields(f[3]) {
			if l == "x" {
				continue
			}
			v, _ := strconv.Atoi(l)
			if levels[i] != v {
				bad = true
			}
			kept = append(kept, i)
			keptLevels = append(keptLevels, levels[i])
		}
		var got []string
		for _, k := range VisualOrder(keptLevels) {
			got = append(got, strconv.Itoa(kept[k]))
		}
		if bad || strings.Join(got, " ") != strings.TrimSpace(f[4]) {
			t.Errorf("%s: levels %v, order %v", line, levels, got)
		}
		n++
	}
	if n < 10000 {
		t.Errorf("only %d tests read", n)
	}
}
