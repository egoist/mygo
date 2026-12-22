package ui

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/style"
)

// The rows of a List and the cells of a GridView are as far apart as Gap,
// GapX and GapY say, from the start and as they change, the grid with as
// many columns as then fit.
func TestListAndGridGaps(t *testing.T) {
	items := []int{0, 1, 2, 3, 4, 5, 6, 7}
	look := NewSignal(style.Gap(8))
	tt := NewTester(func() {
		Row().Style(style.Height(style.Fill)).Children(func() {
			follow := style.Dynamic(func() style.Attr { return look.Get() })
			List(items, self, func(i int, r ListRow) {
				Box().Label(fmt.Sprint("row ", i)).Style(style.Height(20), style.Width(style.Fill))
			}).Style(style.Width(100), style.Height(300), style.Padding(0), follow).RowStyle(style.Padding(0))
			GridView(items, self, func(i int, r ListRow) {
				Box().Label(fmt.Sprint("cell ", i)).Style(style.Height(style.Fill), style.Width(style.Fill))
			}).CellSize(60, 40).Style(style.Width(250), style.Height(300), style.Padding(0), follow)
		})
	}, 400, 300)
	for _, c := range []struct {
		name string
		look style.Attr
		x, y float32
		cols int
	}{
		{"Gap 8", style.Gap(8), 8, 8, 3},
		{"Gap 20", style.Gap(20), 20, 20, 3},
		{"GapX and GapY", style.Of(style.GapX(4), style.GapY(30)), 4, 30, 3},
		{"GapX over Gap", style.Of(style.Gap(10), style.GapX(0)), 0, 10, 4},
		{"GapY over Gap", style.Of(style.Gap(10), style.GapY(0)), 10, 0, 3},
		{"a gap that takes a column", style.Of(style.Gap(8), style.GapX(80)), 80, 8, 2},
		{"Gap 8 again", style.Gap(8), 8, 8, 3},
	} {
		look.Set(c.look)
		tt.Frame()
		if got := box(t, tt, "row 1").Y - box(t, tt, "row 0").Y - 20; got != c.y {
			t.Errorf("%s: the list's rows are %v apart, not %v", c.name, got, c.y)
		}
		// The cells pad their content by 6.
		a, b, below := box(t, tt, "cell 0"), box(t, tt, "cell 1"), box(t, tt, fmt.Sprint("cell ", c.cols))
		if got := b.X - a.X - a.W - 12; absf(got-c.x) > 0.01 {
			t.Errorf("%s: the grid's cells are %v apart, not %v", c.name, got, c.x)
		}
		if got := below.Y - a.Y - 40; got != c.y || below.X != a.X {
			t.Errorf("%s: cell %d at %v is not below cell 0 at %v, %v between", c.name, c.cols, below, a, c.y)
		}
	}
}
