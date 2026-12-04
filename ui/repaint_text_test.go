package ui

import (
	"bytes"
	"testing"
	"time"

	"github.com/egoist/mygo/internal/scene"
)

type tintPixels struct{}

func (tintPixels) Begin(*scene.EffectOp, scene.Rect, [4]float32) {}
func (tintPixels) Color(float32, float32, *scene.BackdropImage) [4]float32 {
	return [4]float32{1, 0, 0, 1}
}

func TestRepaintTextParts(t *testing.T) {
	for _, tc := range []struct {
		name   string
		shader bool
	}{{"text", false}, {"shader", true}} {
		t.Run(tc.name, func(t *testing.T) { testRepaintTextParts(t, tc.shader) })
	}
}

func testRepaintTextParts(t *testing.T, shader bool) {
	label := "start"
	paint := func(p *Painter, x, y float32) {
		if shader {
			fx := &scene.Effect{Name: "tint", Pixels: func() scene.EffectPixels { return tintPixels{} }}
			in := ShaderInput{}
			p.ShaderFill(fx, Rect{x, y, 160, 24}, in, func() {
				p.Text(x, y, label, 14, RGB(0, 0, 0))
			})
			return
		}
		p.Text(x, y, label, 14, RGB(0, 0, 0))
	}
	view := func(c *context) {
		coreBox(c).Fill().Background(RGB(255, 255, 255)).Children(func() {
			coreText(c, "before").Absolute().Left(4).Top(2)
			coreBox(c).Absolute().Left(4).Top(22).Size(180, 50).
				Draw(func(p *Painter, r Rect) {
					p.AnimationFrame()
					paint(p, r.X, r.Y)
				}).
				DrawOver(func(p *Painter, r Rect) {
					p.AnimationFrame()
					paint(p, r.X, r.Y+24)
				})
			coreBox(c).Absolute().Left(4).Top(76).Draw(func(p *Painter, r Rect) {
				paint(p, r.X, r.Y)
			})
		})
	}
	parts := newRepaintTester(view)
	whole := newRepaintTester(view)
	whole.rt.noParts = true
	for i, text := range []string{"12345678", "9", "", "again", "xy"} {
		builds := parts.builds
		label = text
		parts.rt.requestFrame()
		whole.rt.requestFrame()
		parts.frame(8 * time.Millisecond)
		whole.frame(8 * time.Millisecond)
		if parts.builds != builds+1 || whole.builds != builds+1 {
			t.Fatalf("frame %d did not rebuild both views", i)
		}
		builds = parts.builds
		before := parts.rt.partPaints
		parts.frame(8 * time.Millisecond)
		whole.frame(8 * time.Millisecond)
		if parts.builds != builds || whole.builds != builds {
			t.Fatalf("frame %d rebuilt while repainting", i)
		}
		if parts.rt.partPaints != before+1 || whole.rt.partPaints != 0 {
			t.Fatalf("frame %d did not repaint only the parts", i)
		}
		if len(parts.rt.scene.Glyphs) != len(whole.rt.scene.Glyphs) {
			t.Fatalf("frame %d: parts have %d glyphs, whole has %d", i, len(parts.rt.scene.Glyphs), len(whole.rt.scene.Glyphs))
		}
		if !bytes.Equal(parts.Image().Pix, whole.Image().Pix) {
			t.Fatalf("frame %d: painting parts differs from painting whole", i)
		}
	}
}
