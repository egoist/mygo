package raster

import (
	"bytes"
	"image"
	"testing"

	"github.com/egoist/mygo/internal/scene"
)

func makeGlyphAtlas(gw, gh int) *scene.Atlas {
	pix := make([]byte, gw*gh)
	for y := range gh {
		for x := range gw {
			// Stroke-like anti-aliased pattern with empty, partial, and full coverage.
			dx, dy := x-gw/2, y-gh/2
			d := dx*dx + dy*dy
			switch {
			case d < (gw/4)*(gw/4):
				pix[y*gw+x] = 255
			case d < (gw/2)*(gw/2):
				pix[y*gw+x] = byte(1 + (x*37+y*73)%254)
			}
		}
	}
	return &scene.Atlas{W: gw, H: gh, Pix: pix}
}

// referenceGlyphs draws a scene's background fills, clips, and monochrome
// OpGlyphs using the uncached per-pixel TextCoverage + blend path.
func referenceGlyphs(s *scene.Scene) *Image {
	dst := NewImage(s.Width, s.Height)
	r := renderer{dst: dst, s: s, area: image.Rect(0, 0, s.Width, s.Height)}
	r.clear(s.Clear)
	r.updateBounds()
	for i := range s.Ops {
		op := &s.Ops[i]
		switch op.Kind {
		case scene.OpPushClip:
			cs := scene.ClipShapeOf(op, s.Stops)
			c := clip{shape: newShape(cs.Rect, scene.Corners(cs.Rect, cs.Radii, cs.Continuous)), spans: -1}
			c.round = hasRadii(c.radii)
			c.transform = cs.Transform
			c.inverse, c.valid = cs.Transform.Inverse()
			r.clips = append(r.clips, c)
			r.updateBounds()
		case scene.OpPopClip:
			r.clips = r.clips[:len(r.clips)-1]
			r.updateBounds()
		case scene.OpFill:
			r.fill(op)
		case scene.OpGlyphs:
			for _, g := range s.Glyphs[op.Start:op.End] {
				atlas := s.MaskAtlas
				gx, gy := int(g.X+0.5), int(g.Y+0.5)
				x0, y0 := max(gx, r.x0), max(gy, r.y0)
				x1, y1 := min(gx+int(g.UW), r.x1), min(gy+int(g.VH), r.y1)
				tint := g.Color.Premul(1)
				text := s.Text.Of(&g)
				contrast, boost := text.Contrast, float32(0)
				if g.Thin && !g.Shape {
					boost = scene.ThinBoost
				}
				correct := contrast != 0 || boost != 0 || text.GammaRatios != [4]float32{}
				col := unpremul(tint)
				for y := y0; y < y1; y++ {
					row := dst.Pix[y*dst.Stride:]
					ay := int(g.V) + y - gy
					for x := x0; x < x1; x++ {
						m := atlas.Pix[ay*atlas.W+int(g.U)+x-gx]
						if m == 0 {
							continue
						}
						cov := r.clipCoverage(x, y)
						if cov == 0 {
							continue
						}
						a := float32(m) / 255
						if correct {
							a = scene.TextCoverage(a, col, contrast, boost, text.GammaRatios)
						}
						blend(row[4*x:4*x+4], tint, cov*a)
					}
				}
			}
		}
	}
	return dst
}

func TestMaskAlphaCacheParity(t *testing.T) {
	atlas := makeGlyphAtlas(16, 20)
	textParams := scene.TextParams{Contrast: 0.5, GammaRatios: scene.GammaRatios(1.8)}

	buildScene := func(clear scene.Color, bgOps []scene.Op, tp scene.TextParams, glyphs []scene.Glyph, ops []scene.Op, clipped bool) *scene.Scene {
		s := &scene.Scene{
			Width:     240,
			Height:    80,
			Clear:     clear,
			Text:      tp,
			MaskAtlas: atlas,
			Glyphs:    glyphs,
		}
		s.Ops = append(s.Ops, bgOps...)
		if clipped {
			s.Ops = append(s.Ops, scene.Op{
				Kind:  scene.OpPushClip,
				Rect:  scene.Rect{X: 12.5, Y: 8.5, W: 215, H: 62},
				Radii: [4]float32{12, 12, 12, 12},
			})
		}
		s.Ops = append(s.Ops, ops...)
		if clipped {
			s.Ops = append(s.Ops, scene.Op{Kind: scene.OpPopClip})
		}
		return s
	}

	// Overlapping glyphs, multi-color, thin/shape switches, and multiple OpGlyphs
	// including 1-glyph runs.
	var mixed []scene.Glyph
	for i := range 18 {
		col := scene.Color{R: 235, G: 240, B: 245, A: 255}
		if i%5 == 3 {
			col = scene.Color{R: 220, G: 80, B: 60, A: 180}
		}
		mixed = append(mixed, scene.Glyph{
			X:     float32(10 + i*11), // overlaps previous 16px glyph by 5px
			Y:     float32(16 + (i%2)*14),
			UW:    16,
			VH:    20,
			Color: col,
			Thin:  i%3 == 0,
			Shape: i == 7,
		})
	}
	mixedOps := []scene.Op{
		{Kind: scene.OpGlyphs, Start: 0, End: 10},
		{Kind: scene.OpGlyphs, Start: 10, End: 11}, // 1-glyph run reusing cached LUT
		{Kind: scene.OpGlyphs, Start: 11, End: 18},
	}

	// Uncorrected translucent glyphs (exercises maskAlpha with lut == nil).
	var translucent []scene.Glyph
	for i := range 12 {
		translucent = append(translucent, scene.Glyph{
			X:     float32(14 + i*14),
			Y:     20,
			UW:    16,
			VH:    20,
			Color: scene.Color{R: 255, G: 255, B: 255, A: 140},
		})
	}
	translucentOps := []scene.Op{{Kind: scene.OpGlyphs, Start: 0, End: int32(len(translucent))}}

	// Two-band background (selection highlight) and gradient background.
	splitBG := []scene.Op{
		{Kind: scene.OpFill, Rect: scene.Rect{X: 80, Y: 0, W: 80, H: 80}, Color: scene.Color{R: 45, G: 95, B: 180, A: 255}},
	}
	gradBG := []scene.Op{
		{
			Kind:     scene.OpFill,
			Rect:     scene.Rect{W: 240, H: 80},
			Paint:    scene.PaintLinear,
			Color:    scene.Color{R: 20, G: 30, B: 50, A: 255},
			Color2:   scene.Color{R: 220, G: 180, B: 120, A: 255},
			Gradient: [4]float32{0, 0, 240, 80},
		},
	}

	scenes := []struct {
		name string
		s    *scene.Scene
	}{
		{"solid-dark", buildScene(scene.Color{R: 18, G: 22, B: 30, A: 255}, nil, textParams, mixed, mixedOps, false)},
		{"transparent-bg", buildScene(scene.Color{}, nil, textParams, mixed, mixedOps, false)},
		{"split-selection-bg", buildScene(scene.Color{R: 245, G: 242, B: 238, A: 255}, splitBG, textParams, mixed, mixedOps, false)},
		{"gradient-bg", buildScene(scene.Color{A: 255}, gradBG, textParams, mixed, mixedOps, false)},
		{"rounded-clip", buildScene(scene.Color{R: 24, G: 28, B: 36, A: 255}, splitBG, textParams, mixed, mixedOps, true)},
		{"translucent-uncorrected", buildScene(scene.Color{R: 30, G: 35, B: 45, A: 255}, splitBG, scene.TextParams{}, translucent, translucentOps, true)},
		{"different-gamma", buildScene(scene.Color{R: 18, G: 22, B: 30, A: 255}, nil, scene.TextParams{Contrast: 0.25, GammaRatios: scene.GammaRatios(2.2)}, mixed, mixedOps, false)},
	}

	// Render all scenes through one reused Renderer so cross-frame cache
	// invalidation (TextParams, colors, backgrounds) is also exercised.
	var r Renderer
	defer r.Release()
	for _, tc := range scenes {
		t.Run(tc.name, func(t *testing.T) {
			r.Invalidate()
			r.Render(tc.s)
			want := referenceGlyphs(tc.s)
			if !bytes.Equal(r.Image.Pix, want.Pix) {
				for i := range want.Pix {
					if r.Image.Pix[i] != want.Pix[i] {
						t.Fatalf("byte %d (px %d,%d ch %d): got %d, want %d",
							i, (i/4)%tc.s.Width, (i/4)/tc.s.Width, i%4, r.Image.Pix[i], want.Pix[i])
					}
				}
			}
		})
	}
}

func TestGlyphCacheLazyAllocationAndSteadyAllocs(t *testing.T) {
	atlas := makeGlyphAtlas(14, 22)
	// Uncorrected opaque glyphs must not allocate glyphCache.
	plain := &scene.Scene{
		Width:     64,
		Height:    32,
		Clear:     scene.Color{R: 255, G: 255, B: 255, A: 255},
		MaskAtlas: atlas,
		Glyphs:    []scene.Glyph{{X: 4, Y: 4, UW: 14, VH: 22, Color: scene.Color{R: 20, G: 20, B: 20, A: 255}}},
		Ops:       []scene.Op{{Kind: scene.OpGlyphs, Start: 0, End: 1}},
	}
	var r renderer
	r.render(NewImage(64, 32), plain, image.Rect(0, 0, 64, 32), []image.Rectangle{{Max: image.Pt(64, 32)}}, 0, 1, nil, nil)
	if r.glyphCache != nil {
		t.Fatal("uncorrected opaque glyphs allocated glyphCache")
	}

	// Corrected glyphs reuse glyphCache with zero steady-state allocations.
	s := makeParagraphScene(false, scene.TextParams{Contrast: 0.5, GammaRatios: scene.GammaRatios(1.8)}, scene.Color{R: 235, G: 240, B: 245, A: 255})
	var rr Renderer
	defer rr.Release()
	rr.Render(s)
	allocs := testing.AllocsPerRun(5, func() {
		rr.Invalidate()
		rr.Render(s)
	})
	if allocs > 0 {
		t.Fatalf("steady-state corrected glyph render allocated %.1f times/op, want 0", allocs)
	}

	// Generation wraparound (uint8) must clear stale tags cleanly.
	var c glyphBlendCache
	c.prepare(scene.Color{R: 255, A: 255}, true, 0, scene.TextParams{})
	c.tag[42] = c.gen
	for range 260 {
		c.bump()
	}
	if c.gen == 0 || c.tag[42] == c.gen {
		t.Fatalf("after wraparound: gen=%d tag[42]=%d", c.gen, c.tag[42])
	}
}

func makeParagraphScene(gradient bool, tp scene.TextParams, col scene.Color) *scene.Scene {
	const w, h = 1080, 480
	atlas := makeGlyphAtlas(14, 22)
	s := &scene.Scene{
		Width:     w,
		Height:    h,
		Clear:     scene.Color{R: 18, G: 22, B: 30, A: 255},
		Text:      tp,
		MaskAtlas: atlas,
	}
	if gradient {
		s.Ops = append(s.Ops, scene.Op{
			Kind:     scene.OpFill,
			Rect:     scene.Rect{W: w, H: h},
			Paint:    scene.PaintLinear,
			Color:    scene.Color{R: 18, G: 24, B: 42, A: 255},
			Color2:   scene.Color{R: 64, G: 96, B: 140, A: 255},
			Gradient: [4]float32{0, 0, w, h},
		})
	}
	// 12 lines × 40 glyphs as separate OpGlyphs ops, like a UI screen of labels.
	for row := range 12 {
		start := int32(len(s.Glyphs))
		for colIdx := range 40 {
			s.Glyphs = append(s.Glyphs, scene.Glyph{
				X:     float32(24 + colIdx*16),
				Y:     float32(20 + row*36),
				UW:    14,
				VH:    22,
				Color: col,
			})
		}
		s.Ops = append(s.Ops, scene.Op{Kind: scene.OpGlyphs, Start: start, End: int32(len(s.Glyphs))})
	}
	return s
}

func BenchmarkGlyphsParagraph(b *testing.B) {
	tp := scene.TextParams{Contrast: 0.5, GammaRatios: scene.GammaRatios(1.8)}
	cases := []struct {
		name     string
		gradient bool
		tp       scene.TextParams
		col      scene.Color
	}{
		{"solid-corrected", false, tp, scene.Color{R: 235, G: 240, B: 245, A: 255}},
		{"gradient-corrected", true, tp, scene.Color{R: 235, G: 240, B: 245, A: 255}},
		{"solid-translucent", false, scene.TextParams{}, scene.Color{R: 235, G: 240, B: 245, A: 160}},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			s := makeParagraphScene(tc.gradient, tc.tp, tc.col)
			var r Renderer
			defer r.Release()
			r.Render(s)
			b.ReportAllocs()
			for b.Loop() {
				r.Invalidate()
				r.Render(s)
			}
		})
	}
}
