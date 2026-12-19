// Command gen writes internal/numfmt/cldr_data.go from cldr-json 48.0.0 (the npm packages cldr-numbers-full and
// cldr-core, Unicode License v3): each locale's default numbering system, its number symbols and its decimal,
// percent and currency patterns, the currency symbols where a locale differs from its parent, the explicit parent
// locales, and the currencies' decimal digits. go generate ./internal/numfmt/ runs it; the archives are pinned by
// sha256 and cached in the user cache directory.
package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"go/format"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

var archives = []struct{ name, url, sha256 string }{
	{"numbers", "https://registry.npmjs.org/cldr-numbers-full/-/cldr-numbers-full-48.0.0.tgz", "d3d12515b0f6f7c4b5f82586b52b16164a0cffbf4d45a9f2bd894380a96b1cb3"},
	{"core", "https://registry.npmjs.org/cldr-core/-/cldr-core-48.0.0.tgz", "3b739a175e47e50905050a34612584fd5590c9352b11f36e3498eacff1c9aa94"},
}

func main() {
	if err := run(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func fetch(url, sum string) ([]byte, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "gears", "data", sum)
	if b, err := os.ReadFile(path); err == nil { //nolint:gosec // the user cache directory, named by a pinned sha256
		return check(b, sum)
	}
	c := &http.Client{Timeout: 5 * time.Minute}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Claude-Code")
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	if b, err = check(b, sum); err != nil {
		return nil, err
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	return b, os.WriteFile(path, b, 0o600)
}

func check(b []byte, sum string) ([]byte, error) {
	got := sha256.Sum256(b)
	if hex.EncodeToString(got[:]) != sum {
		return nil, fmt.Errorf("sha256 %x, want %s", got, sum)
	}
	return b, nil
}

func files(b []byte) (map[string][]byte, error) {
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	out := map[string][]byte{}
	r := tar.NewReader(z)
	for {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		if h.Typeflag == tar.TypeReg && strings.HasSuffix(h.Name, ".json") {
			if out[h.Name], err = io.ReadAll(io.LimitReader(r, 16<<20)); err != nil {
				return nil, err
			}
		}
	}
}

type numbers struct {
	Main map[string]struct {
		Numbers map[string]json.RawMessage `json:"numbers"`
	} `json:"main"`
}

type currencies struct {
	Main map[string]struct {
		Numbers struct {
			Currencies map[string]struct {
				Symbol string `json:"symbol"`
			} `json:"currencies"`
		} `json:"numbers"`
	} `json:"main"`
}

type locale struct {
	id, digits, decimal, group, minus, plus, percent      string
	currencyDecimal, currencyGroup                        string
	decimalPat, percentPat, currencyPat, currencyAlphaPat string
	minGrouping                                           int
}

func run(out string) error {
	all := map[string][]byte{}
	for _, a := range archives {
		b, err := fetch(a.url, a.sha256)
		if err != nil {
			return err
		}
		fs, err := files(b)
		if err != nil {
			return err
		}
		for k, v := range fs {
			all[a.name+":"+k] = v
		}
	}
	var sys struct {
		Supplemental struct {
			NumberingSystems map[string]system `json:"numberingSystems"`
		} `json:"supplemental"`
	}
	if err := json.Unmarshal(all["core:package/supplemental/numberingSystems.json"], &sys); err != nil {
		return err
	}
	var parents struct {
		Supplemental struct {
			ParentLocales struct {
				ParentLocale map[string]string `json:"parentLocale"`
			} `json:"parentLocales"`
		} `json:"supplemental"`
	}
	if err := json.Unmarshal(all["core:package/supplemental/parentLocales.json"], &parents); err != nil {
		return err
	}
	var cur struct {
		Supplemental struct {
			CurrencyData struct {
				Fractions map[string]struct {
					Digits string `json:"_digits"`
				} `json:"fractions"`
			} `json:"currencyData"`
		} `json:"supplemental"`
	}
	if err := json.Unmarshal(all["core:package/supplemental/currencyData.json"], &cur); err != nil {
		return err
	}
	var locales []locale
	symbols := map[string]map[string]string{}
	for name, b := range all {
		id, ok := strings.CutPrefix(name, "numbers:package/main/")
		if !ok {
			continue
		}
		id, file := filepath.Split(id)
		id = strings.TrimSuffix(id, "/")
		switch file {
		case "numbers.json":
			var n numbers
			if err := json.Unmarshal(b, &n); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			l, err := readLocale(id, n.Main[id].Numbers, sys.Supplemental.NumberingSystems)
			if err != nil {
				return fmt.Errorf("%s: %w", id, err)
			}
			locales = append(locales, l)
		case "currencies.json":
			var c currencies
			if err := json.Unmarshal(b, &c); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			symbols[id] = map[string]string{}
			for code, v := range c.Main[id].Numbers.Currencies {
				if v.Symbol != "" {
					symbols[id][code] = v.Symbol
				}
			}
		}
	}
	slices.SortFunc(locales, func(a, b locale) int { return strings.Compare(a.id, b.id) })
	parent := func(id string) string {
		if p, ok := parents.Supplemental.ParentLocales.ParentLocale[id]; ok {
			return p
		}
		if i := strings.LastIndex(id, "-"); i > 0 {
			return id[:i]
		}
		if id == "und" {
			return ""
		}
		return "und"
	}
	resolved := func(id, code string) string {
		for p := parent(id); p != ""; p = parent(p) {
			if s, ok := symbols[p][code]; ok {
				return s
			}
		}
		return code
	}
	var b strings.Builder
	b.WriteString("// Code generated by internal/numfmt/gen from cldr-json 48.0.0 (Unicode License v3); DO NOT EDIT.\n\npackage numfmt\n\n")
	b.WriteString("var locales = [...]locale{\n")
	for _, l := range locales {
		fmt.Fprintf(&b, "\t{%q, %q, %q, %q, %q, %q, %q, %q, %q, %q, %q, %q, %q, %d},\n", l.id, l.digits, l.decimal, l.group, l.minus, l.plus, l.percent, l.currencyDecimal, l.currencyGroup, l.decimalPat, l.percentPat, l.currencyPat, l.currencyAlphaPat, l.minGrouping)
	}
	b.WriteString("}\n\nvar parents = [...][2]string{\n")
	for _, k := range slices.Sorted(func(yield func(string) bool) {
		for k := range parents.Supplemental.ParentLocales.ParentLocale {
			if !yield(k) {
				return
			}
		}
	}) {
		fmt.Fprintf(&b, "\t{%q, %q},\n", k, parents.Supplemental.ParentLocales.ParentLocale[k])
	}
	b.WriteString("}\n\nvar symbols = [...]symbol{\n")
	var keys []string
	for id, m := range symbols {
		for code, s := range m {
			if id == "und" || s != resolved(id, code) {
				keys = append(keys, id+"|"+code)
			}
		}
	}
	slices.Sort(keys)
	for _, k := range keys {
		id, code, _ := strings.Cut(k, "|")
		fmt.Fprintf(&b, "\t{%q, %q},\n", id+"|"+code, symbols[id][code])
	}
	b.WriteString("}\n\nvar currencyDigits = [...]currency{\n")
	for _, code := range slices.Sorted(func(yield func(string) bool) {
		for k := range cur.Supplemental.CurrencyData.Fractions {
			if !yield(k) {
				return
			}
		}
	}) {
		d, err := strconv.Atoi(cur.Supplemental.CurrencyData.Fractions[code].Digits)
		if err != nil {
			return fmt.Errorf("currency %s: %w", code, err)
		}
		fmt.Fprintf(&b, "\t{%q, %d},\n", code, d)
	}
	b.WriteString("}\n")
	src, err := format.Source([]byte(b.String()))
	if err != nil {
		return err
	}
	return os.WriteFile(out, src, 0o600) //nolint:gosec // the file go generate names
}

// system is a numbering system of CLDR's supplemental numberingSystems.json. (CLDR 48.0)
type system struct {
	Digits string `json:"_digits"`
}

func readLocale(id string, n map[string]json.RawMessage, systems map[string]system) (locale, error) {
	var system string
	if err := json.Unmarshal(n["defaultNumberingSystem"], &system); err != nil {
		return locale{}, err
	}
	var symbols map[string]string
	if err := json.Unmarshal(n["symbols-numberSystem-"+system], &symbols); err != nil {
		return locale{}, err
	}
	var dec, pct struct {
		Standard string `json:"standard"`
	}
	var cur struct {
		Standard string `json:"standard"`
		Alpha    string `json:"standard-alphaNextToNumber"`
	}
	for k, v := range map[string]any{"decimalFormats": &dec, "percentFormats": &pct, "currencyFormats": &cur} {
		if err := json.Unmarshal(n[k+"-numberSystem-"+system], v); err != nil {
			return locale{}, fmt.Errorf("%s: %w", k, err)
		}
	}
	var minGrouping string
	_ = json.Unmarshal(n["minimumGroupingDigits"], &minGrouping)
	mg, err := strconv.Atoi(minGrouping)
	if err != nil {
		mg = 1
	}
	digits := systems[system].Digits
	if len([]rune(digits)) != 10 {
		return locale{}, fmt.Errorf("numbering system %s has no decimal digits", system)
	}
	return locale{
		id: id, digits: digits, decimal: symbols["decimal"], group: symbols["group"], minus: symbols["minusSign"], plus: symbols["plusSign"],
		percent: symbols["percentSign"], currencyDecimal: or(symbols["currencyDecimal"], symbols["decimal"]),
		currencyGroup: or(symbols["currencyGroup"], symbols["group"]), decimalPat: dec.Standard, percentPat: pct.Standard,
		currencyPat: cur.Standard, currencyAlphaPat: cur.Alpha, minGrouping: mg,
	}, nil
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
