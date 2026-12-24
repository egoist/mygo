package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/style"
)

// passBars has the bars' hold end after d and what fades fade out.
func passBars(tt *Tester, d time.Duration) {
	tt.Advance(d)
	tt.Frame()
	tt.Advance(barFlashFade)
	tt.Frame()
}

// With ScrollbarsWhileScrolling, bars show as the container scrolls, not as
// the pointer is over it, take the pointer while they show, stay while it is
// over them or drags them, and go a moment after it lets them go. A desktop
// that always shows bars shows them.
func TestScrollbarsWhileScrolling(t *testing.T) {
	thumb := style.RGB(200, 10, 20)
	tt, sc := scrollerTester(ScrollbarStyle{TrackWidth: 20, ThumbWidth: 8, Square: true, Flush: true, MinLength: 40, Thumb: thumb, Show: ScrollbarsWhileScrolling}, nil)
	shown := func() bool { return pixelAt(tt.Image(), 140, 90, 30) == asRGBA(thumb) }

	tt.MoveTo(Point{50, 50})
	if shown() {
		t.Error("the bar shows as the pointer rests over the container")
	}
	tt.MoveTo(Point{90, 30})
	if shown() {
		t.Error("the bar shows as the pointer comes to where it would be")
	}
	tt.Press(Point{90, 75}, 0)
	tt.Release(Point{90, 75})
	if y := tt.e.ext[sc.node()].scrollY; y != 0 {
		t.Errorf("a press on a bar that does not show scrolled to %v", y)
	}

	tt.MoveTo(Point{50, 50})
	tt.Scroll(Point{50, 50}, 0, 10)
	if !shown() {
		t.Fatal("the bar does not show as the container scrolls")
	}
	tt.MoveTo(Point{90, 30})
	passBars(tt, 10*barFlashHold)
	if !shown() {
		t.Error("the bar went from under the pointer")
	}
	tt.Press(Point{90, 30}, 0)
	tt.MoveTo(Point{50, 31})
	passBars(tt, 10*barFlashHold)
	if !shown() {
		t.Error("the bar went as its thumb is dragged with the pointer off it")
	}
	tt.Release(Point{50, 31})
	if !shown() {
		t.Error("the bar went at once as the pointer let its thumb go")
	}
	passBars(tt, barFlashHold)
	if shown() {
		t.Error("the bar stays after the pointer let its thumb go")
	}

	tt.Scroll(Point{50, 50}, 0, -5)
	tt.MoveTo(Point{90, 30})
	passBars(tt, 10*barFlashHold)
	tt.MoveTo(Point{50, 50})
	if !shown() {
		t.Error("the bar went at once as the pointer left it")
	}
	passBars(tt, barFlashHold)
	if shown() {
		t.Error("the bar stays after the pointer left it")
	}

	tt.SetPreferences(Preferences{AlwaysShowScrollbars: true})
	tt.MoveTo(Point{130, 130})
	if !shown() {
		t.Error("a desktop that always shows bars does not")
	}
}

// A container's Show wins over the theme's, either way, KeepScrollbars over
// both, and a container follows the theme of the Themed it is in.
func TestScrollbarShowOverTheme(t *testing.T) {
	look := func(show ScrollbarShow) ScrollbarStyle {
		return ScrollbarStyle{TrackWidth: 20, ThumbWidth: 8, Square: true, Flush: true, MinLength: 40, Thumb: style.RGB(200, 10, 20), Show: show}
	}
	for _, c := range []struct {
		name               string
		theme, scope, own  ScrollbarShow
		keep, onHover, off bool
	}{
		{name: "neither", onHover: true},
		{name: "theme", theme: ScrollbarsWhileScrolling},
		{name: "container", own: ScrollbarsWhileScrolling},
		{name: "container on hover", theme: ScrollbarsWhileScrolling, own: ScrollbarsOnHover, onHover: true},
		{name: "scope", scope: ScrollbarsWhileScrolling},
		{name: "scope on hover", theme: ScrollbarsWhileScrolling, scope: ScrollbarsOnHover, onHover: true},
		{name: "kept", theme: ScrollbarsWhileScrolling, keep: true, onHover: true, off: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			tt := NewTester(func() {
				th := *LightTheme()
				th.ScrollbarStyle = look(c.theme)
				Current().SetTheme(&th)
				in := th
				in.ScrollbarStyle = look(c.scope)
				if c.scope == ScrollbarsAuto {
					in.ScrollbarStyle = th.ScrollbarStyle
				}
				Themed(&in).Children(func() {
					sc := Box().Style(style.Width(100), style.Height(100), style.Overflow(style.Scroll)).Children(func() {
						Box().Style(style.Height(400), style.NoShrink(true))
					})
					if c.own != ScrollbarsAuto {
						sc.ScrollbarStyle(ScrollbarStyle{Show: c.own})
					}
					if c.keep {
						sc.KeepScrollbars(true)
					}
				})
			}, 140, 140)
			shown := func() bool { return pixelAt(tt.Image(), 140, 90, 20) == asRGBA(style.RGB(200, 10, 20)) }
			tt.MoveTo(Point{50, 50})
			if got := shown(); got != c.onHover {
				t.Errorf("with the pointer over the container the bar shows: %v, want %v", got, c.onHover)
			}
			tt.MoveTo(Point{130, 130})
			if got := shown(); got != c.off {
				t.Errorf("with the pointer away the bar shows: %v, want %v", got, c.off)
			}
		})
	}
}
