package richtext

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/internal/l10n"
	"github.com/egoist/mygo/ui"
)

func TestHistoryDescriptions(t *testing.T) {
	tests := []struct {
		name, original, inserted string
		start, end               int
		undo, redo               string
	}{
		{"insert", "A", "\U0001f600", 1, 1, `Undo: removed "😀"`, `Redo: inserted "😀"`},
		{"delete", "hello", "", 0, 5, `Undo: restored "hello"`, `Redo: removed "hello"`},
		{"replace", "old", "new", 0, 3, `Undo: replaced "new" with "old"`, `Redo: replaced "old" with "new"`},
		{"line break", "AB", "\n", 1, 1, "Undo: removed a line break", "Redo: inserted a line break"},
		{"long unicode", "", strings.Repeat("\u00e9", 81), 0, 0,
			"Undo: removed 81 characters", "Redo: inserted 81 characters"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			doc := NewDocument(NewText(test.original))
			doc.SetSelection(test.start, test.end)
			doc.InsertText(test.inserted)
			if len(doc.undo) != 1 {
				t.Fatalf("undo steps: %d", len(doc.undo))
			}
			msgs := l10n.In("en")
			if got := historyMessage(doc.undo[0], false, msgs); got != test.undo {
				t.Fatalf("undo = %q; want %q", got, test.undo)
			}
			if got := historyMessage(doc.undo[0], true, msgs); got != test.redo {
				t.Fatalf("redo = %q; want %q", got, test.redo)
			}
		})
	}
}

func TestHistoryComplexChangeDoesNotGuess(t *testing.T) {
	doc := NewDocument(NewText("abcdef"))
	doc.Edit(func(e *Edit) {
		e.ReplaceString(0, 1, "X", Attributes{})
		e.ReplaceString(5, 6, "Y", Attributes{})
	})
	if got := historyMessage(doc.undo[0], false, l10n.In("en")); got != "Undo: complex change" {
		t.Fatalf("complex change = %q", got)
	}
}

func TestHistoryAnnouncedForTyping(t *testing.T) {
	doc := NewDocument(NewText(""))
	tt, _ := editorTester(t, doc, 500, 300)
	defer tt.Close()
	focusEditor(t, tt)
	tt.UseScreenReader()
	tt.Frame()
	tt.Type("hello")
	tt.Announcements()
	for _, test := range []struct {
		mods ui.Modifiers
		want string
	}{
		{ui.Cmd, `Undo: removed "hello"`},
		{ui.Cmd | ui.Shift, `Redo: inserted "hello"`},
	} {
		tt.Key(test.mods, ui.KeyZ)
		tt.Frame()
		if got := tt.Announcements(); len(got) != 1 || got[0] != test.want {
			t.Fatalf("announcement = %q; want %s", got, fmt.Sprintf("%q", test.want))
		}
	}
}

func TestUnavailableHistoryAnnounced(t *testing.T) {
	doc := NewDocument(NewText(""))
	tt, _ := editorTester(t, doc, 500, 300)
	defer tt.Close()
	focusEditor(t, tt)
	tt.UseScreenReader()
	tt.Command("undo")
	tt.Frame()
	if got := tt.Announcements(); !slices.Equal(got, []string{"Nothing to undo"}) {
		t.Fatalf("undo announcements = %q", got)
	}
	tt.Command("redo")
	tt.Frame()
	if got := tt.Announcements(); !slices.Equal(got, []string{"Nothing to redo"}) {
		t.Fatalf("redo announcements = %q", got)
	}
}
