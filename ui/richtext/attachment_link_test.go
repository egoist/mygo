package richtext

import (
	"bytes"
	"image"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TestAttachmentNoTextDecorations checks that text underlines and
// strikethroughs (from Link, Underline, Strikethrough, checked tasks, or
// EditorOptions.Spans) are never painted across inline attachments, while
// linked attachments remain hoverable and clickable.
func TestAttachmentNoTextDecorations(t *testing.T) {
	var box ui.Rect
	newChip := func() *Attachment {
		return &Attachment{
			Name: "chip", Width: 80, Height: 20,
			Draw: func(_ *ui.Painter, r ui.Rect) { box = r },
		}
	}
	render := func(st ParagraphStyle, attrs Attributes, opts EditorOptions) (*image.RGBA, *ui.Tester, *[]string) {
		opened := new([]string)
		opts.OnLink = func(url string) { *opened = append(*opened, url) }
		doc := NewDocument(TextOf(Paragraph{
			Style: st,
			Runs: []Run{
				{Text: "before "},
				{Text: string(ObjectReplacement), Attributes: attrs},
				{Text: " after"},
			},
		}))
		tt, _ := editorTester(t, doc, 320, 100, opts)
		tt.Frame()
		return tt.Image(), tt, opened
	}

	plainImg, _, _ := render(ParagraphStyle{}, Attributes{Attachment: newChip()}, EditorOptions{})
	linkedImg, tt, opened := render(ParagraphStyle{}, Attributes{Link: "app:chip-1", Attachment: newChip()}, EditorOptions{})
	if !bytes.Equal(plainImg.Pix, linkedImg.Pix) {
		t.Error("attachment with Link painted different pixels (underline) than plain attachment")
	}
	// Clicking and hovering the linked attachment still works.
	mid := pt(box.X+box.W/2, box.Y+box.H/2)
	tt.MoveTo(mid)
	if tt.Cursor() != style.CursorPointer {
		t.Fatalf("cursor over linked attachment = %v, want CursorPointer", tt.Cursor())
	}
	tt.ClickAt(mid)
	if len(*opened) != 1 || (*opened)[0] != "app:chip-1" {
		t.Fatalf("click on linked attachment opened %v, want [app:chip-1]", *opened)
	}

	decoratedImg, _, _ := render(ParagraphStyle{}, Attributes{
		Link: "app:chip-1", Underline: true, Strikethrough: true, Attachment: newChip(),
	}, EditorOptions{})
	if !bytes.Equal(plainImg.Pix, decoratedImg.Pix) {
		t.Error("attachment with Underline/Strikethrough painted text decorations")
	}

	spannedImg, _, _ := render(ParagraphStyle{}, Attributes{Attachment: newChip()}, EditorOptions{
		Spans: func(_ int, _ ParagraphStyle, spans []ui.Span) []ui.Span {
			for i := range spans {
				if spans[i].Text == string(ObjectReplacement) {
					spans[i].Style = style.Of(spans[i].Style, style.Underline(true), style.Strikethrough(true))
				}
			}
			return spans
		},
	})
	if !bytes.Equal(plainImg.Pix, spannedImg.Pix) {
		t.Error("attachment styled with Underline/Strikethrough via Spans painted text decorations")
	}

	// runLookOf does not synthesize underline/strikethrough on attachments,
	// including inside a checked task, while keeping link underlines on text.
	lk := &look{Theme: defaultTheme(), size: 14}
	rl, _ := lk.runLookOf(Attributes{Link: "app:chip-1", Attachment: newChip()}, ParagraphStyle{List: Tasks, Checked: true})
	if rl.under || rl.strike {
		t.Errorf("runLookOf on linked attachment in checked task: under=%v strike=%v, want false", rl.under, rl.strike)
	}
	textLook, _ := lk.runLookOf(Attributes{Link: "https://example.com"}, ParagraphStyle{})
	if !textLook.under {
		t.Errorf("runLookOf on text link: under=false, want true")
	}
}

// TestAttachmentTypingAttributesNoLeak checks that attachment run attributes
// (Link, Color, Code, Tag, Weight, …) do not leak onto newly typed text when
// typing adjacent to an attachment or replacing/deleting one.
func TestAttachmentTypingAttributesNoLeak(t *testing.T) {
	chip := &Attachment{Name: "chip", Width: 60, Height: 20}
	chipAttr := Attributes{
		Link:       "app:chip-1",
		Color:      style.Transparent,
		Background: style.RGB(255, 0, 0),
		Code:       true,
		Tag:        "chip",
		Weight:     700,
		Italic:     true,
		Attachment: chip,
	}
	bold := Attributes{Weight: 700}

	t.Run("replace selected attachment directly", func(t *testing.T) {
		doc := NewDocument(TextOf(Paragraph{Runs: []Run{{Text: string(ObjectReplacement), Attributes: chipAttr}}}))
		tt, _ := richTester(t, doc)
		doc.SetSelection(0, 1)
		tt.Frame()
		typeRunes(tt, "hello")
		if got := doc.Text().String(); got != "hello" {
			t.Fatalf("text = %q, want %q", got, "hello")
		}
		if got := doc.Text().AttributesAt(0); got != (Attributes{}) {
			t.Fatalf("attributes = %+v, want empty", got)
		}
	})

	t.Run("select attachment then Backspace then type", func(t *testing.T) {
		doc := NewDocument(TextOf(Paragraph{Runs: []Run{{Text: string(ObjectReplacement), Attributes: chipAttr}}}))
		tt, _ := richTester(t, doc)
		doc.SetSelection(0, 1)
		tt.Frame()
		tt.Key(0, ui.KeyBackspace)
		typeRunes(tt, "hello")
		if got := doc.Text().String(); got != "hello" {
			t.Fatalf("text = %q, want %q", got, "hello")
		}
		if got := doc.Text().AttributesAt(0); got != (Attributes{}) {
			t.Fatalf("attributes = %+v, want empty", got)
		}
	})

	t.Run("Backspace after attachment then type", func(t *testing.T) {
		doc := NewDocument(TextOf(Paragraph{Runs: []Run{{Text: string(ObjectReplacement), Attributes: chipAttr}}}))
		tt, _ := richTester(t, doc)
		doc.SetSelection(1, 1)
		tt.Frame()
		tt.Key(0, ui.KeyBackspace)
		typeRunes(tt, "hello")
		if got := doc.Text().String(); got != "hello" {
			t.Fatalf("text = %q, want %q", got, "hello")
		}
		if got := doc.Text().AttributesAt(0); got != (Attributes{}) {
			t.Fatalf("attributes = %+v, want empty", got)
		}
	})

	t.Run("Delete before attachment then type", func(t *testing.T) {
		doc := NewDocument(TextOf(Paragraph{Runs: []Run{{Text: string(ObjectReplacement), Attributes: chipAttr}}}))
		tt, _ := richTester(t, doc)
		doc.SetSelection(0, 0)
		tt.Frame()
		tt.Key(0, ui.KeyDelete)
		typeRunes(tt, "hello")
		if got := doc.Text().String(); got != "hello" {
			t.Fatalf("text = %q, want %q", got, "hello")
		}
		if got := doc.Text().AttributesAt(0); got != (Attributes{}) {
			t.Fatalf("attributes = %+v, want empty", got)
		}
	})

	t.Run("delete attachment then reset selection before typing", func(t *testing.T) {
		doc := NewDocument(TextOf(Paragraph{Runs: []Run{{Text: string(ObjectReplacement), Attributes: chipAttr}}}))
		tt, _ := richTester(t, doc)
		doc.SetSelection(0, 1)
		tt.Frame()
		tt.Key(0, ui.KeyBackspace)
		doc.SetSelection(0, 0) // clears cached d.typing; falls back to empty paragraph's end rune
		tt.Frame()
		typeRunes(tt, "hello")
		if got := doc.Text().AttributesAt(0); got != (Attributes{}) {
			t.Fatalf("attributes = %+v, want empty", got)
		}
	})

	t.Run("InsertText over selected attachment", func(t *testing.T) {
		doc := NewDocument(TextOf(Paragraph{Runs: []Run{{Text: string(ObjectReplacement), Attributes: chipAttr}}}))
		doc.SetSelection(0, 1)
		doc.InsertText("hello")
		if got := doc.Text().AttributesAt(0); got != (Attributes{}) {
			t.Fatalf("attributes = %+v, want empty", got)
		}
	})

	t.Run("typing after standalone attachment does not inherit Color or Link", func(t *testing.T) {
		doc := NewDocument(TextOf(Paragraph{Runs: []Run{{Text: string(ObjectReplacement), Attributes: chipAttr}}}))
		tt, _ := richTester(t, doc)
		doc.SetSelection(1, 1)
		tt.Frame()
		typeRunes(tt, "hello")
		if got := doc.Text().AttributesAt(1); got != (Attributes{}) {
			t.Fatalf("attributes after attachment = %+v, want empty", got)
		}
	})

	t.Run("typing before standalone attachment does not inherit Color or Link", func(t *testing.T) {
		doc := NewDocument(TextOf(Paragraph{Runs: []Run{{Text: string(ObjectReplacement), Attributes: chipAttr}}}))
		tt, _ := richTester(t, doc)
		doc.SetSelection(0, 0)
		tt.Frame()
		typeRunes(tt, "hello")
		if got := doc.Text().AttributesAt(0); got != (Attributes{}) {
			t.Fatalf("attributes before attachment = %+v, want empty", got)
		}
	})

	t.Run("typing between two attachments with same Link/Code/Tag", func(t *testing.T) {
		doc := NewDocument(TextOf(Paragraph{Runs: []Run{
			{Text: string(ObjectReplacement), Attributes: chipAttr},
			{Text: string(ObjectReplacement), Attributes: chipAttr},
		}}))
		tt, _ := richTester(t, doc)
		doc.SetSelection(1, 1)
		tt.Frame()
		typeRunes(tt, "mid")
		if got := doc.Text().AttributesAt(1); got != (Attributes{}) {
			t.Fatalf("attributes between attachments = %+v, want empty", got)
		}
	})

	t.Run("typing after attachment preceded by plain text", func(t *testing.T) {
		doc := NewDocument(TextOf(Paragraph{Runs: []Run{
			{Text: "hi "},
			{Text: string(ObjectReplacement), Attributes: chipAttr},
		}}))
		tt, _ := richTester(t, doc)
		doc.SetSelection(4, 4)
		tt.Frame()
		typeRunes(tt, "there")
		if got := doc.Text().AttributesAt(4); got != (Attributes{}) {
			t.Fatalf("attributes = %+v, want empty", got)
		}
	})

	t.Run("typing after or replacing attachment preceded by bold text preserves bold only", func(t *testing.T) {
		doc := NewDocument(TextOf(Paragraph{Runs: []Run{
			{Text: "hi ", Attributes: bold},
			{Text: string(ObjectReplacement), Attributes: chipAttr},
		}}))
		tt, _ := richTester(t, doc)
		doc.SetSelection(4, 4)
		tt.Frame()
		typeRunes(tt, "!")
		if got := doc.Text().AttributesAt(4); got != bold {
			t.Fatalf("after attachment: got %+v, want %+v", got, bold)
		}
		doc.SetSelection(3, 4)
		tt.Frame()
		tt.Key(0, ui.KeyBackspace)
		typeRunes(tt, "x")
		if got := doc.Text().AttributesAt(3); got != bold {
			t.Fatalf("after deleting attachment: got %+v, want %+v", got, bold)
		}
	})

	t.Run("typing between text link and linked attachment does not extend link", func(t *testing.T) {
		link := Attributes{Link: "app:chip-1"}
		doc := NewDocument(TextOf(Paragraph{Runs: []Run{
			{Text: "docs", Attributes: link},
			{Text: string(ObjectReplacement), Attributes: chipAttr},
		}}))
		tt, _ := richTester(t, doc)
		doc.SetSelection(4, 4)
		tt.Frame()
		typeRunes(tt, " ")
		if got := doc.Text().AttributesAt(4); got != (Attributes{}) {
			t.Fatalf("between text link and linked attachment: got %+v, want empty", got)
		}
	})

	t.Run("Enter after attachment does not carry attachment attributes", func(t *testing.T) {
		doc := NewDocument(TextOf(Paragraph{Runs: []Run{{Text: string(ObjectReplacement), Attributes: chipAttr}}}))
		tt, _ := richTester(t, doc)
		doc.SetSelection(1, 1)
		tt.Frame()
		tt.Key(0, ui.KeyEnter)
		typeRunes(tt, "next")
		if got := doc.Text().AttributesAt(2); got != (Attributes{}) {
			t.Fatalf("next paragraph attributes = %+v, want empty", got)
		}
	})

	t.Run("attachment alone in second paragraph does not inherit previous paragraph", func(t *testing.T) {
		doc := NewDocument(TextOf(
			Paragraph{Runs: []Run{{Text: "bold", Attributes: bold}}},
			Paragraph{Runs: []Run{{Text: string(ObjectReplacement), Attributes: chipAttr}}},
		))
		for _, sel := range [][2]int{{5, 5}, {6, 6}, {5, 6}} {
			doc.SetSelection(sel[0], sel[1])
			if got := doc.TypingAttributes(); got != (Attributes{}) {
				t.Fatalf("selection %v: TypingAttributes = %+v, want empty", sel, got)
			}
		}
	})

	t.Run("editing inside a text link still keeps the link", func(t *testing.T) {
		link := Attributes{Link: "https://example.com"}
		doc := NewDocument(TextOf(Paragraph{Runs: []Run{
			{Text: "see "},
			{Text: "docs", Attributes: link},
			{Text: " now"},
		}}))
		tt, _ := richTester(t, doc)
		doc.SetSelection(5, 7) // "oc"
		tt.Frame()
		typeRunes(tt, "a")
		if got := doc.Text().String(); got != "see das now" {
			t.Fatalf("text = %q, want %q", got, "see das now")
		}
		if got := doc.Text().AttributesAt(5); got != link {
			t.Fatalf("replaced char inside link: got %+v, want %+v", got, link)
		}
	})
}
