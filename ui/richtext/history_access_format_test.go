package richtext

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/internal/l10n"
	"github.com/egoist/mygo/ui"
)

func TestHistoryMultipleListIndents(t *testing.T) {
	bullet := ParagraphStyle{List: Bullets}
	doc := NewDocument(TextOf(
		Paragraph{Style: bullet, Runs: []Run{{Text: "Apple"}}},
		Paragraph{Style: bullet, Runs: []Run{{Text: "Banana"}}},
	))
	doc.SetSelection(0, doc.Text().Len())
	doc.Indent(1)
	step := doc.undo[0]
	if got := historyMessage(step, false, l10n.In("en")); got != "Undo: outdented 2 list items" {
		t.Fatalf("undo = %q", got)
	}
	if got := historyMessage(step, true, l10n.In("en")); got != "Redo: indented 2 list items" {
		t.Fatalf("redo = %q", got)
	}
}

func TestHistoryNestedTaskUndo(t *testing.T) {
	doc := NewDocument(TextOf(
		Paragraph{Style: ParagraphStyle{List: Numbers}, Runs: []Run{{Text: "First"}}},
		Paragraph{Style: ParagraphStyle{List: Tasks, Indent: 1}, Runs: []Run{{Text: "Task"}}},
		Paragraph{Style: ParagraphStyle{List: Numbers}, Runs: []Run{{Text: "Second"}}},
	))
	tt, _ := editorTester(t, doc, 500, 300)
	defer tt.Close()
	focusEditor(t, tt)
	doc.SetSelection(6, 6)
	tt.UseScreenReader()
	tt.Frame()
	doc.ToggleChecked(6)
	tt.Frame()
	if !doc.Text().ParagraphStyleAt(6).Checked {
		t.Fatal("task did not become checked")
	}
	tt.Announcements()
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	if doc.Text().ParagraphStyleAt(6).Checked {
		t.Fatal("undo did not restore the unchecked state")
	}
	if got := tt.Announcements(); !slices.Equal(got, []string{"Undo: unchecked task"}) {
		t.Fatalf("undo announcement = %q", got)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	tt.Frame()
	if !doc.Text().ParagraphStyleAt(6).Checked {
		t.Fatal("redo did not restore the checked state")
	}
	if got := tt.Announcements(); !slices.Equal(got, []string{"Redo: checked task"}) {
		t.Fatalf("redo announcement = %q", got)
	}
}
