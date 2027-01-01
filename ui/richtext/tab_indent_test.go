package richtext

import (
	"slices"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestTabIndentsOrdinaryParagraphs(t *testing.T) {
	doc := NewDocument(NewText("one\ntwo"))
	changes := 0
	tt, _ := editorTester(t, doc, 500, 300, EditorOptions{
		TabIndents: func() bool { return true },
		OnChange:   func() { changes++ },
	})
	defer tt.Close()
	focusEditor(t, tt)
	tt.UseScreenReader()
	doc.SetSelection(0, 0)
	tt.Frame()
	tt.Announcements()

	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if got := doc.Text().ParagraphStyleAt(0); got.Indent != 1 {
		t.Fatalf("Tab indent = %d", got.Indent)
	}
	if changes != 1 {
		t.Fatalf("Tab OnChange calls = %d", changes)
	}
	if got := tt.Announcements(); !slices.Equal(got, []string{"Indented to level 2"}) {
		t.Fatalf("Tab announcements = %q", got)
	}

	tt.Key(ui.Shift, ui.KeyTab)
	tt.Frame()
	if got := doc.Text().ParagraphStyleAt(0); got.Indent != 0 {
		t.Fatalf("Shift+Tab indent = %d", got.Indent)
	}
	if changes != 2 {
		t.Fatalf("Shift+Tab OnChange calls = %d", changes)
	}
	if got := tt.Announcements(); !slices.Equal(got, []string{"Outdented to level 1"}) {
		t.Fatalf("Shift+Tab announcements = %q", got)
	}

	tt.Key(ui.Shift, ui.KeyTab)
	tt.Frame()
	if changes != 2 {
		t.Fatalf("no-op Shift+Tab OnChange calls = %d", changes)
	}
	if got := tt.Announcements(); !slices.Equal(got, []string{"Cannot outdent"}) {
		t.Fatalf("no-op Shift+Tab announcements = %q", got)
	}
	if !tt.Focused("Rich text") {
		t.Fatal("consumed Shift+Tab moved focus")
	}
}

func TestTabIndentHasUndoRedo(t *testing.T) {
	doc := NewDocument(NewText("one"))
	changes := 0
	tt, _ := editorTester(t, doc, 500, 300, EditorOptions{
		TabIndents: func() bool { return true },
		OnChange:   func() { changes++ },
	})
	defer tt.Close()
	focusEditor(t, tt)
	tt.UseScreenReader()
	tt.Frame()
	tt.Announcements()

	tt.Key(0, ui.KeyTab)
	tt.Frame()
	tt.Announcements()
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	if got := doc.Text().ParagraphStyleAt(0).Indent; got != 0 || changes != 2 {
		t.Fatalf("undo indent = %d, OnChange calls = %d", got, changes)
	}
	if got := tt.Announcements(); !slices.Equal(got, []string{"Undo: Format"}) {
		t.Fatalf("undo announcements = %q", got)
	}

	tt.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	tt.Frame()
	if got := doc.Text().ParagraphStyleAt(0).Indent; got != 1 || changes != 3 {
		t.Fatalf("redo indent = %d, OnChange calls = %d", got, changes)
	}
	if got := tt.Announcements(); !slices.Equal(got, []string{"Redo: Format"}) {
		t.Fatalf("redo announcements = %q", got)
	}
}

func TestTabIndentHeadingAndQuotation(t *testing.T) {
	for _, test := range []struct {
		name  string
		style ParagraphStyle
		want  string
	}{
		{"heading", ParagraphStyle{Heading: 2}, "Heading level 2"},
		{"quotation", ParagraphStyle{Quote: true, QuoteDepth: 2}, "Quotation"},
	} {
		t.Run(test.name, func(t *testing.T) {
			doc := NewDocument(TextOf(Paragraph{
				Style: test.style,
				Runs:  []Run{{Text: "text"}},
			}))
			tt, _ := editorTester(t, doc, 500, 300, EditorOptions{TabIndents: func() bool { return true }})
			defer tt.Close()
			focusEditor(t, tt)
			tt.UseScreenReader()
			tt.Frame()
			tt.Announcements()
			tt.Key(0, ui.KeyTab)
			tt.Frame()
			st := doc.Text().ParagraphStyleAt(0)
			if st.Indent != 1 {
				t.Fatalf("Tab indent = %d", st.Indent)
			}
			if got := tt.Announcements(); !slices.Equal(got, []string{"Indented to level 2"}) {
				t.Fatalf("Tab announcements = %q", got)
			}
			tt.Key(ui.Cmd, ui.KeyZ)
			tt.Frame()
			if st := doc.Text().ParagraphStyleAt(0); st.Indent != 0 {
				t.Fatalf("undo indent = %d", st.Indent)
			}
			tt.Key(ui.Cmd|ui.Shift, ui.KeyZ)
			tt.Frame()
			if st := doc.Text().ParagraphStyleAt(0); st.Indent != 1 {
				t.Fatalf("redo indent = %d", st.Indent)
			}
			tt.Key(ui.Shift, ui.KeyTab)
			tt.Frame()
			st = doc.Text().ParagraphStyleAt(0)
			if st.Indent != 0 {
				t.Fatalf("Shift+Tab indent = %d", st.Indent)
			}
			if st.Heading != test.style.Heading || st.Quote != test.style.Quote || st.QuoteDepth != test.style.QuoteDepth {
				t.Fatalf("structure changed: %+v", st)
			}
		})
	}
}

func TestTabIndentSelectedOrdinaryParagraphs(t *testing.T) {
	doc := NewDocument(TextOf(para("one"), para("two")))
	tt, _ := editorTester(t, doc, 500, 300, EditorOptions{TabIndents: func() bool { return true }})
	defer tt.Close()
	focusEditor(t, tt)
	tt.UseScreenReader()
	doc.SetSelection(0, doc.Text().Len())
	tt.Frame()
	tt.Announcements()
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	for _, at := range []int{0, doc.Text().paraStart(1)} {
		if got := doc.Text().ParagraphStyleAt(at).Indent; got != 1 {
			t.Fatalf("paragraph at %d indent = %d", at, got)
		}
	}
	if got := tt.Announcements(); !slices.Equal(got, []string{"Indented 2 paragraphs"}) {
		t.Fatalf("announcements = %q", got)
	}
}

func TestTabIndentMixedSelectionStaysInEditor(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		for _, shift := range []bool{false, true} {
			name := "forward"
			if reverse {
				name = "reverse"
			}
			if shift {
				name += " shift-tab"
			} else {
				name += " tab"
			}
			t.Run(name, func(t *testing.T) {
				doc := NewDocument(TextOf(
					para("one"),
					Paragraph{Style: ParagraphStyle{List: Bullets}, Runs: []Run{{Text: "item"}}},
				))
				changes := 0
				tt := ui.NewTester(func() {
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
						Editor(doc, EditorOptions{
							TabIndents: func() bool { return true },
							OnChange:   func() { changes++ },
						})
						ui.Button("Next")
					})
				}, 500, 300)
				defer tt.Close()
				focusEditor(t, tt)
				tt.UseScreenReader()
				from, to := 0, doc.Text().Len()
				if reverse {
					from, to = to, from
				}
				doc.SetSelection(from, to)
				tt.Frame()
				tt.Announcements()
				before := doc.Text()
				mods := ui.Modifiers(0)
				want := "Cannot indent a selection that mixes list items and other paragraphs"
				if shift {
					mods = ui.Shift
					want = "Cannot outdent a selection that mixes list items and other paragraphs"
				}
				tt.Key(mods, ui.KeyTab)
				tt.Frame()
				after := doc.Text()
				if after.String() != before.String() || after.ParagraphStyleAt(0) != before.ParagraphStyleAt(0) ||
					after.ParagraphStyleAt(after.paraStart(1)) != before.ParagraphStyleAt(before.paraStart(1)) {
					t.Fatalf("mixed selection changed: before %+v, after %+v", before.Paragraphs(), after.Paragraphs())
				}
				anchor, caret := doc.Selection()
				if anchor != from || caret != to {
					t.Fatalf("selection = %d-%d, want %d-%d", anchor, caret, from, to)
				}
				if changes != 0 {
					t.Fatalf("OnChange calls = %d", changes)
				}
				if !tt.Focused("Rich text") {
					t.Fatal("mixed selection moved focus")
				}
				if got := tt.Announcements(); !slices.Equal(got, []string{want}) {
					t.Fatalf("announcements = %q", got)
				}
			})
		}
	}
}

func TestTabIndentBodyHeadingQuotationSelection(t *testing.T) {
	doc := NewDocument(TextOf(
		para("body"),
		Paragraph{Style: ParagraphStyle{Heading: 2}, Runs: []Run{{Text: "heading"}}},
		Paragraph{Style: ParagraphStyle{Quote: true, QuoteDepth: 2}, Runs: []Run{{Text: "quoted"}}},
	))
	tt, _ := editorTester(t, doc, 500, 300, EditorOptions{TabIndents: func() bool { return true }})
	defer tt.Close()
	focusEditor(t, tt)
	tt.UseScreenReader()
	doc.SetSelection(0, doc.Text().Len())
	tt.Frame()
	tt.Announcements()
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	for i := range doc.Text().ParagraphCount() {
		if got := doc.Text().ParagraphStyleAt(doc.Text().paraStart(i)).Indent; got != 1 {
			t.Fatalf("paragraph %d indent = %d", i, got)
		}
	}
	if got := tt.Announcements(); !slices.Equal(got, []string{"Indented 3 paragraphs"}) {
		t.Fatalf("announcements = %q", got)
	}
}

func TestTabIndentMixedListAndSpecialSelectionDoesNotEdit(t *testing.T) {
	for _, test := range []struct {
		name    string
		special Paragraph
	}{
		{"code", Paragraph{Style: ParagraphStyle{CodeBlock: true}, Runs: []Run{{Text: "code"}}}},
		{"table", Paragraph{Style: ParagraphStyle{Row: BodyRow, Columns: "--"}, Runs: []Run{{Text: "a\tb"}}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			doc := NewDocument(TextOf(
				Paragraph{Style: ParagraphStyle{List: Bullets}, Runs: []Run{{Text: "item"}}},
				test.special,
			))
			changes := 0
			tt := ui.NewTester(func() {
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
					Editor(doc, EditorOptions{
						TabIndents: func() bool { return true },
						OnChange:   func() { changes++ },
					})
					ui.Button("Next")
				})
			}, 500, 300)
			defer tt.Close()
			focusEditor(t, tt)
			tt.UseScreenReader()
			doc.SetSelection(0, doc.Text().Len())
			tt.Frame()
			tt.Announcements()
			before := doc.Text()
			tt.Key(0, ui.KeyTab)
			tt.Frame()
			if !tt.Focused("Rich text") {
				t.Fatal("mixed list and special selection moved focus")
			}
			if changes != 0 {
				t.Fatalf("OnChange calls = %d", changes)
			}
			after := doc.Text()
			if after.String() != before.String() {
				t.Fatalf("text changed from %q to %q", before.String(), after.String())
			}
			for _, at := range []int{0, doc.Text().paraStart(1)} {
				if got := doc.Text().ParagraphStyleAt(at).Indent; got != 0 {
					t.Fatalf("paragraph at %d indent = %d", at, got)
				}
			}
			if got := tt.Announcements(); !slices.Equal(got, []string{"Cannot indent a selection that mixes list items and other paragraphs"}) {
				t.Fatalf("announcements = %q", got)
			}
		})
	}
}

func TestTabIndentDefaultAndSpecialParagraphsKeepBehavior(t *testing.T) {
	t.Run("default body paragraph lets focus move", func(t *testing.T) {
		doc := NewDocument(NewText("one"))
		tt := ui.NewTester(func() {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				Editor(doc)
				ui.Button("Next")
			})
		}, 500, 300)
		defer tt.Close()
		focusEditor(t, tt)
		tt.Key(0, ui.KeyTab)
		if !tt.Focused("Next") {
			t.Fatal("default Tab did not move focus")
		}
		if got := doc.Text().ParagraphStyleAt(0).Indent; got != 0 {
			t.Fatalf("default Tab indent = %d", got)
		}
	})

	t.Run("callback can toggle behavior", func(t *testing.T) {
		enabled := false
		doc := NewDocument(NewText("one"))
		tt := ui.NewTester(func() {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				Editor(doc, EditorOptions{TabIndents: func() bool { return enabled }})
				ui.Button("Next")
			})
		}, 500, 300)
		defer tt.Close()
		focusEditor(t, tt)
		tt.Key(0, ui.KeyTab)
		if !tt.Focused("Next") {
			t.Fatal("disabled callback did not move focus")
		}
		if got := doc.Text().ParagraphStyleAt(0).Indent; got != 0 {
			t.Fatalf("disabled callback indent = %d", got)
		}
		enabled = true
		focusEditor(t, tt)
		tt.Key(0, ui.KeyTab)
		tt.Frame()
		if got := doc.Text().ParagraphStyleAt(0).Indent; got != 1 {
			t.Fatalf("enabled callback indent = %d", got)
		}
		if !tt.Focused("Rich text") {
			t.Fatal("enabled callback moved focus")
		}
	})

	t.Run("read-only body paragraph", func(t *testing.T) {
		doc := NewDocument(NewText("one"))
		tt := ui.NewTester(func() {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				Editor(doc, EditorOptions{
					TabIndents: func() bool { return true },
					ReadOnly:   true,
				})
				ui.Button("Next")
			})
		}, 500, 300)
		defer tt.Close()
		focusEditor(t, tt)
		tt.Key(0, ui.KeyTab)
		if got := doc.Text().ParagraphStyleAt(0).Indent; got != 0 {
			t.Fatalf("read-only Tab indent = %d", got)
		}
		if !tt.Focused("Next") {
			t.Fatal("read-only Tab did not move focus")
		}
	})

	t.Run("code block inserts a tab", func(t *testing.T) {
		doc := NewDocument(TextOf(Paragraph{
			Style: ParagraphStyle{CodeBlock: true},
			Runs:  []Run{{Text: "x"}},
		}))
		tt, _ := editorTester(t, doc, 500, 300, EditorOptions{TabIndents: func() bool { return true }})
		defer tt.Close()
		focusEditor(t, tt)
		doc.SetSelection(1, 1)
		tt.Frame()
		tt.Key(0, ui.KeyTab)
		tt.Frame()
		if got := doc.Text().String(); got != "x\t" {
			t.Fatalf("code block text = %q", got)
		}
		if got := doc.Text().ParagraphStyleAt(0); got.Indent != 0 {
			t.Fatalf("code block indent = %d", got.Indent)
		}
	})

	t.Run("list keeps its indentation path", func(t *testing.T) {
		doc := NewDocument(TextOf(Paragraph{
			Style: ParagraphStyle{List: Bullets},
			Runs:  []Run{{Text: "item"}},
		}))
		tt, _ := editorTester(t, doc, 500, 300, EditorOptions{TabIndents: func() bool { return true }})
		defer tt.Close()
		focusEditor(t, tt)
		tt.UseScreenReader()
		tt.Frame()
		tt.Announcements()
		tt.Key(0, ui.KeyTab)
		tt.Frame()
		if got := doc.Text().ParagraphStyleAt(0); got.Indent != 1 {
			t.Fatalf("list indent = %d", got.Indent)
		}
		if got := tt.Announcements(); !slices.Equal(got, []string{"Indented to level 2"}) {
			t.Fatalf("list announcements = %q", got)
		}
	})

	t.Run("table keeps cell navigation", func(t *testing.T) {
		doc := NewDocument(TextOf(Paragraph{
			Style: ParagraphStyle{Row: BodyRow, Columns: "--"},
			Runs:  []Run{{Text: "a\tb"}},
		}))
		tt, _ := editorTester(t, doc, 500, 300, EditorOptions{TabIndents: func() bool { return true }})
		defer tt.Close()
		focusEditor(t, tt)
		doc.SetSelection(0, 0)
		tt.Frame()
		tt.Key(0, ui.KeyTab)
		tt.Frame()
		if _, caret := doc.Selection(); caret != 3 {
			t.Fatalf("table caret = %d, want 3", caret)
		}
		if got := doc.Text().ParagraphStyleAt(0); got.Indent != 0 {
			t.Fatalf("table indent = %d", got.Indent)
		}
	})

	t.Run("block element keeps focus navigation", func(t *testing.T) {
		build, card := focusableCard()
		doc, _ := blockDoc(build)
		tt, _ := editorTester(t, doc, 500, 300, EditorOptions{TabIndents: func() bool { return true }})
		defer tt.Close()
		focusEditor(t, tt)
		doc.SetSelection(7, 7)
		tt.Frame()
		tt.Key(0, ui.KeyTab)
		if !(*card).Focused() {
			t.Fatal("block element did not receive focus")
		}
		if got := doc.Text().ParagraphStyleAt(7); got.Indent != 0 {
			t.Fatalf("block indent = %d", got.Indent)
		}
	})
}

func TestTopLevelTabIndentIsNotMarkdownPersistence(t *testing.T) {
	for _, test := range []struct {
		name, markdown string
		style          ParagraphStyle
	}{
		{"body", "paragraph", ParagraphStyle{}},
		{"heading", "## paragraph", ParagraphStyle{Heading: 2}},
		{"quotation", "> paragraph", ParagraphStyle{Quote: true}},
		{"nested quotation", "> > paragraph", ParagraphStyle{Quote: true, QuoteDepth: 2}},
	} {
		t.Run(test.name, func(t *testing.T) {
			doc := NewDocument(TextOf(Paragraph{
				Style: test.style,
				Runs:  []Run{{Text: "paragraph"}},
			}))
			tt, _ := editorTester(t, doc, 500, 300, EditorOptions{TabIndents: func() bool { return true }})
			defer tt.Close()
			focusEditor(t, tt)
			tt.Key(0, ui.KeyTab)
			tt.Frame()
			if got := doc.Text().Markdown(); got != test.markdown {
				t.Fatalf("Markdown = %q; want %q", got, test.markdown)
			}
			back := ParseMarkdown(doc.Text().Markdown())
			st := back.ParagraphStyleAt(0)
			if st.Indent != 0 {
				t.Fatalf("reopened Markdown indent = %d", st.Indent)
			}
			if st.Heading != test.style.Heading || st.quoteDepth() != test.style.quoteDepth() {
				t.Fatalf("reopened structure = %+v", st)
			}
		})
	}
}
