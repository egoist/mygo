package ui

import (
	"image"
	"math"
	"runtime"
	"testing"

	"github.com/egoist/mygo/internal/text"
	"github.com/egoist/mygo/style"
)

// drawnInk returns the left and right of what img shows on white in rows
// [y0, y1), in pixels: of its pixels darker than light.
func drawnInk(img *image.RGBA, y0, y1 int, light uint8) (left, right int, ok bool) {
	b := img.Bounds()
	left, right = b.Max.X, 0
	for y := max(y0, 0); y < min(y1, b.Max.Y); y++ {
		for x := range b.Max.X {
			if c := img.RGBAAt(x, y); min(c.R, c.G, c.B) < light {
				left, right = min(left, x), max(right, x+1)
			}
		}
	}
	return left, right, left < right
}

// TestGlyphInk paints glyphs one at a time and compares the ink the
// picture shows between two heights with what Ink returns, at whole and
// fractional scales: glyphs with descenders and without, away from the
// start of their text, off its baseline as shaping puts marks, and in
// color. The system's rasterizer may move edges by a pixel, up or down
// too: Ink reaches no further than the ink of the rows and one more each
// side, and as far as that of the rows but one each side.
func TestGlyphInk(t *testing.T) {
	const x, y, width, height = 20, 80, 400, 120
	below, clear := 0, 0
	for _, size := range []float32{14, 48} {
		var glyphs []Glyph
		for _, s := range []string{"Hg,jyo", "کَسرِه", "😀"} {
			glyphs = append(glyphs, Shape(s, Font{Size: size})...)
		}
		// Shaping may leave every glyph on the baseline: these are not.
		for _, dy := range []float32{-12, 8} {
			g := glyphs[1]
			g.y = dy
			glyphs = append(glyphs, g)
		}
		for i, g := range glyphs {
			for _, scale := range []float32{1, 1.5, 2} {
				img := renderView(func() {
					Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(style.RGB(255, 255, 255))).Draw(func(p *Painter, r Rect) {
						p.Glyphs([]Glyph{g}, x, y, style.RGB(0, 0, 0))
					})
				}, width, height, scale)
				slack := 2/scale + size/inkEm
				for top := float32(-48); top < 24; top += 4 {
					left, right, ok := g.Ink(top, top+4)
					if g.y == 0 && top == 4 {
						if ok {
							below++
						} else {
							clear++
						}
					}
					r0, r1 := int((y+top)*scale), int((y+top+4)*scale)
					// A thin stroke between two pixels fills neither by half.
					l, r, some := drawnInk(img, r0-1, r1+1, 200)
					if ok && (!some || left < float32(l)/scale-x-slack || right > float32(r)/scale-x+slack) {
						t.Errorf("size %v, scale %v, glyph %d from %v to %v: ink from %v to %v, drawn from %v to %v (%v)",
							size, scale, i, top, top+4, left, right, float32(l)/scale-x, float32(r)/scale-x, some)
					}
					l, r, some = drawnInk(img, r0+1, r1-1, 128)
					if some && (!ok || left > float32(l)/scale-x+slack || right < float32(r)/scale-x-slack) {
						t.Errorf("size %v, scale %v, glyph %d from %v to %v: ink from %v to %v (%v), drawn at least from %v to %v",
							size, scale, i, top, top+4, left, right, ok, float32(l)/scale-x, float32(r)/scale-x)
					}
				}
			}
		}
	}
	if below == 0 || clear == 0 {
		t.Errorf("%d glyphs with ink below the baseline, %d without; want some of each", below, clear)
	}
}

// TestGlyphInkNone finds no ink in a space, past the glyph, or between
// heights that are none, and all of the glyph's between infinite ones.
func TestGlyphInkNone(t *testing.T) {
	inf, nan := float32(math.Inf(1)), float32(math.NaN())
	font := Font{Size: 20}
	space, g := Shape(" ", font)[0], Shape("g", font)[0]
	for _, k := range []struct {
		name        string
		g           Glyph
		top, bottom float32
	}{
		{"a space", space, -inf, inf},
		{"no glyph", Glyph{}, -inf, inf},
		{"above", g, -200, -100},
		{"below", g, 100, 200},
		{"far below", g, 1e30, 2e30},
		{"no height", g, -5, -5},
		{"upside down", g, 0, -5},
		{"NaN top", g, nan, 5},
		{"NaN bottom", g, -5, nan},
	} {
		if l, r, ok := k.g.Ink(k.top, k.bottom); ok || l != 0 || r != 0 {
			t.Errorf("%s: ink from %v to %v, %v; want none", k.name, l, r, ok)
		}
	}
	l, r, ok := g.Ink(-inf, inf)
	bl, br, bok := g.Ink(-5, 0)
	if !ok || !bok || l > bl || r < br {
		t.Errorf("all the ink of a g: from %v to %v, %v; between -5 and 0: from %v to %v, %v", l, r, ok, bl, br, bok)
	}
}

// TestGlyphInkUnderline finds the ink Core Text's underlines skip, which
// they leave out with their thickness each side: from the glyphs' outlines,
// so within a pixel of what Ink rasterizes, up and down too.
func TestGlyphInkUnderline(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("only Core Text's underlines skip ink")
	}
	const s = "HgHyHpHjH" // a piece of the line under each H
	for _, size := range []float32{14, 24, 60, 100} {
		sys := text.Shared()
		l := sys.Shape(text.Params{Text: s, Style: text.Style{Size: size}, NoWrap: true, KeepSpaces: true})
		line := &l.Lines[0]
		pieces := sys.Decorate(l, 0, 0, len(line.Glyphs), 0, 0, 1, text.Underline, text.LineStyle{})
		glyphs := Shape(s, Font{Size: size})
		if len(pieces) != 5 || len(glyphs) != len(s) {
			t.Fatalf("size %v: an underline of %q in %d pieces, %d glyphs", size, s, len(pieces), len(glyphs))
		}
		px, base := size/inkEm, sys.Baseline(line.Baseline)
		top, bottom := pieces[0].Top-base, pieces[0].Bottom-base
		for i := range 4 {
			g, thick := glyphs[2*i+1], bottom-top
			left, right := pieces[i].X1+thick, pieces[i+1].X0-thick
			if l, r, ok := g.Ink(top-px, bottom+px); !ok || l > left+px || r < right-px {
				t.Errorf("size %v, %q: ink from %v to %v (%v), the system's underline skips %v to %v", size, s[g.Cluster], l, r, ok, left, right)
			}
			if l, r, ok := g.Ink(top+px, bottom-px); ok && (l < left-px || r > right+px) {
				t.Errorf("size %v, %q: ink from %v to %v, the system's underline skips only %v to %v", size, s[g.Cluster], l, r, left, right)
			}
			if _, _, ok := glyphs[2*i].Ink(top, bottom); ok {
				t.Errorf("size %v: ink of an H under an underline it does not cut", size)
			}
		}
	}
}
