//go:build windows && (amd64 || arm64)

package windows

import (
	"runtime"
	"testing"
	"unsafe"

	"github.com/egoist/mygo/internal/platform"
)

// TestDisableMoveAllowsWindowPosChanging checks that WM_WINDOWPOSCHANGING
// does not set SWP_NOMOVE when movable is false: programmatic placement
// (SetBounds, SetPosition, Center, placeInitially, SetFullScreen) still
// moves the window (#5133).
func TestDisableMoveAllowsWindowPosChanging(t *testing.T) {
	w := &window{
		b:       New(),
		opts:    &platform.WindowOptions{},
		movable: false,
	}
	pos := windowPos{
		X:     600,
		Y:     300,
		CX:    212,
		CY:    227,
		Flags: swpNoZOrder | swpNoActivate,
	}
	if _, handled := w.message(wmWindowPosChanging, 0, uintptr(unsafe.Pointer(&pos))); handled {
		t.Fatal("wmWindowPosChanging returned handled=true, want false")
	}
	if pos.Flags&swpNoMove != 0 {
		t.Fatalf("wmWindowPosChanging set swpNoMove on an immovable window: flags=%#x", pos.Flags)
	}
}

// TestDisableMoveBlocksUserMoveMessages checks that interactive move
// commands (WM_SYSCOMMAND SC_MOVE, including title-bar drags SC_MOVE|HTCAPTION,
// and WM_MOVING) are blocked while movable is false and pass through once
// movable is true.
func TestDisableMoveBlocksUserMoveMessages(t *testing.T) {
	w := &window{
		b:       New(),
		opts:    &platform.WindowOptions{},
		movable: false,
	}

	for _, wp := range []uintptr{scMove, scMove | htCaption} {
		if res, handled := w.message(wmSysCommand, wp, 0); !handled || res != 0 {
			t.Fatalf("immovable wmSysCommand(%#x) = (%d, %v), want (0, true)", wp, res, handled)
		}
	}
	if _, handled := w.message(wmSysCommand, scMinimize, 0); handled {
		t.Fatal("immovable wmSysCommand(scMinimize) was unexpectedly consumed")
	}

	var r rect
	if res, handled := w.message(wmMoving, 0, uintptr(unsafe.Pointer(&r))); !handled || res != 1 {
		t.Fatalf("immovable wmMoving = (%d, %v), want (1, true)", res, handled)
	}

	w.SetMovable(true)
	for _, wp := range []uintptr{scMove, scMove | htCaption} {
		if _, handled := w.message(wmSysCommand, wp, 0); handled {
			t.Fatalf("movable wmSysCommand(%#x) was unexpectedly consumed", wp)
		}
	}
	if _, handled := w.message(wmMoving, 0, uintptr(unsafe.Pointer(&r))); handled {
		t.Fatal("movable wmMoving was unexpectedly consumed")
	}
}

// TestDisableMoveRealWindow checks programmatic positioning, StartDrag,
// WM_MOVING clamping, and the system menu SC_MOVE item against a real HWND.
func TestDisableMoveRealWindow(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	registerClasses()

	b := &Backend{
		windows:      map[uintptr]*window{},
		captions:     map[uintptr]*captionBar{},
		edges:        map[uintptr]*window{},
		surfaces:     map[uintptr]*surface{},
		captionFonts: map[int]captionFont{},
	}
	prev := theBackend
	theBackend = b
	defer func() { theBackend = prev }()

	hwnd := createWindow(0, windowClass, "immovable", wsOverlappedWindow|wsClipChildren, 0, 0, 300, 200, 0)
	if hwnd == 0 {
		t.Fatal("createWindow failed")
	}
	defer procDestroyWindow.Call(hwnd)

	w := &window{
		b:       b,
		h:       &nopEdgeWindowHandler{},
		hwnd:    hwnd,
		opts:    &platform.WindowOptions{Width: 300, Height: 200, Movable: false},
		movable: false,
	}
	b.windows[hwnd] = w
	defer delete(b.windows, hwnd)

	getMenuState := user32.NewProc("GetMenuState")
	moveMenuState := func() uintptr {
		menu, _, _ := procGetSystemMenu.Call(hwnd, 0)
		if menu == 0 {
			t.Fatal("GetSystemMenu returned 0")
		}
		state, _, _ := getMenuState.Call(menu, scMove, mfByCommand)
		return state
	}

	w.SetMovable(false)
	if state := moveMenuState(); state&mfGrayed == 0 {
		t.Fatalf("SC_MOVE menu state after SetMovable(false) = %#x, want MF_GRAYED set", state)
	}

	want := platform.Rect{X: 220, Y: 160, Width: 260, Height: 210}
	w.SetBounds(want)
	if got := w.Bounds(); got != want {
		t.Fatalf("Bounds after SetBounds while immovable = %+v, want %+v", got, want)
	}

	w.Center()
	if got := w.Bounds(); got.X == want.X && got.Y == want.Y {
		work := monitorWorkArea(w.monitor())
		// Only fail if the centered position actually differs from want.
		cx := int(work.Left) + (int(work.Right-work.Left)-want.Width)/2
		cy := int(work.Top) + (int(work.Bottom-work.Top)-want.Height)/2
		if abs(cx-want.X) > 4 || abs(cy-want.Y) > 4 {
			t.Fatalf("Bounds after Center while immovable stayed %+v", got)
		}
	}

	// WM_MOVING resets a proposed drag rectangle back to the window's current rect.
	var actual rect
	procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&actual)))
	dragged := rect{Left: actual.Left + 80, Top: actual.Top + 60, Right: actual.Right + 80, Bottom: actual.Bottom + 60}
	if res, handled := w.message(wmMoving, 0, uintptr(unsafe.Pointer(&dragged))); !handled || res != 1 {
		t.Fatalf("wmMoving = (%d, %v), want (1, true)", res, handled)
	}
	if dragged != actual {
		t.Fatalf("wmMoving rect = %+v, want %+v", dragged, actual)
	}

	// StartDrag returns immediately without entering a drag loop.
	w.StartDrag()
	if w.dragging {
		t.Fatal("StartDrag left dragging=true on an immovable window")
	}

	w.SetMovable(true)
	if state := moveMenuState(); state&mfGrayed != 0 {
		t.Fatalf("SC_MOVE menu state after SetMovable(true) = %#x, want MF_GRAYED cleared", state)
	}
}
