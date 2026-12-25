package terminal

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestFocusCallbackAndMethod(t *testing.T) {
	loadLib(t)
	var got []bool
	term, err := New(Options{
		Conn:    newPipe(),
		NoBlink: true,
		OnFocus: func(focused bool) {
			got = append(got, focused)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()

	term.Focus()
	if len(got) != 0 {
		t.Fatalf("OnFocus ran without a view: %v", got)
	}

	tt := newTester(func() {
		ui.Column().Style(style.Of(style.Width(style.Fill), style.Height(style.Fill))).Children(func() {
			View(term).Style(style.Of(style.Width(style.Fill), style.Height(120)))
			ui.Button("Other").Style(style.Of(style.Height(30)))
		})
	}, 400, 200)
	defer tt.Close()
	if !tt.TextInputState().Active {
		t.Fatal("pending Focus did not focus the mounted view")
	}
	if !slices.Equal(got, []bool{true}) {
		t.Fatalf("focus callbacks after mount = %v, want [true]", got)
	}

	if err := tt.Focus("Other"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.TextInputState().Active {
		t.Fatal("terminal stayed focused after focusing the button")
	}
	if !slices.Equal(got, []bool{true, false}) {
		t.Fatalf("focus callbacks after blur = %v, want [true false]", got)
	}

	term.Focus()
	tt.Frame()
	if !tt.TextInputState().Active {
		t.Fatal("Focus did not refocus the mounted view")
	}
	if !slices.Equal(got, []bool{true, false, true}) {
		t.Fatalf("focus callbacks after refocus = %v, want [true false true]", got)
	}
}

func TestViewRemountKeepsCursorBlinkPhase(t *testing.T) {
	loadLib(t)
	term, err := New(Options{Conn: newPipe()})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	split := ui.NewSignal(false)
	tt := newTester(func() {
		ui.DynamicOn(split.Get, func(two bool) {
			if !two {
				View(term).Style(fill)
				return
			}
			ui.Row().Style(fill).Children(func() {
				ui.Box().Style(style.Grow(1), style.Height(style.Fill)).Children(func() { View(term).Style(fill) })
				ui.Box().Style(style.Grow(1), style.Height(style.Fill))
			})
		})
	}, 600, 300)
	defer tt.Close()
	tt.Advance(blinkPeriod / 2)
	before := term.v.blinkStart
	split.Set(true)
	tt.Frame()
	if got := term.v.blinkStart; !got.Equal(before) {
		t.Fatalf("view remount reset blink start from %v to %v", before, got)
	}
}
