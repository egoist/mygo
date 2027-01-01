//go:build windows && (amd64 || arm64)

package e2e

import (
	"sync/atomic"
	"syscall"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// TestDisableMoveAllowsProgrammaticPlacement verifies that DisableMove on
// Windows only blocks user-initiated moves while creation-time placement,
// SetBounds, SetPosition, SetContentBounds, and Center still move the window
// (issue #5133).
func TestDisableMoveAllowsProgrammaticPlacement(t *testing.T) {
	const (
		wmSysCommand = 0x0112
		scMove       = 0xF010
		htCaption    = 2
		mfByCommand  = 0x0000
		mfGrayed     = 0x0001
	)
	user32 := syscall.NewLazyDLL("user32.dll")
	getSystemMenu := user32.NewProc("GetSystemMenu")
	getMenuState := user32.NewProc("GetMenuState")
	sendMessage := user32.NewProc("SendMessageW")

	t.Run("hidden frameless native UI window", func(t *testing.T) {
		var frames atomic.Int32
		w := newWindow(t, mygo.WindowOptions{
			Hidden:      true,
			Frameless:   true,
			DisableMove: true,
			Content: ui.View(func() {
				ui.Box().Draw(countFrames(&frames)).Children(func() {
					ui.Text("Tray panel")
				})
			}),
		})
		if w.IsMovable() {
			t.Fatal("IsMovable() = true, want false")
		}

		want := mygo.Rectangle{X: 260, Y: 180, Width: 212, Height: 227}
		w.SetBounds(want)
		if got := w.Bounds(); got != want {
			t.Fatalf("Bounds before Show = %+v, want %+v", got, want)
		}

		w.Show()
		eventually(t, "window visible and drawn", func() bool {
			return w.IsVisible() && frames.Load() > 0
		})
		if got := w.Bounds(); got != want {
			t.Fatalf("Bounds after Show = %+v, want %+v", got, want)
		}

		w.SetPosition(320, 220)
		wantPos := mygo.Rectangle{X: 320, Y: 220, Width: want.Width, Height: want.Height}
		if got := w.Bounds(); got != wantPos {
			t.Fatalf("Bounds after SetPosition = %+v, want %+v", got, wantPos)
		}

		// User-initiated SC_MOVE returns immediately without entering a modal
		// move loop or moving the window.
		mygo.RunOnMain(func() {
			sendMessage.Call(w.NativeHandle(), wmSysCommand, scMove|htCaption, 0)
		})
		if got := w.Bounds(); got != wantPos {
			t.Fatalf("Bounds after WM_SYSCOMMAND(SC_MOVE) = %+v, want %+v", got, wantPos)
		}
	})

	t.Run("initial placement, Center, SetContentBounds, and system menu state", func(t *testing.T) {
		initial := mygo.Rectangle{X: 180, Y: 140, Width: 320, Height: 240}
		w := newWindow(t, mygo.WindowOptions{
			Title:       "Immovable",
			X:           initial.X,
			Y:           initial.Y,
			Width:       initial.Width,
			Height:      initial.Height,
			DisableMove: true,
			Content: ui.View(func() {
				ui.Text("Immovable")
			}),
		})
		if got := w.Bounds(); got != initial {
			t.Fatalf("initial Bounds = %+v, want %+v", got, initial)
		}

		var menuState uintptr
		mygo.RunOnMain(func() {
			menu, _, _ := getSystemMenu.Call(w.NativeHandle(), 0)
			if menu != 0 {
				menuState, _, _ = getMenuState.Call(menu, scMove, mfByCommand)
			}
		})
		if menuState&mfGrayed == 0 {
			t.Fatalf("SC_MOVE menu state = %#x, want MF_GRAYED set", menuState)
		}

		wantContent := mygo.Rectangle{X: 210, Y: 170, Width: 260, Height: 180}
		w.SetContentBounds(wantContent)
		if got := w.ContentBounds(); got != wantContent {
			t.Fatalf("ContentBounds after SetContentBounds = %+v, want %+v", got, wantContent)
		}

		bBeforeCenter := w.Bounds()
		work := mygo.Screen.DisplayMatching(bBeforeCenter).WorkArea
		w.Center()
		wantCenterX := work.X + (work.Width-bBeforeCenter.Width)/2
		wantCenterY := work.Y + (work.Height-bBeforeCenter.Height)/2
		if got := w.Bounds(); max(got.X-wantCenterX, wantCenterX-got.X) > 2 || max(got.Y-wantCenterY, wantCenterY-got.Y) > 2 {
			t.Fatalf("Bounds after Center = %+v, want near (%d, %d)", got, wantCenterX, wantCenterY)
		}

		w.SetMovable(true)
		if !w.IsMovable() {
			t.Fatal("IsMovable() = false after SetMovable(true)")
		}
		mygo.RunOnMain(func() {
			menu, _, _ := getSystemMenu.Call(w.NativeHandle(), 0)
			menuState, _, _ = getMenuState.Call(menu, scMove, mfByCommand)
		})
		if menuState&mfGrayed != 0 {
			t.Fatalf("SC_MOVE menu state after SetMovable(true) = %#x, want MF_GRAYED cleared", menuState)
		}

		w.SetMovable(false)
		mygo.RunOnMain(func() {
			menu, _, _ := getSystemMenu.Call(w.NativeHandle(), 0)
			menuState, _, _ = getMenuState.Call(menu, scMove, mfByCommand)
		})
		if menuState&mfGrayed == 0 {
			t.Fatalf("SC_MOVE menu state after SetMovable(false) = %#x, want MF_GRAYED set", menuState)
		}
	})
}
