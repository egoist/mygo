package markdown

import (
	"image/color"
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A mark within a span cuts it at the mark's ends; one over markup cuts
// each span it covers; a span not its source byte for byte is marked
// whole.
func TestMarkedSpans(t *testing.T) {
	red := style.RGB(255, 0, 0)
	spans := []ui.Span{{Text: "find "}, {Text: "this"}, {Text: " word"}, {Text: "&"}}
	// "find **this** word&amp;": the bold run's source is 7..11.
	srcs := []runMark{{0, 0, 5, true}, {5, 7, 11, true}, {9, 13, 18, true}, {14, 18, 23, false}}
	got := marked(spans, srcs, []Mark{{Start: 9, End: 15, Background: red}, {Start: 19, End: 20, Background: red}})
	var texts []string
	var on []bool
	for _, sp := range got {
		texts = append(texts, sp.Text)
		on = append(on, sp.Style != style.Attr{})
	}
	if want := []string{"find ", "th", "is", " w", "ord", "&"}; strings.Join(texts, "|") != strings.Join(want, "|") {
		t.Fatalf("spans %q, want %q", texts, want)
	}
	if want := []bool{false, false, true, true, false, true}; !equalBools(on, want) {
		t.Errorf("marked %v, want %v", on, want)
	}
	if got := marked(spans, srcs, nil); len(got) != len(spans) {
		t.Errorf("no marks changed the spans: %v", got)
	}
}

func equalBools(a, b []bool) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// redPixels counts the pixels of the frame that are the mark's red.
func redPixels(tt *ui.Tester) int {
	img := tt.Image()
	n := 0
	for i := 0; i+3 < len(img.Pix); i += 4 {
		if c := (color.RGBA{img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3]}); c.R > 240 && c.G < 20 && c.B < 20 {
			n++
		}
	}
	return n
}

// Options.Marks marks runs of paragraphs and code blocks, following the
// function as a binding does (#3200).
func TestViewMarks(t *testing.T) {
	const src = "Find the **word** here.\n\n```go\nword := 1\n```\n"
	at := ui.NewSignal(-1)
	var v *ViewElement
	o := &Options{Marks: func() []Mark {
		if i := at.Get(); i >= 0 {
			return []Mark{{Start: i, End: i + 4, Background: style.RGB(255, 0, 0)}}
		}
		return nil
	}}
	tt := ui.NewTester(func() { v = View(src, o) }, 400, 300)
	tt.Frame()
	if n := redPixels(tt); n != 0 {
		t.Fatalf("%d marked pixels without marks", n)
	}
	at.Set(strings.Index(src, "word"))
	tt.Frame()
	inPara := redPixels(tt)
	if inPara < 50 {
		t.Fatalf("the paragraph's mark drew %d pixels", inPara)
	}
	at.Set(strings.Index(src, "word :="))
	tt.Frame()
	if n := redPixels(tt); n < 50 {
		t.Fatalf("the code block's mark drew %d pixels", n)
	}
	if !v.ScrollToMark(0) || v.ScrollToMark(1) {
		t.Error("ScrollToMark found the wrong marks")
	}
	at.Set(-1)
	tt.Frame()
	if n := redPixels(tt); n != 0 {
		t.Errorf("%d marked pixels after the marks went", n)
	}
}
