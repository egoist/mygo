package ui

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/style"
)

// laSection is a header of 24 DIPs every 21 rows, which are 30 high.
func laSection(i int) bool { return i%21 == 0 }

func laSectionRow(i int, r ListRow) {
	if laSection(i) {
		Box().Style(style.Height(24), style.Background(style.RGB(200, 200, 200))).Children(func() {
			Textf("Section %d", i/21)
		})
		return
	}
	Box().Style(style.Height(30))
}

// Scrolled to a row, and moving the choice above the view, the row shows
// below its section's header pinned at the top, not under it.
func TestListRowsShowBelowThePinnedHeader(t *testing.T) {
	sel := NewSignal(300)
	var l *ListElement[int, int]
	tt := NewTester(func() {
		l = List(ints(2100), self, laSectionRow).Header(laSection).Select(sel).Style(laFlat).RowStyle(laFlat)
	}, 300, 400)
	l.ScrollTo(300, style.Start)
	tt.Frame()
	if r, _ := rowBox(l, 300); r.Y != 24 {
		t.Errorf("ScrollTo(300, Start) put it at %v, not under its section's header", r.Y)
	}
	tt.e.setFocus(l.id, true)
	for k := 1; k <= 5; k++ {
		tt.Key(0, KeyUp)
		if r, _ := rowBox(l, sel.Peek()); sel.Peek() != 300-k || r.Y < 24 {
			t.Fatalf("Up %d times: chose %d, at %v", k, sel.Peek(), r.Y)
		}
	}
}

// A click on the pinned header reaches it once, though rows come every
// frame.
func TestListPinnedHeaderHandlesAClickOnce(t *testing.T) {
	items := NewSignalFunc(ints(2100), nil)
	clicks := 0
	var l *ListElement[int, int]
	tt := NewTester(func() {
		l = List(items, self, func(i int, r ListRow) {
			if laSection(i) {
				Box().Style(style.Height(24), style.Background(style.RGB(200, 200, 200))).Children(func() {
					Textf("Section %d", i/21).OnClick(func() { clicks++ })
				})
				return
			}
			Box().Style(style.Height(30))
		}).Header(laSection).Style(laFlat).RowStyle(laFlat)
	}, 300, 400)
	l.ScrollTo(5*21+15, style.Start)
	tt.Frame()
	more := func() {
		items.Set(ints(len(items.Peek()) + 1))
		tt.Frame()
	}
	more()
	if err := tt.Click("Section 5"); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		more()
	}
	if clicks != 1 {
		t.Errorf("one click on the pinned header: %d", clicks)
	}
}

// Shown where it sticks, an element coming into view, as the focus does,
// leaves the offset; and what is attached to it goes where it sticks.
func TestStickyReveal(t *testing.T) {
	var scroller, cell, tip Element
	tt := NewTester(func() {
		scroller = Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Overflow(style.ScrollX), style.Margin(0, 20)).Children(func() {
			Row().Style(style.Width(600), style.NoShrink(true)).Children(func() {
				cell = Box().Style(style.Width(30), style.Height(30), style.NoShrink(true), style.Position(style.Sticky), style.Left(0))
				AttachTo(cell, Placement{EdgeMargin: -1}, func(panel Element) {
					tip = Box().Style(style.Width(50), style.Height(20))
				})
			})
		})
	}, 200, 100)
	scroller.ScrollTo(100, 0)
	tt.Frame()
	cell.ScrollIntoView(ScrollIntoViewOptions{})
	tt.Frame()
	x, _ := tt.e.scrollOffset(tt.e.x(scroller.node()))
	c := tt.e.shownBox(cell.node())
	if x != 100 || c.X != 20 {
		t.Errorf("revealing the cell stuck at the left scrolled to %v, the cell at %v", x, c.X)
	}
	if p := tt.e.shownBox(tip.node()); p.X != c.X || p.Y != c.Y+30 {
		t.Errorf("attached to the cell at %v, %v, at %v, %v", c.X, c.Y, p.X, p.Y)
	}
}

// Headers are not chosen by Shift-extending across them, Cmd+A, or
// type-ahead, in lists or tables choosing cells.
func TestListHeaderSkippedByRangeAllAndTypeAhead(t *testing.T) {
	names := []string{"Today", "alpha", "beta", "Yesterday", "gamma", "Add"}
	isHeader := func(i int) bool { return i == 0 || i == 3 || i == 5 }

	sel := NewSignal(-1)
	set := NewSet[int]()
	tt := NewTester(func() {
		List(ints(len(names)), self, func(i int, r ListRow) {
			Text(names[i])
		}).RowHeight(24).Select(sel).SelectMany(set).Header(isHeader).RowLabel(func(i int) string { return names[i] })
	}, 300, 300)

	tt.Click("alpha")
	tt.Key(Shift, KeyDown)
	tt.Key(Shift, KeyDown)
	if got := chosenKeys(set); !slices.Equal(got, []int{1, 2, 4}) {
		t.Errorf("Shift+Down across header chose %v, want [1 2 4]", got)
	}
	tt.Click("alpha")
	clickWith(tt, "gamma", Shift)
	if got := chosenKeys(set); !slices.Equal(got, []int{1, 2, 4}) {
		t.Errorf("Shift-click across header chose %v, want [1 2 4]", got)
	}
	tt.Key(Cmd, KeyA)
	if got := chosenKeys(set); !slices.Equal(got, []int{1, 2, 4}) {
		t.Errorf("Cmd+A with headers chose %v, want [1 2 4]", got)
	}
	// Type-ahead skips headers whose label matches ("Today", "Yesterday").
	tt.Click("alpha")
	tt.Key(0, KeyT)
	if sel.Peek() != 1 || !slices.Equal(chosenKeys(set), []int{1}) {
		t.Errorf("type-ahead 't' matched header: sel %d, set %v", sel.Peek(), chosenKeys(set))
	}

	// Table with CellSelect and RowHeader "#" select-all also excludes headers.
	tset := NewSet[int]()
	cells := NewSignal(ColumnRange{})
	cols := []TableColumn{{Title: "#", RowHeader: true, Width: 36, Fixed: true}, {Title: "Name"}}
	t2 := NewTester(func() {
		Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			Table(ints(len(names)), self, cols, func(row, col int) {
				if isHeader(row) && col == 0 || !isHeader(row) && col == 1 {
					Text(names[row])
				}
			}).SelectMany(tset).CellSelect(cells).Header(isHeader)
		})
	}, 300, 300)
	t2.Click("alpha")
	t2.Key(Cmd, KeyA)
	if got := chosenKeys(tset); !slices.Equal(got, []int{1, 2, 4}) || !cells.Peek().All {
		t.Errorf("Table Cmd+A with headers: rows %v, cells %+v; want [1 2 4], All=true", got, cells.Peek())
	}
	t2.Click("beta")
	t2.Click("#")
	if got := chosenKeys(tset); !slices.Equal(got, []int{1, 2, 4}) || !cells.Peek().All {
		t.Errorf("Table '#' header click with headers: rows %v, cells %+v; want [1 2 4], All=true", got, cells.Peek())
	}
}
