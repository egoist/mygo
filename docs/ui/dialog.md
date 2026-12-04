# Dialog

<!-- preview dialog 260 -->

`ui.Dialog` shows a modal panel over the dimmed window while a
`*ui.Signal[bool]` is true. Its function receives `panel`, to style or
label, and makes the dialog's content each time it opens; its elements go
when it closes. Clicking outside the panel or pressing Escape sets the
signal to false.

```go
renaming := ui.NewSignal(false)
name := ui.NewSignal("Notes")
rename := func() {
	saveName(name.Peek())
	renaming.Set(false)
}

ui.Button("Rename…").OnClick(func() { renaming.Set(true) })
ui.Dialog(renaming, func(panel ui.Element) {
	panel.Label("Rename")
	ui.Text("Rename").Style(ui.Style{FontWeight: s.Bold})
	ui.TextInput(name).OnSubmit(rename).Label("Name").Focus()
	ui.Row().Style(ui.Style{Gap: 8, Justify: s.End}).Children(func() {
		ui.Button("Cancel").OnClick(func() { renaming.Set(false) })
		ui.PrimaryButton("Rename").OnClick(rename)
	})
})
```

## The keyboard

A dialog keeps the keyboard: as it opens, focus moves to its first
focusable element unless an element inside calls `.Focus()` as it is
made. Tab cycles through the dialog's elements, and shortcuts registered
outside the dialog wait while it is open. Everything behind the dialog is
inert. When the dialog closes, focus returns to the element that had it
before it opened. See [overlays](overlays.md).

To ask about something important with standard buttons and no closing on
an outside click, use an [alert dialog](alert-dialog.md).

## Style

`panel.Style` merges over the dialog's default look (`MinWidth: 280`,
`MaxWidth: 560`, padding, border, radius and shadow):

```go
ui.Dialog(open, func(panel ui.Element) {
	panel.Style(ui.Style{Width: 360, Padding: s.Pad(24), Radius: 16})
	ui.Text("Welcome").Style(ui.Style{FontSize: 20, FontWeight: s.Bold})
})
```

If `panel`'s style includes `Enter` or `Exit`
[transitions](transitions.md), the backdrop fades in and out with it.
`ui.DialogBase(open, fn)` is a dialog without a look: `fn` styles the
backdrop and the panel. The backdrop centers the panel until its style
says otherwise, as a sheet sliding from the bottom does with `Justify:
s.End`, and fades with a panel that has `Enter` or `Exit`, as `Dialog`'s
does:

```go
ui.DialogBase(open, func(backdrop, panel ui.Element) {
	backdrop.Style(ui.Style{Justify: s.End, Background: s.RGBA(0, 0, 0, 0.3)})
	panel.Style(ui.Style{Padding: s.Pad(16), Background: s.Palette.Background, Radius: 16,
		Transition: &ui.Transition{Pose: true}, Enter: &ui.Style{Pose: s.Pose{Y: 40}}, Exit: &ui.Style{Pose: s.Pose{Y: 40}}})
	ui.Text("Share")
})
```

To keep the backdrop from fading, give it `Enter: &ui.Style{}` and
`Exit: &ui.Style{}`.

`Dialog`, `DialogBase` and the other overlays return nothing, as they show
only while their signal is true: style, label or key the panel that `fn`
gets (`panel.Key("share")` for [automation](../plugins/automation.md)).
`fn` runs each time the dialog opens, so its elements, and the signals
and memos made in it, are new each time: keep what must outlast a close,
as a draft, outside it.

## Beyond the window

A dialog draws inside its window and clips to its edges: one opened in a
small flyout is no wider than the flyout. Open a window modal to the
flyout instead, which shows over it and closes with it (see
[a dialog over a flyout](../windows.md#a-dialog-over-a-flyout)).

## Accessibility

Assistive technology sees a dialog (named by `panel.Label`), and nothing
behind it while it shows.
