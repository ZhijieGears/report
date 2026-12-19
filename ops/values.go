package ops

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shopspring/decimal"

	"github.com/ZhijieGears/report/gen"
	"github.com/ZhijieGears/report/internal/numfmt"
)

// DateFormatter writes dates by a locale's format or an LDML pattern: the calendar Gear's formatDateText. (github.com/ZhijieGears/calendar contract/openapi.yaml)
type DateFormatter interface {
	FormatDate(ctx context.Context, locale, format, value string) (string, error)
}

// row is one row of data, its cells as given (absent cells are empty). (contract/openapi.yaml)
type row []gen.NilString

func (r row) cell(i int) (string, bool) {
	if i >= len(r) || r[i].Null {
		return "", false
	}
	return r[i].Value, r[i].Value != ""
}

// isDecimal reports a decimal number as Column.type number takes it: an optional sign, digits with an optional full
// stop and digits, at most 38 digits (contract/openapi.yaml).
func isDecimal(v string) bool {
	if s := strings.TrimPrefix(v, "+"); s != v {
		v = s
	} else {
		v = strings.TrimPrefix(v, "-")
	}
	digits, dots := 0, 0
	for _, c := range v {
		switch {
		case c >= '0' && c <= '9':
			digits++
		case c == '.':
			dots++
		default:
			return false
		}
	}
	return digits > 0 && digits <= 38 && dots <= 1
}

// shaped reports whether v has the shape of the layout, a digit where it has 9 and the same character elsewhere.
func shaped(v, layout string) bool {
	if len(v) != len(layout) {
		return false
	}
	for i := range len(v) {
		if layout[i] == '9' {
			if v[i] < '0' || v[i] > '9' {
				return false
			}
		} else if v[i] != layout[i] {
			return false
		}
	}
	return true
}

// checkRow checks each cell against its column's type (contract/openapi.yaml, Column).
func checkRow(m *model, r row, n int) error {
	if len(r) > len(m.columns) {
		return &RequestError{Code: CodeInvalidData, Detail: fmt.Sprintf("/data/rows/%d: %d cells for %d columns", n, len(r), len(m.columns))}
	}
	for i, c := range m.columns {
		v, ok := r.cell(i)
		if !ok {
			continue
		}
		bad := ""
		switch c.typ {
		case gen.ColumnTypeText:
			if utf8.RuneCountInString(v) > MaxCellText {
				bad = fmt.Sprintf("more than %d characters", MaxCellText)
			} else if !utf8.ValidString(v) {
				bad = "not UTF-8"
			}
		case gen.ColumnTypeNumber:
			if !isDecimal(v) {
				bad = "not a decimal number"
			}
		case gen.ColumnTypeDate:
			if !shaped(v, "9999-99-99") || !validTime("2006-01-02", v) {
				bad = "not a date YYYY-MM-DD"
			}
		case gen.ColumnTypeDatetime:
			if !(shaped(v, "9999-99-99T99:99") && validTime("2006-01-02T15:04", v)) && !(shaped(v, "9999-99-99T99:99:99") && validTime("2006-01-02T15:04:05", v)) {
				bad = "not a date and time YYYY-MM-DDThh:mm[:ss]"
			}
		case gen.ColumnTypeImage:
		}
		if bad != "" {
			return &RequestError{Code: CodeInvalidData, Detail: fmt.Sprintf("/data/rows/%d/%d: column %q: %s", n, i, c.name, bad)}
		}
	}
	return nil
}

func validTime(layout, v string) bool {
	_, err := time.Parse(layout, v)
	return err == nil
}

type acc struct {
	rows   int
	fields []fieldAcc
	closed bool
}

type fieldAcc struct {
	n        int
	sum      decimal.Decimal
	min, max string
	minD     decimal.Decimal
	maxD     decimal.Decimal
}

func newAcc(columns int) *acc { return &acc{fields: make([]fieldAcc, columns)} }

func (a *acc) add(m *model, r row) {
	a.rows++
	for i, c := range m.columns {
		if v, ok := r.cell(i); ok {
			a.fields[i].add(c.typ, v)
		}
	}
}

func (f *fieldAcc) add(typ gen.ColumnType, v string) {
	switch typ {
	case gen.ColumnTypeNumber:
		d := decimal.RequireFromString(v)
		f.sum = f.sum.Add(d)
		if f.n == 0 || d.LessThan(f.minD) {
			f.minD, f.min = d, v
		}
		if f.n == 0 || d.GreaterThan(f.maxD) {
			f.maxD, f.max = d, v
		}
	case gen.ColumnTypeDate, gen.ColumnTypeDatetime:
		if f.n == 0 || v < f.min {
			f.min = v
		}
		if f.n == 0 || v > f.max {
			f.max = v
		}
	case gen.ColumnTypeText, gen.ColumnTypeImage:
		return
	}
	f.n++
}

// value is what a total comes to: a number (the sum, count or average) or, for min and max, the cell as written;
// false when there are no values. (contract/openapi.yaml)
func (a *acc) value(t *total, decimals int) (string, bool) {
	if t.field < 0 {
		return valueOf(t.fn, a.rows, nil, decimals)
	}
	return valueOf(t.fn, a.rows, &a.fields[t.field], decimals)
}

func valueOf(fn gen.TotalFn, rows int, f *fieldAcc, decimals int) (string, bool) {
	switch fn {
	case gen.TotalFnCount:
		if f == nil {
			return fmt.Sprint(rows), true
		}
		return fmt.Sprint(f.n), true
	case gen.TotalFnSum:
		// A sum keeps the most decimals its values were written with (shopspring/decimal v1.6.0 Add keeps the
		// smaller exponent), so 12.50 + 25.00 is 37.50.
		return f.sum.StringFixed(max(0, -f.sum.Exponent())), true
	case gen.TotalFnAvg:
		if f.n == 0 {
			return "", false
		}
		return f.sum.DivRound(decimal.NewFromInt(int64(f.n)), int32(decimals+20)).RoundBank(int32(decimals)).StringFixedBank(int32(decimals)), true //nolint:gosec // at most 20 decimals
	case gen.TotalFnMin:
		return f.min, f.n > 0
	case gen.TotalFnMax:
		return f.max, f.n > 0
	}
	return "", false
}

type formatter struct {
	ctx   context.Context
	m     *model
	dates DateFormatter
	cache map[[2]string]string
}

// typeOf is the type a part's value has: a field's column type, a count's number, min and max their field's. (contract/openapi.yaml)
func (m *model) typeOf(p part) gen.ColumnType {
	switch {
	case p.field >= 0:
		return m.columns[p.field].typ
	case p.total != nil && (p.total.fn == gen.TotalFnMin || p.total.fn == gen.TotalFnMax):
		return m.columns[p.total.field].typ
	case p.total != nil:
		return gen.ColumnTypeNumber
	case p.page != "":
		return gen.ColumnTypeNumber
	}
	return gen.ColumnTypeText
}

// format writes a value of a type by the element's format; numbers default to the number style with their own
// decimals, dates to the locale's medium date (and time) format. (contract/openapi.yaml)
func (f *formatter) format(v string, typ gen.ColumnType, e element) (string, error) {
	if v == "" {
		return "", nil
	}
	st := gen.FormatStyle("")
	if e.hasFormat {
		st = e.format.Style.Or("")
	}
	if st == "" {
		switch typ {
		case gen.ColumnTypeNumber:
			st = gen.FormatStyleNumber
		case gen.ColumnTypeDate:
			st = gen.FormatStyleDate
		case gen.ColumnTypeDatetime:
			st = gen.FormatStyleDatetime
		case gen.ColumnTypeText, gen.ColumnTypeImage:
			st = gen.FormatStylePlain
		}
	}
	switch st {
	case gen.FormatStyleNumber, gen.FormatStylePercent, gen.FormatStyleCurrency:
		if typ != gen.ColumnTypeNumber {
			return "", invalid(e.pointer+"/format/style", "%s formats numbers; the value is %s", st, typ)
		}
		o := numfmt.Options{Decimals: e.format.Decimals.Or(-1), Grouping: !e.hasFormat || e.format.Grouping.Or(true)}
		if st == gen.FormatStylePercent {
			o.Style = numfmt.Percent
		}
		if st == gen.FormatStyleCurrency {
			o.Style = numfmt.Currency
			if !e.format.Currency.Set {
				return "", invalid(e.pointer+"/format/currency", "currency format needs a currency")
			}
			o.Currency = e.format.Currency.Value
		}
		d, err := decimal.NewFromString(v)
		if err != nil {
			return v, nil //nolint:nilerr // a computed value always parses; keep the text otherwise
		}
		return f.m.num.Format(d, o), nil
	case gen.FormatStyleDate, gen.FormatStyleDatetime:
		if typ != gen.ColumnTypeDate && typ != gen.ColumnTypeDatetime {
			return "", invalid(e.pointer+"/format/style", "%s formats dates; the value is %s", st, typ)
		}
		pattern := "medium"
		if e.hasFormat && e.format.DateFormat.Set {
			pattern = e.format.DateFormat.Value
		}
		if st == gen.FormatStyleDatetime && typ == gen.ColumnTypeDate {
			v += "T00:00"
		}
		if st == gen.FormatStyleDate && typ == gen.ColumnTypeDatetime {
			v = v[:10]
		}
		key := [2]string{pattern + "|" + string(st), v}
		if s, ok := f.cache[key]; ok {
			return s, nil
		}
		s, err := f.dates.FormatDate(f.ctx, f.m.locale, pattern, v)
		if err != nil {
			return "", err
		}
		if len(f.cache) > 100_000 {
			clear(f.cache)
		}
		f.cache[key] = s
		return s, nil
	case gen.FormatStylePlain:
	}
	return v, nil
}
