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

// TestOpacityGroupKeepsBlur checks that a blurred child of an element
// faded as a group blurs out past the element's box, as it does
// unfaded: its layer was as large as its children's shadows reach, not
// their blur, and cut the blur off at its edge, a square around a
// blurred word fading on a stage of lyrics.
func TestOpacityGroupKeepsBlur(t *testing.T) {
	tt := NewTester(func() {
		Box().Style(Style{Width: style.Fill, Height: style.Fill, Background: style.RGB(0, 0, 0)}).Children(func() {
			Box().Style(Style{Position: style.Absolute, Left: 40, Top: 40, Width: 40, Height: 40, Opacity: style.Frac(0.5)}).Children(func() {
				// Two overlapping, for it to fade as a group in a layer.
				Box().Style(Style{Position: style.Absolute, Left: style.Px(0), Top: style.Px(0), Width: 40, Height: 40, Background: style.RGB(255, 255, 255)}).Blur(6)
				Box().Style(Style{Position: style.Absolute, Left: 10, Top: 10, Width: 20, Height: 20, Background: style.RGB(255, 255, 255)})
			})
		})
	}, 120, 120)
	img := tt.Image()
	if !layered(tt) {
		t.Fatal("the overlapping children painted flat")
	}
	// Outside the box by 3 and 8, within three sigma of the blur.
	for _, d := range []int{3, 8} {
		if p := img.RGBAAt(40-d, 60); p.R < 4 {
			t.Errorf("%d left of the faded box, the blur is cut off: %v", d, p)
		}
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
