package ops

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/ZhijieGears/report/gen"
)

// cell accumulates the measure over the rows of one crosstab cell (or total).
type cell struct {
	rows int
	f    fieldAcc
}

func (c *cell) add(m *model, t *total, r row) {
	c.rows++
	if t.field >= 0 {
		if v, ok := r.cell(t.field); ok {
			c.f.add(m.columns[t.field].typ, v)
		}
	}
}

// crosstab reads every row into the cells (the only part of a report that holds more than a page: one
// accumulator per non-empty cell, at most MaxCrossCells), then lays the table out in slices of columns that fit
// the page's width, each slice running down as many pages as its rows need with its column headers repeated.
func (s *stream) crosstab() error {
	m := s.m
	ct := m.cross
	measure, _ := m.total(ct.Measure, "/definition/crosstab/measure", kindDetail, -1)
	rowCols := make([]int, len(ct.Rows))
	for i, r := range ct.Rows {
		rowCols[i] = m.byName[r]
	}
	colCol := m.byName[ct.Column]
	rowIndex := map[string]int{}
	var rowKeys [][]string
	colIndex := map[string]int{}
	var colKeys []string
	cells := map[[2]int]*cell{}
	rowTotals := map[int]*cell{}
	colTotals := map[int]*cell{}
	grand := &cell{}
	for {
		r, ok := s.rows.Next()
		if !ok {
			break
		}
		if err := checkRow(m, r, s.n); err != nil {
			return err
		}
		s.n++
		if err := s.checkTime(); err != nil {
			return err
		}
		key := make([]string, len(rowCols))
		for i, c := range rowCols {
			key[i], _ = r.cell(c)
		}
		k := strings.Join(key, "\x00")
		ri, ok := rowIndex[k]
		if !ok {
			ri = len(rowKeys)
			rowIndex[k] = ri
			rowKeys = append(rowKeys, key)
		}
		cv, _ := r.cell(colCol)
		ci, ok := colIndex[cv]
		if !ok {
			if len(colKeys) >= MaxCrossColumns {
				return &RequestError{Code: CodeTooLarge, Detail: fmt.Sprintf("the crosstab has more than %d columns", MaxCrossColumns)}
			}
			ci = len(colKeys)
			colIndex[cv] = ci
			colKeys = append(colKeys, cv)
		}
		c := cells[[2]int{ri, ci}]
		if c == nil {
			if len(cells) >= MaxCrossCells {
				return &RequestError{Code: CodeTooLarge, Detail: fmt.Sprintf("the crosstab has more than %d cells", MaxCrossCells)}
			}
			c = &cell{}
			cells[[2]int{ri, ci}] = c
		}
		c.add(m, measure, r)
		s.report.add(m, r)
		if rowTotals[ri] == nil {
			rowTotals[ri] = &cell{}
		}
		rowTotals[ri].add(m, measure, r)
		if colTotals[ci] == nil {
			colTotals[ci] = &cell{}
		}
		colTotals[ci].add(m, measure, r)
		grand.add(m, measure, r)
	}
	order := make([]int, len(colKeys))
	for i := range order {
		order[i] = i
	}
	if ct.ColumnOrder.Or(gen.CrosstabColumnOrderData) == gen.CrosstabColumnOrderAscending {
		typ := m.columns[colCol].typ
		slices.SortStableFunc(order, func(a, b int) int { return compareValues(typ, colKeys[a], colKeys[b]) })
	}
	return s.crossLayout(measure, rowCols, colCol, rowKeys, colKeys, order, cells, rowTotals, colTotals, grand)
}

// compareValues orders numbers and dates by value and text by code point.
func compareValues(typ gen.ColumnType, a, b string) int {
	if typ == gen.ColumnTypeNumber && a != "" && b != "" {
		return decimal.RequireFromString(a).Cmp(decimal.RequireFromString(b))
	}
	return cmp.Compare(a, b)
}

func (s *stream) crossLayout(measure *total, rowCols []int, colCol int, rowKeys [][]string, colKeys []string, order []int,
	cells map[[2]int]*cell, rowTotals, colTotals map[int]*cell, grand *cell) error {
	m := s.m
	ct := m.cross
	totals := ct.Totals.Or(true)
	label := ct.TotalLabel.Or("Total")
	rhW := ct.RowHeaderWidthMm.Or(40) * mm
	cW := ct.CellWidthMm.Or(25) * mm
	rH := ct.RowHeightMm.Or(7) * mm
	width := m.pageW - m.left - m.right
	headers := float64(len(rowCols)) * rhW
	per := int((width - headers) / cW)
	if per < 1 {
		return invalid("/definition/crosstab", "the row headers leave no room for a column on the page")
	}
	grid := gen.Style{Border: gen.NewOptBorder(gen.Border{WidthPt: gen.NewOptFloat64(0.5)}), PaddingMm: gen.NewOptFloat64(1), Valign: gen.NewOptStyleValign(gen.StyleValignMiddle)}
	headStyle, err := resolveStyle(s.l.env.Fonts, m.base, gen.NewOptStyle(merge(grid, ct.HeaderStyle.Or(gen.Style{}), true)), "/definition/crosstab/header_style", false)
	if err != nil {
		return err
	}
	cellBase := merge(grid, ct.CellStyle.Or(gen.Style{}), false)
	if !cellBase.Align.Set {
		cellBase.Align = gen.NewOptStyleAlign(gen.StyleAlignEnd)
	}
	cellStyle, err := resolveStyle(s.l.env.Fonts, m.base, gen.NewOptStyle(cellBase), "/definition/crosstab/cell_style", false)
	if err != nil {
		return err
	}
	var format gen.Format
	hasFormat := ct.Format.Set
	if hasFormat {
		format = ct.Format.Value
	}
	cellText := func(c *cell) (string, error) {
		if c == nil {
			return "", nil
		}
		var f *fieldAcc
		if measure.field >= 0 {
			f = &c.f
		}
		decimals := -1
		if hasFormat {
			decimals = format.Decimals.Or(-1)
		}
		v, ok := valueOf(measure.fn, c.rows, f, decimals)
		if !ok {
			return "", nil
		}
		return s.l.f.format(v, m.typeOf(part{field: -1, total: measure}), element{pointer: "/definition/crosstab/format", format: format, hasFormat: hasFormat})
	}
	headText := func(col int, v string) (string, error) {
		return s.l.f.format(v, m.columns[col].typ, element{pointer: "/definition/crosstab"})
	}
	el := func(x, w float64, st style, text string) element {
		if m.rtl {
			x = width - x - w
		}
		return element{kind: gen.ElementKindText, x: x, w: w, h: rH, style: st, parts: []part{{field: -1, text: text}}, stretch: true}
	}
	cols := slices.Clone(order)
	if totals {
		cols = append(cols, -1)
	}
	for start := 0; start < len(cols); start += per {
		slice := cols[start:min(start+per, len(cols))]
		head := &band{pointer: "/definition/crosstab", height: rH}
		x := 0.0
		for i := range rowCols {
			head.elements = append(head.elements, el(x, rhW, headStyle, ct.Rows[i]))
			x += rhW
		}
		for _, c := range slice {
			t := label
			if c >= 0 {
				var err error
				if t, err = headText(colCol, colKeys[c]); err != nil {
					return err
				}
			}
			head.elements = append(head.elements, el(x, cW, headStyle, t))
			x += cW
		}
		hb, err := s.l.layoutBand(head, eval{kind: kindDetail})
		if err != nil {
			return err
		}
		hb.keep, hb.repeat, hb.newPage = true, 0, start > 0
		if err := s.p.add(hb); err != nil {
			return err
		}
		rowsOut := len(rowKeys)
		if totals {
			rowsOut++
		}
		for ri := range rowsOut {
			b := &band{pointer: "/definition/crosstab", height: rH}
			x := 0.0
			for i := range rowCols {
				t := ""
				switch {
				case ri == len(rowKeys) && i == 0:
					t = label
				case ri < len(rowKeys):
					var err error
					if t, err = headText(rowCols[i], rowKeys[ri][i]); err != nil {
						return err
					}
				}
				b.elements = append(b.elements, el(x, rhW, headStyle, t))
				x += rhW
			}
			for _, c := range slice {
				var cl *cell
				switch {
				case ri == len(rowKeys) && c < 0:
					cl = grand
				case ri == len(rowKeys):
					cl = colTotals[c]
				case c < 0:
					cl = rowTotals[ri]
				default:
					cl = cells[[2]int{ri, c}]
				}
				t, err := cellText(cl)
				if err != nil {
					return err
				}
				b.elements = append(b.elements, el(x, cW, cellStyle, t))
				x += cW
			}
			blk, err := s.l.layoutBand(b, eval{kind: kindDetail})
			if err != nil {
				return err
			}
			if err := s.p.add(blk); err != nil {
				return err
			}
		}
		if err := s.p.add(&block{repeat: -1, end: 0}); err != nil {
			return err
		}
	}
	if m.summary != nil {
		b, err := s.l.layoutBand(m.summary, s.eval(kindSummary, nil))
		if err != nil {
			return err
		}
		return s.p.add(b)
	}
	return nil
}

// merge lays a style over defaults; header text is bold unless the style says otherwise.
func merge(def, s gen.Style, header bool) gen.Style {
	out := s
	if !out.Border.Set {
		out.Border = def.Border
	}
	if !out.PaddingMm.Set {
		out.PaddingMm = def.PaddingMm
	}
	if !out.Valign.Set {
		out.Valign = def.Valign
	}
	if header && !out.Bold.Set {
		out.Bold = gen.NewOptBool(true)
	}
	return out
}
