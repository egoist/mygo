package ui

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/style"
)

// TestForStoreNotifiesChoiceBase verifies that reordering or re-picking rows
// in ForStore notifies enclosing TabsBase and SegmentedBase containers
// (via rowsPlaced) so checked state, click indices, drag-reorder indices, and
// keyboard navigation stay aligned with the new visual order.
func TestForStoreNotifiesChoiceBase(t *testing.T) {
	type tabItem struct {
		ID    string
		Label string
	}

	t.Run("TabsBase reorder updates checked state, clicks, and arrow keys", func(t *testing.T) {
		tabsData := NewStore([]tabItem{
			{ID: "a", Label: "Alpha"},
			{ID: "b", Label: "Beta"},
			{ID: "c", Label: "Gamma"},
		})
		sel := NewSignal(0)
		tt := NewTester(func() {
			tb := TabsBase(sel)
			tb.List.Style(style.Gap(8), style.Padding(8)).Children(func() {
				ForStore(tabsData, func(it tabItem) string { return it.ID }, func(it *Store[tabItem]) {
					label := it.Select(func(v *tabItem) string { return v.Label })
					tb.Tab().Label(label).Style(style.Padding(6, 12)).Children(func() {
						Text(label)
					})
				})
			})
		}, 400, 120)
		defer tt.Close()

		if !tt.Checked("Alpha") || tt.Checked("Beta") {
			t.Fatalf("initial checked: Alpha=%v Beta=%v, want true false", tt.Checked("Alpha"), tt.Checked("Beta"))
		}

		// Reorder [Alpha, Beta, Gamma] -> [Beta, Alpha, Gamma] without adding or removing nodes.
		handle(func() {
			tabsData.Update(func(s *[]tabItem) {
				*s = []tabItem{(*s)[1], (*s)[0], (*s)[2]}
			})
		})
		tt.Frame()

		if !tt.Checked("Beta") || tt.Checked("Alpha") {
			t.Errorf("after reorder (sel=0): Beta checked=%v Alpha checked=%v, want true false", tt.Checked("Beta"), tt.Checked("Alpha"))
		}

		// Clicking Alpha (now index 1) must select 1; clicking Beta (now index 0) must select 0.
		tt.ClickAt(box(t, tt, "Alpha").Center())
		if got := sel.Peek(); got != 1 {
			t.Errorf("clicking Alpha after reorder selected %d, want 1", got)
		}
		tt.ClickAt(box(t, tt, "Beta").Center())
		if got := sel.Peek(); got != 0 {
			t.Errorf("clicking Beta after reorder selected %d, want 0", got)
		}

		// Right arrow from Beta (index 0) must move to Alpha (index 1), not Gamma (index 2).
		tt.Key(0, KeyRight)
		if got := sel.Peek(); got != 1 {
			t.Errorf("KeyRight from Beta selected %d, want 1 (Alpha)", got)
		}
		if !tt.Checked("Alpha") {
			t.Errorf("after KeyRight from Beta, Alpha checked=%v, want true", tt.Checked("Alpha"))
		}
	})

	t.Run("TabsBase Reorder drag stays in sync across consecutive drags", func(t *testing.T) {
		tabsData := NewStore([]tabItem{
			{ID: "a", Label: "First"},
			{ID: "b", Label: "Second"},
			{ID: "c", Label: "Third"},
		})
		sel := NewSignal(0)
		tt := NewTester(func() {
			tb := TabsBase(sel)
			tb.Reorder(func(from, to int) {
				tabsData.Update(func(s *[]tabItem) {
					list := slices.Clone(*s)
					item := list[from]
					list = slices.Delete(list, from, from+1)
					if to > from {
						to--
					}
					list = slices.Insert(list, to, item)
					*s = list
				})
			})
			tb.List.Style(style.Gap(8), style.Padding(8)).Children(func() {
				ForStore(tabsData, func(it tabItem) string { return it.ID }, func(it *Store[tabItem]) {
					label := it.Select(func(v *tabItem) string { return v.Label })
					tb.Tab().Label(label).Style(style.Padding(6, 12)).Children(func() {
						Text(label)
					})
				})
			})
		}, 400, 120)
		defer tt.Close()

		// Drag First past Second -> [Second, First, Third], sel=1 (First).
		first := box(t, tt, "First")
		second := box(t, tt, "Second")
		tt.Drag(first.Center(), Point{second.X + second.W - 2, second.Center().Y})
		tt.Frame()

		if got := sel.Peek(); got != 1 {
			t.Fatalf("after first drag: sel = %d, want 1", got)
		}
		if !tt.Checked("First") || tt.Checked("Second") {
			t.Errorf("after first drag: First checked=%v Second checked=%v, want true false", tt.Checked("First"), tt.Checked("Second"))
		}

		// Now drag Second (now index 0) past Third (index 2) -> [First, Third, Second].
		second = box(t, tt, "Second")
		third := box(t, tt, "Third")
		tt.Drag(second.Center(), Point{third.X + third.W - 2, third.Center().Y})
		tt.Frame()

		var ids []string
		for _, it := range tabsData.Peek() {
			ids = append(ids, it.ID)
		}
		if want := []string{"a", "c", "b"}; !slices.Equal(ids, want) {
			t.Errorf("after second drag: order = %v, want %v", ids, want)
		}
		if got := sel.Peek(); got != 2 || !tt.Checked("Second") {
			t.Errorf("after second drag: sel=%d Second checked=%v, want 2 true", got, tt.Checked("Second"))
		}
	})

	t.Run("SegmentedBase over Pick updates when picked order reverses", func(t *testing.T) {
		items := NewStore([]tabItem{
			{ID: "d", Label: "Day"},
			{ID: "w", Label: "Week"},
			{ID: "m", Label: "Month"},
		})
		reverse := NewSignal(false)
		sel := NewSignal(0)
		picked := Pick(items, func(s []tabItem) []int {
			if reverse.Get() {
				return []int{2, 1, 0}
			}
			return []int{0, 1, 2}
		})
		tt := NewTester(func() {
			sb := SegmentedBase(sel)
			sb.Group.Style(style.Gap(8), style.Padding(8)).Children(func() {
				ForStore(picked, func(it tabItem) string { return it.ID }, func(it *Store[tabItem]) {
					label := it.Select(func(v *tabItem) string { return v.Label })
					sb.Segment().Label(label).Style(style.Padding(6, 12)).Children(func() {
						Text(label)
					})
				})
			})
		}, 400, 120)
		defer tt.Close()

		handle(func() { reverse.Set(true) })
		tt.Frame()

		if !tt.Checked("Month") || tt.Checked("Day") {
			t.Errorf("after reversing Pick (sel=0): Month checked=%v Day checked=%v, want true false", tt.Checked("Month"), tt.Checked("Day"))
		}
		tt.ClickAt(box(t, tt, "Day").Center())
		if got := sel.Peek(); got != 2 {
			t.Errorf("clicking Day (now last) selected %d, want 2", got)
		}
	})
}
