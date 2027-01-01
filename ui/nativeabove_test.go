package ui

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/scene"
	"github.com/egoist/mygo/style"
)

// A view above the window's surface leaves no hole in the frames, which
// tell where it is, and shows through one while a popover or a dialog is
// over it: in the frame that shows it, and no other.
func TestNativeViewAbove(t *testing.T) {
	native, under := &testControl{w: 80, h: 30}, newTestWebView()
	show, far, near, modal := NewSignal(false), NewSignal(false), NewSignal(false), NewSignal(false)
	faded := NewSignal(float32(1))
	tt := NewTester(func() {
		ScrollView().Style(style.Width(300), style.Height(200)).Children(func() {
			spacer := Box().Style(style.Width(80), style.Height(40), style.NoShrink(true))
			Popover(spacer, near, func(Element) { Text("Near").Style(style.Padding(20)) })
			Show(show, func() {
				NativeViewAbove(&fakeView{h: 1}).Style(style.AlignSelf(style.Start), style.NoShrink(true), style.Opacity(faded.Get))
			})
			WebView(under).Style(style.Height(300), style.NoShrink(true)).Children(func() {
				Button("Drawn")
			})
		})
		b := Box().Style(style.Position(style.Absolute), style.Left(200), style.Top(260), style.Width(20), style.Height(20))
		Popover(b, far, func(Element) { Text("Far") })
		Dialog(modal, func(Element) { Text("Dialog") })
	}, 300, 400)
	tt.h.plat.embed = func(uintptr, func()) platform.WebView { return native }
	tt.h.plat.above = true
	show.Set(true)
	tt.Frame()
	holes := func() (n int) {
		for _, op := range tt.e.prev.Ops {
			if op.Kind == scene.OpHole {
				n++
			}
		}
		return n
	}
	// above checks where the view shows, above the surface or through it,
	// with the frame that shows it so.
	above := func(when string, want bool, y float64) {
		t.Helper()
		p, ok := webPlacedNative(tt, native)
		if !ok || p.Above != want || p.Frame != (platform.RectF{Y: y, W: 80, H: 30}) {
			t.Errorf("%s: placed %+v, %v; want above %v, at %v", when, p, ok, want, y)
		}
		h, note := 2, 0
		if want {
			h, note = 1, 2
		}
		if got := holes(); got != h || len(tt.e.prev.Above) != note {
			t.Errorf("%s: %d holes, and noted above at %v; want %d holes, %d noted", when, got, tt.e.prev.Above, h, note)
		}
		placed := tt.h.plat.placed
		if last := placed[len(placed)-1].WebView == platform.WebView(native); last != want {
			t.Errorf("%s: placed last %v", when, last)
		}
	}
	above("at first", true, 40)
	p, _ := webPlacedNative(tt, native)
	if want := (platform.RectF{W: 144, H: 134}); p.Clip != want || p.At(100, 50) || !p.At(70, 50) {
		t.Errorf("cut to %+v, want %+v, what the scroll view shows of it and around it", p.Clip, want)
	}
	was := slices.Clone(tt.e.prev.Above)
	tt.Scroll(Point{250, 50}, 0, 30)
	above("scrolled", true, 10)
	if slices.Equal(was, tt.e.prev.Above) {
		t.Error("the frame that scrolled it does not tell it moved")
	}
	faded.Set(0.5)
	tt.Frame()
	if p, _ := webPlacedNative(tt, native); p.Opacity != 0.5 {
		t.Errorf("its opacity is %v, want 0.5", p.Opacity)
	}
	faded.Set(1)
	for _, c := range []struct {
		name  string
		open  *Signal[bool]
		above bool
	}{{"a popover away from it", far, true}, {"a popover over it", near, false}, {"a dialog", modal, false}} {
		c.open.Set(true)
		tt.Frame()
		above(c.name, c.above, 10)
		tt.Advance(time.Second)
		above(c.name+", open", c.above, 10)
		c.open.Set(false)
		tt.Advance(time.Second)
		above(c.name+", closed", true, 10)
	}
}

// Where the platform shows no view above its surface, the view shows
// through it.
func TestNativeViewAboveUnsupported(t *testing.T) {
	native := &testControl{w: 80, h: 30}
	show := NewSignal(false)
	tt := NewTester(func() {
		Show(show, func() { NativeViewAbove(&fakeView{h: 1}) })
	}, 300, 200)
	tt.h.plat.embed = func(uintptr, func()) platform.WebView { return native }
	show.Set(true)
	tt.Frame()
	p, ok := webPlacedNative(tt, native)
	hole := slices.ContainsFunc(tt.e.prev.Ops, func(op scene.Op) bool { return op.Kind == scene.OpHole })
	if !ok || p.Above || !hole {
		t.Errorf("placed %+v, %v, with a hole %v: want it through the surface", p, ok, hole)
	}
}

// Where the renderer shows part of a frame over the views above it, what
// is over one shows there and the view stays as it is; only the views of
// the layers under the topmost with one show through the frame, where that
// layer covers them.
func TestNativeViewAboveSplit(t *testing.T) {
	below, inside := &testControl{w: 80, h: 30}, &testControl{w: 60, h: 20}
	show, menu, dialog, nested := NewSignal(false), NewSignal(false), NewSignal(false), NewSignal(false)
	tt := NewTester(func() {
		spacer := Box().Style(style.Width(80), style.Height(40), style.NoShrink(true))
		Popover(spacer, menu, func(Element) { Text("Menu").Style(style.Padding(20)) })
		Show(show, func() { NativeViewAbove(&fakeView{h: 1}).Style(style.AlignSelf(style.Start)) })
		Dialog(dialog, func(Element) {
			NativeViewAbove(&fakeView{h: 2}).Style(style.AlignSelf(style.Start))
			b := Box().Style(style.Width(60), style.Height(10))
			Popover(b, nested, func(Element) { Text("Nested").Style(style.Padding(20)) }, Placement{Side: SideTop})
		})
	}, 300, 400)
	tt.h.plat.embed = func(h uintptr, _ func()) platform.WebView {
		if h == 1 {
			return below
		}
		return inside
	}
	tt.h.plat.above, tt.h.plat.splits = true, true
	show.Set(true)
	tt.Frame()
	check := func(when string, native *testControl, above, split bool) {
		t.Helper()
		if p, ok := webPlacedNative(tt, native); !ok || p.Above != above {
			t.Errorf("%s: placed %+v, %v, want above %v", when, p, ok, above)
		}
		if s := tt.e.prev; (s.Split > 0) != split || s.Split >= len(s.Ops) {
			t.Errorf("%s: the frame splits at %d of %d, want it to: %v", when, s.Split, len(s.Ops), split)
		}
	}
	check("alone", below, true, false)
	menu.Set(true)
	tt.Frame()
	check("under a menu", below, true, true)
	menu.Set(false)
	tt.Advance(time.Second)
	check("the menu closed", below, true, false)
	dialog.Set(true)
	tt.Advance(time.Second)
	check("under a dialog with a view", below, false, false)
	check("in the dialog", inside, true, false)
	nested.Set(true)
	tt.Advance(time.Second)
	check("under a dialog with a menu", below, false, true)
	check("under the menu of the dialog", inside, true, true)
	dialog.Set(false)
	tt.Advance(time.Second)
	check("the dialog closed", below, true, false)
}

// A view in an element disabled takes no pointer, and takes it again once
// enabled, though nothing moved.
func TestNativeViewDisabled(t *testing.T) {
	native := &testControl{w: 80, h: 30}
	show, off := NewSignal(false), NewSignal(false)
	tt := NewTester(func() {
		Column().Children(func() {
			Show(show, func() { NativeViewAbove(&fakeView{h: 1}).Style(style.AlignSelf(style.Start)) })
		}).Disabled(off).DimDisabled(false)
	}, 300, 200)
	tt.h.plat.embed = func(uintptr, func()) platform.WebView { return native }
	for _, above := range []bool{true, false} {
		show.Set(false)
		tt.Frame()
		tt.h.plat.above = above
		show.Set(true)
		tt.Frame()
		for _, disabled := range []bool{false, true, false} {
			off.Set(disabled)
			tt.Frame()
			if p, ok := webPlacedNative(tt, native); !ok || p.Above != above || p.At(40, 15) == disabled {
				t.Errorf("above %v, disabled %v: placed %+v, %v, takes the pointer %v", above, disabled, p, ok, p.At(40, 15))
			}
		}
	}
}

// Where the views are all above the surface or all under it, as Android's,
// one that shows through the frame has the others show through it too, while
// it is in sight: what is over another view, or a web view.
func TestNativeViewAboveOnePlane(t *testing.T) {
	first, second, page := &testControl{w: 80, h: 30}, &testControl{w: 60, h: 20}, newTestWebView()
	show, menu := NewSignal(false), NewSignal(false)
	tt := NewTester(func() {
		ScrollView().Style(style.Width(300), style.Height(200)).Children(func() {
			spacer := Box().Style(style.Width(80), style.Height(40), style.NoShrink(true))
			Popover(spacer, menu, func(Element) { Text("Menu").Style(style.Padding(20)) })
			Show(show, func() {
				NativeViewAbove(&fakeView{h: 1}).Style(style.AlignSelf(style.Start), style.NoShrink(true))
				Box().Style(style.Height(80), style.NoShrink(true))
				NativeViewAbove(&fakeView{h: 2}).Style(style.AlignSelf(style.Start), style.NoShrink(true))
			})
			Box().Style(style.Height(100), style.NoShrink(true))
			WebView(page).Style(style.Height(100), style.NoShrink(true))
		})
	}, 300, 400)
	tt.h.plat.embed = func(h uintptr, _ func()) platform.WebView {
		if h == 1 {
			return first
		}
		return second
	}
	tt.h.plat.above, tt.h.plat.onePlane = true, true
	show.Set(true)
	tt.Frame()
	check := func(when string, want bool) {
		t.Helper()
		for i, v := range []*testControl{first, second} {
			if p, ok := webPlacedNative(tt, v); !ok || p.Above != want {
				t.Errorf("%s: view %d placed %+v, %v; want above %v", when, i+1, p, ok, want)
			}
		}
		holes := 0
		for _, op := range tt.e.prev.Ops {
			if op.Kind == scene.OpHole {
				holes++
			}
		}
		if want && holes > 1 || !want && holes < 2 { // the page's is drawn out of sight too
			t.Errorf("%s: %d holes", when, holes)
		}
	}
	// frames runs n frames and tells how each differs from the one before:
	// where the first view is, backed or not, and what the frame does.
	frames := func(n int) (out []string) {
		for range n {
			tt.Frame()
			p, _ := webPlacedNative(tt, first)
			at := "under"
			if p.Above {
				at = "above"
			}
			if p.Backed {
				at += ", backed"
			}
			if slices.ContainsFunc(tt.e.prev.Ops, func(op scene.Op) bool { return op.Kind == scene.OpHole && op.Rect.Y < 100 }) {
				at += ", holes"
			}
			if tt.h.last != tt.e.prev {
				at += ", held"
			}
			if len(out) == 0 || out[len(out)-1] != at {
				out = append(out, at)
			}
		}
		return out
	}
	check("at first, the page out of sight", true)
	// No frame with its hole shows before the window backs the view, nor one
	// without while the surface is over it.
	menu.Set(true)
	if got, want := frames(5), []string{"above, backed, held", "under, backed, holes"}; !slices.Equal(got, want) {
		t.Errorf("a menu opened in frames %q, want %q", got, want)
	}
	check("a menu over the first", false)
	tt.Advance(time.Second)
	menu.Set(false)
	got := frames(60)
	if len(got) > 0 && got[0] == "under, backed, holes" {
		got = got[1:] // the menu going
	}
	if want := []string{"above, backed, holes", "above, backed", "above"}; !slices.Equal(got, want) {
		t.Errorf("the menu closed in frames %q, want %q", got, want)
	}
	check("the menu closed", true)
	tt.Scroll(Point{250, 50}, 0, 100)
	tt.Advance(time.Second)
	if p, ok := webPlacedNative(tt, second); !ok || p.Above {
		t.Errorf("the page in sight: placed %+v, %v; want it through the surface", p, ok)
	}
	tt.Scroll(Point{250, 50}, 0, -100)
	tt.Advance(time.Second)
	check("the page out of sight again", true)
}
