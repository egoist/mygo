package editor

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/internal/bartime"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var testBar = ScrollbarStyle{TrackWidth: 20, ThumbWidth: 8, Square: true, Flush: true, MinLength: 60,
	Thumb: style.RGB(200, 10, 20), Show: ui.ScrollbarsWhileScrolling}

// passBars has the bars' hold end after d and what fades fade out.
func passBars(tt *tester, d time.Duration) {
	tt.Advance(d)
	tt.Frame()
	tt.Advance(bartime.Fade)
	tt.Frame()
}

// With ScrollbarsWhileScrolling an editor's bars show as it scrolls, as a
// scroll container's: not as the pointer is over the text, nor taking a
// press while they don't show, but staying while it is over them.
func TestScrollbarsWhileScrolling(t *testing.T) {
	ct := newEditorTest(t, "", "|"+strings.Repeat("line\n", 200))
	ct.st.NoScrollbarCarets = true
	ct.st.Scrollbar = testBar
	ct.tt.Frame()
	shown := func() bool {
		img := ct.tt.Image()
		s := img.Bounds().Dx() / 600
		c := img.RGBAAt(590*s, 40*s)
		return style.RGB(c.R, c.G, c.B) == testBar.Thumb
	}
	ct.tt.Move(300, 200)
	if shown() {
		t.Error("the bar shows as the pointer rests over the text")
	}
	ct.tt.Press(590, 350)
	ct.tt.Release(590, 350)
	ct.tt.Frame()
	if shown() || ct.st.ScrollY() != 0 {
		t.Errorf("a press on a bar that does not show scrolled to %v", ct.st.ScrollY())
	}
	ct.tt.Move(300, 200)
	ct.tt.Scroll(300, 200, 0, 20)
	if !shown() {
		t.Fatal("the bar does not show as the editor scrolls")
	}
	ct.tt.Move(590, 40)
	passBars(ct.tt, 10*bartime.Hold)
	if !shown() {
		t.Error("the bar went from under the pointer")
	}
	ct.tt.Move(300, 200)
	if !shown() {
		t.Error("the bar went at once as the pointer left it")
	}
	passBars(ct.tt, bartime.Hold)
	if shown() {
		t.Error("the bar stays after the pointer left it")
	}
}

// The sides of a split diff scroll sideways together, and both show their
// bars as either does.
func TestDiffScrollbarsWhileScrolling(t *testing.T) {
	long := strings.Repeat("wide ", 100) + "\n"
	st := &DiffState{Old: NewBuffer(long + "a\n"), New: NewBuffer(long + "b\n")}
	tt := newTester(func() {
		th := *ui.LightTheme()
		th.ScrollbarStyle = ui.ScrollbarStyle(testBar)
		ui.Current().SetTheme(&th)
		DiffView(st).Style(fillStyle)
	}, 600, 400)
	tt.Frame()
	both := func() (n int) {
		img := tt.Image()
		s := img.Bounds().Dx() / 600
		for _, half := range [2][2]int{{0, 300}, {300, 600}} {
			for x := half[0]; x < half[1]; x++ {
				c := img.RGBAAt(x*s, 390*s)
				if style.RGB(c.R, c.G, c.B) == testBar.Thumb {
					n++
					break
				}
			}
		}
		return n
	}
	tt.Move(400, 200)
	if n := both(); n != 0 {
		t.Errorf("%d sides show a bar as the pointer rests over the diff", n)
	}
	tt.Scroll(400, 200, 30, 0)
	if n := both(); n != 2 {
		t.Errorf("%d sides show a bar as they scroll sideways, want both", n)
	}
	passBars(tt, bartime.Hold)
	if n := both(); n != 0 {
		t.Errorf("%d sides show a bar a moment after", n)
	}
}

// Where the desktop keeps bars showing, an editor that would show them as it
// scrolls asks for no more frames once it has.
func TestScrollbarsWhileScrollingRest(t *testing.T) {
	ct := newEditorTest(t, "", "|"+strings.Repeat("line\n", 200))
	ct.st.Scrollbar = testBar
	ct.tt.SetPreferences(ui.Preferences{AlwaysShowScrollbars: true})
	ct.tt.Frame()
	ct.tt.Scroll(300, 200, 0, 20)
	// The clock alone: Frame would refresh the editor.
	for range 30 {
		ct.tt.Advance(100 * time.Millisecond)
	}
	if ct.tt.FrameRequested() {
		t.Error("the editor keeps asking for frames after it scrolled")
	}
}
