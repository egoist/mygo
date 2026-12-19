package editor

import (
	"testing"

	"github.com/egoist/mygo/style"
)

// An inlay with a Color is painted in it; one without keeps the muted default.
func TestInlayColorPaintsTheText(t *testing.T) {
	red := style.RGB(200, 30, 30)
	st := &State{Buffer: NewBuffer("abc\n")}
	st.SetInlays([]Inlay{{Offset: 3, Text: "  error here", Trailing: true, Color: red}})
	tt := newTester(func() { View(st).Style(fillStyle) }, 240, 120)
	tt.Frame()
	if got := st.ed.view.inlays[0].color; got != red {
		t.Fatalf("inlay color = %v, want %v", got, red)
	}
	st.SetInlays([]Inlay{{Offset: 3, Text: "  plain", Trailing: true}})
	tt.Frame()
	if got := st.ed.view.inlays[0].color; got.A != 0 {
		t.Fatalf("an inlay without a color should keep the default, got %v", got)
	}
}
