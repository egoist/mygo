package text

import "math"

// Short single-line printable ASCII labels ("Row 1234", "#10200",
// "1094 requests, 3 errors") follow the same pairwise-kerned assembly
// as numberFont (numbers.go): each character and pair is measured once
// from the system's text engine on first use, ligatures or multi-glyph
// pairs fall back to the engine, and the first strings and periodic
// samples are verified against the engine so any disagreeing font is
// left to it from then on.

const (
	asciiFirst = ' '
	asciiLast  = '~'
	asciiCount = asciiLast - asciiFirst + 1
	maxASCII   = 64
)

type asciiFont struct {
	glyphs         [asciiCount]numberGlyph
	pairs          [asciiCount]*[asciiCount]numberPair
	lines, checked uint64
	disagreed      bool
}

func mayBeASCII(text []rune, style Style, spans []Span, rtl bool) bool {
	n := len(text)
	if n == 0 || n > maxASCII || rtl || len(spans) > 0 || style.LetterSpacing != 0 || style.Features != "" || style.tabStop > 0 {
		return false
	}
	for _, r := range text {
		if r < asciiFirst || r > asciiLast {
			return false
		}
	}
	return !languageShapes(text, style.Lang)
}

func (f *asciiFont) measure(text []rune, style Style, width float32, shape shapeOne) (*Font, bool) {
	if f.disagreed {
		return nil, false
	}
	n := len(text)
	var one *Font
	pen := 0.0
	for i, r := range text {
		a := uint8(r - asciiFirst)
		g := f.glyph(a, style, shape)
		if !g.usable || one != nil && g.font != one {
			return nil, false
		}
		one = g.font
		advance := g.advance
		if i+1 < n {
			p := f.pair(a, uint8(text[i+1]-asciiFirst), style, shape)
			if !p.usable {
				return nil, false
			}
			advance = p.advance
		}
		pen += float64(advance)
	}
	if width > 0 && pen > float64(width)+1.0/1024 {
		return nil, false
	}
	return one, true
}

func (f *asciiFont) put(text []rune, glyphs []Glyph) {
	n := len(text)
	x := 0.0
	for i, r := range text {
		a := uint8(r - asciiFirst)
		g := &f.glyphs[a]
		advance := g.advance
		if i+1 < n {
			advance = f.pairs[a][uint8(text[i+1]-asciiFirst)].advance
		}
		glyphs[i] = Glyph{Font: g.font, ID: g.id, X: float32(x), Advance: advance, Cluster: i}
		x += float64(advance)
	}
}

func (f *asciiFont) check(lines []shapedLine, text []rune, style Style, width float32, shape func() []shapedLine) []shapedLine {
	f.lines++
	if f.checked >= numbersCheckedFirst && f.lines%numbersCheckedEvery != 0 {
		return nil
	}
	shaped := shape()
	if !sameNumber(lines, shaped) {
		f.disagreed = true
		return shaped
	}
	f.checked++
	return nil
}

func (f *asciiFont) glyph(a uint8, style Style, shape shapeOne) *numberGlyph {
	g := &f.glyphs[a]
	if g.known {
		return g
	}
	g.known = true
	shaped := shape([]rune{rune(asciiFirst + a)}, style)
	if run := oneRun(shaped); run != nil && len(run.glyphs) == 1 {
		if s := run.glyphs[0]; s.X == 0 && s.Y == 0 && s.Cluster == 0 && s.Font != nil {
			*g = numberGlyph{font: s.Font, id: s.ID, advance: s.Advance, known: true, usable: true}
		}
	}
	return g
}

func (f *asciiFont) pair(a, b uint8, style Style, shape shapeOne) *numberPair {
	row := f.pairs[a]
	if row == nil {
		row = new([asciiCount]numberPair)
		f.pairs[a] = row
	}
	p := &row[b]
	if p.known {
		return p
	}
	p.known = true
	first, second := f.glyph(a, style, shape), f.glyph(b, style, shape)
	if !first.usable || !second.usable {
		return p
	}
	run := oneRun(shape([]rune{rune(asciiFirst + a), rune(asciiFirst + b)}, style))
	if run == nil || len(run.glyphs) != 2 {
		return p
	}
	x, y := run.glyphs[0], run.glyphs[1]
	if x.ID == first.id && y.ID == second.id && x.Font == first.font && y.Font == second.font && x.X == 0 && x.Y == 0 && y.Y == 0 &&
		x.Cluster == 0 && y.Cluster == 1 && math.Abs(float64(y.X-x.Advance)) <= numberTolerance {
		*p = numberPair{advance: x.Advance, known: true, usable: true}
	}
	return p
}
