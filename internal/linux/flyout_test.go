//go:build linux && !android && (amd64 || arm64 || loong64)

package linux

import (
	"slices"
	"testing"
	"unsafe"

	"github.com/egoist/mygo/internal/platform"
)

type flyoutHandler struct {
	platform.WindowHandler
	onFocus    func()
	onBlur     func()
	onWillShow func()
}

func (h flyoutHandler) Focused() {
	if h.onFocus != nil {
		h.onFocus()
	}
}

func (h flyoutHandler) Blurred() {
	if h.onBlur != nil {
		h.onBlur()
	}
}

type flyoutShowTestHandler struct {
	flyoutHandler
}

func (h flyoutShowTestHandler) WillShowFlyout() {
	if h.onWillShow != nil {
		h.onWillShow()
	}
}

type flyoutStubs struct {
	visible  map[ptr]bool
	mapped   map[ptr]bool
	autohide map[ptr]bool
	popups   int
	popupLog []ptr
	idles    []func()
}

func setupFlyoutStubs(t *testing.T) *flyoutStubs {
	t.Helper()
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
	st := &flyoutStubs{
		visible:  map[ptr]bool{},
		mapped:   map[ptr]bool{},
		autohide: map[ptr]bool{},
	}
	gtkWidgetGetVisible = func(w ptr) bool { return st.visible[w] }
	gtkWidgetGetMapped = func(w ptr) bool { return st.mapped[w] }
	gtkWidgetSetVisible = func(w ptr, v bool) {
		st.visible[w] = v
		if !v {
			st.mapped[w] = false
		}
	}
	gtkWindowUnminimize = func(ptr) {}
	gtkPopoverSetAutohide = func(w ptr, v bool) { st.autohide[w] = v }
	gtkPopoverGetAutohide = func(w ptr) bool { return st.autohide[w] }
	gtkWindowIsActive = func(ptr) bool { return false }
	gtkPopoverPopup = func(w ptr) {
		st.popups++
		st.popupLog = append(st.popupLog, w)
		st.visible[w] = true
		st.mapped[w] = true
	}
	gtkPopoverPopdown = func(w ptr) {
		st.visible[w] = false
		st.mapped[w] = false
	}
	gIdleAddFull = func(priority int32, fn ptr, data ptr, _ ptr) uint32 {
		if priority != idlePriority || fn != cbFlyoutsShown {
			t.Errorf("an idle of priority %d was queued, want %d for the frame of the window", priority, idlePriority)
			return 0
		}
		st.idles = append(st.idles, func() {
			if w := theBackend.window(data); w != nil {
				w.flyoutsShown()
			}
		})
		return 1
	}
	return st
}

// Regression test: a flyout presented as its window showed, before the
// window had painted a frame on Wayland, waited in GDK for a configure the
// compositor sends only once the window shows on screen, and the frame
// that would show it stayed behind the wait.
func TestFlyoutWaitsForItsWindowToShow(t *testing.T) {
	st := setupFlyoutStubs(t)

	for _, x11 := range []bool{false, true} {
		b := &Backend{onX11: x11, windows: map[int]*window{}}
		theBackend = b
		parent := &window{b: b, id: 1, win: 1, opts: &platform.WindowOptions{}}
		flyout := &platform.Flyout{Focusable: true}
		child := &window{b: b, id: 2, win: 2, h: flyoutHandler{}, popover: true, flyout: *flyout,
			opts: &platform.WindowOptions{Focusable: true, Parent: parent, Flyout: flyout}}
		b.windows[1], b.windows[2] = parent, child
		st.popups, st.popupLog, st.idles = 0, nil, nil
		st.visible[1], st.visible[2] = false, false
		st.mapped[1], st.mapped[2] = false, false
		st.autohide[2] = false

		// The flyout asks to show as the window does, before a frame of it.
		child.showFlyout(true)
		if x11 {
			// X presents a popup without waiting for the compositor.
			if st.popups != 1 || len(parent.waitingFlyouts) != 0 {
				t.Fatalf("X11: presented %d times, %d wait", st.popups, len(parent.waitingFlyouts))
			}
			continue
		}
		if st.popups != 0 || !slices.Equal(parent.waitingFlyouts, []*window{child}) || !child.flyoutGrab {
			t.Fatalf("before the frame: presented %d times, %d wait, grab=%v", st.popups, len(parent.waitingFlyouts), child.flyoutGrab)
		}
		if !child.IsVisible() {
			t.Fatal("waiting flyout reported IsVisible() == false")
		}
		child.showFlyout(false) // asked again, it waits once and keeps grab
		if st.popups != 0 || !slices.Equal(parent.waitingFlyouts, []*window{child}) || !child.flyoutGrab {
			t.Fatalf("asked again: presented %d times, %d wait, grab=%v", st.popups, len(parent.waitingFlyouts), child.flyoutGrab)
		}
		if len(st.idles) != 0 {
			t.Fatalf("%d idles were queued before the window painted", len(st.idles))
		}

		// Mapping resets readiness and does not schedule an idle before paint.
		st.mapped[1] = true
		parent.flyoutsWait()
		if len(st.idles) != 0 || st.popups != 0 {
			t.Fatalf("mapped before paint: %d idles queued, presented %d times", len(st.idles), st.popups)
		}

		// Once the window paints a frame, the idle is scheduled once.
		parent.flyoutsPainted()
		parent.flyoutsPainted()
		if len(st.idles) != 1 || st.popups != 0 {
			t.Fatalf("after paint: %d idles queued, presented %d times", len(st.idles), st.popups)
		}
		st.idles[0]()
		if st.popups != 1 || !parent.flyoutFrame || len(parent.waitingFlyouts) != 0 || !slices.Equal(b.flyouts, []*window{child}) {
			t.Fatalf("after the frame: presented %d times, %d wait, %d shown", st.popups, len(parent.waitingFlyouts), len(b.flyouts))
		}

		// A flyout asked for now presents at once.
		st.visible[2] = false
		child.showFlyout(false)
		if st.popups != 2 {
			t.Fatalf("a flyout after the frame: presented %d times", st.popups)
		}

		// Hiding the parent resets readiness and parks visible popovers; a
		// stale idle queued before Hide must not present flyouts while the
		// parent is unmapped.
		st.idles = nil
		parent.Hide()
		if parent.flyoutFrame || parent.flyoutScheduled || st.visible[2] {
			t.Fatalf("parent Hide left flyoutFrame=%v scheduled=%v childVisible=%v", parent.flyoutFrame, parent.flyoutScheduled, st.visible[2])
		}
		if !slices.Equal(parent.waitingFlyouts, []*window{child}) {
			t.Fatalf("parent Hide did not park visible flyout: %d wait", len(parent.waitingFlyouts))
		}
		// Simulate re-map -> paint -> Hide before the queued idle runs.
		st.mapped[1] = true
		parent.flyoutsWait()
		parent.flyoutsPainted()
		if len(st.idles) != 1 {
			t.Fatalf("re-show paint queued %d idles, want 1", len(st.idles))
		}
		parent.Hide()
		st.idles[0]() // stale idle from before Hide
		if st.popups != 2 || parent.flyoutFrame || len(parent.waitingFlyouts) != 1 {
			t.Fatalf("stale idle after parent Hide: presented %d times, frame=%v, %d wait", st.popups, parent.flyoutFrame, len(parent.waitingFlyouts))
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
		st.idles = nil
		st.mapped[1] = true
		parent.flyoutsWait()
		parent.flyoutsPainted()
		st.idles[0]()
		if st.popups != 2 || len(parent.waitingFlyouts) != 0 {
			t.Fatalf("a flyout that closed: presented %d times, %d wait", st.popups, len(parent.waitingFlyouts))
		}
	}
}

// Regression test: flyoutsShown takes one waiting flyout off the list at a
// time so an OnFocus handler on flyout A can hide flyout B, hide the parent,
// or hide the app without losing the Hide() or looping.
func TestFlyoutFocusHandlerCanCancelWaitingFlyout(t *testing.T) {
	t.Run("hide sibling", func(t *testing.T) {
		st := setupFlyoutStubs(t)
		b := &Backend{windows: map[int]*window{}}
		theBackend = b
		parent := &window{b: b, id: 1, win: 1, opts: &platform.WindowOptions{}}
		foA := &platform.Flyout{Focusable: true}
		foB := &platform.Flyout{}
		var childB *window
		sawVisible := false
		childA := &window{
			b: b, id: 2, win: 2, popover: true, flyout: *foA,
			h: flyoutHandler{onFocus: func() {
				// Mirrors public Window.Hide(), which checks IsVisible() first.
				sawVisible = childB.IsVisible()
				if sawVisible {
					childB.Hide()
				}
			}},
			opts: &platform.WindowOptions{Focusable: true, Parent: parent, Flyout: foA},
		}
		childB = &window{
			b: b, id: 3, win: 3, popover: true, flyout: *foB,
			h:    flyoutHandler{},
			opts: &platform.WindowOptions{Parent: parent, Flyout: foB},
		}
		b.windows[1], b.windows[2], b.windows[3] = parent, childA, childB

		childA.showFlyout(true)
		childB.showFlyout(false)
		st.mapped[1] = true
		parent.flyoutsWait()
		parent.flyoutsPainted()
		st.idles[0]()

		if !sawVisible {
			t.Fatal("childB.IsVisible() was false inside childA's OnFocus handler")
		}
		if !slices.Equal(st.popupLog, []ptr{2}) {
			t.Fatalf("presented popovers %v, want [2] only", st.popupLog)
		}
		if childB.IsVisible() || len(parent.waitingFlyouts) != 0 {
			t.Fatalf("childB visible=%v, %d still waiting", childB.IsVisible(), len(parent.waitingFlyouts))
		}
	})

	t.Run("hide parent", func(t *testing.T) {
		st := setupFlyoutStubs(t)
		b := &Backend{windows: map[int]*window{}}
		theBackend = b
		parent := &window{b: b, id: 1, win: 1, opts: &platform.WindowOptions{}}
		foA := &platform.Flyout{Focusable: true}
		foB := &platform.Flyout{}
		childA := &window{
			b: b, id: 2, win: 2, popover: true, flyout: *foA,
			h:    flyoutHandler{onFocus: func() { parent.Hide() }},
			opts: &platform.WindowOptions{Focusable: true, Parent: parent, Flyout: foA},
		}
		childB := &window{
			b: b, id: 3, win: 3, popover: true, flyout: *foB,
			h:    flyoutHandler{},
			opts: &platform.WindowOptions{Parent: parent, Flyout: foB},
		}
		b.windows[1], b.windows[2], b.windows[3] = parent, childA, childB

		childA.showFlyout(true)
		childB.showFlyout(false)
		st.mapped[1] = true
		parent.flyoutsWait()
		parent.flyoutsPainted()
		st.idles[0]()

		if !slices.Equal(st.popupLog, []ptr{2}) {
			t.Fatalf("presented popovers %v, want [2] only", st.popupLog)
		}
		if parent.flyoutFrame || !slices.Contains(parent.waitingFlyouts, childB) {
			t.Fatalf("parent.Hide in OnFocus left flyoutFrame=%v waiting=%d", parent.flyoutFrame, len(parent.waitingFlyouts))
		}
	})

	t.Run("hide app", func(t *testing.T) {
		st := setupFlyoutStubs(t)
		b := &Backend{windows: map[int]*window{}}
		theBackend = b
		parent := &window{b: b, id: 1, win: 1, opts: &platform.WindowOptions{}}
		foA := &platform.Flyout{Focusable: true}
		foB := &platform.Flyout{}
		childA := &window{
			b: b, id: 2, win: 2, popover: true, flyout: *foA,
			h:    flyoutHandler{onFocus: func() { (appController{b}).Hide() }},
			opts: &platform.WindowOptions{Focusable: true, Parent: parent, Flyout: foA},
		}
		childB := &window{
			b: b, id: 3, win: 3, popover: true, flyout: *foB,
			h:    flyoutHandler{},
			opts: &platform.WindowOptions{Parent: parent, Flyout: foB},
		}
		b.windows[1], b.windows[2], b.windows[3] = parent, childA, childB

		childA.showFlyout(true)
		childB.showFlyout(false)
		st.mapped[1] = true
		parent.flyoutsWait()
		parent.flyoutsPainted()
		st.idles[0]()

		if !slices.Equal(st.popupLog, []ptr{2}) {
			t.Fatalf("presented popovers %v, want [2] only", st.popupLog)
		}
		if len(parent.waitingFlyouts) != 0 {
			t.Fatalf("App.Hide in OnFocus left %d waiting flyouts", len(parent.waitingFlyouts))
		}
	})
}

// Regression test: a flyout of a flyout waits for its direct parent popover
// to paint on Wayland, not only the outermost toplevel window.
func TestNestedFlyoutWaitsForParentPopover(t *testing.T) {
	st := setupFlyoutStubs(t)
	b := &Backend{windows: map[int]*window{}}
	theBackend = b
	parent := &window{b: b, id: 1, win: 1, opts: &platform.WindowOptions{}}
	fo := &platform.Flyout{}
	outer := &window{b: b, id: 2, win: 2, h: flyoutHandler{}, popover: true, flyout: *fo,
		opts: &platform.WindowOptions{Parent: parent, Flyout: fo}}
	inner := &window{b: b, id: 3, win: 3, h: flyoutHandler{}, popover: true, flyout: *fo,
		opts: &platform.WindowOptions{Parent: outer, Flyout: fo}}
	b.windows[1], b.windows[2], b.windows[3] = parent, outer, inner

	// Both created before the toplevel paints: outer queues on parent, inner on outer.
	outer.showFlyout(false)
	inner.showFlyout(false)
	if !slices.Equal(parent.waitingFlyouts, []*window{outer}) || !slices.Equal(outer.waitingFlyouts, []*window{inner}) {
		t.Fatalf("queued: parent=%d outer=%d, want 1 each", len(parent.waitingFlyouts), len(outer.waitingFlyouts))
	}

	// Toplevel paints: only outer presents; inner still waits for outer to paint.
	st.mapped[1] = true
	parent.flyoutsWait()
	parent.flyoutsPainted()
	st.idles[0]()
	if !slices.Equal(st.popupLog, []ptr{2}) || !inner.IsVisible() || !slices.Equal(outer.waitingFlyouts, []*window{inner}) {
		t.Fatalf("after toplevel paint: popups=%v, inner waiting=%d", st.popupLog, len(outer.waitingFlyouts))
	}

	// Outer popover paints: now inner presents.
	st.idles = nil
	outer.flyoutsWait()
	outer.flyoutsPainted()
	if len(st.idles) != 1 {
		t.Fatalf("outer paint queued %d idles, want 1", len(st.idles))
	}
	st.idles[0]()
	if !slices.Equal(st.popupLog, []ptr{2, 3}) || !outer.flyoutFrame || len(outer.waitingFlyouts) != 0 {
		t.Fatalf("after outer paint: popups=%v, outer.flyoutFrame=%v, waiting=%d", st.popupLog, outer.flyoutFrame, len(outer.waitingFlyouts))
	}

	// Hiding the toplevel parks both outer (on parent) and inner (on outer)
	// so re-showing parent presents them in order, never synchronously on map.
	parent.Hide()
	if st.visible[2] || st.visible[3] || outer.flyoutFrame {
		t.Fatalf("parent Hide left outerVisible=%v innerVisible=%v outerFrame=%v", st.visible[2], st.visible[3], outer.flyoutFrame)
	}
	if !slices.Equal(parent.waitingFlyouts, []*window{outer}) || !slices.Equal(outer.waitingFlyouts, []*window{inner}) {
		t.Fatalf("parent Hide parking: parent=%d outer=%d, want 1 each", len(parent.waitingFlyouts), len(outer.waitingFlyouts))
	}

	// After parent is already painted, showing outer+inner still waits for outer.
	st.idles, st.popupLog = nil, nil
	st.mapped[1] = true
	parent.flyoutsWait()
	parent.flyoutsPainted()
	st.idles[0]()
	if !slices.Equal(st.popupLog, []ptr{2}) {
		t.Fatalf("re-show after parent paint: popups=%v, want [2] only", st.popupLog)
	}
	st.idles = nil
	outer.flyoutsWait()
	outer.flyoutsPainted()
	st.idles[0]()
	if !slices.Equal(st.popupLog, []ptr{2, 3}) {
		t.Fatalf("re-show after outer paint: popups=%v, want [2 3]", st.popupLog)
	}
}

// Regression test: flyoutsShown invokes WillShowFlyout (for FitContent
// re-measurement) right before presenting a deferred popover, and skips
// presentation if that callback hides or closes it.
func TestFlyoutWillShowHandlerBeforeDeferredPresent(t *testing.T) {
	st := setupFlyoutStubs(t)
	b := &Backend{windows: map[int]*window{}}
	theBackend = b
	parent := &window{b: b, id: 1, win: 1, opts: &platform.WindowOptions{}}
	fo := &platform.Flyout{}

	var order []string
	origPopup := gtkPopoverPopup
	gtkPopoverPopup = func(w ptr) {
		order = append(order, "popup")
		origPopup(w)
	}

	childA := &window{
		b: b, id: 2, win: 2, popover: true, flyout: *fo,
		h: flyoutShowTestHandler{flyoutHandler{onWillShow: func() {
			order = append(order, "fit")
		}}},
		opts: &platform.WindowOptions{Parent: parent, Flyout: fo},
	}
	var childB *window
	childB = &window{
		b: b, id: 3, win: 3, popover: true, flyout: *fo,
		h: flyoutShowTestHandler{flyoutHandler{onWillShow: func() {
			if !childB.IsVisible() {
				t.Error("childB.IsVisible() was false during WillShowFlyout")
			}
			childB.Hide()
		}}},
		opts: &platform.WindowOptions{Parent: parent, Flyout: fo},
	}
	b.windows[1], b.windows[2], b.windows[3] = parent, childA, childB

	childA.showFlyout(false)
	childB.showFlyout(false)
	st.mapped[1] = true
	parent.flyoutsWait()
	parent.flyoutsPainted()
	st.idles[0]()

	if !slices.Equal(order, []string{"fit", "popup"}) {
		t.Fatalf("order = %v, want [fit popup]", order)
	}
	if !slices.Equal(st.popupLog, []ptr{2}) {
		t.Fatalf("presented popovers %v, want [2] only (childB hid in WillShowFlyout)", st.popupLog)
	}
}

func goCString(p *byte) string {
	if p == nil {
		return ""
	}
	var out []byte
	for i := uintptr(0); ; i++ {
		b := *(*byte)(unsafe.Add(unsafe.Pointer(p), i))
		if b == 0 {
			return string(out)
		}
		out = append(out, b)
	}
}

// Regression test: connectLifecycle connects map and unmap signals, and
// watchFlyoutPaint connects GdkFrameClock::paint on Wayland (for both
// toplevels and popovers), deduplicates, and cleans up safely.
func TestFlyoutLifecycleSignalConnections(t *testing.T) {
	saved := []any{
		gSignalConnectData, gSignalHandlerDisconnect, gSignalHandlerIsConnected,
		gObjectRef, gObjectUnref, gdkSurfaceGetFrameClock,
	}
	t.Cleanup(func() {
		gSignalConnectData = saved[0].(func(ptr, *byte, ptr, ptr, ptr, int32) uint64)
		gSignalHandlerDisconnect = saved[1].(func(ptr, uint64))
		gSignalHandlerIsConnected = saved[2].(func(ptr, uint64) bool)
		gObjectRef = saved[3].(func(ptr) ptr)
		gObjectUnref = saved[4].(func(ptr))
		gdkSurfaceGetFrameClock = saved[5].(func(ptr) ptr)
	})

	type conn struct {
		instance ptr
		signal   string
		handler  ptr
		flags    int32
		id       uint64
	}
	var conns []conn
	nextID := uint64(10)
	connected := map[uint64]bool{}
	refs := map[ptr]int{}
	disconnected := 0

	gSignalConnectData = func(instance ptr, signal *byte, handler, data, destroy ptr, flags int32) uint64 {
		nextID++
		connected[nextID] = true
		conns = append(conns, conn{instance: instance, signal: goCString(signal), handler: handler, flags: flags, id: nextID})
		return nextID
	}
	gSignalHandlerIsConnected = func(_ ptr, id uint64) bool { return connected[id] }
	gSignalHandlerDisconnect = func(_ ptr, id uint64) {
		if !connected[id] {
			t.Errorf("gSignalHandlerDisconnect called on non-connected id %d", id)
		}
		delete(connected, id)
		disconnected++
	}
	gObjectRef = func(o ptr) ptr { refs[o]++; return o }
	gObjectUnref = func(o ptr) { refs[o]-- }

	clockOf := map[ptr]ptr{100: 200, 101: 200, 102: 201}
	gdkSurfaceGetFrameClock = func(s ptr) ptr { return clockOf[s] }

	b := &Backend{windows: map[int]*window{}}
	top := &window{b: b, id: 1, win: 10, opts: &platform.WindowOptions{}}
	pop := &window{b: b, id: 2, win: 20, popover: true, opts: &platform.WindowOptions{Parent: top}}

	top.connectLifecycle(ptr(top.id))
	var sigs []string
	for _, c := range conns {
		if c.instance == top.win {
			sigs = append(sigs, c.signal)
		}
	}
	for _, want := range []string{"destroy", "realize", "map", "unmap"} {
		if !slices.Contains(sigs, want) {
			t.Fatalf("connectLifecycle connected %v, missing %q", sigs, want)
		}
	}

	// Wayland: both toplevel and popover connect GdkFrameClock::paint (after).
	conns = nil
	top.watchFlyoutPaint(100)
	top.watchFlyoutPaint(100) // duplicate realize with same clock: no-op
	pop.watchFlyoutPaint(101)
	if len(conns) != 2 || conns[0].signal != "paint" || conns[0].flags != 1 || conns[1].signal != "paint" || conns[1].flags != 1 {
		t.Fatalf("watchFlyoutPaint connections = %+v, want two after 'paint' connections", conns)
	}
	if refs[200] != 2 {
		t.Fatalf("clock 200 refcount = %d, want 2", refs[200])
	}

	// Re-realizing onto a new clock disconnects and unrefs the old clock.
	pop.watchFlyoutPaint(102)
	if refs[200] != 1 || refs[201] != 1 || disconnected != 1 {
		t.Fatalf("after clock switch: refs[200]=%d refs[201]=%d disconnected=%d", refs[200], refs[201], disconnected)
	}

	// Disconnecting when the clock was already disposed (is_connected == false)
	// must unref without calling gSignalHandlerDisconnect.
	delete(connected, top.flyoutClockHandler)
	top.unwatchFlyoutPaint()
	pop.unwatchFlyoutPaint()
	if refs[200] != 0 || refs[201] != 0 || disconnected != 2 {
		t.Fatalf("after unwatch: refs[200]=%d refs[201]=%d disconnected=%d", refs[200], refs[201], disconnected)
	}

	// X11: never connects to the frame clock.
	conns = nil
	x11Win := &window{b: &Backend{onX11: true}, id: 3, win: 30, opts: &platform.WindowOptions{}}
	x11Win.watchFlyoutPaint(100)
	if len(conns) != 0 || x11Win.flyoutClock != 0 {
		t.Fatalf("X11 watchFlyoutPaint connected %+v", conns)
	}
}
