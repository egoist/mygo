package editor

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestExtraSelectedLinesPaintBesideTheMainRange(t *testing.T) {
	d := &DiffState{}
	d.SetSelectedLines(DiffLineRange{Side: DiffNew, Start: 4, End: 4}, true)
	d.SetExtraSelectedLines([]DiffLineRange{
		{Side: DiffNew, Start: 1, End: 2},
		{Side: DiffOld, Start: 7, End: 7},
	})
	for _, test := range []struct {
		side DiffSide
		line int
		want bool
	}{
		{DiffNew, 4, true}, {DiffNew, 1, true}, {DiffNew, 2, true},
		{DiffNew, 3, false}, {DiffNew, 7, false}, {DiffOld, 7, true}, {DiffOld, 4, false},
	} {
		if got := d.lineSelected(test.side, test.line); got != test.want {
			t.Errorf("lineSelected(%v, %d) = %v, want %v", test.side, test.line, got, test.want)
		}
	}
	d.SetExtraSelectedLines(nil)
	if d.lineSelected(DiffNew, 1) {
		t.Error("extra ranges survived being cleared")
	}
}

// A line's actions are built at its row, on its side, and the line of a
// collapsed run has none.
func TestDiffLineActionsFollowTheirLines(t *testing.T) {
	d := &DiffState{
		Old:    NewBuffer("one\ntwo\nthree\n"),
		New:    NewBuffer("one\n2\nthree\n"),
		Layout: DiffSplit,
		LineActions: []DiffLineAction{
			{Side: DiffNew, Line: 1, Key: "stage"},
			{Side: DiffOld, Line: 1, Key: "unstage"},
		},
		RenderLineActions: func(c *ui.Context, bar ui.Element, a DiffLineAction) {
			bar.Children(func() { ui.Text(c, a.Key.(string)) })
		},
		ExpandUnchanged: true,
	}
	tt := ui.NewTester(func(c *ui.Context) { DiffView(c, d).Fill() }, 800, 300)
	tt.Frame()
	tt.Frame()
	stage, ok := tt.Find("stage")
	if !ok {
		t.Fatalf("no action on the new side's line: %q", tt.Texts())
	}
	unstage, ok := tt.Find("unstage")
	if !ok {
		t.Fatalf("no action on the old side's line: %q", tt.Texts())
	}
	if stage.Y != unstage.Y {
		t.Errorf("the same line's actions are at y %v and %v", stage.Y, unstage.Y)
	}
	if stage.X <= unstage.X {
		t.Errorf("the new side's action is at x %v, not right of the old side's at %v", stage.X, unstage.X)
	}
	// Without a render function there is nothing to build.
	d.RenderLineActions = nil
	tt.Frame()
	tt.Frame()
	if tt.HasText("stage") {
		t.Error("actions built without RenderLineActions")
	}
}

// The actions go where their line goes as the view scrolls, and wait out of
// sight while the line is.
func TestDiffLineActionsScrollWithTheirLine(t *testing.T) {
	var lines []string
	for i := range 100 {
		lines = append(lines, "line "+strconv.Itoa(i))
	}
	nw := slices.Clone(lines)
	nw[50] = "changed"
	d := &DiffState{
		Old:    NewBuffer(strings.Join(lines, "\n") + "\n"),
		New:    NewBuffer(strings.Join(nw, "\n") + "\n"),
		Layout: DiffSplit,
		LineActions: []DiffLineAction{
			{Side: DiffNew, Line: 50, Key: "act"},
		},
		RenderLineActions: func(c *ui.Context, bar ui.Element, a DiffLineAction) {
			bar.Children(func() { ui.Text(c, "act") })
		},
		ExpandUnchanged: true,
	}
	tt := ui.NewTester(func(c *ui.Context) { DiffView(c, d).Fill() }, 800, 200)
	tt.Frame()
	if tt.HasText("act") {
		t.Fatal("the actions of a line far below the view are built")
	}
	ed := &d.eds[1]
	d.SetScrollY(ed.view.heights.geometry(50).rows - 60)
	tt.Frame()
	tt.Frame()
	first, ok := tt.Find("act")
	if !ok {
		t.Fatalf("no actions once the line is in view: %q", tt.Texts())
	}
	d.SetScrollY(ed.scrollY + 20)
	tt.Frame()
	tt.Frame()
	second, ok := tt.Find("act")
	if !ok {
		t.Fatal("the actions went when the view scrolled a little")
	}
	if got := first.Y - second.Y; got < 19 || got > 21 {
		t.Fatalf("the view scrolled 20 and the actions moved %v", got)
	}
	d.SetScrollY(0)
	tt.Frame()
	tt.Frame()
	if tt.HasText("act") {
		t.Fatal("the actions of a line scrolled out of view are still built")
	}
}
