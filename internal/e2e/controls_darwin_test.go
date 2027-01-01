//go:build darwin && !ios

package e2e

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/controls"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TestContentWindowControls uses AppKit's controls from package controls
// with the mouse: each sets its signal once, and none while disabled.
func TestContentWindowControls(t *testing.T) {
	lib := filepath.Join("../../.mygo/native", runtime.GOOS+"-"+runtime.GOARCH, "libSystemcontrols.dylib")
	if _, err := os.Stat(lib); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal(err)
		}
		t.Skip("run go run ./cmd/mygo native build -target host plugins/controls/internal/systemcontrols")
	}
	on, locked := ui.NewSignal(false), ui.NewSignal(false)
	value, view, clicks := ui.NewSignal(0.0), ui.NewSignal(0), 0
	at := func(y float32) style.Attr {
		return style.Of(style.Position(style.Absolute), style.Left(20), style.Top(y))
	}
	var els [4]ui.Element // main thread only, as clicks
	w := newWindow(t, mygo.WindowOptions{Title: "Controls", Width: 400, Height: 300, Content: ui.View(func() {
		ui.Box().Style(fill).Disabled(locked).Children(func() {
			els[0] = controls.Switch(on, "").Style(at(20))
			els[1] = controls.Slider(value, 0, 1).Style(at(70), style.Width(200))
			els[2] = controls.Segmented(view, "List", "Grid").Style(at(120))
			els[3] = controls.Button("Save", func() { clicks++ }, controls.ButtonOptions{Look: controls.Glass, Symbol: "star"}).Style(at(170))
		})
	})})
	shownOnScreen(t, w)
	w.Focus()
	// click presses a control at a part of its width.
	click := func(i int, part float32) {
		t.Helper()
		var b ui.Rect
		eventually(t, "a control with a size", func() bool {
			b = onMain(els[i].Bounds)
			return b.W > 10 && b.H > 10
		})
		appClick(w, float64(b.X+b.W*part), float64(b.Y+b.H/2))
	}
	use := func() {
		click(0, 0.5)
		click(1, 0.75)
		click(2, 0.75)
		click(3, 0.5)
	}
	use()
	eventually(t, "the controls to set their signals", func() bool {
		return onMain(func() bool {
			return on.Peek() && value.Peek() > 0.6 && value.Peek() < 0.9 && view.Peek() == 1 && clicks == 1
		})
	})
	setOnMain(locked, true)
	idle(t, w)
	use()
	setOnMain(locked, false)
	idle(t, w)
	click(3, 0.5)
	eventually(t, "the button once enabled", func() bool { return onMain(func() bool { return clicks == 2 }) })
	if !onMain(func() bool { return on.Peek() && view.Peek() == 1 }) {
		t.Error("the controls changed while they were disabled")
	}
}
