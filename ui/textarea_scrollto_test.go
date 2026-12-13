package ui

import (
	"math"
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
)

func TestTextAreaSetScrollYBeforeLayout(t *testing.T) {
	buf := NewTextBuffer(strings.Repeat("a line of text with words that may wrap\n", 5000))
	var area *TextAreaElement
	var lines Reader[TextLines]
	tt := NewTester(func() {
		area = TextAreaBuffer(buf).SetTextSelection(1, 3).SetScrollY(45000)
		area.Style(style.Width(260), style.Height(160))
		lines = area.TrackLines()
	}, 320, 200)
	l := lines.Get()
	if l.ScrollY < 44900 || l.ScrollY > 45100 {
		t.Fatalf("first paint reported ScrollY = %v, want near 45000", l.ScrollY)
	}
	if start, end := area.TextSelection(); start != 1 || end != 3 {
		t.Fatalf("jump changed selection to [%d, %d)", start, end)
	}
	if shaped := tt.Stats().Shaped; shaped > 30 {
		t.Fatalf("initial jump shaped %d paragraphs, want only those in and near the viewport", shaped)
	}

	// Each later jump lays out only a new window of the document.
	before := tt.Stats()
	area.SetScrollY(9000)
	tt.Frame()
	if y := lines.Get().ScrollY; y < 8900 || y > 9100 {
		t.Fatalf("later jump reported ScrollY = %v, want near 9000", y)
	}
	if d := diff(tt.Stats(), before); d.Shaped > 30 || d.Measured != 0 || d.Arranged != 0 {
		t.Fatalf("later jump shaped %d, measured %d, arranged %d", d.Shaped, d.Measured, d.Arranged)
	}
	area.SetScrollY(math.MaxFloat32)
	tt.Frame()
	l = lines.Get()
	if y := l.ScrollY + area.ed.viewH; y < l.Height()-1 || y > l.Height()+1 {
		t.Fatalf("jump past the end put viewport's bottom at %v, text ends at %v", y, l.Height())
	}
	area.SetScrollY(-10)
	tt.Frame()
	if y := lines.Get().ScrollY; y != 0 {
		t.Fatalf("jump past the start reported ScrollY = %v", y)
	}
}

func TestTextAreaSetScrollYPreservesComposition(t *testing.T) {
	s := NewSignal(strings.Repeat("a paragraph\n", 200))
	var area *TextAreaElement
	var lines Reader[TextLines]
	tt := NewTester(func() {
		area = TextArea(s)
		area.Label("Area").Style(style.Width(260), style.Height(140))
		lines = area.TrackLines()
	}, 320, 200)
	tt.Focus("Area")
	area.SetTextSelection(0, 0)
	tt.Compose("候補", 2)
	client := tt.TextInputState().Client
	before, ok := client.MarkedRange()
	if !ok {
		t.Fatal("expected marked text")
	}
	selection := client.Selection()
	area.SetScrollY(700)
	tt.Frame()
	y := lines.Get().ScrollY
	if y < 600 {
		t.Fatalf("jump during composition scrolled to %v, want near 700", y)
	}
	tt.Frame()
	if got := lines.Get().ScrollY; got != y {
		t.Fatalf("next frame snapped the view back from %v to %v", y, got)
	}
	if after, ok := client.MarkedRange(); !ok || after != before || client.Selection() != selection {
		t.Fatal("scrolling changed the input method's composition or selection")
	}
	tt.Type("確定")
	if !strings.HasPrefix(s.Peek(), "確定a paragraph\n") || lines.Get().ScrollY != 0 {
		t.Fatal("committing the composition did not reveal the caret at the start")
	}
}
