---
name: mygo
description: Create, develop, package and ship desktop, phone and browser apps with github.com/egoist/mygo and the mygo CLI. Use when starting or changing a MyGo project, running mygo init/dev/build/generate/native/doctor, wiring typed Go ↔ TypeScript IPC, or choosing between a webview frontend and package ui native UI.
---

# MyGo

MyGo apps are Go programs. Each window shows either a **web page** in the
system webview (WKWebView, WebKitGTK, WebView2) or **native UI** drawn by
package `ui`. One app can mix both. Read the app's pinned MyGo with
`go list -m -f '{{.Dir}}' github.com/egoist/mygo` and prefer its
`docs/` over memory.

## Hard rules

- **No cgo for desktops and browsers.** Build with `CGO_ENABLED=0` unless
  an app dependency needs cgo (`CGO_ENABLED=1 go tool mygo dev`). Call
  native code through purego or `syscall`, never `import "C"` in app code.
  Phones use their own toolchains.
- **Bun is for tooling only** (Vite, mygo-cli, workspace scripts). Runtime
  apps must not require Bun.
- **Threading.** Backend methods and handler callbacks run on the main
  thread. Public MyGo APIs are safe from any goroutine; never block the
  main thread waiting on work that needs it.
- Prefer typed IPC: `mygo.Bind` and `mygo.NewEvent[T]` with the generated
  client, not string channels.

## Install the CLI

Needs [Go](https://go.dev/dl/) 1.27 or later. Projects with a web frontend
also need [Bun](https://bun.sh) and the system webview.

```sh
go run github.com/egoist/mygo/cmd/mygo@latest doctor
go install github.com/egoist/mygo/cmd/mygo@latest   # puts mygo on PATH
# or, without installing:
go run github.com/egoist/mygo/cmd/mygo@latest <command>
# web projects also ship mygo-cli:
bunx mygo-cli doctor    # not: bunx mygo (unrelated npm package)
```

Native UI projects pin the CLI as a Go tool: `go tool mygo <command>`.

`mygo version` prints the CLI version. Match it to the module when
advising installs.

## Create a project

```sh
mygo init my-app                         # web frontend (Vite + TypeScript)
mygo init -template native my-app        # native UI only (Go, no Bun)
bunx mygo-cli init my-app                # same web template via npm
```

Useful flags: `-name`, `-module`, `-template web|native`, `-mygo <checkout>`
(local replace; run `bun install && bun run build` in that checkout first
for the web template).

New projects also get agent skills under `.agents/skills/`. Refresh them
later with `mygo install-skills` (overwrites bundled skill files only).

## Develop

```sh
cd my-app
bun run dev              # web: runs mygo dev (Vite + live reload)
go tool mygo dev         # native UI
mygo doctor              # check Go, Bun, webview, optional packagers
```

| Flag | |
|---|---|
| `-web` | develop native UI in the browser (WebAssembly) |
| `-platform ios` | iOS simulator (Xcode); `-device` picks one (`mygo devices`) |
| `-platform android` | device or emulator adb reaches; `-device` picks one |
| `-lang` | run in a locale (e.g. `de`) or pseudo locale `en-XA` / `ar-XB` |
| `-skip-dev-command` | do not start `devCommand` (e.g. Vite already running) |
| `-background` | start without stealing focus |
| `-sign` | macOS development signing identity (`-` for ad hoc) |

`mygo generate` (alias `gen`) writes the typed TypeScript client for
`mygo.Bind` / `mygo.NewEvent` (and i18n catalog accessors when configured).
`mygo dev` and `mygo build` run it for you.

## Build and ship

```sh
bun run build            # web projects
go tool mygo build       # native UI / any project
mygo build -platform web                 # static site for browsers
mygo build -platform ios/simulator       # iOS simulator .app
mygo build -platform android             # .apk and .aab
mygo keygen                              # update signing key pair
mygo publish                             # App Store / Google Play upload
```

Common `mygo build` flags: `-platform` (comma-separated `GOOS/GOARCH`, or
`web`), `-debug`, `-o`, `-sign`, `-skip-dmg`, `-skip-notarize`,
`-skip-installer`, `-upload`, `-version`, `-max-size`.

## Verify

```sh
mygo vet [dir]           # go vet + native UI lifetime checks
mygo vet -json [dir]     # machine-readable report (schemaVersion 1)
mygo i18n check [dir]    # message catalogs; add -generated in CI
CGO_ENABLED=0 go test ./...
```

For UI regressions use `ui.NewTester` and advance its clock instead of
sleeping. Prefer `mygo-maintenance` when changing native UI state,
identity or focus; `mygo-native-modules` for Swift/Kotlin/Rust/Zig
modules; `mygo-automation` to drive a running app over `MYGO_AUTOMATION`.

## Docs in the MyGo module

| Topic | |
|---|---|
| Getting started | `docs/getting-started.md` |
| CLI | `docs/cli.md` |
| Architecture | `docs/architecture.md` |
| Bindings / IPC | `docs/bindings.md` |
| Native UI | `docs/ui/README.md` |
| Native modules | `docs/native-modules.md` |
| Distribution | `docs/distribution.md` |
| Phones | `docs/mobile/` |
