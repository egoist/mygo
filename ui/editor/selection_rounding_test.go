package editor

import (
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
)

// A selection's outer corners are round, and the rows between them square.
func TestSelectionRoundedCorners(t *testing.T) {
	ct := newSelectionTest(t, "[    \n    \n    ]")
	rows := ct.bands(3)
	check := func(r ui.Rect, top, bottom bool, what string) {
		tl, tr, bl, br := cornersOf(r)
		ct.wantRound(tl[0], tl[1], top, what+" top left")
		ct.wantRound(tr[0], tr[1], top, what+" top right")
		ct.wantRound(bl[0], bl[1], bottom, what+" bottom left")
		ct.wantRound(br[0], br[1], bottom, what+" bottom right")
	}
	// The first row has no row above it, so its top corners are round, and
	// the row below covers its bottom corners, so they stay square.
	check(rows[0], true, false, "first row")
	// The row between them is covered on both sides, so it stays square.
	check(rows[1], false, false, "middle row")
	// The last row has no row below it, so its bottom corners are round.
	check(rows[2], false, true, "last row")
}

// Where a shorter row follows a longer one, the longer row's corner at the
// step is round, and the shorter row's corner there stays square.
func TestSelectionRoundedStepCorner(t *testing.T) {
	ct := newSelectionTest(t, "[aaaa bbbb\ncc]")
	long, short := ct.bands(2)[0], ct.bands(2)[1]

	// The first row's top corners are round, and its bottom left corner is
	// covered by the shorter row below.
	tl, tr, bl, br := cornersOf(long)
	ct.wantRound(tl[0], tl[1], true, "long top left")
	ct.wantRound(tr[0], tr[1], true, "long top right")
	ct.wantRound(bl[0], bl[1], false, "long bottom left")
	ct.wantRound(br[0], br[1], true, "long bottom right")

	// The shorter row's top corners are covered by the longer row above,
	// and with no row below it, its bottom corners are round.
	tl, tr, bl, br = cornersOf(short)
	ct.wantRound(tl[0], tl[1], false, "short top left")
	ct.wantRound(tr[0], tr[1], false, "short top right")
	ct.wantRound(bl[0], bl[1], true, "short bottom left")
	ct.wantRound(br[0], br[1], true, "short bottom right")
}

// A selection within one line has all its corners round.
func TestSelectionRoundedOneLine(t *testing.T) {
	ct := newSelectionTest(t, "[aa]bb")
	r := ct.bands(1)[0]
	tl, tr, bl, br := cornersOf(r)
	ct.wantRound(tl[0], tl[1], true, "top left")
	ct.wantRound(tr[0], tr[1], true, "top right")
	ct.wantRound(bl[0], bl[1], true, "bottom left")
	ct.wantRound(br[0], br[1], true, "bottom right")
}

// The tick past the end of a line, which the selection goes on past, stays
// square: it reads as the line break.
func TestSelectionRoundedNewlineTick(t *testing.T) {
	ct := newSelectionTest(t, "[aaaa\n]bbbb")
	ed := &ct.st.ed
	band := ct.bands(1)[0]
	tick := ui.Rect{X: band.X + band.W, Y: band.Y, W: ed.view.charWidth * 0.6, H: band.H}
	// The tick's corners are square, though the line's own top left corner
	// is round.
	x := tick.X + tick.W - 1
	ct.wantRound(x, tick.Y, false, "tick top right")
	ct.wantRound(x, tick.Y+tick.H-1, false, "tick bottom right")
	ct.wantRound(band.X, band.Y, true, "band top left")
}

// newSelectionTest is an editor with the text given, its selection blue on
// white, and no carets, whose bands the tests read.
func newSelectionTest(t *testing.T, text string) *editorTest {
	t.Helper()
	ct := newEditorTest(t, "", text)
	ct.st.Theme = &Theme{
		Background:        ui.RGB(255, 255, 255),
		Text:              ui.RGB(0, 0, 0),
		Selection:         ui.RGB(0, 0, 255),
		InactiveSelection: ui.RGB(0, 0, 255),
	}
	ct.st.NoActiveLine, ct.st.LineNumbers, ct.st.NoFolding = true, LineNumbersOff, true
	// The caret at the selection's end would cover the corner it ends at.
	ct.st.CursorShape = CursorNone
	ct.tt.Frame()
	return ct
}

// bands returns the rectangles of the selection on the first n lines, as the
// editor paints them.
func (ct *editorTest) bands(n int) []ui.Rect {
	ct.t.Helper()
	ed := &ct.st.ed
	s := ed.sels[0]
	bs := make([]ui.Rect, n)
	for i := range bs {
		start := max(s.start(), ed.view.text.LineStart(i))
		end := min(s.end(), ed.view.text.LineEnd(i))
		a, _ := ct.st.Rect(start)
		b, _ := ct.st.Rect(end)
		bs[i] = ui.Rect{X: a.X, Y: a.Y, W: b.X - a.X, H: a.H}
	}
	return bs
}

// wantRound wants the pixel at (x, y) to be outside the selection's square
// corner when round is set, and all selection when it is not.
func (ct *editorTest) wantRound(x, y float32, round bool, what string) {
	ct.t.Helper()
	r, g, b := ct.pixel(x, y)
	if round {
		if r == 0 && g == 0 && b == 255 {
			ct.t.Errorf("%s at %.1f,%.1f is square, want round", what, x, y)
		}
		return
	}
	if r != 0 || g != 0 || b != 255 {
		ct.t.Errorf("%s at %.1f,%.1f is %d,%d,%d, want the selection's blue", what, x, y, r, g, b)
	}
}

// cornersOf returns the pixels at the four corners of the rectangle r.
func cornersOf(r ui.Rect) (tl, tr, bl, br [2]float32) {
	x0, x1 := math.Round(float64(r.X)), math.Round(float64(r.X+r.W))-1
	y0, y1 := math.Round(float64(r.Y)), math.Round(float64(r.Y+r.H))-1
	return [2]float32{float32(x0), float32(y0)}, [2]float32{float32(x1), float32(y0)},
		[2]float32{float32(x0), float32(y1)}, [2]float32{float32(x1), float32(y1)}
}
