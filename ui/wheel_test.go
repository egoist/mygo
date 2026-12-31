package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/style"
)

// A notch of a mouse wheel scrolls as far as the platform says, in DIPs,
// gliding there over wheelDuration rather than jumping.
func TestWheelNotchGlides(t *testing.T) {
	var sv Element
	tt := NewTester(func() {
		sv = ScrollView().Style(style.Width(200), style.Height(100)).Children(func() {
			Box().Style(style.Height(2000), style.Width(style.Fill))
		})
	}, 200, 100)
	tt.Frame()
	notch := func() {
		tt.e.event(platform.SurfaceEvent{Kind: platform.PointerScroll, X: 50, Y: 50, DY: 40})
	}
	notch()
	tt.Advance(wheelDuration / 3)
	mid := tt.e.x(sv.id).scroll.scrollY
	if mid <= 0 || mid >= 40 {
		t.Fatalf("a third of the way through the glide, it scrolled %v of 40", mid)
	}
	tt.Advance(wheelDuration)
	if got := tt.e.x(sv.id).scroll.scrollY; got != 40 {
		t.Fatalf("a notch of 40 DIPs scrolled %v", got)
	}
	// Two notches in a row go twice as far.
	notch()
	tt.Advance(time.Millisecond)
	notch()
	tt.Advance(2 * wheelDuration)
	if got := tt.e.x(sv.id).scroll.scrollY; got != 120 {
		t.Fatalf("two more notches scrolled to %v, want 120", got)
	}
	if tt.FrameRequested() {
		t.Error("the glide asks for frames once it ended")
	}
}

// A frame that waits for the display moves a glide to the time it was
// asked for, not the clock's. A notch that comes while it waits starts a
// glide after that time: the glide starts with the frame, so that it
// never moves back, in that frame or in the next ones, whose times lag
// the clock.
func TestWheelGlidesWhileFrameWaitsForDisplay(t *testing.T) {
	ms := func(t0 time.Time, n int) time.Time { return t0.Add(time.Duration(n) * time.Millisecond) }
	p := Point{100, 100}
	firstFrame := func(delay time.Duration) (*Tester, *ScrollState) {
		s := NewScrollState()
		tt := wheelView(s)
		t.Cleanup(tt.Close)
		wheelNotch(tt, p, 100)

		requested := tt.now.Add(wheelDuration / 3)
		tt.h.clock = requested.Add(delay)
		tt.e.frame(requested)
		return tt, s
	}
	_, onTime := firstFrame(0)
	tt, s := firstFrame(refresh)
	want, prev := onTime.Y(), s.Y()
	if want <= 0 || want >= 100 {
		t.Fatalf("glide at the requested time: %v, want partway to 100", want)
	}
	if prev != want {
		t.Fatalf("glide at the delayed frame: %v, want %v", prev, want)
	}

	// The next notch comes at 10 ms, while the frame asked for at 5 ms
	// waits; that frame and those after it run 2 or 3 ms late.
	t0 := tt.h.clock
	tt.h.clock = ms(t0, 10)
	wheelNotch(tt, p, 100)
	for _, f := range []struct{ asked, clock int }{{5, 12}, {11, 14}, {27, 30}, {43, 45}} {
		tt.h.clock = ms(t0, f.clock)
		tt.e.frame(ms(t0, f.asked))
		y := s.Y()
		if y < prev || y >= 200 {
			t.Fatalf("the frame asked for at %d ms scrolled from %v to %v, want on toward 200", f.asked, prev, y)
		}
		prev = y
	}
	if prev == want {
		t.Fatalf("the frames after the notch left the offset at %v", prev)
	}

	tt.frameAt(ms(t0, 43).Add(wheelDuration))
	if s.Y() != 200 || tt.FrameRequested() {
		t.Fatalf("after two notches: at %v, frames asked for %v", s.Y(), tt.FrameRequested())
	}
}

// A glide lands where its notches go exactly, however many frames it
// takes: its steps do not add up their rounding.
func TestWheelLandsExactly(t *testing.T) {
	s := NewScrollState()
	tt := wheelView(s)
	p := Point{100, 100}
	tt.MoveTo(p)
	for _, to := range []float32{100, 200, 300} {
		wheelNotch(tt, p, 100)
		for range 30 {
			tt.Frame()
		}
		if s.Y() != to {
			t.Fatalf("a notch glided to %v, want %v", s.Y(), to)
		}
	}
}

// A wheel spun fast sends a notch just before each frame, as AppKit
// delivers the notches it coalesced right before the display's refresh.
// Each notch adds to the glide from where its ease is by then, so every
// frame moves a good share of what the notches have left to go: the
// content follows the wheel from the second frame, rather than crawling
// and then coasting on for thousands of DIPs once the wheel stops.
func TestWheelFastNotchesKeepUp(t *testing.T) {
	const notch, notches = 50, 12
	spin := func(t *testing.T, tt *Tester, at func() float32) {
		p := Point{50, 50}
		tt.MoveTo(p)
		t0 := tt.now
		var last time.Time
		for i := 1; i <= notches; i++ {
			frame := t0.Add(time.Duration(i) * refresh)
			last = frame.Add(-200 * time.Microsecond)
			tt.h.clock = last
			wheelNotch(tt, p, notch)
			tt.frameAt(frame)
			if behind := float32(i*notch) - at(); i >= 3 && behind > 4*notch {
				t.Fatalf("frame %d: scrolled %v of %v, %v behind the wheel", i, at(), i*notch, behind)
			}
		}
		// Once the wheel stops, the last notch's glide ends on time.
		tt.frameAt(last.Add(wheelDuration))
		if got := at(); got != notches*notch || tt.FrameRequested() {
			t.Fatalf("after the wheel stopped: scrolled %v of %v, frames asked for %v", got, notches*notch, tt.FrameRequested())
		}
	}
	t.Run("ScrollView", func(t *testing.T) {
		s := NewScrollState()
		tt := wheelView(s)
		defer tt.Close()
		tt.Frame()
		spin(t, tt, s.Y)
	})
	t.Run("List", func(t *testing.T) {
		tt, l := listWheelView()
		defer tt.Close()
		spin(t, tt, func() float32 { return listOffset(tt, l) })
	})
}

// A plain vertical mouse wheel scrolls a standalone horizontal-only
// scroll container sideways (including in RTL), while leaving touchpad
// vertical gestures, ScrollBoth containers, and horizontal strips nested
// inside a scrollable vertical container untouched (#4967).
func TestVerticalWheelScrollsHorizontalOnlyContainer(t *testing.T) {
	t.Run("standalone horizontal ScrollView", func(t *testing.T) {
		s := NewScrollState()
		tt := NewTester(func() {
			ScrollView().TrackScroll(s).Style(style.Width(300), style.Height(80), style.Direction(style.Horizontal), style.Overflow(style.ScrollX)).Children(func() {
				Box().Style(style.Width(1000), style.Height(40), style.NoShrink(true))
			})
		}, 300, 100)
		tt.Frame()
		tt.Wheel(Point{100, 40}, 0, 120, false, 0)
		tt.Advance(wheelDuration)
		if s.X() != 120 {
			t.Fatalf("vertical wheel on horizontal-only ScrollView scrolled to X=%v, want 120", s.X())
		}
		tt.Wheel(Point{100, 40}, 0, -40, false, 0)
		tt.Advance(wheelDuration)
		if s.X() != 80 {
			t.Fatalf("upward wheel scrolled to X=%v, want 80", s.X())
		}
	})

	t.Run("RTL horizontal container", func(t *testing.T) {
		s := NewScrollState()
		tt := NewTester(func() {
			Row().TrackScroll(s).Style(style.Width(200), style.Height(60), style.Overflow(style.ScrollX)).Children(func() {
				Box().Style(style.Width(600), style.Height(40), style.NoShrink(true))
			})
		}, 200, 80)
		tt.SetDirection(RightToLeft)
		tt.Wheel(Point{100, 30}, 0, 80, false, 0)
		tt.Advance(wheelDuration)
		if s.X() != 80 {
			t.Fatalf("vertical wheel in RTL scrolled to X=%v, want 80", s.X())
		}
	})

	t.Run("touchpad vertical scroll stays vertical", func(t *testing.T) {
		s := NewScrollState()
		tt := NewTester(func() {
			ScrollView().TrackScroll(s).Style(style.Width(300), style.Height(80), style.Direction(style.Horizontal), style.Overflow(style.ScrollX)).Children(func() {
				Box().Style(style.Width(1000), style.Height(40), style.NoShrink(true))
			})
		}, 300, 100)
		tt.Scroll(Point{100, 40}, 0, 120)
		if s.X() != 0 {
			t.Fatalf("precise vertical touchpad scroll moved horizontal container to X=%v, want 0", s.X())
		}
	})

	t.Run("nested inside vertical ScrollView scrolls parent instead", func(t *testing.T) {
		outer, inner := NewScrollState(), NewScrollState()
		tt := NewTester(func() {
			ScrollView().TrackScroll(outer).Style(style.Width(300), style.Height(200)).Children(func() {
				Column().Children(func() {
					Row().TrackScroll(inner).Style(style.Width(300), style.Height(80), style.Overflow(style.ScrollX), style.NoShrink(true)).Children(func() {
						Box().Style(style.Width(1000), style.Height(40), style.NoShrink(true))
					})
					Box().Style(style.Width(300), style.Height(600), style.NoShrink(true))
				})
			})
		}, 300, 200)
		tt.Wheel(Point{100, 40}, 0, 120, false, 0)
		tt.Advance(wheelDuration)
		if outer.Y() != 120 || inner.X() != 0 {
			t.Fatalf("nested strip trapped vertical wheel: outer.Y=%v inner.X=%v", outer.Y(), inner.X())
		}
		// Even at the top of the outer vertical ScrollView, an upward wheel
		// does not hijack the nested horizontal strip sideways.
		outer.ScrollTo(0, 0)
		inner.ScrollTo(100, 0)
		tt.Frame()
		tt.Wheel(Point{100, 40}, 0, -40, false, 0)
		tt.Advance(wheelDuration)
		if inner.X() != 100 {
			t.Fatalf("upward wheel at outer top hijacked inner horizontal strip: inner.X=%v, want 100", inner.X())
		}
		// Shift+wheel still scrolls the nested horizontal strip explicitly.
		tt.Wheel(Point{100, 40}, 0, 40, false, Shift)
		tt.Advance(wheelDuration)
		if inner.X() != 140 {
			t.Fatalf("Shift+wheel on nested horizontal strip scrolled to X=%v, want 140", inner.X())
		}
	})

	t.Run("ScrollBoth stays vertical", func(t *testing.T) {
		s := NewScrollState()
		tt := NewTester(func() {
			Box().TrackScroll(s).Style(style.Width(200), style.Height(100), style.Overflow(style.ScrollBoth)).Children(func() {
				Box().Style(style.Width(600), style.Height(40), style.NoShrink(true))
			})
		}, 200, 100)
		tt.Wheel(Point{100, 50}, 0, 80, false, 0)
		tt.Advance(wheelDuration)
		if s.X() != 0 {
			t.Fatalf("ScrollBoth container moved sideways on vertical wheel: X=%v", s.X())
		}
	})
}
