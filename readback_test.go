package report

import (
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// word is a word pdftotext reads back from a PDF, its box in points from the top left corner of the page. (Poppler 26.01.0 pdftotext -bbox)
type word struct {
	Text                   string
	XMin, YMin, XMax, YMax float64
}

// pdfWords reads the words of each page with pdftotext -bbox (Poppler; in the tests only, so that expected
// values come from outside the implementation: launchpad gears/README.md section 2.4). A line the Gear marks with
// ActualText (right-to-left text, clusters of several glyphs) comes back as one word in logical order.
func pdfWords(pdf []byte) ([][]word, error) {
	dir, err := os.MkdirTemp("", "readback")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	path := filepath.Join(dir, "r.pdf")
	if err := os.WriteFile(path, pdf, 0o600); err != nil {
		return nil, err
	}
	out, err := exec.Command("pdftotext", "-bbox", path, "-").Output()
	if err != nil {
		return nil, fmt.Errorf("pdftotext: %w", err)
	}
	var doc struct {
		Pages []struct {
			Words []struct {
				Text string  `xml:",chardata"`
				XMin float64 `xml:"xMin,attr"`
				YMin float64 `xml:"yMin,attr"`
				XMax float64 `xml:"xMax,attr"`
				YMax float64 `xml:"yMax,attr"`
			} `xml:"word"`
		} `xml:"body>doc>page"`
	}
	d := xml.NewDecoder(strings.NewReader(string(out)))
	d.Strict = false
	d.Entity = xml.HTMLEntity
	if err := d.Decode(&doc); err != nil {
		return nil, err
	}
	var pages [][]word
	for _, p := range doc.Pages {
		var ws []word
		for _, w := range p.Words {
			ws = append(ws, word{w.Text, w.XMin, w.YMin, w.XMax, w.YMax})
		}
		pages = append(pages, ws)
	}
	return pages, nil
}

// pdfLines groups each page's words into lines, words whose boxes' bottoms are within 1.5 pt, from the top, and
// joins each line's words from the left with single spaces. (Poppler 26.01.0)
func pdfLines(pdf []byte) ([][]string, error) {
	pages, err := pdfWords(pdf)
	if err != nil {
		return nil, err
	}
	out := [][]string{}
	for _, ws := range pages {
		slices.SortStableFunc(ws, func(a, b word) int {
			if math.Abs(a.YMax-b.YMax) > 1.5 {
				return compare(a.YMax, b.YMax)
			}
			return compare(a.XMin, b.XMin)
		})
		lines := []string{}
		last := math.Inf(-1)
		for _, w := range ws {
			if w.YMax-last > 1.5 {
				lines = append(lines, w.Text)
			} else {
				lines[len(lines)-1] += " " + w.Text
			}
			last = w.YMax
		}
		out = append(out, lines)
	}
	return out, nil
}

func compare(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// readBack replaces the PDF of a response with the lines of text read back from it (text: one array of lines per
// page), which the cases compare. (launchpad gears/README.md section 2.4)
func readBack(got map[string]any) error {
	s, ok := got["pdf"].(string)
	if !ok {
		return nil
	}
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return err
	}
	lines, err := pdfLines(b)
	if err != nil {
		return err
	}
	delete(got, "pdf")
	text := make([]any, len(lines))
	for i, l := range lines {
		page := make([]any, len(l))
		for j, x := range l {
			page[j] = x
		}
		text[i] = page
	}
	got["text"] = text
	return nil
}
