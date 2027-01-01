//go:build darwin && !ios

package e2e

import (
	"fmt"
	"image"
	"testing"

	"github.com/ebitengine/purego/objc"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/internal/darwin"
	"github.com/egoist/mygo/internal/wait"
	_ "github.com/egoist/mygo/native" // has the windows host views
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// nsView is a view of AppKit, as a native module gives ui.NativeView one.
type nsView objc.ID

func (v nsView) NativeView() uintptr { return uintptr(v) }

// TestContentWindowNativeViewInput uses a button of AppKit in a scroll
// container of native UI: a press closes the popover open, focuses the
// button's element and still clicks the button, once; a scroll over it
// scrolls the container; and the keys it leaves reach the handler around
// it.
func TestContentWindowNativeViewInput(t *testing.T) {
	var button nsView
	mygo.RunOnMain(func() {
		cls, err := objc.RegisterClass("MyGoE2EButton", objc.GetClass("NSButton"), nil, nil, []objc.MethodDef{
			// Whatever the system's setting for the keyboard's way.
			{Cmd: objc.RegisterName("acceptsFirstResponder"), Fn: func(objc.ID, objc.SEL) bool { return true }},
		})
		if err != nil {
			t.Error(err)
			return
		}
		button = nsView(objc.ID(cls).Send(objc.RegisterName("new")))
		objc.ID(button).Send(objc.RegisterName("setButtonType:"), 1) // NSButtonTypePushOnPushOff
	})
	if button == 0 {
		t.FailNow()
	}
	t.Cleanup(func() { mygo.RunOnMain(func() { objc.ID(button).Send(objc.RegisterName("release")) }) })
	on := func() bool {
		return onMain(func() bool { return objc.Send[int](objc.ID(button), objc.RegisterName("state")) == 1 })
	}

	open := ui.NewSignal(true)
	var keys []ui.Key // main thread only, as el
	var el ui.Element
	w := newWindow(t, mygo.WindowOptions{Title: "Native view", Width: 400, Height: 300, Content: ui.View(func() {
		ui.Column().Style(fill, style.Overflow(style.Scroll)).Children(func() {
			more := ui.Button("More").Style(style.Height(40), style.NoShrink(true))
			ui.Popover(more, open, func(ui.Element) { ui.Text("Panel") })
			el = ui.NativeView(button).Style(style.Height(160), style.NoShrink(true))
			ui.Box().Style(style.Height(1000), style.NoShrink(true))
		}).OnKey(func(k ui.KeyEvent) bool {
			keys = append(keys, k.Key)
			return true
		})
	})})
	eventually(t, "the button in the window", func() bool {
		return onMain(func() bool { return darwin.TestWebViewInWindow(w.NativeHandle(), 0) })
	})
	w.Focus()

	// Through the application, as the user's presses come.
	appClick(w, 300, 150)
	eventually(t, "the press to close the popover", func() bool { return !onMain(open.Peek) })
	if !onMain(func() bool { return el.Focused() }) {
		t.Error("the button's element did not take the focus")
	}
	if !on() {
		t.Error("the press did not click the button, or clicked it twice")
	}

	y := onMain(func() float32 { return el.Bounds().Y })
	if !onMain(func() bool { return darwin.TestWheel(w.NativeHandle(), 300, 150, 30) }) {
		t.Fatal("could not scroll")
	}
	eventually(t, "the scroll to move the container", func() bool {
		return onMain(func() bool { return y-el.Bounds().Y == 30 })
	})

	mygo.RunOnMain(func() {
		objc.ID(w.NativeHandle()).Send(objc.RegisterName("makeFirstResponder:"), objc.ID(button))
		darwin.TestKey(w.NativeHandle(), 38, "j")
		darwin.TestKey(w.NativeHandle(), 53, "\x1b")
	})
	eventually(t, "the keys the button leaves", func() bool {
		return onMain(func() bool { return len(keys) == 2 && keys[0] == ui.KeyJ && keys[1] == ui.KeyEscape })
	})
}

// TestContentWindowNativeViewAbove shows a view of AppKit above what the
// window draws: the screen shows it over the element's own children and
// what it draws out of its box, and a popover and a dialog with its scrim
// over it, each gone again once closed.
func TestContentWindowNativeViewAbove(t *testing.T) {
	var view nsView
	mygo.RunOnMain(func() {
		// A red view, with a layer as large again under it to its right,
		// as a shadow.
		color := func(r, g, b float64) objc.ID {
			c := objc.Send[objc.ID](objc.ID(objc.GetClass("NSColor")), objc.RegisterName("colorWithSRGBRed:green:blue:alpha:"), r, g, b, 1.0)
			return c.Send(objc.RegisterName("CGColor"))
		}
		v := objc.ID(objc.GetClass("NSView")).Send(objc.RegisterName("new"))
		v.Send(objc.RegisterName("setWantsLayer:"), true)
		layer := v.Send(objc.RegisterName("layer"))
		layer.Send(objc.RegisterName("setBackgroundColor:"), color(1, 0, 0))
		layer.Send(objc.RegisterName("setMasksToBounds:"), false)
		out := objc.ID(objc.GetClass("CALayer")).Send(objc.RegisterName("layer"))
		out.Send(objc.RegisterName("setBackgroundColor:"), color(1, 0, 0))
		out.Send(objc.RegisterName("setFrame:"), nsRect{100, 0, 100, 100})
		layer.Send(objc.RegisterName("addSublayer:"), out)
		view = nsView(v)
	})
	t.Cleanup(func() { mygo.RunOnMain(func() { objc.ID(view).Send(objc.RegisterName("release")) }) })

	menu, dialog := ui.NewSignal(false), ui.NewSignal(false)
	blue, green := style.Background(style.RGB(0, 0, 255)), style.Background(style.RGB(0, 200, 0))
	w := newWindow(t, mygo.WindowOptions{Title: "Native view above", Width: 400, Height: 400, Content: ui.View(func() {
		ui.Box().Style(fill, blue)
		b := ui.Box().Style(style.Position(style.Absolute), style.Left(50), style.Top(20), style.Width(100), style.Height(20))
		ui.Popover(b, menu, func(ui.Element) { ui.Box().Style(style.Width(60), style.Height(60), green) })
		ui.NativeViewAbove(view).Style(style.Position(style.Absolute), style.Left(50), style.Top(50), style.Width(100), style.Height(100)).Children(func() {
			ui.Box().Style(fill, green) // under the view
		})
		ui.Dialog(dialog, func(ui.Element) { ui.Box().Style(style.Width(60), style.Height(60), green) })
	})})
	pixels := func() (img *image.RGBA) {
		mygo.RunOnMain(func() { img, _ = darwin.TestWindowPixels(w.NativeHandle()) })
		return img
	}
	waitOnScreen(w) // the window server has no image of it right away
	if pixels() == nil {
		t.Skip("the window server gives no image of the window")
	}
	// shows waits for the screen to show the colors at the points.
	shows := func(what string, points map[image.Point]func(r, g, b uint8) bool) {
		t.Helper()
		var wrong string
		if !wait.Poll(func() bool {
			wrong = "no image"
			img := pixels()
			if img == nil {
				return false
			}
			wrong = ""
			for p, is := range points {
				if c := img.RGBAAt(img.Rect.Min.X+p.X, img.Rect.Min.Y+p.Y); !is(c.R, c.G, c.B) {
					wrong += fmt.Sprintf(" %v at %v", c, p)
				}
			}
			return wrong == ""
		}) {
			t.Fatalf("the screen does not show %s:%s", what, wrong)
		}
	}
	// findGreen waits for the screen to show green in r, and returns where.
	findGreen := func(what string, r image.Rectangle) (at image.Point) {
		t.Helper()
		eventually(t, what, func() bool {
			img := pixels()
			if img == nil {
				return false
			}
			for y := r.Min.Y; y < r.Max.Y; y += 5 {
				for x := r.Min.X; x < r.Max.X; x += 5 {
					if c := img.RGBAAt(img.Rect.Min.X+x, img.Rect.Min.Y+y); greenish(c.R, c.G, c.B) {
						at = image.Pt(x, y)
						return true
					}
				}
			}
			return false
		})
		return at
	}
	type colors = map[image.Point]func(r, g, b uint8) bool
	inView, outside, beside := image.Pt(60, 145), image.Pt(200, 60), image.Pt(300, 300)
	alone := colors{inView: reddish, image.Pt(140, 60): reddish, outside: reddish, beside: blueish}
	shows("the view over the window's drawing", alone)
	setOnMain(menu, true)
	panel := findGreen("the popover", image.Rect(55, 55, 145, 145))
	shows("the popover over the view", colors{panel: greenish, inView: reddish, outside: reddish, beside: blueish})
	setOnMain(menu, false)
	shows("the view once the popover closed", alone)
	setOnMain(dialog, true)
	// The scrim darkens the view as all else.
	dark := func(r, g, b uint8) bool { return r > 60 && r < 240 && g < 60 && b < 60 }
	findGreen("the dialog", image.Rect(60, 155, 340, 245))
	shows("the dialog's scrim over the view", colors{image.Pt(60, 60): dark, outside: dark})
	setOnMain(dialog, false)
	shows("the view once the dialog closed", alone)
}

// nsRect is an NSRect.
type nsRect struct{ X, Y, W, H float64 }
