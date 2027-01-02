package ui

import (
	"slices"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/internal/text"
	"github.com/egoist/mygo/style"
)

// TextMatcher finds matches of a pattern in s, returning [start, end]
// byte offset pairs in order (stopping after n matches when n >= 0, or
// returning all successive matches when n < 0). *regexp.Regexp satisfies
// TextMatcher.
type TextMatcher interface {
	FindAllStringIndex(s string, n int) [][]int
}

// TextHighlight marks what its terms match in the texts an element shows,
// as a browser's find in page marks them: over the words as they are
// laid out, painted under the glyphs, leaving the texts, their runs and
// what Copy puts on the clipboard as they are. Element.HighlightText
// gives it its element.
//
// TextHighlight walks laid-out texts in the element tree; for virtualized
// lists (List) where off-screen items are not mounted, count matches in
// app code and mark visible rows with Spans (or use ui/editor).
//
// With FindBar, it finds in a Markdown view, a Selectable document or
// any texts, the bar's query its term and the bar's match its current
// one:
//
//	finding, query, match := ui.NewSignal(false), ui.NewSignal(""), ui.NewSignal(0)
//	found := &ui.TextHighlight{
//		Terms:   func() []string { return []string{query.Get()} },
//		Current: func() int { return match.Get() },
//	}
//	ui.FindBar(finding, query, found.Count, match)
//	markdown.View(doc, nil).HighlightText(found)
type TextHighlight struct {
	// Terms are what the texts are searched for, case-insensitively by
	// default, each match marked: a search's keywords, a find's query. An
	// empty term matches nothing; where matches overlap, the one starting
	// first is marked.
	Terms func() []string
	// Current is the match shown as the current one, from 0, counting in
	// the order the texts were built and then along each: marked in
	// CurrentColor, and scrolled into view as it changes or the terms do.
	// Without it, or below 0, no match is.
	Current func() int
	// CaseSensitive, when set and returning true, matches Terms with exact
	// letter case instead of case-insensitively, and omits the "(?i)" flag
	// passed to Regexp.
	CaseSensitive func() bool
	// WholeWord, when set and returning true, keeps only matches that
	// start and end on word boundaries. It applies to both literal Terms
	// and Regexp matchers.
	WholeWord func() bool
	// Regexp, when set, compiles each non-empty term in Terms as a regular
	// expression (prefixed with "(?m)", or "(?mi)" when not CaseSensitive).
	// Keeping compilation in a caller-supplied callback keeps package
	// regexp opt-in for binary size:
	//
	//	Regexp: func(expr string) (ui.TextMatcher, error) {
	//		if !useRegex.Get() {
	//			return nil, nil
	//		}
	//		return regexp.Compile(expr)
	//	}
	//
	// Returning (nil, nil) falls back to literal matching for that term.
	// Returning a non-nil error records it in Err and matches nothing.
	Regexp func(expr string) (TextMatcher, error)
	// Color marks the matches, and CurrentColor the current one: a light
	// yellow and an orange by default, as the code editor's.
	Color, CurrentColor style.Color

	count *Signal[int]
	err   *Signal[error]
}

// Count returns how many matches the texts have, as they were last laid
// out. It tracks them, in a binding or an effect: FindBar's count.
func (h *TextHighlight) Count() int { return h.counter().Get() }

func (h *TextHighlight) counter() *Signal[int] {
	if h.count == nil {
		h.count = NewSignal(0)
	}
	return h.count
}

// Err returns the compilation error from Regexp for the current terms, or
// nil when all terms compiled or Regexp is inactive. It tracks changes in
// a binding or an effect, as FindBar's Invalid does.
func (h *TextHighlight) Err() error { return h.errSig().Get() }

func (h *TextHighlight) errSig() *Signal[error] {
	if h.err == nil {
		h.err = NewSignalFunc[error](nil, sameTextErr).OwnedWrite()
	}
	return h.err
}

func sameTextErr(a, b error) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Error() == b.Error()
}

// HighlightText marks what h matches in the texts the element shows, or
// in its own text if it is one: texts, rich texts, Markdown's, of
// Selectable containers or not, but for those hidden, inert or
// Unselectable, the labels of the controls inside it, as a code block's
// Copy button, and the texts of text inputs, which TextRanges style. Only
// laid-out texts mounted in the element tree are searched (not off-screen
// rows of a virtualized List). A TextHighlight marks the texts of one
// element; an element may have several, as a search's keywords and a
// find's matches.
func (el Element) HighlightText(h *TextHighlight) Element {
	id := el.node()
	if id == 0 || h == nil {
		return el
	}
	e := el.c.e
	tm, _ := e.marks.(*textMarks)
	if tm == nil {
		tm = &textMarks{e: e}
		e.marks = tm
	}
	hl := &highlighter{e: e, h: h, root: id, gen: e.n(id).gen, current: -1, stale: true}
	h.counter()
	tm.hs = append(tm.hs, hl)
	var terms []string
	first := true
	Effect(func() {
		var t []string
		if h.Terms != nil {
			t = h.Terms()
		}
		caseSens := h.CaseSensitive != nil && h.CaseSensitive()
		wholeWord := h.WholeWord != nil && h.WholeWord()
		if h.Regexp == nil && !first && slices.Equal(t, terms) && caseSens == hl.caseSens && wholeWord == hl.wholeWord {
			return
		}
		first = false
		terms = append(terms[:0], t...)
		hl.caseSens, hl.wholeWord = caseSens, wholeWord
		hl.terms = hl.terms[:0]
		hl.matchers = hl.matchers[:0]
		var compileErr error
		for _, s := range t {
			if s == "" {
				continue
			}
			if h.Regexp != nil {
				expr := "(?m)" + s
				if !caseSens {
					expr = "(?mi)" + s
				}
				m, err := h.Regexp(expr)
				if err != nil {
					compileErr = err
					hl.terms = hl.terms[:0]
					hl.matchers = hl.matchers[:0]
					break
				}
				if m != nil {
					hl.matchers = append(hl.matchers, m)
					continue
				}
			}
			if caseSens {
				hl.terms = append(hl.terms, []rune(s))
			} else {
				hl.terms = append(hl.terms, lowerRunes(nil, s))
			}
		}
		if compileErr != nil || h.err != nil {
			h.errSig().Set(compileErr)
		}
		hl.stale = true
		hl.reveal = hl.reveal || hl.current >= 0
		if e.alive(id, hl.gen) {
			e.mark(id, dirtyPaint)
		}
	})
	if h.Current != nil {
		Effect(func() {
			cur := h.Current()
			if cur == hl.current {
				return
			}
			hl.current, hl.stale = cur, true
			hl.reveal = hl.reveal || cur >= 0
			if e.alive(id, hl.gen) {
				e.mark(id, dirtyPaint)
			}
		})
	}
	OnCleanup(func() {
		if i := slices.Index(tm.hs, hl); i >= 0 {
			tm.hs = slices.Delete(tm.hs, i, i+1)
		}
		hl.matches, hl.terms, hl.matchers = nil, nil, nil
		tm.merge()
	})
	return el
}

// textMarks marks the matches of the window's TextHighlights, once an
// element has one, so that windows without any do not carry the code.
type textMarks struct {
	e  *engine
	hs []*highlighter
	// at are the marks of each text, of every highlighter.
	at map[nodeID][]textMark
}

// textMarker paints the marks of TextHighlights (textMarks).
type textMarker interface {
	// laid finds the matches again where the texts changed, after the
	// frame's layout, and reports whether it scrolled to one.
	laid() bool
	// paint paints the marks of text id laid out as l from (x, y),
	// through parts, if not nil, for the part of the text painting.
	paint(p *Painter, id nodeID, l *text.Layout, x, y float32, parts func(a, b int, fn func(a, b int)))
}

// textMark is a match of h marked in a text: its runes from a to b,
// the current one or not.
type textMark struct {
	a, b    int
	h       *TextHighlight
	current bool
}

// textMatch is a match of a highlighter: runes a to b of text id.
type textMatch struct {
	id   nodeID
	a, b int
}

// highlighter is the state of a TextHighlight on its element.
type highlighter struct {
	e         *engine
	h         *TextHighlight
	root      nodeID
	gen       uint32
	terms     [][]rune
	matchers  []TextMatcher
	caseSens  bool
	wholeWord bool
	current   int
	// stale says the terms or the current match changed, reveal that the
	// current match is to come into view.
	stale, reveal bool
	matches       []textMatch
	count         int
	// cache holds the texts as last searched, exact and/or lowercased;
	// spare is the map before, reused.
	cache map[nodeID]cachedText
	spare map[nodeID]cachedText
	texts []nodeID
}

// cachedText is a text and its exact and/or lowercased runes.
type cachedText struct {
	s     string
	runes []rune
	low   []rune
}

func (tm *textMarks) laid() bool {
	e := tm.e
	changed, scrolled := false, false
	const dirty = (dirtyPaint | dirtyLayout) * (1 | 1<<16)
	for _, hl := range tm.hs {
		if !e.alive(hl.root, hl.gen) {
			continue
		}
		if !hl.stale && e.n(hl.root).dirty&dirty == 0 {
			continue
		}
		if hl.find() || hl.stale {
			changed = true
		}
		hl.stale = false
		if hl.reveal {
			hl.reveal = false
			if hl.current >= 0 && hl.current < len(hl.matches) {
				m := hl.matches[hl.current]
				if r, ok := tm.rect(m); ok {
					e.revealRect(m.id, r, 24)
					scrolled = true
				}
			}
		}
		if n := len(hl.matches); n != hl.count {
			hl.count = n
			sig := hl.h.counter()
			// The view hears of it after the frame, as it reads the
			// layout's results.
			e.host.post(func() { e.handle(func() { sig.Set(n) }) })
		}
	}
	if changed {
		tm.merge()
	}
	return scrolled
}

// rect returns where match m shows in the window: its first line.
func (tm *textMarks) rect(m textMatch) (Rect, bool) {
	e := tm.e
	r := e.absRect(m.id)
	l, t, rr, _ := e.style(m.id).edges()
	lay := e.shape(m.id, max(r.W-l-rr, 0))
	if lay == nil {
		return Rect{}, false
	}
	for _, s := range lay.Selection(m.a, m.b) {
		return Rect{r.X + l + s.X, r.Y + t + s.Y, s.W, s.H}, true
	}
	return Rect{}, false
}

// find finds the matches again, and reports whether they changed.
func (hl *highlighter) find() bool {
	e := hl.e
	was := hl.matches
	hl.matches = nil
	if len(hl.terms) == 0 && len(hl.matchers) == 0 {
		hl.cache = nil
		return len(was) > 0
	}
	hl.texts = e.textsIn(hl.root, hl.root, hl.texts[:0])
	cache := hl.spare
	if cache == nil {
		cache = map[nodeID]cachedText{}
	}
	clear(cache)
	needLow := len(hl.terms) > 0 && !hl.caseSens
	needRunes := (len(hl.terms) > 0 && hl.caseSens) || (len(hl.matchers) > 0 && hl.wholeWord)
	for _, id := range hl.texts {
		s := e.texts[id]
		if s == "" {
			continue
		}
		ct, ok := hl.cache[id]
		if !ok || ct.s != s {
			ct = cachedText{s: s}
		}
		if needLow && ct.low == nil {
			ct.low = lowerRunes(nil, s)
		}
		if needRunes && ct.runes == nil {
			ct.runes = []rune(s)
		}
		cache[id] = ct
		start := len(hl.matches)
		if len(hl.terms) > 0 {
			hay := ct.low
			if hl.caseSens {
				hay = ct.runes
			}
			hl.matches = appendLiteralMatches(hl.matches, id, hay, hl.terms, hl.wholeWord)
		}
		if len(hl.matchers) > 0 {
			hl.matches = appendMatcherMatches(hl.matches, id, s, ct.runes, hl.matchers, hl.wholeWord)
		}
		if len(hl.terms)+len(hl.matchers) > 1 || len(hl.matchers) > 0 {
			hl.matches = dedupMatches(hl.matches, start)
		}
	}
	hl.cache, hl.spare = cache, hl.cache
	return !slices.Equal(was, hl.matches)
}

// textsIn appends the texts shown in id, or id if it is one, in the order
// they were built: not those hidden, inert, Unselectable, of text inputs
// or of the controls inside root.
func (e *engine) textsIn(id, root nodeID, out []nodeID) []nodeID {
	n := e.n(id)
	if n.flags&(flagHidden|flagRemoved|flagExiting|flagTextInput) != 0 {
		return out
	}
	x := e.ext[id]
	if x != nil && x.ignore && x.accessHidden || e.inertRoot(id) {
		return out
	}
	if n.kind == kindText {
		if tn, ok := x.widgetOf().(*textNode); ok && tn.unselectable {
			return out
		}
		return append(out, id)
	}
	if n.flags&(flagFocusable|flagClickable) != 0 && id != root {
		return out // a control's text is the control's
	}
	for c := n.first; c != 0; c = e.n(c).next {
		out = e.textsIn(c, root, out)
	}
	return out
}

// appendLiteralMatches appends the matches of literal terms in text id.
func appendLiteralMatches(out []textMatch, id nodeID, hay []rune, terms [][]rune, wholeWord bool) []textMatch {
	for _, t := range terms {
		for i := 0; i+len(t) <= len(hay); i++ {
			if hay[i] == t[0] && slices.Equal(hay[i:i+len(t)], t) {
				if wholeWord && !wholeWordAt(hay, i, i+len(t)) {
					continue
				}
				out = append(out, textMatch{id, i, i + len(t)})
				i += len(t) - 1
			}
		}
	}
	return out
}

// appendMatcherMatches appends matches of each TextMatcher in s,
// converting byte offsets to rune offsets.
func appendMatcherMatches(out []textMatch, id nodeID, s string, runes []rune, matchers []TextMatcher, wholeWord bool) []textMatch {
	for _, m := range matchers {
		idx := m.FindAllStringIndex(s, -1)
		bytePos, runePos := 0, 0
		for _, pair := range idx {
			if len(pair) < 2 || pair[0] < 0 || pair[1] <= pair[0] || pair[1] > len(s) {
				continue
			}
			if pair[0] < bytePos {
				runePos = utf8.RuneCountInString(s[:pair[0]])
				bytePos = pair[0]
			} else {
				runePos += utf8.RuneCountInString(s[bytePos:pair[0]])
				bytePos = pair[0]
			}
			a := runePos
			runePos += utf8.RuneCountInString(s[bytePos:pair[1]])
			bytePos = pair[1]
			b := runePos
			if a < b && (!wholeWord || wholeWordAt(runes, a, b)) {
				out = append(out, textMatch{id, a, b})
			}
		}
	}
	return out
}

// dedupMatches sorts matches in out[start:] by earliest start (then
// longest match) and drops matches overlapping an earlier one.
func dedupMatches(out []textMatch, start int) []textMatch {
	found := out[start:]
	if len(found) <= 1 {
		return out
	}
	slices.SortFunc(found, func(a, b textMatch) int {
		if a.a != b.a {
			return a.a - b.a
		}
		return b.b - a.b
	})
	end := -1
	found = slices.DeleteFunc(found, func(m textMatch) bool {
		if m.a < end {
			return true
		}
		end = m.b
		return false
	})
	return append(out[:start], found...)
}

// wholeWordAt reports whether runes[a:b] begins and ends on word boundaries.
func wholeWordAt(runes []rune, a, b int) bool {
	if a < 0 || b <= a || b > len(runes) {
		return false
	}
	if a > 0 && text.IsWordRune(runes[a-1]) && !text.StandsAlone(runes[a-1]) && !text.StandsAlone(runes[a]) {
		return false
	}
	if b < len(runes) && text.IsWordRune(runes[b]) && !text.StandsAlone(runes[b]) && !text.StandsAlone(runes[b-1]) {
		return false
	}
	return true
}

// lowerRunes appends the runes of s, lowercased one for one, so that
// they count as the text's do.
func lowerRunes(out []rune, s string) []rune {
	for _, r := range s {
		out = append(out, unicode.ToLower(r))
	}
	return out
}

// merge makes the marks of every text anew from the highlighters'
// matches, repainting the texts whose marks changed.
func (tm *textMarks) merge() {
	e := tm.e
	at := map[nodeID][]textMark{}
	for _, hl := range tm.hs {
		if !e.alive(hl.root, hl.gen) {
			continue
		}
		for i, m := range hl.matches {
			at[m.id] = append(at[m.id], textMark{a: m.a, b: m.b, h: hl.h, current: i == hl.current})
		}
	}
	for id, marks := range at {
		if !slices.Equal(marks, tm.at[id]) {
			// A text marked paints itself, not the fast way of a plain
			// text (Painter.text).
			e.x(id)
			e.mark(id, dirtyPaint)
		}
	}
	for id := range tm.at {
		if _, ok := at[id]; !ok && int(id) < len(e.nodes) && e.n(id).flags&flagRemoved == 0 {
			e.mark(id, dirtyPaint)
		}
	}
	tm.at = at
}

func (tm *textMarks) paint(p *Painter, id nodeID, l *text.Layout, x, y float32, parts func(a, b int, fn func(a, b int))) {
	marks := tm.at[id]
	if len(marks) == 0 || l == nil {
		return
	}
	n := len(l.Runes)
	// The colors of the theme it shows in, dark or light, as it is now.
	dark := tm.e.themeOf(id).Dark
	fill := func(a, b int, c style.Color) {
		for _, r := range l.Selection(a, b) {
			p.Fill(Rect{x + r.X, y + r.Y, r.W, r.H}, c, 2)
		}
	}
	for _, m := range marks {
		a, b := min(m.a, n), min(m.b, n)
		if a >= b {
			continue
		}
		c := m.h.color(m.current, dark)
		if parts == nil {
			fill(a, b, c)
			continue
		}
		parts(a, b, func(a, b int) { fill(a, b, c) })
	}
}

// color returns the color of a match marked, the current one or not, in
// a dark theme or a light one.
func (h *TextHighlight) color(current, dark bool) style.Color {
	switch {
	case current && h.CurrentColor.IsSet():
		return h.CurrentColor
	case current && dark:
		return style.RGBA(255, 160, 40, 0.5)
	case current:
		return style.RGBA(255, 140, 0, 0.45)
	case h.Color.IsSet():
		return h.Color
	case dark:
		return style.RGBA(255, 210, 60, 0.22)
	}
	return style.RGBA(255, 200, 0, 0.3)
}
