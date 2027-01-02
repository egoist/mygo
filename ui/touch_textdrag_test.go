package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
)

// numbered is n lines, "line 000" on.
func numbered(n int) string {
	lines := make([]string, n)
	for i := range lines {
		lines[i] = fmt.Sprintf("line %03d", i)
	}
	return strings.Join(lines, "\n")
}

// areaTester is a page that scrolls, which takes the keyboard away as a
// finger pans it, with a text area 200 high of 60 lines in it.
func areaTester(t *testing.T) (tt *Tester, page Element, area *TextAreaElement) {
	t.Helper()
	v := NewSignal(numbered(60))
	tt = NewTester(func() {
		page = ScrollView().KeyboardDismiss().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			Box().Style(style.Height(100), style.NoShrink(true))
			area = TextArea(v)
			area.Label("Rule").Style(style.Width(300), style.Height(200), style.Padding(10), style.NoShrink(true))
			Box().Style(style.Height(900), style.NoShrink(true))
		})
	}, 340, 500)
	t.Cleanup(tt.Close)
	tt.Frame()
	return tt, page, area
}

// spanOf returns the selection of the text area or input with the focus,
// in all of its text, -1 without one.
func spanOf(tt *Tester) (int, int) {
	ed, ok := tt.e.editor().(*textEdit)
	if !ok {
		return -1, -1
	}
	return min(ed.anchor, ed.caret), max(ed.anchor, ed.caret)
}

// middle is the middle of the caret before rune i of the area, in the window.
func (f *fingers) middle(t *testing.T, i int) Point {
	t.Helper()
	ed, ok := f.e.editor().(*textEdit)
	if !ok {
		t.Fatal("the input has the focus no more")
	}
	u := ed.unitsOf(i)
	b, _, _ := contentClient{ed.client()}.BoundsForRange(TextInputRange{Start: u, End: u})
	return Point{float32(b.X), float32(b.Y + b.H/2)}
}

func tapAt(tt *Tester, p Point) {
	tt.FingerDown(p)
	tt.Advance(50 * time.Millisecond)
	tt.FingerUp(p)
	tt.Advance(400 * time.Millisecond)
}

// keepsCaret checks that the caret held shows while it stays.
func keepsCaret(t *testing.T, tt *Tester) {
	t.Helper()
	for range 20 {
		tt.Advance(100 * time.Millisecond)
		if !tt.e.caretShown(tt.e.focused) {
			t.Error("the caret held blinks")
			return
		}
	}
}

// TestTouchDragsCaret: on iOS a finger that lands on the caret of the
// input with the focus and moves drags it, up, down and across, as far
// from the finger as it was, with the magnifier: nothing scrolls and the
// keyboard stays.
func TestTouchDragsCaret(t *testing.T) {
	withOverscroll(t, overscrollBounce)
	tt, page, area := areaTester(t)
	r := box(t, tt, "Rule")
	tapAt(tt, Point{r.X + 40, r.Y + 60})
	f := tt.e.touch.(*fingers)
	caret, _ := spanOf(tt)
	line := caret / 9
	if caret == 0 || line == 0 {
		t.Fatalf("the tap put the caret at %d", caret)
	}
	c := f.middle(t, caret)
	lh := f.middle(t, caret+9).Y - c.Y
	// Below it and to its side, as a finger is.
	from := Point{c.X + 6, c.Y + 12}
	tt.FingerDown(from)
	for _, step := range []struct{ lines, runes int }{{1, 0}, {3, 0}, {3, 2}, {-1, 2}, {-1, -2}, {0, 0}} {
		to := f.middle(t, caret+step.runes)
		p := Point{from.X + to.X - c.X + 1, from.Y + float32(step.lines)*lh}
		tt.FingerMove(p)
		tt.Advance(16 * time.Millisecond)
		want := caret + 9*step.lines + step.runes
		if a, b := spanOf(tt); a != want || b != want {
			t.Errorf("%d lines and %d letters on: the caret is at %d to %d, want %d", step.lines, step.runes, a, b, want)
		}
		if _, ok := tt.Magnifier(); !ok {
			t.Errorf("%d lines and %d letters on: no magnifier", step.lines, step.runes)
		}
	}
	keepsCaret(t, tt)
	tt.FingerUp(from)
	tt.Advance(100 * time.Millisecond)
	if _, ok := tt.Magnifier(); ok {
		t.Error("the magnifier stays as the finger lifts")
	}
	if y, _ := scrollOf(tt, page); y != 0 {
		t.Errorf("the page scrolled to %v", y)
	}
	if _, y := area.ed.ownScroll(); y != 0 {
		t.Errorf("the text scrolled to %v", y)
	}
	if !tt.Focused("Rule") {
		t.Error("the keyboard went")
	}

	// A tap on the caret is still one: the menu shows.
	tapAt(tt, f.middle(t, caret))
	if menu, _ := tt.EditMenu(); !slices.Contains(menu, "selectAll") {
		t.Errorf("a tap on the caret shows %q", menu)
	}

	// Away from the caret, the finger scrolls the text.
	away := Point{r.X + 200, r.Y + 150}
	tt.FingerDown(away)
	for i := range 5 {
		tt.Advance(16 * time.Millisecond)
		tt.FingerMove(Point{away.X, away.Y - float32(i+1)*15})
	}
	if _, y := area.ed.ownScroll(); y <= 0 {
		t.Error("a finger away from the caret scrolls nothing")
	}
	if area.ed.caret != caret {
		t.Errorf("a finger away from the caret moved it to %d", area.ed.caret)
	}
}

// TestTouchHoldDragsCaret: on iOS a finger held on a text to edit places
// the caret there and drags it, with the magnifier, until it lifts, when
// the edit menu shows; it chooses no word and scrolls nothing. On Android
// it chooses a word.
func TestTouchHoldDragsCaret(t *testing.T) {
	withOverscroll(t, overscrollBounce)
	tt, page, area := areaTester(t)
	r := box(t, tt, "Rule")
	at := Point{r.X + 40, r.Y + 60}
	hold(tt, at)
	a, b := spanOf(tt)
	if !tt.Focused("Rule") || a != b || a == 0 {
		t.Fatalf("held: the focus %v, selected %d to %d", tt.Focused("Rule"), a, b)
	}
	if _, ok := tt.Magnifier(); !ok {
		t.Error("no magnifier as the finger holds the text")
	}
	f := tt.e.touch.(*fingers)
	lh := f.middle(t, a+9).Y - f.middle(t, a).Y
	to := Point{at.X, at.Y + 3*lh}
	for i := range 6 {
		tt.Advance(16 * time.Millisecond)
		tt.FingerMove(Point{at.X, at.Y + float32(i+1)*lh/2})
	}
	if c, d := spanOf(tt); c != a+27 || d != c {
		t.Errorf("three lines down: selected %d to %d, want %d", c, d, a+27)
	}
	tt.FingerUp(to)
	tt.Advance(100 * time.Millisecond)
	if menu, _ := tt.EditMenu(); !slices.Contains(menu, "selectAll") {
		t.Errorf("lifted: the edit menu shows %q", menu)
	}
	if _, ok := tt.Magnifier(); ok {
		t.Error("the magnifier stays as the finger lifts")
	}
	y, _ := scrollOf(tt, page)
	if _, own := area.ed.ownScroll(); y != 0 || own != 0 {
		t.Errorf("the page scrolled to %v, the text to %v", y, own)
	}

	withOverscroll(t, overscrollStretch)
	tt, _, area = areaTester(t)
	hold(tt, at)
	if a, b := spanOf(tt); b-a != 3 && b-a != 4 {
		t.Errorf("on Android, held on a word: selected %d to %d", a, b)
	}
	tt.FingerUp(at)
	tapAt(tt, Point{r.X + 200, r.Y + 140})
	tt.Advance(5 * time.Second) // the caret's handle goes
	caret, _ := spanOf(tt)
	c := tt.e.touch.(*fingers).middle(t, caret)
	tt.FingerDown(Point{c.X, c.Y})
	tt.FingerMove(Point{c.X, c.Y - 30})
	tt.FingerMove(Point{c.X, c.Y - 60})
	if area.ed.caret != caret {
		t.Errorf("on Android, a finger from the caret moved it to %d", area.ed.caret)
	}
}

// TestTouchCaretInSheet: a finger on the caret, or on a handle, of a text
// that does not scroll leaves no drag to the native sheet around it.
func TestTouchCaretInSheet(t *testing.T) {
	withOverscroll(t, overscrollBounce)
	v := NewSignal("one\ntwo\nthree")
	tt := NewTester(func() {
		TextArea(v).Label("Note").Style(style.Width(300), style.Height(200))
	}, 340, 300)
	t.Cleanup(tt.Close)
	tt.Frame()
	tapAt(tt, Point{200, 20})
	f := tt.e.touch.(*fingers)
	if !tt.SurfaceScrollsAt(f.middle(t, 3), 20) {
		t.Error("the sheet takes a finger on the caret")
	}
	if tt.SurfaceScrollsAt(Point{200, 150}, 20) {
		t.Error("the text keeps a finger away from the caret")
	}
	tapTwice(tt, f.middle(t, 5))
	_, _, end, _, _ := f.handles()
	if !tt.SurfaceScrollsAt(Point{float32(end.X), float32(end.Y + end.H)}, 20) {
		t.Error("the sheet takes a finger on a handle")
	}
}

// TestTouchCaretInOneLine: the caret of an input of one line goes along it
// with the finger; up and down the finger pans the page, as from anywhere
// else on the input.
func TestTouchCaretInOneLine(t *testing.T) {
	withOverscroll(t, overscrollBounce)
	v := NewSignal("hello world")
	var page Element
	tt := NewTester(func() {
		page = ScrollView().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			TextInput(v).Label("Name").Style(style.Width(300), style.Height(44), style.NoShrink(true))
			Box().Style(style.Height(900), style.NoShrink(true))
		})
	}, 340, 300)
	t.Cleanup(tt.Close)
	tt.Frame()
	r := box(t, tt, "Name")
	tapAt(tt, Point{r.X + 200, r.Center().Y})
	f := tt.e.touch.(*fingers)
	c := f.middle(t, 11)
	tt.FingerDown(c)
	tt.FingerMove(Point{f.middle(t, 6).X + 1, c.Y})
	if a, b := spanOf(tt); a != 6 || b != 6 {
		t.Errorf("dragged to world: the caret is at %d to %d", a, b)
	}
	tt.FingerUp(Point{f.middle(t, 6).X + 1, c.Y})
	tt.FingerDown(f.middle(t, 6))
	for i := range 4 {
		tt.Advance(16 * time.Millisecond)
		tt.FingerMove(Point{f.middle(t, 6).X, c.Y - float32(i+1)*10})
	}
	if y, _ := scrollOf(tt, page); y <= 0 {
		t.Error("a finger going up from the caret does not pan the page")
	}
}

// chooses leaves "line" of the line n chosen, as two taps on it do.
func chooses(t *testing.T, tt *Tester, n int) *fingers {
	t.Helper()
	f := tt.e.touch.(*fingers)
	p := f.middle(t, 9*n+1)
	tapTwice(tt, p)
	if a, b := spanOf(tt); a != 9*n || b != 9*n+4 {
		t.Fatalf("two taps on the line %d chose %d to %d", n, a, b)
	}
	return f
}

// TestTouchHandleScrollsInput: a handle held near the bottom or the top of
// a text area scrolls its text on, the selection following the lines that
// come in, and the other end, out of sight, stays; it stops as the finger
// comes back in, and as it lifts. So does the caret.
func TestTouchHandleScrollsInput(t *testing.T) {
	withOverscroll(t, overscrollBounce)
	tt, page, area := areaTester(t)
	scroll := func() float32 { _, y := area.ed.ownScroll(); return y }
	r := box(t, tt, "Rule")
	tapAt(tt, Point{r.X + 200, r.Y + 20})
	f := chooses(t, tt, 1)

	// Down with the end.
	_, _, end, _, _ := f.handles()
	from := Point{float32(end.X), float32(end.Y + end.H + 4)}
	low := Point{from.X, r.Y + r.H - 2}
	lh := f.middle(t, 9).Y - f.middle(t, 0).Y
	tt.FingerDown(from)
	if f.tx.held != handleEnd {
		t.Fatalf("the finger holds %d", f.tx.held)
	}
	tt.FingerMove(low)
	last := -1
	for range 60 {
		tt.Advance(16 * time.Millisecond)
		_, b := spanOf(tt)
		if b < last {
			t.Fatalf("the end went back from %d to %d", last, b)
		}
		last = b
		if off := low.Y - f.middle(t, b).Y; off > 2.5*lh {
			t.Fatalf("the end is %v above the finger, in lines %v high", off, lh)
		}
	}
	y := scroll()
	a, b := spanOf(tt)
	if y <= 200 || a != 9 || b < 9*20 {
		t.Fatalf("held at the bottom: scrolled to %v, selected %d to %d", y, a, b)
	}
	if p := f.middle(t, b); p.Y < r.Y || p.Y > r.Y+r.H {
		t.Errorf("the end dragged shows at %v, out of the area", p)
	}
	back := Point{from.X, r.Y + 100}
	tt.FingerMove(back)
	tt.Advance(32 * time.Millisecond)
	y = scroll()
	tt.Advance(200 * time.Millisecond)
	if scroll() != y {
		t.Error("the text scrolls on with the finger back in")
	}
	tt.FingerMove(low)
	tt.Advance(100 * time.Millisecond)
	tt.FingerUp(low)
	tt.Advance(32 * time.Millisecond)
	y = scroll()
	tt.Advance(200 * time.Millisecond)
	if scroll() != y {
		t.Error("the text scrolls on with the finger off")
	}
	if menu, _ := tt.EditMenu(); !slices.Contains(menu, "copy") {
		t.Errorf("lifted: the edit menu shows %q", menu)
	}

	// Up with the start, from there: the end stays, out of sight.
	tapAt(tt, Point{r.X + 200, r.Y + 100})
	caret, _ := spanOf(tt)
	n := caret / 9
	chooses(t, tt, n)
	_, start, _, _, _ := f.handles()
	from = Point{float32(start.X), float32(start.Y - 4)}
	tt.FingerDown(from)
	if f.tx.held != handleStart {
		t.Fatalf("the finger holds %d", f.tx.held)
	}
	y = scroll()
	tt.FingerMove(Point{from.X, r.Y + 2})
	for range 400 {
		was := scroll()
		tt.Advance(16 * time.Millisecond)
		if scroll() > was {
			t.Fatalf("the text went on from %v to %v, to the end out of sight", was, scroll())
		}
	}
	if a, b := spanOf(tt); a != 0 || b != 9*n+4 || scroll() != 0 {
		t.Errorf("held at the top: selected %d to %d, scrolled to %v, want 0 to %d at 0", a, b, scroll(), 9*n+4)
	}
	tt.FingerUp(Point{from.X, r.Y + 2})
	tt.Advance(100 * time.Millisecond)
	if scroll() != 0 {
		t.Errorf("lifted, the text goes to %v", scroll())
	}

	// The caret, down to the end of the text.
	tapAt(tt, Point{r.X + 20, r.Y + 60})
	caret, _ = spanOf(tt)
	c := f.middle(t, caret)
	tt.FingerDown(c)
	tt.FingerMove(Point{c.X, r.Y + r.H + 20})
	for range 200 {
		tt.Advance(16 * time.Millisecond)
	}
	if a, b := spanOf(tt); a != b || a/9 != 59 {
		t.Errorf("the caret held under the bottom: at %d to %d, in the line %d", a, b, a/9)
	}
	tt.FingerUp(Point{c.X, r.Y + r.H + 20})
	if p, _ := scrollOf(tt, page); p != 0 {
		t.Errorf("the page scrolled to %v", p)
	}
}

// TestTouchHandleTakenNearEdge: a handle taken near an edge, and one moved
// along its line, scrolls nothing until the finger goes toward the edge.
func TestTouchHandleTakenNearEdge(t *testing.T) {
	withOverscroll(t, overscrollBounce)
	tt, _, area := areaTester(t)
	r := box(t, tt, "Rule")
	tapAt(tt, Point{r.X + 20, r.Y + r.H - 14})
	caret, _ := spanOf(tt)
	f := tt.e.touch.(*fingers)
	_, y := area.ed.ownScroll()
	c := f.middle(t, caret)
	tt.FingerDown(c)
	tt.FingerMove(Point{c.X + 20, c.Y})
	tt.Advance(300 * time.Millisecond)
	if _, now := area.ed.ownScroll(); now != y {
		t.Errorf("taken near the bottom, the text scrolled from %v to %v", y, now)
	}
	tt.FingerMove(Point{c.X + 20, c.Y + 12})
	tt.Advance(300 * time.Millisecond)
	if _, now := area.ed.ownScroll(); now <= y {
		t.Error("toward the bottom, the text does not scroll")
	}
}

// TestTouchHandleScrollsAround: a text area as high as its text scrolls in
// what holds it while a finger holds a handle near the bottom of what the
// keyboard leaves of it, as far as the text goes.
func TestTouchHandleScrollsAround(t *testing.T) {
	withOverscroll(t, overscrollBounce)
	v := NewSignal(numbered(60))
	var page Element
	tt := NewTester(func() {
		page = ScrollView().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			TextArea(v).Lines(1, 100).Label("Note").Style(style.Width(300), style.NoShrink(true))
			Box().Style(style.Height(900), style.NoShrink(true))
		})
	}, 340, 600)
	t.Cleanup(tt.Close)
	tt.Frame()
	tapAt(tt, Point{200, 20})
	tt.SetInsets(0, 0, 250, 0) // the keyboard
	f := chooses(t, tt, 2)
	_, _, end, _, _ := f.handles()
	from := Point{float32(end.X), float32(end.Y + end.H + 4)}
	tt.FingerDown(from)
	low := Point{from.X, 348}
	tt.FingerMove(low)
	tt.Advance(time.Second)
	y, _ := scrollOf(tt, page)
	_, b := spanOf(tt)
	if y <= 100 || b < 9*15 {
		t.Fatalf("held over the keyboard: scrolled to %v, selected to %d", y, b)
	}
	if p := f.middle(t, b); p.Y > 350 {
		t.Errorf("the end dragged is under the keyboard, at %v", p)
	}
	for range 1200 {
		tt.Advance(16 * time.Millisecond)
	}
	r := box(t, tt, "Note")
	if bottom := r.Y + r.H; bottom < 340 || bottom > 360 {
		t.Errorf("the page scrolls on to where the text ends at %v, not over the keyboard", bottom)
	}
	if _, b := spanOf(tt); b/9 != 59 {
		t.Errorf("selected to %d, in the line %d", b, b/9)
	}
	tt.FingerUp(low)
}

// TestTouchHandleScrollsOneLine: a handle held at the side of an input of
// one line brings in the rest of it.
func TestTouchHandleScrollsOneLine(t *testing.T) {
	withOverscroll(t, overscrollBounce)
	text := strings.Repeat("word ", 40) + "last"
	v := NewSignal(text)
	tt := NewTester(func() {
		Column().Style(style.Padding(20), style.Align(style.Start)).Children(func() {
			TextInput(v).Label("Note").Style(style.Width(200))
		})
	}, 400, 200)
	t.Cleanup(tt.Close)
	tt.Frame()
	r := box(t, tt, "Note")
	tapTwice(tt, Point{r.X + 20, r.Center().Y})
	f := tt.e.touch.(*fingers)
	for _, side := range []int{handleEnd, handleStart} {
		_, start, end, sel, ok := f.handles()
		if !ok {
			t.Fatal("no handles show")
		}
		line, to := end, r.X+r.W-2
		if side == handleStart {
			line, to = start, r.X+2
			_ = sel
		}
		from := Point{float32(line.X), float32(line.Y + line.H)}
		tt.FingerDown(from)
		tt.FingerMove(Point{to, from.Y})
		for range 400 {
			tt.Advance(16 * time.Millisecond)
		}
		tt.FingerUp(Point{to, from.Y})
		a, b := spanOf(tt)
		if side == handleEnd {
			if a != 0 || b != len(text) {
				t.Errorf("the end held at the right: selected %d to %d of %d", a, b, len(text))
			}
			// A word at the end, for its start to go back from.
			tapTwice(tt, Point{r.X + r.W - 25, r.Center().Y})
		} else if a != 0 || b != len(text) {
			t.Errorf("the start held at the left: selected %d to %d of %d", a, b, len(text))
		}
	}
}

// TestTouchHandleScrollsSelectable: a handle of a selection in a Selectable
// container, and in a text alone, held near the bottom of what scrolls
// them scrolls it, the selection following, until the finger lifts.
func TestTouchHandleScrollsSelectable(t *testing.T) {
	withOverscroll(t, overscrollBounce)
	for _, name := range []string{"container", "text"} {
		var page Element
		tt := NewTester(func() {
			page = ScrollView().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Start)).Children(func() {
				if name == "text" {
					Text(numbered(60)).Selectable()
					return
				}
				Column().Selectable().Children(func() {
					for l := range strings.SplitSeq(numbered(60), "\n") {
						Text(l)
					}
				})
			})
		}, 300, 200)
		tt.Frame()
		p := Point{10, 30}
		hold(tt, p)
		tt.FingerUp(p)
		s := scopeEnds(t, tt)
		first := copied(tt)
		from := Point{float32(s.end.X), float32(s.end.Y + s.end.H + 4)}
		tt.FingerDown(from)
		tt.FingerMove(Point{from.X, 195})
		tt.Advance(time.Second)
		y, _ := scrollOf(tt, page)
		got := copied(tt)
		if y <= 100 || !strings.HasPrefix(got, first) || strings.Count(got, "\n") < 15 {
			t.Errorf("%s: held at the bottom: scrolled to %v, %d lines chosen", name, y, strings.Count(got, "\n")+1)
		}
		tt.FingerUp(Point{from.X, 195})
		tt.Advance(32 * time.Millisecond)
		y, _ = scrollOf(tt, page)
		tt.Advance(300 * time.Millisecond)
		if now, _ := scrollOf(tt, page); now != y {
			t.Errorf("%s: scrolls on with the finger off, from %v to %v", name, y, now)
		}
		tt.Close()
	}
}

// TestTouchStartHandleKeepsLine: the start of a selection taken by its
// knob, over its line, stays in its line as the finger goes along it.
func TestTouchStartHandleKeepsLine(t *testing.T) {
	withOverscroll(t, overscrollBounce)
	tt, _, _ := areaTester(t)
	r := box(t, tt, "Rule")
	tapAt(tt, Point{r.X + 200, r.Y + 20})
	f := chooses(t, tt, 4)
	_, start, _, _, _ := f.handles()
	from := Point{float32(start.X), float32(start.Y - 4)}
	tt.FingerDown(from)
	to := Point{f.middle(t, 9*4+2).X + 1, from.Y}
	tt.FingerMove(to)
	if a, b := spanOf(tt); a != 9*4+2 || b != 9*4+4 {
		t.Errorf("two letters along: selected %d to %d, want %d to %d", a, b, 9*4+2, 9*4+4)
	}
	tt.FingerUp(to)
}
