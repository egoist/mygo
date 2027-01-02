package ui

import (
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/internal/scene"
	"github.com/egoist/mygo/style"
)

// The layers of two pages that slide are as large as the window: they move on
// whole pixels, which renderers copy, where between them each frame would
// resample both. The pages still move in every frame that a pixel fits in.
func TestRouterSlideMovesLayersOnWholePixels(t *testing.T) {
	r := NewRouter("/home")
	r.Transition, r.Animation = PageSlide, &Animation{Duration: 400 * time.Millisecond}
	tt := NewTester(func() {
		r.View(func(rt *Route) {
			Column().Style(style.Grow(1), style.Padding(7)).Children(func() { Text(rt.Path()) })
		})
	}, 391, 800)
	defer tt.Close()
	tt.Advance(time.Second)
	r.Push("/home/detail")
	last, moved := float32(math.Inf(1)), 0
	for i := range 12 {
		tt.Advance(16 * time.Millisecond)
		n := 0
		for _, op := range tt.scene().Ops {
			if op.Kind != scene.OpImage {
				continue
			}
			n++
			if op.Transform.Set || op.Rect.X != float32(math.Trunc(float64(op.Rect.X))) {
				t.Fatalf("frame %d: a layer at %v under %v", i, op.Rect, op.Transform)
			}
			if n == 2 && op.Rect.X != last {
				last = op.Rect.X
				moved++
			}
		}
		if n != 2 {
			t.Fatalf("frame %d shows %d layers, want 2", i, n)
		}
	}
	if moved < 10 {
		t.Errorf("the page moved in %d of 12 frames", moved)
	}
}
