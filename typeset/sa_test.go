package typeset_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"

	"github.com/ZhijieGears/report/typeset"
)

// saCorpus is tests/sources/icu/sa.json: ICU4C 78.3's word boundaries inside the Thai, Lao, Khmer and Myanmar
// runs of the Universal Declaration of Human Rights (tests/sources/icu/sa.mjs).
type saCorpus struct {
	Paragraphs []struct {
		Lang   string `json:"lang"`
		Text   string `json:"text"`
		Breaks []int  `json:"breaks"`
	} `json:"paragraphs"`
}

// isSAText reports the letters and marks of Thai, Lao, Khmer and Myanmar, the scripts of sa.json (Unicode 18.0).
func isSAText(r rune) bool {
	return unicode.In(r, unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar) && (unicode.IsLetter(r) || unicode.IsMark(r))
}

// TestSABreaksAgreeWithICU4C holds ICU4X's dictionaries to ICU4C's dictionary break iterator on every language of
// the corpus: at least 97% of either side's break opportunities between two Thai, Lao, Khmer or Myanmar characters
// found by the other (README.md reports the counts, and the LSTM models' lower agreement).
func TestSABreaksAgreeWithICU4C(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "tests", "sources", "icu", "sa.json"))
	if err != nil {
		t.Fatal(err)
	}
	var c saCorpus
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	ts := typeset.New(typeset.NewCollection(), engine(t))
	// both, model only, ICU4C only
	res := map[string][3]int{}
	for _, p := range c.Paragraphs {
		text := []rune(p.Text)
		got, err := ts.Breaks(context.Background(), text)
		if err != nil {
			t.Fatal(err)
		}
		want := map[int]bool{}
		for _, i := range p.Breaks {
			want[i] = true
		}
		n := res[p.Lang]
		for _, i := range got {
			if i == 0 || i >= len(text) || !isSAText(text[i-1]) || !isSAText(text[i]) {
				continue
			}
			if want[i] {
				n[0]++
				delete(want, i)
			} else {
				n[1]++
			}
		}
		n[2] += len(want)
		res[p.Lang] = n
	}
	for _, lang := range []string{"th", "lo", "km", "my"} {
		n := res[lang]
		precision := float64(n[0]) / float64(n[0]+n[1])
		recall := float64(n[0]) / float64(n[0]+n[2])
		t.Logf("%s: both %d, ICU4X only %d, ICU4C only %d, precision %.4f, recall %.4f", lang, n[0], n[1], n[2], precision, recall)
		if n[0] == 0 || precision < 0.97 || recall < 0.97 {
			t.Errorf("%s: precision %.4f, recall %.4f against ICU4C", lang, precision, recall)
		}
	}
}

// TestThaiWrapsBetweenWords lays out a Thai sentence without spaces in a narrow column: every line starts at a
// word boundary of the dictionary (ภาษา|ไทย|เป็น|ภาษา|ที่|มี|เสียง|วรรณยุกต์), never inside a word, which UAX #14's
// rules alone (class SA taken as AL) cannot find.
func TestThaiWrapsBetweenWords(t *testing.T) {
	f := tarFont(t, "noto-sans-thai.tar", "NotoSansThai-Regular.ttf")
	ts := typeset.New(typeset.NewCollection(f), engine(t))
	text := "ภาษาไทยเป็นภาษาที่มีเสียงวรรณยุกต์"
	words := map[string]bool{"ภาษา": true, "ไทย": true, "เป็น": true, "ที่": true, "มี": true, "เสียง": true, "วรรณยุกต์": true}
	got, err := ts.Layout(context.Background(), text, typeset.Style{Font: f, Size: 10}, typeset.LTR, 60)
	if err != nil {
		t.Fatal(err)
	}
	var joined strings.Builder
	for _, l := range got.Lines {
		joined.WriteString(l.Text)
		if l.Width > 60 {
			t.Errorf("line %q is %.1f pt wide", l.Text, l.Width)
		}
	}
	if joined.String() != text || len(got.Lines) < 3 {
		t.Fatalf("lines %v", got.Lines)
	}
	for _, l := range got.Lines {
		rest := l.Text
		for rest != "" {
			n := 0
			for w := range words {
				if strings.HasPrefix(rest, w) && len(w) > n {
					n = len(w)
				}
			}
			if n == 0 {
				t.Fatalf("line %q does not split into whole words", l.Text)
			}
			rest = rest[n:]
		}
	}
}
