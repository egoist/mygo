package editor

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/internal/rope"
)

func TestDiffWrapBounds(t *testing.T) {
	var v view
	v.setStyle(Font{}, 0, 1, 4)
	v.text = rope.New(strings.Repeat("a\tb\n中文 text\n"+strings.Repeat("x", 260)+"\n", 50))
	var c diffWrapBounds
	for _, width := range []float32{500, 30, 31, 32, 40, 49, 90, 500} {
		v.setWrap(true, width)
		s := c.scratch(&v)
		for i := range 3 {
			v.wrapLineNow(i, &s)
			l := lineLayout{n: i, start: v.text.LineStart(i), text: v.text.Line(i)}
			v.display(&l)
			if got, want := v.heights.wraps.rows(i), len(v.wrapBreaks(l.disp, nil, false))+1; got != want {
				t.Fatalf("line %d width %v got %d rows, want %d", i, width, got, want)
			}
		}
	}
	if len(c.upper) == 0 || c.upper[0] != 6 || c.upper[1] != 0 || c.upper[2] != 0 {
		t.Fatalf("unexpected bounds %v", c.upper)
	}
	v.tabSize = 8
	if c.scratch(&v).bounds[0] != 0 {
		t.Fatal("old tab width retained")
	}
	v.setWrap(true, 110)
	s := c.scratch(&v)
	v.wrapLineNow(0, &s)
	if s.bounds[0] != 10 {
		t.Fatal("missing bound after resize")
	}
	v.text = rope.New(strings.Repeat("different\n", 150))
	if c.scratch(&v).bounds[0] != 0 {
		t.Fatal("old text retained")
	}
	v.inlays = []inlay{{}}
	if c.scratch(&v).bounds != nil {
		t.Fatal("inlays must disable short-line reuse")
	}
	v.inlays = nil
	v.repls = []Replacement{{}}
	if c.scratch(&v).bounds != nil {
		t.Fatal("replacements must disable short-line reuse")
	}
}
