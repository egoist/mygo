//go:build darwin && !ios

package e2e

import (
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/internal/darwin"
)

// TestCornerRadius reads the corners macOS rounds windows with: a titled window's the system's, larger with
// TitleBarHiddenInset's toolbar than without (26 and 16 on macOS 26), or its CornerRadius given one, which the
// system then draws; a frameless one's its CornerRadius, or the system's without one.
func TestCornerRadius(t *testing.T) {
	plain := newWindow(t, mygo.WindowOptions{Width: 300, Height: 200, TitleBarStyle: mygo.TitleBarHidden})
	inset := newWindow(t, mygo.WindowOptions{Width: 300, Height: 200, TitleBarStyle: mygo.TitleBarHiddenInset})
	rp, ri := plain.CornerRadius(), inset.CornerRadius()
	if rp <= 0 || ri < rp {
		t.Errorf("titled: %v without a toolbar, %v with one; want both rounded, the toolbar's larger", rp, ri)
	}
	t.Logf("corners: %v without a toolbar, %v with one", rp, ri)
	own := newWindow(t, mygo.WindowOptions{Width: 300, Height: 200, TitleBarStyle: mygo.TitleBarHiddenInset, CornerRadius: 12})
	if r := own.CornerRadius(); r != 12 {
		t.Errorf("titled with CornerRadius 12: %v", r)
	}
	// Only a titled window given a radius has the classes that override
	// AppKit's private methods.
	for _, c := range []struct {
		w     *mygo.Window
		yours bool
	}{{plain, false}, {inset, false}, {own, true}} {
		var window, frame string
		mygo.RunOnMain(func() { window, frame = darwin.TestWindowClasses(c.w.NativeHandle()) })
		if got := strings.HasPrefix(window, "MyGoCorners") && strings.HasPrefix(frame, "MyGoCorners"); got != c.yours {
			t.Errorf("window %s with theme frame %s: corner classes %v, want %v", window, frame, got, c.yours)
		}
	}
	rounded := newWindow(t, mygo.WindowOptions{Width: 300, Height: 200, Frameless: true, CornerRadius: 12})
	if r := rounded.CornerRadius(); r != 12 {
		t.Errorf("frameless with CornerRadius 12: %v", r)
	}
	plainFrameless := newWindow(t, mygo.WindowOptions{Width: 300, Height: 200, Frameless: true})
	if r := plainFrameless.CornerRadius(); r != rp { // titled under its hidden title bar: the system's corners
		t.Errorf("frameless without CornerRadius: %v, want the system's %v", r, rp)
	}
}
