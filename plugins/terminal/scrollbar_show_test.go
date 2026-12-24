package terminal

import (
	"testing"

	"github.com/egoist/mygo/internal/bartime"
	"github.com/egoist/mygo/ui"
)

// Under a theme with ScrollbarsWhileScrolling the terminal's bar shows as the
// user scrolls the scrollback, and for a moment after, not as the pointer is
// over the terminal nor as output comes.
func TestScrollbarWhileScrolling(t *testing.T) {
	loadLib(t)
	term, err := New(Options{Conn: newPipe()})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	tt := newTester(func() {
		th := *ui.LightTheme()
		th.ScrollbarStyle.Show = ui.ScrollbarsWhileScrolling
		ui.Current().SetTheme(&th)
		show(term)
	}, 400, 200)
	shows := func() bool {
		img := tt.Image()
		s := img.Bounds().Dx() / 400
		for y := range 200 {
			if img.RGBAAt(394*s, y*s) != img.RGBAAt(380*s, y*s) {
				return true
			}
		}
		return false
	}
	pass := func() {
		tt.Advance(bartime.Hold)
		tt.Frame()
		tt.Advance(bartime.Fade)
		tt.Frame()
	}
	term.Feed([]byte(lines(0, 100, "line ")))
	tt.Move(100, 100)
	tt.Frame()
	if shows() {
		t.Error("the bar shows as the pointer rests over the terminal")
	}
	term.Feed([]byte(lines(100, 110, "line ")))
	tt.Frame()
	if shows() {
		t.Error("the bar shows as output comes")
	}
	tt.Wheel(100, 100, 0, -40)
	tt.Frame()
	if !shows() {
		t.Fatal("the bar does not show as the user scrolls")
	}
	for range 3 {
		pass() // the wheel's glide first
	}
	if shows() {
		t.Error("the bar stays after the scroll")
	}
	term.Feed([]byte(lines(110, 120, "line ")))
	tt.Frame()
	if shows() {
		t.Error("the bar shows as output comes below a viewport that stays")
	}
}
