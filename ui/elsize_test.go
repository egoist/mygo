package ui

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/style"
)

// An element's Size is read as a signal is, as before 1.0 a view read an
// element's Bounds each frame: what reads it follows the box as the
// window or the layout resizes it.
func TestElementSize(t *testing.T) {
	var size Reader[Size]
	tt := NewTester(func() {
		Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			panel := Box().Style(style.Width(style.Percent(50)), style.Height(30))
			size = panel.Size()
			Text(func() string { return fmt.Sprintf("%.0f×%.0f", size.Get().Width, size.Get().Height) })
		})
	}, 200, 100)
	tt.Frame()
	if got := size.Peek(); got != (Size{100, 30}) {
		t.Errorf("size %v, want 100×30", got)
	}
	if !tt.HasText("100×30") {
		t.Errorf("the text reads %q, want 100×30", tt.Texts())
	}
	tt.Resize(300, 100)
	tt.Frame()
	if got := size.Peek(); got != (Size{150, 30}) {
		t.Errorf("resized, size %v, want 150×30", got)
	}
	if !tt.HasText("150×30") {
		t.Errorf("resized, the text reads %q, want 150×30", tt.Texts())
	}
}

// A binding that asks for an element's Size, Truncated, InView or
// Transitioning as it runs reads what the element is, and asking again
// watches it no more than once.
func TestElementReadersInABinding(t *testing.T) {
	tt := NewTester(func() {
		panel := Box().Style(style.Width(80), style.Height(30))
		name := Text("a name too long for its box").Style(style.Width(40), style.MaxLines(1))
		Text(func() string {
			return fmt.Sprintf("%.0f wide, cut %v, in view %v, moving %v", panel.Size().Get().Width,
				name.Truncated().Get(), panel.InView(InViewOptions{}).Get(), panel.Transitioning().Get())
		})
	}, 200, 100)
	for range 3 {
		tt.Frame()
	}
	if want := "80 wide, cut true, in view true, moving false"; !tt.HasExactText(want) {
		t.Errorf("the text reads %q, want %q", tt.Texts(), want)
	}
	if v, _ := tt.e.sizes.(*sizeWatches); v == nil || len(v.list) != 1 {
		t.Errorf("sizes watched %d times", len(v.list))
	}
	if v, _ := tt.e.truncs.(*truncations); v == nil || len(v.list) != 1 {
		t.Errorf("a cut watched %d times", len(v.list))
	}
	if v, _ := tt.e.inViews.(*inViews); v == nil || len(v.list) != 1 {
		t.Errorf("being in view watched %d times", len(v.list))
	}
	if v, _ := tt.e.inMotion.(*transitionings); v == nil || len(v.list) != 1 {
		t.Errorf("moving watched %d times", len(v.list))
	}
}
