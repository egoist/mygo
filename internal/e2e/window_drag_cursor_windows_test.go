//go:build windows && (amd64 || arm64)

package e2e

import (
	"sync/atomic"
	"syscall"
	"testing"
	"unsafe"

	"github.com/egoist/mygo"
	win "github.com/egoist/mygo/internal/windows"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type winCursorInfo struct {
	cbSize  uint32
	flags   uint32
	hCursor uintptr
	ptX     int32
	ptY     int32
}

func currentWinCursor() uintptr {
	var ci winCursorInfo
	ci.cbSize = uint32(unsafe.Sizeof(ci))
	syscall.NewLazyDLL("user32.dll").NewProc("GetCursorInfo").Call(uintptr(unsafe.Pointer(&ci)))
	return ci.hCursor
}

func loadWinCursor(id uintptr) uintptr {
	h, _, _ := syscall.NewLazyDLL("user32.dll").NewProc("LoadCursorW").Call(0, id)
	return h
}

// TestDragWindowKeepsCursor verifies that dragging a frameless native UI
// window by a DragWindow handle styled with CursorMove preserves the move
// cursor throughout Windows's modal move loop, restores hover on release, and
// returns to the default arrow when moving off the handle (issue #4790).
func TestDragWindowKeepsCursor(t *testing.T) {
	const (
		idcArrow   = 32512
		idcSizeAll = 32646
		mouseMove  = 0x0001
		leftDown   = 0x0002
		leftUp     = 0x0004
	)
	arrowCur := loadWinCursor(idcArrow)
	moveCur := loadWinCursor(idcSizeAll)
	if arrowCur == 0 || moveCur == 0 || arrowCur == moveCur {
		t.Fatalf("unexpected standard cursor handles: arrow=%#x move=%#x", arrowCur, moveCur)
	}

	var frames, hovered atomic.Int32
	w := newWindow(t, mygo.WindowOptions{
		Title: "Drag cursor", X: 120, Y: 120, Width: 340, Height: 170,
		Frameless: true, Panel: true,
		DisableMaximize: true, DisableResize: true,
		Content: ui.View(func() {
			ui.Column().Style(s.Width(340), s.Height(170)).Draw(countFrames(&frames)).Children(func() {
				ui.Box().Style(s.Width(340), s.Height(54), s.Cursor(s.CursorMove)).
					DragWindow().
					OnHover(func(in bool) {
						if in {
							hovered.Store(1)
						} else {
							hovered.Store(0)
						}
					}).
					Children(func() {
						ui.Text("Drag this area")
					})
				ui.Text("Ordinary content")
			})
		}),
	})
	eventually(t, "a frame", func() bool { return frames.Load() > 0 })
	w.Focus()
	requireForeground(t, w)
	eventually(t, "the window focused", w.IsFocused)

	eventually(t, "move cursor on hover over drag handle", func() bool {
		mygo.RunOnMain(func() { win.TestInputMove(w.NativeHandle(), 170, 27) })
		return hovered.Load() == 1 && currentWinCursor() == moveCur
	})

	var moves atomic.Int32
	var wrongCursor atomic.Uintptr
	w.OnMove(func() {
		if c := currentWinCursor(); c != moveCur {
			wrongCursor.CompareAndSwap(0, c)
		}
		moves.Add(1)
	})

	start := w.Bounds()
	mouseEvent := syscall.NewLazyDLL("user32.dll").NewProc("mouse_event")
	released := false
	defer func() {
		if !released {
			mouseEvent.Call(leftUp, 0, 0, 0, 0)
		}
	}()

	mouseEvent.Call(leftDown, 0, 0, 0, 0)
	// Move right 36 px and then oscillate within a 12 px band so the pointer
	// crosses the drag threshold and drives WM_MOVING without leaving the strip.
	step, dx := 0, int32(12)
	eventually(t, "window moved in native drag loop", func() bool {
		if moves.Load() >= 3 && hovered.Load() == 0 {
			return true
		}
		mouseEvent.Call(mouseMove, uintptr(uint32(dx)), 0, 0, 0)
		step++
		if step >= 3 {
			if (step-3)%2 == 0 {
				dx = -12
			} else {
				dx = 12
			}
		}
		return false
	})

	if wrong := wrongCursor.Load(); wrong != 0 {
		t.Fatalf("cursor changed during WM_MOVING: got %#x (arrow=%#x), want move cursor %#x", wrong, arrowCur, moveCur)
	}
	if cur := currentWinCursor(); cur != moveCur {
		t.Fatalf("cursor while paused mid-drag = %#x (arrow=%#x), want move cursor %#x", cur, arrowCur, moveCur)
	}

	mouseEvent.Call(leftUp, 0, 0, 0, 0)
	released = true

	// Release over the same handle restores hover and keeps the move cursor.
	eventually(t, "move cursor after release over drag handle", func() bool {
		return hovered.Load() == 1 && currentWinCursor() == moveCur
	})
	if end := w.Bounds(); end.X == start.X && end.Y == start.Y {
		t.Fatalf("window did not move during drag: bounds stayed %+v", end)
	}

	// Moving off the drag handle onto ordinary content restores the arrow.
	eventually(t, "default arrow cursor off drag handle", func() bool {
		mygo.RunOnMain(func() { win.TestInputMove(w.NativeHandle(), 170, 120) })
		return hovered.Load() == 0 && currentWinCursor() == arrowCur
	})
}
