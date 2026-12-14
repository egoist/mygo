package editor

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A binding reading the State's caret and version, and a diff's stats,
// follows the edits and the caret: an app's status bar.
func TestBindingsFollowTheEditor(t *testing.T) {
	st := &State{Buffer: NewBuffer("one\ntwo\n")}
	d := &DiffState{Old: NewBuffer("one\ntwo\n"), New: st.Buffer}
	runs := 0
	tt := ui.NewTester(func() {
		ui.Column().Style(fillStyle).Children(func() {
			View(st).Style(style.Width(style.Fill), style.Grow(1))
			ui.Text(func() string {
				runs++
				st.Version()
				p := st.CursorPos()
				added, deleted := d.Stats()
				return fmt.Sprintf("Ln %d, Col %d +%d -%d modified %v", p.Line+1, p.Col+1, added, deleted, st.Buffer.Modified())
			})
		})
	}, 500, 300)
	if !tt.HasText("Ln 1, Col 1 +0 -0 modified false") {
		t.Fatalf("the status shows %q", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: 200, Y: 5})
	tt.Type("x")
	if !tt.HasText("Ln 1, Col 5 +1 -1 modified true") {
		t.Fatalf("after typing, the status shows %q", tt.Texts())
	}
	before := runs
	// Painting, blinking and scrolling do not run it.
	tt.Advance(2 * blinkInterval)
	if runs != before {
		t.Fatalf("the status ran %d times as the caret blinked", runs-before)
	}
	tt.Key(0, ui.KeyDown)
	if !tt.HasText("Ln 2, Col 4 +1 -1 modified true") {
		t.Fatalf("after moving down, the status shows %q", tt.Texts())
	}
}

// A binding reading the State after the app set its text is not
// reported as writing a signal.
func TestBindingsAfterTheAppEdits(t *testing.T) {
	st := &State{Buffer: NewBuffer("one\ntwo\n")}
	d := &DiffState{Old: NewBuffer("one\ntwo\n"), New: st.Buffer}
	tt := ui.NewTester(func() {
		ui.Column().Style(fillStyle).Children(func() {
			View(st).Style(style.Width(style.Fill), style.Grow(1))
			ui.Text(func() string {
				added, deleted := d.Stats()
				return fmt.Sprintf("v%d +%d -%d", st.Version(), added, deleted)
			})
		})
	}, 500, 300)
	before := st.Buffer.Version()
	st.Buffer.Set("one\ntwo\nthree\n")
	tt.Frame()
	if want := fmt.Sprintf("v%d +1 -0", st.Buffer.Version()); st.Buffer.Version() == before || !tt.HasText(want) {
		t.Fatalf("after the app's edit, the status shows %q, want %q", tt.Texts(), want)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Fatalf("the editor's own writes are reported: %v", w)
	}
}

// A binding reading Composing and MarkedRange follows a composition as it
// starts, changes and ends: a live preview keeping its markers meanwhile.
func TestBindingsFollowComposition(t *testing.T) {
	st := &State{Buffer: NewBuffer("ab")}
	tt := ui.NewTester(func() {
		ui.Column().Style(fillStyle).Children(func() {
			View(st).Style(style.Width(style.Fill), style.Grow(1))
			ui.Text(func() string {
				a, z, ok := st.MarkedRange()
				return fmt.Sprintf("composing %v %d-%d %v", st.Composing(), a, z, ok)
			})
		})
	}, 500, 300)
	tt.ClickAt(ui.Point{X: 200, Y: 5})
	if !tt.HasText("composing false 0-0 false") {
		t.Fatalf("before composing, the status shows %q", tt.Texts())
	}
	tt.Compose("ni", 2)
	if !tt.HasText("composing true 2-4 true") {
		t.Fatalf("composing, the status shows %q", tt.Texts())
	}
	tt.Compose("你", 1)
	if !tt.HasText("composing true 2-5 true") {
		t.Fatalf("after the composition changed, the status shows %q", tt.Texts())
	}
	tt.Type("你")
	if !tt.HasText("composing false 0-0 false") {
		t.Fatalf("after committing, the status shows %q", tt.Texts())
	}
	tt.Compose("x", 1)
	tt.Compose("", 0)
	if !tt.HasText("composing false 0-0 false") {
		t.Fatalf("after cancelling, the status shows %q", tt.Texts())
	}
}

// Programmatic selection and edit methods on State (GoTo, SetSelections,
// Select, Insert, Run) notify bindings following the editor, just as user
// input does.
func TestBindingsFollowProgrammaticStateChanges(t *testing.T) {
	st := &State{Buffer: NewBuffer("one\ntwo\nthree\n")}
	tt := ui.NewTester(func() {
		ui.Column().Style(fillStyle).Children(func() {
			View(st).Style(style.Width(style.Fill), style.Grow(1))
			ui.Text(func() string {
				p := st.CursorPos()
				s := st.Selection()
				return fmt.Sprintf("v%d Ln %d Col %d sel %d-%d %q",
					st.Version(), p.Line+1, p.Col+1, s.Anchor, s.Head, st.SelectedText())
			})
		})
	}, 500, 300)
	v0 := st.Buffer.Version()
	if want := fmt.Sprintf("v%d Ln 1 Col 1 sel 0-0 %q", v0, ""); !tt.HasText(want) {
		t.Fatalf("initial status shows %q, want %q", tt.Texts(), want)
	}

	st.GoTo(Pos{Line: 2, Col: 3})
	tt.Frame()
	if want := fmt.Sprintf("v%d Ln 3 Col 4 sel 11-11 %q", v0, ""); !tt.HasText(want) {
		t.Fatalf("after GoTo, status shows %q, want %q", tt.Texts(), want)
	}

	st.Select(4, 7)
	tt.Frame()
	if want := fmt.Sprintf("v%d Ln 2 Col 4 sel 4-7 %q", v0, "two"); !tt.HasText(want) {
		t.Fatalf("after Select, status shows %q, want %q", tt.Texts(), want)
	}

	st.SetSelections(Selection{Anchor: 0, Head: 3})
	tt.Frame()
	if want := fmt.Sprintf("v%d Ln 1 Col 4 sel 0-3 %q", v0, "one"); !tt.HasText(want) {
		t.Fatalf("after SetSelections, status shows %q, want %q", tt.Texts(), want)
	}

	if !st.Run(MoveDown) {
		t.Fatal("Run(MoveDown) returned false")
	}
	tt.Frame()
	if want := fmt.Sprintf("v%d Ln 2 Col 4 sel 7-7 %q", v0, ""); !tt.HasText(want) {
		t.Fatalf("after Run(MoveDown), status shows %q, want %q", tt.Texts(), want)
	}

	st.Insert("!")
	tt.Frame()
	v1 := st.Buffer.Version()
	if v1 == v0 {
		t.Fatal("Insert did not advance buffer version")
	}
	if want := fmt.Sprintf("v%d Ln 2 Col 5 sel 8-8 %q", v1, ""); !tt.HasText(want) {
		t.Fatalf("after Insert, status shows %q, want %q", tt.Texts(), want)
	}

	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Fatalf("programmatic state changes reported owned writes: %v", w)
	}
}
