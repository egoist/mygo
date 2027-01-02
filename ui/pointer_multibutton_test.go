package ui

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/style"
)

// TestPointerMultiButtonCapture verifies that pressing or releasing another
// mouse button while an element press, scrollbar drag, value drag, or
// press-hold menu holds pointer capture does not overwrite or prematurely end
// the active capture.
func TestPointerMultiButtonCapture(t *testing.T) {
	t.Run("secondary press on sibling does not strand statePressed or steal capture", func(t *testing.T) {
		var aEvents, bEvents []PointerEventKind
		aClicks, bClicks := 0, 0
		var btnA, btnB Element
		tt := NewTester(func() {
			Row().Style(style.Padding(16), style.Gap(16)).Children(func() {
				btnA = Button("Alpha").OnClick(func() { aClicks++ }).OnPointer(func(ev PointerEvent) {
					aEvents = append(aEvents, ev.Kind)
				})
				btnB = Button("Beta").OnClick(func() { bClicks++ }).OnPointer(func(ev PointerEvent) {
					bEvents = append(bEvents, ev.Kind)
				})
			})
		}, 300, 120)
		defer tt.Close()

		aCenter := btnA.Bounds().Center()
		bCenter := btnB.Bounds().Center()

		for _, other := range []int{1, 2} {
			aEvents, bEvents = nil, nil
			aClicks, bClicks = 0, 0

			tt.PressButton(aCenter, 0, 1)
			tt.MoveTo(bCenter)
			tt.PressButton(bCenter, other, 1)
			tt.ReleaseButton(bCenter, other)
			// Release primary button back over Alpha: Alpha should still own
			// capture, clear statePressed, receive PointerRelease, and click.
			tt.ReleaseButton(aCenter, 0)

			if tt.e.n(btnA.id).state&statePressed != 0 {
				t.Errorf("other button %d: Alpha stuck in statePressed", other)
			}
			if tt.e.n(btnB.id).state&statePressed != 0 {
				t.Errorf("other button %d: Beta stuck in statePressed", other)
			}
			if tt.e.pressed != 0 {
				t.Errorf("other button %d: engine.pressed = %d, want 0", other, tt.e.pressed)
			}
			if aClicks != 1 || bClicks != 0 {
				t.Errorf("other button %d: clicks a=%d b=%d, want 1, 0", other, aClicks, bClicks)
			}
			if len(bEvents) != 0 {
				t.Errorf("other button %d: Beta received unexpected pointer events %v", other, bEvents)
			}
			if len(aEvents) == 0 || aEvents[0] != PointerPress || aEvents[len(aEvents)-1] != PointerRelease {
				t.Errorf("other button %d: Alpha events = %v, want PointerPress...PointerRelease", other, aEvents)
			}
		}
	})

	t.Run("secondary release on empty space does not abort primary press", func(t *testing.T) {
		clicks := 0
		var btn Element
		tt := NewTester(func() {
			Box().Style(style.Padding(16)).Children(func() {
				btn = Button("Send").OnClick(func() { clicks++ })
			})
		}, 300, 150)
		defer tt.Close()

		c := btn.Bounds().Center()
		empty := Point{260, 130}
		tt.PressButton(c, 0, 1)
		tt.PressButton(empty, 2, 1)
		tt.ReleaseButton(empty, 2)
		tt.ReleaseButton(c, 0)

		if clicks != 1 {
			t.Fatalf("clicks = %d, want 1 (stray middle release must not clear primary press)", clicks)
		}
		if tt.e.n(btn.id).state&statePressed != 0 || tt.e.pressed != 0 {
			t.Fatalf("pressed state leaked after primary release")
		}
	})

	t.Run("secondary press and release do not abort scrollbar drag", func(t *testing.T) {
		tt, sc := scrollerTester(ScrollbarStyle{}, nil)
		defer tt.Close()

		tt.MoveTo(Point{50, 50})
		g := tt.e.barGeometry(sc.node(), tt.e.absRect(sc.node()))
		x, y := g.v.X+g.v.W/2, g.v.Y+g.v.H/2
		tt.PressButton(Point{x, y}, 0, 1)
		if tt.e.barDrag.id == 0 {
			t.Fatal("scrollbar drag did not start")
		}
		tt.MoveTo(Point{x, y + 20})
		afterFirst := tt.e.ext[sc.node()].scroll.scrollY

		// Stray right-button press and release while still dragging thumb.
		tt.PressButton(Point{10, 10}, 1, 1)
		tt.ReleaseButton(Point{10, 10}, 1)
		if tt.e.barDrag.id == 0 {
			t.Fatal("secondary button press/release aborted active scrollbar drag")
		}

		tt.MoveTo(Point{x, y + 60})
		afterSecond := tt.e.ext[sc.node()].scroll.scrollY
		if afterSecond <= afterFirst {
			t.Fatalf("scrollbar stopped tracking after stray secondary release: scrollY %v -> %v", afterFirst, afterSecond)
		}
		tt.ReleaseButton(Point{x, y + 60}, 0)
		if tt.e.barDrag.id != 0 {
			t.Fatal("scrollbar drag did not end on primary release")
		}
	})

	t.Run("secondary press and release do not abort value drag", func(t *testing.T) {
		dropped := 0
		tt := NewTester(func() {
			Column().Style(style.Gap(20), style.Padding(20)).Children(func() {
				tcBox("Source", 100, 40).Drag("hello")
				tcBox("Target", 200, 100).OnDrop(func(string, Point) { dropped++ })
			})
		}, 400, 400)
		defer tt.Close()

		src, target := tcRect(tt, "Source"), tcRect(tt, "Target")
		// Test both pre-threshold and active-drag stray secondary clicks.
		tt.PressButton(Point{src.X + 10, src.Y + 10}, 0, 1)
		tt.PressButton(Point{src.X + 10, src.Y + 10}, 2, 1)
		tt.ReleaseButton(Point{src.X + 10, src.Y + 10}, 2)
		tt.MoveTo(Point{src.X + 30, src.Y + 30})
		if !valueDragging(tt) {
			t.Fatal("stray middle click before drag threshold canceled pending drag")
		}
		tt.MoveTo(Point{target.X + 20, target.Y + 20})
		tt.PressButton(Point{target.X + 20, target.Y + 20}, 2, 1)
		tt.ReleaseButton(Point{target.X + 20, target.Y + 20}, 2)
		if !valueDragging(tt) || dropped != 0 {
			t.Fatalf("stray middle click during drag ended drag early (dragging=%v dropped=%d)", valueDragging(tt), dropped)
		}
		tt.ReleaseButton(Point{target.X + 20, target.Y + 20}, 0)
		if valueDragging(tt) || dropped != 1 {
			t.Fatalf("primary release after stray middle click: dragging=%v dropped=%d, want false, 1", valueDragging(tt), dropped)
		}
	})

	t.Run("secondary release does not trigger press-hold menu prematurely", func(t *testing.T) {
		var chose []string
		tt := NewTester(func() {
			Column().Style(style.Padding(20), style.Align(style.Start)).Children(func() {
				PopoverMenuButton("File", func(m *Menu) {
					m.Item("New").OnClick(func() { chose = append(chose, "New") })
					m.Item("Open").OnClick(func() { chose = append(chose, "Open") })
				})
			})
		}, 400, 400)
		defer tt.Close()

		tt.PressButton(box(t, tt, "File").Center(), 0, 1)
		openBox := box(t, tt, "Open")
		tt.MoveTo(openBox.Center())
		tt.PressButton(openBox.Center(), 2, 1)
		tt.ReleaseButton(openBox.Center(), 2)
		if len(chose) != 0 {
			t.Fatalf("stray middle release chose %q prematurely", chose)
		}
		tt.ReleaseButton(openBox.Center(), 0)
		if !slices.Equal(chose, []string{"Open"}) {
			t.Fatalf("primary release chose %q, want [Open]", chose)
		}
	})

	t.Run("secondary press opening context menu cancels primary press cleanly", func(t *testing.T) {
		var aEvents []PointerEventKind
		aClicks := 0
		var btnA, menuBox Element
		tt := NewTester(func() {
			Row().Style(style.Padding(16), style.Gap(16)).Children(func() {
				btnA = Button("Alpha").OnClick(func() { aClicks++ }).OnPointer(func(ev PointerEvent) {
					aEvents = append(aEvents, ev.Kind)
				})
				menuBox = Box().Label("MenuTarget").Style(style.Width(80), style.Height(40)).PopoverMenu(func(m *Menu) {
					m.Item("Inspect")
				})
			})
		}, 300, 120)
		defer tt.Close()

		aCenter := btnA.Bounds().Center()
		mCenter := menuBox.Bounds().Center()
		tt.PressButton(aCenter, 0, 1)
		tt.PressButton(mCenter, 1, 1)
		if !tt.HasText("Inspect") {
			t.Fatal("context menu did not open on secondary press")
		}
		if tt.e.n(btnA.id).state&statePressed != 0 {
			t.Error("Alpha stayed in statePressed after context menu opened")
		}
		if len(aEvents) < 2 || aEvents[0] != PointerPress || aEvents[len(aEvents)-1] != PointerCancel {
			t.Errorf("Alpha events = %v, want PointerPress...PointerCancel", aEvents)
		}
		tt.ReleaseButton(aCenter, 0)
		if aClicks != 0 {
			t.Errorf("Alpha clicked %d times after context menu canceled its press, want 0", aClicks)
		}
	})

	t.Run("duplicate same-button press cancels previous target cleanly", func(t *testing.T) {
		var aEvents []PointerEventKind
		var btnA, btnB Element
		tt := NewTester(func() {
			Row().Style(style.Padding(16), style.Gap(16)).Children(func() {
				btnA = Button("Alpha").OnPointer(func(ev PointerEvent) {
					aEvents = append(aEvents, ev.Kind)
				})
				btnB = Button("Beta")
			})
		}, 300, 120)
		defer tt.Close()

		tt.PressButton(btnA.Bounds().Center(), 0, 1)
		tt.PressButton(btnB.Bounds().Center(), 0, 1)
		if tt.e.n(btnA.id).state&statePressed != 0 {
			t.Error("Alpha stayed in statePressed after a second primary press moved to Beta")
		}
		if len(aEvents) < 2 || aEvents[0] != PointerPress || aEvents[len(aEvents)-1] != PointerCancel {
			t.Errorf("Alpha events = %v, want PointerPress...PointerCancel", aEvents)
		}
		tt.ReleaseButton(btnB.Bounds().Center(), 0)
		if tt.e.n(btnB.id).state&statePressed != 0 || tt.e.pressed != 0 {
			t.Error("Beta stayed pressed after release")
		}
	})

	t.Run("long-press and AccessLongPress context menus do not arm stale menuRelease button", func(t *testing.T) {
		for _, mode := range []string{"touch", "access"} {
			t.Run(mode, func(t *testing.T) {
				chose := 0
				var menuBox Element
				tt := NewTester(func() {
					Box().Style(style.Padding(16)).Children(func() {
						menuBox = Box().Label("MenuTarget").Style(style.Width(100), style.Height(40)).PopoverMenu(func(m *Menu) {
							m.Item("Inspect").OnClick(func() { chose++ })
						})
					})
				}, 300, 200)
				defer tt.Close()

				// Prior secondary click elsewhere leaves menuReleaseButton == 1 if tracked globally.
				empty := Point{250, 180}
				tt.PressButton(empty, 1, 1)
				tt.ReleaseButton(empty, 1)

				mCenter := menuBox.Bounds().Center()
				if mode == "touch" {
					tt.FingerDown(mCenter)
					tt.Advance(longPressDelay + 50*time.Millisecond)
					tt.FingerUp(mCenter)
				} else {
					tt.send(platform.SurfaceEvent{
						Kind:   platform.AccessAction,
						ID:     uint64(menuBox.id),
						Action: platform.AccessLongPress,
					})
					tt.Frame()
				}
				if !tt.HasText("Inspect") {
					t.Fatalf("%s: context menu did not open", mode)
				}
				if tt.e.menuRelease != nil {
					t.Fatalf("%s: context menu opened outside pointerDown left menuRelease armed", mode)
				}
				item := box(t, tt, "Inspect").Center()
				tt.PressButton(item, 0, 1)
				tt.ReleaseButton(item, 0)
				if chose != 1 {
					t.Fatalf("%s: clicking menu item chose %d times, want 1", mode, chose)
				}
			})
		}
	})
}
