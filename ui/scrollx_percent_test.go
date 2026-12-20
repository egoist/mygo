package ui

import (
	"testing"

	sty "github.com/egoist/mygo/style"
)

// A column that scrolls sideways resolves a child's width in percent
// against the width it shows, as CSS does in an overflow-x box: a table
// Fill wide with a MinWidth spans the column in the frame it lays out, and
// only a MinWidth wider than the column makes it scroll.
func TestScrollXColumnResolvesPercentAgainstItsWidth(t *testing.T) {
	for _, least := range []float32{100, 500} {
		tt := NewTester(func() {
			Column().Style(sty.Width(300)).Children(func() {
				Column().Label("scroll").Style(sty.Width(sty.Fill), sty.Overflow(sty.ScrollX)).Children(func() {
					Column().Label("table").Style(sty.Width(sty.Fill), sty.MinWidth(least), sty.Shrink(0)).Children(func() {
						Row().Label("row").Style(sty.Width(sty.Fill)).Children(func() {
							Box().Style(sty.Basis(40), sty.Grow(1), sty.Height(20))
							Box().Style(sty.Basis(40), sty.Grow(3), sty.Height(20))
						})
					})
				})
			})
		}, 400, 200)
		want := max(least, 300)
		if table := tt.e.absRect(tt.find("table")); table.W != want {
			t.Errorf("MinWidth %v: the table is %v wide, want %v", least, table.W, want)
		}
		if row := tt.e.absRect(tt.find("row")); row.W != want {
			t.Errorf("MinWidth %v: its row is %v wide, want %v", least, row.W, want)
		}
		tt.Close()
	}
}

func TestScrollXColumnMeasuresAtPercentWidth(t *testing.T) {
	tt := NewTester(func() {
		Column().Style(sty.Width(220)).Children(func() {
			Column().Label("scroll").Style(sty.PaddingX(10), sty.Overflow(sty.ScrollX)).Children(func() {
				Column().Label("child").Style(sty.Width(sty.Percent(50)), sty.Shrink(0)).Children(func() {
					Text("A moderately long cell value that wraps when squeezed")
				})
			})
		})
	}, 300, 600)
	defer tt.Close()
	scroll, child := tt.e.absRect(tt.find("scroll")), tt.e.absRect(tt.find("child"))
	if child.W != 100 || scroll.H != child.H {
		t.Errorf("child %v by %v in a column %v high, want width 100 and equal heights", child.W, child.H, scroll.H)
	}
}
