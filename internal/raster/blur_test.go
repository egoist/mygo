package raster

import (
	"image"
	"testing"

	"github.com/egoist/mygo/internal/scene"
)

// A drawer's blurred images are kept between scenes that blur the same
// image the same way, and made anew when its pixels change version or
// the blur does: a repaint that only overlaps the image again does not
// blur it again.
func TestBlurImagesCaches(t *testing.T) {
	pix := make([]byte, 4*16*16)
	for i := range pix {
		pix[i] = byte(i)
	}
	img := scene.NewImageRGBA(16, 16, pix)
	op := scene.Op{Kind: scene.OpImage, Rect: scene.Rect{W: 16, H: 16}, Src: scene.Rect{W: 16, H: 16}, Image: img, Blur: 2}
	s := &scene.Scene{Width: 16, Height: 16, Ops: []scene.Op{op}}
	area := image.Rect(0, 0, 16, 16)
	bounds := []image.Rectangle{area}
	d := &drawer{}

	first := d.blurImages(s, area, bounds)
	if first[0] == nil {
		t.Fatal("no blurred image")
	}
	second := d.blurImages(s, area, bounds)
	if second[0] != first[0] {
		t.Error("the same blur was computed again instead of kept")
	}

	img.Pix[0] = 255
	img.Changed()
	third := d.blurImages(s, area, bounds)
	if third[0] == first[0] {
		t.Error("a changed image kept its old blur")
	}

	s.Ops[0].Blur = 4
	fourth := d.blurImages(s, area, bounds)
	if fourth[0] == third[0] {
		t.Error("a different blur kept the old blur")
	}
}
