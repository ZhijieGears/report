package main

import (
	"fmt"
	"strings"
)

// typstGrouped writes the case "grouped" as Typst 0.15.1 markup (tests/sources/typst/grouped.typ), for Typst to
// lay out as the differential reference (tests/sources/typst/render.sh): the same A5 page and margins, the page
// header and column header in the top margin, the page footer in the bottom one, every band a block of its height
// that does not break, a group header sticky to its first row, the last row and the footer in one block; cells with
// 1 mm of inset, amounts aligned right; text in Liberation Sans 9 pt with the edges of its line the hhea ascender and
// descender as the Gear takes them (Typst text top-edge 0.9053 em and bottom-edge -0.2119 em: Liberation Sans 2.1.5
// hhea ascender 1854, descender 434, line gap 67 of 2048; Typst's own "ascender" is the OS/2 typographic one), and
// half the line gap above the first line, as CSS 2.1 section 10.8.1 does.
func typstGrouped() string {
	var b strings.Builder
	cell := func(x, w float64, s string, right bool) string {
		align := "left"
		if right {
			align = "right"
		}
		return fmt.Sprintf("#place(dx: %gmm, box(width: %gmm, inset: (x: 1mm, top: 1mm + 0.01636em), align(%s)[%s]))", x, w, align, s)
	}
	band := func(h float64, cells ...string) string {
		return fmt.Sprintf("#block(height: %gmm, width: 100%%, breakable: false, spacing: 0pt)[%s]\n", h, strings.Join(cells, ""))
	}
	b.WriteString(`#set page(width: 148mm, height: 210mm, margin: (top: 32mm, bottom: 23mm, x: 15mm), header-ascent: 0pt, footer-descent: 0pt,
  header: block(height: 17mm, spacing: 0pt)[#block(height: 10mm, spacing: 0pt)[#place(top + left)[Sales by region]]#block(height: 7mm, spacing: 0pt)[` +
		cell(0, 40, "Item", false) + cell(40, 20, "Qty", true) + cell(60, 30, "Amount", true) + cell(91, 27, "Date", false) + `]],
  footer: block(height: 8mm, width: 100%, spacing: 0pt, inset: (top: 2mm))[#align(center)[Page #context counter(page).display() of #context counter(page).final().first()]])
#set text(font: "Liberation Sans", size: 9pt, top-edge: 0.9053em, bottom-edge: -0.2119em)
#set par(leading: 0.0327em, spacing: 0pt)
#set block(spacing: 0pt)
`)
	grand := 0
	for _, g := range []struct {
		region string
		n      int
	}{{"North", 7}, {"South", 5}, {"West", 9}} {
		sum := 0
		for i := 1; i <= g.n; i++ {
			sum += i * 1250
		}
		grand += sum
		fmt.Fprintf(&b, "#block(height: 7mm, width: 100%%, breakable: false, sticky: true, spacing: 0pt)[#box(inset: 0mm)[Region %s total %s]]\n", g.region, money(sum))
		for i := 1; i <= g.n; i++ {
			row := band(6, cell(0, 40, fmt.Sprintf("Item %c%d", g.region[0], i), false), cell(40, 20, fmt.Sprint(i), true),
				cell(60, 30, money(i*1250), true), cell(91, 27, enDate(2026, 1, i), false))
			if i == g.n {
				foot := band(7, cell(0, 60, "Subtotal", false), cell(60, 30, money(sum), true))
				fmt.Fprintf(&b, "#block(breakable: false, spacing: 0pt)[%s%s]\n", strings.TrimSuffix(row, "\n"), strings.TrimSuffix(foot, "\n"))
				continue
			}
			b.WriteString(row)
		}
	}
	b.WriteString(band(8, cell(0, 60, "Grand total", false), cell(60, 30, "€"+money(grand), true)))
	return b.String()
}
