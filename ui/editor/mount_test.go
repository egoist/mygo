package editor

import (
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestHasherProperties(t *testing.T) {
	hashOf := func(fn func(*hasher)) uint64 {
		h := newHasher()
		fn(&h)
		return h.sum()
	}

	// Feeding hashInit zeroes h.s^v; trailing zeros must still advance state.
	z0 := hashOf(func(h *hasher) { h.u64(hashInit) })
	z1 := hashOf(func(h *hasher) { h.u64(hashInit); h.u64(0) })
	z2 := hashOf(func(h *hasher) { h.u64(hashInit); h.u64(0); h.u64(0) })
	if z0 == z1 || z1 == z2 || z0 == z2 {
		t.Fatalf("zero fixed-point collision: z0=%x z1=%x z2=%x", z0, z1, z2)
	}

	a := hashOf(func(h *hasher) { h.int(42); h.str("hello"); h.bool(true) })
	b := hashOf(func(h *hasher) { h.int(42); h.str("hello"); h.bool(true) })
	if a != b {
		t.Fatalf("hash mismatch: got %x, want %x", b, a)
	}
	if x, y := hashOf(func(h *hasher) { h.int(1); h.int(2) }), hashOf(func(h *hasher) { h.int(2); h.int(1) }); x == y {
		t.Fatalf("swapped ints collided: %x", x)
	}
	if x, y := hashOf(func(h *hasher) { h.int(0) }), hashOf(func(h *hasher) { h.int(-1) }); x == y {
		t.Fatalf("0 and -1 collided: %x", x)
	}

	if x, y := hashOf(func(h *hasher) { h.str("ab"); h.str("c") }), hashOf(func(h *hasher) { h.str("a"); h.str("bc") }); x == y {
		t.Fatalf("adjacent string split collided: %x", x)
	}
	if x, y := hashOf(func(h *hasher) { h.str("a\x00b") }), hashOf(func(h *hasher) { h.str("a\x00c") }); x == y {
		t.Fatalf("embedded-NUL strings collided: %x", x)
	}
	if x, y := hashOf(func(h *hasher) { h.str("") }), hashOf(func(h *hasher) { h.str(""); h.str("") }); x == y {
		t.Fatalf("one vs two empty strings collided: %x", x)
	}
	if x, y := hashOf(func(h *hasher) { h.f64(0.0) }), hashOf(func(h *hasher) { h.f64(math.Copysign(0, -1)) }); x == y {
		t.Fatalf("+0.0 and -0.0 f64 collided: %x", x)
	}
	base := hashOf(func(h *hasher) { h.color(style.RGB(10, 20, 30)) })
	for _, c := range []style.Color{
		style.RGB(11, 20, 30),
		style.RGB(10, 21, 30),
		style.RGB(10, 20, 31),
		style.RGBA(10, 20, 30, 0.5),
	} {
		if got := hashOf(func(h *hasher) { h.color(c) }); got == base {
			t.Fatalf("color %+v collided with base: %x", c, got)
		}
	}
	if x, y := hashOf(func(h *hasher) { h.color(style.Color{}) }), hashOf(func(h *hasher) { h.color(style.Transparent) }); x == y {
		t.Fatalf("unset Color and Transparent collided: %x", x)
	}
	if x, y := hashOf(func(h *hasher) { h.color(style.Palette.Danger) }), hashOf(func(h *hasher) { h.color(style.Palette.Success) }); x == y {
		t.Fatalf("distinct Palette tokens collided: %x", x)
	}
	if x, y := hashOf(func(h *hasher) { h.color(style.Palette.Danger) }), hashOf(func(h *hasher) { h.color(style.RGB(0, 0, 0)) }); x == y {
		t.Fatalf("Palette token collided with RGB(0,0,0): %x", x)
	}
	ld1 := style.LightDark(style.RGB(10, 20, 30), style.RGB(40, 50, 60))
	ld2 := style.LightDark(style.RGB(10, 20, 30), style.RGB(70, 80, 90))
	if x, y := hashOf(func(h *hasher) { h.color(ld1) }), hashOf(func(h *hasher) { h.color(ld2) }); x == y {
		t.Fatalf("distinct LightDark pairs collided: %x", x)
	}
	p3a := style.P3(1, 0, 0)
	p3b := p3a.SRGB()
	if x, y := hashOf(func(h *hasher) { h.color(p3a) }), hashOf(func(h *hasher) { h.color(p3b) }); x == y {
		t.Fatalf("wide P3 color collided with its sRGB fallback: %x", x)
	}

}

func TestOptionsAndOverlayKeys(t *testing.T) {
	st := &State{Buffer: NewBuffer("line 1\nline 2\nline 3\n")}
	tt := newTester(func() { View(st).Style(fillStyle) }, 400, 200)
	tt.Frame()

	ed := &st.ed
	opt1 := ed.optionsKey()
	if got := ed.optionsKey(); got != opt1 {
		t.Fatalf("optionsKey not deterministic: %x != %x", got, opt1)
	}
	st.ReadOnly = true
	tt.Frame()
	if got := ed.optionsKey(); got == opt1 {
		t.Fatalf("optionsKey did not change after ReadOnly toggle: %x", got)
	}

	ov1 := ed.overlayKey()
	if got := ed.overlayKey(); got != ov1 {
		t.Fatalf("overlayKey not deterministic: %x != %x", got, ov1)
	}
	ed.scrollY += 12
	ov2 := ed.overlayKey()
	if ov2 == ov1 {
		t.Fatalf("overlayKey did not change after scrollY change: %x", ov2)
	}
	ed.sticky = []int{0}
	if got := ed.overlayKey(); got == ov2 {
		t.Fatalf("overlayKey did not change when sticky lines changed: %x", got)
	}
}

type refineHighlighter struct {
	refined bool
}

func (h *refineHighlighter) Edit(Snapshot, Snapshot, []Change) {}
func (h *refineHighlighter) Highlight(int, time.Duration) bool { return h.refined }
func (h *refineHighlighter) Tokens(line int, text string, dst []Token) ([]Token, bool) {
	if line != 0 {
		return dst, true
	}
	if !h.refined {
		return append(dst, Token{End: len(text), Kind: TokenText}), false
	}
	return append(dst, Token{End: len(text), Kind: TokenKeyword}), true
}

func TestRowKeyInvalidatesOnTokenRefinement(t *testing.T) {
	hl := &refineHighlighter{}
	buf := NewBuffer("alpha\nbeta\n")
	buf.SetLanguage(&Language{
		Name:      "Refine",
		Tokenizer: HighlighterFunc(func(Snapshot, func()) Highlighter { return hl }),
	})
	st := &State{Buffer: buf}
	tt := newTester(func() { View(st).Style(fillStyle) }, 400, 200)
	tt.Frame()

	ed := &st.ed
	lBefore := ed.view.lines.m[0]
	if lBefore == nil || lBefore.exact {
		t.Fatalf("expected cached approximate line 0, got %+v", lBefore)
	}
	g := ed.view.heights.geometry(0)
	layoutBefore := lBefore.layoutKey()
	rowBefore := ed.rowKey(0, g)

	hl.refined = true
	rowAfter := ed.rowKey(0, g)
	lAfter := ed.view.lines.m[0]
	if lAfter != lBefore || !lAfter.exact {
		t.Fatalf("expected in-place exact refinement on line 0")
	}
	if lAfter.layoutKey() == layoutBefore {
		t.Fatalf("layoutKey did not change after token refinement: %x", layoutBefore)
	}
	if rowAfter == rowBefore {
		t.Fatalf("rowKey did not change after token refinement: %x", rowBefore)
	}
}

func TestRowKeyInvalidatesOnInlayColorChange(t *testing.T) {
	st := &State{Buffer: NewBuffer("abc\n")}
	st.SetInlays([]Inlay{
		{Offset: 1, Text: "x", Color: style.RGB(220, 20, 20)},
		{Offset: 3, Text: "  hint", Trailing: true, Color: style.RGBA(220, 20, 20, 1.0)},
	})
	tt := newTester(func() { View(st).Style(fillStyle) }, 300, 120)
	tt.Frame()

	ed := &st.ed
	gBefore := ed.view.heights.geometry(0)
	layoutBefore := ed.view.lines.m[0].layoutKey()
	rowBefore := ed.rowKey(0, gBefore)

	st.SetInlays([]Inlay{
		{Offset: 1, Text: "x", Color: style.RGB(220, 20, 20)},
		{Offset: 3, Text: "  hint", Trailing: true, Color: style.RGBA(220, 20, 20, 0.5)},
	})
	tt.Frame()

	gAfter := ed.view.heights.geometry(0)
	if gAfter != gBefore {
		t.Fatalf("geometry changed on inlay-color-only update: %+v != %+v", gAfter, gBefore)
	}
	if got := ed.view.lines.m[0].layoutKey(); got != layoutBefore {
		t.Fatalf("layoutKey changed on inlay-color-only update: %x != %x", got, layoutBefore)
	}
	if got := ed.rowKey(0, gAfter); got == rowBefore {
		t.Fatalf("rowKey did not change after inlay alpha update: %x", got)
	}
}

func TestRowKeyLoopBoundarySeparation(t *testing.T) {
	st := &State{Buffer: NewBuffer("abcdef\n")}
	tt := newTester(func() { View(st).Style(fillStyle) }, 300, 120)
	tt.Frame()

	ed := &st.ed
	g := ed.view.heights.geometry(0)

	ed.markedActive = true
	ed.marked = []ui.TextInputRange{{Start: 0, End: 3}}
	ed.frame.bracketsOK = false
	kMarked := ed.rowKey(0, g)

	ed.markedActive = false
	ed.marked = nil
	ed.frame.bracketsOK = true
	ed.frame.brackets = [2]Range{{Start: 0, End: 3}, {Start: 100, End: 101}}
	kBracket := ed.rowKey(0, g)

	if kMarked == kBracket {
		t.Fatalf("marked and bracket ranges collided in rowKey: %x", kMarked)
	}
}

func TestIndentAndNonBlankEdgeCases(t *testing.T) {
	cases := []struct {
		s        string
		tab      int
		wantW    int
		wantNonB bool
	}{
		{"", 4, 0, false},
		{"   ", 4, 3, false},
		{" \t  a", 4, 6, true},
		{"  \r\n", 4, 2, false},
		{" \u00a0  c", 4, 1, true},
		{"\t\u2003\v\f", 4, 4, false},
		{" \t\u00a0\u2000\u3000\v\f\r", 4, 4, false},
		{"\t\u3000!", 4, 4, true},
		{"\t\xff", 4, 4, true},
	}
	for _, tc := range cases {
		w, nb := indentAndNonBlank(tc.s, tc.tab)
		if w != tc.wantW || nb != tc.wantNonB {
			t.Fatalf("indentAndNonBlank(%q, %d) = (%d, %v), want (%d, %v)",
				tc.s, tc.tab, w, nb, tc.wantW, tc.wantNonB)
		}
		if got := indentWidthFrom(tc.s, tc.tab, 0); got != tc.wantW {
			t.Fatalf("indentWidthFrom(%q, %d, 0) = %d, want %d", tc.s, tc.tab, got, tc.wantW)
		}
	}
	if got := indentWidthFrom("  \t", 4, 3); got != 8 {
		t.Fatalf("indentWidthFrom('  \t', 4, 3) = %d, want 8", got)
	}
}

func TestLineIndentCacheAndEdgeCases(t *testing.T) {
	src := " \t  a\r\n\u00a0\r\n\t\tb\r\n"
	st := &State{Buffer: NewBuffer(src), TabSize: 4}
	tt := newTester(func() { View(st).Style(fillStyle) }, 400, 200)
	tt.Frame()

	ed := &st.ed
	// Line 0: ' ' (1) + '\t' (to 4) + "  " (6) = 6; Line 2: "\t\t" = 8; Line 1 (NBSP-only blank): max(6, 8) = 8.
	want := []int{6, 8, 8}
	for i, w := range want {
		if got := ed.lineIndent(i); got != w {
			t.Fatalf("cached lineIndent(%d) with TabSize=4: got %d, want %d", i, got, w)
		}
	}
	saved := ed.view.lines.m
	ed.view.lines.m = nil
	for i, w := range want {
		if got := ed.lineIndent(i); got != w {
			t.Fatalf("uncached lineIndent(%d) with TabSize=4: got %d, want %d", i, got, w)
		}
	}
	ed.view.lines.m = saved

	keyBefore := ed.rowKey(0, ed.view.heights.geometry(0))
	st.TabSize = 8
	tt.Frame()
	if got := ed.lineIndent(0); got != 10 { // ' ' (1) + '\t' (to 8) + "  " (10)
		t.Fatalf("lineIndent(0) with TabSize=8: got %d, want 10", got)
	}
	if got := ed.lineIndent(2); got != 16 {
		t.Fatalf("lineIndent(2) with TabSize=8: got %d, want 16", got)
	}
	if got := ed.rowKey(0, ed.view.heights.geometry(0)); got == keyBefore {
		t.Fatalf("rowKey did not change after TabSize change: %x", got)
	}

	blankBefore := ed.view.lines.m[1]
	blankKeyBefore := ed.rowKey(1, ed.view.heights.geometry(1))
	st.Buffer.Edit(Edit{Start: 0, End: 0, Text: "\t\t"}) // line 0 becomes 26 > line 2's 16
	tt.Frame()
	if ed.view.lines.m[1] != blankBefore {
		t.Fatal("expected blank line 1 to retain its cached layout")
	}
	if got := ed.lineIndent(1); got != 26 {
		t.Fatalf("blank line 1 indent after neighbor edit: got %d, want 26", got)
	}
	if got := ed.rowKey(1, ed.view.heights.geometry(1)); got == blankKeyBefore {
		t.Fatalf("blank line 1 rowKey did not change after neighbor indent changed: %x", got)
	}

	st.TabSize = 999
	tt.Frame()
	if got := ed.tabSize(); got != 16 {
		t.Fatalf("tabSize with TabSize=999: got %d, want 16", got)
	}
	gotCached := ed.lineIndent(2)
	saved2 := ed.view.lines.m
	ed.view.lines.m = nil
	gotUncached := ed.lineIndent(2)
	ed.view.lines.m = saved2
	if gotCached != gotUncached || gotCached != 32 {
		t.Fatalf("clamped tabSize mismatch: cached=%d, uncached=%d, want=32", gotCached, gotUncached)
	}
}

func TestLayoutKeyMultiRowWrap(t *testing.T) {
	st := &State{Buffer: NewBuffer("the quick brown fox jumps over the lazy dog repeatedly to force wrapping\n")}
	tt := newTester(func() { View(st).Style(fillStyle) }, 220, 120)
	tt.Frame()

	ed := &st.ed
	keyNoWrap := ed.view.lines.m[0].layoutKey()
	rowNoWrap := ed.rowKey(0, ed.view.heights.geometry(0))
	if len(ed.view.lines.m[0].rows) != 1 {
		t.Fatalf("expected 1 row without wrap, got %d", len(ed.view.lines.m[0].rows))
	}

	st.SoftWrap = true
	tt.Frame()
	if len(ed.view.lines.m[0].rows) <= 1 {
		t.Fatalf("expected >1 rows with wrap, got %d", len(ed.view.lines.m[0].rows))
	}
	if ed.view.lines.m[0].layoutKey() == keyNoWrap {
		t.Fatalf("layoutKey did not change when line wrapped: %x", keyNoWrap)
	}
	if ed.rowKey(0, ed.view.heights.geometry(0)) == rowNoWrap {
		t.Fatalf("rowKey did not change when line wrapped: %x", rowNoWrap)
	}
}

// 30-level diamond DAG would take 2^30 steps if color() recursed into LightDark pairs.
func TestHasherColorNestedLightDarkDAG(t *testing.T) {
	a := style.RGB(10, 20, 30)
	b := style.RGB(40, 50, 60)
	for range 30 {
		a, b = style.LightDark(a, b), style.LightDark(b, a)
	}
	hashOf := func(c style.Color) uint64 {
		h := newHasher()
		h.color(c)
		return h.sum()
	}
	ha, hb := hashOf(a), hashOf(b)
	if ha == hb {
		t.Fatalf("distinct nested LightDark DAGs collided: %x", ha)
	}
	if haAlpha := hashOf(a.Alpha(0.5)); haAlpha == ha {
		t.Fatalf("nested LightDark Alpha variant collided: %x", ha)
	}
}

func TestDiffSideHashDeletedUnifiedOptions(t *testing.T) {
	d := &DiffState{
		Old:    NewBuffer("deleted-1\ndeleted-2\nunchanged\n"),
		New:    NewBuffer("unchanged\n"),
		Layout: DiffUnified,
	}
	tt := newTester(func() { DiffView(d).Style(fillStyle) }, 400, 200)
	tt.Frame()

	ed := &d.eds[1]
	row0 := func() uint64 { return ed.rowKey(0, ed.view.heights.geometry(0)) }
	prev := row0()
	cases := []struct {
		name   string
		mutate func()
	}{
		{"NoBackground", func() { d.NoBackground = true }},
		{"Indicators", func() { d.Indicators = DiffClassic }},
		{"Inline", func() { d.Inline = DiffInlineNone }},
		{"Flagged", func() { d.Flagged = []DiffFlag{{Side: DiffOld, First: 0, Last: 0}} }},
		{"GutterMarks", func() {
			d.GutterMarks = []DiffGutterMark{{Side: DiffOld, Line: 0, Color: style.RGB(200, 40, 40), Icon: 1}}
		}},
		{"selected", func() { d.hasSel = true; d.selected = DiffLineRange{Side: DiffOld, Start: 0, End: 0} }},
	}
	for _, tc := range cases {
		tc.mutate()
		got := row0()
		if got == prev {
			t.Fatalf("rowKey did not change when DiffState.%s changed: %x", tc.name, got)
		}
		prev = got
	}
}
