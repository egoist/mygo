package ui

import (
	"context"
	"reflect"
	"testing"
	"unsafe"

	"github.com/egoist/mygo/internal/reactive"
	sa "github.com/egoist/mygo/internal/styleattr"
	"github.com/egoist/mygo/internal/wait"
	"github.com/egoist/mygo/style"
)

// TestDynamicTransientZeroAllocs verifies that style.Of inside style.Dynamic
// uses the main-thread transient arena and allocates 0 bytes on steady-state
// updates, both for single-layer Dynamic and layered Dynamic.
func TestDynamicTransientZeroAllocs(t *testing.T) {
	t.Run("single_layer", func(t *testing.T) {
		frame := NewSignal(0)
		var box Element
		tt := NewTester(func() {
			Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
				box = Box().Style(style.Dynamic(func() style.Attr {
					f := frame.Get()
					return style.Of(
						style.Position(style.Absolute),
						style.Left(float32(10+f%50)),
						style.Top(float32(20+(f*3)%40)),
						style.Width(24),
						style.Height(24),
						style.Radius(6),
						style.Shadow(style.BoxShadow{Y: 2, Blur: 8, Color: style.RGBA(0, 0, 0, 0.27)}),
						style.Background(style.RGB(uint8(40+f%180), 80, 120)),
					)
				}))
			})
		}, 200, 200)
		defer tt.Close()
		for i := 1; i <= 4; i++ {
			frame.Set(i)
			tt.Frame()
		}
		step := 10
		allocs := testing.AllocsPerRun(50, func() {
			step++
			frame.Set(step)
			tt.Frame()
		})
		if allocs != 0 {
			t.Fatalf("single-layer Dynamic with style.Of allocated %v times/frame, want 0", allocs)
		}
		st := tt.e.style(box.node())
		if st.Left != style.Px(float32(10+step%50)) || st.Top != style.Px(float32(20+(step*3)%40)) {
			t.Fatalf("unexpected final style: left=%v top=%v", st.Left, st.Top)
		}
	})

	t.Run("layered_and_nested", func(t *testing.T) {
		frame := NewSignal(0)
		pkgBase := style.Of(style.Width(30), style.Height(30))
		var box Element
		tt := NewTester(func() {
			Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
				box = Box().Style(style.Position(style.Absolute), style.Dynamic(func() style.Attr {
					f := frame.Get()
					inner := style.Of(style.Left(float32(f%60)), style.Top(float32((f*2)%60)))
					return style.Of(pkgBase, inner, style.Background(style.RGB(uint8(f%200), 100, 50)))
				}))
			})
		}, 200, 200)
		defer tt.Close()
		for i := 1; i <= 4; i++ {
			frame.Set(i)
			tt.Frame()
		}
		step := 10
		allocs := testing.AllocsPerRun(50, func() {
			step++
			frame.Set(step)
			tt.Frame()
		})
		if allocs != 0 {
			t.Fatalf("layered nested Dynamic with style.Of allocated %v times/frame, want 0", allocs)
		}
		st := tt.e.style(box.node())
		if st.Width != style.Px(30) || st.Left != style.Px(float32(step%60)) || st.Top != style.Px(float32((step*2)%60)) {
			t.Fatalf("unexpected layered nested style: w=%v left=%v top=%v", st.Width, st.Left, st.Top)
		}
	})
}

// TestDynamicTransientPackageBundleReuse verifies that package-level style.Of
// bundles returned from style.Dynamic continue to intern and share via bundleID
// even while sibling Dynamic bindings churn the transient arena.
func TestDynamicTransientPackageBundleReuse(t *testing.T) {
	low := style.Of(style.Width(40), style.Height(20), style.Background(style.RGB(240, 200, 200)))
	high := style.Of(style.Width(40), style.Height(20), style.Background(style.RGB(200, 240, 200)))
	frame := NewSignal(0)
	var b1, b2, churn Element
	tt := NewTester(func() {
		Column().Children(func() {
			b1 = Box().Style(style.Dynamic(func() style.Attr {
				if frame.Get()%2 == 0 {
					return low
				}
				return high
			}))
			churn = Box().Style(style.Dynamic(func() style.Attr {
				f := frame.Get()
				return style.Of(style.Width(float32(10+f%30)), style.Height(15), style.Background(style.RGB(uint8(f), 10, 20)))
			}))
			b2 = Box().Style(style.Dynamic(func() style.Attr {
				if frame.Get()%2 == 0 {
					return low
				}
				return high
			}))
		})
	}, 200, 200)
	defer tt.Close()
	for i := 1; i <= 10; i++ {
		frame.Set(i)
		tt.Frame()
		// Each package-level bundle is marked on its first Dynamic use and
		// interned/shared via bundleID from its second use onward (i >= 2 for
		// low, i >= 3 for high).
		if i >= 3 && tt.e.n(b1.node()).style != tt.e.n(b2.node()).style {
			t.Fatalf("frame %d: package bundles not shared: %d != %d", i, tt.e.n(b1.node()).style, tt.e.n(b2.node()).style)
		}
		wantBG := style.RGB(200, 240, 200)
		if i%2 == 0 {
			wantBG = style.RGB(240, 200, 200)
		}
		if got := tt.e.style(b1.node()).Background; got != wantBG {
			t.Fatalf("frame %d: b1 bg=%v, want %v", i, got, wantBG)
		}
		if got := tt.e.style(churn.node()).Width; got != style.Px(float32(10+i%30)) {
			t.Fatalf("frame %d: churn width=%v", i, got)
		}
	}
}

// TestDynamicTransientMemoAndEscapeSafety verifies that Memo[style.Attr]
// (passed directly to style.Dynamic or read lazily inside a Dynamic closure)
// and lazy-cached first-run closures never alias overwritten transient slots.
func TestDynamicTransientMemoAndEscapeSafety(t *testing.T) {
	t.Run("direct_memo", func(t *testing.T) {
		w := NewSignal(float32(25))
		noise := NewSignal(0)
		var b1, b2 Element
		tt := NewTester(func() {
			m := NewMemo(func() style.Attr {
				return style.Of(style.Width(w.Get()), style.Height(12), style.Background(style.RGB(10, 20, 30)))
			})
			Column().Children(func() {
				b1 = Box().Style(style.Dynamic(m))
				Box().Style(style.Dynamic(func() style.Attr {
					n := noise.Get()
					return style.Of(style.Width(float32(90+n)), style.Height(99), style.Background(style.RGB(250, 0, 0)))
				}))
				b2 = Box().Style(style.Dynamic(m))
			})
		}, 300, 300)
		defer tt.Close()
		for i := range 6 {
			w.Set(float32(25 + i*5))
			noise.Set(i + 1)
			tt.Frame()
			for name, el := range map[string]Element{"b1": b1, "b2": b2} {
				st := tt.e.style(el.node())
				if st.Width != style.Px(float32(25+i*5)) || st.Height != style.Px(12) || st.Background != style.RGB(10, 20, 30) {
					t.Fatalf("step %d %s corrupted: w=%v h=%v bg=%v", i, name, st.Width, st.Height, st.Background)
				}
			}
		}
	})

	t.Run("lazy_memo_inside_dynamic_closure", func(t *testing.T) {
		w := NewSignal(float32(30))
		gate := NewSignal(false)
		noise := NewSignal(0)
		var b1, b2 Element
		tt := NewTester(func() {
			m := NewMemo(func() style.Attr {
				return style.Of(style.Width(w.Get()), style.Height(18), style.Background(style.RGB(40, 50, 60)))
			})
			Column().Children(func() {
				b1 = Box().Style(style.Dynamic(func() style.Attr {
					if !gate.Get() {
						return style.Of(style.Width(10), style.Height(10))
					}
					return m.Get()
				}))
				Box().Style(style.Dynamic(func() style.Attr {
					n := noise.Get()
					return style.Of(style.Width(float32(88+n)), style.Height(77), style.Background(style.RGB(255, 1, 2)))
				}))
				b2 = Box().Style(style.Dynamic(func() style.Attr {
					if !gate.Get() {
						return style.Of(style.Width(10), style.Height(10))
					}
					return m.Get()
				}))
			})
		}, 300, 300)
		defer tt.Close()
		// Flip gate on a later frame (again == true) so m computes lazily inside
		// b1's BindDynamic while the transient arena is active; EndDynamicEval
		// must detach the slot so b2 reads an uncorrupted bundle after noise runs.
		gate.Set(true)
		noise.Set(1)
		tt.Frame()
		for step := range 5 {
			noise.Set(step + 2)
			tt.Frame()
			for name, el := range map[string]Element{"b1": b1, "b2": b2} {
				st := tt.e.style(el.node())
				if st.Width != style.Px(30) || st.Height != style.Px(18) || st.Background != style.RGB(40, 50, 60) {
					t.Fatalf("step %d %s corrupted: w=%v h=%v bg=%v", step, name, st.Width, st.Height, st.Background)
				}
			}
		}
		w.Set(42)
		noise.Set(99)
		tt.Frame()
		for name, el := range map[string]Element{"b1": b1, "b2": b2} {
			st := tt.e.style(el.node())
			if st.Width != style.Px(42) || st.Height != style.Px(18) || st.Background != style.RGB(40, 50, 60) {
				t.Fatalf("after w update %s corrupted: w=%v h=%v bg=%v", name, st.Width, st.Height, st.Background)
			}
		}
	})

	t.Run("first_run_cached_var", func(t *testing.T) {
		tick := NewSignal(0)
		var saved style.Attr
		var b1 Element
		tt := NewTester(func() {
			Column().Children(func() {
				b1 = Box().Style(style.Dynamic(func() style.Attr {
					_ = tick.Get()
					if saved == (style.Attr{}) {
						saved = style.Of(style.Width(55), style.Height(25), style.Background(style.RGB(11, 22, 33)))
					}
					return saved
				}))
				Box().Style(style.Dynamic(func() style.Attr {
					f := tick.Get()
					return style.Of(style.Width(float32(100+f)), style.Height(100), style.Background(style.RGB(200, 100, 50)))
				}))
			})
		}, 300, 300)
		defer tt.Close()
		for i := 1; i <= 5; i++ {
			tick.Set(i)
			tt.Frame()
			st := tt.e.style(b1.node())
			if st.Width != style.Px(55) || st.Height != style.Px(25) || st.Background != style.RGB(11, 22, 33) {
				t.Fatalf("step %d: cached var corrupted: w=%v h=%v bg=%v", i, st.Width, st.Height, st.Background)
			}
		}
	})

	t.Run("lazy_style_inside_dynamic", func(t *testing.T) {
		on := NewSignal(false)
		noise := NewSignal(0)
		ls := &lazyStyle{make: func() style.Attr {
			return style.Of(style.Width(44), style.Height(16), style.Background(style.RGB(7, 8, 9)))
		}}
		var b1, b2 Element
		tt := NewTester(func() {
			Column().Children(func() {
				b1 = Box().Style(style.Dynamic(func() style.Attr {
					if on.Get() {
						return ls.get()
					}
					return style.Attr{}
				}))
				Box().Style(style.Dynamic(func() style.Attr {
					n := noise.Get()
					return style.Of(style.Width(float32(99+n)), style.Height(88), style.Background(style.RGB(200, 10, 20)))
				}))
				b2 = Box().Style(style.Dynamic(func() style.Attr {
					if on.Get() {
						return ls.get()
					}
					return style.Attr{}
				}))
			})
		}, 300, 300)
		defer tt.Close()
		// Trigger ls.get() for the first time on an update (again == true).
		on.Set(true)
		noise.Set(1)
		tt.Frame()
		for i := 2; i <= 6; i++ {
			noise.Set(i)
			tt.Frame()
			for name, el := range map[string]Element{"b1": b1, "b2": b2} {
				st := tt.e.style(el.node())
				if st.Width != style.Px(44) || st.Height != style.Px(16) || st.Background != style.RGB(7, 8, 9) {
					t.Fatalf("step %d %s lazyStyle corrupted: w=%v h=%v bg=%v", i, name, st.Width, st.Height, st.Background)
				}
			}
		}
	})
}

// TestDynamicTransientOverflowAndAsyncPanic verifies clean heap fallback when
// exceeding arena slot count (>16 nested bundles) or attr count (>16 attrs),
// and clean arena cleanup when an Async panics mid-Dynamic evaluation.
func TestDynamicTransientOverflowAndAsyncPanic(t *testing.T) {
	t.Run("overflow_slots_and_attrs", func(t *testing.T) {
		tick := NewSignal(0)
		var deepBox, wideBox Element
		tt := NewTester(func() {
			Column().Children(func() {
				deepBox = Box().Style(style.Dynamic(func() style.Attr {
					f := tick.Get()
					cur := style.Of(style.Width(float32(20+f)), style.Height(10))
					for i := range 20 {
						cur = style.Of(cur, style.Gap(float32(i)))
					}
					return cur
				}))
				wideBox = Box().Style(style.Dynamic(func() style.Attr {
					f := tick.Get()
					return style.Of(
						style.Width(float32(30+f)), style.Height(20), style.MinWidth(5), style.MinHeight(5),
						style.MaxWidth(200), style.MaxHeight(200), style.PaddingTop(1), style.PaddingRight(2),
						style.PaddingBottom(3), style.PaddingLeft(4), style.MarginTop(1), style.MarginRight(2),
						style.MarginBottom(3), style.MarginLeft(4), style.Gap(6), style.Radius(4),
						style.Opacity(0.9), style.Background(style.RGB(uint8(f), 50, 60)),
					)
				}))
			})
		}, 300, 300)
		defer tt.Close()
		for i := 1; i <= 4; i++ {
			tick.Set(i)
			tt.Frame()
			if st := tt.e.style(deepBox.node()); st.Width != style.Px(float32(20+i)) || st.Gap != 19 {
				t.Fatalf("deepBox step %d: w=%v gap=%v", i, st.Width, st.Gap)
			}
			if st := tt.e.style(wideBox.node()); st.Width != style.Px(float32(30+i)) || st.Background != style.RGB(uint8(i), 50, 60) {
				t.Fatalf("wideBox step %d: w=%v bg=%v", i, st.Width, st.Background)
			}
		}
	})

	t.Run("async_panic_cleanup", func(t *testing.T) {
		gate := make(chan float32, 1)
		tick := NewSignal(0)
		var asyncBox, normalBox Element
		tt := NewTester(func() {
			Column().Children(func() {
				Loading(func() { Text("loading") }, func() {
					a := NewAsync(func() int { return tick.Get() }, func(ctx context.Context, k int) (float32, error) {
						if k == 0 {
							return 15, nil
						}
						select {
						case v := <-gate:
							return v, nil
						case <-ctx.Done():
							return 0, ctx.Err()
						}
					})
					asyncBox = Box().Style(style.Dynamic(func() style.Attr {
						// Allocate a transient bundle before reading the pending Async.
						prefix := style.Of(style.Height(10), style.Radius(4))
						return style.Of(prefix, style.Width(a.Get()))
					}))
				})
				normalBox = Box().Style(style.Dynamic(func() style.Attr {
					f := tick.Get()
					return style.Of(style.Width(float32(40+f)), style.Height(12))
				}))
			})
		}, 200, 200)
		defer tt.Close()
		tt.Frame()
		// Trigger pending Async on update (again == true).
		tick.Set(1)
		tt.Frame()
		if sa.DynamicActive() {
			t.Fatal("transient arena remained active after Async panic")
		}
		if sa.IsTransient(sa.NewConsts(2)) {
			t.Fatal("NewConsts returned transient bundle after Async panic")
		}
		gate <- 64
		wait.Until(t, "async dynamic resolved", func() bool {
			tt.Frame()
			return asyncBox.node() != 0 && tt.e.style(asyncBox.node()).Width == style.Px(64)
		})
		if got := tt.e.style(normalBox.node()).Width; got != style.Px(41) {
			t.Fatalf("normalBox width=%v, want 41", got)
		}
	})
}

// TestMetaPaintOnlyMaskMatchesUpdateMeta mechanically verifies that mutating
// any unit marked in metaPaintOnlyMask never changes layMeta or styleTable.slop.
func TestMetaPaintOnlyMaskMatchesUpdateMeta(t *testing.T) {
	tb := newStyleTable()
	baseAttr := style.Of(
		style.Position(style.Absolute),
		style.Left(10), style.Top(20),
		style.Width(24), style.Height(24),
		style.Padding(4),
		style.Shadow(style.BoxShadow{Y: 2, Blur: 6, Color: style.RGBA(0, 0, 0, 0.2)}),
	)
	baseID := tb.styleID(baseAttr)
	base := *tb.get(baseID)
	baseMeta := tb.meta[baseID&styleSlotMask]
	baseSlop := tb.slop

	ty := reflect.TypeFor[cstyle]()
	for u := range uint(sa.NUnits) {
		if !isMetaPaintOnly(u) {
			continue
		}
		un := sa.Units[u]
		// Find field at offset un.Off and mutate it.
		s := base
		sa.Mark(s.p(), u)
		mutated := false
		for i := range ty.NumField() {
			f := ty.Field(i)
			if uintptr(un.Off) >= f.Offset && uintptr(un.Off) < f.Offset+f.Type.Size() {
				v := reflect.NewAt(f.Type, unsafe.Add(s.p(), f.Offset)).Elem()
				mutated = poke(v, f.Name)
				break
			}
		}
		if !mutated {
			t.Fatalf("could not poke unit %d (%s)", u, sa.UnitNames[u])
		}
		slot := tb.reserve()
		tb.list[slot] = s
		tb.slop = baseSlop
		tb.updateMeta(slot)
		gotMeta := tb.meta[slot]
		gotSlop := tb.slop
		tb.unreserve(slot)
		if gotMeta != baseMeta || gotSlop != baseSlop {
			t.Errorf("unit %d (%s) is in metaPaintOnlyMask but changed layMeta (%+v vs %+v) or slop (%v vs %v)",
				u, sa.UnitNames[u], gotMeta, baseMeta, gotSlop, baseSlop)
		}
	}
}

// TestLayeredBindEvalFastPathTransitions checks that transitioning a single-unit
// reactive property between set, unset (Auto), percentage, and overridden states
// stays exact with the incremental mergeLayers patch path.
func TestLayeredBindEvalFastPathTransitions(t *testing.T) {
	left := NewSignal[style.Length](style.Px(10))
	top := NewSignal[style.Length](style.Px(20))
	bg := NewSignal(style.RGB(10, 20, 30))
	var box Element
	tt := NewTester(func() {
		Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			box = Box().Style(
				style.Position(style.Absolute),
				style.Width(24), style.Height(24),
				style.Left(left),
				style.Top(top),
				style.Background(bg),
			)
		})
	}, 200, 200)
	defer tt.Close()

	// Warm up both ping-pong slots to enter synced fast path.
	for i := 1; i <= 5; i++ {
		reactive.Batch(func() {
			left.Set(style.Px(float32(10 + i)))
			top.Set(style.Px(float32(20 + i)))
			bg.Set(style.RGB(uint8(10+i), 20, 30))
		})
		tt.Frame()
	}

	// Verify 0 allocs on steady-state multi-property update.
	step := 20
	allocs := testing.AllocsPerRun(50, func() {
		step++
		reactive.Batch(func() {
			left.Set(style.Px(float32(step)))
			top.Set(style.Px(float32(step + 5)))
			bg.Set(style.RGB(uint8(step%200), 40, 80))
		})
		tt.Frame()
	})
	if allocs != 0 {
		t.Fatalf("layered BindEval fast path allocated %v times/frame, want 0", allocs)
	}

	// Switch Left to Percent(50) (clears lmeSimpleAbs!) and verify layout updates.
	left.Set(style.Percent(50))
	tt.Frame()
	if b := box.LayoutBounds(); b.X != 100 {
		t.Fatalf("Left(Percent(50)): x=%v, want 100", b.X)
	}

	// Switch Left to Length(0) (unset, clearing layerSingle!) and Auto, then back to Px(35).
	left.Set(0)
	tt.Frame()
	if st := tt.e.style(box.node()); st.Left != 0 {
		t.Fatalf("Left(0): left=%v, want 0", st.Left)
	}
	left.Set(style.Auto)
	tt.Frame()
	if st := tt.e.style(box.node()); st.Left != style.Auto {
		t.Fatalf("Left(Auto): left=%v, want Auto", st.Left)
	}
	left.Set(style.Px(35))
	tt.Frame()
	if b := box.LayoutBounds(); b.X != 35 {
		t.Fatalf("Left(Px(35)) after unset/Auto: x=%v, want 35", b.X)
	}
}

// TestLayeredSingleEdgeCases covers duplicate layerSingle units, later static
// and When overrides, layerSingle at k==0, logical layerSingle (Start/End),
// style table sweep/compaction with layerSyncedBoth, Element.Style(style.Of)
// inside style.Dynamic, nested BeginDynamicEval, and panic in lazyStyle.make.
func TestLayeredSingleEdgeCases(t *testing.T) {
	t.Run("duplicate_and_overridden_single_layers", func(t *testing.T) {
		a := NewSignal[style.Length](style.Px(10))
		b := NewSignal[style.Length](style.Px(40))
		override := NewSignal(false)
		var dupBox, staticOverBox, whenOverBox Element
		tt := NewTester(func() {
			Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
				dupBox = Box().Style(
					style.Position(style.Absolute),
					style.Width(20), style.Height(20),
					style.Left(a),
					style.Left(b),
				)
				staticOverBox = Box().Style(
					style.Position(style.Absolute),
					style.Width(20), style.Height(20),
					style.Left(a),
					style.Left(75),
				)
				whenOverBox = Box().Style(
					style.Position(style.Absolute),
					style.Width(20), style.Height(20),
					style.Left(a),
					style.When(override, style.Left(90)),
				)
			})
		}, 200, 200)
		defer tt.Close()
		for i := 1; i <= 4; i++ {
			a.Set(style.Px(float32(10 + i)))
			b.Set(style.Px(float32(40 + i)))
			tt.Frame()
		}
		if got := dupBox.LayoutBounds().X; got != 44 {
			t.Fatalf("duplicate Left: x=%v, want 44", got)
		}
		if got := staticOverBox.LayoutBounds().X; got != 75 {
			t.Fatalf("static-overridden Left: x=%v, want 75", got)
		}
		if got := whenOverBox.LayoutBounds().X; got != 14 {
			t.Fatalf("when(false) Left: x=%v, want 14", got)
		}
		override.Set(true)
		a.Set(style.Px(22))
		tt.Frame()
		if got := whenOverBox.LayoutBounds().X; got != 90 {
			t.Fatalf("when(true) Left: x=%v, want 90", got)
		}
		override.Set(false)
		tt.Frame()
		if got := whenOverBox.LayoutBounds().X; got != 22 {
			t.Fatalf("when(false) restored Left: x=%v, want 22", got)
		}
	})

	t.Run("layer_single_at_k0_and_compaction", func(t *testing.T) {
		left := NewSignal[style.Length](style.Px(12))
		var box Element
		tt := NewTester(func() {
			Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
				// First layer (k == 0) is a reactive single-unit property.
				box = Box().Style(
					style.Left(left),
					style.Position(style.Absolute),
					style.Width(20), style.Height(20),
				)
			})
		}, 200, 200)
		defer tt.Close()
		for i := 1; i <= 4; i++ {
			left.Set(style.Px(float32(12 + i)))
			tt.Frame()
		}
		if got := box.LayoutBounds().X; got != 16 {
			t.Fatalf("k==0 layerSingle: x=%v, want 16", got)
		}
		// Force style table sweep + compaction while layerSyncedBoth is active.
		tt.e.sweepStyles()
		tt.e.compactStyles()
		left.Set(style.Px(52))
		tt.Frame()
		if got := box.LayoutBounds().X; got != 52 {
			t.Fatalf("after compactStyles: x=%v, want 52", got)
		}
	})

	t.Run("logical_single_layer_rtl", func(t *testing.T) {
		start := NewSignal[style.Length](style.Px(15))
		var box Element
		tt := NewTester(func() {
			Box().Style(style.Width(200), style.Height(100)).Children(func() {
				box = Box().Style(
					style.Position(style.Absolute),
					style.Width(20), style.Height(20),
					style.InsetStart(start),
				)
			})
		}, 200, 100)
		defer tt.Close()
		tt.SetDirection(RightToLeft)
		for i := 1; i <= 4; i++ {
			start.Set(style.Px(float32(10 * i)))
			tt.Frame()
		}
		// In RTL inside 200px container, InsetStart(40) places 20px box at X = 200 - 40 - 20 = 140.
		if got := box.LayoutBounds().X; got != 140 {
			t.Fatalf("RTL logical InsetStart(40): x=%v, want 140", got)
		}
	})

	t.Run("element_style_inside_dynamic_and_lazy_panic", func(t *testing.T) {
		tick := NewSignal(0)
		var target, dynBox Element
		tt := NewTester(func() {
			Column().Children(func() {
				target = Box().Style(style.Width(10), style.Height(10))
				dynBox = Box().Style(style.Dynamic(func() style.Attr {
					f := tick.Get()
					if f == 2 {
						// Calling Style(style.Of(...)) inside Dynamic touches bundleID
						// on a transient bundle; EndDynamicEval must detach it cleanly.
						target.Style(style.Of(style.Width(33), style.Height(11)))
					}
					return style.Of(style.Width(float32(20+f)), style.Height(12))
				}))
			})
		}, 200, 200)
		defer tt.Close()
		for i := 1; i <= 5; i++ {
			tick.Set(i)
			tt.Frame()
		}
		if got := tt.e.style(target.node()).Width; got != style.Px(33) {
			t.Fatalf("target width = %v, want 33", got)
		}
		if got := tt.e.style(dynBox.node()).Width; got != style.Px(25) {
			t.Fatalf("dynBox width = %v, want 25", got)
		}

		// Panic inside lazyStyle.make must restore dynamic eval depth via defer.
		mark := sa.BeginDynamicEval()
		ls := &lazyStyle{make: func() style.Attr { panic("lazy boom") }}
		func() {
			defer func() { _ = recover() }()
			_ = ls.get()
		}()
		// Transient arena must still be active after deferred ResumeDynamicEval.
		b := sa.NewConsts(2)
		if !sa.IsTransient(b) {
			t.Fatal("dynamic eval depth was not restored after lazyStyle panic")
		}
		sa.EndDynamicEval(mark)

		// Guarded bundleID on an empty zero-valued Bundle must return 0, not panic.
		var empty sa.Bundle
		if id := tt.e.styles.bundleID(&empty); id != 0 {
			t.Fatalf("empty bundleID = %d, want 0", id)
		}
	})

	t.Run("multi_attr_style_and_when_inside_dynamic", func(t *testing.T) {
		attach := NewSignal(0)
		tick := NewSignal(0)
		cond := NewSignal(false)
		var targetMulti, targetOverflow, targetWhen, dynWhen, dynBox Element
		tt := NewTester(func() {
			Column().Children(func() {
				targetMulti = Box().Style(style.Width(10), style.Height(10))
				targetOverflow = Box().Style(style.Width(10), style.Height(10))
				targetWhen = Box().Style(style.Width(10), style.Height(10))
				dynWhen = Box().Style(style.Dynamic(func() style.Attr {
					f := tick.Get()
					return style.When(cond, style.Of(style.Width(float32(50+f)), style.Height(14)))
				}))
				// Separate Dynamic that attaches targetWhen once on update (again==true)
				// so its child BindWhen effect stays alive while dynBox churns the arena.
				Box().Style(style.Dynamic(func() style.Attr {
					if attach.Get() == 1 {
						targetWhen.Style(style.When(cond, style.Of(style.Width(77), style.Height(19))))
					}
					return style.Of(style.Width(12), style.Height(12))
				}))
				dynBox = Box().Style(style.Dynamic(func() style.Attr {
					f := tick.Get()
					if f >= 1 && f <= 3 {
						// len >= 2 attrs containing a transient bundle must not poison attrCache.
						targetMulti.Style(style.Padding(4), style.Of(style.Width(float32(30+f*10)), style.Height(11)))
						// Overflow bundle (>16 attrs) wrapping an inner transient bundle.
						inner := style.Of(style.Width(float32(60+f*5)), style.Height(15))
						wide := style.Of(
							inner, style.MinWidth(1), style.MinHeight(1), style.MaxWidth(200), style.MaxHeight(200),
							style.PaddingTop(1), style.PaddingRight(1), style.PaddingBottom(1), style.PaddingLeft(1),
							style.MarginTop(1), style.MarginRight(1), style.MarginBottom(1), style.MarginLeft(1),
							style.Gap(2), style.Radius(3), style.Opacity(0.9), style.ZIndex(1),
						)
						targetOverflow.Style(style.Padding(2), wide)
					}
					return style.Of(style.Width(float32(20+f)), style.Height(12))
				}))
			})
		}, 300, 300)
		defer tt.Close()

		attach.Set(1)
		tt.Frame()
		for i := 1; i <= 3; i++ {
			tick.Set(i)
			tt.Frame()
			if got := tt.e.style(targetMulti.node()).Width; got != style.Px(float32(30+i*10)) {
				t.Fatalf("frame %d targetMulti width = %v, want %v", i, got, style.Px(float32(30+i*10)))
			}
			if got := tt.e.style(targetOverflow.node()).Width; got != style.Px(float32(60+i*5)) {
				t.Fatalf("frame %d targetOverflow width = %v, want %v", i, got, style.Px(float32(60+i*5)))
			}
		}
		// Churn arena several more times before flipping cond to true.
		for i := 4; i <= 7; i++ {
			tick.Set(i)
			tt.Frame()
		}
		if got := tt.e.style(dynWhen.node()).Width; got != 0 {
			t.Fatalf("dynWhen with cond=false width = %v, want 0", got)
		}
		cond.Set(true)
		tt.Frame()
		if st := tt.e.style(targetWhen.node()); st.Width != style.Px(77) || st.Height != style.Px(19) {
			t.Fatalf("targetWhen after cond=true: w=%v h=%v, want 77x19", st.Width, st.Height)
		}
		if st := tt.e.style(dynWhen.node()); st.Width != style.Px(57) || st.Height != style.Px(14) {
			t.Fatalf("dynWhen after cond=true: w=%v h=%v, want 57x14", st.Width, st.Height)
		}
		if got := tt.e.style(dynBox.node()).Width; got != style.Px(27) {
			t.Fatalf("dynBox width = %v, want 27", got)
		}
	})

	t.Run("unit_byte_sizes_inset_end_and_nested_eval", func(t *testing.T) {
		inv := NewSignal(false)
		edge := NewSignal(style.EdgeCap)
		op := NewSignal(float32(0.5))
		bg := NewSignal(style.RGB(10, 20, 30))
		end := NewSignal[style.Length](style.Px(12))
		var box, rtlBox Element
		tt := NewTester(func() {
			Box().Style(style.Width(200), style.Height(100)).Children(func() {
				// Exercises UnitBytes sizes 1 (Invisible), 2 at odd offset 681
				// (TextBoxEdge), 8 (Opacity), and 12 (Background) in layered BindEval.
				box = Box().Style(
					style.Width(40), style.Height(20),
					style.Invisible(inv),
					style.TextBoxEdge(edge),
					style.Opacity(op),
					style.Background(bg),
				)
				rtlBox = Box().Style(
					style.Position(style.Absolute),
					style.Width(20), style.Height(20),
					style.InsetEnd(end),
				)
			})
		}, 200, 100)
		defer tt.Close()
		tt.SetDirection(RightToLeft)

		edges := []style.TextEdge{style.EdgeCap, style.EdgeEx, style.EdgeIdeographic, style.EdgeText}
		for i := 1; i <= 5; i++ {
			reactive.Batch(func() {
				inv.Set(i%2 == 1)
				edge.Set(edges[i%len(edges)])
				op.Set(float32(i) * 0.15)
				bg.Set(style.RGB(uint8(10+i*5), 20, 30))
				end.Set(style.Px(float32(10 * i)))
			})
			tt.Frame()
		}
		st := tt.e.style(box.node())
		if !st.Invisible || st.TextBoxEdge != (style.TextEdges{Over: style.EdgeEx, Under: style.EdgeText}) ||
			st.Opacity != style.Frac(0.75) || st.Background != style.RGB(35, 20, 30) {
			t.Fatalf("unexpected multi-size style: inv=%v edge=%+v op=%+v bg=%v",
				st.Invisible, st.TextBoxEdge, st.Opacity, st.Background)
		}
		// In RTL inside 200px container, InsetEnd(50) places 20px box at X = 50.
		if got := rtlBox.LayoutBounds().X; got != 50 {
			t.Fatalf("RTL logical InsetEnd(50): x=%v, want 50", got)
		}

		// Direct unit-level checks for odd-offset size-2 (UTextBoxEdge) and
		// size-16 (UTextStroke) in CopyUnitBytes, PatchUnitBytes, and DiffSetUnits.
		var a, b, dst cstyle
		sa.Put(a.p(), sa.OffTextBoxEdge, sa.UTextBoxEdge, style.TextEdges{Over: style.EdgeCap, Under: style.EdgeAlphabetic})
		sa.Put(b.p(), sa.OffTextBoxEdge, sa.UTextBoxEdge, style.TextEdges{Over: style.EdgeEx, Under: style.EdgeText})
		sa.Put(a.p(), sa.OffTextStroke, sa.UTextStroke, textStroke{width: 1, color: style.RGB(1, 2, 3)})
		sa.Put(b.p(), sa.OffTextStroke, sa.UTextStroke, textStroke{width: 2, color: style.RGB(4, 5, 6)})
		diff := sa.DiffSetUnits(a.p(), b.p())
		if diff[sa.UTextBoxEdge/64]&(1<<(sa.UTextBoxEdge%64)) == 0 || diff[sa.UTextStroke/64]&(1<<(sa.UTextStroke%64)) == 0 {
			t.Fatalf("DiffSetUnits missed size-2 or size-16 unit: %x", diff)
		}
		if !sa.PatchUnitBytes(dst.p(), a.p(), b.p(), sa.OffTextStroke, sa.Units[sa.UTextStroke].Size) {
			t.Fatal("PatchUnitBytes size-16 reported unchanged")
		}
		if sa.PatchUnitBytes(dst.p(), b.p(), b.p(), sa.OffTextStroke, sa.Units[sa.UTextStroke].Size) {
			t.Fatal("PatchUnitBytes size-16 reported changed for identical value")
		}
		if !sa.CopyUnitBytes(a.p(), b.p(), sa.OffTextStroke, sa.Units[sa.UTextStroke].Size) {
			t.Fatal("CopyUnitBytes size-16 reported unchanged")
		}
		if a.TextStroke != (textStroke{width: 2, color: style.RGB(4, 5, 6)}) || b.TextStroke != (textStroke{}) {
			t.Fatalf("CopyUnitBytes size-16 unexpected result: a=%+v b=%+v", a.TextStroke, b.TextStroke)
		}

		// Nested BeginDynamicEval / EndDynamicEval preserves outer slots and depth.
		m1 := sa.BeginDynamicEval()
		outer := sa.NewConsts(2)
		outer.Consts = append(outer.Consts, style.Width(11), style.Height(22))
		m2 := sa.BeginDynamicEval()
		inner := sa.NewConsts(2)
		inner.Consts = append(inner.Consts, style.Width(33), style.Height(44))
		sa.EndDynamicEval(m2)
		if !sa.DynamicActive() {
			t.Fatal("DynamicActive false after inner EndDynamicEval")
		}
		if len(outer.Consts) != 2 || outer.Consts[0] != style.Width(11) {
			t.Fatalf("outer transient bundle clobbered by inner EndDynamicEval: %+v", outer.Consts)
		}
		sa.EndDynamicEval(m1)
		if sa.DynamicActive() {
			t.Fatal("DynamicActive still true after outer EndDynamicEval")
		}
	})

	t.Run("dynamic_per_frame_memo_circuit_breaker", func(t *testing.T) {
		tick := NewSignal(0)
		var box Element
		var sawTransient [8]bool
		idx := 0
		tt := NewTester(func() {
			wEven := NewMemo(func() float32 { return float32(20 + tick.Get()*3) })
			wOdd := NewMemo(func() float32 { return float32(20 + tick.Get()*3) })
			box = Box().Style(style.Dynamic(func() style.Attr {
				var w float32
				if tick.Get()%2 == 0 {
					w = wEven.Get()
				} else {
					w = wOdd.Get()
				}
				a := style.Of(style.Width(w), style.Height(10))
				if idx < len(sawTransient) {
					_, _, p := sa.Words(a)
					sawTransient[idx] = sa.IsTransient((*sa.Bundle)(p))
					idx++
				}
				return a
			}))
		}, 200, 200)
		defer tt.Close()
		for i := 1; i <= 6; i++ {
			tick.Set(i)
			tt.Frame()
			if got := tt.e.style(box.node()).Width; got != style.Px(float32(20+i*3)) {
				t.Fatalf("frame %d width = %v, want %v", i, got, style.Px(float32(20+i*3)))
			}
		}
		// Run 0 is initial (!again -> non-transient), runs 1..2 try transient and
		// detach on lazy memo recompute, runs 3+ trip the circuit breaker (non-transient).
		if sawTransient[0] || !sawTransient[1] || !sawTransient[2] || sawTransient[3] || sawTransient[4] {
			t.Fatalf("unexpected memo circuit-breaker trace: %v", sawTransient[:idx])
		}
	})
}
