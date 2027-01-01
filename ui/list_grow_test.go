package ui

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/style"
)

// growingList is a list as high as its rows, in a ScrollView, and a check of
// how far the ScrollView scrolls.
func growingList(t *testing.T, withWrapper bool) (count *Signal[int], word *Signal[string], pos *ScrollState, tt *Tester, check func(when string)) {
	t.Helper()
	count, word = NewSignal(50), NewSignal("a")
	pos = NewScrollState()
	buildList := func() {
		items := func() []int {
			list := make([]int, count.Get())
			for i := range list {
				list[i] = i
			}
			return list
		}
		List(items, func(i int) int { return i }, func(i int, _ ListRow) {
			Row().Children(func() {
				Text(func() string { return fmt.Sprint(i, word.Get()) })
				Text(word.Get)
			})
		}).RowHeight(40)
	}
	tt = NewTester(func() {
		ScrollView().TrackScroll(pos).Style(style.Height(500)).Children(func() {
			if withWrapper {
				Column().Children(func() {
					// Wrapping text makes the enclosing Column's height width-dependent
					// (hConst == false), so it exercises Column's own altHeight cache.
					Text("a short heading")
					buildList()
				})
			} else {
				buildList()
			}
		})
	}, 300, 500)
	t.Cleanup(tt.Close)
	var extraH float32
	if withWrapper {
		tt.Frame()
		extraH = pos.MaxY() - (40*50 - 500)
	}
	return count, word, pos, tt, func(when string) {
		t.Helper()
		for range 5 {
			tt.Frame()
		}
		if got, want := pos.MaxY(), float32(40*count.Peek()-500)+extraH; got != want {
			t.Errorf("%s: %d rows scroll to %v, want %v", when, count.Peek(), got, want)
		}
	}
}

// A list as high as its rows keeps following its rows' height even when
// multiple texts inside a row change in the same frame that rows are added.
func TestListGrowsAsItsRowsChange(t *testing.T) {
	count, word, pos, _, check := growingList(t, false)
	check("at first")
	pos.ScrollTo(0, 600)
	check("scrolled")
	count.Set(100)
	check("more rows")
	word.Set("b")
	count.Set(150)
	check("the rows' texts changed, and more rows")
	count.Set(200)
	check("more rows again")
}

// A tight relayout boundary inside a variable-height row must not clear the
// enclosing virtual list's cached height pass.
func TestListGrowsAfterTightBoundaryRowChange(t *testing.T) {
	count := NewSignal(50)
	word := NewSignal("a")
	pos := NewScrollState()
	tt := NewTester(func() {
		items := func() []int { return ints(count.Get()) }
		ScrollView().TrackScroll(pos).Style(style.Height(500)).Children(func() {
			List(items, self, func(i int, _ ListRow) {
				Box().Style(style.Width(100), style.Height(40)).Children(func() {
					Text(func() string { return fmt.Sprint(i, word.Get()) })
				})
			}).EstimatedRowHeight(40)
		})
	}, 300, 500)
	defer tt.Close()
	for range 5 {
		tt.Frame()
	}
	if got, want := pos.MaxY(), float32(40*50-500); got != want {
		t.Fatalf("at first: scroll max %v, want %v", got, want)
	}
	word.Set("b")
	count.Set(100)
	for range 5 {
		tt.Frame()
	}
	if got, want := pos.MaxY(), float32(40*100-500); got != want {
		t.Errorf("after tight boundary change and more rows: scroll max %v, want %v", got, want)
	}
}

// A list as high as its rows keeps its new height when rows are added in the
// same frame as its width changes and its old width is restored afterwards.
func TestListGrowsAsItsWidthChanges(t *testing.T) {
	for _, wrapped := range []bool{false, true} {
		name := "direct"
		if wrapped {
			name = "wrapped"
		}
		t.Run(name, func(t *testing.T) {
			count, _, _, tt, check := growingList(t, wrapped)
			check("at first")
			count.Set(100)
			tt.Resize(310, 500)
			check("more rows, and wider")
			tt.Resize(300, 500)
			check("as wide as before")
		})
	}
}

// A list shrunk to fit its parent that gains rows while shrunk grows to the
// new content height once its parent has room again.
func TestListGrowsAfterShrunkGrowth(t *testing.T) {
	count := NewSignal(20) // 800 high
	tt := NewTester(func() {
		items := func() []int { return ints(count.Get()) }
		Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			List(items, self, func(i int, _ ListRow) {
				Box().Style(style.Height(40))
			}).RowHeight(40).Label("list")
		})
	}, 300, 500)
	defer tt.Close()
	tt.Frame()
	if got := box(t, tt, "list"); got.H != 500 {
		t.Fatalf("initial shrunk height = %v, want 500", got.H)
	}
	count.Set(40) // 1600 high, still shrunk to 500
	tt.Frame()
	if got := box(t, tt, "list"); got.H != 500 {
		t.Fatalf("still shrunk height = %v, want 500", got.H)
	}
	tt.Resize(300, 1200)
	tt.Frame()
	if got := box(t, tt, "list"); got.H != 1200 {
		t.Errorf("height after window grew = %v, want 1200", got.H)
	}
}

// A Placer in a ScrollView keeps its new height across width changes and
// multiple child text updates in the same frame.
func TestPlacerGrowsAsContentAndWidthChange(t *testing.T) {
	t.Run("child texts and relayout", func(t *testing.T) {
		cw, ch := float32(300), float32(1000)
		word := NewSignal("a")
		pos := NewScrollState()
		places := 0
		var el, kid Element
		tt := NewTester(func() {
			ScrollView().TrackScroll(pos).Style(style.Height(500)).Children(func() {
				el = Box().Label("placer")
				el.Placer(sizedPlacer{w: &cw, h: &ch, kid: &kid, places: &places})
				el.Children(func() {
					kid = Row().Children(func() {
						Text(word.Get)
						Text(word.Get)
					})
				})
			})
		}, 300, 500)
		defer tt.Close()
		tt.Frame()
		if got, want := pos.MaxY(), float32(500); got != want {
			t.Fatalf("at first: maxY = %v, want %v", got, want)
		}

		word.Set("b")
		ch = 1500
		el.Relayout()
		tt.Frame()
		if got, want := pos.MaxY(), float32(1000); got != want {
			t.Errorf("after child text updates + relayout: maxY = %v, want %v", got, want)
		}
	})

	t.Run("width change and relayout", func(t *testing.T) {
		cw, ch := float32(300), float32(1000)
		pos := NewScrollState()
		places := 0
		var el Element
		tt := NewTester(func() {
			ScrollView().TrackScroll(pos).Style(style.Height(500)).Children(func() {
				el = Box().Label("placer")
				el.Placer(sizedPlacer{w: &cw, h: &ch, places: &places})
			})
		}, 300, 500)
		defer tt.Close()
		tt.Frame()
		if got, want := pos.MaxY(), float32(500); got != want {
			t.Fatalf("at first: maxY = %v, want %v", got, want)
		}

		ch = 2000
		el.Relayout()
		tt.Resize(310, 500)
		tt.Frame()
		if got, want := pos.MaxY(), float32(1500); got != want {
			t.Errorf("wider + taller: maxY = %v, want %v", got, want)
		}
		tt.Resize(300, 500)
		tt.Frame()
		if got, want := pos.MaxY(), float32(1500); got != want {
			t.Errorf("back to old width: maxY = %v, want %v", got, want)
		}
	})
}
