package mobile

import (
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// PushDrawer starts with the sidebar unmounted and no timers; opening slides
// both sidebar and main content together on the same plane; tapping the pushed
// main content or pressing Escape closes it; closing unmounts the sidebar once
// settled and leaves no timers.
func TestPushDrawerBasic(t *testing.T) {
	open := ui.NewSignal(false)
	menuClicks, mainClicks := 0, 0
	tt := ui.NewTester(func() {
		PushDrawer(open, DrawerOptions{Width: 200}, func() {
			ui.Box().Style(style.Width(style.Fill), style.Grow(1)).Label("menu").OnClick(func() { menuClicks++ })
		}, func() {
			ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Label("main").OnClick(func() { mainClicks++ })
		})
	}, 400, 600)
	defer tt.Close()

	if n := tt.Timers(); n != 0 {
		t.Fatalf("closed push drawer set %d timers", n)
	}
	if _, ok := tt.Find("menu"); ok {
		t.Fatal("closed push drawer mounted its sidebar")
	}
	if r, ok := tt.Find("main"); !ok || r.X != 0 || r.W != 400 {
		t.Fatalf("closed main = %v (ok=%v), want X=0 W=400", r, ok)
	}

	// Tapping main while closed reaches main.
	tt.FingerDown(ui.Point{X: 200, Y: 300})
	tt.FingerUp(ui.Point{X: 200, Y: 300})
	if mainClicks != 1 {
		t.Fatalf("tap main while closed: mainClicks=%d, want 1", mainClicks)
	}

	// Opening animates both sidebar and main in lockstep on the same plane.
	open.Set(true)
	tt.Frame()
	between := 0
	for range 40 {
		menu, okM := tt.Find("menu")
		main, okP := tt.Find("main")
		if !okM || !okP {
			t.Fatalf("during open: menu=%v main=%v", okM, okP)
		}
		if diff := abs((menu.X + menu.W) - main.X); diff > 0.5 {
			t.Fatalf("sidebar right (%v) != main left (%v)", menu.X+menu.W, main.X)
		}
		if main.X > 1 && main.X < 199 {
			between++
		}
		tt.Advance(16 * time.Millisecond)
	}
	if between < 3 {
		t.Errorf("opening showed only %d intermediate frames", between)
	}
	advance(tt, time.Second)

	menu, _ := tt.Find("menu")
	main, _ := tt.Find("main")
	if abs(menu.X) > 0.5 || abs(menu.W-200) > 0.5 {
		t.Errorf("open menu = %v, want X=0 W=200", menu)
	}
	if abs(main.X-200) > 0.5 || abs(main.W-400) > 0.5 {
		t.Errorf("open main = %v, want X=200 W=400", main)
	}

	// Tapping inside the sidebar clicks the sidebar and keeps it open.
	tt.FingerDown(ui.Point{X: 100, Y: 300})
	tt.FingerUp(ui.Point{X: 100, Y: 300})
	if menuClicks != 1 || !open.Peek() {
		t.Fatalf("tap sidebar: menuClicks=%d open=%v", menuClicks, open.Peek())
	}

	// Tapping the pushed main closes the drawer without clicking main's button.
	tt.FingerDown(ui.Point{X: 300, Y: 300})
	tt.FingerUp(ui.Point{X: 300, Y: 300})
	if open.Peek() || mainClicks != 1 {
		t.Fatalf("tap pushed main: open=%v mainClicks=%d", open.Peek(), mainClicks)
	}
	advance(tt, time.Second)
	if _, ok := tt.Find("menu"); ok {
		t.Error("closed after tap: sidebar stayed mounted")
	}
	if r, _ := tt.Find("main"); abs(r.X) > 0.5 {
		t.Errorf("closed after tap: main X=%v, want 0", r.X)
	}
	if n := tt.Timers(); n != 0 {
		t.Errorf("settled closed push drawer left %d timers", n)
	}

	// Escape closes an open PushDrawer.
	open.Set(true)
	advance(tt, time.Second)
	tt.Key(0, ui.KeyEscape)
	if open.Peek() {
		t.Error("Escape left PushDrawer open")
	}
	advance(tt, time.Second)
	if _, ok := tt.Find("menu"); ok {
		t.Error("closed after Escape: sidebar stayed mounted")
	}
}

// WidthFraction sizes the drawer as a fraction of its container (e.g. 0.5 for
// half screen) and tracks container resizes live; a fixed Width larger than
// the container clamps to the container width.
func TestPushDrawerWidthFractionAndResize(t *testing.T) {
	open := ui.NewSignal(true)
	tt := ui.NewTester(func() {
		PushDrawer(open, DrawerOptions{WidthFraction: 0.5}, func() {
			ui.Box().Style(style.Width(style.Fill), style.Grow(1)).Label("menu")
		}, func() {
			ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Label("main")
		})
	}, 400, 800)
	defer tt.Close()
	advance(tt, time.Second)

	check := func(winW, wantW float32) {
		t.Helper()
		menu, okM := tt.Find("menu")
		main, okP := tt.Find("main")
		if !okM || !okP {
			t.Fatalf("winW=%v: missing menu=%v main=%v", winW, okM, okP)
		}
		if abs(menu.W-wantW) > 0.5 || abs(menu.X) > 0.5 {
			t.Errorf("winW=%v: menu = %v, want X=0 W=%v", winW, menu, wantW)
		}
		if abs(main.X-wantW) > 0.5 || abs(main.W-winW) > 0.5 {
			t.Errorf("winW=%v: main = %v, want X=%v W=%v", winW, main, wantW, winW)
		}
	}
	check(400, 200)

	tt.Resize(800, 600)
	tt.Frame()
	advance(tt, 100*time.Millisecond)
	check(800, 400)

	tt.Resize(320, 600)
	tt.Frame()
	advance(tt, 100*time.Millisecond)
	check(320, 160)

	// Fixed Width clamps to narrow containers.
	openFixed := ui.NewSignal(true)
	ttFixed := ui.NewTester(func() {
		PushDrawer(openFixed, DrawerOptions{Width: 300}, func() {
			ui.Box().Style(style.Width(style.Fill), style.Grow(1)).Label("menu")
		}, func() {
			ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Label("main")
		})
	}, 240, 600)
	defer ttFixed.Close()
	advance(ttFixed, time.Second)
	if menu, _ := ttFixed.Find("menu"); abs(menu.W-240) > 0.5 || abs(menu.X) > 0.5 {
		t.Errorf("clamped fixed width: menu = %v, want X=0 W=240", menu)
	}
	if main, _ := ttFixed.Find("main"); abs(main.X-240) > 0.5 {
		t.Errorf("clamped fixed width: main X = %v, want 240", main.X)
	}
}

// Overlay Drawer also supports WidthFraction and Background.
func TestDrawerWidthFractionAndBackground(t *testing.T) {
	open := ui.NewSignal(true)
	blue := style.RGB(30, 80, 200)
	tt := ui.NewTester(func() {
		ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill))
		Drawer(open, DrawerOptions{WidthFraction: 0.5, Background: blue}, func() {
			ui.Box().Style(style.Width(style.Fill), style.Grow(1)).Label("menu")
		})
	}, 400, 600)
	defer tt.Close()
	advance(tt, time.Second)

	if menu, ok := tt.Find("menu"); !ok || abs(menu.W-200) > 0.5 {
		t.Fatalf("overlay drawer 0.5 of 400: menu = %v (ok=%v), want W=200", menu, ok)
	}
	px := tt.Image().RGBAAt(100, 300)
	if px.R != 30 || px.G != 80 || px.B != 200 {
		t.Errorf("overlay drawer custom background: got %v, want rgb(30,80,200)", px)
	}
}

// Dragging follows the finger 1:1 to open and close, clamps at closed (never
// shifting main off-screen past 0), handles fast flicks without overshooting
// past 0, and supports tapping main after dragging open.
func TestPushDrawerDragAndFling(t *testing.T) {
	open := ui.NewSignal(false)
	tt := ui.NewTester(func() {
		PushDrawer(open, DrawerOptions{WidthFraction: 0.5}, func() {
			ui.Box().Style(style.Width(style.Fill), style.Grow(1)).Label("menu")
		}, func() {
			ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Label("main")
		})
	}, 400, 600)
	defer tt.Close()
	tt.Frame()

	// Dragging left while already closed clamps at 0.
	tt.FingerDown(ui.Point{X: 200, Y: 300})
	for i := 1; i <= 5; i++ {
		tt.FingerMove(ui.Point{X: 200 - float32(i)*20, Y: 300})
		tt.Advance(16 * time.Millisecond)
		if main, _ := tt.Find("main"); main.X < -0.5 {
			t.Fatalf("dragged left while closed: main X=%v, want >= 0", main.X)
		}
	}
	tt.FingerUp(ui.Point{X: 100, Y: 300})
	advance(tt, time.Second)
	if open.Peek() {
		t.Fatal("dragging left while closed opened drawer")
	}

	// Dragging right past half (140 of 200) tracks the finger and settles open.
	tt.FingerDown(ui.Point{X: 20, Y: 300})
	tt.FingerMove(ui.Point{X: 40, Y: 300}) // past slop
	tt.Advance(16 * time.Millisecond)
	tt.FingerMove(ui.Point{X: 120, Y: 300})
	tt.Advance(16 * time.Millisecond)
	midMain, _ := tt.Find("main")
	midMenu, okM := tt.Find("menu")
	if !okM || midMain.X < 40 || midMain.X > 160 {
		t.Fatalf("mid-drag open: menu ok=%v main=%v", okM, midMain)
	}
	if abs((midMenu.X+midMenu.W)-midMain.X) > 0.5 {
		t.Fatalf("mid-drag seam: menu right=%v main left=%v", midMenu.X+midMenu.W, midMain.X)
	}
	tt.FingerMove(ui.Point{X: 180, Y: 300})
	advance(tt, 200*time.Millisecond)
	tt.FingerUp(ui.Point{X: 180, Y: 300})
	advance(tt, time.Second)
	if !open.Peek() {
		t.Fatal("dragged past half, stayed closed")
	}

	// Tapping pushed main after a drag-open still closes it.
	tt.FingerDown(ui.Point{X: 300, Y: 300})
	tt.FingerUp(ui.Point{X: 300, Y: 300})
	advance(tt, time.Second)
	if open.Peek() {
		t.Fatal("tap after drag-open failed to close")
	}

	// Partial drag from closed (< half, no fling) springs back closed and unmounts sidebar.
	swipe(tt, ui.Point{X: 20, Y: 300}, ui.Point{X: 80, Y: 300})
	if open.Peek() {
		t.Fatal("short slow drag opened drawer")
	}
	if _, ok := tt.Find("menu"); ok {
		t.Error("cancelled drag-to-open left sidebar mounted")
	}

	// Fast flick right from closed opens even over a short distance.
	tt.FingerDown(ui.Point{X: 20, Y: 300})
	for i := 1; i <= 4; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.FingerMove(ui.Point{X: 20 + float32(i)*18, Y: 300})
	}
	tt.Advance(16 * time.Millisecond)
	tt.FingerUp(ui.Point{X: 92, Y: 300})
	advance(tt, time.Second)
	if !open.Peek() {
		t.Fatal("fast flick right did not open drawer")
	}

	// Fast flick left from open closes cleanly and NEVER overshoots past 0.
	tt.FingerDown(ui.Point{X: 300, Y: 300})
	for i := 1; i <= 4; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.FingerMove(ui.Point{X: 300 - float32(i)*35, Y: 300})
	}
	tt.Advance(16 * time.Millisecond)
	tt.FingerUp(ui.Point{X: 160, Y: 300})
	for range 60 {
		if main, _ := tt.Find("main"); main.X < -0.5 {
			t.Fatalf("fast flick closed overshot past 0: main.X=%v", main.X)
		}
		tt.Advance(16 * time.Millisecond)
	}
	if open.Peek() {
		t.Fatal("fast flick left did not close drawer")
	}
}

// End and RightToLeft place the drawer on the physical right edge and push
// main content leftward; changing direction while open flips it to the new side.
func TestPushDrawerEndAndDirection(t *testing.T) {
	t.Run("End puts drawer on right", func(t *testing.T) {
		open := ui.NewSignal(true)
		tt := ui.NewTester(func() {
			PushDrawer(open, DrawerOptions{Width: 160, End: true}, func() {
				ui.Box().Style(style.Width(style.Fill), style.Grow(1)).Label("menu")
			}, func() {
				ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Label("main")
			})
		}, 400, 600)
		defer tt.Close()
		advance(tt, time.Second)

		menu, _ := tt.Find("menu")
		main, _ := tt.Find("main")
		if abs(menu.X-240) > 0.5 || abs(menu.W-160) > 0.5 {
			t.Errorf("End open menu = %v, want X=240 W=160", menu)
		}
		if abs(main.X-(-160)) > 0.5 {
			t.Errorf("End open main = %v, want X=-160", main)
		}

		// Dragging right closes an End drawer.
		swipe(tt, ui.Point{X: 250, Y: 300}, ui.Point{X: 380, Y: 300})
		if open.Peek() {
			t.Error("dragging End drawer right left it open")
		}
	})

	t.Run("Follows direction changes", func(t *testing.T) {
		open := ui.NewSignal(false)
		tt := ui.NewTester(func() {
			PushDrawer(open, DrawerOptions{Width: 200}, func() {
				ui.Box().Style(style.Width(style.Fill), style.Grow(1)).Label("menu")
			}, func() {
				ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Label("main")
			})
		}, 400, 600)
		defer tt.Close()

		tt.SetDirection(ui.RightToLeft)
		open.Set(true)
		advance(tt, time.Second)
		if menu, _ := tt.Find("menu"); abs(menu.X-200) > 0.5 {
			t.Errorf("RTL open: menu X=%v, want 200", menu.X)
		}
		if main, _ := tt.Find("main"); abs(main.X-(-200)) > 0.5 {
			t.Errorf("RTL open: main X=%v, want -200", main.X)
		}

		tt.SetDirection(ui.LeftToRight)
		advance(tt, time.Second)
		if menu, _ := tt.Find("menu"); abs(menu.X) > 0.5 {
			t.Errorf("turned LTR while open: menu X=%v, want 0", menu.X)
		}
		if main, _ := tt.Find("main"); abs(main.X-200) > 0.5 {
			t.Errorf("turned LTR while open: main X=%v, want 200", main.X)
		}
	})
}

// Pulling a PushDrawer past open shows its background color at the outer edge
// rather than a gap, and springs back on release.
func TestPushDrawerPulledPastShowsNoGap(t *testing.T) {
	red := style.RGB(255, 0, 0)
	sidebarBg := style.RGB(40, 50, 60)
	open := ui.NewSignal(true)
	tt := ui.NewTester(func() {
		ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(red)).Children(func() {
			PushDrawer(open, DrawerOptions{Width: 200, Background: sidebarBg}, func() {}, func() {
				ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(style.RGB(240, 240, 240))).Label("main")
			})
		})
	}, 400, 600)
	defer tt.Close()
	advance(tt, time.Second)

	rest := tt.Image().RGBAAt(100, 300)
	tt.FingerDown(ui.Point{X: 100, Y: 300})
	for i := 1; i <= 10; i++ {
		tt.FingerMove(ui.Point{X: 100 + float32(i)*30, Y: 300})
		tt.Advance(16 * time.Millisecond)
	}
	if got := tt.Image().RGBAAt(3, 300); got != rest {
		t.Errorf("pulled past open: edge pixel = %v, want sidebar color %v", got, rest)
	}
	tt.FingerUp(ui.Point{X: 400, Y: 300})
	advance(tt, time.Second)
	if !open.Peek() {
		t.Error("released after pulling past open: drawer closed")
	}
	if main, ok := tt.Find("main"); !ok || abs(main.X-200) > 0.5 {
		t.Errorf("released after pulling past open: main = %v (ok=%v), want X=200", main, ok)
	}
}

// Mouse drags open and close a PushDrawer, and signal updates inside content
// do not remake the drawer.
func TestPushDrawerMouseAndUntracked(t *testing.T) {
	open := ui.NewSignal(false)
	count := ui.NewSignal(0)
	builds := 0
	tt := ui.NewTester(func() {
		PushDrawer(open, DrawerOptions{Width: 200}, func() {
			ui.Box().Style(style.Width(style.Fill), style.Grow(1)).Label("menu")
		}, func() {
			builds++
			_ = count.Get()
			ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Label("main")
		})
	}, 400, 600)
	defer tt.Close()
	tt.Frame()

	count.Set(1)
	tt.Frame()
	if builds != 1 {
		t.Errorf("signal read inside content rebuilt PushDrawer (%d builds)", builds)
	}

	// Mouse drags right to open.
	mouse(tt, ui.Point{X: 30, Y: 300}, ui.Point{X: 200, Y: 300})
	if !open.Peek() {
		t.Fatal("mouse drag right did not open PushDrawer")
	}
	// Mouse drags left to close.
	mouse(tt, ui.Point{X: 250, Y: 300}, ui.Point{X: 60, Y: 300})
	if open.Peek() {
		t.Fatal("mouse drag left did not close PushDrawer")
	}
}

// Programmatic close while a finger is dragging lets go cleanly, and reopening
// returns to the open position.
func TestPushDrawerClosedWhileDragged(t *testing.T) {
	open := ui.NewSignal(true)
	tt := ui.NewTester(func() {
		PushDrawer(open, DrawerOptions{Width: 200}, func() {
			ui.Box().Style(style.Width(style.Fill), style.Grow(1)).Label("menu")
		}, func() {
			ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Label("main")
		})
	}, 400, 600)
	defer tt.Close()
	advance(tt, time.Second)

	tt.FingerDown(ui.Point{X: 250, Y: 300})
	for i := 1; i <= 5; i++ {
		tt.FingerMove(ui.Point{X: 250 - float32(i)*15, Y: 300})
		tt.Advance(16 * time.Millisecond)
	}
	open.Set(false)
	advance(tt, time.Second)
	if _, ok := tt.Find("menu"); ok {
		t.Error("closed while dragged: sidebar stayed mounted")
	}
	tt.FingerUp(ui.Point{X: 175, Y: 300})

	open.Set(true)
	advance(tt, time.Second)
	if main, _ := tt.Find("main"); abs(main.X-200) > 0.5 {
		t.Errorf("reopened: main X=%v, want 200", main.X)
	}
}

// Catching a PushDrawer mid-animation continues smoothly from its current
// position without jumping.
func TestPushDrawerCatchMidAnimation(t *testing.T) {
	open := ui.NewSignal(true)
	tt := ui.NewTester(func() {
		PushDrawer(open, DrawerOptions{Width: 200}, func() {
			ui.Box().Style(style.Width(style.Fill), style.Grow(1)).Label("menu")
		}, func() {
			ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Label("main")
		})
	}, 400, 600)
	defer tt.Close()
	advance(tt, time.Second)

	// Start closing and advance until roughly halfway.
	open.Set(false)
	tt.Frame()
	var midX float32
	for range 20 {
		tt.Advance(16 * time.Millisecond)
		if r, _ := tt.Find("main"); r.X < 150 && r.X > 50 {
			midX = r.X
			break
		}
	}
	if midX == 0 {
		t.Fatal("drawer did not pass through mid-range while closing")
	}

	// Grab and drag right from mid-flight: position must continue from midX
	// without jumping back to 0 or 200.
	tt.FingerDown(ui.Point{X: 250, Y: 300})
	tt.FingerMove(ui.Point{X: 270, Y: 300}) // past slop
	tt.Advance(16 * time.Millisecond)
	caught, _ := tt.Find("main")
	if caught.X < midX-10 || caught.X > midX+40 {
		t.Fatalf("caught mid-flight at midX=%v, got main.X=%v", midX, caught.X)
	}
	tt.FingerMove(ui.Point{X: 330, Y: 300})
	advance(tt, 200*time.Millisecond)
	tt.FingerUp(ui.Point{X: 330, Y: 300})
	advance(tt, time.Second)
	if !open.Peek() {
		t.Error("caught mid-closing and dragged right, stayed closed")
	}
}

// A vertical ScrollView inside PushDrawer's content still scrolls vertically,
// while horizontal swipes open the drawer.
func TestPushDrawerWithVerticalScroll(t *testing.T) {
	open := ui.NewSignal(false)
	scroll := ui.NewScrollState()
	tt := ui.NewTester(func() {
		PushDrawer(open, DrawerOptions{Width: 200}, func() {
			ui.Box().Style(style.Width(style.Fill), style.Grow(1)).Label("menu")
		}, func() {
			ui.ScrollView().TrackScroll(scroll).Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
				ui.Box().Style(style.Width(style.Fill), style.Height(2000), style.NoShrink(true))
			})
		})
	}, 400, 600)
	defer tt.Close()
	tt.Frame()

	// Vertical swipe scrolls the list and keeps the drawer closed.
	swipe(tt, ui.Point{X: 200, Y: 400}, ui.Point{X: 200, Y: 150})
	if scroll.Y() <= 0 || open.Peek() {
		t.Fatalf("vertical swipe: scroll.Y=%v open=%v, want scrolled and closed", scroll.Y(), open.Peek())
	}

	// Horizontal swipe opens the drawer.
	swipe(tt, ui.Point{X: 40, Y: 300}, ui.Point{X: 220, Y: 300})
	if !open.Peek() {
		t.Fatal("horizontal swipe over vertical ScrollView did not open PushDrawer")
	}
}
