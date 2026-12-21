package gputest

import (
	"math"

	"github.com/egoist/mygo/internal/scene"
)

// GradientPathsScene returns a w×h frame of n paths in cells of 64 pixels,
// drawn as ui's Painter draws a filled or stroked path, one op of a shape
// glyph each (scene.Glyph.Shape), painted with gradients: rings in a conic
// gradient of stops and curves in a linear one mixed in Oklab, and, every
// eighth cell, a label of subpixel glyphs in a linear gradient.
func GradientPathsScene(w, h, n int) *scene.Scene {
	s := &scene.Scene{Width: w, Height: h, Clear: scene.Color{R: 24, G: 24, B: 27, A: 255},
		Text: scene.TextParams{GammaRatios: scene.GammaRatios(1.8), Contrast: 1, SubpixelContrast: 0.5}}
	mask, color := scene.NewAtlas(1, 128, 128), scene.NewAtlas(4, 32, 32)
	s.MaskAtlas, s.ColorAtlas = mask, color
	// A ring 4 pixels wide, and a wave of a stroke 3 pixels wide.
	ring := make([]byte, 48*48)
	for y := range 48 {
		for x := range 48 {
			dx, dy := float64(x)-23.5, float64(y)-23.5
			ring[y*48+x] = byte(255 * clamp(2.5-math.Abs(math.Sqrt(dx*dx+dy*dy)-20)))
		}
	}
	wave := make([]byte, 56*40)
	for y := range 40 {
		for x := range 56 {
			c := 20 + 14*math.Sin(float64(x)/9)
			wave[y*56+x] = byte(255 * clamp(2-math.Abs(float64(y)-c)/math.Hypot(1, 14.0/9*math.Cos(float64(x)/9))))
		}
	}
	rx, ry, _ := mask.Alloc(48, 48)
	mask.Put(rx, ry, 48, 48, ring, 48)
	wx, wy, _ := mask.Alloc(56, 40)
	mask.Put(wx, wy, 56, 40, wave, 56)
	// A subpixel disc, its red subpixels a third of a pixel left of its
	// green ones, its blue ones a third right.
	lcd := make([]byte, 12*12*4)
	for y := range 12 {
		for x := range 12 {
			for c := range 3 {
				dx, dy := float64(x)-5.5+float64(c-1)/3, float64(y)-5.5
				lcd[(y*12+x)*4+c] = byte(255 * clamp(5-math.Sqrt(dx*dx+dy*dy)))
			}
		}
	}
	lx, ly, _ := color.Alloc(12, 12)
	color.Put(lx, ly, 12, 12, lcd, 48)
	white := scene.Color{R: 255, G: 255, B: 255, A: 255}
	red, blue := scene.Color{R: 239, G: 68, B: 68, A: 255}, scene.Color{R: 59, G: 130, B: 246, A: 255}
	yellow, green := scene.Color{R: 250, G: 204, B: 21, A: 255}, scene.Color{R: 34, G: 197, B: 94, A: 255}
	stops := func(st ...scene.Stop) [2]int32 {
		a := int32(len(s.Stops))
		s.Stops = append(s.Stops, st...)
		return [2]int32{a, int32(len(s.Stops))}
	}
	cols := max(w/64, 1)
	for i := range n {
		x, y := float32(i%cols*64), float32(i/cols*64)
		start := int32(len(s.Glyphs))
		var op scene.Op
		if i%2 == 0 {
			s.Glyphs = append(s.Glyphs, scene.Glyph{X: x + 8, Y: y + 8, W: 48, H: 48, U: uint16(rx), V: uint16(ry), UW: 48, VH: 48, Color: white, Shape: true})
			op = scene.Op{Rect: scene.Rect{X: x + 8, Y: y + 8, W: 48, H: 48}, Paint: scene.PaintConic, Gradient: [4]float32{x + 32, y + 32, float32(i%7) * 0.3, 0},
				Stops: stops(scene.Stop{Color: green, At: 0}, scene.Stop{Color: yellow, At: 0.5}, scene.Stop{Color: red, At: 1})}
		} else {
			s.Glyphs = append(s.Glyphs, scene.Glyph{X: x + 4, Y: y + 12, W: 56, H: 40, U: uint16(wx), V: uint16(wy), UW: 56, VH: 40, Color: white, Shape: true})
			op = scene.Op{Rect: scene.Rect{X: x + 4, Y: y + 12, W: 56, H: 40}, Paint: scene.PaintOklab, Color: blue, Color2: red, Gradient: [4]float32{x + 4, 0, x + 60, 0}}
		}
		op.Kind, op.Start, op.End = scene.OpGlyphs, start, int32(len(s.Glyphs))
		s.Ops = append(s.Ops, op)
		if i%8 == 7 {
			start = int32(len(s.Glyphs))
			for k := range 5 {
				s.Glyphs = append(s.Glyphs, scene.Glyph{X: x + 2 + float32(k*12), Y: y + 50, W: 12, H: 12, U: uint16(lx), V: uint16(ly), UW: 12, VH: 12, Color: white, Subpixel: true})
			}
			s.Ops = append(s.Ops, scene.Op{Kind: scene.OpGlyphs, Start: start, End: int32(len(s.Glyphs)), Paint: scene.PaintLinear, Color: yellow, Color2: blue,
				Gradient: [4]float32{x, 0, x + 62, 0}})
		}
	}
	return s
}
