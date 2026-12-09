//go:build windows && (amd64 || arm64)

package windows

import (
	"errors"
	"time"
	"unsafe"
)

var (
	procInitializeTouchInjection = user32.NewProc("InitializeTouchInjection")
	procInjectTouchInput         = user32.NewProc("InjectTouchInput")
)

// TestDirectManipulation makes the DirectManipulation viewport of a
// window's surface take the contacts of touch screens too, as it takes a
// precision touchpad's, which a test cannot make, or no longer (any). It
// returns the screen's pixel at (x, y) in the surface, in DIPs, how many
// contacts began over the surface and how many scroll and zoom events the
// viewport sent, whether it is idle (no contact, no inertia), and whether
// the surface has a viewport. It must run on the main thread.
func TestDirectManipulation(hwnd uintptr, any bool, x, y float64) (sx, sy int32, hits, events int, idle, ok bool) {
	w := theBackend.windows[hwnd]
	if w == nil || w.surface == nil || w.surface.dm == nil {
		return 0, 0, 0, 0, false, false
	}
	dmTakesAnyPointer = any
	dpi := float64(w.surface.dpi()) / 96
	pt := point{int32(x * dpi), int32(y * dpi)}
	procClientToScreen.Call(w.surface.hwnd, uintptr(unsafe.Pointer(&pt)))
	d := w.surface.dm
	return pt.X, pt.Y, d.hits, d.sent, d.stop == nil, true
}

// TestDirectManipulationAnimate has the DirectManipulation viewport of a
// window's surface move its content by dy DIPs, animated, as inertia
// would: its updates come as scrolling, through the same callbacks as a
// touchpad's. It must run on the main thread.
func TestDirectManipulationAnimate(hwnd uintptr, dy float64) bool {
	w := theBackend.windows[hwnd]
	if w == nil || w.surface == nil || w.surface.dm == nil {
		return false
	}
	w.surface.dm.zoomToRect(0, float32(dy*float64(w.surface.dpi())/96), true)
	return true
}

// TestWindowUnder describes the window at a point of the screen, in
// pixels, for a test's report of where its input went.
func TestWindowUnder(x, y int32) string { return windowAt(point{x, y}) }

// TestInjectTouch drags a finger through points on the screen, in pixels,
// a point each interval, with the system's touch injection, and lifts it
// at the last. It must run off the main thread, which takes the input
// meanwhile.
func TestInjectTouch(points [][2]int32, interval time.Duration) error {
	if len(points) < 2 || !has(procInjectTouchInput) {
		return errors.ErrUnsupported
	}
	const (
		pointerFlagInRange   = 0x2
		pointerFlagInContact = 0x4
		pointerFlagDown      = 0x10000
		pointerFlagUpdate    = 0x20000
		pointerFlagUp        = 0x40000
		touchFeedbackNone    = 3
		touchMaskOrientation = 0x2
	)
	if ok, _, err := procInitializeTouchInjection.Call(1, touchFeedbackNone); ok == 0 {
		return err
	}
	for i, p := range points {
		var in pointerTouchInfo
		in.Info.Type = ptTouch
		in.Info.Pixel = point{p[0], p[1]}
		switch i {
		case 0:
			in.Info.Flags = pointerFlagDown | pointerFlagInRange | pointerFlagInContact
		case len(points) - 1:
			in.Info.Flags = pointerFlagUp
		default:
			in.Info.Flags = pointerFlagUpdate | pointerFlagInRange | pointerFlagInContact
		}
		in.Mask = touchMaskContactArea | touchMaskOrientation | touchMaskPressure
		in.Contact = rect{p[0] - 2, p[1] - 2, p[0] + 2, p[1] + 2}
		in.Orientation, in.Pressure = 90, 32000
		if ok, _, err := procInjectTouchInput.Call(1, uintptr(unsafe.Pointer(&in))); ok == 0 {
			return err
		}
		time.Sleep(interval)
	}
	return nil
}

// TestTouchInjects reports whether the system takes injected touches to
// its windows: Windows Server, which GitHub's x64 runners are, accepts
// them and sends no window anything.
func TestTouchInjects() bool {
	var v struct {
		Size, Major, Minor, Build, Platform uint32
		CSDVersion                          [128]uint16
		ServicePackMajor, ServicePackMinor  uint16
		SuiteMask                           uint16
		ProductType, Reserved               byte
	}
	v.Size = uint32(unsafe.Sizeof(v))
	procRtlGetVersion.Call(uintptr(unsafe.Pointer(&v)))
	const verNTWorkstation = 1
	return v.ProductType == verNTWorkstation
}
