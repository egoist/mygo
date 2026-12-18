package editor

import "testing"

func TestDiffEditableOriginal(t *testing.T) {
	d := &DiffState{
		Old:              NewBuffer("alpha\nbeta\n"),
		New:              NewBuffer("alpha\ngamma\n"),
		Layout:           DiffSplit,
		EditableOriginal: true,
	}
	d.ensure()
	if d.sideOptions(true).readOnly {
		t.Fatal("split old side should be editable when EditableOriginal is true")
	}
	if !d.sideOptions(false).readOnly {
		t.Fatal("new side should stay read-only when Editable is false")
	}

	// Unified layout keeps the original side read-only.
	d.Layout = DiffUnified
	if !d.sideOptions(true).readOnly {
		t.Fatal("unified old side should stay read-only")
	}
}
