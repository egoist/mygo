package ui

import (
	"testing"

	"github.com/egoist/mygo/style"
)

// LimitsFunc bounds the panes from the room they share, in the layout pass
// that gives the split its size: a cap of a fifth of the room follows the
// room at once, without reading Bounds() and posting to the next frame.
func TestSplitLimitsFuncFollowTheRoom(t *testing.T) {
	size := NewSignal[float32](300)
	var sp *SplitElement
	tt := NewTester(func() {
		sp = Split(size,
			func() { Box().Label("a").Style(style.Width(style.Fill), style.Height(style.Fill)) },
			func() { Box().Label("b").Style(style.Width(style.Fill), style.Height(style.Fill)) },
		)
		sp.Style(style.Width(style.Fill), style.Height(style.Fill))
		sp.LimitsFunc(func(room float32) SplitLimits { return SplitLimits{FirstMax: room / 5} })
	}, 500, 300)
	tt.Frame()
	// 500 DIPs of room, so the first pane stops at 100.
	if a, b := splitPanes(t, tt); a.W != 100 || b.X != 101 {
		t.Fatalf("panes %v and %v", a, b)
	}
	// More room and the maximum follows it, in the same frame.
	tt.Resize(1000, 300)
	tt.Frame()
	if a, _ := splitPanes(t, tt); a.W != 200 {
		t.Errorf("wide: %v, want 200", a.W)
	}
	// The divider stops at the maximum the room gives now.
	tt.Drag(Point{200.5, 150}, Point{600, 150})
	tt.Frame()
	if a, _ := splitPanes(t, tt); a.W != 200 {
		t.Errorf("dragged past the maximum: %v", a.W)
	}
	// Limits replaces the function, so the width is no longer capped.
	sp.Limits(SplitLimits{})
	tt.Frame()
	tt.Drag(Point{200.5, 150}, Point{900, 150})
	tt.Frame()
	if a, _ := splitPanes(t, tt); a.W < 890 {
		t.Errorf("after Limits: %v, want about 900", a.W)
	}
}
