// Command make writes the case files tests/cases/renderReport.json and renderOverprint.json: requests, and what the
// PDF must read back as (pdftotext's words grouped into lines per page) and the other fields of the response,
// worked out here from the definitions by the rules of contract/openapi.yaml, not by the Gear: pagination by
// paginate below, numbers and dates as CLDR 48 writes them for the locale (written out by hand), widths from the
// advance widths of the bundled fonts' glyphs (Liberation Mono: every glyph 1229/2048 em; Noto Sans SC: ideographs
// 1 em). go run ./tests/make <dir> writes them under <dir>.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: go run ./tests/make <dir>")
		os.Exit(2)
	}
	files := map[string]any{
		"cases/renderReport.json":    map[string]any{"operation": "renderReport", "cases": reportCases()},
		"cases/renderOverprint.json": map[string]any{"operation": "renderOverprint", "cases": overprintCases()},
	}
	if err := os.MkdirAll(filepath.Join(os.Args[1], "sources", "typst"), 0o755); err != nil {
		fail(err)
	}
	if err := os.WriteFile(filepath.Join(os.Args[1], "sources", "typst", "grouped.typ"), []byte(typstGrouped()), 0o600); err != nil {
		fail(err)
	}
	for name, v := range files {
		var b bytes.Buffer
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", " ")
		if err := enc.Encode(v); err != nil {
			fail(err)
		}
		path := filepath.Join(os.Args[1], name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			fail(err)
		}
		if err := os.WriteFile(path, b.Bytes(), 0o600); err != nil {
			fail(err)
		}
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

type obj = map[string]any

func el(x, y, w, h float64, value []any, more ...obj) obj {
	e := obj{"x_mm": x, "y_mm": y, "width_mm": w, "height_mm": h, "value": value}
	for _, m := range more {
		for k, v := range m {
			e[k] = v
		}
	}
	return e
}

func text(s string) obj  { return obj{"text": s} }
func field(s string) obj { return obj{"field": s} }

// block is a band instance in the reference pagination: its height in millimetres, the lines it reads back as,
// whether it stays on the page of the next block (keep), starts a new page (newPage), and is repeated at the top
// of following pages (repeat) until a block ends it (end). (contract/openapi.yaml)
type block struct {
	h       float64
	lines   []string
	keep    bool
	newPage bool
	repeat  bool
	end     bool
}

type page struct {
	head, foot func(n, count int) []string
	body       float64
	first      []string
	firstH     float64
}

// paginate places blocks on pages as contract/openapi.yaml (renderReport) says: a chain of blocks that keep with
// the next goes on the page if it fits, else on a new page if it fits on one, else block by block; a block taller
// than what is left starts a new page; new_page blocks start one. A chain longer than a page flows: its blocks are
// placed as they come until it ends. The headers that repeat stand at the top of each later page.
func paginate(p page, blocks []block) [][]string {
	var pages [][]string
	var cur []string
	left := 0.0
	open := false
	hasBody := false
	var repeats []block
	newPage := func() {
		if open {
			pages = append(pages, cur)
		}
		cur = nil
		open = true
		hasBody = false
		left = p.body
		if len(pages) == 0 {
			cur = append(cur, p.first...)
			left -= p.firstH
		}
		for _, r := range repeats {
			cur = append(cur, r.lines...)
			left -= r.h
		}
	}
	place := func(b block) {
		if b.h > left+1e-9 && hasBody {
			newPage()
		}
		cur = append(cur, b.lines...)
		left -= b.h
		if b.h > 0 {
			hasBody = true
		}
		if b.end {
			repeats = nil
		}
		if b.repeat {
			repeats = []block{b}
		}
	}
	for i := 0; i < len(blocks); {
		j, h := i, 0.0
		for j < len(blocks) {
			h += blocks[j].h
			j++
			if !blocks[j-1].keep {
				break
			}
		}
		chain := blocks[i:j]
		i = j
		if !open {
			newPage()
		}
		if chain[0].newPage && hasBody {
			newPage()
		}
		if h > left+1e-9 && h <= p.body+1e-9 && hasBody {
			newPage()
		}
		for _, b := range chain {
			place(b)
		}
	}
	if !open {
		newPage()
	}
	pages = append(pages, cur)
	out := make([][]string, len(pages))
	for n, body := range pages {
		var lines []string
		if p.head != nil {
			lines = append(lines, p.head(n+1, len(pages))...)
		}
		lines = append(lines, body...)
		if p.foot != nil {
			lines = append(lines, p.foot(n+1, len(pages))...)
		}
		out[n] = lines
	}
	return out
}

func anyLines(pages [][]string) []any {
	out := make([]any, len(pages))
	for i, p := range pages {
		l := make([]any, len(p))
		for j, s := range p {
			l[j] = s
		}
		out[i] = l
	}
	return out
}
