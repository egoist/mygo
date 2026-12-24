//go:build linux && !android

package drm

import (
	"encoding/binary"
	"image"
	"math"
	"testing"
)

// frame returns a w×h frame of stride 4w whose pixels hold 1+y*w+x, plus
// base.
func testFrame(w, h int, base uint32) []byte {
	pix := make([]byte, 4*w*h)
	for y := range h {
		for x := range w {
			binary.LittleEndian.PutUint32(pix[4*(y*w+x):], base+uint32(1+y*w+x))
		}
	}
	return pix
}

func pixelAt(mem []byte, pitch, x, y int) uint32 {
	return binary.LittleEndian.Uint32(mem[y*pitch+4*x:])
}

func TestExactDIPs(t *testing.T) {
	for _, scale := range []float64{1, 1.1, 1.2, 1.25, 1.5, 1.75, 2, 2.25, 2.5, 2.75, 3, 4} {
		for pix := 240; pix <= 3840; pix++ {
			w := exactDIPs(pix, scale)
			if got := int(math.Ceil(float64(float32(w) * float32(scale)))); got != pix {
				t.Fatalf("scale %v: %d pixels are %v DIPs, which make %d pixels", scale, pix, w, got)
			}
		}
	}
}

func TestRotateAndStaleBlit(t *testing.T) {
	const pw, ph = 6, 4
	for _, rot := range []int{0, 90, 180, 270} {
		g := geometry{panelW: pw, panelH: ph, rot: rot}
		cw, ch := g.content()
		if rot%180 == 0 && (cw != pw || ch != ph) || rot%180 != 0 && (cw != ph || ch != pw) {
			t.Fatalf("%d: content %dx%d", rot, cw, ch)
		}
		src := testFrame(cw, ch, 0)
		dst := make([]byte, 4*pw*ph)
		blit(dst, 4*pw, src, 4*cw, g, image.Rect(0, 0, cw, ch))
		for y := range ch {
			for x := range cw {
				p := g.point(x, y)
				if got, want := pixelAt(dst, 4*pw, p.X, p.Y), uint32(1+y*cw+x); got != want {
					t.Fatalf("%d: content (%d,%d) at panel %v = %d, want %d", rot, x, y, p, got, want)
				}
				// A touch at that panel pixel's center lands on the content pixel.
				u, v := g.toContent((float64(p.X)+0.5)/pw, (float64(p.Y)+0.5)/ph)
				if int(u*float64(cw)) != x || int(v*float64(ch)) != y {
					t.Fatalf("%d: touch at %v is (%v,%v), want pixel (%d,%d)", rot, p, u*float64(cw), v*float64(ch), x, y)
				}
			}
		}
		// The top-left of the content goes clockwise around the panel.
		corner := map[int]image.Point{0: {0, 0}, 90: {pw - 1, 0}, 180: {pw - 1, ph - 1}, 270: {0, ph - 1}}[rot]
		if got := g.point(0, 0); got != corner {
			t.Errorf("%d: top-left at %v, want %v", rot, got, corner)
		}
		// Only the rectangle is written.
		clear(dst)
		r := image.Rect(1, 1, 3, 2)
		blit(dst, 4*pw, src, 4*cw, g, r)
		n := 0
		for i := 0; i < len(dst); i += 4 {
			if binary.LittleEndian.Uint32(dst[i:]) != 0 {
				n++
			}
		}
		if n != r.Dx()*r.Dy() {
			t.Errorf("%d: wrote %d pixels, want %d", rot, n, r.Dx()*r.Dy())
		}
		if got := g.toPanel(r); got.Dx()*got.Dy() != r.Dx()*r.Dy() || !g.point(1, 1).In(got) {
			t.Errorf("%d: toPanel(%v) = %v", rot, r, got)
		}
	}
}

func TestDumbStaleRects(t *testing.T) {
	c := newFakeCard(t)
	g := geometry{panelW: 16, panelH: 8}
	p, err := newDumbPresenter(c, g)
	if err != nil {
		t.Fatal(err)
	}
	full := image.Rect(0, 0, 16, 8)
	present := func(pix []byte, damage ...image.Rectangle) (uint32, bool) {
		t.Helper()
		if err := p.Begin(); err != nil {
			t.Fatal(err)
		}
		p.Damage(pix, 64, 16, 8, damage)
		fb, dirty, err := p.Finish()
		if err != nil {
			t.Fatal(err)
		}
		if dirty {
			p.Shown()
		}
		return fb, dirty
	}
	check := func(fb uint32, want []byte) {
		t.Helper()
		for y := range 8 {
			for x := range 16 {
				if got, w := pixelAt(c.mem[fb], 64, x, y), pixelAt(want, 64, x, y); got != w {
					t.Fatalf("fb %d (%d,%d) = %d, want %d", fb, x, y, got, w)
				}
			}
		}
	}

	one := testFrame(16, 8, 0)
	// A new buffer is stale whole, whatever the damage says.
	first, dirty := present(one, image.Rect(0, 0, 1, 1))
	if !dirty {
		t.Fatal("the first frame is not dirty")
	}
	check(first, one)

	two := testFrame(16, 8, 0)
	copy(two[0:8], testFrame(2, 1, 1000))
	second, _ := present(two, image.Rect(0, 0, 2, 1))
	if second == first {
		t.Fatal("the frame went into the front buffer")
	}
	check(second, two)

	// The first buffer missed two's change, and takes it with three's.
	three := append([]byte(nil), two...)
	copy(three[7*64:7*64+4], testFrame(1, 1, 2000))
	third, _ := present(three, image.Rect(0, 7, 1, 8))
	if third != first {
		t.Fatal("buffers do not alternate")
	}
	check(third, three)

	// pix is copied at once: changing it after changes no buffer.
	keep := append([]byte(nil), three...)
	clear(three)
	check(third, keep)

	// No damage: nothing to show.
	if _, dirty := present(keep); dirty {
		t.Error("a frame without damage is dirty")
	}
	// Damage beyond the frame is clipped.
	present(keep, image.Rect(-5, -5, 100, 100))

	p.MarkAllStale()
	four := testFrame(16, 8, 3000)
	fb, _ := present(four, image.Rect(0, 0, 1, 1))
	check(fb, four)
	_ = full

	p.Close()
	if len(c.mem) != 0 || len(c.dumbs) != 0 {
		t.Errorf("Close leaves %d framebuffers and %d buffers", len(c.mem), len(c.dumbs))
	}
}

func TestDumbSmallerFrame(t *testing.T) {
	c := newFakeCard(t)
	p, err := newDumbPresenter(c, geometry{panelW: 16, panelH: 8, rot: 90})
	if err != nil {
		t.Fatal(err)
	}
	// A frame of another size than the panel is clipped, never read past.
	for _, size := range [][2]int{{4, 4}, {100, 100}} {
		w, h := size[0], size[1]
		p.Damage(testFrame(w, h, 0), 4*w, w, h, []image.Rectangle{image.Rect(0, 0, 100, 100)})
		if _, dirty, err := p.Finish(); err != nil || !dirty {
			t.Fatal(dirty, err)
		}
		p.Shown()
	}
}

func TestRotateMultiTile(t *testing.T) {
	// Non-multiple of blitTile (32) exercises full tiles and partial edge tiles.
	const pw, ph = 73, 51
	for _, rot := range []int{0, 90, 180, 270} {
		g := geometry{panelW: pw, panelH: ph, rot: rot}
		cw, ch := g.content()
		src := testFrame(cw, ch, 0)
		dst := make([]byte, 4*pw*ph)
		// Full frame and a sub-rect crossing tile boundaries.
		for _, r := range []image.Rectangle{
			image.Rect(0, 0, cw, ch),
			image.Rect(17, 13, cw-11, ch-9),
		} {
			clear(dst)
			blit(dst, 4*pw, src, 4*cw, g, r)
			for y := range ch {
				for x := range cw {
					p := g.point(x, y)
					want := uint32(0)
					if image.Pt(x, y).In(r) {
						want = uint32(1 + y*cw + x)
					}
					if got := pixelAt(dst, 4*pw, p.X, p.Y); got != want {
						t.Fatalf("%d° rect %v: content (%d,%d) at panel %v = %d, want %d", rot, r, x, y, p, got, want)
					}
				}
			}
		}
	}
}

func TestAddRectsCoalescing(t *testing.T) {
	r := image.Rect(10, 10, 50, 50)
	if got := addRects(nil, r, r); len(got) != 1 || got[0] != r {
		t.Fatalf("duplicate rects = %v, want [%v]", got, r)
	}
	inner := image.Rect(20, 20, 30, 30)
	if got := addRects(nil, r, inner); len(got) != 1 || got[0] != r {
		t.Fatalf("contained rect = %v, want [%v]", got, r)
	}
	if got := addRects(nil, inner, r); len(got) != 1 || got[0] != r {
		t.Fatalf("absorbing rect = %v, want [%v]", got, r)
	}
	// Adjacent strips with matching width merge without inflating area.
	a, b := image.Rect(0, 0, 100, 10), image.Rect(0, 10, 100, 20)
	if got := addRects(nil, a, b); len(got) != 1 || got[0] != image.Rect(0, 0, 100, 20) {
		t.Fatalf("adjacent strips = %v", got)
	}
	// Crossing thin bars must not merge into a huge bounding box.
	hBar, vBar := image.Rect(0, 50, 100, 52), image.Rect(50, 0, 52, 100)
	if got := addRects(nil, hBar, vBar); len(got) != 2 {
		t.Fatalf("crossing bars merged to %v, want 2 rects", got)
	}
}

func TestExactDIPsExtremeScales(t *testing.T) {
	for _, scale := range []float64{0, -1, math.NaN(), math.Inf(1), 1e39, 1e-39} {
		got := exactDIPs(1920, scale)
		if math.IsNaN(got) || math.IsInf(got, 0) || got < 0 {
			t.Errorf("exactDIPs(1920, %v) = %v, want finite non-negative", scale, got)
		}
	}
}

func BenchmarkBlit(b *testing.B) {
	for _, tc := range []struct {
		name      string
		w, h, rot int
	}{
		{"1080p_0", 1920, 1080, 0},
		{"1080p_90", 1080, 1920, 90},
		{"1080p_180", 1920, 1080, 180},
		{"1080p_270", 1080, 1920, 270},
		{"portrait_2246x1080_90", 2246, 1080, 90},
	} {
		b.Run(tc.name, func(b *testing.B) {
			g := geometry{panelW: tc.w, panelH: tc.h, rot: tc.rot}
			cw, ch := g.content()
			src := make([]byte, cw*ch*4)
			dst := make([]byte, tc.w*tc.h*4)
			r := image.Rect(0, 0, cw, ch)
			b.ResetTimer()
			b.SetBytes(int64(cw * ch * 4))
			for range b.N {
				blit(dst, tc.w*4, src, cw*4, g, r)
			}
		})
	}
}

func BenchmarkDumbDamageRepeat(b *testing.B) {
	c := newFakeCard(&testing.T{})
	g := geometry{panelW: 2246, panelH: 1080, rot: 90}
	cw, ch := g.content()
	p, err := newDumbPresenter(c, g)
	if err != nil {
		b.Fatal(err)
	}
	defer p.Close()
	src := make([]byte, cw*ch*4)
	rects := []image.Rectangle{image.Rect(0, 0, cw, ch)}
	// Warm both buffers.
	for range 2 {
		_ = p.Begin()
		p.Damage(src, cw*4, cw, ch, rects)
		_, _, _ = p.Finish()
		p.Shown()
	}
	b.ResetTimer()
	b.ReportAllocs()
	for range b.N {
		_ = p.Begin()
		p.Damage(src, cw*4, cw, ch, rects)
		_, _, _ = p.Finish()
		p.Shown()
	}
}
