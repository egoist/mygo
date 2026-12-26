package ui

import (
	"image/color"
	"testing"

	"github.com/egoist/mygo/style"
)

// RenderDrawTransparent leaves out the window's background, which
// RenderDraw keeps: its pixels are transparent where draw drew nothing,
// translucent colors are multiplied by their alpha, and its bitmap shows
// over a color what a canvas does.
func TestRenderDrawTransparent(t *testing.T) {
	draw := func(p *Painter, _ Rect) {
		p.Fill(Rect{X: 10, Y: 10, W: 20, H: 20}, style.RGB(230, 40, 20), 0)
		p.Fill(Rect{X: 40, Y: 10, W: 20, H: 20}, style.RGBA(200, 100, 0, 0.5), 0)
		var disc Path
		disc.Circle(90, 40, 25)
		p.FillPath(&disc, style.RGBA(20, 60, 230, 0.7))
		p.FillRadialGradient(Rect{X: 10, Y: 40, W: 50, H: 50}, RadialGradient{Stops: []GradientStop{{style.RGBA(255, 200, 90, 0.6), 0}, {style.RGBA(255, 200, 90, 0), 0.7}}}, 25)
		p.Text(p.ShapeText("clear", style.FontSize(14), 0), 70, 80, style.RGB(0, 0, 0))
	}
	img := RenderDrawTransparent(120, 100, 1, draw)
	for _, at := range []struct {
		x, y int
		want color.RGBA
	}{{2, 2, color.RGBA{}}, {118, 2, color.RGBA{}}, {20, 20, color.RGBA{230, 40, 20, 255}}, {50, 20, color.RGBA{100, 50, 0, 128}}} {
		got := img.RGBAAt(at.x, at.y)
		for _, d := range []int{int(got.R) - int(at.want.R), int(got.G) - int(at.want.G), int(got.B) - int(at.want.B), int(got.A) - int(at.want.A)} {
			if d < -1 || d > 1 {
				t.Errorf("(%d, %d) is %v, want %v", at.x, at.y, got, at.want)
				break
			}
		}
	}
	if c := RenderDraw(120, 100, 1, draw).RGBAAt(2, 2); c.A != 255 {
		t.Errorf("RenderDraw has no background: %v", c)
	}
	if b := RenderDrawTransparent(0, 5, 1, draw).Bounds(); !b.Empty() {
		t.Errorf("an empty picture is %v", b)
	}

	bitmap, canvas := NewBitmap(img), NewCanvas(120, 100)
	over := func(kept bool) []byte {
		tt, _ := drawing(120, 100, func(p *Painter, r Rect) {
			p.Fill(r, style.RGB(40, 160, 90), 0)
			if kept {
				p.ImageRegion(bitmap, r, r, ImageOptions{})
				return
			}
			canvas.Draw(p, func(cp *Painter) { draw(cp, r) })
			p.ImageRegion(canvas.Bitmap(), r, r, ImageOptions{})
		})
		return tt.Image().Pix
	}
	want := over(false)
	for i, v := range over(true) {
		if d := int(v) - int(want[i]); d < -2 || d > 2 {
			t.Fatalf("at (%d, %d) it shows %d over a color, a canvas %d", i/4%120, i/4/120, v, want[i])
		}
	}
}
