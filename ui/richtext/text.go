package richtext

import (
	"iter"
	"strings"
	"sync/atomic"
	"unicode/utf8"

	"github.com/egoist/mygo/internal/rope"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Text is text whose runs have attributes of their own, in
// paragraphs that have a style of their own: what an Editor edits,
// as Foundation's AttributedString is what SwiftUI's TextEditor edits. It
// is a value: methods return a new text and leave the one they are called
// on as it was, sharing what did not change with it, so that keeping a
// version (for undo, to save it later, to compare) costs a pointer, and a
// version can be read from any goroutine while others are made. The zero
// value is the empty text.
//
// Offsets count runes, newlines included, as Element.TextSelection does.
// Paragraphs end at newlines; the style of a paragraph and the attributes
// of its newline belong to it, as in word processors, so that an empty
// paragraph remembers the attributes typing gets there. Runs are kept as
// long as they can be: neighbors with the same attributes are one run.
type Text struct {
	text  *rope.Node
	paras *seq[richPara]
	// blocks counts the paragraphs that are blocks: an attachment alone
	// in a paragraph, with an element to build. An editor of a text
	// without any pays no walk of it to find them.
	blocks int
}

// Attributes are the attributes of a run of an Text. What
// they leave zero takes the style of the editor showing the text (its
// font, size and color), and Italic, Underline, Strikethrough and Code only
// turn those on. They are comparable: runs with equal attributes are one.
type Attributes struct {
	// Font is a family, as for Element.Font.
	Font string
	// Size is in DIPs.
	Size float32
	// Weight goes from 100 (thin) to 900 (black): 700 is bold.
	Weight        int
	Italic        bool
	Underline     bool
	Strikethrough bool
	// Color colors the text, Background highlights it.
	Color, Background style.Color
	// Code shows inline code, in the editor's monospaced font. Typing at
	// its edges does not continue it.
	Code bool
	// Link is a URL the run links to. Typing at its edges does not
	// continue it, as in NSTextView.
	Link string
	// Tag is the app's own mark over the run, as a mention or a comment's
	// ID: typing at its edges does not continue it, and the app styles it
	// with EditorOptions.TagStyle.
	Tag string
	// Attachment is what an object replacement character (U+FFFC) shows:
	// an image, or a drawing of the app's, inside the line. Only that
	// character takes it.
	Attachment *Attachment
}

// Bold reports whether the run is bold: its weight is 600 or more.
func (a Attributes) Bold() bool { return a.Weight >= 600 }

// extending returns the attributes typing right after a run with a
// continues: links, code, tags and attachments hold only what they hold,
// as NSTextView and the expand rules of Peritext and Loro leave them;
// every other attribute of a text run carries on to what is typed after it.
func (a Attributes) extending() Attributes {
	if a.Attachment != nil {
		return Attributes{}
	}
	a.Link, a.Code, a.Tag = "", false, ""
	return a
}

// Attachment is an object inside an Text, as an image in a note:
// one object replacement character (U+FFFC) whose Attributes hold it,
// which the editor lays out as a box of its size inside the line, on the
// baseline, and selects, copies and deletes as one character.
type Attachment struct {
	// Image is drawn in the box, unless Draw draws it.
	Image ui.ImageSource
	// Width and Height are the size of the box in DIPs; zero takes the
	// image's size. A box wider than the editor is scaled down to fit.
	Width, Height float32
	// Name describes the attachment to assistive technology, and stands
	// for it in plain text: an image's alternative text, a file's name.
	Name string
	// URL is where the attachment comes from, as a file's or an image's,
	// which HTML and Markdown write for it.
	URL string
	// Draw draws the attachment in r, instead of Image, as an app's chip
	// for a mention or a file.
	Draw func(p *ui.Painter, r ui.Rect)
	// Element makes what the attachment shows, as a block of its own:
	// the paragraph the attachment is alone in shows the element instead
	// of a line of text, as wide as the text is and as high as the
	// element is, as a card or a chart of the app's. The editor makes it
	// once as the paragraph comes into view, width the text's width then,
	// and keeps it while the paragraph shows; the text below it moves as
	// it is high.
	//
	// An attachment that is not alone in its paragraph is shown as an
	// image or a drawing is, and its element is not made.
	Element func(width float32) ui.Element
	// KeepBuilt makes the element whether the paragraph is in view or
	// not, and keeps it: an element that keeps state, as a video playing
	// or a form half filled, keeps it while the text is scrolled away,
	// and its height, and the text comes back to it as it was. The
	// editor makes the elements of the paragraphs in view anyway.
	KeepBuilt bool
	// Data is the app's.
	Data any
}

// size returns the size of the box of the attachment.
func (a *Attachment) size() (w, h float32) {
	w, h = a.Width, a.Height
	if a.Image != nil && (w <= 0 || h <= 0) {
		iw, ih := imageSize(a.Image)
		switch {
		case w <= 0 && h <= 0:
			w, h = iw, ih
		case w <= 0 && ih > 0:
			w = h * iw / ih
		case h <= 0 && iw > 0:
			h = w * ih / iw
		}
	}
	return max(w, 1), max(h, 1)
}

// imageSize returns the size of an image in DIPs.
func imageSize(src ui.ImageSource) (float32, float32) {
	switch x := src.(type) {
	case *ui.Bitmap:
		w, h := x.Size()
		return float32(w), float32(h)
	case *ui.SVG:
		return x.Size()
	}
	return 0, 0
}

// ObjectReplacement is the character an Attachment takes in a text.
const ObjectReplacement = '￼'

// LineSeparator is the rune of a line break within a paragraph, as
// Shift+Enter makes in a word processor and Markdown's hard line break:
// one Paragraph holds the lines around it, and layout breaks the line
// there. PlainText and the clipboard write it as "\n", HTML as <br>, RTF
// as \line, and Markdown as a line break.
const LineSeparator = '\u2028'

// ListKind is what a paragraph is an item of.
type ListKind uint8

const (
	NoList ListKind = iota
	// Bullets is an unordered list.
	Bullets
	// Numbers is an ordered list, numbered from 1 among the items of one
	// level next to each other.
	Numbers
	// Tasks is a checklist, whose items are Checked or not.
	Tasks
)

// normalized returns the style with its levels in range, as text pasted
// or loaded may have any.
func (s ParagraphStyle) normalized() ParagraphStyle {
	s.Heading = max(0, min(s.Heading, 6))
	s.Indent = max(0, min(s.Indent, maxIndent))
	if s.List > Tasks {
		s.List = NoList
	}
	if s.List != Tasks {
		s.Checked = false
	}
	if s.Align > AlignEnd {
		s.Align = AlignStart
	}
	if s.Row > BodyRow {
		s.Row = NoRow
	}
	if s.Row != NoRow {
		// A row is a row, nothing else: a heading's or an item's style
		// goes, as a cell can't be one.
		s.Heading, s.List, s.Checked, s.CodeBlock = 0, NoList, false, false
	} else {
		s.Columns = ""
	}
	if !s.CodeBlock {
		s.CodeInfo = ""
	}
	return s
}

// Alignment is how a paragraph's lines align.
type Alignment uint8

const (
	AlignStart Alignment = iota
	AlignCenter
	AlignEnd
)

// ParagraphStyle is the style of a paragraph of an Text: what it
// is (a heading, an item of a list, a quote, a block of code) and how its
// lines align. Lists are flat, as in Quill and Automerge: an item's Indent
// is its level, and items next to each other make a list.
type ParagraphStyle struct {
	// Heading is the level of a heading, from 1, or 0 for a body
	// paragraph.
	Heading int      `json:"heading,omitempty"`
	List    ListKind `json:"list,omitempty"`
	// Checked marks a task done.
	Checked bool `json:"checked,omitempty"`
	// Indent is how many levels the paragraph is indented: the level of a
	// list's item, from 0.
	Indent int `json:"indent,omitempty"`
	// Align aligns its lines: AlignStart (the default), AlignCenter or
	// AlignEnd.
	Align Alignment `json:"align,omitempty"`
	// Quote and CodeBlock show the paragraph as a quotation, or as code in
	// the monospaced font, its spaces kept.
	Quote bool `json:"quote,omitempty"`
	// QuoteDepth is the number of nested quotations when Quote is true.
	// Zero and one both mean one quotation, for existing documents. It is
	// independent of Indent, which remains the nesting level of a list item.
	QuoteDepth int  `json:"quoteDepth,omitempty"`
	CodeBlock  bool `json:"codeBlock,omitempty"`
	// CodeInfo is a block of code's info string, its language first: go
	// in Markdown's ```go, which Markdown writes after the opening fence
	// and HTML as the class language-go of its code. Paragraphs of code
	// next to each other with the same CodeInfo, at the same depth of
	// quotation and indentation, are one block.
	CodeInfo string `json:"codeInfo,omitempty"`
	// Row makes the paragraph a row of a table, its cells apart by tabs
	// (U+0009), a cell's lines by line separators (U+2028): a HeaderRow
	// starts a table, and the BodyRows right after it are its rows, as
	// paragraphs of code next to each other are one block. The header's
	// text shows bold without being bold.
	Row TableRow `json:"row,omitempty"`
	// Columns aligns a row's table's columns, a letter each, as a
	// Markdown table's delimiter row: 'l', 'c', 'r', or '-' for none. Its
	// length is how many columns the table has. Every row holds it.
	Columns string `json:"columns,omitempty"`
	// ID is the app's name for the paragraph, the key of what it keeps
	// about it, which the editor does not show. It stays with the
	// paragraph's text as it is edited (see Text.Replace): a paragraph
	// split keeps it in its first half (the second when split at its
	// start), paragraphs joined keep the first's, and the paragraphs an
	// edit makes have none, unless the document names them
	// (Document.IdentifyParagraphs). Undo brings it
	// back with the text, JSON saves it, and the clipboard, Markdown,
	// HTML and RTF leave it out.
	ID string `json:"id,omitempty"`
}

// quoteDepth is the effective quotation nesting of a paragraph.
func (s ParagraphStyle) quoteDepth() int {
	if !s.Quote {
		return 0
	}
	return max(1, s.QuoteDepth)
}

// Run is a run of text with its attributes.
type Run struct {
	Text       string
	Attributes Attributes
}

// Paragraph is a paragraph of an Text: its style and its runs,
// without its newline.
type Paragraph struct {
	Style ParagraphStyle
	Runs  []Run
}

// richPara is a paragraph of an Text. Its runs hold its runes
// and, last, its end: its newline, or for the last paragraph the end of the
// text, whose attributes are those typing gets in an empty paragraph. They
// are as long as they can be, none empty: n+1 runes in all.
type richPara struct {
	id    uint64
	style ParagraphStyle
	n     int // runes, without the end
	// runs are in a sequence weighed by their runes, so that an edit in a
	// paragraph of many runs, or finding the run of a rune, costs the path
	// to it rather than all of them.
	runs *seq[attrRun]
}

type attrRun struct {
	n int
	a Attributes
}

// weight is the run's runes, by which a paragraph's runs are found.
func (r *attrRun) weight() int { return r.n }

// paraIDs numbers the paragraphs of every text, so that a paragraph keeps
// its identity as the text changes around it, for layouts and, one day,
// collaboration.
var paraIDs atomic.Uint64

func newPara(style ParagraphStyle, runs []attrRun) richPara {
	r := seqBuild(runs)
	return richPara{id: paraIDs.Add(1), style: style.normalized(), n: seqWeight(r) - 1, runs: r}
}

// runLeafSlab allocates single-leaf seq[attrRun] nodes from bounded slabs so
// multi-paragraph builds avoid one heap allocation per paragraph while keeping
// each slab small.
type runLeafSlab struct {
	nodes []seq[attrRun]
}

func (s *runLeafSlab) make(runs []attrRun, weight, rem int) *seq[attrRun] {
	if len(runs) == 0 {
		return nil
	}
	if len(runs) > seqChunk {
		return seqBuild(runs)
	}
	if len(s.nodes) == cap(s.nodes) {
		var next int
		if rem > 0 {
			next = min(rem, 128)
		} else {
			next = min(max(cap(s.nodes)*2, 16), 128)
		}
		s.nodes = make([]seq[attrRun], 0, next)
	}
	runs = runs[:len(runs):len(runs)]
	s.nodes = append(s.nodes, seq[attrRun]{items: runs, n: len(runs), height: 1, w: weight})
	return &s.nodes[len(s.nodes)-1]
}

// emptyParas is the paragraph of the empty text.
var emptyParas = seqLeaf([]richPara{{runs: seqLeaf([]attrRun{{n: 1}})}})

func (t Text) seq() *seq[richPara] {
	if t.paras == nil {
		return emptyParas
	}
	return t.paras
}

// NewText returns s as an Text, without attributes.
func NewText(s string) Text {
	return TextOf(Paragraph{Runs: []Run{{Text: s}}})
}

// TextOf returns an Text of paragraphs. A newline in a
// run starts another paragraph of the same style, without its ID.
//
//	ui.TextOf(
//		ui.Paragraph{Style: ui.ParagraphStyle{Heading: 1}, Runs: []ui.Run{{Text: "Groceries"}}},
//		ui.Paragraph{Style: ui.ParagraphStyle{List: ui.Tasks}, Runs: []ui.Run{{Text: "Milk"}}},
//	)
func TextOf(paragraphs ...Paragraph) Text {
	if len(paragraphs) == 0 {
		return Text{}
	}
	// Build the rope's input once. A run's newlines are already
	// in its text, but also need entries in the paragraph sequence.
	n, size, runHint := len(paragraphs), len(paragraphs)-1, 0
	for i := range paragraphs {
		runs := paragraphs[i].Runs
		if len(runs) == 0 {
			runHint++
			continue
		}
		runHint += len(runs)
		if last := runs[len(runs)-1].Attributes; last != last.extending() {
			runHint++
		}
		for j := range runs {
			s := runs[j].Text
			size += len(s)
			if nl := strings.Count(s, "\n"); nl > 0 {
				n += nl
				runHint += nl
			}
		}
	}
	single := len(paragraphs) == 1 && len(paragraphs[0].Runs) == 1
	// Fast path for a single plain run (such as NewText): each paragraph has a
	// single attrRun merging its text with its trailing newline.
	if single && paragraphs[0].Runs[0].Attributes == (Attributes{}) {
		s := paragraphs[0].Runs[0].Text
		st := paragraphs[0].Style
		if st != (ParagraphStyle{}) {
			st = st.normalized()
		}
		paras := make([]richPara, 0, n)
		baseID := paraIDs.Add(uint64(n)) - uint64(n)
		slab := make([]attrRun, 0, min(n, slabRuns))
		var runNodes runLeafSlab
		ascii := rope.CountRunes(s) == len(s)
		for idx, rest := 0, s; ; idx++ {
			line, after, more := strings.Cut(rest, "\n")
			rn := len(line)
			if !ascii {
				rn = rope.CountRunes(line)
			}
			if len(slab) == cap(slab) {
				slab = make([]attrRun, 0, min(n-idx, slabRuns))
			}
			from := len(slab)
			slab = append(slab, attrRun{n: rn + 1})
			paras = append(paras, richPara{
				id:    baseID + uint64(idx+1),
				style: st,
				n:     rn,
				runs:  runNodes.make(slab[from:from+1:from+1], rn+1, n-idx),
			})
			if !more {
				break
			}
			st.ID = ""
			rest = after
		}
		return Text{text: rope.Build(s), paras: seqBuild(paras)}
	}
	var content strings.Builder
	// A single run is already contiguous. The rope copies its leaves.
	if !single {
		content.Grow(size)
	}
	hasNewlines := n > len(paragraphs)
	hasAttachment := false
	paras := make([]richPara, 0, n)
	baseID := paraIDs.Add(uint64(n)) - uint64(n)
	remRuns := runHint
	slab := make([]attrRun, 0, min(remRuns, slabRuns))
	var runNodes runLeafSlab
	from := 0
	appendToSlab := func(r attrRun) {
		if r.n <= 0 {
			return
		}
		if k := len(slab) - 1; k >= from && slab[k].a == r.a && r.a.Attachment == nil {
			slab[k].n += r.n
			return
		}
		if len(slab) == cap(slab) {
			open := slab[from:]
			grow := min(max(cap(slab)*2, 16), slabRuns)
			if remRuns > 0 {
				grow = min(remRuns+len(open), slabRuns)
			}
			fresh := make([]attrRun, 0, max(grow, 2*(len(open)+1)))
			slab = append(fresh, open...)
			from = 0
		}
		slab = append(slab, r)
		if remRuns > 0 {
			remRuns--
		}
	}
	finish := func(style ParagraphStyle, last Attributes, rn int) {
		appendToSlab(attrRun{1, last.extending()})
		runs := slab[from:len(slab):len(slab)]
		from = len(slab)
		if style != (ParagraphStyle{}) {
			style = style.normalized()
		}
		paras = append(paras, richPara{
			id:    baseID + uint64(len(paras)+1),
			style: style,
			n:     rn,
			runs:  runNodes.make(runs, rn+1, n-len(paras)),
		})
	}
	for i := range paragraphs {
		p := &paragraphs[i]
		if i != 0 {
			content.WriteByte('\n')
		}
		var last Attributes
		rn := 0
		st := p.Style
		for j := range p.Runs {
			r := &p.Runs[j]
			last = r.Attributes
			if r.Attributes.Attachment != nil {
				hasAttachment = true
			}
			if !single {
				content.WriteString(r.Text)
			}
			for rest := r.Text; ; {
				part, after, more := rest, "", false
				if hasNewlines {
					part, after, more = strings.Cut(rest, "\n")
				}
				if part != "" {
					if r.Attributes.Attachment == nil {
						cnt := rope.CountRunes(part)
						rn += cnt
						appendToSlab(attrRun{cnt, r.Attributes})
					} else {
						plain := r.Attributes
						plain.Attachment = nil
						for _, ch := range part {
							rn++
							if ch == ObjectReplacement {
								appendToSlab(attrRun{1, r.Attributes})
							} else {
								appendToSlab(attrRun{1, plain})
							}
						}
					}
				}
				if !more {
					break
				}
				finish(st, r.Attributes, rn)
				rn = 0
				rest = after
				st.ID = ""
			}
		}
		finish(st, last, rn)
	}
	body := content.String()
	if single {
		body = paragraphs[0].Runs[0].Text
	}
	blocks := 0
	if hasAttachment {
		blocks = countBlocks(paras)
	}
	return Text{text: rope.Build(body), paras: seqBuild(paras), blocks: blocks}
}

// appendRuns appends the runs of s with attributes a: an object
// replacement character is a run of its own, where a holds an attachment,
// which no other rune takes.
func appendRuns(runs []attrRun, s string, a Attributes) []attrRun {
	if s == "" {
		return runs
	}
	if a.Attachment == nil {
		return appendRun(runs, attrRun{rope.CountRunes(s), a})
	}
	plain := a
	plain.Attachment = nil
	for _, r := range s {
		if r == ObjectReplacement {
			runs = appendRun(runs, attrRun{1, a})
		} else {
			runs = appendRun(runs, attrRun{1, plain})
		}
	}
	return runs
}

// appendRun appends r, joining it to the last run when they have the same
// attributes: runs holding an attachment are never joined.
func appendRun(runs []attrRun, r attrRun) []attrRun {
	if r.n <= 0 {
		return runs
	}
	if k := len(runs) - 1; k >= 0 && runs[k].a == r.a && r.a.Attachment == nil {
		runs[k].n += r.n
		return runs
	}
	return append(runs, r)
}

// eachRun returns the runs of s, in order.
func eachRun(s *seq[attrRun]) iter.Seq[*attrRun] {
	return func(yield func(*attrRun) bool) {
		if s != nil && s.left == nil {
			// One leaf, as most paragraphs' runs are: its items alone.
			for i := range s.items {
				if !yield(&s.items[i]) {
					return
				}
			}
			return
		}
		seqEach(s, 0, func(_ int, r *attrRun) bool { return yield(r) })
	}
}

// splitRunsAt splits s at rune off into the runs before it and those from
// it. A run off falls in is split into two new leaves, so that the texts
// sharing the leaf it was in keep it.
func splitRunsAt(s *seq[attrRun], off int) (left, right *seq[attrRun]) {
	if off <= 0 {
		return nil, s
	}
	if off >= seqWeight(s) {
		return s, nil
	}
	if s.left == nil {
		items := s.items
		at := 0
		i := 0
		for i < len(items) && at+items[i].n <= off {
			at += items[i].n
			i++
		}
		if n := off - at; n > 0 {
			r := items[i]
			lItems := make([]attrRun, i+1)
			copy(lItems, items[:i])
			lItems[i] = attrRun{n, r.a}
			rItems := make([]attrRun, len(items)-i)
			rItems[0] = attrRun{r.n - n, r.a}
			copy(rItems[1:], items[i+1:])
			return seqLeafWeighted(lItems, off), seqLeafWeighted(rItems, s.w-off)
		}
		return seqLeafWeighted(items[:i:i], off), seqLeafWeighted(items[i:len(items):len(items)], s.w-off)
	}
	i, at, r := seqLocate(s, off+1)
	left, rest := seqSplit(s, i)
	if n := off - at; n > 0 {
		_, next := seqSplit(rest, 1)
		return seqJoin(left, seqLeafWeighted([]attrRun{{n, r.a}}, n)), seqJoin(seqLeafWeighted([]attrRun{{r.n - n, r.a}}, r.n-n), next)
	}
	return left, rest
}

// joinRuns returns the runs of a then b, the runs where they meet one
// when they have the same attributes and no attachment, as appendRun
// joins them.
func joinRuns(a, b *seq[attrRun]) *seq[attrRun] {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	last, first := runLast(a), runFirst(b)
	if last.a != first.a || first.a.Attachment != nil {
		return seqJoin(a, b)
	}
	if a.left == nil && b.left == nil && a.n+b.n-1 <= seqChunk {
		items := make([]attrRun, a.n+b.n-1)
		copy(items, a.items)
		items[a.n-1].n += first.n
		copy(items[a.n:], b.items[1:])
		return seqLeafWeighted(items, a.w+b.w)
	}
	merged := attrRun{last.n + first.n, last.a}
	a2 := seqSet(a, a.n-1, merged)
	if b.n == 1 {
		return a2
	}
	var b2 *seq[attrRun]
	if b.left == nil {
		b2 = seqLeafWeighted(b.items[1:len(b.items):len(b.items)], b.w-first.n)
	} else {
		_, b2 = seqSplit(b, 1)
	}
	return seqJoin(a2, b2)
}

// sliceRuns returns the runs of s from rune from up to rune to.
func sliceRuns(s *seq[attrRun], from, to int) *seq[attrRun] {
	from = max(from, 0)
	if from >= to || s == nil {
		return nil
	}
	if from == 0 && to >= s.w {
		return s
	}
	if s.left == nil {
		items := s.items
		to = min(to, s.w)
		if from >= to {
			return nil
		}
		off := 0
		i := 0
		for i < len(items) && off+items[i].n <= from {
			off += items[i].n
			i++
		}
		startIdx := i
		startTrim := from - off
		endOff := off
		j := i
		for j < len(items) && endOff+items[j].n < to {
			endOff += items[j].n
			j++
		}
		if j >= len(items) {
			j = len(items) - 1
		}
		endKeep := to - endOff
		if startTrim == 0 && endKeep == items[j].n {
			return seqLeafWeighted(items[startIdx:j+1:j+1], to-from)
		}
		cnt := j - startIdx + 1
		out := make([]attrRun, cnt)
		if cnt == 1 {
			out[0] = attrRun{to - from, items[startIdx].a}
		} else {
			out[0] = attrRun{items[startIdx].n - startTrim, items[startIdx].a}
			copy(out[1:cnt-1], items[startIdx+1:j])
			out[cnt-1] = attrRun{endKeep, items[j].a}
		}
		return seqLeafWeighted(out, to-from)
	}
	_, rest := splitRunsAt(s, from)
	mid, _ := splitRunsAt(rest, to-from)
	return mid
}

// prevLeafLast returns the last run of the leaf immediately preceding the leaf
// reached along path[0..depth-1]. Returns zero and false when at the leftmost leaf.
func prevLeafLast(path *[64]*seq[attrRun], wentLeft *[64]bool, depth int) (attrRun, bool) {
	for d := depth - 1; d >= 0; d-- {
		if !wentLeft[d] {
			return runLast(path[d].left), true
		}
	}
	return attrRun{}, false
}

// nextLeafFirst returns the first run of the leaf immediately following the leaf
// reached along path[0..depth-1]. Returns zero and false when at the rightmost leaf.
func nextLeafFirst(path *[64]*seq[attrRun], wentLeft *[64]bool, depth int) (attrRun, bool) {
	for d := depth - 1; d >= 0; d-- {
		if wentLeft[d] {
			return runFirst(path[d].right), true
		}
	}
	return attrRun{}, false
}

// rebuildRunPath replaces the leaf at path[depth-1] with newItems (weight newW)
// using a single contiguous node slice for the root-to-leaf path.
func rebuildRunPath(path *[64]*seq[attrRun], wentLeft *[64]bool, depth int, newItems []attrRun, newW int) *seq[attrRun] {
	nodes := make([]seq[attrRun], depth+1)
	child := &nodes[depth]
	*child = seq[attrRun]{items: newItems, n: len(newItems), height: 1, w: newW}
	for d := depth - 1; d >= 0; d-- {
		p := path[d]
		node := &nodes[d]
		if wentLeft[d] {
			*node = seq[attrRun]{left: child, right: p.right, n: child.n + p.right.n, height: p.height, w: child.w + p.right.w}
		} else {
			*node = seq[attrRun]{left: p.left, right: child, n: p.left.n + child.n, height: p.height, w: p.left.w + child.w}
		}
		child = node
	}
	return child
}

// spliceRunsSlice splices ins in place of rune range [from, to) of src into dst,
// coalescing adjacent equal non-attachment runs.
func spliceRunsSlice(src []attrRun, from, to int, ins []attrRun, dst []attrRun) []attrRun {
	emit := func(r attrRun) {
		if r.n <= 0 {
			return
		}
		if k := len(dst) - 1; k >= 0 && dst[k].a == r.a && r.a.Attachment == nil {
			dst[k].n += r.n
			return
		}
		dst = append(dst, r)
	}
	off := 0
	i := 0
	for i < len(src) && off+src[i].n <= from {
		emit(src[i])
		off += src[i].n
		i++
	}
	if i < len(src) && off < from {
		emit(attrRun{from - off, src[i].a})
	}
	for _, r := range ins {
		emit(r)
	}
	for i < len(src) && off+src[i].n <= to {
		off += src[i].n
		i++
	}
	if i < len(src) && off < to {
		emit(attrRun{off + src[i].n - to, src[i].a})
		off += src[i].n
		i++
	}
	for ; i < len(src); i++ {
		emit(src[i])
	}
	return dst
}

// spliceRuns replaces rune range [from, to) of s with canonical runs ins
// (with total weight insW), preserving run coalescing and AVL invariants.
func spliceRuns(s *seq[attrRun], from, to int, ins []attrRun, insW int) *seq[attrRun] {
	if s.left == nil {
		var stack [seqChunk + 4]attrRun
		dst := spliceRunsSlice(s.items, from, to, ins, stack[:0])
		out := make([]attrRun, len(dst))
		copy(out, dst)
		if len(out) <= seqChunk {
			return seqLeafWeighted(out, s.w-(to-from)+insW)
		}
		return seqBuild(out)
	}
	// Multi-leaf fast path: if [from, to) lies within a single leaf and the
	// resulting leaf stays in [1, seqChunk] without coalescing across its
	// left or right leaf boundary, update that single leaf in O(log R).
	var path [64]*seq[attrRun]
	var wentLeft [64]bool
	depth := 0
	leafStart := 0
	cur := s
	for cur.left != nil {
		path[depth] = cur
		if from < leafStart+cur.left.w {
			wentLeft[depth] = true
			cur = cur.left
		} else {
			wentLeft[depth] = false
			leafStart += cur.left.w
			cur = cur.right
		}
		depth++
	}
	leafEnd := leafStart + cur.w
	if from >= leafStart && to <= leafEnd {
		localFrom, localTo := from-leafStart, to-leafStart
		if len(cur.items) > seqSetCopyLimit {
			// Large leaf: locate the minimal touched sub-slice [a, b) of
			// cur.items (including any adjacent run that may coalesce with
			// ins) so untouched prefix and suffix runs are shared without copy.
			src := cur.items
			off := 0
			a := 0
			for a < len(src) && off+src[a].n <= localFrom {
				off += src[a].n
				a++
			}
			// Include the run immediately before a if ins could coalesce with it.
			if a > 0 && off == localFrom {
				a--
				off -= src[a].n
			}
			aOff := off
			b := a
			for b < len(src) && off < localTo {
				off += src[b].n
				b++
			}
			// Include the run immediately after b if the spliced tail could coalesce with it.
			if b < len(src) {
				off += src[b].n
				b++
			}
			if a > 0 || b < len(src) {
				var stack [seqChunk + 4]attrRun
				subDst := spliceRunsSlice(src[a:b], localFrom-aOff, localTo-aOff, ins, stack[:0])
				if len(subDst) >= 1 && len(subDst) <= seqChunk {
					canUpdate := true
					if a == 0 {
						if subDst[0].a != src[0].a && subDst[0].a.Attachment == nil {
							if prev, ok := prevLeafLast(&path, &wentLeft, depth); ok && prev.a == subDst[0].a {
								canUpdate = false
							}
						}
					} else if subDst[0].a == src[a-1].a && subDst[0].a.Attachment == nil {
						canUpdate = false
					}
					if canUpdate {
						lastDst := subDst[len(subDst)-1]
						if b == len(src) {
							if lastDst.a != src[len(src)-1].a && lastDst.a.Attachment == nil {
								if next, ok := nextLeafFirst(&path, &wentLeft, depth); ok && next.a == lastDst.a {
									canUpdate = false
								}
							}
						} else if lastDst.a == src[b].a && lastDst.a.Attachment == nil {
							canUpdate = false
						}
					}
					if canUpdate {
						midItems := make([]attrRun, len(subDst))
						copy(midItems, subDst)
						midW := off - aOff - (localTo - localFrom) + insW
						return seqSplitLeafAndRebalance(&path, &wentLeft, depth,
							src[:a:a], aOff, midItems, midW, src[b:len(src):len(src)], cur.w-off)
					}
				}
			}
		}
		var stack [seqChunk + 4]attrRun
		dst := spliceRunsSlice(cur.items, localFrom, localTo, ins, stack[:0])
		if len(dst) >= 1 && len(dst) <= seqChunk {
			canUpdate := true
			if dst[0].a != cur.items[0].a && dst[0].a.Attachment == nil {
				if prev, ok := prevLeafLast(&path, &wentLeft, depth); ok && prev.a == dst[0].a {
					canUpdate = false
				}
			}
			if canUpdate {
				lastDst := dst[len(dst)-1]
				if lastDst.a != cur.items[len(cur.items)-1].a && lastDst.a.Attachment == nil {
					if next, ok := nextLeafFirst(&path, &wentLeft, depth); ok && next.a == lastDst.a {
						canUpdate = false
					}
				}
			}
			if canUpdate {
				out := make([]attrRun, len(dst))
				copy(out, dst)
				return rebuildRunPath(&path, &wentLeft, depth, out, cur.w-(to-from)+insW)
			}
		}
	}
	head := sliceRuns(s, 0, from)
	tail := sliceRuns(s, to, s.w)
	var mid *seq[attrRun]
	if len(ins) > 0 {
		copied := make([]attrRun, len(ins))
		copy(copied, ins)
		if len(copied) <= seqChunk {
			mid = seqLeafWeighted(copied, insW)
		} else {
			mid = seqBuild(copied)
		}
	}
	return joinRuns(joinRuns(head, mid), tail)
}

// runBufSlab packs small formatted run slices into bounded slabs with exact
// cap == len on each subslice.
type runBufSlab struct {
	buf []attrRun
	rem int
}

func (s *runBufSlab) copy(src []attrRun) []attrRun {
	n := len(src)
	if len(s.buf)+n > cap(s.buf) {
		var next int
		if s.rem > 0 {
			next = min(s.rem, slabRuns)
		} else {
			next = min(max(cap(s.buf)*2, 32), slabRuns)
		}
		s.buf = make([]attrRun, 0, max(next, n))
	}
	if s.rem > n {
		s.rem -= n
	} else {
		s.rem = 0
	}
	from := len(s.buf)
	s.buf = append(s.buf, src...)
	return s.buf[from : from+n : from+n]
}

// formatRunsSlice applies fn to runes in [from, to) of src, writing canonical
// merged runs into dst and reporting whether any attribute changed. scratch is
// reused across calls so passing &scratch to fn does not allocate per run.
func formatRunsSlice(src []attrRun, from, to, totalW int, fn func(a *Attributes), scratch *Attributes, dst []attrRun) ([]attrRun, bool) {
	changed := false
	if from <= 0 && to >= totalW {
		for i := range src {
			r := &src[i]
			*scratch = r.a
			fn(scratch)
			scratch.Attachment = r.a.Attachment
			if *scratch != r.a {
				changed = true
			}
			if k := len(dst) - 1; k >= 0 && dst[k].a == *scratch && scratch.Attachment == nil {
				dst[k].n += r.n
			} else {
				dst = append(dst, attrRun{r.n, *scratch})
			}
		}
		return dst, changed
	}
	emit := func(r attrRun) {
		if r.n <= 0 {
			return
		}
		if k := len(dst) - 1; k >= 0 && dst[k].a == r.a && r.a.Attachment == nil {
			dst[k].n += r.n
			return
		}
		dst = append(dst, r)
	}
	off := 0
	for i := range src {
		r := &src[i]
		end := off + r.n
		lo := max(off, from)
		hi := min(end, to)
		if lo >= hi {
			emit(*r)
		} else {
			*scratch = r.a
			fn(scratch)
			scratch.Attachment = r.a.Attachment
			if *scratch == r.a {
				emit(*r)
			} else {
				changed = true
				if lo > off {
					emit(attrRun{lo - off, r.a})
				}
				emit(attrRun{hi - lo, *scratch})
				if hi < end {
					emit(attrRun{end - hi, r.a})
				}
			}
		}
		off = end
	}
	return dst, changed
}

// formatRuns applies fn to rune range [from, to) of s and returns the updated
// run sequence and whether any run changed.
func formatRuns(s *seq[attrRun], from, to int, fn func(a *Attributes), scratch *Attributes, bufSlab *runBufSlab, nodeSlab *runLeafSlab, remParas int) (*seq[attrRun], bool) {
	if from >= to || s == nil {
		return s, false
	}
	if s.left == nil {
		var stack [seqChunk + 4]attrRun
		dst, changed := formatRunsSlice(s.items, from, to, s.w, fn, scratch, stack[:0])
		if !changed {
			return s, false
		}
		if len(dst) <= seqChunk {
			if bufSlab != nil && nodeSlab != nil {
				return nodeSlab.make(bufSlab.copy(dst), s.w, remParas), true
			}
			out := make([]attrRun, len(dst))
			copy(out, dst)
			return seqLeafWeighted(out, s.w), true
		}
		out := make([]attrRun, len(dst))
		copy(out, dst)
		return seqBuild(out), true
	}
	// Multi-leaf fast path: if [from, to) lies within a single leaf, format
	// that leaf directly with zero splits/joins when boundaries stay valid.
	var path [64]*seq[attrRun]
	var wentLeft [64]bool
	depth := 0
	leafStart := 0
	cur := s
	for cur.left != nil {
		path[depth] = cur
		if from < leafStart+cur.left.w {
			wentLeft[depth] = true
			cur = cur.left
		} else {
			wentLeft[depth] = false
			leafStart += cur.left.w
			cur = cur.right
		}
		depth++
	}
	if from >= leafStart && to <= leafStart+cur.w {
		var stack [seqChunk + 4]attrRun
		dst, changed := formatRunsSlice(cur.items, from-leafStart, to-leafStart, cur.w, fn, scratch, stack[:0])
		if !changed {
			return s, false
		}
		if len(dst) >= 1 && len(dst) <= seqChunk {
			canUpdate := true
			if dst[0].a != cur.items[0].a && dst[0].a.Attachment == nil {
				if prev, ok := prevLeafLast(&path, &wentLeft, depth); ok && prev.a == dst[0].a {
					canUpdate = false
				}
			}
			if canUpdate {
				lastDst := dst[len(dst)-1]
				if lastDst.a != cur.items[len(cur.items)-1].a && lastDst.a.Attachment == nil {
					if next, ok := nextLeafFirst(&path, &wentLeft, depth); ok && next.a == lastDst.a {
						canUpdate = false
					}
				}
			}
			if canUpdate {
				out := make([]attrRun, len(dst))
				copy(out, dst)
				return rebuildRunPath(&path, &wentLeft, depth, out, cur.w), true
			}
		}
	}
	left, rest := splitRunsAt(s, from)
	mid, right := splitRunsAt(rest, to-from)
	runs := make([]attrRun, 0, seqLen(mid))
	paraChanged := false
	for r := range eachRun(mid) {
		*scratch = r.a
		fn(scratch)
		scratch.Attachment = r.a.Attachment
		paraChanged = paraChanged || *scratch != r.a
		runs = appendRun(runs, attrRun{r.n, *scratch})
	}
	if !paraChanged {
		return s, false
	}
	return joinRuns(joinRuns(left, seqBuild(runs)), right), true
}

// runsEqual reports whether a and b hold the same runs, passing over the
// parts they share.
func runsEqual(a, b *seq[attrRun]) bool {
	if a == b {
		return true
	}
	n := seqLen(a)
	if n != seqLen(b) || seqWeight(a) != seqWeight(b) {
		return false
	}
	return seqSharedPrefix(a, b, n, func(x, y *attrRun) bool { return *x == *y }) == n
}

// runFirst and runLast return the first and the last run of s, which has
// some.
func runFirst(s *seq[attrRun]) attrRun {
	for s.left != nil {
		s = s.left
	}
	return s.items[0]
}

func runLast(s *seq[attrRun]) attrRun {
	for s.left != nil {
		s = s.right
	}
	return s.items[len(s.items)-1]
}

// Len returns the number of runes of the text, newlines included.
func (t Text) Len() int { return rope.Sum(t.text).Runes }

// String returns the text without its attributes.
func (t Text) String() string { return rope.TextOf(t.text).String() }

// ParagraphCount returns the number of paragraphs: one more than the
// newlines.
func (t Text) ParagraphCount() int { return rope.Sum(t.text).Lines + 1 }

// Same reports whether t and u are the same version of a text, without
// comparing them: a text is the same as what it was copied from.
func (t Text) Same(u Text) bool { return t.text == u.text && t.paras == u.paras }

// Equal reports whether t and u hold the same text with the same
// attributes and paragraph styles.
func (t Text) Equal(u Text) bool {
	if t.Same(u) {
		return true
	}
	if t.Len() != u.Len() || t.ParagraphCount() != u.ParagraphCount() || t.String() != u.String() {
		return false
	}
	equal := true
	var cur seqCursor[richPara]
	cur.init(u.seq(), 0)
	seqEach(t.seq(), 0, func(_ int, p *richPara) bool {
		q := cur.next()
		equal = q != nil && p.style == q.style && runsEqual(p.runs, q.runs)
		return equal
	})
	return equal
}

// paraAt returns the paragraph holding rune i, whose newline is its.
func (t Text) paraAt(i int) int {
	if rope.Sum(t.text).Lines == 0 {
		return 0
	}
	i = max(0, min(i, t.Len()))
	return rope.Prefix(t.text, rope.ByteOfRune(t.text, i)).Lines
}

// paraStart returns the rune paragraph p starts at.
func (t Text) paraStart(p int) int {
	if p <= 0 {
		return 0
	}
	return rope.LineStartRunes(t.text, p)
}

// ParagraphRange returns where the paragraph holding rune i starts and
// ends, before its newline.
func (t Text) ParagraphRange(i int) (start, end int) {
	p := t.paraAt(i)
	start = t.paraStart(p)
	return start, start + seqAt(t.seq(), p).n
}

// AttributesAt returns the attributes of rune i, or those of the end of
// the text for its length.
func (t Text) AttributesAt(i int) Attributes {
	p := t.paraAt(i)
	return seqAt(t.seq(), p).attributesAt(i - t.paraStart(p))
}

// attributesAt returns the attributes of rune i of the paragraph, its end
// for its length.
func (p *richPara) attributesAt(i int) Attributes {
	if i >= p.n {
		return runLast(p.runs).a
	}
	_, _, r := seqLocate(p.runs, max(i, 0)+1)
	return r.a
}

// textAttrsBefore returns the attributes of the last non-attachment rune in p
// at or before local, if any.
func (p *richPara) textAttrsBefore(local int) (Attributes, bool) {
	if local < 0 || p.n == 0 {
		return Attributes{}, false
	}
	idx, _, _ := seqLocate(p.runs, min(local, p.n-1)+1)
	var found Attributes
	ok := false
	seqEachBack(p.runs, idx, func(_ int, r *attrRun) bool {
		if r.a.Attachment == nil {
			found, ok = r.a, true
			return false
		}
		return true
	})
	return found, ok
}

// textAttrsFrom returns the attributes of the first non-attachment rune in p
// at or after local (before its end), if any.
func (p *richPara) textAttrsFrom(local int) (Attributes, bool) {
	if local >= p.n {
		return Attributes{}, false
	}
	idx, off, _ := seqLocate(p.runs, max(local, 0)+1)
	var found Attributes
	ok := false
	seqEach(p.runs, idx, func(_ int, r *attrRun) bool {
		if off >= p.n {
			return false
		}
		if r.a.Attachment == nil {
			found, ok = r.a, true
			return false
		}
		off += r.n
		return off < p.n
	})
	return found, ok
}

// ParagraphStyleAt returns the style of the paragraph holding rune i.
func (t Text) ParagraphStyleAt(i int) ParagraphStyle {
	return seqAt(t.seq(), t.paraAt(i)).style
}

// advanceRunes advances byte offset off in s by up to count UTF-8 runes,
// fast-stepping single-byte ASCII bytes.
func advanceRunes(s string, off, count int) int {
	n := len(s)
	for count > 0 && off < n {
		if s[off] < utf8.RuneSelf {
			off++
		} else {
			_, size := utf8.DecodeRuneInString(s[off:])
			off += size
		}
		count--
	}
	return off
}

// advanceRunesCount advances byte offset off in s by up to limit UTF-8 runes
// and returns the new byte offset and how many runes were consumed.
func advanceRunesCount(s string, off, limit int) (int, int) {
	n := len(s)
	done := 0
	for done < limit && off < n {
		if s[off] < utf8.RuneSelf {
			off++
		} else {
			_, size := utf8.DecodeRuneInString(s[off:])
			off += size
		}
		done++
	}
	return off, done
}

// paraContentRuns returns how many non-empty Runs paragraph p yields.
func paraContentRuns(p *richPara) int {
	if p.n <= 0 || p.runs == nil {
		return 0
	}
	if p.runs.left == nil {
		rc := len(p.runs.items)
		if p.runs.items[rc-1].n == 1 {
			return rc - 1
		}
		return rc
	}
	rc := p.runs.n
	if runLast(p.runs).n == 1 {
		return rc - 1
	}
	return rc
}

// appendParaRuns appends the Runs of paragraph p (whose text without trailing
// newline is line) to dst and returns the extended slice.
func appendParaRuns(dst []Run, p *richPara, line string) []Run {
	if p.n <= 0 || len(line) == 0 || p.runs == nil {
		return dst
	}
	rc := paraContentRuns(p)
	if rc <= 0 {
		return dst
	}
	if rc == 1 {
		return append(dst, Run{Text: line, Attributes: runFirst(p.runs).a})
	}
	oneByte := len(line) == p.n
	off := 0
	if p.runs.left == nil {
		items := p.runs.items
		for k := range rc {
			r := items[k]
			var end int
			switch {
			case k == rc-1:
				end = len(line)
			case oneByte:
				end = min(off+r.n, len(line))
			default:
				end = advanceRunes(line, off, r.n)
			}
			dst = append(dst, Run{Text: line[off:end], Attributes: r.a})
			off = end
			if off >= len(line) {
				break
			}
		}
		return dst
	}
	k := 0
	seqEach(p.runs, 0, func(_ int, r *attrRun) bool {
		if k >= rc || off >= len(line) {
			return false
		}
		var end int
		switch {
		case k == rc-1:
			end = len(line)
		case oneByte:
			end = min(off+r.n, len(line))
		default:
			end = advanceRunes(line, off, r.n)
		}
		dst = append(dst, Run{Text: line[off:end], Attributes: r.a})
		off = end
		k++
		return k < rc && off < len(line)
	})
	return dst
}

// Paragraphs returns the paragraphs of the text, with the rune each starts
// at.
func (t Text) Paragraphs() iter.Seq2[int, Paragraph] {
	return func(yield func(int, Paragraph) bool) {
		total := t.ParagraphCount()
		var cur seqCursor[richPara]
		cur.init(t.seq(), 0)
		start := 0
		seenRuns := 0
		var runSlab []Run
		rope.TextOf(t.text).EachLine(0, total, func(idx int, _ int, line string) bool {
			p := cur.next()
			if p == nil {
				return false
			}
			par := Paragraph{Style: p.style}
			if rc := paraContentRuns(p); rc > 0 {
				if len(runSlab)+rc > cap(runSlab) {
					next := rc
					if cap(runSlab) > 0 && idx > 0 {
						avg := max((seenRuns+idx-1)/idx, 1)
						est := min(total-idx, 256) * min(max(avg, rc), 256)
						next = min(cap(runSlab)*2, 256, est)
					}
					runSlab = make([]Run, 0, max(next, rc))
				}
				from := len(runSlab)
				runSlab = appendParaRuns(runSlab, p, line)
				par.Runs = runSlab[from:len(runSlab):len(runSlab)]
				seenRuns += len(par.Runs)
			}
			if !yield(start, par) {
				return false
			}
			start += p.n + 1
			return true
		})
	}
}

// Runs returns the runs of the text from rune start to rune end, with the
// rune each starts at: the newline ending a paragraph is a run of its own,
// or ends the paragraph's last run when it has the same attributes.
func (t Text) Runs(start, end int) iter.Seq2[int, Run] {
	return func(yield func(int, Run) bool) {
		n := t.Len()
		start, end = max(0, min(start, n)), max(0, min(end, n))
		if start >= end {
			return
		}
		pa := t.paraAt(start)
		at := t.paraStart(pa)
		var cur seqCursor[richPara]
		cur.init(t.seq(), pa)
		p := cur.next()
		if p == nil {
			return
		}
		// The run start is in found by its runes, in a paragraph of many:
		// the path to it, not the runs before it.
		from := 0
		if at < start {
			var before int
			from, before, _ = seqLocate(p.runs, start-at+1)
			at += before
		}
		var rcur seqCursor[attrRun]
		rcur.init(p.runs, from)
		r := rcur.next()
		if r == nil {
			return
		}
		a := max(at, start)
		z := min(at+r.n, end)
		need := z - a
		attr := r.a

		startByte := rope.ByteOfRune(t.text, start)
		totalBytes := rope.Sum(t.text).Bytes
		var carry string
		var buf strings.Builder
		rope.Chunks(t.text, startByte, totalBytes, func(chunk string) bool {
			pos := 0
			for pos < len(chunk) {
				nextPos, got := advanceRunesCount(chunk, pos, need)
				if got < need {
					part := chunk[pos:]
					if buf.Len() > 0 {
						buf.WriteString(part)
					} else if carry != "" {
						buf.Grow(len(carry) + len(part))
						buf.WriteString(carry)
						buf.WriteString(part)
						carry = ""
					} else {
						carry = part
					}
					need -= got
					return true
				}
				var text string
				switch {
				case buf.Len() > 0:
					buf.WriteString(chunk[pos:nextPos])
					text = buf.String()
					buf.Reset()
				case carry != "":
					text = carry + chunk[pos:nextPos]
					carry = ""
				default:
					text = chunk[pos:nextPos]
				}
				if !yield(a, Run{Text: text, Attributes: attr}) {
					return false
				}
				pos = nextPos
				at += r.n
				if at >= end {
					return false
				}
				r = rcur.next()
				for r == nil {
					p = cur.next()
					if p == nil {
						return false
					}
					rcur.init(p.runs, 0)
					r = rcur.next()
				}
				a = at
				z = min(at+r.n, end)
				need = z - a
				attr = r.a
			}
			return true
		})
	}
}

// Slice returns the runes from start to end with their attributes and the
// styles of their paragraphs.
func (t Text) Slice(start, end int) Text {
	n := t.Len()
	start, end = max(0, min(start, n)), max(0, min(end, n))
	if start >= end {
		return Text{}
	}
	if start == 0 && end == n {
		return t
	}
	s := t.seq()
	startByte := rope.ByteOfRune(t.text, start)
	var pa, sa int
	if rope.Sum(t.text).Lines > 0 {
		pa = rope.Prefix(t.text, startByte).Lines
		sa = t.paraStart(pa)
	}
	first := seqAt(s, pa)
	pz, sz, last := pa, sa, first
	if end > sa+first.n {
		pz = t.paraAt(end)
		sz = t.paraStart(pz)
		last = seqAt(s, pz)
	}
	slicePara := func(p *richPara, from, to int, isLast bool) richPara {
		if from == 0 && (!isLast || to == p.n) {
			return *p
		}
		runs := sliceRuns(p.runs, from, to)
		cnt := to - from - 1
		if isLast {
			runs = joinRuns(runs, seqLeafWeighted([]attrRun{{1, runLast(p.runs).a}}, 1))
			cnt++
		}
		return richPara{id: p.id, style: p.style, n: cnt, runs: runs}
	}
	var outParas *seq[richPara]
	if pa == pz {
		p := slicePara(first, start-sa, end-sz, true)
		outParas = seqLeafWeighted([]richPara{p}, 0)
	} else if pa+1 == pz {
		p0 := slicePara(first, start-sa, first.n+1, false)
		p1 := slicePara(last, 0, end-sz, true)
		outParas = seqLeafWeighted([]richPara{p0, p1}, 0)
	} else {
		p0 := slicePara(first, start-sa, first.n+1, false)
		mid := seqSlice(s, pa+1, pz)
		p1 := slicePara(last, 0, end-sz, true)
		outParas = seqJoin(seqJoin(seqLeafWeighted([]richPara{p0}, 0), mid), seqLeafWeighted([]richPara{p1}, 0))
	}
	_, rest := rope.Split(t.text, startByte)
	mid, _ := rope.Split(rest, rope.ByteOfRune(rest, end-start))
	blocks := 0
	if t.blocks > 0 {
		blocks = countBlocksIn(outParas, 0, seqLen(outParas)-1)
	}
	return Text{text: mid, paras: outParas, blocks: blocks}
}

// Replace returns the text with the runes from start to end replaced by
// with. Paragraphs joined or split take the style of the one their first
// rune comes from, as AppKit fixes paragraph styles: deleting the newline
// after a heading keeps the heading, and text put at the start of a
// paragraph brings its own paragraph's style.
//
// The IDs of paragraphs follow their text instead, and never come from
// with, so that no two paragraphs get one ID: a paragraph split keeps its
// ID in the first half, or in the second when split at its start, as
// Enter there moves the paragraph down; the new paragraphs have none; and
// paragraphs joined keep the first's, unless nothing of it is left.
func (t Text) Replace(start, end int, with Text) Text {
	// Copy the paragraph headers once so changing their IDs cannot
	// affect the source document. The runs remain immutable.
	src := with.seq()
	if seqLen(src) == 1 {
		var one [1]richPara
		one[0] = *seqAt(src, 0)
		return t.replaceFragment(start, end, with.text, one[:], with.blocks > 0)
	}
	frag := make([]richPara, seqLen(src))
	seqEach(src, 0, func(i int, p *richPara) bool {
		frag[i] = *p
		return true
	})
	return t.replaceFragment(start, end, with.text, frag, with.blocks > 0)
}

// replaceFragment takes ownership of the nonempty paragraph slice.
func (t Text) replaceFragment(start, end int, text *rope.Node, frag []richPara, fragHasBlocks bool) Text {
	n := t.Len()
	start, end = max(0, min(start, end, n)), max(0, min(max(start, end), n))
	s := t.seq()
	startByte := rope.ByteOfRune(t.text, start)
	var pa, sa int
	if rope.Sum(t.text).Lines > 0 {
		pa = rope.Prefix(t.text, startByte).Lines
		sa = t.paraStart(pa)
	}
	first := seqAt(s, pa)
	pz, sz, last := pa, sa, first
	if end > sa+first.n {
		pz = t.paraAt(end)
		sz = t.paraStart(pz)
		last = seqAt(s, pz)
	}
	headN, tailN := start-sa, last.n-(end-sz)

	if len(frag) == 1 {
		f := frag[0]
		var runs *seq[attrRun]
		if pa == pz && (f.n == 0 || f.runs.left == nil) {
			var fBuf [seqChunk]attrRun
			var ins []attrRun
			if f.n > 0 {
				items := f.runs.items
				rc := len(items)
				if items[rc-1].n == 1 {
					ins = items[:rc-1]
				} else {
					copy(fBuf[:rc], items)
					fBuf[rc-1].n--
					ins = fBuf[:rc]
				}
			}
			runs = spliceRuns(first.runs, start-sa, end-sz, ins, f.n)
		} else {
			head := sliceRuns(first.runs, 0, start-sa)
			tail := sliceRuns(last.runs, end-sz, last.n+1)
			runs = joinRuns(joinRuns(head, sliceRuns(f.runs, 0, f.n)), tail)
		}
		style := last.style
		switch {
		case headN > 0:
			style = first.style
		case f.n > 0:
			style = f.style
		}
		id := last.id
		style.ID = last.style.ID
		if headN > 0 || f.n > 0 {
			style.ID, id = first.style.ID, first.id
		}
		frag[0] = richPara{id: id, style: style, n: headN + f.n + tailN, runs: runs}
	} else {
		head := sliceRuns(first.runs, 0, start-sa)
		tail := sliceRuns(last.runs, end-sz, last.n+1)
		// Split at its start, the paragraph's text goes to the last part,
		// with its ID.
		moved := pa == pz && headN == 0
		f := frag[0]
		style := f.style
		if headN > 0 {
			style = first.style
		}
		style.ID = first.style.ID
		if moved {
			style.ID = ""
		}
		firstID := first.id
		if moved {
			firstID = paraIDs.Add(1)
		}
		frag[0] = richPara{id: firstID, style: style, n: headN + f.n, runs: joinRuns(head, f.runs)}
		if mid := len(frag) - 2; mid > 0 {
			base := paraIDs.Add(uint64(mid)) - uint64(mid)
			for i := 1; i < len(frag)-1; i++ {
				frag[i].id = base + uint64(i)
				frag[i].style.ID = ""
			}
		}
		f = frag[len(frag)-1]
		style, id := last.style, paraIDs.Add(1)
		if f.n > 0 {
			style = f.style
		}
		style.ID = ""
		switch {
		case pz != pa:
			id = last.id
			style.ID = last.style.ID
		case moved:
			id = first.id
			style.ID = first.style.ID
		}
		runs := joinRuns(sliceRuns(f.runs, 0, f.n), tail)
		frag[len(frag)-1] = richPara{id: id, style: style, n: f.n + tailN, runs: runs}
	}
	left, rest := rope.Split(t.text, startByte)
	right := rest
	if end > start {
		_, right = rope.Split(rest, rope.ByteOfRune(rest, end-start))
	}
	var newText *rope.Node
	if text == nil {
		newText = rope.Join(left, right)
	} else {
		newText = rope.Join(rope.Join(left, text), right)
	}
	blocks := t.blocks
	if blocks > 0 || fragHasBlocks {
		blocks = t.blocks - countBlocksIn(s, pa, pz) + countBlocks(frag)
	} else {
		// Neither t nor with had any block attachments, so only the modified
		// boundary paragraphs frag[0] and frag[len-1] could become blocks (e.g.
		// when a table-row attachment is pasted into a body paragraph or a
		// paragraph shrinks around an attachment).
		if blockAttachment(&frag[0]) != nil {
			blocks++
		}
		if len(frag) > 1 && blockAttachment(&frag[len(frag)-1]) != nil {
			blocks++
		}
	}
	return Text{
		text:   newText,
		paras:  seqReplace(s, pa, pz+1, frag),
		blocks: blocks,
	}
}

// ReplaceString returns the text with the runes from start to end replaced
// by s, which takes attributes a and, for the paragraphs it adds, the style
// of the paragraph holding start.
func (t Text) ReplaceString(start, end int, s string, a Attributes) Text {
	total := t.Len()
	start, end = max(0, min(start, end, total)), max(0, min(max(start, end), total))
	if start == end && s == "" {
		return t
	}
	// Fast path for single-line edits within a single paragraph (every typing
	// keystroke and intra-paragraph edit): splice runs directly without
	// allocating intermediate paragraph/slab fragments or rebuilding the tree.
	if strings.IndexByte(s, '\n') < 0 {
		seq := t.seq()
		startByte := rope.ByteOfRune(t.text, start)
		var pa, sa int
		if rope.Sum(t.text).Lines > 0 {
			pa = rope.Prefix(t.text, startByte).Lines
			sa = t.paraStart(pa)
		}
		first := seqAt(seq, pa)
		if end <= sa+first.n {
			var insBuf [4]attrRun
			ins := insBuf[:0]
			rn := 0
			if s != "" {
				if a.Attachment == nil {
					rn = rope.CountRunes(s)
					ins = append(ins, attrRun{rn, a})
				} else {
					ins = appendRuns(ins, s, a)
					for _, r := range ins {
						rn += r.n
					}
				}
			}
			newRuns := spliceRuns(first.runs, start-sa, end-sa, ins, rn)
			updated := richPara{id: first.id, style: first.style, n: first.n - (end - start) + rn, runs: newRuns}
			left, rest := rope.Split(t.text, startByte)
			right := rest
			if end > start {
				_, right = rope.Split(rest, rope.ByteOfRune(rest, end-start))
			}
			var newText *rope.Node
			if s == "" {
				newText = rope.Join(left, right)
			} else {
				newText = rope.Join(rope.Join(left, rope.Build(s)), right)
			}
			blocks := t.blocks
			if blocks > 0 || a.Attachment != nil || updated.n == 1 && blockAttachment(&updated) != nil {
				if blockAttachment(first) != nil {
					blocks--
				}
				if blockAttachment(&updated) != nil {
					blocks++
				}
			}
			return Text{
				text:   newText,
				paras:  seqSet(seq, pa, updated),
				blocks: blocks,
			}
		}
	}
	style := t.ParagraphStyleAt(start)
	n := 1 + strings.Count(s, "\n")
	frag := make([]richPara, 0, n)
	ext := a.extending()
	if a.Attachment == nil {
		same := a == ext
		perPara := 2
		if same {
			perPara = 1
		}
		var slab []attrRun
		var runNodes runLeafSlab
		allocSlab := func(rem int) {
			slab = make([]attrRun, 0, min(rem*perPara, slabRuns))
		}
		allocSlab(n)
		ascii := rope.CountRunes(s) == len(s)
		for idx, rest := 0, s; ; idx++ {
			line, after, more := strings.Cut(rest, "\n")
			rn := len(line)
			if !ascii {
				rn = rope.CountRunes(line)
			}
			if len(slab)+perPara > cap(slab) {
				allocSlab(n - idx)
			}
			from := len(slab)
			if rn == 0 {
				slab = append(slab, attrRun{n: 1, a: ext})
			} else if same {
				slab = append(slab, attrRun{n: rn + 1, a: a})
			} else {
				slab = append(slab, attrRun{n: rn, a: a}, attrRun{n: 1, a: ext})
			}
			frag = append(frag, richPara{style: style, n: rn, runs: runNodes.make(slab[from:len(slab):len(slab)], rn+1, n-idx)})
			if !more {
				break
			}
			rest = after
		}
		return t.replaceFragment(start, end, rope.Build(s), frag, false)
	}
	for rest := s; ; {
		line, after, more := strings.Cut(rest, "\n")
		runs := appendRuns(nil, line, a)
		frag = append(frag, richPara{style: style, n: rope.CountRunes(line), runs: seqBuild(appendRun(runs, attrRun{1, ext}))})
		if !more {
			break
		}
		rest = after
	}
	return t.replaceFragment(start, end, rope.Build(s), frag, true)
}

// Insert returns the text with with inserted at rune i.
func (t Text) Insert(i int, with Text) Text { return t.Replace(i, i, with) }

// Delete returns the text without the runes from start to end.
func (t Text) Delete(start, end int) Text {
	return t.Replace(start, end, Text{})
}

// Append returns the text followed by s with attributes a.
func (t Text) Append(s string, a Attributes) Text {
	n := t.Len()
	return t.ReplaceString(n, n, s, a)
}

// Format returns the text with fn changing the attributes of the runes
// from start to end, newlines included. fn cannot add or take away an
// attachment, which only an object replacement character has.
func (t Text) Format(start, end int, fn func(a *Attributes)) Text {
	n := t.Len()
	start, end = max(0, min(start, n)), max(0, min(end, n))
	if start >= end {
		return t
	}
	s := t.seq()
	pa := t.paraAt(start)
	at := t.paraStart(pa)
	first := seqAt(s, pa)
	pz := pa
	if end > at+first.n {
		if end == at+first.n+1 && end < n {
			// Ends right at the start of paragraph pa+1: formats up to and
			// including paragraph pa's newline only.
			pz = pa
		} else {
			pz = t.paraAt(end)
			if end == t.paraStart(pz) && pz > pa && end < n {
				pz-- // up to the newline ending the paragraph before
			}
		}
	}
	var scratch Attributes
	if pa == pz {
		from, to := max(start-at, 0), min(end-at, first.n+1)
		if end == n {
			to = first.n + 1
		}
		runs, paraChanged := formatRuns(first.runs, from, to, fn, &scratch, nil, nil, 1)
		if !paraChanged {
			return t
		}
		q := *first
		q.runs = runs
		return Text{text: t.text, paras: seqSet(s, pa, q), blocks: t.blocks}
	}
	paraCount := pz - pa + 1
	runEst := 0
	var cur seqCursor[richPara]
	cur.init(s, pa)
	for i := pa; i <= pz; i++ {
		p := cur.next()
		if p == nil {
			break
		}
		if p.runs.left == nil {
			runEst += len(p.runs.items)
			if i == pa || i == pz {
				runEst += 2
			}
		}
	}
	var outBuf [16]richPara
	var out []richPara
	if paraCount <= len(outBuf) {
		out = outBuf[:0]
	} else {
		out = make([]richPara, 0, paraCount)
	}
	bufSlab := runBufSlab{rem: runEst}
	var nodeSlab runLeafSlab
	changed := false
	cur.init(s, pa)
	for i := pa; i <= pz; i++ {
		p := cur.next()
		if p == nil {
			break
		}
		from, to := max(start-at, 0), min(end-at, p.n+1)
		if end == n && i == pz {
			// To the end of the text: what typing gets there too.
			to = p.n + 1
		}
		runs, paraChanged := formatRuns(p.runs, from, to, fn, &scratch, &bufSlab, &nodeSlab, pz-i+1)
		changed = changed || paraChanged
		q := *p
		if paraChanged {
			q.runs = runs
		}
		out = append(out, q)
		at += p.n + 1
	}
	if !changed {
		return t
	}
	return Text{text: t.text, paras: seqSetRange(s, pa, out), blocks: t.blocks}
}

// FormatParagraphs returns the text with fn changing the styles of the
// paragraphs from the one holding start to the one holding end, but for a
// paragraph end only starts, after a selection of whole paragraphs.
func (t Text) FormatParagraphs(start, end int, fn func(p *ParagraphStyle)) Text {
	pa, pz := t.paragraphSpan(start, end)
	return t.formatParas(pa, pz, fn)
}

// formatParas returns the text with fn changing the styles of paragraphs
// pa to pz.
func (t Text) formatParas(pa, pz int, fn func(p *ParagraphStyle)) Text {
	s := t.seq()
	if pa == pz {
		p := seqAt(s, pa)
		q := *p
		fn(&q.style)
		q.style = q.style.normalized()
		if q.style == p.style {
			return t
		}
		blocks := t.blocks
		if q.style.Row != p.style.Row {
			if blockAttachment(p) != nil {
				blocks--
			}
			if blockAttachment(&q) != nil {
				blocks++
			}
		}
		return Text{text: t.text, paras: seqSet(s, pa, q), blocks: blocks}
	}
	paraCount := pz - pa + 1
	var outBuf [16]richPara
	var out []richPara
	if paraCount <= len(outBuf) {
		out = outBuf[:0]
	} else {
		out = make([]richPara, 0, paraCount)
	}
	var st ParagraphStyle
	changed := false
	rowChanged := false
	var cur seqCursor[richPara]
	cur.init(s, pa)
	for range paraCount {
		p := cur.next()
		if p == nil {
			break
		}
		st = p.style
		fn(&st)
		st = st.normalized()
		q := *p
		if st != p.style {
			q.style = st
			changed = true
			if st.Row != p.style.Row {
				rowChanged = true
			}
		}
		out = append(out, q)
	}
	if !changed {
		return t
	}
	blocks := t.blocks
	if rowChanged {
		blocks = t.blocks - countBlocksIn(s, pa, pz) + countBlocks(out)
	}
	return Text{text: t.text, paras: seqSetRange(s, pa, out), blocks: blocks}
}

// paragraphSpan returns the paragraphs a selection from start to end
// formats: those it touches, but for the one after a selection ending at
// its start.
func (t Text) paragraphSpan(start, end int) (int, int) {
	n := t.Len()
	start, end = max(0, min(start, end, n)), max(0, min(max(start, end), n))
	pa, pz := t.paraAt(start), t.paraAt(end)
	if end > start && pz > pa && end == t.paraStart(pz) {
		pz--
	}
	return pa, pz
}
