package gpu

import (
	"math"
	"testing"

	"github.com/egoist/mygo/internal/scene"
)

// A clip faded along a line is a strip, asked for each frame, whether its
// mask is drawn again or not.
func TestGradientClipAllocatesNothing(t *testing.T) {
	var b Builder
	defer b.Release()
	area := scene.Rect{X: 10, Y: 10, W: 80, H: 60}
	s := &scene.Scene{Width: 100, Height: 80, Ops: []scene.Op{
		{Kind: scene.OpPushClip, Rect: area, Paint: scene.PaintLinear, Gradient: [4]float32{0, 10, 0, 70},
			Color: scene.Color{A: 255}, Color2: scene.Color{}},
		{Kind: scene.OpFill, Rect: area, Color: scene.Color{R: 255, A: 255}},
		{Kind: scene.OpPopClip},
	}}
	var strip uint64 // the version of the strip's mask
	tex := func(img *scene.Image) uintptr {
		if img.W == 1 {
			strip = img.Version()
		}
		return 1
	}
	for _, moves := range []bool{false, true} {
		b.Build(s, tex)
		first := strip
		// The fewest of several: a pool may drop what it is given.
		least := math.Inf(1)
		for range 50 {
			least = min(least, testing.AllocsPerRun(1, func() {
				if moves {
					s.Ops[0].Gradient[3] = 130 - s.Ops[0].Gradient[3] // 70 or 60
				}
				b.Build(s, tex)
			}))
		}
		if least != 0 {
			t.Errorf("moving %v: %v allocations a frame, want 0", moves, least)
		}
		if strip == 0 || (strip != first) != moves {
			t.Errorf("moving %v: the strip's mask went from version %d to %d", moves, first, strip)
		}
	}
}
