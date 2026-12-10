package editor

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
)

func TestCodeEditorActiveLineGutter(t *testing.T) {
	white, blue := style.RGB(255, 255, 255), style.RGB(0, 0, 255)
	line := strings.Repeat("x", 150)
	ct := newEditorTest(t, "", "|"+line+"\nnext")
	st := ct.st
	st.SoftWrap, st.NoActiveLine = true, true
	st.Theme = &Theme{Background: white}
	ct.tt.Frame()

	halfRow := st.ed.view.lineHeight / 2
	nextLine := float32(st.LineTop(1))
	if nextLine <= 2*halfRow {
		t.Fatal("the first line did not wrap")
	}
	ct.wantGutterPixel(2, halfRow, white)

	st.Theme = &Theme{Background: white, ActiveLineGutter: blue}
	ct.tt.Frame()
	ct.wantGutterPixel(2, halfRow, blue)
	ct.wantGutterPixel(2, nextLine-halfRow, blue)
	ct.wantGutterPixel(2, nextLine+halfRow, white)
	ct.wantGutterPixel(st.GutterWidth()+2, halfRow, white)

	st.Select(len(line)+1, len(line)+1)
	ct.tt.Frame()
	ct.wantGutterPixel(2, halfRow, white)
	ct.wantGutterPixel(2, nextLine+halfRow, blue)
}

func (ct *editorTest) wantGutterPixel(x, y float32, want style.Color) {
	ct.t.Helper()
	if r, g, b := ct.pixel(x, y); r != want.R || g != want.G || b != want.B {
		ct.t.Errorf("pixel at (%v, %v) = (%d, %d, %d), want (%d, %d, %d)", x, y, r, g, b, want.R, want.G, want.B)
	}
}
