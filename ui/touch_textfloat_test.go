package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/style"
)

// floatTo sends what the keyboard tells while it moves the caret as a
// trackpad does.
func floatTo(tt *Tester, phase string, x, y float32) {
	tt.e.event(platform.SurfaceEvent{Kind: platform.SurfaceFloatCaret, Text: phase, X: float64(x), Y: float64(y)})
	tt.Advance(16 * time.Millisecond)
}

// TestKeyboardFloatsCaret: the keyboard moves the caret as far as its
// pointer goes, wherever it began, across and up and down the lines,
// without a magnifier, the edit menu or anything scrolling.
func TestKeyboardFloatsCaret(t *testing.T) {
	for _, kind := range []overscroll{overscrollBounce, overscrollStretch} {
		withOverscroll(t, kind)
		tt, page, area := areaTester(t)
		r := box(t, tt, "Rule")
		tapAt(tt, Point{r.X + 40, r.Y + 60})
		f := tt.e.touch.(*fingers)
		caret, _ := spanOf(tt)
		c := f.middle(t, caret)
		lh := f.middle(t, caret+9).Y - c.Y
		floatTo(tt, "begin", 170, 700)
		for _, step := range []struct{ lines, runes int }{{0, 1}, {1, 1}, {3, 2}, {-1, 2}, {-1, -2}, {0, 0}} {
			to := f.middle(t, caret+step.runes)
			floatTo(tt, "update", 170+to.X-c.X+1, 700+float32(step.lines)*lh)
			want := caret + 9*step.lines + step.runes
			if a, b := spanOf(tt); a != want || b != want {
				t.Errorf("%d lines and %d letters on: the caret is at %d to %d, want %d", step.lines, step.runes, a, b, want)
			}
		}
		if _, ok := tt.Magnifier(); ok {
			t.Error("the magnifier shows")
		}
		keepsCaret(t, tt)
		floatTo(tt, "end", 0, 0)
		if menu, _ := tt.EditMenu(); len(menu) != 0 {
			t.Errorf("the edit menu shows %q", menu)
		}
		if y, _ := scrollOf(tt, page); y != 0 {
			t.Errorf("the page scrolled to %v", y)
		}
		if _, y := area.ed.ownScroll(); y != 0 {
			t.Errorf("the text scrolled to %v", y)
		}
		// After the end, nothing moves.
		floatTo(tt, "update", 170, 800)
		if a, b := spanOf(tt); a != caret || b != caret {
			t.Errorf("let go of, the caret moved to %d to %d, want %d", a, b, caret)
		}
		tt.Type("x")
		if a, _ := spanOf(tt); a != caret+1 {
			t.Errorf("typing goes on at %d, want %d", a, caret+1)
		}
	}
}

// TestKeyboardFloatScrolls: held against an edge of a text area, the
// keyboard's pointer scrolls the text, and the way back moves the caret at
// once however far past the edge it went.
func TestKeyboardFloatScrolls(t *testing.T) {
	withOverscroll(t, overscrollBounce)
	tt, _, area := areaTester(t)
	r := box(t, tt, "Rule")
	tapAt(tt, Point{r.X + 40, r.Y + 60})
	f := tt.e.touch.(*fingers)
	lh := f.middle(t, 9).Y - f.middle(t, 0).Y
	floatTo(tt, "begin", 0, 0)
	floatTo(tt, "update", 0, 1000)
	tt.Advance(300 * time.Millisecond)
	_, y := area.ed.ownScroll()
	if y <= 0 {
		t.Fatal("held against the bottom, the text does not scroll")
	}
	tt.Advance(300 * time.Millisecond)
	if _, more := area.ed.ownScroll(); more <= y {
		t.Errorf("the text stopped at %v", more)
	}
	before, _ := spanOf(tt)
	floatTo(tt, "update", 0, 1000-4*lh)
	after, _ := spanOf(tt)
	if got := before/9 - after/9; got < 3 || got > 5 {
		t.Errorf("4 lines back from the edge moved the caret %d lines up", got)
	}
	_, y = area.ed.ownScroll()
	tt.Advance(300 * time.Millisecond)
	if _, now := area.ed.ownScroll(); now != y {
		t.Errorf("away from the edge, the text went on from %v to %v", y, now)
	}
	// To the very end, and back to the very start.
	floatTo(tt, "update", 0, 3000)
	tt.Advance(5 * time.Second)
	if a, _ := spanOf(tt); a/9 != 59 {
		t.Errorf("held on, the caret is in line %d, want the last", a/9)
	}
	floatTo(tt, "update", 0, -3000)
	tt.Advance(5 * time.Second)
	if a, _ := spanOf(tt); a/9 != 0 {
		t.Errorf("held at the top, the caret is in line %d, want the first", a/9)
	}
	floatTo(tt, "end", 0, 0)
	_, y = area.ed.ownScroll()
	tt.Advance(300 * time.Millisecond)
	if _, now := area.ed.ownScroll(); now != y {
		t.Errorf("let go of, the text scrolls from %v to %v", y, now)
	}
}

// TestKeyboardFloatOneLine: in an input of one line the pointer moves the
// caret across alone, and stops at the start however far it goes.
func TestKeyboardFloatOneLine(t *testing.T) {
	withOverscroll(t, overscrollBounce)
	v := NewSignal("hello world")
	tt := NewTester(func() {
		TextInput(v).Label("Name").Style(style.Width(300), style.Height(44))
	}, 340, 300)
	t.Cleanup(tt.Close)
	tt.Frame()
	r := box(t, tt, "Name")
	tapAt(tt, Point{r.X + 250, r.Y + 22})
	f := tt.e.touch.(*fingers)
	if a, _ := spanOf(tt); a != 11 {
		t.Fatalf("the tap put the caret at %d", a)
	}
	back := f.middle(t, 11).X - f.middle(t, 5).X
	floatTo(tt, "begin", 100, 100)
	floatTo(tt, "update", 100-back, 300)
	if a, b := spanOf(tt); a != 5 || b != 5 {
		t.Errorf("the caret is at %d to %d, want 5", a, b)
	}
	floatTo(tt, "update", -1000, 0)
	if a, _ := spanOf(tt); a != 0 {
		t.Errorf("far left, the caret is at %d", a)
	}
}

// TestKeyboardFloatEnds: a finger landing on the window takes the caret
// back from the keyboard, text selected starts from its end, and what
// takes no text has none to move.
func TestKeyboardFloatEnds(t *testing.T) {
	withOverscroll(t, overscrollBounce)
	tt, _, area := areaTester(t)
	r := box(t, tt, "Rule")
	floatTo(tt, "begin", 0, 0) // nothing has the focus
	floatTo(tt, "update", 0, 50)
	at := Point{r.X + 40, r.Y + 60}
	tapAt(tt, at)
	f := tt.e.touch.(*fingers)
	tapTwice(tt, at)
	a, b := spanOf(tt)
	if a == b {
		t.Fatal("two taps chose nothing")
	}
	lh := f.middle(t, b+9).Y - f.middle(t, b).Y
	floatTo(tt, "begin", 0, 0)
	floatTo(tt, "update", 0, lh)
	if x, y := spanOf(tt); x != b+9 || y != b+9 {
		t.Errorf("from %d to %d selected, a line down is %d to %d, want %d", a, b, x, y, b+9)
	}
	tapAt(tt, Point{r.X + 200, r.Y + 20})
	now, _ := spanOf(tt)
	floatTo(tt, "update", 0, 4*lh)
	if x, y := spanOf(tt); x != now || y != now || f.tx.held != handleNone {
		t.Errorf("after the tap the keyboard moved the caret from %d to %d", now, x)
	}
	// The focus goes while the keyboard holds the caret.
	floatTo(tt, "begin", 0, 0)
	if f.tx.held == handleNone {
		t.Fatal("the keyboard holds no caret")
	}
	tt.e.setFocus(0, false)
	tt.Advance(time.Second)
	if f.tx.held != handleNone || f.tx.drag.floats {
		t.Error("with the focus gone, the caret is still held")
	}
	tapAt(tt, at)
	now, _ = spanOf(tt)
	// The text goes read-only.
	area.ReadOnly(true)
	tt.Frame()
	floatTo(tt, "begin", 0, 0)
	floatTo(tt, "update", 0, 4*lh)
	if x, _ := spanOf(tt); x != now {
		t.Errorf("in a read-only text the keyboard moved the caret from %d to %d", now, x)
	}
}
