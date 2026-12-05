package ui

import (
	"testing"

	"github.com/egoist/mygo/internal/platform"
)

func tile(c *context, name string, w, h float32) *node {
	return coreBox(c).Size(w, h).Focusable().Label(name)
}

func TestMoveFocusBeam(t *testing.T) {
	tt := coreNewTester(func(c *context) {
		coreColumn(c).Gap(0).Children(func() {
			coreRow(c).Gap(0).Children(func() {
				tile(c, "A", 40, 40)
				tile(c, "B", 40, 40)
				tile(c, "C", 40, 40)
			})
			tile(c, "Wide", 120, 40)
		})
		// Below the wide button, under the left tile only, so it is not
		// to the right of the last tile and not in the middle tile's beam.
		tile(c, "Side", 40, 40).Absolute().Left(0).Top(120)
	}, 400, 200)
	pub := tt.rt.public
	if !pub.MoveFocus(FocusDown) || !tt.Focused("A") {
		t.Fatal("with nothing focused, Down did not land on the first control")
	}
	tt.Frame()
	if pub.MoveFocus(0) {
		t.Fatal("an unknown direction moved the focus")
	}
	tt.Click("B")
	if tt.rt.focusVisible {
		t.Fatal("a click showed the focus ring")
	}
	if !pub.MoveFocus(FocusDown) {
		t.Fatal("Down from the middle tile was not taken")
	}
	tt.Frame()
	if !tt.Focused("Wide") {
		t.Fatal("Down left the beam for a control off to the side")
	}
	if !tt.rt.focusVisible {
		t.Fatal("MoveFocus did not show the focus ring")
	}
	tt.Click("B")
	if !pub.MoveFocus(FocusRight) {
		t.Fatal("Right was not taken")
	}
	tt.Frame()
	if !tt.Focused("C") {
		t.Fatal("Right did not move to the next tile")
	}
	if pub.MoveFocus(FocusRight) {
		t.Fatal("Right wrapped, or jumped to the control below")
	}
	if !tt.Focused("C") {
		t.Fatal("focus left the last tile")
	}
}

func TestMoveFocusSkipsWhatCannotTakeIt(t *testing.T) {
	tt := coreNewTester(func(c *context) {
		coreRow(c).Gap(0).Children(func() {
			tile(c, "A", 40, 40)
			tile(c, "Off", 40, 40).Disabled(true)
			tile(c, "B", 40, 40).IgnoreInput(true)
			tile(c, "C", 40, 40)
		})
	}, 300, 80)
	tt.Click("A")
	if !tt.rt.public.MoveFocus(FocusRight) {
		t.Fatal("Right was not taken")
	}
	tt.Frame()
	if !tt.Focused("C") {
		t.Fatal("Right stopped on a disabled or ignored control")
	}
}

func TestMoveFocusGroup(t *testing.T) {
	vol := 0.5
	query := "ab"
	var focus string
	tt := coreNewTester(func(c *context) {
		coreColumn(c).Gap(8).Children(func() {
			coreRow(c).Gap(8).FocusGroup(Horizontal).Children(func() {
				a := coreButton(c, "A")
				coreButton(c, "B")
				coreButton(c, "C")
				if focus == "A" {
					a.Focus()
					focus = ""
				}
			})
			coreRow(c).Gap(8).FocusGroup(Horizontal).Children(func() {
				s := coreSlider(c, &vol, 0, 1).Width(80).Label("Volume")
				coreButton(c, "Next")
				if focus == "Volume" {
					s.Focus()
					focus = ""
				}
			})
			coreRow(c).Gap(8).FocusGroup(Horizontal).Children(func() {
				f := coreTextInput(c, &query).Width(80).Label("Query")
				coreButton(c, "Go")
				if focus == "Query" {
					f.Focus()
					focus = ""
				}
			})
			coreButton(c, "Below")
		})
	}, 400, 300)

	focus = "A"
	tt.Frame()
	pub := tt.rt.public
	if !tt.Focused("A") {
		t.Fatal("A did not take the focus")
	}
	for _, want := range []string{"B", "C", "A"} {
		if !pub.MoveFocus(FocusRight) {
			t.Fatalf("Right toward %s was not taken", want)
		}
		tt.Frame()
		if !tt.Focused(want) {
			t.Fatalf("Right did not move to %s", want)
		}
	}
	if !pub.MoveFocus(FocusDown) {
		t.Fatal("Down out of a horizontal group was not taken")
	}
	tt.Frame()
	if !tt.Focused("Volume") && !tt.Focused("Below") && !tt.Focused("Next") && !tt.Focused("Query") {
		t.Fatal("Down left the group for none of the controls under it")
	}

	was := vol
	focus = "Volume"
	tt.Frame()
	if !tt.Focused("Volume") {
		t.Fatal("the slider did not take the focus")
	}
	if pub.MoveFocus(FocusRight) || vol != was || !tt.Focused("Volume") {
		t.Fatalf("Right on a slider in a group moved the focus or the value to %v", vol)
	}
	if !pub.MoveFocus(FocusDown) {
		t.Fatal("Down on a slider in a horizontal group was not taken")
	}
	tt.Frame()
	if tt.Focused("Volume") || vol != was {
		t.Fatal("Down stayed on the slider or changed its value")
	}

	focus = "Query"
	tt.Frame()
	if !tt.Focused("Query") {
		t.Fatal("the field did not take the focus")
	}
	if pub.MoveFocus(FocusLeft) || query != "ab" || !tt.Focused("Query") {
		t.Fatalf("Left in a group edited the field to %q or left it", query)
	}
}

func TestMoveFocusRTL(t *testing.T) {
	tt := coreNewTester(func(c *context) {
		coreRow(c).Gap(8).Children(func() {
			coreButton(c, "First")
			coreButton(c, "Second")
		})
	}, 300, 80)
	tt.SetDirection(RightToLeft)
	tt.Click("First")
	first, _ := tt.Find("First")
	second, _ := tt.Find("Second")
	if first.X < second.X {
		t.Fatalf("First at %v is not to the right of Second at %v", first.X, second.X)
	}
	if !tt.rt.public.MoveFocus(FocusLeft) {
		t.Fatal("Left was not taken")
	}
	tt.Frame()
	if !tt.Focused("Second") {
		t.Fatal("Left did not move toward the left of the window")
	}
	tt.Click("First")
	if tt.rt.public.MoveFocus(FocusRight) {
		t.Fatal("Right moved past the rightmost control")
	}
}

func TestMoveFocusScope(t *testing.T) {
	open := true
	pop := true
	tt := coreNewTester(func(c *context) {
		coreButton(c, "Outside")
		coreDialogBase(c, &open, func(_, panel *node) {
			panel.Children(func() {
				coreColumn(c).Gap(8).Children(func() {
					coreButton(c, "One")
					coreButton(c, "Two")
				})
			})
		})
		anchor := coreButton(c, "Anchor")
		corePopoverBase(c, anchor, &pop, func(*node) {
			coreColumn(c).Gap(4).Children(func() {
				coreButton(c, "In")
				coreButton(c, "In2")
			})
		})
		coreButton(c, "Below")
	}, 400, 400)
	if !tt.Focused("One") {
		t.Fatal("the dialog did not take the focus")
	}
	pub := tt.rt.public
	if !pub.MoveFocus(FocusDown) {
		t.Fatal("Down inside the dialog was not taken")
	}
	tt.Frame()
	if !tt.Focused("Two") {
		t.Fatal("Down did not stay on the dialog's other button")
	}
	if pub.MoveFocus(FocusDown) {
		t.Fatal("Down left the dialog")
	}
	if !tt.Focused("Two") {
		t.Fatal("focus left the dialog")
	}

	open = false
	tt.Frame()
	tt.Click("In2")
	if !tt.Focused("In2") {
		t.Fatal("the popover button did not take the focus")
	}
	if pub.MoveFocus(FocusDown) {
		t.Fatal("Down left the popover")
	}
	if !tt.Focused("In2") {
		t.Fatal("focus left the popover")
	}
	if !pub.MoveFocus(FocusUp) {
		t.Fatal("Up inside the popover was not taken")
	}
	tt.Frame()
	if !tt.Focused("In") {
		t.Fatal("Up did not move inside the popover")
	}
}

func TestMoveFocusScroll(t *testing.T) {
	var y ScrollState
	hidden := coreNewTester(func(c *context) {
		coreScroll(c).Height(80).Width(120).TrackScroll(&y).Children(func() {
			tile(c, "Top", 80, 40)
			coreBox(c).Size(80, 200)
			tile(c, "Low", 80, 40)
		})
	}, 200, 200)
	hidden.Click("Top")
	if low, ok := hidden.Find("Low"); !ok || low.H > 0 {
		t.Fatalf("Low is visible at %+v", low)
	}
	if hidden.rt.public.MoveFocus(FocusDown) {
		t.Fatal("Down moved to a control clipped out of the scroll view")
	}

	var shown ScrollState
	tt := coreNewTester(func(c *context) {
		coreScroll(c).Height(100).Width(120).TrackScroll(&shown).Children(func() {
			tile(c, "Top", 80, 40)
			coreBox(c).Height(50).Width(80)
			tile(c, "Low", 80, 40)
		})
	}, 200, 200)
	tt.Click("Top")
	low, ok := tt.Find("Low")
	if !ok || low.H <= 0 || low.H >= 40 {
		t.Fatalf("Low should be partly in view, at %+v", low)
	}
	if !tt.rt.public.MoveFocus(FocusDown) {
		t.Fatal("Down did not move to the control partly in view")
	}
	tt.Frame()
	if !tt.Focused("Low") {
		t.Fatal("Down did not focus the control partly in view")
	}
	if shown.Y <= 0 {
		t.Fatalf("the focus did not scroll into view: offset %v", shown.Y)
	}
}

func TestFocusVisibleOption(t *testing.T) {
	show := false
	var ring bool
	var h Handle
	tt := coreNewTester(func(c *context) {
		b := coreButton(c, "Go")
		wrapElement(b).Bind(&h)
		coreButton(c, "Other")
		if show {
			b.Focus(FocusOptions{Visible: true})
			show = false
		}
		ring = b.FocusVisible()
	}, 300, 120)
	tt.Click("Go")
	if ring || tt.rt.focusVisible {
		t.Fatal("a click showed the focus ring")
	}
	show = true
	tt.Frame()
	if !ring {
		t.Fatal("Focus Visible did not show the ring")
	}
	tt.Click("Other")
	if tt.rt.focusVisible {
		t.Fatal("a pointer press that moved the focus left the ring showing")
	}

	tt.Click("Go")
	h.FocusWith(FocusOptions{Visible: true})
	tt.Frame()
	if !tt.rt.focusVisible || !tt.Focused("Go") {
		t.Fatal("FocusWith Visible did not show the ring on the click's focus")
	}
}

func TestActivateFocused(t *testing.T) {
	n := 0
	query := "hi"
	var focus string
	tt := coreNewTester(func(c *context) {
		b := coreButton(c, "Go")
		if b.Clicked() {
			n++
		}
		f := coreTextInput(c, &query).Label("Name")
		box := tile(c, "Plain", 40, 40)
		switch focus {
		case "Go":
			b.Focus()
			focus = ""
		case "Name":
			f.Focus()
			focus = ""
		case "Plain":
			box.Focus()
			focus = ""
		}
	}, 300, 200)
	pub := tt.rt.public
	if pub.ActivateFocused() {
		t.Fatal("ActivateFocused with nothing focused reported a press")
	}
	focus = "Go"
	tt.Frame()
	if !pub.ActivateFocused() {
		t.Fatal("ActivateFocused did not press the button")
	}
	tt.Frame()
	if n != 1 {
		t.Fatalf("the button was clicked %d times", n)
	}
	focus = "Name"
	tt.Frame()
	if pub.ActivateFocused() || query != "hi" {
		t.Fatalf("ActivateFocused pressed the field, text %q", query)
	}
	focus = "Plain"
	tt.Frame()
	if pub.ActivateFocused() {
		t.Fatal("ActivateFocused pressed a control that does not click")
	}
}

func TestMoveFocusSelect(t *testing.T) {
	size := "M"
	highlighted := ""
	var focus bool
	tt := coreNewTester(func(c *context) {
		coreColumn(c).Gap(8).Children(func() {
			coreRow(c).Gap(8).Children(func() {
				sel := coreSelectBase(c, &size)
				b := sel.Trigger.Label("size").Padding(4)
				b.Children(func() { coreText(c, "Size: "+size) })
				if focus {
					b.Focus()
					focus = false
				}
				highlighted = ""
				sel.Popup(func(*node) {
					for _, s := range []string{"S", "M", "L"} {
						item := sel.Item(s).Padding(4).Label("item " + s)
						if item.Highlighted() {
							highlighted = s
						}
						item.Children(func() { coreText(c, s) })
					}
				})
				coreButton(c, "Beside")
			})
			coreButton(c, "Below")
		})
	}, 400, 240)
	pub := tt.rt.public
	focus = true
	tt.Frame()
	if !tt.Focused("size") || tt.HasText("item S") {
		t.Fatal("the trigger did not take the focus, or the popup opened")
	}
	if !pub.MoveFocus(FocusDown) {
		t.Fatal("Down from a closed select was not taken")
	}
	tt.Frame()
	if !tt.Focused("Below") || tt.HasText("item S") {
		t.Fatal("Down opened the select or missed the control below")
	}

	tt.Click("size")
	if highlighted != "M" {
		t.Fatalf("the open select highlights %q", highlighted)
	}
	if !pub.MoveFocus(FocusRight) || !tt.Focused("size") {
		t.Fatal("Right left the open select")
	}
	tt.Frame()
	if highlighted != "M" {
		t.Fatalf("Right moved the highlight to %q", highlighted)
	}
	if !pub.MoveFocus(FocusDown) {
		t.Fatal("Down in the open select was not taken")
	}
	tt.Frame()
	if highlighted != "L" || !tt.Focused("size") {
		t.Fatalf("Down highlights %q, focused on the trigger: %v", highlighted, tt.Focused("size"))
	}
	if !pub.ActivateFocused() {
		t.Fatal("ActivateFocused did not choose the highlighted option")
	}
	tt.Frame()
	if size != "L" || tt.HasText("item S") {
		t.Fatalf("chose %q, popup still open: %v", size, tt.HasText("item S"))
	}
}

func TestMoveFocusMenu(t *testing.T) {
	chosen := ""
	var focus bool
	tt := coreNewTester(func(c *context) {
		coreColumn(c).Padding(20).Gap(8).AlignItems(Start).Children(func() {
			b := corePopoverMenuButton(c, "Actions", func(m *Menu) {
				if m.Item("Open").Chosen() {
					chosen = "Open"
				}
				if m.Item("Rename").Chosen() {
					chosen = "Rename"
				}
			})
			if focus {
				b.Focus()
				focus = false
			}
			coreButton(c, "Under")
		})
	}, 400, 300)
	tt.send(platform.SurfaceEvent{Kind: platform.AccessibilityOn})
	pub := tt.rt.public
	focus = true
	tt.Frame()
	if !tt.Focused("Actions") {
		t.Fatal("the menu button did not take the focus")
	}
	if !pub.MoveFocus(FocusDown) {
		t.Fatal("Down on a closed menu button was not taken")
	}
	tt.Frame()
	if !tt.Focused("Under") || tt.HasText("Open") {
		t.Fatal("Down opened the menu or missed the control below")
	}

	focus = true
	tt.Frame()
	if !pub.ActivateFocused() {
		t.Fatal("ActivateFocused did not open the menu")
	}
	tt.Frame()
	if !tt.HasText("Open") {
		t.Fatal("the menu did not open")
	}
	wantFocus(t, tt, "Open")
	if !pub.MoveFocus(FocusDown) {
		t.Fatal("Down in the menu was not taken")
	}
	tt.Frame()
	wantFocus(t, tt, "Rename")
	if !pub.ActivateFocused() {
		t.Fatal("ActivateFocused did not choose the highlighted item")
	}
	tt.Frame()
	if chosen != "Rename" {
		t.Fatalf("chose %q", chosen)
	}
}
