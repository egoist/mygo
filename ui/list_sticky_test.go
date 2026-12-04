package ui

import (
	"testing"

	"github.com/egoist/mygo/style"
)

// laSection is a header of 24 DIPs every 21 rows, which are 30 high.
func laSection(i int) bool { return i%21 == 0 }

func laSectionRow(i int, r ListRow) {
	if laSection(i) {
		Box().Style(Style{Height: style.Px(24), Background: style.RGB(200, 200, 200)}).Children(func() {
			Textf("Section %d", i/21)
		})
		return
	}
	Box().Style(Style{Height: style.Px(30)})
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
				Box().Style(Style{Height: style.Px(24), Background: style.RGB(200, 200, 200)}).Children(func() {
					Textf("Section %d", i/21).OnClick(func() { clicks++ })
				})
				return
			}
			Box().Style(Style{Height: style.Px(30)})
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
		scroller = Row().Style(Style{Width: style.Fill, Height: style.Fill, Overflow: style.ScrollX, Margin: style.Pad(0, 20)}).Children(func() {
			Row().Style(Style{Width: 600, NoShrink: true}).Children(func() {
				cell = Box().Style(Style{Width: 30, Height: 30, NoShrink: true, Position: style.Sticky, Left: style.Px(0)})
				AttachTo(cell, Placement{EdgeMargin: -1}, func(panel Element) {
					tip = Box().Style(Style{Width: 50, Height: 20})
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
