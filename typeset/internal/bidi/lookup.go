// SPDX-License-Identifier: Unlicense OR BSD-3-Clause

package bidi

// The Bidi_Class lookup of go-text/typesetting v0.3.5 (internal/unicodedata/unicode.go), with the tables of
// ./classes.go, Unicode 17.0.0.

// BidiClass is a flag storing the Bidi_Class property used for UAX9.
type BidiClass uint32

// BidiBracket stores the matching bracket
type BidiBracket uint8

func (bb BidiBracket) IsBracket() bool { return bb&bidiBracketMask != 0 }

func (bb BidiBracket) IsOpening() bool { return bb&bidiBracketOpenMask != 0 }

func (bb BidiBracket) Reverse(r rune) rune {
	return bracketsXORMasks[bb&bidiBracketReverseMask] ^ r
}

// LookupBidiClass return the value of the Bidi_Class,
// or zero.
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
