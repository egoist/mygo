# System controls

The controls plugin shows the system's own controls in native UI: AppKit's
on macOS and UIKit's on iOS, where package `ui` draws its own. Use it where
an app should have exactly the system's look and feel, such as a settings
page on iPhone, or a glass button floating over a list. Where the system has
none of these controls to host (Windows, Linux, Android and browsers), each
function returns package `ui`'s widget, so a view is written once.

```go
import "github.com/egoist/mygo/plugins/controls"

ui.Column(func() {
	controls.Switch(wifi, "Wi-Fi")
	controls.Slider(volume, 0, 1).Label("Volume")
	controls.Segmented(layout, "List", "Grid").Label("Layout")
	controls.DatePicker(due).Label("Due")
	controls.Button("Save", save, controls.ButtonOptions{Look: controls.Prominent})
})
```

There is nothing to `mygo.Use`. Each function makes an element in the view
that calls it, as those of `ui` do, bound to the same signals, and the
control goes with the view. Its size is the control's own where the style
gives none.

| controls | macOS | iOS | Elsewhere |
|---|---|---|---|
| `Button(label, onClick, options...)` | `NSButton` | `UIButton` | `ui.Button`, `ui.PrimaryButton` |
| `Switch(on, label)` | `NSSwitch` | `UISwitch` | `ui.Switch` |
| `Slider(value, lo, hi)` | `NSSlider` | `UISlider` | `ui.Slider` |
| `Segmented(selected, labels...)` | `NSSegmentedControl` | `UISegmentedControl` | `ui.Segmented` |
| `DatePicker(date)` | `NSDatePicker` | `UIDatePicker` | `ui.DateInput` |

`Switch` names its control for assistive technology with its label, and a
button is named by its own. Name the others with `Label`, as above.

`Disabled`, on a control or on what it is in, dims it and takes the pointer
from it.

## Buttons

`ButtonOptions` say how a button looks:

| Field | |
|---|---|
| `Look` | `Standard`; `Prominent`, filled in the accent; `Glass` and `ProminentGlass`, which before macOS 26 and iOS 26 are `Standard` and `Prominent` |
| `Large` | the system's large size |
| `Symbol` | the name of an SF Symbol before the label |
| `IconOnly` | the symbol alone, with the label as its name and, on macOS, its tooltip |

`ui`'s buttons have no SF Symbols: they show the label, with `IconOnly` too.

A glass button shows what the window draws under it. Float it over a list
with a position:

```go
ui.Row().Style(s.Position(s.Absolute), s.Bottom(32), s.Right(24)).Children(func() {
	controls.Button("Compose", compose, controls.ButtonOptions{
		Look: controls.Glass, Symbol: "square.and.pencil", Large: true,
	})
})
```

## Above what the window draws

The controls are views above the window's drawing
([`ui.NativeViewAbove`](../native-modules.md#views-above-the-windows-drawing)):
nothing the window paints in the same layer covers them, while popovers,
menus and dialogs do. Scroll views cut them, and they move with what they
are in.

Each is a view of the system's, which costs more than an element that `ui`
draws. In a long list, use `ui`'s, or show only the rows on screen
(`ui.List`).

For a control that isn't here, or one made of SwiftUI, write a
[native module](../native-modules.md#views).

## Running and building

`mygo dev` and `mygo build` put the controls' library into the app, as with
any native module. `go run` and `go test` don't: there the plugin logs why
once, and shows `ui`'s.

The example is `examples/controls`:

```sh
go run ./cmd/mygo dev examples/controls
go run ./cmd/mygo dev -platform ios examples/controls
```
