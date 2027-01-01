//go:build linux && !android && (amd64 || arm64 || loong64) && !android

package e2e

import (
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/internal/linux"
	"github.com/egoist/mygo/internal/wait"
	"github.com/egoist/mygo/ui"
)

// The edges of an undecorated window resize it, but a press begun in its
// content keeps the pointer's motion over an edge and past it: a fast drag's
// first motion may be there already.
func TestPressMovesPastResizeEdge(t *testing.T) {
	var down, over atomic.Bool
	var lastY atomic.Int32
	w := newWindow(t, mygo.WindowOptions{Title: "GTK resize edge", X: 60, Y: 80, Width: 240, Height: 200,
		Frameless: true, DisableShadow: true, // undecorated on Wayland too
		Content: ui.View(func() {
			ui.Box().Style(fill).OnHover(over.Store).OnPointer(func(ev ui.PointerEvent) {
				switch ev.Kind {
				case ui.PointerPress:
					down.Store(true)
				case ui.PointerMove:
					lastY.Store(int32(ev.Window.Y))
				case ui.PointerRelease, ui.PointerCancel:
					down.Store(false)
				}
			})
		})})
	t.Cleanup(func() { mygo.RunOnMain(func() { linux.TestPressButton(false) }) })
	eventually(t, "the window to show", w.IsVisible)
	gtkMoveUntil(t, w, 100, 100, "the pointer over the content", over.Load)
	mygo.RunOnMain(func() { linux.TestPressButton(true) })
	eventually(t, "the press", down.Load)
	for _, y := range []float64{2, -20} {
		// One motion each, as of a fast drag, with none on the way.
		mygo.RunOnMain(func() { linux.TestMoveSurfacePointer(w.NativeHandle(), 100, y) })
		if !wait.Poll(func() bool { return lastY.Load() == int32(y) }) {
			t.Fatalf("the press moved to y %v, but the content's last motion was at %d", y, lastY.Load())
		}
	}
	mygo.RunOnMain(func() { linux.TestPressButton(false) })
	eventually(t, "the release", func() bool { return !down.Load() })
}
