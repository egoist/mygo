package mobile

import (
	"testing"

	"github.com/egoist/mygo/internal/mobile/wire"
	"github.com/egoist/mygo/internal/platform"
)

// The host tells the size a native module's view takes by itself as it
// makes it and as it changes, and is asked only its height at a width.
func TestViewSizes(t *testing.T) {
	b, h := startBackend(t)
	w, wh := surfaceWindow(t, b, h)
	var asked []float64 // on the UI thread, which the main thread waits for
	h.answer = func(op uint64, r *wire.Reader) []byte {
		var a wire.Writer
		switch op {
		case wire.CallCreateWindow:
			a.String("")
			a.Int(0)
			a.Float(120)
			a.Float(20)
		case wire.CallMeasureView:
			_ = r.Int()
			width := r.Float()
			asked = append(asked, width)
			a.Float(20 * 120 / width)
		default:
			return nil
		}
		return a.Buf
	}
	var v platform.SizedWebView
	onMain(b, func() {
		e, err := w.s.EmbedView(1)
		if err != nil {
			t.Error(err)
			return
		}
		v = e.(platform.SizedWebView)
		if w, h := v.NaturalSize(); w != 120 || h != 20 {
			t.Errorf("the view made is %gx%g by itself, want 120x20", w, h)
		}
		if len(asked) != 0 {
			t.Errorf("asked the host its size at %v", asked)
		}
		if got := v.HeightAt(60); got != 40 || len(asked) != 1 || asked[0] != 60 {
			t.Errorf("60 wide it is %g high, asked at %v; want 40, at 60", got, asked)
		}
	})
	if v == nil {
		return
	}
	resized := func(id int) {
		h.onUI(func() {
			deliver(encodeEvent(func(wr *wire.Writer) {
				wr.Uvarint(wire.EventViewResized)
				wr.Int(id)
				wr.Float(0)
				wr.Float(31)
			}), false)
		})
		settle(h)
	}
	resized(v.(*window).id)
	onMain(b, func() {
		if w, h := v.NaturalSize(); w != 0 || h != 31 {
			t.Errorf("the view changed is %gx%g by itself, want 0x31", w, h)
		}
	})
	if n := wh.kinds(platform.WebViewResize); n != 1 {
		t.Errorf("the content heard of %d changes, want 1", n)
	}
	// What the host told of a view as it closed comes after.
	onMain(b, v.Close)
	resized(v.(*window).id)
	if n := wh.kinds(platform.WebViewResize); n != 1 {
		t.Errorf("the content heard of a view closed")
	}
}
