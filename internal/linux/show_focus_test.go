//go:build linux && !android && (amd64 || arm64 || loong64)

package linux

import (
	"testing"
	"time"

	"github.com/egoist/mygo/internal/platform"
)

// A window being shown with the keyboard is not asked for it again before the
// window manager placed it: Mutter would put it below the one that had it.
func TestFocusLeavesAShowingWindowAlone(t *testing.T) {
	savedVisible, savedSetVisible, savedPresent, savedUnminimize, savedNative :=
		gtkWidgetGetVisible, gtkWidgetSetVisible, gtkWindowPresent, gtkWindowUnminimize, gtkWidgetGetNative
	t.Cleanup(func() {
		gtkWidgetGetVisible = savedVisible
		gtkWidgetSetVisible = savedSetVisible
		gtkWindowPresent = savedPresent
		gtkWindowUnminimize = savedUnminimize
		gtkWidgetGetNative = savedNative
	})
	gtkWidgetGetNative = func(ptr) ptr { return 0 }
	gtkWidgetGetVisible = func(ptr) bool { return true }
	gtkWidgetSetVisible = func(ptr, bool) {}
	gtkWindowUnminimize = func(ptr) {}
	presented := 0
	gtkWindowPresent = func(ptr) { presented++ }

	b := &Backend{windows: map[int]*window{}}
	opts := platform.WindowOptions{Focusable: true}
	w, other := &window{b: b, id: 1, win: 1, opts: &opts}, &window{b: b, id: 2, win: 2, opts: &opts}
	for _, tc := range []struct {
		name  string
		setup func()
		asks  int
	}{
		{"just shown", func() {}, 0},
		{"placed", func() { w.framed = true }, 1},
		{"shown without the keyboard", func() { w.noUserTime = true }, 1},
		{"another shown since", func() { b.showing = other }, 1},
		{"another visible shown since", func() { other.Show() }, 2},
		{"hidden since", func() { w.Hide() }, 1},
		{"long ago", func() { b.showingSince = time.Now().Add(-2 * time.Second) }, 1},
		{"another focused since", func() { other.presentFocused() }, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w.framed, w.noUserTime = false, false
			b.showing, b.showingSince, presented = w, time.Now(), 0
			tc.setup()
			w.presentFocused()
			if presented != tc.asks {
				t.Errorf("asked %d times for the keyboard, want %d", presented, tc.asks)
			}
		})
	}

	t.Run("show again leaves showing window alone", func(t *testing.T) {
		w.framed, w.noUserTime = false, false
		b.showing, b.showingSince, presented = w, time.Now(), 0
		w.Show()
		if presented != 0 {
			t.Errorf("Show asked %d times for the keyboard, want 0", presented)
		}
	})
}
