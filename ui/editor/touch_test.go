package editor

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// swipe drags a finger from p by dx and dy, and lifts it once it rested.
func swipe(tt *tester, p ui.Point, dx, dy float32) {
	const n = 10
	tt.FingerDown(p)
	for i := float32(1); i <= n; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.FingerMove(ui.Point{X: p.X + dx*i/n, Y: p.Y + dy*i/n})
	}
	tt.Advance(time.Second)
	tt.FingerUp(ui.Point{X: p.X + dx, Y: p.Y + dy})
	tt.Frame()
}

// A finger scrolls the editor both ways, selecting nothing and leaving
// the caret. A tap places the caret, and a finger held chooses a word.
func TestFingerScrollsEditor(t *testing.T) {
	st := &State{Buffer: NewBuffer(strings.Repeat("some words "+strings.Repeat("x", 100)+"\n", 200))}
	tt := newTester(func() { View(st).Style(fillStyle) }, 300, 400)
	tt.Frame()
	if !tt.SurfaceScrollsAt(ui.Point{X: 150, Y: 300}, -20) {
		t.Error("a native sheet around it takes a finger going up")
	}
	stWide := &State{Buffer: st.Buffer}
	ttWide := newTester(func() { View(stWide).Style(fillStyle) }, 400, 200)
	ttWide.Frame()
	if !ttWide.SurfaceScrollsAt(ui.Point{X: 200, Y: 100}, -20) || !ttWide.SurfaceScrollsAt(ui.Point{X: 200, Y: 100}, 20) {
		t.Error("a native sheet around a wide editor takes vertical drags")
	}
	swipe(tt, ui.Point{X: 150, Y: 300}, 0, -200)
	if y := st.ScrollY(); y < 150 || y > 200 {
		t.Errorf("a finger going up 200 scrolled down %v", y)
	}
	swipe(tt, ui.Point{X: 250, Y: 200}, -150, 0)
	if x := st.ScrollX(); x < 100 || x > 150 {
		t.Errorf("a finger going left 150 scrolled across %v", x)
	}
	if sel := st.Selection(); sel != (Selection{}) {
		t.Errorf("scrolling selected %v", sel)
	}
	swipe(tt, ui.Point{X: 100, Y: 200}, 200, 0)
	if x := st.ScrollX(); x != 0 {
		t.Errorf("a finger going back scrolled to %v, want 0", x)
	}

	p := ui.Point{X: st.TextX() + 5, Y: 200}
	tt.FingerDown(p)
	tt.FingerUp(p)
	tt.Frame()
	if st.Cursor() == 0 || st.SelectedText() != "" {
		t.Errorf("a tap placed the caret at %d, selecting %q", st.Cursor(), st.SelectedText())
	}
	tt.FingerDown(p)
	tt.Advance(time.Second)
	tt.FingerUp(p)
	tt.Frame()
	if got := st.SelectedText(); got != "some" {
		t.Errorf("a finger held chose %q, want some", got)
	}
}

// A finger over an editor as high as its lines scrolls what is around it.
func TestFingerScrollsAroundFitContent(t *testing.T) {
	st := &State{Buffer: NewBuffer(strings.Repeat("line\n", 20)), FitContent: true}
	scroll := ui.NewScrollState()
	tt := newTester(func() {
		ui.ScrollView().TrackScroll(scroll).Style(fillStyle).Children(func() {
			View(st)
			ui.Box().Style(style.Height(1000), style.NoShrink(true))
		})
	}, 300, 400)
	tt.Frame()
	swipe(tt, ui.Point{X: 150, Y: 200}, 0, -100)
	if y := scroll.Y(); y < 50 || y > 100 || st.Selection() != (Selection{}) {
		t.Errorf("a finger going up 100 scrolled %v and selected %v", y, st.Selection())
	}
}

// Read-only editor.View and default read-only DiffView expose draggable
// touch selection handles and hold-to-drag selection without activating
// the system IME or allowing edits.
func TestTouchReadOnlyEditorHandlesAndHoldDrag(t *testing.T) {
	const src = "alpha beta gamma delta\n"
	st := &State{Buffer: NewBuffer(src), ReadOnly: true}
	tt := newTester(func() { View(st).Style(fillStyle) }, 390, 200)
	tt.Frame()

	// 1. Hold-and-drag without lifting extends selection by word.
	p := ui.Point{X: st.TextX() + 10, Y: 10}
	to := ui.Point{X: st.TextX() + 100, Y: 10}
	tt.FingerDown(p)
	tt.Advance(600 * time.Millisecond)
	tt.FingerMove(to)
	if _, ok := tt.Magnifier(); !ok {
		t.Error("no magnifier while hold-dragging read-only editor")
	}
	tt.FingerUp(to)
	tt.Frame()
	if got := st.SelectedText(); got == "alpha" || !strings.HasPrefix(got, "alpha ") {
		t.Fatalf("hold-drag on read-only editor selected %q, want extended selection", got)
	}
	if active, _ := tt.TextInputActive(); active {
		t.Error("read-only editor activated input methods")
	}
	if tt.TextInputState().Client != nil {
		t.Error("read-only editor exposed a platform IME client")
	}

	// 2. Clear selection and long-press a word, then drag its end handle.
	clear := ui.Point{X: st.TextX() + 10, Y: 100}
	tt.FingerDown(clear)
	tt.FingerUp(clear)
	tt.Frame()
	tt.FingerDown(p)
	tt.Advance(600 * time.Millisecond)
	tt.FingerUp(p)
	tt.Frame()
	if got := st.SelectedText(); got != "alpha" {
		t.Fatalf("long-press selected %q, want alpha", got)
	}
	b, _, ok := st.ed.BoundsForRange(ui.TextInputRange{Start: 5, End: 5})
	if !ok {
		t.Fatal("no bounds for end of alpha")
	}
	endHandle := ui.Point{X: b.X, Y: b.Y + b.H}
	tt.FingerDown(endHandle)
	dragTo := ui.Point{X: endHandle.X + 80, Y: endHandle.Y}
	tt.FingerMove(dragTo)
	if _, ok := tt.Magnifier(); !ok {
		t.Error("no magnifier while dragging read-only editor handle")
	}
	tt.FingerUp(dragTo)
	tt.Frame()
	if got := st.SelectedText(); got == "alpha" || !strings.HasPrefix(got, "alpha ") {
		t.Fatalf("handle drag on read-only editor selected %q, want extended selection", got)
	}
	tt.Type("MUTATED")
	if st.Buffer.String() != src {
		t.Errorf("read-only editor buffer mutated to %q", st.Buffer.String())
	}
}

func TestTouchReadOnlyDiffViewHandles(t *testing.T) {
	d := &DiffState{
		Old:    NewBuffer("alpha beta gamma\n"),
		New:    NewBuffer("alpha beta delta\n"),
		Layout: DiffSplit,
	}
	tt := newTester(func() { DiffView(d).Style(fillStyle) }, 600, 200)
	tt.Frame()
	tt.Frame()
	ed := &d.eds[0]
	r := ed.root.LayoutBounds()
	b0, _, ok := ed.BoundsForRange(ui.TextInputRange{Start: 1, End: 1})
	if !ok {
		t.Fatal("no bounds for alpha in DiffView")
	}
	p := ui.Point{X: r.X + b0.X + 2, Y: r.Y + b0.Y + b0.H/2}
	tt.FingerDown(p)
	tt.Advance(600 * time.Millisecond)
	tt.FingerUp(p)
	tt.Frame()
	if got := ed.selectedText(); got != "alpha" {
		t.Fatalf("long-press on read-only diff side selected %q, want alpha", got)
	}
	if active, _ := tt.TextInputActive(); active {
		t.Error("read-only DiffView activated input methods")
	}
	b, _, ok := ed.BoundsForRange(ui.TextInputRange{Start: 5, End: 5})
	if !ok {
		t.Fatal("no bounds for end of alpha in DiffView")
	}
	endHandle := ui.Point{X: r.X + b.X, Y: r.Y + b.Y + b.H}
	tt.FingerDown(endHandle)
	dragTo := ui.Point{X: endHandle.X + 70, Y: endHandle.Y}
	tt.FingerMove(dragTo)
	tt.FingerUp(dragTo)
	tt.Frame()
	if got := ed.selectedText(); got == "alpha" || !strings.HasPrefix(got, "alpha ") {
		t.Fatalf("handle drag on read-only DiffView selected %q, want extended selection", got)
	}
}
