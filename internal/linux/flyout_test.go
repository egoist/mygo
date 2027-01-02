//go:build linux && !android && (amd64 || arm64 || loong64)

package linux

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/internal/platform"
)

type flyoutHandler struct{ platform.WindowHandler }

// Regression test: a flyout presented as its window showed, before the
// window had painted and committed a frame on Wayland, waited in GDK for
// a configure the compositor sends only once the window shows on screen,
// and the frame that would show it stayed behind the wait.
func TestFlyoutWaitsForItsWindowToShow(t *testing.T) {
	saved := []any{
		gtkWidgetGetVisible, gtkWidgetGetMapped, gtkPopoverSetAutohide,
		gtkPopoverPopup, gtkPopoverPopdown, gtkPopoverGetAutohide,
		gtkWindowIsActive, gtkWidgetSetVisible, gtkWindowUnminimize,
		gIdleAddFull,
	}
	savedBackend := theBackend
	t.Cleanup(func() {
		gtkWidgetGetVisible = saved[0].(func(ptr) bool)
		gtkWidgetGetMapped = saved[1].(func(ptr) bool)
		gtkPopoverSetAutohide = saved[2].(func(ptr, bool))
		gtkPopoverPopup = saved[3].(func(ptr))
		gtkPopoverPopdown = saved[4].(func(ptr))
		gtkPopoverGetAutohide = saved[5].(func(ptr) bool)
		gtkWindowIsActive = saved[6].(func(ptr) bool)
		gtkWidgetSetVisible = saved[7].(func(ptr, bool))
		gtkWindowUnminimize = saved[8].(func(ptr))
		gIdleAddFull = saved[9].(func(priority int32, fn ptr, data ptr, notify ptr) uint32)
		theBackend = savedBackend
	})
	visible := map[ptr]bool{}
	mapped := map[ptr]bool{}
	gtkWidgetGetVisible = func(w ptr) bool { return visible[w] }
	gtkWidgetGetMapped = func(w ptr) bool { return mapped[w] }
	gtkWidgetSetVisible = func(w ptr, v bool) {
		visible[w] = v
		if !v {
			mapped[w] = false
		}
	}
	gtkWindowUnminimize = func(ptr) {}
	gtkPopoverSetAutohide = func(ptr, bool) {}
	gtkPopoverGetAutohide = func(ptr) bool { return false }
	gtkWindowIsActive = func(ptr) bool { return false }
	popups := 0
	gtkPopoverPopup = func(w ptr) { popups++; visible[w] = true }
	gtkPopoverPopdown = func(w ptr) { visible[w] = false }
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
		mapped[1], mapped[2] = false, false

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
			t.Fatalf("before the frame: presented %d times, %d wait, grab=%v", popups, len(parent.waitingFlyouts), child.flyoutGrab)
		}
		if !child.IsVisible() {
			t.Fatal("waiting flyout reported IsVisible() == false")
		}
		child.showFlyout(false) // asked again, it waits once and keeps grab
		if popups != 0 || !slices.Equal(parent.waitingFlyouts, []*window{child}) || !child.flyoutGrab {
			t.Fatalf("asked again: presented %d times, %d wait, grab=%v", popups, len(parent.waitingFlyouts), child.flyoutGrab)
		}
		if len(idles) != 0 {
			t.Fatalf("%d idles were queued before the window painted", len(idles))
		}

		// Mapping resets readiness and does not schedule an idle before paint.
		mapped[1] = true
		parent.flyoutsWait()
		if len(idles) != 0 || popups != 0 {
			t.Fatalf("mapped before paint: %d idles queued, presented %d times", len(idles), popups)
		}

		// Once the window paints a frame (after-paint), the idle is scheduled once.
		parent.flyoutsPainted()
		parent.flyoutsPainted()
		if len(idles) != 1 || popups != 0 {
			t.Fatalf("after paint: %d idles queued, presented %d times", len(idles), popups)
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

		// Hiding the parent resets readiness; a stale idle queued before Hide
		// must not present flyouts while the parent is unmapped or before its
		// next painted frame.
		idles = nil
		visible[2] = false
		parent.Hide()
		if parent.flyoutFrame || parent.flyoutScheduled {
			t.Fatalf("parent Hide left flyoutFrame=%v scheduled=%v", parent.flyoutFrame, parent.flyoutScheduled)
		}
		child.showFlyout(false)
		if popups != 2 || !slices.Equal(parent.waitingFlyouts, []*window{child}) {
			t.Fatalf("flyout shown while parent hidden: presented %d times, %d wait", popups, len(parent.waitingFlyouts))
		}
		// Simulate re-map -> paint -> Hide before the queued idle runs.
		mapped[1] = true
		parent.flyoutsWait()
		parent.flyoutsPainted()
		if len(idles) != 1 {
			t.Fatalf("re-show paint queued %d idles, want 1", len(idles))
		}
		parent.Hide()
		idles[0]() // stale idle from before Hide
		if popups != 2 || parent.flyoutFrame || len(parent.waitingFlyouts) != 1 {
			t.Fatalf("stale idle after parent Hide: presented %d times, frame=%v, %d wait", popups, parent.flyoutFrame, len(parent.waitingFlyouts))
		}

		// Hiding a flyout while it waits removes it so it does not appear later.
		child.hideFlyout()
		if child.IsVisible() || len(parent.waitingFlyouts) != 0 {
			t.Fatalf("hidden while waiting: visible=%v, %d wait", child.IsVisible(), len(parent.waitingFlyouts))
		}

		// A flyout that closed while waiting does not present either.
		other := &window{b: b, id: 3, win: 3, h: flyoutHandler{}, popover: true, opts: &platform.WindowOptions{Parent: parent}}
		b.windows[3] = other
		other.showFlyout(false)
		other.closed = true
		idles = nil
		mapped[1] = true
		parent.flyoutsWait()
		parent.flyoutsPainted()
		idles[0]()
		if popups != 2 || len(parent.waitingFlyouts) != 0 {
			t.Fatalf("a flyout that closed: presented %d times, %d wait", popups, len(parent.waitingFlyouts))
		}
	}
}
