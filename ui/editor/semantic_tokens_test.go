package editor

import (
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestSemanticTokensOverrideLexerColor(t *testing.T) {
	ct := newEditorTest(t, "go", "var value = 1")
	line := ct.st.ed.view.line(0)
	before := ct.st.ed.rowKey(0, ct.st.ed.view.heights.geometry(0))
	ct.st.SemanticTokens = []SemanticToken{{Start: 4, End: 9, Kind: TokenFunction}}
	ct.st.Refresh()
	ct.tt.Frame()
	var colors runColors
	ct.st.ed.view.colorsOf(line, &colors)
	want := ct.st.ed.view.theme.TokenColor(TokenFunction)
	if got := colors.at(line.toDisp(5, false), ct.st.ed.view.theme.Text); got != want {
		t.Fatalf("semantic color = %v, want function color", got)
	}
	if after := ct.st.ed.rowKey(0, ct.st.ed.view.heights.geometry(0)); after == before {
		t.Fatal("the row does not paint again for its semantic colors")
	}
}

// The tokens of a stretch are found in whatever order they were given,
// one reaching over many lines included.
func TestSemanticTokensBetween(t *testing.T) {
	given := []SemanticToken{
		{Start: 40, End: 45}, {Start: 0, End: 100}, {Start: 10, End: 12}, {Start: 60, End: 70},
	}
	var s semanticTokens
	s.set(given)
	touching := func(from, to int) []int {
		var starts []int
		for _, t := range s.between(from, to) {
			if t.Start < to && t.End > from {
				starts = append(starts, t.Start)
			}
		}
		return starts
	}
	for _, c := range []struct {
		from, to int
		want     []int
	}{
		{0, 5, []int{0}}, {11, 41, []int{0, 10, 40}}, {50, 55, []int{0}},
		{65, 200, []int{0, 60}}, {100, 200, nil},
	} {
		if got := touching(c.from, c.to); !slices.Equal(got, c.want) {
			t.Errorf("tokens touching %d to %d start at %v, want %v", c.from, c.to, got, c.want)
		}
	}
	if given[0].Start != 40 {
		t.Fatal("the app's slice was put in order in place")
	}
	s.set(nil)
	if got := touching(0, 200); got != nil {
		t.Fatalf("cleared, tokens start at %v", got)
	}
}

// Where tokens overlap the one starting later shows, and another slice
// takes the first one's place.
func TestSemanticTokensOverlapAndReplace(t *testing.T) {
	ct := newEditorTest(t, "go", "a := 1\nvar value = 1")
	ed := &ct.st.ed
	colorAt := func(line, column int) style.Color {
		l := ed.view.line(line)
		var colors runColors
		ed.view.colorsOf(l, &colors)
		return colors.at(l.toDisp(column, false), ed.view.theme.Text)
	}
	set := func(tokens ...SemanticToken) {
		ct.st.SemanticTokens = tokens
		ct.st.Refresh()
		ct.tt.Frame()
	}
	start := ed.view.text.LineStart(1)
	set(SemanticToken{Start: start + 6, End: start + 7, Kind: TokenKeyword},
		SemanticToken{Start: start + 4, End: start + 9, Kind: TokenFunction})
	th := ed.view.theme
	if colorAt(1, 4) != th.TokenColor(TokenFunction) || colorAt(1, 6) != th.TokenColor(TokenKeyword) {
		t.Fatal("the token starting later does not show over the one around it")
	}
	set(SemanticToken{Start: start + 4, End: start + 9, Kind: TokenType})
	if colorAt(1, 6) != th.TokenColor(TokenType) {
		t.Fatal("another slice of tokens was not taken")
	}
	set()
	if colorAt(1, 4) == th.TokenColor(TokenType) {
		t.Fatal("cleared, the semantic color stays")
	}
}

// A batch must preserve even the run boundaries of the individual overlays:
// the last overlapping semantic token wins, then the displayed annotations.
func TestSemanticTokensBatchMatchesSequential(t *testing.T) {
	ct := newEditorTest(t, "go", "var value = f(\t1, 2, 3)\nvar other = 1234567890")
	ct.st.SemanticTokens = []SemanticToken{
		{Start: 0, End: 3, Kind: TokenType},
		{Start: 4, End: 9, Kind: TokenFunction},
		{Start: 6, End: 8, Kind: TokenKeyword},
		{Start: 6, End: 9, Kind: TokenProperty},
		{Start: 10, End: 14, Kind: TokenString},
		{Start: 14, End: 18, Kind: TokenNumber},
		{Start: 18, End: 20, Kind: TokenComment},
		{Start: 20, End: 26, Kind: TokenKeyword},
	}
	// More ordered spans than the inline batch holds.
	for i := 36; i < 46; i++ {
		ct.st.SemanticTokens = append(ct.st.SemanticTokens, SemanticToken{Start: i, End: i + 1, Kind: TokenFunction})
	}
	ct.st.SetInlays([]Inlay{
		{Offset: 3, Text: ": type"},
		{Offset: 8, Text: " hint", Color: style.Hex("#ff0000"), Suffix: true},
		{Offset: 18, Text: " x"},
	})
	ct.st.SetReplacements([]Replacement{
		{Start: 4, End: 6, Text: "x", Color: style.Hex("#00ff00")},
		{Start: 14, End: 17, Text: "y"},
		{Start: 19, End: 20, Content: func(ui.Element, Replacement) {}, Width: 10},
		{Start: 21, End: 22},
	})
	ct.st.SoftWrap = true
	ct.st.WrapColumn = 8
	ct.st.Refresh()
	ct.tt.Frame()
	v := &ct.st.ed.view
	for n := range 2 {
		l := v.line(n)
		var got, want runColors
		v.colorsOf(l, &got)
		for _, tok := range l.toks {
			want.ends = append(want.ends, l.toDisp(tok.End, false))
			want.colors = append(want.colors, v.theme.TokenColor(tok.Kind))
		}
		if v.bracketColors {
			v.rainbowBrackets(l, &want)
		}
		for _, tok := range v.semantic.between(l.start, l.start+len(l.text)) {
			a, b := max(tok.Start-l.start, 0), min(tok.End-l.start, len(l.text))
			if a < b {
				want.overlay(l.toDisp(a, false), l.toDisp(b, false), v.theme.TokenColor(tok.Kind))
			}
		}
		inlays := v.inlaysIn(l.start, l.start+len(l.text))
		for i, sg := range l.segs {
			switch sg.kind {
			case segInlay:
				c := v.theme.LineNumber
				if sg.inlay < len(inlays) && inlays[sg.inlay].color.A != 0 {
					c = inlays[sg.inlay].color
				}
				want.overlay(sg.disp, sg.disp+segLen(l, i), c)
			case segReplace:
				rep := l.reps[sg.rep]
				if rep.Content == nil && segLen(l, i) > 0 {
					c := rep.Color
					if c.A == 0 {
						c = v.theme.TokenColor(kindAt(l.toks, sg.from))
					}
					want.overlay(sg.disp, sg.disp+segLen(l, i), c)
				}
			}
		}
		if !slices.Equal(got.ends, want.ends) || !slices.Equal(got.colors, want.colors) {
			t.Fatalf("line %d: batched colors = %+v, individual overlays = %+v", n, got, want)
		}
	}
}

// A span can add at most two run boundaries. Reusing scratch with
// exactly that room must give the same runs as allocating a fresh pair.
func TestColorOverlayScratch(t *testing.T) {
	r := rand.New(rand.NewPCG(412, 93))
	palette := []style.Color{{}, style.Hex("#ff0000"), style.Hex("#00ff00"), style.Hex("#0000ff")}
	for range 5000 {
		n := r.IntN(90)
		a := runColors{ends: make([]int, n), colors: make([]style.Color, n)}
		end := -r.IntN(3)
		for i := range a.ends {
			end += r.IntN(6)
			a.ends[i] = end
			a.colors[i] = palette[r.IntN(len(palette))]
		}
		count := 1 + r.IntN(16)
		if r.IntN(2) == 0 {
			count = 1
		}
		b := runColors{ends: make([]int, n, n+2*count), colors: make([]style.Color, n, n+2*count)}
		copy(b.ends, a.ends)
		copy(b.colors, a.colors)
		endsBase, colorsBase := &b.ends[:cap(b.ends)][0], &b.colors[:cap(b.colors)][0]
		start := r.IntN(max(end, 1)+10) - 5
		spans := make([]colorSpan, 0, count)
		for range count {
			stop := start + 1 + r.IntN(20)
			spans = append(spans, colorSpan{start, stop, palette[r.IntN(len(palette))]})
			start = stop + r.IntN(4)
		}
		a.overlayAll(spans)
		b.overlayAll(spans)
		if &b.ends[:cap(b.ends)][0] != endsBase || &b.colors[:cap(b.colors)][0] != colorsBase {
			t.Fatal("overlays did not reuse scratch")
		}
		if !slices.Equal(a.ends, b.ends) || !slices.Equal(a.colors, b.colors) {
			t.Fatalf("spans %+v: allocated runs = %+v, reused runs = %+v", spans, a, b)
		}
	}
}

// Scratch passed from one line to the next must show no old run or color.
func TestColorOverlayScratchAcrossLines(t *testing.T) {
	ct := newEditorTest(t, "go", "var abcdefgh = 1234567890\nx")
	ct.st.SemanticTokens = []SemanticToken{
		{Start: 4, End: 7, Kind: TokenFunction},
		{Start: 8, End: 12, Kind: TokenKeyword},
	}
	ct.st.Refresh()
	ct.tt.Frame()
	v := &ct.st.ed.view
	var reused runColors
	reused.ends = make([]int, 0, 64)
	reused.colors = make([]style.Color, 0, 64)
	v.colorsOf(v.line(0), &reused)
	var fresh runColors
	v.colorsOf(v.line(1), &fresh)
	v.colorsOf(v.line(1), &reused)
	if !slices.Equal(reused.ends, fresh.ends) || !slices.Equal(reused.colors, fresh.colors) {
		t.Fatalf("short unannotated line retained runs: got %+v want %+v", reused, fresh)
	}
}
