package ui

import (
	"testing"

	sty "github.com/egoist/mygo/style"
)

func TestLayoutZStack(t *testing.T) {
	t.Run("sizes to largest child and centers by default", func(t *testing.T) {
		b, _ := boxesOf(t, func() {
			Column().Style(sty.Align(sty.Start)).Children(func() {
				ZStack().Label("stack").Style(sty.Padding(10)).Children(func() {
					Box().Label("bg").Style(sty.Width(120), sty.Height(80))
					Box().Label("fg").Style(sty.Width(40), sty.Height(20))
				})
			})
		}, 300, 200, "stack", "bg", "fg")
		checkBoxes(t, b, map[string]Rect{
			"stack": {0, 0, 140, 100},
			"bg":    {10, 10, 120, 80},
			"fg":    {50, 40, 40, 20},
		})
	})

	t.Run("justify align and self overrides", func(t *testing.T) {
		b, _ := boxesOf(t, func() {
			ZStack().Style(sty.Width(200), sty.Height(100), sty.Justify(sty.Start), sty.Align(sty.Start)).Children(func() {
				Box().Label("tl").Style(sty.Width(30), sty.Height(20))
				Box().Label("br").Style(sty.Width(40), sty.Height(20), sty.JustifySelf(sty.End), sty.AlignSelf(sty.End))
				Box().Label("stretch").Style(sty.JustifySelf(sty.Stretch), sty.AlignSelf(sty.Stretch))
				Box().Label("auto").Style(sty.Width(20), sty.Height(20), sty.Margin(sty.AutoMargin))
			})
		}, 300, 200, "tl", "br", "stretch", "auto")
		checkBoxes(t, b, map[string]Rect{
			"tl":      {0, 0, 30, 20},
			"br":      {160, 80, 40, 20},
			"stretch": {0, 0, 200, 100},
			"auto":    {90, 40, 20, 20},
		})
	})

	t.Run("RTL flips start and end horizontally", func(t *testing.T) {
		b, _ := boxesOf(t, func() {
			ZStack().Direction(RightToLeft).Style(sty.Width(200), sty.Height(100), sty.Justify(sty.Start), sty.Align(sty.Start)).Children(func() {
				Box().Label("start").Style(sty.Width(40), sty.Height(20))
				Box().Label("end").Style(sty.Width(40), sty.Height(20), sty.JustifySelf(sty.End))
			})
		}, 300, 200, "start", "end")
		checkBoxes(t, b, map[string]Rect{
			"start": {160, 0, 40, 20},
			"end":   {0, 0, 40, 20},
		})
	})

	t.Run("aspect ratio and absolute child", func(t *testing.T) {
		b, _ := boxesOf(t, func() {
			Column().Style(sty.Align(sty.Start)).Children(func() {
				ZStack().Label("stack").Children(func() {
					Box().Label("ratio").Style(sty.Width(100), sty.AspectRatio(2))
					Box().Label("badge").Style(sty.Position(sty.Absolute), sty.Top(0), sty.Right(0), sty.Width(20), sty.Height(20))
				})
			})
		}, 300, 200, "stack", "ratio", "badge")
		checkBoxes(t, b, map[string]Rect{
			"stack": {0, 0, 100, 50},
			"ratio": {0, 0, 100, 50},
			"badge": {80, 0, 20, 20},
		})
	})
}

func TestLayoutIntrinsicLengths(t *testing.T) {
	t.Run("MinContent MaxContent Fit on Column children", func(t *testing.T) {
		b, _ := boxesOf(t, func() {
			Column().Style(sty.Width(200)).Children(func() {
				Box().Label("stretched").Children(func() {
					Box().Style(sty.Width(40), sty.Height(10))
				})
				Box().Label("fit").Style(sty.Width(sty.Fit)).Children(func() {
					Row().Style(sty.Gap(10)).Children(func() {
						Box().Style(sty.Width(30), sty.Height(10))
						Box().Style(sty.Width(50), sty.Height(10))
					})
				})
				Box().Label("minc").Style(sty.Width(sty.MinContent)).Children(func() {
					Row().Style(sty.Wrap(true), sty.Gap(10)).Children(func() {
						Box().Style(sty.Width(30), sty.Height(10))
						Box().Style(sty.Width(50), sty.Height(10))
					})
				})
				Box().Label("maxc").Style(sty.Width(sty.MaxContent)).Children(func() {
					Row().Style(sty.Wrap(true), sty.Gap(10)).Children(func() {
						Box().Style(sty.Width(30), sty.Height(10))
						Box().Style(sty.Width(50), sty.Height(10))
					})
				})
			})
		}, 300, 300, "stretched", "fit", "minc", "maxc")
		if !nearF(b["stretched"].W, 200) {
			t.Errorf("stretched width = %v, want 200", b["stretched"].W)
		}
		if !nearF(b["fit"].W, 90) {
			t.Errorf("fit width = %v, want 90", b["fit"].W)
		}
		if !nearF(b["minc"].W, 50) {
			t.Errorf("min-content width = %v, want 50", b["minc"].W)
		}
		if !nearF(b["maxc"].W, 90) {
			t.Errorf("max-content width = %v, want 90", b["maxc"].W)
		}
	})

	t.Run("Fit clamps between min-content and available width", func(t *testing.T) {
		b, _ := boxesOf(t, func() {
			Column().Style(sty.Width(70)).Children(func() {
				Box().Label("fit").Style(sty.Width(sty.Fit)).Children(func() {
					Row().Style(sty.Wrap(true), sty.Gap(10)).Children(func() {
						Box().Style(sty.Width(30), sty.Height(10))
						Box().Style(sty.Width(50), sty.Height(10))
					})
				})
			})
		}, 300, 300, "fit")
		// min-content is 50, max-content is 90, available is 70 -> fit clamps to 70.
		if !nearF(b["fit"].W, 70) {
			t.Errorf("fit width in 70px container = %v, want 70", b["fit"].W)
		}
	})

	t.Run("Height Fit prevents vertical stretching in Row", func(t *testing.T) {
		b, _ := boxesOf(t, func() {
			Row().Style(sty.Width(200), sty.Height(100), sty.Align(sty.Stretch)).Children(func() {
				Box().Label("stretch").Style(sty.Width(40)).Children(func() {
					Box().Style(sty.Height(20))
				})
				Box().Label("fit").Style(sty.Width(40), sty.Height(sty.Fit)).Children(func() {
					Box().Style(sty.Height(20))
				})
			})
		}, 300, 200, "stretch", "fit")
		if !nearF(b["stretch"].H, 100) {
			t.Errorf("stretch height = %v, want 100", b["stretch"].H)
		}
		if !nearF(b["fit"].H, 20) {
			t.Errorf("fit height = %v, want 20", b["fit"].H)
		}
	})
}

func TestLayoutOrder(t *testing.T) {
	t.Run("row and column ordering with stability", func(t *testing.T) {
		b, _ := boxesOf(t, func() {
			Row().Style(sty.Gap(10)).Children(func() {
				Box().Label("a").Style(sty.Width(20), sty.Height(20), sty.Order(2))
				Box().Label("b").Style(sty.Width(20), sty.Height(20), sty.Order(-1))
				Box().Label("c").Style(sty.Width(20), sty.Height(20))
				Box().Label("d").Style(sty.Width(20), sty.Height(20), sty.Order(2))
			})
		}, 300, 100, "a", "b", "c", "d")
		// Order: b (-1), c (0), a (2), d (2) -> X: 0, 30, 60, 90.
		checkBoxes(t, b, map[string]Rect{
			"b": {0, 0, 20, 20},
			"c": {30, 0, 20, 20},
			"a": {60, 0, 20, 20},
			"d": {90, 0, 20, 20},
		})
	})

	t.Run("order affects wrap line breaks", func(t *testing.T) {
		b, _ := boxesOf(t, func() {
			Row().Style(sty.Width(100), sty.Wrap(true), sty.Gap(10)).Children(func() {
				Box().Label("wide").Style(sty.Width(60), sty.Height(20), sty.Order(3))
				Box().Label("first").Style(sty.Width(40), sty.Height(20), sty.Order(1))
				Box().Label("second").Style(sty.Width(40), sty.Height(20), sty.Order(2))
			})
		}, 200, 200, "wide", "first", "second")
		// Visual order: first (40) + 10 + second (40) = 90 <= 100 on line 1; wide (60) on line 2.
		checkBoxes(t, b, map[string]Rect{
			"first":  {0, 0, 40, 20},
			"second": {50, 0, 40, 20},
			"wide":   {0, 30, 60, 20},
		})
	})

	t.Run("order in CSS Grid", func(t *testing.T) {
		b, _ := boxesOf(t, func() {
			Box().Style(sty.Columns(sty.Repeat(3, sty.Fixed(40))), sty.Width(120)).Children(func() {
				Box().Label("last").Style(sty.Height(20), sty.Order(5))
				Box().Label("first").Style(sty.Height(20), sty.Order(-2))
				Box().Label("mid").Style(sty.Height(20))
			})
		}, 200, 100, "last", "first", "mid")
		checkBoxes(t, b, map[string]Rect{
			"first": {0, 0, 40, 20},
			"mid":   {40, 0, 40, 20},
			"last":  {80, 0, 40, 20},
		})
	})
}

func TestLayoutShorthands(t *testing.T) {
	t.Run("Size shorthand", func(t *testing.T) {
		dyn := NewSignal[sty.Length](sty.Px(30))
		b, tt := boxesOf(t, func() {
			Row().Style(sty.Align(sty.Start)).Children(func() {
				Box().Label("sq").Style(sty.Size(40))
				Box().Label("rect").Style(sty.Size(60, 25))
				Box().Label("react").Style(sty.Size(dyn))
			})
		}, 300, 100, "sq", "rect", "react")
		checkBoxes(t, b, map[string]Rect{
			"sq":    {0, 0, 40, 40},
			"rect":  {40, 0, 60, 25},
			"react": {100, 0, 30, 30},
		})
		dyn.Set(sty.Px(50))
		tt.Frame()
		if got := box(t, tt, "react"); !nearRect(got, Rect{100, 0, 50, 50}) {
			t.Errorf("reactive Size after update = %v, want {100 0 50 50}", got)
		}
	})

	t.Run("Insets shorthand", func(t *testing.T) {
		b, _ := boxesOf(t, func() {
			Box().Style(sty.Width(200), sty.Height(100)).Children(func() {
				Box().Label("all").Style(sty.Position(sty.Absolute), sty.Insets(10))
				Box().Label("vh").Style(sty.Position(sty.Absolute), sty.Insets(10, 20))
				Box().Label("trbl").Style(sty.Position(sty.Absolute), sty.Insets(5, 10, 15, 20))
			})
		}, 300, 200, "all", "vh", "trbl")
		checkBoxes(t, b, map[string]Rect{
			"all":  {10, 10, 180, 80},
			"vh":   {20, 10, 160, 80},
			"trbl": {20, 5, 170, 80},
		})
	})
}

func TestGridResponsiveAndFlow(t *testing.T) {
	t.Run("RepeatAutoFill keeps empty tracks", func(t *testing.T) {
		// 450px with gap 10 and min 100 -> floor((450+10)/(100+10)) = 4 columns of (450-30)/4 = 105.
		b, _ := boxesOf(t, func() {
			Box().Style(sty.Width(450), sty.Gap(10), sty.Columns(sty.RepeatAutoFill(sty.Fr(1).Min(100)))).Children(func() {
				cellBox("a", sty.Height(20))
				cellBox("b", sty.Height(20))
			})
		}, 500, 200, "a", "b")
		checkBoxes(t, b, map[string]Rect{
			"a": {0, 0, 105, 20},
			"b": {115, 0, 105, 20},
		})
	})

	t.Run("RepeatAutoFit collapses empty tracks", func(t *testing.T) {
		// 450px fits 4 tracks of min 100, but only 2 items exist -> trailing 2 collapse,
		// so the 2 active Fr(1) tracks share (450 - 10) / 2 = 220 each.
		b, _ := boxesOf(t, func() {
			Box().Style(sty.Width(450), sty.Gap(10), sty.Columns(sty.RepeatAutoFit(sty.Fr(1).Min(100)))).Children(func() {
				cellBox("a", sty.Height(20))
				cellBox("b", sty.Height(20))
			})
		}, 500, 200, "a", "b")
		checkBoxes(t, b, map[string]Rect{
			"a": {0, 0, 220, 20},
			"b": {230, 0, 220, 20},
		})
	})

	t.Run("PercentTrack and Track.Max", func(t *testing.T) {
		// Width 400, no gap: 25% = 100, Fr(1).Max(80) caps at 80, Fr(1) takes remaining 220.
		b, _ := boxesOf(t, func() {
			Box().Style(sty.Width(400), sty.Columns(sty.Tracks(
				sty.PercentTrack(25),
				sty.Fr(1).Max(80),
				sty.Fr(1),
			))).Children(func() {
				cellBox("p", sty.Height(20))
				cellBox("capped", sty.Height(20))
				cellBox("rest", sty.Height(20))
			})
		}, 500, 100, "p", "capped", "rest")
		checkBoxes(t, b, map[string]Rect{
			"p":      {0, 0, 100, 20},
			"capped": {100, 0, 80, 20},
			"rest":   {180, 0, 220, 20},
		})
	})

	t.Run("AutoFlow column major and AutoColumns", func(t *testing.T) {
		b, _ := boxesOf(t, func() {
			Box().Style(
				sty.Rows(sty.Tracks(sty.Fixed(30), sty.Fixed(30))),
				sty.AutoColumns(sty.Tracks(sty.Fixed(50), sty.Fixed(70))),
				sty.AutoFlow(sty.FlowColumn),
				sty.Gap(10),
				sty.Width(300),
			).Children(func() {
				cellBox("a", sty.Attr{})
				cellBox("b", sty.Attr{})
				cellBox("c", sty.Attr{})
				cellBox("d", sty.Attr{})
			})
		}, 400, 200, "a", "b", "c", "d")
		checkBoxes(t, b, map[string]Rect{
			"a": {0, 0, 50, 30},
			"b": {0, 40, 50, 30},
			"c": {60, 0, 70, 30},
			"d": {60, 40, 70, 30},
		})
	})

	t.Run("AutoFlow dense backfills holes and AutoRows cycles", func(t *testing.T) {
		b, _ := boxesOf(t, func() {
			Box().Style(
				sty.Columns(sty.Repeat(3, sty.Fixed(50))),
				sty.AutoRows(sty.Tracks(sty.Fixed(20), sty.Fixed(40))),
				sty.AutoFlow(sty.FlowRowDense),
				sty.Width(150),
			).Children(func() {
				// Row 0: a at col 0; b spans 2 cols -> col 1..2; wait: make a hole at col 2!
				// a spans 2 (col 0..1), b spans 2 (doesn't fit at col 2 -> moves to row 1 col 0..1),
				// c spans 1 -> dense backfills row 0 col 2!
				cellBox("a", sty.ColumnSpan(2))
				cellBox("b", sty.ColumnSpan(2))
				cellBox("c", sty.Attr{})
			})
		}, 200, 200, "a", "b", "c")
		checkBoxes(t, b, map[string]Rect{
			"a": {0, 0, 100, 20},
			"b": {0, 20, 100, 40},
			"c": {100, 0, 50, 20},
		})
	})
}

func TestRelayoutBoundaryAndDeferredCacheInvalidation(t *testing.T) {
	t.Run("tight boundary isolates dirty descendant and clears on own restyle", func(t *testing.T) {
		innerW := NewSignal[sty.Length](sty.Px(20))
		outerH := NewSignal[sty.Length](sty.Px(30))
		tt := NewTester(func() {
			Column().Style(sty.Width(200), sty.Height(400)).Children(func() {
				for i := range 50 {
					if i == 10 {
						Box().Label("target").Style(sty.Height(outerH)).Children(func() {
							Box().Label("inner").Style(sty.Width(innerW), sty.Height(10))
						})
					} else if i == 11 {
						Box().Label("next").Style(sty.Height(20))
					} else {
						Box().Style(sty.Height(20))
					}
				}
			})
		}, 200, 400)

		// Mutate child inside tight boundary: outer siblings must NOT be re-arranged.
		tt.e.stats = Stats{}
		innerW.Set(sty.Px(80))
		tt.Frame()
		if tt.e.stats.Arranged > 3 {
			t.Errorf("dirty child inside tight boundary arranged %d nodes, want <= 3", tt.e.stats.Arranged)
		}
		if got := box(t, tt, "inner"); !nearF(got.W, 80) {
			t.Errorf("inner width = %v, want 80", got.W)
		}
		if got := box(t, tt, "next"); !nearF(got.Y, 230) {
			t.Errorf("next Y = %v, want 230", got.Y)
		}

		// Now mutate the tight boundary's own height: restyle must clear tight and shift next!
		outerH.Set(sty.Px(60))
		tt.Frame()
		if got := box(t, tt, "next"); !nearF(got.Y, 260) {
			t.Errorf("next Y after outer height change = %v, want 260", got.Y)
		}
	})

	t.Run("deferred offscreen row invalidates hConst when child changes", func(t *testing.T) {
		farH := NewSignal[sty.Length](sty.Px(20))
		tt := NewTester(func() {
			ScrollView().Style(sty.Width(300), sty.Height(200)).Children(func() {
				for i := range 100 {
					if i == 90 {
						Row().Label("farRow").Style(sty.Padding(4)).Children(func() {
							Box().Style(sty.Width(20), sty.Height(farH))
						})
					} else {
						Row().Style(sty.Padding(4)).Children(func() {
							Box().Style(sty.Width(20), sty.Height(20))
						})
					}
				}
			})
		}, 300, 200)

		// Trigger a width resize: farRow stays deferred and uses hConst.
		tt.e.width = 360
		tt.Frame()
		sv := tt.e.n(tt.e.root).first
		beforeContentH := tt.e.ext[sv].contentH
		// 100 rows * (20 + 8) = 2800.
		if !nearF(beforeContentH, 2800) {
			t.Fatalf("initial contentH = %v, want 2800", beforeContentH)
		}

		// Now mutate child height inside the deferred farRow: must invalidate hpass/hConst!
		farH.Set(sty.Px(70))
		tt.Frame()
		afterContentH := tt.e.ext[sv].contentH
		if !nearF(afterContentH, 2850) {
			t.Errorf("contentH after mutating deferred row = %v, want 2850", afterContentH)
		}
	})
}
