package ui

import (
	"testing"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/style"
)

// TestSliderTouchScrubEnablesTouchEngine verifies that Windows-style
// Touch: true pointer events lazily enable engine.touch, scrub a StepSlider
// inside a ScrollView while keeping PointerPress active (so the slider's
// held knob lens animates), and still let vertical swipes scroll the page.
func TestSliderTouchScrubEnablesTouchEngine(t *testing.T) {
	val := NewSignal(20.0)
	scroll := NewScrollState()
	tt := NewTester(func() {
		ScrollView().TrackScroll(scroll).Style(style.Width(300), style.Height(200)).Children(func() {
			Box().Style(style.Height(40), style.NoShrink(true))
			StepSlider(val, 0, 100, 10).Label("Level").Style(style.Width(240))
			Box().Style(style.Height(500), style.NoShrink(true))
		})
	}, 300, 200)
	// Start with e.touch == nil as a fresh desktop window does.
	tt.e.touch = nil

	info, ok := tt.AccessByRole(RoleSlider, "Level")
	if !ok {
		t.Fatal("slider not found")
	}
	r := info.Bounds
	midY := float64(r.Y + r.H*0.5)

	// Horizontal finger drag scrubs slider and keeps it pressed without scrolling.
	tt.e.event(platform.SurfaceEvent{Kind: platform.PointerMove, X: float64(r.X + 20), Y: midY, Touch: true, Pointer: platform.PointerTouch})
	tt.e.event(platform.SurfaceEvent{Kind: platform.PointerDown, X: float64(r.X + 20), Y: midY, Clicks: 1, Touch: true, Pointer: platform.PointerTouch})
	if tt.e.touch == nil {
		t.Fatal("expected Touch: true pointer event to lazily enable e.touch")
	}
	if tt.e.pressed == 0 {
		t.Fatal("expected slider to remain pressed immediately on touch down (needed for held glass lens)")
	}
	tt.e.event(platform.SurfaceEvent{Kind: platform.PointerMove, X: float64(r.X + r.W - 10), Y: midY, Touch: true, Pointer: platform.PointerTouch})
	if tt.e.pressed == 0 {
		t.Fatal("expected slider to stay pressed while scrubbing horizontally")
	}
	tt.e.event(platform.SurfaceEvent{Kind: platform.PointerUp, X: float64(r.X + r.W - 10), Y: midY, Clicks: 1, Touch: true, Pointer: platform.PointerTouch})
	tt.e.event(platform.SurfaceEvent{Kind: platform.PointerLeave, Touch: true})
	tt.Frame()

	if val.Peek() < 90 {
		t.Fatalf("expected horizontal touch drag to scrub slider near 100, got %v", val.Peek())
	}
	if scroll.Y() != 0 {
		t.Fatalf("expected horizontal touch drag on slider not to scroll page, got Y=%v", scroll.Y())
	}

	// Vertical finger swipe starting on the slider scrolls the ScrollView cleanly
	// once the finger moves past the touch slop and continues vertically.
	sx := float64(r.X + r.W*0.5)
	tt.e.event(platform.SurfaceEvent{Kind: platform.PointerMove, X: sx, Y: midY, Touch: true, Pointer: platform.PointerTouch})
	tt.e.event(platform.SurfaceEvent{Kind: platform.PointerDown, X: sx, Y: midY, Clicks: 1, Touch: true, Pointer: platform.PointerTouch})
	tt.e.event(platform.SurfaceEvent{Kind: platform.PointerMove, X: sx, Y: midY - 16, Touch: true, Pointer: platform.PointerTouch})
	tt.e.event(platform.SurfaceEvent{Kind: platform.PointerMove, X: sx, Y: midY - 76, Touch: true, Pointer: platform.PointerTouch})
	tt.e.event(platform.SurfaceEvent{Kind: platform.PointerUp, X: sx, Y: midY - 76, Clicks: 1, Touch: true, Pointer: platform.PointerTouch})
	tt.e.event(platform.SurfaceEvent{Kind: platform.PointerLeave, Touch: true})
	tt.Frame()

	if scroll.Y() <= 0 {
		t.Fatalf("expected vertical swipe over slider to scroll page, got Y=%v", scroll.Y())
	}
}
