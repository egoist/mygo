package parser

import (
	"os"
	"reflect"
	"strings"
	"testing"
	"unsafe"
)

func checkMatchesFresh(t *testing.T, d *Document, ctx string) {
	t.Helper()
	want := New(d.ext)
	want.SetStreaming(d.Streaming())
	want.Set(d.Source())
	if d.HTML() != want.HTML() {
		t.Fatalf("%s: HTML differs\ngot:\n%s\nwant:\n%s", ctx, d.HTML(), want.HTML())
	}
	if d.cut != want.cut || d.restart != want.restart || d.restartAt != want.restartAt || d.tail != want.tail {
		t.Fatalf("%s: boundaries differ: cut=%d/%d restart=%d/%d restartAt=%d/%d tail=%d/%d",
			ctx, d.cut, want.cut, d.restart, want.restart, d.restartAt, want.restartAt, d.tail, want.tail)
	}
	if a, b := zzDump(d), zzDump(want); a != b {
		t.Fatalf("%s: block/inline dump differs\ngot:\n%s\nwant:\n%s", ctx, a, b)
	}
	for i := 1; i < d.Len(); i++ {
		if !reflect.DeepEqual(d.Inlines(i), want.Inlines(i)) {
			t.Fatalf("%s: block %d inlines differ:\ngot:  %#v\nwant: %#v", ctx, i, d.Inlines(i), want.Inlines(i))
		}
	}
	checkInvariants(t, d, ctx)
}

func TestCompactLayoutSizes(t *testing.T) {
	if got := unsafe.Sizeof(Block{}); got > 176 {
		t.Errorf("Block grew to %d bytes (want <= 176)", got)
	}
	if got := unsafe.Sizeof(inode{}); got > 36 {
		t.Errorf("inode grew to %d bytes (want <= 36)", got)
	}
	if got := unsafe.Sizeof(blockState{}); got > 28 {
		t.Errorf("blockState grew to %d bytes (want <= 28)", got)
	}
}

func TestResumeLeafEquivalence(t *testing.T) {
	cases := []struct {
		name string
		ext  Extensions
		src  string
	}{
		{
			name: "paragraphs-various-starts",
			ext:  Default,
			src: strings.Join([]string{
				"Plain ASCII paragraph continuing across words.",
				"**Bold start** with *emphasis* and `code`.",
				"`code start` followed by plain text.",
				"\"Quoted\" and (parenthesized) and 1.5 versions.",
				"-flag and +plus and _under_ and :colon text.",
				"中文段落与 **加粗。**后文混合测试。",
				"***\n",
				"Heading?\n===\n",
				"1. Ordered item\n   continued line\n",
				"* Bullet item\n  **bold continuation**\n",
				"   [foo]: \n      /url  \n           'the title'\n\n[foo]\n",
				"> [!NOTE]\n> Alert body line\n> second line\n",
				"| Col A | Col B |\n| --- | --- |\n| val 1 | val 2 |\n",
			}, "\n\n"),
		},
		{
			name: "atx-headings",
			ext:  Default,
			src:  "# Simple heading\n\n## Trailing spaces   \n\n### Closing hashes ###   \n\n#### Hash not closing ###x\n\n#####   \n\n###### End #",
		},
		{
			name: "fenced-code-blocks",
			ext:  Default,
			src: strings.Join([]string{
				"```go\npackage main\n\nfunc main() {\n\tfmt.Println(\"hello\")\n    ```\n\t// still code\n}\n```",
				"~~~txt\n\n   \nline after blank\n   ~~~\n",
				"  ```py\n  x = 1\n  y = 2\n  ```",
				"```js\r\nconst a = 1;\r\n```\r\n",
				"```go\n   ```",
			}, "\n\n"),
		},
		{
			name: "frontmatter-and-math",
			ext:  Default | ExtDollarMath | ExtFrontmatter,
			src:  "---\ntitle: demo\n---\n\nInline $x^2 + y^2$ and text.\n\n$$\na + b\n$$\n",
		},
		{
			name: "unclosed-frontmatter-then-close",
			ext:  Default | ExtFrontmatter,
			src:  "---\nkey: val\n```go\ncode\n---\n\nAfter.\n",
		},
	}

	for _, tc := range cases {
		for _, stream := range []bool{false, true} {
			for _, step := range []int{1, 2, 3, 4, 7, 17} {
				d := New(tc.ext)
				d.SetStreaming(stream)
				for i := 0; i < len(tc.src); i += step {
					d.Append(tc.src[i:min(i+step, len(tc.src))])
					inlinesAll(d)
					checkMatchesFresh(t, d, tc.name)
				}
				if stream {
					d.SetStreaming(false)
					inlinesAll(d)
					checkMatchesFresh(t, d, tc.name+"/finish")
				}
			}
		}
	}
}

func TestResumeLeafAvoidsReparse(t *testing.T) {
	// Streaming a multi-line fenced code block should not reparse earlier lines.
	d := New(Default)
	d.SetStreaming(true)
	d.Append("```go\n" + strings.Repeat("\tx := 1 // a line of code\n", 200))
	before := d.steps
	for range 20 {
		d.Append("\ty := 2\n")
	}
	if delta := d.steps - before; delta != 0 {
		t.Fatalf("streaming lines into open fenced code block reparsed %d steps", delta)
	}
	checkMatchesFresh(t, d, "code-resume")
	d.Append("```\n")
	d.SetStreaming(false)
	checkMatchesFresh(t, d, "code-close")

	// Streaming characters onto a trailing paragraph starting with **bold**
	// should extend in place without reparsing preceding lines of the paragraph.
	p := New(Default)
	p.SetStreaming(true)
	p.Append(strings.Repeat("earlier line of text\n", 100) + "**Bold** start")
	p.Inlines(1)
	before = p.steps
	p.Append(" more")
	if delta := p.steps - before; delta != 0 {
		t.Fatalf("extending trailing paragraph reparsed %d block steps", delta)
	}
	checkMatchesFresh(t, p, "para-resume")
}

func TestResumeLeafLLMStream(t *testing.T) {
	data, err := os.ReadFile("testdata/llm.md")
	if err != nil {
		t.Fatal(err)
	}
	src := string(data)
	for _, step := range []int{4, 64} {
		d := New(Default)
		d.SetStreaming(true)
		for i := 0; i < len(src); i += step {
			d.Append(src[i:min(i+step, len(src))])
			inlinesAll(d)
		}
		checkMatchesFresh(t, d, "llm-streaming")
		d.SetStreaming(false)
		inlinesAll(d)
		checkMatchesFresh(t, d, "llm-final")
	}
}

func TestEditInPlaceSpliceEquivalence(t *testing.T) {
	base := strings.Join([]string{
		"[a]: /first \"t1\"",
		"[^fn]: first footnote",
		"## Heading one",
		"First paragraph with [a] and [^fn].",
		"> Quoted line 1\n> Quoted line 2 with **bold** and `code`.",
		"Second paragraph.",
		"[a]: /second \"t2\"",
		"[^fn]: second footnote",
		"- item 1\n  continued\n- item 2",
		"| A | B |\n| --- | --- |\n| x\\|y | **z** |",
		"Final paragraph with [a] and [^fn].",
	}, "\n\n")

	type editOp struct {
		name string
		find string
		repl string
	}
	ops := []editOp{
		{"heading-to-para-same-blocks", "## Heading", "##x Heading"},
		{"para-to-heading", "Second paragraph.", "## Second paragraph."},
		{"split-para-shift-pos", "Second paragraph.", "Second\n\nparagraph."},
		{"merge-blocks-shift-neg", "Second paragraph.\n\n", ""},
		{"add-line-segshift-pos", "Second paragraph.", "Second\nline two\nparagraph."},
		{"delete-first-ref-takeover", "[a]: /first \"t1\"", "No longer a def"},
		{"delete-first-fn-takeover", "[^fn]: first footnote", "No longer a footnote"},
		{"add-new-ref-early", "## Heading one", "[newref]: /added\n\n## Heading one"},
		{"edit-tail-no-resync", "Final paragraph with [a] and [^fn].", "Edited end\n\nNew block."},
		{"edit-quoted-multiline", "Quoted line 1", "Edited quote line"},
		{"delete-all", base, ""},
	}

	for _, op := range ops {
		t.Run(op.name, func(t *testing.T) {
			for _, stream := range []bool{false, true} {
				d := New(Default | ExtFootnotes)
				d.SetStreaming(stream)
				d.Set(base)
				inlinesAll(d)
				idx := strings.Index(base, op.find)
				if idx < 0 {
					t.Fatalf("missing %q", op.find)
				}
				d.Edit(idx, idx+len(op.find), op.repl)
				inlinesAll(d)
				checkMatchesFresh(t, d, op.name+"/apply")
				// Revert the edit back to base.
				d.Edit(idx, idx+len(op.repl), op.find)
				inlinesAll(d)
				checkMatchesFresh(t, d, op.name+"/revert")
			}
		})
	}
}

func TestPlainInlineAndCompactInodeEquivalence(t *testing.T) {
	samples := []string{
		"",
		"   \t  ",
		"Simple plain ASCII text without syntax.",
		"words with w and : and - hyphen but not www. or :// or GH-1",
		"visit www.example.com and https://example.com and a@b.com",
		"ping @octocat about #123 and GH-45 and owner/repo#9",
		"escaped \\*stars\\* and \\\\ and \\(unclosed and \\[unclosed",
		"entity &amp; &#35; and trailing space entity&#32;  \nnext line",
		"trailing spaces  \nhard break and soft\nbreak",
		"`code\nspan` and `` `inner` `` and ` a `",
		"[link](/url \"title\") and ![img](/pic) and <https://a.b>",
		"~20~25 and ~~strike~~ and $5 vs $x^2$ and $$a+b$$",
		"unmatched " + strings.Repeat("*a_ ", 64),
		"escaped run " + strings.Repeat(`\*`, 64),
		"escaped email a\\@b.com and real user@example.com in one node",
		"escaped ref \\#1 and real #42 and @dev in one node",
		"   [unclosed link](https://example.com/path",
		"   **unclosed bold and `unclosed code",
		"| a\\|b | plain | **bold** |\n| --- | --- | --- |\n| c\\|d | e | f |",
	}
	exts := []Extensions{0, GFM, Default, Default | ExtDollarMath}
	for _, ext := range exts {
		for _, stream := range []bool{false, true} {
			for _, src := range samples {
				d := New(ext)
				d.SetStreaming(stream)
				d.Set(src)
				inlinesAll(d)
				checkInvariants(t, d, src)
				// For every block that qualifies for isPlainInline, verify the fast
				// path produces byte-identical Inline slices to the full inlineParser.
				for i := 1; i < d.Len(); i++ {
					b := d.Block(i)
					if b.Kind != Paragraph && b.Kind != Heading && b.Kind != TableCell {
						continue
					}
					text, textS := d.contentOf(i)
					a, end := 0, len(text)
					for a < end && (text[a] == ' ' || text[a] == '\t' || text[a] == '\n') {
						a++
					}
					for end > a && (text[end-1] == ' ' || text[end-1] == '\t' || text[end-1] == '\n') {
						end--
					}
					s := text[a:end]
					heal := stream && i == d.tail
					if len(s) == 0 || !isPlainInline(s, ext, heal) {
						continue
					}
					var ref inlineParser
					ref.d, ref.ext, ref.hide = d, ext, -1
					hf := len(s)
					built := false
					if heal {
						s, hf, built = ref.heal(s)
					}
					if !built {
						ref.run(s)
					}
					wantInl := ref.flatten(d, i, a, textS, hf, false)
					if !reflect.DeepEqual(d.Inlines(i), wantInl) {
						t.Fatalf("ext=%b stream=%v src=%q block %d: plain fast path %#v != full parser %#v", ext, stream, src, i, d.Inlines(i), wantInl)
					}
				}
			}
		}
	}
}
