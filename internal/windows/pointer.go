//go:build windows && (amd64 || arm64)

package windows

import (
	"slices"
	"time"
	"unsafe"

	"github.com/egoist/mygo/internal/platform"
)

// Pens and fingers come as WM_POINTER messages. The surface leaves a
// pen's to DefWindowProc to make mouse messages of, as it does for windows
// that handle none: the surface reads its samples and coalesced history,
// and the mouse messages that follow carry the latest sample. A finger's it
// takes (fingerMessage), so that DefWindowProc makes no mouse of the first
// finger, and gives them to a platform.TouchGesture: a finger dragging
// scrolls, two pinch, a tap clicks and press and hold right-clicks, as on
// Linux. A finger landing on a web view embedded in the content is left
// to DefWindowProc, whose mouse messages the web view gets
// (forwardMouse), as is one landing on a drag region of a title bar the
// content draws, whose press moves the window. Every finger is also sent
// on its own (sendFinger), for the views that follow each.
var (
	procGetCurrentInputMessageSource = user32.NewProc("GetCurrentInputMessageSource")
	procGetMessageExtraInfo          = user32.NewProc("GetMessageExtraInfo")
	procGetPointerType               = user32.NewProc("GetPointerType")
	procGetPointerPenInfo            = user32.NewProc("GetPointerPenInfo")
	procGetPointerPenInfoHistory     = user32.NewProc("GetPointerPenInfoHistory")
	procGetPointerTouchInfo          = user32.NewProc("GetPointerTouchInfo")
	procQueryPerformanceFrequency    = kernel32.NewProc("QueryPerformanceFrequency")
)

const (
	wmPointerUpdate = 0x0245
	wmPointerDown   = 0x0246
	wmPointerUp     = 0x0247
	// wmPointerCaptureChanged is WM_POINTERCAPTURECHANGED: another window
	// took the pointer, whose WM_POINTERUP comes there.
	wmPointerCaptureChanged = 0x024C

	// pointerMessageFlagPrimary and pointerMessageFlagCanceled are
	// POINTER_MESSAGE_FLAG_PRIMARY and _CANCELED, in the high word of a
	// WM_POINTER message's wParam.
	pointerMessageFlagPrimary  = 0x2000
	pointerMessageFlagCanceled = 0x8000
	// pointerMessageFlagInContact is POINTER_MESSAGE_FLAG_INCONTACT.
	pointerMessageFlagInContact = 0x0004

	ptTouch = 2
	ptPen   = 3

	penMaskPressure      = 0x1
	penMaskRotation      = 0x2
	penMaskTiltX         = 0x4
	penMaskTiltY         = 0x8
	touchMaskContactArea = 0x1
	touchMaskPressure    = 0x4

	// miWpSignature marks the extra information of mouse messages that
	// Windows makes of a pen's or a finger's (MI_WP_SIGNATURE), with
	// 0x80 set for a finger's.
	miWpSignature = 0xFF515700
	signatureMask = 0xFFFFFF00
)

// pointerInfo is POINTER_INFO.
type pointerInfo struct {
	Type, ID, FrameID, Flags uint32
	SourceDevice, Target     uintptr
	Pixel, Himetric          point
	PixelRaw, HimetricRaw    point
	Time, HistoryCount       uint32
	InputData                int32
	KeyStates                uint32
	PerformanceCount         uint64
	ButtonChangeType         uint32
}

// pointerPenInfo is POINTER_PEN_INFO.
type pointerPenInfo struct {
	Info                  pointerInfo
	Flags, Mask, Pressure uint32
	Rotation              uint32
	TiltX, TiltY          int32
}

// pointerTouchInfo is POINTER_TOUCH_INFO.
type pointerTouchInfo struct {
	Info                  pointerInfo
	Flags, Mask           uint32
	Contact, ContactRaw   rect
	Orientation, Pressure uint32
}

// The pointer messages' information, read on the main thread into these
// rather than into values of each message, which would go to the heap.
var (
	pointerType uint32
	penInfo     pointerPenInfo
	touchInfo   pointerTouchInfo
)

// pointerSample is one WM_POINTER input, before its screen pixels become
// surface DIPs. History belongs to the current message, not to a frame.
type pointerSample struct {
	kind                platform.PointerKind
	at                  point
	pressure, time      float64
	tiltX, tiltY, twist int
	history             uint32
}

func (p *pointerSample) event(kind platform.SurfaceEventKind, x, y float64) platform.SurfaceEvent {
	return platform.SurfaceEvent{Kind: kind, X: x, Y: y, Pointer: p.kind, Pressure: p.pressure,
		Time: p.time, TiltX: p.tiltX, TiltY: p.tiltY, Twist: p.twist}
}

// The frequency is fixed for the boot. Query it only when pointer input
// first needs it, on the main thread, without adding startup work.
var pointerClock struct {
	read      bool
	frequency uint64
}

func pointerFrequency() uint64 {
	if !pointerClock.read {
		pointerClock.read = true
		procQueryPerformanceFrequency.Call(uintptr(unsafe.Pointer(&pointerClock.frequency)))
	}
	return pointerClock.frequency
}

func pointerTime(info *pointerInfo, frequency uint64) float64 {
	if info.PerformanceCount != 0 && frequency != 0 {
		return float64(info.PerformanceCount) * 1000 / float64(frequency)
	}
	return float64(info.Time)
}

func penSample(info *pointerPenInfo, frequency uint64) pointerSample {
	p := pointerSample{kind: platform.PointerPen, at: info.Info.Pixel,
		time: pointerTime(&info.Info, frequency), history: info.Info.HistoryCount}
	if info.Mask&penMaskPressure != 0 {
		p.pressure = float64(info.Pressure) / 1024
	}
	if info.Mask&penMaskTiltX != 0 {
		p.tiltX = int(info.TiltX)
	}
	if info.Mask&penMaskTiltY != 0 {
		p.tiltY = int(info.TiltY)
	}
	if info.Mask&penMaskRotation != 0 {
		p.twist = int(info.Rotation)
	}
	return p
}

// readPointer reads the current message's sample while Windows still
// owns its data. A failed read must not reuse the preceding sample.
func readPointer(id uint32) (pointerSample, bool) {
	if !has(procGetPointerType) {
		return pointerSample{}, false
	}
	if r, _, _ := procGetPointerType.Call(uintptr(id), uintptr(unsafe.Pointer(&pointerType))); r == 0 {
		return pointerSample{}, false
	}
	switch pointerType {
	case ptPen:
		if r, _, _ := procGetPointerPenInfo.Call(uintptr(id), uintptr(unsafe.Pointer(&penInfo))); r != 0 {
			return penSample(&penInfo, pointerFrequency()), true
		}
	case ptTouch:
		if r, _, _ := procGetPointerTouchInfo.Call(uintptr(id), uintptr(unsafe.Pointer(&touchInfo))); r != 0 {
			p := pointerSample{kind: platform.PointerTouch, at: touchInfo.Info.Pixel,
				time: pointerTime(&touchInfo.Info, pointerFrequency())}
			if touchInfo.Mask&touchMaskPressure != 0 {
				p.pressure = float64(touchInfo.Pressure) / 1024
			}
			return p, true
		}
	}
	return pointerSample{}, false
}

// readPenHistory reads before another native message can invalidate the
// history. Windows returns newest first, including the current sample.
func (s *surface) readPenHistory(id, count uint32) []pointerPenInfo {
	if count <= 1 || !has(procGetPointerPenInfoHistory) {
		return nil
	}
	s.penHistory = slices.Grow(s.penHistory[:0], int(count))[:count]
	s.penEntries = count
	if r, _, _ := procGetPointerPenInfoHistory.Call(uintptr(id), uintptr(unsafe.Pointer(&s.penEntries)), uintptr(unsafe.Pointer(&s.penHistory[0]))); r == 0 {
		return nil
	}
	return s.penHistory[:min(count, s.penEntries)]
}

// penUpdate replays older samples and leaves the latest to DefWindowProc's
// mouse move. At a stationary position, which Windows need not promote,
// it sends the latest itself, even if only the pen's angles changed.
func (s *surface) penUpdate(p pointerSample, history []pointerPenInfo, frequency uint64) {
	previous := s.sample.at
	s.sample, s.penMoveSent = p, false
	s.pointerSerial++
	serial := s.pointerSerial
	if len(history) <= 1 && p.at != previous {
		return // the ordinary moving sample needs only its promoted event
	}
	// A callback can pump native events. Its nested batch must neither
	// overwrite this history nor make the rest of this older batch run.
	buf := s.penHistory
	s.penHistory = nil
	defer func() {
		if cap(buf) > cap(s.penHistory) {
			s.penHistory = buf
		}
	}()
	s.pointerOrigin = point{}
	procScreenToClient.Call(s.hwnd, uintptr(unsafe.Pointer(&s.pointerOrigin)))
	origin, scale, modifiers := s.pointerOrigin, 96/float64(s.dpi()), mods()
	for i := len(history) - 1; i > 0; i-- {
		old := penSample(&history[i], frequency)
		ev := old.event(platform.PointerMove, (float64(old.at.X)+float64(origin.X))*scale, (float64(old.at.Y)+float64(origin.Y))*scale)
		ev.Mods = modifiers
		s.send(ev)
		if s.w.closed || s.pointerSerial != serial {
			return
		}
	}
	if p.at == previous {
		ev := p.event(platform.PointerMove, (float64(p.at.X)+float64(origin.X))*scale, (float64(p.at.Y)+float64(origin.Y))*scale)
		ev.Mods = modifiers
		s.sendPointer(ev)
	}
}

// sendPointer consumes the latest pen move once, whether Windows promotes
// it or penUpdate already sent it at a stationary position. Button events
// retain the same sample's metadata even if a move preceded them.
func (s *surface) sendPointer(ev platform.SurfaceEvent) {
	if ev.Kind == platform.PointerMove && ev.Pointer == platform.PointerPen {
		if s.penMoveSent {
			return
		}
		s.penMoveSent = true
	}
	s.send(ev)
}

// mouseSample attaches native sample data only to promoted messages of
// the same device. Physical mice carry their own message time and no pen
// axes. Windows may promote both a move and a button from one sample.
func (s *surface) mouseSample(extra uint32, t uint32) pointerSample {
	kind := platform.PointerMouse
	if extra&signatureMask == miWpSignature {
		kind = platform.PointerPen
		if extra&0x80 != 0 {
			kind = platform.PointerTouch
		}
		if s.sample.kind == kind {
			return s.sample
		}
	}
	return pointerSample{kind: kind, time: float64(t)}
}

// pointerMessage handles a WM_POINTER message. Fingers go to the gesture;
// pens replay history before DefWindowProc promotes their latest sample.
func (s *surface) pointerMessage(m uint32, wp uintptr) bool {
	p, ok := readPointer(uint32(loword(wp)))
	if !ok {
		s.sample, s.penMoveSent = pointerSample{}, false
		s.pointerSerial++
		return false
	}
	if p.kind == platform.PointerPen && m == wmPointerUpdate {
		s.penUpdate(p, s.readPenHistory(uint32(loword(wp)), p.history), pointerFrequency())
		return false
	}
	previousAt, previousPressure := s.sample.at, s.sample.pressure
	s.sample, s.penMoveSent = p, false
	s.pointerSerial++
	if p.kind == platform.PointerTouch {
		pt := p.at
		procScreenToClient.Call(s.hwnd, uintptr(unsafe.Pointer(&pt)))
		x, y := s.toDIP(pt.X), s.toDIP(pt.Y)
		t, _, _ := procGetMessageTime.Call()
		if s.fingerMessage(m, wp, x, y, p.pressure, uint32(t)) {
			return true
		}
		s.sendFinger(m, wp, x, y, p.pressure)
	}
	if m == wmPointerUpdate && s.buttons != 0 && p.at == previousAt && p.pressure != previousPressure {
		pt := p.at
		procScreenToClient.Call(s.hwnd, uintptr(unsafe.Pointer(&pt)))
		ev := p.event(platform.PointerMove, s.toDIP(pt.X), s.toDIP(pt.Y))
		ev.Mods = mods()
		s.sendPointer(ev)
	}
	return false
}

// sendFinger sends a finger's WM_POINTER message, at x, y in DIPs, with
// the contact of the touchInfo readPointer read, as a touch, for the
// views that follow each finger (platform.TouchDown): its pointer ID stays
// with the finger until it lifts. They come besides the taps, scrolls and
// pinches of the gesture, or the mouse messages Windows makes of a finger
// the gesture leaves.
func (s *surface) sendFinger(m uint32, wp uintptr, x, y, pressure float64) {
	kind := platform.TouchMove
	switch {
	case m == wmPointerDown:
		kind = platform.TouchDown
	case m == wmPointerUp && pointerCanceled(wp):
		kind = platform.TouchCancel
	case m == wmPointerUp:
		kind = platform.TouchUp
	case hiword(wp)&pointerMessageFlagInContact == 0:
		return // hovering over the screen, as some can tell
	}
	w, h := touchContact(&touchInfo)
	s.send(platform.SurfaceEvent{Kind: kind, ID: uint64(loword(wp)), X: x, Y: y, Mods: mods(), Pressure: pressure, Width: s.toDIP(w), Height: s.toDIP(h)})
}

// fingerMessage gives a finger's WM_POINTERDOWN, UPDATE or UP, at x, y in
// DIPs, pressing with pressure at time t, to the surface's gesture, and
// sends the finger and what the gesture makes of it. It reports whether
// it took the message: a finger landing on an embedded web view, or on a
// drag region of the content (platform.DragRegionAt), it leaves to
// DefWindowProc, whose mouse the web view gets, or which moves the window
// as the mouse's press does there.
func (s *surface) fingerMessage(m uint32, wp uintptr, x, y, pressure float64, t uint32) bool {
	sampleTime := s.sample.time
	id := uintptr(loword(wp))
	var evs []platform.SurfaceEvent
	switch {
	case m == wmPointerDown:
		if hiword(wp)&pointerMessageFlagPrimary != 0 {
			// The first finger of new touches: no other is down,
			// whatever ended unseen.
			s.touch.Reset()
		}
		if !s.touch.Holds(id) && s.leavesFinger(x, y) {
			return false
		}
		evs = s.touch.Begin(id, x, y, t)
	case !s.touch.Holds(id):
		return false
	case m == wmPointerUpdate:
		evs = s.touch.Move(id, x, y)
	default:
		evs = s.touch.End(id, x, y, t, pointerCanceled(wp))
	}
	s.sendFinger(m, wp, x, y, pressure)
	s.sendTouch(evs, pressure, t, sampleTime)
	return true
}

// leavesFinger reports whether a finger landing at x, y is left to
// DefWindowProc's mouse: on an embedded web view, or on an element of a
// title bar the content draws that moves the window, whose press
// StartDrag makes the system's move, which a tap, pressing only as the
// finger lifts, could not start.
func (s *surface) leavesFinger(x, y float64) bool {
	if s.layer != nil && s.webViewAt(x, y) != nil {
		return true
	}
	return s.send(platform.SurfaceEvent{Kind: platform.DragRegionAt, X: x, Y: y})
}

// touchCaptureLost ends with no tap the finger of a
// WM_POINTERCAPTURECHANGED, whose window took it, and reports whether it
// was the gesture's.
func (s *surface) touchCaptureLost(wp uintptr) bool {
	id := uintptr(loword(wp))
	if !s.touch.Holds(id) {
		return false
	}
	s.sendTouch(s.touch.End(id, 0, 0, 0, true), 0, 0, 0)
	return true
}

// sendTouch sends the events of the gesture, by a finger pressing with
// pressure at time t: a tap focuses the surface, as a click does, and
// counts its presses as a mouse's, though taps land further apart.
func (s *surface) sendTouch(evs []platform.SurfaceEvent, pressure float64, t uint32, sampleTime float64) {
	for _, ev := range evs {
		ev.Mods = mods()
		ev.Pointer, ev.Pressure, ev.Time = platform.PointerTouch, pressure, sampleTime
		if ev.Kind == platform.PointerDown {
			s.takeKeyboard()
			// The count is in the window's pixels, as the mouse's.
			scale := float64(s.dpi()) / 96
			ms, _, _ := procGetDoubleClickTime.Call()
			w, h := systemMetric(smCxDoubleClk, s.hwnd), systemMetric(smCyDoubleClk, s.hwnd)
			dc := platform.DoubleClick{Time: time.Duration(ms) * time.Millisecond, DX: max(float64(w)/2, platform.TouchSlop*scale), DY: max(float64(h)/2, platform.TouchSlop*scale)}
			ev.Clicks = s.clicks.Press(ev.Button, ev.X*scale, ev.Y*scale, t, dc)
		}
		s.send(ev)
	}
}

// touchContact returns the size of a finger's contact with the screen,
// in pixels, from its POINTER_TOUCH_INFO: 0 where the touchscreen does
// not tell it (TOUCH_MASK_CONTACTAREA).
func touchContact(info *pointerTouchInfo) (w, h int32) {
	if info.Mask&touchMaskContactArea == 0 {
		return 0, 0
	}
	c := info.Contact
	return max(c.Right-c.Left, 0), max(c.Bottom-c.Top, 0)
}

// pointerCanceled reports whether a WM_POINTER message's pointer was
// canceled (IS_POINTER_CANCELED_WPARAM): the system took it, and it ends
// with no release.
func pointerCanceled(wp uintptr) bool { return hiword(wp)&pointerMessageFlagCanceled != 0 }

// cancelPress ends the press of the buttons held with no release
// (platform.PointerCancel).
func (s *surface) cancelPress() {
	s.buttons = 0
	s.send(platform.SurfaceEvent{Kind: platform.PointerCancel, Mods: mods()})
}

// inputMessageSource is INPUT_MESSAGE_SOURCE.
type inputMessageSource struct{ device, origin uint32 }

// imdtTouchpad is IMDT_TOUCHPAD, the device of a touchpad's input.
const imdtTouchpad = 0x10

// preciseWheel tells whether the wheel message being handled scrolls by
// pixels, as a touchpad does, rather than by a mouse wheel's notches.
func preciseWheel(delta int16) bool {
	var source inputMessageSource
	if has(procGetCurrentInputMessageSource) {
		if ok, _, _ := procGetCurrentInputMessageSource.Call(uintptr(unsafe.Pointer(&source))); ok == 0 {
			source = inputMessageSource{}
		}
	}
	return wheelPrecise(delta, source.device)
}

// wheelPrecise is preciseWheel for a delta from device. Some touchpad
// drivers send whole notches (multiples of WHEEL_DELTA) as a mouse wheel
// would: Windows still names the touchpad as the message's source.
func wheelPrecise(delta int16, device uint32) bool {
	return device == imdtTouchpad || delta%120 != 0
}
