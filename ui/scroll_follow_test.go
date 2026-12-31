package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/style"
)

// A ScrollView following its end keeps it in view in the frame its
// content grows, or it shrinks, while it shows it; scrolled up, it stays
// there, and scrolled back to the end it follows again.
func TestScrollViewFollowEnd(t *testing.T) {
	s := NewScrollState()
	lines := NewSignal(10)
	composer := NewSignal[float32](0)
	tt := NewTester(func() {
		Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			ScrollView().FollowEnd().TrackScroll(s).Style(style.Width(style.Fill), style.Grow(1)).Children(func() {
				For(func() []int { return ints(lines.Get()) }, self, func(int) {
					Box().Style(style.Height(50), style.NoShrink(true))
				})
			})
			Box().Style(style.NoShrink(true), style.Dynamic(func() style.Attr { return style.Height(composer.Get()) }))
		})
	}, 200, 200)
	tt.Frame()
	if s.Y() != 300 || s.MaxY() != 300 {
		t.Fatalf("starts at its end: ten lines of 50 in 200: y %v of %v", s.Y(), s.MaxY())
	}
	lines.Set(20)
	tt.Frame()
	if s.Y() != 800 || s.MaxY() != 800 {
		t.Errorf("ten lines more, in the same frame: y %v of %v", s.Y(), s.MaxY())
	}
	composer.Set(60)
	tt.Frame()
	if s.Y() != 860 || s.MaxY() != 860 {
		t.Errorf("the view 60 shorter, in the same frame: y %v of %v", s.Y(), s.MaxY())
	}
	tt.Scroll(Point{100, 50}, 0, -100)
	lines.Set(30)
	tt.Frame()
	if s.Y() != 760 || s.MaxY() != 1360 {
		t.Errorf("scrolled up, then ten lines more: y %v of %v", s.Y(), s.MaxY())
	}
	s.ScrollTo(0, 1360)
	tt.Frame()
	lines.Set(31)
	tt.Frame()
	if s.Y() != 1410 || s.MaxY() != 1410 {
		t.Errorf("back at the end, a line more: y %v of %v", s.Y(), s.MaxY())
	}
	composer.Set(0)
	tt.Frame()
	if s.Y() != 1350 || s.MaxY() != 1350 {
		t.Errorf("the view taller again: y %v of %v", s.Y(), s.MaxY())
	}
}

// Without FollowEnd a ScrollView keeps its offset as its content grows.
func TestScrollViewKeepsOffsetWithoutFollowEnd(t *testing.T) {
	s := NewScrollState()
	lines := NewSignal(10)
	tt := NewTester(func() {
		ScrollView().TrackScroll(s).Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			For(func() []int { return ints(lines.Get()) }, self, func(int) {
				Box().Style(style.Height(50), style.NoShrink(true))
			})
		})
	}, 200, 200)
	tt.Frame()
	s.ScrollTo(0, 300)
	tt.Frame()
	lines.Set(20)
	tt.Frame()
	if s.Y() != 300 {
		t.Errorf("y %v, want 300", s.Y())
	}
}

// TestScrollViewFollowEndWheel starts a wheel glide before it moves the
// offset, while new content arrives in the same frame.
func TestScrollViewFollowEndWheel(t *testing.T) {
	s := NewScrollState()
	height := NewSignal[float32](1000)
	tt := NewTester(func() {
		ScrollView().FollowEnd().TrackScroll(s).Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			Box().Style(style.NoShrink(true), style.Dynamic(func() style.Attr { return style.Height(height.Get()) }))
		})
	}, 200, 200)
	p := Point{100, 100}
	tt.MoveTo(p)
	if s.Y() != 800 || s.Wheeling() || s.WheelingUp() {
		t.Fatalf("initial position: %v of %v", s.Y(), s.MaxY())
	}
	wheelNotch(tt, p, -40)
	if !s.Wheeling() || !s.WheelingUp() || s.Y() != 800 {
		t.Fatal("the wheel's upward intent must precede its movement")
	}
	height.Set(1100)
	// The next display time can be the notch's time, before the glide
	// has moved at all (as when content arrives in that same frame).
	tt.frameAt(tt.Now())
	if s.Y() != 800 || s.MaxY() != 900 {
		t.Fatalf("the new content pulled the view down: %v of %v", s.Y(), s.MaxY())
	}
	tt.Advance(time.Second)
	if s.Y() != 760 || s.Wheeling() || s.WheelingUp() {
		t.Fatalf("after the wheel: %v of %v", s.Y(), s.MaxY())
	}
	height.Set(1200)
	tt.Frame()
	if s.Y() != 760 {
		t.Fatalf("the reader was pulled back to the end: %v", s.Y())
	}
	s.ScrollTo(0, s.MaxY())
	tt.Frame()
	height.Set(1300)
	tt.Frame()
	if s.Y() != s.MaxY() || s.Y() != 1100 {
		t.Fatalf("returning to the end did not resume following: %v of %v", s.Y(), s.MaxY())
	}
}

func TestScrollStateWheelIntent(t *testing.T) {
	s := NewScrollState()
	if s.Wheeling() || s.WheelingUp() {
		t.Fatal("an unbound state has no wheel glide")
	}
	tt := wheelView(s)
	p := Point{100, 100}
	tt.MoveTo(p)
	s.ScrollTo(0, 400)
	tt.Frame()
	wheelNotch(tt, p, -40)
	if !s.Wheeling() || !s.WheelingUp() {
		t.Fatal("upward notch is pending")
	}
	wheelNotch(tt, p, 40)
	if !s.Wheeling() || s.WheelingUp() {
		t.Fatal("reversing the wheel should report downward intent")
	}
	s.ScrollTo(0, 100)
	tt.Frame()
	if s.Wheeling() || s.WheelingUp() || s.Y() != 100 {
		t.Fatal("a programmatic scroll did not cancel the wheel")
	}
	tt.Scroll(p, 0, 30)
	if s.Wheeling() || s.WheelingUp() {
		t.Fatal("precise touchpad scrolling is not a wheel glide")
	}
}

func TestListFollowEndWheel(t *testing.T) {
	s := NewScrollState()
	items := NewSignalFunc(ints(40), nil)
	tt := NewTester(func() {
		List(items, self, func(i int, _ ListRow) {
			Box().Style(style.Height(20), style.NoShrink(true))
		}).RowHeight(20).FollowEnd().RowStyle(style.Padding(0)).Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(0)).TrackScroll(s)
	}, 200, 200)
	p := Point{100, 100}
	tt.MoveTo(p)
	if s.Y() != 600 || s.Wheeling() || s.WheelingUp() {
		t.Fatalf("initial position: %v of %v", s.Y(), s.MaxY())
	}
	wheelNotch(tt, p, -40)
	if !s.Wheeling() || !s.WheelingUp() || s.Y() != 600 {
		t.Fatalf("expected pending upward wheel: wheeling=%v up=%v y=%v", s.Wheeling(), s.WheelingUp(), s.Y())
	}
	items.Set(ints(45))
	tt.frameAt(tt.Now())
	if s.Y() != 600 || s.MaxY() != 700 {
		t.Fatalf("new rows pulled the list down during pending wheel: %v of %v", s.Y(), s.MaxY())
	}
	tt.Advance(time.Second)
	if s.Y() != 560 || s.Wheeling() || s.WheelingUp() {
		t.Fatalf("after the wheel: %v of %v (wheeling=%v up=%v)", s.Y(), s.MaxY(), s.Wheeling(), s.WheelingUp())
	}
}
