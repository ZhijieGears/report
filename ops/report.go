package ops

import (
	"bytes"
	"context"
	"io"

	"github.com/ZhijieGears/report/gen"
	"github.com/ZhijieGears/report/internal/pdf"
)

// Rows gives the rows of a report one at a time; Peek looks ahead without taking (the report looks ahead no
// further than its widows setting).
type Rows interface {
	Next() ([]gen.NilString, bool)
	Peek(k int) ([]gen.NilString, bool)
}

type sliceRows struct {
	rows [][]gen.NilString
	i    int
}

func (s *sliceRows) Next() ([]gen.NilString, bool) {
	if s.i >= len(s.rows) {
		return nil, false
	}
	s.i++
	return s.rows[s.i-1], true
}

func (s *sliceRows) Peek(k int) ([]gen.NilString, bool) {
	if s.i+k >= len(s.rows) {
		return nil, false
	}
	return s.rows[s.i+k], true
}

// RenderReport lays out a report as PDF.
func RenderReport(ctx context.Context, env Env, req *gen.ReportRequest) (*gen.ReportResult, error) {
	m, err := compile(env.Fonts, req)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	pages, warns, err := Render(ctx, env, m, &sliceRows{rows: req.Data.Rows}, &buf)
	if err != nil {
		return nil, err
	}
	return &gen.ReportResult{Pdf: buf.Bytes(), Pages: pages, Warnings: warns}, nil
}

// Model is a definition checked against its data's columns.
type Model = *model

// Compile checks a definition against its data's columns, for Render.
func Compile(env Env, req *gen.ReportRequest) (Model, error) { return compile(env.Fonts, req) }

// Render streams the rows through the report into w, holding at most a page of laid out bands and a few rows of
// look-ahead; it gives the number of pages and the warnings.
func Render(ctx context.Context, env Env, m Model, rows Rows, w io.Writer) (int, []gen.Warning, error) {
	doc := pdf.New(w, "report")
	warn := &warnings{}
	defs := &deferrals{groups: make([][]func() error, len(m.groups))}
	l := &layouter{ctx: ctx, env: env, m: m, doc: doc, warn: warn, deferred: defs,
		f: &formatter{ctx: ctx, m: m, dates: env.Dates, cache: map[[2]string]string{}}}
	s := &stream{l: l, m: m, rows: rows, report: newAcc(len(m.columns)), groups: make([]*acc, len(m.groups))}
	l.maxBand = m.pageH - m.top - m.bottom
	for _, b := range []*band{m.pageHead, m.colHead, m.pageFoot} {
		if b != nil {
			l.maxBand -= b.height
		}
	}
	if l.maxBand <= 0 {
		return 0, nil, invalid("/definition", "the page header, column header and page footer leave no room for the body")
	}
	var title *block
	if m.title != nil {
		first, _ := rows.Peek(0)
		var err error
		if title, err = l.layoutBand(m.title, s.eval(kindTitle, row(first))); err != nil {
			return 0, nil, err
		}
		l.maxBand -= title.height
	}
	s.p = newPaginator(l, title)
	var err error
	if m.cross != nil {
		err = s.crosstab()
	} else {
		err = s.run()
	}
	if err != nil {
		return 0, nil, err
	}
	if err := s.p.finish(); err != nil {
		return 0, nil, err
	}
	for _, f := range defs.end {
		if err := f(); err != nil {
			return 0, nil, err
		}
	}
	if err := doc.Close(); err != nil {
		return 0, nil, err
	}
	return doc.Pages(), warn.list(), nil
}

// stream walks the rows: group breaks, totals and the bands of each row.
type stream struct {
	l      *layouter
	m      *model
	p      *paginator
	rows   Rows
	report *acc
	groups []*acc
	n      int
	// together counts the open groups that keep together; inGroup the detail rows of the innermost open group.
	together int
	inGroup  int
}

func (s *stream) eval(kind bandKind, r row) eval {
	return eval{kind: kind, row: r, report: s.report, groups: s.groups}
}

func (s *stream) checkTime() error {
	if s.n%256 == 0 {
		if err := s.l.ctx.Err(); err != nil {
			return err
		}
	}
	return nil
}

// sameGroups reports whether two rows are in the same instance of group level and every group outside it.
func (s *stream) sameGroups(a, b row, level int) bool {
	for g := 0; g <= level; g++ {
		f := s.m.groups[g].field
		va, _ := a.cell(f)
		vb, _ := b.cell(f)
		if va != vb {
			return false
		}
	}
	return true
}

func (s *stream) run() error {
	m := s.m
	var prev row
	for {
		next, ok := s.rows.Next()
		r := row(next)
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
		level := 0
		if prev != nil {
			level = len(m.groups)
			for g := range m.groups {
				if !s.sameGroups(prev, r, g) {
					level = g
					break
				}
			}
			if err := s.closeGroups(level, prev); err != nil {
				return err
			}
		}
		for g := level; g < len(m.groups); g++ {
			if err := s.openGroup(g, r); err != nil {
				return err
			}
		}
		s.report.add(m, r)
		for _, a := range s.groups {
			a.add(m, r)
		}
		if err := s.detail(r); err != nil {
			return err
		}
		prev = r
	}
	if prev != nil {
		if err := s.closeGroups(0, prev); err != nil {
			return err
		}
	}
	for _, a := range []*acc{s.report} {
		a.closed = true
	}
	if m.summary != nil {
		b, err := s.l.layoutBand(m.summary, s.eval(kindSummary, prev))
		if err != nil {
			return err
		}
		if err := s.p.add(b); err != nil {
			return err
		}
	}
	return nil
}

func (s *stream) openGroup(g int, first row) error {
	gr := s.m.groups[g]
	s.groups[g] = newAcc(len(s.m.columns))
	if gr.keepTogether {
		s.together++
	}
	s.inGroup = 0
	b := &block{repeat: -1, end: -1}
	if gr.header != nil {
		var err error
		if b, err = s.l.layoutBand(gr.header, s.eval(bandKind{header: true, level: g}, first)); err != nil {
			return err
		}
	}
	b.keep = true
	b.newPage = gr.newPage
	if gr.repeat && gr.header != nil {
		b.repeat = g
	}
	return s.p.add(b)
}

// closeGroups closes the groups from the innermost out to level: each footer laid out with the group's last row,
// kept with the footers that follow it, then the forms waiting for the group's totals defined.
func (s *stream) closeGroups(level int, last row) error {
	m := s.m
	for g := len(m.groups) - 1; g >= level; g-- {
		gr := m.groups[g]
		s.groups[g].closed = true
		b := &block{repeat: -1, end: g}
		if gr.footer != nil {
			var err error
			if b, err = s.l.layoutBand(gr.footer, s.eval(bandKind{footer: true, level: g}, last)); err != nil {
				return err
			}
			b.end = g
		}
		b.keep = s.together > 0 && !(gr.keepTogether && s.together == 1)
		if g > level && m.groups[g-1].footer != nil {
			b.keep = true
		}
		if gr.keepTogether {
			s.together--
		}
		if err := s.p.add(b); err != nil {
			return err
		}
		for _, f := range s.l.deferred.groups[g] {
			if err := f(); err != nil {
				return err
			}
		}
		s.l.deferred.groups[g] = nil
	}
	return nil
}

// detail lays out a row's detail band: kept with the group header while fewer than orphans rows of the group are
// placed, kept with the rows after it when fewer than widows rows of the group follow, and the last row with its
// group's footer.
func (s *stream) detail(r row) error {
	m := s.m
	idx := s.inGroup
	s.inGroup++
	if m.detail == nil {
		return nil
	}
	b, err := s.l.layoutBand(m.detail, s.eval(kindDetail, r))
	if err != nil {
		return err
	}
	b.detail = r
	inner := len(m.groups) - 1
	rem := 0
	for k := 0; k < m.widows; k++ {
		next, ok := s.rows.Peek(k)
		if !ok || (inner >= 0 && !s.sameGroups(r, row(next), inner)) {
			break
		}
		rem++
	}
	switch {
	case s.together > 0:
		b.keep = true
	case idx+1 < m.orphans && rem > 0:
		b.keep = true
	case rem > 0 && rem < m.widows:
		b.keep = true
	case rem == 0 && inner >= 0 && m.groups[inner].footer != nil:
		b.keep = true
	}
	return s.p.add(b)
}
