//go:build linux && !android

package text

import (
	"cmp"
	"encoding/binary"
	"math"
	"slices"
	"sync"
	"unicode"

	"github.com/egoist/mygo/internal/scene"
	"github.com/egoist/mygo/internal/vec"
	"github.com/go-text/typesetting/di"
	"github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
	"github.com/go-text/typesetting/fontscan"
	"github.com/go-text/typesetting/language"
	"github.com/go-text/typesetting/shaping"
	"golang.org/x/image/math/fixed"
)

// gotextEngine is the text engine written in Go, for Linux without Pango:
// go-text's HarfBuzz port shapes and breaks lines, and glyphs are drawn in
// grayscale from their outlines, or their color layers or bitmaps.
type gotextEngine struct {
	shapeScratch

	registered []gtAppFont
	uiFamily   string

	faces    map[gtFaceKey]*gtFace
	byFace   map[*font.Face]*gtFace
	resolved map[resolveKey]*gtFace
	sources  map[*font.Font]*fontSource // the system's

	// Fonts by face and size. Font.data holds the *gtFace so kept layouts
	// can still rasterize glyphs after forgetFonts clears sizes.
	sizes  map[sizeKey]*Font
	lastID uintptr

	sysOnce sync.Once
	sys     *fontscan.FontMap

	segmenter shaping.Segmenter
	wrapper   shaping.LineWrapper
	raster    vec.Rasterizer

	// Reusable per-shape scratch buffers, owned by the System lock.
	outs        []shaping.Output
	visual      []shaping.Output
	fonts       []*Font
	advances    []fixed.Int26_6
	openType    []shaping.FontFeature
	presented   []rune
	shaped      []rune
	res         resolver
	glyphPix    []byte
	hintMetrics bool
}

type sizeKey struct {
	face *gtFace
	size float32
}

func newGoText() *gotextEngine {
	return &gotextEngine{
		faces:    map[gtFaceKey]*gtFace{},
		byFace:   map[*font.Face]*gtFace{},
		resolved: map[resolveKey]*gtFace{},
		sources:  map[*font.Font]*fontSource{},
		sizes:    map[sizeKey]*Font{},
	}
}

// preload scans the system's fonts, which takes long the first time.
func (e *gotextEngine) preload() { e.system() }

func (e *gotextEngine) setUIFamily(family string) {
	if family != e.uiFamily {
		e.uiFamily = family
		clear(e.resolved)
	}
}

func (e *gotextEngine) fontCount() int { return len(e.sizes) }

func (e *gotextEngine) releaseFonts() {}

func (e *gotextEngine) forgetFonts() {
	clear(e.sizes)
	e.forgetFaces()
}

func (e *gotextEngine) forgetFaces() {
	clear(e.faces)
	clear(e.byFace)
	clear(e.resolved)
}

func upemOf(f *gtFace) float32 { return float32(cmp.Or(f.face.Upem(), 1000)) }

func (e *gotextEngine) font(style Style) *Font {
	return e.sized(e.primary(style), style.FontSize())
}

// sized returns the Font of a face at a size.
func (e *gotextEngine) sized(face *gtFace, size float32) *Font {
	key := sizeKey{face, size}
	if f, ok := e.sizes[key]; ok {
		return f
	}
	e.lastID++
	f := &Font{Size: size, native: e.lastID, data: face}
	k := size / upemOf(face)
	ascent, descent, gap := size*0.8, size*0.2, float32(0)
	if x, ok := face.face.FontHExtents(); ok {
		ascent, descent, gap = x.Ascender*k, -x.Descender*k, x.LineGap*k
	}
	// Whole DIPs, as Pango's hinted metrics are: lines then add up to the
	// same heights in any order.
	whole := func(v float32) float32 { return float32(math.Ceil(float64(v) - 1e-3)) }
	f.Ascent, f.Descent, f.LineGap = whole(ascent), whole(descent), whole(gap)
	metric := func(m font.LineMetric, fallback float32) float32 {
		if v := face.face.LineMetric(m) * k; v != 0 {
			return v
		}
		return fallback
	}
	height := func(m font.LineMetric, sample rune) float32 {
		if v := face.face.LineMetric(m) * k; v > 0 {
			return v
		}
		if gid, ok := face.face.NominalGlyph(sample); ok {
			if c := face.outline(gid); c.ok && c.y1 > 0 {
				return c.y1 * k
			}
		}
		return 0
	}
	f.CapHeight = height(font.CapHeight, 'H')
	f.XHeight = height(font.XHeight, 'x')
	f.underlineTop = metric(font.UnderlinePosition, -size/10)
	f.underlineThick = metric(font.UnderlineThickness, size/14)
	f.strikeTop = metric(font.StrikethroughPosition, size*0.3)
	f.strikeThick = metric(font.StrikethroughThickness, size/14)
	e.sizes[key] = f
	return f
}

func toFixed(v float32) fixed.Int26_6 { return fixed.Int26_6(math.Round(float64(v) * 64)) }

// breaks reports whether a line may break after a rune of whitespace.
func breaks(r rune) bool { return unicode.IsSpace(r) && r != '\u00a0' && r != '\u202f' }

// noFaces leaves a shaping.Segmenter to split by direction and script only.
type noFaces struct{}

func (noFaces) ResolveFace(rune) *font.Face { return nil }

func (e *gotextEngine) shape(text []rune, style Style, spans []Span, width float32, rtl, wholeWords bool) []shapedLine {
	if len(text) == 0 {
		return nil
	}
	if len(e.faces) >= maxFonts {
		e.forgetFaces()
	}
	direction := di.DirectionLTR
	if rtl {
		direction = di.DirectionRTL
	}
	outs, fonts := e.shapeRuns(text, style, spans, direction)
	defer func() {
		clear(e.outs)
		e.outs = e.outs[:0]
		clear(e.visual)
		e.visual = e.visual[:0]
	}()

	// Without a wrap width or mandatory line break, a single run or an
	// all-LTR line needs neither line wrapping nor visual reordering.
	if width <= 0 && !hasLineBreak(text) && (len(outs) == 1 || (!rtl && allLTR(outs))) {
		lineMark := len(e.lines)
		return e.addLine(lineMark, e.emitLine(outs, fonts, text, style, false))
	}

	// The wrapper leaves only the last space of a line out of its width:
	// give it all the advance of the spaces before it, which all hang.
	advances := e.advances[:0]
	for i := range outs {
		glyphs := outs[i].Glyphs
		last := -1 // the space before, in logical order
		for k := range glyphs {
			j := k
			if outs[i].Direction.Progression() == di.TowardTopLeft {
				j = len(glyphs) - 1 - k
			}
			advances = append(advances, glyphs[k].Advance)
			if !breaks(text[glyphs[j].ClusterIndex]) {
				last = -1
				continue
			}
			if last >= 0 {
				glyphs[j].Advance += glyphs[last].Advance
				glyphs[last].Advance = 0
			}
			last = j
		}
		outs[i].RecomputeAdvance()
	}
	e.advances = advances

	limit := fixed.Int26_6(math.MaxInt32 / 2)
	if width > 0 {
		// A 64th more, so that text fits the width it was measured at.
		limit = fixed.Int26_6(min(math.Floor(float64(width)*64)+1, float64(limit)))
	}
	config := shaping.WrapConfig{Direction: direction, DisableTrailingWhitespaceTrim: true}
	if wholeWords {
		config.BreakPolicy = shaping.Never
	}
	wrapText := text
	if width > 0 && keepsAnyWords(style.Lang, spans) {
		wrapText = keepWordsMask(text, style.Lang, spans)
	}
	wrapped, _ := e.wrapper.WrapParagraphF(config, limit, wrapText, shaping.NewSliceIterator(outs))
	// The lines' glyphs are those of outs.
	k := 0
	for i := range outs {
		for j := range outs[i].Glyphs {
			outs[i].Glyphs[j].Advance = advances[k]
			k++
		}
	}

	lineMark := len(e.lines)
	var lines []shapedLine
	visual := e.visual[:0]
	hasTab := slices.Contains(text, '\t')
	for _, wl := range wrapped {
		if len(wl) == 0 {
			continue
		}
		visual = append(visual[:0], wl...)
		if len(visual) > 1 {
			slices.SortStableFunc(visual, func(a, b shaping.Output) int { return cmp.Compare(a.VisualIndex, b.VisualIndex) })
		}
		lines = e.addLine(lineMark, e.emitLine(visual, fonts, text, style, hasTab))
	}
	e.visual = visual
	return lines
}

func hasLineBreak(text []rune) bool {
	for _, r := range text {
		switch r {
		case '\n', '\r', '\v', '\f', '\u0085', '\u2028', '\u2029':
			return true
		}
	}
	return false
}

func allLTR(outs []shaping.Output) bool {
	for i := range outs {
		if outs[i].Direction.Progression() == di.TowardTopLeft {
			return false
		}
	}
	return true
}

// keepWordsMask replaces word-interior runes in keep-all languages (such as
// Korean) with ASCII 'a' so UAX #14 breaks only at spaces while still allowing
// words longer than a line to break unless BreakPolicy forbids it.
func keepWordsMask(text []rune, lang string, spans []Span) []rune {
	var out []rune
	span, from := 0, 0
	for i, r := range text {
		for span < len(spans) && max(spans[span].End, from) <= i {
			from = max(spans[span].End, from)
			span++
		}
		l := lang
		if span < len(spans) && spans[span].Lang != "" {
			l = spans[span].Lang
		}
		if r >= 0x80 && wordInside(r) && keepsWords(l) {
			if out == nil {
				out = slices.Clone(text)
			}
			out[i] = 'a'
		}
	}
	if out == nil {
		return text
	}
	return out
}

func (e *gotextEngine) emitLine(visual []shaping.Output, fonts []*Font, text []rune, style Style, recalcTabs bool) shapedLine {
	line := shapedLine{start: len(text)}
	runMark := len(e.runs)
	x := float32(0)
	var tabStop float32
	if recalcTabs {
		if style.tabStop > 0 {
			tabStop = style.tabStop
		} else {
			face := e.primary(style)
			if gid, ok := face.face.NominalGlyph(' '); ok {
				tabStop = 8 * face.face.HorizontalAdvance(gid) * style.FontSize() / upemOf(face)
			}
		}
	}
	for _, out := range visual {
		start, end := out.Runes.Offset, out.Runes.Offset+out.Runes.Count
		line.start, line.end = min(line.start, start), max(line.end, end)
		f := fonts[start]
		glyphs := e.glyphRoom(len(out.Glyphs))
		rtl := out.Direction.Progression() == di.TowardTopLeft
		for j, g := range out.Glyphs {
			advance := float32(g.Advance) / 64
			if recalcTabs && tabStop > 0 && text[g.ClusterIndex] == '\t' {
				advance = tabStop - float32(math.Mod(float64(x), float64(tabStop)))
			}
			glyphs[j] = Glyph{
				Font: f, ID: uint32(g.GlyphID),
				X: x + float32(g.XOffset)/64, Y: -float32(g.YOffset) / 64,
				Advance: advance,
				Cluster: g.ClusterIndex, RTL: rtl,
			}
			x += advance
		}
		line.runs = e.addRun(runMark, shapedRun{font: f, start: start, end: end, glyphs: glyphs})
	}
	return line
}

// asciiScript checks whether text is plain printable ASCII covered by primary,
// which is always one LTR segment of Latin (if any letters) or Common script.
func asciiScript(text []rune, primary *gtFace) (language.Script, bool) {
	script := language.Common
	for _, r := range text {
		if r < 0x20 || r >= 0x7f || !primary.covers(r) {
			return 0, false
		}
		if r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' {
			script = language.Latin
		}
	}
	return script, true
}

func (e *gotextEngine) openTypeFeatures(spec string) []shaping.FontFeature {
	if spec == "" {
		return nil
	}
	out := e.openType[:0]
	for _, f := range features(spec) {
		out = append(out, shaping.FontFeature{Tag: ot.Tag(binary.BigEndian.Uint32(f.tag[:])), Value: f.value})
	}
	e.openType = out
	return out
}

func (e *gotextEngine) shapeInput(in shaping.Input, face *gtFace, s Style, objWidth float32, text []rune, fonts []*Font, pen *fixed.Int26_6) shaping.Output {
	upem := upemOf(face)
	// go-text rounds sizes up to whole numbers: shape in font units and scale here.
	in.Size = fixed.I(int(upem))
	out := face.shaper.Shape(in)
	kf, spacing := float64(s.FontSize())/float64(upem), toFixed(s.LetterSpacing)
	for j := range out.Glyphs {
		g := &out.Glyphs[j]
		r := text[g.ClusterIndex]
		if objWidth > 0 {
			g.Advance = toFixed(objWidth)
			g.XOffset, g.YOffset = 0, 0
		} else {
			if g.Advance != 0 {
				g.Advance = fixed.Int26_6(math.Round(float64(g.Advance) * kf))
			}
			if g.XOffset != 0 {
				g.XOffset = fixed.Int26_6(math.Round(float64(g.XOffset) * kf))
			}
			if g.YOffset != 0 {
				g.YOffset = fixed.Int26_6(math.Round(float64(g.YOffset) * kf))
			}
			if r == '\t' {
				stop := 8 * g.Advance
				if s.tabStop > 0 {
					stop = toFixed(s.tabStop)
				}
				if stop > 0 {
					g.Advance = stop - *pen%stop
				}
			}
			// Spacing goes after each cluster.
			if spacing != 0 && (j+1 == len(out.Glyphs) || out.Glyphs[j+1].ClusterIndex != g.ClusterIndex) {
				g.Advance += spacing
			}
		}
		*pen += g.Advance
		// The wrapper takes glyphs without a width for spaces.
		g.Width = 1
		if breaks(r) {
			g.Width = 0
		}
	}
	f := e.sized(face, s.FontSize())
	// A line may start within the run.
	for j := in.RunStart; j < in.RunEnd; j++ {
		fonts[j] = f
	}
	return out
}

// shapeRuns shapes a paragraph into runs of one direction, script, span and
// face, in logical order, their glyphs in DIPs, and returns the Font of
// each run at the index of its first rune.
func (e *gotextEngine) shapeRuns(text []rune, style Style, spans []Span, direction di.Direction) ([]shaping.Output, []*Font) {
	if cap(e.fonts) < len(text) {
		e.fonts = make([]*Font, len(text))
	} else {
		e.fonts = e.fonts[:len(text)]
	}
	fonts := e.fonts
	outs := e.outs[:0]
	pen := fixed.Int26_6(0)

	// Fast path for plain printable ASCII LTR strings without spans: one
	// segment, one face, no bidi or script segmentation needed.
	if direction == di.DirectionLTR && len(spans) == 0 {
		primary := e.primary(style)
		if script, ok := asciiScript(text, primary); ok {
			in := shaping.Input{
				Text:         text,
				RunEnd:       len(text),
				Direction:    di.DirectionLTR,
				Face:         primary.face,
				Script:       script,
				FontFeatures: e.openTypeFeatures(style.Features),
			}
			outs = append(outs, e.shapeInput(in, primary, style, 0, text, fonts, &pen))
			e.outs = outs
			return outs, fonts
		}
	}

	// Tabs shape as spaces, which advance to the next stop below.
	// Bidi paragraph separators would make Segmenter.Split stop early and
	// drop the rest of the paragraph, so shape them as U+2028 while keeping
	// text unchanged for line breaking.
	shaped := text
	needsCopy := false
	for _, r := range text {
		switch r {
		case '\t', '\n', '\r', '\u0085', '\u2029', 0x1c, 0x1d, 0x1e:
			needsCopy = true
		}
		if needsCopy {
			break
		}
	}
	if needsCopy {
		shaped = append(e.shaped[:0], text...)
		for i, r := range shaped {
			switch r {
			case '\t':
				shaped[i] = ' '
			case '\n', '\r', '\u0085', '\u2029', 0x1c, 0x1d, 0x1e:
				shaped[i] = '\u2028'
			}
		}
		e.shaped = shaped
	}
	presented := e.presented[:0]
	for i := 1; i < len(text); i++ {
		if text[i] == '\ufe0f' && text[i-1] >= 0x80 {
			presented = append(presented, text[i-1])
		}
	}
	e.presented = presented
	input := shaping.Input{Text: shaped, RunEnd: len(shaped), Direction: direction}
	for _, segment := range e.segmenter.Split(input, noFaces{}) {
		from := 0
		// The spans, then what is left after them.
		for i := 0; i <= len(spans); i++ {
			s, to, objWidth := style, len(text), float32(0)
			if i < len(spans) {
				s, to, objWidth = spans[i].style(style), min(spans[i].End, len(text)), spans[i].ObjectWidth
			}
			piece := segment
			piece.RunStart, piece.RunEnd = max(segment.RunStart, from), min(segment.RunEnd, to)
			from = max(from, to)
			if piece.RunStart >= piece.RunEnd {
				continue
			}
			e.res = resolver{e: e, style: s, primary: e.primary(s), script: piece.Script, presented: presented}
			openType := e.openTypeFeatures(s.Features)
			for _, in := range shaping.SplitByFace(piece, &e.res) {
				face := e.byFace[in.Face]
				in.FontFeatures = openType
				outs = append(outs, e.shapeInput(in, face, s, objWidth, text, fonts, &pen))
			}
			e.res.last = nil
		}
	}
	e.outs = outs
	return outs, fonts
}

func (e *gotextEngine) setFontRendering(r *fontRendering) {
	if r == nil {
		e.hintMetrics = false
		return
	}
	e.hintMetrics = r.hintMetrics
}

// positions draws glyphs at quarters of a pixel, or whole pixels when metrics
// are hinted.
func (e *gotextEngine) positions(*Font, float32, bool) (int, bool) {
	if e.hintMetrics {
		return 1, true
	}
	return 4, true
}

func (e *gotextEngine) baseline(y float32) float32 {
	if e.hintMetrics {
		return float32(math.Floor(float64(y)))
	}
	return nearest(y)
}

func (e *gotextEngine) join() bool { return false }

func (e *gotextEngine) textParams() (scene.TextParams, bool) { return scene.TextParams{}, false }

// decorate draws the underlines and strikethroughs of the fonts on whole
// pixels.
func (e *gotextEngine) decorate(r decoRange) []Stroke {
	s := r.scale
	base := e.baseline(r.baseline() * s)
	var out []Stroke
	r.runs(func(f *Font, i, j int) {
		top, thick := f.underlineTop, f.underlineThick
		if r.d == Strikethrough {
			top, thick = f.strikeTop, f.strikeThick
		}
		x0, x1 := r.span(i, j)
		y := float32(math.Round(float64(base - top*s)))
		h := max(float32(math.Round(float64(thick*s))), 1)
		st := Stroke{X0: (r.x + x0) * s, X1: (r.x + x1) * s, Top: y, Bottom: y + h}
		if n := len(out); n > 0 && out[n-1].Top == st.Top && out[n-1].Bottom == st.Bottom {
			out[n-1].X1 = max(out[n-1].X1, st.X1)
			return
		}
		out = append(out, st)
	})
	return out
}
