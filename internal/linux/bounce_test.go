//go:build linux && !android && (amd64 || arm64 || loong64)

package linux

import (
	"testing"

	"github.com/egoist/mygo/internal/platform"
)

type bounceTestHandler struct{ platform.WindowHandler }

func (bounceTestHandler) Focused() {}
func (bounceTestHandler) Blurred() {}

func TestBounceClearsUrgencyOnActivation(t *testing.T) {
	savedXlib := xlib
	savedActive := gtkWindowIsActive
	savedNative := gtkWidgetGetNative
	savedSurface := gtkNativeGetSurface
	savedVisible := gtkWidgetGetVisible
	t.Cleanup(func() {
		xlib = savedXlib
		gtkWindowIsActive = savedActive
		gtkWidgetGetNative = savedNative
		gtkNativeGetSurface = savedSurface
		gtkWidgetGetVisible = savedVisible
	})

	urgent := map[ptr]bool{}
	urgencyCalls := 0
	xlib.setUrgency = func(surface ptr, v bool) {
		urgent[surface] = v
		urgencyCalls++
	}
	activeWin := map[ptr]bool{}
	gtkWindowIsActive = func(w ptr) bool { return activeWin[w] }
	gtkWidgetGetNative = func(w ptr) ptr { return w }
	gtkNativeGetSurface = func(w ptr) ptr { return w }
	gtkWidgetGetVisible = func(ptr) bool { return true }

	b := &Backend{
		onX11:   true,
		windows: map[int]*window{},
	}
	h := bounceTestHandler{}
	w1 := &window{b: b, id: 1, win: 101, opts: &platform.WindowOptions{Focusable: true}, h: h}
	w2 := &window{b: b, id: 2, win: 102, opts: &platform.WindowOptions{Focusable: true}, h: h}
	noFocus := &window{b: b, id: 3, win: 103, opts: &platform.WindowOptions{Focusable: false}, h: h}
	pop := &window{b: b, id: 4, win: 104, opts: &platform.WindowOptions{Focusable: true}, popover: true, h: h}
	closed := &window{b: b, id: 5, win: 105, opts: &platform.WindowOptions{Focusable: true}, closed: true, h: h}
	b.windows[1] = w1
	b.windows[2] = w2
	b.windows[3] = noFocus
	b.windows[4] = pop
	b.windows[5] = closed
	a := appController{b: b}

	t.Run("bounce while inactive clears when a focusable window activates", func(t *testing.T) {
		clear(urgent)
		clear(activeWin)
		urgencyCalls = 0

		a.Bounce(false)
		if !urgent[w1.win] || !urgent[w2.win] {
			t.Fatalf("after Bounce: urgent = %v, want w1 and w2 urgent", urgent)
		}
		if _, ok := urgent[pop.win]; ok {
			t.Fatalf("popover should not get urgency hint: %v", urgent)
		}
		if _, ok := urgent[closed.win]; ok {
			t.Fatalf("closed window should not get urgency hint: %v", urgent)
		}

		// A non-focusable window cannot clear bounce urgency.
		activeWin[noFocus.win] = true
		noFocus.activeChanged()
		activeWin[noFocus.win] = false
		if !urgent[w1.win] || !urgent[w2.win] {
			t.Fatalf("non-focusable window cleared urgency: %v", urgent)
		}

		// Activating one focusable window clears urgency on every window.
		activeWin[w1.win] = true
		w1.activeChanged()
		if urgent[w1.win] || urgent[w2.win] || urgent[noFocus.win] {
			t.Fatalf("after activation: urgent = %v, want all cleared", urgent)
		}

		// Blurring and re-activating does not clear again (no extra X11 calls).
		callsAfterClear := urgencyCalls
		activeWin[w1.win] = false
		w1.activeChanged()
		activeWin[w1.win] = true
		w1.activeChanged()
		if urgencyCalls != callsAfterClear {
			t.Fatalf("re-activation called setUrgency %d extra times, want 0", urgencyCalls-callsAfterClear)
		}
	})

	t.Run("bounce while already active is a no-op", func(t *testing.T) {
		clear(urgent)
		clear(activeWin)
		urgencyCalls = 0

		activeWin[w1.win] = true
		a.Bounce(false)
		if urgencyCalls != 0 {
			t.Fatalf("Bounce while active called setUrgency %d times, want 0", urgencyCalls)
		}
	})

	t.Run("CancelBounce clears urgency and stops activation from clearing later FlashFrame", func(t *testing.T) {
		clear(urgent)
		clear(activeWin)
		urgencyCalls = 0

		id := a.Bounce(true)
		if !urgent[w1.win] || !urgent[w2.win] {
			t.Fatalf("after Bounce(true): urgent = %v", urgent)
		}
		a.CancelBounce(id)
		if urgent[w1.win] || urgent[w2.win] {
			t.Fatalf("after CancelBounce: urgent = %v, want cleared", urgent)
		}

		// Separate FlashFrame(true) is not cleared by activation because no bounce is pending.
		w2.FlashFrame(true)
		activeWin[w1.win] = true
		w1.activeChanged()
		if !urgent[w2.win] {
			t.Fatalf("activation cleared FlashFrame after CancelBounce: %v", urgent)
		}
	})
}
