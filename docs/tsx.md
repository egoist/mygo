# Writing Applications in TSX (`package tsx`)

Package `tsx` lets you write MyGo native UI applications in TypeScript/TSX
powered by [moejs](https://github.com/MoeForge/moejs) — a pure-Go, zero-cgo
JavaScript/TypeScript bytecode VM — directly driving MyGo's retained native UI
engine (`package ui`).

There is **no webview**, **no virtual DOM**, **no JSON serialization** on the UI
or signal path, and **no Node/Bun runtime dependency**. Apps that do not import
`github.com/egoist/mygo/tsx` pay zero binary size overhead.

## When to Use TSX Instead of Pure Go

Pure Go with `package ui` and TSX with `package tsx` render to the exact same
native GPU UI tree, so choosing between them is about workflow and tradeoffs:

**Reach for TSX when:**
- **You want instant UI iteration.** During `mygo dev`, saving a `.tsx` file
  recompiles `.moebc` bytecode in milliseconds and hot-reloads the view in place
  without recompiling or restarting the Go binary.
- **Your UI has deep, component-heavy layouts.** Declarative JSX with props,
  `<Show>`, and `<For>` is often easier to read and refactor than deeply nested
  Go builder closures (`ui.Column().Style(...).Children(func() { ... })`).
- **Your team (or coding agent) thinks in TypeScript/React/Solid.** Frontend
  developers can author native MyGo interfaces with familiar signals, JSX, and
  TypeScript types (`@egoist/mygo-tsx-types`) while keeping business logic,
  concurrency, and system APIs in Go.
- **You want web-style ergonomics without a webview.** You get JSX and
  TypeScript with native GPU rendering, instant startup, and low memory—no
  WKWebView, WebKitGTK, or WebView2 process.
- **You need scriptable or dynamically loaded UI.** Because the UI runs in an
  embedded pure-Go bytecode VM, apps can load or reload views and extensions
  without recompiling the host binary.

**Stick with pure Go (`package ui`) when:**
- **Minimal binary size is the top priority** and you do not want to link the
  `moejs` bytecode VM.
- **You prefer one language end-to-end** with Go's compiler, refactorings, and
  profiler covering both logic and views.
- **You have tight per-frame/per-pixel drawing loops** where calling directly
  into Go `ui.Painter` avoids JS call overhead (though you can still embed that
  Go widget inside a TSX view with `app.Component`).

Both approaches also mix freely in a single application: `<Canvas>` exposes
`ui.Painter` directly in TSX, and any Go widget package (`ui/editor`,
`ui/richtext`, `ui/chart`, `ui/markdown`, `plugins/terminal`, `ui/shader`) can
be embedded as a TSX tag via `app.Component` without bloating apps that don't
import them.

## Quick Start

Create a new TSX project with `mygo init`:

```sh
mygo init -template tsx my-app
cd my-app
bun run dev   # or: go tool mygo dev
```

`mygo dev` and `mygo build` precompile `app/` into binary `.moebc` bytecode
automatically:

```json
// mygo.json
{
  "name": "Counter",
  "tsx": {
    "dir": "app",
    "entry": "App.tsx"
  }
}
```

```go
package main

import (
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/tsx"
)

func main() {
	app := tsx.New()

	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title:   "Counter",
			Width:   360,
			Height:  260,
			Content: app.View(),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
```

```tsx
// app/App.tsx
import { Column, Row, Text, Button, PrimaryButton, createSignal, onShortcut } from "mygo/ui"

export default function App() {
  const [count, setCount] = createSignal(0)
  onShortcut("Up", () => setCount(n => n + 1))
  onShortcut("Down", () => setCount(n => n - 1))

  return (
    <Column style={{ width: "fill", height: "fill", align: "center", justify: "center", gap: 16 }}>
      <Text style={{ fontSize: 56, fontWeight: "bold" }}>{count()}</Text>
      <Row style={{ gap: 8 }}>
        <Button label="Decrement" style={{ width: 44 }} onClick={() => setCount(n => n - 1)}>−</Button>
        <Button disabled={count() === 0} onClick={() => setCount(0)}>Reset</Button>
        <PrimaryButton label="Increment" style={{ width: 44 }} onClick={() => setCount(n => n + 1)}>+</PrimaryButton>
      </Row>
    </Column>
  )
}
```

## Why It Runs at Near-Go Speed

1. **Zero Virtual DOM.** Components run once to mount retained native
   `ui.Element` nodes directly onto Go's layout & GPU rendering tree.
2. **Unified Go Reactive Graph.** `createSignal`, `createMemo`, and
   `createEffect` are backed directly by `ui.Signal`, `ui.Memo`, and
   `ui.Effect`. Updating a signal wakes only the single bound property or text
   node that read it.
3. **Fine-Grained TSX Compiler.** Static props and static styles parse once at
   mount time; dynamic expressions (`{count()}`, `disabled={count() === 0}`,
   `style={{ color: active() ? "accent" : "text" }}`) compile to per-property
   reactive getters.
4. **Native Pseudo-States & GPU Rendering.** `hover`, `pressed`, `focused`,
   `disabled`, layout, scrolling, animations, text shaping, and Metal/D3D11/
   Vulkan/GL rendering execute 100% in Go — zero JavaScript runs on hover,
   resize, scroll, or idle frames.
5. **Precompiled Module Cache.** `.tsx`/`.ts` files are transpiled once with
   exact 1-to-1 line number preservation and compiled to immutable `moejs`
   bytecode cached by content hash.

## Calling Go from TypeScript

### Services (`app.Bind` / `app.BindAs`)

```go
type Greeter struct{}

// Synchronous: runs directly in Go at near-native speed (~sub-microsecond).
func (Greeter) Greet(name string) string {
	return "Hello, " + name
}

// Asynchronous: leading context.Context runs on a goroutine and returns a
// JS Promise, auto-canceled when the window closes.
func (Greeter) FetchProfile(ctx context.Context, id int) (Profile, error) {
	...
}

app.Bind(Greeter{})
```

```tsx
import { Greeter } from "mygo/go"

const msg = Greeter.greet("MyGo")             // synchronous
const profile = await Greeter.fetchProfile(1) // non-blocking Promise
```

### Fast Standalone Functions (`app.Func`, `tsx.BindFunc1`, `tsx.BindFunc2`)

```go
tsx.BindFunc2(app, "add", func(a, b int) int { return a + b })
```

### Shared Reactive Signals (`tsx.BindSignal`)

Go and TSX share the exact same `*ui.Signal[T]`:

```go
count := ui.NewSignal(0)
tsx.BindSignal(app, "count", count)
// Later from Go: count.Set(100) -> updates TSX <Text> in the same frame!
```

```tsx
import { useSignal } from "mygo/go"
const [count, setCount] = useSignal<number>("count")
```

### Bidirectional Events (`app.Emit` / `onEvent` / `emit` / `app.On`)

```go
app.Emit("progress", map[string]any{"pct": 75}) // safe from any goroutine
unsub := app.On("saved", func(payload any) { ... })
```

```tsx
import { onEvent, emit } from "mygo/go"
onEvent("progress", (p) => setPct(p.pct))
emit("saved", { id: 1 })
```

### Custom Drawing (`<Canvas>`, `onDraw`, `createPath`)

Every element supports `onDraw={(p, rect) => ...}` (and `<Canvas>` as a
shorthand) backed directly by MyGo's GPU `ui.Painter` and `ui.Path`:

```tsx
import { Canvas, createPath } from "mygo/ui"

const wave = createPath().moveTo(0, 60).quadTo(80, 10, 160, 60)

export function Sparkline() {
  return (
    <Canvas
      style={{ width: 160, height: 80 }}
      onDraw={(p, r) => {
        p.fill(r.x, r.y, r.width, r.height, "surface", 8)
        p.strokePath(wave, 2, "accent")
        p.fillCircle(r.x + r.width - 12, r.y + 60, 4, "accent")
      }}
    />
  )
}
```

### Embedding Go Widgets & Shaders (`app.Component` / `tsx.TypedComponent`)

Any optional Go widget package (`ui/editor`, `ui/richtext`, `ui/chart`,
`ui/markdown`, `plugins/terminal`, `ui/shader`, or your own `ui.Painter`
component) can be exposed to TSX as a first-class tag without bloating apps that
don't import it:

```go
type EditorProps struct {
	Value    string `json:"value,omitempty"`
	Language string `json:"language,omitempty"`
}

tsx.TypedComponent[EditorProps](app, "CodeEditor", func(p tsx.Props) {
	ed := editor.New(p.StringSignal("value", ""), editor.Options{
		Language: p.String("language"),
	})
	p.ApplyCommon(ed)
})
```

`mygo generate` emits strongly-typed JSX props for `CodeEditor` under
`"mygo/go"`:

```tsx
import { CodeEditor } from "mygo/go"

<CodeEditor value={source} language="go" style={{ grow: 1, width: "fill" }} />
```

## Running TypeScript & Calling TS from Go

```go
// Call any exported TS function (sync, marshals directly to Go type T):
sum, err := tsx.Call[int](app, "add", 20, 22)

// Await an async TS function returning a Promise:
res, err := tsx.CallAsync[string](ctx, app, "loadGreeting", "World")

// Evaluate an arbitrary TS/TSX expression:
val, err := tsx.Eval[int](app, "expr.ts", `const x: number = 21; x * 2`)
```

## TypeScript Definitions (`.d.ts`)

Install `@egoist/mygo-tsx-types` as a dev dependency for JSX, `"mygo/ui"`,
`"mygo/app"`, and base `"mygo/go"` types:

```sh
bun add -d @egoist/mygo-tsx-types
```

```json
// tsconfig.json
{
  "compilerOptions": {
    "jsx": "preserve",
    "types": ["@egoist/mygo-tsx-types"]
  }
}
```

`mygo generate` (and `mygo dev`, automatically on Go rebuilds) generates
`<tsx.dir>/mygo.d.ts` augmenting `"mygo/go"` with your app's own bound Go
services, functions, and signals:

```sh
mygo generate
```

Type generation is excluded from production builds (`-tags mygo_noinspector`),
so no type-generation code is linked into release binaries.

## Bytecode Prebuilding in Dev and Production (`.moebc`)

TSX applications are precompiled into compact, verified binary moejs bytecode
(`.moebc`) in **both development and production**. The running app loads
bytecode directly with **zero runtime TSX transpilation, zero TypeScript
parsing, and zero bytecode compilation**.

### Automatic with `mygo dev` and `mygo build`

Configure `"tsx"` in `mygo.json` (or `mygo.config.ts`):

```json
{
  "name": "My TSX App",
  "tsx": {
    "dir": "app",
    "entry": "App.tsx"
  }
}
```

And in `main.go`:

```go
app := tsx.New()
```

- During **`mygo dev`**:
  1. Precompiles `app/` → `.mygo/mygo_tsx.moebc` (~1–2ms) and compiles the Go app with `-tags mygo_tsx_prebuilt` (faster Go rebuilds, no TS compiler linked).
  2. Passes `MYGO_TSX_BYTECODE=.mygo/mygo_tsx.moebc` to the app.
  3. Watches `app/` for `.tsx`/`.ts` edits, recompiles `.moebc` in milliseconds, and hot-reloads the native UI in place **without restarting the Go binary** (showing an inline native error view on syntax errors and recovering automatically on fix).
- During **`mygo build`**:
  1. Precompiles the entire TSX/TypeScript module graph (including `EarlyExports` variants for cyclic imports) into `mygo_tsx.moebc` (stripping source text while preserving `file:line:col` line tables for stack traces).
  2. Embeds the binary `.moebc` bytecode into the main package via `go build -overlay` calling `tsx.SetPrebuilt(...)`.
  3. Passes `-tags mygo_tsx_prebuilt`, which dead-code-eliminates `moejs/syntax`, `moejs/compiler`, and `internal/tsxbc/transpile.go` from the production binary (~1 MB smaller).
- During direct **`go run` / `go test`**: reads `app/` directly from disk with zero setup.

### Manual / `go generate` Prebuilding

You can also precompile a `.moebc` bundle directly with the CLI or Go API:

```sh
mygo tsx build -dir app -entry App.tsx -o app.moebc
go build -tags mygo_tsx_prebuilt,mygo_noinspector -ldflags "-s -w -X github.com/egoist/mygo.production=1" .
```

```go
//go:embed app.moebc
var appBytecode []byte

app := tsx.New(tsx.Options{Bytecode: appBytecode})
```

## Hot Reload in Development

Hot reload is enabled automatically in development:
- With `mygo dev`, edits under `tsx.dir` recompile `.mygo/mygo_tsx.moebc` in
  milliseconds and remount the native UI in place without restarting Go.
- With direct `go run`, edits under `Dir` reload automatically whenever
  `mygo.IsDev()` is true.
- Syntax or runtime errors render in an inline native UI error view and recover
  automatically once fixed.
