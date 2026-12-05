package ui

import (
	"testing"

	s "github.com/egoist/mygo/style"
)

// A Style function reading Focused or FocusWithin follows the focus as it
// moves, and as what has it goes away: they read e.focused, no signal, so
// a field styled by its input's focus kept its first look.
func TestFocusedIsASignal(t *testing.T) {
	show := NewSignal(true)
	var focused, within bool
	tt := NewTester(func() {
		Column().Children(func() {
			field := Row()
			var in Element
			field.Children(func() {
				Dynamic(func() {
					if show.Get() {
						in = TextInput(NewSignal("")).Label("in")
					}
				})
			})
			field.Style(s.Dynamic(func() s.Attr {
				focused = in.Focused()
				return cstyle{}
			}))
			field.Style(s.Dynamic(func() s.Attr {
				within = field.FocusWithin()
				return cstyle{}
			}))
			Button("other").Label("other")
		})
	}, 300, 200)
	check := func(when string, want bool) {
		t.Helper()
		if focused != want || within != want {
			t.Fatalf("%s: Focused %v, FocusWithin %v, want %v", when, focused, within, want)
		}
	}
	check("at first", false)
	tt.Click("in")
	check("focused", true)
	tt.Click("other")
	check("focus moved on", false)
	tt.Click("in")
	check("focused again", true)
	// Removed, nothing in the field has the focus.
	show.Set(false)
	tt.Frame()
	if within {
		t.Fatal("FocusWithin still true after the input went")
	}
}
