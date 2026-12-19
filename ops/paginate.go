package ops

import (
	"fmt"

	"github.com/ZhijieGears/report/internal/pdf"
)

// paginator places blocks on pages as they come, holding back only a chain of blocks that must stay together
// (keep), and no more than a page of them: a chain longer than a page is placed as it comes, breaking where it
// must. Page headers and footers are laid out per page, so they know the page's number and totals. (contract/openapi.yaml)
type paginator struct {
	l       *layouter
	m       *model
	doc     *pdf.Doc
	page    *pdf.Page
	pageNo  int
	y       float64
	bottom  float64
	hasBody bool
	pending []*block
	pendH   float64
	// flowing is true while a chain longer than a page is being placed: its blocks go on as they come. (contract/openapi.yaml)
	flowing  bool
	pageAcc  *acc
	placed   *acc
	repeats  []*block
	defs     *deferrals
	title    *block
	footerH  float64
	bodyFull float64
}

func newPaginator(l *layouter, title *block) *paginator {
	m := l.m
	p := &paginator{l: l, m: m, doc: l.doc, placed: newAcc(len(m.columns)), defs: l.deferred, title: title}
	if m.pageFoot != nil {
		p.footerH = m.pageFoot.height
	}
	p.bodyFull = m.pageH - m.top - m.bottom - p.footerH
	if m.pageHead != nil {
		p.bodyFull -= m.pageHead.height
	}
	if m.colHead != nil {
		p.bodyFull -= m.colHead.height
	}
	return p
}

func (p *paginator) pageEval() eval {
	return eval{kind: kindPage, report: p.placed, page: p.pageAcc, pageNo: p.pageNo}
}

func (p *paginator) open() error {
	if p.pageNo >= MaxPages {
		return &RequestError{Code: CodeTooLarge, Detail: fmt.Sprintf("the report has more than %d pages", MaxPages)}
	}
	p.pageNo++
	p.page = p.doc.NewPage(p.m.pageW, p.m.pageH)
	p.pageAcc = newAcc(len(p.m.columns))
	p.y = p.m.pageH - p.m.top
	p.bottom = p.m.bottom + p.footerH
	p.hasBody = false
	for _, b := range []*band{p.m.pageHead} {
		if b == nil {
			continue
		}
		blk, err := p.l.layoutBand(b, p.pageEval())
		if err != nil {
			return err
		}
		blk.draw(p.page.Content, p.m.left, p.y)
		p.y -= b.height
	}
	if p.pageNo == 1 && p.title != nil {
		p.title.draw(p.page.Content, p.m.left, p.y)
		p.y -= p.title.height
	}
	if p.m.colHead != nil {
		blk, err := p.l.layoutBand(p.m.colHead, p.pageEval())
		if err != nil {
			return err
		}
		blk.draw(p.page.Content, p.m.left, p.y)
		p.y -= p.m.colHead.height
	}
	for _, r := range p.repeats {
		if r != nil {
			r.draw(p.page.Content, p.m.left, p.y)
			p.y -= r.height
		}
	}
	return nil
}

func (p *paginator) close() error {
	if p.page == nil {
		return nil
	}
	if p.m.pageFoot != nil {
		blk, err := p.l.layoutBand(p.m.pageFoot, p.pageEval())
		if err != nil {
			return err
		}
		blk.draw(p.page.Content, p.m.left, p.m.bottom+p.footerH)
	}
	waiting := p.defs.page
	p.defs.page = nil
	for _, f := range waiting {
		if err := f(); err != nil {
			return err
		}
	}
	p.page.Finish()
	p.page = nil
	return p.doc.Err()
}

func (p *paginator) add(b *block) error {
	if p.flowing {
		p.flowing = b.keep
		if b.height > p.y-p.bottom+0.001 && p.hasBody {
			if err := p.breakPage(); err != nil {
				return err
			}
		}
		p.place(b)
		return nil
	}
	p.pending = append(p.pending, b)
	p.pendH += b.height
	if b.keep && p.pendH <= p.bodyFull {
		return nil
	}
	long := b.keep
	if err := p.flush(); err != nil {
		return err
	}
	p.flowing = long
	return nil
}

// flush places the chain held back: on this page if it fits, else on a new page if it fits on one, else block by
// block. (contract/openapi.yaml)
func (p *paginator) flush() error {
	chain := p.pending
	h := p.pendH
	p.pending, p.pendH = nil, 0
	if len(chain) == 0 {
		return nil
	}
	if p.page == nil {
		if err := p.open(); err != nil {
			return err
		}
	}
	if chain[0].newPage && p.hasBody {
		if err := p.breakPage(); err != nil {
			return err
		}
	}
	if h > p.y-p.bottom && h <= p.bodyFull && p.hasBody {
		if err := p.breakPage(); err != nil {
			return err
		}
	}
	for _, b := range chain {
		if b.height > p.y-p.bottom+0.001 && p.hasBody {
			if err := p.breakPage(); err != nil {
				return err
			}
		}
		p.place(b)
	}
	return nil
}

func (p *paginator) breakPage() error {
	if err := p.close(); err != nil {
		return err
	}
	return p.open()
}

func (p *paginator) place(b *block) {
	b.draw(p.page.Content, p.m.left, p.y)
	p.y -= b.height
	if b.height > 0 {
		p.hasBody = true
	}
	if b.detail != nil {
		p.pageAcc.add(p.m, b.detail)
		p.placed.add(p.m, b.detail)
	}
	if b.end >= 0 && b.end < len(p.repeats) {
		p.repeats = p.repeats[:b.end]
	}
	if b.repeat >= 0 {
		for len(p.repeats) < b.repeat {
			p.repeats = append(p.repeats, nil)
		}
		p.repeats = append(p.repeats[:b.repeat], b)
	}
}

// finish places what is held back and closes the last page (a report without rows still has one page). (contract/openapi.yaml)
func (p *paginator) finish() error {
	if err := p.flush(); err != nil {
		return err
	}
	if p.page == nil {
		if err := p.open(); err != nil {
			return err
		}
	}
	return p.close()
}
