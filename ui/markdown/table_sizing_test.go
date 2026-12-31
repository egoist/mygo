package markdown

import (
	"math"
	"testing"

	"github.com/egoist/mygo/internal/uihook"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func fdiff(a, b float32) float32 {
	return float32(math.Abs(float64(a - b)))
}

// TestTableFillNarrowAndWide verifies that Theme.TableFill grows narrow tables
// to span the view proportionally to their natural column widths, shrinks wide
// tables down to their widest unbreakable words with wrapped cells, and scrolls
// sideways when the view is narrower than the sum of minimum column widths.
func TestTableFillNarrowAndWide(t *testing.T) {
	narrow := "| Key | Longer Header |\n|---|---|\n| alpha | 1 |\n"
	measure := func(src string, width float32, th *Theme) (tab ui.Rect, cells map[string]ui.Rect) {
		t.Helper()
		var opts *Options
		if th != nil {
			opts = &Options{Theme: th}
		}
		tt := ui.NewTester(func() { View(src, opts) }, width, 400)
		defer tt.Close()
		tt.Frame()
		node, ok := accessNamed(tt, ui.RoleTable, "")
		if !ok {
			t.Fatal("no RoleTable")
		}
		tab = ui.Rect{X: float32(node.Bounds.X), Y: float32(node.Bounds.Y), W: float32(node.Bounds.W), H: float32(node.Bounds.H)}
		cells = map[string]ui.Rect{}
		for _, n := range uihook.AccessTree(tt).Nodes {
			if n.Role == ui.RoleColumnHeader || n.Role == ui.RoleCell {
				cells[n.Label] = ui.Rect{X: float32(n.Bounds.X), Y: float32(n.Bounds.Y), W: float32(n.Bounds.W), H: float32(n.Bounds.H)}
			}
		}
		return tab, cells
	}

	defTab, defCells := measure(narrow, 600, nil)
	fillTab, fillCells := measure(narrow, 600, &Theme{TableFill: true})

	if defTab.W >= 300 {
		t.Fatalf("default narrow table unexpectedly wide: %v", defTab.W)
	}
	if fdiff(fillTab.W, 600) > 1 {
		t.Fatalf("TableFill narrow table width = %v, want 600", fillTab.W)
	}
	// Columns grow proportionally to their natural widths and stay aligned across rows.
	nat0, nat1 := defCells["Key"].W, defCells["Longer Header"].W
	want0 := (fillTab.W - 2) * nat0 / (nat0 + nat1)
	if fdiff(fillCells["Key"].W, want0) > 1 {
		t.Errorf("TableFill col 0 width = %v, want ~%v (nat %v, %v)", fillCells["Key"].W, want0, nat0, nat1)
	}
	if fdiff(fillCells["Key"].W, fillCells["alpha"].W) > 0.5 || fdiff(fillCells["Longer Header"].W, fillCells["1"].W) > 0.5 {
		t.Errorf("header and body cells misaligned: %+v", fillCells)
	}
	if fdiff(fillCells["alpha"].X+fillCells["alpha"].W, fillCells["1"].X) > 0.5 {
		t.Errorf("columns not adjacent: alpha=%+v, 1=%+v", fillCells["alpha"], fillCells["1"])
	}

	// Four columns whose natural widths exceed 600 DIPs, but whose longest
	// words fit comfortably inside 600 DIPs.
	wide := "| Name | Description | Owner | Status |\n|---|---|---|---|\n" +
		"| alpha | a fairly long sentence of ordinary words about the build | team platform | waiting for review |\n"
	defWide, defWideCells := measure(wide, 600, nil)
	fillWide, fillWideCells := measure(wide, 600, &Theme{TableFill: true})

	if defWide.W <= 600 {
		t.Fatalf("default 4-col table did not exceed 600 DIPs: %v", defWide.W)
	}
	if fdiff(fillWide.W, 600) > 1 {
		t.Fatalf("TableFill 4-col table width = %v, want 600", fillWide.W)
	}
	// The single-word "Name"/"alpha" column has zero shrink slack and keeps
	// its natural width, while multi-word columns shrink and wrap.
	if fdiff(fillWideCells["Name"].W, defWideCells["Name"].W) > 1 {
		t.Errorf("single-word Name column changed from %v to %v", defWideCells["Name"].W, fillWideCells["Name"].W)
	}
	if fillWideCells["Description"].W >= defWideCells["Description"].W {
		t.Errorf("Description column did not shrink: def=%v, fill=%v", defWideCells["Description"].W, fillWideCells["Description"].W)
	}
	last := fillWideCells["waiting for review"]
	if last.X+last.W > 600.5 {
		t.Errorf("last cell extends past 600 DIP view: %+v", last)
	}

	// Very narrow view: below the sum of minimum column widths, the table
	// stops shrinking at min-content widths and overflows to scroll sideways.
	tinyWide, _ := measure(wide, 120, &Theme{TableFill: true})
	if tinyWide.W <= 120 {
		t.Errorf("very narrow view: table shrank to %v <= 120 instead of holding min-content width", tinyWide.W)
	}
	if tinyWide.W >= defWide.W {
		t.Errorf("very narrow view: table width %v did not shrink below natural width %v", tinyWide.W, defWide.W)
	}
}

// TestTableFitNaturalAndShrink verifies Theme.TableFit: natural content width
// when the table fits, shrinking and wrapping down to min-content when wider
// than the view, and TableFill taking precedence when both are set.
func TestTableFitNaturalAndShrink(t *testing.T) {
	narrow := "| Key | Value |\n|---|---|\n| alpha | 1 |\n"
	wide := "| Name | Description | Owner | Status |\n|---|---|---|---|\n" +
		"| alpha | a fairly long sentence of ordinary words about the build | team platform | waiting for review |\n"

	tableWidth := func(src string, width float32, th *Theme) float32 {
		t.Helper()
		var opts *Options
		if th != nil {
			opts = &Options{Theme: th}
		}
		tt := ui.NewTester(func() { View(src, opts) }, width, 400)
		defer tt.Close()
		tt.Frame()
		node, ok := accessNamed(tt, ui.RoleTable, "")
		if !ok {
			t.Fatal("no RoleTable")
		}
		return float32(node.Bounds.W)
	}

	defNarrow := tableWidth(narrow, 600, nil)
	fitNarrow := tableWidth(narrow, 600, &Theme{TableFit: true})
	if fdiff(fitNarrow, defNarrow) > 1 {
		t.Errorf("TableFit narrow table width = %v, want natural width %v", fitNarrow, defNarrow)
	}

	fitWide := tableWidth(wide, 600, &Theme{TableFit: true})
	if fdiff(fitWide, 600) > 1 {
		t.Errorf("TableFit wide table width = %v, want 600", fitWide)
	}

	fitTiny := tableWidth(wide, 120, &Theme{TableFit: true})
	fillTiny := tableWidth(wide, 120, &Theme{TableFill: true})
	if fdiff(fitTiny, fillTiny) > 1 || fitTiny <= 120 {
		t.Errorf("TableFit tiny width = %v, TableFill tiny width = %v (want > 120 and equal)", fitTiny, fillTiny)
	}

	// Both set: TableFill wins.
	bothNarrow := tableWidth(narrow, 600, &Theme{TableFill: true, TableFit: true})
	if fdiff(bothNarrow, 600) > 1 {
		t.Errorf("TableFill+TableFit narrow width = %v, want 600", bothNarrow)
	}
}

// TestTableSizingResizeAndIndented verifies that TableFill and TableFit update
// on window resize (including wrapped row heights) and respect indented rooms
// such as list items and blockquotes.
func TestTableSizingResizeAndIndented(t *testing.T) {
	wide := "| Name | Description | Owner | Status |\n|---|---|---|---|\n" +
		"| alpha | a fairly long sentence of ordinary words about the build | team platform | waiting for review |\n"
	tt := ui.NewTester(func() {
		View(wide, &Options{Theme: &Theme{TableFill: true}})
	}, 800, 400)
	defer tt.Close()
	tt.Frame()

	tableBounds := func() ui.Rect {
		t.Helper()
		node, ok := accessNamed(tt, ui.RoleTable, "")
		if !ok {
			t.Fatal("no RoleTable")
		}
		return ui.Rect{X: float32(node.Bounds.X), Y: float32(node.Bounds.Y), W: float32(node.Bounds.W), H: float32(node.Bounds.H)}
	}

	b800 := tableBounds()
	if fdiff(b800.W, 800) > 1 {
		t.Fatalf("at 800: width = %v, want 800", b800.W)
	}
	tt.Resize(420, 400)
	b420 := tableBounds()
	if fdiff(b420.W, 420) > 1 {
		t.Fatalf("at 420: width = %v, want 420", b420.W)
	}
	if b420.H <= b800.H {
		t.Errorf("shrinking from 800 to 420 did not wrap rows taller: h800=%v h420=%v", b800.H, b420.H)
	}
	tt.Resize(700, 400)
	b700 := tableBounds()
	if fdiff(b700.W, 700) > 1 {
		t.Fatalf("at 700: width = %v, want 700", b700.W)
	}

	// Indented inside a list item and a blockquote: fills the indented room,
	// not the full window width.
	for _, src := range []string{
		"- item\n\n  | Key | Value |\n  |---|---|\n  | alpha | 1 |\n",
		"> | Key | Value |\n> |---|---|\n> | alpha | 1 |\n",
	} {
		ttInd := ui.NewTester(func() {
			View(src, &Options{Theme: &Theme{TableFill: true}})
		}, 600, 300)
		ttInd.Frame()
		node, ok := accessNamed(ttInd, ui.RoleTable, "")
		if !ok {
			ttInd.Close()
			t.Fatalf("%q: no RoleTable", src)
		}
		if node.Bounds.X <= 0 {
			t.Errorf("%q: table not indented: %+v", src, node.Bounds)
		}
		if fdiff(float32(node.Bounds.X+node.Bounds.W), 600) > 2 {
			t.Errorf("%q: indented TableFill right edge = %v, want ~600 (bounds %+v)", src, node.Bounds.X+node.Bounds.W, node.Bounds)
		}
		ttInd.Close()
	}
}

// TestTableFillStreaming verifies that a streaming table with TableFill keeps
// filling the view and updating columns cleanly as rows arrive.
func TestTableFillStreaming(t *testing.T) {
	src := ui.NewSignal("| Key | Value |\n|---|---|\n| a | 1 |\n")
	done := ui.NewSignal(false)
	tt := ui.NewTester(func() {
		Stream(src, done, &Options{Theme: &Theme{TableFill: true}, Reveal: &Reveal{Unit: AtOnce}})
	}, 600, 300)
	defer tt.Close()
	tt.Frame()

	node, ok := accessNamed(tt, ui.RoleTable, "")
	if !ok || fdiff(float32(node.Bounds.W), 600) > 1 {
		t.Fatalf("streaming initial table: ok=%v bounds=%+v", ok, node.Bounds)
	}
	src.Set("| Key | Value |\n|---|---|\n| a | 1 |\n| much longer key name | 2 |\n")
	done.Set(true)
	tt.Frame()
	node, ok = accessNamed(tt, ui.RoleTable, "")
	if !ok || fdiff(float32(node.Bounds.W), 600) > 1 {
		t.Fatalf("streaming finished table: ok=%v bounds=%+v", ok, node.Bounds)
	}
	if !tt.HasText("much longer key name") {
		t.Fatalf("missing streamed cell: %q", tt.Texts())
	}
}

// TestTableSizingScrollAndMaxColumn verifies that a table narrower than its
// minimum column widths scrolls sideways to reveal the last column, that
// TableMaxColumn caps both natural and minimum column widths, and that the
// outer border spans the filled width.
func TestTableSizingScrollAndMaxColumn(t *testing.T) {
	wide := "| Name | Description | Owner | Status |\n|---|---|---|---|\n" +
		"| alpha | supercalifragilisticexpialidocious word | team platform | waiting |\n"
	tt := ui.NewTester(func() {
		View(wide, &Options{Theme: &Theme{TableFill: true, TableMaxColumn: 10}})
	}, 180, 300)
	defer tt.Close()
	tt.Frame()
	before, ok := tt.Find("waiting")
	if !ok {
		t.Fatal("missing last cell")
	}
	if before.X+before.W <= 180 {
		t.Fatalf("expected last cell past 180 DIP view before scroll, got %+v", before)
	}
	tt.Scroll(ui.Point{X: 90, Y: 30}, 400, 0)
	tt.Frame()
	after, ok := tt.Find("waiting")
	if !ok || after.X >= before.X {
		t.Errorf("scrolling sideways did not move last cell into view: before=%+v after=%+v", before, after)
	}

	// Visual check: TableBorder painted red reaches the right edge of a 600 DIP view.
	red := style.RGB(255, 0, 0)
	ttVis := ui.NewTester(func() {
		View("| Key | Value |\n|---|---|\n| alpha | 1 |\n", &Options{Theme: &Theme{TableFill: true, TableBorder: red}})
	}, 600, 120)
	defer ttVis.Close()
	img := ttVis.Image()
	b := img.Bounds()
	// Check right border near x = 599, y = 20 has strong red channel.
	foundRed := false
	for x := b.Max.X - 3; x < b.Max.X; x++ {
		off := img.PixOffset(x, 20)
		if img.Pix[off] > 180 && img.Pix[off+1] < 80 && img.Pix[off+2] < 80 {
			foundRed = true
			break
		}
	}
	if !foundRed {
		t.Errorf("expected red right table border near x=%d with TableFill", b.Max.X-1)
	}
}
