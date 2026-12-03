package ui

import (
	"fmt"
	"image"
	"runtime"
	"slices"
	"testing"
	"time"
	"weak"
)

// stopping starts a Tester whose settles stop at a frame of motion shown
// again.
var stopping = TesterOptions{StopRepeats: true}

// TestStopRepeatsEndsMotionsFrames gives a Tester a view that moves on
// with the clock, which stands still: NewTester and Frame each run 20
// frames that show the same, but with StopRepeats the frame the view asks
// for and one that shows it again; the view still asks for its frame, and
// Advance runs one each refresh.
func TestStopRepeatsEndsMotionsFrames(t *testing.T) {
	open := false
	var width float32
	view := func(c *context) {
		c.AnimationFrame()
		bar := coreBox(c).Key("bar").Height(10).Background(RGB(0, 0, 0)).PassThrough()
		target := float32(10)
		if open {
			target = 90
		}
		width = bar.AnimateTo("width", target, Smooth)
		bar.Width(width)
	}
	if tt := coreNewTester(view, 100, 20); tt.rt.frame != 20 {
		t.Errorf("without StopRepeats, NewTester ran %d frames, want 20", tt.rt.frame)
	}
	tt := coreNewTesterWith(view, 100, 20, stopping)
	if got := tt.rt.frame; got != 2 {
		t.Errorf("NewTester ran %d frames, want 2", got)
	}
	open = true
	before := tt.rt.frame
	tt.Frame()
	if got := tt.rt.frame - before; got != 2 || width != 10 {
		t.Errorf("Frame ran %d frames, want 2, and the bar is %v wide, want 10 until the clock moves", got, width)
	}
	if !tt.FramePending() {
		t.Error("the view moving asks for no frame")
	}
	before = tt.rt.frame
	tt.Advance(50 * time.Millisecond)
	if got := tt.rt.frame - before; got != 3 || width <= 10 {
		t.Errorf("Advance ran %d frames, want 3 at 60 Hz, and the bar is %v wide", got, width)
	}
}

// TestStopRepeatsRunsFramesThatChangeWhatATesterTells has a view change
// one thing a test reads, frame after frame, while it asks for frames as
// what moves does: each frame but the last shows something the one before
// it did not, if not in pixels, so the settle runs them all.
func TestStopRepeatsRunsFramesThatChangeWhatATesterTells(t *testing.T) {
	cursors := []Cursor{CursorDefault, CursorPointer, CursorText, CursorMove, CursorResizeEW}
	announced := map[int]bool{}
	for _, tc := range []struct {
		name   string
		reader bool
		build  func(c *context, step int)
	}{
		{"pixels", false, func(c *context, step int) { coreBox(c).Size(10, 10).Background(RGB(uint8(40*step), 0, 0)) }},
		{"a label", false, func(c *context, step int) { coreBox(c).Size(10, 10).Label(fmt.Sprint("step ", step)) }},
		{"a target", false, func(c *context, step int) { coreBox(c).Key("target").Size(float32(10+step), 10).Clicked() }},
		{"the focus", false, func(c *context, step int) {
			for i := range 5 {
				if b := coreBox(c).Key(i).Size(10, 10).Focusable().FocusRing(false); i == step {
					b.Focus()
				}
			}
		}},
		{"the pointer's shape", false, func(c *context, step int) { coreBox(c).Size(100, 40).Cursor(cursors[step]) }},
		{"an announcement", false, func(c *context, step int) {
			if step > 0 && !announced[step] {
				announced[step] = true
				c.Announce(fmt.Sprint("step ", step))
			}
		}},
		{"what a screen reader reads", true, func(c *context, step int) {
			coreBox(c).Size(10, 10).Label("box").RoleDescription(fmt.Sprint("step ", step))
		}},
		{"what takes clicks", false, func(c *context, step int) {
			if b := coreBox(c).Key("target").Size(10, 10); step%2 == 1 {
				b.Clicked()
			}
		}},
		{"a target moved", false, func(c *context, step int) {
			coreBox(c).Key("target").Size(8, 8).Translate(float32(10*step), 0).Clicked()
		}},
		{"the caret", false, func(c *context, step int) {
			coreBox(c).Key("text").Size(60, 20).Focusable().FocusRing(false).AutoFocus().
				HandleInput(func(InputEvent) bool { return false }).TextCaret(Rect{X: float32(4 * step), W: 1, H: 16})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			from := uint64(0)
			last := 0
			tt := coreNewTesterWith(func(c *context) {
				c.AnimationFrame()
				step := 0
				if from != 0 {
					step = min(int(c.rt.frame-from)+1, 4)
				}
				last = step
				tc.build(c, step)
			}, 100, 40, stopping)
			if tc.reader {
				tt.UseScreenReader()
			}
			tt.Move(50, 20)
			from = tt.rt.frame + 1
			before := tt.rt.frame
			tt.Frame()
			if got := tt.rt.frame - before; got != 5 || last != 4 {
				t.Errorf("settled at step %d after %d frames, want step 4 after 5: 4 that change and 1 that repeats", last, got)
			}
		})
	}
}

// TestStopRepeatsGivesWorkTheFramesItAsks has the frames of a settle show
// the same while work goes on a slice a frame: a drawing that asks to be
// painted again as it works, as an editor highlights a long text; a view
// that tells it changed (Invalidate); and what a frame leaves to run
// after it (OpenURLThen's callback). The settle runs their frames until
// the work is done, as without motion.
func TestStopRepeatsGivesWorkTheFramesItAsks(t *testing.T) {
	for _, tc := range []struct {
		name  string
		build func(c *context, frame int, work *int)
	}{
		{"a drawing painted again", func(c *context, frame int, work *int) {
			coreBox(c).Size(10, 10).Draw(func(p *Painter, r Rect) {
				if *work < 10 {
					*work++
					p.AnimationFrame()
				}
			})
		}},
		{"a view that changed", func(c *context, frame int, work *int) {
			if *work < 10 {
				*work++
				c.Invalidate()
			}
		}},
		{"a callback after the frame", func(c *context, frame int, work *int) {
			if frame == 1 {
				c.OpenURLThen("https://example.com", func(error) { *work = 10 })
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work, from := 0, uint64(0)
			tt := coreNewTesterWith(func(c *context) {
				c.AnimationFrame()
				coreBox(c).Size(20, 20).Background(RGB(0, 0, 0))
				if from != 0 {
					tc.build(c, int(c.rt.frame-from), &work)
				}
			}, 40, 40, stopping)
			from = tt.rt.frame + 1
			tt.Frame()
			if work != 10 {
				t.Errorf("the work stopped at %d of 10", work)
			}
		})
	}
}

// TestStopRepeatsBuildsWhatInViewAsksFor shows a text once two boxes that
// draw nothing and take no input are in view, one built once the other
// is, with something moving and without: the frames until then look the
// same, but what InView read asks for the next, which the settle runs.
func TestStopRepeatsBuildsWhatInViewAsksFor(t *testing.T) {
	for _, moving := range []bool{false, true} {
		tt := coreNewTesterWith(func(c *context) {
			if moving {
				c.AnimationFrame()
			}
			if coreBox(c).Key("a").Size(5, 5).PassThrough().InView() {
				if coreBox(c).Key("b").Size(5, 5).PassThrough().InView() {
					coreText(c, "ready")
				}
			}
		}, 100, 100, stopping)
		if !tt.HasText("ready") {
			t.Errorf("moving %v: after %d frames the view shows %q", moving, tt.rt.frame, tt.Texts())
		}
	}
}

// TestStopRepeatsKeepsNothingOfItsFrames settles a view that moves with
// a bitmap, for a screen reader: once the settle ends, it keeps neither
// the states of the elements of the frames it compared nor what the
// screen reader got of them, and once the view stops showing the bitmap,
// nothing keeps its pixels.
func TestStopRepeatsKeepsNothingOfItsFrames(t *testing.T) {
	show := true
	b := NewBitmap(image.NewRGBA(image.Rect(0, 0, 64, 64)))
	pixels := weak.Make(b.img)
	tt := coreNewTesterWith(func(c *context) {
		if show {
			c.AnimationFrame()
			coreImage(c, b).Size(64, 64)
		}
		for i := range 50 {
			coreBox(c).Key(i).Size(10, 10).Label(fmt.Sprint("box ", i))
		}
	}, 100, 100, stopping)
	tt.UseScreenReader()
	tt.Frame()
	f := &tt.shown
	if slices.ContainsFunc(f.hits[:cap(f.hits)], func(h hit) bool { return h.st != nil }) {
		t.Error("the settle keeps states of its frames' elements")
	}
	if f.access != nil {
		t.Error("the settle keeps what the screen reader got of its frames")
	}
	show, b = false, nil
	tt.Frame()
	runtime.GC()
	if pixels.Value() != nil {
		t.Error("a bitmap the view no longer shows keeps its pixels")
	}
	runtime.KeepAlive(tt)
}
