package interp_test

import (
	"math"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/egoist/mygo/internal/shader"
	"github.com/egoist/mygo/internal/shaderir/interp"
)

const lastIntervalShader = `package main

var Stops [4]vec4

func Fragment(dst vec4, pos vec2) vec4 {
	result := vec4(-1)
	for i := 1; i < 4; i++ {
		a := Stops[i-1]
		b := Stops[i]
		if pos.x >= a.w && pos.x <= b.w {
			result = vec4(b.x)
		}
	}
	return result
}
`

func TestLastInterval(t *testing.T) {
	for _, tc := range []struct {
		name, replacement string
		want              float32
		reads             int
	}{
		{"last", "vec4(b.x)", 30, 0},
		{"dependency", "result + vec4(b.x)", 39, 0},
		{"texture", "image0At(vec2(0)) + vec4(b.x)", 31, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := strings.Replace(lastIntervalShader, "result = vec4(b.x)", "result = "+tc.replacement, 1)
			p, pg := compile(t, src)
			img := new(lastIntervalImage)
			in := &interp.Inputs{
				Uniforms: uniforms(p, map[string][]uint32{
					"Stops":                  f(0, 0, 0, 0, 10, 0, 0, 1, 20, 0, 0, 0, 30, 0, 0, 1),
					shader.ImageSizesUniform: f(1, 1),
				}),
				Images: []interp.Image{img},
			}
			for _, v := range []float32{0, .5, 1, -1, 2, float32(math.NaN())} {
				img.reads = 0
				expected, reads := float32(-1), 0
				if v >= 0 && v <= 1 {
					expected, reads = tc.want, tc.reads
				}
				got, ok := pg.Color(in, [4]float32{}, v, 0)
				if !ok || got[0] != expected || img.reads != reads {
					t.Fatalf("v=%v: got %v ok=%v reads=%d, want %v reads=%d", v, got, ok, img.reads, expected, reads)
				}
			}
		})
	}
}

type lastIntervalImage struct{ reads int }

func (*lastIntervalImage) Size() (int, int) { return 1, 1 }
func (i *lastIntervalImage) At(x, y int) [4]float32 {
	i.reads++
	return [4]float32{1, 0, 0, 1}
}

// Even a pure predicate or a partial write can make iteration order visible.
func TestLastIntervalKeepsDependentLoops(t *testing.T) {
	for _, tc := range []struct {
		name, from, to string
		want           [4]float32
	}{
		{"predicate", "pos.x >= a.w && pos.x <= b.w", "result.x >= a.w && result.x <= b.w", [4]float32{10, 10, 10, 10}},
		{"partial", "result = vec4(b.x)", "result.x = b.x", [4]float32{30, -1, -1, -1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := strings.Replace(lastIntervalShader, tc.from, tc.to, 1)
			p, pg := compile(t, source)
			in := &interp.Inputs{Uniforms: uniforms(p, map[string][]uint32{
				"Stops": f(0, 0, 0, -1, 10, 0, 0, 1, 20, 0, 0, 0, 30, 0, 0, 1),
			})}
			if got, ok := pg.Color(in, [4]float32{}, .5, 0); !ok || got != tc.want {
				t.Fatalf("got %v (ok=%t), want %v", got, ok, tc.want)
			}
		})
	}
}

func TestLastIntervalAgainstForwardScan(t *testing.T) {
	p, pg := compile(t, lastIntervalShader)
	rng := rand.New(rand.NewPCG(1, 2))
	for i := range 1024 {
		var stops [4][4]float32
		var words [16]uint32
		for j := range stops {
			stops[j] = [4]float32{float32(j), 0, 0, math.Float32frombits(rng.Uint32())}
			copy(words[j*4:], f(stops[j][:]...))
		}
		x := math.Float32frombits(rng.Uint32())
		want := float32(-1)
		for j := 1; j < len(stops); j++ {
			if x >= stops[j-1][3] && x <= stops[j][3] {
				want = stops[j][0]
			}
		}
		in := &interp.Inputs{Uniforms: uniforms(p, map[string][]uint32{"Stops": words[:]})}
		if got, ok := pg.Color(in, [4]float32{}, x, 0); !ok || got != ([4]float32{want, want, want, want}) {
			t.Fatalf("case %d: got %v (ok=%t), want %v", i, got, ok, want)
		}
	}
}
