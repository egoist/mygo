package editor

import (
	"fmt"
	"image/png"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// sectionText makes a text of functions, and their sections.
func sectionText(names []string, body func(name string) []string) (string, []DiffSection) {
	lines := []string{"package p", ""}
	var sections []DiffSection
	for _, name := range names {
		start := len(lines)
		lines = append(lines, "func "+name+"() {")
		lines = append(lines, body(name)...)
		lines = append(lines, "}")
		sections = append(sections, DiffSection{Name: name, Start: start, End: len(lines) - 1})
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n"), sections
}

func plainBody(n int) func(string) []string {
	return func(name string) []string {
		var out []string
		for i := range n {
			out = append(out, fmt.Sprintf("\t%s(%d)", name, i))
		}
		return out
	}
}

// shownLinesOf are the lines of a side that are not hidden.
func shownLinesOf(d *DiffState, side int) []int {
	h := &d.eds[side].view.heights
	var out []int
	for i := range h.n {
		if !h.isHidden(i) {
			out = append(out, i)
		}
	}
	return out
}

func sectionBars(d *DiffState, side int) (names []string, tops []float64) {
	h := &d.eds[side].view.heights
	if h.n == 0 {
		return
	}
	d.eds[side].eachBlock(0, h.n-1, func(b *block, top float64) {
		if b.kind == blockSection {
			names, tops = append(names, d.regions[b.hunk].name), append(tops, top)
		}
	})
	return
}

// Folded, each function with changes is one bar with its counts, functions
// added next to each other included; a click shows its lines, and the changes
// outside any function stay, here the first line and the one after it.
func TestDiffSectionsFoldFunctions(t *testing.T) {
	old, oldSections := sectionText([]string{"alpha", "beta", "gamma", "omega"}, plainBody(12))
	new, newSections := sectionText([]string{"alpha", "beta", "one", "two", "omega"}, func(name string) []string {
		out := plainBody(12)(name)
		if name == "alpha" || name == "omega" {
			out[5] = "\tchanged()"
		}
		return out
	})
	new = strings.Replace(new, "package p", "package q", 1)
	for _, layout := range []DiffLayout{DiffUnified, DiffSplit} {
		d := &DiffState{Old: NewBuffer(old), New: NewBuffer(new), Layout: layout}
		d.SetSections(oldSections, newSections)
		d.FoldSections(true)
		tt := newTester(func() { DiffView(d).Style(fillStyle) }, 900, 700)
		tt.Frame()
		tt.Frame()
		names, _ := sectionBars(d, 1)
		if names[0] != "alpha" || names[len(names)-1] != "omega" || slices.Contains(names, "beta") || len(names) < 3 {
			t.Fatalf("bars: %q", names)
		}
		if got := shownLinesOf(d, 1); !slices.Equal(got, []int{0, 1}) {
			t.Fatalf("layout %v: lines shown while folded: %v", layout, got)
		}
		if dir := os.Getenv("MYGO_SHOTS"); dir != "" {
			saveSectionShot(t, tt.Tester, fmt.Sprintf("%s/sections-%v-folded.png", dir, layout))
		}
		if err := tt.Click("alpha"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Frame()
		shown := shownLinesOf(d, 1)
		if !slices.Contains(shown, newSections[0].Start+6) || slices.Contains(shown, newSections[4].Start+6) {
			t.Fatalf("layout %v: lines shown after unfolding alpha: %v", layout, shown)
		}
		if dir := os.Getenv("MYGO_SHOTS"); dir != "" {
			saveSectionShot(t, tt.Tester, fmt.Sprintf("%s/sections-%v-open.png", dir, layout))
		}
		// Going to a change unfolds what it is in.
		d.GoToHunk(len(d.Hunks()) - 1)
		tt.Frame()
		tt.Frame()
		if !slices.Contains(shownLinesOf(d, 1), newSections[4].Start+6) {
			t.Fatal("the change gone to is still folded")
		}
		tt.Close()
	}
}

// Whatever changed and whatever is folded, both sides stay level, a folded
// function shows none of its lines, an open one all its changes, and the bars
// have the diff's counts.
func TestDiffSectionsKeepTheSidesLevel(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	all := []string{"a", "b", "c", "d", "e", "f"}
	pick := func() []string {
		var out []string
		for _, name := range all {
			if r.IntN(4) > 0 {
				out = append(out, name)
			}
		}
		return out
	}
	for round := range 120 {
		old, oldSections := sectionText(pick(), plainBody(8))
		new, newSections := sectionText(pick(), func(name string) []string {
			out := plainBody(8)(name)
			switch r.IntN(4) {
			case 0:
				out = slices.Insert(out, r.IntN(9), "\tadded()", "\tmore()")
			case 1:
				at := r.IntN(7)
				out = slices.Delete(out, at, at+2)
			case 2:
				out[r.IntN(8)] = "\tchanged()"
			}
			return out
		})
		switch round % 20 {
		case 5:
			old, oldSections = "", nil
		case 9:
			new, newSections = "", nil
		}
		d := &DiffState{Old: NewBuffer(old), New: NewBuffer(new), Layout: DiffSplit, Wrap: round%3 == 0, ContextLines: round%4 - 1}
		d.SetSections(oldSections, newSections)
		d.FoldSections(round%2 == 0)
		tt := newTester(func() { DiffView(d).Style(fillStyle) }, 700, 600)
		for step := range 5 {
			tt.Frame()
			tt.Frame()
			where := fmt.Sprintf("round %d step %d\n--- old\n%s\n--- new\n%s", round, step, old, new)
			if a, b := d.eds[0].view.heights.total(), d.eds[1].view.heights.total(); d.Layout == DiffSplit && !d.Connectors && math.Abs(a-b) > 0.01 {
				t.Fatalf("%s\nheights %v and %v", where, a, b)
			}
			if d.Layout == DiffSplit && !d.Connectors {
				namesA, topsA := sectionBars(d, 0)
				namesB, topsB := sectionBars(d, 1)
				if !slices.Equal(namesA, namesB) || !slices.Equal(topsA, topsB) || len(namesA) != len(d.regions) {
					t.Logf("A %+v\nB %+v\nregions %+v\ngaps %+v", d.sides[0].blks, d.sides[1].blks, d.regions, d.gapList)
					t.Fatalf("%s\nbars %v %v and %v %v, %d regions", where, namesA, topsA, namesB, topsB, len(d.regions))
				}
			}
			shown := shownLinesOf(d, 1)
			added := 0
			for k, p := range d.parts {
				if k > 0 && p.B0 < d.parts[k-1].B1 {
					t.Fatalf("%s\nparts overlap: %+v", where, d.parts)
				}
				added += p.B1 - p.B0
				folded := p.region >= 0 && d.regions[p.region].folded
				for line := p.B0; line < min(p.B1, d.shownLines(d.eds[1].view.text, false)); line++ {
					if slices.Contains(shown, line) == folded {
						t.Fatalf("%s\nline %d shown %v, folded %v", where, line, !folded, folded)
					}
				}
			}
			if want, _ := d.model.stats(); added != want {
				t.Fatalf("%s\n%d lines in parts, the diff adds %d", where, added, want)
			}
			switch {
			case step == 2:
				d.Layout = DiffUnified
				d.Refresh()
			case step == 3:
				d.Layout, d.Connectors = DiffSplit, true
				d.Refresh()
			case len(d.regions) > 0:
				d.toggleSection(d.regions[r.IntN(len(d.regions))].key)
			}
		}
		tt.Close()
	}
}

// Without sections, and once they are taken away, a diff is as it was.
func TestDiffSectionsNone(t *testing.T) {
	old, sections := sectionText([]string{"a", "b"}, plainBody(20))
	new := strings.Replace(old, "a(7)", "a(x)", 1)
	d := &DiffState{Old: NewBuffer(old), New: NewBuffer(new)}
	tt := newTester(func() { DiffView(d).Style(fillStyle) }, 700, 600)
	defer tt.Close()
	tt.Frame()
	tt.Frame()
	before, total := shownLinesOf(d, 1), d.eds[1].view.heights.total()
	d.SetSections(sections, sections)
	d.FoldSections(true)
	tt.Frame()
	tt.Frame()
	if len(shownLinesOf(d, 1)) != 0 {
		t.Fatal("the function did not fold")
	}
	d.SetSections(nil, nil)
	tt.Frame()
	tt.Frame()
	if !slices.Equal(shownLinesOf(d, 1), before) || d.eds[1].view.heights.total() != total {
		t.Fatal("the diff did not come back")
	}
}

func saveSectionShot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	f, err := os.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

// Deleted lines before a folded function are read, and so drawn, though every
// line under them is hidden.
func TestDiffSectionsShowDeletionsAmongHiddenLines(t *testing.T) {
	old := "one\ntwo\nthree\nfunc a() {\n\ta(1)\n}\n"
	new := "func a() {\n\ta(2)\n}\n"
	d := &DiffState{Old: NewBuffer(old), New: NewBuffer(new), Layout: DiffUnified}
	d.SetSections([]DiffSection{{"a", 3, 5}}, []DiffSection{{"a", 0, 2}})
	d.FoldSections(true)
	tt := newTester(func() { DiffView(d).Style(fillStyle) }, 600, 400)
	defer tt.Close()
	tt.Frame()
	tt.Frame()
	if shown := shownLinesOf(d, 1); len(shown) != 0 {
		t.Fatalf("lines shown: %v", shown)
	}
	if ed := &d.eds[1]; len(ed.rows) == 0 || ed.shownTo < 0 {
		t.Fatal("the deleted lines have no row")
	}
	for _, s := range []string{"a"} {
		if _, ok := tt.Find(s); !ok {
			t.Fatalf("no bar %q", s)
		}
	}
	lh := d.eds[1].view.lineHeight
	img := tt.Image()
	if a, b := img.RGBAAt(500, int(lh/2)), img.RGBAAt(500, 350); a == b {
		t.Fatal("the deleted lines are not drawn")
	}
}
