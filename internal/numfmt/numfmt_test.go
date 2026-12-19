package numfmt

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
)

// TestMatchesICU compares every entry of tests/sources/icu/numbers.json, what ICU 78.3 (Node.js 24.21.0
// Intl.NumberFormat, CLDR 48.0) writes, with Format. One difference is known and kept: ICU 78.3's fr_CH data
// (icu4c/source/data/locales/fr_CH.txt) has the group separator "'", which CLDR 48's common/main/fr_CH.xml does not
// have, so CLDR's inherited U+202F (from fr.xml) is written; the entries of fr-CH must differ in that alone.
func TestMatchesICU(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "tests", "sources", "icu", "numbers.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Entries []struct {
			Locale, Value, Style, Currency, Text string
			Decimals                             *int
			Grouping                             bool
		}
	}
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	bad := 0
	for _, e := range f.Entries {
		o := Options{Grouping: e.Grouping, Decimals: -1, Currency: e.Currency}
		if e.Decimals != nil {
			o.Decimals = *e.Decimals
		}
		switch e.Style {
		case "percent":
			o.Style = Percent
		case "currency":
			o.Style = Currency
		}
		got := Resolve(e.Locale).Format(decimal.RequireFromString(e.Value), o)
		want := e.Text
		if e.Locale == "fr-CH" {
			want = strings.ReplaceAll(want, "'", "\u202f")
		}
		if got != want {
			bad++
			if bad <= 40 {
				t.Errorf("%s %s %s %s %v: got %q, ICU %q", e.Locale, e.Style, e.Currency, e.Value, e.Decimals, got, e.Text)
			}
		}
	}
	if bad > 0 {
		t.Errorf("%d of %d differ", bad, len(f.Entries))
	}
}
