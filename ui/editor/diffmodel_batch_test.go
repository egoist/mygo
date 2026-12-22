package editor

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/internal/diff"
)

func moveBatchReference(hs []diff.Hunk, cs []change) []diff.Hunk {
	for _, c := range cs {
		end := 1
		if c.keepsEndLine {
			end = 0
		}
		hs = moveHunks(hs, c.newLine, c.newLine+c.oldEndLine-c.oldLine+end, c.newEndLine+end)
	}
	return hs
}

func TestDiffMoveHunkBatch(t *testing.T) {
	r := rand.New(rand.NewPCG(22, 12))
	for round := range 320 {
		var text strings.Builder
		for i := range 450 {
			fmt.Fprintf(&text, "line %d\n", i)
		}
		old := text.String()
		d := diffModel{old: NewBuffer(old), new: NewBuffer(old), eol: round%2 == 0}
		makeEdits := func(b *Buffer) []Edit {
			var edits []Edit
			for i := 0; i < b.LineCount()-4; {
				start := b.Offset(Pos{Line: i, Col: r.IntN(3)})
				end := start + r.IntN(3)
				if r.IntN(4) == 0 {
					end = b.Offset(Pos{Line: i + 1}) + r.IntN(2)
				}
				replace := []string{"", "x", "Y\n", "\n\n", "z\nq\n"}[r.IntN(5)]
				edits = append(edits, Edit{Start: start, End: end, Text: replace})
				i += 2 + r.IntN(3)
			}
			return edits
		}
		d.new.Edit(makeEdits(d.new)...)
		d.update()
		if round%2 == 0 {
			swapSides(d.hunks)
		}
		b := d.new
		if round%2 == 0 {
			b = d.old
		}
		_, ver := b.snapshot()
		b.Edit(makeEdits(b)...)
		if round%3 == 0 {
			b.Undo()
		}
		if round%7 == 0 {
			b.Redo()
		}
		batches, _, ok := b.changesSince(ver)
		if !ok || len(batches) == 0 || len(d.hunks) <= 64 {
			t.Fatalf("fixture lacks batches: round %d, hunks %d", round, len(d.hunks))
		}
		want := slices.Clone(d.hunks)
		got := slices.Clone(d.hunks)
		for _, cs := range batches {
			if len(cs) <= 64 || !canSweepHunks(got, cs) {
				t.Fatalf("fixture missed sweep %d", round)
			}
			want = moveBatchReference(want, cs)
			got = sweepHunks(got, cs)
			if !slices.Equal(got, want) {
				for i := 0; i < min(len(got), len(want)); i++ {
					if got[i] != want[i] {
						t.Fatalf("round %d index %d got %v want %v", round, i, got[i], want[i])
					}
				}
				t.Fatalf("round %d got %d want %d", round, len(got), len(want))
			}
		}
	}
}

func TestDiffMoveHunkBatchSharedLines(t *testing.T) {
	var src strings.Builder
	for i := range 400 {
		fmt.Fprintf(&src, "line %03d %s\n", i, strings.Repeat("x", 14))
	}
	old := src.String()
	d := diffModel{}
	d.set(NewBuffer(old), NewBuffer(old), false, false)
	var first []Edit
	for i := 1; i < 399; i += 4 {
		pos := d.new.Offset(Pos{Line: i, Col: 0})
		first = append(first, Edit{Start: pos, End: pos, Text: "seen "})
	}
	d.new.Edit(first...)
	d.update()
	want := slices.Clone(d.hunks)
	for _, b := range []*Buffer{d.new, d.old} {
		if b == d.old {
			swapSides(want)
		}
		_, ver := b.snapshot()
		var edits []Edit
		for i := 2; i < 398; i += 4 {
			p := b.Offset(Pos{Line: i, Col: 3})
			edits = append(edits, Edit{Start: p, End: p + 1, Text: "I\n"}, Edit{Start: p + 3, End: p + 5, Text: "II"}, Edit{Start: p + 7, End: p + 8})
		}
		b.Edit(edits...)
		cs, _, ok := b.changesSince(ver)
		if !ok || len(cs) != 1 || len(cs[0]) < 64 || !canSweepHunks(want, cs[0]) {
			t.Fatal("fixture missed the sweep")
		}
		got := sweepHunks(want, cs[0])
		want = moveBatchReference(want, cs[0])
		if !slices.Equal(got, want) {
			t.Fatal("shared lines mapped differently")
		}
		if b == d.old {
			swapSides(want)
		}
	}
}

// A large batch can make thousands of hunks even if there was only one
// before it. Show those hunks until the background comparison is ready.
func TestDiffCarryBatchWhileComparing(t *testing.T) {
	jobs := holdDiffs(t)
	old := linesChanging(diffSyncLines, -1, "")
	nw := linesChanging(diffSyncLines, 1, "changed")
	d := &DiffState{Old: NewBuffer(old), New: NewBuffer(nw)}
	tt := newTester(func() { DiffView(d).Style(fillStyle) }, 800, 600)
	if len(*jobs) != 1 {
		t.Fatalf("initial comparison jobs: %d", len(*jobs))
	}
	(*jobs)[0]()
	tt.Frame()
	before := slices.Clone(d.model.hunks)
	if len(before) != 1 {
		t.Fatalf("initial hunks: %v", before)
	}
	d.Old.Edit(Edit{Start: 1, End: 1, Text: "X"})
	tt.Frame()
	if len(*jobs) != 2 || !d.Comparing() {
		t.Fatal("background comparison not in progress")
	}
	before = slices.Clone(d.model.hunks)
	_, ver := d.New.snapshot()
	var edits []Edit
	for i := range 100 {
		at := d.New.Offset(Pos{Line: 4*i + 4, Col: 1})
		edits = append(edits, Edit{Start: at, End: at, Text: "X\n"})
	}
	d.New.Edit(edits...)
	cs, _, ok := d.New.changesSince(ver)
	if !ok || len(cs) != 1 || len(cs[0]) <= 64 || !canSweepHunks(before, cs[0]) {
		t.Fatal("fixture missed the batch path")
	}
	want := moveBatchReference(before, cs[0])
	tt.Frame()
	_ = d.Hunks()
	if !d.Comparing() || !slices.Equal(d.model.hunks, want) {
		t.Fatal("carried hunks differ while the comparison is running")
	}
	(*jobs)[1]()
	tt.Frame()
	if got := d.Hunks(); d.Comparing() || !slices.Equal(got, syncHunks(d.Old.String(), d.New.String(), false)) {
		t.Fatal("final hunks differ from a fresh comparison")
	}
}

func TestDiffSweepHunksOrder(t *testing.T) {
	h := diff.Hunk{A0: 4, A1: 6, B0: 4, B1: 6}
	if canSweepHunks([]diff.Hunk{h, {A0: 5, A1: 7, B0: 5, B1: 7}}, nil) {
		t.Fatal("overlapping hunks cannot be swept")
	}
	if canSweepHunks([]diff.Hunk{h}, []change{{newLine: 10}, {newLine: 5}}) {
		t.Fatal("unordered edits cannot be swept")
	}
}

func TestDiffCarryTouchBoundary65(t *testing.T) {
	hs := []diff.Hunk{{A0: 2, A1: 4, B0: 2, B1: 2}, {A0: 9, A1: 10, B0: 7, B1: 8}}
	cs := []change{
		{oldLine: 2, oldEndLine: 2, newLine: 2, newEndLine: 3, keepsEndLine: true},
		{oldLine: 3, oldEndLine: 4, newLine: 3, newEndLine: 4, keepsEndLine: true},
	}
	for i := 20; i < 83; i++ {
		cs = append(cs, change{oldLine: i, oldEndLine: i, newLine: i, newEndLine: i, keepsEndLine: true})
	}
	if len(cs) != 65 || !canSweepHunks(hs, cs) {
		t.Fatal("fixture missed sweep")
	}
	want := []diff.Hunk{{A0: 2, A1: 5, B0: 2, B1: 4}, {A0: 9, A1: 10, B0: 8, B1: 9}}
	if got := sweepHunks(hs, cs); !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
