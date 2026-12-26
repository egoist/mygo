package ui

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/style"
)

func TestWindowDragDirectionAndRegion(t *testing.T) {
	var rightEvents, leftEvents []PointerEventKind
	tt := NewTester(func() {
		c := Current()
		Box().Style(style.Width(style.Fill), style.Height(style.Fill))
		c.OnDrag(DragGesture{
			Axis:   style.Horizontal,
			Toward: +1,
			Start:  func(p Point) bool { return p.X <= 24 },
			OnPointer: func(ev PointerEvent) {
				rightEvents = append(rightEvents, ev.Kind)
			},
		})
		c.OnDrag(DragGesture{
			Axis:   style.Horizontal,
			Toward: -1,
			Start:  func(p Point) bool { return p.X >= 376 },
			OnPointer: func(ev PointerEvent) {
				leftEvents = append(leftEvents, ev.Kind)
			},
		})
	}, 400, 600)
	t.Cleanup(tt.Close)

	// Rightward drag from middle does not trigger edge-only right drag.
	tt.FingerDown(Point{100, 300})
	tt.FingerMove(Point{180, 300})
	tt.FingerUp(Point{180, 300})
	if len(rightEvents) != 0 || len(leftEvents) != 0 {
		t.Fatalf("middle drag triggered gestures: right=%v left=%v", rightEvents, leftEvents)
	}

	// Rightward drag from left edge triggers right drag only.
	tt.FingerDown(Point{10, 300})
	tt.FingerMove(Point{60, 300})
	tt.FingerMove(Point{120, 300})
	tt.FingerUp(Point{120, 300})
	want := []PointerEventKind{PointerPress, PointerMove, PointerMove, PointerRelease}
	if !slices.Equal(rightEvents, want) || len(leftEvents) != 0 {
		t.Fatalf("left edge drag: right=%v left=%v, want %v / empty", rightEvents, leftEvents, want)
	}

	// Leftward drag from right edge triggers left drag only.
	rightEvents = nil
	tt.FingerDown(Point{390, 300})
	tt.FingerMove(Point{340, 300})
	tt.FingerMove(Point{280, 300})
	tt.FingerUp(Point{280, 300})
	if !slices.Equal(leftEvents, want) || len(rightEvents) != 0 {
		t.Fatalf("right edge drag: right=%v left=%v, want empty / %v", rightEvents, leftEvents, want)
	}
}

func TestWindowDragYieldsToInnerDragAndScroll(t *testing.T) {
	vScroll := NewScrollState()
	hScroll := NewScrollState()
	var winHeard, innerHeard []PointerEventKind
	tt := NewTester(func() {
		c := Current()
		c.OnDrag(DragGesture{
			Axis:   style.Horizontal,
			Toward: +1,
			OnPointer: func(ev PointerEvent) {
				winHeard = append(winHeard, ev.Kind)
			},
		})
		ScrollView().TrackScroll(vScroll).Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			// Inner horizontal DragAxis element (y: 0..100).
			Box().Style(style.Width(style.Fill), style.Height(100), style.NoShrink(true)).
				DragAxis(style.Horizontal).OnPointer(func(ev PointerEvent) {
				innerHeard = append(innerHeard, ev.Kind)
			})
			// Inner horizontal scroll container (y: 100..200).
			Row().TrackScroll(hScroll).Style(style.Width(style.Fill), style.Height(100), style.Overflow(style.ScrollX), style.NoShrink(true)).Children(func() {
				Box().Style(style.Width(800), style.Height(100), style.NoShrink(true))
			})
			// Vertical filler so the outer ScrollView scrolls.
			Box().Style(style.Width(style.Fill), style.Height(1200), style.NoShrink(true))
		})
	}, 400, 600)
	t.Cleanup(tt.Close)

	// 1. Vertical drag scrolls the outer ScrollView, not window drag.
	tt.FingerDown(Point{100, 300})
	tt.FingerMove(Point{102, 240})
	tt.FingerUp(Point{102, 240})
	if vScroll.Y() <= 0 || len(winHeard) != 0 {
		t.Fatalf("vertical drag: vScroll=%g winHeard=%v", vScroll.Y(), winHeard)
	}

	// 2. Horizontal drag on inner DragAxis goes to inner, not window drag.
	vScroll.ScrollTo(0, 0)
	tt.Frame()
	tt.FingerDown(Point{100, 50})
	tt.FingerMove(Point{180, 50})
	tt.FingerUp(Point{180, 50})
	if len(innerHeard) == 0 || len(winHeard) != 0 {
		t.Fatalf("inner DragAxis: innerHeard=%v winHeard=%v", innerHeard, winHeard)
	}

	// 3. Horizontal scroll container scrolled past start takes rightward drag first.
	hScroll.ScrollTo(200, 0)
	tt.Frame()
	tt.FingerDown(Point{100, 150})
	tt.FingerMove(Point{180, 150})
	tt.FingerUp(Point{180, 150})
	if hScroll.X() >= 200 || len(winHeard) != 0 {
		t.Fatalf("horizontal scroller mid-scroll: hScroll=%g winHeard=%v", hScroll.X(), winHeard)
	}

	// 4. Once horizontal scroll container is at start (0), rightward drag goes to window drag.
	hScroll.ScrollTo(0, 0)
	tt.Frame()
	tt.FingerDown(Point{100, 150})
	tt.FingerMove(Point{180, 150})
	tt.FingerUp(Point{180, 150})
	if len(winHeard) == 0 {
		t.Fatalf("horizontal scroller at start: expected window drag to claim rightward drag")
	}

	// 5. Horizontal drag on vertical scroll area claims window drag cleanly.
	winHeard = nil
	tt.FingerDown(Point{100, 300})
	tt.FingerMove(Point{200, 302})
	tt.FingerUp(Point{200, 302})
	if len(winHeard) == 0 {
		t.Fatalf("horizontal drag over vertical scroller: expected window drag")
	}
}

func TestWindowDragModalAndExclusion(t *testing.T) {
	dialogOpen := NewSignal(false)
	enabled := NewSignal(true)
	var heard []PointerEventKind
	tt := NewTester(func() {
		c := Current()
		Box().Style(style.Width(style.Fill), style.Height(style.Fill))
		c.OnDrag(DragGesture{
			Axis:   style.Horizontal,
			Toward: +1,
			Start:  func(p Point) bool { return enabled.Peek() && p.X <= 24 },
			OnPointer: func(ev PointerEvent) {
				heard = append(heard, ev.Kind)
			},
			Exclude: func() []Rect {
				if !enabled.Get() {
					return nil
				}
				return []Rect{{X: 0, Y: 0, W: 24, H: c.Size().Get().Height}}
			},
		})
		Dialog(dialogOpen, func(panel Element) {
			Text("Modal")
		})
	}, 400, 600)
	t.Cleanup(tt.Close)

	wantRect := []Rect{{X: 0, Y: 0, W: 24, H: 600}}
	if got := tt.GestureExclusion(); !slices.Equal(got, wantRect) {
		t.Fatalf("initial exclusion = %v, want %v", got, wantRect)
	}

	// Opening a modal dialog blocks both the drag and its gesture exclusion,
	// even if the finger lands on the backdrop and dismisses the dialog.
	dialogOpen.Set(true)
	tt.Frame()
	if got := tt.GestureExclusion(); len(got) != 0 {
		t.Fatalf("exclusion while modal open = %v, want empty", got)
	}
	tt.FingerDown(Point{10, 300})
	tt.FingerMove(Point{120, 300})
	tt.FingerUp(Point{120, 300})
	if len(heard) != 0 {
		t.Fatalf("modal dialog did not block window drag: %v", heard)
	}

	// Once dismissed, exclusion is restored and a subsequent drag works.
	tt.Frame()
	if got := tt.GestureExclusion(); !slices.Equal(got, wantRect) {
		t.Fatalf("restored exclusion = %v, want %v", got, wantRect)
	}
	tt.FingerDown(Point{10, 300})
	tt.FingerMove(Point{120, 300})
	tt.FingerUp(Point{120, 300})
	if len(heard) == 0 {
		t.Fatalf("drag after dialog dismissed did not fire")
	}

	// Toggling the signal read by Exclude updates exclusion reactively.
	enabled.Set(false)
	tt.Frame()
	if got := tt.GestureExclusion(); len(got) != 0 {
		t.Fatalf("exclusion after disable = %v, want empty", got)
	}
}

func TestWindowDragMouseAndButtonCancel(t *testing.T) {
	clicks := 0
	var heard []PointerEventKind
	tt := NewTester(func() {
		c := Current()
		Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			Button("Tap").OnClick(func() { clicks++ }).Style(style.Width(120), style.Height(40))
		})
		c.OnDrag(DragGesture{
			Axis:   style.Horizontal,
			Toward: +1,
			OnPointer: func(ev PointerEvent) {
				heard = append(heard, ev.Kind)
			},
		})
	}, 400, 600)
	t.Cleanup(tt.Close)

	// Mouse drag on empty area works.
	tt.PressButton(Point{200, 300}, 0, 1)
	tt.MoveTo(Point{280, 300})
	tt.ReleaseButton(Point{280, 300}, 0)
	want := []PointerEventKind{PointerPress, PointerMove, PointerRelease}
	if !slices.Equal(heard, want) {
		t.Fatalf("mouse drag on empty area: heard=%v, want %v", heard, want)
	}

	// Mouse drag starting on a button cancels the button click.
	heard = nil
	tt.PressButton(Point{20, 20}, 0, 1)
	tt.MoveTo(Point{120, 20})
	tt.ReleaseButton(Point{120, 20}, 0)
	if clicks != 0 || !slices.Equal(heard, want) {
		t.Fatalf("mouse drag on button: clicks=%d heard=%v", clicks, heard)
	}
}

func TestWindowDragRouterEdgeSwipePriority(t *testing.T) {
	old := overscrollKind
	overscrollKind = overscrollBounce
	t.Cleanup(func() { overscrollKind = old })

	r := NewRouter("/")
	r.Push("/detail")
	var winHeard []PointerEventKind
	tt := NewTester(func() {
		c := Current()
		r.View(func(rt *Route) {
			switch {
			case rt.Match("/detail"):
				Box().Style(style.Width(style.Fill), style.Height(style.Fill))
			default:
				Box().Style(style.Width(style.Fill), style.Height(style.Fill))
			}
		}).Style(style.Width(style.Fill), style.Height(style.Fill))
		c.OnDrag(DragGesture{
			Axis:   style.Horizontal,
			Toward: +1,
			Start:  func(p Point) bool { return p.X <= 24 },
			OnPointer: func(ev PointerEvent) {
				winHeard = append(winHeard, ev.Kind)
			},
		})
	}, 400, 600)
	t.Cleanup(tt.Close)

	// On iOS, edge swipe back on a pushed route takes precedence over OnDrag.
	tt.FingerDown(Point{10, 300})
	tt.FingerMove(Point{120, 300})
	tt.FingerMove(Point{260, 300})
	tt.FingerUp(Point{260, 300})
	if r.Path() != "/" {
		t.Fatalf("router path = %q, want /", r.Path())
	}
	if len(winHeard) != 0 {
		t.Fatalf("window drag fired during router edge swipe: %v", winHeard)
	}
}

func TestWindowDragHiddenSubtree(t *testing.T) {
	hidden := NewSignal(false)
	var heard []PointerEventKind
	tt := NewTester(func() {
		Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Hidden(hidden).Children(func() {
			c := Current()
			c.OnDrag(DragGesture{
				Axis:   style.Horizontal,
				Toward: +1,
				Start:  func(p Point) bool { return p.X <= 24 },
				OnPointer: func(ev PointerEvent) {
					heard = append(heard, ev.Kind)
				},
				Exclude: func() []Rect {
					return []Rect{{X: 0, Y: 0, W: 24, H: c.Size().Get().Height}}
				},
			})
		})
	}, 400, 600)
	t.Cleanup(tt.Close)

	wantRect := []Rect{{X: 0, Y: 0, W: 24, H: 600}}
	if got := tt.GestureExclusion(); !slices.Equal(got, wantRect) {
		t.Fatalf("visible exclusion = %v, want %v", got, wantRect)
	}

	hidden.Set(true)
	tt.Frame()
	if got := tt.GestureExclusion(); len(got) != 0 {
		t.Fatalf("hidden exclusion = %v, want empty", got)
	}
	tt.FingerDown(Point{10, 300})
	tt.FingerMove(Point{120, 300})
	tt.FingerUp(Point{120, 300})
	if len(heard) != 0 {
		t.Fatalf("hidden subtree triggered window drag: %v", heard)
	}

	hidden.Set(false)
	tt.Frame()
	if got := tt.GestureExclusion(); !slices.Equal(got, wantRect) {
		t.Fatalf("re-shown exclusion = %v, want %v", got, wantRect)
	}
	tt.FingerDown(Point{10, 300})
	tt.FingerMove(Point{120, 300})
	tt.FingerUp(Point{120, 300})
	if len(heard) == 0 {
		t.Fatal("re-shown subtree did not receive window drag")
	}
}

func TestWindowDragDisabledAncestorAndMouseButtons(t *testing.T) {
	sliderVal := NewSignal(0.5)
	var heard []PointerEventKind
	tt := NewTester(func() {
		c := Current()
		Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			// Slider disabled via ancestor container (y: 0..80).
			Box().Disabled(true).Style(style.Width(style.Fill), style.Height(80)).Children(func() {
				SliderBase(sliderVal, 0, 1).Style(style.Width(300), style.Height(40))
			})
			// Clickable child inside a Draggable parent (y: 80..160).
			Box().Drag("item").Style(style.Width(style.Fill), style.Height(80)).Children(func() {
				Button("Card").OnClick(func() {}).Style(style.Width(200), style.Height(60))
			})
			// Open area below (y: 160..600).
			Box().Style(style.Width(style.Fill), style.Grow(1))
		})
		c.OnDrag(DragGesture{
			Axis:   style.Horizontal,
			Toward: +1,
			OnPointer: func(ev PointerEvent) {
				heard = append(heard, ev.Kind)
			},
		})
	}, 400, 600)
	t.Cleanup(tt.Close)

	// 1. Touch drag over an ancestor-disabled Slider still triggers window drag.
	tt.FingerDown(Point{40, 20})
	tt.FingerMove(Point{160, 20})
	tt.FingerUp(Point{160, 20})
	if len(heard) == 0 {
		t.Fatal("ancestor-disabled Slider blocked window drag")
	}

	// 2. Mouse drag starting on a button inside a Draggable parent yields to Draggable.
	heard = nil
	tt.PressButton(Point{40, 100}, 0, 1)
	tt.MoveTo(Point{140, 100})
	tt.ReleaseButton(Point{140, 100}, 0)
	if len(heard) != 0 {
		t.Fatalf("window drag stole mouse drag from Draggable ancestor: %v", heard)
	}

	// 3. Secondary mouse button release does not terminate an active primary mouse drag.
	heard = nil
	tt.PressButton(Point{100, 300}, 0, 1)
	tt.MoveTo(Point{160, 300})
	tt.ReleaseButton(Point{160, 300}, 1)
	tt.MoveTo(Point{220, 300})
	tt.ReleaseButton(Point{220, 300}, 0)
	want := []PointerEventKind{PointerPress, PointerMove, PointerMove, PointerRelease}
	if !slices.Equal(heard, want) {
		t.Fatalf("mouse drag with secondary release = %v, want %v", heard, want)
	}
}
