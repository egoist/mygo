# RFC: a retained `ui` with signals for MyGo 1.0

Status: accepted direction, in progress on branch
`t3/retained-mode-rewrite-1-0` (2026-12-03).

## Why

Today `ui` builds every window's whole tree again whenever anything
changes, the way Dear ImGui does. Some fast paths avoid it: hover read only
while painting repaints the last frame (#1590), and a `List` builds only the
rows in view. But a change to any state builds every element, whatever
changed. Measured on `ui/framecost_bench_test.go` on an Apple M5, with rows
that each hold a label and a button and are not virtualized:

| Change | 1,000 rows | 3,000 rows |
|---|---|---|
| One label changes | 1.6 ms | 7.0 ms |
| Nothing changes, a frame is built | | 6.3 ms |
| One character typed (2 builds) | | 8.0 ms |
| Hover only (repaint, no build) | | 0.27 ms |

A frame at 120 Hz has 8.3 ms. Each element also keeps a `node` of 2,240
bytes and a `state` of 2,232 bytes.

zortax's benchmark (blog.zortax.de/posts/benchmarking-gui-frameworks)
measured the same thing across nine frameworks, from input to GPU fence:

- Immediate mode costs time in proportion to the whole tree on every
  update. egui adds 0.72 ms per 1,000 elements, whatever changed. At 33k
  elements, a hover costs as much as sorting the table.
- Retained frameworks with fine-grained signals (zgui, Freya, Solid in
  Tauri) stay almost flat. Hover costs 1.7 ms at 33k elements in zgui, a
  slope of 0.03 ms per 1,000. zgui is the only framework within budget on
  hover, typing, scrolling and animation at 33k elements, and sorts 33k
  elements fastest (16 ms).
- Signals alone are not enough. Floem and Vizia track dependencies
  precisely but walk the whole tree in other passes, and lose to egui.
  Floem uses 376 KB per row.
- Retained frameworks pay when a tree is created or torn down. zgui takes
  24 ms to switch to a page of 3.5k elements, and 239 ms to restore 33k
  elements. Elements, styles, layout nodes and subscriptions are made for
  every row.

So the goal of 1.0 is that **the cost of a frame follows what changed, not
how big the window is**, while creating a tree stays cheap.

## What changes, and what does not

The rewrite replaces the toolkit's engine and widgets (`ui` and its
subpackages). It is the only engine in 1.0: nothing of today's engine
stays beside it. These layers stay as they are, with their tests:

- `internal/scene` and its damage diff (`scene.Differ`).
- The renderers: `internal/gpu` (Metal, D3D11, GL/WebGL) and
  `internal/raster`, with partial redraws on all of them.
- `internal/text` (Core Text, DirectWrite, Pango, canvas), its shaping, and
  the glyph and mask atlases.
- `internal/surface`, `internal/platform`, and every backend's surface,
  input, IME and accessibility bridge.
- `mygo` itself: the app, windows, menus, IPC, and the web view side.
  Web pages gain nothing from a retained toolkit.

Much of today's `ui` beyond the engine is behavior worth keeping: text
editing, IME, selection, scroll physics, accessibility roles, menus, the
editor's buffer and rich text's document model. Its code on `main` is the
reference that widgets are ported from, with their tests.

## What the other frameworks teach

**zgui** (Rust, about 625k lines): signals from Leptos's `reactive_graph`
over a browser-like pipeline (document, Stylo CSS, incremental layout,
retained paint, persistent GPU target). Components run once. Every
property is its own binding, and a binding compares the new value with the
old one before it writes. "Cost is proportional to change… no per-frame
full traversal anywhere", checked in CI by counts with zero tolerance.

- Each node has one dirty word: its own bits in the low half, the union of
  its subtree's bits in the high half. Marking costs one operation per
  ancestor, a clean subtree is skipped by reading one word, and each stage
  clears only its own bits. The bits are restyle, relayout, reshape,
  rebreak, reposition, repaint, children, a11y, rehit, scroll, restack and
  animating.
- Text shaping is cached separately from line breaking, which is about 28
  times cheaper. A resize reshapes nothing.
- Paint is replayed per fragment: an unchanged fragment copies its range of
  last frame's ops, translated if it only moved.
- Computed styles are shared, and lowering a style to paint is memoised by
  its identity: a thousand identical buttons lower a handful of styles.
- Damage is at most 6 rectangles drawn into a persistent target. Scrolling
  shifts the existing pixels and draws only the band that comes into view.
- The hit test is an R-tree that layout keeps up to date, moved rather than
  rebuilt on scroll.
- Removal is put off to the end of the frame, so every pass can still read
  a node removed mid-frame.

**rune** (Rust, by Anomaly, the reference app is OpenCode Desktop): a
retained tree that is *not* driven by signals. The view runs again and is
diffed by key path, as in Elm. Its own research says that cost dominates
real apps: "rebuilding too much, not Taffy or Parley". So they added
`memo`, then `Tracked<T>` regions (per-subtree tracking of reads), and
remounts of only the rows entering a virtual window. They rejected
run-once signals for two reasons. Hot reload re-creates the signals
captured in closures. And reads outside a tracking scope are silently
stale; their debug builds re-run every reused region to catch these.
Worth copying:

- Animation lives below the view. The view states targets, and springs
  move between them without running the view.
- `Live` values are bound to one property and applied at paint, with no
  commit or layout. MyGo's are `Element.Pose` and `Element.Opacity`
  given an animated value (ui/live.go): measured, a style binding of a
  moving pose spent two thirds of each frame building, merging,
  interning and comparing a whole `Style`; bound at paint, 1,000 moving
  boxes run no binding and took a third of the time. Since styles are
  interned by their bytes (see Styling), the style binding takes 261 µs
  a frame for those 1,000 boxes, and paint 218 µs.
- A removed keyed node stays mounted while it animates out.
- Accessibility is built only while a client listens, and sent per node by
  fingerprint.

**Iced**: its widgets handle hover and scroll inside themselves, without a
message, so `view` does not run for them. That kept Iced flat on hover
despite being an Elm-style rebuild.

## The model: fine-grained signals, components run once

There are three ways a retained toolkit can react to state:

1. **Run once, fine-grained** (Solid, Leptos, zgui). A component runs once
   and makes its nodes. What changes is bound: a binding reads signals and
   writes one property of one node when they change. Structure that
   changes is a node of its own (`Show`, `For`, `Switch`, `Dynamic`).
2. **Restart scopes** (Jetpack Compose, Vue per component, Dioxus). A
   closure that read a changed signal runs again, and its output is
   matched with the nodes it made before.
3. **The view runs again and is diffed** (Elm, rune, Iced).

**1.0 uses the first**, chosen on what it costs and how it fails, not on
what is closest to today's API:

- **Updates do the least work.** A change runs exactly the bindings that
  read it and writes exactly the properties that changed. Restart scopes
  run the smallest closure around the read and compare everything it
  makes. A rerun view compares everything unless memos are added by hand,
  which is where rune ended up.
- **Go cannot skip unchanged children of a rerun.** Compose skips a child
  whose arguments are unchanged, using stability its compiler infers. Go
  cannot compare closures, and props holding slices, maps or funcs are not
  comparable, so a scope that runs again in Go runs every scope inside it.
  A coarse read degrades a restart-scope toolkit toward what we have today.
- **Updates allocate nothing.** A binding computes a value and compares it.
  A rerun scope allocates its children's closures and handlers again each
  time, garbage that Go's collector has to find.
- **Its pitfall can be caught exactly.** Reading a signal in a component's
  body, outside any binding, reads it once. The runtime knows when that
  happens (a read with an owner but no observer) and development builds
  and `Tester` report it with the caller's position. A plain Go field read
  in a restart scope is silently stale, and no runtime can tell.
- **The evidence.** The fastest framework zortax measured is of this kind.
  Frameworks of the second kind (Dioxus, Freya) were good on hover but
  slower on sorting and mounting.

What it costs, and how the API pays it back:

- **Structure that changes needs nodes**: `ui.Show(cond, then)`,
  `ui.For(items, key, row)`, `ui.Switch`. A plain `if` or `for` in a
  component runs once. `ui.Dynamic(func() { … })` runs plain Go again
  when what it read changes, and matches its children by key, as a restart
  scope does, for the rare view that is easier written that way.
- **Closures for derived values.** Properties take a value, a signal or a
  function, checked by the compiler. Go 1.27's generic methods with
  constraints such as `~bool | func() bool | *ui.Signal[bool] |
  *ui.Memo[bool]` let `Disabled(true)`, `Disabled(isEmpty)` and
  `Disabled(func() bool { return n.Get() == 0 })` all compile, and a
  constant makes no binding at all. `ui.Textf("%d items", count)`
  tracks the signals among its arguments, with no closure.
- **Mounting.** A row makes its nodes and one binding per dynamic property.
  Constants and shared styles make none, nodes and bindings come from
  slabs without an allocation each, and their records hold no Go pointers
  where they can avoid it (see "The engine").
- **Hot reload** runs a patched component again and adopts the signals it
  makes, by their order, from its last run, as React Fast Refresh keeps
  hooks. Signals in the app's model are untouched.

### State

```go
count := ui.NewSignal(0)    // lasts as long as you keep it
count.Get()                 // reads it, and subscribes the binding that runs
count.Set(5)                // from any goroutine: off the main thread it is posted
count.Update(func(n int) int { return n + 1 })
count.Peek()                // reads it without subscribing

total := ui.NewMemo(func() int { return price.Get() * qty.Get() }) // cached, lazy
ui.Effect(func() { save(doc.Get()) })                             // owned by the component
```

- Writes in one handler are batched and applied before the next frame, in
  one pass ordered by depth, so nothing runs twice or sees half an update.
- A write that does not change the value (`==` for comparable types, an
  `Equal` method otherwise) wakes nothing.
- Every binding, memo and effect has an owner: the component, `Show`
  branch or `For` row that made it. Disposing the owner disposes them, and
  runs `ui.OnCleanup` functions.

### Views

```go
var (
	page   = ui.Style{Width: s.Fill, Height: s.Fill, Align: s.Center, Justify: s.Center, Gap: 16}
	big    = ui.Style{FontSize: 56, FontWeight: s.Bold}
	square = ui.Style{Width: s.Px(44)}
	muted  = ui.Style{FontSize: 12, TextColor: s.Palette.TextMuted}
)

func counter() {
	n := ui.NewSignal(0)
	ui.Shortcut(0, ui.KeyUp, func() { n.Update(inc) })
	ui.Shortcut(0, ui.KeyDown, func() { n.Update(dec) })
	ui.Column().Style(page).Children(func() {
		ui.Textf("%d", n).Style(big) // the only node that changes
		ui.Row().Style(ui.Style{Gap: 8}).Children(func() {
			ui.Button("−").Label("Decrement").Style(square).OnClick(func() { n.Update(dec) })
			ui.Button("Reset").Disabled(func() bool { return n.Get() == 0 }).OnClick(func() { n.Set(0) })
			ui.PrimaryButton("+").Label("Increment").Style(square).OnClick(func() { n.Update(inc) })
		})
		ui.Text("↑ and ↓ count too").Style(muted)
	})
}

func todos(app *model) {
	ui.Column().Style(list).Children(func() {
		ui.For(app.todos, func(t *Todo) int { return t.ID }, func(t *Todo) {
			ui.Checkbox(t.Done).Text(t.Title) // t.Done and t.Title are signals
		})
		ui.Show(func() bool { return len(app.todos.Get()) == 0 }, func() {
			ui.Text("Nothing to do").Style(muted)
		})
	})
}
```

- Components are plain functions. The elements they make go into the
  current parent, which mounting, `Children`, `Show`, `For` and
  `Dynamic` set; children closures run once, as their parent mounts.
  The window's services are methods of the `*ui.Context` that
  `ui.Current()` returns.
- Events are handlers (`OnClick`, `OnChange`, `OnSubmit`, `ui.Shortcut`)
  that run between frames, in a batch. Nothing is answered during a build
  any more: `Clicked()` and bound `*string`s go, and inputs bind signals
  (`ui.TextInput(draft)` with a `*ui.Signal[string]`).
- `For` matches rows by key with zgui's plan (keep, move, create, from the
  end, so a suffix already in place never moves). A row is made once per
  key and disposed when its key goes, after its exit animation, as in rune.
  When an item changes under the same key, the row's item signal changes
  and only the bindings that read it run. `ui.Selector` lets each row ask
  "am I selected" so that a selection change runs two bindings, not one
  per row.
- Virtual lists make only the rows in view and, on scroll, only the rows
  that come into it.

### Widgets keep their own state

Hover, press, focus, caret, selection, scroll positions, open menus and
animations live on retained nodes and change them directly. They never run
the app's bindings unless one asked for them: `ui.Hovered(ref)` is a signal
like any other. Styles name these states (`Hover`, `Pressed`, `Focused`,
`Disabled`, `Selected`), and the engine resolves them as it paints, as
zgui's pseudo-classes do.

**States of an ancestor** (done). "Show a row's actions while the row is
hovered" and "light a field's label while its input has the focus" are
among the commonest patterns: CSS writes them `.row:hover .actions` and
`:focus-within`, Tailwind `group` with `group-hover:`. Written with
`OnHover`, a signal and a style function on each descendant, every hover
change runs a binding and builds a whole `Style`. So they are state
styles too, resolved by the engine:

- `Element.Group()` makes an element a group; descendants' styles name
  `GroupHover`, `GroupPressed` and `GroupFocusWithin`, which apply while
  the **nearest** group around them is hovered (the pointer over it or
  anything inside), pressed (it or anything inside it, by the pointer or
  by Space, as CSS's `:active`) or holds the focus inside it. `FocusWithin`
  is the element's own `:focus-within`.
- **A method, not a `Style` field.** Being a group is structure and
  behavior, as `Key` and `OnClick` are, not a look to merge, inherit or
  change on hover; a style field would let a restyle turn a group on and
  off and move every descendant's group. And the method is the opt-in that
  links the code: the engine reaches the group tracker through an
  interface the first `Group()` sets, so an app without groups links none
  of it (only `FocusWithin`'s walk of the focus's ancestors, in every app,
  under a kilobyte).
- **Nearest group, no names.** Tailwind's unnamed `group-hover:` matches
  any hovered ancestor group (`.group:hover .x`), and needs named groups
  (`group/item`) to tell nested ones apart. Following the nearest group
  makes nesting work without names, at the cost of not reaching past an
  inner group. Base UI has no groups: its parts expose state as data
  attributes that styles select on; the engine's group bits play that
  role. Named groups can come later if apps need to reach further out.
- **Order.** The group's states merge first and the element's own over
  them: `GroupFocusWithin`, `GroupHover`, `GroupPressed`, `FocusWithin`,
  `Hover`, `Pressed`, `Focused`, `FocusVisible`, `Disabled`, `Checked`,
  `Invalid`. Within each, the more deliberate state wins, as Tailwind
  orders `focus-within`, `hover`, `active`.
- **Cost proportional to change.** Each group keeps the list of its
  dependents: the nodes whose style has group styles and whose nearest
  group it is. They join as they are styled or moved in, leave as they are
  restyled without group styles, moved out or removed; a group made around
  elements already made adopts them once. A change of the group's state
  sets the group bits of its dependents (a spare byte of the hot node
  record) and restyles them alone, with no walk of the tree, no binding,
  and transitions as for any state. Group styles do not make an element
  follow the pointer; the group does, over its whole box. On 3,000 rows,
  moving the pointer from row to row runs 0 bindings and restyles 2 nodes
  (`TestGroupHoverBudget`, `BenchmarkRows3000GroupHover`).

## Styling: one `Style` value instead of fluent methods

Today an element has 370 fluent methods (`Width`, `Padding`,
`Background`, `Radius`, …), generated with a facade that checks the
handle on every call. Each call costs about 3.5 ns on an M5: 8 calls add
about 28 ns, about a tenth of a plain box's build. In a retained toolkit
that cost is paid once, at mount, so speed alone does not decide it.
What decides it is what a style becomes when it is a value:

- **It changes as one value.** A dynamic style is one binding,
  `.Style(func() ui.Style { … })`, not a closure per property. The engine
  compares the new style with the old field by field and marks only what
  the differences need: a color repaints, a width lays out, a font size
  reshapes.
- **It is shared.** The engine interns styles: 3,000 rows with the same
  style keep one entry and a 4-byte id each, and the paint and layout data
  lowered from it are computed once. Comparing two interned styles is
  comparing two ids.
- **Applying one costs about what the fluent chain did.** A `Style` is
  752 bytes, and interning it field by field (a hash of its fields, Go's
  `==`, then merging it over the widget's and interning that again) made
  `.Style(card)` cost 260 ns per element on an M5, and two calls 580 ns,
  where 8 fluent calls cost 28 ns. The window's style table now tells
  styles apart by their bytes: their padding zeroed, their strings by
  text, a hash that folds the words into eight lanes. It finds a style
  the same to the byte as one of the last four it interned with one
  memory compare, and caches by their two ids the merges of a node's
  layers, the composition of the app's style over the widget's and
  `styleDiff`'s answer, so that a thousand rows given one style repeat
  none of that. Mounting and removing 1,000 boxes (`ui/style_bench_test.go`):

  | per box | before | now |
  | --- | --- | --- |
  | `Box()` | 29 ns | 29 ns |
  | `.Style(card)`, a shared variable | 291 ns | 67 ns |
  | `.Style(card).Style(ui.Style{Width: 40})` | 608 ns | 109 ns |
  | a literal different for each box | 346 ns | 204 ns |
  | `.Style(func() ui.Style { … })` | 360 ns, 4 allocations | 132 ns, 2 |

  A binding restyling 1,000 boxes each frame went from 449 µs to 108 µs
  (a color) and from 574 µs to 198 µs (a width new each frame, as an
  animated one). What is left of a shared style is one compare of its
  752 bytes, about 11 ns; moving rare fields behind a pointer would save
  a few nanoseconds more but change how apps write styles, so `Style`
  keeps its shape.
- **States are data.** `ui.Style{Background: …, Hover: &ui.Style{Background:
  …}}` needs no code in the app and no binding.
- **Themes and variants are values** that apps define, merge
  (`base.With(override)`) and pass around. Text properties are inherited by
  the text inside, as in CSS.
- **The API is smaller.** Visual properties are fields of one documented
  type. The methods left on elements are about behavior and meaning:
  `Key`, `Label`, `Disabled`, `On…`, `Children`, `Ref`.

The zero value of every field means "not set", so that a literal names
only what it sets. Fields whose meaningful zero differs from "not set" use
small types of package `style` (imported as `s`): `s.Length` (`s.Px(0)`,
`s.Percent`, `s.Fill`, `s.Auto`), `s.Color` with a set bit
(`s.Transparent` is set), and `s.Fraction` for
opacity.

Stylesheets with selectors (zgui's Stylo) are not proposed: a cascade
engine costs binary size and a matching pass, and Go values share styles
already.

## The engine: cost proportional to change

- **Node store.** Nodes live in chunked slabs whose addresses never move,
  reached by 8-byte generational handles. The hot record is at most 128
  bytes and holds no Go pointers: links are indices, the style is an id,
  text and closures sit in side tables per slot. Go's collector then does
  not scan the tree, which matters once tens of thousands of nodes live for
  the whole session. Today a node and its state take 4.4 KB. Removed nodes
  are recycled after the frame.
- **Dirty bits** as zgui's: the node's own bits and its subtree's union in
  one word. Stages skip clean subtrees and clear only their own bits.
- **Layout.** Today's semantics (flex, grid, absolute; docs/ui/layout.md)
  on a retained cache per node. Invalidation climbs to the root and stops
  at an ancestor whose answers did not change. When nothing is dirty and
  the size is the same, layout does not run. Text keeps its shaping and
  only breaks lines again when its width changes.
- **Paint.** Every node keeps its range of ops in the scene and replays it
  when it is clean, translated if it only moved. The existing
  `scene.Differ` and partial redraws of every renderer draw only what
  changed. Scrolling shifts pixels where the content allows it.
- **Hit testing** from retained boxes, kept up to date as layout changes
  them, instead of being rebuilt every frame.
- **Accessibility** built only while a client listens, and sent per node
  that changed.
- **Animation below the view.** Motion and transitions animate retained
  properties between targets. A running animation paints, and may lay out,
  but never runs a binding. An animated value bound to an element's pose
  or opacity (`Element.Pose`, `Element.Opacity`) writes into what the
  element paints as it moves, as a transition's tracks do.
- **Threading as today.** Everything above runs on the main thread.

## Budgets, checked by counts

Tests never time anything ("Waiting in tests"), so the budgets are counts,
as zgui's CI gates are: bindings run, nodes made, nodes relaid out, glyph
runs shaped, ops emitted and hit entries rebuilt per step. On the
frame-cost fixture of 3,000 rows:

| Step | Today | Budget |
|---|---|---|
| One label changes | every element built | 1 binding, 1 reshape, relayout of one row's ancestors |
| Hover across rows | 0 builds | 0 bindings, repaint of 2 rows |
| A key typed in the input | 2 builds | the input's own node |
| Idle | 0 frames | 0 frames |
| Mounting the rows | — | a budget per element, in nodes, bindings and allocations |

The benchmarks (`scripts/bench.ts`, `/benchmarks`) keep wall-clock numbers,
and gain zortax's dashboard scene so MyGo can be compared with the
frameworks it measured.

## How we get there

The rewrite happens on its own branch, `t3/retained-mode-rewrite-1-0`.
It does not follow `main`: when it is done, what `main` gained in the
meantime that the new engine needs is ported onto it, and then it lands.

0. **The reactive core** (`internal/reactive`, done): signals, memos,
   effects, bindings, selectors, owners and cleanup, batching, push-pull
   with links reused in order. On an M5, with 3,000 rows each binding its
   own label: changing one runs one binding in about 30 ns with no
   allocation; mounting and disposing the rows costs about 110 ns and 5
   allocations a row; moving a selection through a `Selector` runs two
   rows' bindings in about 240 ns.
1. **The engine** (done): the node store, styles, `Show`/`For`/`Dynamic`,
   layout cache, paint that copies unchanged subtrees, hit testing, input
   routing, focus and accessibility, drawing to today's surfaces and
   renderers, with `Tester`. Today's `ui` left the branch here, along with
   what imports it, and each package comes back as it is ported
   (docs/rfc/porting.md). On the frame-cost fixture, 3,000 rows of a label
   and a button under a text input, on an M5:

   | Step | Today | 1.0 |
   |---|---|---|
   | One label changes | 7.0 ms, every element built | 0.11 ms: 1 binding, 3 nodes painted |
   | A key typed in the input | 8.0 ms, 2 builds | 6 µs: 1 binding, 0 measured |
   | The pointer crosses rows | 0.27 ms | 0.10 ms: 0 bindings, 7 nodes painted |
   | Mounting the rows, first frame | — | 9.3 ms, 7.5 KB a row |
2. **Widgets, in tiers**, each with its tests: text, button, input, layout
   and scroll; then lists, tables and virtualization; then overlays, menus
   and tooltips; then `editor`, `richtext`, `markdown`, `chart` and
   `mobile`.
3. **Examples, plugins and benchmarks** come back. `counter-native` is
   measured against today's.
4. **Landing.** Port what `main` gained, write the migration guide and
   what `mygo migrate-ui` can rewrite, release 1.0.
