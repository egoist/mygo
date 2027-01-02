package raster

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/egoist/mygo/internal/scene"
)

func referenceBlendSpan(row []byte, x0, x1 int, c [4]float32, cov float32) {
	if x1 <= x0 {
		return
	}
	a := c[3] * cov
	if a <= 0 {
		return
	}
	px := [4]byte{to8(c[2] * cov), to8(c[1] * cov), to8(c[0] * cov), to8(a)}
	run := row[4*x0 : 4*x1]
	if px[3] == 255 {
		for i := 0; i < len(run); i += 4 {
			copy(run[i:i+4], px[:])
		}
		return
	}
	inv := 255 - uint32(px[3])
	for i := 0; i < len(run); i += 4 {
		p := run[i : i+4 : i+4]
		p[0] = over(px[0], p[0], inv)
		p[1] = over(px[1], p[1], inv)
		p[2] = over(px[2], p[2], inv)
		p[3] = over(px[3], p[3], inv)
	}
}

func TestOverPairExhaustive(t *testing.T) {
	// Verify every (src, dst, inv) triple across all 256×256×255 combinations
	// matches scalar over() bit-for-bit, both in the valid premultiplied
	// non-saturating path and in the saturating path.
	for inv := uint32(1); inv <= 255; inv++ {
		inv64 := uint64(inv)
		maxPremul := 255 - inv
		for src := range 256 {
			s := byte(src)
			s64 := uint64(s)
			srcLo := s64 | s64<<16 | s64<<32 | s64<<48
			srcHi := srcLo
			sat := uint32(src) > maxPremul
			for dst := 0; dst < 256; dst += 8 {
				var d uint64
				for k := range 8 {
					d |= uint64(dst+k) << (8 * k)
				}
				got := overPair(d, srcLo, srcHi, inv64, sat)
				gotSat := overPair(d, srcLo, srcHi, inv64, true)
				if got != gotSat {
					t.Fatalf("inv=%d src=%d dst=%d: sat=%v gave %#x, sat=true gave %#x", inv, src, dst, sat, got, gotSat)
				}
				for k := range 8 {
					want := over(s, byte(dst+k), inv)
					if b := byte(got >> (8 * k)); b != want {
						t.Fatalf("inv=%d src=%d dst=%d lane=%d: got %d, want %d", inv, src, dst+k, k, b, want)
					}
				}
			}
		}
	}
}

func TestBlendSpanMatchesScalar(t *testing.T) {
	colors := [][4]float32{
		{0, 0, 0, 0},
		{0.0001, 0.0001, 0.0001, 0.0001}, // rounds to 0 in 8-bit
		{0.1, 0.2, 0.3, 0.5},
		{0.4, 0.6, 0.8, 0.996},
		{0.9, 0.95, 1.0, 0.5}, // super-bright channels > alpha (tests saturation)
		{1, 1, 1, 1},          // opaque
	}
	covs := []float32{0, 0.001, 0.25, 0.5, 1}
	widths := []int{0, 1, 2, 3, 4, 5, 7, 8, 9, 15, 16, 17, 63, 64, 65}
	patterns := []string{"uniform", "varying", "edges", "alternating"}

	for _, pat := range patterns {
		for _, w := range widths {
			for _, x0 := range []int{0, 1, 3} {
				total := x0 + w + 2
				base := make([]byte, 4*total)
				for i := range total {
					p := base[4*i : 4*i+4]
					switch pat {
					case "uniform":
						p[0], p[1], p[2], p[3] = 37, 99, 235, 255
					case "varying":
						p[0] = byte((i*17 + 13) & 0xff)
						p[1] = byte((i*31 + 7) & 0xff)
						p[2] = byte((i*53 + 29) & 0xff)
						p[3] = byte((i*71 + 251) & 0xff)
					case "edges":
						vals := [...]byte{0, 1, 127, 128, 254, 255}
						p[0] = vals[i%len(vals)]
						p[1] = vals[(i+1)%len(vals)]
						p[2] = vals[(i+2)%len(vals)]
						p[3] = vals[(i+3)%len(vals)]
					case "alternating":
						if i%3 == 0 {
							p[0], p[1], p[2], p[3] = 250, 251, 252, 255
						} else {
							p[0], p[1], p[2], p[3] = 10, 20, 30, 200
						}
					}
				}
				for _, c := range colors {
					for _, cov := range covs {
						got := append([]byte(nil), base...)
						want := append([]byte(nil), base...)
						blendSpan(got, x0, x0+w, c, cov)
						referenceBlendSpan(want, x0, x0+w, c, cov)
						if !bytes.Equal(got, want) {
							for i := range got {
								if got[i] != want[i] {
									t.Fatalf("pat=%s w=%d x0=%d c=%v cov=%g byte=%d: got %d, want %d",
										pat, w, x0, c, cov, i, got[i], want[i])
								}
							}
						}
					}
				}
			}
		}
	}
}

func BenchmarkBlendSpan(b *testing.B) {
	c := scene.Color{R: 255, G: 255, B: 255, A: 48}.Premul(1)
	for _, kind := range []string{"uniform", "varying"} {
		for _, w := range []int{8, 64, 512, 1920} {
			b.Run(fmt.Sprintf("%s/%d", kind, w), func(b *testing.B) {
				row := make([]byte, 4*w)
				for i := range w {
					if kind == "uniform" {
						row[4*i], row[4*i+1], row[4*i+2], row[4*i+3] = 24, 28, 36, 255
					} else {
						row[4*i] = byte(i * 3)
						row[4*i+1] = byte(i * 5)
						row[4*i+2] = byte(i * 7)
						row[4*i+3] = 255
					}
				}
				b.SetBytes(int64(4 * w))
				b.ReportAllocs()
				for b.Loop() {
					blendSpan(row, 0, w, c, 1)
				}
			})
		}
	}
}

func BenchmarkBlendSpanScene(b *testing.B) {
	s := &scene.Scene{Width: 1080, Height: 1920, Clear: scene.Color{R: 18, G: 22, B: 30, A: 255}}
	for row := range 6 {
		for col := range 2 {
			s.Ops = append(s.Ops, scene.Op{
				Kind:  scene.OpFill,
				Rect:  scene.Rect{X: float32(24 + col*520), Y: float32(24 + row*310), W: 500, H: 280},
				Radii: [4]float32{20, 20, 20, 20},
				Color: scene.Color{R: 255, G: 255, B: 255, A: 24},
			})
		}
	}
	s.Ops = append(s.Ops, scene.Op{
		Kind:  scene.OpFill,
		Rect:  scene.Rect{W: 1080, H: 1920},
		Color: scene.Color{R: 0, G: 0, B: 0, A: 96},
	})
	var r Renderer
	defer r.Release()
	r.Render(s)
	b.ReportAllocs()
	for b.Loop() {
		r.Invalidate()
		r.Render(s)
	}
}
