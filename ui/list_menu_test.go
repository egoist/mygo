package ui

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/style"
)

// laMenuList is a list of six rows with menus, and a menu of its own.
func laMenuList(menuRow *int) func(l *ListElement[int, int]) {
	return func(l *ListElement[int, int]) {
		l.ContextMenu(func(m *Menu) {
			*menuRow = -2
			m.Item("New")
		})
	}
}

// Without a row chosen, the menu key opens the list's own menu.
func TestMenuKeyWithoutChosenRow(t *testing.T) {
	menuRow := -1
	tt := NewTester(func() {
		l := List(ints(6), self, func(i int, r ListRow) {
			Textf("Row %d", i)
			r.Element().ContextMenu(func(m *Menu) { m.Item("Delete") })
		}).RowHeight(30).Select(NewSignal(-1))
		laMenuList(&menuRow)(l)
	}, 300, 300)
	tt.Key(0, KeyTab)
	tt.Key(0, KeyContextMenu)
	if got := tt.Menu(); !slices.Equal(got, []string{"New"}) {
		t.Fatalf("the menu key opened %q, want the list's", got)
	}
}

// An app may replace its items between frames, as it reloads its rows.
// What reads the rows before the next frame lays them out (assistive
// technology, a right-click, a drag choosing rows) must not panic.

func TestAccessAfterListStateReset(t *testing.T) {
	items := NewSignalFunc(ints(3), nil)
	sel := NewSignal(0)
	tt := NewTester(func() {
		List(items, self, textRow).Select(sel)
	}, 300, 400)
	tt.Click("Row 1") // the focus on the list, which the tree follows to its row
	tt.e.event(platform.SurfaceEvent{Kind: platform.AccessibilityOn})
	items.Set(nil)
	tt.Access()
	tt.Frame()
	if tt.HasText("Row 1") {
		t.Errorf("reloaded empty: %q", tt.Texts())
	}
}

func TestRightClickAfterListStateReset(t *testing.T) {
	items := NewSignalFunc(ints(3), nil)
	set := NewSet[int]()
	tt := NewTester(func() {
		List(items, self, func(i int, r ListRow) {
			Textf("Row %d", i)
			r.Element().ContextMenu(func(m *Menu) { m.Item("Delete") })
		}).SelectMany(set)
	}, 300, 400)
	r, _ := tt.Find("Row 1")
	items.Set(nil)
	tt.RightClickAt(r.Center())
	if set.PeekLen() != 0 {
		t.Errorf("chose %v of no rows", set.PeekKeys())
	}
}

func TestDragSelectAfterListStateReset(t *testing.T) {
	items := NewSignalFunc(ints(30), nil)
	set := NewSet[int]()
	tt := NewTester(func() {
		List(items, self, textRow).RowHeight(20).SelectMany(set).DragSelect().Style(Style{Height: style.Px(100), Grow: 0})
	}, 300, 400)
	r, _ := tt.Find("Row 1")
	tt.Press(r.Center(), 0)
	tt.MoveTo(Point{r.X, r.Y + 90}) // at the bottom edge, which scrolls each frame
	tt.Frame()
	items.Set(nil)
	tt.Frame()
	tt.MoveTo(Point{r.X, r.Y + 95})
	tt.Frame()
	tt.Release(Point{r.X, r.Y + 95})
}
