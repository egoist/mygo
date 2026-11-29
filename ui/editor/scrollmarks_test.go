package editor

import (
	"fmt"
	"image/color"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestDiffScrollbarChangeMarks(t *testing.T) {
	old := make([]string, 90)
	for i := range old {
		old[i] = fmt.Sprintf("line %d", i)
	}
	newLines := slices.Clone(old)
	newLines[40] = "replacement"
	newLines = slices.Delete(newLines, 60, 61)
	newLines = slices.Insert(newLines, 12, "addition")
	for _, layout := range []DiffLayout{DiffSplit, DiffUnified} {
		t.Run(fmt.Sprint(layout), func(t *testing.T) {
			d := &DiffState{
				Old: NewBuffer(strings.Join(old, "\n")), New: NewBuffer(strings.Join(newLines, "\n")),
				Layout: layout, ExpandUnchanged: true,
			}
			tt := newScrollMarkTester(func(c *ui.Context) { DiffView(c, d).Fill() })
			ed := &d.eds[1]
			theme := ed.theme
			for _, m := range []struct {
				side DiffSide
				line int
				want ui.Color
			}{
				{DiffNew, 12, theme.Added},
				{DiffOld, 40, theme.Modified},
				{DiffNew, 41, theme.Modified},
				{DiffOld, 60, theme.Deleted},
			} {
				checkScrollMark(t, tt, ed, d.LineTop(m.side, m.line), 1, m.want)
			}
			// The track still controls the shared scroll position in split mode.
			x, y := ed.r.X+ed.r.W-1, float32(125)
			tt.Press(x, y)
			tt.Move(x, y+30)
			tt.Release(x, y+30)
			if d.ScrollY() <= 0 || layout == DiffSplit && d.ScrollY() != d.eds[0].scrollY {
				t.Errorf("dragging the overview scrolled old/new to %v/%v", d.eds[0].scrollY, d.ScrollY())
			}
		})
	}
}

func TestDiffScrollbarDeletedFile(t *testing.T) {
	lines := strings.Repeat("-removed\n", 20)
	files, err := ParsePatch("diff --git a/x b/x\ndeleted file mode 100644\n--- a/x\n+++ /dev/null\n@@ -1,20 +0,0 @@\n" + lines)
	if err != nil {
		t.Fatal(err)
	}
	comment := ui.RGB(90, 30, 215)
	for _, layout := range []DiffLayout{DiffSplit, DiffUnified} {
		t.Run(fmt.Sprint(layout), func(t *testing.T) {
			d := &DiffState{Layout: layout, ScrollMarks: []DiffScrollMark{{Side: DiffOld, Start: 15, End: 16, Color: comment}}}
			d.SetPatch(files[0])
			tt := newScrollMarkTester(func(c *ui.Context) { DiffView(c, d).Fill() })
			ed := &d.eds[1]
			checkScrollMark(t, tt, ed, d.LineTop(DiffOld, 0), 1, ed.theme.Deleted)
			checkScrollMark(t, tt, ed, d.LineTop(DiffOld, 15), ed.barWidth()-1, comment)
			// The first mark starts below the patch's header.
			checkScrollMark(t, tt, ed, 0, 1, ed.theme.Background)
		})
	}
}

func TestDiffScrollbarMarkFollowsLayout(t *testing.T) {
	comment := ui.RGB(90, 30, 215)
	head, tail := strings.Repeat("before\n", 20), strings.Repeat("after\n", 50)
	d := &DiffState{
		Old: NewBuffer(head + "old\n" + tail), New: NewBuffer(head + "new\n" + tail),
		ScrollMarks:   []DiffScrollMark{{Side: DiffOld, Start: 40, End: 41, Color: comment}},
		Annotations:   []DiffAnnotation{{Side: DiffNew, Line: 20, Height: 150}},
		ScrollPastEnd: true,
	}
	tt := newScrollMarkTester(func(c *ui.Context) { DiffView(c, d).Fill() })
	ed := &d.eds[1]
	check := func() {
		t.Helper()
		checkScrollMark(t, tt, ed, d.LineTop(DiffOld, 40), ed.barWidth()-1, comment)
	}
	check()
	d.ExpandAll()
	tt.Frame()
	check()
	d.Layout = DiffUnified
	tt.Frame()
	check()
	d.FitContent = true
	tt.Frame()
	assertNoScrollMark(t, tt, comment)
}

func TestDiffScrollbarMarkSpansWrappedDeletion(t *testing.T) {
	comment := ui.RGB(90, 30, 215)
	tail := strings.Repeat("kept\n", 20)
	d := &DiffState{
		Old: NewBuffer(strings.Repeat("deleted words ", 20) + "\n" + tail), New: NewBuffer(tail),
		Layout: DiffUnified, Wrap: true, ExpandUnchanged: true,
		ScrollMarks: []DiffScrollMark{{Side: DiffOld, Start: 0, End: 1, Color: comment}},
	}
	tt := newScrollMarkTester(func(c *ui.Context) { DiffView(c, d).Fill() })
	ed := &d.eds[1]
	wrapped := d.LineTop(DiffOld, 1)
	tt.SetSize(340, 160)
	if narrow := d.LineTop(DiffOld, 1); narrow <= wrapped {
		t.Fatalf("narrowing the view changed wrapped height from %v to %v", wrapped, narrow)
	}
	checkScrollMark(t, tt, ed, wrapped, ed.barWidth()-1, comment)
}

func TestCodeEditorAppScrollMarks(t *testing.T) {
	bookmark := ui.RGB(90, 30, 215)
	st := &State{
		Buffer: NewBuffer(strings.Repeat("line\n", 80)),
		ScrollMarks: []ScrollMark{
			{Start: 30, End: 31, Color: bookmark},
			{Start: 50, End: 49, Color: bookmark},
			{Start: 100, End: 102, Color: bookmark},
		},
	}
	tt := newScrollMarkTester(func(c *ui.Context) { View(c, st).Fill() })
	ed := &st.ed
	inset := ed.barWidth() - 1
	checkScrollMark(t, tt, ed, st.LineTop(30), inset, bookmark)
	checkScrollMark(t, tt, ed, st.LineTop(49), inset, ed.theme.Background)

	start := ed.view.text.LineStart(30)
	st.SetDiagnostics(st.Buffer.Version(), []Diagnostic{{Start: start, End: start + 1, Severity: SeverityError}})
	tt.Frame()
	checkScrollMark(t, tt, ed, st.LineTop(30), inset, ed.theme.SeverityColor(SeverityError))
	st.SetDiagnostics(st.Buffer.Version(), nil)

	st.ScrollMarks = []ScrollMark{{Start: -5, End: 1, Color: bookmark}}
	tt.Frame()
	checkScrollMark(t, tt, ed, 0, inset, bookmark)
	checkScrollMark(t, tt, ed, st.LineTop(30), inset, ed.theme.Background)
	st.NoScrollbars = true
	tt.Frame()
	assertNoScrollMark(t, tt, bookmark)
}

func newScrollMarkTester(view func(*ui.Context)) *ui.Tester {
	tt := ui.NewTester(view, 700, 160)
	tt.SetScale(1)
	tt.Frame()
	return tt
}

func checkScrollMark(t *testing.T, tt *ui.Tester, ed *editor, top float64, inset float32, want ui.Color) {
	t.Helper()
	bar := ed.barIn(ed.r, false)
	x := int(bar.Box.X + bar.Box.W - bar.Style.TrackWidth + inset)
	y := int(bar.Box.Y+float32(top)/bar.Content*bar.Box.H) + 1
	got := tt.Image().RGBAAt(x, y)
	if want := (color.RGBA{R: want.R, G: want.G, B: want.B, A: want.A}); got != want {
		t.Errorf("mark at (%d, %d) = %v, want %v", x, y, got, want)
	}
}

func assertNoScrollMark(t *testing.T, tt *ui.Tester, unwanted ui.Color) {
	t.Helper()
	img := tt.Image()
	pixel := color.RGBA{R: unwanted.R, G: unwanted.G, B: unwanted.B, A: unwanted.A}
	for y := range img.Bounds().Dy() {
		if img.RGBAAt(img.Bounds().Max.X-1, y) == pixel {
			t.Fatalf("a mark is still painted at y %d", y)
		}
	}
}
