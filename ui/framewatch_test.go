package ui

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
)

// A window an app watches reports its own frames. One it does not watch
// reports nothing, and stopping the watch leaves the next frame unmeasured.
func TestFrameWatch(t *testing.T) {
	var seen []FrameWatch
	n := NewSignal(0)
	watched := NewTester(func() {
		Text(func() string { return strings.Repeat("x", n.Get()+1) })
	}, 80, 60)
	watched.e.setFrameWatch(func(f FrameWatch) { seen = append(seen, f) })
	quiet := NewTester(func() {
		Box().Style(style.Width(20), style.Height(20))
	}, 80, 60)

	n.Set(1)
	watched.Frame()
	quiet.Frame()
	if len(seen) != 1 {
		t.Fatalf("watched window reported %d frames, want 1", len(seen))
	}
	if seen[0].ID == 0 || seen[0].Path != "drawn in memory" || !seen[0].Software {
		t.Fatalf("frame = %+v, want a counted software frame drawn in memory", seen[0])
	}
	if seen[0].Paint < 0 || seen[0].Present < 0 {
		t.Fatalf("frame times = %v, %v", seen[0].Paint, seen[0].Present)
	}

	watched.e.setFrameWatch(nil)
	watched.Frame()
	if len(seen) != 1 {
		t.Fatalf("a frame after the watch stopped was reported: %+v", seen)
	}
}
