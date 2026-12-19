package editor

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
)

func TestGutterIconsWidenTheGutterAndShowTheirTooltips(t *testing.T) {
	ct := newEditorTest(t, "", "first\nsecond\nthird\n")
	ct.tt.Frame()
	ed := &ct.st.ed
	plain := ed.gutterW
	ct.st.GutterMarks = []GutterMark{
		{Line: 1, Color: style.RGB(200, 40, 40), Icon: GutterError, Tooltip: "Expression expected.\nSecond line"},
		{Line: 2, Color: style.RGB(200, 160, 0), Icon: GutterWarning},
	}
	ct.tt.Frame()
	if ed.gutterW <= plain {
		t.Fatalf("gutter %v did not widen from %v for icons", ed.gutterW, plain)
	}
	y := ed.view.lineHeight * 1.5
	ct.tt.Move(6, y)
	ct.tt.Frame()
	if ed.gutterTip != "Expression expected.\nSecond line" {
		t.Fatalf("tooltip over the error icon = %q", ed.gutterTip)
	}
	if ed.gutterTipDue() {
		t.Fatal("the tooltip showed before the pointer rested")
	}
	ct.tt.Advance(gutterTipDelay + 50*time.Millisecond)
	if !ed.gutterTipDue() {
		t.Fatal("the tooltip did not show once the pointer rested")
	}
	// A mark with no tooltip, and the text, show none.
	ct.tt.Move(6, ed.view.lineHeight*2.5)
	ct.tt.Frame()
	if ed.gutterTip != "" {
		t.Fatalf("a mark without a tooltip showed %q", ed.gutterTip)
	}
	ct.tt.Move(6, y)
	ct.tt.Frame()
	ct.tt.Move(ed.gutterW+40, y)
	ct.tt.Frame()
	if ed.gutterTip != "" {
		t.Fatalf("the tooltip stayed over the text: %q", ed.gutterTip)
	}
}

func TestWrapTipLineKeepsPiecesWithinTheWidth(t *testing.T) {
	measure := func(s string) float32 { return float32(len([]rune(s))) }
	for _, line := range []string{"alpha beta gamma delta epsilon zeta", "short", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa bb", ""} {
		pieces := wrapTipLine(line, 10, measure)
		if strings.Join(strings.Fields(strings.Join(pieces, " ")), "") != strings.Join(strings.Fields(line), "") {
			t.Fatalf("%q lost text: %q", line, pieces)
		}
		for _, piece := range pieces {
			if measure(piece) > 10 {
				t.Fatalf("%q piece %q is too wide", line, piece)
			}
		}
	}
}
