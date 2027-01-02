package editor

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// spliceWrapReference rebuilds the changed range without using wrapRows.
func spliceWrapReference(extra []uint16, at, removed, added int) []uint16 {
	at = min(at, len(extra))
	end := min(at+removed, len(extra))
	return slices.Replace(extra, at, end, slices.Repeat([]uint16{wrapUnknown}, added)...)
}

func checkWrapRows(t *testing.T, w *wrapRows, want []uint16, version uint64) {
	t.Helper()
	if !slices.Equal(w.extra, want) || w.version != version {
		t.Fatal("wrap rows or version differs")
	}
	known, nonzero, sum := 0, 0, 0
	for i, e := range want {
		if got := w.before(i); got != sum {
			t.Fatalf("before(%d) = %d, want %d", i, got, sum)
		}
		if e != wrapUnknown {
			known++
			if e > 0 {
				nonzero++
				sum += int(e)
			}
		}
	}
	if w.known != known || w.nonzero != nonzero || w.before(len(want)) != sum {
		t.Fatal("wrap row counters or total differs")
	}
}

func TestWrapRowsSpliceMatchesReference(t *testing.T) {
	var w wrapRows
	w.reset(3, true)
	w.set(0, 3)
	w.set(1, 1)
	w.set(2, 4)
	w.before(3)
	version := w.version + 1
	w.splice(0, 1, 1)
	if w.stale {
		t.Fatal("same-line splice invalidated a clean tree")
	}
	checkWrapRows(t, &w, []uint16{wrapUnknown, 0, 3}, version)
	version++
	w.splice(3, 0, 1)
	if !w.stale {
		t.Fatal("growing the tree must invalidate it")
	}
	checkWrapRows(t, &w, []uint16{wrapUnknown, 0, 3, wrapUnknown}, version)

	r := rand.New(rand.NewPCG(7, 13))
	for range 256 {
		w.reset(r.IntN(128), true)
		for range 100 {
			if len(w.extra) > 0 && r.IntN(2) == 0 {
				w.set(r.IntN(len(w.extra)), 1+r.IntN(12))
			}
			if r.IntN(2) == 0 {
				w.before(len(w.extra))
			}
			at, removed, added := r.IntN(len(w.extra)+3), r.IntN(6), r.IntN(6)
			want := spliceWrapReference(slices.Clone(w.extra), at, removed, added)
			version := w.version + 1
			w.splice(at, removed, added)
			checkWrapRows(t, &w, want, version)
		}
	}
}

func TestWrapRowsFollowBatch(t *testing.T) {
	for _, mode := range []string{"insert", "delete", "mixed", "tail", "spread"} {
		t.Run(mode, func(t *testing.T) {
			for _, spare := range []bool{false, true} {
				b := NewBuffer("ab\ncd\nef\n" + strings.Repeat("abc\n", 10000))
				var v view
				v.wrap = true
				v.setBuffer(b)
				w := &v.heights.wraps
				if spare {
					w.extra = slices.Grow(w.extra, len(w.extra))
				} else {
					w.extra = slices.Clip(w.extra)
				}
				for i := range b.LineCount() {
					if i%3 != 0 {
						w.set(i, 1+i%8)
					}
				}
				w.before(b.LineCount())
				var edits []Edit
				n := 1000
				if mode == "tail" || mode == "spread" {
					n = 65
				} else {
					// Disjoint byte edits whose old touched line ranges overlap.
					edits = append(edits, Edit{Start: 1, End: 1, Text: "\n"}, Edit{Start: 2, End: 3})
				}
				snapshot := b.Snapshot()
				for i := range n {
					line := 4 + i*3
					if mode == "tail" {
						line = b.LineCount() - n - 1 + i
					} else if mode == "spread" {
						line = 4 + i*100
					}
					at, end, text := snapshot.LineStart(line), snapshot.LineStart(line), "x\n"
					if mode == "delete" || mode == "mixed" && i%3 == 0 {
						end, text = snapshot.LineStart(line+1), ""
					} else if mode == "mixed" && i%3 == 1 {
						text = "x"
					}
					edits = append(edits, Edit{Start: at, End: end, Text: text})
				}
				for step := range 3 {
					version := w.version
					want := slices.Clone(w.extra)
					switch step {
					case 0:
						b.Edit(edits...)
					case 1:
						if !b.Undo() {
							t.Fatal("undo")
						}
					case 2:
						if !b.Redo() {
							t.Fatal("redo")
						}
					}
					batches, _, _, ok := b.changesTo(v.version)
					if !ok || len(batches) != 1 {
						t.Fatal("missing buffer changes")
					}
					cs := batches[0]
					for _, c := range cs {
						want = spliceWrapReference(want, c.newLine, c.oldEndLine-c.oldLine+1, c.newEndLine-c.newLine+1)
					}
					version += uint64(len(cs))
					if step == 0 {
						probe := *w
						probe.extra = slices.Clone(w.extra)
						probe.tree = slices.Clone(w.tree)
						if spare {
							probe.extra = slices.Grow(probe.extra, len(probe.extra))
						} else {
							probe.extra = slices.Clip(probe.extra)
						}
						replayed := probe.spliceMany(cs)
						if replayed == (mode == "tail") {
							t.Fatalf("unexpected batch dispatch, spare=%v", spare)
						}
						if replayed {
							checkWrapRows(t, &probe, want, version)
						}
					}
					if !v.sync(nil) {
						t.Fatal("sync failed")
					}
					checkWrapRows(t, w, want, version)
				}
			}
		})
	}
}
