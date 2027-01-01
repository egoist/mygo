package ui

import (
	"testing"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/style"
)

// testControl is a view of the platform with a size of its own: text of an
// area, in lines of 20, that wraps where it is narrower.
type testControl struct {
	testNative
	w, h  float64
	asked []float64
}

func (n *testControl) NaturalSize() (float64, float64) { return n.w, n.h }
func (n *testControl) HeightAt(w float64) float64 {
	n.asked = append(n.asked, w)
	lines := 1.0
	for lines*w < n.w {
		lines++
	}
	return lines * n.h
}

// A view of the platform takes its own size where the app gives it none,
// and follows it as it changes.
func TestNativeViewSize(t *testing.T) {
	type size struct{ w, h float32 }
	for _, tc := range []struct {
		name    string
		natural size
		around  []style.Attr // of its parent, 400 by 300
		attrs   []style.Attr
		want    Rect
	}{
		{"a button in a row", size{80, 30}, []style.Attr{style.Direction(style.Horizontal), style.Align(style.Center)}, nil, Rect{0, 135, 80, 30}},
		{"a button in a column", size{80, 30}, []style.Attr{style.Align(style.End)}, nil, Rect{320, 0, 80, 30}},
		{"a button stretched", size{80, 30}, nil, nil, Rect{0, 0, 400, 30}},
		{"a button of a width", size{80, 30}, []style.Attr{style.Align(style.Start)}, []style.Attr{style.Width(200)}, Rect{0, 0, 200, 30}},
		{"a button in padding", size{80, 30}, []style.Attr{style.Align(style.Start)}, []style.Attr{style.Padding(10)}, Rect{0, 0, 100, 50}},
		{"text that wraps", size{900, 20}, []style.Attr{style.Align(style.Start)}, nil, Rect{0, 0, 400, 60}},
		{"text of a width", size{900, 20}, []style.Attr{style.Align(style.Start)}, []style.Attr{style.Width(300)}, Rect{0, 0, 300, 60}},
		{"a slider in a column", size{0, 34}, []style.Attr{style.Align(style.Center)}, nil, Rect{0, 0, 400, 34}},
		{"a slider in a row", size{0, 34}, []style.Attr{style.Direction(style.Horizontal), style.Align(style.Center)}, []style.Attr{style.Grow(1)}, Rect{0, 133, 400, 34}},
		{"a map in a row", size{}, []style.Attr{style.Direction(style.Horizontal), style.Align(style.Center)}, []style.Attr{style.Grow(1)}, Rect{0, 0, 400, 300}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			native := &testControl{w: float64(tc.natural.w), h: float64(tc.natural.h)}
			show := NewSignal(false)
			var el Element
			tt := NewTester(func() {
				Box().Style(fill).Style(tc.around...).Children(func() {
					Show(show, func() { el = NativeView(&fakeView{h: 1}).Style(tc.attrs...) })
				})
			}, 400, 300)
			tt.h.plat.embed = func(uintptr, func()) platform.WebView { return native }
			show.Set(true)
			tt.Frame()
			if got := el.Bounds(); got != tc.want {
				t.Errorf("shows at %v, want %v", got, tc.want)
			}
		})
	}
}

// As the view's own size changes, what is around it lays out again.
func TestNativeViewResize(t *testing.T) {
	native := &testControl{w: 80, h: 30}
	show := NewSignal(false)
	var el, after Element
	tt := NewTester(func() {
		Column().Style(fill, style.Align(style.Start)).Children(func() {
			Show(show, func() { el = NativeView(&fakeView{h: 1}) })
			after = Box().Style(style.Width(10), style.Height(10))
		})
	}, 400, 300)
	tt.h.plat.embed = func(uintptr, func()) platform.WebView { return native }
	show.Set(true)
	tt.Frame()
	resize := func(w, h float64, want Rect) {
		t.Helper()
		native.w, native.h, native.asked = w, h, nil
		tt.send(platform.SurfaceEvent{Kind: platform.WebViewResize, WebView: native})
		tt.Frame()
		if got := el.Bounds(); got != want || after.Bounds().Y != want.H {
			t.Errorf("%v by %v: shows at %v, and what is after it at %v; want %v", w, h, got, after.Bounds().Y, want)
		}
	}
	resize(120, 40, Rect{0, 0, 120, 40})
	resize(900, 20, Rect{0, 0, 400, 60})
	if len(native.asked) != 1 {
		t.Errorf("asked its height at %v, want once", native.asked)
	}
	resize(0, 0, Rect{0, 0, 0, 0})
	resize(50, 20, Rect{0, 0, 50, 20})
	if p, ok := webPlacedNative(tt, native); !ok || p.Frame != (platform.RectF{W: 50, H: 20}) {
		t.Errorf("placed %+v", p)
	}
	// It is the press's all the same.
	if !pressWebView(tt, Point{5, 5}) || !el.Focused() {
		t.Error("a press on it does not focus its element")
	}
	// An event of a view the window no longer shows changes nothing.
	show.Set(false)
	tt.Frame()
	tt.send(platform.SurfaceEvent{Kind: platform.WebViewResize, WebView: native})
}

func webPlacedNative(tt *Tester, n platform.WebView) (platform.WebViewPlacement, bool) {
	for _, p := range tt.h.plat.placed {
		if p.WebView == n {
			return p, true
		}
	}
	return platform.WebViewPlacement{}, false
}
