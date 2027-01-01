package scene

import "testing"

func TestDrawsIn(t *testing.T) {
	fill := func(x, y, w, h float32) Op {
		return Op{Kind: OpFill, Rect: Rect{X: x, Y: y, W: w, H: h}, Color: Color{A: 255}}
	}
	clip := func(x, y, w, h float32) Op { return Op{Kind: OpPushClip, Rect: Rect{X: x, Y: y, W: w, H: h}} }
	in := Rect{X: 100, Y: 100, W: 50, H: 20}
	for _, c := range []struct {
		name string
		ops  []Op
		want bool
	}{
		{"nothing", nil, false},
		{"over it", []Op{fill(140, 110, 30, 30)}, true},
		{"next to it", []Op{fill(150, 100, 30, 30)}, false},
		{"a shadow", []Op{{Kind: OpShadow, Rect: Rect{X: 90, Y: 125, W: 50, H: 20}, Blur: 20}}, false},
		{"clipped away", []Op{clip(0, 0, 90, 300), fill(0, 0, 400, 400), {Kind: OpPopClip}}, false},
		{"after the clip", []Op{clip(0, 0, 90, 300), {Kind: OpPopClip}, fill(0, 0, 400, 400)}, true},
		{"after the frame's own clip", []Op{{Kind: OpPopClip}, fill(0, 0, 400, 400)}, true},
	} {
		s := &Scene{Ops: append([]Op{fill(0, 0, 400, 400)}, c.ops...)}
		if got := s.DrawsIn(1, len(s.Ops), in); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	s := &Scene{Ops: []Op{fill(0, 0, 10, 10), fill(0, 0, 10, 10), fill(100, 100, 10, 10)}}
	if s.DrawsIn(1, 2, in) {
		t.Error("what draws after the last operation asked about counts")
	}
}
