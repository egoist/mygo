//go:build darwin && !ios

package metal

import (
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/internal/scene"
)

// TestHandoff renders frames with a hole for a platform whose views move on
// another thread (SetHandoff): only a frame whose hole moved is handed over,
// and the frame after it waits until it is presented.
func TestHandoff(t *testing.T) {
	r, cleanup := newLayerRenderer(t)
	defer cleanup()
	gate := make(chan struct{})
	var handed int
	var presented atomic.Int32
	r.SetHandoff(func(present func()) {
		handed++
		go func() {
			<-gate
			presented.Add(1)
			present()
		}()
	})
	frame := func(i int, holeX float32) {
		t.Helper()
		s := &scene.Scene{}
		s.Reset(64, 32, scene.Color{A: 255})
		s.Ops = append(s.Ops,
			scene.Op{Kind: scene.OpFill, Rect: scene.Rect{X: float32(i), W: 8, H: 8}, Color: scene.Color{R: 255, A: 255}},
			scene.Op{Kind: scene.OpHole, Rect: scene.Rect{X: holeX, Y: 8, W: 20, H: 16}})
		r.pre.wait()
		if err := r.Render(s); err != nil {
			t.Fatal(err)
		}
	}
	for i, step := range []struct {
		name   string
		x      float32
		handed int
	}{
		{"the hole appears", 8, 1},
		{"it moves", 9, 2},
		{"it stays", 9, 2},
		{"it moves again", 10, 3},
		{"it stays again", 10, 3},
	} {
		if r.handed != nil {
			select {
			case <-r.handed:
				t.Fatalf("%s: the last frame was presented before its views moved", step.name)
			default:
			}
			go func() { gate <- struct{}{} }()
		}
		before := int32(handed)
		frame(i, step.x)
		if got := presented.Load(); got != before {
			t.Errorf("%s: drawn with %d of the %d frames handed over presented", step.name, got, before)
		}
		if handed != step.handed {
			t.Errorf("%s: %d frames handed over, want %d", step.name, handed, step.handed)
		}
	}
	// Releasing waits for the frame handed over, whose drawable is the
	// layer's.
	frame(9, 20)
	go func() { gate <- struct{}{} }()
	r.waitHanded()
	if got := presented.Load(); int(got) != handed {
		t.Errorf("%d of %d frames presented", got, handed)
	}
}
