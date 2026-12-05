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

// Rows given to Overflow stay in the one overflow menu, after controls
// that did not fit, and the button shows while those rows exist even
// when every control fits. A leading separator divides the two and is
// left out when nothing collapsed. Choosing a row runs the caller's
// function; choosing a collapsed control still clicks it.
func TestToolbarOverflowCommands(t *testing.T) {
	clicked := ""
	reset := 0
	extra := true
	names := []string{"Alpha", "Bravo", "Charlie", "Delta", "Echo"}
	view := func(c *Context) {
		bar := Toolbar(c, func() {
			for _, n := range names {
				if Button(c, n).Clicked() {
					clicked = n
				}
			}
		}).Fill()
		if extra {
			bar.Overflow(func(m *Menu) {
				m.Separator()
				if m.Item("Reset").Chosen() {
					reset++
				}
			})
		}
	}
	tt := NewTester(view, 160, 200)
	tt.Click("More")
	menu := tt.Menu()
	if len(menu) < 2 || menu[len(menu)-2] != "-" || menu[len(menu)-1] != "Reset" {
		t.Fatalf("the narrow menu is %q", menu)
	}
	if slices.Contains(menu, "Alpha") {
		t.Fatalf("Alpha collapsed: %q", menu)
	}
	if err := tt.ChooseMenuItem("Reset"); err != nil {
		t.Fatal(err)
	}
	if reset != 1 || clicked != "" {
		t.Fatalf("Reset ran %d times and clicked %q", reset, clicked)
	}
	tt.Click("More")
	if err := tt.ChooseMenuItem("Echo"); err != nil {
		t.Fatal(err)
	}
	if clicked != "Echo" || reset != 1 {
		t.Fatalf("Echo clicked %q, Reset ran %d times", clicked, reset)
	}

	// Room for every control: the button stays, and the divider does not.
	tt.SetSize(900, 200)
	for _, n := range names {
		if !tt.HasText(n) {
			t.Errorf("%s does not show with room", n)
		}
	}
	if r, ok := tt.Find("More"); !ok || r.W <= 0 {
		t.Fatal("the overflow button hid though Reset is only in the menu")
	}
	tt.Click("More")
	if menu := tt.Menu(); !slices.Equal(menu, []string{"Reset"}) {
		t.Fatalf("with room the menu is %q", menu)
	}
	tt.CloseMenu()

	// No row: the button goes, as a toolbar without Overflow.
	extra = false
	tt.Frame()
	if r, ok := tt.Find("More"); ok && r.W > 0 {
		t.Error("the overflow button shows with nothing to put in it")
	}
}

// A separator alone is not a row, and Overflow on anything but a toolbar
// is refused.
func TestToolbarOverflowEdges(t *testing.T) {
	tt := NewTester(func(c *Context) {
		Toolbar(c, func() {
			Button(c, "One")
			Button(c, "Two")
		}).Overflow(func(m *Menu) { m.Separator() }).Fill()
	}, 900, 80)
	if r, ok := tt.Find("More"); ok && r.W > 0 {
		t.Error("a separator alone opened the overflow menu")
	}

	panicked := false
	func() {
		defer func() {
			if recover() != nil {
				panicked = true
			}
		}()
		NewTester(func(c *Context) {
			Button(c, "A").Overflow(func(*Menu) {})
		}, 200, 80)
	}()
	if !panicked {
		t.Fatal("Overflow on a button did not panic")
	}
}
