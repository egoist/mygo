package raster

import (
	"bytes"
	"image"
	"testing"

	"github.com/egoist/mygo/internal/scene"
)

func TestInitialOpaqueFillMatchesSeparateClear(t *testing.T) {
	const w, h = 101, 83
	root := scene.Op{Kind: scene.OpFill, Rect: scene.Rect{W: w, H: h}, Color: scene.Color{R: 11, G: 141, B: 229, A: 255}}
	later := scene.Op{Kind: scene.OpFill, Rect: scene.Rect{X: .25, Y: 2.5, W: 72.8, H: 69.2}, Color: scene.Color{R: 250, G: 91, B: 32, A: 73}, Radii: scene.Uniform(3)}
	full := image.Rect(0, 0, w, h)
	for _, over := range []bool{false, true} {
		for _, area := range []image.Rectangle{full, image.Rect(5, 9, 72, 48)} {
			for _, opacity := range []float32{0, 1, .5} {
				a, b := root, root
				a.Opacity, b.Opacity = opacity, opacity
				b.BorderPaint = true // Same solid fill, deliberately ineligible for fusion.
				s := scene.Scene{Width: w, Height: h, Clear: scene.Color{R: 25, G: 67, B: 109, A: 171}, Ops: []scene.Op{a, later}}
				ref := s
				ref.Ops = []scene.Op{b, later}
				_, _, okA := lastOpaqueCover([]scene.Op{a}, full)
				_, _, okB := lastOpaqueCover([]scene.Op{b}, full)
				if okA != (opacity == 0 || opacity == 1) || okB {
					t.Fatal("wrong eligibility")
				}
				got, want := NewImage(w, h), NewImage(w, h)
				for i := range got.Pix {
					got.Pix[i] = byte(i*131 + 111)
				}
				copy(want.Pix, got.Pix)
				var rr Renderer
				bounds := rr.opBounds(&s)
				for _, run := range []struct {
					dst   *Image
					scene *scene.Scene
				}{{got, &s}, {want, &ref}} {
					r := renderer{over: over}
					r.render(run.dst, run.scene, area, bounds, 0, len(s.Ops), nil, nil)
				}
				if !bytes.Equal(got.Pix, want.Pix) {
					t.Fatalf("different output for area %v, opacity %v, over %v", area, opacity, over)
				}
			}
		}
	}
}

func TestOccludedPrefixMatchesFullRender(t *testing.T) {
	t.Parallel()
	const w, h = 120, 96
	bg := scene.Color{R: 20, G: 30, B: 45, A: 255}
	cardCol := scene.Color{R: 38, G: 44, B: 58, A: 255}
	fg := scene.Op{
		Kind:  scene.OpFill,
		Rect:  scene.Rect{X: 30.25, Y: 28.5, W: 44.5, H: 27.25},
		Radii: scene.Uniform(4),
		Color: scene.Color{R: 245, G: 130, B: 50, A: 140},
	}
	backdrop := []scene.Op{
		{
			Kind:     scene.OpFill,
			Rect:     scene.Rect{W: w, H: h},
			Paint:    scene.PaintLinear,
			Color:    scene.Color{R: 15, G: 60, B: 120, A: 255},
			Color2:   scene.Color{R: 120, G: 30, B: 90, A: 255},
			Gradient: [4]float32{0, 0, w, h},
		},
		{
			Kind:  scene.OpPushClip,
			Rect:  scene.Rect{X: 4, Y: 4, W: 50, H: 50},
			Radii: scene.Uniform(8),
		},
		{
			Kind:  scene.OpFill,
			Rect:  scene.Rect{X: 10, Y: 10, W: 80, H: 60},
			Color: scene.Color{R: 200, G: 40, B: 60, A: 200},
		},
		{Kind: scene.OpPopClip},
	}

	cases := []struct {
		name      string
		area      image.Rectangle
		ops       []scene.Op
		stops     []scene.Stop
		wantIdx   int
		wantDepth int
	}{
		{
			name: "later unclipped opaque card covers dirty rect",
			area: image.Rect(24, 24, 96, 72),
			ops: append(append([]scene.Op{}, backdrop...),
				scene.Op{Kind: scene.OpFill, Rect: scene.Rect{X: 16, Y: 16, W: 88, H: 64}, Radii: scene.Uniform(8), Color: cardCol},
				fg,
			),
			wantIdx:   4,
			wantDepth: 0,
		},
		{
			name: "opaque card inside covering scroll clip",
			area: image.Rect(24, 24, 96, 72),
			ops: append(append([]scene.Op{}, backdrop...),
				scene.Op{Kind: scene.OpPushClip, Rect: scene.Rect{X: 0, Y: 0, W: w, H: h}},
				scene.Op{Kind: scene.OpFill, Rect: scene.Rect{X: 16, Y: 16, W: 88, H: 64}, Radii: scene.Uniform(8), Continuous: true, Color: cardCol},
				fg,
				scene.Op{Kind: scene.OpPopClip},
			),
			wantIdx:   5,
			wantDepth: 1,
		},
		{
			name: "opaque card with border whose interior covers area",
			area: image.Rect(28, 28, 92, 68),
			ops: append(append([]scene.Op{}, backdrop...),
				scene.Op{
					Kind:        scene.OpFill,
					Rect:        scene.Rect{X: 16, Y: 16, W: 88, H: 64},
					Radii:       scene.Uniform(8),
					Border:      scene.Uniform(3),
					BorderColor: scene.Color{R: 255, G: 255, B: 255, A: 255},
					Color:       cardCol,
				},
				fg,
			),
			wantIdx:   4,
			wantDepth: 0,
		},
		{
			name: "area touches border must not cull",
			area: image.Rect(17, 28, 92, 68),
			ops: append(append([]scene.Op{}, backdrop...),
				scene.Op{
					Kind:        scene.OpFill,
					Rect:        scene.Rect{X: 16, Y: 16, W: 88, H: 64},
					Border:      scene.Uniform(3),
					BorderColor: scene.Color{R: 255, G: 255, B: 255, A: 255},
					Color:       cardCol,
				},
				fg,
			),
			wantIdx:   -1,
			wantDepth: 0,
		},
		{
			name: "area touches rounded corner must not cull",
			area: image.Rect(16, 16, 40, 40),
			ops: append(append([]scene.Op{}, backdrop...),
				scene.Op{Kind: scene.OpFill, Rect: scene.Rect{X: 16, Y: 16, W: 88, H: 64}, Radii: scene.Uniform(12), Color: cardCol},
				fg,
			),
			wantIdx:   -1,
			wantDepth: 0,
		},
		{
			name: "card under masked clip must not cull",
			area: image.Rect(24, 24, 96, 72),
			stops: []scene.Stop{
				{At: 0},
				{At: 0.5, Color: scene.Color{A: 128}},
				{At: 1},
			},
			ops: append(append([]scene.Op{}, backdrop...),
				scene.Op{Kind: scene.OpPushClip, Rect: scene.Rect{W: w, H: h}, Paint: scene.PaintLinearStops, Gradient: [4]float32{0, 0, 0, h}, Stops: [2]int32{0, 3}},
				scene.Op{Kind: scene.OpFill, Rect: scene.Rect{X: 16, Y: 16, W: 88, H: 64}, Color: cardCol},
				fg,
				scene.Op{Kind: scene.OpPopClip},
			),
			wantIdx:   -1,
			wantDepth: 0,
		},
		{
			name: "card under rotated clip must not cull",
			area: image.Rect(24, 24, 96, 72),
			ops: append(append([]scene.Op{}, backdrop...),
				scene.Op{Kind: scene.OpPushClip, Rect: scene.Rect{W: w, H: h}, Transform: scene.Rotation(5)},
				scene.Op{Kind: scene.OpFill, Rect: scene.Rect{X: 16, Y: 16, W: 88, H: 64}, Color: cardCol},
				fg,
				scene.Op{Kind: scene.OpPopClip},
			),
			wantIdx:   -1,
			wantDepth: 0,
		},
		{
			name: "card under translated clip covering area",
			area: image.Rect(24, 24, 96, 72),
			ops: append(append([]scene.Op{}, backdrop...),
				scene.Op{Kind: scene.OpPushClip, Rect: scene.Rect{X: -10, Y: -10, W: w, H: h}, Transform: scene.Translation(10, 10)},
				scene.Op{Kind: scene.OpFill, Rect: scene.Rect{X: 16, Y: 16, W: 88, H: 64}, Color: cardCol},
				fg,
				scene.Op{Kind: scene.OpPopClip},
			),
			wantIdx:   5,
			wantDepth: 1,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			idx, depth, ok := lastOpaqueCover(tc.ops, tc.area)
			if idx != tc.wantIdx || (ok && depth != tc.wantDepth) {
				t.Fatalf("lastOpaqueCover = (%d, %d, %v), want (%d, %d, %v)", idx, depth, ok, tc.wantIdx, tc.wantDepth, tc.wantIdx >= 0)
			}
			s := &scene.Scene{Width: w, Height: h, Clear: bg, Stops: tc.stops, Ops: tc.ops}
			// Mark every fill ineligible in ref using BorderPaint=true (same fill when Border is empty,
			// or compare against an un-culled full render of the same scene with a 1-op prefix clear).
			got := NewImage(w, h)
			want := NewImage(w, h)
			for i := range got.Pix {
				got.Pix[i] = byte(i*97 + 43)
			}
			copy(want.Pix, got.Pix)
			var rr Renderer
			bounds := rr.opBounds(s)
			var r renderer
			r.render(got, s, tc.area, bounds, 0, len(s.Ops), nil, nil)

			// Reference: render with over=true after manually clearing area to s.Clear,
			// which disables clear fusion and executes every op from 0.
			refR := renderer{dst: want, s: s, area: tc.area, over: true}
			refR.clear(s.Clear)
			refR.render(want, s, tc.area, bounds, 0, len(s.Ops), nil, nil)

			if !bytes.Equal(got.Pix, want.Pix) {
				t.Fatalf("culled render differed from full render for area %v", tc.area)
			}
		})
	}
}

// Partial damage inside an opaque card over a complex backdrop skips the
// occluded backdrop and earlier siblings.
func BenchmarkOccludedPartialRedraw(b *testing.B) {
	const w, h = 460, 900
	s := &scene.Scene{
		Width: w, Height: h,
		Stops: []scene.Stop{
			{At: 0, Color: scene.Color{R: 15, G: 25, B: 50, A: 255}},
			{At: 0.5, Color: scene.Color{R: 40, G: 30, B: 85, A: 255}},
			{At: 1, Color: scene.Color{R: 10, G: 15, B: 30, A: 255}},
		},
		Ops: []scene.Op{
			// Diagonal Oklab backdrop + radial glow behind the scroll view.
			{Kind: scene.OpFill, Rect: scene.Rect{W: w, H: h}, Paint: scene.PaintLinearStopsOklab, Gradient: [4]float32{0, 0, w, h}, Stops: [2]int32{0, 3}},
			{Kind: scene.OpFill, Rect: scene.Rect{W: w, H: h}, Paint: scene.PaintRadialOklab, Gradient: [4]float32{230, 200, 320, 0}, Stops: [2]int32{0, 3}},
			{Kind: scene.OpPushClip, Rect: scene.Rect{W: w, H: h}},
			{Kind: scene.OpFill, Rect: scene.Rect{X: 16, Y: 100, W: 428, H: 180}, Radii: scene.Uniform(16), Color: scene.Color{R: 28, G: 31, B: 38, A: 255}},
			{Kind: scene.OpFill, Rect: scene.Rect{X: 32, Y: 140, W: 200, H: 40}, Radii: scene.Uniform(8), Color: scene.Color{R: 245, G: 180, B: 60, A: 255}},
			{Kind: scene.OpPopClip},
		},
	}
	dst := NewImage(w, h)
	var rr Renderer
	bounds := rr.opBounds(s)
	area := image.Rect(32, 140, 232, 180)
	var r renderer
	b.ReportAllocs()
	for b.Loop() {
		r.render(dst, s, area, bounds, 0, len(s.Ops), nil, nil)
	}
}
