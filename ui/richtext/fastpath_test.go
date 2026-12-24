package richtext

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

// checkSeqGeneric validates AVL balance, metadata, and exact cap == len on
// every leaf of any seq[T].
func checkSeqGeneric[T any](t *testing.T, node *seq[T], weightOf func(*T) int) (count, weight, height int) {
	t.Helper()
	if node == nil {
		return 0, 0, 0
	}
	if node.left == nil {
		if node.right != nil {
			t.Fatal("leaf has non-nil right child")
		}
		if len(node.items) == 0 || len(node.items) > seqChunk {
			t.Fatalf("leaf has %d items, want 1..%d", len(node.items), seqChunk)
		}
		if cap(node.items) != len(node.items) {
			t.Fatalf("leaf cap %d != len %d", cap(node.items), len(node.items))
		}
		if node.height != 1 {
			t.Fatalf("leaf height %d, want 1", node.height)
		}
		w := 0
		if weightOf != nil {
			for i := range node.items {
				w += weightOf(&node.items[i])
			}
		}
		if node.n != len(node.items) || node.w != w {
			t.Fatalf("leaf metadata n=%d w=%d, want n=%d w=%d", node.n, node.w, len(node.items), w)
		}
		return node.n, node.w, 1
	}
	if node.right == nil {
		t.Fatal("branch has nil right child")
	}
	ln, lw, lh := checkSeqGeneric(t, node.left, weightOf)
	rn, rw, rh := checkSeqGeneric(t, node.right, weightOf)
	if lh-rh > 1 || rh-lh > 1 {
		t.Fatalf("unbalanced AVL node: left=%d right=%d", lh, rh)
	}
	wantH := 1 + max(lh, rh)
	if node.n != ln+rn || node.w != lw+rw || node.height != wantH {
		t.Fatalf("branch metadata n=%d w=%d h=%d, want n=%d w=%d h=%d",
			node.n, node.w, node.height, ln+rn, lw+rw, wantH)
	}
	return node.n, node.w, wantH
}

func flatSeq[T any](s *seq[T]) []T {
	var out []T
	seqEach(s, 0, func(_ int, v *T) bool {
		out = append(out, *v)
		return true
	})
	return out
}

type customWeighted struct {
	id int
	w  int
}

func (c *customWeighted) weight() int { return c.w }

// TestSeqSetReplaceAndRangeMatchReference exercises seqSet (both small-leaf
// copy and large-leaf split/rebalance), seqReplace (in-leaf and multi-leaf),
// seqSetRange (single-leaf and multi-leaf), seqSlice, and custom weighted
// items against flat slices while verifying AVL and leaf-cap invariants.
func TestSeqSetReplaceAndRangeMatchReference(t *testing.T) {
	rng := rand.New(rand.NewPCG(42, 99))

	// Exercise sizes spanning single small leaf, single large leaf (>8),
	// boundary 32, and deep multi-leaf trees.
	for _, n := range []int{1, 5, 8, 9, 16, 32, 33, 100, 300} {
		orig := make([]int, n)
		for i := range orig {
			orig[i] = i + 1
		}
		s := seqBuild(slices.Clone(orig))
		ref := slices.Clone(orig)
		snapshot := s

		for step := range 80 {
			op := rng.IntN(4)
			switch op {
			case 0: // seqSet
				if len(ref) == 0 {
					continue
				}
				idx := rng.IntN(len(ref))
				val := 10000 + step
				s = seqSet(s, idx, val)
				ref[idx] = val
			case 1: // seqSetRange
				if len(ref) == 0 {
					continue
				}
				from := rng.IntN(len(ref))
				cnt := 1 + rng.IntN(min(40, len(ref)-from))
				rep := make([]int, cnt)
				for k := range rep {
					rep[k] = 20000 + step*100 + k
				}
				s = seqSetRange(s, from, rep)
				copy(ref[from:from+cnt], rep)
			case 2: // seqReplace (shrink, grow, same size, empty insert/delete)
				a := rng.IntN(len(ref) + 1)
				b := a + rng.IntN(min(25, len(ref)-a)+1)
				insLen := rng.IntN(10)
				ins := make([]int, insLen)
				for k := range ins {
					ins[k] = 30000 + step*100 + k
				}
				s = seqReplace(s, a, b, ins)
				ref = slices.Concat(ref[:a], ins, ref[b:])
			case 3: // seqSlice
				a := rng.IntN(len(ref) + 1)
				b := a + rng.IntN(len(ref)-a+1)
				sub := seqSlice(s, a, b)
				checkSeqGeneric(t, sub, nil)
				if got := flatSeq(sub); !slices.Equal(got, ref[a:b]) {
					t.Fatalf("n=%d step=%d seqSlice(%d,%d) = %v, want %v", n, step, a, b, got, ref[a:b])
				}
				continue
			}
			checkSeqGeneric(t, s, nil)
			if got := flatSeq(s); !slices.Equal(got, ref) {
				t.Fatalf("n=%d step=%d op=%d mismatch: got len %d, want len %d", n, step, op, len(got), len(ref))
			}
		}
		// Original version must remain immutable.
		if got := flatSeq(snapshot); !slices.Equal(got, orig) {
			t.Fatalf("n=%d: original seq mutated", n)
		}
	}

	// Verify custom weighted type (including zero-weight -> positive-weight
	// update in large-leaf seqSet).
	cw := make([]customWeighted, 40)
	for i := range cw {
		cw[i] = customWeighted{id: i, w: 0}
	}
	cs := seqBuild(slices.Clone(cw))
	checkSeqGeneric(t, cs, (*customWeighted).weight)
	cs = seqSet(cs, 17, customWeighted{id: 17, w: 5})
	cw[17].w = 5
	checkSeqGeneric(t, cs, (*customWeighted).weight)
	idx, before, item := seqLocate(cs, 3)
	if idx != 17 || before != 0 || item == nil || item.id != 17 || item.w != 5 {
		t.Fatalf("seqLocate on custom weighted = (%d, %d, %+v), want (17, 0, {17 5})", idx, before, item)
	}
}

func refSpliceFlat(flat []attrRun, from, to int, ins []attrRun) []attrRun {
	left, _ := refSplitRuns(flat, from)
	_, right := refSplitRuns(flat, to)
	var out []attrRun
	for _, r := range left {
		out = appendRun(out, r)
	}
	for _, r := range ins {
		out = appendRun(out, r)
	}
	for _, r := range right {
		out = appendRun(out, r)
	}
	return out
}

func refFormatFlat(flat []attrRun, from, to int, fn func(*Attributes)) []attrRun {
	left, rest := refSplitRuns(flat, from)
	mid, right := refSplitRuns(rest, to-from)
	var out []attrRun
	for _, r := range left {
		out = appendRun(out, r)
	}
	for _, r := range mid {
		b := r.a
		fn(&b)
		b.Attachment = r.a.Attachment
		out = appendRun(out, attrRun{r.n, b})
	}
	for _, r := range right {
		out = appendRun(out, r)
	}
	return out
}

// TestSpliceAndFormatRunsMatchReference fuzzes spliceRuns and formatRuns across
// single-leaf, large-leaf split, multi-leaf boundary coalescing, and attachment
// runs, verifying exact equivalence with flat reference models and AVL/canonical
// invariants.
func TestSpliceAndFormatRunsMatchReference(t *testing.T) {
	rng := rand.New(rand.NewPCG(12345, 67890))
	attA := &Attachment{Name: "a", Width: 10, Height: 10}
	attB := &Attachment{Name: "b", Width: 12, Height: 12}
	palette := []Attributes{
		{},
		{Weight: 700},
		{Italic: true},
		{Underline: true},
		{Weight: 700, Italic: true},
		{Code: true},
		{Link: "https://example.com"},
		{Attachment: attA},
		{Attachment: attB},
	}

	makeRuns := func(count int) ([]attrRun, *seq[attrRun]) {
		var flat []attrRun
		for range count {
			a := palette[rng.IntN(len(palette))]
			n := 1
			if a.Attachment == nil {
				n = 1 + rng.IntN(4)
			}
			flat = appendRun(flat, attrRun{n, a})
		}
		flat = appendRun(flat, attrRun{1, Attributes{}})
		return flat, seqBuild(slices.Clone(flat))
	}

	for _, count := range []int{1, 5, 16, 32, 33, 90, 200} {
		flat, runs := makeRuns(count)
		origFlat := slices.Clone(flat)
		origRuns := runs

		for step := range 120 {
			total := seqWeight(runs)
			contentLen := total - 1
			from := rng.IntN(contentLen + 1)
			to := from + rng.IntN(min(20, contentLen-from)+1)

			if step%2 == 0 {
				var ins []attrRun
				insW := 0
				for range rng.IntN(5) {
					a := palette[rng.IntN(len(palette))]
					n := 1
					if a.Attachment == nil {
						n = 1 + rng.IntN(3)
					}
					ins = appendRun(ins, attrRun{n, a})
				}
				for _, r := range ins {
					insW += r.n
				}
				got := spliceRuns(runs, from, to, ins, insW)
				want := refSpliceFlat(flat, from, to, ins)
				wantW := total - (to - from) + insW
				checkCanonicalRuns(t, got, wantW)
				checkSeqGeneric(t, got, (*attrRun).weight)
				if gotFlat := flatRuns(got); !slices.Equal(gotFlat, want) {
					t.Fatalf("count=%d step=%d spliceRuns(%d,%d) mismatch:\ngot:  %v\nwant: %v",
						count, step, from, to, gotFlat, want)
				}
				runs, flat = got, want
			} else {
				toFmt := from + rng.IntN(min(25, total-from)+1)
				var fn func(*Attributes)
				switch rng.IntN(4) {
				case 0:
					fn = func(a *Attributes) { a.Weight = 700 }
				case 1:
					fn = func(a *Attributes) { a.Italic = !a.Italic }
				case 2:
					fn = func(a *Attributes) { a.Weight, a.Italic, a.Underline = 0, false, false }
				case 3:
					fn = func(a *Attributes) {} // no-op
				}
				var scratch Attributes
				got, changed := formatRuns(runs, from, toFmt, fn, &scratch, nil, nil, 1)
				want := refFormatFlat(flat, from, toFmt, fn)
				wantChanged := !slices.Equal(flat, want)
				if changed != wantChanged {
					t.Fatalf("count=%d step=%d formatRuns(%d,%d) changed=%v, want %v",
						count, step, from, toFmt, changed, wantChanged)
				}
				if !changed && got != runs {
					t.Fatalf("count=%d step=%d no-op formatRuns returned a different pointer", count, step)
				}
				checkCanonicalRuns(t, got, total)
				checkSeqGeneric(t, got, (*attrRun).weight)
				if gotFlat := flatRuns(got); !slices.Equal(gotFlat, want) {
					t.Fatalf("count=%d step=%d formatRuns(%d,%d) mismatch:\ngot:  %v\nwant: %v",
						count, step, from, toFmt, gotFlat, want)
				}
				runs, flat = got, want
			}
		}
		if !slices.Equal(flatRuns(origRuns), origFlat) {
			t.Fatalf("count=%d: original run sequence mutated", count)
		}
	}
}

// TestBlockCountEdgeCases verifies t.blocks stays exact across table-row to
// body-paragraph pastes, shrinking around an attachment, Format, and
// FormatParagraphs changing Row.
func TestBlockCountEdgeCases(t *testing.T) {
	blk := &Attachment{
		Name:    "card",
		Element: func(float32) ui.Element { return ui.Box() },
	}
	blkAttr := Attributes{Attachment: blk}

	// Table row holding a single block-capable attachment has blocks == 0.
	rowAtt := TextOf(Paragraph{
		Style: ParagraphStyle{Row: BodyRow, Columns: "-"},
		Runs:  []Run{{Text: string(ObjectReplacement), Attributes: blkAttr}},
	})
	if rowAtt.blocks != 0 {
		t.Fatalf("table row attachment blocks = %d, want 0", rowAtt.blocks)
	}

	// Pasting that table row into a non-empty body paragraph (headN > 0) keeps
	// body style; replacing an empty body paragraph inherits rowAtt's style;
	// shrinking a body paragraph down to the attachment turns it into a block.
	body := TextOf(Paragraph{Runs: []Run{{Text: "a"}, {Text: string(ObjectReplacement), Attributes: blkAttr}, {Text: "b"}}})
	if body.blocks != 0 {
		t.Fatalf("multi-rune body blocks = %d, want 0", body.blocks)
	}
	shrunk := body.ReplaceString(2, 3, "", Attributes{}).ReplaceString(0, 1, "", Attributes{})
	checkInvariants(t, shrunk)
	if shrunk.blocks != 1 {
		t.Fatalf("shrunk to single attachment blocks = %d, want 1", shrunk.blocks)
	}

	// Format preserves blocks.
	formatted := shrunk.Format(0, 1, func(a *Attributes) { a.Weight = 700 })
	checkInvariants(t, formatted)
	if formatted.blocks != 1 {
		t.Fatalf("formatted block attachment blocks = %d, want 1", formatted.blocks)
	}

	// FormatParagraphs toggling Row updates blocks accurately (single and multi-para).
	asRow := formatted.FormatParagraphs(0, 1, func(p *ParagraphStyle) { p.Row = BodyRow; p.Columns = "-" })
	if asRow.blocks != 0 {
		t.Fatalf("converted to row blocks = %d, want 0", asRow.blocks)
	}
	backBody := asRow.FormatParagraphs(0, 1, func(p *ParagraphStyle) { p.Row = NoRow })
	if backBody.blocks != 1 {
		t.Fatalf("converted back to body blocks = %d, want 1", backBody.blocks)
	}

	// Pasting a table-row attachment into a body paragraph with headN > 0 then
	// deleting the prefix rune via Replace must count the new block.
	pasted := NewText("x").Replace(1, 1, rowAtt).Delete(0, 1)
	checkInvariants(t, pasted)
	if pasted.blocks != 1 {
		t.Fatalf("pasted table-row attachment into body blocks = %d, want 1", pasted.blocks)
	}

	// Multi-paragraph Slice updates blocks accurately.
	multi := TextOf(
		Paragraph{Runs: []Run{{Text: "intro"}}},
		Paragraph{Runs: []Run{{Text: string(ObjectReplacement), Attributes: blkAttr}}},
		Paragraph{Runs: []Run{{Text: "mid"}}},
		Paragraph{Runs: []Run{{Text: string(ObjectReplacement), Attributes: blkAttr}}},
		Paragraph{Runs: []Run{{Text: "tail"}}},
	)
	if multi.blocks != 2 {
		t.Fatalf("multi blocks = %d, want 2", multi.blocks)
	}
	s1 := multi.Slice(0, multi.paraStart(2)+1)
	checkInvariants(t, s1)
	if s1.blocks != 1 {
		t.Fatalf("slice with 1 block has blocks = %d, want 1", s1.blocks)
	}
	s2 := multi.Slice(multi.paraStart(2), multi.paraStart(2)+2)
	checkInvariants(t, s2)
	if s2.blocks != 0 {
		t.Fatalf("slice with 0 blocks has blocks = %d, want 0", s2.blocks)
	}
}

// TestTextSliceMultiParaMatchesNaive verifies the O(log N) seqSlice path in
// Text.Slice across 1, 2, and many paragraphs, including boundaries on newlines
// and multi-byte runes.
func TestTextSliceMultiParaMatchesNaive(t *testing.T) {
	doc := longText(80)
	wantFull := naiveOf(doc)
	naiveSlice := func(a, b int) naive {
		if a >= b {
			return naive{{r: 0}}
		}
		out := slices.Clone(wantFull[a:b])
		endIdx := b
		for endIdx < len(wantFull)-1 && wantFull[endIdx].r != '\n' {
			endIdx++
		}
		out = append(out, cell{r: 0, a: wantFull[endIdx].a, style: wantFull[b].style})
		return out
	}
	rng := rand.New(rand.NewPCG(7, 13))
	n := doc.Len()
	bounds := [][2]int{
		{0, n},
		{0, 0},
		{n, n},
		{0, doc.paraStart(1)},
		{0, doc.paraStart(1) - 1},
		{doc.paraStart(1), doc.paraStart(2)},
		{doc.paraStart(10) - 1, doc.paraStart(50)},
		{doc.paraStart(10) + 5, doc.paraStart(50) + 7},
	}
	for range 60 {
		a := rng.IntN(n + 1)
		b := a + rng.IntN(n-a+1)
		bounds = append(bounds, [2]int{a, b})
	}
	for _, rg := range bounds {
		got := doc.Slice(rg[0], rg[1])
		compareNaive(t, got, naiveSlice(rg[0], rg[1]))
		checkSeqGeneric(t, got.seq(), nil)
	}
}

// refSameMarkRuns is the simple rune-by-rune reference for sameMarkRuns.
func refSameMarkRuns(a, b []Run) bool {
	type cell struct {
		r rune
		m runMarks
	}
	flatten := func(runs []Run) []cell {
		sc := newMarkScanner(runs)
		var out []cell
		rem := sc.rem
		for _, run := range runs {
			if rem <= 0 {
				break
			}
			a := run.Attributes
			m := runMarks{bold: a.Bold(), italic: a.Italic, strike: a.Strikethrough, under: a.Underline, code: a.Code, link: a.Link}
			if a.Attachment != nil {
				m.atName, m.atURL = a.Attachment.Name, a.Attachment.URL
			}
			for bi := 0; bi < len(run.Text) && rem > 0; {
				c, sz := utf8.DecodeRuneInString(run.Text[bi:])
				bi += sz
				rem -= sz
				cm := m
				if unicode.IsSpace(c) && !cm.code {
					cm = runMarks{}
				}
				out = append(out, cell{c, cm})
			}
		}
		return out
	}
	return slices.Equal(flatten(a), flatten(b))
}

// TestSameMarkRunsMatchesReference fuzzes sameMarkRuns against the rune-by-rune
// reference across split runs, invalid UTF-8, trailing spaces/tabs, code runs,
// attachments with distinct pointers, and non-ASCII spaces.
func TestSameMarkRunsMatchesReference(t *testing.T) {
	bold := Attributes{Weight: 700}
	bold600 := Attributes{Weight: 600}
	code := Attributes{Code: true}
	att1 := Attributes{Attachment: &Attachment{Name: "cat", URL: "cat.png"}}
	att2 := Attributes{Attachment: &Attachment{Name: "cat", URL: "cat.png"}}
	att3 := Attributes{Attachment: &Attachment{Name: "dog", URL: "cat.png"}}

	cases := []struct {
		name string
		a, b []Run
	}{
		{
			name: "distinct_attachment_pointers_then_same_runs",
			a:    []Run{{Text: "hi ", Attributes: bold}, {Text: string(ObjectReplacement), Attributes: att1}, {Text: " end", Attributes: bold}},
			b:    []Run{{Text: "hi ", Attributes: bold}, {Text: string(ObjectReplacement), Attributes: att2}, {Text: " end", Attributes: bold}},
		},
		{
			name: "distinct_attachment_name",
			a:    []Run{{Text: string(ObjectReplacement), Attributes: att1}, {Text: "ok"}},
			b:    []Run{{Text: string(ObjectReplacement), Attributes: att3}, {Text: "ok"}},
		},
		{
			name: "weight_600_vs_700_same_bold",
			a:    []Run{{Text: "hello 世界", Attributes: bold}, {Text: " next"}},
			b:    []Run{{Text: "hello 世界", Attributes: bold600}, {Text: " next"}},
		},
		{
			name: "split_utf8_mid_rune",
			a:    []Run{{Text: "ab\xe4"}, {Text: "\xb8\xad"}},
			b:    []Run{{Text: "ab中"}},
		},
		{
			name: "valid_utf8_split_across_runs",
			a:    []Run{{Text: "ab中"}, {Text: "文cd"}},
			b:    []Run{{Text: "ab中文cd"}},
		},
		{
			name: "nbsp_space_mark_ignored",
			a:    []Run{{Text: "a\u00a0b", Attributes: bold}},
			b:    []Run{{Text: "a", Attributes: bold}, {Text: "\u00a0"}, {Text: "b", Attributes: bold}},
		},
		{
			name: "code_nbsp_mark_kept",
			a:    []Run{{Text: "a\u00a0b", Attributes: code}},
			b:    []Run{{Text: "a", Attributes: code}, {Text: "\u00a0"}, {Text: "b", Attributes: code}},
		},
		{
			name: "invalid_bytes_both_fffd",
			a:    []Run{{Text: "x\x80y", Attributes: bold}},
			b:    []Run{{Text: "x\x81y", Attributes: bold}},
		},
		{
			name: "trailing_spaces_trim_mid_run",
			a:    []Run{{Text: "hello  ", Attributes: bold}},
			b:    []Run{{Text: "hello", Attributes: bold}, {Text: " \t "}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := sameMarkRuns(tc.a, tc.b)
			want := refSameMarkRuns(tc.a, tc.b)
			if got != want {
				t.Fatalf("sameMarkRuns = %v, want %v", got, want)
			}
		})
	}

	rng := rand.New(rand.NewPCG(999, 777))
	frags := []string{"", "a", "bc", " ", "  ", "\t", "é", "中文", "\u00a0", "\xc3", "\xa9", "\xff", "x y", strings.Repeat("z", 12)}
	attrs := []Attributes{{}, bold, bold600, {Italic: true}, code, att1, att2, {Font: "Mono"}}
	randRuns := func() []Run {
		n := rng.IntN(8)
		out := make([]Run, n)
		for i := range out {
			out[i] = Run{Text: frags[rng.IntN(len(frags))], Attributes: attrs[rng.IntN(len(attrs))]}
		}
		return out
	}
	for i := range 500 {
		a := randRuns()
		b := slices.Clone(a)
		// Perturb b in various ways (re-split, change attrs, mutate bytes).
		switch i % 4 {
		case 0:
			// identical
		case 1:
			b = randRuns()
		case 2:
			if len(b) > 0 {
				idx := rng.IntN(len(b))
				b[idx].Attributes = attrs[rng.IntN(len(attrs))]
			}
		case 3:
			var split []Run
			for _, r := range b {
				if len(r.Text) > 1 {
					cut := 1 + rng.IntN(len(r.Text)-1)
					split = append(split, Run{Text: r.Text[:cut], Attributes: r.Attributes}, Run{Text: r.Text[cut:], Attributes: r.Attributes})
				} else {
					split = append(split, r)
				}
			}
			b = split
		}
		if got, want := sameMarkRuns(a, b), refSameMarkRuns(a, b); got != want {
			t.Fatalf("fuzz %d: sameMarkRuns(%#v, %#v) = %v, want %v", i, a, b, got, want)
		}
	}
}

// BenchmarkSliceMid measures slicing the middle half of a 10,000-paragraph
// document, as copying a large selection does.
func BenchmarkSliceMid(b *testing.B) {
	doc := longText(10000)
	from := doc.paraStart(2500) + 3
	to := doc.paraStart(7500) + 5
	b.ReportAllocs()
	for b.Loop() {
		sub := doc.Slice(from, to)
		if sub.ParagraphCount() != 5001 {
			b.Fatalf("ParagraphCount = %d, want 5001", sub.ParagraphCount())
		}
	}
}

// BenchmarkFormatParagraphs measures toggling heading style across 10
// paragraphs in a 10,000-paragraph document.
func BenchmarkFormatParagraphs(b *testing.B) {
	doc := longText(10000)
	from := doc.paraStart(5000)
	to := doc.paraStart(5010)
	on := false
	b.ReportAllocs()
	for b.Loop() {
		on = !on
		h := 0
		if on {
			h = 2
		}
		doc = doc.FormatParagraphs(from, to, func(p *ParagraphStyle) { p.Heading = h })
	}
}

func TestFormatEdgeBoundariesMatchesNaive(t *testing.T) {
	doc := TextOf(
		Paragraph{Runs: []Run{{Text: "first"}}},
		Paragraph{Runs: []Run{{Text: "second ", Attributes: Attributes{Weight: 700}}, {Text: "line"}}},
		Paragraph{},
	)
	want := naiveOf(doc)
	n := doc.Len()
	for start := 0; start <= n; start++ {
		for end := start; end <= n; end++ {
			fn := func(a *Attributes) { a.Italic = !a.Italic }
			got := doc.Format(start, end, fn)
			exp := slices.Clone(want)
			if start < end {
				hi := end
				if end == n {
					hi = n + 1
				}
				for i := start; i < hi; i++ {
					att := exp[i].a.Attachment
					fn(&exp[i].a)
					exp[i].a.Attachment = att
				}
			}
			compareNaive(t, got, exp)
			// Formatting with a no-op must return an identical text without mutating.
			noop := doc.Format(start, end, func(a *Attributes) {})
			if !noop.Same(doc) {
				t.Fatalf("no-op Format(%d,%d) did not return same Text", start, end)
			}
			// FormatParagraphs across every boundary.
			pfn := func(p *ParagraphStyle) { p.Heading = 3 }
			pgot := doc.FormatParagraphs(start, end, pfn)
			pa, pz := doc.paragraphSpan(start, end)
			pexp := slices.Clone(want)
			para := 0
			for i := range pexp {
				if para >= pa && para <= pz {
					pfn(&pexp[i].style)
					pexp[i].style = pexp[i].style.normalized()
				}
				if pexp[i].r == '\n' {
					para++
				}
			}
			compareNaive(t, pgot, pexp)
		}
	}
}
