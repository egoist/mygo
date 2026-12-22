# Iconify

The iconify plugin shows [Iconify](https://iconify.design)'s icons in
native UI: more than 200,000 icons of 150 sets, as Material Design Icons,
Lucide, Tabler, Phosphor and Heroicons, each by its name. An icon is an
element as `ui.Icon` makes, in the color of the text. It is all Go: no
JavaScript package, and nothing to `mygo.Use`. Pages can use Iconify's
own `iconify-icon` or `@iconify/react`.

[examples/iconify](../../examples/iconify) shows icons bundled and
downloaded:

<!-- app iconify 400 -->

```go
import (
	"github.com/egoist/mygo/plugins/iconify"
	s "github.com/egoist/mygo/style"
)

iconify.Icon("lucide:house")
iconify.Icon("mdi:account").Style(s.Width(24), s.Height(24), s.TextColor(s.Palette.Danger))
```

A name is the set's prefix and the icon's name, as
[Iconify's search](https://icon-sets.iconify.design) shows them:
`lucide:house`, `mdi:account`.

## Icon

`Icon(name)` makes an element that shows the icon as `ui.Icon` shows an
SVG: in the color of the text, which it inherits, as high as the font
size, keeping the icon's aspect ratio, unless its style sizes it. Inside a
button it goes before the label, and `Label` names it for assistive
technology, as [Icon](../ui/icon.md) says.

An icon the app bundled shows at once. Any other is downloaded as it first
shows, while its place stays empty, a square as high as the font size.
The icons a view shows together come in one request a set. One that can't
come (a name Iconify doesn't have, or no network) shows nothing, and its
error is logged once.

## Bundling icons

The `iconify` command bundles icons into the binary, so that they show at
once and offline. Run it with `go generate` in the package that shows
them:

```go
//go:generate go run github.com/egoist/mygo/plugins/iconify/cmd/iconify
```

It finds the names in calls of `iconify.Icon`, `iconify.SVG` and
`iconify.Load` that are string literals, outside the package's tests,
downloads those icons, and writes `iconify_bundle.json` and
`iconify_bundle.go`, which embeds it and adds it as the program starts.
Run it again as the names change, and commit both files. Name icons the
code chooses at run time on the command line:

```sh
go run github.com/egoist/mygo/plugins/iconify/cmd/iconify mdi:home mdi:cog
```

| Flag | What it does |
| --- | --- |
| `-dir` | The package's directory: `.` by default. |
| `-o` | The files' name without extension: `iconify_bundle` by default. |
| `-json` | Reads sets from a copy of [`@iconify/json`](https://www.npmjs.com/package/@iconify/json), as `node_modules/@iconify/json`, instead of the API. |
| `-api` | Asks these hosts of the API, separated by commas. |

## Downloading

Icons downloaded are kept on disk, in `mygo-iconify` of the user's cache
directory, so the next run shows them offline. The API is Iconify's:
`https://api.iconify.design`, then `https://api.simplesvg.com` and
`https://api.unisvg.com` when one doesn't answer. Where none can be
reached, as behind a company's firewall, give your own:

```go
iconify.SetAPI("https://icons.example.com") // a server of your own
iconify.SetClient(&http.Client{Transport: proxied})
iconify.SetCacheDir("") // keep nothing on disk
```

Iconify's [API is open source](https://iconify.design/docs/api/hosting.html),
to host. `iconify.Load(ctx, names...)` downloads icons before a view
shows them, and returns why those it couldn't didn't come.

## SVG

`iconify.SVG(name)` returns the icon as a `*ui.SVG`, for `ui.Image`,
`Painter.Icon` or `SVG.Image`, as for a menu's icon: nil until it is
there, bundled or loaded. Sets of many colors, as `logos` and `twemoji`,
show in their own colors with `ui.Image`:

```go
ui.Image(iconify.SVG("logos:go")).Style(s.Width(76), s.Height(28))
```

An icon whose name a signal holds is made again as it changes:

```go
ui.DynamicOn(name.Get, func(n string) { iconify.Icon(n) })
```

`AddCollection` adds a set of your own in Iconify's JSON, and `Add` one
icon.

Apps that don't import the plugin don't pay for it.
