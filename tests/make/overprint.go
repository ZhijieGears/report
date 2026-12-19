package main

import (
	"math"
	"strings"
)

// Liberation Mono 2.1.5: every glyph advances 1229/2048 em; ascender 1705 and descender 615 of 2048, no line gap,
// so a line is 2320/2048 em (the font's hhea table).
const (
	monoAdvance = 1229.0 / 2048
	monoLine    = 2320.0 / 2048
	ptPerMM     = 72 / 25.4
)

var mono = obj{"font_family": "monospace", "size_pt": 12}

// opField is a field of the overprint cases with what the reference works out for its value.
type opField struct {
	name, fit, value string
	x, y, w, h       float64
	comb             int
}

func (f opField) def() obj {
	o := obj{"name": f.name, "x_mm": f.x, "y_mm": f.y, "width_mm": f.w, "height_mm": f.h, "style": mono}
	if f.fit != "" {
		o["fit"] = f.fit
	}
	if f.comb > 0 {
		o["comb"] = f.comb
	}
	return o
}

// wrapMono breaks text at spaces (UAX #14 allows a break after a space) into lines of at most n characters, not
// counting a trailing space; a word longer than a line is cut at n characters.
func wrapMono(s string, n int) []string {
	var lines []string
	cur := ""
	for _, w := range strings.Fields(s) {
		for len(w) > n {
			if cur != "" {
				lines = append(lines, cur)
				cur = ""
			}
			lines = append(lines, w[:n])
			w = w[n:]
		}
		switch {
		case cur == "":
			cur = w
		case len(cur)+1+len(w) <= n:
			cur += " " + w
		default:
			lines = append(lines, cur)
			cur = w
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}

// fitMono works out a field's size, lines and whether it was cut (contract/openapi.yaml, Field.fit): sizes from
// 12 pt down in steps of 0.5 pt to the minimum of 6 pt.
func fitMono(f opField) (float64, []string, bool) {
	w, h := f.w*ptPerMM, f.h*ptPerMM
	chars := func(size float64) int { return int(math.Floor(w/(monoAdvance*size) + 1e-9)) }
	rows := func(size float64) int { return int(math.Floor(h/(monoLine*size) + 1e-9)) }
	if f.comb > 0 {
		if len(f.value) > f.comb {
			return 12, []string{f.value[:f.comb]}, true
		}
		return 12, []string{f.value}, false
	}
	switch f.fit {
	case "truncate":
		if n := chars(12); len(f.value) > n {
			return 12, []string{f.value[:n]}, true
		}
		return 12, []string{f.value}, false
	case "wrap":
		for size := 12.0; size >= 6; size -= 0.5 {
			if lines := wrapMono(f.value, chars(size)); len(lines) <= rows(size) {
				return size, lines, false
			}
		}
		lines := wrapMono(f.value, chars(6))
		return 6, lines[:rows(6)], true
	}
	for size := 12.0; size >= 6; size -= 0.5 {
		if len(f.value) <= chars(size) && rows(size) >= 1 {
			return size, []string{f.value}, false
		}
	}
	return 6, []string{f.value[:chars(6)]}, true
}

func overprintFields() []opField {
	return []opField{
		{name: "name", value: "ACME INTERNATIONAL TRADING", x: 20, y: 20, w: 40, h: 8},
		{name: "address", fit: "wrap", value: "12 Long Street Springfield Northern Territory", x: 20, y: 32, w: 50, h: 12},
		{name: "amount", fit: "truncate", value: "1234567.89 EUR", x: 20, y: 50, w: 20, h: 8},
		{name: "code", value: "AB12345", x: 20, y: 62, w: 30, h: 8, comb: 6},
		{name: "date", value: "2026-12-19", x: 20, y: 74, w: 60, h: 8},
	}
}

func overprintCases() []any {
	fields := overprintFields()
	var defs []any
	sheet := obj{}
	var results []any
	var lines []string
	for _, f := range fields {
		defs = append(defs, f.def())
		sheet[f.name] = f.value
		size, ls, clipped := fitMono(f)
		l := make([]any, len(ls))
		for i, s := range ls {
			l[i] = s
			if f.comb > 0 {
				s = strings.Join(strings.Split(s, ""), " ")
			}
			lines = append(lines, s)
		}
		results = append(results, obj{"name": f.name, "size_pt": size, "lines": l, "clipped": clipped})
	}
	warnings := []any{obj{"code": "text_clipped", "detail": "/sheets/0/amount; /sheets/0/code"}}
	one := obj{"note": "fields fitted to their boxes: shrunk, wrapped, truncated, one character per comb cell; with a calibration offset",
		"source":  "reference",
		"request": obj{"form": obj{"width_mm": 210, "height_mm": 99, "fields": defs}, "calibration": obj{"offset_x_mm": 2, "offset_y_mm": -1}, "sheets": []any{sheet}},
		"pages":   1, "text": []any{toAny(lines)}, "sheets": []any{obj{"fields": results}}, "warnings": warnings}
	two := obj{"note": "two sheets with the form's background shown for preview; empty and missing fields left blank",
		"source": "reference",
		"request": obj{"form": obj{"width_mm": 100, "height_mm": 50, "background": tinyPNGBytes(), "fields": []any{
			obj{"name": "to", "x_mm": 5, "y_mm": 5, "width_mm": 80, "height_mm": 8, "style": mono},
			obj{"name": "ref", "x_mm": 5, "y_mm": 20, "width_mm": 80, "height_mm": 8, "style": mono},
		}}, "preview": true, "sheets": []any{obj{"to": "Ann Smith", "ref": "INV-1"}, obj{"to": "Bob Lee", "ref": ""}}},
		"pages": 2, "text": []any{toAny([]string{"Ann Smith", "INV-1"}), toAny([]string{"Bob Lee"})},
		"sheets": []any{
			obj{"fields": []any{obj{"name": "to", "size_pt": 12, "lines": []any{"Ann Smith"}, "clipped": false}, obj{"name": "ref", "size_pt": 12, "lines": []any{"INV-1"}, "clipped": false}}},
			obj{"fields": []any{obj{"name": "to", "size_pt": 12, "lines": []any{"Bob Lee"}, "clipped": false}, obj{"name": "ref", "size_pt": 12, "lines": []any{}, "clipped": false}}},
		},
		"warnings": []any{}}
	return []any{one, two}
}

func toAny(ss []string) []any {
	out := make([]any, len(ss))
	for i, s := range ss {
		out[i] = s
	}
	return out
}

func tinyPNGBytes() string { return tinyPNG() }
