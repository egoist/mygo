//go:build linux && !android

package drm

import (
	"math"
	"slices"
	"time"

	"github.com/egoist/mygo/internal/platform"
)

const (
	repeatDelay    = 400 * time.Millisecond
	repeatInterval = time.Second / 30
	clickTime      = 500 * time.Millisecond
	clickDistance  = 5.0 // DIPs
)

// seatHost is what a seat needs of the backend.
type seatHost struct {
	now func() time.Time
	// emit delivers an event to the window that has the input, and reports
	// whether its content took it.
	emit func(platform.SurfaceEvent) bool
	// view returns the panel and the device pixels of a DIP.
	view func() (geometry, float64)
	// cursor shows the pointer at (x, y) in DIPs, or hides it.
	cursor func(x, y float64, visible bool)
	// switchVT switches to another virtual terminal; nil when the app runs
	// on none, whose keys then stay the content's.
	switchVT func(n int)
}

type contact struct {
	id   int    // device slot/touch ID
	uid  uint64 // monotonic positive surface touch ID
	x, y float64
	at   time.Duration
}

// seat turns the events of the devices into those of the content: it keeps
// the pointer, the contacts and the keys held.
type seat struct {
	seatHost
	// modifiers are the codes of the modifier keys held.
	modifiers         []uint32
	keys              []uint32
	buttons           []int
	touches           []contact
	nextTouch         uint64
	touchPrimary      int
	touching          bool
	touchClicks       int
	touchClickCounter platform.ClickCounter
	pinchDist         float64
	capsLock, numLock bool

	x, y   float64
	placed bool

	repeat   uint32 // the code of the key repeating, 0 for none
	repeatAt time.Time

	clicks      int
	clickAt     time.Duration
	clickX      float64
	clickY      float64
	clickButton int
}

func newSeat(h seatHost) *seat { return &seat{seatHost: h, numLock: true} }

func (s *seat) mods() platform.Modifiers {
	var m platform.Modifiers
	for _, code := range s.modifiers {
		m |= modifierOf(code)
	}
	return m
}

// size returns the content's size in DIPs.
func (s *seat) size() (float64, float64) {
	g, scale := s.view()
	w, h := g.content()
	return float64(w) / scale, float64(h) / scale
}

// clampCoord keeps a pointer or touch coordinate in [0, limit) so controls
// along the right and bottom edges match Rect.Contains (which excludes max).
func clampCoord(v, limit float64) float64 {
	if limit <= 0 || v <= 0 {
		return 0
	}
	if v >= limit {
		return math.Nextafter(limit, 0)
	}
	return v
}

// position returns where on the content a position on the panel, from 0 to
// 1, is, in DIPs.
func (s *seat) position(nx, ny float64) (float64, float64) {
	g, _ := s.view()
	u, v := g.toContent(nx, ny)
	w, h := s.size()
	return clampCoord(u*w, w), clampCoord(v*h, h)
}

func eventTimes(at time.Duration) (ms, sec float64) {
	return float64(at) / float64(time.Millisecond), float64(at) / float64(time.Second)
}

func (s *seat) handle(e RawEvent) {
	switch e.Kind {
	case RawKey:
		s.key(e.Code, e.Pressed)
	case RawTouchDown:
		s.touchDown(e)
	case RawTouchMove:
		s.touchMove(e)
	case RawTouchUp, RawTouchCancel:
		s.touchEnd(e)
	case RawPointerMotion:
		s.place()
		s.move(s.x+e.X, s.y+e.Y, e.Time)
	case RawPointerMotionAbs:
		s.placed = true
		x, y := s.position(e.X, e.Y)
		s.move(x, y, e.Time)
	case RawPointerButton:
		s.button(e)
	case RawPointerScroll:
		s.place()
		ms, _ := eventTimes(e.Time)
		s.emit(platform.SurfaceEvent{Kind: platform.PointerScroll, X: s.x, Y: s.y, DX: e.X, DY: e.Y, Precise: e.Precise, Mods: s.mods(), Time: ms})
	}
}

func (s *seat) touchDown(e RawEvent) {
	x, y := s.position(e.X, e.Y)
	s.nextTouch++
	c := contact{id: e.TouchID, uid: s.nextTouch, x: x, y: y, at: e.Time}
	if i := slices.IndexFunc(s.touches, func(t contact) bool { return t.id == e.TouchID }); i >= 0 {
		s.touches[i] = c
	} else {
		s.touches = append(s.touches, c)
	}
	s.cursor(s.x, s.y, false)
	ms, sec := eventTimes(e.Time)
	mods := s.mods()
	s.emit(platform.SurfaceEvent{Kind: platform.TouchDown, ID: c.uid, X: x, Y: y, Mods: mods, Time: ms})
	if len(s.touches) == 2 {
		if s.touching {
			s.cancelTouchPointer()
		}
		s.pinchDist = s.touchSpread()
		return
	}
	if len(s.touches) > 2 {
		return
	}
	s.touchPrimary, s.touching = e.TouchID, true
	dc := platform.DoubleClick{Time: clickTime, DX: platform.TouchSlop, DY: platform.TouchSlop}
	s.touchClicks = s.touchClickCounter.Press(0, x, y, uint32(e.Time/time.Millisecond), dc)
	s.emit(platform.SurfaceEvent{Kind: platform.PointerMove, X: x, Y: y, Mods: mods, Touch: true, Pointer: platform.PointerTouch, Time: ms, TouchTime: sec})
	s.emit(platform.SurfaceEvent{Kind: platform.PointerDown, X: x, Y: y, Button: 0, Clicks: s.touchClicks, Mods: mods, Touch: true, Pointer: platform.PointerTouch, Time: ms, TouchTime: sec})
}

func (s *seat) touchMove(e RawEvent) {
	i := slices.IndexFunc(s.touches, func(c contact) bool { return c.id == e.TouchID })
	if i < 0 {
		return
	}
	x, y := s.position(e.X, e.Y)
	s.touches[i].x, s.touches[i].y, s.touches[i].at = x, y, e.Time
	c := s.touches[i]
	ms, sec := eventTimes(e.Time)
	mods := s.mods()
	s.emit(platform.SurfaceEvent{Kind: platform.TouchMove, ID: c.uid, X: x, Y: y, Mods: mods, Time: ms})
	if len(s.touches) == 2 {
		d := s.touchSpread()
		if s.pinchDist > 0 && d > 0 && d != s.pinchDist {
			cx, cy := s.touchCenter()
			s.emit(platform.SurfaceEvent{Kind: platform.PointerMove, X: cx, Y: cy, Mods: mods, Touch: true, Pointer: platform.PointerTouch, Time: ms, TouchTime: sec})
			s.emit(platform.SurfaceEvent{Kind: platform.PointerZoom, X: cx, Y: cy, Scale: d / s.pinchDist, Mods: mods, Touch: true, Pointer: platform.PointerTouch})
		}
		s.pinchDist = d
		return
	}
	if s.touching && e.TouchID == s.touchPrimary {
		s.emit(platform.SurfaceEvent{Kind: platform.PointerMove, X: x, Y: y, Mods: mods, Touch: true, Pointer: platform.PointerTouch, Time: ms, TouchTime: sec})
	}
}

func (s *seat) touchEnd(e RawEvent) {
	i := slices.IndexFunc(s.touches, func(c contact) bool { return c.id == e.TouchID })
	if i < 0 {
		return
	}
	c := s.touches[i]
	s.touches = slices.Delete(s.touches, i, i+1)
	if len(s.touches) == 2 {
		s.pinchDist = s.touchSpread()
	} else if len(s.touches) < 2 {
		s.pinchDist = 0
	}
	ms, sec := eventTimes(e.Time)
	mods := s.mods()
	kind := platform.TouchUp
	if e.Kind == RawTouchCancel {
		kind = platform.TouchCancel
	}
	s.emit(platform.SurfaceEvent{Kind: kind, ID: c.uid, X: c.x, Y: c.y, Mods: mods, Time: ms})
	if !s.touching || e.TouchID != s.touchPrimary {
		return
	}
	if e.Kind == RawTouchCancel {
		s.cancelTouchPointer()
		return
	}
	clicks := s.touchClicks
	s.touching, s.touchClicks = false, 0
	s.emit(platform.SurfaceEvent{Kind: platform.PointerUp, X: c.x, Y: c.y, Button: 0, Clicks: clicks, Mods: mods, Touch: true, Pointer: platform.PointerTouch, Time: ms, TouchTime: sec})
	s.emit(platform.SurfaceEvent{Kind: platform.PointerLeave, Touch: true})
}

func (s *seat) cancelTouchPointer() {
	s.touching, s.touchClicks = false, 0
	s.emit(platform.SurfaceEvent{Kind: platform.PointerUp, X: -1e6, Y: -1e6, Touch: true, Pointer: platform.PointerTouch, Canceled: true})
	s.emit(platform.SurfaceEvent{Kind: platform.PointerLeave, Touch: true})
}

func (s *seat) touchSpread() float64 {
	a, b := s.touches[0], s.touches[1]
	return math.Hypot(a.x-b.x, a.y-b.y)
}

func (s *seat) touchCenter() (float64, float64) {
	a, b := s.touches[0], s.touches[1]
	return (a.x + b.x) / 2, (a.y + b.y) / 2
}

// place puts the pointer in the middle until a device moves it.
func (s *seat) place() {
	if !s.placed {
		w, h := s.size()
		s.x, s.y, s.placed = w/2, h/2, true
	}
}

func (s *seat) move(x, y float64, at time.Duration) {
	w, h := s.size()
	s.x, s.y = clampCoord(x, w), clampCoord(y, h)
	s.cursor(s.x, s.y, true)
	ms, _ := eventTimes(at)
	s.emit(platform.SurfaceEvent{Kind: platform.PointerMove, X: s.x, Y: s.y, Mods: s.mods(), Pointer: platform.PointerMouse, Time: ms})
}

func (s *seat) button(e RawEvent) {
	var button int
	switch e.Code {
	case btnLeft:
		button = 0
	case btnRight:
		button = 1
	case btnMiddle:
		button = 2
	case btnSide, btnBack:
		s.historyKey(platform.KeyBack, e.Pressed)
		return
	case btnExtra, btnForward:
		s.historyKey(platform.KeyForward, e.Pressed)
		return
	default:
		return
	}
	s.place()
	i := slices.Index(s.buttons, button)
	if e.Pressed == (i >= 0) {
		return
	}
	kind := platform.PointerUp
	if e.Pressed {
		kind = platform.PointerDown
		if s.clicks > 0 && button == s.clickButton && e.Time-s.clickAt <= clickTime &&
			math.Abs(s.x-s.clickX) <= clickDistance && math.Abs(s.y-s.clickY) <= clickDistance {
			s.clicks++
		} else {
			s.clicks = 1
		}
		s.clickAt, s.clickX, s.clickY, s.clickButton = e.Time, s.x, s.y, button
		s.buttons = append(s.buttons, button)
		s.cursor(s.x, s.y, true)
	} else {
		s.buttons = slices.Delete(s.buttons, i, i+1)
	}
	ms, _ := eventTimes(e.Time)
	s.emit(platform.SurfaceEvent{Kind: kind, X: s.x, Y: s.y, Button: button, Clicks: s.clicks, Mods: s.mods(), Pointer: platform.PointerMouse, Time: ms})
}

// historyKey reports a mouse's side button as the key it stands for.
func (s *seat) historyKey(k platform.Key, pressed bool) {
	kind := platform.KeyReleased
	if pressed {
		kind = platform.KeyPressed
	}
	s.emit(platform.SurfaceEvent{Kind: kind, Key: k, Mods: s.mods()})
}

func (s *seat) key(code uint32, pressed bool) {
	if modifierOf(code) != 0 {
		before := s.mods()
		if i := slices.Index(s.modifiers, code); pressed && i < 0 {
			s.modifiers = append(s.modifiers, code)
		} else if !pressed && i >= 0 {
			s.modifiers = slices.Delete(s.modifiers, i, i+1)
		}
		if m := s.mods(); m != before {
			s.emit(platform.SurfaceEvent{Kind: platform.ModifiersChanged, Mods: m})
		}
		return
	}
	switch code {
	case keyCapsLock:
		s.capsLock = s.capsLock != pressed
		return
	case keyNumLock:
		s.numLock = s.numLock != pressed
		return
	}
	i := slices.Index(s.keys, code)
	if !pressed {
		if i < 0 {
			return
		}
		s.keys = slices.Delete(s.keys, i, i+1)
		if s.repeat == code {
			s.repeat = 0
		}
		s.releaseKey(code)
		return
	}
	if n := terminalOf(code); n != 0 && s.switchVT != nil && s.mods()&(platform.ModCtrl|platform.ModAlt) == platform.ModCtrl|platform.ModAlt {
		s.switchVT(n)
		return
	}
	if k, text := translate(code, false, false, s.numLock); i >= 0 || k == platform.KeyUnknown && text == "" {
		return
	}
	s.keys = append(s.keys, code)
	if code != keyPower {
		s.repeat, s.repeatAt = code, s.now().Add(repeatDelay)
	}
	s.pressKey(code, false)
}

// pressKey reports a key going down, then what it types unless the content
// took the key or it is a shortcut.
func (s *seat) pressKey(code uint32, repeat bool) {
	mods := s.mods()
	k, text := translate(code, mods&platform.ModShift != 0, s.capsLock, s.numLock)
	taken := false
	if k != platform.KeyUnknown {
		taken = s.emit(platform.SurfaceEvent{Kind: platform.KeyPressed, Key: k, PhysicalKey: platform.KeyForScancode(uint16(code)), Mods: mods, Repeat: repeat})
	}
	if text != "" && !taken && mods&(platform.ModCtrl|platform.ModAlt|platform.ModSuper) == 0 {
		s.emit(platform.SurfaceEvent{Kind: platform.TextInput, Text: text})
	}
}

func (s *seat) releaseKey(code uint32) {
	if k, _ := translate(code, false, false, s.numLock); k != platform.KeyUnknown {
		s.emit(platform.SurfaceEvent{Kind: platform.KeyReleased, Key: k, PhysicalKey: platform.KeyForScancode(uint16(code)), Mods: s.mods()})
	}
}

// deadline returns when the key held next repeats.
func (s *seat) deadline() (time.Time, bool) { return s.repeatAt, s.repeat != 0 }

// tick repeats the key held, when it is time.
func (s *seat) tick() {
	now := s.now()
	if s.repeat == 0 || now.Before(s.repeatAt) {
		return
	}
	// A loop that was busy does not make up the repeats it missed.
	if s.repeatAt = s.repeatAt.Add(repeatInterval); s.repeatAt.Before(now) {
		s.repeatAt = now.Add(repeatInterval)
	}
	s.pressKey(s.repeat, true)
}

// releaseAll forgets everything held and returns the events that tell so.
func (s *seat) releaseAll() []platform.SurfaceEvent {
	var out []platform.SurfaceEvent
	emit := s.emit
	s.emit = func(e platform.SurfaceEvent) bool {
		out = append(out, e)
		return false
	}
	defer func() { s.emit = emit }()

	mods := s.mods()
	for _, c := range s.touches {
		s.emit(platform.SurfaceEvent{Kind: platform.TouchCancel, ID: c.uid, X: c.x, Y: c.y, Mods: mods})
	}
	if s.touching {
		s.cancelTouchPointer()
	}
	for _, code := range s.keys {
		s.releaseKey(code)
	}
	// Do not emit mouse PointerUp on a reset: SurfaceBlur cancels held
	// pointer presses without triggering a click.
	if mods != 0 {
		s.emit(platform.SurfaceEvent{Kind: platform.ModifiersChanged})
	}
	s.touches, s.keys, s.buttons, s.modifiers = s.touches[:0], s.keys[:0], s.buttons[:0], s.modifiers[:0]
	s.repeat, s.clicks, s.pinchDist = 0, 0, 0
	return out
}

// reset releases everything held, as when the devices are given up.
func (s *seat) reset() {
	for _, e := range s.releaseAll() {
		s.emit(e)
	}
}
