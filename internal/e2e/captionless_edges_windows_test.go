//go:build windows && (amd64 || arm64)

package e2e

import (
	"testing"

	"github.com/egoist/mygo"
	win "github.com/egoist/mygo/internal/windows"
	"github.com/egoist/mygo/ui"
)

// Hit-test codes (WinUser.h).
const (
	htLeft        = 10
	htRight       = 11
	htBottom      = 15
	htBottomLeft  = 16
	htBottomRight = 17
)

// TestCaptionlessResizeEdges presses, by hit test, the left, right and bottom
// edges of a captionless window whose client area covers the whole window.
// The webview's window covers that client area too, so the window itself
// never gets WM_NCHITTEST there: without the resize edge windows, every one
// of these points would answer HTCLIENT and only move the window, or reach
// the page. Native UI's surface has the same problem.
//
// Windows 11 keeps its native borders outside the client area, so the test
// only covers Windows 10, where frameCalcSize gives the client the whole
// window.
func TestCaptionlessResizeEdges(t *testing.T) {
	if win.TestWindowsBuild() >= 22000 {
		t.Skip("the client area covers the whole window on Windows 10 only")
	}
	for _, test := range []struct {
		name string
		opts mygo.WindowOptions
		page bool
	}{
		{"webview", mygo.WindowOptions{Frameless: true, Width: 400, Height: 300}, true},
		{"webview hidden title bar", mygo.WindowOptions{TitleBarStyle: mygo.TitleBarHidden, Width: 400, Height: 300}, true},
		{"native ui", mygo.WindowOptions{Frameless: true, Width: 400, Height: 300, Content: ui.View(func() {
			ui.Box().Style(whiteFill).Draw(func(*ui.Painter, ui.Rect) {})
		})}, false},
	} {
		test := test
		t.Run(test.name, func(t *testing.T) {
			w := newWindow(t, test.opts)
			if test.page {
				w.Page().LoadHTML(`<body style="margin:0;height:100vh"></body>`, "")
				waitFor(t, w, "document.readyState === 'complete'")
			}
			// The points are in pixels: 3 pixels is inside the resize band
			// (SM_CXFRAME + padding, 8 at 100%), 100 pixels is clear of it
			// along the edge it does not test.
			for _, point := range []struct {
				name string
				x, y int32
				want uintptr
			}{
				{"left", 3, 100, htLeft},
				{"right", -3, 100, htRight},
				{"bottom", 100, -3, htBottom},
				{"top", 100, 3, htTop},
				{"bottom-right corner", -3, -3, htBottomRight},
				{"content", 100, 100, htClient},
			} {
				h := hitTest(w, point.x, point.y)
				if h != point.want {
					t.Errorf("%s edge at (%d,%d): hit test = %d, want %d", point.name, point.x, point.y, h, point.want)
				}
			}
			// The window controls of a hidden title bar fill the top-right
			// corner: the right edge must start below them, not resize the
			// window when the close button is pressed.
			if test.name == "webview hidden title bar" {
				if h := hitTest(w, -3, 20); h == htRight {
					t.Errorf("the right edge covers the window controls: hit test = %d, want theirs", h)
				}
			}
			// A window that cannot resize leaves its edges to the content.
			w.SetResizable(false)
			if h := hitTest(w, 3, 100); h != htClient {
				t.Errorf("not resizable: left edge hit test = %d, want HTCLIENT", h)
			}
			w.SetResizable(true)
		})
	}
}

// hitTest returns what Windows' hit test answers at (x, y) pixels in w's
// client area, negative from the right or the bottom, as TestHitTest says.
func hitTest(w *mygo.Window, x, y int32) (hit uintptr) {
	mygo.RunOnMain(func() { hit = win.TestHitTest(w.NativeHandle(), x, y) })
	return hit
}
