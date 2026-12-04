package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/style"
)

func dragTester(offset *Signal[Point], o DraggableOptions, clicks *int) *Tester {
	return NewTester(func() {
		Box().Style(Style{Width: 400, Height: 200}).Children(func() {
			Box().Label("card").Style(Style{Width: 50, Height: 50, Background: style.RGB(255, 0, 0)}).
				OnClick(func() { *clicks++ }).
				Draggable(offset, o)
		})
	}, 400, 200)
}

func TestDraggableFollowsThePointerAndRests(t *testing.T) {
	offset := NewSignal(Point{})
	dragging := NewSignal(false)
	clicks := 0
	tt := dragTester(offset, DraggableOptions{Dragging: dragging}, &clicks)
	tt.PressButton(Point{25, 25}, 0, 1)
	tt.MoveTo(Point{40, 30})
	if !dragging.Peek() || offset.Peek() != (Point{15, 5}) {
		t.Fatalf("dragged, the offset is %v, dragging %v", offset.Peek(), dragging.Peek())
	}
	before := tt.Stats()
	tt.MoveTo(Point{75, 35})
	d := tt.Stats()
	if d.Bindings-before.Bindings != 1 || d.Measured != before.Measured || d.Arranged != before.Arranged {
		t.Fatalf("a move of the drag ran %d bindings, measured %d, arranged %d",
			d.Bindings-before.Bindings, d.Measured-before.Measured, d.Arranged-before.Arranged)
	}
	if px := tt.Image().RGBAAt(95, 45); px.G != 0 {
		t.Fatalf("the card does not show where the pointer took it: %+v", px)
	}
	// It rests a moment, then is let go: no throw.
	tt.Advance(200 * time.Millisecond)
	tt.ReleaseButton(Point{75, 35}, 0)
	if clicks != 0 {
		t.Fatal("the drag clicked the card")
	}
	if offset.Peek() != (Point{50, 10}) || dragging.Peek() {
		t.Fatalf("let go, the offset is %v", offset.Peek())
	}
	tt.Frame()
	if tt.Animating() || tt.FrameRequested() {
		t.Fatal("at rest, the card asks for frames")
	}
	// A click without a move clicks.
	tt.ClickAt(Point{75, 35})
	if clicks != 1 {
		t.Fatal("a click on the card did not click it")
	}
}

func TestDraggableThrowsToASnap(t *testing.T) {
	offset := NewSignal(Point{})
	var thrown Point
	clicks := 0
	tt := dragTester(offset, DraggableOptions{
		Axis: style.Horizontal, Bounds: &Rect{W: 300},
		Snap:      Nearest(Point{}, Point{X: 300}),
		OnDragEnd: func(v Point) { thrown = v },
	}, &clicks)
	tt.PressButton(Point{25, 25}, 0, 1)
	tt.MoveTo(Point{35, 40})
	tt.MoveTo(Point{55, 40})
	tt.MoveTo(Point{75, 40})
	tt.ReleaseButton(Point{95, 40}, 0)
	if thrown.X < 500 || thrown.Y != 0 {
		t.Fatalf("thrown at %v", thrown)
	}
	if offset.Peek() != (Point{X: 300}) {
		t.Fatalf("the throw rests at %v, not the far snap", offset.Peek())
	}
	if !tt.Animating() {
		t.Fatal("the card jumped to rest")
	}
	before := tt.Stats()
	tt.Frame()
	if d := tt.Stats(); d.Bindings != before.Bindings || d.Measured != before.Measured {
		t.Fatal("a frame going to rest ran bindings or laid out")
	}
	for tt.Animating() {
		tt.Frame()
	}
	if r := tt.e.absRect(tt.find("card")); r.X != 0 {
		t.Fatalf("the drag moved the card's layout to %v", r.X)
	}
	if r, _ := tt.Find("card"); r.X != 300 {
		t.Fatalf("the card shows at %v, not where its offset rests", r.X)
	}
	tt.Frame()
	if tt.FrameRequested() {
		t.Fatal("at rest, it asks for frames")
	}
	if px := tt.Image().RGBAAt(320, 25); px.G != 0 {
		t.Fatalf("at rest, the card shows %+v at its snap", px)
	}
}

func TestDraggableRubberbandsPastItsBounds(t *testing.T) {
	offset := NewSignal(Point{})
	clicks := 0
	tt := dragTester(offset, DraggableOptions{Bounds: &Rect{W: 100}}, &clicks)
	tt.PressButton(Point{25, 25}, 0, 1)
	tt.MoveTo(Point{25, 125})
	if y := offset.Peek().Y; y <= 0 || y >= 100 {
		t.Fatalf("pulled 100 past its bounds, it goes %v", y)
	}
	tt.Advance(200 * time.Millisecond)
	tt.ReleaseButton(Point{25, 125}, 0)
	if offset.Peek() != (Point{}) {
		t.Fatalf("let go past its bounds, it rests at %v", offset.Peek())
	}
	for tt.Animating() {
		tt.Frame()
	}
}

func TestDraggableGoesWhereTheAppSetsIt(t *testing.T) {
	offset := NewSignal(Point{})
	clicks := 0
	tt := dragTester(offset, DraggableOptions{}, &clicks)
	offset.Set(Point{X: 100})
	tt.Frame()
	if !tt.Animating() {
		t.Fatal("set, the card jumped")
	}
	for tt.Animating() {
		tt.Frame()
	}
	if px := tt.Image().RGBAAt(125, 25); px.G != 0 {
		t.Fatalf("set, the card is not at its offset: %+v", px)
	}
	tt.SetReduceMotion(true)
	offset.Set(Point{})
	tt.Frame()
	if tt.Animating() {
		t.Fatal("with less motion, the card moves")
	}
}

func TestProjectAndRubberband(t *testing.T) {
	if p := Project(0, 1000); p < 400 || p > 600 {
		t.Fatalf("a throw at 1000/s goes %v", p)
	}
	if r := Rubberband(150, 0, 100, 200); r <= 100 || r >= 150 {
		t.Fatalf("50 past, it shows %v", r)
	}
	if Rubberband(50, 0, 100, 200) != 50 {
		t.Fatal("within, it moved")
	}
}
