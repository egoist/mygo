package ui

import (
	"math"
	"testing"

	sty "github.com/egoist/mygo/style"
)

// Margins keep room around an element in its parent's flow, and an
// automatic margin takes the room left on its side, as in CSS.
func TestLayoutMargins(t *testing.T) {
	t.Run("column", func(t *testing.T) {
		b, _ := boxesOf(t, func() {
			Column().Style(Style{Width: 200, Padding: sty.Pad(5)}).Children(func() {
				cellBox("a", Style{Height: 10, Margin: sty.Pad(2, 4, 6, 8)})
				cellBox("b", Style{Height: 10, Margin: sty.Pad(3)})
				cellBox("c", Style{Width: 50, Height: 10, Margin: sty.Pad(0, sty.AutoMargin)})
				cellBox("d", Style{Width: 50, Height: 10, Margin: sty.Pad(0, 0, 0, sty.AutoMargin)})
			})
		}, 300, 300, "a", "b", "c", "d")
		checkBoxes(t, b, map[string]Rect{
			"a": {13, 7, 178, 10},
			"b": {8, 26, 184, 10},
			"c": {75, 39, 50, 10},
			"d": {145, 49, 50, 10},
		})
	})
	t.Run("row", func(t *testing.T) {
		b, tt := boxesOf(t, func() {
			Row().Label("row").Style(Style{Width: 300, Align: sty.Start}).Children(func() {
				cellBox("a", Style{Width: 40, Height: 20, Margin: sty.Pad(5, 10)})
				cellBox("b", Style{Width: 40, Height: 10, Margin: sty.Pad(0, 0, 0, sty.AutoMargin)})
				cellBox("c", Style{Width: 40, Height: 10, Margin: sty.Pad(sty.AutoMargin, 0)})
			})
		}, 400, 300, "a", "b", "c")
		checkBoxes(t, b, map[string]Rect{
			"a": {10, 5, 40, 20},
			"b": {220, 0, 40, 10},
			"c": {260, 10, 40, 10},
		})
		if r := box(t, tt, "row"); r.H != 30 {
			t.Errorf("the row is %v high, want its child's 20 and margins' 10", r.H)
		}
	})
	t.Run("right to left", func(t *testing.T) {
		tt := NewTester(func() {
			Row().Style(Style{Width: 300}).Children(func() {
				cellBox("a", Style{Width: 40, Height: 10, Margin: sty.Pad(0, 0, 0, 10)})
				cellBox("b", Style{Width: 40, Height: 10, Margin: sty.Pad(0, 0, 0, 10).Logical()})
			})
		}, 400, 100)
		tt.SetDirection(RightToLeft)
		// a's left margin stays at its left, between it and b; b's start
		// margin is at its right.
		checkBoxes(t, map[string]Rect{"a": box(t, tt, "a"), "b": box(t, tt, "b")}, map[string]Rect{
			"a": {360, 0, 40, 10},
			"b": {300, 0, 40, 10},
		})
	})
}

// Reverse lays children out from the end, and WrapReverse stacks lines
// the other way.
func TestLayoutReverse(t *testing.T) {
	b, _ := boxesOf(t, func() {
		Column().Children(func() {
			Row().Style(Style{Width: 100, Height: 20, Reverse: true, Align: sty.Start}).Children(func() {
				cellBox("r1", Style{Width: 20, Height: 10})
				cellBox("r2", Style{Width: 30, Height: 10, Margin: sty.Pad(0, 0, 0, 5)})
			})
			Column().Style(Style{Width: 100, Height: 50, Reverse: true}).Children(func() {
				cellBox("c1", Style{Height: 10})
				cellBox("c2", Style{Height: 20})
			})
			Row().Style(Style{Width: 50, Height: 40, WrapReverse: true, Align: sty.Start}).Children(func() {
				cellBox("w1", Style{Width: 30, Height: 10})
				cellBox("w2", Style{Width: 30, Height: 10})
			})
		})
	}, 300, 300, "r1", "r2", "c1", "c2", "w1", "w2")
	checkBoxes(t, b, map[string]Rect{
		"r1": {80, 0, 20, 10},
		"r2": {50, 0, 30, 10},
		"c1": {0, 60, 100, 10},
		"c2": {0, 40, 100, 20},
		"w1": {0, 100, 30, 10},
		"w2": {0, 90, 30, 10},
	})
}

// Text of different sizes in a row sits on one baseline, and the row is as
// high as the highest ascent and the deepest descent.
func TestLayoutBaselineText(t *testing.T) {
	var price, unit Element
	tt := NewTester(func() {
		Row().Label("row").Style(Style{Align: sty.Baseline, Gap: 4}).Children(func() {
			price = Text("$42").Style(Style{FontSize: 40})
			unit = Text("/month").Style(Style{FontSize: 13, Padding: sty.Pad(3, 0, 0, 0)})
		})
	}, 400, 300)
	e := tt.e
	pb, _ := e.baselineOf(price.node())
	ub, _ := e.baselineOf(unit.node())
	pr, ur := e.absRect(price.node()), e.absRect(unit.node())
	if math.Abs(float64(pr.Y+pb-ur.Y-ub)) > 0.01 {
		t.Errorf("the baselines are at %v and %v", pr.Y+pb, ur.Y+ub)
	}
	row := box(t, tt, "row")
	if pr.Y != row.Y {
		t.Errorf("the price is %v below the row's top, want 0", pr.Y-row.Y)
	}
	if want := max(pr.H, ur.Y-row.Y+ur.H); math.Abs(float64(row.H-want)) > 0.01 {
		t.Errorf("the row is %v high, want %v", row.H, want)
	}
}

// AlignSelf Baseline lines up only the elements that ask, and a box
// without text puts its bottom on their baseline.
func TestLayoutBaselineSelf(t *testing.T) {
	var big, small, dot, top Element
	tt := NewTester(func() {
		Row().Style(Style{Align: sty.Start}).Children(func() {
			big = Text("Title").Style(Style{FontSize: 28, AlignSelf: sty.Baseline})
			small = Text("note").Style(Style{FontSize: 11, AlignSelf: sty.Baseline})
			dot = Box().Style(Style{Width: 6, Height: 6, AlignSelf: sty.Baseline})
			top = Text("top").Style(Style{FontSize: 11})
		})
	}, 400, 300)
	e := tt.e
	at := func(el Element) float32 {
		b, _ := e.baselineOf(el.node())
		return e.absRect(el.node()).Y + b
	}
	bb, sb := at(big), at(small)
	dr := e.absRect(dot.node())
	if math.Abs(float64(bb-sb)) > 0.01 || math.Abs(float64(dr.Y+dr.H-bb)) > 0.01 {
		t.Errorf("the baselines are at %v, %v and the dot's bottom at %v", bb, sb, dr.Y+dr.H)
	}
	if e.absRect(top.node()).Y != e.absRect(big.node()).Y {
		t.Errorf("the text aligned to the start is not at the row's top")
	}
}

// A row's baseline is that of its first child aligned by its baseline,
// and a column's that of its first child (the sizes are Chrome's).
func TestLayoutBaselineNested(t *testing.T) {
	b, _ := boxesOf(t, func() {
		Row().Label("row").Style(Style{Width: 300, Align: sty.Baseline}).Children(func() {
			cellBox("a", Style{Height: 40})
			Column().Label("col").Style(Style{Padding: sty.Pad(7, 0, 0, 0)}).Children(func() {
				Box().Style(Style{Height: 10})
				Box().Style(Style{Height: 20})
			})
			Row().Label("inner").Style(Style{Align: sty.Baseline, Margin: sty.Pad(2, 0, 0, 0)}).Children(func() {
				Box().Style(Style{Height: 5})
				Box().Style(Style{Height: 15, Margin: sty.Pad(0, 0, 6, 0)})
			})
		})
	}, 400, 300, "row", "a", "col", "inner")
	checkBoxes(t, b, map[string]Rect{
		"row":   {0, 0, 300, 60},
		"a":     {0, 0, 0, 40},
		"col":   {0, 23, 0, 37},
		"inner": {0, 25, 0, 21},
	})
}

// AspectRatio makes an element's height follow its width, and its width
// its height.
func TestLayoutAspectRatio(t *testing.T) {
	b, _ := boxesOf(t, func() {
		Column().Style(Style{Width: 320, Align: sty.Start}).Children(func() {
			cellBox("wide", Style{Width: s160(), AspectRatio: 16.0 / 9})
			cellBox("fill", Style{Width: sty.Fill, AspectRatio: 2})
			Row().Style(Style{Width: sty.Fill, Height: 50}).Children(func() {
				cellBox("tall", Style{Height: 50, AspectRatio: 0.5})
				cellBox("grown", Style{Grow: 1, AspectRatio: 4})
			})
		})
	}, 400, 400, "wide", "fill", "tall", "grown")
	checkBoxes(t, b, map[string]Rect{
		"wide":  {0, 0, 160, 90},
		"fill":  {0, 90, 320, 160},
		"tall":  {0, 250, 25, 50},
		"grown": {25, 250 + (50-73.75)/2, 295, 73.75},
	})
}

func s160() sty.Length { return 160 }

// An element with an aspect ratio and neither side set that a column
// stretches across takes the column's width, its height following, as
// CSS's: a card's square cover over its name, in a column or a grid's
// cell. A row doesn't stretch it: its width follows its height.
func TestLayoutAspectRatioStretched(t *testing.T) {
	b, _ := boxesOf(t, func() {
		Column().Style(Style{Width: 200}).Children(func() {
			cellBox("square", Style{AspectRatio: 1})
			cellBox("inset", Style{AspectRatio: 2, Margin: sty.Pad(0, 20)})
			cellBox("start", Style{AspectRatio: 1, AlignSelf: sty.Start})
		})
		Box().Style(Style{Width: 400, GapX: 20, Columns: sty.Repeat(2, sty.Fr(1))}).Children(func() {
			Column().Children(func() {
				cellBox("card", Style{AspectRatio: 1})
				cellBox("name", Style{Height: 10})
			})
		})
	}, 500, 900, "square", "inset", "start", "card", "name")
	checkBoxes(t, b, map[string]Rect{
		"square": {0, 0, 200, 200},
		"inset":  {20, 200, 160, 80},
		"start":  {0, 280, 0, 0},
		"card":   {0, 280, 190, 190},
		"name":   {0, 470, 190, 10},
	})
}

// Logical padding, Start and End take the start of the lines: the left,
// or the right right to left.
func TestLayoutLogicalEdges(t *testing.T) {
	view := func() {
		Box().Style(Style{Width: 200, Height: 100}).Children(func() {
			Column().Style(Style{Width: sty.Fill, Padding: sty.Pad(0, 0, 0, 30).Logical()}).Children(func() {
				cellBox("padded", Style{Height: 10})
			})
			cellBox("start", Style{Position: sty.Absolute, Start: 10, Top: 50, Width: 20, Height: 10})
			cellBox("end", Style{Position: sty.Absolute, End: sty.Px(0), Top: 70, Width: 20, Height: 10})
		})
	}
	tt := NewTester(view, 300, 200)
	checkBoxes(t, map[string]Rect{"padded": box(t, tt, "padded"), "start": box(t, tt, "start"), "end": box(t, tt, "end")},
		map[string]Rect{"padded": {30, 0, 170, 10}, "start": {10, 50, 20, 10}, "end": {180, 70, 20, 10}})
	tt.SetDirection(RightToLeft)
	checkBoxes(t, map[string]Rect{"padded": box(t, tt, "padded"), "start": box(t, tt, "start"), "end": box(t, tt, "end")},
		map[string]Rect{"padded": {100, 0, 170, 10}, "start": {270, 50, 20, 10}, "end": {100, 70, 20, 10}})
}

// Attach puts a point of an element on a point of its parent's padding
// box: a button in the corner, a badge centered on a corner.
func TestLayoutAttach(t *testing.T) {
	view := func() {
		Box().Style(Style{Width: 200, Height: 200, BorderWidth: 2}).Children(func() {
			Box().Style(Style{Height: 10})
			cellBox("corner", Style{Width: 30, Height: 10, Attach: sty.Attach(sty.AnchorBottomRight, sty.AnchorBottomRight)})
			cellBox("badge", Style{Width: 10, Height: 10, Attach: sty.Attach(sty.AnchorTopRight, sty.AnchorCenter), Top: 4})
			cellBox("end", Style{Width: 10, Height: 10, Attach: sty.Attach(sty.AnchorEnd, sty.AnchorEnd)})
		})
	}
	tt := NewTester(view, 300, 300)
	got := func() map[string]Rect {
		return map[string]Rect{"corner": box(t, tt, "corner"), "badge": box(t, tt, "badge"), "end": box(t, tt, "end")}
	}
	checkBoxes(t, got(), map[string]Rect{"corner": {168, 188, 30, 10}, "badge": {193, 1, 10, 10}, "end": {188, 95, 10, 10}})
	tt.SetDirection(RightToLeft)
	// The box goes to the right, its end anchor to its left.
	checkBoxes(t, got(), map[string]Rect{"end": {102, 95, 10, 10}})
}
