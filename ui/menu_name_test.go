package ui

import "testing"

// TestMenuButtonPanelAccessibleName checks that a menu button's drawn menu
// takes its trigger's accessible name by default (WAI-ARIA Menu Button),
// across MenuBase, PopoverMenuButton and Menu with PopoverMenus, while an
// explicit panel Label or LabelledBy wins and context menus stay unnamed
// unless labeled explicitly.
func TestMenuButtonPanelAccessibleName(t *testing.T) {
	t.Run("MenuBase/text_trigger", func(t *testing.T) {
		open := true
		tt := coreNewTester(func(c *context) {
			m := coreMenuBase(c, &open)
			m.Trigger.Padding(4).Children(func() { coreText(c, "Actions") })
			m.Popup(func(panel *node) { m.Item().Children(func() { coreText(c, "Rename") }) })
		}, 300, 300)
		info, ok := tt.AccessByRole(RoleMenu, "")
		if !ok || info.Name != "Actions" {
			t.Fatalf("RoleMenu = %+v (ok=%v), want Name Actions", info, ok)
		}
	})

	t.Run("MenuBase/label_trigger", func(t *testing.T) {
		open := true
		tt := coreNewTester(func(c *context) {
			m := coreMenuBase(c, &open)
			m.Trigger.Label("More").Size(24, 24)
			m.Popup(func(panel *node) { m.Item().Children(func() { coreText(c, "Copy") }) })
		}, 300, 300)
		info, ok := tt.AccessByRole(RoleMenu, "")
		if !ok || info.Name != "More" {
			t.Fatalf("RoleMenu = %+v (ok=%v), want Name More", info, ok)
		}
	})

	t.Run("MenuBase/labelled_by_trigger", func(t *testing.T) {
		open := true
		tt := coreNewTester(func(c *context) {
			coreColumn(c).Children(func() {
				lbl := coreText(c, "Filter")
				m := coreMenuBase(c, &open)
				m.Trigger.Label("Old").Size(24, 24).LabelledBy(lbl)
				m.Popup(func(panel *node) { m.Item().Children(func() { coreText(c, "Active") }) })
			})
		}, 300, 300)
		info, ok := tt.AccessByRole(RoleMenu, "")
		if !ok || info.Name != "Filter" {
			t.Fatalf("RoleMenu = %+v (ok=%v), want Name Filter", info, ok)
		}
	})

	t.Run("MenuBase/field_trigger", func(t *testing.T) {
		open := true
		tt := coreNewTester(func(c *context) {
			coreField(c, "Mode", func() {
				m := coreMenuBase(c, &open)
				m.Trigger.Size(24, 24)
				m.Popup(func(panel *node) { m.Item().Children(func() { coreText(c, "Fast") }) })
			})
		}, 300, 300)
		info, ok := tt.AccessByRole(RoleMenu, "")
		if !ok || info.Name != "Mode" {
			t.Fatalf("RoleMenu = %+v (ok=%v), want Name Mode", info, ok)
		}
	})

	t.Run("MenuBase/explicit_panel_label_wins", func(t *testing.T) {
		open := true
		tt := coreNewTester(func(c *context) {
			m := coreMenuBase(c, &open)
			m.Trigger.Padding(4).Children(func() { coreText(c, "Actions") })
			m.Popup(func(panel *node) {
				panel.Label("File actions")
				m.Item().Children(func() { coreText(c, "Rename") })
			})
		}, 300, 300)
		info, ok := tt.AccessByRole(RoleMenu, "")
		if !ok || info.Name != "File actions" {
			t.Fatalf("RoleMenu = %+v (ok=%v), want Name File actions", info, ok)
		}
	})

	t.Run("MenuBase/chained_panel_label_wins", func(t *testing.T) {
		open := true
		tt := coreNewTester(func(c *context) {
			m := coreMenuBase(c, &open)
			m.Trigger.Padding(4).Children(func() { coreText(c, "Actions") })
			m.Popup(func(panel *node) {
				m.Item().Children(func() { coreText(c, "Rename") })
			}).Label("Document actions")
		}, 300, 300)
		info, ok := tt.AccessByRole(RoleMenu, "")
		if !ok || info.Name != "Document actions" {
			t.Fatalf("RoleMenu = %+v (ok=%v), want Name Document actions", info, ok)
		}
	})

	t.Run("MenuBase/panel_labelled_by_wins", func(t *testing.T) {
		open := true
		tt := coreNewTester(func(c *context) {
			coreColumn(c).Children(func() {
				heading := coreText(c, "Row commands")
				m := coreMenuBase(c, &open)
				m.Trigger.Padding(4).Children(func() { coreText(c, "Actions") })
				m.Popup(func(panel *node) {
					panel.LabelledBy(heading)
					m.Item().Children(func() { coreText(c, "Rename") })
				})
			})
		}, 300, 300)
		info, ok := tt.AccessByRole(RoleMenu, "")
		if !ok || info.Name != "Row commands" {
			t.Fatalf("RoleMenu = %+v (ok=%v), want Name Row commands", info, ok)
		}
	})

	t.Run("PopoverMenuButton/default_and_chained_label", func(t *testing.T) {
		open := true
		tt := coreNewTester(func(c *context) {
			corePopoverMenuButton(c, "Actions", func(m *Menu) {
				m.Item("Open")
			}, PopoverMenuButtonOptions{Open: &open}).Label("File actions")
		}, 300, 300)
		info, ok := tt.AccessByRole(RoleMenu, "")
		if !ok || info.Name != "File actions" {
			t.Fatalf("RoleMenu = %+v (ok=%v), want Name File actions", info, ok)
		}
	})

	t.Run("PopoverMenuButton/panel_option_label_wins", func(t *testing.T) {
		open := true
		tt := coreNewTester(func(c *context) {
			corePopoverMenuButton(c, "Actions", func(m *Menu) {
				m.Item("Open")
			}, PopoverMenuButtonOptions{
				Open: &open,
				Panel: func(panel Element) {
					panel.Label("Custom panel")
				},
			})
		}, 300, 300)
		info, ok := tt.AccessByRole(RoleMenu, "")
		if !ok || info.Name != "Custom panel" {
			t.Fatalf("RoleMenu = %+v (ok=%v), want Name Custom panel", info, ok)
		}
	})

	t.Run("Menu/PopoverMenus", func(t *testing.T) {
		tt := coreNewTester(func(c *context) {
			c.SetMenuPresentation(PopoverMenus)
			coreMenuButton(c, "Sort by", func(m *Menu) {
				m.Item("Name")
			})
		}, 300, 300)
		if err := tt.Click("Sort by"); err != nil {
			t.Fatal(err)
		}
		info, ok := tt.AccessByRole(RoleMenu, "")
		if !ok || info.Name != "Sort by" {
			t.Fatalf("RoleMenu = %+v (ok=%v), want Name Sort by", info, ok)
		}
	})

	t.Run("Toolbar/overflow_menu_button", func(t *testing.T) {
		tt := coreNewTester(func(c *context) {
			coreToolbar(c, func() {
				for _, n := range []string{"Alpha", "Bravo", "Charlie", "Delta"} {
					coreButton(c, n)
				}
				corePopoverMenuButton(c, "Export", func(m *Menu) {
					m.Item("As PDF")
				})
			}).Fill()
		}, 260, 300)
		if err := tt.Click("More"); err != nil {
			t.Fatal(err)
		}
		if err := tt.ChooseMenuItem("Export"); err != nil {
			t.Fatal(err)
		}
		info, ok := tt.AccessByRole(RoleMenu, "")
		if !ok || info.Name != "Export" {
			t.Fatalf("RoleMenu = %+v (ok=%v), want Name Export", info, ok)
		}
	})

	t.Run("ContextMenu/stays_unnamed_unless_labeled", func(t *testing.T) {
		open := true
		tt := coreNewTester(func(c *context) {
			target := coreRow(c).Padding(8).Label("Report").Children(func() { coreText(c, "Report.pdf") })
			m := coreContextMenuBase(c, target, &open)
			m.Popup(func(panel *node) { m.Item().Children(func() { coreText(c, "Open") }) })
		}, 300, 300)
		info, ok := tt.AccessByRole(RoleMenu, "")
		if !ok || info.Name != "" {
			t.Fatalf("ContextMenuBase RoleMenu = %+v (ok=%v), want empty Name", info, ok)
		}

		tt2 := coreNewTester(func(c *context) {
			coreRow(c).Padding(8).Label("Report").Children(func() { coreText(c, "Report.pdf") }).
				PopoverMenu(func(m *Menu) { m.Item("Open") })
		}, 300, 300)
		tt2.RightClick("Report.pdf")
		info2, ok2 := tt2.AccessByRole(RoleMenu, "")
		if !ok2 || info2.Name != "" {
			t.Fatalf("PopoverMenu RoleMenu = %+v (ok=%v), want empty Name", info2, ok2)
		}
	})
}
