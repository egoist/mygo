package editor

import (
	"math"
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestSelectedWhitespaceAcrossWraps(t *testing.T) {
	src := strings.Repeat("a b c d e f g h ", 18)
	theme := DefaultTheme(ui.LightTheme())
	theme.Whitespace = style.Hex("#ff00ff")
	st := &State{
		Buffer: NewBuffer(src), Theme: theme, NoActiveLine: true, CursorShape: CursorNone,
		Whitespace: WhitespaceSelection, SoftWrap: true, WrapColumn: 20,
	}
	tt := newViewTest(st, 600, 420)
	defer tt.Close()
	st.SetInlays([]Inlay{{Offset: 5, Text: "hint ", Suffix: true}})
	st.SetReplacements([]Replacement{{Start: 9, End: 10, Text: "replacement"}})
	tt.Frame()
	l := st.ed.view.line(0)
	if len(l.rows) < 3 {
		t.Fatal("fixture did not wrap")
	}

	// Disjoint forward and reversed selections, carets, and a selection
	// crossing the first wrap boundary.
	var many []Selection
	for i := 1; i < len(src); i += 4 {
		if i%8 == 1 {
			many = append(many, Selection{Anchor: i + 1, Head: i})
		} else {
			many = append(many, Selection{Anchor: i, Head: i + 1})
		}
	}
	seam := l.fromDisp(l.rows[1].from)
	many = append(many, Selection{Anchor: seam - 3, Head: seam + 3}, Selection{Anchor: 3, Head: 3})
	for _, selections := range [][]Selection{
		{{Anchor: seam - 3, Head: seam + 3}}, many,
	} {
		st.SetSelections(selections...)
		st.ScrollTo(0)
		tt.Frame()
		ed := &st.ed
		l = ed.view.line(0)
		img := tt.Image()
		sels := st.Selections()
		marked, unmarked := 0, 0
		for ri := range l.rows {
			row := &l.rows[ri]
			oy := ed.r.Y + float32(ed.rowTop(0)-ed.scrollY) + float32(ri)*l.rowHeight + l.rowHeight/2
			cy := int(math.Round(float64(oy)))
			if cy < 2 || cy >= img.Bounds().Dy()-2 {
				continue
			}
			a, b := l.fromDisp(row.from), l.fromDisp(row.to)
			for i := a; i < b; i++ {
				if src[i] != ' ' || l.replaced(i) {
					continue
				}
				da, db := l.dispSpan(i, i+1)
				if da < row.from || da >= row.to {
					continue
				}
				x0, x1 := ed.view.xOf(l, row, da), ed.view.xOf(l, row, db)
				cx := int(math.Round(float64(ed.r.X + ed.textX - ed.scrollX + (x0+x1)/2)))
				if cx < 2 || cx >= img.Bounds().Dx()-2 {
					continue
				}
				want := false
				for _, s := range sels {
					if s.Start() <= i && i < s.End() {
						want = true
						break
					}
				}
				got := false
				for y := cy - 1; y <= cy+1; y++ {
					for x := cx - 1; x <= cx+1; x++ {
						c := img.RGBAAt(x, y)
						got = got || int(c.R)-int(c.G) > 40 && int(c.B)-int(c.G) > 40
					}
				}
				if got != want {
					t.Fatalf("row %d, source byte %d: whitespace mark %v, want %v", ri, i, got, want)
				}
				if want {
					marked++
				} else {
					unmarked++
				}
			}
		}
		if marked == 0 || unmarked == 0 {
			t.Fatalf("fixture did not exercise selected and unselected whitespace (%d/%d)", marked, unmarked)
		}
	}
}
