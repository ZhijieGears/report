// Package bidi is go-text/typesetting v0.3.5's bidi package (Unicode Bidi algorithm, UAX #9; Unlicense OR
// BSD-3-Clause, typeset/internal/bidi/LICENSE.txt) with its Unicode 17.0.0 tables, copied so that the resolved embedding level of every
// character is available (Runs.Levels): the original's runs carry only their parity, and visual reordering
// (rule L2) needs the levels.
//
// bidi implements the Unicode Bidi algorithm.
//
// The implementation is inspired by x/text/unicode/bidi, providing
// a similar API.
package bidi

type Paragraph struct {
	text []rune

	initialTypes []BidiClass
	pairTypes    []bracketType
	pairValues   []rune

	embeddingLevel Level

	resultTypes  []BidiClass
	resultLevels []Level

	// Index of matching PDI for isolate initiator characters. For other
	// characters, the value of matchingPDI will be set to -1. For isolate
	// initiators with no matching PDI, matchingPDI will be set to the length of
	// the input string. (UAX #9 for Unicode 17.0)
	matchingPDI []int

	// Index of matching isolate initiator for PDI characters. For other
	// characters, and for PDIs with no matching isolate initiator, the value of
	// matchingIsolateInitiator will be set to -1. (UAX #9 for Unicode 17.0)
	matchingIsolateInitiator []int

	runForCharacter []int

	runsEnd []int
}

type Run struct {
	Start, End int
	Level      Level
}

func (r Run) IsLeftToRight() bool { return r.Level%2 == 0 }

type Runs struct {
	levels  []Level
	runEnds []int
}

func (r *Runs) NumRuns() int { return len(r.runEnds) }

func (r *Runs) Run(i int) Run {
	start := 0
	if i != 0 {
		start = r.runEnds[i-1]
	}
	end := r.runEnds[i]
	level := r.levels[start]
	return Run{start, end, level}
}

func (p *Paragraph) Segment(text []rune, defaultDirection Direction) Runs {
	p.text = append(p.text[:0], text...)
	return p.segment(defaultDirection)
}

func (p *Paragraph) SegmentString(text string, defaultDirection Direction) Runs {
	p.text = p.text[:0]
	for _, r := range text {
		p.text = append(p.text, r)
	}
	return p.segment(defaultDirection)
}

func (p *Paragraph) SegmentBytes(text []byte, defaultDirection Direction) Runs {
	p.text = p.text[:0]
	for _, r := range string(text) {
		p.text = append(p.text, r)
	}
	return p.segment(defaultDirection)
}

func (p *Paragraph) segment(defaultDirection Direction) Runs {
	allClasses := p.prepareInput()

	if len(p.initialTypes) == 0 {
		return Runs{}
	}

	const allowed = BD_CS | BD_EN | BD_ES | BD_L | BD_WS
	if defaultDirection != RightToLeft && allClasses & ^allowed == 0 {
		setLevels(p.resultLevels, 0)
		return p.buildRuns()
	}

	lvl := implicitLevel
	switch defaultDirection { //nolint:exhaustive // the classes or directions not listed take the default path, as in go-text/typesetting v0.3.5
	case LeftToRight:
		lvl = 0
	case RightToLeft:
		lvl = 1
	}

	p.embeddingLevel = lvl

	p.run()
	p.computeLevels()
	return p.buildRuns()
}

func (p *Paragraph) buildRuns() Runs {
	var isRTL bool

	for i, lvl := range p.resultLevels {
		curIsRTL := lvl%2 != 0
		if i == 0 {
			isRTL = curIsRTL
		} else if curIsRTL != isRTL {
			p.runsEnd = append(p.runsEnd, i)
			isRTL = curIsRTL
		}
	}
	p.runsEnd = append(p.runsEnd, len(p.resultLevels))

	return Runs{levels: p.resultLevels, runEnds: p.runsEnd}
}

func max(a, b Level) Level {
	if a < b {
		return b
	}
	return a
}

type Direction uint8

const (
	Neutral Direction = iota
	LeftToRight
	RightToLeft
)

func (p *Paragraph) prepareInput() (classesUnion BidiClass) {
	p.runsEnd = p.runsEnd[:0]

	if L := len(p.text); cap(p.pairTypes) >= L {
		p.pairTypes = p.pairTypes[:L]
		p.pairValues = p.pairValues[:L]
		p.initialTypes = p.initialTypes[:L]
		p.resultTypes = p.resultTypes[:L]
		p.resultLevels = p.resultLevels[:L]
		p.matchingPDI = p.matchingPDI[:L]
		p.matchingIsolateInitiator = p.matchingIsolateInitiator[:L]
		p.runForCharacter = p.runForCharacter[:L]
	} else {
		p.pairTypes = make([]bracketType, L)
		p.pairValues = make([]rune, L)
		p.initialTypes = make([]BidiClass, L)
		p.resultTypes = make([]BidiClass, L)
		p.resultLevels = make([]Level, L)
		p.matchingPDI = make([]int, L)
		p.matchingIsolateInitiator = make([]int, L)
		p.runForCharacter = make([]int, L)
	}

	classesUnion = BidiClass(0)

	for i, r := range p.text {
		class, bracket := LookupBidiClass(r)

		classesUnion |= class

		if class == BD_B {
			p.text = p.text[:i]
			p.pairTypes = p.pairTypes[:i]
			p.pairValues = p.pairValues[:i]
			p.initialTypes = p.initialTypes[:i]
			p.resultTypes = p.resultTypes[:i]
			p.resultLevels = p.resultLevels[:i]
			p.matchingPDI = p.matchingPDI[:i]
			p.matchingIsolateInitiator = p.matchingIsolateInitiator[:i]
			p.runForCharacter = p.runForCharacter[:i]
			return
		}
		p.initialTypes[i] = class
		p.resultTypes[i] = class
		if bracket.IsOpening() {
			p.pairTypes[i] = bpOpen
			p.pairValues[i] = r
		} else if bracket.IsBracket() {
			p.pairTypes[i] = bpClose
			p.pairValues[i] = bracket.Reverse(r)
		} else {
			p.pairTypes[i] = bpNone
			p.pairValues[i] = 0
		}
	}

	return classesUnion
}
