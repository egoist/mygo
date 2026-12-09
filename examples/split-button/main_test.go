package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestSplitButtonMenu clicks the arrow, chooses app-built rows, toggles
// the check item and picks a format from the submenu.
func TestSplitButtonMenu(t *testing.T) {
	tt := ui.NewTester(view, 560, 360)
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Saved the document") {
		t.Fatalf("after Save: %q", tt.Texts())
	}
	if err := tt.Click("More options"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Auto save") || !tt.HasText("Export") {
		t.Fatalf("the arrow opened %q", tt.Texts())
	}
	if err := tt.Click("Save as…"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Chose Save as…") {
		t.Fatalf("after Save as…: %q", tt.Texts())
	}
	if err := tt.Click("More options"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Auto save"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Auto save is off") || !tt.HasText("Auto save: off") {
		t.Fatalf("after Auto save: %q", tt.Texts())
	}
	if err := tt.Click("More options"); err != nil {
		t.Fatal(err)
	}
	tt.Hover("Export")
	if !tt.HasText("As PDF") {
		t.Fatalf("the submenu did not open: %q", tt.Texts())
	}
	if err := tt.Click("As PNG"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Exported as PNG") {
		t.Fatalf("after As PNG: %q", tt.Texts())
	}
}
