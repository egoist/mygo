package ui

import (
	"testing"

	"github.com/egoist/mygo/style"
)

// Elements made already ignoring input cannot be under the pointer:
// making them is no hit test of their own; the frame rehovers once for
// them all (#3302). A frame that moved nothing asks for no new one.
func TestIgnoreInputMadeHoversOnce(t *testing.T) {
	show := NewSignal(false)
	tt := NewTester(func() {
		Column().Children(func() {
			Show(show, func() {
				for i := 0; i < 12; i++ {
					Box().Style(style.Height(20)).IgnoreInput(true)
				}
			})
		})
	}, 300, 500)
	tt.MoveTo(Point{50, 50})
	before := tt.Stats().Hovers
	show.Set(true)
	tt.Frame()
	if d := tt.Stats().Hovers - before; d > 1 {
		t.Errorf("mounting 12 rows ignoring input made %d hit tests, want at most the frame's", d)
	}
	tt.Frame()
	before = tt.Stats().Hovers
	tt.Frame()
	if d := tt.Stats().Hovers - before; d != 0 {
		t.Errorf("a frame that moved nothing made %d hit tests, want none", d)
	}
}
