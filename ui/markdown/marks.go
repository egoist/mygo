package markdown

import (
	"slices"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Mark is a run of a view's source that shows on a ground of its own, as
// a find field marks its matches (Options.Marks).
type Mark struct {
	// Start and End are the run's byte offsets in the source, as
	// parser.Inline has them.
	Start, End int
	// Background is the ground under the run's text, and Text, unless
	// zero, the color of the text, as a find's current match is marked
	// more strongly.
	Background, Text Color
}

// marked returns spans, whose sources srcs says, with the marks on them:
// a span a mark covers in part is cut where the mark starts and ends, and
// one whose text is not its source byte for byte (an entity, an escape,
// an object) is marked whole.
func marked(spans []ui.Span, srcs []runMark, marks []Mark) []ui.Span {
	if len(marks) == 0 || len(srcs) != len(spans) {
		return spans
	}
	var out []ui.Span
	for k, sp := range spans {
		m := srcs[k]
		var on []Mark
		for _, mk := range marks {
			if mk.Start >= m.end {
				break // sorted by Start
			}
			if mk.End > m.src && mk.End > mk.Start {
				on = append(on, mk)
			}
		}
		if len(on) == 0 {
			if out != nil {
				out = append(out, sp)
			}
			continue
		}
		if out == nil {
			out = append(make([]ui.Span, 0, len(spans)+2*len(on)), spans[:k]...)
		}
		if !m.exact || len(sp.Text) != m.end-m.src {
			out = append(out, markSpan(sp, on[len(on)-1]))
			continue
		}
		// Cut at each mark's ends within the span, at whole runes; where
		// marks overlap, the later one shows.
		cuts := []int{0, len(sp.Text)}
		for _, mk := range on {
			cuts = append(cuts, runeStart(sp.Text, mk.Start-m.src), runeStart(sp.Text, mk.End-m.src))
		}
		slices.Sort(cuts)
		cuts = slices.Compact(cuts)
		for c := 0; c+1 < len(cuts); c++ {
			a, b := cuts[c], cuts[c+1]
			piece := ui.Span{Text: sp.Text[a:b], Style: sp.Style}
			var with *Mark
			for j := range on {
				if on[j].Start-m.src <= a && on[j].End-m.src >= b {
					with = &on[j]
				}
			}
			if with != nil {
				piece = markSpan(piece, *with)
			}
			out = append(out, piece)
		}
	}
	if out == nil {
		return spans
	}
	return out
}

// runeStart returns off within s, kept in it, moved back to the start of
// the rune it falls in.
func runeStart(s string, off int) int {
	off = min(max(off, 0), len(s))
	for off > 0 && off < len(s) && !utf8.RuneStart(s[off]) {
		off--
	}
	return off
}

// markSpan returns sp with mk's look.
func markSpan(sp ui.Span, mk Mark) ui.Span {
	s := style.Of(sp.Style, style.Background(mk.Background))
	if mk.Text != (Color{}) {
		s = style.Of(s, style.TextColor(mk.Text))
	}
	sp.Style = s
	return sp
}

// followMarks makes the memo of what Options.Marks gives, sorted by
// Start, which the view's texts follow.
func (st *viewState) followMarks() {
	if st.o.Marks == nil {
		return
	}
	st.marks = ui.NewMemoFunc(func() []Mark {
		m := slices.Clone(st.o.Marks())
		slices.SortStableFunc(m, func(a, b Mark) int { return a.Start - b.Start })
		return m
	}, slices.Equal)
}

// spansOf makes the element of a run of the view's text: its spans,
// marked as Options.Marks says when it is set, with srcs the spans'
// sources.
func (st *viewState) spansOf(spans *ui.Signal[[]ui.Span], srcs *[]runMark) ui.Element {
	if st.marks == nil {
		return ui.Spans(spans)
	}
	return ui.Spans(func() []ui.Span { return marked(spans.Get(), *srcs, st.marks.Get()) })
}

// codeSources returns the sources of the spans of lines first to last of
// code block i, as the chunk of them makes them: a token's text is its
// source, past the spaces the block's indent left out of it.
func codeSources(src string, cs *codeState, first, last int, spans []ui.Span) []runMark {
	srcs := make([]runMark, 0, len(spans))
	l, off := first, 0
	for _, sp := range spans {
		if sp.Text == "\n" && off == len(cs.lines[l]) && l+1 < last {
			srcs = append(srcs, runMark{})
			l, off = l+1, 0
			continue
		}
		start := cs.starts[l]
		pad := cs.pads[l]
		a, b := off, off+len(sp.Text)
		m := runMark{src: start + max(a-pad, 0), end: start + max(b-pad, 0), exact: a >= pad}
		if m.end > len(src) {
			m = runMark{}
		}
		srcs = append(srcs, m)
		off = b
	}
	return srcs
}

// ScrollToMark scrolls the containers around the view to bring the
// block of the i-th mark that Options.Marks gives, in order of Start,
// into view, and reports whether there is one.
func (v *ViewElement) ScrollToMark(i int) bool {
	st := v.st
	if st.marks == nil {
		return false
	}
	marks := ui.Untrack(st.marks.Get)
	if i < 0 || i >= len(marks) {
		return false
	}
	off := marks[i].Start
	d := st.doc
	found := -1
	for k := 0; k < d.Len(); k++ {
		if b := d.Block(k); b.Start <= off && off < max(b.End, b.Start+1) && b.Kind != 0 {
			found = k // the innermost: blocks come after those holding them
		}
	}
	for k := found; k >= 0; k = d.Block(k).Parent {
		r := st.rowOfBlock(st.root, k)
		if r == nil {
			r = st.rowOfBlock(st.footnotes, k)
		}
		if r != nil && r.el.Valid() {
			r.el.ScrollIntoView(ui.ScrollIntoViewOptions{Align: style.Center})
			return true
		}
	}
	return false
}
