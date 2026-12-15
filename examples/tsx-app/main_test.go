package main

import (
	"testing"

	"github.com/egoist/mygo/tsx"
	"github.com/egoist/mygo/ui"
)

func TestTSXApp(t *testing.T) {
	app, counter, _ := newApp()
	defer app.Close()
	tt := ui.NewTester(app.ViewFunc(), 520, 560)
	defer tt.Close()

	if !tt.HasText("MyGo TSX") {
		t.Fatalf("missing title; texts=%q", tt.Texts())
	}
	if !tt.HasText("1 left") {
		t.Fatalf("expected 1 left initially; texts=%q", tt.Texts())
	}
	if !tt.HasText("Write native UI in TSX") {
		t.Fatalf("missing initial todo checkbox label; texts=%q", tt.Texts())
	}
	if !tt.HasText("Call Go at near-native speed") {
		t.Fatalf("missing second todo checkbox label; texts=%q", tt.Texts())
	}

	// Click Increment button in TSX -> mutates shared Go signal
	if err := tt.Click("Increment"); err != nil {
		t.Fatal(err)
	}
	if got := counter.Get(); got != 1 {
		t.Fatalf("shared Go signal counter = %d, want 1", got)
	}

	// Mutate shared Go signal directly from Go -> TSX UI updates immediately
	counter.Set(42)
	tt.Frame()
	if !tt.HasText("42") {
		t.Fatalf("TSX UI did not reflect Go signal update to 42; texts=%q", tt.Texts())
	}

	// Keyboard shortcut Up increments counter to 43
	tt.Key(0, ui.KeyUp)
	if got := counter.Get(); got != 43 {
		t.Fatalf("counter after Up shortcut = %d, want 43", got)
	}

	// Type a new task and click Add
	if err := tt.Click("New task"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Ship fast TSX")
	if !tt.HasText("3 words (counted in Go)") {
		t.Fatalf("expected Go wordCount reactive update; texts=%q", tt.Texts())
	}
	if err := tt.Click("Add"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("2 left") {
		t.Fatalf("expected 2 left after adding task; texts=%q", tt.Texts())
	}
	if !tt.HasText("Ship fast TSX") {
		t.Fatalf("missing added todo checkbox label; texts=%q", tt.Texts())
	}

	// Toggle the newly added task via its checkbox label
	if err := tt.Click("Ship fast TSX"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("1 left") {
		t.Fatalf("expected 1 left after toggling task; texts=%q", tt.Texts())
	}

	// Call exported TypeScript function directly from Go
	summary, err := tsx.Call[string](app, "formatSummary", 3, 4)
	if err != nil {
		t.Fatalf("tsx.Call(formatSummary): %v", err)
	}
	if summary != "3/4 completed (75%)" {
		t.Fatalf("formatSummary = %q, want %q", summary, "3/4 completed (75%)")
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("unexpected untracked signal reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Errorf("unexpected signal writes during compute/effect: %v", w)
	}
	if sw := tt.StoreWrites(); len(sw) > 0 {
		t.Errorf("unexpected store writes: %v", sw)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Errorf("unexpected static effects: %v", se)
	}
}
