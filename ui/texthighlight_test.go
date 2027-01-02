package ui

import (
	"regexp"
	"testing"
	"time"

	"github.com/egoist/mygo/internal/scene"
	"github.com/egoist/mygo/style"
)

var (
	markRed  = style.RGBA(255, 0, 0, 1)
	markBlue = style.RGBA(0, 0, 255, 1)
)

// markFills returns the fills of the last frame in the marks' colors:
// red, the matches', and blue, the current one's.
func markFills(tt *Tester) (red, blue []scene.Rect) {
	for _, op := range tt.scene().Ops {
		if op.Kind != scene.OpFill || op.Color.A < 250 {
			continue
		}
		switch c := op.Color; {
		case c.R > 250 && c.G < 5 && c.B < 5:
			red = append(red, op.Rect)
		case c.B > 250 && c.R < 5 && c.G < 5:
			blue = append(blue, op.Rect)
		}
	}
	return red, blue
}

// TestHighlightText: the matches of the terms in every kind of text
// inside the element are counted and marked, the current one in its
// color, case-insensitively, but for hidden and Unselectable texts and
// text inputs'; they follow the terms, the current match and the texts.
func TestHighlightText(t *testing.T) {
	query, match := NewSignal("fox"), NewSignal(0)
	last := NewSignal("The last fox.")
	hidden := NewSignal(true)
	h := &TextHighlight{
		Terms:        func() []string { return []string{query.Get()} },
		Current:      match.Get,
		Color:        markRed,
		CurrentColor: markBlue,
	}
	count := 0
	tt := NewTester(func() {
		Text(func() string { return "count " + string(rune('0'+h.Count())) })
		Effect(func() { count = h.Count() })
		Column().Style(style.Gap(8)).Children(func() {
			Text("The quick brown Fox jumps over the lazy dog; the fox runs.")
			Spans([]Span{{Text: "A fox "}, {Text: "in spans", Style: style.FontWeight(style.Bold)}})
			RichText(func() {
				Text("Rich ")
				Text("fox").Style(style.Italic(true))
				Text(" text")
			})
			Text("Unselectable fox").Unselectable()
			Show(func() bool { return !hidden.Get() }, func() { Text("Shown fox") })
			TextInput(NewSignal("an input's fox"))
			Text(last)
		}).HighlightText(h)
		Text("Outside, a fox not marked")
	}, 500, 400)
	tt.Advance(16 * time.Millisecond)
	check := func(want, current int) {
		t.Helper()
		red, blue := markFills(tt)
		if count != want || len(red)+len(blue) != want {
			t.Errorf("count %d, %d marks, want %d", count, len(red)+len(blue), want)
		}
		if wb := min(max(want-current, 0), 1); len(blue) != wb {
			t.Errorf("%d current marks, want %d", len(blue), wb)
		}
	}
	// Two in the first text (Fox, fox), one each in spans, rich text and
	// the last.
	check(5, 0)
	red, blue := markFills(tt)
	first := blue[0]
	for _, r := range red {
		if r.Y < first.Y || r.Y == first.Y && r.X < first.X {
			t.Errorf("a match at %v before the current one, the first, at %v", r, first)
		}
	}
	// The current one moves along.
	match.Set(1)
	tt.Advance(16 * time.Millisecond)
	_, blue = markFills(tt)
	if len(blue) != 1 || blue[0].X <= first.X || blue[0].Y != first.Y {
		t.Errorf("the second match is marked at %v, not right of the first at %v", blue, first)
	}
	// Texts showing and changing.
	hidden.Set(false)
	last.Set("Two at the end: fox and fox.")
	tt.Advance(16 * time.Millisecond)
	tt.Advance(16 * time.Millisecond)
	check(7, 1)
	// Other terms, several at once, overlapping.
	query.Set("")
	tt.Advance(16 * time.Millisecond)
	tt.Advance(16 * time.Millisecond)
	check(0, 0)
	h.Terms = nil
	query.Set("x")
	tt.Advance(16 * time.Millisecond)
	if count != 0 {
		t.Errorf("count %d without terms", count)
	}
}

// TestHighlightTextTerms: several terms, overlapping ones marked once,
// the one starting first.
func TestHighlightTextTerms(t *testing.T) {
	h := &TextHighlight{
		Terms: func() []string { return []string{"brown fox", "fox jumps", "dog", ""} },
		Color: markRed,
	}
	tt := NewTester(func() {
		Text("The quick brown fox jumps over the lazy dog.").HighlightText(h)
	}, 600, 100)
	tt.Advance(16 * time.Millisecond)
	tt.Advance(16 * time.Millisecond)
	if red, blue := markFills(tt); len(red) != 2 || len(blue) != 0 || h.Count() != 2 {
		t.Errorf("%d marks, %d current, count %d; want 2 (brown fox, dog)", len(red), len(blue), h.Count())
	}
}

// TestHighlightTextReveals: the current match scrolls into view as it
// changes, as a find's next match does.
func TestHighlightTextReveals(t *testing.T) {
	match := NewSignal(-1)
	h := &TextHighlight{
		Terms:   func() []string { return []string{"needle"} },
		Current: match.Get,
	}
	tt := NewTester(func() {
		ScrollView().Style(style.Height(200), style.Width(300)).Children(func() {
			Column().Style(style.Gap(20)).Children(func() {
				Text("A needle at the top.")
				for range 40 {
					Text("Hay, hay and more hay.")
				}
				Text("A needle at the bottom.")
			}).HighlightText(h)
		})
	}, 300, 200)
	tt.Advance(16 * time.Millisecond)
	if h.Count() != 2 {
		t.Fatalf("count %d, want 2", h.Count())
	}
	if r := box(t, tt, "A needle at the top."); r.Y < 0 || r.Y > 200 {
		t.Fatalf("the top text is at %v before any current match", r)
	}
	match.Set(1)
	tt.Advance(16 * time.Millisecond)
	if r := box(t, tt, "A needle at the bottom."); r.Y < 0 || r.Y+r.H > 200 {
		t.Errorf("the current match's text is at %v, out of view", r)
	}
	match.Set(0)
	tt.Advance(16 * time.Millisecond)
	if r := box(t, tt, "A needle at the top."); r.Y < 0 || r.Y+r.H > 200 {
		t.Errorf("back to the first match, its text is at %v, out of view", r)
	}
}

// TestHighlightTextCaseSensitive: CaseSensitive makes exact-case matches
// reactively without losing case-insensitive matching when turned off.
func TestHighlightTextCaseSensitive(t *testing.T) {
	query := NewSignal("FOO")
	caseSens := NewSignal(false)
	h := &TextHighlight{
		Terms:         func() []string { return []string{query.Get()} },
		CaseSensitive: caseSens.Get,
		Color:         markRed,
	}
	tt := NewTester(func() {
		Text("foo Foo FOO").HighlightText(h)
	}, 400, 100)
	tt.Advance(16 * time.Millisecond)
	tt.Advance(16 * time.Millisecond)
	if red, _ := markFills(tt); h.Count() != 3 || len(red) != 3 {
		t.Fatalf("case-insensitive: count %d, marks %d, want 3", h.Count(), len(red))
	}
	caseSens.Set(true)
	tt.Advance(16 * time.Millisecond)
	tt.Advance(16 * time.Millisecond)
	if red, _ := markFills(tt); h.Count() != 1 || len(red) != 1 {
		t.Fatalf("case-sensitive FOO: count %d, marks %d, want 1", h.Count(), len(red))
	}
	query.Set("foo")
	tt.Advance(16 * time.Millisecond)
	tt.Advance(16 * time.Millisecond)
	if red, _ := markFills(tt); h.Count() != 1 || len(red) != 1 {
		t.Fatalf("case-sensitive foo: count %d, marks %d, want 1", h.Count(), len(red))
	}
	caseSens.Set(false)
	tt.Advance(16 * time.Millisecond)
	tt.Advance(16 * time.Millisecond)
	if red, _ := markFills(tt); h.Count() != 3 || len(red) != 3 {
		t.Fatalf("case-insensitive again: count %d, marks %d, want 3", h.Count(), len(red))
	}
	if u, w, s := tt.Untracked(), tt.OwnedWrites(), tt.StaticEffects(); len(u) != 0 || len(w) != 0 || len(s) != 0 {
		t.Errorf("reactivity issues: untracked=%v ownedWrites=%v staticEffects=%v", u, w, s)
	}
}

// TestHighlightTextWholeWord: WholeWord keeps only word-boundary matches
// (including punctuation boundaries and standalone CJK characters).
func TestHighlightTextWholeWord(t *testing.T) {
	query := NewSignal("foo")
	wholeWord := NewSignal(false)
	h := &TextHighlight{
		Terms:     func() []string { return []string{query.Get()} },
		WholeWord: wholeWord.Get,
		Color:     markRed,
	}
	tt := NewTester(func() {
		Column().Children(func() {
			Text("foo foobar _foo foo_bar bar-foo (foo) foo1")
			Text("你好世界 baaa aa")
		}).HighlightText(h)
	}, 600, 120)
	tt.Advance(16 * time.Millisecond)
	tt.Advance(16 * time.Millisecond)
	if h.Count() != 7 {
		t.Fatalf("substring foo: count %d, want 7", h.Count())
	}
	wholeWord.Set(true)
	tt.Advance(16 * time.Millisecond)
	tt.Advance(16 * time.Millisecond)
	if red, _ := markFills(tt); h.Count() != 3 || len(red) != 3 {
		t.Fatalf("whole-word foo: count %d, marks %d, want 3 (foo, bar-foo, (foo))", h.Count(), len(red))
	}
	query.Set("好")
	tt.Advance(16 * time.Millisecond)
	tt.Advance(16 * time.Millisecond)
	if h.Count() != 1 {
		t.Fatalf("whole-word CJK 好: count %d, want 1", h.Count())
	}
	query.Set("aa")
	tt.Advance(16 * time.Millisecond)
	tt.Advance(16 * time.Millisecond)
	if h.Count() != 1 {
		t.Fatalf("whole-word aa in 'baaa aa': count %d, want 1", h.Count())
	}
}

// TestHighlightTextRegexp: opt-in Regexp matching combines with CaseSensitive
// and WholeWord, handles UTF-8, multiline anchors, zero-length matches, and
// invalid syntax errors, and does not recompile when only Current moves.
func TestHighlightTextRegexp(t *testing.T) {
	query := NewSignal("foo|bar")
	match := NewSignal(0)
	caseSens := NewSignal(false)
	wholeWord := NewSignal(false)
	useRegex := NewSignal(false)
	body := NewSignal("foo bar FOO")
	compiles := 0
	h := &TextHighlight{
		Terms:         func() []string { return []string{query.Get()} },
		Current:       match.Get,
		CaseSensitive: caseSens.Get,
		WholeWord:     wholeWord.Get,
		Regexp: func(expr string) (TextMatcher, error) {
			if !useRegex.Get() {
				return nil, nil
			}
			compiles++
			return regexp.Compile(expr)
		},
		Color:        markRed,
		CurrentColor: markBlue,
	}
	tt := NewTester(func() {
		Text(body).HighlightText(h)
	}, 600, 120)
	step := func() {
		tt.Advance(16 * time.Millisecond)
		tt.Advance(16 * time.Millisecond)
	}
	step()
	// Literal fallback when useRegex is false.
	if h.Count() != 0 || h.Err() != nil || compiles != 0 {
		t.Fatalf("literal fallback: count=%d err=%v compiles=%d", h.Count(), h.Err(), compiles)
	}
	// Enable regex: case-insensitive by default matches foo, bar, FOO.
	useRegex.Set(true)
	step()
	if red, blue := markFills(tt); h.Count() != 3 || len(red)+len(blue) != 3 || len(blue) != 1 || h.Err() != nil {
		t.Fatalf("regex case-insensitive: count=%d marks=%d+%d err=%v", h.Count(), len(red), len(blue), h.Err())
	}
	// Moving Current must not recompile the regexp.
	before := compiles
	match.Set(1)
	step()
	match.Set(2)
	step()
	if compiles != before {
		t.Errorf("moving Current recompiled regex %d -> %d", before, compiles)
	}
	// Case-sensitive regex misses FOO.
	caseSens.Set(true)
	step()
	if h.Count() != 2 {
		t.Fatalf("regex case-sensitive: count=%d, want 2", h.Count())
	}
	// WholeWord with regex skips foobar.
	body.Set("foobar foo bar")
	wholeWord.Set(true)
	step()
	if h.Count() != 2 {
		t.Fatalf("regex whole-word: count=%d, want 2", h.Count())
	}
	// Multi-byte UTF-8 and multiline anchors.
	wholeWord.Set(false)
	caseSens.Set(false)
	body.Set("café alpha\n日本語 beta")
	query.Set("^日本語")
	step()
	if red, blue := markFills(tt); h.Count() != 1 || len(red)+len(blue) != 1 {
		t.Fatalf("multiline UTF-8 regex: count=%d marks=%d+%d", h.Count(), len(red), len(blue))
	}
	// Zero-length matches are ignored without looping.
	body.Set("bab")
	query.Set("a*")
	step()
	if h.Count() != 1 {
		t.Fatalf("zero-length regex a* in bab: count=%d, want 1", h.Count())
	}
	// Invalid regex records Err and clears matches.
	query.Set("[unclosed")
	step()
	if h.Err() == nil || h.Count() != 0 {
		t.Fatalf("invalid regex: count=%d err=%v", h.Count(), h.Err())
	}
	if red, blue := markFills(tt); len(red)+len(blue) != 0 {
		t.Fatalf("invalid regex left marks: %d+%d", len(red), len(blue))
	}
	// Turning regex off clears Err and matches literal "[unclosed".
	body.Set("literal [unclosed here")
	useRegex.Set(false)
	step()
	if h.Err() != nil || h.Count() != 1 {
		t.Fatalf("recovery to literal: count=%d err=%v", h.Count(), h.Err())
	}
	if u, w, s := tt.Untracked(), tt.OwnedWrites(), tt.StaticEffects(); len(u) != 0 || len(w) != 0 || len(s) != 0 {
		t.Errorf("reactivity issues: untracked=%v ownedWrites=%v staticEffects=%v", u, w, s)
	}
}
