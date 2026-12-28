package editor

import "testing"

// A font's letter spacing sets an editor's characters farther apart, in styled
// lines too, and carets and clicks follow.
func TestFontLetterSpacing(t *testing.T) {
	ct := newEditorTest(t, "", "abcdefghij\nabcdefghij")
	ct.st.SetLineStyles([]LineStyle{{Line: 1, Font: Font{Size: 20}}})
	ct.styledFrames()
	ed := &ct.st.ed
	ends := func() (plain, styled float32) {
		a, _ := ed.caretRect(10)
		b, _ := ed.caretRect(21)
		return a.X, b.X
	}
	plain, styled := ends()
	f := ct.st.Font
	f.LetterSpacing = 2
	ct.st.Font = f
	ct.styledFrames()
	// Ten characters, each 2 wider.
	spacedPlain, spacedStyled := ends()
	for _, got := range []float32{spacedPlain - plain, spacedStyled - styled} {
		if got < 19 || got > 21 {
			t.Fatalf("spacing widened ten characters by %v, want 20", got)
		}
	}
	for _, at := range []int{7, 18} {
		r, ok := ed.caretRect(at)
		if !ok {
			t.Fatalf("no caret at %d", at)
		}
		if got := ed.offsetAt(r.X+1, float64(r.Y+r.H/2)); got != at {
			t.Fatalf("a press on the letter at %d went to %d", at, got)
		}
	}
}
