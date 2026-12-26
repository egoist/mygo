package ui

import (
	"testing"

	"github.com/egoist/mygo/style"
)

// A panel that says how large it gets opens on the side it stays on.
func TestPlacementRoom(t *testing.T) {
	for _, tc := range []struct {
		room   float32
		change bool
	}{{0, true}, {250, false}} {
		tall := NewSignal(false)
		var panel Element
		open := NewSignal(true)
		tt := NewTester(func() {
			anchor := Box().Style(style.Height(20), style.Width(50), style.Margin(150, 0, 0, 0))
			PopoverBase(anchor, open, func(p Element) {
				panel = p
				p.SetAttachedPlacement(Placement{Side: SideTop, Room: tc.room})
				Box().Style(style.Width(80), style.Height(func() style.Length {
					if tall.Get() {
						return 250
					}
					return 40
				}))
			})
		}, 300, 500)
		tt.Frame()
		before := panel.AttachedPlacement().Side
		tall.Set(true)
		tt.Frame()
		tt.Frame()
		if after := panel.AttachedPlacement().Side; (after != before) != tc.change {
			t.Errorf("room %v: went from side %v to %v", tc.room, before, after)
		}
		tt.Close()
	}
}
