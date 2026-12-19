package ops

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/ZhijieGears/report/typeset"
)

// FontFiles are the raw files of gear.yaml data with the bundled fonts, in the order a character a font lacks falls back
// through them: Liberation's Latin, Greek and Cyrillic first, then the Noto fonts of other scripts. (./gear.yaml)
var FontFiles = []string{"liberation", "noto-sans-sc", "noto-sans-arabic", "noto-sans-hebrew", "noto-sans-thai", "noto-sans-devanagari", "noto-sans-lao", "noto-sans-khmer", "noto-sans-myanmar"}

// FontTar reads the fonts of one raw file: an uncompressed ustar archive (IEEE Std 1003.1 (2017), pax, ustar
// Interchange Format) of .ttf files, read in place; the fonts keep slices of b.
func FontTar(b []byte) ([]*typeset.Font, error) {
	var out []*typeset.Font
	for off := 0; off+512 <= len(b); {
		h := b[off : off+512]
		if bytes.Count(h, []byte{0}) == 512 {
			break
		}
		if string(h[257:262]) != "ustar" {
			return nil, errors.New("fonts: not a ustar archive")
		}
		name := strings.TrimRight(string(h[0:100]), "\x00")
		size, err := strconv.ParseInt(strings.TrimRight(strings.TrimSpace(string(h[124:136])), "\x00"), 8, 64)
		if err != nil || size < 0 || int64(off)+512+size > int64(len(b)) {
			return nil, fmt.Errorf("fonts: bad size of %s", name)
		}
		if strings.HasSuffix(name, ".ttf") && (h[156] == '0' || h[156] == 0) {
			f, err := typeset.ParseFont(b[off+512 : off+512+int(size)])
			if err != nil {
				return nil, fmt.Errorf("fonts: %s: %w", name, err)
			}
			out = append(out, f)
		}
		off += 512 + int((size+511)/512*512)
	}
	return out, nil
}

// fixFamily gives the fonts of a raw file the family the contract names. noto-sans-sc is the weight 400 instance
// of a variable font, whose name table keeps the default instance's family, "Noto Sans SC Thin" (data/recipes.go). (contract/openapi.yaml)
func fixFamily(file string, fs []*typeset.Font) {
	if file == "noto-sans-sc" {
		for _, f := range fs {
			f.Family = "Noto Sans SC"
		}
	}
}

type Fonts struct {
	TS *typeset.Typesetter
}

// NewFonts orders the fonts of the raw files (in FontFiles order) into one collection: within a file, regular
// before bold and upright before italic, so the first match of a style is the plain face. (CSS Fonts Level 4 section 5.2 orders a fallback by style likewise)
func NewFonts(files [][]*typeset.Font, e *typeset.Engine) *Fonts {
	var all []*typeset.Font
	for i, fs := range files {
		fixFamily(FontFiles[i], fs)
		fs = slices.Clone(fs)
		slices.SortStableFunc(fs, func(a, b *typeset.Font) int {
			if c := strings.Compare(sansFirst(a.Family), sansFirst(b.Family)); c != 0 {
				return c
			}
			return rank(a) - rank(b)
		})
		all = append(all, fs...)
	}
	return &Fonts{TS: typeset.New(typeset.NewCollection(all...), e)}
}

// sansFirst sorts Liberation Sans before Serif and Mono, so fallback text in Latin takes the sans-serif face. (contract/openapi.yaml)
func sansFirst(family string) string {
	if family == "Liberation Sans" {
		return ""
	}
	return family
}

func rank(f *typeset.Font) int {
	r := 0
	if f.Bold {
		r += 2
	}
	if f.Italic {
		r++
	}
	return r
}

// Family resolves a font family: the generic families of CSS (CSS Fonts Level 4 section 2.1.1) map to Liberation,
// other names must be a bundled family (compared without case).
func (f *Fonts) Family(name string, bold, italic bool) (*typeset.Font, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", "sans-serif":
		name = "Liberation Sans"
	case "serif":
		name = "Liberation Serif"
	case "monospace":
		name = "Liberation Mono"
	}
	font := f.TS.Collection().Find(name, bold, italic)
	return font, font != nil
}
