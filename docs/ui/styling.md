# Styling and themes

Every element's visual appearance and layout live in one value, `ui.Style`,
set with `Element.Style`. The values of its fields live in package `style`
(imported as `s`):

```go
import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var card = ui.Style{
	Padding:     s.Pad(18),
	Gap:         12,
	Radius:      10,
	Background:  s.Palette.Background,
	BorderWidth: 1,
	BorderColor: s.Palette.Border,
	Shadow:      s.Shadow{Y: 1, Blur: 3, Color: s.RGBA(0, 0, 0, 0.06)},
}

ui.Column().Style(card).Children(func() {
	// ...
})
```

The zero value of every field in `ui.Style` means **not set**, so a style
literal names only what it sets. Merge styles with `Style.With(override)`
or `ui.Styles(a, b, c)`:

```go
var activeCard = card.With(ui.Style{BorderColor: s.Palette.Accent})
```

`Element.Style` merges the same way: each call merges over the ones
before it, so a component can return a styled element and its caller
can add to it:

```go
card("Sales", body).Style(ui.Style{Width: 340}) // still a card, 340 wide
```

A dynamic style (below) is a layer of its own: as it changes, it stays
over the calls before it and under the ones after it.

Each window interns distinct `ui.Style` values, so thousands of elements
using the same style share one copy.

## Dynamic styles

`Element.Style` accepts a `ui.Style`, or a `func() ui.Style`,
`*ui.Signal[ui.Style]` or `*ui.Memo[ui.Style]`. When a dynamic style
changes, the engine diffs it field by field and marks only what changed:
a color change only repaints, a width change lays out, and a font size
change reshapes text.

```go
ui.Box().Style(func() ui.Style {
	if online.Get() {
		return dot.With(ui.Style{Background: s.Palette.Success})
	}
	return dot
})
```

## Box and text properties

- **Background and border:** `Background`, `BorderWidth`, `BorderColor`,
  `Radius` (drawn with continuous curves on macOS, circular arcs
  elsewhere), or `Corners: s.Round(tl, tr, br, bl)` for corners of their
  own. Borders sit inside the element's size (`border-box`).
- **Borders of their own width on each side:** `Borders: s.Pad(0, 0, 1, 0)`
  (a line below a header) over `BorderWidth`, as CSS's `border-width`
  with four values; a side of width 0 draws nothing.
  `BorderStyle: s.Dashed` draws dashes about three times as long as the
  side is wide, with a dash at both ends; `s.Solid` is the default.
- **Gradients:** `Gradient` paints a `*ui.LinearGradient`,
  `*ui.RadialGradient`, `*ui.ConicGradient` or `*ui.Stripes` in place of
  the background (stripes over it), and `BorderGradient` the border (see
  [Gradients, shadows and corners](#gradients-shadows-and-corners)).
- **Shadow:** `Shadow: s.Shadow{X, Y, Blur, Spread, Color, Inset}`, and
  more in `Shadows: &s.Shadows{…}`, painted after it.
- **Clip:** `ClipInset: s.Inset{Top, Right, Bottom, Left, Percent, Radius}`
  clips the element and its children to its box inset, as CSS's
  `clip-path: inset()`; what it hides takes no clicks.
- **Opacity:** `Opacity: s.Frac(0.5)` (`0` to `1`; unset is opaque)
  fades the element and what is inside it as one, as CSS's opacity:
  children overlapping one another or the element's background show as
  one image at that opacity, not each through the others.
- **Pose:** `Pose: s.Pose{X, Y, XPercent, YPercent, Scale, Rotate, OriginX, OriginY}`
  moves, scales and turns the element at paint time without affecting
  layout (see [Motion](motion.md#poses)).
- **Cursor:** `Cursor` takes any `s.Cursor...` value (`s.CursorPointer`,
  `s.CursorText`, `s.CursorGrab`, `s.CursorGrabbing`, `s.CursorMove`,
  `s.CursorResizeEW`, `s.CursorResizeNS`, `s.CursorResizeColumn`,
  `s.CursorResizeRow`, `s.CursorNotAllowed`, `s.CursorCrosshair`,
  `s.CursorNone`, `s.CursorProgress`, `s.CursorWait`, `s.CursorHelp`,
  `s.CursorCell`, `s.CursorZoomIn`, `s.CursorZoomOut`, `s.CursorAllScroll`,
  `s.CursorNoDrop`, …).
- **Text (inherited by descendants):** `Font`, `FontSize`, `FontWeight`
  (`s.Thin` 100, `s.Light` 300, `s.Regular` 400, `s.Medium` 500,
  `s.Semibold` 600, `s.Bold` 700, `s.Black` 900), `Italic`, `TextColor`,
  `LineHeight` (multiple of `FontSize`), `LetterSpacing`, `TextAlign`
  (`s.Start`, `s.Center`, `s.End`), `NoWrap`, `Underline`, `Strikethrough`.
  `MaxLines` clamps a single text element with `"…"` and is not inherited.

Layout properties (`Width`, `Height`, `Padding`, `Gap`, `Align`,
`Justify`, `Overflow`, `Position`, …) are documented in
[Layout](layout.md).

## Gradients, shadows and corners

A gradient is a value of its own, held by pointer: make it once, as a
package variable, as the styles of states are. `ui.Style` stays a value
that compares, so that a style that does not change costs nothing.

```go
var sunset = &ui.LinearGradient{Angle: 135, Oklab: true, Stops: []ui.GradientStop{
	{Color: s.Hex("#f97316"), At: 0},
	{Color: s.Hex("#db2777"), At: 1},
}}

var card = ui.Style{
	Gradient: sunset,
	Corners:  s.Round(16, 16, 4, 4),
	Shadows: &s.Shadows{
		{Y: 1, Blur: 2, Color: s.RGBA(0, 0, 0, 0.12)},
		{Y: 8, Blur: 24, Color: s.RGBA(0, 0, 0, 0.08)},
		{Y: 1, Color: s.RGBA(255, 255, 255, 0.5), Inset: true},
	},
}
```

- `ui.LinearGradient` runs along `Angle` (CSS's: 0 up, 90 to the right)
  from `From` to `To`, or through `Stops`; `ui.RadialGradient` spreads
  from `Center` (a fraction of the box) to `Radius` DIPs, or to the
  farthest corner; `ui.ConicGradient` turns around `Center` from `Angle`.
  `Oklab: true` mixes their colors in Oklab, as CSS's `in oklab`.
- `ui.Stripes{Color, Width, Gap, Angle}` paints stripes over the
  background, as a progress bar's.
- `BorderGradient` paints the border with a gradient, over the
  background, which keeps its own.
- Outer shadows paint under the background, inner ones (`Inset: true`)
  over it, inside the border, each over those before it.

## Masks, layers and blur

- `Element.Mask(layers...)` shows the element as much as the alpha of its
  masks, as CSS's `mask`: each `ui.Mask` a gradient (`Image`) across its
  box (`ui.MaskBorderBox`, `ui.MaskPaddingBox` or `ui.MaskContentBox`),
  composited with those under it (`ui.MaskAdd`, `ui.MaskSubtract`,
  `ui.MaskIntersect`, `ui.MaskExclude`), the first over the others. One
  gradient across the border box masks as it paints; layers make a mask
  once for each size.

```go
var fadeOut = &ui.LinearGradient{Angle: 180, From: s.RGB(0, 0, 0), To: s.Transparent}

ui.ScrollView().Mask(ui.Mask{Image: fadeOut})
```

- `Element.Cache()` keeps what the element paints, with its children, in
  a bitmap of the GPU that frames draw as one image, as Flutter's
  `RepaintBoundary`: for a still subtree that costs much to paint, near
  something that changes. Its pose and opacity move the bitmap; it renders
  again only as what is inside it changes, or as its pose scales it, at
  the size it shows at (in steps while an animation scales it), so that
  it stays sharp.
- `Element.Blur(sigma)` blurs the element and its children by `sigma`
  DIPs, as CSS's `filter: blur()`, from a bitmap of them as `Cache` keeps:
  a blur a signal or a transition moves blurs that bitmap again, without
  painting what is inside.

## Interactive states

Interactive states are fields on `ui.Style` merged over the base style
while they apply: `FocusWithin`, `Hover`, `Pressed`, `Focused`,
`FocusVisible`, `Disabled`, `Checked`, `Invalid`, each over those before
it. They require no bindings or event handlers:

```go
var pill = ui.Style{
	Padding:    s.Pad(6, 14),
	Radius:     999,
	Background: s.Palette.Surface,
	Hover:      &ui.Style{Background: s.Palette.SurfaceHover},
	Pressed:    &ui.Style{Background: s.Palette.SurfacePressed},
	Disabled:   &ui.Style{Opacity: s.Frac(0.45)},
}
```

`Focused` applies however the element got the focus; `FocusVisible`
applies only while the keyboard (or assistive technology) gave it, as
CSS's `:focus-visible`, merged over `Focused`. Use it for a ring or a
highlight that shows as Tab reaches the element but not as a click does:

```go
var swatch = ui.Style{
	Radius:       6,
	FocusVisible: &ui.Style{BorderWidth: 2, BorderColor: s.Palette.Focus},
}
```

`FocusWithin` applies while the element or anything inside it has the
focus, as CSS's `:focus-within`, whether a click or Tab gave it: a
field's frame lit while its input is typed in.

### Group states

To style an element by the state of an element around it, make the
outer element a group with `Element.Group()`, and give the inner one
`GroupHover`, `GroupPressed` or `GroupFocusWithin`, as Tailwind's
`group` and `group-hover:`. A row's actions that show while the row is
hovered, or while the keyboard is inside it:

```go
var (
	row     = ui.Style{Direction: s.Horizontal, Align: s.Center, Gap: 6, Padding: s.Pad(4, 8)}
	actions = ui.Style{
		Opacity:          s.Frac(0),
		GroupHover:       &ui.Style{Opacity: s.Frac(1)},
		GroupFocusWithin: &ui.Style{Opacity: s.Frac(1)},
		Transition:       &ui.Transition{Opacity: true, Animation: ui.Animation{Duration: 120 * time.Millisecond}},
	}
)

ui.For(files, fileKey, func(f *File) {
	ui.Row().Group().Style(row).Children(func() {
		ui.Text(f.Name).Style(ui.Style{Grow: 1})
		ui.Row().Style(actions).Children(func() {
			ui.Button("Rename").OnClick(func() { rename(f) })
			ui.Button("Delete").OnClick(func() { remove(f) })
		})
	})
})
```

- `GroupHover` applies while the pointer is over the group: over its own
  room or over anything inside it. A group follows the pointer over its
  whole box, as an element with a `Hover` style does.
- `GroupPressed` applies while the group, or something inside it, is
  pressed, by the pointer or by Space on a focused button, as CSS's
  `:active`.
- `GroupFocusWithin` applies while the group, or something inside it, has
  the focus.
- An element follows the **nearest** group around it, so groups nest: a
  card's footer follows the card, and a row inside the card follows the
  row. (Tailwind's unnamed `group-hover:` matches any hovered ancestor
  group, which is why it also has named groups; following the nearest
  makes names unnecessary.) An element's own group styles do not follow
  itself, even if it is a group: they follow the group around it.

The group's states merge first and the element's own over them, so the
whole order is `GroupFocusWithin`, `GroupHover`, `GroupPressed`,
`FocusWithin`, `Hover`, `Pressed`, `Focused`, `FocusVisible`, `Disabled`,
`Checked`, `Invalid`: a button that darkens on its own `Hover` still
darkens inside a hovered row.

Group states cost what the element's own states cost: no binding runs,
and a change of the group's state restyles only the elements inside it
that have group styles, which each group keeps a list of as they mount,
move and unmount. See [What a style change costs](performance.md#what-a-style-change-costs).
Prefer them to `OnHover` with a signal and a style function, which run a
binding per change and build a whole style each time.

Built-in widgets set their own base style underneath yours, so
`ui.Button("Save").Style(pill)` merges over the button's defaults. When
writing a reusable component of your own, set its defaults with
`Element.BaseStyle` so callers can override them with `Element.Style`.

The styles of states merge field by field too, yours over the widget's,
as the base fields do. A `ui.Link` is underlined on hover; giving it a
hover color keeps the underline:

```go
ui.Link("Docs", url).Style(ui.Style{Hover: &ui.Style{TextColor: s.Palette.Text}})
```

An empty state style takes the widget's away: `Hover: &ui.Style{}` gives
a link no hover look, and `Enter: &ui.Style{}, Exit: &ui.Style{}` keeps a
menu from moving as it opens and closes. `Enter` and `Exit` merge as the
states do.

## Colors

Create colors with package `style`:

- `s.RGB(r, g, b)` and `s.RGBA(r, g, b, alpha)`.
- `s.Hex("#2563eb")` (accepts `#rgb`, `#rgba`, `#rrggbb`, `#rrggbbaa`;
  panics on invalid input) and `s.ParseHex(str)` (returns an error).
- `s.Transparent` (an explicitly set transparent color, distinct from the
  zero `s.Color{}`).
- `c.Alpha(a)` scales alpha while preserving theme tokens.
- `c.Mix(other, t)` mixes two colors in sRGB, and `c.MixOklab(other, t)`
  in Oklab, as CSS's `color-mix(in oklab)`: brighter between saturated
  colors.
- `c.Over(base)` paints `c` over `base` as the renderers blend them
  (source-over): `s.RGBA(0, 0, 0, 0.06).Over(card)` is the opaque color
  a translucent hover shows as over the card. Over a translucent base,
  the result is as opaque as the two together.
- `s.Oklch(l, c, h)` and `s.P3(r, g, b)` make colors that reach beyond
  sRGB, as CSS's `oklch()` and `color(display-p3)`. A window whose screen
  shows a wide gamut (a Mac's Display P3) draws them as they are, on the
  GPU, in fills, borders, shadows, gradients, text and shaders' uniforms;
  elsewhere, and on the CPU, they draw as their nearest sRGB colors.

### Theme tokens and adaptive pairs

- **`s.Palette`** names the 20 colors of the active theme: `Background`,
  `Surface`, `SurfaceHover`, `SurfacePressed`, `Border`, `Text`,
  `TextMuted`, `Accent`, `AccentHover`, `AccentPressed`, `AccentText`,
  `Danger`, `Warning`, `Success`, `Selection`, `Focus`, `Scrollbar`,
  `BorderStrong`, and `Inverse` with `InverseText`: the theme turned over,
  dark in a light theme and light in a dark one, as tooltips and toasts
  stand out from what they are over.
- **`s.LightDark(light, dark)`** creates an adaptive color that resolves
  to `light` in light themes and `dark` in dark themes at paint time,
  without bindings (define pairs once as package variables; up to 224
  distinct pairs are tracked):

```go
var calloutBg = s.LightDark(s.Hex("#fef3c7"), s.Hex("#422006"))
```

A pair mixes on each side: `calloutBg.Mix(s.Hex("#ffffff"), 0.2)` is
another pair, of the light color mixed and of the dark one (mix it once,
too), and `Over` paints a pair over a color, or a color over a pair, on
each side the same way. A `s.Palette` token has no color of its own to
mix: resolve it first.

Both `s.Palette` tokens and `s.LightDark` pairs resolve automatically in
`ui.Style` and `ui.Painter`. When custom code needs concrete RGBA values,
call `theme.Resolve(c)`:

```go
rgba := c.Theme().Resolve(s.Palette.Accent)
```

## Materials and effects

- `Element.Material(m)` (or `Element.MaterialFunc(fn)` for reactive
  materials) paints a `ui.Material` in place of `Background`, under the
  border — for example, [Liquid Glass](../plugins/glass.md).
- `Element.NativeGlass(spec)` requests system glass where supported
  (`c.NativeGlassSupported()`).
- `Element.Effect(fx)` renders the element and its children through a GPU
  shader effect (see [Shaders](shaders.md)).
- `Element.Mask`, `Element.Cache` and `Element.Blur` (see
  [Masks, layers and blur](#masks-layers-and-blur)).

## Themes and preferences

By default, every window follows the system's light or dark appearance
using `ui.LightTheme()` and `ui.DarkTheme()`. Customize the theme on
`c := ui.Current()`:

```go
c := ui.Current()
t := *ui.LightTheme()
t.Accent = s.Hex("#7c3aed")
t.AccentHover = s.Hex("#6d28d9")
t.AccentPressed = s.Hex("#5b21b6")
t.Radius = 8
c.SetTheme(&t)
```

- `c.Theme()` returns the window's active `*ui.Theme`.
- `c.SetTheme(t)` locks the window to `t`; `c.SetTheme(nil)` resumes
  following the system appearance.
- `c.SetThemes(light, dark)` follows the system's light/dark setting with
  your own pair of themes (`c.SetThemes(nil, nil)` resets to defaults).
- `ui.Theme` holds `Dark`, the 20 palette colors, `Radius`, `FontSize`,
  `Font`, `Spacing`, `FocusRingWidth`, `FocusRingOffset`,
  `ScrollbarWidth`, `ScrollbarStyle` and `TooltipDelay` (default `0.6s`;
  negative shows immediately).
- `Theme.Space(n)` returns `n` units of the theme's `Spacing` (4 DIPs by
  default), and `Theme.Rem(n)` `n` times its `FontSize`, as CSS's `rem`,
  to size an app's own elements in step: a theme with a larger
  `Spacing` spaces them out. The built-in widgets follow the window's
  theme's `Spacing` too: their paddings, gaps and sizes, made for 4,
  scale with it (3 compact, 5 roomy), as do the base styles of your own
  components (`Element.BaseStyle`). What `Style` sets stays as it is.

```go
t := ui.Current().Theme()
ui.Column().Style(ui.Style{Gap: t.Space(2), Padding: s.Pad(t.Space(4))})
ui.Icon(star).Style(ui.Style{Width: s.Px(t.Rem(1.25))})
```

- `ScrollbarStyle` styles the window's scroll bars (see
  [Scroll view](scroll.md#scroll-bars)).
- Keyboard-focused controls automatically draw a focus ring in
  `Theme.Focus`, `Theme.FocusRingWidth` DIPs wide (2 by default) and
  `Theme.FocusRingOffset` DIPs outside their edge (1); see [Custom
  widgets](custom-widgets.md#focus-rings-and-disabled-looks) for an
  element's own.

`c.Preferences()` (and `p.Preferences()` inside `Draw`) returns the
desktop's accessibility preferences, which the window tracks live:

- `ReduceMotion`: the user prefers less motion (see [Motion](motion.md)).
- `ReduceTransparency`: the user prefers opaque surfaces over translucent
  materials.
- `HighContrast`: the user prefers higher contrast.
- `Accent`: the system's accent color, unset where it has none.
- `TextScale`: how much larger the user wants text, 1 by default (the
  text size settings of Windows and GNOME).
- `Pointer` and `AnyPointer`: how accurate the primary pointer and the
  most accurate one are (`PointerFine`, `PointerCoarse`, `PointerNone`),
  as CSS's `pointer` and `any-pointer`; `Hover()` and `AnyHover()` tell
  whether they hover, as a mouse does and a finger does not.

While the app sets no theme of its own, the window's theme follows them:
the accent, stronger borders under `HighContrast`, and text `TextScale`
times larger. A theme of your own follows them with
`Theme.WithPreferences`, and takes an accent of your choice, with its
hover and pressed shades and the text on it, with `Theme.WithAccent`:

```go
ui.Effect(func() {
	c.SetTheme(brand.WithPreferences(c.Preferences()))
})
```

A window not taking the keyboard draws the accent in
`Theme.InactiveAccent` (see [Windows](windows.md#active-hidden-and-region)).

### Themes for part of a view

`ui.Themed(t)` shows what it holds in the theme `t` rather than the
window's: a column whose `s.Palette` colors resolve in `t`, whose texts
take `t`'s `Font`, `FontSize` and `Text`, and which paints `t`'s
`Background` unless styled otherwise (`s.Transparent` keeps what is
behind it). `c.Theme()` returns `t` while its elements are made and
`p.Theme()` while they paint, and the popovers, menus, tooltips, dialogs
and popups opened from inside it take `t` too. It takes a `*ui.Theme`,
or a function, signal or memo giving one, which it follows; `nil` keeps
the theme around it. In a window not taking the keyboard, its accent
fades to `t`'s `InactiveAccent`, as the window's does (`p.Theme()` is
then that faded copy). A theme picker previews both looks side by side:

```go
ui.Row().Style(ui.Style{Gap: 12}).Children(func() {
	for _, t := range []*ui.Theme{ui.LightTheme(), ui.DarkTheme()} {
		ui.Themed(t).Style(ui.Style{Grow: 1, Padding: s.Pad(16), Gap: 8, Radius: 8}).Children(func() {
			ui.Text("Preview")
			ui.Button("OK")
		})
	}
})
```
