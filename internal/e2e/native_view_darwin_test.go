//go:build darwin && !ios

package e2e

import (
	"testing"

	"github.com/ebitengine/purego/objc"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/internal/darwin"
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
