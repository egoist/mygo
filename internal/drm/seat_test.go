//go:build linux && !android

package drm

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/internal/platform"
)

type seatRecorder struct {
	events []platform.SurfaceEvent
	taken  bool
	vts    []int
	cursor string
}

func describe(e platform.SurfaceEvent) string {
	switch e.Kind {
	case platform.KeyPressed:
		if e.Repeat {
			return fmt.Sprintf("repeat %d %d", e.Key, e.Mods)
		}
		return fmt.Sprintf("press %d %d", e.Key, e.Mods)
	case platform.KeyReleased:
		return fmt.Sprintf("release %d %d", e.Key, e.Mods)
	case platform.ModifiersChanged:
		return fmt.Sprintf("mods %d", e.Mods)
	case platform.TextInput:
		return fmt.Sprintf("text %q", e.Text)
	case platform.PointerMove:
		if e.Touch {
			return fmt.Sprintf("pmove %g,%g", e.X, e.Y)
		}
		return fmt.Sprintf("move %g,%g", e.X, e.Y)
	case platform.PointerDown:
		if e.Touch {
			return fmt.Sprintf("pdown %d x%d %g,%g", e.Button, e.Clicks, e.X, e.Y)
		}
		return fmt.Sprintf("down %d x%d %g,%g", e.Button, e.Clicks, e.X, e.Y)
	case platform.PointerUp:
		if e.Touch {
			if e.Canceled {
				return "pcancel"
			}
			return fmt.Sprintf("pup %d x%d", e.Button, e.Clicks)
		}
		return fmt.Sprintf("up %d x%d", e.Button, e.Clicks)
	case platform.PointerLeave:
		if e.Touch {
			return "pleave"
		}
		return "leave"
	case platform.PointerZoom:
		return fmt.Sprintf("zoom %g,%g x%.2f", e.X, e.Y, e.Scale)
	case platform.PointerScroll:
		return fmt.Sprintf("scroll %g,%g", e.DX, e.DY)
	case platform.TouchDown:
		return fmt.Sprintf("tdown %d %g,%g", e.ID, e.X, e.Y)
	case platform.TouchMove:
		return fmt.Sprintf("tmove %d %g,%g", e.ID, e.X, e.Y)
	case platform.TouchUp:
		return fmt.Sprintf("tup %d %g,%g", e.ID, e.X, e.Y)
	case platform.TouchCancel:
		return fmt.Sprintf("tcancel %d", e.ID)
	}
	return fmt.Sprintf("kind %d", e.Kind)
}

func (r *seatRecorder) take() []string {
	var out []string
	for _, e := range r.events {
		out = append(out, describe(e))
	}
	r.events = nil
	return out
}

func newTestSeat(rot int) (*seat, *seatRecorder, *testClock) {
	r := &seatRecorder{}
	clock := &testClock{t: time.Unix(0, 0)}
	// A 200×100 panel at scale 2.
	g := geometry{panelW: 200, panelH: 100, rot: rot}
	s := newSeat(seatHost{
		now: clock.now,
		emit: func(e platform.SurfaceEvent) bool {
			r.events = append(r.events, e)
			return r.taken
		},
		view: func() (geometry, float64) { return g, 2 },
		cursor: func(x, y float64, visible bool) {
			r.cursor = "hidden"
			if visible {
				r.cursor = fmt.Sprintf("%g,%g", x, y)
			}
		},
		switchVT: func(n int) { r.vts = append(r.vts, n) },
	})
	return s, r, clock
}

func TestSeatKeymapAndReset(t *testing.T) {
	s, r, clock := newTestSeat(0)
	check := func(want ...string) {
		t.Helper()
		if got := r.take(); !slices.Equal(got, want) {
			t.Errorf("events = %q\nwant     %q", got, want)
		}
	}
	key := func(code uint32, pressed bool) { s.handle(RawEvent{Kind: RawKey, Code: code, Pressed: pressed}) }
	tap := func(code uint32) { key(code, true); key(code, false) }
	pr := func(k platform.Key, m platform.Modifiers) string { return fmt.Sprintf("press %d %d", k, m) }
	rel := func(k platform.Key, m platform.Modifiers) string { return fmt.Sprintf("release %d %d", k, m) }

	tap(30) // A
	check(pr(platform.KeyA, 0), `text "a"`, rel(platform.KeyA, 0))
	key(keyLeftShift, true)
	tap(3) // 2
	key(keyLeftShift, false)
	check("mods 1", pr(platform.Key2, platform.ModShift), `text "@"`, rel(platform.Key2, platform.ModShift), "mods 0")

	// Caps Lock shifts letters only, and Shift undoes it.
	tap(keyCapsLock)
	r.take()
	tap(30)
	tap(3)
	check(pr(platform.KeyA, 0), `text "A"`, rel(platform.KeyA, 0), pr(platform.Key2, 0), `text "2"`, rel(platform.Key2, 0))
	key(keyLeftShift, true)
	tap(30)
	key(keyLeftShift, false)
	check("mods 1", pr(platform.KeyA, 1), `text "a"`, rel(platform.KeyA, 1), "mods 0")
	tap(keyCapsLock)
	r.take()

	// Shortcuts type nothing, nor does a key the content took.
	key(keyLeftCtrl, true)
	tap(46) // C
	key(keyLeftCtrl, false)
	check("mods 2", pr(platform.KeyC, platform.ModCtrl), rel(platform.KeyC, platform.ModCtrl), "mods 0")
	r.taken = true
	tap(30)
	check(pr(platform.KeyA, 0), rel(platform.KeyA, 0))
	r.taken = false

	// Keys that type nothing, and the hardware keys.
	for code, k := range map[uint32]platform.Key{
		28: platform.KeyEnter, 96: platform.KeyEnter, 1: platform.KeyEscape, 14: platform.KeyBackspace, 15: platform.KeyTab,
		keyVolumeUp: platform.KeyVolumeUp, keyVolumeDown: platform.KeyVolumeDown, keyMute: platform.KeyMute,
		keyPower: platform.KeyPower, keyBack: platform.KeyBack, keyForward: platform.KeyForward,
		59: platform.KeyF1, 88: platform.KeyF12, 103: platform.KeyUp, 111: platform.KeyDelete,
	} {
		tap(code)
		check(pr(k, 0), rel(k, 0))
	}
	tap(57)
	check(pr(platform.KeySpace, 0), `text " "`, rel(platform.KeySpace, 0))

	// Ctrl+Alt+F2 switches the terminal.
	key(keyLeftCtrl, true)
	key(keyLeftAlt, true)
	tap(60)
	key(keyLeftAlt, false)
	key(keyLeftCtrl, false)
	check("mods 2", "mods 6", "mods 2", "mods 0")
	if !slices.Equal(r.vts, []int{2}) {
		t.Errorf("switched to %v", r.vts)
	}

	// Repeat after 400ms, 30 times a second, until released.
	key(30, true)
	r.take()
	if d, ok := s.deadline(); !ok || d.Sub(clock.now()) != repeatDelay {
		t.Fatalf("repeat deadline %v %v", d, ok)
	}
	clock.advance(399 * time.Millisecond)
	s.tick()
	check()
	clock.advance(time.Millisecond)
	s.tick()
	check(fmt.Sprintf("repeat %d 0", platform.KeyA), `text "a"`)
	if d, ok := s.deadline(); !ok || d.Sub(clock.now()) != time.Second/30 {
		t.Fatalf("repeat interval %v %v", d.Sub(clock.now()), ok)
	}
	key(30, false)
	r.take()
	if _, ok := s.deadline(); ok {
		t.Error("repeat goes on after the release")
	}
	key(keyPower, true)
	if _, ok := s.deadline(); ok {
		t.Error("the power key repeats")
	}
	key(keyPower, false)
	r.take()

	// Reset releases everything held and forgets it.
	key(keyLeftShift, true)
	key(30, true)
	s.handle(RawEvent{Kind: RawTouchDown, TouchID: 4, X: 0.5, Y: 0.5})
	s.handle(RawEvent{Kind: RawPointerButton, Code: btnLeft, Pressed: true})
	r.take()
	s.reset()
	check("tcancel 1", "pcancel", "pleave", rel(platform.KeyA, platform.ModShift), "mods 0")
	if _, ok := s.deadline(); ok {
		t.Error("repeat goes on after Reset")
	}
	key(30, false)
	s.handle(RawEvent{Kind: RawTouchMove, TouchID: 4, X: 0.1, Y: 0.1})
	s.handle(RawEvent{Kind: RawTouchUp, TouchID: 4})
	s.handle(RawEvent{Kind: RawPointerButton, Code: btnLeft})
	check()
}

func TestSeatPointerAndTouch(t *testing.T) {
	s, r, _ := newTestSeat(90)
	check := func(want ...string) {
		t.Helper()
		if got := r.take(); !slices.Equal(got, want) {
			t.Errorf("events = %q\nwant     %q", got, want)
		}
	}
	// The content is 100×200 pixels, 50×100 DIPs. The panel's top right
	// is its top left.
	s.handle(RawEvent{Kind: RawTouchDown, TouchID: 1, X: 1, Y: 0})
	s.handle(RawEvent{Kind: RawTouchMove, TouchID: 1, X: 0.5, Y: 0.25})
	s.handle(RawEvent{Kind: RawTouchUp, TouchID: 1, X: 0.5, Y: 0.25})
	check(
		"tdown 1 0,0", "pmove 0,0", "pdown 0 x1 0,0",
		"tmove 1 12.5,50", "pmove 12.5,50",
		"tup 1 12.5,50", "pup 0 x1", "pleave",
	)
	if r.cursor != "hidden" {
		t.Errorf("touch shows the cursor at %q", r.cursor)
	}

	// Two fingers cancel the primary touch press and emit PointerZoom.
	s.handle(RawEvent{Kind: RawTouchDown, TouchID: 1, X: 0.5, Y: 0.2})
	s.handle(RawEvent{Kind: RawTouchDown, TouchID: 2, X: 0.5, Y: 0.6})
	s.handle(RawEvent{Kind: RawTouchMove, TouchID: 2, X: 0.5, Y: 1.0})
	s.handle(RawEvent{Kind: RawTouchUp, TouchID: 1})
	s.handle(RawEvent{Kind: RawTouchUp, TouchID: 2})
	edgeX := math.Nextafter(50, 0)
	midX := (10 + edgeX) / 2
	check(
		"tdown 2 10,50", "pmove 10,50", "pdown 0 x1 10,50",
		"tdown 3 30,50", "pcancel", "pleave",
		fmt.Sprintf("tmove 3 %g,50", edgeX), fmt.Sprintf("pmove %g,50", midX), fmt.Sprintf("zoom %g,50 x2.00", midX),
		"tup 2 10,50", fmt.Sprintf("tup 3 %g,50", edgeX),
	)

	// The mouse moves as the content is seen, from its middle, and stays
	// strictly inside [0, w) × [0, h) so Rect.Contains matches edges (L4).
	move := func(x, y float64) { s.handle(RawEvent{Kind: RawPointerMotion, X: x, Y: y}) }
	move(5, -10)
	check("move 30,40")
	if r.cursor != "30,40" {
		t.Errorf("cursor at %q", r.cursor)
	}
	move(-1000, 1000)
	edgeY := math.Nextafter(100, 0)
	check(fmt.Sprintf("move 0,%g", edgeY))
	bounds := platform.RectF{W: 50, H: 100}
	if !bounds.Contains(s.x, s.y) || !bounds.Contains(edgeX, 50) {
		t.Errorf("edge pointer (%g,%g) or touch (%g,50) outside %+v", s.x, s.y, edgeX, bounds)
	}
	s.handle(RawEvent{Kind: RawPointerMotionAbs, X: 0.5, Y: 0.5})
	check("move 25,50")

	click := func(at time.Duration, code uint32) {
		s.handle(RawEvent{Kind: RawPointerButton, Time: at, Code: code, Pressed: true})
		s.handle(RawEvent{Kind: RawPointerButton, Time: at, Code: code})
	}
	click(time.Second, btnLeft)
	click(time.Second+400*time.Millisecond, btnLeft)
	click(time.Second+800*time.Millisecond, btnLeft)
	check("down 0 x1 25,50", "up 0 x1", "down 0 x2 25,50", "up 0 x2", "down 0 x3 25,50", "up 0 x3")
	click(3*time.Second, btnLeft)
	move(6, 0)
	click(3*time.Second+100*time.Millisecond, btnLeft)
	click(3*time.Second+200*time.Millisecond, btnRight)
	got := strings.Join(r.take(), ";")
	if got != "down 0 x1 25,50;up 0 x1;move 31,50;down 0 x1 31,50;up 0 x1;down 1 x1 31,50;up 1 x1" {
		t.Errorf("clicks too far apart or of another button count: %s", got)
	}
	click(4*time.Second, btnSide)
	check(fmt.Sprintf("press %d 0", platform.KeyBack), fmt.Sprintf("release %d 0", platform.KeyBack))
	s.handle(RawEvent{Kind: RawPointerScroll, Y: 50})
	check("scroll 0,50")
}
