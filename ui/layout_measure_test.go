package ui

import (
	"math"
	"strings"
	"testing"
)

// The min-content width of a box that scrolls is its padding, whatever it
// holds: its content is not measured for it, which for a List would lay
// the text of every row it shows out again at its narrowest.
func TestMinContentOfScrollMeasuresNoContent(t *testing.T) {
	long := strings.Repeat("a paragraph long enough to wrap at any width ", 8)
	var col, scroll *node
	tt := coreNewTester(func(c *context) {
		coreRow(c).Width(300).Children(func() {
			// The row asks the column its min-content width, its automatic
			// minimum, and the column the box that scrolls in it.
			col = coreColumn(c).Children(func() {
				scroll = coreScroll(c).Height(50).Padding(0, 7, 0, 5).Children(func() {
					keep("text", coreText(c, long))
				})
			})
		})
	}, 400, 300)
	tt.Frame()
	if got := intrinsic(scroll, false); got != 12 {
		t.Errorf("the scrolling box's min-content width is %v, want its padding, 12", got)
	}
	if e := keyed(tt, "text"); e.leafOK&2 != 0 {
		t.Errorf("the text in the scrolling box was laid out at its narrowest for a min-content width nothing uses")
	}
	if math.Abs(float64(col.w-300)) > 0.01 || math.Abs(float64(scroll.w-300)) > 0.01 {
		t.Errorf("the column is %v wide, the scrolling box %v, want both 300", col.w, scroll.w)
	}
}

// Text that fits where it is laid out is measured at its max-content width
// alone; text that does not is measured at its min-content width too, as
// an unbreakable word may be wider than the room.
func TestMaxContentFitsMeasuresNoMinContent(t *testing.T) {
	var short, long, word *node
	tt := coreNewTester(func(c *context) {
		coreColumn(c).AlignItems(Start).Width(300).Children(func() {
			short = keep("short", coreText(c, "a few words"))
			long = keep("long", coreText(c, strings.Repeat("words that wrap ", 40)))
			word = keep("word", coreText(c, strings.Repeat("x", 120)))
		})
	}, 400, 300)
	tt.Frame()
	if short.leafOK != 1 {
		t.Errorf("text that fits: measured %b, want its max-content width alone (1)", short.leafOK)
	}
	if long.leafOK != 3 || word.leafOK != 3 {
		t.Errorf("text wider than the room: measured %b and %b, want both widths (11)", long.leafOK, word.leafOK)
	}
	if short.w != short.leaf[0] {
		t.Errorf("the short text is %v wide, want its max-content width %v", short.w, short.leaf[0])
	}
	if long.w != 300 {
		t.Errorf("the wrapping text is %v wide, want the column's 300", long.w)
	}
	if word.w != word.leaf[1] || word.w <= 300 {
		t.Errorf("the unbreakable word is %v wide, want its min-content width %v, over 300", word.w, word.leaf[1])
	}
}
