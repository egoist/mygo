package ui

import (
	"testing"

	"github.com/egoist/mygo/style"
)

// A child posed out of its parent's box takes clicks there, though its
// parent was laid out before it was posed.
func TestPosedOutOfItsParentTakesClicks(t *testing.T) {
	x := NewSignal[float32](0)
	clicks := 0
	tt := NewTester(func() {
		Column().Style(Style{Width: style.Fill, Height: style.Fill, Align: style.Start}).Children(func() {
			Box().Style(Style{Width: 100, Height: 40}).Children(func() {
				Box().Style(func() Style {
					return Style{Width: 40, Height: 40, Background: gRed, Pose: style.Pose{X: x.Get()}}
				}).OnClick(func() { clicks++ })
			})
		})
	}, 300, 200)
	x.Set(150)
	tt.Frame()
	tt.ClickAt(Point{170, 20})
	if clicks != 1 {
		t.Errorf("a child posed out of its parent took %d clicks, want 1", clicks)
	}
}

// What the pointer is over, whatever it takes, is found out of its
// parent's box too, as hit testing finds it; and through a container
// that lets the pointer through, as one ordering its children does.
func TestDeepHitLikeHit(t *testing.T) {
	var out, pass Element
	tt := NewTester(func() {
		Column().Style(Style{Width: style.Fill, Height: style.Fill, Align: style.Start}).Children(func() {
			Box().Style(Style{Width: 100, Height: 40}).Children(func() {
				out = Box().Style(Style{Position: style.Absolute, Left: 150, Top: 0, Width: 40, Height: 40})
			})
			pass = Box().Style(Style{Width: 100, Height: 40}).Children(func() {
				Box().Style(Style{Width: 40, Height: 40, ZIndex: 1})
			}).PassThrough(true)
		})
	}, 300, 200)
	if h := tt.e.deepHit(Point{170, 20}); h != out.node() {
		t.Errorf("out of its parent's box, found %d, want %d", h, out.node())
	}
	if h := tt.e.deepHit(Point{80, 60}); h == pass.node() {
		t.Error("found the container that lets the pointer through")
	}
}

// A press on a child out of its clickable parent's box, which takes no
// press itself, goes to the parent, as a press on it inside the box does,
// and so does the hover. It reached nothing: only what the box held
// found its clickable parent.
func TestPressOutOfAClickableParentReachesIt(t *testing.T) {
	clicks := 0
	var parent Element
	tt := NewTester(func() {
		Column().Style(Style{Width: style.Fill, Height: style.Fill, Align: style.Start}).Children(func() {
			parent = Box().Style(Style{Width: 100, Height: 40}).OnClick(func() { clicks++ }).Children(func() {
				Box().Style(Style{Position: style.Absolute, Left: 150, Top: 0, Width: 40, Height: 40})
				Box().Style(Style{Width: 40, Height: 80, NoShrink: true})
			})
		})
	}, 300, 200)
	for _, p := range []Point{{170, 20}, {20, 60}} {
		clicks = 0
		tt.ClickAt(p)
		if clicks != 1 {
			t.Errorf("a press at %v, on a child out of its clickable parent, clicked it %d times, want 1", p, clicks)
		}
		if h := tt.e.hit(p); h != parent.node() {
			t.Errorf("at %v hit %d, want the clickable parent %d", p, h, parent.node())
		}
	}
	clicks = 0
	tt.ClickAt(Point{120, 20})
	if clicks != 0 {
		t.Errorf("a press beside the children, out of the parent, clicked it %d times", clicks)
	}
}
