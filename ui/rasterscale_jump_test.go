package ui

import (
	"math"
	"testing"
	"time"
)

// TestScaledTextMovesEvenly: text whose scale comes to rest keeps moving
// toward its resting pixels over a few frames, rather than jumping when
// its baseline changes from the moving raster grid to the frame's (#2752).
func TestScaledTextMovesEvenly(t *testing.T) {
	for _, c := range []struct {
		name      string
		from, to  float32
		size, top float32
	}{
		{"pressed, 1 to 0.95", 1, 0.95, 24, 39.4},
		{"pop, 1.1 to 1", 1.1, 1, 24, 39.4},
	} {
		t.Run(c.name, func(t *testing.T) {
			scale := c.from
			view := func(ctx *context) {
				coreBox(ctx).Fill().Background(RGB(255, 255, 255)).Draw(func(p *Painter, r Rect) {
					p.Transform(Scaling(scale, scale), 50, 50, func() {
						p.Text(40, c.top, "11", c.size, RGB(0, 0, 0))
					})
				})
			}
			tt := newScaleTester(view, 200, 200, 2)
			last := math.NaN()
			maxStep, stepAt := float64(0), -1
			previousScale := scale
			for i := range 24 {
				k := min(max(float32(i-2)/18, 0), 1)
				scale = c.from + (c.to-c.from)*k
				if scale != previousScale {
					tt.rt.requestFrame()
					previousScale = scale
				}
				tt.frame(8 * time.Millisecond)
				img := tt.Image()
				var sum, at float64
				for y := range 200 {
					for x := range 200 {
						ink := float64(255 - img.RGBAAt(x, y).R)
						sum, at = sum+ink, at+ink*float64(y)
					}
				}
				y := at / sum
				if step := math.Abs(y - last); step > maxStep {
					maxStep, stepAt = step, i
				}
				last = y
			}
			if maxStep > 0.25 {
				t.Errorf("frame %d moved %.2f px, want at most 0.25", stepAt, maxStep)
			}
			for i := range 8 {
				if !tt.frame(8 * time.Millisecond) {
					break
				}
				if i == 7 {
					t.Fatal("the text does not settle")
				}
			}
			scale = c.to
			still := newScaleTester(view, 200, 200, 2)
			if d := sameImage(tt.Image(), still.Image()); d != "" {
				t.Errorf("after settling, the text differs from the same scale built at rest: %s", d)
			}
		})
	}
}
