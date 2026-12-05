---
title: Introducing MyGo 1.0 beta
description: MyGo 1.0 is in beta, with native UI rebuilt on views that run once and signals, Linux on GTK 4 and Vulkan, and phones on the same new engine.
date: 2026-12-04
category: Releases
cover: "1.0"
author:
  name: EGOIST
  github: egoist
---

Today we are releasing the first beta of MyGo 1.0. MyGo is a framework for
desktop apps in Go: one small binary for macOS, Windows and Linux, whose
windows show either a web page in the webview the system already has, or
native UI that MyGo draws itself on the GPU, from Go alone.

1.0 is the release where the second half of that sentence grows up. The
native UI toolkit, package `ui`, has a new engine: views run once, state
lives in signals, and a change updates only the properties that read it.
Around it, Linux moves to GTK 4 with a Vulkan renderer, phones get the new
engine too, and everything you already use, from typed IPC to installers
and signed updates, carries over.

There is a lot in this release, so the sections below cover the headlines
and link to the guides for the rest.

## Why a new engine

Before 1.0, a view in MyGo was a function that ran on every frame. That
model, immediate mode, is easy to start with: you write plain Go, an `if`
is an `if`, and the window always shows what the code says.

It also has a cost that grows with the app. Every frame rebuilt the whole
tree, even when the only thing that changed was one number. Keeping state
across frames needed keys and handles, and anything that should outlive a
frame, from a text field's selection to an animation, had to be found
again each time. We optimized it a long way, and the ceiling stayed where
it was.

So we rebuilt it. In 1.0 a view **runs once**, when the window opens, and
makes elements that last as long as they are shown. What changes is bound
to signals, and when a signal changes, only the properties that read it
run again; only what they change is laid out and painted. A window at rest
does no work at all.

## Views that run once

Here is a counter in 1.0:

```go
var page = ui.Style{
	Width: s.Fill, Height: s.Fill,
	Align: s.Center, Justify: s.Center, Gap: 12,
}

var big = ui.Style{FontSize: 40, FontWeight: s.Bold}

func counter() {
	n := ui.NewSignal(0)
	ui.Column().Style(page).Children(func() {
		ui.Textf("%d", n).Style(big)
		ui.Button("Reset").
			Disabled(func() bool { return n.Get() == 0 }).
			OnClick(func() { n.Set(0) })
		ui.PrimaryButton("Increment").OnClick(func() {
			n.Update(func(v int) int { return v + 1 })
		})
	})
}

func main() {
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title:   "Counter",
			Content: ui.View(counter),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
```

`counter` runs once. `ui.Textf("%d", n)` follows the signal `n`, and the
Reset button's `Disabled` follows whatever its function reads. Clicking
Increment changes `n`, which updates one text and one button, and nothing
else runs.

A property takes a value, or a signal, a memo or a function giving one, so
the same call reads as a constant or as a binding. Structure that changes
is an element too: `ui.Show` shows one branch or another, `ui.For` keeps a
row per item by its key, and `ui.Dynamic` runs plain Go again when what it
read changes:

```go
ui.For(files, func(f File) string { return f.Path }, func(f File) {
	ui.Row().Style(fileRow).Children(func() {
		ui.Icon(f.Icon)
		ui.Text(f.Name)
	})
})
```

The reactive core follows SolidJS 2's model: fine-grained signals and
memos, the changes of a handler applied together, and signals written in
event handlers and watches, where MyGo can tell which change caused which. To
learn more, check out the [views guide](../../docs/ui/views.md).

## One `ui.Style` value

The old `ui` had hundreds of fluent style methods. 1.0 has one value,
`ui.Style`, whose fields take their values from package `style`:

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

A style is plain data: declare it once, share it between elements, and
merge it with others. Interactive states are fields, not event handlers, and
a `Transition` field animates what changes between them. Calls of `Style`
merge over the ones before them, so a component's defaults and an app's
overrides compose without surprises. To learn more, check out the [styling
guide](../../docs/ui/styling.md).

## Data, loading and errors

Work that would block the main thread, such as a request, a query or a
file, belongs in an async value. `ui.NewAsync` reads its inputs on the main
thread, fetches on a goroutine, cancels the fetch when the inputs change or
the view goes, and hands the result back to be read like a memo.
`ui.Loading` and `ui.Errored` are boundaries around the part of a view that
reads it:

```go
ui.Errored(func(err error, reset func()) {
	ui.Text(err.Error())
	ui.Button("Retry").OnClick(reset)
}, func() {
	ui.Loading(func() {
		ui.Text("Loading…")
	}, func() {
		user := ui.NewAsync(userID.Get, fetchUser)
		ui.Text(func() string { return user.Get().Name })
	})
})
```

There is no `if loading` to write. A view reads the value as if it were
there, and the boundaries show what to show while it is not. When the key
changes, the old value stays on screen until the new one lands, and
`ui.IsPending` says that one is on its way. To learn more, check out the
[data guide](../../docs/ui/data.md).

<!-- preview data 220 -->

## Tested without a window

Views run in a plain `go test`, without a window, a GPU or a display.
`ui.NewTester` clicks, types and scrolls, reads the texts and what a screen
reader would announce, and counts the work each change does:

```go
func TestCounter(t *testing.T) {
	count := ui.NewSignal(0)
	tt := ui.NewTester(func() {
		ui.Column().Children(func() {
			ui.Textf("%d", count)
			ui.Button("Increment").OnClick(func() {
				count.Update(func(n int) int { return n + 1 })
			})
		})
	}, 320, 240)
	if err := tt.Click("Increment"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("1") {
		t.Errorf("texts %q", tt.Texts())
	}
}
```

Because the engine knows which binding reads which signal, a test can also
check that a click updated one text and nothing more, so a regression in
performance fails like any other bug. To learn more, check out the
[testing guide](../../docs/ui/testing.md).

## A complete toolkit

The new engine carries everything the old one had, and every widget was
ported to it rather than wrapped: buttons, fields and forms, menus,
popovers and dialogs, virtualized lists, tables, trees and grids, a code
editor and a diff viewer, rich text editing, Markdown that streams in,
charts, video, drag and drop, springs and transitions, shaders written in
Go's syntax, and Liquid Glass on every platform with the glass plugin.

Text editing works with input methods on every platform. VoiceOver,
Narrator, NVDA and Orca read and act on native UI as they do on other apps.
Interfaces lay out from the right for Arabic and Hebrew. The same views run
in browsers, compiled to WebAssembly and drawn with WebGL 2, which is how
every component in [the docs](../../docs/ui/README.md) runs live on its page.

And apps pay only for what they use. The counter above, built for release,
is **9.1 MB** on macOS, down from 10.2 MB in 0.11, and a window of native UI
starts no webview and no second process.

## Linux on GTK 4 and Vulkan

On Linux, MyGo 1.0 moves to GTK 4.14 and WebKitGTK 6.0. Native UI draws
with Vulkan where the system has a driver, and hands its frames to GTK as
DMA-BUFs. Assistive technology reads native UI through GTK's
accessibility, on X11 and Wayland alike.

Linux packages now depend on GTK 4. If you ship Debian or RPM packages
with `mygo build`, their requirements follow on their own. To learn more,
check out [getting started](../../docs/getting-started.md).

## Phones on the new engine

The same MyGo app runs on iPhones, iPads and Android: pages in the
system's web view, native UI on Metal or OpenGL ES, and your Go code, bound
services and events unchanged. In 1.0, native UI on phones runs on the new
engine as well, with the system's navigation stack and swipe back.
`mygo dev -platform ios` runs it on a simulator as you edit, and `mygo
build` makes what the App Store and Google Play take:

```sh
mygo dev -platform ios         # the booted iOS simulator
mygo dev -platform android     # the device or emulator adb reaches
mygo build -platform ios       # a signed .ipa
mygo build -platform android   # an .apk and an .aab
```

Phones have widgets of their own in `ui/mobile`, and plugins for the
camera, location, biometrics, sensors and push notifications. To learn
more, check out the [phones guide](../../docs/mobile/README.md).

## Web frontends, unchanged

If your windows show web pages, 1.0 asks nothing of you. Bind a Go value,
and pages call its methods through a TypeScript client generated from your
code, with your structs' types and your methods' docs:

```go
type Greeter struct{}

// Greet returns a greeting.
func (Greeter) Greet(name string) string { return "Hello, " + name }
```

```ts
import { Greeter } from "./mygo" // generated

document.body.textContent = await Greeter.greet("Ada")
```

Channels stream values to `for await`, typed events reach one window or all
of them, and one app can mix windows of both kinds, or show a web page
inside native UI. To learn more, check out the [bindings
guide](../../docs/bindings.md).

## Migrating from 0.x

Most of what changed in `ui` stops the build, and the compiler points at
it. For the rest, the CLI does the mechanical part:

```sh
mygo migrate-ui -write .
mygo vet
```

`mygo migrate-ui` removes the `*ui.Context` parameters, turns style methods
into `ui.Style` literals, follows renamed names, and rewrites a simple
`if el.Clicked() { … }` as `.OnClick(func() { … })`. What is not mechanical
gets a `// TODO(mygo 1.0)` comment where it is. The [migration
guide](../../docs/ui/migration.md) lists every change, starting with the
ones the compiler cannot catch: names that stayed with another meaning, and
calls that kept their signature and do something else.

## What beta means

The APIs of 1.0 are the ones we intend to ship. Between now and the final
release we will fix what you find, fill the remaining gaps in the docs, and
change an API only where using it shows it is wrong. If something you rely
on is missing or behaves differently from 0.11, please [open an
issue](https://github.com/egoist/mygo/issues): this is the time when it is
cheapest to change.

## Getting started

With [Go](https://go.dev/dl/) 1.27.3 or later and [Bun](https://bun.sh),
create an app with a web frontend with the beta of the CLI:

```sh
bunx mygo-cli@next init my-app
cd my-app
bun run dev
```

An app of native UI alone needs only Go: its module pins the CLI as a
tool, so `go tool mygo dev` runs it.

```sh
bunx mygo-cli@next init -template native my-app
cd my-app
go tool mygo dev
```

Or bring an existing app to the beta:

```sh
go get github.com/egoist/mygo@v1.0.0-beta.1
```

Then read [the docs](../../docs/README.md), start with [native
UI](../../docs/ui/README.md), and run the gallery to see every widget:

```sh
git clone https://github.com/egoist/mygo && cd mygo
go run ./examples/gallery
```

We can't wait to see what you build with it.
