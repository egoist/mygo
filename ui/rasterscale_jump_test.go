package ui

import (
	"math"
	"testing"
	"time"
)

// TestScaledTextMovesEvenly checks both the baseline's interpolation and the
// repaint-only frames that bring scaled text to its final resting image.
func TestScaledTextMovesEvenly(t *testing.T) {
	for _, c := range []struct {
		name     string
		from, to float32
	}{
		{"pressed, 1 to 0.95", 1, 0.95},
		{"pop, 1.1 to 1", 1.1, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			scale := c.from
			view := func(ctx *context) {
				coreBox(ctx).Fill().Background(RGB(255, 255, 255)).Draw(func(p *Painter, r Rect) {
					p.Transform(Scaling(scale, scale), 50, 50, func() {
						p.Text(40, 39.4, "11", 24, RGB(0, 0, 0))
					})
				})
			}
			tt := newScaleTester(view, 200, 200, 2)
			for i := 1; i <= 18; i++ {
				scale = c.from + (c.to-c.from)*float32(i)/18
				tt.rt.requestFrame()
				tt.frame(8 * time.Millisecond)
			}
			partsBefore := tt.rt.partPaints
			for i := range 8 {
				if !tt.frame(8 * time.Millisecond) {
					break
				}
				if i == 7 {
					t.Fatal("the text does not settle")
				}
			}
			if tt.rt.partPaints == partsBefore {
				t.Error("settling did not repaint the drawing")
			}
			still := newScaleTester(view, 200, 200, 2)
			if d := sameImage(tt.Image(), still.Image()); d != "" {
				t.Errorf("after settling, the text differs from the same scale built at rest: %s", d)
			}

			// Check baseline positions rather than ink centroids: changing the
			// raster bucket can change glyph bitmaps independently of baseline
			// placement, and those bitmaps differ across system font stacks.
			sys := tt.h.text
			gs := glyphSpace{scale: 2 * c.to, q: c.to, frameScale: c.to, frameY: 0.37, moveQ: scaleBucket(c.to)}
			var start, end float32
			for _, y := range []float32{20.1, 20.3, 20.6, 20.9} {
				gs.settle = 0
				row, shift := gs.baseline(sys, y)
				start = gs.frameY + (row+shift)*gs.frameScale/gs.q
				gs.settle = 1
				row, shift = gs.baseline(sys, y)
				end = gs.frameY + (row+shift)*gs.frameScale/gs.q
				if math.Abs(float64(end-start)) < 0.01 {
					continue
				}
				for step := 1; step < 4; step++ {
					gs.settle = float32(step) / 4
					row, shift = gs.baseline(sys, y)
					got := gs.frameY + (row+shift)*gs.frameScale/gs.q
					want := start + (end-start)*gs.settle
					if math.Abs(float64(got-want)) > 0.0001 {
						t.Errorf("step %d baseline = %v, want %v", step, got, want)
					}
				}
				return
			}
			t.Fatal("test did not find distinct moving and resting baselines")
		})
	}
}
