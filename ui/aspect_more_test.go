package ui

import (
	"testing"

	"github.com/egoist/mygo/style"
)

// A height bounded by MaxHeight gives the width its aspect ratio asks,
// as one bounded by MinHeight does: the bound comes first.
func TestAspectRatioOfABoundedHeight(t *testing.T) {
	for _, c := range []struct {
		name string
		s    style.Attr
		w, h float32
	}{
		{"max", style.Of(style.Height(style.Fill), style.MaxHeight(100), style.AspectRatio(2)), 200, 100},
		{"min", style.Of(style.Height(20), style.MinHeight(50), style.AspectRatio(2)), 100, 50},
	} {
		t.Run(c.name, func(t *testing.T) {
			var el Element
			tt := NewTester(func() {
				Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Start)).Children(func() {
					el = Box().Style(c.s)
				})
			}, 500, 500)
			if r := tt.e.absRect(el.id); r.W != c.w || r.H != c.h {
				t.Errorf("laid out %v×%v, want %v×%v", r.W, r.H, c.w, c.h)
			}
		})
	}
}
