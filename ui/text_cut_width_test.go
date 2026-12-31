package ui

import (
	"math"
	"testing"

	"github.com/egoist/mygo/style"
)

// TestSingleLineCutTextFitsDrawnWidth verifies that an auto-sized single-line
// text cut with an ellipsis sizes its box to the line it actually draws
// ("…" included), so the next sibling sits one gap after the line rather than
// a gap plus unused slack (#3226).
func TestSingleLineCutTextFitsDrawnWidth(t *testing.T) {
	const (
		long  = "A label far too long for the room it has"
		short = "A short label"
		wide  = "Wide capitals MMMMMMMMMMMMMMMMMMMMMMMM"
		kern  = "ToToToToToToToToToToToToToToToToToToTo"
	)
	const gap = float32(6)

	checkRow := func(t *testing.T, name, str string, rowStyle, textStyle style.Attr, maxW float32) {
		t.Helper()
		var el Element
		var drawn float32
		var cut bool
		tt := NewTester(func() {
			attrs := style.Of(style.FontSize(13), style.SingleLine(true))
			if maxW > 0 {
				l := Current().ShapeText(str, attrs, maxW)
				drawn, cut = l.Width, l.Truncated
			}
			Row().Style(rowStyle).Children(func() {
				el = Text(str).Label("cut").Style(textStyle)
				Text("/").Style(style.FontSize(13))
			})
		}, 400, 100)
		defer tt.Close()
		tt.Frame()
		slash, ok := tt.Find("/")
		if !ok {
			t.Fatalf("%s: no /", name)
		}
		l := layoutOf(t, tt, "cut")
		box := el.LayoutBounds()
		if maxW > 0 && cut {
			if !l.Truncated {
				t.Errorf("%s: expected painted layout to be truncated", name)
			}
			if math.Abs(float64(l.Width-drawn)) > 0.5 {
				t.Errorf("%s: painted line width %v drifted from shaped %v (possible double truncation)", name, l.Width, drawn)
			}
		}
		if math.Abs(float64(box.W-l.Width)) > 0.05 {
			t.Errorf("%s: box.W=%v != drawn line width=%v (slack=%v)", name, box.W, l.Width, box.W-l.Width)
		}
		if gotGap := slash.X - (box.X + l.Width); math.Abs(float64(gotGap-gap)) > 0.05 {
			t.Errorf("%s: gap before '/' is %v, want %v (box=%+v slash=%+v)", name, gotGap, gap, box, slash)
		}
	}

	// FastRow path: MaxWidth(120) with SingleLine and MaxLines(1).
	for _, str := range []string{short, long, wide, kern} {
		checkRow(t, "fastRow/SingleLine/"+str[:10], str,
			style.Of(style.Gap(gap), style.Align(style.Start)),
			style.Of(style.FontSize(13), style.SingleLine(true), style.MaxWidth(120), style.Shrink(1), style.MinWidth(0)),
			120)
		checkRow(t, "fastRow/MaxLines1/"+str[:10], str,
			style.Of(style.Gap(gap), style.Align(style.Start)),
			style.Of(style.FontSize(13), style.MaxLines(1), style.MaxWidth(120), style.Shrink(1), style.MinWidth(0)),
			120)
	}

	// General flex path (vertical Margin forces flex instead of fastRow).
	checkRow(t, "flex/SingleLine", long,
		style.Of(style.Gap(gap), style.Align(style.Start)),
		style.Of(style.FontSize(13), style.SingleLine(true), style.MaxWidth(120), style.Margin(1, 0, 0, 0)),
		120)
	// Row shrinking without MaxWidth (fastRow and general flex).
	checkRow(t, "fastRow/shrink", long,
		style.Of(style.Width(150), style.Gap(gap), style.Align(style.Start)),
		style.Of(style.FontSize(13), style.SingleLine(true)),
		0)
	checkRow(t, "flex/shrink", long,
		style.Of(style.Width(150), style.Gap(gap), style.Align(style.Start)),
		style.Of(style.FontSize(13), style.SingleLine(true), style.Margin(1, 0, 0, 0)),
		0)
}

// TestSingleLineCutTextEdges verifies padding, MinWidth, explicit Width, Grow,
// Column alignment, intrinsic chip sizing, TruncateMiddle/Start, and sibling
// Grow reclamation when a single-line text is cut.
func TestSingleLineCutTextEdges(t *testing.T) {
	const long = "A label far too long for the room it has"

	// Padding: border box = drawn + 2*padX, with no extra truncation pass.
	t.Run("padding", func(t *testing.T) {
		var el Element
		tt := NewTester(func() {
			Row().Style(style.Gap(6), style.Align(style.Start)).Children(func() {
				el = Text(long).Label("padded").Style(
					style.FontSize(13), style.SingleLine(true), style.MaxWidth(120), style.Padding(4, 8),
				)
				Text("/").Style(style.FontSize(13))
			})
		}, 400, 100)
		defer tt.Close()
		tt.Frame()
		l := layoutOf(t, tt, "padded")
		box := el.LayoutBounds()
		if !l.Truncated || math.Abs(float64(box.W-(l.Width+16))) > 0.05 {
			t.Errorf("padded cut box.W=%v, want l.Width+16=%v (truncated=%v)", box.W, l.Width+16, l.Truncated)
		}
		if box.W >= 120 {
			t.Errorf("expected padded cut box to tighten below 120, got %v", box.W)
		}
	})

	// Explicit Width, Grow(1), Column Stretch, and MinWidth are all respected.
	t.Run("explicit bounds preserved", func(t *testing.T) {
		var fixed, grown, stretched, minFloored, colStart, chipRow, growSibling Element
		tt := NewTester(func() {
			Column().Style(style.Width(300)).Children(func() {
				Row().Style(style.Align(style.Start)).Children(func() {
					fixed = Text(long).Style(style.FontSize(13), style.SingleLine(true), style.Width(120))
				})
				Row().Style(style.Width(200), style.Gap(6), style.Align(style.Start)).Children(func() {
					grown = Text(long).Style(style.FontSize(13), style.SingleLine(true), style.Grow(1))
					Box().Style(style.Width(40), style.Height(16), style.NoShrink(true))
				})
				stretched = Text(long).Style(style.FontSize(13), style.SingleLine(true))
				Row().Style(style.Align(style.Start)).Children(func() {
					minFloored = Text(long).Style(style.FontSize(13), style.SingleLine(true), style.MaxWidth(120), style.MinWidth(119))
				})
				Column().Style(style.Align(style.Start)).Children(func() {
					colStart = Text(long).Label("colStart").Style(style.FontSize(13), style.SingleLine(true), style.MaxWidth(120))
					chipRow = Row().Style(style.Gap(6), style.Align(style.Start)).Children(func() {
						Text(long).Label("chipText").Style(style.FontSize(13), style.SingleLine(true), style.MaxWidth(120))
						Text("/").Label("chipSlash").Style(style.FontSize(13))
					})
				})
				Row().Style(style.Width(300), style.Gap(6), style.Align(style.Start)).Children(func() {
					Text(long).Label("besideGrow").Style(style.FontSize(13), style.SingleLine(true), style.MaxWidth(120))
					growSibling = Box().Style(style.Grow(1), style.Height(16))
				})
			})
		}, 400, 400)
		defer tt.Close()
		tt.Frame()

		if w := fixed.LayoutBounds().W; w != 120 {
			t.Errorf("explicit Width(120) changed to %v", w)
		}
		if w := grown.LayoutBounds().W; math.Abs(float64(w-154)) > 0.1 {
			t.Errorf("Grow(1) in 200-wide row = %v, want 154", w)
		}
		if w := stretched.LayoutBounds().W; w != 300 {
			t.Errorf("stretched Column child = %v, want 300", w)
		}
		if w := minFloored.LayoutBounds().W; w < 119 {
			t.Errorf("MinWidth(119) not respected: %v", w)
		}
		lCol := layoutOf(t, tt, "colStart")
		if math.Abs(float64(colStart.LayoutBounds().W-lCol.Width)) > 0.05 {
			t.Errorf("Column Align(Start) box.W=%v != drawn=%v", colStart.LayoutBounds().W, lCol.Width)
		}
		lChip := layoutOf(t, tt, "chipText")
		slashBox, _ := tt.Find("chipSlash")
		wantChip := lChip.Width + 6 + slashBox.W
		if math.Abs(float64(chipRow.LayoutBounds().W-wantChip)) > 0.1 {
			t.Errorf("chip Row width=%v, want tight %v", chipRow.LayoutBounds().W, wantChip)
		}
		lBeside := layoutOf(t, tt, "besideGrow")
		if want := 300 - lBeside.Width - 6; math.Abs(float64(growSibling.LayoutBounds().W-want)) > 0.1 {
			t.Errorf("Grow sibling did not reclaim slack: got %v, want %v", growSibling.LayoutBounds().W, want)
		}
	})

	// TruncateMiddle and TruncateStart also tighten to their drawn line width.
	t.Run("truncate middle and start", func(t *testing.T) {
		const path = "src/components/settings/appearance/theme/picker.go"
		for _, mode := range []string{"middle", "start"} {
			var el Element
			tt := NewTester(func() {
				Row().Style(style.Gap(6), style.Align(style.Start)).Children(func() {
					el = Text(path).Label("cut").Style(style.FontSize(13), style.SingleLine(true), style.MaxWidth(120))
					if mode == "middle" {
						el.TruncateMiddle()
					} else {
						el.TruncateStart()
					}
					Text("/").Style(style.FontSize(13))
				})
			}, 400, 100)
			tt.Frame()
			l := layoutOf(t, tt, "cut")
			box := el.LayoutBounds()
			if !l.Truncated || math.Abs(float64(box.W-l.Width)) > 0.05 {
				t.Errorf("%s: box.W=%v != drawn=%v (truncated=%v)", mode, box.W, l.Width, l.Truncated)
			}
			tt.Close()
		}
	})
}
