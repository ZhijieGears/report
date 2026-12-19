package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"
)

// A5 with 15 mm margins: 118 mm wide, 180 mm high inside the margins. (ISO 216: A5 is 148 by 210 mm)
var a5 = obj{"size": "A5"}

// cell is a cell of a table row: 1 mm of padding, so the words of neighbouring cells stay apart in the read-back. (Poppler 26.01.0 pdftotext splits words at gaps)
func cell(x, w float64, value []any, more ...obj) obj {
	m := obj{"style": obj{"padding_mm": 1}}
	for _, o := range more {
		for k, v := range o {
			if st, ok := v.(obj); ok && k == "style" {
				for sk, sv := range st {
					m["style"].(obj)[sk] = sv //nolint:forcetypeassert // set to an obj above
				}
				continue
			}
			m[k] = v
		}
	}
	return el(x, 0, w, 6, value, m)
}

var right = obj{"style": obj{"align": "end"}}

func pageOf(n, count int) []string { return []string{fmt.Sprintf("Page %d of %d", n, count)} }

func pageFooter() obj {
	return obj{"height_mm": 8, "elements": []any{el(0, 2, 118, 6, []any{text("Page "), obj{"page": "number"}, text(" of "), obj{"page": "count"}}, obj{"style": obj{"align": "center"}})}}
}

func money(cents int) string {
	s := fmt.Sprintf("%d", cents/100)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	return fmt.Sprintf("%s.%02d", b.String(), cents%100)
}

func enDate(y, m, d int) string {
	months := []string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}
	return fmt.Sprintf("%s %d, %d", months[m-1], d, y)
}

func columns(cs ...string) []any {
	var out []any
	for _, c := range cs {
		name, typ, _ := strings.Cut(c, ":")
		out = append(out, obj{"name": name, "type": typ})
	}
	return out
}

func reportCases() []any {
	return []any{grouped(), repeated(), widowsOrphans(), crosstab(), hebrew(), scripts(), german(), codes(), empty()}
}

// grouped: three regions, a group header with the group's total (known only at the group's end), a footer with
// the subtotal, a summary in euros, the page number and count. (contract/openapi.yaml)
func grouped() obj {
	type r struct {
		region string
		n      int
	}
	var rows []any
	var blocks []block
	grand := 0
	for _, g := range []r{{"North", 7}, {"South", 5}, {"West", 9}} {
		sum := 0
		var detail []block
		for i := 1; i <= g.n; i++ {
			cents := i * 1250
			sum += cents
			rows = append(rows, []any{g.region, fmt.Sprintf("Item %c%d", g.region[0], i), fmt.Sprint(i), money(cents), fmt.Sprintf("2026-01-%02d", i)})
			detail = append(detail, block{h: 6, lines: []string{fmt.Sprintf("Item %c%d %d %s %s", g.region[0], i, i, money(cents), enDate(2026, 1, i))}})
		}
		grand += sum
		blocks = append(blocks, block{h: 7, keep: true, lines: []string{fmt.Sprintf("Region %s total %s", g.region, money(sum))}})
		detail[len(detail)-1].keep = true
		blocks = append(blocks, detail...)
		blocks = append(blocks, block{h: 7, lines: []string{"Subtotal " + money(sum)}})
	}
	blocks = append(blocks, block{h: 8, lines: []string{"Grand total €" + money(grand)}})
	pages := paginate(page{head: func(int, int) []string { return []string{"Sales by region", "Item Qty Amount Date"} }, foot: pageOf, body: 180 - 10 - 7 - 8}, blocks)
	def := obj{
		"page":          a5,
		"page_header":   obj{"height_mm": 10, "elements": []any{el(0, 0, 118, 8, []any{text("Sales by region")})}},
		"column_header": obj{"height_mm": 7, "elements": []any{cell(0, 40, []any{text("Item")}), cell(40, 20, []any{text("Qty")}, right), cell(60, 30, []any{text("Amount")}, right), cell(91, 27, []any{text("Date")})}},
		"groups": []any{obj{
			"field":  "region",
			"header": obj{"height_mm": 7, "elements": []any{el(0, 0, 118, 6, []any{text("Region "), field("region"), text(" total "), obj{"total": obj{"fn": "sum", "field": "amount", "scope": "group", "group": "region"}}})}},
			"footer": obj{"height_mm": 7, "elements": []any{cell(0, 60, []any{text("Subtotal")}), cell(60, 30, []any{obj{"total": obj{"fn": "sum", "field": "amount", "scope": "group", "group": "region"}}}, right)}},
		}},
		"detail": obj{"height_mm": 6, "elements": []any{
			cell(0, 40, []any{field("item")}), cell(40, 20, []any{field("qty")}, right),
			cell(60, 30, []any{field("amount")}, obj{"format": obj{"style": "number", "decimals": 2}}, right), cell(91, 27, []any{field("date")}),
		}},
		"summary":     obj{"height_mm": 8, "elements": []any{cell(0, 60, []any{text("Grand total")}), cell(60, 30, []any{obj{"total": obj{"fn": "sum", "field": "amount"}}}, obj{"format": obj{"style": "currency", "currency": "EUR"}}, right)}},
		"page_footer": pageFooter(),
	}
	return reportCase("a grouped report: group totals in the headers, subtotals, a grand total in euros, page N of M", def,
		columns("region:text", "item:text", "qty:number", "amount:number", "date:date"), rows, pages, nil)
}

func reportCase(note string, def obj, cols, rows []any, pages [][]string, warnings []any, images ...obj) obj {
	if warnings == nil {
		warnings = []any{}
	}
	req := obj{"definition": def, "data": obj{"columns": cols, "rows": rows}}
	if len(images) > 0 {
		req["images"] = images[0]
	}
	return obj{"note": note, "source": "reference", "request": req, "pages": len(pages), "text": anyLines(pages), "warnings": warnings}
}

// repeated: a department of 40 rows runs over pages with its header repeated; the next, kept together, does not
// fit what is left and starts a new page. (contract/openapi.yaml)
func repeated() obj {
	var rows []any
	var blocks []block
	for _, d := range []struct {
		name string
		n    int
	}{{"A", 40}, {"B", 10}} {
		head := block{h: 7, keep: true, repeat: true, lines: []string{"Department " + d.name}}
		blocks = append(blocks, head)
		for i := 1; i <= d.n; i++ {
			rows = append(rows, []any{d.name, fmt.Sprintf("Person %s%02d", d.name, i)})
			blocks = append(blocks, block{h: 6, keep: true, lines: []string{fmt.Sprintf("Person %s%02d", d.name, i)}})
		}
		blocks = append(blocks, block{h: 7, end: true, lines: []string{fmt.Sprintf("Department %s: %d people", d.name, d.n)}})
	}
	pages := paginate(page{head: func(int, int) []string { return []string{"Staff"} }, foot: pageOf, body: 180 - 10 - 8}, blocks)
	def := obj{
		"page":        a5,
		"page_header": obj{"height_mm": 10, "elements": []any{el(0, 0, 118, 8, []any{text("Staff")})}},
		"groups": []any{obj{
			"field": "dept", "keep_together": true, "repeat_header": true,
			"header": obj{"height_mm": 7, "elements": []any{el(0, 0, 118, 6, []any{text("Department "), field("dept")})}},
			"footer": obj{"height_mm": 7, "elements": []any{el(0, 0, 118, 6, []any{text("Department "), field("dept"), text(": "), obj{"total": obj{"fn": "count", "scope": "group", "group": "dept"}}, text(" people")})}},
		}},
		"detail":      obj{"height_mm": 6, "elements": []any{cell(0, 60, []any{field("name")})}},
		"page_footer": pageFooter(),
	}
	return reportCase("a group header repeated on the pages its group runs over; a group kept together moved to a new page", def,
		columns("dept:text", "name:text"), rows, pages, nil)
}

// widowsOrphans: with orphans 3 a group header goes to the next page when fewer than 3 of its rows fit after it;
// with widows 3 the last 3 rows of a group go to a new page together. (contract/openapi.yaml)
func widowsOrphans() obj {
	var rows []any
	var blocks []block
	for _, g := range []struct {
		name string
		n    int
	}{{"G1", 20}, {"G2", 8}, {"G3", 6}} {
		blocks = append(blocks, block{h: 10, keep: true, lines: []string{"Group " + g.name}})
		for i := 1; i <= g.n; i++ {
			rows = append(rows, []any{g.name, fmt.Sprintf("Row %s-%d", g.name, i)})
			rem := g.n - i
			blocks = append(blocks, block{h: 7, keep: i < 3 || (rem > 0 && rem < 3), lines: []string{fmt.Sprintf("Row %s-%d", g.name, i)}})
		}
	}
	pages := paginate(page{foot: pageOf, body: 180 - 8}, blocks)
	def := obj{
		"page":    a5,
		"orphans": 3,
		"widows":  3,
		"groups": []any{obj{
			"field":  "g",
			"header": obj{"height_mm": 10, "elements": []any{el(0, 2, 118, 7, []any{text("Group "), field("g")})}},
		}},
		"detail":      obj{"height_mm": 7, "elements": []any{cell(0, 60, []any{field("r")})}},
		"page_footer": pageFooter(),
	}
	return reportCase("orphans and widows: no header with fewer than 3 rows at a page's foot, no fewer than 3 rows of a group alone on a page", def,
		columns("g:text", "r:text"), rows, pages, nil)
}

// crosstab: four regions down, thirteen months across (in ascending order though the data has them shuffled) and
// a total column: four columns fit A5 beside the row headers, so the table runs over four pages. (contract/openapi.yaml)
func crosstab() obj {
	regions := []string{"East", "North", "South", "West"}
	months := []string{"2025-12", "2026-01", "2026-02", "2026-03", "2026-04", "2026-05", "2026-06", "2026-07", "2026-08", "2026-09", "2026-10", "2026-11", "2026-12"}
	var rows []any
	totalsRow := make([]int, len(months))
	totalsCol := make([]int, len(regions))
	grand := 0
	value := func(r, m int) int { return (r+1)*100 + m*10 }
	shuffled := []int{5, 0, 12, 3, 7, 1, 9, 11, 2, 4, 6, 8, 10}
	for _, m := range shuffled {
		for r := range regions {
			v := value(r, m)
			rows = append(rows, []any{regions[r], months[m], fmt.Sprint(v)})
			totalsRow[m] += v
			totalsCol[r] += v
			grand += v
		}
	}
	cols := append([]string{}, months...)
	cols = append(cols, "Total")
	var pages [][]string
	for start := 0; start < len(cols); start += 4 {
		end := min(start+4, len(cols))
		lines := []string{"region " + strings.Join(cols[start:end], " ")}
		for r, name := range regions {
			l := name
			for c := start; c < end; c++ {
				if c < len(months) {
					l += " " + money(value(r, c)*100)
				} else {
					l += " " + money(totalsCol[r]*100)
				}
			}
			lines = append(lines, l)
		}
		l := "Total"
		for c := start; c < end; c++ {
			if c < len(months) {
				l += " " + money(totalsRow[c]*100)
			} else {
				l += " " + money(grand*100)
			}
		}
		pages = append(pages, append(lines, l))
	}
	def := obj{
		"page": a5,
		"crosstab": obj{
			"rows": []any{"region"}, "column": "month", "column_order": "ascending", "measure": obj{"fn": "sum", "field": "amount"},
			"format": obj{"style": "number", "decimals": 2}, "row_header_width_mm": 30, "cell_width_mm": 22,
		},
	}
	return reportCase("a crosstab whose columns come from the data, sorted, wrapping across pages with the row headers repeated", def,
		columns("region:text", "month:text", "amount:number"), rows, pages, nil)
}

// hebrew: a right-to-left report in Hebrew: the columns mirrored (the first at the right), each Hebrew line
// read back in logical order; numbers stay left to right. (ISO 32000-1 14.9.4, ActualText)
func hebrew() obj {
	names := []string{"שולחן", "כיסא", "מנורה"}
	var rows []any
	lines := []string{"מוצרים", "סכום מוצר"}
	for i, n := range names {
		v := (i + 1) * 1050
		rows = append(rows, []any{n, money(v)})
		lines = append(lines, money(v)+" "+n)
	}
	lines = append(lines, "עמוד 1 מתוך 1")
	def := obj{
		"page": a5, "locale": "he", "direction": "rtl",
		"page_header":   obj{"height_mm": 10, "elements": []any{el(0, 0, 118, 8, []any{text("מוצרים")})}},
		"column_header": obj{"height_mm": 7, "elements": []any{cell(0, 60, []any{text("מוצר")}), cell(62, 30, []any{text("סכום")})}},
		"detail":        obj{"height_mm": 6, "elements": []any{cell(0, 60, []any{field("name")}), cell(62, 30, []any{field("price")}, obj{"format": obj{"style": "number", "decimals": 2}})}},
		"page_footer":   obj{"height_mm": 8, "elements": []any{el(0, 2, 118, 6, []any{text("עמוד "), obj{"page": "number"}, text(" מתוך "), obj{"page": "count"}})}},
	}
	return reportCase("a right-to-left Hebrew report: mirrored columns, text read back in logical order", def,
		columns("name:text", "price:number"), rows, [][]string{lines}, nil)
}

// scripts: a growing cell 30 mm wide holds 20 ideographs at 10 pt, each 1 em (Noto Sans SC, the fallback for
// Chinese), so 8 to a line (30 mm = 85.04 pt); then Arabic, Thai, Devanagari, Lao, Khmer and Myanmar on lines of
// their own (read back in logical order), and an emoji no font has. (Unicode 18.0)
func scripts() obj {
	cjk := "报表排版分组小计分页重复表头交叉表套打预印"
	r := []rune(cjk)
	lines := []string{string(r[:8]), string(r[8:16]), string(r[16:])}
	lines = append(lines, "مرحبا بالعالم", "สวัสดีครับ", "नमस्ते दुनिया", "ສະບາຍດີ", "សួស្តី", "မင်္ဂလာပါ", "Smile ☺ \U0001F600")
	def := obj{
		"page": a5,
		"title": obj{"height_mm": 10, "elements": []any{
			el(0, 0, 30, 5, []any{text(cjk)}, obj{"grow": true, "style": obj{"size_pt": 10}}),
		}},
		"detail": obj{"height_mm": 7, "elements": []any{el(0, 0, 118, 6, []any{field("t")})}},
	}
	var rows []any
	for _, t := range lines[3:] {
		rows = append(rows, []any{t})
	}
	return reportCase("text in several scripts: ideographs wrapped at the cell's width, Arabic, Thai, Devanagari, Lao, Khmer and Myanmar shaped, a missing glyph reported", def,
		columns("t:text"), rows, [][]string{lines}, []any{obj{"code": "missing_glyph", "detail": "U+1F600"}})
}

// german: numbers, amounts, percentages and dates as CLDR 48 writes them for de: decimal comma, full stop groups,
// "1.234,50 €", "12,5 %" with a no-break space, the medium date "dd.MM.y".
func german() obj {
	rows := []any{
		[]any{"Miete", "1234.5", "0.125", "2026-01-05"},
		[]any{"Strom", "98.765", "0.5", "2026-02-28"},
	}
	def := obj{
		"page": a5, "locale": "de",
		"detail": obj{"height_mm": 7, "elements": []any{
			cell(0, 25, []any{field("item")}),
			cell(25, 30, []any{field("amount")}, obj{"format": obj{"style": "currency", "currency": "EUR"}}, right),
			cell(57, 25, []any{field("share")}, obj{"format": obj{"style": "percent", "decimals": 1}}, right),
			cell(84, 30, []any{field("date")}),
		}},
		"summary": obj{"height_mm": 7, "elements": []any{
			cell(0, 25, []any{text("Summe")}),
			cell(25, 30, []any{obj{"total": obj{"fn": "sum", "field": "amount"}}}, obj{"format": obj{"style": "number", "decimals": 3}}, right),
			cell(57, 25, []any{obj{"total": obj{"fn": "avg", "field": "share"}}}, obj{"format": obj{"style": "percent", "decimals": 2}}, right),
			cell(84, 30, []any{obj{"total": obj{"fn": "count"}}, text(" Posten")}),
		}},
	}
	// pdftotext reads the no-break space before € and % as the gap between two words. (Poppler 26.01.0)
	lines := []string{"Miete 1.234,50 € 12,5 % 05.01.2026", "Strom 98,76 € 50,0 % 28.02.2026", "Summe 1.333,265 31,25 % 2 Posten"}
	return reportCase("German formats: currency (98.765 rounded half to even), percent, dates, a sum with its decimals, an average", def,
		columns("item:text", "amount:number", "share:number", "date:date"), rows, [][]string{lines}, nil)
}

// codes: EAN-13 barcodes with their human readable text (GS1 General Specifications 5.2.1.3.2: the 13 digits),
// a QR code, an image by name and one from a cell; a value EAN-13 cannot take and a cell that is not an image are
// warned of and not drawn.
func codes() obj {
	img := tinyPNG()
	rows := []any{
		[]any{"5901234123457", img},
		[]any{"12345", "bm90IGFuIGltYWdl"},
	}
	def := obj{
		"page": a5,
		"title": obj{"height_mm": 20, "elements": []any{
			el(0, 0, 20, 20, []any{text("logo")}, obj{"kind": "image"}),
			el(30, 0, 20, 20, []any{text("https://example.com/report")}, obj{"kind": "barcode", "barcode": obj{"symbology": "qr"}}),
		}},
		"detail": obj{"height_mm": 25, "elements": []any{
			el(0, 0, 40, 20, []any{field("ean")}, obj{"kind": "barcode", "barcode": obj{"symbology": "ean-13"}}),
			el(50, 0, 15, 15, []any{field("photo")}, obj{"kind": "image"}),
		}},
	}
	return reportCase("barcodes and images: EAN-13 with its text, QR, images by name and from cells; bad values warned of", def,
		columns("ean:text", "photo:image"), rows, [][]string{{"5901234123457"}},
		[]any{obj{"code": "barcode", "detail": "/definition/detail/elements/0: \"12345\""}, obj{"code": "image", "detail": "/definition/detail/elements/1: pdf: not a PNG or JPEG image"}},
		obj{"logo": img})
}

func tinyPNG() string {
	m := image.NewNRGBA(image.Rect(0, 0, 4, 2))
	for x := range 4 {
		for y := range 2 {
			m.Set(x, y, color.NRGBA{R: uint8(60 * x), G: 100, B: 200, A: 255})
		}
	}
	m.Set(0, 0, color.NRGBA{})
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		fail(err)
	}
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

// empty: no rows still makes one page, with the headers, the page footer and a summary counting none. (contract/openapi.yaml)
func empty() obj {
	def := obj{
		"page":          a5,
		"column_header": obj{"height_mm": 7, "elements": []any{cell(0, 40, []any{text("Item")})}},
		"detail":        obj{"height_mm": 6, "elements": []any{cell(0, 40, []any{field("item")})}},
		"summary":       obj{"height_mm": 7, "elements": []any{cell(0, 60, []any{obj{"total": obj{"fn": "count"}}, text(" items")})}},
		"page_footer":   pageFooter(),
	}
	return reportCase("no rows: one page with the headers, the footer and a summary of none", def, columns("item:text"), []any{},
		[][]string{{"Item", "0 items", "Page 1 of 1"}}, nil)
}
