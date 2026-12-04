package ui

import (
	"testing"

	"github.com/egoist/mygo/style"
)

// sbRowLook returns the background and text color of row i of l.
func sbRowLook[T any, K comparable](tt *Tester, l *ListElement[T, K], i int) (bg, fg style.Color) {
	st := tt.e.style(nodeOfRow(l, i))
	return st.Background, st.TextColor
}

// sbAccent reports whether row i of l shows chosen in the accent, sbGray
// in gray with the text's own color.
func sbAccent[T any, K comparable](tt *Tester, l *ListElement[T, K], i int) bool {
	bg, fg := sbRowLook(tt, l, i)
	return tt.e.n(nodeOfRow(l, i)).state&stateChecked != 0 && bg == style.Palette.Accent && fg == style.Palette.AccentText
}

func sbGray[T any, K comparable](tt *Tester, l *ListElement[T, K], i int) bool {
	bg, fg := sbRowLook(tt, l, i)
	return tt.e.n(nodeOfRow(l, i)).state&stateChecked != 0 && bg == style.Palette.SurfacePressed && !fg.IsSet()
}

// TestListSelectionGraysWithoutFocus checks that a list shows its chosen
// row in the accent only while it has the focus, and in gray with the
// text's own color otherwise, as AppKit's tables and Sidebar: of two lists,
// the one the keys move stands out.
func TestListSelectionGraysWithoutFocus(t *testing.T) {
	sa, sb := NewSignal(1), NewSignal(2)
	var a, b *ListElement[int, int]
	tt := NewTester(func() {
		Row().Style(Style{Width: style.Fill, Height: style.Fill, Align: style.Stretch}).Children(func() {
			a = List(ints(5), self, func(i int, r ListRow) { Textf("a%d", i) }).Select(sa).Style(Style{Width: style.Px(150)})
			b = List(ints(5), self, func(i int, r ListRow) { Textf("b%d", i) }).Select(sb).Style(Style{Width: style.Px(150)})
		})
	}, 300, 300)
	if !sbGray(tt, a, 1) || !sbGray(tt, b, 2) {
		t.Fatal("chosen rows of lists without the focus show in the accent")
	}
	if err := tt.Click("a1"); err != nil {
		t.Fatal(err)
	}
	if !sbAccent(tt, a, 1) || !sbGray(tt, b, 2) {
		t.Fatalf("list a has the focus: a1 accent %v, b2 gray %v", sbAccent(tt, a, 1), sbGray(tt, b, 2))
	}
	// A window drawn inactive fades the focused list's accent.
	th := tt.e.theme
	r := tt.e.windowRect(tt.e.shownBox(nodeOfRow(a, 1)))
	at := Point{r.X + r.W - 6, r.Y + r.H/2}
	tt.SetWindowActive(false)
	if got, want := themePixel(tt, at.X, at.Y), th.Resolve(th.InactiveAccent); got != want {
		t.Errorf("inactive window: a1 paints %v, want %v", got, want)
	}
	tt.SetWindowActive(true)
	if err := tt.Click("b2"); err != nil {
		t.Fatal(err)
	}
	if !sbGray(tt, a, 1) || !sbAccent(tt, b, 2) {
		t.Fatalf("list b has the focus: a1 gray %v, b2 accent %v", sbGray(tt, a, 1), sbAccent(tt, b, 2))
	}
	// The gray row takes no hover color over it, as painted.
	tt.MoveTo(at)
	if got, want := themePixel(tt, at.X, at.Y), th.Resolve(style.Palette.SurfacePressed); got != want {
		t.Errorf("hovered: a1 paints %v, want %v", got, want)
	}
}

// sbArrowInk returns the color of the arrow of row i of tree l: the
// pixel of its box farthest from the row's background.
func sbArrowInk(t *testing.T, tt *Tester, row nodeID) style.Color {
	t.Helper()
	e := tt.e
	start := e.n(row).first
	if start == 0 || e.n(start).first == 0 {
		t.Fatal("the row has no arrow")
	}
	arrow := e.n(start).first
	for arrow != 0 && e.x(arrow).draw == nil {
		arrow = e.n(arrow).next
	}
	if arrow == 0 {
		t.Fatal("the row's arrow draws nothing")
	}
	img := tt.Image()
	r := e.windowRect(e.shownBox(arrow))
	rb := e.windowRect(e.shownBox(row))
	back := img.RGBAAt(int(rb.X+2), int(rb.Y+2))
	var best style.Color
	far := -1
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		for x := int(r.X); x < int(r.X+r.W); x++ {
			c := img.RGBAAt(x, y)
			d := sbDist(c.R, back.R) + sbDist(c.G, back.G) + sbDist(c.B, back.B)
			if d > far {
				far, best = d, style.RGBA(c.R, c.G, c.B, 1)
			}
		}
	}
	return best
}

func sbDist(a, b uint8) int {
	if a > b {
		return int(a - b)
	}
	return int(b - a)
}

// sbNearer reports whether c is nearer to a than to b.
func sbNearer(c, a, b style.Color) bool {
	d := func(x, y style.Color) int {
		return sbDist(x.R, y.R)*sbDist(x.R, y.R) + sbDist(x.G, y.G)*sbDist(x.G, y.G) + sbDist(x.B, y.B)*sbDist(x.B, y.B)
	}
	return d(c, a) < d(c, b)
}

// TestTableRowsAndOutlineGrayWithoutFocus checks the chosen row of a
// Table that chooses rows, and the arrow of a tree's chosen row, which
// stays muted on the gray rather than in the accent's text.
func TestTableRowsAndOutlineGrayWithoutFocus(t *testing.T) {
	tsel, osel, value := NewSignal(1), NewSignal(""), NewSignal("")
	var tb *TableElement[int, int]
	var tr *TreeElement[string, string]
	tt := NewTester(func() {
		Column().Style(Style{Width: style.Fill, Height: style.Fill}).Children(func() {
			TextInput(value).Label("field")
			tb = Table(ints(3), self, []TableColumn{{Title: "Name"}}, func(row, col int) { Textf("t%d", row) }).
				Select(tsel).Style(Style{Height: style.Px(120), Grow: -1})
			tr = Tree([]string{"src", "docs"}, pathKey, outlineKids, func(p string, r TreeRow) { Text(baseName(p)) }).Select(osel)
		})
	}, 400, 400)
	th := tt.e.theme
	if err := tt.Click("t1"); err != nil {
		t.Fatal(err)
	}
	if bg, _ := sbRowLook(tt, tb.Rows, 1); bg != style.Palette.Accent {
		t.Fatalf("focused table: its row shows %v", bg)
	}
	if err := tt.Click("src"); err != nil {
		t.Fatal(err)
	}
	row := nodeOfRow(tr.ListElement, 0)
	tbg, _ := sbRowLook(tt, tb.Rows, 1)
	obg, _ := sbRowLook(tt, tr.ListElement, 0)
	text, muted := th.Resolve(style.Palette.AccentText), th.Resolve(style.Palette.TextMuted)
	if ink := sbArrowInk(t, tt, row); tbg != style.Palette.SurfacePressed || obg != style.Palette.Accent || !sbNearer(ink, text, muted) {
		t.Fatalf("focused outline: table row %v, outline row %v, arrow %v", tbg, obg, ink)
	}
	if err := tt.Click("field"); err != nil {
		t.Fatal(err)
	}
	obg, _ = sbRowLook(tt, tr.ListElement, 0)
	if ink := sbArrowInk(t, tt, row); obg != style.Palette.SurfacePressed || !sbNearer(ink, muted, text) {
		t.Errorf("outline without the focus: row %v, arrow %v", obg, ink)
	}
}

// TestTableCellsGrayWithoutFocus checks that the block of a table
// choosing cells shows in gray, with the text's own color, while the
// table does not have the focus, and that CellsStyle's colors stay.
func TestTableCellsGrayWithoutFocus(t *testing.T) {
	for _, look := range []CellsStyle{{}, {Cell: style.Hex("#ffeeaa"), CellText: style.Hex("#112233")}} {
		value := NewSignal("")
		rows := NewSet[int]()
		cells := NewSignal(ColumnRange{})
		cols := []TableColumn{{Title: "#", RowHeader: true, Width: 40, Fixed: true}, {Title: "A"}, {Title: "B"}}
		tt := NewTester(func() {
			Column().Style(Style{Width: style.Fill, Height: style.Fill}).Children(func() {
				TextInput(value).Label("field")
				Table(ints(4), self, cols, func(row, col int) { Textf("r%dc%d", row, col) }).
					SelectMany(rows).CellsStyle(look).CellSelect(cells)
			})
		}, 400, 300)
		if err := tt.Click("r1c2"); err != nil {
			t.Fatal(err)
		}
		cell := func() (style.Color, style.Color) {
			st := tt.e.style(cellNode(tt, "r1c2"))
			return st.Background, st.TextColor
		}
		bg, fg := cell()
		wantBg, wantFg := style.Palette.Accent, style.Palette.AccentText
		if look.Cell.IsSet() {
			wantBg, wantFg = look.Cell, look.CellText
		}
		if bg != wantBg || fg != wantFg {
			t.Fatalf("focused table: the cell shows %v under %v", bg, fg)
		}
		if err := tt.Click("field"); err != nil {
			t.Fatal(err)
		}
		bg, fg = cell()
		if look.Cell.IsSet() {
			if bg != look.Cell || fg != look.CellText {
				t.Errorf("CellsStyle without the focus: the cell shows %v under %v", bg, fg)
			}
			continue
		}
		if bg != style.Palette.SurfacePressed || fg.IsSet() {
			t.Fatalf("table without the focus: the cell shows %v, its text %v", bg, fg)
		}
	}
}
