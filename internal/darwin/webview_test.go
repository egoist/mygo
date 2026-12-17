//go:build darwin && !ios

package darwin

import (
	"testing"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo/internal/platform"
)

type webViewScrollHandler struct {
	platform.WindowHandler
	events []platform.SurfaceEvent
}

func (h *webViewScrollHandler) SurfaceEvent(ev platform.SurfaceEvent) bool {
	h.events = append(h.events, ev)
	return true
}

func TestEmbeddedWebViewScrollReachesSurface(t *testing.T) {
	load()
	withPool(func() {
		h := &webViewScrollHandler{}
		view := msgInitRect(send(class("NSView"), "alloc"), sel("initWithFrame:"), NSRect{Size: NSSize{Width: 400, Height: 300}})
		s := &surface{w: &window{h: h}, view: view}
		w := &window{host: &window{h: h, surface: s}, opts: &platform.WindowOptions{ScrollToContainer: true}}
		standInWebViewClass()
		webView := msgInitRect(send(class("MyGoWebView"), "alloc"), sel("initWithFrame:"), NSRect{Size: NSSize{Width: 400, Height: 300}})
		w.web = webView
		if theBackend == nil {
			theBackend = &Backend{byWebView: make(map[id]*window)}
		}
		theBackend.byWebView[webView] = w
		defer delete(theBackend.byWebView, webView)
		var create func(uintptr) uintptr
		purego.RegisterLibFunc(&create, libCG, "CGEventCreate")
		purego.RegisterLibFunc(&cgEventSetType, libCG, "CGEventSetType")
		cg := create(0)
		var setDouble func(uintptr, uint32, float64)
		purego.RegisterLibFunc(&setDouble, libCG, "CGEventSetDoubleValueField")
		cgEventSetType(cg, 22) // kCGEventScrollWheel

		setDouble(cg, 11, -2) // kCGScrollWheelEventDeltaAxis1
		setDouble(cg, 12, 1)  // kCGScrollWheelEventDeltaAxis2
		event := send(class("NSEvent"), "eventWithCGEvent:", cg)
		if event == 0 || sendInt(event, "type") != 22 {
			t.Fatal("could not construct a native scroll-wheel event")
		}
		send(webView, "scrollWheel:", uintptr(event))
		if len(h.events) != 1 {
			t.Fatalf("surface scroll events = %d, want 1", len(h.events))
		}
		got := h.events[0]
		if got.Kind != platform.PointerScroll || got.DX != -40 || got.DY != 80 || got.Precise {
			t.Fatalf("surface scroll = %+v, want line-scaled pointer deltas", got)
		}
		var createScroll func(uintptr, uint32, uint32, int32, int32) uintptr
		purego.RegisterLibFunc(&createScroll, libCG, "CGEventCreateScrollWheelEvent")
		cg = createScroll(0, 0, 2, 3, 0) // kCGScrollEventUnitPixel
		event = send(class("NSEvent"), "eventWithCGEvent:", cg)
		send(webView, "scrollWheel:", uintptr(event))
		if len(h.events) != 2 {
			t.Fatalf("surface trackpad events = %d, want 2", len(h.events))
		}
		got = h.events[1]
		if got.Kind != platform.PointerScroll || got.DX != 0 || got.DY != -3 || !got.Precise {
			t.Fatalf("surface trackpad scroll = %+v, want precise pointer deltas", got)
		}
		w.opts.ScrollToContainer = false
		send(webView, "scrollWheel:", uintptr(event))
		if len(h.events) != 2 {
			t.Fatal("a page that scrolls itself lost its wheel to the native surface")
		}
		send(webView, "removeFromSuperview")
		send(webView, "release")
		send(view, "release")
	})
}

// probe is what the stand-in for WebKit's web view saw: the input context
// it had as each mouse event reached it, and whether text is composed.
var probe struct {
	context  id
	contexts []id
	marked   bool
}

// standInWebViewClass registers MyGoWebView, unless WebKit's is, over a
// stand-in for WKWebView: an NSView that has an input context and records
// it as the mouse reaches it, as WebKit asks for it there.
func standInWebViewClass() {
	if objc.GetClass("MyGoWebView") != 0 {
		return
	}
	probe.context = send(class("NSObject"), "new")
	seen := func(self id, _ objc.SEL, _ id) {
		probe.contexts = append(probe.contexts, send(self, "inputContext"))
	}
	classDef("MyGoWebViewStandIn", "NSView", nil, []objc.MethodDef{
		method("mouseDown:", seen),
		method("mouseDragged:", seen),
		method("mouseUp:", seen),
		method("inputContext", func(id, objc.SEL) id { return probe.context }),
		method("hasMarkedText", func(id, objc.SEL) bool { return probe.marked }),
	})
	classDef("MyGoWebView", "MyGoWebViewStandIn", nil, append(webViewMethods(), mouseMethods()...))
}

// A tap's press and release reach the page without an input context, so
// WebKit gives them to the page at once, in order, rather than after an
// input method such as Pinyin answers (#3951); while text is composed the
// input method keeps them, so a click commits it.
func TestWebViewMouseSkipsInputMethod(t *testing.T) {
	load()
	withPool(func() {
		standInWebViewClass()
		if theBackend == nil {
			theBackend = &Backend{byWebView: make(map[id]*window)}
		}
		webView := msgInitRect(send(class("MyGoWebView"), "alloc"), sel("initWithFrame:"), NSRect{Size: NSSize{Width: 400, Height: 300}})
		defer send(webView, "release")
		mouse := func(typ uint) id {
			return msgMouseEvent(class("NSEvent"), sel("mouseEventWithType:location:modifierFlags:timestamp:windowNumber:context:eventNumber:clickCount:pressure:"),
				typ, NSPoint{X: 10, Y: 10}, 0, 0, 0, 0, 0, 1, 1)
		}
		const down, up, dragged = 1, 2, 6 // NSEventTypeLeftMouseDown, Up, Dragged
		for _, marked := range []bool{false, true} {
			probe.marked, probe.contexts = marked, nil
			send(webView, "mouseDown:", uintptr(mouse(down)))
			send(webView, "mouseDragged:", uintptr(mouse(dragged)))
			send(webView, "mouseUp:", uintptr(mouse(up)))
			if len(probe.contexts) != 3 {
				t.Fatalf("marked %v: the page got %d mouse events, want 3", marked, len(probe.contexts))
			}
			want := id(0)
			if marked {
				want = probe.context
			}
			for i, got := range probe.contexts {
				if got != want {
					t.Errorf("marked %v: event %d had input context %#x, want %#x", marked, i, got, want)
				}
			}
		}
		if got := send(webView, "inputContext"); got != probe.context {
			t.Fatalf("input context after the mouse = %#x, want the view's %#x", got, probe.context)
		}
	})
}
