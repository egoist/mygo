package markdown

import (
	"runtime"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

func TestViewSoftBreakLayout(t *testing.T) {
	const src = "First line\nSecond line\n\nAnother paragraph"
	var o Options
	tt := ui.NewTester(func(c *ui.Context) { View(c, src, &o) }, 500, 300)
	find := func(tt *ui.Tester, text string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(text)
		if !ok {
			t.Fatalf("no %q in %q", text, tt.Texts())
		}
		return r
	}
	folded := find(tt, "First line Second line")
	o.PreserveSoftBreaks = true
	tt.Frame()
	p := find(tt, "First line\nSecond line")
	next := find(tt, "Another paragraph")
	if p.H <= folded.H {
		t.Errorf("preserved height %v, folded height %v", p.H, folded.H)
	}
	// The canvas-free text engine used by Node.js does not wrap.
	if runtime.GOOS != "js" {
		wrapped := ui.NewTester(func(c *ui.Context) {
			th := DefaultTheme(c.Theme())
			first, _ := c.MeasureText(0, ui.Span{Text: "First line", Font: th.Font, Size: th.FontSize})
			second, _ := c.MeasureText(0, ui.Span{Text: "Second line", Font: th.Font, Size: th.FontSize})
			View(c, "First line Second line", nil).Width(max(first, second) + 2)
		}, 500, 300)
		if w := find(wrapped, "First line Second line"); p.H != w.H {
			t.Errorf("preserved height %v, wrapped height %v", p.H, w.H)
		}
	}
	hard := ui.NewTester(func(c *ui.Context) {
		View(c, "First line  \nSecond line\n\nAnother paragraph", nil)
	}, 500, 300)
	if h := find(hard, "Another paragraph"); next.Y <= p.Y+p.H || next.Y != h.Y {
		t.Errorf("next paragraph starts at %v after preserved breaks, %v after a hard break", next.Y, h.Y)
	}

	// Drag across two lines without selecting the neighboring paragraph.
	fromY, toY := p.Y+p.H/4, p.Y+3*p.H/4
	tt.Press(p.X+1, fromY)
	tt.Move(p.X+p.W-1, toY)
	tt.Release(p.X+p.W-1, toY)
	tt.Command("copy")
	if text, html, md := copied(t, tt); text != "First line\nSecond line" ||
		md != text || !strings.Contains(html, "<p>First line<br />\nSecond line</p>") {
		t.Errorf("copied text %q, HTML %q, Markdown %q", text, html, md)
	}

	o.PreserveSoftBreaks = false
	tt.Frame()
	if r := find(tt, "First line Second line"); r != folded {
		t.Errorf("reverting the option gave %v, want %v", r, folded)
	}
}

func TestViewSoftBreakCopy(t *testing.T) {
	const src = "Plain\ntext  \nhard break\n\n- List\n  continuation\n\n> *Quote\n> continuation*\n\n" +
		"```\none\ntwo\n```\n\nInline `code\nspan`"
	o := Options{PreserveSoftBreaks: true}
	tt := ui.NewTester(func(c *ui.Context) { View(c, src, &o) }, 500, 600)
	for _, s := range []string{"Plain\ntext\nhard break", "List\ncontinuation", "Quote\ncontinuation", "Inline code span"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	p, ok := tt.Find("Plain\ntext\nhard break")
	if !ok {
		t.Fatal("no first paragraph")
	}
	tt.ClickAt(p.X+2, p.Y+p.H/6)
	tt.Command("selectAll")
	tt.Command("copy")
	text, html, md := copied(t, tt)
	const wantText = "Plain\ntext\nhard break\n\nList\ncontinuation\n\nQuote\ncontinuation\n\none\ntwo\n\nInline code span"
	if text != wantText {
		t.Errorf("copied text %q, want %q", text, wantText)
	}
	for _, s := range []string{
		"<p>Plain<br />\ntext<br />\nhard break</p>",
		"<li>List<br />\ncontinuation</li>",
		"<p><em>Quote<br />\ncontinuation</em></p>",
		"<p>Inline <code>code span</code></p>",
		"<pre><code>one\ntwo\n</code></pre>",
	} {
		if !strings.Contains(html, s) {
			t.Errorf("copied HTML %q, missing %q", html, s)
		}
	}
	if md != src {
		t.Errorf("copied Markdown %q, want %q", md, src)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyC)
	if got := tt.Clipboard(); got != src {
		t.Errorf("Copy as Markdown copied %q, want %q", got, src)
	}
}

func TestStreamSoftBreaks(t *testing.T) {
	o := Options{PreserveSoftBreaks: true, Reveal: &Reveal{Unit: AtOnce}}
	src, done := "First", false
	tt := ui.NewTester(func(c *ui.Context) {
		if done {
			View(c, src, &o)
		} else {
			Stream(c, src, &o)
		}
	}, 500, 300)
	src += "\nSecond"
	tt.Frame()
	p, ok := tt.Find(src)
	if !ok {
		t.Fatalf("no %q in %q", src, tt.Texts())
	}
	tt.ClickAt(p.X+2, p.Y+p.H/4)
	tt.Command("selectAll")
	src += "\nThird"
	tt.Frame()
	done = true
	tt.Frame()
	if _, ok := tt.Find(src); !ok {
		t.Fatalf("no %q in %q after switching to View", src, tt.Texts())
	}
	tt.Command("copy")
	if text, html, md := copied(t, tt); text != "First\nSecond" ||
		md != text || !strings.Contains(html, "<p>First<br />\nSecond</p>") {
		t.Errorf("copied previous selection as text %q, HTML %q, Markdown %q", text, html, md)
	}
}

func TestSharedViewSoftBreakCopy(t *testing.T) {
	const src = "Outer\nfirst\n\n> replaced quote\n\nOuter\nlast"
	const innerSrc = "Nested\nparagraph"
	inner := Options{ShareSelection: true, PreserveSoftBreaks: true}
	outer := Options{Block: func(c *ui.Context, d *parser.Document, i int) bool {
		if d.Block(i).Kind != parser.Quote {
			return false
		}
		View(c, innerSrc, &inner)
		return true
	}}
	tt := ui.NewTester(func(c *ui.Context) { View(c, src, &outer) }, 500, 300)
	if err := tt.Click("Outer first"); err != nil {
		t.Fatal(err)
	}
	tt.Command("selectAll")
	tt.Command("copy")
	text, html, md := copied(t, tt)
	if want := "Outer first\nNested\nparagraph\n\nOuter last"; text != want {
		t.Errorf("copied text %q, want %q", text, want)
	}
	if want := "<meta charset=\"utf-8\"><p>Outer\nfirst</p>\n<p>Nested<br />\nparagraph</p>\n<p>Outer\nlast</p>\n"; html != want {
		t.Errorf("copied HTML %q, want %q", html, want)
	}
	if want := "Outer\nfirst\n\nNested\nparagraph\n\nOuter\nlast"; md != want {
		t.Errorf("copied Markdown %q, want %q", md, want)
	}
}
