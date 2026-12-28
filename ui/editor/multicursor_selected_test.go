package editor

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// The ordered lookup must use the same strict overlap test as selected,
// including empty selections strictly inside a match.
func TestSelectedMany(t *testing.T) {
	rng := rand.New(rand.NewPCG(31, 73))
	for range 2000 {
		sels := make([]sel, 0, 100)
		for i := range 100 {
			a := i*20 + rng.IntN(10)
			b := a + rng.IntN(12)
			if rng.IntN(2) == 0 {
				a, b = b, a
			}
			sels = append(sels, sel{anchor: a, head: b, id: i})
		}
		ed := editor{sels: mergeSels(sels)}
		for range 100 {
			a := rng.IntN(2040) - 20
			b := a + rng.IntN(60)
			if got, want := ed.selectedMany(a, b), ed.selected(a, b); got != want {
				t.Fatalf("selectedMany(%d, %d) = %v, want %v", a, b, got, want)
			}
		}
	}
}

func TestSelectNextMany(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		cmd                  Command
		primary, caret, want Selection
	}{
		{"NextInterior", SelectNext, Selection{0, 3}, Selection{5, 5}, Selection{8, 11}},
		{"NextStart", SelectNext, Selection{0, 3}, Selection{4, 4}, Selection{4, 7}},
		{"NextEnd", SelectNext, Selection{3, 0}, Selection{7, 7}, Selection{4, 7}},
		{"PreviousInterior", SelectPrevious, Selection{8, 11}, Selection{5, 5}, Selection{0, 3}},
		{"PreviousStart", SelectPrevious, Selection{11, 8}, Selection{4, 4}, Selection{4, 7}},
		{"PreviousEnd", SelectPrevious, Selection{8, 11}, Selection{7, 7}, Selection{4, 7}},
		{"NextWrap", SelectNext, Selection{8, 11}, Selection{1, 1}, Selection{4, 7}},
		{"PreviousWrap", SelectPrevious, Selection{0, 3}, Selection{9, 9}, Selection{4, 7}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prefix := strings.Repeat("x ", 40)
			st := &State{Buffer: NewBuffer(prefix + "abc abc abc")}
			tt := newViewTest(st, 600, 400)
			defer tt.Close()
			var sels []Selection
			for i := range 40 {
				sels = append(sels, Selection{i * 2, i*2 + 1})
			}
			shift := func(s Selection) Selection { return Selection{s.Anchor + len(prefix), s.Head + len(prefix)} }
			sels = append(sels, shift(tc.caret), shift(tc.primary))
			st.SetSelections(sels...)
			if !st.Run(tc.cmd) {
				t.Fatal("no match selected")
			}
			if got, want := st.Selection(), shift(tc.want); got != want {
				t.Fatalf("primary = %v, want %v", got, want)
			}
			// Carets on match edges are absorbed, and interior carets stay.
			if tc.caret.Head != tc.want.Start() && tc.caret.Head != tc.want.End() {
				sels = append(sels, shift(tc.want))
			} else {
				sels[len(sels)-2] = shift(tc.want)
			}
			slices.SortFunc(sels, func(a, b Selection) int { return a.Start() - b.Start() })
			if got := st.Selections(); !slices.Equal(got, sels) {
				t.Fatalf("selections = %v, want %v", got, sels)
			}
		})
	}
}

func TestSelectNextManyAlreadySelected(t *testing.T) {
	st := &State{Buffer: NewBuffer(strings.Repeat("abc ", 40))}
	tt := newViewTest(st, 600, 400)
	defer tt.Close()
	var sels []Selection
	for i := range 40 {
		sels = append(sels, Selection{i * 4, i*4 + 3})
	}
	st.SetSelections(sels...)
	for _, cmd := range []Command{SelectNext, SelectPrevious} {
		if st.Run(cmd) || !slices.Equal(st.Selections(), sels) {
			t.Fatal("all matches already selected")
		}
		if st.Selection() != sels[len(sels)-1] {
			t.Fatal("primary changed")
		}
	}
}
