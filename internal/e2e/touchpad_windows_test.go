//go:build windows && (amd64 || arm64)

package e2e

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"
	win "github.com/egoist/mygo/internal/windows"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TestContentWindowTouchpadScroll scrolls native UI through the surface's
// DirectManipulation viewport, as a precision touchpad's two fingers do
// (#3201). No test can make a touchpad's contacts, so a touch screen's
// finger, injected, stands for them, which the viewport takes as it would
// a touchpad's. A slow drag that stops before it lifts scrolls as far as
// the finger went, by pixels, not by a wheel's notches; a flick goes on by
// inertia after the finger left, as momentum. Windows Server sends
// injected touches to no window: the test runs on Windows 11 (CI's ARM64
// job).
func TestContentWindowTouchpadScroll(t *testing.T) {
	if !win.TestTouchInjects() {
		t.Skip("Windows Server sends injected touches to no window")
	}
	var frames, precise, notches, momentum atomic.Int32
	var content ui.Element // main thread only
	w := newWindow(t, mygo.WindowOptions{
		Title: "Touchpad", Width: 400, Height: 400, X: 300, Y: 200,
		Content: ui.View(func() {
			ui.ScrollView().Style(fill).Draw(countFrames(&frames)).
				OnScroll(func(ev ui.ScrollEvent) bool {
					switch {
					case ev.Momentum:
						momentum.Add(1)
					case ev.Precise:
						precise.Add(1)
					default:
						notches.Add(1)
					}
					return false
				}).
				Children(func() { content = ui.Box().Style(s.Width(400), s.Height(20000)) })
		}),
	})
	scrolled := func() float32 { return onMain(func() float32 { return -content.Bounds().Y }) }
	eventually(t, "the native frame built", func() bool { return frames.Load() > 0 })
	// The injected finger lands on what is on top there.
	takeForeground(w)
	type state struct {
		x, y         int32
		hits, events int
		idle, hasDM  bool
	}
	at := func(x, y float64) (st state) {
		mygo.RunOnMain(func() {
			st.x, st.y, st.hits, st.events, st.idle, st.hasDM = win.TestDirectManipulation(w.NativeHandle(), true, x, y)
		})
		return st
	}
	t.Cleanup(func() { mygo.RunOnMain(func() { win.TestDirectManipulation(w.NativeHandle(), false, 0, 0) }) })
	from := at(200, 300)
	if !from.hasDM {
		t.Fatal("the surface has no DirectManipulation viewport")
	}
	to := at(200, 100)
	defer func() {
		if t.Failed() {
			t.Logf("the viewport: %+v; scrolled %v DIPs; %d precise, %d momentum, %d notched events; under the finger: %s",
				at(0, 0), scrolled(), precise.Load(), momentum.Load(), notches.Load(), onMain(func() string { return win.TestWindowUnder(from.x, from.y) }))
		}
	}()
	dpi := float64(from.y-to.y) / 200

	// A slow drag up by 200 DIPs, held still before the finger lifts.
	var points [][2]int32
	const steps = 40
	for i := 0; i <= steps; i++ {
		points = append(points, [2]int32{from.x, from.y + (to.y-from.y)*int32(i)/steps})
	}
	for range 15 {
		points = append(points, points[len(points)-1])
	}
	points = append(points, points[len(points)-1])
	if err := win.TestInjectTouch(points, 16*time.Millisecond); err != nil {
		t.Fatalf("injecting touches: %v", err)
	}
	eventually(t, "the viewport idle after the drag", func() bool {
		st := at(200, 300)
		return st.events > 0 && st.idle
	})
	got := scrolled()
	t.Logf("drag of 200 DIPs (%.0f px at %.2fx): scrolled %.1f DIPs, %d precise, %d momentum, %d notched events, %d from the viewport",
		200*dpi, dpi, got, precise.Load(), momentum.Load(), notches.Load(), at(0, 0).events)
	if got < 170 || got > 230 {
		t.Errorf("a drag of 200 DIPs scrolled %v DIPs, want about as far", got)
	}
	if notches.Load() != 0 {
		t.Errorf("%d scroll events by notches, want only precise ones", notches.Load())
	}

	// A flick up by 100 DIPs, lifted while it moves.
	before := scrolled()
	points = points[:0]
	for i := 0; i <= 5; i++ {
		points = append(points, [2]int32{from.x, from.y + (to.y-from.y)*int32(i)/10})
	}
	if err := win.TestInjectTouch(points, 8*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the flick's inertia", func() bool { return momentum.Load() > 0 })
	eventually(t, "the viewport idle after the flick", func() bool { return at(0, 0).idle })
	t.Logf("flick of 100 DIPs: scrolled %.1f DIPs, %d momentum events", scrolled()-before, momentum.Load())
	if d := scrolled() - before; d <= 100 {
		t.Errorf("a flick of 100 DIPs scrolled %v DIPs, want more, by inertia", d)
	}
}

// TestContentWindowDirectManipulationScroll has the surface's
// DirectManipulation viewport move its content by 300 DIPs, animated, as
// its inertia would after a touchpad's flick: the content scrolls by its
// moves, precisely, as far, through the callbacks, the updates at the
// display's refreshes and the reading of the content's transform that a
// touchpad's scrolling goes through, which no test can make (#3201).
func TestContentWindowDirectManipulationScroll(t *testing.T) {
	var frames, precise, notches atomic.Int32
	var content ui.Element // main thread only
	w := newWindow(t, mygo.WindowOptions{
		Title: "DirectManipulation", Width: 400, Height: 400,
		Content: ui.View(func() {
			ui.ScrollView().Style(fill).Draw(countFrames(&frames)).
				OnScroll(func(ev ui.ScrollEvent) bool {
					if ev.Precise {
						precise.Add(1)
					} else {
						notches.Add(1)
					}
					return false
				}).
				Children(func() { content = ui.Box().Style(s.Width(400), s.Height(20000)) })
		}),
	})
	scrolled := func() float32 { return onMain(func() float32 { return -content.Bounds().Y }) }
	eventually(t, "the native frame built", func() bool { return frames.Load() > 0 })
	viewport := func() (events int, idle, ok bool) {
		mygo.RunOnMain(func() { _, _, _, events, idle, ok = win.TestDirectManipulation(w.NativeHandle(), false, 0, 0) })
		return events, idle, ok
	}
	var ok bool
	mygo.RunOnMain(func() { ok = win.TestDirectManipulationAnimate(w.NativeHandle(), 300) })
	if !ok {
		t.Fatal("the surface has no DirectManipulation viewport")
	}
	eventually(t, "the viewport's content moved and came to rest", func() bool {
		events, idle, _ := viewport()
		return events > 0 && idle
	})
	events, _, _ := viewport()
	t.Logf("scrolled %.2f DIPs in %d events from the viewport", scrolled(), events)
	if got := scrolled(); got < 298 || got > 302 {
		t.Errorf("the content moved by 300 DIPs scrolled %v DIPs, want 300", got)
	}
	if notches.Load() != 0 || precise.Load() == 0 {
		t.Errorf("%d precise and %d notched scroll events, want only precise ones", precise.Load(), notches.Load())
	}
}
