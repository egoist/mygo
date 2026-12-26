//go:build darwin && !ios

package darwin

import (
	"math"
	"slices"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/egoist/mygo/internal/platform"
)

const (
	// Public AppKit NSTouchType / NSTouchTypeMask constants (macOS 10.12.2+).
	// Indirect trackpad touches (NSTouchTypeIndirect == 1) are ignored so
	// trackpads retain mouse, scroll-wheel, magnify, and swipe semantics.
	nsTouchTypeDirect     = 0
	nsTouchTypeMaskDirect = 1 << 0

	// Public AppKit NSTouchPhase bitmask constants.
	nsTouchPhaseBegan      = 1 << 0
	nsTouchPhaseMoved      = 1 << 1
	nsTouchPhaseStationary = 1 << 2
	nsTouchPhaseEnded      = 1 << 3
	nsTouchPhaseCancelled  = 1 << 4
	nsTouchPhaseTouching   = nsTouchPhaseBegan | nsTouchPhaseMoved | nsTouchPhaseStationary

	// Public AppKit NSGestureRecognizerState constants.
	nsGestureStatePossible  = 0
	nsGestureStateBegan     = 1
	nsGestureStateChanged   = 2
	nsGestureStateEnded     = 3
	nsGestureStateCancelled = 4
)

// touchPoint tracks one active direct-touch finger on a surface.
// identity is a retained NSTouch.identity object compared with isEqual:.
type touchPoint struct {
	identity id
	id       uint64
	x, y     float64
}

// touchTracker tracks active direct-touch fingers on a macOS surface so the
// primary finger forwards real Touch: true PointerDown/Move/Up/Leave events
// (matching Windows, Linux, web, and mobile), two fingers emit PointerZoom,
// every finger emits raw TouchDown/Move/Up/Cancel events, and a finger landing
// on a DragRegionAt custom title bar moves the window.
type touchTracker struct {
	fingers     []touchPoint
	nextID      uint64
	primary     uint64
	touching    bool
	clicks      int
	pinchDist   float64
	clicksCount platform.ClickCounter

	winDrag         bool
	winDragIdentity id
	winDragInWin    NSPoint
}

func sameTouchIdentity(a, b id) bool {
	if a == 0 || b == 0 {
		return false
	}
	return a == b || sendBool(a, "isEqual:", uintptr(b))
}

func (tr *touchTracker) find(identity id) int {
	return slices.IndexFunc(tr.fingers, func(f touchPoint) bool {
		return sameTouchIdentity(f.identity, identity)
	})
}

func (tr *touchTracker) spread() float64 {
	if len(tr.fingers) < 2 {
		return 0
	}
	a, b := tr.fingers[0], tr.fingers[1]
	return math.Hypot(a.x-b.x, a.y-b.y)
}

func (tr *touchTracker) center() (float64, float64) {
	a, b := tr.fingers[0], tr.fingers[1]
	return (a.x + b.x) / 2, (a.y + b.y) / 2
}

func (tr *touchTracker) reset() {
	for _, f := range tr.fingers {
		release(f.identity)
	}
	tr.fingers = tr.fingers[:0]
	release(tr.winDragIdentity)
	tr.winDragIdentity = 0
	tr.winDrag = false
	tr.primary, tr.touching, tr.clicks, tr.pinchDist = 0, false, 0, 0
}

func macTouchDoubleClick() platform.DoubleClick {
	interval := msgFloat(class("NSEvent"), sel("doubleClickInterval"))
	if interval <= 0 || math.IsNaN(interval) {
		return platform.DoubleClick{Time: platform.DefaultDoubleClick.Time, DX: platform.TouchSlop, DY: platform.TouchSlop}
	}
	return platform.DoubleClick{
		Time: time.Duration(interval * float64(time.Second)),
		DX:   platform.TouchSlop,
		DY:   platform.TouchSlop,
	}
}

// leavesFinger reports whether a direct touch landing at (x, y) should not be
// dispatched as a content pointer press: embedded web views take touches
// themselves, and custom title-bar drag regions (DragRegionAt) move the window.
func (s *surface) leavesFinger(x, y float64) (leave, dragWindow bool) {
	if len(s.placed) > 0 && s.webViewAt(x, y) != nil {
		return true, false
	}
	if s.send(platform.SurfaceEvent{Kind: platform.DragRegionAt, X: x, Y: y}) {
		return true, true
	}
	return false, false
}

func (s *surface) cancelTouchPointer() {
	s.touch.touching = false
	s.touch.clicks = 0
	s.send(platform.SurfaceEvent{Kind: platform.PointerUp, X: -1e6, Y: -1e6, Touch: true, Pointer: platform.PointerTouch, Canceled: true})
	s.send(platform.SurfaceEvent{Kind: platform.PointerLeave, Touch: true})
}

func (s *surface) dragWindowWithTouch(x, y float64) {
	if s.w == nil || s.w.win == 0 || s.w.closed || s.view == 0 {
		return
	}
	frame := msgRect(s.w.win, sel("frame"))
	inWin := msgPointFromView(s.view, sel("convertPoint:toView:"), NSPoint{X: x, Y: y}, 0)
	origin := NSPoint{
		X: frame.Origin.X + inWin.X - s.touch.winDragInWin.X,
		Y: frame.Origin.Y + inWin.Y - s.touch.winDragInWin.Y,
	}
	p := NSPoint{X: frame.Origin.X + inWin.X, Y: frame.Origin.Y + inWin.Y}
	for _, scr := range arrayItems(send(class("NSScreen"), "screens")) {
		if f := msgRect(scr, sel("frame")); p.X >= f.Origin.X && p.X < f.Origin.X+f.Size.Width && p.Y >= f.Origin.Y && p.Y < f.Origin.Y+f.Size.Height {
			v := msgRect(scr, sel("visibleFrame"))
			origin = belowMenuBar(origin, frame.Size.Height, v.Origin.Y+v.Size.Height)
			break
		}
	}
	msgSetPoint(s.w.win, sel("setFrameOrigin:"), origin)
}

// directTouchMessage translates one direct-touch transition (TouchDown,
// TouchMove, TouchUp, or TouchCancel) for identity at (x, y) in view DIPs at
// timestamp tsSec into raw Touch events and Touch: true pointer / pinch events.
// It returns true when the surface consumed the finger for content input.
func (s *surface) directTouchMessage(kind platform.SurfaceEventKind, identity id, x, y, tsSec float64, mods platform.Modifiers) bool {
	if identity == 0 {
		return false
	}
	tsMs := tsSec * 1000
	tr := &s.touch
	switch kind {
	case platform.TouchDown:
		if tr.winDrag && sameTouchIdentity(tr.winDragIdentity, identity) {
			return false
		}
		if tr.find(identity) >= 0 {
			return true
		}
		if leave, dragWin := s.leavesFinger(x, y); leave {
			if dragWin && !tr.winDrag && s.w != nil && s.w.win != 0 && !s.w.closed && s.view != 0 &&
				sendBool(s.w.win, "isMovable") && !s.w.hasStyle(styleFullScreen) {
				tr.winDrag = true
				tr.winDragIdentity = retain(identity)
				tr.winDragInWin = msgPointFromView(s.view, sel("convertPoint:toView:"), NSPoint{X: x, Y: y}, 0)
			}
			return false
		}
		tr.nextID++
		fid := tr.nextID
		tr.fingers = append(tr.fingers, touchPoint{identity: retain(identity), id: fid, x: x, y: y})
		s.send(platform.SurfaceEvent{Kind: platform.TouchDown, ID: fid, X: x, Y: y, Mods: mods, Pressure: 0.5, Time: tsMs, TouchTime: tsSec})
		if len(tr.fingers) == 2 {
			if tr.touching {
				s.cancelTouchPointer()
			}
			tr.pinchDist = tr.spread()
			return true
		}
		if len(tr.fingers) > 2 {
			return true
		}
		tr.primary, tr.touching = fid, true
		if s.w != nil && s.w.win != 0 && s.view != 0 {
			send(s.w.win, "makeFirstResponder:", uintptr(s.view))
		}
		tr.clicks = tr.clicksCount.Press(0, x, y, uint32(tsMs), macTouchDoubleClick())
		s.send(platform.SurfaceEvent{Kind: platform.PointerMove, X: x, Y: y, Mods: mods, Touch: true, Pointer: platform.PointerTouch, Pressure: 0.5, Time: tsMs, TouchTime: tsSec})
		s.send(platform.SurfaceEvent{Kind: platform.PointerDown, X: x, Y: y, Button: 0, Clicks: tr.clicks, Mods: mods, Touch: true, Pointer: platform.PointerTouch, Pressure: 0.5, Time: tsMs, TouchTime: tsSec})
		return true

	case platform.TouchMove:
		if tr.winDrag && sameTouchIdentity(tr.winDragIdentity, identity) {
			s.dragWindowWithTouch(x, y)
			return false
		}
		i := tr.find(identity)
		if i < 0 {
			return false
		}
		tr.fingers[i].x, tr.fingers[i].y = x, y
		fid := tr.fingers[i].id
		s.send(platform.SurfaceEvent{Kind: platform.TouchMove, ID: fid, X: x, Y: y, Mods: mods, Pressure: 0.5, Time: tsMs, TouchTime: tsSec})
		if len(tr.fingers) == 2 {
			d := tr.spread()
			if tr.pinchDist > 0 && d > 0 && d != tr.pinchDist {
				cx, cy := tr.center()
				s.send(platform.SurfaceEvent{Kind: platform.PointerMove, X: cx, Y: cy, Mods: mods, Touch: true, Pointer: platform.PointerTouch, Pressure: 0.5, Time: tsMs, TouchTime: tsSec})
				s.send(platform.SurfaceEvent{Kind: platform.PointerZoom, X: cx, Y: cy, Scale: d / tr.pinchDist, Mods: mods, Touch: true, Pointer: platform.PointerTouch})
			}
			tr.pinchDist = d
			return true
		}
		if tr.touching && fid == tr.primary {
			s.send(platform.SurfaceEvent{Kind: platform.PointerMove, X: x, Y: y, Mods: mods, Touch: true, Pointer: platform.PointerTouch, Pressure: 0.5, Time: tsMs, TouchTime: tsSec})
		}
		return true

	default: // TouchUp or TouchCancel
		if tr.winDrag && sameTouchIdentity(tr.winDragIdentity, identity) {
			release(tr.winDragIdentity)
			tr.winDragIdentity = 0
			tr.winDrag = false
			return false
		}
		i := tr.find(identity)
		if i < 0 {
			return false
		}
		fid := tr.fingers[i].id
		s.send(platform.SurfaceEvent{Kind: kind, ID: fid, X: x, Y: y, Mods: mods, Time: tsMs, TouchTime: tsSec})
		release(tr.fingers[i].identity)
		tr.fingers = slices.Delete(tr.fingers, i, i+1)
		if len(tr.fingers) == 2 {
			tr.pinchDist = tr.spread()
		} else if len(tr.fingers) < 2 {
			tr.pinchDist = 0
		}
		if !tr.touching || fid != tr.primary {
			return true
		}
		if kind == platform.TouchCancel {
			s.cancelTouchPointer()
			return true
		}
		clicks := tr.clicks
		tr.touching, tr.clicks = false, 0
		s.send(platform.SurfaceEvent{Kind: platform.PointerUp, X: x, Y: y, Button: 0, Clicks: clicks, Mods: mods, Touch: true, Pointer: platform.PointerTouch, Pressure: 0.5, Time: tsMs, TouchTime: tsSec})
		s.send(platform.SurfaceEvent{Kind: platform.PointerLeave, Touch: true})
		return true
	}
}

func (s *surface) attachTouchRecognizer() {
	if s.view == 0 || s.touchRecognizer != 0 || !hasClass("MyGoTouchRecognizer") {
		return
	}
	gr := send(send(class("MyGoTouchRecognizer"), "alloc"), "initWithTarget:action:", 0, 0)
	if gr == 0 {
		return
	}
	// Accept direct screen touches only (NSTouchTypeMaskDirect). Attaching a
	// direct-touch recognizer tells AppKit on macOS 26+ not to install its
	// synthetic mouse-emulation pan/click recognizers on MyGoSurfaceView,
	// while leaving mice and indirect trackpads untouched.
	if respondsTo(gr, "setAllowedTouchTypes:") {
		send(gr, "setAllowedTouchTypes:", nsTouchTypeMaskDirect)
	}
	if respondsTo(gr, "setDelaysPrimaryMouseButtonEvents:") {
		send(gr, "setDelaysPrimaryMouseButtonEvents:", 0)
	}
	if respondsTo(gr, "setDelaysSecondaryMouseButtonEvents:") {
		send(gr, "setDelaysSecondaryMouseButtonEvents:", 0)
	}
	if respondsTo(gr, "setDelaysOtherMouseButtonEvents:") {
		send(gr, "setDelaysOtherMouseButtonEvents:", 0)
	}
	if respondsTo(gr, "setCancelsTouchesInView:") {
		send(gr, "setCancelsTouchesInView:", 0)
	}
	send(s.view, "addGestureRecognizer:", uintptr(gr))
	s.touchRecognizer = gr
}

func (s *surface) destroyTouchRecognizer() {
	if s.touch.touching {
		s.cancelTouchPointer()
	}
	s.touch.reset()
	if s.touchRecognizer != 0 {
		if s.view != 0 {
			send(s.view, "removeGestureRecognizer:", uintptr(s.touchRecognizer))
		}
		release(s.touchRecognizer)
		s.touchRecognizer = 0
	}
}

func registerTouchClass() {
	if hasClass("MyGoTouchRecognizer") {
		return
	}
	handle := func(phase uint, kind platform.SurfaceEventKind) func(id, objc.SEL, id) {
		return func(self id, _ objc.SEL, ev id) {
			view := send(self, "view")
			if view == 0 || theBackend == nil {
				return
			}
			s := theBackend.surfaceOf(view)
			if s == nil {
				return
			}
			mods := eventMods(ev)
			ts := msgFloat(ev, sel("timestamp"))
			set := send(ev, "touchesMatchingPhase:inView:", uintptr(phase), uintptr(view))
			for _, t := range arrayItems(send(set, "allObjects")) {
				if sendInt(t, "type") != nsTouchTypeDirect {
					continue
				}
				p := msgPointID(t, sel("locationInView:"), view)
				s.directTouchMessage(kind, send(t, "identity"), p.X, p.Y, ts, mods)
			}
			state := sendInt(self, "state")
			active := len(s.touch.fingers) > 0 || s.touch.winDrag
			switch kind {
			case platform.TouchDown:
				if active && state == nsGestureStatePossible {
					send(self, "setState:", nsGestureStateBegan)
				}
			case platform.TouchMove:
				if active && (state == nsGestureStateBegan || state == nsGestureStateChanged) {
					send(self, "setState:", nsGestureStateChanged)
				}
			case platform.TouchUp, platform.TouchCancel:
				remaining := sendInt(send(ev, "touchesMatchingPhase:inView:", nsTouchPhaseTouching, uintptr(view)), "count")
				if remaining == 0 && (state == nsGestureStateBegan || state == nsGestureStateChanged) {
					next := nsGestureStateEnded
					if kind == platform.TouchCancel {
						next = nsGestureStateCancelled
					}
					send(self, "setState:", uintptr(next))
				}
			}
		}
	}
	classDef("MyGoTouchRecognizer", "NSGestureRecognizer", nil, []objc.MethodDef{
		method("touchesBeganWithEvent:", handle(nsTouchPhaseBegan, platform.TouchDown)),
		method("touchesMovedWithEvent:", handle(nsTouchPhaseMoved, platform.TouchMove)),
		method("touchesEndedWithEvent:", handle(nsTouchPhaseEnded, platform.TouchUp)),
		method("touchesCancelledWithEvent:", handle(nsTouchPhaseCancelled, platform.TouchCancel)),
	})
}
