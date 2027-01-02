//go:build linux && !android && (amd64 || arm64 || loong64)

package linux

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/internal/platform"
)

type flyoutHandler struct{ platform.WindowHandler }

// Regression test: a flyout presented as its window showed, before the
// window was on screen, waited in GDK for a configure the compositor
// sends only once the window shows, and the frame that would show it
// stayed behind the wait.
func TestFlyoutWaitsForItsWindowToShow(t *testing.T) {
	saved := []any{gtkWidgetGetVisible, gtkPopoverSetAutohide, gtkPopoverPopup, gtkPopoverGetAutohide, gtkWindowIsActive, gIdleAddFull}
	savedBackend := theBackend
	t.Cleanup(func() {
		gtkWidgetGetVisible, gtkPopoverSetAutohide = saved[0].(func(ptr) bool), saved[1].(func(ptr, bool))
		gtkPopoverPopup, gtkPopoverGetAutohide = saved[2].(func(ptr)), saved[3].(func(ptr) bool)
		gtkWindowIsActive, gIdleAddFull = saved[4].(func(ptr) bool), saved[5].(func(priority int32, fn ptr, data ptr, notify ptr) uint32)
		theBackend = savedBackend
	})
	visible := map[ptr]bool{}
	gtkWidgetGetVisible = func(w ptr) bool { return visible[w] }
	gtkPopoverSetAutohide = func(ptr, bool) {}
	gtkPopoverGetAutohide = func(ptr) bool { return false }
	gtkWindowIsActive = func(ptr) bool { return false }
	popups := 0
	gtkPopoverPopup = func(w ptr) { popups++; visible[w] = true }
	var idles []func()
	gIdleAddFull = func(priority int32, fn ptr, data ptr, _ ptr) uint32 {
		if priority != idlePriority || fn != cbFlyoutsShown {
			t.Errorf("an idle of priority %d was queued, want %d for the frame of the window", priority, idlePriority)
			return 0
		}
		idles = append(idles, func() {
			if w := theBackend.window(data); w != nil {
				w.flyoutsShown()
			}
		})
		return 1
	}

	for _, x11 := range []bool{false, true} {
		b := &Backend{onX11: x11, windows: map[int]*window{}}
		theBackend = b
		parent := &window{b: b, id: 1, win: 1, opts: &platform.WindowOptions{}}
		flyout := &platform.Flyout{Focusable: true}
		child := &window{b: b, id: 2, win: 2, h: flyoutHandler{}, popover: true, flyout: *flyout,
			opts: &platform.WindowOptions{Focusable: true, Parent: parent, Flyout: flyout}}
		b.windows[1], b.windows[2] = parent, child
		popups, idles = 0, nil
		visible[1], visible[2] = false, false

		// The flyout asks to show as the window does, before a frame of it.
		child.showFlyout(true)
		if x11 {
			// X presents a popup without waiting for the compositor.
			if popups != 1 || len(parent.waitingFlyouts) != 0 {
				t.Fatalf("X11: presented %d times, %d wait", popups, len(parent.waitingFlyouts))
			}
			continue
		}
		if popups != 0 || !slices.Equal(parent.waitingFlyouts, []*window{child}) || !child.flyoutGrab {
			t.Fatalf("before the frame: presented %d times, %d wait", popups, len(parent.waitingFlyouts))
		}
		child.showFlyout(false) // asked again, it waits once
		if popups != 0 || !slices.Equal(parent.waitingFlyouts, []*window{child}) {
			t.Fatalf("asked again: presented %d times, %d wait", popups, len(parent.waitingFlyouts))
		}
		if len(idles) != 0 {
			t.Fatalf("%d frames were queued before the window mapped", len(idles))
		}
		// The window maps: the frame after it presents the flyout.
		idles = nil
		parent.flyoutsWait() // as cbWindowMap tells that it mapped
		if len(idles) != 1 || popups != 0 {
			t.Fatalf("mapped: %d frames queued, presented %d times", len(idles), popups)
		}
		idles[0]()
		if popups != 1 || !parent.flyoutFrame || len(parent.waitingFlyouts) != 0 || !slices.Equal(b.flyouts, []*window{child}) {
			t.Fatalf("after the frame: presented %d times, %d wait, %d shown", popups, len(parent.waitingFlyouts), len(b.flyouts))
		}
		// A flyout asked for now presents at once.
		visible[2] = false
		child.showFlyout(false)
		if popups != 2 {
			t.Fatalf("a flyout after the frame: presented %d times", popups)
		}
		// One that closed while it waits does not.
		visible[2] = false
		parent.flyoutFrame = false
		other := &window{b: b, id: 3, win: 3, h: flyoutHandler{}, popover: true, opts: &platform.WindowOptions{Parent: parent}}
		b.windows[3] = other
		other.showFlyout(false)
		other.closed = true
		parent.flyoutsShown()
		if popups != 2 || len(parent.waitingFlyouts) != 0 {
			t.Fatalf("a flyout that closed: presented %d times, %d wait", popups, len(parent.waitingFlyouts))
		}
	}
}
