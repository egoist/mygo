package editor

import (
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestUniqueLineTextReference(t *testing.T) {
	r := rand.New(rand.NewPCG(88, 99))
	alphabet := []string{"", "a", "A", "a\r", "\x00", "中", "\xff", "aaa", "é", "😀"}
	for trial := range 10000 {
		lines := make([]string, r.IntN(120))
		for i := range lines {
			lines[i] = alphabet[r.IntN(len(alphabet))]
		}
		input := strings.Join(lines, "\n")
		seen := map[string]bool{}
		want := strings.Join(slices.DeleteFunc(lines, func(line string) bool {
			if seen[line] {
				return true
			}
			seen[line] = true
			return false
		}), "\n")
		if got := uniqueLineText(input); got != want {
			t.Fatalf("case %d: got %q want %q", trial, got, want)
		}
	}
}

func TestUniqueLineTextCommands(t *testing.T) {
	for _, v := range []struct{ before, after string }{
		{"[A\na\nA\n中\n中\n\n\n]", "[A\na\n中\n]\n"},
		{"[a\nb\na]\nseparator\n[c\nd\nc]", "[a\nb]\nseparator\n[c\nd]"},
	} {
		ct := newEditorTest(t, "", v.before)
		ct.run(UniqueLines)
		ct.want(v.after)
		ct.run(Undo)
		ct.want(v.before)
		ct.run(Redo)
		ct.want(v.after)
	}
}

func TestUniqueLineRuns(t *testing.T) {
	for _, line := range []string{"", "a", "ab", "a\r", "中😀", strings.Repeat("a", 4096), "\xff"} {
		for n := range 140 {
			for _, suffix := range []string{"", "x", "x\n" + line, "\n", "x\n" + line + "\n" + line} {
				input := strings.Repeat(line+"\n", n) + suffix
				seen := map[string]bool{}
				lines := strings.Split(input, "\n")
				want := strings.Join(slices.DeleteFunc(lines, func(line string) bool {
					if seen[line] {
						return true
					}
					seen[line] = true
					return false
				}), "\n")
				if got := uniqueLineText(input); got != want {
					t.Fatalf("n=%d line=%q suffix=%q", n, line, suffix)
				}
			}
		}
	}
}

func TestUniqueLineManyDisjointDrops(t *testing.T) {
	var input, want strings.Builder
	input.WriteString("repeat")
	want.WriteString("repeat")
	for i := range 5000 {
		line := "\n" + strconv.Itoa(i)
		input.WriteString(line + "\nrepeat")
		want.WriteString(line)
	}
	if got := uniqueLineText(input.String()); got != want.String() {
		t.Fatal("fragmented removal differs")
	}
}

func TestUniqueLinePeriods(t *testing.T) {
	for _, k := range []int{2, 3, 7, 10, 31, 32, 33, 100} {
		var p strings.Builder
		for i := range k {
			p.WriteString(strconv.Itoa(i) + "\n")
		}
		for _, n := range []int{1, 2, 3, 4, 5, 7, 15, 16, 17, 127, 128, 129, 1000} {
			for _, tail := range []string{"", "0", "0\n0\nnew\n", "new\n" + p.String(), "\xff\n"} {
				input := strings.Repeat(p.String(), n) + tail
				seen := map[string]bool{}
				lines := strings.Split(input, "\n")
				want := strings.Join(slices.DeleteFunc(lines, func(line string) bool {
					if seen[line] {
						return true
					}
					seen[line] = true
					return false
				}), "\n")
				if got := uniqueLineText(input); got != want {
					t.Fatalf("period %d repeats %d", k, n)
				}
			}
		}
	}
}

func TestUniqueLineNoopSelection(t *testing.T) {
	ct := newEditorTest(t, "", "a[lpha\nbet]a\ngamma\n")
	ct.run(UniqueLines)
	ct.want("[alpha\nbeta]\ngamma\n")
}

func TestUniqueLineMixedSelection(t *testing.T) {
	ct := newEditorTest(t, "", "a[lpha\nalph]a\nbeta\nend\ng[amma\ndelt]a\n")
	ct.run(UniqueLines)
	ct.want("[alpha]\nbeta\nend\n[gamma\ndelta]\n")
	ct.run(Undo)
	ct.want("a[lpha\nalph]a\nbeta\nend\ng[amma\ndelt]a\n")
	ct.run(Redo)
	ct.want("[alpha]\nbeta\nend\n[gamma\ndelta]\n")
}

func TestUniqueLineMixedCardinality(t *testing.T) {
	r := rand.New(rand.NewPCG(271, 828))
	for trial := range 10000 {
		n, k := r.IntN(300), 1+r.IntN(300)
		lines := make([]string, n)
		for i := range lines {
			if i > 0 && r.IntN(4) == 0 {
				lines[i] = lines[i-1]
				continue
			}
			lines[i] = strconv.Itoa(r.IntN(k)) + []string{"", "中", "\xff", "\r", "😀", "\x00"}[r.IntN(6)]
		}
		input := strings.Join(lines, "\n")
		seen := map[string]bool{}
		want := strings.Join(slices.DeleteFunc(lines, func(line string) bool {
			if seen[line] {
				return true
			}
			seen[line] = true
			return false
		}), "\n")
		if got := uniqueLineText(input); got != want {
			t.Fatalf("case %d: got %q want %q", trial, got, want)
		}
	}
}

func TestUniqueLineChunkBoundaries(t *testing.T) {
	// The first eight ranges fit in local storage; the following blocks
	// hold 256 ranges. A trailing distinct line must survive each spill.
	for _, n := range []int{7, 8, 9, 263, 264, 265, 519, 520, 521} {
		for _, sep := range []string{"\n", "\r\n"} {
			for _, tail := range []string{"", sep} {
				var input, want strings.Builder
				input.WriteString("row0")
				want.WriteString("row0")
				for i := 1; i <= n; i++ {
					line, prev := "row"+strconv.Itoa(i), "row"+strconv.Itoa(i-1)
					input.WriteString(sep + line + sep + prev)
					want.WriteString(sep + line)
				}
				input.WriteString(sep + "unique sentinel" + tail)
				want.WriteString(sep + "unique sentinel" + tail)
				// For CRLF with final LF, all records are terminated except the final
				// empty record; for no final LF, the sentinel remains distinct.
				if got := uniqueLineText(input.String()); got != want.String() {
					t.Fatalf("n=%d sep=%q tail=%q", n, sep, tail)
				}
			}
		}
	}
}
