package mobile

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestDrawerSwipeOpenAnywhere(t *testing.T) {
	open := ui.NewSignal(false)
	tt := ui.NewTester(func() {
		ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill))
		Drawer(open, DrawerOptions{Width: 240, SwipeOpen: true}, func() {
			ui.Box().Style(style.Width(style.Fill), style.Grow(1)).Label("menu")
		})
	}, 400, 600)
	t.Cleanup(tt.Close)

	// No gesture exclusion when only SwipeOpen (not EdgeSwipe) is enabled.
	if got := tt.GestureExclusion(); len(got) != 0 {
		t.Fatalf("SwipeOpen-only exclusion = %v, want empty", got)
	}

	// Pulling partway from the middle tracks the finger live.
	tt.FingerDown(ui.Point{X: 140, Y: 300})
	tt.FingerMove(ui.Point{X: 220, Y: 300})
	tt.Frame()
	r, ok := tt.Find("menu")
	if !ok {
		t.Fatal("drawer did not mount while pulling open")
	}
	// Pulled +80 DIPs from -240 -> around -160.
	if r.X < -180 || r.X > -140 {
		t.Fatalf("drawer live X while pulling = %v, want near -160", r.X)
	}
	if open.Peek() {
		t.Fatal("open signal flipped before release")
	}

	// Hold briefly so velocity settles, then release below half: snaps closed
	// and unmounts cleanly without leaking timers.
	tt.Advance(150 * time.Millisecond)
	tt.FingerUp(ui.Point{X: 220, Y: 300})
	advance(tt, time.Second)
	if open.Peek() {
		t.Fatal("drawer opened after slow short pull")
	}
	if _, ok := tt.Find("menu"); ok {
		t.Fatal("drawer stayed mounted after snapping back closed")
	}
	if n := tt.Timers(); n != 0 {
		t.Fatalf("drawer left %d timers after cancel", n)
	}

	// A quick short fling opens the drawer via throw momentum.
	tt.FingerDown(ui.Point{X: 140, Y: 300})
	tt.Advance(16 * time.Millisecond)
	tt.FingerMove(ui.Point{X: 210, Y: 300})
	tt.Advance(16 * time.Millisecond)
	tt.FingerUp(ui.Point{X: 210, Y: 300})
	advance(tt, time.Second)
	if !open.Peek() {
		t.Fatal("drawer did not open after quick short fling")
	}
	open.Set(false)
	advance(tt, time.Second)

	// Pulling slowly past half opens the drawer and settles at X = 0.
	tt.FingerDown(ui.Point{X: 120, Y: 300})
	tt.Advance(16 * time.Millisecond)
	tt.FingerMove(ui.Point{X: 280, Y: 300})
	tt.Advance(150 * time.Millisecond)
	tt.FingerUp(ui.Point{X: 280, Y: 300})
	advance(tt, time.Second)
	if !open.Peek() {
		t.Fatal("drawer did not open after pulling past half")
	}
	if r, ok := tt.Find("menu"); !ok || abs(r.X) > 0.5 {
		t.Fatalf("opened drawer at %v (ok=%v), want X=0", r, ok)
	}

	// Dragging closed still works after swipe-open.
	swipe(tt, ui.Point{X: 200, Y: 300}, ui.Point{X: 40, Y: 300})
	advance(tt, time.Second)
	if open.Peek() {
		t.Fatal("drawer did not close when dragged away")
	}
}

func TestDrawerEdgeSwipeAndExclusion(t *testing.T) {
	open := ui.NewSignal(false)
	disabled := ui.NewSignal(false)
	tt := ui.NewTester(func() {
		ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill))
		Drawer(open, DrawerOptions{
			Width:         240,
			EdgeSwipe:     true,
			EdgeWidth:     28,
			SwipeDisabled: disabled.Get,
		}, func() {
			ui.Box().Style(style.Width(style.Fill), style.Grow(1)).Label("menu")
		})
	}, 400, 600)
	t.Cleanup(tt.Close)

	want := []ui.Rect{{X: 0, Y: 0, W: 28, H: 600}}
	if got := tt.GestureExclusion(); !slices.Equal(got, want) {
		t.Fatalf("initial exclusion = %v, want %v", got, want)
	}

	// Dragging from outside the edge strip does not open the drawer.
	swipe(tt, ui.Point{X: 80, Y: 300}, ui.Point{X: 280, Y: 300})
	if open.Peek() {
		t.Fatal("edge-only drawer opened from middle of screen")
	}

	// SwipeDisabled suspends both gesture and exclusion.
	disabled.Set(true)
	tt.Frame()
	if got := tt.GestureExclusion(); len(got) != 0 {
		t.Fatalf("exclusion while disabled = %v, want empty", got)
	}
	swipe(tt, ui.Point{X: 10, Y: 300}, ui.Point{X: 220, Y: 300})
	if open.Peek() {
		t.Fatal("drawer opened while SwipeDisabled")
	}

	// Re-enabling restores exclusion and allows edge pull to open.
	disabled.Set(false)
	tt.Frame()
	if got := tt.GestureExclusion(); !slices.Equal(got, want) {
		t.Fatalf("restored exclusion = %v, want %v", got, want)
	}
	swipe(tt, ui.Point{X: 10, Y: 300}, ui.Point{X: 220, Y: 300})
	advance(tt, time.Second)
	if !open.Peek() {
		t.Fatal("drawer did not open from edge swipe")
	}
	// While open, exclusion clears so Android system back works.
	if got := tt.GestureExclusion(); len(got) != 0 {
		t.Fatalf("exclusion while open = %v, want empty", got)
	}
}

func TestDrawerSwipeOpenBothSidesAndRTL(t *testing.T) {
	leftOpen := ui.NewSignal(false)
	rightOpen := ui.NewSignal(false)
	tt := ui.NewTester(func() {
		ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill))
		Drawer(leftOpen, DrawerOptions{Width: 200, SwipeOpen: true}, func() {
			ui.Box().Style(style.Width(style.Fill), style.Grow(1)).Label("left-menu")
		})
		Drawer(rightOpen, DrawerOptions{Width: 200, End: true, SwipeOpen: true}, func() {
			ui.Box().Style(style.Width(style.Fill), style.Grow(1)).Label("right-menu")
		})
	}, 400, 600)
	t.Cleanup(tt.Close)

	// Rightward swipe opens only the leading (left) drawer.
	swipe(tt, ui.Point{X: 100, Y: 300}, ui.Point{X: 260, Y: 300})
	advance(tt, time.Second)
	if !leftOpen.Peek() || rightOpen.Peek() {
		t.Fatalf("after rightward swipe: left=%v right=%v", leftOpen.Peek(), rightOpen.Peek())
	}
	leftOpen.Set(false)
	advance(tt, time.Second)

	// Leftward swipe opens only the trailing (right) drawer.
	swipe(tt, ui.Point{X: 300, Y: 300}, ui.Point{X: 140, Y: 300})
	advance(tt, time.Second)
	if leftOpen.Peek() || !rightOpen.Peek() {
		t.Fatalf("after leftward swipe: left=%v right=%v", leftOpen.Peek(), rightOpen.Peek())
	}
	rightOpen.Set(false)
	advance(tt, time.Second)

	// Switching to RTL flips which drawer opens on each direction.
	tt.SetDirection(ui.RightToLeft)
	swipe(tt, ui.Point{X: 300, Y: 300}, ui.Point{X: 140, Y: 300})
	advance(tt, time.Second)
	if !leftOpen.Peek() || rightOpen.Peek() {
		t.Fatalf("RTL leftward swipe: start=%v end=%v", leftOpen.Peek(), rightOpen.Peek())
	}
}

func TestDrawerSwipeOpenRespectsVerticalAndHorizontalScroll(t *testing.T) {
	open := ui.NewSignal(false)
	vScroll := ui.NewScrollState()
	hScroll := ui.NewScrollState()
	tt := ui.NewTester(func() {
		ui.ScrollView().TrackScroll(vScroll).Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			ui.Row().TrackScroll(hScroll).Style(style.Width(style.Fill), style.Height(100), style.Overflow(style.ScrollX), style.NoShrink(true)).Children(func() {
				ui.Box().Style(style.Width(800), style.Height(100), style.NoShrink(true))
			})
			ui.Box().Style(style.Width(style.Fill), style.Height(1200), style.NoShrink(true))
		})
		Drawer(open, DrawerOptions{Width: 240, SwipeOpen: true}, func() {
			ui.Box().Style(style.Width(style.Fill), style.Grow(1)).Label("menu")
		})
	}, 400, 600)
	t.Cleanup(tt.Close)

	// Vertical scroll does not open the drawer.
	swipe(tt, ui.Point{X: 200, Y: 400}, ui.Point{X: 205, Y: 200})
	if open.Peek() || vScroll.Y() <= 0 {
		t.Fatalf("vertical scroll: open=%v vScroll=%g", open.Peek(), vScroll.Y())
	}

	// Horizontal scroll away from start scrolls horizontally instead of opening drawer.
	vScroll.ScrollTo(0, 0)
	hScroll.ScrollTo(200, 0)
	tt.Frame()
	swipe(tt, ui.Point{X: 100, Y: 50}, ui.Point{X: 260, Y: 50})
	if open.Peek() || hScroll.X() >= 200 {
		t.Fatalf("mid horizontal scroll: open=%v hScroll=%g", open.Peek(), hScroll.X())
	}

	// Once scrolled to 0, rightward swipe opens the drawer.
	hScroll.ScrollTo(0, 0)
	tt.Frame()
	swipe(tt, ui.Point{X: 100, Y: 50}, ui.Point{X: 260, Y: 50})
	advance(tt, time.Second)
	if !open.Peek() {
		t.Fatal("expected drawer to open once horizontal scroll is at start")
	}
}

func TestDrawerSwipeOpenCancelAndMouse(t *testing.T) {
	open := ui.NewSignal(false)
	tt := ui.NewTester(func() {
		ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill))
		Drawer(open, DrawerOptions{Width: 240, SwipeOpen: true}, func() {
			ui.Box().Style(style.Width(style.Fill), style.Grow(1)).Label("menu")
		})
	}, 400, 600)
	t.Cleanup(tt.Close)

	// Canceling a pull past half must not open the drawer.
	tt.FingerDown(ui.Point{X: 50, Y: 300})
	tt.FingerMove(ui.Point{X: 250, Y: 300})
	tt.Frame()
	tt.FingerCancel()
	advance(tt, time.Second)
	if open.Peek() {
		t.Fatal("canceled pull opened the drawer")
	}
	if _, ok := tt.Find("menu"); ok {
		t.Fatal("drawer stayed mounted after cancel")
	}

	// Primary mouse drag also pulls the drawer open.
	tt.PressButton(ui.Point{X: 50, Y: 300}, 0, 1)
	for i := 1; i <= 8; i++ {
		tt.MoveTo(ui.Point{X: 50 + float32(i)*25, Y: 300})
		tt.Advance(16 * time.Millisecond)
	}
	tt.ReleaseButton(ui.Point{X: 250, Y: 300}, 0)
	advance(tt, time.Second)
	if !open.Peek() {
		t.Fatal("mouse drag did not open the drawer")
	}
}

func TestDrawerSwipeOpenOverMaterialInkListRow(t *testing.T) {
	SetLook(Material)
	t.Cleanup(func() { SetLook(Automatic) })

	for _, inScroll := range []bool{true, false} {
		name := "flat"
		if inScroll {
			name = "in-scroll"
		}
		t.Run(name, func(t *testing.T) {
			open := ui.NewSignal(false)
			clicks := 0
			tt := ui.NewTester(func() {
				rows := func() {
					ui.Column().Style(style.Width(style.Fill)).Children(func() {
						ListRow(RowOptions{Title: "Item 1"}).OnClick(func() { clicks++ })
						ListRow(RowOptions{Title: "Item 2"}).OnClick(func() { clicks++ })
					})
				}
				if inScroll {
					ui.ScrollView().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(rows)
				} else {
					ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(rows)
				}
				Drawer(open, DrawerOptions{Width: 240, SwipeOpen: true, EdgeSwipe: true}, func() {
					ui.Box().Style(style.Width(style.Fill), style.Grow(1)).Label("menu")
				})
			}, 400, 600)
			t.Cleanup(tt.Close)

			swipe(tt, ui.Point{X: 12, Y: 24}, ui.Point{X: 220, Y: 24})
			advance(tt, time.Second)
			if !open.Peek() {
				t.Fatalf("Material Ink ListRow (%s) blocked drawer swipe-open", name)
			}
			if clicks != 0 {
				t.Fatalf("Material Ink ListRow (%s) fired %d clicks during drawer swipe", name, clicks)
			}
		})
	}
}
