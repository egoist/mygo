package ui

import (
	"testing"

	"github.com/egoist/mygo/style"
)

func navTile(name string, w, h float32) Element {
	return Box().Style(style.Width(style.Length(w)), style.Height(style.Length(h)), style.NoShrink(true)).Focusable().Label(name)
}

func checkCleanGraph(t *testing.T, tt *Tester) {
	t.Helper()
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Errorf("owned writes: %v", w)
	}
	if s := tt.StaticEffects(); len(s) > 0 {
		t.Errorf("static effects: %v", s)
	}
}

func TestMoveFocusBeam(t *testing.T) {
	var c *Context
	tt := NewTester(func() {
		c = Current()
		Box().Children(func() {
			Column().Style(style.Gap(0)).Children(func() {
				Row().Style(style.Gap(0)).Children(func() {
					navTile("A", 40, 40)
					navTile("B", 40, 40)
					navTile("C", 40, 40)
				})
				navTile("Wide", 120, 40)
			})
			// Below the wide button, under the left tile only, so it is not
			// to the right of the last tile and not in the middle tile's beam.
			navTile("Side", 40, 40).Style(style.Position(style.Absolute), style.Left(0), style.Top(120))
		})
	}, 400, 200)
	defer checkCleanGraph(t, tt)

	if !c.MoveFocus(FocusDown) || !tt.Focused("A") {
		t.Fatal("with nothing focused, Down did not land on the first control")
	}
	tt.Frame()
	if c.MoveFocus(0) {
		t.Fatal("an unknown direction moved the focus")
	}
	if err := tt.Click("B"); err != nil {
		t.Fatal(err)
	}
	if tt.e.focusVisible {
		t.Fatal("a click showed the focus ring")
	}
	if !c.MoveFocus(FocusDown) {
		t.Fatal("Down from the middle tile was not taken")
	}
	tt.Frame()
	if !tt.Focused("Wide") {
		t.Fatal("Down left the beam for a control off to the side")
	}
	if !tt.e.focusVisible {
		t.Fatal("MoveFocus did not show the focus ring")
	}
	if err := tt.Click("B"); err != nil {
		t.Fatal(err)
	}
	if !c.MoveFocus(FocusRight) {
		t.Fatal("Right was not taken")
	}
	tt.Frame()
	if !tt.Focused("C") {
		t.Fatal("Right did not move to the next tile")
	}
	if c.MoveFocus(FocusRight) {
		t.Fatal("Right wrapped, or jumped to the control below")
	}
	if !tt.Focused("C") {
		t.Fatal("focus left the last tile")
	}
}

func TestMoveFocusTieBreaksByOrder(t *testing.T) {
	var c *Context
	tt := NewTester(func() {
		c = Current()
		Column().Style(style.Gap(0)).Children(func() {
			navTile("Wide", 120, 40)
			Row().Style(style.Gap(0)).Children(func() {
				navTile("Left", 40, 40)
				navTile("Mid", 40, 40)
				navTile("Right", 40, 40)
			})
		})
	}, 300, 120)
	defer checkCleanGraph(t, tt)

	if err := tt.Click("Wide"); err != nil {
		t.Fatal(err)
	}
	if !c.MoveFocus(FocusDown) || !tt.Focused("Left") {
		t.Fatal("tie in the beam did not pick the earlier control in focus order")
	}
}

func TestMoveFocusSkipsWhatCannotTakeIt(t *testing.T) {
	showExit := NewSignal(true)
	var c *Context
	tt := NewTester(func() {
		c = Current()
		Row().Style(style.Gap(0)).Children(func() {
			navTile("A", 40, 40)
			navTile("Off", 40, 40).Disabled(true)
			navTile("Ignored", 40, 40).IgnoreInput(true)
			navTile("Hidden", 40, 40).Hidden(true)
			navTile("Invisible", 40, 40).Style(style.Invisible(true))
			navTile("NoTab", 40, 40).TabStop(false)
			navTile("Collapsed", 40, 40).Style(style.Collapse(true))
			navTile("Clipped", 40, 40).Style(style.ClipInset(style.Inset{Top: 100, Percent: true}))
			Show(showExit.Get, func() {
				navTile("Leaving", 40, 40).Style(
					Animate(&Transition{Animation: Snappy, Opacity: true}),
					style.Exit(style.Opacity(0)),
				)
			})
			navTile("C", 40, 40)
		})
	}, 600, 80)
	defer checkCleanGraph(t, tt)

	// Start the exit transition so "Leaving" is flagged flagExiting while still in tree.
	showExit.Set(false)
	tt.Frame()
	if err := tt.Click("A"); err != nil {
		t.Fatal(err)
	}
	if !c.MoveFocus(FocusRight) {
		t.Fatal("Right was not taken")
	}
	tt.Frame()
	if !tt.Focused("C") {
		t.Fatal("Right stopped on a disabled, ignored, hidden, invisible, no-tab, collapsed, clipped or exiting control")
	}
}

func TestMoveFocusGroup(t *testing.T) {
	vol := NewSignal(0.5)
	query := NewSignal("ab")
	notes := NewSignal("line1\nline2")
	size := NewSignal("M")
	var btnA, slVol, inQuery, taNotes, selTrig, menuTrig Element
	var c *Context
	tt := NewTester(func() {
		c = Current()
		Column().Style(style.Gap(8)).Children(func() {
			Row().Style(style.Gap(8)).FocusGroup(Horizontal).Children(func() {
				btnA = Button("A")
				Button("B")
				Button("C")
			})
			Row().Style(style.Gap(8)).FocusGroup(Horizontal).Children(func() {
				slVol = Slider(vol, 0, 1).Style(style.Width(80)).Label("Volume")
				Button("Next")
			})
			Row().Style(style.Gap(8)).FocusGroup(Horizontal).Children(func() {
				inQuery = TextInput(query).Style(style.Width(80)).Label("Query")
				Button("Go")
			})
			Row().Style(style.Gap(8)).FocusGroup(Horizontal).Children(func() {
				sel := SelectBase(size)
				selTrig = sel.Trigger.Label("Size").Style(style.Padding(4))
				selTrig.Children(func() { Text(size) })
				sel.Popup(func(Element) {
					sel.Item("M").Label("M").Children(func() { Text("M") })
				})
				menuTrig = PopoverMenuButton("More", func(m *Menu) {
					m.Item("One")
				})
				Button("End")
			})
			Column().Style(style.Gap(4)).FocusGroup(Vertical).Children(func() {
				taNotes = TextArea(notes).Style(style.Width(100), style.Height(40)).Label("Notes")
				Button("Below")
			})
		})
	}, 400, 400)
	defer checkCleanGraph(t, tt)

	btnA.Focus()
	tt.Frame()
	if !tt.Focused("A") {
		t.Fatal("A did not take the focus")
	}
	for _, want := range []string{"B", "C", "A"} {
		if !c.MoveFocus(FocusRight) {
			t.Fatalf("Right toward %s was not taken", want)
		}
		tt.Frame()
		if !tt.Focused(want) {
			t.Fatalf("Right did not move to %s", want)
		}
	}
	if !c.MoveFocus(FocusDown) {
		t.Fatal("Down out of a horizontal group was not taken")
	}
	tt.Frame()
	if !tt.Focused("Volume") && !tt.Focused("Below") && !tt.Focused("Next") && !tt.Focused("Query") {
		t.Fatal("Down left the group for none of the controls under it")
	}

	was := vol.Peek()
	slVol.Focus()
	tt.Frame()
	if !tt.Focused("Volume") {
		t.Fatal("the slider did not take the focus")
	}
	if c.MoveFocus(FocusRight) || vol.Peek() != was || !tt.Focused("Volume") {
		t.Fatalf("Right on a slider in a group moved the focus or the value to %v", vol.Peek())
	}
	if !c.MoveFocus(FocusDown) {
		t.Fatal("Down on a slider in a horizontal group was not taken")
	}
	tt.Frame()
	if tt.Focused("Volume") || vol.Peek() != was {
		t.Fatal("Down stayed on the slider or changed its value")
	}

	inQuery.Focus()
	tt.Frame()
	if !tt.Focused("Query") {
		t.Fatal("the field did not take the focus")
	}
	if c.MoveFocus(FocusLeft) || query.Peek() != "ab" || !tt.Focused("Query") {
		t.Fatalf("Left in a group edited the field to %q or left it", query.Peek())
	}

	// Closed select and menu button in a group do not keep the group's arrows.
	selTrig.Focus()
	tt.Frame()
	if !c.MoveFocus(FocusRight) || !tt.Focused("More") {
		t.Fatal("Right on a closed select in a group did not step to the next control")
	}
	if !c.MoveFocus(FocusRight) || !tt.Focused("End") {
		t.Fatal("Right on a closed menu button in a group did not step to the next control")
	}
	_ = menuTrig

	// Multiline TextArea keeps vertical arrows inside a vertical group.
	taNotes.Focus()
	tt.Frame()
	if c.MoveFocus(FocusDown) || !tt.Focused("Notes") {
		t.Fatal("Down on a multiline TextArea in a vertical group moved the focus")
	}
}

func TestMoveFocusLeavesSliderAndTextOutsideGroup(t *testing.T) {
	vol := NewSignal(0.5)
	query := NewSignal("ab")
	var sl, in Element
	var c *Context
	tt := NewTester(func() {
		c = Current()
		Row().Style(style.Gap(8)).Children(func() {
			sl = Slider(vol, 0, 1).Style(style.Width(80)).Label("Volume")
			in = TextInput(query).Style(style.Width(80)).Label("Query")
			Button("Go")
		})
	}, 400, 100)
	defer checkCleanGraph(t, tt)

	sl.Focus()
	tt.Frame()
	if !c.MoveFocus(FocusRight) || !tt.Focused("Query") || vol.Peek() != 0.5 {
		t.Fatalf("Right outside a group did not leave slider cleanly: focused Query=%v vol=%v", tt.Focused("Query"), vol.Peek())
	}
	_ = in
	if !c.MoveFocus(FocusRight) || !tt.Focused("Go") || query.Peek() != "ab" {
		t.Fatalf("Right outside a group did not leave text input cleanly: focused Go=%v query=%q", tt.Focused("Go"), query.Peek())
	}
}

func TestMoveFocusRTL(t *testing.T) {
	var c *Context
	tt := NewTester(func() {
		c = Current()
		Row().Style(style.Gap(8)).Children(func() {
			Button("First")
			Button("Second")
		})
	}, 300, 80)
	defer checkCleanGraph(t, tt)

	tt.SetDirection(RightToLeft)
	if err := tt.Click("First"); err != nil {
		t.Fatal(err)
	}
	first, _ := tt.Find("First")
	second, _ := tt.Find("Second")
	if first.X < second.X {
		t.Fatalf("First at %v is not to the right of Second at %v", first.X, second.X)
	}
	if !c.MoveFocus(FocusLeft) {
		t.Fatal("Left was not taken")
	}
	tt.Frame()
	if !tt.Focused("Second") {
		t.Fatal("Left did not move toward the left of the window")
	}
	if err := tt.Click("First"); err != nil {
		t.Fatal(err)
	}
	if c.MoveFocus(FocusRight) {
		t.Fatal("Right moved past the rightmost control")
	}
}

func TestMoveFocusScope(t *testing.T) {
	open := NewSignal(true)
	pop := NewSignal(true)
	var c *Context
	tt := NewTester(func() {
		c = Current()
		Column().Style(style.Gap(8)).Children(func() {
			Button("Outside")
			DialogBase(open, func(_, panel Element) {
				panel.Children(func() {
					Column().Style(style.Gap(8)).Children(func() {
						Button("One")
						Button("Two")
					})
				})
			})
			anchor := Button("Anchor")
			PopoverBase(anchor, pop, func(Element) {
				Column().Style(style.Gap(4)).Children(func() {
					Button("In")
					Button("In2")
				})
			})
			Button("Below")
		})
	}, 400, 400)
	defer checkCleanGraph(t, tt)

	if !tt.Focused("One") {
		t.Fatal("the dialog did not take the focus")
	}
	if !c.MoveFocus(FocusDown) {
		t.Fatal("Down inside the dialog was not taken")
	}
	tt.Frame()
	if !tt.Focused("Two") {
		t.Fatal("Down did not stay on the dialog's other button")
	}
	if c.MoveFocus(FocusDown) {
		t.Fatal("Down left the dialog")
	}
	if !tt.Focused("Two") {
		t.Fatal("focus left the dialog")
	}

	open.Set(false)
	tt.Frame()
	if err := tt.Click("In2"); err != nil {
		t.Fatal(err)
	}
	if !tt.Focused("In2") {
		t.Fatal("the popover button did not take the focus")
	}
	if c.MoveFocus(FocusDown) {
		t.Fatal("Down left the popover")
	}
	if !tt.Focused("In2") {
		t.Fatal("focus left the popover")
	}
	if !c.MoveFocus(FocusUp) {
		t.Fatal("Up inside the popover was not taken")
	}
	tt.Frame()
	if !tt.Focused("In") {
		t.Fatal("Up did not move inside the popover")
	}
}

func TestMoveFocusTabStopContainer(t *testing.T) {
	// An AlertDialog with only destructive buttons focuses its TabStop(false)
	// panel so Enter clicks none. MoveFocus should enter its buttons.
	open := NewSignal(true)
	var c *Context
	tt := NewTester(func() {
		c = Current()
		Column().Children(func() {
			Button("Behind")
			AlertDialog(open, "Delete?", "Cannot undo.",
				AlertButton{Label: "Delete", Destructive: true},
				AlertButton{Label: "Purge", Destructive: true},
			)
		})
	}, 400, 300)
	defer checkCleanGraph(t, tt)

	if tt.Focused("Delete") || tt.Focused("Purge") {
		t.Fatal("destructive alert focused a button initially")
	}
	if !c.MoveFocus(FocusDown) {
		t.Fatal("Down from the alert panel did not enter its buttons")
	}
	tt.Frame()
	if !tt.Focused("Delete") && !tt.Focused("Purge") {
		t.Fatal("focus did not land on an alert button")
	}
	if tt.Focused("Behind") {
		t.Fatal("focus escaped the modal alert")
	}
}

func TestMoveFocusScroll(t *testing.T) {
	y := NewScrollState()
	var hc *Context
	hidden := NewTester(func() {
		hc = Current()
		ScrollView().Style(style.Height(80), style.Width(120)).TrackScroll(y).Children(func() {
			navTile("Top", 80, 40)
			Box().Style(style.Width(80), style.Height(200), style.NoShrink(true))
			navTile("Low", 80, 40)
		})
	}, 200, 200)
	defer checkCleanGraph(t, hidden)

	if err := hidden.Click("Top"); err != nil {
		t.Fatal(err)
	}
	if low, ok := hidden.AccessNamed("Low"); !ok || low.Bounds.H > 0 {
		t.Fatalf("Low is visible at %+v", low.Bounds)
	}
	if hc.MoveFocus(FocusDown) {
		t.Fatal("Down moved to a control clipped out of the scroll view")
	}

	shown := NewScrollState()
	var sc *Context
	tt := NewTester(func() {
		sc = Current()
		ScrollView().Style(style.Height(100), style.Width(120)).TrackScroll(shown).Children(func() {
			navTile("Top", 80, 40)
			Box().Style(style.Width(80), style.Height(50), style.NoShrink(true))
			navTile("Low", 80, 40)
		})
	}, 200, 200)
	defer checkCleanGraph(t, tt)

	if err := tt.Click("Top"); err != nil {
		t.Fatal(err)
	}
	low, ok := tt.AccessNamed("Low")
	if !ok || low.Bounds.H <= 0 || low.Bounds.H >= 40 {
		t.Fatalf("Low should be partly in view, at %+v", low.Bounds)
	}
	if !sc.MoveFocus(FocusDown) {
		t.Fatal("Down did not move to the control partly in view")
	}
	tt.Frame()
	if !tt.Focused("Low") {
		t.Fatal("Down did not focus the control partly in view")
	}
	if shown.Y() <= 0 {
		t.Fatalf("the focus did not scroll into view: offset %v", shown.Y())
	}

	// Focused control scrolled completely out of view still measures from its full box.
	scState := NewScrollState()
	var fc *Context
	off := NewTester(func() {
		fc = Current()
		ScrollView().Style(style.Height(80), style.Width(120)).TrackScroll(scState).Children(func() {
			navTile("Top", 80, 40)
			Box().Style(style.Width(80), style.Height(120), style.NoShrink(true))
			navTile("Bottom", 80, 40)
		})
	}, 200, 200)
	defer checkCleanGraph(t, off)

	if err := off.Click("Top"); err != nil {
		t.Fatal(err)
	}
	off.Scroll(Point{40, 40}, 0, 160)
	if !off.Focused("Top") {
		t.Fatal("Top lost focus when scrolled out of view")
	}
	if !fc.MoveFocus(FocusDown) || !off.Focused("Bottom") {
		t.Fatal("Down from a focused control scrolled out of view did not land on Bottom")
	}
}

func TestMoveFocusPose(t *testing.T) {
	var c *Context
	tt := NewTester(func() {
		c = Current()
		Box().Children(func() {
			navTile("Origin", 40, 40)
			// Visually shifted to the right of Origin even though stacked in a column.
			navTile("Shifted", 40, 40).Style(style.X(80), style.Y(-40))
			// Scaled to zero: invisible on screen and skipped.
			navTile("Zero", 40, 40).Style(style.Scale(0))
			// Turned away with BackfaceHidden: invisible on screen and skipped.
			navTile("Backface", 40, 40).Style(style.BackfaceHidden(true), style.RotateY(180))
		})
	}, 300, 160)
	defer checkCleanGraph(t, tt)

	if err := tt.Click("Origin"); err != nil {
		t.Fatal(err)
	}
	if !c.MoveFocus(FocusRight) || !tt.Focused("Shifted") {
		t.Fatal("Right did not follow the element's posed position")
	}
	if c.MoveFocus(FocusDown) {
		t.Fatal("Down moved to a zero-scaled or backface-hidden element")
	}

	// A posed clipped container clips its children in window coordinates.
	var c2 *Context
	tt2 := NewTester(func() {
		c2 = Current()
		Row().Children(func() {
			navTile("Left", 40, 40)
			Box().Style(style.Width(40), style.Height(40), style.Overflow(style.Clip), style.X(60)).Children(func() {
				navTile("Inside", 40, 40)
				navTile("ClippedOut", 40, 40)
			})
		})
	}, 300, 120)
	defer checkCleanGraph(t, tt2)

	if err := tt2.Click("Left"); err != nil {
		t.Fatal(err)
	}
	if !c2.MoveFocus(FocusRight) || !tt2.Focused("Inside") {
		t.Fatal("Right did not enter a posed clipped container")
	}
	if c2.MoveFocus(FocusDown) {
		t.Fatal("Down moved to an element clipped out of a posed container")
	}
}

func TestFocusVisibleOptionAlreadyFocused(t *testing.T) {
	var btn Element
	ring := false
	tt := NewTester(func() {
		Column().Children(func() {
			btn = Button("Go")
			Button("Other")
			Effect(func() {
				ring = btn.FocusVisible()
			})
		})
	}, 300, 120)
	defer checkCleanGraph(t, tt)

	if err := tt.Click("Go"); err != nil {
		t.Fatal(err)
	}
	if ring || tt.e.focusVisible {
		t.Fatal("a click showed the focus ring")
	}
	btn.Focus(FocusOptions{FocusVisible: true})
	tt.Frame()
	if !ring || !tt.e.focusVisible || !tt.Focused("Go") {
		t.Fatal("Focus with FocusVisible did not show the ring on the click's focus")
	}
	if err := tt.Click("Other"); err != nil {
		t.Fatal(err)
	}
	if tt.e.focusVisible {
		t.Fatal("a pointer press that moved the focus left the ring showing")
	}
}

func TestActivateFocused(t *testing.T) {
	clicks := 0
	linkClicks := 0
	checked := NewSignal(false)
	query := NewSignal("hi")
	var btn, chk, field, plain, off, ign, accOff, accHid, rich Element
	var c *Context
	tt := NewTester(func() {
		c = Current()
		Column().Style(style.Gap(4)).Children(func() {
			btn = Button("Go").OnClick(func() { clicks++ })
			chk = Checkbox(checked, "Agree")
			field = TextInput(query).Label("Name")
			plain = navTile("Plain", 40, 20)
			off = Button("Off").Disabled(true).OnClick(func() { clicks++ })
			ign = Button("Ign").IgnoreInput(true).OnClick(func() { clicks++ })
			accOff = Button("AccOff").AccessDisabled(true).OnClick(func() { clicks++ })
			accHid = Button("AccHid").AccessHidden(true).OnClick(func() { clicks++ })
			rich = RichText(func() {
				Text("See ")
				Link("Docs", "").OnClick(func() { linkClicks++ })
			})
		})
	}, 300, 300)
	defer checkCleanGraph(t, tt)

	if c.ActivateFocused() {
		t.Fatal("ActivateFocused with nothing focused reported a press")
	}
	btn.Focus()
	tt.Frame()
	if !c.ActivateFocused() {
		t.Fatal("ActivateFocused did not press the button")
	}
	tt.Frame()
	if clicks != 1 || !tt.e.focusVisible {
		t.Fatalf("clicks = %d, focusVisible = %v; want 1, true", clicks, tt.e.focusVisible)
	}

	chk.Focus()
	tt.Frame()
	if !c.ActivateFocused() || !checked.Peek() {
		t.Fatalf("ActivateFocused did not toggle checkbox: checked=%v", checked.Peek())
	}

	field.Focus()
	tt.Frame()
	if c.ActivateFocused() || query.Peek() != "hi" || !c.FocusTakesText() {
		t.Fatalf("ActivateFocused pressed the field, text %q, takesText %v", query.Peek(), c.FocusTakesText())
	}

	plain.Focus()
	tt.Frame()
	if c.ActivateFocused() {
		t.Fatal("ActivateFocused pressed a control that does not click")
	}

	for _, tc := range []struct {
		name string
		el   Element
	}{{"Disabled", off}, {"IgnoreInput", ign}, {"AccessDisabled", accOff}, {"AccessHidden", accHid}} {
		tc.el.Focus()
		tt.Frame()
		if tc.el.Focused() && c.ActivateFocused() {
			t.Fatalf("ActivateFocused pressed %s control", tc.name)
		}
	}
	if clicks != 1 {
		t.Fatalf("blocked controls ran OnClick: clicks = %d", clicks)
	}

	// Inline link inside a RichText focused via MoveFocus.
	accHid.Focus()
	tt.Frame()
	// Move directly to the RichText using Tab/Focus.
	tt.Key(0, KeyTab)
	for range 20 {
		if rich.Focused() {
			break
		}
		tt.Key(0, KeyTab)
	}
	if !rich.Focused() {
		t.Fatal("RichText link did not take focus")
	}
	if !c.ActivateFocused() || linkClicks != 1 {
		t.Fatalf("ActivateFocused did not open RichText link: clicks=%d", linkClicks)
	}
}

func TestMoveFocusSelect(t *testing.T) {
	size := NewSignal("M")
	var trig Element
	var c *Context
	tt := NewTester(func() {
		c = Current()
		Column().Style(style.Gap(8)).Children(func() {
			Row().Style(style.Gap(8)).Children(func() {
				sel := SelectBase(size)
				trig = sel.Trigger.Label("size").Style(style.Padding(4))
				trig.Children(func() { Text(func() string { return "Size: " + size.Get() }) })
				sel.Popup(func(Element) {
					for _, s := range []string{"S", "M", "L"} {
						sel.Item(s).Style(style.Padding(4)).Label("item " + s).Children(func() { Text(s) })
					}
				})
				Button("Beside")
			})
			Button("Below")
		})
	}, 400, 240)
	defer checkCleanGraph(t, tt)

	trig.Focus()
	tt.Frame()
	if !tt.Focused("size") || tt.HasText("item S") {
		t.Fatal("the trigger did not take the focus, or the popup opened")
	}
	if !c.MoveFocus(FocusDown) {
		t.Fatal("Down from a closed select was not taken")
	}
	tt.Frame()
	if !tt.Focused("Below") || tt.HasText("item S") {
		t.Fatal("Down opened the select or missed the control below")
	}

	if err := tt.Click("size"); err != nil {
		t.Fatal(err)
	}
	if !tt.Focused("item M") {
		t.Fatal("the open select did not highlight M")
	}
	if !c.MoveFocus(FocusRight) || !tt.Focused("item M") {
		t.Fatal("Right left the open select or moved its highlight")
	}
	tt.Frame()
	if !tt.Focused("item M") {
		t.Fatal("Right moved the highlight")
	}
	if !c.MoveFocus(FocusDown) {
		t.Fatal("Down in the open select was not taken")
	}
	tt.Frame()
	if !tt.Focused("item L") {
		t.Fatal("Down did not highlight L")
	}
	if !c.ActivateFocused() {
		t.Fatal("ActivateFocused did not choose the highlighted option")
	}
	tt.Frame()
	if size.Peek() != "L" || tt.HasText("item S") {
		t.Fatalf("chose %q, popup still open: %v", size.Peek(), tt.HasText("item S"))
	}
	if !tt.Focused("size") {
		t.Fatal("closing the select did not return focus to the trigger")
	}

	// Reopen via ActivateFocused on the closed trigger, move Up to M, and confirm.
	if !c.ActivateFocused() {
		t.Fatal("ActivateFocused did not open the closed select")
	}
	tt.Frame()
	if !tt.Focused("item L") {
		t.Fatal("reopened select did not highlight current choice L")
	}
	if !c.MoveFocus(FocusUp) {
		t.Fatal("Up in open select was not taken")
	}
	tt.Frame()
	if !tt.Focused("item M") {
		t.Fatal("Up did not move highlight to M")
	}
	if !c.ActivateFocused() {
		t.Fatal("ActivateFocused did not choose M")
	}
	tt.Frame()
	if size.Peek() != "M" {
		t.Fatalf("chose %q, want M", size.Peek())
	}
}

func TestMoveFocusMenu(t *testing.T) {
	chosen := ""
	var btn Element
	var c *Context
	tt := NewTester(func() {
		c = Current()
		Column().Style(style.Padding(20), style.Gap(8), style.Align(style.Start)).Children(func() {
			btn = PopoverMenuButton("Actions", func(m *Menu) {
				m.Item("Open").OnClick(func() { chosen = "Open" })
				m.Item("Rename").OnClick(func() { chosen = "Rename" })
				m.Item("Locked").Disabled(true).OnClick(func() { chosen = "Locked" })
				m.Submenu("More", func(m *Menu) {
					m.Item("Export").OnClick(func() { chosen = "Export" })
				})
			})
			Button("Under")
		})
	}, 400, 300)
	defer checkCleanGraph(t, tt)

	tt.UseScreenReader()
	btn.Focus()
	tt.Frame()
	if !tt.Focused("Actions") {
		t.Fatal("the menu button did not take the focus")
	}
	if !c.MoveFocus(FocusDown) {
		t.Fatal("Down on a closed menu button was not taken")
	}
	tt.Frame()
	if !tt.Focused("Under") || tt.HasText("Open") {
		t.Fatal("Down opened the menu or missed the control below")
	}

	btn.Focus()
	tt.Frame()
	if !c.ActivateFocused() {
		t.Fatal("ActivateFocused did not open the menu")
	}
	tt.Frame()
	if !tt.HasText("Open") {
		t.Fatal("the menu did not open")
	}
	if !tt.Focused("Open") {
		t.Fatal("Open was not highlighted")
	}
	if !c.MoveFocus(FocusDown) {
		t.Fatal("Down in the menu was not taken")
	}
	tt.Frame()
	if !tt.Focused("Rename") {
		t.Fatal("Rename was not highlighted")
	}
	if !c.ActivateFocused() {
		t.Fatal("ActivateFocused did not choose the highlighted item")
	}
	tt.Frame()
	if chosen != "Rename" {
		t.Fatalf("chose %q", chosen)
	}

	// Open again and navigate into the submenu with Right, then back with Left, then activate Export.
	if !c.ActivateFocused() {
		t.Fatal("ActivateFocused did not reopen the menu")
	}
	tt.Frame()
	for range 4 {
		if tt.Focused("More") {
			break
		}
		if tt.Focused("Locked") && c.ActivateFocused() {
			t.Fatal("ActivateFocused chose a disabled menu item")
		}
		if !c.MoveFocus(FocusDown) {
			t.Fatal("Down in menu failed")
		}
		tt.Frame()
	}
	if !tt.Focused("More") {
		t.Fatal("did not reach More submenu item")
	}
	if !c.MoveFocus(FocusRight) {
		t.Fatal("Right did not open submenu")
	}
	tt.Frame()
	if !tt.Focused("Export") {
		t.Fatal("submenu did not highlight Export")
	}
	if !c.MoveFocus(FocusLeft) {
		t.Fatal("Left did not close submenu")
	}
	tt.Frame()
	if !tt.Focused("More") || tt.HasText("Export") {
		t.Fatal("Left did not return to More and close submenu")
	}
	if !c.ActivateFocused() {
		t.Fatal("ActivateFocused did not open submenu")
	}
	tt.Frame()
	if !tt.Focused("Export") {
		t.Fatal("ActivateFocused on submenu item did not focus Export")
	}
	if !c.ActivateFocused() {
		t.Fatal("ActivateFocused did not choose Export")
	}
	tt.Frame()
	if chosen != "Export" {
		t.Fatalf("chose %q, want Export", chosen)
	}
}

func TestMoveFocusCombobox(t *testing.T) {
	choice := NewSignal("Alpha")
	var cb *ComboboxParts
	var c *Context
	tt := NewTester(func() {
		c = Current()
		Column().Style(style.Gap(8)).Children(func() {
			cb = ComboboxBase(choice)
			cb.Input.Label("Item").Style(style.Width(140))
			cb.Popup(func(Element) {
				for _, opt := range []string{"Alpha", "Beta", "Gamma"} {
					cb.Item(opt).Label(opt).Children(func() { Text(opt) })
				}
			})
			Button("Below")
		})
	}, 300, 240)
	defer checkCleanGraph(t, tt)

	// Closed combobox: ActivateFocused returns false (takes text), MoveFocus leaves it.
	cb.Input.Focus()
	tt.Frame()
	if c.ActivateFocused() {
		t.Fatal("ActivateFocused pressed a closed combobox")
	}
	if !c.FocusTakesText() {
		t.Fatal("closed combobox does not take text")
	}
	if !c.MoveFocus(FocusDown) || !tt.Focused("Below") {
		t.Fatal("Down did not leave a closed combobox")
	}

	// Open combobox: Up/Down moves highlight, Left/Right stays, ActivateFocused chooses.
	if err := tt.Click("Item"); err != nil {
		t.Fatal(err)
	}
	if !cb.Open() {
		t.Fatal("combobox did not open")
	}
	// Highlight first option with Down if none yet, then move to Beta.
	if !c.MoveFocus(FocusDown) {
		t.Fatal("Down in open combobox was not taken")
	}
	tt.Frame()
	hi, ok := cb.Highlighted()
	if !ok {
		t.Fatal("no option highlighted after Down")
	}
	if !c.MoveFocus(FocusRight) {
		t.Fatal("Right in open combobox was not taken")
	}
	if hi2, _ := cb.Highlighted(); hi2 != hi || !tt.Focused("Item") {
		t.Fatalf("Right changed highlight from %q to %q or left combobox", hi, hi2)
	}
	if !c.MoveFocus(FocusDown) {
		t.Fatal("second Down in open combobox was not taken")
	}
	tt.Frame()
	want, ok := cb.Highlighted()
	if !ok || want == hi {
		t.Fatalf("Down did not advance highlight from %q (got %q)", hi, want)
	}
	if !c.ActivateFocused() {
		t.Fatal("ActivateFocused did not choose highlighted combobox option")
	}
	tt.Frame()
	if choice.Peek() != want || cb.Open() {
		t.Fatalf("choice=%q (want %q), open=%v", choice.Peek(), want, cb.Open())
	}
}

func TestMoveFocusList(t *testing.T) {
	sel := NewSignal("a")
	var listEl Element
	var c *Context
	tt := NewTester(func() {
		c = Current()
		Column().Style(style.Gap(8)).Children(func() {
			listEl = List([]string{"a", "b", "c"}, func(s string) string { return s }, func(s string, _ ListRow) {
				Text(s)
			}).Select(sel).Style(style.Height(80), style.Width(120)).Label("Items").Element
			Button("After")
		})
	}, 300, 200)
	defer checkCleanGraph(t, tt)

	listEl.Focus()
	tt.Frame()
	if !tt.Focused("Items") {
		t.Fatal("list did not take focus")
	}
	if !c.MoveFocus(FocusDown) || !tt.Focused("After") || sel.Peek() != "a" {
		t.Fatalf("Down did not leave the list cleanly: focused After=%v sel=%q", tt.Focused("After"), sel.Peek())
	}
}

func TestMoveFocusMenuBase(t *testing.T) {
	open := NewSignal(false)
	picked := ""
	var c *Context
	tt := NewTester(func() {
		c = Current()
		Column().Style(style.Gap(8)).Children(func() {
			m := MenuBase(open)
			m.Trigger.Style(style.Width(100), style.Height(30)).Children(func() { Text("Menu") })
			m.Popup(func(panel Element) {
				panel.Style(style.Width(140))
				m.Item().Style(style.Height(28)).OnClick(func() { picked = "One" }).Children(func() { Text("One") })
				sub := m.Submenu()
				sub.Trigger.Style(style.Height(28)).Children(func() { Text("More") })
				sub.Popup(func(sp Element) {
					sp.Style(style.Width(120))
					sub.Item().Style(style.Height(28)).OnClick(func() { picked = "Nested" }).Children(func() { Text("Nested") })
				})
			})
			Button("After")
		})
	}, 360, 260)
	defer checkCleanGraph(t, tt)

	if !c.MoveFocus(FocusDown) || !tt.Focused("Menu") {
		t.Fatal("Down did not focus the MenuBase trigger")
	}
	if !c.MoveFocus(FocusDown) || !tt.Focused("After") || open.Peek() {
		t.Fatal("Down opened the closed MenuBase instead of moving on")
	}
	if !c.MoveFocus(FocusUp) || !tt.Focused("Menu") {
		t.Fatal("Up did not return to MenuBase trigger")
	}
	if !c.ActivateFocused() || !open.Peek() {
		t.Fatal("ActivateFocused did not open MenuBase")
	}
	if !tt.Focused("One") {
		t.Fatal("opening MenuBase did not focus first item")
	}
	if !c.MoveFocus(FocusDown) || !tt.Focused("More") {
		t.Fatal("Down did not move to submenu item")
	}
	if !c.MoveFocus(FocusRight) || !tt.Focused("Nested") {
		t.Fatal("Right did not open MenuBase submenu")
	}
	if !c.MoveFocus(FocusLeft) || !tt.Focused("More") {
		t.Fatal("Left did not close MenuBase submenu")
	}
	// ActivateFocused on a submenu item opens it; then activates the nested item.
	if !c.ActivateFocused() || !tt.Focused("Nested") {
		t.Fatal("ActivateFocused did not open submenu")
	}
	if !c.ActivateFocused() || picked != "Nested" || open.Peek() {
		t.Fatalf("ActivateFocused did not choose nested item: picked=%q open=%v", picked, open.Peek())
	}
	// Also test activating a direct leaf item.
	if !c.ActivateFocused() || !open.Peek() {
		t.Fatal("ActivateFocused did not reopen MenuBase")
	}
	if !c.ActivateFocused() || picked != "One" || open.Peek() {
		t.Fatalf("ActivateFocused did not choose leaf item: picked=%q open=%v", picked, open.Peek())
	}
}

func TestMoveFocusInOnFrame(t *testing.T) {
	clicked := 0
	step := 0
	firstMoved := true
	var c *Context
	tt := NewTester(func() {
		c = Current()
		Column().Style(style.Gap(8)).Children(func() {
			Button("One")
			Button("Two").OnClick(func() { clicked++ })
		})
		OnFrame(func(Frame) bool {
			step++
			switch step {
			case 1:
				// Frame 1 runs OnFrame before initial layout: cleanly returns false.
				firstMoved = c.MoveFocus(FocusDown)
			case 2:
				c.MoveFocus(FocusDown)
			case 3:
				c.MoveFocus(FocusDown)
			case 4:
				c.ActivateFocused()
				return false
			}
			return true
		})
	}, 300, 200)
	defer checkCleanGraph(t, tt)

	if firstMoved {
		t.Fatal("MoveFocus moved before initial layout committed")
	}
	tt.Frame() // step=2 -> focused One
	if !tt.Focused("One") {
		t.Fatal("frame 2 did not focus One")
	}
	tt.Frame() // step=3 -> focused Two
	if !tt.Focused("Two") {
		t.Fatal("frame 3 did not focus Two")
	}
	tt.Frame() // step=4 -> activated Two
	if clicked != 1 {
		t.Fatalf("frame 4 did not activate Two: clicked=%d", clicked)
	}
}

func TestMoveFocusNilAndClosedContext(t *testing.T) {
	var nilCtx *Context
	if nilCtx.MoveFocus(FocusDown) {
		t.Fatal("nil Context.MoveFocus returned true")
	}
	if nilCtx.ActivateFocused() {
		t.Fatal("nil Context.ActivateFocused returned true")
	}
	var c *Context
	tt := NewTester(func() {
		c = Current()
		Button("Only").OnClick(func() {})
	}, 200, 100)
	tt.Close()
	if c.MoveFocus(FocusDown) {
		t.Fatal("closed Context.MoveFocus returned true")
	}
	if c.ActivateFocused() {
		t.Fatal("closed Context.ActivateFocused returned true")
	}
}
