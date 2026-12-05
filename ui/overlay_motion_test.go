package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/style"
)

// panelOf returns the root of the layer on top.
func panelOf(t *testing.T, tt *Tester) nodeID {
	t.Helper()
	if len(tt.e.layers) == 0 {
		t.Fatal("no layer shows")
	}
	return tt.e.layers[len(tt.e.layers)-1].root
}

// shows returns the opacity and the scale a node paints with.
func shows(tt *Tester, id nodeID) (float32, float32) {
	st := tt.e.paintStyle(id)
	o, ok := st.Opacity.Value()
	if !ok {
		o = 1
	}
	s := st.Pose.Scale
	if s == 0 {
		s = 1
	}
	return o, s
}

// TestOverlaysComeAndGo: the theme's popover fades in as it grows from
// 96%, and out as it shrinks, in 150 ms; while the system asks for less
// motion it only fades. Its exit takes no input and lays nothing out.
func TestOverlaysComeAndGo(t *testing.T) {
	for _, reduce := range []bool{false, true} {
		open := NewSignal(false)
		var clicks []string
		tt := NewTester(popoverApp(open, &clicks), 400, 600)
		tt.SetReduceMotion(reduce)
		open.Set(true)
		tt.Frame()
		id := panelOf(t, tt)
		tt.Advance(20 * time.Millisecond)
		o, s := shows(tt, id)
		if o <= 0.1 || o >= 0.95 {
			t.Errorf("reduce %v: early in, opacity %v", reduce, o)
		}
		if reduce && s != 1 || !reduce && (s <= 0.96 || s >= 1) {
			t.Errorf("reduce %v: early in, scale %v", reduce, s)
		}
		if !tt.Animating() {
			t.Errorf("reduce %v: nothing animates as the popover comes", reduce)
		}
		tt.Advance(time.Second)
		if o, s := shows(tt, id); o != 1 || s != 1 || tt.Animating() {
			t.Errorf("reduce %v: once in, opacity %v, scale %v, animating %v", reduce, o, s, tt.Animating())
		}
		open.Set(false)
		tt.Frame()
		tt.Advance(20 * time.Millisecond)
		if o, _ := shows(tt, id); o <= 0.1 || o >= 0.95 {
			t.Errorf("reduce %v: early out, opacity %v", reduce, o)
		}
		// What is under it takes the pointer as it goes.
		tt.Click("More")
		if !open.Peek() {
			t.Errorf("reduce %v: the popover going took the click", reduce)
		}
	}
}

// TestOverlayStyles: a drawn menu's panel takes Menu.Style, its
// submenus' too, and tooltips take SetTooltipStyle; empty Enter and
// Exit styles turn the fade off.
func TestOverlayStyles(t *testing.T) {
	var c *Context
	tt := NewTester(func() {
		c = Current()
		Column().Style(style.Padding(20), style.Gap(8), style.Align(style.Start)).Children(func() {
			Button("Hint").Tooltip("A hint")
			Box().Style(style.Width(200), style.Height(100)).Label("Area").PopoverMenu(func(m *Menu) {
				m.Style(style.Radius(12), style.Enter(), style.Exit())
				m.Item("Open")
				m.Submenu("More", func(m *Menu) { m.Item("Inner") })
			})
		})
	}, 400, 400)
	handle(func() { c.SetTooltipStyle(style.Radius(9)) })
	tt.Focus("Hint")
	tt.Frame()
	tip := panelOf(t, tt)
	if r := tt.e.style(tip).Radius; r != 9 {
		t.Errorf("the tip's radius is %v, want 9", r)
	}
	tt.Key(0, KeyEscape)
	tt.Advance(time.Second)

	tt.RightClick("Area")
	menu := panelOf(t, tt)
	if r := tt.e.style(menu).Radius; r != 12 {
		t.Errorf("the menu's radius is %v, want 12", r)
	}
	if o, _ := shows(tt, menu); o != 1 || tt.Animating() {
		t.Errorf("a menu without Enter fades in: opacity %v", o)
	}
	tt.Key(0, KeyDown)
	tt.Key(0, KeyDown)
	tt.Key(0, KeyRight)
	sub := panelOf(t, tt)
	if sub == menu || tt.e.style(sub).Radius != 12 {
		t.Errorf("the submenu's radius is %v, want 12", tt.e.style(sub).Radius)
	}
}
