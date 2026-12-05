package ui

import (
	"testing"

	"github.com/egoist/mygo/style"
)

// A List, a Tree, a GridView, a Table and a ScrollView are as high as
// what they hold where their parent has the room, as before 1.0: an app
// grows them to fill it.
func TestCollectionsGrowOnlyWhenTold(t *testing.T) {
	rows := func(i int, _ ListRow) { Box().Style(style.Height(20)).Children(func() { Textf("row %d", i) }) }
	for _, tc := range []struct {
		name string
		make func(grow bool) Element
		want float32
	}{
		{"List", func(grow bool) Element {
			l := List(ints(3), self, rows).RowStyle(style.Padding(0)).Label("it")
			if grow {
				l.Style(style.Grow(1))
			}
			return l.Element
		}, 60},
		{"Tree", func(grow bool) Element {
			l := Tree(ints(3), self, func(int) []int { return nil }, func(i int, _ TreeRow) {
				Box().Style(style.Height(20)).Children(func() { Textf("row %d", i) })
			}).RowHeight(20).Label("it")
			if grow {
				l.Style(style.Grow(1))
			}
			return l.Element
		}, 60},
		{"GridView", func(grow bool) Element {
			g := GridView(ints(3), self, rows).CellSize(100, 20).Label("it").Style(style.Padding(0), style.Gap(0))
			if grow {
				g.Style(style.Grow(1))
			}
			return g.Element
		}, 20},
		{"ScrollView", func(grow bool) Element {
			s := ScrollView().Label("it").Children(func() { Box().Style(style.Height(60)) })
			if grow {
				s.Style(style.Grow(1))
			}
			return s
		}, 60},
	} {
		for _, grow := range []bool{false, true} {
			tt := NewTester(func() {
				Column().Style(style.Width(300), style.Height(400)).Children(func() {
					tc.make(grow)
				})
			}, 300, 400)
			want := tc.want
			if grow {
				want = 400
			}
			if a, ok := tt.AccessNamed("it"); !ok || a.Bounds.H != want {
				t.Errorf("%s, grown %v: %v high, want %v", tc.name, grow, a.Bounds.H, want)
			}
		}
	}
	// A table: its header, and its rows.
	tt := NewTester(func() {
		Column().Style(style.Width(300), style.Height(400)).Children(func() {
			Table(ints(3), self, []TableColumn{{Title: "Name"}}, func(i, _ int) { Textf("row %d", i) }).Label("table")
			Text("below")
		})
	}, 300, 400)
	last, below := textBox(tt, "row 2"), textBox(tt, "below")
	if below.Y > last.Y+last.H+tableRowHeight {
		t.Errorf("a table of 3 rows ends at %v: grown, its last row at %v", below.Y, last.Y)
	}
}
