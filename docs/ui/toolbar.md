# Toolbar

<!-- preview toolbar 190 -->

`ui.Toolbar` creates a row of controls, as along the top of a window:
buttons, [toggles](toggle.md), toggle groups, [segmented
controls](segmented.md), [split buttons](split-button.md) and [menu
buttons](menu-button.md), which take no face of their own until hovered. `ui.Spacer` pushes those after it to the
end.

```go
ui.Toolbar(c, func() {
	ui.BackButton(c, app.router)
	ui.ForwardButton(c, app.router)
	ui.ToggleGroup(c, func() {
		ui.Toggle(c, &app.bold, "Bold")
		ui.Toggle(c, &app.italic, "Italic")
	})
	ui.Spacer(c)
	if ui.Button(c, "Share").Clicked() {
		app.share()
	}
}).Label("Format")
```

## Keyboard

A toolbar is one stop of Tab: Left and Right move the focus among its
controls, Home and End to the first and the last, and Tab goes on past it.

## Overflow

Controls that do not fit go, from the last, into a menu at the toolbar's
end, where choosing one clicks it, toggles a toggle, or opens a menu
button's menu.

`Overflow` adds rows that stay in that menu, after the controls that did
not fit. The button shows when either has somewhere to go, so a command
that is never on the bar still has one home. A separator at the start
divides the two, and is left out when every control fits. Choosing one of
these rows runs the function again, where `Chosen` reports it; it does
not click a control. The function also runs while the toolbar is built,
to see whether it adds a row, so keep it to items and `Chosen`.

```go
ui.Toolbar(c, func() {
	if ui.Button(c, "Share").Clicked() {
		app.share()
	}
}).Overflow(func(m *ui.Menu) {
	m.Separator()
	if m.Item("Reset layout").Chosen() {
		app.resetLayout()
	}
})
```

With no `Overflow`, or a function that adds no row, there is no menu
beyond the controls that did not fit, and with room for every control
there is no button.

## Accessibility

Assistive technology sees a toolbar, which `Label` names, holding its
controls.
