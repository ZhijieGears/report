// SPDX-License-Identifier: Unlicense OR BSD-3-Clause, typeset/internal/bidi/LICENSE.txt

package bidi

import "sort"

//go:generate go run ./gen classes.go

// The Bidi_Class lookup of go-text/typesetting v0.3.5 (internal/unicodedata/unicode.go) over the tables gen
// writes from the Unicode Character Database 18.0.0.

type classRange struct {
	first rune
	value uint16
}

func bidiLookup(r rune) uint16 {
	i := sort.Search(len(classRanges), func(i int) bool { return classRanges[i].first > r })
	if i == 0 {
		return 0
	}
	return classRanges[i-1].value
}

type BidiClass uint32

type BidiBracket uint8

func (bb BidiBracket) IsBracket() bool { return bb&bidiBracketMask != 0 }

func (bb BidiBracket) IsOpening() bool { return bb&bidiBracketOpenMask != 0 }

func (bb BidiBracket) Reverse(r rune) rune {
	return bracketsXORMasks[bb&bidiBracketReverseMask] ^ r
}

func LookupBidiClass(r rune) (BidiClass, BidiBracket) {
	i := bidiLookup(r)
	if i == 0 {
		return 0, 0
	}
	class := i & 0xFF
	return 1 << (class - 1), BidiBracket(i >> 8)
}

// Levels gives the embedding level of each character of the last Segment call, the paragraph taken as one line
// (UAX #9 up to rule L1): what go-text/typesetting v0.3.5 resolves but its Runs give only the parity of.
func (r *Runs) Levels() []Level { return r.levels }
