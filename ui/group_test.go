package ui

import (
	"image"
	"testing"

	"github.com/egoist/mygo/internal/scene"
	"github.com/egoist/mygo/style"
)

// nearPixel checks that the pixel of img at x, y is c, within a unit or
// two of rounding.
func nearPixel(t *testing.T, img *image.RGBA, x, y int, c [3]int) {
	t.Helper()
	p := img.RGBAAt(x, y)
	got := [3]int{int(p.R), int(p.G), int(p.B)}
	for i := range got {
		if d := got[i] - c[i]; d < -2 || d > 2 {
			t.Fatalf("pixel at %d, %d is %v, want %v", x, y, got, c)
		}
	}
}

// layered reports whether the frame's scene draws a layer.
func layered(tt *Tester) bool {
	for _, op := range tt.scene().Ops {
		if op.Kind == scene.OpImage && op.Image != nil && op.Image.Scene != nil {
			return true
		}
	}
	return false
}

// TestOpacityGroup checks that two boxes overlapping inside a box at half
// opacity show as one, as CSS's group opacity has them, where they
// overlap as where they do not.
func TestOpacityGroup(t *testing.T) {
	red := style.RGB(255, 0, 0)
	tt := NewTester(func() {
		Box().Style(Style{Width: style.Fill, Height: style.Fill, Background: style.RGB(255, 255, 255)}).Children(func() {
			Box().Style(Style{Position: style.Absolute, Left: 20, Top: 20, Width: 60, Height: 40, Opacity: style.Frac(0.5)}).Children(func() {
				Box().Style(Style{Position: style.Absolute, Left: style.Px(0), Top: style.Px(0), Width: 40, Height: 40, Background: red})
				Box().Style(Style{Position: style.Absolute, Left: 20, Top: style.Px(0), Width: 40, Height: 40, Background: red})
			})
		})
	}, 100, 80)
	img := tt.Image()
	nearPixel(t, img, 50, 40, [3]int{255, 127, 127}) // where they overlap
	nearPixel(t, img, 25, 40, [3]int{255, 127, 127})
	nearPixel(t, img, 75, 40, [3]int{255, 127, 127})
	nearPixel(t, img, 90, 70, [3]int{255, 255, 255})
	if !layered(tt) {
		t.Fatal("overlapping boxes painted flat")
	}
}

// TestOpacityGroupFlat checks that what fades without overlapping paints
// flat, each thing faded on its own, as it shows the same: after the
// first frame, which tells, no layer; and that it paints into its layer
// at once as it comes to overlap, and flat again as it stops.
func TestOpacityGroupFlat(t *testing.T) {
	red := style.RGB(255, 0, 0)
	x := NewSignal[float32](50)
	tt := NewTester(func() {
		Box().Style(Style{Width: 100, Height: 80, Opacity: style.Frac(0.5)}).Children(func() {
			Box().Style(Style{Position: style.Absolute, Left: style.Px(0), Top: style.Px(0), Width: 40, Height: 40, Background: red})
			Box().Style(func() Style {
				return Style{Position: style.Absolute, Left: style.Px(x.Get()), Top: style.Px(0), Width: 40, Height: 40, Background: red}
			})
		})
	}, 100, 80)
	nearPixel(t, tt.Image(), 25, 20, [3]int{255, 127, 127})
	tt.Frame()
	if layered(tt) {
		t.Fatal("boxes side by side painted into a layer")
	}
	nearPixel(t, tt.Image(), 25, 20, [3]int{255, 127, 127})
	if tt.FrameRequested() {
		t.Fatal("a group painting flat kept asking for frames")
	}
	// Moved over the other, the box overlaps it: painted flat first, as
	// the frame before was, the group is painted again into its layer.
	x.Set(20)
	tt.Frame()
	if !layered(tt) {
		t.Fatal("overlapping boxes painted flat")
	}
	nearPixel(t, tt.Image(), 25, 20, [3]int{255, 127, 127})
	x.Set(50)
	tt.Frame()
	tt.Frame()
	if layered(tt) {
		t.Fatal("boxes apart again stayed in a layer")
	}
	nearPixel(t, tt.Image(), 25, 20, [3]int{255, 127, 127})
	nearPixel(t, tt.Image(), 70, 20, [3]int{255, 127, 127})
}

// TestOpacityGroupOpaque checks that an element at full opacity, or one
// without children, paints no layer.
func TestOpacityGroupOpaque(t *testing.T) {
	red, blue := style.RGB(255, 0, 0), style.RGB(0, 0, 255)
	tt := NewTester(func() {
		Column().Children(func() {
			Box().Style(Style{Width: 40, Height: 40, Background: red, BorderWidth: 4, BorderColor: blue, Opacity: style.Frac(0.5)})
			Column().Style(Style{Background: red, Opacity: style.Frac(1)}).Children(func() {
				Box().Style(Style{Width: 40, Height: 40, Background: blue})
			})
		})
	}, 100, 100)
	tt.Frame()
	if layered(tt) {
		t.Fatal("painted a layer")
	}
}

// TestOpacityGroupComesBack checks that a group made opaque, then faded
// again, paints what is inside it anew each time, rather than copy what
// it painted into the layer: as it is, at each opacity.
func TestOpacityGroupComesBack(t *testing.T) {
	red, white := style.RGB(255, 0, 0), style.RGB(255, 255, 255)
	faded := NewSignal(true)
	label := NewSignal("a")
	tt := NewTester(func() {
		Box().Style(Style{Width: style.Fill, Height: style.Fill, Background: white}).Children(func() {
			Box().Style(func() Style {
				o := style.Frac(1)
				if faded.Get() {
					o = style.Frac(0.5)
				}
				return Style{Width: 80, Height: 40, Background: red, Opacity: o}
			}).Children(func() {
				Text(label.Get).Style(Style{TextColor: white})
			})
			Box().Style(Style{Width: 20, Height: 20, Background: red})
		})
	}, 100, 100)
	nearPixel(t, tt.Image(), 70, 30, [3]int{255, 127, 127})
	faded.Set(false)
	tt.Frame()
	nearPixel(t, tt.Image(), 70, 30, [3]int{255, 0, 0})
	label.Set("b")
	tt.Frame()
	faded.Set(true)
	tt.Frame()
	nearPixel(t, tt.Image(), 70, 30, [3]int{255, 127, 127})
	nearPixel(t, tt.Image(), 10, 50, [3]int{255, 0, 0})
	if !tt.HasText("b") {
		t.Fatalf("texts %q", tt.Texts())
	}
}

// painted reports whether some pixel of img in r is other than white.
func painted(img *image.RGBA, r image.Rectangle) bool {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if p := img.RGBAAt(x, y); p.R < 250 || p.G < 250 || p.B < 250 {
				return true
			}
		}
	}
	return false
}

// TestOpacityGroupHoldsBlur checks that a group's layer holds the blur of
// what is inside it, beyond the boxes: it was cut at their edges, which
// showed a square around a word's glow faded with it. Ported from before
// 1.0, which had it; 1.0 lost it, and the square came back.
func TestOpacityGroupHoldsBlur(t *testing.T) {
	white, red := style.RGB(255, 255, 255), style.RGB(255, 0, 0)
	tt := NewTester(func() {
		Box().Style(Style{Width: 200, Height: 100, Background: white}).Children(func() {
			Box().Style(Style{Position: style.Absolute, Left: 60, Top: 30, Width: 80, Height: 40, Opacity: style.Frac(0.5)}).Children(func() {
				Box().Style(Style{Position: style.Absolute, Left: style.Px(0), Top: style.Px(0), Width: 40, Height: 40, Background: red})
				Box().Style(Style{Position: style.Absolute, Left: 20, Top: style.Px(0), Width: 40, Height: 40, Background: red})
				Box().Style(Style{Position: style.Absolute, Left: 40, Top: style.Px(0), Width: 40, Height: 40, Background: red}).Blur(6)
			})
		})
	}, 200, 100)
	for range 2 {
		tt.Frame()
		if !layered(tt) {
			t.Fatal("overlapping boxes painted flat")
		}
		// 8 DIPs right of the boxes, within the blur's 18.
		if !painted(tt.Image(), image.Rect(146, 40, 150, 60)) {
			t.Fatal("the blur was cut at the edge of the boxes")
		}
	}
}

// TestOpacityGroupHoldsTextShadow checks that a group's layer holds a
// text's shadow cast beyond the boxes.
func TestOpacityGroupHoldsTextShadow(t *testing.T) {
	white, red := style.RGB(255, 255, 255), style.RGB(255, 0, 0)
	tt := NewTester(func() {
		Box().Style(Style{Width: 200, Height: 100, Background: white}).Children(func() {
			Box().Style(Style{Position: style.Absolute, Left: 20, Top: 30, Width: 40, Height: 40, Opacity: style.Frac(0.5)}).Children(func() {
				Box().Style(Style{Position: style.Absolute, Left: style.Px(0), Top: style.Px(0), Width: 40, Height: 40, Background: red})
				Text("Hi").Style(Style{Position: style.Absolute, Left: style.Px(0), Top: style.Px(0), FontSize: 20, TextShadow: NewTextShadow(80, 0, 0, style.RGB(0, 0, 255))})
			})
		})
	}, 200, 100)
	tt.Frame()
	if !layered(tt) {
		t.Fatal("the text over the box painted flat")
	}
	if !painted(tt.Image(), image.Rect(100, 30, 140, 70)) {
		t.Fatal("the text's shadow beyond the boxes was cut")
	}
}

// TestCacheHoldsBlur checks that a kept layer (Cache) holds the blur of
// what is inside it, beyond the boxes.
func TestCacheHoldsBlur(t *testing.T) {
	white, red := style.RGB(255, 255, 255), style.RGB(255, 0, 0)
	tt := NewTester(func() {
		Box().Style(Style{Width: 200, Height: 100, Background: white}).Children(func() {
			Box().Style(Style{Position: style.Absolute, Left: 60, Top: 30, Width: 40, Height: 40}).Cache().Children(func() {
				Box().Style(Style{Width: 40, Height: 40, Background: red}).Blur(6)
			})
		})
	}, 200, 100)
	for range 2 {
		tt.Frame()
		if !painted(tt.Image(), image.Rect(106, 40, 110, 60)) {
			t.Fatal("the blur was cut at the edge of the boxes")
		}
	}
}

// TestLayerKeepsTransformedChildren checks that a layer (Cache or Blur)
// of an untransformed element keeps what is scaled or rotated inside it
// in its place, as it draws without the layer.
func TestLayerKeepsTransformedChildren(t *testing.T) {
	white, red := style.RGB(255, 255, 255), style.RGB(255, 0, 0)
	layers := map[string]func(e Element) Element{
		"cache": func(e Element) Element { return e.Cache() },
		"blur":  func(e Element) Element { return e.Blur(0.5) },
	}
	turns := map[string]style.Pose{
		"scale":  {Scale: 0.5},
		"rotate": {Rotate: 45},
	}
	for ln, layer := range layers {
		for tn, turn := range turns {
			tt := NewTester(func() {
				Box().Style(Style{Width: 200, Height: 100, Background: white}).Children(func() {
					layer(Box().Style(Style{Position: style.Absolute, Left: 60, Top: 30, Width: 40, Height: 40})).Children(func() {
						Box().Style(Style{Width: 40, Height: 40, Background: red, Pose: turn})
					})
				})
			}, 200, 100)
			for range 2 {
				tt.Frame()
				img := tt.Image()
				if p := img.RGBAAt(80, 50); p.R != 255 || p.G > 10 {
					t.Errorf("%s, %s: at the center %v, want red", ln, tn, p)
				}
				if tn == "scale" {
					if p := img.RGBAAt(64, 34); p.G < 245 {
						t.Errorf("%s, %s: outside the square %v, want white", ln, tn, p)
					}
				}
			}
		}
	}
}
