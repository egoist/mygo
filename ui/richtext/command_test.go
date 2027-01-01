package richtext

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// The Format menu's commands format the selection, as the menu bar sends
// them.
func TestRichTextFormatMenu(t *testing.T) {
	doc := NewDocument(NewText("one two"))
	tt, _ := richTester(t, doc)
	doc.SetSelection(0, 3)
	tt.Frame()
	if !tt.Command("bold") || !tt.Command("alignCenter") {
		t.Fatal("the editor took no Format command")
	}
	at := doc.Text()
	if runsOf(at) != "*one*| two" || at.ParagraphStyleAt(0).Align != AlignCenter {
		t.Fatalf("%q %+v", runsOf(at), at.ParagraphStyleAt(0))
	}
}

func TestToggleTaskAtCaret(t *testing.T) {
	doc := NewDocument(TextOf(
		para("before"),
		Paragraph{Style: ParagraphStyle{List: Tasks}, Runs: []Run{{Text: "milk"}}},
		Paragraph{Style: ParagraphStyle{List: Tasks, Checked: true}, Runs: []Run{{Text: "tea"}}},
	))
	tt, changes := richTester(t, doc)
	defer tt.Close()
	doc.SetSelection(8, 8)
	tt.Frame()
	tt.Key(ui.Cmd|ui.Shift, ui.KeySpace)
	if !doc.Text().ParagraphStyleAt(8).Checked || *changes != 1 {
		t.Fatalf("toggle: checked=%v changes=%d", doc.Text().ParagraphStyleAt(8).Checked, *changes)
	}
	if a, c := doc.Selection(); a != 8 || c != 8 {
		t.Fatalf("toggle moved selection: %d-%d", a, c)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if doc.Text().ParagraphStyleAt(8).Checked || *changes != 2 {
		t.Fatalf("undo: checked=%v changes=%d", doc.Text().ParagraphStyleAt(8).Checked, *changes)
	}
	doc.SetSelection(1, 1)
	tt.Frame()
	tt.Key(ui.Cmd|ui.Shift, ui.KeySpace)
	if *changes != 2 || doc.Text().ParagraphStyleAt(1).List != NoList {
		t.Fatal("toggle outside a task changed the document")
	}
}

func TestToggleTaskAtCaretAnnouncesState(t *testing.T) {
	doc := NewDocument(TextOf(
		para("before"),
		Paragraph{Style: ParagraphStyle{List: Tasks}, Runs: []Run{{Text: "milk"}}},
		Paragraph{Style: ParagraphStyle{List: Tasks}},
	))
	tt, _ := richTester(t, doc)
	defer tt.Close()
	tt.UseScreenReader()
	doc.SetSelection(8, 8)
	tt.Frame()
	tt.Announcements()
	for _, want := range []string{"Checked", "Not checked"} {
		tt.Key(ui.Cmd|ui.Shift, ui.KeySpace)
		if got := tt.Announcements(); !slices.Equal(got, []string{want}) {
			t.Fatalf("toggle announcement: got %q, want %q", got, want)
		}
	}
	doc.SetSelection(doc.Text().Len(), doc.Text().Len())
	tt.Frame()
	tt.Announcements()
	tt.Key(ui.Cmd|ui.Shift, ui.KeySpace)
	if got := tt.Announcements(); !slices.Equal(got, []string{"Checked"}) {
		t.Fatalf("empty task announcement: %q", got)
	}
	doc.SetSelection(0, 0)
	tt.Frame()
	tt.Announcements()
	tt.Key(ui.Cmd|ui.Shift, ui.KeySpace)
	if got := tt.Announcements(); len(got) != 0 {
		t.Fatalf("non-task announced: %q", got)
	}
}

func TestToggleTaskAtCaretReadOnly(t *testing.T) {
	doc := NewDocument(TextOf(Paragraph{
		Style: ParagraphStyle{List: Tasks},
		Runs:  []Run{{Text: "milk"}},
	}))
	changes := 0
	tt, _ := editorTester(t, doc, 500, 300, EditorOptions{
		ReadOnly: true,
		OnChange: func() { changes++ },
	})
	defer tt.Close()
	focusEditor(t, tt)
	tt.UseScreenReader()
	tt.Frame()
	tt.Announcements()
	tt.Key(ui.Cmd|ui.Shift, ui.KeySpace)
	if doc.Text().ParagraphStyleAt(0).Checked || changes != 0 {
		t.Fatal("toggle changed a read-only document")
	}
	if got := tt.Announcements(); len(got) != 0 {
		t.Fatalf("read-only task announced a change: %q", got)
	}
}

// OnCommand is asked first: a command it takes does nothing in the
// editor, and one it lets go is the editor's.
func TestRichTextOnCommand(t *testing.T) {
	doc := NewDocument(NewText("one two"))
	var asked []string
	tt, _ := editorTester(t, doc, 500, 400, EditorOptions{OnCommand: func(name string) bool {
		asked = append(asked, name)
		if name != "paste" {
			return false
		}
		doc.SetLink("https://example.com")
		return true
	}})
	focusEditor(t, tt)
	tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.Text, []byte("https://example.com")))))
	doc.SetSelection(0, 3)
	tt.Frame()
	tt.Command("paste")
	if got := doc.Text().String(); got != "one two" {
		t.Fatalf("a command taken by OnCommand was the editor's too: %q", got)
	}
	if link := doc.Text().AttributesAt(1).Link; link != "https://example.com" {
		t.Fatalf("what OnCommand did was undone: link %q", link)
	}
	doc.SetSelection(0, 0)
	tt.Frame()
	tt.Command("selectAll")
	if a, c := doc.Selection(); a != 0 || c != 7 {
		t.Fatalf("a command let go is not the editor's: selection %d-%d", a, c)
	}
	if len(asked) != 2 || asked[0] != "paste" || asked[1] != "selectAll" {
		t.Fatalf("asked about %v", asked)
	}
}

// The editor's context menu cuts, copies, pastes and selects all; an
// app's menu replaces it.
func TestRichTextEditMenu(t *testing.T) {
	doc := NewDocument(NewText("some text"))
	tt, _ := editorTester(t, doc, 500, 300)
	tt.RightClickAt(ui.Point{X: 40, Y: 20})
	if got := tt.Menu(); !slices.Contains(got, "Copy") || !slices.Contains(got, "Paste") || !slices.Contains(got, "Select All") {
		t.Fatalf("the editor's own menu: %q", got)
	}
	if err := tt.ChooseMenuItem("Select All"); err != nil {
		t.Fatal(err)
	}
	if a, z := doc.Selection(); min(a, z) != 0 || max(a, z) != len("some text") {
		t.Fatalf("Select All selected %d…%d", a, z)
	}
	app, _ := editorTester(t, NewDocument(NewText("some text")), 500, 300, EditorOptions{Menu: func(m *ui.Menu) {
		m.Item("Ask the app")
	}})
	app.RightClickAt(ui.Point{X: 40, Y: 20})
	if got := app.Menu(); len(got) != 1 || got[0] != "Ask the app" {
		t.Fatalf("the app's menu: %q", got)
	}
}

// A read-only editor takes the Edit menu's Copy and Select All, and no
// command that edits.
func TestRichTextReadOnlyEditMenu(t *testing.T) {
	doc := NewDocument(NewText("one two"))
	tt, _ := editorTester(t, doc, 500, 400, EditorOptions{ReadOnly: true})
	focusEditor(t, tt)
	tt.Command("selectAll")
	if a, z := doc.Selection(); a != 0 || z != 7 {
		t.Fatalf("Select All selected %d-%d", a, z)
	}
	tt.SetClipboard("")
	if !tt.Command("copy") || tt.Clipboard() != "one two" {
		t.Fatalf("Copy copied %q", tt.Clipboard())
	}
	if tt.Command("cut") || tt.Command("bold") || doc.Text().String() != "one two" {
		t.Fatalf("a read-only editor took an edit: %q", doc.Text().String())
	}
}

// A read-only editor asks OnCommand only about the commands it takes
// (copy, selectAll), as its menu turns the others off.
func TestRichTextOnCommandReadOnly(t *testing.T) {
	doc := NewDocument(NewText("one two"))
	var asked []string
	tt, _ := editorTester(t, doc, 500, 400, EditorOptions{ReadOnly: true, OnCommand: func(name string) bool {
		asked = append(asked, name)
		return true
	}})
	focusEditor(t, tt)
	doc.SetSelection(0, 3)
	tt.Frame()
	tt.Command("paste")
	tt.Command("cut")
	tt.Command("bold")
	tt.Command("copy")
	if !slices.Equal(asked, []string{"copy"}) {
		t.Errorf("a read-only editor asked about %q", asked)
	}
}

// Shift variants of edit shortcuts (Cmd/Ctrl+Shift+A, Cmd/Ctrl+Shift+C, and
// Ctrl+Shift+Y) are not edit commands and pass through to app shortcuts.
func TestRichTextShiftShortcutsPassThrough(t *testing.T) {
	doc := NewDocument(NewText("one two"))
	var fired []string
	tt := ui.NewTester(func() {
		ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyA, func() { fired = append(fired, "shift+a") })
		ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyC, func() { fired = append(fired, "shift+c") })
		ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyY, func() { fired = append(fired, "shift+y") })
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			Editor(doc)
		})
	}, 500, 400)
	defer tt.Close()
	focusEditor(t, tt)

	// Make a redoable step so Ctrl+Shift+Y would visibly redo if swallowed.
	doc.SetSelection(7, 7)
	tt.Frame()
	tt.Type("!")
	tt.Key(ui.Cmd, ui.KeyZ)
	if !doc.CanRedo() {
		t.Fatal("expected a redoable step")
	}

	doc.SetSelection(0, 3)
	tt.SetClipboard("keep")
	tt.Frame()

	tt.Key(ui.Cmd|ui.Shift, ui.KeyA)
	if a, z := doc.Selection(); a != 0 || z != 3 {
		t.Fatalf("Cmd+Shift+A changed selection to %d-%d", a, z)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyC)
	if got := tt.Clipboard(); got != "keep" {
		t.Fatalf("Cmd+Shift+C overwrote clipboard with %q", got)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyY)
	if got := doc.Text().String(); got != "one two" {
		t.Fatalf("Cmd+Shift+Y changed text to %q", got)
	}
	if !slices.Equal(fired, []string{"shift+a", "shift+c", "shift+y"}) {
		t.Fatalf("app shortcuts fired %v, want [shift+a shift+c shift+y]", fired)
	}
}

// Keyboard shortcuts and context menu actions dispatch through OnCommand,
// consistently with menu bar commands.
func TestRichTextOnCommandFromKeyboard(t *testing.T) {
	doc := NewDocument(NewText("one two"))
	var asked []string
	intercept := map[string]bool{
		"paste":              true,
		"pasteAndMatchStyle": true,
		"bold":               true,
	}
	tt, _ := editorTester(t, doc, 500, 400, EditorOptions{OnCommand: func(name string) bool {
		asked = append(asked, name)
		return intercept[name]
	}})
	defer tt.Close()
	focusEditor(t, tt)

	tt.SetClipboard("replaced")
	doc.SetSelection(0, 3)
	tt.Frame()

	tt.Key(ui.Cmd, ui.KeyV)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyV)
	tt.Key(ui.Cmd|ui.Alt|ui.Shift, ui.KeyV)
	tt.Key(ui.Cmd, ui.KeyB)
	if got := doc.Text().String(); got != "one two" {
		t.Fatalf("intercepted paste changed text to %q", got)
	}
	if doc.Text().AttributesAt(0).Bold() {
		t.Fatal("intercepted bold formatted the text")
	}

	tt.Key(ui.Cmd, ui.KeyC)
	if got := tt.Clipboard(); got != "one" {
		t.Fatalf("copy did not run after OnCommand returned false: clipboard %q", got)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	if a, z := doc.Selection(); a != 0 || z != 7 {
		t.Fatalf("selectAll did not run after OnCommand returned false: %d-%d", a, z)
	}
	tt.Key(ui.Cmd, ui.KeyX)
	if got := doc.Text().String(); got != "" {
		t.Fatalf("cut did not run after OnCommand returned false: %q", got)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if got := doc.Text().String(); got != "one two" {
		t.Fatalf("undo did not run after OnCommand returned false: %q", got)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	if got := doc.Text().String(); got != "" {
		t.Fatalf("redo did not run after OnCommand returned false: %q", got)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if !platform.MacKeys {
		tt.Key(ui.Cmd, ui.KeyY)
		if got := doc.Text().String(); got != "" {
			t.Fatalf("Ctrl+Y redo did not run after OnCommand returned false: %q", got)
		}
		tt.Key(ui.Cmd, ui.KeyZ)
	}

	// Context menu Paste also dispatches through OnCommand.
	tt.RightClickAt(ui.Point{X: 40, Y: 20})
	if err := tt.ChooseMenuItem("Paste"); err != nil {
		t.Fatal(err)
	}
	if got := doc.Text().String(); got != "one two" {
		t.Fatalf("context menu paste bypassed OnCommand: %q", got)
	}

	// Tab / Shift+Tab in a list also dispatches indent / outdent through OnCommand.
	doc.ToggleList(Bullets)
	tt.Frame()
	tt.Key(0, ui.KeyTab)
	tt.Key(ui.Shift, ui.KeyTab)

	want := []string{
		"paste", "pasteAndMatchStyle", "pasteAndMatchStyle", "bold",
		"copy", "selectAll", "cut", "undo", "redo", "undo",
	}
	if !platform.MacKeys {
		want = append(want, "redo", "undo")
	}
	want = append(want, "paste", "indent", "outdent")
	if !slices.Equal(asked, want) {
		t.Fatalf("OnCommand asked %v, want %v", asked, want)
	}
}

// A read-only editor asks OnCommand only for copy and selectAll via keyboard
// shortcuts, and lets editing shortcuts pass through instead of swallowing them.
func TestRichTextOnCommandReadOnlyKeyboard(t *testing.T) {
	doc := NewDocument(NewText("one two"))
	var asked, shortcuts []string
	tt := ui.NewTester(func() {
		ui.Shortcut(ui.Cmd, ui.KeyB, func() { shortcuts = append(shortcuts, "bold") })
		ui.Shortcut(ui.Cmd, ui.KeyV, func() { shortcuts = append(shortcuts, "paste") })
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			Editor(doc, EditorOptions{
				ReadOnly: true,
				OnCommand: func(name string) bool {
					asked = append(asked, name)
					return true
				},
			})
		})
	}, 500, 400)
	defer tt.Close()
	focusEditor(t, tt)
	doc.SetSelection(0, 3)
	tt.Frame()

	tt.Key(ui.Cmd, ui.KeyV)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyV)
	tt.Key(ui.Cmd, ui.KeyX)
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Key(ui.Cmd, ui.KeyB)
	tt.Key(ui.Cmd, ui.KeyC)
	tt.Key(ui.Cmd, ui.KeyA)

	if !slices.Equal(asked, []string{"copy", "selectAll"}) {
		t.Fatalf("read-only editor asked OnCommand %v, want [copy selectAll]", asked)
	}
	if !slices.Equal(shortcuts, []string{"paste", "bold"}) {
		t.Fatalf("read-only editor let shortcuts %v through, want [paste bold]", shortcuts)
	}
}
