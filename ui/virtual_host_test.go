package ui

import (
	"testing"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/reactive"
	"github.com/egoist/mygo/style"
)

func TestVirtualRowHostAvoidsPerRowExtAndServesAccessKeyPointer(t *testing.T) {
	sel := NewSignal(2)
	var l *ListElement[int, int]
	tt := NewTester(func() {
		l = List(ints(100), self, textRow).
			RowHeight(24).
			Select(sel).
			Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(0), style.Gap(0))
	}, 300, 200)

	if len(l.v.order) == 0 {
		t.Fatal("expected mounted rows")
	}
	if len(tt.e.keys) != 0 {
		t.Errorf("engine.keys has %d entries, want 0 (virtual rows resolve keys lazily)", len(tt.e.keys))
	}
	for _, r := range l.v.order {
		x := tt.e.ext[r.node]
		if x == nil {
			t.Fatalf("row %d missing nodeExt", r.i)
		}
		if x.acc != &emptyAcc {
			t.Errorf("row %d allocated accessExt; want lazy virtualRowHost.rowPosition", r.i)
		}
		if x.more != &emptyMore {
			t.Errorf("row %d allocated moreExt; want lazy virtualRowHost.rowPointer and owner disposal on virtual", r.i)
		}
		if got := tt.e.nodeKey(r.node); got != r.key {
			t.Errorf("nodeKey(row %d) = %v, want %v", r.i, got, r.key)
		}
	}

	// Accessibility tree still reports 1-based PosInSet and SetSize via virtualRowHost.
	tree := tt.e.accessTree()
	posByID := map[uint64][2]int{}
	for _, n := range tree.Nodes {
		posByID[n.ID] = [2]int{n.PosInSet, n.SetSize}
	}
	r3 := l.v.rows[3]
	if r3 == nil {
		t.Fatal("row 3 not mounted")
	}
	if got := posByID[uint64(r3.node)]; got != [2]int{4, 100} {
		t.Errorf("accessTree row 3 PosInSet/SetSize = %v, want [4 100]", got)
	}

	// Pointer click on row 4 selects key 4 through virtualRowHost.rowPointer.
	r4 := l.v.rows[4]
	if r4 == nil {
		t.Fatal("row 4 not mounted")
	}
	box := tt.e.absRect(r4.node)
	tt.ClickAt(Point{box.X + box.W/2, box.Y + box.H/2})
	tt.Frame()
	if got := sel.Peek(); got != 4 {
		t.Errorf("after click on row 4, sel = %d, want 4", got)
	}

	// Accessibility default action on row 1 selects key 1 through virtualRowHost.rowPointer.
	r1 := l.v.rows[1]
	if r1 == nil {
		t.Fatal("row 1 not mounted")
	}
	tt.e.accessAction(platform.SurfaceEvent{
		Kind:   platform.AccessAction,
		ID:     uint64(r1.node),
		Action: platform.AccessPress,
	})
	tt.Frame()
	if got := sel.Peek(); got != 1 {
		t.Errorf("after access click on row 1, sel = %d, want 1", got)
	}
}

func TestVirtualListChoiceSyncAndRowSignals(t *testing.T) {
	sel := NewSignal(0)
	selSeen := map[int]bool{}
	focSeen := map[int]bool{}
	var l *ListElement[int, int]
	tt := NewTester(func() {
		l = List(ints(50), self, func(i int, r ListRow) {
			reactive.NewEffect(func() { selSeen[i] = r.Selected() })
			reactive.NewEffect(func() { focSeen[i] = r.Focused() })
			Textf("Row %d", i)
		}).
			RowHeight(24).
			Select(sel).
			KeepAccent().
			Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(0), style.Gap(0))
	}, 300, 160)

	if !selSeen[0] || selSeen[1] {
		t.Fatalf("initial selected signals: row0=%v row1=%v, want true/false", selSeen[0], selSeen[1])
	}
	if tt.e.n(l.v.rows[0].node).state&stateChecked == 0 {
		t.Error("row 0 missing stateChecked")
	}
	if tt.e.n(l.v.rows[1].node).state&stateChecked != 0 {
		t.Error("row 1 unexpectedly has stateChecked")
	}

	// Move selection via signal: only old and new rows update.
	sel.Set(2)
	tt.Frame()
	if selSeen[0] || !selSeen[2] {
		t.Errorf("after sel.Set(2): row0=%v row2=%v, want false/true", selSeen[0], selSeen[2])
	}
	if tt.e.n(l.v.rows[0].node).state&stateChecked != 0 || tt.e.n(l.v.rows[2].node).state&stateChecked == 0 {
		t.Error("stateChecked did not follow sel.Set(2)")
	}

	// Focus enters and leaves with KeepAccent: Focused() signal must still track keyboard focus.
	tt.e.setFocus(l.id, true)
	tt.Frame()
	if !focSeen[2] {
		t.Error("row 2 Focused() = false while list has focus, want true")
	}
	tt.e.setFocus(0, false)
	tt.Frame()
	if focSeen[2] {
		t.Error("row 2 Focused() = true after list lost focus (with KeepAccent), want false")
	}

	// SelectMany same-length swap via Replace updates both old and new rows.
	set := NewSet(1)
	manySel := map[int]bool{}
	var lm *ListElement[int, int]
	tt2 := NewTester(func() {
		lm = List(ints(20), self, func(i int, r ListRow) {
			reactive.NewEffect(func() { manySel[i] = r.Selected() })
			Textf("Row %d", i)
		}).RowHeight(24).SelectMany(set).Style(style.Width(style.Fill), style.Height(style.Fill))
	}, 300, 160)
	if !manySel[1] || manySel[3] {
		t.Fatalf("initial SelectMany: row1=%v row3=%v, want true/false", manySel[1], manySel[3])
	}
	set.Replace(3)
	tt2.Frame()
	if manySel[1] || !manySel[3] {
		t.Errorf("after same-length set.Replace(3): row1=%v row3=%v, want false/true", manySel[1], manySel[3])
	}
	if tt2.e.n(lm.v.rows[1].node).state&stateChecked != 0 || tt2.e.n(lm.v.rows[3].node).state&stateChecked == 0 {
		t.Error("SelectMany stateChecked did not follow set.Replace(3)")
	}
}

func TestVirtualListRowOwnerDisposedAndRelinkPreservesTextStyleGen(t *testing.T) {
	show := NewSignal(true)
	live := map[int]bool{}
	var l *ListElement[int, int]
	tt := NewTester(func() {
		Show(show, func() {
			l = List(ints(200), self, func(i int, r ListRow) {
				live[i] = true
				reactive.OnCleanup(func() { delete(live, i) })
				Textf("Row %d", i)
			}).RowHeight(24).Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(0), style.Gap(0))
		})
	}, 300, 140)

	if len(live) == 0 {
		t.Fatal("expected mounted rows to register cleanups")
	}

	// Scrolling reorders rows with relink and must not bump textStyleGen.
	genBefore := tt.e.textStyleGen
	l.ScrollTo(40, style.Start)
	tt.Frame()
	if tt.e.textStyleGen != genBefore {
		t.Errorf("textStyleGen bumped from %d to %d during virtual list scroll", genBefore, tt.e.textStyleGen)
	}
	if live[0] {
		t.Error("row 0 cleanup did not run after scrolling away")
	}

	// Unmounting the list must dispose every remaining row owner even without per-row moreExt.owner.
	show.Set(false)
	tt.Frame()
	if len(live) != 0 {
		t.Errorf("%d row owners still live after list unmounted, want 0", len(live))
	}
}

func TestVirtualListRejectedOrRedirectedSelection(t *testing.T) {
	items := []string{"A", "B", "C"}
	key := func(v string) string { return v }
	assertOnly := func(t *testing.T, tt *Tester, l *ListElement[string, string], sel *Signal[string], selSeen, focSeen map[string]bool, want string, wantFocus, wantAccent bool) {
		t.Helper()
		if got := sel.Peek(); got != want {
			t.Fatalf("sel = %q, want %q", got, want)
		}
		for _, k := range items {
			expect := k == want
			r := l.v.rows[k]
			if r == nil {
				t.Fatalf("row %q not mounted", k)
			}
			var wantState uint8
			if expect {
				if wantAccent {
					wantState = 2
				} else {
					wantState = 1
				}
			}
			if r.chosenState != wantState {
				t.Errorf("row %q chosenState = %d, want %d", k, r.chosenState, wantState)
			}
			if got := tt.e.n(r.node).base; got != l.v.chosen[wantState] {
				t.Errorf("row %q base style = %v, want %v", k, got, l.v.chosen[wantState])
			}
			if got := tt.e.n(r.node).state&stateChecked != 0; got != expect {
				t.Errorf("row %q stateChecked = %v, want %v", k, got, expect)
			}
			if a, ok := tt.AccessByRole(RoleListItem, k); !ok || a.Selected != expect {
				t.Errorf("row %q access Selected = %v (ok=%v), want %v", k, a.Selected, ok, expect)
			}
			if selSeen != nil && selSeen[k] != expect {
				t.Errorf("row %q Selected() = %v, want %v", k, selSeen[k], expect)
			}
			if focSeen != nil && focSeen[k] != (expect && wantFocus) {
				t.Errorf("row %q Focused() = %v, want %v", k, focSeen[k], expect && wantFocus)
			}
		}
	}

	cases := []struct {
		name     string
		mode     string // "watch-before", "watch-after", "onchange"
		redirect string // "A" (reject) or "C" (redirect)
		byKey    bool
		keepAcc  bool
	}{
		{"watch-before-reject-click", "watch-before", "A", false, false},
		{"watch-before-reject-key", "watch-before", "A", true, false},
		{"watch-before-redirect-click", "watch-before", "C", false, false},
		{"watch-after-reject-click", "watch-after", "A", false, false},
		{"watch-after-redirect-click", "watch-after", "C", false, false},
		{"onchange-reject-click", "onchange", "A", false, false},
		{"onchange-redirect-click", "onchange", "C", false, false},
		{"keep-accent-watch-before-reject", "watch-before", "A", false, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sel := NewSignal("A")
			selSeen := map[string]bool{}
			focSeen := map[string]bool{}
			sawB := false
			reject := func() {
				if sel.Peek() == "B" {
					sawB = true
					sel.Set(tc.redirect)
				}
			}
			var l *ListElement[string, string]
			tt := NewTester(func() {
				if tc.mode == "watch-before" {
					Watch(sel.Get, func(next, _ string) {
						if next == "B" {
							reject()
						}
					})
				}
				Column().Style(style.Size(style.Fill)).Children(func() {
					l = List(items, key, func(v string, r ListRow) {
						reactive.NewEffect(func() { selSeen[v] = r.Selected() })
						reactive.NewEffect(func() { focSeen[v] = r.Focused() })
						Text(v)
					}).RowHeight(30).Select(sel).RowLabel(key).Style(style.Size(style.Fill))
					if tc.keepAcc {
						l.KeepAccent()
					}
					if tc.mode == "onchange" {
						l.OnChange(reject)
					}
				})
				if tc.mode == "watch-after" {
					Watch(sel.Get, func(next, _ string) {
						if next == "B" {
							reject()
						}
					})
				}
			}, 300, 180)
			tt.Frame()
			if tc.byKey {
				tt.e.setFocus(l.id, true)
				tt.Frame()
				tt.Key(0, KeyDown)
			} else {
				b, ok := tt.AccessByRole(RoleListItem, "B")
				if !ok {
					t.Fatal("missing row B")
				}
				tt.ClickAt(b.Bounds.Center())
			}
			tt.Frame()
			if !sawB {
				t.Fatal("rejection handler never observed B")
			}
			assertOnly(t, tt, l, sel, selSeen, focSeen, tc.redirect, true, true)
		})
	}

	t.Run("table-watch-reject", func(t *testing.T) {
		sel := NewSignal("A")
		sawB := false
		var tb *TableElement[string, string]
		tt := NewTester(func() {
			Watch(sel.Get, func(next, _ string) {
				if next == "B" {
					sawB = true
					sel.Set("A")
				}
			})
			cols := []TableColumn{{ID: "name", Title: "Name", Width: 180}}
			tb = Table(items, key, cols, func(v string, _ int) {
				Text(v)
			}).Select(sel).RowLabel(key).Style(style.Size(style.Fill))
		}, 300, 180)
		tt.Frame()
		b, ok := tt.AccessByRole(RoleRow, "B")
		if !ok {
			t.Fatal("missing table row B")
		}
		tt.ClickAt(b.Bounds.Center())
		tt.Frame()
		if !sawB {
			t.Fatal("table watcher never observed B")
		}
		a, okA := tt.AccessByRole(RoleRow, "A")
		b, okB := tt.AccessByRole(RoleRow, "B")
		if !okA || !okB || sel.Peek() != "A" || !a.Selected || b.Selected {
			t.Fatalf("sel=%q A=%v(ok=%v) B=%v(ok=%v), want A true / B false", sel.Peek(), a.Selected, okA, b.Selected, okB)
		}
		if tb.Rows.v.rows["B"].chosenState != 0 || tt.e.n(tb.Rows.v.rows["B"].node).base != tb.Rows.v.chosen[0] {
			t.Fatalf("table row B retained selected style state %d", tb.Rows.v.rows["B"].chosenState)
		}
	})

	t.Run("table-round-rows-before-reject", func(t *testing.T) {
		sel := NewSignal("A")
		sawB := false
		var tb *TableElement[string, string]
		tt := NewTester(func() {
			cols := []TableColumn{{ID: "name", Title: "Name", Width: 180}}
			tb = Table(items, key, cols, func(v string, _ int) {
				Text(v)
			}).Select(sel).RowLabel(key).Style(style.Size(style.Fill))
			tb.OnChange(func() {
				if sel.Peek() == "B" {
					sawB = true
					tb.RoundRows()
					sel.Set("A")
				}
			})
		}, 300, 180)
		tt.Frame()
		b, ok := tt.AccessByRole(RoleRow, "B")
		if !ok {
			t.Fatal("missing table row B")
		}
		tt.ClickAt(b.Bounds.Center())
		tt.Frame()
		if !sawB {
			t.Fatal("table OnChange never observed B")
		}
		a, okA := tt.AccessByRole(RoleRow, "A")
		b, okB := tt.AccessByRole(RoleRow, "B")
		if !okA || !okB || sel.Peek() != "A" || !a.Selected || b.Selected {
			t.Fatalf("sel=%q A=%v(ok=%v) B=%v(ok=%v), want A true / B false", sel.Peek(), a.Selected, okA, b.Selected, okB)
		}
		rA, rB := tb.Rows.v.rows["A"], tb.Rows.v.rows["B"]
		if rA.chosenState != 2 || tt.e.n(rA.node).base != tb.Rows.v.chosen[2] {
			t.Fatalf("row A style after RoundRows: state=%d base=%v want state=2 base=%v", rA.chosenState, tt.e.n(rA.node).base, tb.Rows.v.chosen[2])
		}
		if rB.chosenState != 0 || tt.e.n(rB.node).base != tb.Rows.v.chosen[0] || tt.e.n(rB.node).state&stateChecked != 0 {
			t.Fatalf("row B style after RoundRows reject: state=%d checked=%v", rB.chosenState, tt.e.n(rB.node).state&stateChecked != 0)
		}
	})

	t.Run("lazy-first-read-during-rejected-watch-and-effect", func(t *testing.T) {
		for _, withEffect := range []bool{false, true} {
			name := "watch-only"
			if withEffect {
				name = "effect-then-watch"
			}
			t.Run(name, func(t *testing.T) {
				sel := NewSignal("A")
				var rowB ListRow
				hasRowB := false
				sawB := false
				effSel, effFoc := false, false
				var l *ListElement[string, string]
				tt := NewTester(func() {
					if withEffect {
						subscribed := false
						reactive.NewEffect(func() {
							if (sel.Get() == "B" || subscribed) && hasRowB {
								subscribed = true
								effSel = rowB.Selected()
								effFoc = rowB.Focused()
							}
						})
					}
					Watch(sel.Get, func(next, _ string) {
						if next == "B" {
							sawB = true
							if !withEffect && hasRowB {
								_ = rowB.Selected()
								_ = rowB.Focused()
							}
							sel.Set("A")
						}
					})
					l = List(items, key, func(v string, r ListRow) {
						if v == "B" {
							rowB, hasRowB = r, true
						}
						Text(v)
					}).RowHeight(30).Select(sel).RowLabel(key).Style(style.Size(style.Fill))
				}, 300, 180)
				tt.Frame()
				tt.e.setFocus(l.id, true)
				tt.Frame()
				b, ok := tt.AccessByRole(RoleListItem, "B")
				if !ok {
					t.Fatal("missing row B")
				}
				tt.ClickAt(b.Bounds.Center())
				tt.Frame()
				if !sawB {
					t.Fatal("watcher never observed B")
				}
				if rowB.Selected() || rowB.Focused() {
					t.Fatalf("lazy row B signals after reject: Selected()=%v Focused()=%v, want false/false", rowB.Selected(), rowB.Focused())
				}
				if withEffect && (effSel || effFoc) {
					t.Fatalf("conditional effect saw stale row B signals: sel=%v foc=%v, want false/false", effSel, effFoc)
				}
				assertOnly(t, tt, l, sel, nil, nil, "A", true, true)
			})
		}
	})

	t.Run("select-many-zero-key-first-lead-and-reenter-after-miss", func(t *testing.T) {
		nums := NewSignalFunc([]int{0, 1, 2}, nil)
		set := NewSet(0)
		focSeen := map[int]bool{}
		var l *ListElement[int, int]
		tt := NewTester(func() {
			l = List(nums, self, func(i int, r ListRow) {
				reactive.NewEffect(func() { focSeen[i] = r.Focused() })
				Textf("Row %d", i)
			}).RowHeight(30).SelectMany(set).Style(style.Size(style.Fill))
		}, 300, 180)
		tt.Frame()
		tt.e.setFocus(l.id, true)
		tt.Frame()
		if focSeen[0] {
			t.Fatal("row 0 Focused() = true before first lead")
		}
		tt.ClickAt(tt.e.absRect(l.v.rows[0].node).Center())
		tt.Frame()
		if !focSeen[0] {
			t.Fatal("row 0 Focused() = false after clicking already-selected zero key")
		}
		// Remove row 0 and let cursor() miss while keeping 0 in set, then restore and click 0 again.
		nums.Set([]int{1, 2})
		tt.Frame()
		tt.Key(0, KeyEnter)
		tt.Frame()
		nums.Set([]int{0, 1, 2})
		tt.Frame()
		if focSeen[0] {
			t.Fatal("row 0 Focused() = true immediately after restore before re-leading")
		}
		tt.ClickAt(tt.e.absRect(l.v.rows[0].node).Center())
		tt.Frame()
		if !focSeen[0] {
			t.Fatal("row 0 Focused() = false after clicking restored zero key")
		}
		if w := tt.OwnedWrites(); len(w) > 0 {
			t.Fatalf("unexpected owned writes: %v", w)
		}
	})

	t.Run("gridview-select-many-reenter-after-cursor-miss", func(t *testing.T) {
		nums := NewSignalFunc([]int{0, 1, 2}, nil)
		set := NewSet(0)
		focSeen := map[int]bool{}
		var g *GridElement[int, int]
		tt := NewTester(func() {
			g = GridView(nums, self, func(i int, r ListRow) {
				reactive.NewEffect(func() { focSeen[i] = r.Focused() })
				Textf("Cell %d", i)
			}).CellSize(80, 40).SelectMany(set).Style(style.Size(style.Fill))
		}, 300, 180)
		tt.Frame()
		tt.e.setFocus(g.id, true)
		tt.Frame()
		clickCell0 := func() {
			t.Helper()
			box, ok := tt.Find("Cell 0")
			if !ok {
				t.Fatal("missing Cell 0")
			}
			tt.ClickAt(box.Center())
			tt.Frame()
		}
		clickCell0()
		if !focSeen[0] {
			t.Fatal("grid cell 0 Focused() = false after first click")
		}
		nums.Set([]int{1, 2})
		tt.Frame()
		tt.Key(0, KeyEnter)
		tt.Frame()
		nums.Set([]int{0, 1, 2})
		tt.Frame()
		if focSeen[0] {
			t.Fatal("grid cell 0 Focused() = true after cursor miss and restore")
		}
		clickCell0()
		if !focSeen[0] {
			t.Fatal("grid cell 0 Focused() = false after clicking restored cell")
		}
		if w := tt.OwnedWrites(); len(w) > 0 {
			t.Fatalf("unexpected owned writes in GridView: %v", w)
		}
	})

	t.Run("select-many-with-cursor-watch-reject", func(t *testing.T) {
		set := NewSet("A")
		cur := NewSignal("A")
		focSeen := map[string]bool{}
		sawB := false
		tt := NewTester(func() {
			Watch(cur.Get, func(next, _ string) {
				if next == "B" {
					sawB = true
					cur.Set("A")
				}
			})
			List(items, key, func(v string, r ListRow) {
				reactive.NewEffect(func() { focSeen[v] = r.Focused() })
				Text(v)
			}).RowHeight(30).SelectMany(set).Select(cur).RowLabel(key).Style(style.Size(style.Fill))
		}, 300, 180)
		tt.Frame()
		b, ok := tt.AccessByRole(RoleListItem, "B")
		if !ok {
			t.Fatal("missing row B")
		}
		tt.ClickAt(b.Bounds.Center())
		tt.Frame()
		if !sawB {
			t.Fatal("cursor watcher never observed B")
		}
		if cur.Peek() != "A" || !set.PeekHas("B") || set.PeekHas("A") || set.PeekLen() != 1 {
			t.Fatalf("unexpected final multi-select state: cur=%q set=%v", cur.Peek(), set.PeekKeys())
		}
		if !focSeen["A"] || focSeen["B"] {
			t.Fatalf("Focused() A=%v B=%v, want true/false", focSeen["A"], focSeen["B"])
		}
	})

	t.Run("keep-accent-batch-focus-and-rejected-sel", func(t *testing.T) {
		sel := NewSignal("A")
		selSeen := map[string]bool{}
		focSeen := map[string]bool{}
		sawB := false
		var l *ListElement[string, string]
		tt := NewTester(func() {
			Watch(sel.Get, func(next, _ string) {
				if next == "B" {
					sawB = true
					sel.Set("A")
				}
			})
			l = List(items, key, func(v string, r ListRow) {
				reactive.NewEffect(func() { selSeen[v] = r.Selected() })
				reactive.NewEffect(func() { focSeen[v] = r.Focused() })
				Text(v)
			}).RowHeight(30).Select(sel).KeepAccent().RowLabel(key).Style(style.Size(style.Fill))
		}, 300, 180)
		tt.Frame()
		reactive.Batch(func() {
			sel.Set("B")
			tt.e.setFocus(l.id, true)
		})
		tt.Frame()
		if !sawB {
			t.Fatal("watcher never observed B")
		}
		assertOnly(t, tt, l, sel, selSeen, focSeen, "A", true, true)
	})

	t.Run("keep-accent-select-many-focus-skips-full-scan", func(t *testing.T) {
		set := NewSet(0)
		cur := NewSignal(1)
		focSeen := map[int]bool{}
		var l *ListElement[int, int]
		tt := NewTester(func() {
			l = List(ints(500), self, func(i int, r ListRow) {
				if i == 0 || i == 1 {
					reactive.NewEffect(func() { focSeen[i] = r.Focused() })
				}
				Textf("Row %d", i)
			}).RowHeight(2).SelectMany(set).Select(cur).KeepAccent().Style(style.Size(style.Fill))
		}, 300, 400)
		tt.Frame()
		if len(l.v.rows) < 100 {
			t.Fatalf("mounted %d rows, expected >= 100", len(l.v.rows))
		}
		// Focus enter and leave with KeepAccent alongside a cursor move should only run the cursor effect (+ row 0's Focused effect), not the set effect.
		before := reactive.ReadStats().Effects
		reactive.Batch(func() {
			cur.Set(0)
			tt.e.setFocus(l.id, true)
		})
		tt.Frame()
		afterEnter := reactive.ReadStats().Effects
		if !focSeen[0] || focSeen[1] {
			t.Fatalf("Focused() after enter: 0=%v 1=%v, want true/false", focSeen[0], focSeen[1])
		}
		if delta := afterEnter - before; delta > 2 {
			t.Fatalf("focus enter ran %d effects, want <= 2 (cursor effect + row 0 Focused effect)", delta)
		}
		reactive.Batch(func() {
			cur.Set(1)
			tt.e.setFocus(0, false)
		})
		tt.Frame()
		afterLeave := reactive.ReadStats().Effects
		if focSeen[0] || focSeen[1] {
			t.Fatalf("Focused() after leave: 0=%v 1=%v, want false/false", focSeen[0], focSeen[1])
		}
		if delta := afterLeave - afterEnter; delta > 2 {
			t.Fatalf("focus leave ran %d effects, want <= 2", delta)
		}
	})
}
