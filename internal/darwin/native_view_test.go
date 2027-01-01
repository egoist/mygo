//go:build darwin && !ios

package darwin

import (
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/wait"
)

const nativeViewHelperEnv = "MYGO_TEST_NATIVE_VIEW"

// TestNativeViews checks what a view of a native module under the surface
// (EmbedView) leaves to the content around it: the scrolls and the keys it
// does not take, the presses on it, and its place in the accessibility
// tree. AppKit makes windows on the main thread alone, which a process of
// its own has (TestMain); it shows none of them.
func TestNativeViews(t *testing.T) {
	cmd := exec.CommandContext(wait.Context(t), os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), nativeViewHelperEnv+"=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

// nativeViewHost is a window of native UI that never shows, and what its
// content heard.
type nativeViewHost struct {
	webViewScrollHandler
	w *window
}

// heard returns the scrolls, keys and presses the content heard since it
// was last asked.
func (h *nativeViewHost) heard() []platform.SurfaceEvent {
	evs := slices.DeleteFunc(h.events, func(ev platform.SurfaceEvent) bool {
		return ev.Kind != platform.PointerScroll && ev.Kind != platform.WebViewKey && ev.Kind != platform.WebViewPress && ev.Kind != platform.PointerDown
	})
	h.events = nil
	return evs
}

func (h *nativeViewHost) place(covers []platform.RectF, views ...platform.WebView) {
	var list []platform.WebViewPlacement
	for i, v := range views {
		box := platform.RectF{X: float64(i) * 200, Y: 0, W: 200, H: 100}
		list = append(list, platform.WebViewPlacement{WebView: v, Frame: box, Clip: box, Width: box.W, Height: box.H, Opacity: 1, Covers: covers})
	}
	h.w.surface.PlaceWebViews(list)
}

// runNativeViewChecks runs on the process's main thread.
func runNativeViewChecks() error {
	load()
	registerClasses()
	b := New()
	theBackend = b
	b.app = send(class("NSApplication"), "sharedApplication")
	send(b.app, "setActivationPolicy:", nsApplicationActivationPolicyProhibited)

	// Windows AppKit takes for the key one, or for one that shows, as the
	// checks want.
	key, visible := map[id]bool{}, map[id]bool{}
	classDef("MyGoTestHostWindow", "NSWindow", nil, []objc.MethodDef{
		method("isKeyWindow", func(self id, _ objc.SEL) bool { return key[self] }),
		method("isVisible", func(self id, _ objc.SEL) bool { return visible[self] }),
	})
	// What goes on up from a clip view reaches the window's content view.
	up := 0
	classDef("MyGoTestHostView", "NSView", nil, []objc.MethodDef{
		method("scrollWheel:", func(id, objc.SEL, id) { up++ }),
	})
	newHost := func() *nativeViewHost {
		h := &nativeViewHost{}
		frame := NSRect{Size: NSSize{400, 300}}
		h.w = &window{b: b, h: h, opts: &platform.WindowOptions{Surface: true}}
		h.w.win = msgInitWindow(send(class("MyGoTestHostWindow"), "alloc"), sel("initWithContentRect:styleMask:backing:defer:"), frame, styleTitled, nsBackingStoreBuffered, false)
		h.w.view = msgInitRect(send(class("MyGoTestHostView"), "alloc"), sel("initWithFrame:"), frame)
		send(h.w.win, "setContentView:", uintptr(h.w.view))
		h.w.createSurface(frame)
		send(h.w.view, "addSubview:", uintptr(h.w.surface.view))
		b.byNSWindow[h.w.win] = h.w
		return h
	}
	newView := func(cls string) id {
		return msgInitRect(send(class(cls), "alloc"), sel("initWithFrame:"), NSRect{Size: NSSize{200, 100}})
	}

	var problems []string
	check := func(ok bool, format string, args ...any) {
		if !ok {
			problems = append(problems, fmt.Sprintf(format, args...))
		}
	}
	host, other := newHost(), newHost()
	embed := func(h *nativeViewHost, view id) platform.WebView {
		v, err := h.w.surface.EmbedView(uintptr(view))
		check(err == nil, "EmbedView: %v", err)
		return v
	}
	button, label := newView("NSButton"), newView("NSTextField")
	box := newView("NSView") // a view with a control in it
	send(box, "addSubview:", uintptr(label))
	onButton, onBox := embed(host, button), embed(host, box)
	host.place(nil, onButton, onBox)

	// Scrolls.
	var newWheel func(source uintptr, unit, wheels uint32, dy, dx int32) uintptr
	purego.RegisterLibFunc(&newWheel, libCG, "CGEventCreateScrollWheelEvent")
	var setField func(ev uintptr, field uint32, v int64)
	purego.RegisterLibFunc(&setField, libCG, "CGEventSetIntegerValueField")
	// phase and momentum are of Core Graphics, which NSEvent tells its own by.
	wheel := func(dy int32, phase, momentum int64) id {
		cg := newWheel(0, 0, 2, dy, 0)
		setField(cg, 99, phase)     // kCGScrollWheelEventScrollPhase
		setField(cg, 123, momentum) // kCGScrollWheelEventMomentumPhase
		return send(class("NSEvent"), "eventWithCGEvent:", cg)
	}
	for name, view := range map[string]id{"a button": button, "a label in a view": label} {
		up = 0
		for _, c := range []struct {
			phase, momentum int64
			want            platform.ScrollPhase
			wantMomentum    bool
		}{
			{0, 0, platform.ScrollNoPhase, false},
			{1, 0, platform.ScrollBegan, false},
			{2, 0, platform.ScrollMoved, false},
			{4, 0, platform.ScrollEnded, false},
			{0, 1, platform.ScrollNoPhase, true},
			{0, 2, platform.ScrollNoPhase, true},
			{0, 3, platform.ScrollNoPhase, true},
		} {
			send(view, "scrollWheel:", uintptr(wheel(-3, c.phase, c.momentum)))
			evs := host.heard()
			check(len(evs) == 1 && evs[0].Kind == platform.PointerScroll && evs[0].DY == 3 && evs[0].Phase == c.want && evs[0].Momentum == c.wantMomentum,
				"a scroll over %s, of phase %d and momentum %d: the content heard %+v", name, c.phase, c.momentum, evs)
		}
		check(up == 0, "%d scrolls over %s went on up the responder chain too", up, name)
	}
	scroller := newView("NSScrollView")
	send(scroller, "setHasVerticalScroller:", 1)
	tall := newView("NSView")
	msgSetSize(tall, sel("setFrameSize:"), NSSize{200, 1000})
	send(scroller, "setDocumentView:", uintptr(tall))
	onScroller := embed(host, scroller)
	host.place(nil, onScroller)
	up = 0
	send(scroller, "scrollWheel:", uintptr(wheel(40, 0, 0)))
	send(scroller, "scrollWheel:", uintptr(wheel(-4000, 0, 0))) // to its end
	send(scroller, "scrollWheel:", uintptr(wheel(-40, 0, 0)))   // and past it
	check(len(host.heard()) == 0 && up == 0, "an NSScrollView's scrolls reached the content")
	// What a web view leaves goes where it always did, not to the content:
	// its container scrolls by its page only when asked.
	page := embed(host, newView("NSView")).(*window)
	page.foreign = false
	host.place(nil, page)
	up = 0
	send(page.web, "scrollWheel:", uintptr(wheel(-3, 0, 0)))
	check(len(host.heard()) == 0 && up == 1, "a scroll a web view left did not go on up the responder chain alone (%d)", up)
	page.foreign = true
	host.place(nil, onButton, onBox)

	// Keys.
	keyDown := func(view id, chars string, code uint16) {
		send(view, "keyDown:", uintptr(msgKeyEvent(class("NSEvent"), sel("keyEventWithType:location:modifierFlags:timestamp:windowNumber:context:characters:charactersIgnoringModifiers:isARepeat:keyCode:"),
			10, NSPoint{}, 1<<20, 0, 0, 0, nsString(chars), nsString(chars), false, code)))
	}
	hearsKeys := func(what string, h *nativeViewHost, v platform.WebView, view id) {
		keyDown(view, "k", 40)
		evs := h.heard()
		check(len(evs) == 1 && evs[0].Kind == platform.WebViewKey && evs[0].Key == platform.KeyForRune('k') && evs[0].Mods == platform.ModSuper && evs[0].WebView == v,
			"%s left Cmd+K: the content heard %+v", what, evs)
		send(view, "doCommandBySelector:", uintptr(sel("cancelOperation:")))
		evs = h.heard()
		check(len(evs) == 1 && evs[0].Kind == platform.WebViewKey && evs[0].Key == platform.KeyEscape && evs[0].WebView == v,
			"%s left Escape: the content heard %+v", what, evs)
	}
	hearsKeys("a button", host, onButton, button)
	hearsKeys("a label in a view", host, onBox, label)
	keyDown(box, "\t", 48)
	check(len(host.heard()) == 0, "Tab reached the content")
	// Another window takes the view: its content hears it, and the first
	// window's no more, even as that one closes its own stand-in.
	moved := embed(other, box)
	other.place(nil, moved)
	hearsKeys("a view another window took", other, moved, label)
	check(len(host.heard()) == 0, "the window the view left heard its keys")
	_, isPage := b.byWebView[box]
	check(!isPage && webViewOf(label) == nil, "a view of a native module passes for a web view")

	// Presses, as the application dispatches them.
	press := func(h *nativeViewHost, typ uint, x, y float64) []platform.SurfaceEvent {
		h.heard()
		send(b.app, "sendEvent:", uintptr(msgMouseEvent(class("NSEvent"), sel("mouseEventWithType:location:modifierFlags:timestamp:windowNumber:context:eventNumber:clickCount:pressure:"),
			typ, NSPoint{x, 300 - y}, 0, 0, sendInt(h.w.win, "windowNumber"), 0, 0, 1, 1)))
		return h.heard()
	}
	pressed := func(what string, h *nativeViewHost, typ uint, x, y float64, button int) {
		evs := press(h, typ, x, y)
		check(len(evs) == 1 && evs[0].Kind == platform.WebViewPress && evs[0].Button == button && evs[0].X == x && evs[0].Y == y,
			"%s: the content heard %+v", what, evs)
	}
	silent := func(what string, h *nativeViewHost, typ uint, x, y float64) {
		evs := press(h, typ, x, y)
		check(len(evs) == 0, "%s: the content heard %+v", what, evs)
	}
	const left, right, middle = 1, 3, 25 // NSEventTypeLeftMouseDown, RightMouseDown, OtherMouseDown
	pressed("a press on a button", host, left, 50, 50, 0)
	pressed("a right press on a button", host, right, 50, 50, 1)
	pressed("a middle press on a button", host, middle, 50, 50, 2)
	silent("a press beside the views", host, left, 50, 200)
	key[other.w.win] = true
	pressed("a press on a control in a view", other, left, 50, 50, 0)
	plain := embed(other, newView("NSView"))
	other.place(nil, plain)
	pressed("a press on a plain view", other, left, 50, 50, 0)
	key[other.w.win] = false
	silent("a press that only brings the window to the front", other, left, 50, 50)
	pressed("a right press in a window not in front", other, right, 50, 50, 1)
	host.place([]platform.RectF{{X: 0, Y: 0, W: 60, H: 60}}, onButton)
	silent("a press on what the content painted over a button", host, left, 50, 50)
	pressed("a press beside what it painted", host, left, 100, 80, 0)
	// Presses that never reach the window's views.
	flyout := newHost()
	flyout.w.parent = host.w
	flyout.w.opts.Flyout = &platform.Flyout{}
	flyout.w.flyout = platform.Flyout{Focusable: true, Anchor: platform.Rect{X: 90, Y: 70, Width: 20, Height: 20}}
	visible[flyout.w.win] = true
	silent("a press on the anchor of a flyout", host, left, 100, 80)
	pressed("a press beside the anchor", host, left, 150, 80, 0)
	inFlyout := embed(flyout, newView("NSButton"))
	flyout.place(nil, inFlyout)
	pressed("a press in a flyout", flyout, left, 50, 50, 0)
	dialog := newHost()
	dialog.w.parent, dialog.w.opts.Modal = flyout.w, true
	visible[dialog.w.win] = true
	check(flyout.w.modalChild() == dialog.w, "the dialog is not modal to the flyout")
	silent("a press in a flyout under a modal window", flyout, left, 50, 50)

	// Accessibility: a view and the element of the content showing it are
	// each other's.
	host.place(nil, onButton)
	s := host.w.surface
	shown := &platform.AccessTree{Nodes: []platform.AccessNode{
		{ID: 1, Parent: -1, Role: platform.RoleGroup},
		{ID: 2, Parent: 0, Role: platform.RoleGroup, WebView: onButton},
	}}
	parents := func(view id) []id {
		out := []id{send(view, "accessibilityParent")}
		if respondsTo(view, "cell") { // VoiceOver's element of a control
			out = append(out, send(send(view, "cell"), "accessibilityParent"))
		}
		return out
	}
	s.UpdateAccessibility(shown)
	el := s.elements[2].obj
	check(slices.Contains(arrayItems(send(el, "accessibilityChildren")), button), "the element showing a button does not have it")
	check(parents(button)[0] == el, "a button's parent is %v, want the element showing it", goString(send(parents(button)[0], "description")))
	host.place(nil)
	check(!slices.Contains(parents(button), el), "a button the content hid is still in its element")
	host.place(nil, onButton)
	check(parents(button)[0] == el, "a button shown again is not in its element")
	s.UpdateAccessibility(&platform.AccessTree{Nodes: shown.Nodes[:1]})
	check(parents(button)[0] != 0 && parents(button)[0] != el, "a button whose element went has the parent %v", parents(button)[0])
	s.UpdateAccessibility(shown)
	el = s.elements[2].obj
	check(parents(button)[0] == el, "a button whose element came back is not in it")
	// Another window takes it, and its element with it.
	taken := embed(other, button)
	other.place(nil, taken)
	check(!slices.Contains(parents(button), el), "a button another window took is still in the first one's element")
	host.place(nil, onButton)
	check(parents(button)[0] == el, "a button back in its window is not in its element")

	// Closed: nothing of it reaches the content, nor the content it.
	retain(button)
	onButton.Close()
	keyDown(button, "k", 40)
	send(button, "scrollWheel:", uintptr(wheel(-3, 0, 0)))
	check(len(host.heard()) == 0, "a view closed still tells the content of its keys and scrolls")
	silent("a press where a closed view was", host, left, 50, 50)
	check(!slices.Contains(parents(button), el), "a closed view is still in its element")

	checkNativeSizes(check, newHost(), newHost())
	checkNativeAbove(check, newHost())

	if len(problems) > 0 {
		return fmt.Errorf("%s", strings.Join(problems, "\n"))
	}
	return nil
}

// checkNativeSizes checks the size views of a native module take by
// themselves, where they show, and that the content hears of its changes.
func checkNativeSizes(check func(bool, string, ...any), host, other *nativeViewHost) {
	near := func(a, b float64) bool { return a-b < 1 && b-a < 1 }
	place := func(h *nativeViewHost, v platform.WebView, width, height float64) NSSize {
		box := platform.RectF{X: 10, Y: 10, W: width, H: height}
		h.w.surface.PlaceWebViews([]platform.WebViewPlacement{{WebView: v, Frame: box, Clip: box, Width: width, Height: height, Opacity: 1}})
		return msgRect(v.(*window).web, sel("frame")).Size
	}
	embed := func(h *nativeViewHost, view id) *window {
		v, err := h.w.surface.EmbedView(uintptr(view))
		check(err == nil, "EmbedView: %v", err)
		return v.(*window)
	}
	// resized lays the window out, as AppKit does before it draws, and
	// returns what the content heard of it.
	resized := func(h *nativeViewHost) int {
		send(h.w.view, "layoutSubtreeIfNeeded")
		drainMainQueue()
		n := 0
		for _, ev := range h.events {
			if ev.Kind == platform.WebViewResize {
				n++
			}
		}
		h.events = nil
		return n
	}
	button := send(class("NSButton"), "buttonWithTitle:target:action:", uintptr(nsString("OK")), 0, 0)
	v := embed(host, button)
	w, h := v.NaturalSize()
	check(w > 10 && w < 100 && h > 10 && h < 50, "a button is %v by %v by itself", w, h)
	check(place(host, v, w, h) == NSSize{w, h}, "a button at its own size is %v", msgRect(button, sel("frame")))
	resized(host)
	check(resized(host) == 0, "a button that did not change told of its size")
	send(button, "setTitle:", uintptr(nsString("A longer title")))
	check(resized(host) == 1, "a button with a longer title did not tell of its size")
	w2, h2 := v.NaturalSize()
	check(w2 > w+20 && near(h2, h), "a button with a longer title is %v by %v, from %v by %v", w2, h2, w, h)
	check(place(host, v, 300, h) == NSSize{300, h}, "a button stretched is %v", msgRect(button, sel("frame")))
	check(near(place(host, v, 40, h).Width, 40), "a button cut is %v", msgRect(button, sel("frame")))
	resized(host)
	send(button, "setTitle:", uintptr(nsString("A")))
	check(resized(host) == 1, "a button cut, with a title that fits, did not tell of its size")
	at := msgRect(button, sel("frame")).Origin
	check(near(at.X, 0) && near(at.Y, 0), "a button is at %v in its pane", at)

	// What wraps is as high as its lines.
	text := send(class("NSTextField"), "wrappingLabelWithString:", uintptr(nsString(strings.Repeat("word ", 60))))
	onText := embed(host, text)
	w, h = onText.NaturalSize()
	wrapped := onText.HeightAt(200)
	check(w > 1000 && wrapped > 5*h, "text %v by %v is %v high at 200", w, h, wrapped)
	got := place(host, onText, 200, wrapped)
	check(near(got.Width, 200) && near(got.Height, wrapped), "text that wraps is %v, want 200 by %v", got, wrapped)
	resized(host)
	send(text, "setStringValue:", uintptr(nsString(strings.Repeat("word ", 90))))
	check(resized(host) == 1 && onText.HeightAt(200) > wrapped, "text of more lines did not tell of its size")
	send(text, "setStringValue:", uintptr(nsString("word")))
	told := resized(host)
	w, h = onText.NaturalSize()
	check(told == 1 && w < 60 && h < wrapped, "text of a word told of its size %d times, as %v by %v", told, w, h)

	// A slider has a height alone, a plain view nothing, one made of
	// constraints what they give it.
	slider := send(send(class("NSSlider"), "alloc"), "init")
	onSlider := embed(host, slider)
	w, h = onSlider.NaturalSize()
	check(w == 0 && h > 10, "a slider is %v by %v by itself", w, h)
	check(near(place(host, onSlider, 250, h).Width, 250), "a slider is %v", msgRect(slider, sel("frame")))
	plain := send(send(class("NSView"), "alloc"), "init")
	onPlain := embed(host, plain)
	w, h = onPlain.NaturalSize()
	check(w == 0 && h == 0, "a plain view is %v by %v by itself", w, h)
	check(place(host, onPlain, 123, 45) == NSSize{123, 45}, "a plain view is %v", msgRect(plain, sel("frame")))
	stack := send(class("NSStackView"), "stackViewWithViews:", uintptr(nsArray(send(class("NSButton"), "buttonWithTitle:target:action:", uintptr(nsString("In")), 0, 0))))
	onStack := embed(host, stack)
	w, h = onStack.NaturalSize()
	check(w > 10 && h > 10, "a stack is %v by %v by itself", w, h)

	// Another window takes a view stretched in the first, and gives it
	// back: each lays it out alone.
	w, h = v.NaturalSize()
	place(host, v, 300, h)
	taken := embed(other, button)
	tw, th := taken.NaturalSize()
	check(near(tw, w) && near(th, h), "a button another window took is %v by %v by itself, want %v by %v", tw, th, w, h)
	check(near(place(other, taken, tw, th).Width, tw), "a button another window took is %v", msgRect(button, sel("frame")))
	check(near(place(host, v, 200, h).Width, 200), "a button back in its window is %v", msgRect(button, sel("frame")))
	taken.Close()
	check(near(place(host, v, 250, h).Width, 250), "a button whose other window let go is %v", msgRect(button, sel("frame")))

	// Hidden as it changed, it tells once it shows again.
	host.w.surface.PlaceWebViews(nil)
	resized(host)
	send(button, "setTitle:", uintptr(nsString("Changed while hidden")))
	resized(host)
	place(host, v, 250, h)
	check(resized(host) == 1, "a button changed while hidden did not tell of its size")
	v.Close()
	check(sizedViews[button] == nil && sizedViews[text] == onText, "a view closed is still laid out, or another no longer is")
	resized(host)
	check(sizedViews[button] == nil, "a view closed is laid out again")
}

// checkNativeAbove checks that a view of a native module the content places
// above its surface is there, draws out of its box and takes the pointer
// inside it alone, and goes back under the surface.
func checkNativeAbove(check func(bool, string, ...any), host *nativeViewHost) {
	s := host.w.surface
	embed := func() (id, *window) {
		button := send(class("NSButton"), "buttonWithTitle:target:action:", uintptr(nsString("OK")), 0, 0)
		v, err := s.EmbedView(uintptr(button))
		check(err == nil, "EmbedView: %v", err)
		return button, v.(*window)
	}
	first, onFirst := embed()
	second, onSecond := embed()
	box := platform.RectF{X: 20, Y: 20, W: 60, H: 30}
	in := platform.RectF{W: 200, H: 200}
	at := func(v *window, above bool) platform.WebViewPlacement {
		p := platform.WebViewPlacement{WebView: v, Frame: box, Clip: box, Width: box.W, Height: box.H, Opacity: 1}
		if above {
			p.Above, p.Clip = true, in
		}
		return p
	}
	// order is where the surface and the clip views are, from the bottom.
	order := func(views ...id) bool {
		subviews := send(host.w.view, "subviews")
		n := 0
		for i := range sendInt(subviews, "count") {
			if n < len(views) && send(subviews, "objectAtIndex:", uintptr(i)) == views[n] {
				n++
			}
		}
		return n == len(views)
	}
	hit := func(x, y float64) id {
		p := msgPointFromView(s.view, sel("convertPoint:toView:"), NSPoint{x, y}, send(host.w.view, "superview"))
		return msgHitTest(host.w.view, sel("hitTest:"), p)
	}
	masks := func(v *window) bool { return sendBool(send(v.pane, "layer"), "masksToBounds") }
	s.PlaceWebViews([]platform.WebViewPlacement{at(onFirst, false), at(onSecond, true)})
	check(order(onFirst.clip, s.view, onSecond.clip), "the views are not under the surface and above it")
	check(masks(onFirst) && !masks(onSecond), "the view above is cut to its box, or that under is not")
	check(hit(30, 30) == second, "the view above does not take the pointer: %x does", hit(30, 30))
	check(hit(100, 30) == s.view, "next to the view above, the pointer is not the surface's: %x takes it", hit(100, 30))
	s.PlaceWebViews([]platform.WebViewPlacement{at(onSecond, true), at(onFirst, true)})
	check(order(s.view, onSecond.clip, onFirst.clip), "two views above are not in the order painted")
	check(hit(30, 30) == first, "the last painted does not take the pointer")
	send(host.w.win, "makeFirstResponder:", uintptr(first))
	s.PlaceWebViews([]platform.WebViewPlacement{at(onFirst, false)})
	check(order(onFirst.clip, s.view) && masks(onFirst), "the view is not under the surface again, cut to its box")
	check(hit(30, 30) == first, "under the surface again, it does not take the pointer")
	check(send(host.w.win, "firstResponder") == first, "going under the surface took its keyboard")
	rounded := at(onFirst, true)
	rounded.Radii = [4]float64{8, 8, 8, 8}
	s.PlaceWebViews([]platform.WebViewPlacement{rounded})
	check(masks(onFirst), "a view above with corners is not cut to them")
	onFirst.Close()
	onSecond.Close()
}
