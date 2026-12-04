package markdown

import (
	"math"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestCodeBlockTabs indents code with tabs of 4 columns by default, as the
// editor does, on every system: without a tab size, a tab is as wide as the
// system's text stack sets it, a single space in a browser.
func TestCodeBlockTabs(t *testing.T) {
	src := "```\nab\n```\n\n```\na b\n```\n\n```\n\tb\n```"
	// At a size where 4 spaces aren't the 28 points of macOS's own stops.
	o := &Options{Theme: &Theme{FontSize: 24}}
	tt := ui.NewTester(func(c *ui.Context) { View(c, src, o) }, 600, 400)
	width := func(s string) float32 {
		r, ok := tt.Find(s)
		if !ok {
			t.Fatalf("no %q in %q", s, tt.Texts())
		}
		return r.W
	}
	space := width("a b") - width("ab")
	letter := width("ab") / 2
	if d := width("\tb") - (4*space + letter); d < -0.5 || d > 0.5 {
		t.Errorf("a tab and a letter are %v wide, want 4 spaces of %v and a letter of %v", width("\tb"), space, letter)
	}
}

func TestCodeBlockTabsCanBeConfiguredAndCopied(t *testing.T) {
	const suffix = "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"
	line := "\t" + suffix
	src := "```js\n" + line + "\n```"
	o := &Options{
		Theme: &Theme{FontSize: 24},
		CodeBlock: func(c *ui.Context, b *CodeBlockView) {
			b.TabSize = 2
			DefaultCodeBlock(c, b)
		},
	}
	var expected float32
	tt := ui.NewTester(func(c *ui.Context) {
		font := DefaultTheme(c.Theme())
		font.FontSize = o.Theme.FontSize
		expected, _ = c.MeasureText(0, ui.Span{
			Text: strings.Repeat(" ", 2) + suffix,
			Font: font.CodeFont,
			Size: font.FontSize * font.CodeSize,
		})
		View(c, src, o)
	}, 1400, 220)
	code, ok := tt.Find(line)
	if !ok {
		t.Fatalf("code did not retain source tabs: %v", tt.Texts())
	}
	if math.Abs(float64(code.W-expected)) > 1 {
		t.Errorf("two-column tab layout width=%v, want %v", code.W, expected)
	}

	tt.ClickAt(code.X+code.W/2, code.Y+code.H/2)
	tt.Command("selectAll")
	tt.Command("copy")
	if got := tt.Clipboard(); got != line {
		t.Fatalf("selected code copied %q, want original %q", got, line)
	}
	if err := tt.Click("Copy code"); err != nil {
		t.Fatal(err)
	}
	if got := tt.Clipboard(); got != line+"\n" {
		t.Fatalf("code button copied %q, want original line", got)
	}
}
