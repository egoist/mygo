package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/style"
)

// Click clicks the button a user means, not a toast above it showing the
// same words, which Find, looking at the layers on top first, finds.
func TestTesterClickPrefersWhatTakesClicks(t *testing.T) {
	var ctx *Context
	saved := 0
	tt := NewTester(func() {
		ctx = cur()
		Button("Save").OnClick(func() { saved++ })
	}, 400, 300)
	ctx.Toast("Save")
	tt.Frame()
	toast, _ := tt.Find("Save")
	if toast.Y < 200 {
		t.Fatalf("Find found %v, not the toast near the bottom", toast)
	}
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	if saved != 1 {
		t.Error("Click clicked the toast, not the button")
	}
	// A text that takes no clicks is clicked when nothing covers it.
	if err := tt.Click("Save"); err != nil || saved != 2 {
		t.Errorf("clicked %d times: %v", saved, err)
	}
}

// Click returns an error, clicking nothing, when what shows s is covered.
func TestTesterClickCovered(t *testing.T) {
	clicks := 0
	tt := NewTester(func() {
		Box().Style(style.Width(200), style.Height(200)).Children(func() {
			Button("Under").Style(style.Position(style.Absolute), style.Left(10), style.Top(10)).OnClick(func() { clicks++ })
			Box().Style(style.Position(style.Absolute), style.Width(200), style.Height(200)).OnClick(func() {})
		})
	}, 300, 300)
	if err := tt.Click("Under"); err == nil || clicks != 0 {
		t.Errorf("clicked a covered button: %v, %d clicks", err, clicks)
	}
}

// Find gives the box an element shows in, posed: moved by its Pose, by a
// Draggable's offset, and on its way in, by its Enter. Click clicks
// there.
func TestTesterFindPosed(t *testing.T) {
	offset := NewSignal(Point{})
	in := NewSignal(false)
	clicks := 0
	tt := NewTester(func() {
		Box().Label("posed").Style(style.Width(40), style.Height(40), style.Translate(100, 50))
		Box().Label("card").Style(style.Width(40), style.Height(40)).Draggable(offset, DraggableOptions{}).OnClick(func() { clicks++ })
		Show(in.Get, func() {
			Box().Label("entering").Style(style.Width(40), style.Height(40), style.Enter(style.X(200)),
				Animate(&Transition{Animation: Animation{Duration: 100 * time.Millisecond, Ease: Linear}}))
		})
	}, 400, 400)
	if r := box(t, tt, "posed"); r.X != 100 || r.Y != 50 {
		t.Errorf("the posed box at %v, not moved by its Pose", r)
	}
	in.Set(true)
	tt.Frame()
	r := box(t, tt, "entering")
	if r.X <= 0 {
		t.Errorf("the box on its way in at %v, not where its Enter shows it", r)
	}
	tt.Advance(time.Second)
	if r := box(t, tt, "entering"); r.X != 0 {
		t.Errorf("the box in at %v, not where it rests", r)
	}
	offset.Set(Point{150, 200})
	tt.Advance(time.Second)
	if r := box(t, tt, "card"); abs32(r.X-150) > 0.5 || abs32(r.Y-240) > 0.5 {
		t.Errorf("the dragged card at %v, not moved by its offset", r)
	}
	if err := tt.Click("card"); err != nil || clicks != 1 {
		t.Errorf("Click on the dragged card: %v, %d clicks", err, clicks)
	}
}

// HasText matches a whole text, HasTextContaining part of one.
func TestTesterHasText(t *testing.T) {
	tt := NewTester(func() {
		Text("Deleted 3 items")
		Text("page /a/b")
	}, 300, 100)
	if !tt.HasText("Deleted 3 items") || tt.HasText("3 items") || tt.HasText("page /a") {
		t.Error("HasText matched part of a text, or missed a whole one")
	}
	if !tt.HasTextContaining("3 items") || !tt.HasTextContaining("page /a") || tt.HasTextContaining("4 items") {
		t.Error("HasTextContaining missed part of a text, or matched none")
	}
}

// A timer asks for no frame until it is due: FrameRequested is false
// while one waits, which NextTimer tells of. Every step moves the clock
// on by a frame of 16 ms.
func TestTesterTimers(t *testing.T) {
	var ctx *Context
	ran := false
	tt := NewTester(func() { ctx = cur() }, 100, 100)
	if _, ok := tt.NextTimer(); ok {
		t.Fatal("a timer before any was set")
	}
	ctx.After(time.Second, func() { ran = true })
	tt.Frame()
	if tt.FrameRequested() {
		t.Error("a timer waiting asked for a frame")
	}
	d, ok := tt.NextTimer()
	if !ok || d != time.Second-16*time.Millisecond {
		t.Fatalf("NextTimer = %v, %v; want a second less the frame", d, ok)
	}
	// Advance(x) moves the clock on by x and a frame: 16 ms short of
	// the timer, then the frame after reaches it.
	tt.Advance(d - 32*time.Millisecond)
	if ran {
		t.Fatal("the timer ran early")
	}
	tt.Frame()
	if !ran || tt.Timers() != 0 {
		t.Errorf("the timer due did not run: ran %v, %d timers", ran, tt.Timers())
	}
}
