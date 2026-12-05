package ui

import (
	"github.com/egoist/mygo/internal/reactive"
	"github.com/egoist/mygo/style"
)

// readList returns the items of a ListValue as they are now.
func readList[T any, V ListValue[T]](v V) []T {
	switch x := any(v).(type) {
	case []T:
		return x
	case func() []T:
		return reactive.Untrack(x)
	case *Signal[[]T]:
		return x.Peek()
	case *Memo[[]T]:
		return reactive.Untrack(x.Get)
	default:
		if get, ok := asyncRead(x).(func() []T); ok {
			return reactive.Untrack(get)
		}
	}
	return nil
}

// selectStyle is the look of a select's button.
func selectStyle() style.Attr {
	return style.Of(buttonStyle.get(), style.Justify(style.SpaceBetween), style.MinWidth(140))
}

// Select returns a drop-down choosing one of options into selected: a
// click on it, or Enter, Space, Up or Down while it has the focus, opens
// the options below it, where the arrows, Home, End and the first letters
// of an option move among them and Enter, Space or a click chooses one;
// Escape closes them, and a press outside closes them and goes no
// further, as the system's pop-up menus do. options is a slice, or a
// function, signal or memo giving one, read as the options open.
//
//	ui.Select(plan, []string{"Free", "Pro", "Team"}).Label("Plan")
//
// The options show above the select where there is no room below it,
// scroll when there are more than the window has room for, and give the
// focus back to the select as they close.
func Select[V ListValue[string]](selected *Signal[string], options V) Element {
	c := cur()
	e := c.e
	sel := SelectBase(selected)
	el := sel.Trigger.baseStyle(selectStyle())
	id := el.id
	Effect(func() {
		v := selected.Get()
		if e.n(id).flags&flagRemoved == 0 {
			e.x(id).value = v
			e.mark(id, dirtyAccess)
		}
	})
	el.Children(func() {
		Text(selected).Style(style.NoWrap(true))
		dropArrow(c)
	})
	sel.Popup(func(panel Element) {
		panel.baseStyle(menuStyle(), overlayMotion(), style.MinWidth(e.n(id).w))
		for _, o := range readList[string](options) {
			sel.Item(o).Label(o).baseStyle(optionStyle()).Children(func() {
				Text(func() string {
					if selected.Get() == o {
						return "✓"
					}
					return ""
				}).Style(style.Width(12), style.NoShrink(true))
				Text(o)
			})
		}
	})
	return el
}

// optionStyle is the look of a select's option: a drawn menu's item,
// highlighted while it has the focus.
func optionStyle() style.Attr {
	hi := menuHiStyle()
	return style.Of(menuRowStyle(), style.Focused(hi))
}

// Combobox returns a field choosing selected among options, as typing
// filters them: the field shows the choice, and what is typed in it shows
// the options matching it below it, those starting with it first; a
// click on the field or Down shows them all, the choice highlighted, and
// the click selects the text for typing to replace it. Up and Down move
// among them, Enter or a click chooses one, Escape closes them, and the
// field shows the choice again as it loses the focus. The field keeps the
// focus while the user types and chooses. options is a slice, or a
// function, signal or memo giving one, which the options follow.
//
//	ui.Combobox(font, fonts).Label("Font")
//
// Assistive technology sees a combo box whose options complete what is
// typed, and reads the option highlighted as the focus is on it.
func Combobox[V ListValue[string]](selected *Signal[string], options V) *TextInputElement {
	c := cur()
	text := NewSignal(selected.Peek())
	input := TextInput(text)
	cb := newCombobox(c, text, input)
	cb.anchorTo(input.Element)
	cb.first, cb.selectAll = true, true
	cb.current = selected.Peek
	input.AutoComplete(AutoCompleteList)
	// What is typed filters the options; the choice is the change.
	input.ed.ownText = true
	cb.chose = func(v string) {
		setByUser(c.e, input.id, selected, v)
		cb.setText(v)
	}
	cb.left = func() { cb.setText(selected.Peek()) }
	cb.themedOptions(func() []string {
		all := readListNow[string](options)
		if f := cb.Filter(); f != "" {
			return matching(all, f)
		}
		return all
	})
	// The choice changed elsewhere shows in the field, unless the user is
	// typing in it to filter, whose text stays until the field loses the
	// focus.
	Watch(selected.Get, func(s, _ string) {
		if cb.typed.Peek() && c.e.focused == input.id {
			return
		}
		cb.setText(s)
	})
	return input
}
