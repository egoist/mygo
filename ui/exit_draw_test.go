package ui

import (
	"testing"
	"time"
)

// An Element a Draw callback closed over is of the pass it was built in.
// The copy an Exit transition paints replays that callback in a later pass:
// its handles read as absent, not panic (issue #2644).
func TestExitCopyDrawReadsElement(t *testing.T) {
	open := true
	var reads []struct{ valid, focus bool }
	tr := NewTester(func(c *Context) {
		if !open {
			return
		}
		panel := Box(c).Size(300, 200).Transition(ElementTransition{
			Duration: 200 * time.Millisecond,
			Exit:     &Motion{Opacity: 0},
		})
		panel.Children(func() {
			box := Box(c).Size(100, 100).Focusable().FocusRing(false)
			box.Draw(func(p *Painter, r Rect) {
				reads = append(reads, struct{ valid, focus bool }{box.Valid(), box.FocusVisible()})
			})
		})
	}, 500, 400)
	tr.Frame()
	reads = nil
	open = false
	tr.Frame()
	tr.Advance(50 * time.Millisecond)
	tr.Frame()
	if len(reads) == 0 {
		t.Fatal("the leaving copy did not draw")
	}
	for _, r := range reads {
		if r.valid || r.focus {
			t.Errorf("the leaving copy read its element as %+v", r)
		}
	}
}
