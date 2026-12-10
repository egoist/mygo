package richtext

import (
	"math"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A parent pose must not move a link's hit target or the caret rectangle
// an input method is given. Both are checked against the editor's own
// LocalToWindow, which applies the pose once. The unposed editor fixes the
// point; each pose is a new editor.
func TestScaledEditorLinkAndCaret(t *testing.T) {
	const prefix = "First line.\nSome moderately long text then "
	poses := []struct {
		name string
		attr s.Attr
	}{
		{"unposed", s.Attr{}},
		{"0.7", s.Scale(.7)},
		{"1.8", s.Scale(1.8)},
		{"rotated", s.Rotate(30)},
		{"translated", s.Of(s.X(24), s.Y(-16))},
	}
	var link, caret ui.Point
	for _, pose := range poses {
		doc := NewDocument(NewText(""))
		doc.Edit(func(e *Edit) {
			e.ReplaceString(0, 0, prefix, Attributes{})
			e.ReplaceString(len([]rune(prefix)), len([]rune(prefix)), "a link", Attributes{Link: "https://example.org"})
			n := doc.Text().Len()
			e.ReplaceString(n, n, " and the ending.\nSecond line", Attributes{})
		})
		var field ui.Element
		view := ui.NewTester(func() {
			ui.Box().Style(s.Width(390), s.Height(160), s.Margin(40, 0, 0, 35), s.Origin(0, 0), pose.attr).Children(func() {
				field = EditorBase(doc).AutoFocus()
			})
		}, 800, 400)

		doc.SetSelection(len([]rune(prefix))+3, len([]rune(prefix))+3)
		view.Frame()
		r, ok := doc.CaretRect()
		if !ok {
			t.Fatalf("%s: link caret is not in view", pose.name)
		}
		// CaretRect is the editor's own, from its top left: the point a
		// pose must keep hitting the same rune.
		if pose.name == "unposed" {
			link = ui.Point{X: r.X, Y: r.Y + r.H/2}
		}
		x, y := field.LocalToWindow(link.X, link.Y)
		view.MoveTo(ui.Point{X: x, Y: y})
		if got := view.Cursor(); got != s.CursorPointer {
			t.Errorf("%s: link hover cursor %v, want %v", pose.name, got, s.CursorPointer)
		}

		doc.SetSelection(doc.Text().Len()-4, doc.Text().Len()-4)
		view.Frame()
		r, ok = view.TextCaret()
		if !ok {
			t.Fatalf("%s: no system caret", pose.name)
		}
		// The caret's own point, not a corner of the box a rotation
		// bounds it with.
		if pose.name == "unposed" {
			caret.X, caret.Y, _ = field.WindowToLocal(r.X+r.W/2, r.Y+r.H/2)
		}
		x, y = field.LocalToWindow(caret.X, caret.Y)
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		if d := math.Hypot(float64(cx-x), float64(cy-y)); d > 1 {
			t.Errorf("%s: system caret (%.2f, %.2f), want (%.2f, %.2f)", pose.name, cx, cy, x, y)
		}
	}
}
