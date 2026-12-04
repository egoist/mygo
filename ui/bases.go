package ui

import (
	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/style"
)

// The bases are the widgets without a look, as Base UI's components: an
// element, or the parts of one (…Parts), with the behavior, the keys and
// what assistive technology reads, which the app styles and fills. The
// built-in widgets are their bases with the theme's look: Button is
// ButtonBase with a background, a border and a text. A base that holds a
// label beside something, as a button, a check box, a trigger, an item or
// a tab, is a row, which the app's Style can make a column.

// ButtonBase returns a button without a look: an element that takes the
// focus, which a click, Enter or Space activates (OnClick), and that
// assistive technology sees as a button, named by the texts inside it
// unless Label names it. It is a row centering what it holds. Give it
// children and a Style:
//
//	ui.ButtonBase().Label("Close").OnClick(close).
//		Style(ui.Style{Padding: s.Pad(6), Radius: 6, Hover: &ui.Style{Background: s.Palette.SurfaceHover}}).
//		Children(func() { ui.Icon(xmark) })
func ButtonBase() Element { return buttonBase(here()) }

func buttonBase(c *Context) Element {
	return c.add(kindBox).baseStyle(centeredRow).Focusable().Role(RoleButton)
}

// The bases of what holds a label beside an icon, a check mark or a
// chevron are rows, as they were before 1.0, and a button's centers what
// it holds: a Style the app gives merges over these.
var (
	rowBase     = Style{Direction: style.Horizontal, Align: style.Center}
	centeredRow = Style{Direction: style.Horizontal, Align: style.Center, Justify: style.Center}
)

// CheckboxBase returns a check box without a look: an element that takes
// the focus, whose click, Enter or Space turns checked on and off, which
// is checked for its Checked style and to assistive technology while
// checked is true. It is a row. Draw its box from checked, and give it a
// Label or a text.
//
//	ui.CheckboxBase(agree).Style(ui.Style{Gap: 6}).Children(func() {
//		app.box(agree)
//		ui.Text("I agree")
//	})
func CheckboxBase(checked *Signal[bool]) Element {
	el := here().add(kindBox).baseStyle(rowBase).Focusable().Role(RoleCheckBox).Checked(checked)
	el.OnClick(func() { checked.Set(!checked.Peek()) })
	return el
}

// CheckState is the state of a check box that can be mixed
// (CheckboxStateBase).
type CheckState uint8

const (
	CheckOff CheckState = iota
	CheckOn
	// CheckMixed is neither: some of what the box stands for is checked,
	// as rows of a table under a box selecting them all.
	CheckMixed
)

// CheckboxStateBase returns a check box without a look that can be
// mixed, as a box selecting all the rows of a table, checked when every
// row is and mixed when some are: its click, Enter or Space set state to
// CheckOn, or to CheckOff when it is CheckOn, and assistive technology
// sees it checked, unchecked or mixed. Its Checked style shows while it is
// CheckOn. Follow the change with an Effect or Watch on state.
func CheckboxStateBase(state *Signal[CheckState]) Element {
	c := here()
	e := c.e
	el := c.add(kindBox).baseStyle(rowBase).Focusable().Role(RoleCheckBox).Checked(func() bool { return state.Get() == CheckOn })
	id := el.id
	el.OnClick(func() {
		if state.Peek() == CheckOn {
			state.Set(CheckOff)
		} else {
			state.Set(CheckOn)
		}
	})
	Effect(func() {
		mixed := state.Get() == CheckMixed
		if e.n(id).flags&flagRemoved == 0 {
			x := e.x(id)
			x.states &^= platform.AccessMixed
			if mixed {
				x.states |= platform.AccessMixed
			}
			e.mark(id, dirtyAccess)
		}
	})
	return el
}

// SwitchBase returns a switch without a look: a CheckboxBase that
// assistive technology sees as a switch, on while on is true. Draw its
// track and knob from on.
func SwitchBase(on *Signal[bool]) Element {
	return CheckboxBase(on).Role(RoleSwitch)
}

// SliderBase returns a slider without a look, setting value between lo
// and hi: a press or a drag on it sets the value at the pointer, across
// its width from its start (its right, right to left); while it has the
// focus, the arrows move it by a twentieth of the range (Left lowering
// it, but right to left), Page Up and Page Down by a fifth, Home and End
// to the ends; and assistive technology sees a slider of its range and
// value, which it can set and step. Draw it from value, as with Draw:
//
//	sl := ui.SliderBase(volume, 0, 1).Style(ui.Style{Height: 20, Width: 160})
//	sl.Draw(func(p *ui.Painter, r ui.Rect) { app.drawTrack(p, r, volume.Peek()) })
//	ui.Effect(func() { volume.Get(); sl.Repaint() })
func SliderBase(value *Signal[float64], lo, hi float64) Element {
	c := here()
	el := c.add(kindBox).Focusable().Role(RoleSlider)
	e := c.e
	id := el.id
	set := func(x, w float32) {
		f := float64(max(0, min(x/max(w, 1), 1)))
		value.Set(lo + f*(hi-lo))
	}
	el.OnPointer(func(ev PointerEvent) {
		if (ev.Kind == PointerPress || ev.Kind == PointerMove) && ev.Button == 0 {
			x, w := ev.X, e.n(id).w
			if e.rtlAt(id) {
				// Right to left, it runs from the right.
				x = w - x
			}
			set(x, w)
		}
	})
	el.OnKey(func(k KeyEvent) bool {
		if k.Mods != 0 {
			return false
		}
		step := (hi - lo) / 20
		v := value.Peek()
		switch e.lineKey(id, k.Key) {
		case KeyLeft, KeyDown:
			v -= step
		case KeyRight, KeyUp:
			v += step
		case KeyPageDown:
			v -= step * 4
		case KeyPageUp:
			v += step * 4
		case KeyHome:
			v = lo
		case KeyEnd:
			v = hi
		default:
			return false
		}
		value.Set(max(lo, min(v, hi)))
		return true
	})
	Effect(func() {
		v := value.Get()
		if e.n(id).flags&flagRemoved != 0 {
			return
		}
		x := e.x(id)
		x.min, x.max, x.now = lo, hi, v
		e.mark(id, dirtyAccess)
	})
	return el
}

// TextInputBase returns a one-line text field without a look, editing
// value as TextInput does: the caret, the selection, the keys, the input
// methods and assistive technology's text field, in an element the app
// styles.
func TextInputBase(value *Signal[string]) *TextInputElement {
	c := here()
	el := c.add(kindBox).baseStyle(Style{Cursor: style.CursorText}).Role(RoleTextField)
	ed := newTextEdit(c.e, el.id, value, nil, false)
	editMenu(el, ed)
	return &TextInputElement{Element: el, ed: ed}
}

// TextAreaBase returns a text area without a look, editing value over
// many lines as TextArea does.
func TextAreaBase(value *Signal[string]) *TextAreaElement {
	c := here()
	el := c.add(kindBox).baseStyle(Style{Cursor: style.CursorText}).Role(RoleTextField)
	ed := newTextEdit(c.e, el.id, value, nil, true)
	editMenu(el, ed)
	return &TextAreaElement{Element: el, ed: ed}
}
