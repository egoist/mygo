package ui

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/internal/platform"
)

func layoutLines(n *node) []string {
	if n.tl == nil {
		return nil
	}
	out := make([]string, len(n.tl.Lines))
	for i, l := range n.tl.Lines {
		out[i] = string(n.tl.Runes[l.Start:l.End])
	}
	return out
}

// TestBreakAllTextAndRichText verifies the opt-in BreakAll wrapping on both
// Text and RichText (spans and inline children), keeping default wrapping
// unchanged (#2786).
func TestBreakAllTextAndRichText(t *testing.T) {
	var measure *node
	coreNewTester(func(c *context) {
		measure = coreText(c, "a").Font("monospace").FontSize(16)
	}, 200, 100)
	char := measure.tl.Width
	width := 5*char + 0.5

	var plainText, breakText, plainRich, breakRich, inlineRich, link, noWrap *node
	coreNewTester(func(c *context) {
		coreColumn(c).Width(width).AlignItems(Start).Children(func() {
			plainText = coreText(c, "ab cdef").Font("monospace").FontSize(16).FillWidth()
			breakText = coreText(c, "ab cdef").Font("monospace").FontSize(16).FillWidth().BreakAll()
			plainRich = coreRichText(c,
				Span{Text: "ab ", Color: RGB(120, 120, 120)},
				Span{Text: "cdef", Weight: 700},
			).Font("monospace").FontSize(16).FillWidth()
			breakRich = coreRichText(c,
				Span{Text: "ab ", Color: RGB(120, 120, 120)},
				Span{Text: "cdef", Weight: 700},
			).Font("monospace").FontSize(16).FillWidth().BreakAll()
			inlineRich = coreRichText(c).Font("monospace").FontSize(16).FillWidth().BreakAll().Children(func() {
				coreText(c, "ab ")
				link = coreLink(c, "cdef", "https://example.com")
			})
			noWrap = coreText(c, "ab cdef").Font("monospace").FontSize(16).FillWidth().NoWrap().BreakAll()
		})
	}, 300, 400)

	if got := layoutLines(plainText); !slices.Equal(got, []string{"ab ", "cdef"}) {
		t.Errorf("default Text lines = %q, want [\"ab \" \"cdef\"]", got)
	}
	if got := layoutLines(breakText); !slices.Equal(got, []string{"ab cd", "ef"}) {
		t.Errorf("BreakAll Text lines = %q, want [\"ab cd\" \"ef\"]", got)
	}
	if !breakText.tl.Params.BreakAll || plainText.tl.Params.BreakAll {
		t.Errorf("Text Params.BreakAll: plain=%v break=%v", plainText.tl.Params.BreakAll, breakText.tl.Params.BreakAll)
	}
	if got := layoutLines(plainRich); !slices.Equal(got, []string{"ab ", "cdef"}) {
		t.Errorf("default RichText lines = %q, want [\"ab \" \"cdef\"]", got)
	}
	if got := layoutLines(breakRich); !slices.Equal(got, []string{"ab cd", "ef"}) {
		t.Errorf("BreakAll RichText lines = %q, want [\"ab cd\" \"ef\"]", got)
	}
	if got := layoutLines(inlineRich); !slices.Equal(got, []string{"ab cd", "ef"}) {
		t.Errorf("BreakAll inline RichText lines = %q, want [\"ab cd\" \"ef\"]", got)
	}
	// The inline Link ("cdef") breaks across both lines so its hit fragments
	// cover both visual lines.
	if len(link.frags) != 2 {
		t.Errorf("inline Link fragments = %d (%+v), want 2", len(link.frags), link.frags)
	}
	if got := layoutLines(noWrap); !slices.Equal(got, []string{"ab cdef"}) {
		t.Errorf("NoWrap+BreakAll lines = %q, want [\"ab cdef\"]", got)
	}

	// Public Element.BreakAll facade works on both Text and RichText.
	NewTester(func(c *Context) {
		Column(c).Width(width).Children(func() {
			Text(c, "ab cdef").Font("monospace").FontSize(16).FillWidth().BreakAll()
			RichText(c, Span{Text: "ab "}, Span{Text: "cdef", Weight: 700}).Font("monospace").FontSize(16).FillWidth().BreakAll()
		})
	}, 200, 200)
}

// TestBreakAllEmojiAndCombining keeps combining sequences and ZWJ/flag/skin-tone
// emoji intact on both Text and RichText even at narrow widths.
func TestBreakAllEmojiAndCombining(t *testing.T) {
	graphemes := []string{"e\u0301", "👩‍👩‍👧", "👨‍💻", "🏳️‍🌈", "x", "🇯🇵", "👍🏽", "a\u0308\u0323"}
	joined := strings.Join(graphemes, "")

	var txt, rich *node
	coreNewTester(func(c *context) {
		coreColumn(c).Width(1).AlignItems(Start).Children(func() {
			txt = coreText(c, joined).FontSize(16).FillWidth().BreakAll()
			rich = coreRichText(c,
				Span{Text: strings.Join(graphemes[:4], "")},
				Span{Text: strings.Join(graphemes[4:], ""), Weight: 700},
			).FontSize(16).FillWidth().BreakAll()
		})
	}, 200, 400)

	if got := layoutLines(txt); !slices.Equal(got, graphemes) {
		t.Errorf("Text graphemes at width 1 = %q, want %q", got, graphemes)
	}
	if got := layoutLines(rich); !slices.Equal(got, graphemes) {
		t.Errorf("RichText graphemes at width 1 = %q, want %q", got, graphemes)
	}
}

// TestBreakAllSelectableCopy verifies that drag-selecting, Cmd+A, and
// double-clicking on BreakAll Text and RichText (both standalone Selectable
// and inside a Selectable container) copy the exact original text.
func TestBreakAllSelectableCopy(t *testing.T) {
	var measure *node
	coreNewTester(func(c *context) {
		measure = coreText(c, "a").Font("monospace").FontSize(16)
	}, 200, 100)
	char := measure.tl.Width
	width := 5*char + 0.5

	cases := []struct {
		name      string
		spans     []Span
		wantLines []string
	}{
		{
			name:      "mid_word_break",
			spans:     []Span{{Text: "ab ", Color: RGB(100, 100, 100)}, {Text: "cdef", Weight: 700}},
			wantLines: []string{"ab cd", "ef"},
		},
		{
			name:      "hanging_space_break",
			spans:     []Span{{Text: "ab cd ", Color: RGB(100, 100, 100)}, {Text: "ef", Weight: 700}},
			wantLines: []string{"ab cd ", "ef"},
		},
		{
			name: "emoji_and_combining",
			spans: []Span{
				{Text: "e\u0301👩‍👩‍👧", Color: RGB(100, 100, 100)},
				{Text: "👨‍💻 /log", Weight: 700},
			},
			wantLines: nil, // font-dependent break count; verify wrap and exact copy
		},
	}

	for _, tc := range cases {
		var full strings.Builder
		for _, sp := range tc.spans {
			full.WriteString(sp.Text)
		}
		want := full.String()

		for _, shared := range []bool{false, true} {
			mode := "standalone"
			if shared {
				mode = "container"
			}
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				var rich *node
				tt := coreNewTester(func(c *context) {
					col := coreColumn(c).Padding(12).Width(width + 24)
					if shared {
						col.Selectable().Children(func() {
							rich = coreRichText(c, tc.spans...).Font("monospace").FontSize(16).FillWidth().BreakAll()
						})
					} else {
						col.Children(func() {
							rich = coreRichText(c, tc.spans...).Font("monospace").FontSize(16).FillWidth().BreakAll().Selectable()
						})
					}
				}, 300, 200)

				if tc.wantLines != nil {
					if got := layoutLines(rich); !slices.Equal(got, tc.wantLines) {
						t.Fatalf("lines = %q, want %q", got, tc.wantLines)
					}
				} else if len(rich.tl.Lines) < 2 {
					t.Fatalf("expected wrapped lines, got %q", layoutLines(rich))
				}

				// Drag from start of line 0 to end of last line and copy.
				x0, y0 := selectableAt(t, tt, want, 0)
				lastLine := rich.tl.Lines[len(rich.tl.Lines)-1]
				x1 := rich.x + rich.contentX() + lastLine.X + lastLine.Width + 4
				y1 := rich.y + rich.contentY() + lastLine.Y + lastLine.Height/2
				tt.Press(x0, y0)
				tt.Move(x1, y1)
				tt.Release(x1, y1)
				tt.Key(Cmd, KeyC)
				if got := tt.Clipboard(); got != want {
					t.Errorf("drag copy = %q, want %q", got, want)
				}

				// Select All + Copy yields the exact original text.
				tt.Key(Cmd, KeyA)
				tt.Key(Cmd, KeyC)
				if got := tt.Clipboard(); got != want {
					t.Errorf("Select All copy = %q, want %q", got, want)
				}
			})
		}
	}

	// Double-click inside a word broken across two visual lines selects the
	// whole original word.
	var rich *node
	tt := coreNewTester(func(c *context) {
		coreColumn(c).Padding(12).Width(width + 24).Children(func() {
			rich = coreRichText(c, Span{Text: "ab cdef"}).Font("monospace").FontSize(16).FillWidth().BreakAll().Selectable()
		})
	}, 300, 200)
	if got := layoutLines(rich); !slices.Equal(got, []string{"ab cd", "ef"}) {
		t.Fatalf("lines = %q", got)
	}
	// Click inside "cd" (rune 3, on line 0); double-click must select "cdef".
	x, y := selectableAt(t, tt, "ab cdef", 3)
	tt.clicks = platform.ClickCounter{}
	tt.ClickAt(x+2, y)
	tt.ClickAt(x+2, y)
	tt.Key(Cmd, KeyC)
	if got := tt.Clipboard(); got != "cdef" {
		t.Errorf("double-click copy on broken word = %q, want \"cdef\"", got)
	}
}

// TestBreakAllMinContent verifies that BreakAll lowers a text element's
// min-content width from its longest word to its widest grapheme.
func TestBreakAllMinContent(t *testing.T) {
	const token = "4f9c2a7e1b3d9e0f"
	var plain, broken *node
	coreNewTester(func(c *context) {
		coreColumn(c).Width(200).Children(func() {
			coreRow(c).Width(60).Children(func() {
				plain = coreText(c, token).Font("monospace").FontSize(16)
			})
			coreRow(c).Width(60).Children(func() {
				broken = coreText(c, token).Font("monospace").FontSize(16).BreakAll()
			})
		})
	}, 300, 200)

	_, plainMin := plain.leafWidths()
	_, brokenMin := broken.leafWidths()
	if brokenMin >= plainMin/4 {
		t.Errorf("BreakAll min-content = %v, default = %v (expected single-grapheme width)", brokenMin, plainMin)
	}
	if broken.w > 60.5 {
		t.Errorf("BreakAll width inside 60 DIP row = %v, want <= 60", broken.w)
	}
	if len(broken.tl.Lines) < 2 {
		t.Errorf("BreakAll wrapped into %d lines, want >= 2", len(broken.tl.Lines))
	}
}

// TestBreakAllLayoutCacheToggle checks that toggling BreakAll between frames
// invalidates the layout cache and rewraps the element.
func TestBreakAllLayoutCacheToggle(t *testing.T) {
	var measure *node
	coreNewTester(func(c *context) {
		measure = coreText(c, "a").Font("monospace").FontSize(16)
	}, 200, 100)
	width := 5*measure.tl.Width + 0.5

	on := false
	var target *node
	tt := coreNewTester(func(c *context) {
		coreColumn(c).Width(width).Children(func() {
			target = coreText(c, "ab cdef").Key("log").Font("monospace").FontSize(16).FillWidth()
			if on {
				target.BreakAll()
			}
		})
	}, 200, 200)

	if got := layoutLines(target); !slices.Equal(got, []string{"ab ", "cdef"}) {
		t.Fatalf("before toggle: %q", got)
	}
	on = true
	tt.Frame()
	if got := layoutLines(target); !slices.Equal(got, []string{"ab cd", "ef"}) {
		t.Errorf("after enabling BreakAll: %q, want [\"ab cd\" \"ef\"]", got)
	}
	on = false
	tt.Frame()
	if got := layoutLines(target); !slices.Equal(got, []string{"ab ", "cdef"}) {
		t.Errorf("after disabling BreakAll: %q, want [\"ab \" \"cdef\"]", got)
	}
}

// TestTextShapeBreakAll checks BreakAll through ShapeRichTextWith / TextShape.
func TestTextShapeBreakAll(t *testing.T) {
	font := Font{Family: "monospace", Size: 16}
	char, _ := ShapeText("a", font, 0).Size()
	width := 5*char + 0.5
	spans := []Span{{Text: "ab "}, {Text: "cdef", Weight: 700}}

	plain := ShapeRichTextWith(spans, font, TextShape{Width: width})
	if ls := plain.Lines(); len(ls) != 2 || ls[0].End != 3 {
		t.Fatalf("default ShapeRichTextWith lines = %+v, want break at 3", ls)
	}
	broken := ShapeRichTextWith(spans, font, TextShape{Width: width, BreakAll: true})
	if ls := broken.Lines(); len(ls) != 2 || ls[0].End != 5 || ls[1].Start != 5 || ls[1].End != 7 {
		t.Errorf("BreakAll ShapeRichTextWith lines = %+v, want [0..5, 5..7]", ls)
	}
}
