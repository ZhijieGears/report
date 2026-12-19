// Package numfmt writes decimal numbers, percentages and amounts of money the way a locale writes them, by the
// number patterns, symbols, numbering systems and currency symbols of CLDR 48 (UTS #35 part 3, "Numbers"): what ICU
// 78's number formatter writes for the same locale and options. The tables come from cldr-json 48.0.0 (internal/numfmt/cldr_data.go).
package numfmt

import (
	"slices"
	"strings"
	"unicode"

	"github.com/shopspring/decimal"
)

type Style int

const (
	Decimal Style = iota
	Percent
	Currency
)

// Options says how: Decimals digits after the separator (rounded half to even), or -1 for the value's own (a
// currency's, for Currency); Grouping writes group separators; Currency is an ISO 4217 code.
type Options struct {
	Style    Style
	Decimals int
	Grouping bool
	Currency string
}

type Locale struct{ l *locale }

// Resolve finds the CLDR locale of a BCP 47 tag: the tag, then the tag with its last subtag dropped, until a
// locale has data, else the root locale (UTS #35 part 1 section 4.4, truncation fallback). Underscores count as
// hyphens; case is ignored.
func Resolve(tag string) Locale {
	tag = strings.ReplaceAll(tag, "_", "-")
	for tag != "" {
		if l := find(tag); l != nil {
			return Locale{l}
		}
		i := strings.LastIndex(tag, "-")
		if i < 0 {
			break
		}
		tag = tag[:i]
	}
	return Locale{find("und")}
}

func (l Locale) ID() string { return l.l.id }

func find(tag string) *locale {
	i, ok := slices.BinarySearchFunc(locales[:], tag, func(l locale, t string) int { return compareFold(l.id, t) })
	if !ok {
		return nil
	}
	return &locales[i]
}

func compareFold(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) }

func parent(id string) string {
	if i, ok := slices.BinarySearchFunc(parents[:], id, func(p [2]string, t string) int { return strings.Compare(p[0], t) }); ok {
		return parents[i][1]
	}
	if i := strings.LastIndex(id, "-"); i > 0 {
		return id[:i]
	}
	if id == "und" {
		return ""
	}
	return "und"
}

// CurrencySymbol is the locale's symbol for a currency, inherited from its parents (UTS #35 part 1 section 4.1.2),
// else the code itself.
func (l Locale) CurrencySymbol(code string) string {
	for id := l.l.id; id != ""; id = parent(id) {
		if i, ok := slices.BinarySearchFunc(symbols[:], id+"|"+code, func(s symbol, k string) int { return strings.Compare(s.key, k) }); ok {
			return symbols[i].symbol
		}
	}
	return code
}

// CurrencyDigits is the number of decimals of a currency (CLDR supplemental currencyData), 2 when not listed. (CLDR 48.0)
func CurrencyDigits(code string) int {
	i, ok := slices.BinarySearchFunc(currencyDigits[:], code, func(c currency, k string) int { return strings.Compare(c.code, k) })
	if ok {
		return currencyDigits[i].digits
	}
	return 2
}

// pattern is a parsed number pattern (UTS #35 part 3 section 3.2).
type pattern struct {
	prefix, suffix         string
	negPrefix, negSuffix   string
	hasNeg                 bool
	primary, secondary     int
	minInt, minFrac, maxFr int
}

func parse(p string) pattern {
	pos, neg, hasNeg := strings.Cut(p, ";")
	var out pattern
	out.prefix, out.suffix = affixes(pos)
	if hasNeg {
		out.hasNeg = true
		out.negPrefix, out.negSuffix = affixes(neg)
	}
	num := number(pos)
	intPart, frac, _ := strings.Cut(num, ".")
	groups := strings.Split(intPart, ",")
	if len(groups) > 1 {
		out.primary = len(groups[len(groups)-1])
		out.secondary = out.primary
		if len(groups) > 2 {
			out.secondary = len(groups[len(groups)-2])
		}
	}
	out.minInt = strings.Count(intPart, "0")
	out.minFrac = strings.Count(frac, "0")
	out.maxFr = strings.Count(frac, "0") + strings.Count(frac, "#")
	return out
}

func isNum(c rune) bool {
	return c == '#' || c == '0' || c == ',' || c == '.' || (c >= '1' && c <= '9')
}

// number is the numeric part of a subpattern; affixes the text around it, with quotes removed (” is a quote). (UTS #35 part 3 section 3.2, CLDR 48.0)
func number(sub string) string {
	start, end := -1, -1
	quoted := false
	for i, c := range sub {
		if c == '\'' {
			quoted = !quoted
			continue
		}
		if !quoted && isNum(c) {
			if start < 0 {
				start = i
			}
			end = i + 1
		}
	}
	if start < 0 {
		return ""
	}
	return sub[start:end]
}

func affixes(sub string) (string, string) {
	var pre, suf strings.Builder
	seen := false
	quoted := false
	rs := []rune(sub)
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		if c == '\'' {
			if i+1 < len(rs) && rs[i+1] == '\'' {
				i++
			} else {
				quoted = !quoted
				continue
			}
		} else if !quoted && isNum(c) {
			seen = true
			continue
		}
		if seen {
			suf.WriteRune(c)
		} else {
			pre.WriteRune(c)
		}
	}
	return pre.String(), suf.String()
}

// Format writes a decimal number (its text as the strconv or shopspring/decimal syntax reads it). (UTS #35 part 3 section 3.2, CLDR 48.0)
func (l Locale) Format(v decimal.Decimal, o Options) string {
	d := l.l
	var p pattern
	symbol := ""
	switch o.Style {
	case Percent:
		p = parse(d.percentPat)
		v = v.Shift(2)
		if o.Decimals < 0 {
			o.Decimals = 0
		}
	case Currency:
		symbol = l.CurrencySymbol(o.Currency)
		pat := d.currencyPat
		if d.currencyAlphaPat != "" && symbolTouchesLetter(symbol, d.currencyPat) {
			pat = d.currencyAlphaPat
		}
		p = parse(pat)
		if o.Decimals < 0 {
			o.Decimals = CurrencyDigits(o.Currency)
		}
	case Decimal:
		p = parse(d.decimalPat)
	}
	if o.Decimals < 0 {
		o.Decimals = max(0, -int(v.Exponent()))
	}
	v = v.RoundBank(int32(o.Decimals)) //nolint:gosec // at most 20 decimals
	group, sep := d.group, d.decimal
	if o.Style == Currency {
		group, sep = d.currencyGroup, d.currencyDecimal
	}
	neg := v.Sign() < 0
	digits := v.Abs().StringFixedBank(int32(o.Decimals)) //nolint:gosec // as above
	intPart, frac, _ := strings.Cut(digits, ".")
	for len(intPart) < max(p.minInt, 1) {
		intPart = "0" + intPart
	}
	var b strings.Builder
	if o.Grouping && p.primary > 0 && len(intPart) >= p.primary+d.minGrouping {
		groups := []string{intPart[len(intPart)-p.primary:]}
		rest := intPart[:len(intPart)-p.primary]
		for len(rest) > p.secondary {
			groups = append(groups, rest[len(rest)-p.secondary:])
			rest = rest[:len(rest)-p.secondary]
		}
		if rest != "" {
			groups = append(groups, rest)
		}
		slices.Reverse(groups)
		intPart = strings.Join(groups, "\x00")
	}
	digitsOf := []rune(d.digits)
	for _, c := range intPart {
		if c == 0 {
			b.WriteString(group)
		} else {
			b.WriteRune(digitsOf[c-'0'])
		}
	}
	if frac != "" {
		b.WriteString(sep)
		for _, c := range frac {
			b.WriteRune(digitsOf[c-'0'])
		}
	}
	num := b.String()
	prefix, suffix := p.prefix, p.suffix
	if neg {
		if p.hasNeg {
			prefix, suffix = p.negPrefix, p.negSuffix
		} else {
			prefix = "-" + prefix
		}
	}
	return l.affix(prefix, symbol) + num + l.affix(suffix, symbol)
}

// affix replaces the special characters of an affix (UTS #35 part 3 section 3.2): ¤ the currency symbol, % the
// percent sign, - the minus sign, + the plus sign.
func (l Locale) affix(a, symbol string) string {
	var b strings.Builder
	for _, c := range a {
		switch c {
		case '¤':
			b.WriteString(symbol)
		case '%':
			b.WriteString(l.l.percent)
		case '-':
			b.WriteString(l.l.minus)
		case '+':
			b.WriteString(l.l.plus)
		default:
			b.WriteRune(c)
		}
	}
	return b.String()
}

// symbolTouchesLetter reports whether the currency symbol, where the pattern puts it next to the number, ends (or
// starts) with a letter: CLDR then uses the alphaNextToNumber pattern (UTS #35 part 3 section 4.3).
func symbolTouchesLetter(symbol, pat string) bool {
	pos, _, _ := strings.Cut(pat, ";")
	i := strings.Index(pos, "¤")
	if i < 0 || symbol == "" {
		return false
	}
	rs := []rune(symbol)
	rest := pos[i+len("¤"):]
	if rest != "" && isNum([]rune(rest)[0]) {
		return unicode.IsLetter(rs[len(rs)-1])
	}
	before := []rune(pos[:i])
	if len(before) > 0 && isNum(before[len(before)-1]) {
		return unicode.IsLetter(rs[0])
	}
	return false
}
