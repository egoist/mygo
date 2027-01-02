package raster

import (
	"bytes"
	"fmt"
	"image"
	"testing"

	"github.com/egoist/mygo/internal/scene"
)

func TestScaledImageMatchesSampled(t *testing.T) {
	const w, h = 110, 83
	for _, opaque := range []bool{false, true} {
		img := imagePixelsFixture(41, 29)
		if opaque {
			for i := 3; i < len(img.Pix); i += 4 {
				img.Pix[i] = 255
			}
		}
		for ci, clips := range [][]scene.Op{
			nil,
			{{Kind: scene.OpPushClip, Rect: scene.Rect{X: 7.25, Y: 10.75, W: 91.8, H: 60.3}}},
			{{Kind: scene.OpPushClip, Rect: scene.Rect{X: 4.25, Y: 4.5, W: 101, H: 75}, Radii: [4]float32{7, 12, 21, 2}, Continuous: true}},
			{{Kind: scene.OpPushClip, Rect: scene.Rect{W: 112, H: 75}, Transform: scene.Translation(4, 2).Mul(scene.Rotation(4))}},
			{{Kind: scene.OpPushClip, Rect: scene.Rect{W: 108, H: 80}, Color: scene.Color{A: 255}, Paint: scene.PaintLinear, Gradient: [4]float32{0, 0, 108, 80}}},
		} {
			for si, src := range []scene.Rect{
				{X: -3.3, Y: 2.5, W: 42.6, H: 25.3}, {X: 41, Y: 29, W: -41, H: -29},
				{X: 1.2, Y: 29, W: 39.8, H: -25.3}, {X: 500, Y: 300, W: 20, H: 30},
				{X: -12.25, Y: -9.5, W: 201, H: 130}, {X: 12, Y: 13, W: 0.5, H: 0.75},
			} {
				for _, opacity := range []float32{0.21, 0.99999994, 1} {
					for ai, area := range []image.Rectangle{image.Rect(0, 0, w, h), image.Rect(15, 16, 91, 56)} {
						name := fmt.Sprintf("opaque=%v/clip=%d/src=%d/opacity=%g/area=%d", opaque, ci, si, opacity, ai)
						t.Run(name, func(t *testing.T) {
							dst := scene.Rect{X: 4.25, Y: 3.5, W: 96.1, H: 72.2}
							op := scene.Op{Kind: scene.OpImage, Rect: dst, ImageIdx: 1, Src: src, Opacity: opacity}
							s := &scene.Scene{Width: w, Height: h, Images: []*scene.Image{img}, Ops: append(append([]scene.Op{}, clips...), op)}
							for range clips {
								s.Ops = append(s.Ops, scene.Op{Kind: scene.OpPopClip})
							}
							want, got := NewImage(w, h), NewImage(w, h)
							for i := range want.Pix {
								want.Pix[i] = byte(i*73 + i/27)
								got.Pix[i] = want.Pix[i]
							}
							var ref, trial Renderer
							trial.d.draw(got, s, area, trial.opBounds(s))
							// An opaque white tint is exactly multiplication by one,
							// but deliberately takes the original bilinear path.
							s.Ops[len(clips)].Color = scene.Color{R: 255, G: 255, B: 255, A: 255}
							ref.d.draw(want, s, area, ref.opBounds(s))
							if !bytes.Equal(want.Pix, got.Pix) {
								for i, b := range want.Pix {
									if v := got.Pix[i]; v != b {
										t.Fatalf("byte %d: got %d, want %d", i, v, b)
									}
								}
							}

						})
					}
				}
			}
		}
	}
}

func TestScaledImagePathSelection(t *testing.T) {
	img := imagePixelsFixture(41, 29)
	op := scene.Op{Kind: scene.OpImage, Rect: scene.Rect{W: 100, H: 80}, Src: scene.Rect{W: 41, H: 29}}
	r := renderer{dst: NewImage(100, 80), area: image.Rect(0, 0, 100, 80)}
	r.updateBounds()
	if !r.scaledImage(&op, img, 1, .41, .3625, 0, 0, 100, 80) {
		t.Fatal("eligible scaled image missed fast path")
	}
	if r.scaledImage(&op, img, 1, .41, .3625, 0, 0, 29, 7) {
		t.Fatal("small damage unexpectedly hit")
	}
	op.Pixelated = true
	if r.scaledImage(&op, img, 1, .41, .3625, 0, 0, 100, 80) {
		t.Fatal("pixelated sampling unexpectedly hit")
	}
}

// The two RGB witnesses are one byte apart under tempting but inexact
// shortcuts: quantizing the cached rows, and treating alpha rounded to 255
// as an opaque sample.
func TestScaledImagePreservesRounding(t *testing.T) {
	const w, h = 66, 66
	for _, tc := range []struct {
		name    string
		pix     []byte
		x, want int
	}{
		{"horizontal intermediate", []byte{0, 0, 0, 255, 0, 0, 0, 255, 0, 0, 0, 255, 2, 0, 0, 255}, 24, 0},
		{"nearly opaque over white", []byte{101, 0, 0, 254, 100, 0, 0, 255, 101, 0, 0, 254, 100, 0, 0, 255}, 36, 101},
	} {
		t.Run(tc.name, func(t *testing.T) {
			img := scene.NewImageRGBA(2, 2, tc.pix)
			op := scene.Op{Kind: scene.OpImage, Rect: scene.Rect{X: .5, Y: .5, W: 64, H: 64}, Src: scene.Rect{W: 2, H: 2}}
			dst := NewImage(w, h)
			for i := range dst.Pix {
				dst.Pix[i] = 255
			}
			r := renderer{dst: dst, area: image.Rect(0, 0, w, h)}
			r.updateBounds()
			r.image(&op, img)
			if r.imageScale == nil || len(r.imageScale.rows[0]) == 0 {
				t.Fatal("image did not take row-cache path")
			}
			if got := dst.Pix[32*dst.Stride+4*tc.x+2]; int(got) != tc.want {
				t.Fatalf("red = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestScaledImageDoesNotAllocateScratchOnMiss(t *testing.T) {
	dst := NewImage(24, 10)
	img := imagePixelsFixture(7, 5)
	op := scene.Op{Kind: scene.OpImage, Rect: scene.Rect{W: 24, H: 10}, Src: scene.Rect{W: 7, H: 5}}
	r := renderer{dst: dst, area: image.Rect(0, 0, 24, 10)}
	r.updateBounds()
	r.image(&op, img)
	if r.imageScale != nil {
		t.Fatal("small damage allocated fast-path scratch")
	}
}

// Reusing the scratch must not reuse cached colors after a crop or new pixels.
func TestScaledImageScratchFollowsCurrentSource(t *testing.T) {
	const w, h = 80, 72
	img := imagePixelsFixture(16, 16)
	op := scene.Op{Kind: scene.OpImage, ImageIdx: 1, Rect: scene.Rect{W: 72, H: 64}, Src: scene.Rect{W: 16, H: 16}}
	var r Renderer
	defer r.Release()
	for pass := range 3 {
		switch pass {
		case 1:
			op.Src.X, op.Src.W = 2, 11
		case 2:
			for i := 0; i < len(img.Pix); i += 4 {
				img.Pix[i], img.Pix[i+3] = 240, 255
			}
			img.Changed()
		}
		got := &scene.Scene{Width: w, Height: h, Images: []*scene.Image{img}, Ops: []scene.Op{op}}
		r.Render(got)
		original := op
		original.Color = scene.Color{R: 255, G: 255, B: 255, A: 255}
		want := NewImage(w, h)
		Render(want, &scene.Scene{Width: w, Height: h, Images: []*scene.Image{img}, Ops: []scene.Op{original}})
		if !bytes.Equal(r.Image.Pix, want.Pix) {
			t.Fatalf("pass %d reused stale horizontal samples", pass)
		}
	}
}

// TestScaledImageTransparentMatchesSampled verifies bit-exact output when
// images contain fully transparent spans, including zero-alpha texels with
// non-zero RGB adjacent to opaque texels.
func TestScaledImageTransparentMatchesSampled(t *testing.T) {
	pix := make([]byte, 32*32*4)
	// Transparent pixels with non-zero RGB in row 10 next to opaque pixels in row 11.
	for x := 8; x < 24; x++ {
		o0 := (10*32 + x) * 4
		pix[o0], pix[o0+1], pix[o0+2], pix[o0+3] = 180, 90, 45, 0
		o1 := (11*32 + x) * 4
		pix[o1], pix[o1+1], pix[o1+2], pix[o1+3] = 200, 120, 40, 220
	}
	img := scene.NewImageRGBA(32, 32, pix)
	for _, tc := range []struct {
		name   string
		dw, dh int
	}{
		{"upscale", 128, 128},
		{"downscale", 48, 48},
	} {
		t.Run(tc.name, func(t *testing.T) {
			op := scene.Op{
				Kind: scene.OpImage, Image: img,
				Rect: scene.Rect{X: 2.25, Y: 1.5, W: float32(tc.dw - 4), H: float32(tc.dh - 3)},
				Src:  scene.Rect{W: 32, H: 32}, Opacity: 0.85,
			}
			clip := scene.Op{Kind: scene.OpPushClip, Rect: scene.Rect{X: 3, Y: 3, W: float32(tc.dw - 6), H: float32(tc.dh - 6)}, Radii: [4]float32{8, 8, 8, 8}}
			got, want := NewImage(tc.dw, tc.dh), NewImage(tc.dw, tc.dh)
			for i := range want.Pix {
				want.Pix[i] = byte(i*37 + 11)
				got.Pix[i] = want.Pix[i]
			}
			Render(got, &scene.Scene{Width: tc.dw, Height: tc.dh, Ops: []scene.Op{clip, op, {Kind: scene.OpPopClip}}})
			refOp := op
			refOp.Color = scene.Color{R: 255, G: 255, B: 255, A: 255}
			Render(want, &scene.Scene{Width: tc.dw, Height: tc.dh, Ops: []scene.Op{clip, refOp, {Kind: scene.OpPopClip}}})
			if !bytes.Equal(got.Pix, want.Pix) {
				t.Fatalf("scaled transparent image differed from reference path")
			}
		})
	}
}

func BenchmarkScaledImageTransparent(b *testing.B) {
	pix := make([]byte, 64*64*4)
	for y := 22; y < 42; y++ {
		for x := 22; x < 42; x++ {
			o := (y*64 + x) * 4
			pix[o], pix[o+1], pix[o+2], pix[o+3] = 200, 120, 40, 220
		}
	}
	img := scene.NewImageRGBA(64, 64, pix)
	for _, tc := range []struct {
		name   string
		dw, dh int
	}{
		{"upscale_reuseRows", 512, 512},
		{"downscale_singlePass", 48, 48},
	} {
		b.Run(tc.name, func(b *testing.B) {
			s := &scene.Scene{
				Width: tc.dw, Height: tc.dh,
				Ops: []scene.Op{{
					Kind: scene.OpImage, Image: img,
					Rect: scene.Rect{W: float32(tc.dw), H: float32(tc.dh)},
					Src:  scene.Rect{W: 64, H: 64},
				}},
			}
			dst := NewImage(tc.dw, tc.dh)
			b.ResetTimer()
			for range b.N {
				Render(dst, s)
			}
		})
	}
}
