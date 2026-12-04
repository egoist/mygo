# Performance

In MyGo 1.0, the cost of a frame follows **what changed**, not how many
elements are in the window.

## How the retained engine stays fast

- **Views run once.** Components construct their elements when mounted and
  never rebuild on unrelated updates.
- **Pointer-free hot nodes.** Element layout and paint records live in a
  flat slice linked by 32-bit indices, with style IDs instead of structs
  and side tables for strings and closures. Go's garbage collector does
  not scan the element tree.
- **Interned styles.** Each window keeps one copy of every distinct
  `ui.Style`: thousands of rows with the same style share one entry and a
  4-byte ID.
- **Hierarchical dirty bits.** Every node packs its own dirty flags in the
  low 16 bits and the union of its subtree's flags in the high 16 bits.
  Layout and paint skip clean subtrees by reading a single word.
- **Scene replay and whole-pixel moves.** During paint, an unchanged
  subtree copies its range of scene ops directly (`Reused`). A subtree
  that moved by whole device pixels — such as rows scrolling in a `List`
  or lines in an editor — copies and translates its ops without
  repainting (`Moved`), and the renderers redraw only damaged regions.
- **Interaction below the view.** Hover, press, focus, scrolling and
  `ui.Transition` tracks update nodes directly without running bindings.

## What makes a binding

Each dynamic property creates one reactive binding that subscribes only to
the signals it read on its last run:

| Pattern | Bindings created | Work on change |
|---|---|---|
| Plain values (`ui.Text("Save")`, `.Disabled(false)`, `.Style(card)`) | 0 | — |
| `ui.Style` states (`Hover`, `Pressed`, `Focused`, `Disabled`, `Checked`) | 0 | Repaints only the affected node (or lays out if size changed) |
| `s.Palette.X` and `s.LightDark(a, b)` colors | 0 | Theme change repaints without running bindings |
| `ui.Text(sig)`, `ui.Textf("%d", sig)`, `.Disabled(fn)`, `.Style(fn)` | 1 | Runs only that binding; compares result before dirtying |
| `ui.NewSelector(sig)` / `ui.NewSet` | 1 per row | Wakes only the 2 rows whose membership changed |
| `ui.For(items, key, row)` | 1 for the list | Keeps/moves unchanged keys; mounts only new keys |
| `ui.Dynamic(fn)` | 1 | Tears down and remakes everything inside `fn` on any signal `fn` read — keep small |
| `ui.DynamicOn(key, fn)` | 1 | Remakes everything inside `fn` only when `key`'s value changes |

For long collections, use virtualized widgets (`ui.List`, `ui.Table`,
`ui.Tree`, `ui.GridView`), which mount only the rows in view instead of
all items up front.

## What a change costs

Measured on Apple M5 using `ui/framecost_bench_test.go` on 3,000
non-virtualized rows (each a bound label and a button) inside a
`ScrollView` beneath a `TextInput`:

| Step | Pre-1.0 (immediate mode) | 1.0 (retained + signals) |
|---|---|---|
| One label changes | 7.0 ms (every element built) | **0.11 ms** (1 binding, 3 nodes painted) |
| A key typed in the input | 8.0 ms (2 builds) | **6 µs** (1 binding, 0 measured) |
| Pointer crosses rows | 0.27 ms | **0.10 ms** (0 bindings, 7 nodes painted) |
| Mounting 3,000 rows, first frame | — | **9.3 ms** (7.5 KB a row) |

In the reactive core alone (`internal/reactive`, Apple M5, 3,000 rows):
updating one bound label runs 1 binding in ~30 ns with 0 allocations,
moving a selection through `ui.NewSelector` runs 2 bindings in ~240 ns,
and mounting and disposing rows costs ~110 ns and 5 allocations per row.

## Count budgets

Wall-clock timings vary by machine and load, so MyGo checks performance in
tests with **exact work counts** from `Tester.Stats()`:

- `Frames`: frames laid out and painted.
- `Made`: nodes created.
- `Measured`, `Arranged`, `Shaped`: nodes measured, laid out, and text
  layouts shaped anew.
- `Painted`: nodes painted anew.
- `Reused`: unchanged subtrees copied from the previous scene.
- `Moved`: unchanged subtrees copied and translated by whole device
  pixels.
- `Bindings`: bindings and effects executed.

```go
func TestCounterBudget(t *testing.T) {
	tt := ui.NewTester(counter, 400, 300)
	before := tt.Stats()

	if err := tt.Click("Increment"); err != nil {
		t.Fatal(err)
	}
	got := tt.Stats()
	if got.Made-before.Made != 0 {
		t.Errorf("made %d nodes on increment, want 0", got.Made-before.Made)
	}
	if got.Shaped-before.Shaped != 1 {
		t.Errorf("shaped %d texts, want 1", got.Shaped-before.Shaped)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
}
```

At runtime, the [inspector](inspector.md#performance-and-issues)'s
**Performance** tab displays these same counts for each frame of the
window (excluding the inspector's own panel).

<!-- repository-only:start -->

## Run the benchmark fixtures

From the MyGo repository root:

```sh
CGO_ENABLED=0 GOMAXPROCS=1 go test ./ui -run '^$' \
  -bench '^BenchmarkRows' -benchmem -count=6 -benchtime=300ms
```

Keep compilation and other tests out of the timed runs.

<!-- repository-only:end -->
