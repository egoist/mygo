//go:build windows && (amd64 || arm64)

package e2e

import (
	"testing"

	"github.com/egoist/mygo"
)

// SetBounds applies a normal size to a hidden maximized window without
// showing it: hiding one keeps it zoomed, and SetWindowPos alone would move
// its frame while its client area kept the maximized geometry.
func TestSetBoundsHiddenMaximizedWindow(t *testing.T) {
	w := newWindow(t, mygo.WindowOptions{X: 100, Y: 120, Width: 500, Height: 400})
	w.Maximize()
	eventually(t, "the window maximized", w.IsMaximized)
	w.Hide()
	if w.IsVisible() {
		t.Fatal("Hide left the window visible")
	}

	want := mygo.Rectangle{X: 150, Y: 160, Width: 420, Height: 320}
	w.SetBounds(want)
	if w.IsVisible() {
		t.Error("SetBounds showed the hidden window")
	}
	if w.IsMaximized() {
		t.Error("SetBounds left the window maximized")
	}

	w.Show()
	eventually(t, "the window shown", w.IsVisible)
	if b := w.Bounds(); b != want {
		t.Errorf("bounds = %+v, want %+v", b, want)
	}
	b, c := w.Bounds(), w.ContentBounds()
	if c.X < b.X || c.Y < b.Y || c.X+c.Width > b.X+b.Width || c.Y+c.Height > b.Y+b.Height {
		t.Errorf("content bounds %+v outside window bounds %+v", c, b)
	}
}
