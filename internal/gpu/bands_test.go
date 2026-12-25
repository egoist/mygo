package gpu

import (
	"testing"

	"github.com/egoist/mygo/internal/scene"
)

// TestBandFolding checks that addBands folds strips onto the frame's scissor
// rectangle with per-instance analytic clips (#4140), merging a shape's strips
// and stacked shadows into one batch, while falling back to hardware scissor
// for strips touching a rounded clip corner or when NoShareClips is set.
func TestBandFolding(t *testing.T) {
	r4 := scene.Uniform
	frame := Scissor{Right: 800, Bottom: 600}

	t.Run("stacked shadows fold into one batch", func(t *testing.T) {
		box := scene.Rect{X: 100, Y: 100, W: 600, H: 400}
		s := &scene.Scene{Width: 800, Height: 600, Ops: []scene.Op{
			{Kind: scene.OpShadow, Rect: scene.Rect{X: 100, Y: 101, W: 600, H: 400}, Radii: r4(16), Color: scene.Color{A: 40}, Blur: 4, Cast: box, CastRadii: r4(16)},
			{Kind: scene.OpShadow, Rect: scene.Rect{X: 100, Y: 108, W: 600, H: 400}, Radii: r4(16), Color: scene.Color{A: 40}, Blur: 24, Cast: box, CastRadii: r4(16)},
		}}
		b := Builder{Classes: true}
		defer b.Release()
		b.Build(s, nil)
		if len(b.Batches) != 1 {
			t.Fatalf("got %d batches, want 1", len(b.Batches))
		}
		if b.Batches[0].Scissor != frame {
			t.Errorf("batch scissor %v, want frame %v", b.Batches[0].Scissor, frame)
		}
		if b.Batches[0].Count != 8 {
			t.Errorf("batch count %d, want 8 strips", b.Batches[0].Count)
		}
		for i, in := range b.Instances {
			if in.Transform1[3] != 0 {
				t.Errorf("strip %d: clip mode %v, want 0 (analytic)", i, in.Transform1[3])
			}
			if in.ClipRadii != [4]float32{} {
				t.Errorf("strip %d: clip radii %v, want zero", i, in.ClipRadii)
			}
		}
	})

	t.Run("rounded clip interior folds", func(t *testing.T) {
		// A composer shadow sitting well away from the rounded pane clip's corners.
		pane := scene.Rect{X: 20, Y: 20, W: 760, H: 560}
		composer := scene.Rect{X: 60, Y: 400, W: 680, H: 120}
		s := &scene.Scene{Width: 800, Height: 600, Ops: []scene.Op{
			{Kind: scene.OpPushClip, Rect: pane, Radii: r4(16)},
			{Kind: scene.OpShadow, Rect: scene.Rect{X: 60, Y: 404, W: 680, H: 120}, Radii: r4(12), Color: scene.Color{A: 50}, Blur: 16, Cast: composer, CastRadii: r4(12)},
			{Kind: scene.OpPopClip},
		}}
		b := Builder{Classes: true}
		defer b.Release()
		b.Build(s, nil)
		if len(b.Batches) != 1 || b.Batches[0].Scissor != frame || b.Batches[0].Count != 4 {
			t.Fatalf("got %d batches (first scissor %v count %d), want 1 frame-scissored batch of 4 strips",
				len(b.Batches), b.Batches[0].Scissor, b.Batches[0].Count)
		}
	})

	t.Run("rounded clip corner falls back to scissor", func(t *testing.T) {
		// A border-only ring whose outer strips enter the rounded clip's corners.
		clipRect := scene.Rect{X: 20, Y: 20, W: 760, H: 560}
		s := &scene.Scene{Width: 800, Height: 600, Ops: []scene.Op{
			{Kind: scene.OpPushClip, Rect: clipRect, Radii: r4(30)},
			{Kind: scene.OpFill, Rect: clipRect, Radii: r4(12), Border: r4(2), BorderColor: scene.Color{R: 200, A: 255}},
			{Kind: scene.OpPopClip},
		}}
		b := Builder{Classes: true}
		defer b.Release()
		b.Build(s, nil)
		fallback := 0
		for _, bt := range b.Batches {
			if bt.Scissor != frame {
				fallback++
				for _, in := range b.Instances[bt.Start : bt.Start+bt.Count] {
					if in.ClipRadii != r4(30) {
						t.Errorf("fallback strip lost rounded clip radii: got %v, want %v", in.ClipRadii, r4(30))
					}
				}
			}
		}
		if fallback == 0 {
			t.Fatal("expected strips touching rounded clip corners to fall back to hardware scissor")
		}
	})

	t.Run("fractional rectangular clip preserves fractional edges", func(t *testing.T) {
		clipRect := scene.Rect{X: 19.5, Y: 19.25, W: 500.5, H: 400.75}
		s := &scene.Scene{Width: 800, Height: 600, Ops: []scene.Op{
			{Kind: scene.OpPushClip, Rect: clipRect},
			{Kind: scene.OpFill, Rect: scene.Rect{X: 20, Y: 20, W: 600, H: 500}, Radii: r4(12), Border: r4(2), BorderColor: scene.Color{R: 200, A: 255}},
			{Kind: scene.OpPopClip},
		}}
		b := Builder{Classes: true}
		defer b.Release()
		b.Build(s, nil)
		if len(b.Batches) != 1 || b.Batches[0].Scissor != frame {
			t.Fatalf("got %d batches (first scissor %v), want 1 frame-scissored batch", len(b.Batches), b.Batches[0].Scissor)
		}
		sawFractional := false
		for _, in := range b.Instances {
			if in.Clip[0] == 19.5 || in.Clip[1] == 19.25 {
				sawFractional = true
			}
		}
		if !sawFractional {
			t.Errorf("expected folded strip clips to preserve fractional edges of %v", clipRect)
		}
	})

	t.Run("NoShareClips disables folding", func(t *testing.T) {
		box := scene.Rect{X: 100, Y: 100, W: 600, H: 400}
		s := &scene.Scene{Width: 800, Height: 600, Ops: []scene.Op{
			{Kind: scene.OpFill, Rect: box, Radii: r4(12), Border: r4(2), BorderColor: scene.Color{R: 200, A: 255}},
		}}
		b := Builder{Classes: true, NoShareClips: true}
		defer b.Release()
		b.Build(s, nil)
		if len(b.Batches) < 4 {
			t.Fatalf("NoShareClips: got %d batches, want at least 4", len(b.Batches))
		}
		for _, bt := range b.Batches {
			if bt.Scissor == frame {
				t.Errorf("NoShareClips: batch unexpectedly used frame scissor %v", bt.Scissor)
			}
		}
	})
}
