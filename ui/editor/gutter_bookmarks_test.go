package editor

import (
	"testing"

	"github.com/egoist/mygo/style"
)

func TestBookmarkColumnIsReservedAndSharedWithIcons(t *testing.T) {
	ct := newEditorTest(t, "", "first\nsecond\nthird\n")
	ct.tt.Frame()
	ed := &ct.st.ed
	plain := ed.gutterW
	ct.st.GutterBookmarkColumn = true
	ct.tt.Frame()
	reserved := ed.gutterW
	if reserved <= plain {
		t.Fatalf("the bookmark column took no room: %v then %v", plain, reserved)
	}
	// An icon of another kind shares the column, which only grows a little for
	// the dot a bookmark becomes beside it.
	ct.st.GutterMarks = []GutterMark{{Line: 1, Color: style.RGB(200, 40, 40), Icon: GutterError}}
	ct.tt.Frame()
	if shared := ed.gutterW; shared <= reserved || shared-reserved > ed.view.lineHeight {
		t.Fatalf("the shared column is %v wide from %v, more than a line's height more", shared, reserved)
	}
}

func TestClickInTheMarkColumnCallsBackAndHintShows(t *testing.T) {
	ct := newEditorTest(t, "", "first\nsecond\nthird\n")
	var clicked []int
	ct.st.GutterBookmarkColumn = true
	ct.st.GutterMarkHint = style.RGBA(0, 120, 255, 0.35)
	ct.st.OnGutterMarkClick = func(line int) { clicked = append(clicked, line) }
	ct.tt.Frame()
	ed := &ct.st.ed
	y := ed.view.lineHeight * 1.5
	ct.tt.Move(6, y)
	ct.tt.Frame()
	if !ed.markHintLine(1) || ed.markHintLine(0) {
		t.Fatal("the hint should show on the hovered line only")
	}
	ct.tt.ClickAt(6, y)
	if len(clicked) != 1 || clicked[0] != 1 {
		t.Fatalf("clicks = %v, want [1]", clicked)
	}
	// With a bookmark there the hint goes.
	ct.st.GutterMarks = []GutterMark{{Line: 1, Color: style.RGB(0, 120, 255), Icon: GutterBookmark}}
	ct.tt.Frame()
	if ed.markHintLine(1) {
		t.Fatal("the hint showed over an existing bookmark")
	}
}

func TestBookmarkBesideAnIconIsADotWithItsOwnTooltip(t *testing.T) {
	ct := newEditorTest(t, "", "first\nsecond\nthird\n")
	ct.st.GutterMarks = []GutterMark{
		{Line: 1, Color: style.RGB(200, 40, 40), Icon: GutterError, Tooltip: "an error"},
		{Line: 1, Color: style.RGB(0, 120, 255), Icon: GutterBookmark, Tooltip: "a bookmark"},
	}
	ct.tt.Frame()
	ed := &ct.st.ed
	if !ed.lineHasIconAndBookmark(1) || ed.lineHasIconAndBookmark(0) {
		t.Fatal("line 1 has both an icon and a bookmark")
	}
	y := ed.view.lineHeight * 1.5
	from, size := ed.bookmarkDotZone()
	ct.tt.Move(3+from+size/2, y)
	ct.tt.Frame()
	if ed.gutterTip != "a bookmark" {
		t.Fatalf("over the dot: %q", ed.gutterTip)
	}
	ct.tt.Move(6, y)
	ct.tt.Frame()
	if ed.gutterTip != "an error" {
		t.Fatalf("over the icon: %q", ed.gutterTip)
	}
}
