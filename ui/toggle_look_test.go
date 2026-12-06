package ui

import (
	"testing"

	"github.com/egoist/mygo/internal/scene"
)

// The toggles that mark their state in a box or a dot (Checkbox,
// CheckboxState, CheckboxGroup, Radio) and Switch look as they did before
// 1.0.

// toggleMarks are the toggles marking their state in a box or a dot, each
// on, without a label where it can have none.
var toggleMarks = []struct {
	name string
	view func()
}{
	{"Checkbox", func() { Checkbox(NewSignal(true), "") }},
	{"CheckboxState", func() { CheckboxState(NewSignal(CheckMixed), "") }},
	{"CheckboxGroup", func() { CheckboxGroup("All", func() { Checkbox(NewSignal(true), "") }) }},
	{"Radio", func() { Radio(NewSignal(1), 1, "") }},
}

// marks returns the fills of tt's scene 16 DIPs wide and high: the boxes
// and dots.
func marks(tt *Tester) []scene.Op {
	var ms []scene.Op
	for _, op := range tt.scene().Ops {
		if op.Kind == scene.OpFill && op.Rect.W == 16 && op.Rect.H == 16 {
			ms = append(ms, op)
		}
	}
	return ms
}

// A box or a dot that is on is a fill in the accent, without a border: a
// border in the accent showed darker over the fill while it was disabled,
// at half its opacity, and rounded its edge otherwise.
func TestToggleOnHasNoBorder(t *testing.T) {
	for _, k := range toggleMarks {
		for _, disabled := range []bool{false, true} {
			tt := NewTester(func() { Column().Disabled(disabled).Children(k.view) }, 200, 100)
			tt.Frame()
			accent := sceneColor(tt.e.theme.Resolve(tt.e.theme.Accent))
			ms := marks(tt)
			if len(ms) == 0 {
				t.Fatalf("%s, disabled %v: no box: %+v", k.name, disabled, tt.scene().Ops)
			}
			for _, op := range ms {
				if op.Color != accent || op.Border != [4]float32{} {
					t.Errorf("%s, disabled %v: the mark that is on is %v with a border %v of %v, want %v without one",
						k.name, disabled, op.Color, op.Border, op.BorderColor, accent)
				}
			}
		}
	}
}
