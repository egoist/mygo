package editor

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/internal/diff"
)

func updateHunksReference(hs []diff.Hunk, touched []bool, cs []change) {
	for _, c := range cs {
		lo, hi := c.newLine, c.newLine+c.oldEndLine-c.oldLine
		delta := c.newEndLine - c.newLine - (hi - lo)
		for i := range hs {
			h := &hs[i]
			switch {
			case h.B1 < lo && h.B0 < lo:
			case h.B0 > hi+1:
				h.B0 += delta
				h.B1 += delta
			default:
				touched[i] = true
				h.B0 = min(h.B0, lo)
				h.B1 = max(h.B1+delta, h.B0)
			}
		}
	}
}

func TestDiffUpdateSweepRandom(t *testing.T) {
	r := rand.New(rand.NewPCG(2026, 1223))
	for round := range 12000 {
		var hs []diff.Hunk
		for pos := 0; pos < 1000; {
			pos += r.IntN(6)
			end := pos + r.IntN(15)
			hs = append(hs, diff.Hunk{A0: pos, A1: end, B0: pos, B1: end})
			// Include overlapping touched hunks and empty ranges.
			pos += 1 + r.IntN(10)
		}
		var cs []change
		shift := 0
		for old := 0; old < 1000; {
			end := old + r.IntN(10)
			n := old + shift
			ne := n + r.IntN(10)
			cs = append(cs, change{oldLine: old, oldEndLine: end, newLine: n, newEndLine: ne})
			shift += ne - n - (end - old)
			old = end + r.IntN(4)
		}
		if !canSweepUpdateHunks(hs, cs) {
			t.Fatalf("valid ordered batch rejected: %d", round)
		}
		if len(cs) <= 64 || len(hs) <= 16 {
			t.Fatal("fixture too small")
		}
		a, b := slices.Clone(hs), slices.Clone(hs)
		ta, tb := make([]bool, len(a)), make([]bool, len(b))
		// Preserve existing touch bits across version boundaries.
		for i := range ta {
			ta[i] = r.IntN(6) == 0
			tb[i] = ta[i]
		}
		updateHunksReference(a, ta, cs)
		sweepUpdateHunks(b, tb, cs)
		if !slices.Equal(a, b) || !slices.Equal(ta, tb) {
			for i := range a {
				if a[i] != b[i] || ta[i] != tb[i] {
					t.Fatalf("round %d hunk %d original %v want %v/%v got %v/%v", round, i, hs[i], a[i], ta[i], b[i], tb[i])
				}
			}
		}
	}
}

func TestDiffUpdateSweepBoundary(t *testing.T) {
	hs := []diff.Hunk{
		{B0: 1, B1: 1}, {B0: 3, B1: 4}, {B0: 6, B1: 6}, {B0: 7, B1: 8},
		{B0: 8, B1: 9}, {B0: 9, B1: 10},
	}
	cs := []change{
		{oldLine: 3, oldEndLine: 5, newLine: 3, newEndLine: 3},
		{oldLine: 5, oldEndLine: 5, newLine: 3, newEndLine: 4},
		{oldLine: 5, oldEndLine: 5, newLine: 4, newEndLine: 4},
		{oldLine: 6, oldEndLine: 6, newLine: 5, newEndLine: 5},
	}
	if !canSweepUpdateHunks(hs, cs) {
		t.Fatal("ordered batch rejected")
	}
	want := []diff.Hunk{
		{B0: 1, B1: 1}, {B0: 3, B1: 4}, {B0: 3, B1: 5}, {B0: 5, B1: 7},
		{B0: 7, B1: 8}, {B0: 8, B1: 9},
	}
	touched := make([]bool, len(hs))
	sweepUpdateHunks(hs, touched, cs)
	wantTouched := []bool{false, true, true, true, false, false}
	if !slices.Equal(hs, want) || !slices.Equal(touched, wantTouched) {
		t.Fatalf("boundary: %v/%v, want %v/%v", hs, touched, want, wantTouched)
	}
	cs[1].newLine++
	if canSweepUpdateHunks(hs, cs) {
		t.Fatal("inconsistent shift accepted")
	}
}

func TestDiffUpdateSweepOrder(t *testing.T) {
	hs, cs := makeUpdateFixture(128, true)
	if !canSweepUpdateHunks(hs, cs) {
		t.Fatal("ordered batch rejected")
	}
	hs[0], hs[1] = hs[1], hs[0]
	if canSweepUpdateHunks(hs, cs) {
		t.Fatal("unordered hunk starts accepted")
	}
	hs[0], hs[1] = hs[1], hs[0]
	cs[0], cs[1] = cs[1], cs[0]
	if canSweepUpdateHunks(hs, cs) {
		t.Fatal("unordered changes accepted")
	}
}

func makeUpdateFixture(n int, shifting bool) ([]diff.Hunk, []change) {
	hs := make([]diff.Hunk, n)
	cs := make([]change, n)
	shift := 0
	for i := range n {
		p := i*4 + 1
		hs[i] = diff.Hunk{A0: p, A1: p + 1, B0: p, B1: p + 1}
		lo := p + 1
		oldLines, newLines := 0, 0
		if shifting {
			switch i % 3 {
			case 0:
				oldLines = 1
			case 2:
				newLines = 1
			}
		}
		cs[i] = change{oldLine: lo, oldEndLine: lo + oldLines, newLine: lo + shift, newEndLine: lo + shift + newLines}
		shift += newLines - oldLines
	}
	return hs, cs
}

func BenchmarkDiffUpdateMapping(b *testing.B) {
	for _, n := range []int{1, 16, 64, 128, 1000, 4000, 10000} {
		for _, shift := range []bool{false, true} {
			hs, cs := makeUpdateFixture(n, shift)
			for _, fast := range []bool{false, true} {
				b.Run(fmt.Sprintf("%d/shift=%t/sweep=%t", n, shift, fast), func(b *testing.B) {
					h := make([]diff.Hunk, len(hs))
					touched := make([]bool, len(h))
					b.ReportAllocs()
					for b.Loop() {
						copy(h, hs)
						clear(touched)
						if fast && len(cs) > 64 && len(h) > 16 && canSweepUpdateHunks(h, cs) {
							sweepUpdateHunks(h, touched, cs)
						} else {
							updateHunksReference(h, touched, cs)
						}
					}
				})
			}
		}
	}
}

func TestDiffUpdateRealBatches(t *testing.T) {
	r := rand.New(rand.NewPCG(31, 25))
	for round := range 240 {
		var src strings.Builder
		for i := range 480 {
			fmt.Fprintf(&src, "line %03d unique %s\n", i, strings.Repeat("x", 15))
		}
		d := diffModel{old: NewBuffer(src.String()), new: NewBuffer(src.String()), eol: round%2 == 0}
		var initial []Edit
		for i := 1; i < 479; i += 4 {
			p := d.new.Offset(Pos{Line: i, Col: 2})
			initial = append(initial, Edit{Start: p, End: p + 1, Text: "y"})
		}
		d.new.Edit(initial...)
		d.update()
		ref := d
		ref.hunks = slices.Clone(d.hunks)
		for stage := range 3 {
			var edits []Edit
			for i := 2; i < d.new.LineCount()-2; i += 4 {
				p := d.new.Offset(Pos{Line: i, Col: 2})
				q := p + 1
				text := "Q"
				if round%3 != 0 {
					switch r.IntN(4) {
					case 0:
						text = "\nI\n"
					case 1:
						q = d.new.Offset(Pos{Line: i + 1, Col: 1})
						text = "Z"
					case 2:
						text = "\n"
					}
				}
				edits = append(edits, Edit{Start: p, End: q, Text: text})
				if round%9 == 0 && q == p+1 {
					edits = append(edits, Edit{Start: p + 2, End: p + 3, Text: "K\n"})
				}
			}
			d.new.Edit(edits...)
			if stage == 1 {
				d.new.Undo()
			}
			if stage == 2 && round%2 == 0 {
				d.new.Undo()
				d.new.Redo()
			}
			if stage == 0 {
				cs, _, ok := d.new.changesSince(d.newVer)
				if !ok || len(cs) != 1 || len(cs[0]) <= 64 || !canSweepUpdateHunks(d.hunks, cs[0]) {
					t.Fatal("actual edit fixture missed sweep")
				}
			}
			x, y := d.update(), ref.updateReference(t)
			if x != y || d.version != ref.version || d.newVer != ref.newVer || !slices.Equal(d.hunks, ref.hunks) {
				t.Fatalf("round %d stage %d: update results differ: %v/%v (%d/%d hunks)", round, stage, x, y, len(d.hunks), len(ref.hunks))
			}
		}
	}
}

// updateReference compares only the incremental path exercised by the
// fixtures. Use the per-edit mapping and the same final comparison as
// update, rather than duplicating its unrelated background job paths.
func (d *diffModel) updateReference(t *testing.T) bool {
	t.Helper()
	oldText, oldVer := d.old.snapshot()
	newText, newVer := d.new.snapshot()
	if d.old == d.new || d.job != nil || oldVer != d.oldVer || newText.Len() == 0 || d.newText.Len() == 0 {
		t.Fatal("fixture is not an incremental update")
	}
	if newVer == d.newVer {
		return false
	}
	changes, ver, ok := d.new.changesSince(d.newVer)
	if !ok || ver != newVer {
		t.Fatal("fixture lost its edit log")
	}
	prev, prevVer := d.hunks, d.newVer
	d.hunks = slices.Clone(d.hunks)
	touched := make([]bool, len(d.hunks))
	from, to := -1, -1
	for _, cs := range changes {
		for _, c := range cs {
			lo, hi := c.newLine, c.newLine+c.oldEndLine-c.oldLine
			delta := c.newEndLine - c.newLine - (hi - lo)
			if from < 0 {
				from, to = lo, c.newEndLine
				continue
			}
			if from > hi {
				from += delta
			}
			if to > hi {
				to += delta
			} else if to >= lo {
				to = max(to+delta, c.newEndLine)
			}
			from, to = min(from, lo), max(to, c.newEndLine)
		}
		updateHunksReference(d.hunks, touched, cs)
	}
	d.newText, d.newVer = newText, newVer
	if from < 0 {
		return false
	}
	if !d.redo(from, to, touched) {
		d.hunks, d.newVer = prev, prevVer
		d.full(oldText, newText, oldVer, newVer)
	}
	return true
}
