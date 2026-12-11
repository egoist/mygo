package ui

import "testing"

// Mounting or re-theming a Themed marks its own subtree, not the
// window's: the siblings beside it do not paint again (#3301).
func TestThemedMarksOnlyItsSubtree(t *testing.T) {
	show := NewSignal(false)
	th := NewSignal[*Theme](DarkTheme())
	compact := *DarkTheme()
	compact.Radius = 12
	tt := NewTester(func() {
		Column().Children(func() {
			for i := 0; i < 40; i++ {
				Textf("sibling %02d", i)
			}
			Show(show, func() {
				Themed(th).Children(func() {
					Button("inside")
					Text("inside words")
				})
			})
		})
	}, 400, 1200)
	tt.e.stats = Stats{}
	show.Set(true)
	tt.Frame()
	if p := tt.Stats().Painted; p > 25 {
		t.Errorf("mounting a Themed repainted %d nodes, want the subtree's", p)
	}
	// Re-theming it is the same: its own tree, not the window's.
	tt.e.stats = Stats{}
	th.Set(&compact)
	tt.Frame()
	if p := tt.Stats().Painted; p > 25 {
		t.Errorf("re-theming repainted %d nodes, want the subtree's", p)
	}
	if m := tt.Stats().Measured; m > 40 {
		t.Errorf("re-theming measured %d nodes, want the subtree's and its parents'", m)
	}
}
