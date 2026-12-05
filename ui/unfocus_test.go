package ui

import "testing"

func TestHandleUnfocusSearchField(t *testing.T) {
	var search Handle
	var query, other string
	var window *Context
	left := 0
	tt := NewTester(func(c *Context) {
		window = c
		Column(c).Children(func() {
			field := SearchField(c, &query).Label("Search").Bind(&search)
			if field.Shortcut(0, KeyEscape) && query == "" {
				search.Unfocus()
			}
			if field.FocusLeft() {
				left++
			}
			TextInput(c, &other).Label("Other")
		})
	}, 240, 100)
	search.Focus()
	tt.Frame()
	if active, _ := tt.TextInputActive(); !active {
		t.Fatal("search did not take text input")
	}
	tt.Key(0, KeyEscape)
	if active, _ := tt.TextInputActive(); active || left != 1 {
		t.Fatalf("after Escape: text input active=%t, focus left %d times", active, left)
	}
	tt.Type("discarded")
	if query != "" || other != "" {
		t.Fatalf("typing after Escape changed text to %q or %q", query, other)
	}
	tt.Key(0, KeyTab)
	if !search.Focused(window) {
		t.Fatal("Tab did not return focus to the first field")
	}
	if err := tt.Click("Other"); err != nil {
		t.Fatal(err)
	}
	search.Unfocus()
	tt.Type("kept")
	if other != "kept" {
		t.Fatalf("clearing search focus interrupted another field: %q", other)
	}
}

func TestHandleUnfocusInsideDialog(t *testing.T) {
	var search Handle
	var query string
	open := true
	tt := NewTester(func(c *Context) {
		Button(c, "Behind")
		DialogBase(c, &open, func(_ Element, panel Element) {
			panel.Children(func() {
				Button(c, "Within")
				TextInput(c, &query).Bind(&search).AutoFocus()
			})
		})
	}, 320, 200)
	if active, _ := tt.TextInputActive(); !active {
		t.Fatal("expected the dialog's text input to have focus")
	}
	search.Unfocus()
	tt.Frame()
	if !tt.Focused("Within") {
		t.Fatal("the dialog did not move focus to a control inside it")
	}
}

func TestHandleUnfocusWindow(t *testing.T) {
	var group Handle
	var a, b *Context
	var firstText, secondText string
	first := NewTester(func(c *Context) {
		a = c
		Column(c).Bind(&group).Children(func() {
			TextInput(c, &firstText).AutoFocus()
		})
	}, 160, 60)
	second := NewTester(func(c *Context) {
		b = c
		Column(c).Bind(&group).Children(func() {
			TextInput(c, &secondText).AutoFocus()
		})
	}, 160, 60)
	if !group.FocusWithin(a) || !group.FocusWithin(b) {
		t.Fatal("expected a focused descendant in both windows")
	}
	group.Unfocus(a)
	if !first.FramePending() {
		t.Fatal("unfocusing between builds did not request a frame")
	}
	first.Frame()
	if group.FocusWithin(a) || !group.FocusWithin(b) {
		t.Fatal("unfocusing one window changed the wrong binding")
	}
	first.rt.close()
	group.Unfocus()
	second.Frame()
	if group.FocusWithin(b) {
		t.Fatal("the closed window prevented unfocusing the remaining one")
	}
}
