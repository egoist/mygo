package ui

import (
	"github.com/egoist/mygo/internal/l10n"
	"github.com/egoist/mygo/style"
)

// SplitButtonParts are the parts of a split button (SplitButton,
// PrimarySplitButton): Group joins Button, which does the action, and
// Arrow, which opens a menu of related actions.
type SplitButtonParts struct {
	// Group holds the two segments and draws the face and the border they
	// share: Disabled on it disables both, Label names it, and its style
	// lays it out among its siblings as a button's does.
	Group Element
	// Button is the leading segment, which does the action: OnClick
	// runs it, from a click or Enter or Space while it has the focus.
	Button Element
	// Arrow is the trailing segment, showing a chevron: Menu gives it
	// the menu, or PopoverMenuButton one drawn in the window. Assistive
	// technology names it More options until its Label names it
	// otherwise.
	Arrow Element
}

// splitLooks are the looks of split buttons, under the app's.
type splitLooks struct{ group, primary, segment, primarySegment, line, primaryLine style.Attr }

var splitLooksMade *splitLooks

func splitLooksOf() *splitLooks {
	return looks(&splitLooksMade, func() *splitLooks {
		group := style.Of(
			style.Direction(style.Horizontal), style.Align(style.Stretch), style.NoShrink(true), style.Radius(6),
			style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border),
			style.Disabled(style.Opacity(0.45)),
		)
		segment := style.Of(
			style.Direction(style.Horizontal), style.Align(style.Center), style.Justify(style.Center), style.Gap(6), style.Padding(6, 14),
			style.Radius(5), style.NoWrap(true),
			style.Hover(style.Background(style.Palette.SurfaceHover)),
			style.Pressed(style.Background(style.Palette.SurfacePressed)),
			style.Disabled(style.Opacity(0.45)),
		)
		return &splitLooks{
			group: group,
			// Without a border, as PrimaryButton.
			primary: style.Of(group,
				style.Background(style.Palette.Accent), style.BorderWidth(0), style.TextColor(style.Palette.AccentText)),
			segment: segment,
			primarySegment: style.Of(segment,
				style.Hover(style.Background(style.Palette.AccentHover)),
				style.Pressed(style.Background(style.Palette.AccentPressed))),
			line:        style.Of(style.Width(1), style.NoShrink(true), style.Background(style.Palette.Border)),
			primaryLine: style.Of(style.Width(1), style.NoShrink(true), style.Background(style.Palette.AccentText.Alpha(0.35))),
		}
	})
}

// SplitButton returns a button joined to an arrow that opens a menu of
// related actions, as Save beside Save As…: one control drawn as Button
// is, with the face and the border its two segments share and a line
// between them, each lighting up apart as the pointer hovers and presses
// it. Button, its leading segment, shows label and does the action; give
// Arrow, its trailing segment, the menu with Menu, or with
// PopoverMenuButton for one MyGo draws in the window, which opens below
// the arrow as a menu button's does:
//
//	save := ui.SplitButton("Save")
//	save.Button.OnClick(app.save)
//	save.Arrow.Menu(func(m *ui.Menu) {
//		m.Item("Save As…").OnClick(app.saveAs)
//	})
//
// It is one stop of Tab, and Left and Right move the focus between its
// segments. Enter and Space click Button while it has the focus, and open
// the menu while Arrow has it, as do Up and Down; Alt+Down opens it from
// Button too. Assistive technology sees a group of a button and a menu
// button, named More options until Arrow's Label names it, expanded while
// its menu shows. Disabled on Group disables the whole control, and on
// Button the action alone, leaving the menu. PrimarySplitButton is one in
// the accent color.
func SplitButton(label string) SplitButtonParts {
	return splitButton(cur(), label, false)
}

// PrimarySplitButton returns a split button (SplitButton) in the accent
// color, for the main action, as PrimaryButton is.
func PrimarySplitButton(label string) SplitButtonParts {
	return splitButton(cur(), label, true)
}

func splitButton(c *Context, label string, primary bool) SplitButtonParts {
	e := c.e
	l := splitLooksOf()
	group, segment, line := l.group, l.segment, l.line
	if primary {
		group, segment, line = l.primary, l.primarySegment, l.primaryLine
	}
	g := c.add(kindBox).baseStyle(group).Role(RoleGroup)
	id := g.id
	p := SplitButtonParts{Group: g}
	g.Children(func() {
		p.Button = c.add(kindBox).baseStyle(segment).Focusable().Role(RoleButton).Label(label)
		p.Button.Children(func() { Text(label) })
		c.add(kindBox).baseStyle(line)
		p.Arrow = c.add(kindBox).baseStyle(segment, style.Padding(6, 7, 6, 8)).Focusable().Role(RoleButton).
			Label(l10n.MoreOptions())
		p.Arrow.Children(func() { chevron(c, chevronDown) })
	})
	e.roveIn(id)
	arrow := p.Arrow.id
	// Alt+Down opens the menu from Button, as on a menu button.
	p.Button.OnKey(func(k KeyEvent) bool {
		if k.Key != KeyDown || k.Mods != Alt {
			return false
		}
		if x := e.ext[arrow]; x != nil && x.onKey != nil && e.n(arrow).flags&(flagDisabled|flagRemoved) == 0 {
			return x.onKey(KeyEvent{Key: KeyDown})
		}
		return false
	})
	g.OnKey(func(k KeyEvent) bool {
		switch k.Key {
		case KeyLeft, KeyRight, KeyHome, KeyEnd:
			return e.groupKey(id, k, false)
		}
		return false
	})
	return p
}
