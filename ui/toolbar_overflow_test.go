package ui

import (
	"slices"
	"testing"
)

// The toolbar's overflow button is chrome: when every control fits, the
// button is hidden and must not widen the toolbar. Regression test for
// https://github.com/egoist/mygo/issues/491
func TestToolbarEndsAtLastControl(t *testing.T) {
	tt := NewTester(func(c *Context) {
		Row(c).Width(400).Children(func() {
			Text(c, "Changes")
			Spacer(c)
			Toolbar(c, func() {
				Button(c, "One")
				Button(c, "Two").Label("Last")
			}).Padding(0).Label("Tools")
		})
	}, 400, 100)
	bar, _ := tt.Find("Tools")
	last, _ := tt.Find("Last")
	if end := last.X + last.W; end != bar.X+bar.W {
		t.Fatalf("last button ends at %v, toolbar ends at %v", end, bar.X+bar.W)
	}
}

// The overflow menu has none of the controls nobody sees: those hidden or
// invisible, in a group or beside it.
func TestToolbarOverflowLeavesOutHidden(t *testing.T) {
	on := false
	for _, tc := range []struct {
		name  string
		leave func(Element)
	}{
		{"hidden", func(e Element) { e.Hidden(true) }},
		{"invisible", func(e Element) { e.Invisible() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tt := NewTester(func(c *Context) {
				Toolbar(c, func() {
					Button(c, "Alpha")
					Button(c, "Bravo")
					ToggleGroup(c, func() {
						Toggle(c, &on, "Bold")
						tc.leave(Toggle(c, &on, "Italic"))
						Toggle(c, &on, "Underline")
					})
					tc.leave(Button(c, "Share"))
					Button(c, "Print")
				}).Fill()
			}, 120, 300)
			tt.Click("More")
			menu := tt.Menu()
			if i := slices.Index(menu, "Bold"); i < 0 || !slices.Equal(menu[i:], []string{"Bold", "Underline", "-", "Print"}) {
				t.Errorf("the overflow menu is %q", menu)
			}
		})
	}
}

func TestToolbarWithOverflow(t *testing.T) {
	for _, presentation := range []struct {
		name string
		mode MenuPresentation
	}{
		{"system", SystemMenus},
		{"popover", PopoverMenus},
	} {
		t.Run(presentation.name, func(t *testing.T) {
			prints, resets := 0, 0
			tt := NewTester(func(c *Context) {
				c.SetMenuPresentation(presentation.mode)
				ToolbarWithOverflow(c, func() {
					Button(c, "Open").Width(55)
					if Button(c, "Print").Width(55).Clicked() {
						prints++
					}
				}, func(m *Menu) {
					m.Item("Settings")
					m.Separator()
					if m.Item("Reset layout").ID("reset").Chosen() {
						resets++
					}
				}).Padding(0).Fill()
			}, 400, 160)
			checkMenu := func(want ...string) {
				t.Helper()
				if err := tt.Click("More"); err != nil {
					t.Fatal(err)
				}
				if got := tt.Menu(); !slices.Equal(got, want) {
					t.Fatalf("menu = %q, want %q", got, want)
				}
			}

			checkMenu("Settings", "-", "Reset layout")
			if err := tt.ChooseMenuItem("Reset layout"); err != nil {
				t.Fatal(err)
			}
			// Both primary controls fit without More. Reserving its room
			// moves Print into the menu.
			tt.SetSize(120, 160)
			checkMenu("Print", "Settings", "-", "Reset layout")
			if err := tt.ChooseMenuItem("Print"); err != nil {
				t.Fatal(err)
			}
			if prints != 1 || resets != 1 {
				t.Fatalf("prints = %d, resets = %d, want one of each", prints, resets)
			}
		})
	}
}
