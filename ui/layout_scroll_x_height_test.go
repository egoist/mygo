package ui

import "testing"

// A container that scrolls in X with no height of its own is as high as
// its children laid out at any width, as computeBox lays them out, and not
// as high as they would be squeezed into its own width, where their text
// wraps (#2933).
func TestScrollXHeightIsItsContent(t *testing.T) {
	const cell = "A moderately long cell value that wraps when squeezed"
	var scroll, table *node
	coreNewTester(func(c *context) {
		coreColumn(c).Width(240).Children(func() {
			coreText(c, "above")
			scroll = coreScrollHorizontal(c).Children(func() {
				// Clipped, the table's automatic minimum width is 0, and it
				// shrinks, as it does by default.
				table = coreColumn(c).Clip().Children(func() {
					for range 6 {
						coreRow(c).Children(func() {
							for range 4 {
								coreBox(c).Padding(4).Grow(1).MinWidth(0).Children(func() {
									coreText(c, cell)
								})
							}
						})
					}
				})
			})
			coreText(c, "below")
		})
	}, 300, 1200)
	if scroll.h != table.h {
		t.Errorf("the scrolling row is %v high and the table it holds %v", scroll.h, table.h)
	}
	if gap := table.y - scroll.y; gap != 0 {
		t.Errorf("the table sits %v below the top of the scrolling row, want 0", gap)
	}
}
