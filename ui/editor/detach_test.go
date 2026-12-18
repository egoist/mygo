package editor

import "testing"

func TestEditorDetachClearsGestureAndPointerCursorDoesNotDrag(t *testing.T) {
	ct := newEditorTest(t, "", "alpha beta gamma\nsecond line\n")
	ed := &ct.st.ed

	// Start a real pointer gesture via InputPointerDown.
	ed.input(InputEvent{Kind: InputPointerDown, X: 20, Y: 10, Button: 0})
	if !ed.gesture.active {
		t.Fatal("expected pointer down to activate gesture")
	}
	before := ct.st.Selection()

	// Unpressed hover movement through PointerCursor must not drag the selection.
	ed.PointerCursor(120, 10)
	if got := ct.st.Selection(); got != before {
		t.Fatalf("PointerCursor dragged selection from %+v to %+v", before, got)
	}

	// Detaching must clear active gesture and scrollbar drag state.
	ed.scrollbar.active = true
	ed.detach()
	if ed.gesture.active || ed.scrollbar.active {
		t.Fatalf("detach retained drag state: gesture=%v scrollbar=%v", ed.gesture.active, ed.scrollbar.active)
	}
}
