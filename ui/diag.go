package ui

import (
	"bytes"
	"fmt"
	"hash/fnv"
	"math"
	"reflect"
	"strings"

	"github.com/egoist/mygo/internal/scene"
	"github.com/egoist/mygo/internal/text"
)

// Diagnostics of a flaky test, not to be merged.

// DiagLook is all that makes a Tester's picture.
type DiagLook struct {
	Pix     []byte
	w       int
	ops     []scene.Op
	glyphs  []scene.Glyph
	bits    []uint64
	params  scene.TextParams
	state   string
	layouts map[string][]text.Glyph
	system  *text.System
}

func (t *Tester) DiagLook() *DiagLook {
	img := t.Image()
	s := t.h.last
	d := &DiagLook{Pix: img.Pix, w: img.Rect.Dx(), ops: append([]scene.Op(nil), s.Ops...), glyphs: append([]scene.Glyph(nil), s.Glyphs...),
		params: s.Text, state: t.e.text.DiagState(), layouts: t.e.text.DiagLayouts(), system: t.e.text}
	for _, g := range d.glyphs {
		a := s.MaskAtlas
		if g.Colored || g.Subpixel {
			a = s.ColorAtlas
		}
		h := fnv.New64a()
		for y := range int(g.VH) {
			i := ((int(g.V)+y)*a.W + int(g.U)) * a.BPP
			h.Write(a.Pix[i : i+int(g.UW)*a.BPP])
		}
		d.bits = append(d.bits, h.Sum64())
	}
	return d
}

// DiagCompare tells where two looks differ, "" when they do not.
func DiagCompare(a, b *DiagLook) string {
	if bytes.Equal(a.Pix, b.Pix) {
		return ""
	}
	var out strings.Builder
	n, most := 0, 0
	x0, y0, x1, y1 := math.MaxInt, math.MaxInt, -1, -1
	rows := map[int]int{}
	if len(a.Pix) == len(b.Pix) {
		for i := 0; i < len(a.Pix); i += 4 {
			d := 0
			for k := range 4 {
				d = max(d, int(a.Pix[i+k])-int(b.Pix[i+k]), int(b.Pix[i+k])-int(a.Pix[i+k]))
			}
			if d > 0 {
				n++
				most = max(most, d)
				x, y := i/4%a.w, i/4/a.w
				x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
				rows[y]++
			}
		}
	}
	fmt.Fprintf(&out, "%d of %d pixels differ by at most %d, in (%d,%d)-(%d,%d), %d rows\n", n, len(a.Pix)/4, most, x0, y0, x1, y1, len(rows))
	fmt.Fprintf(&out, "ops %d, %d; glyphs %d, %d; params %+v, %+v\n", len(a.ops), len(b.ops), len(a.glyphs), len(b.glyphs), a.params, b.params)
	shown := 0
	for i := range min(len(a.ops), len(b.ops)) {
		if x, y := a.ops[i], b.ops[i]; !reflect.DeepEqual(x, y) && shown < 12 {
			shown++
			fmt.Fprintf(&out, "op %d kind %v:\n  %+v\n  %+v\n", i, x.Kind, x, y)
		}
	}
	shown, places, bits := 0, 0, 0
	for i := range min(len(a.glyphs), len(b.glyphs)) {
		x, y := a.glyphs[i], b.glyphs[i]
		x.U, x.V, y.U, y.V = 0, 0, 0, 0
		moved, other := x != y, a.bits[i] != b.bits[i]
		if moved {
			places++
		}
		if other {
			bits++
		}
		if (moved || other) && shown < 40 {
			shown++
			fmt.Fprintf(&out, "glyph %d moved %v other bits %v:\n  %+v\n  %+v\n", i, moved, other, x, y)
		}
	}
	fmt.Fprintf(&out, "%d glyphs placed otherwise, %d with other bitmaps\n", places, bits)
	fmt.Fprintf(&out, "same system: %v\nA: %sB: %s", a.system == b.system, a.state, b.state)
	shown = 0
	for k, g := range a.layouts {
		h, ok := b.layouts[k]
		if !ok {
			continue
		}
		if len(g) != len(h) {
			fmt.Fprintf(&out, "layout %s: %d and %d glyphs\n", k, len(g), len(h))
			continue
		}
		for i := range g {
			if g[i].X != h[i].X || g[i].Y != h[i].Y || g[i].ID != h[i].ID || g[i].Advance != h[i].Advance || g[i].Size != h[i].Size {
				if shown++; shown < 25 {
					fmt.Fprintf(&out, "layout %s glyph %d: id %d,%d x %v,%v y %v,%v advance %v,%v font %s, %s\n", k, i, g[i].ID, h[i].ID, g[i].X, h[i].X, g[i].Y, h[i].Y, g[i].Advance, h[i].Advance,
						a.system.DiagFont(g[i].Font), b.system.DiagFont(h[i].Font))
				}
				break
			}
		}
	}
	fmt.Fprintf(&out, "%d layouts of both differ\n", shown)
	return out.String()
}
