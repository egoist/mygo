//go:build darwin && !ios

package metal

import (
	"testing"

	"github.com/egoist/mygo/internal/scene"
)

// splitScene is a frame with a menu over a row, over half of a view that
// shows between them. Each i has something of its own.
func splitScene(i int, split bool) *scene.Scene {
	s := &scene.Scene{}
	s.Reset(64, 32, scene.Color{})
	fill := func(x, y, w, h float32, c scene.Color) {
		s.Ops = append(s.Ops, scene.Op{Kind: scene.OpFill, Rect: scene.Rect{X: x, Y: y, W: w, H: h}, Color: c})
	}
	fill(0, 0, 64, 32, scene.Color{B: 255, A: 255})
	fill(float32(i%50), 0, 4, 4, scene.Color{R: 255, G: 255, A: 255})
	fill(8, 8, 16, 16, scene.Color{R: 255, A: 255})
	s.Above = append(s.Above, scene.Rect{X: 8, Y: 8, W: 32, H: 16})
	if split {
		s.Split = len(s.Ops)
	}
	fill(20, 4, 40, 10, scene.Color{G: 255, A: 255})
	fill(20, 20, 40, 10, scene.Color{G: 255, A: 128})
	return s
}

// TestSplitDraws draws a frame's two parts, which show one over the other
// what the whole frame shows, and nothing of the first in the second.
func TestSplitDraws(t *testing.T) {
	r, cleanup := newLayerRenderer(t)
	defer cleanup()
	whole, err := r.renderOffscreen(splitScene(0, false))
	if err != nil {
		t.Fatal(err)
	}
	under, over := (&upper{}).split(splitScene(0, true))
	a, err := r.renderOffscreen(under)
	if err != nil {
		t.Fatal(err)
	}
	b, err := r.renderOffscreen(over)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(whole); i += 4 {
		x, y := i/4%64, i/4/64
		if x < 20 && b[i+3] != 0 {
			t.Fatalf("the part over the views draws at %d,%d, where it has nothing", x, y)
		}
		for c := range 4 {
			got := int(b[i+c]) + int(a[i+c])*(255-int(b[i+3]))/255
			if d := got - int(whole[i+c]); d < -2 || d > 2 {
				t.Fatalf("at %d,%d the parts show %v over %v, want %v", x, y, b[i:i+4], a[i:i+4], whole[i:i+4])
			}
		}
	}
}

// TestSplitLayer shows the part of a frame over the views in a layer over
// theirs, with the transaction, and hides it with the first frame that has
// none.
func TestSplitLayer(t *testing.T) {
	r, cleanup := newLayerRenderer(t)
	defer cleanup()
	if r.CanSplit() {
		t.Fatal("a renderer whose layer is in none can split frames")
	}
	up := r.up.(*upper)
	n := 0
	draw := func(split bool) {
		t.Helper()
		n++
		r.pre.wait()
		if err := r.Render(splitScene(n, split)); err != nil {
			t.Fatal(err)
		}
		r.pre.wait()
	}
	draw(true)
	if up.layer != 0 {
		t.Error("it made a layer with nowhere to put it")
	}
	var parent id
	pool(func() {
		parent = send(class("CALayer"), "new")
		send(parent, "addSublayer:", r.superlayer)
	})
	defer pool(func() { release(&parent) })
	draw(true)
	draw(false)
	draw(false)
	if r.synced {
		t.Error("frames with no view to move present with the transaction")
	}
	hidden := func() bool { return byte(send(up.layer, "isHidden")) != 0 }
	draw(true)
	if up.layer == 0 || send(up.layer, "superlayer") != parent || hidden() || !r.synced {
		t.Fatalf("the upper layer is not in the window's, showing, with the transaction: synced %v", r.synced)
	}
	if up.w != 64 || up.h != 32 {
		t.Errorf("its frames are %dx%d", up.w, up.h)
	}
	draw(true)
	draw(false)
	if !hidden() || up.shown {
		t.Error("the upper layer still shows once the frame has nothing for it")
	}
	draw(true)
	if hidden() {
		t.Error("the upper layer does not show again")
	}
	r.trim()
	if up.layer == 0 || hidden() {
		t.Error("an idle window lost what its upper layer shows")
	}
	draw(false)
	r.trim()
	if up.layer != 0 || int(send(send(parent, "sublayers"), "count")) != 1 {
		t.Error("an idle window keeps the upper layer, which shows nothing")
	}
}

// TestSplitHandoff hands both parts of a frame over in one step, for a
// platform whose views move on another thread.
func TestSplitHandoff(t *testing.T) {
	r, cleanup := newLayerRenderer(t)
	defer cleanup()
	var parent id
	pool(func() {
		parent = send(class("CALayer"), "new")
		send(parent, "addSublayer:", r.superlayer)
	})
	defer pool(func() { release(&parent) })
	var steps []func()
	r.CanSplit()
	up := r.up.(*upper)
	r.SetHandoff(func(present func()) { steps = append(steps, present) })
	for i, on := range []bool{true, true, false} {
		if err := r.Render(splitScene(i, on)); err != nil {
			t.Fatal(err)
		}
		if len(steps) != 1 {
			t.Fatalf("frame %d was handed over in %d steps, want 1", i, len(steps))
		}
		was := i > 0
		if in := byte(send(up.layer, "isHidden")) == 0; in != was {
			t.Errorf("frame %d changed the upper layer before its step", i)
		}
		steps[0]()
		steps = nil
		if in := byte(send(up.layer, "isHidden")) == 0; in != on {
			t.Errorf("frame %d: the upper layer shows %v, want %v", i, in, on)
		}
	}
	r.SetHandoff(func(present func()) { present() })
}
