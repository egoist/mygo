//go:build darwin && !ios

package e2e

import (
	"image"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/internal/darwin"
	"github.com/egoist/mygo/internal/wait"
	"github.com/egoist/mygo/ui"
)

// TestContentWindowLeavesFullScreen takes a window of native UI out of full
// screen, where its content had not changed since it entered, and checks that
// the content drew at the window's own size on the way, and shows at it.
// AppKit animates a picture of the window that it takes once it resized it:
// without that frame, it was the full screen's, shrunk to the window, and the
// content jumped to its size once the window was out.
func TestContentWindowLeavesFullScreen(t *testing.T) {
	const width = 500
	var drawn int // the width the content last drew at, on the main thread
	w := newWindow(t, mygo.WindowOptions{
		Title: "Leaves full screen", Width: width, Height: squaresTall, UseContentSize: true,
		Content: ui.View(func() {
			squares(ui.NewSignal(5)).Draw(func(_ *ui.Painter, r ui.Rect) { drawn = int(r.W + 0.5) })
		}),
	})
	entered := watchFullScreen(t, w)
	left := make(chan int, 2) // the cleanup may leave it too
	w.OnLeaveFullScreen(func() { left <- drawn })
	waitOnScreen(w)
	w.SetFullScreen(true)
	eventually(t, "the window in full screen", entered.Load)
	idle(t, w) // the full screen's frames are done
	mygo.RunOnMain(func() {
		if drawn <= width {
			t.Errorf("in full screen, the content drew %d points wide", drawn)
		}
	})

	w.SetFullScreen(false)
	if got := wait.For(t, "the window out of full screen", left); got != width {
		t.Errorf("out of full screen, the content had last drawn %d points wide, want %d", got, width)
	}
	var img *image.RGBA
	var ok bool
	if !wait.Poll(func() bool {
		mygo.RunOnMain(func() { img, ok = darwin.TestWindowPixels(w.NativeHandle()) })
		if !ok {
			return true
		}
		x, sw, sh := firstSquare(img)
		return abs(img.Bounds().Dx()-width) <= 1 && abs(x-squareMargin) <= 2 && abs(sw-squareSide) <= 2 && abs(sh-squareSide) <= 2
	}) || !ok {
		if !ok {
			t.Skip("the window server gives no image of the window")
		}
		x, sw, sh := firstSquare(img)
		t.Fatalf("the screen never showed the window %d points wide with its first square at x %d, %d×%d (waited %v): %d wide, the square at x %d, %d×%d",
			width, squareMargin, squareSide, squareSide, wait.Guard, img.Bounds().Dx(), x, sw, sh)
	}
}
