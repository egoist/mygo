package richtext

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestMarkdownBlockShortcutsAnnounceStructure(t *testing.T) {
	for _, test := range []struct {
		name, prefix, want string
	}{
		{"heading", "###", "Heading level 3"},
		{"bullets", "-", "Bulleted list"},
		{"numbers", "1.", "Numbered list"},
		{"tasks", "[]", "Checklist item"},
		{"checked task", "[x]", "Checked checklist item"},
		{"quote", ">", "Quotation"},
	} {
		t.Run(test.name, func(t *testing.T) {
			doc := NewDocument(NewText(""))
			tt, _ := editorTester(t, doc, 500, 300)
			defer tt.Close()
			focusEditor(t, tt)
			tt.UseScreenReader()
			tt.Type(test.prefix)
			tt.Announcements()
			tt.Type(" ")
			tt.Frame()
			if got := tt.Announcements(); !slices.Equal(got, []string{test.want}) {
				t.Fatalf("announcements = %q; want %q", got, test.want)
			}
		})
	}
}

func TestMarkdownInlineShortcutsAnnounceFormat(t *testing.T) {
	for _, test := range []struct {
		input, want string
	}{
		{"**bold**", "Bold"},
		{"*italic*", "Italic"},
		{"`code`", "Inline code"},
		{"~~gone~~", "Strikethrough"},
	} {
		t.Run(test.want, func(t *testing.T) {
			doc := NewDocument(NewText(""))
			tt, _ := editorTester(t, doc, 500, 300)
			defer tt.Close()
			focusEditor(t, tt)
			tt.UseScreenReader()
			tt.Type(strings.TrimSuffix(test.input, test.input[len(test.input)-1:]))
			tt.Announcements()
			tt.Type(test.input[len(test.input)-1:])
			tt.Frame()
			if got := tt.Announcements(); !slices.Equal(got, []string{test.want}) {
				t.Fatalf("announcements = %q; want %q", got, test.want)
			}
		})
	}
}

func TestParagraphCommandsAnnounceStructure(t *testing.T) {
	doc := NewDocument(NewText("note"))
	tt, _ := editorTester(t, doc, 500, 300)
	defer tt.Close()
	focusEditor(t, tt)
	tt.UseScreenReader()
	for _, test := range []struct {
		command, want string
	}{
		{"heading2", "Heading level 2"},
		{"bullets", "Bulleted list"},
		{"bullets", "Body paragraph"},
		{"numbers", "Numbered list"},
		{"tasks", "Checklist item"},
		{"quote", "Quotation"},
		{"codeBlock", "Code block"},
	} {
		tt.Announcements()
		tt.Command(test.command)
		tt.Frame()
		if got := tt.Announcements(); !slices.Equal(got, []string{test.want}) {
			t.Fatalf("%s announcements = %q; want %q", test.command, got, test.want)
		}
	}
}

func TestInlineCommandsAnnounceResultingState(t *testing.T) {
	for _, command := range []struct {
		name, on, off string
	}{
		{"bold", "Bold on", "Bold off"},
		{"italic", "Italic on", "Italic off"},
		{"underline", "Underline on", "Underline off"},
		{"strikethrough", "Strikethrough on", "Strikethrough off"},
		{"code", "Inline code on", "Inline code off"},
	} {
		t.Run(command.name+" at caret", func(t *testing.T) {
			doc := NewDocument(NewText(""))
			tt, _ := editorTester(t, doc, 500, 300)
			defer tt.Close()
			focusEditor(t, tt)
			tt.UseScreenReader()
			tt.Announcements()
			tt.Command(command.name)
			tt.Frame()
			if got := tt.Announcements(); !slices.Equal(got, []string{command.on}) {
				t.Fatalf("on announcements = %q", got)
			}
			tt.Command(command.name)
			tt.Frame()
			if got := tt.Announcements(); !slices.Equal(got, []string{command.off}) {
				t.Fatalf("off announcements = %q", got)
			}
		})
	}
}

func TestInlineCommandsAnnounceMixedSelectionResult(t *testing.T) {
	doc := NewDocument(TextOf(Paragraph{Runs: []Run{
		{Text: "bold", Attributes: Attributes{Weight: 700}},
		{Text: " plain"},
	}}))
	tt, _ := editorTester(t, doc, 500, 300)
	defer tt.Close()
	focusEditor(t, tt)
	tt.UseScreenReader()
	doc.SetSelection(0, doc.Text().Len())
	tt.Frame()
	tt.Announcements()
	tt.Command("bold")
	tt.Frame()
	if got := tt.Announcements(); !slices.Equal(got, []string{"Bold on"}) {
		t.Fatalf("mixed announcement = %q", got)
	}
}

func TestInlineCommandsAnnounceFromKeyboard(t *testing.T) {
	doc := NewDocument(NewText("text"))
	tt, _ := editorTester(t, doc, 500, 300)
	defer tt.Close()
	focusEditor(t, tt)
	tt.UseScreenReader()
	doc.SetSelection(0, doc.Text().Len())
	tt.Frame()
	tt.Announcements()
	tt.Key(ui.Cmd, ui.KeyB)
	tt.Frame()
	if got := tt.Announcements(); !slices.Equal(got, []string{"Bold on"}) {
		t.Fatalf("keyboard announcement = %q", got)
	}
}

func TestAlignmentCommandsAnnounceResult(t *testing.T) {
	doc := NewDocument(NewText("text"))
	tt, _ := editorTester(t, doc, 500, 300)
	defer tt.Close()
	focusEditor(t, tt)
	tt.UseScreenReader()
	for _, test := range []struct {
		command, want string
	}{
		{"alignLeft", "Align left"},
		{"alignCenter", "Align center"},
		{"alignRight", "Align right"},
	} {
		tt.Announcements()
		tt.Command(test.command)
		tt.Frame()
		if got := tt.Announcements(); !slices.Equal(got, []string{test.want}) {
			t.Fatalf("%s announcement = %q", test.command, got)
		}
	}
}

func TestParagraphCommandAnnouncesAffectedBoundaryParagraph(t *testing.T) {
	doc := NewDocument(TextOf(para("one"), para("two")))
	tt, _ := editorTester(t, doc, 500, 300)
	defer tt.Close()
	focusEditor(t, tt)
	tt.UseScreenReader()
	doc.SetSelection(0, 4)
	tt.Frame()
	tt.Announcements()
	tt.Command("heading2")
	tt.Frame()
	if got := tt.Announcements(); !slices.Equal(got, []string{"Heading level 2"}) {
		t.Fatalf("announcements = %q", got)
	}
}

func TestIndentCommandsAnnounceResult(t *testing.T) {
	doc := NewDocument(TextOf(Paragraph{
		Style: ParagraphStyle{List: Bullets},
		Runs:  []Run{{Text: "item"}},
	}))
	tt, _ := editorTester(t, doc, 500, 300)
	defer tt.Close()
	focusEditor(t, tt)
	tt.UseScreenReader()
	for _, test := range []struct {
		command, want string
	}{
		{"indent", "Indented to level 2"},
		{"outdent", "Outdented to level 1"},
		{"outdent", "Cannot outdent"},
	} {
		tt.Announcements()
		tt.Command(test.command)
		tt.Frame()
		if got := tt.Announcements(); !slices.Equal(got, []string{test.want}) {
			t.Fatalf("%s announcements = %q; want %q", test.command, got, test.want)
		}
	}
}

func TestMultipleIndentAnnouncement(t *testing.T) {
	doc := NewDocument(TextOf(
		Paragraph{Style: ParagraphStyle{List: Bullets}, Runs: []Run{{Text: "one"}}},
		Paragraph{Style: ParagraphStyle{List: Bullets}, Runs: []Run{{Text: "two"}}},
	))
	tt, _ := editorTester(t, doc, 500, 300)
	defer tt.Close()
	focusEditor(t, tt)
	tt.UseScreenReader()
	doc.SetSelection(0, doc.Text().Len())
	tt.Frame()
	tt.Announcements()
	tt.Command("indent")
	tt.Frame()
	if got := tt.Announcements(); !slices.Equal(got, []string{"Indented 2 paragraphs"}) {
		t.Fatalf("announcements = %q", got)
	}
}

func TestBodyParagraphIndentAnnouncement(t *testing.T) {
	doc := NewDocument(TextOf(para("one"), para("two")))
	tt, _ := editorTester(t, doc, 500, 300)
	defer tt.Close()
	focusEditor(t, tt)
	tt.UseScreenReader()
	doc.SetSelection(0, doc.Text().Len())
	tt.Frame()
	tt.Announcements()
	tt.Command("indent")
	tt.Frame()
	if got := tt.Announcements(); !slices.Equal(got, []string{"Indented 2 paragraphs"}) {
		t.Fatalf("announcements = %q", got)
	}
}

func TestMarkdownEnterAnnouncesStructureChanges(t *testing.T) {
	t.Run("code fence", func(t *testing.T) {
		doc := NewDocument(NewText(""))
		tt, _ := editorTester(t, doc, 500, 300)
		defer tt.Close()
		focusEditor(t, tt)
		tt.UseScreenReader()
		tt.Type("```")
		tt.Announcements()
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if got := tt.Announcements(); !slices.Equal(got, []string{"Code block"}) {
			t.Fatalf("announcements = %q", got)
		}
	})

	for _, test := range []struct {
		name  string
		style ParagraphStyle
		text  string
	}{
		{"heading ends", ParagraphStyle{Heading: 1}, "x"},
		{"empty list exits", ParagraphStyle{List: Bullets}, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			doc := NewDocument(TextOf(Paragraph{
				Style: test.style,
				Runs:  []Run{{Text: test.text}},
			}))
			tt, _ := editorTester(t, doc, 500, 300)
			defer tt.Close()
			focusEditor(t, tt)
			tt.UseScreenReader()
			doc.SetSelection(len([]rune(test.text)), len([]rune(test.text)))
			tt.Frame()
			tt.Announcements()
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
			if got := tt.Announcements(); !slices.Equal(got, []string{"Body paragraph"}) {
				t.Fatalf("announcements = %q", got)
			}
		})
	}
}
