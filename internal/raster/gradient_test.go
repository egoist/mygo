package raster

import (
	"bytes"
	"image"
	"math"
	"testing"

	"github.com/egoist/mygo/internal/scene"
)

func seedImage(img *Image, seed byte) {
	for i := range img.Pix {
		img.Pix[i] = byte(i*131 + int(seed)*17 + 53)
	}
}

func renderWithMode(general bool, s *scene.Scene, seed byte) []byte {
	before := generalGradients
	generalGradients = general
	defer func() { generalGradients = before }()
	img := NewImage(s.Width, s.Height)
	seedImage(img, seed)
	Render(img, s)
	return img.Pix
}

func TestLinearGradientFastPathsMatchGeneral(t *testing.T) {
	const w, h = 96, 64
	opaqueStops := []scene.Stop{
		{Color: scene.Color{R: 30, G: 60, B: 120, A: 255}, At: 0},
		{Color: scene.Color{R: 180, G: 60, B: 200, A: 255}, At: 0.45},
		{Color: scene.Color{R: 250, G: 200, B: 80, A: 255}, At: 1},
	}
	translucentStops := []scene.Stop{
		{Color: scene.Color{R: 240, G: 30, B: 50, A: 255}, At: 0.1},
		{Color: scene.Color{R: 40, G: 210, B: 120, A: 128}, At: 0.35},
		{Color: scene.Color{R: 10, G: 20, B: 30, A: 0}, At: 0.55},
		{Color: scene.Color{R: 50, G: 110, B: 250, A: 200}, At: 0.8},
		{Color: scene.Color{R: 255, G: 245, B: 230, A: 255}, At: 0.95},
	}
	hardStops := []scene.Stop{
		{Color: scene.Color{R: 255, G: 0, B: 0, A: 255}, At: 0},
		{Color: scene.Color{R: 255, G: 255, B: 0, A: 255}, At: 0.5},
		{Color: scene.Color{R: 0, G: 0, B: 255, A: 255}, At: 0.5},
		{Color: scene.Color{R: 0, G: 255, B: 0, A: 255}, At: 1},
	}
	edgeDupStops := []scene.Stop{
		{Color: scene.Color{R: 200, G: 10, B: 20, A: 255}, At: 0.25},
		{Color: scene.Color{R: 10, G: 200, B: 20, A: 255}, At: 0.25},
		{Color: scene.Color{R: 20, G: 10, B: 200, A: 255}, At: 0.75},
		{Color: scene.Color{R: 220, G: 200, B: 10, A: 255}, At: 0.75},
	}
	unsortedStops := []scene.Stop{
		{Color: scene.Color{R: 20, G: 180, B: 220, A: 255}, At: 0.2},
		{Color: scene.Color{R: 240, G: 90, B: 40, A: 200}, At: 0.8},
		{Color: scene.Color{R: 160, G: 40, B: 210, A: 255}, At: 0.5},
		{Color: scene.Color{R: 40, G: 220, B: 90, A: 255}, At: 0.9},
	}
	singleStop := []scene.Stop{
		{Color: scene.Color{R: 90, G: 170, B: 210, A: 255}, At: 0.5},
	}
	nanStop := []scene.Stop{
		{Color: scene.Color{R: 90, G: 170, B: 210, A: 255}, At: 0},
		{Color: scene.Color{R: 210, G: 90, B: 170, A: 255}, At: float32(math.NaN())},
		{Color: scene.Color{R: 170, G: 210, B: 90, A: 255}, At: 1},
	}
	maxStops := make([]scene.Stop, scene.MaxStops)
	for i := range maxStops {
		maxStops[i] = scene.Stop{
			Color: scene.Color{
				R: byte((i * 37) % 256),
				G: byte((i*73 + 40) % 256),
				B: byte((i*19 + 120) % 256),
				A: byte(128 + (i%2)*127),
			},
			At: float32(i) / float32(scene.MaxStops-1),
		}
	}

	gradients := []struct {
		name string
		g    [4]float32
	}{
		{"vert_down", [4]float32{32, 0, 32, h}},
		{"vert_up", [4]float32{32, h, 32, 0}},
		{"horiz_right", [4]float32{0, 20, w, 20}},
		{"horiz_left", [4]float32{w, 20, 0, 20}},
		{"diag_pos", [4]float32{0, 0, w, h}},
		{"diag_neg", [4]float32{w, h, 0, 0}},
		{"diag_steep", [4]float32{20, 4, 27, 60}},
		{"diag_shallow_rev", [4]float32{90, 10, 12, 17}},
		{"zero_len", [4]float32{40, 30, 40, 30}},
		{"subnormal_dx", [4]float32{0, 0, 1e-25, 0}},
		{"huge_coords", [4]float32{1e20, 0, 1e20 + 1e18, 0}},
		{"nan_grad", [4]float32{0, 0, float32(math.NaN()), h}},
		{"inf_grad", [4]float32{0, 0, float32(math.Inf(1)), 0}},
	}

	paints := []scene.Paint{
		scene.PaintLinear,
		scene.PaintOklab,
		scene.PaintLinearStops,
		scene.PaintLinearStopsOklab,
	}

	stopSets := []struct {
		name  string
		stops []scene.Stop
	}{
		{"opaque", opaqueStops},
		{"translucent", translucentStops},
		{"hard_stops", hardStops},
		{"edge_dup", edgeDupStops},
		{"unsorted", unsortedStops},
		{"single", singleStop},
		{"empty", nil},
		{"nan_stop", nanStop},
		{"max_stops", maxStops},
	}

	clearCol := scene.Color{R: 33, G: 66, B: 99, A: 200}

	for _, paint := range paints {
		for _, gr := range gradients {
			sets := stopSets[:2]
			if paint.HasStops() {
				sets = stopSets
			}
			for _, ss := range sets {
				for _, opacity := range []float32{0, 0.5, 1.5} {
					c1 := scene.Color{R: 220, G: 40, B: 70, A: 255}
					c2 := scene.Color{R: 30, G: 190, B: 240, A: 255}
					if ss.name == "translucent" {
						c1.A = 140
						c2.A = 60
					}
					op := scene.Op{
						Kind:     scene.OpFill,
						Rect:     scene.Rect{W: w, H: h},
						Paint:    paint,
						Color:    c1,
						Color2:   c2,
						Gradient: gr.g,
						Opacity:  opacity,
					}
					if paint.HasStops() {
						op.Stops = [2]int32{0, int32(len(ss.stops))}
					}
					s := &scene.Scene{
						Width:  w,
						Height: h,
						Clear:  clearCol,
						Stops:  ss.stops,
						Ops:    []scene.Op{op},
					}
					got := renderWithMode(false, s, 7)
					want := renderWithMode(true, s, 7)
					if !bytes.Equal(got, want) {
						t.Fatalf("mismatch paint=%v grad=%s stops=%s opacity=%v", paint, gr.name, ss.name, opacity)
					}
				}
			}
		}
	}

	// Geometry, rounding, borders, dashed borders, BorderPaint (including
	// PaintSolid with BorderPaint), clips, gradient-masked clips, and
	// single-row strips.
	complexCases := []struct {
		name string
		s    *scene.Scene
	}{
		{
			name: "rounded_border_and_clips",
			s: &scene.Scene{
				Width: w, Height: h, Clear: clearCol, Stops: translucentStops,
				Ops: []scene.Op{
					{Kind: scene.OpPushClip, Rect: scene.Rect{X: 4.5, Y: 3.25, W: 84, H: 56}, Radii: scene.Uniform(14), Continuous: true},
					{Kind: scene.OpFill, Rect: scene.Rect{X: 2.25, Y: 1.5, W: 90.5, H: 60.25}, Radii: scene.Uniform(12),
						Paint: scene.PaintLinearStopsOklab, Gradient: [4]float32{2, 2, 92, 2}, Stops: [2]int32{0, int32(len(translucentStops))},
						Border: scene.Uniform(5), BorderColor: scene.Color{R: 255, G: 255, B: 255, A: 180}, Dashed: true},
					{Kind: scene.OpPopClip},
				},
			},
		},
		{
			name: "rounded_vertical_opaque_border_paint",
			s: &scene.Scene{
				Width: w, Height: h, Clear: clearCol, Stops: opaqueStops,
				Ops: []scene.Op{
					{Kind: scene.OpFill, Rect: scene.Rect{X: 8, Y: 6, W: 80, H: 52}, Radii: scene.Uniform(10),
						Paint: scene.PaintLinearStopsOklab, Gradient: [4]float32{0, 6, 0, 58}, Stops: [2]int32{0, int32(len(opaqueStops))},
						Color: scene.Color{R: 20, G: 30, B: 40, A: 200}, Border: scene.Uniform(6),
						BorderColor: scene.Color{R: 255, G: 240, B: 200, A: 220}, BorderPaint: true},
				},
			},
		},
		{
			name: "solid_with_border_paint",
			s: &scene.Scene{
				Width: w, Height: h, Clear: clearCol,
				Ops: []scene.Op{
					{Kind: scene.OpFill, Rect: scene.Rect{X: 10, Y: 8, W: 70, H: 46}, Radii: scene.Uniform(8),
						Paint: scene.PaintSolid, Color: scene.Color{R: 180, G: 40, B: 90, A: 220},
						Border: scene.Uniform(5), BorderColor: scene.Color{R: 80, G: 220, B: 140, A: 180}, BorderPaint: true},
				},
			},
		},
		{
			name: "gradient_masked_clip",
			s: &scene.Scene{
				Width: w, Height: h, Clear: clearCol, Stops: opaqueStops,
				Ops: []scene.Op{
					{Kind: scene.OpPushClip, Rect: scene.Rect{X: 6, Y: 6, W: 84, H: 52},
						Paint: scene.PaintLinear, Gradient: [4]float32{6, 6, 90, 58},
						Color: scene.Color{A: 255}, Color2: scene.Color{A: 30}},
					{Kind: scene.OpFill, Rect: scene.Rect{W: w, H: h},
						Paint: scene.PaintLinearStopsOklab, Gradient: [4]float32{0, 0, w, 0}, Stops: [2]int32{0, int32(len(opaqueStops))}},
					{Kind: scene.OpPopClip},
				},
			},
		},
		{
			name: "single_row_horizontal",
			s: &scene.Scene{
				Width: w, Height: 1, Clear: clearCol, Stops: opaqueStops,
				Ops: []scene.Op{
					{Kind: scene.OpFill, Rect: scene.Rect{W: w, H: 1},
						Paint: scene.PaintLinearStopsOklab, Gradient: [4]float32{0, 0, w, 0}, Stops: [2]int32{0, int32(len(opaqueStops))}},
				},
			},
		},
		{
			name: "wide_horizontal_beyond_scratch_cap",
			s: &scene.Scene{
				Width: maxGradRowWidth + 32, Height: 3, Clear: clearCol, Stops: opaqueStops,
				Ops: []scene.Op{
					{Kind: scene.OpFill, Rect: scene.Rect{W: maxGradRowWidth + 32, H: 3},
						Paint: scene.PaintLinearStopsOklab, Gradient: [4]float32{0, 0, maxGradRowWidth + 32, 0}, Stops: [2]int32{0, int32(len(opaqueStops))}},
				},
			},
		},
		{
			name: "translucent_vertical_over_diagonal",
			s: &scene.Scene{
				Width: w, Height: h, Clear: clearCol, Stops: append(append([]scene.Stop(nil), opaqueStops...), translucentStops...),
				Ops: []scene.Op{
					{Kind: scene.OpFill, Rect: scene.Rect{W: w, H: h},
						Paint: scene.PaintLinearStopsOklab, Gradient: [4]float32{0, 0, w, h}, Stops: [2]int32{0, int32(len(opaqueStops))}},
					{Kind: scene.OpFill, Rect: scene.Rect{W: w, H: h},
						Paint: scene.PaintLinearStopsOklab, Gradient: [4]float32{0, 0, 0, h},
						Stops: [2]int32{int32(len(opaqueStops)), int32(len(opaqueStops) + len(translucentStops))}},
				},
			},
		},
	}

	for _, tc := range complexCases {
		t.Run(tc.name, func(t *testing.T) {
			got := renderWithMode(false, tc.s, 13)
			want := renderWithMode(true, tc.s, 13)
			if !bytes.Equal(got, want) {
				t.Fatalf("mismatch for %s", tc.name)
			}
		})
	}
}

func TestInitialOpaqueGradientMatchesSeparateClear(t *testing.T) {
	const w, h = 101, 83
	opaqueStops := []scene.Stop{
		{Color: scene.Color{R: 11, G: 141, B: 229, A: 255}, At: 0},
		{Color: scene.Color{R: 229, G: 80, B: 141, A: 255}, At: 0.5},
		{Color: scene.Color{R: 245, G: 210, B: 60, A: 255}, At: 1},
	}
	later := scene.Op{Kind: scene.OpFill, Rect: scene.Rect{X: .25, Y: 2.5, W: 72.8, H: 69.2},
		Color: scene.Color{R: 250, G: 91, B: 32, A: 73}, Radii: scene.Uniform(3)}

	paints := []struct {
		name  string
		paint scene.Paint
		grad  [4]float32
	}{
		{"linear_vert", scene.PaintLinear, [4]float32{0, 0, 0, h}},
		{"oklab_horiz", scene.PaintOklab, [4]float32{0, 0, w, 0}},
		{"stops_srgb_diag", scene.PaintLinearStops, [4]float32{0, 0, w, h}},
		{"stops_oklab_vert", scene.PaintLinearStopsOklab, [4]float32{0, 0, 0, h}},
		{"radial", scene.PaintRadial, [4]float32{50, 40, 60, 0}},
		{"radial_oklab", scene.PaintRadialOklab, [4]float32{50, 40, 60, 0}},
		{"conic", scene.PaintConic, [4]float32{50, 40, 0.3, 0}},
		{"conic_oklab", scene.PaintConicOklab, [4]float32{50, 40, 0.3, 0}},
	}

	for _, tc := range paints {
		t.Run(tc.name, func(t *testing.T) {
			root := scene.Op{
				Kind:     scene.OpFill,
				Rect:     scene.Rect{W: w, H: h},
				Paint:    tc.paint,
				Color:    scene.Color{R: 11, G: 141, B: 229, A: 255},
				Color2:   scene.Color{R: 245, G: 210, B: 60, A: 255},
				Gradient: tc.grad,
			}
			if tc.paint.HasStops() {
				root.Stops = [2]int32{0, int32(len(opaqueStops))}
			}
			for _, over := range []bool{false, true} {
				for _, area := range []image.Rectangle{image.Rect(0, 0, w, h), image.Rect(5, 9, 72, 48)} {
					for _, opacity := range []float32{0, 1, 0.5} {
						op := root
						op.Opacity = opacity
						if fullOpaqueGradient(&op, opaqueStops, w, h) != (opacity == 0 || opacity == 1) {
							t.Fatalf("wrong eligibility for opacity %v", opacity)
						}
						s := scene.Scene{
							Width:  w,
							Height: h,
							Clear:  scene.Color{R: 25, G: 67, B: 109, A: 171},
							Stops:  opaqueStops,
							Ops:    []scene.Op{op, later},
						}
						got, want := NewImage(w, h), NewImage(w, h)
						seedImage(got, 19)
						copy(want.Pix, got.Pix)
						var rr Renderer
						bounds := rr.opBounds(&s)
						before := generalGradients
						generalGradients = false
						rFast := renderer{over: over}
						rFast.render(got, &s, area, bounds, 0, len(s.Ops), nil, nil)
						generalGradients = true
						rRef := renderer{over: over}
						rRef.render(want, &s, area, bounds, 0, len(s.Ops), nil, nil)
						generalGradients = before
						if !bytes.Equal(got.Pix, want.Pix) {
							t.Fatalf("different output for area %v, opacity %v, over %v", area, opacity, over)
						}
					}
				}
			}
		})
	}

	// Verify ineligible cases are rejected.
	base := scene.Op{
		Kind:     scene.OpFill,
		Rect:     scene.Rect{W: w, H: h},
		Paint:    scene.PaintLinearStopsOklab,
		Gradient: [4]float32{0, 0, 0, h},
		Stops:    [2]int32{0, 3},
	}
	if !fullOpaqueGradient(&base, opaqueStops, w, h) {
		t.Fatal("expected base opaque gradient to be eligible")
	}
	badStops := append([]scene.Stop(nil), opaqueStops...)
	badStops[1].Color.A = 254
	if fullOpaqueGradient(&base, badStops, w, h) {
		t.Fatal("translucent stop should not be eligible")
	}
	nanStops := append([]scene.Stop(nil), opaqueStops...)
	nanStops[1].At = float32(math.NaN())
	if fullOpaqueGradient(&base, nanStops, w, h) {
		t.Fatal("NaN stop should not be eligible")
	}
	for _, mutate := range []struct {
		name string
		fn   func(*scene.Op)
	}{
		{"empty_stops", func(op *scene.Op) { op.Stops = [2]int32{} }},
		{"radii", func(op *scene.Op) { op.Radii = scene.Uniform(2) }},
		{"border", func(op *scene.Op) { op.Border = scene.Uniform(1) }},
		{"border_paint", func(op *scene.Op) { op.BorderPaint = true }},
		{"transform", func(op *scene.Op) { op.Transform = scene.Translation(1, 0) }},
		{"partial_rect", func(op *scene.Op) { op.Rect.W = w - 1 }},
		{"huge_grad", func(op *scene.Op) { op.Gradient[3] = 1e20 }},
		{"nan_grad", func(op *scene.Op) { op.Gradient[3] = float32(math.NaN()) }},
		{"stripes", func(op *scene.Op) { op.Paint = scene.PaintStripes }},
		{"solid", func(op *scene.Op) { op.Paint = scene.PaintSolid }},
	} {
		op := base
		mutate.fn(&op)
		if fullOpaqueGradient(&op, opaqueStops, w, h) {
			t.Fatalf("%s should not be eligible", mutate.name)
		}
	}
}

func TestHorizontalGradientLazyScratchAndSteadyAllocs(t *testing.T) {
	stops := []scene.Stop{
		{Color: scene.Color{R: 30, G: 60, B: 120, A: 255}, At: 0},
		{Color: scene.Color{R: 180, G: 60, B: 200, A: 255}, At: 0.5},
		{Color: scene.Color{R: 250, G: 200, B: 80, A: 255}, At: 1},
	}

	// Vertical, diagonal, single-row horizontal, and hollow border-only
	// horizontal fills must not allocate r.grad.
	for _, tc := range []struct {
		name string
		w, h int
		op   scene.Op
	}{
		{
			name: "vertical",
			w:    64, h: 64,
			op: scene.Op{Kind: scene.OpFill, Rect: scene.Rect{W: 64, H: 64}, Paint: scene.PaintLinearStopsOklab,
				Gradient: [4]float32{0, 0, 0, 64}, Stops: [2]int32{0, 3}},
		},
		{
			name: "diagonal",
			w:    64, h: 64,
			op: scene.Op{Kind: scene.OpFill, Rect: scene.Rect{W: 64, H: 64}, Paint: scene.PaintLinearStopsOklab,
				Gradient: [4]float32{0, 0, 64, 64}, Stops: [2]int32{0, 3}},
		},
		{
			name: "single_row_horizontal",
			w:    64, h: 1,
			op: scene.Op{Kind: scene.OpFill, Rect: scene.Rect{W: 64, H: 1}, Paint: scene.PaintLinearStopsOklab,
				Gradient: [4]float32{0, 0, 64, 0}, Stops: [2]int32{0, 3}},
		},
		{
			name: "border_only_horizontal",
			w:    20, h: 20,
			op: scene.Op{Kind: scene.OpFill, Rect: scene.Rect{W: 20, H: 20}, Paint: scene.PaintLinearStopsOklab,
				Gradient: [4]float32{0, 0, 20, 0}, Stops: [2]int32{0, 3},
				Border: scene.Uniform(10), BorderColor: scene.Color{R: 255, A: 255}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &scene.Scene{Width: tc.w, Height: tc.h, Stops: stops, Ops: []scene.Op{tc.op}}
			dst := NewImage(tc.w, tc.h)
			r := renderer{dst: dst, s: s, area: image.Rect(0, 0, tc.w, tc.h)}
			r.updateBounds()
			r.fill(&tc.op)
			if r.grad != nil {
				t.Fatalf("%s unexpectedly allocated gradScratch", tc.name)
			}
		})
	}

	// Steady-state persistent Renderer.Draw must perform zero allocations
	// for vertical, horizontal, and diagonal linear Oklab gradients.
	for _, tc := range []struct {
		name string
		grad [4]float32
	}{
		{"vertical", [4]float32{0, 0, 0, 200}},
		{"horizontal", [4]float32{0, 0, 200, 0}},
		{"diagonal", [4]float32{0, 0, 200, 200}},
	} {
		t.Run("steady_allocs_"+tc.name, func(t *testing.T) {
			s := &scene.Scene{
				Width: 200, Height: 200, Stops: stops,
				Ops: []scene.Op{{
					Kind: scene.OpFill, Rect: scene.Rect{W: 200, H: 200},
					Paint: scene.PaintLinearStopsOklab, Gradient: tc.grad, Stops: [2]int32{0, 3},
				}},
			}
			var rr Renderer
			defer rr.Release()
			rr.Render(s) // warm up workers, srgb table, and gradScratch
			allocs := testing.AllocsPerRun(50, func() {
				rr.Invalidate()
				rr.Render(s)
			})
			if allocs != 0 {
				t.Fatalf("steady-state %s gradient allocated %.1f times/draw, want 0", tc.name, allocs)
			}
		})
	}
}

func BenchmarkLinearGradientHorizontalOklab(b *testing.B) {
	s := &scene.Scene{Width: 460, Height: 900}
	s.Stops = []scene.Stop{
		{Color: scene.Color{R: 30, G: 60, B: 120, A: 255}, At: 0},
		{Color: scene.Color{R: 180, G: 60, B: 200, A: 255}, At: 0.5},
		{Color: scene.Color{R: 250, G: 200, B: 80, A: 255}, At: 1},
	}
	s.Ops = []scene.Op{{Kind: scene.OpFill, Rect: scene.Rect{W: 460, H: 900}, Paint: scene.PaintLinearStopsOklab,
		Gradient: [4]float32{0, 0, 460, 0}, Stops: [2]int32{0, 3}}}
	var r Renderer
	defer r.Release()
	r.Render(s)
	b.ReportAllocs()
	for b.Loop() {
		r.Invalidate()
		r.Render(s)
	}
}

func BenchmarkLinearGradientDiagonalOklab(b *testing.B) {
	s := &scene.Scene{Width: 460, Height: 900}
	s.Stops = []scene.Stop{
		{Color: scene.Color{R: 30, G: 60, B: 120, A: 255}, At: 0},
		{Color: scene.Color{R: 90, G: 130, B: 210, A: 255}, At: 0.25},
		{Color: scene.Color{R: 180, G: 60, B: 200, A: 255}, At: 0.5},
		{Color: scene.Color{R: 230, G: 120, B: 140, A: 255}, At: 0.75},
		{Color: scene.Color{R: 250, G: 200, B: 80, A: 255}, At: 1},
	}
	s.Ops = []scene.Op{{Kind: scene.OpFill, Rect: scene.Rect{W: 460, H: 900}, Paint: scene.PaintLinearStopsOklab,
		Gradient: [4]float32{0, 0, 460, 900}, Stops: [2]int32{0, 5}}}
	var r Renderer
	defer r.Release()
	r.Render(s)
	b.ReportAllocs()
	for b.Loop() {
		r.Invalidate()
		r.Render(s)
	}
}

func BenchmarkLinearGradientDiagonalSRGB(b *testing.B) {
	s := &scene.Scene{Width: 460, Height: 900}
	s.Stops = []scene.Stop{
		{Color: scene.Color{R: 30, G: 60, B: 120, A: 255}, At: 0},
		{Color: scene.Color{R: 90, G: 130, B: 210, A: 255}, At: 0.25},
		{Color: scene.Color{R: 180, G: 60, B: 200, A: 255}, At: 0.5},
		{Color: scene.Color{R: 230, G: 120, B: 140, A: 255}, At: 0.75},
		{Color: scene.Color{R: 250, G: 200, B: 80, A: 255}, At: 1},
	}
	s.Ops = []scene.Op{{Kind: scene.OpFill, Rect: scene.Rect{W: 460, H: 900}, Paint: scene.PaintLinearStops,
		Gradient: [4]float32{0, 0, 460, 900}, Stops: [2]int32{0, 5}}}
	var r Renderer
	defer r.Release()
	r.Render(s)
	b.ReportAllocs()
	for b.Loop() {
		r.Invalidate()
		r.Render(s)
	}
}

func BenchmarkLinearGradientVerticalTranslucentOklab(b *testing.B) {
	s := &scene.Scene{Width: 460, Height: 900, Clear: scene.Color{R: 24, G: 28, B: 36, A: 255}}
	s.Stops = []scene.Stop{
		{Color: scene.Color{R: 30, G: 60, B: 120, A: 200}, At: 0},
		{Color: scene.Color{R: 180, G: 60, B: 200, A: 120}, At: 0.5},
		{Color: scene.Color{R: 250, G: 200, B: 80, A: 0}, At: 1},
	}
	s.Ops = []scene.Op{{Kind: scene.OpFill, Rect: scene.Rect{W: 460, H: 900}, Paint: scene.PaintLinearStopsOklab,
		Gradient: [4]float32{0, 0, 0, 900}, Stops: [2]int32{0, 3}}}
	var r Renderer
	defer r.Release()
	r.Render(s)
	b.ReportAllocs()
	for b.Loop() {
		r.Invalidate()
		r.Render(s)
	}
}
