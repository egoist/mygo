package parser

import (
	"slices"
	"strings"
	"unicode/utf8"
)

// The block parser follows cmark's (blocks.c), line by line with a stack
// of open blocks, over flat blocks with byte offsets: a block is open
// while lines may still go into it, and only the last child of an open
// block can be open. Blocks go in document order as they are added, as
// only open blocks take children.

// blockState is what the parser keeps of a block while it is open.
// Kind-specific fields share aux1, aux2 and extra so every Block stays compact.
type blockState struct {
	// firstLine is the offset of the line the block began on, where
	// parsing it anew starts, though definitions may move its Start; and
	// joined, for a table made of a paragraph's last line, is that
	// paragraph, which parsing it anew starts with.
	firstLine int32
	joined    int32
	lastChild int32
	prev      int32
	startLine int32
	// aux1/aux2 hold markerOffset/padding for List and Item (padding <= 15),
	// fenceLength/fenceOffset for CodeBlock (fenceOffset <= 3), or columns
	// (aux1) for Table.
	aux1  int32
	aux2  uint8
	flags uint8
	// extra holds fenceChar for CodeBlock, htmlType for HTMLBlock, or
	// pending alert for Quote.
	extra byte
}

const (
	bsOpen uint8 = 1 << iota
	bsLastLineBlank
	bsLineChecked
	bsQuiet
	bsTableTried
	bsMathBracket
	bsMathDone
)

func (s *blockState) open() bool          { return s.flags&bsOpen != 0 }
func (s *blockState) lastLineBlank() bool { return s.flags&bsLastLineBlank != 0 }
func (s *blockState) lineChecked() bool   { return s.flags&bsLineChecked != 0 }
func (s *blockState) quiet() bool         { return s.flags&bsQuiet != 0 }
func (s *blockState) tableTried() bool    { return s.flags&bsTableTried != 0 }
func (s *blockState) mathDone() bool      { return s.flags&bsMathDone != 0 }

func (s *blockState) setFlag(bit uint8, on bool) {
	if on {
		s.flags |= bit
	} else {
		s.flags &^= bit
	}
}

func (s *blockState) setOpen(on bool)          { s.setFlag(bsOpen, on) }
func (s *blockState) setLastLineBlank(on bool) { s.setFlag(bsLastLineBlank, on) }
func (s *blockState) setLineChecked(on bool)   { s.setFlag(bsLineChecked, on) }
func (s *blockState) setQuiet(on bool)         { s.setFlag(bsQuiet, on) }
func (s *blockState) setTableTried(on bool)    { s.setFlag(bsTableTried, on) }
func (s *blockState) setMathBracket(on bool)   { s.setFlag(bsMathBracket, on) }
func (s *blockState) setMathDone(on bool)      { s.setFlag(bsMathDone, on) }

func (s *blockState) mathClose() string {
	if s.flags&bsMathBracket != 0 {
		return `\]`
	}
	return "$$"
}

const tabStop = 4
const codeIndent = 4

// maxDepth bounds how deep lists and quotes nest, as cmark does, so that
// a hostile input cannot make the parser recurse without end.
const maxDepth = 100

type blockParser struct {
	d   *Document
	src string
	ext Extensions

	// The line: ln is its text without its line ending, from lineStart.
	ln        string
	lineStart int
	lineNum   int
	prevEnd   int // where the line before ended, its line ending excluded

	offset, column           int
	firstNonspace            int
	firstNonspaceColumn      int
	indent                   int
	blank                    bool
	partiallyConsumedTab     bool
	thematicBreakKillPos     int
	current                  int
	lastMatchedContainer     int
	lineQuiet                bool
	resync                   func(line int) bool
	stopped                  bool
	recordRestart            bool
	completeEnd, restartNext int
}

// peek returns the byte of the line at i, '\n' past its end.
func (p *blockParser) peek(i int) byte {
	if i < len(p.ln) {
		return p.ln[i]
	}
	return '\n'
}

func isLineEnd(c byte) bool     { return c == '\n' || c == '\r' }
func isSpaceOrTab(c byte) bool  { return c == ' ' || c == '\t' }
func isASCIIDigit(c byte) bool  { return c >= '0' && c <= '9' }
func isASCIILetter(c byte) bool { return c|0x20 >= 'a' && c|0x20 <= 'z' }

// parseTail parses the source again from the restart point.
func (d *Document) parseTail() {
	d.retainedTable = 0
	at, off := d.restartAt, d.restart
	if at > 1 && d.frontmatterArrived() {
		at, off = 1, 0
		d.restart, d.restartAt = off, at
	} else if d.resumeTable(at) || d.resumeLeaf() {
		return
	}
	removed := d.truncate(at, off, true)
	d.parseShown(nil)
	d.refsChanged(removed, at, off)
	d.unheal()
}

// safeParaLine reports whether line, starting at its first non-space byte,
// cannot turn into a block-level construct when non-newline bytes are appended.
func safeParaLine(line string, ext Extensions) bool {
	if len(line) == 0 {
		return false
	}
	c := line[0]
	if isASCIILetter(c) || c >= utf8.RuneSelf {
		return true
	}
	switch c {
	case ' ', '\t', '>', '#', '<', '=', '$', '\\', '[', '|':
		return false
	case '`', '~':
		return len(line) >= 2 && line[1] != c || len(line) >= 3 && line[2] != c
	case '+':
		return len(line) >= 2 && line[1] != '+' && !isSpaceOrTab(line[1])
	case '-':
		return len(line) >= 2 && line[1] != '-' && line[1] != ':' && line[1] != '|' && !isSpaceOrTab(line[1])
	case '*':
		if len(line) < 2 || isSpaceOrTab(line[1]) {
			return false
		}
		for i := 1; i < len(line); i++ {
			if line[i] != '*' && !isSpaceOrTab(line[i]) {
				return true
			}
		}
		return false
	case '_':
		for i := 1; i < len(line); i++ {
			if line[i] != '_' && !isSpaceOrTab(line[i]) {
				return true
			}
		}
		return false
	case ':':
		if ext&ExtTables == 0 {
			return true
		}
		for i := 1; i < len(line); i++ {
			switch line[i] {
			case ':', '-', '|', ' ', '\t':
			default:
				return true
			}
		}
		return false
	}
	if isASCIIDigit(c) {
		j := 1
		for j < len(line) && j < 9 && isASCIIDigit(line[j]) {
			j++
		}
		if j >= len(line) {
			return false
		}
		if line[j] != '.' && line[j] != ')' {
			return true
		}
		return j+1 < len(line) && !isSpaceOrTab(line[j+1])
	}
	return true
}

// couldCloseFence reports whether src[start:end] starts with 0..3 spaces
// followed by fenceChar, so it could be a closing code fence.
func couldCloseFence(src string, start, end int, fenceChar byte) bool {
	pos := start
	indent := 0
	for pos < end && src[pos] == ' ' {
		pos++
		indent++
		if indent > 3 {
			return false
		}
	}
	return pos < end && src[pos] == fenceChar
}

// resumeLeaf extends an open trailing paragraph, ATX heading, or fenced code
// block in place when appended bytes cannot alter block structure.
func (d *Document) resumeLeaf() bool {
	if len(d.blocks) <= 1 {
		return false
	}
	cut := d.displayCut()
	if cut <= d.cut {
		return false
	}
	added := d.src[d.cut:cut]
	if strings.IndexByte(added, '\r') >= 0 {
		return false
	}
	last := len(d.blocks) - 1
	b := &d.blocks[last]
	if !b.Open {
		return false
	}
	switch b.Kind {
	case Paragraph:
		if strings.IndexByte(added, '\n') >= 0 {
			return false
		}
		if b.segB <= b.segA || int(d.segs[b.segB-1].end) != d.cut {
			return false
		}
		if d.tail != last || d.healedAt >= 0 && d.healedAt != last {
			return false
		}
		if d.ext&ExtTables != 0 && strings.IndexByte(added, '|') >= 0 {
			return false
		}
		// A paragraph starting with '[' (or whose leading lines already yielded
		// a link reference definition that a title line could extend) must
		// reparse through resolveDefinitions / alertMarker.
		if d.src[d.segs[b.segA].start] == '[' || len(d.defs) > 0 && d.defs[len(d.defs)-1].at >= int(b.parse.firstLine) {
			return false
		}
		curStart := int(d.segs[b.segB-1].start)
		if !safeParaLine(d.src[curStart:d.cut], d.ext) {
			return false
		}
		d.segs[b.segB-1].end = int32(cut)
		b.End = cut
		d.clearBlockText(b)
		b.inlOK, b.inl, b.healed, b.rev = false, nil, false, 0
		d.setBlockLabels(b, nil)
		for p := b.Parent; p >= 0; p = d.blocks[p].Parent {
			if d.blocks[p].End < cut {
				d.blocks[p].End = cut
			}
		}
		d.cut = cut
		if len(d.oldInl) > 0 {
			clear(d.oldInl)
			d.oldInl = d.oldInl[:0]
			d.oldInlSegs = d.oldInlSegs[:0]
		}
		if d.healedAt == last {
			clear(d.healedInl)
			d.healedInl = d.healedInl[:0]
			d.healedAt = -1
		}
		return true

	case Heading:
		if strings.IndexByte(added, '\n') >= 0 {
			return false
		}
		if b.Parent != 0 || b.segB-b.segA != 1 || d.tail != last || d.healedAt >= 0 && d.healedAt != last {
			return false
		}
		ls := int(b.parse.firstLine)
		if b.Start < ls || lineStartOf(d.src, d.cut) != ls || b.Start+b.Level >= d.cut || d.src[b.Start] != '#' || !isSpaceOrTab(d.src[b.Start+b.Level]) {
			return false
		}
		ln := d.src[ls:cut]
		start := b.Start - ls + b.Level
		for start < len(ln) && isSpaceOrTab(ln[start]) {
			start++
		}
		end := len(ln)
		for end > start && isSpaceOrTab(ln[end-1]) {
			end--
		}
		k := end
		for k > start && ln[k-1] == '#' {
			k--
		}
		if k == start {
			end = start
		} else if k < end && isSpaceOrTab(ln[k-1]) {
			end = k
			for end > start && isSpaceOrTab(ln[end-1]) {
				end--
			}
		}
		segEnd := ls + end
		d.segs[b.segA] = seg{start: int32(ls + start), end: int32(segEnd)}
		b.End = segEnd
		d.blocks[0].End = segEnd
		if prev := b.parse.prev; prev > 0 && d.blocks[prev].End > d.blocks[0].End {
			d.blocks[0].End = d.blocks[prev].End
		}
		d.clearBlockText(b)
		b.inlOK, b.inl, b.healed, b.rev = false, nil, false, 0
		d.setBlockLabels(b, nil)
		d.cut = cut
		if len(d.oldInl) > 0 {
			clear(d.oldInl)
			d.oldInl = d.oldInl[:0]
			d.oldInlSegs = d.oldInlSegs[:0]
		}
		if d.healedAt == last {
			clear(d.healedInl)
			d.healedInl = d.healedInl[:0]
			d.healedAt = -1
		}
		return true

	case CodeBlock:
		if !b.Fenced || b.Parent != 0 || b.parse.aux2 != 0 || d.healedAt >= 0 {
			return false
		}
		fenceChar := b.parse.extra
		midLine := b.segB > b.segA && int(d.segs[b.segB-1].end) == d.cut
		atNewLine := !midLine && d.cut > 0 && d.src[d.cut-1] == '\n' &&
			(b.segB == b.segA && b.End+1 == d.cut || b.segB > b.segA && int(d.segs[b.segB-1].end)+1 == d.cut)
		if !midLine && !atNewLine {
			return false
		}
		// Validate every line touched or added before mutating segs.
		pos := d.cut
		firstEnd := cut
		if midLine {
			if nl := strings.IndexByte(added, '\n'); nl >= 0 {
				firstEnd = d.cut + nl
				pos = firstEnd + 1
			} else {
				pos = cut
			}
			ls := lineStartOf(d.src, int(d.segs[b.segB-1].start))
			if couldCloseFence(d.src, ls, firstEnd, fenceChar) {
				return false
			}
		}
		for p := pos; p < cut; {
			le := cut
			if nl := strings.IndexByte(d.src[p:cut], '\n'); nl >= 0 {
				le = p + nl
			}
			if couldCloseFence(d.src, p, le, fenceChar) {
				return false
			}
			if le == cut {
				break
			}
			p = le + 1
		}
		if midLine {
			d.segs[b.segB-1].end = int32(firstEnd)
		}
		for p := pos; p < cut; {
			le := cut
			if nl := strings.IndexByte(d.src[p:cut], '\n'); nl >= 0 {
				le = p + nl
			}
			d.appendSeg(last, seg{start: int32(p), end: int32(le)})
			if le == cut {
				break
			}
			p = le + 1
		}
		b = &d.blocks[last]
		if b.segB > b.segA {
			b.End = int(d.segs[b.segB-1].end)
		}
		if d.blocks[0].End < b.End {
			d.blocks[0].End = b.End
		}
		d.clearBlockText(b)
		d.cut = cut
		if len(d.oldInl) > 0 {
			clear(d.oldInl)
			d.oldInl = d.oldInl[:0]
			d.oldInlSegs = d.oldInlSegs[:0]
		}
		return true
	}
	return false
}

// finishTable keeps a fully visible top-level table when streaming stops.
// Its block structure does not depend on streaming; only the last cell
// might have been healed. A held UTF-8 prefix can extend the final
// cell without changing the row's structure.
func (d *Document) finishTable() bool {
	i := d.restartAt
	if i <= 0 || d.blocks[0].parse.lastChild != int32(i) {
		return false
	}
	b := &d.blocks[i]
	if b.Kind != Table || !b.Open || int(b.parse.lastChild)-i < tableResumeMinBlocks {
		return false
	}
	if d.cut != len(d.src) && !d.finishTableCell(i, int(b.parse.lastChild)) {
		return false
	}
	d.retainedTable = 0
	d.unheal()
	return true
}

// finishTableCell exposes a partial UTF-8 rune at EOF. Those bytes
// cannot add a pipe or line ending. Only the last field can change; if
// it is beyond the table's columns, there is no cell to update.
func (d *Document) finishTableCell(table, row int) bool {
	end := len(d.src)
	if end-d.cut > utf8.UTFMax-1 || utf8.FullRuneInString(d.src[d.cut:]) {
		return false
	}
	start := d.blocks[row].Start
	line := d.src[start:]
	if strings.ContainsAny(line, "\r\n") {
		return false
	}
	cells := splitRowAppend(line, d.rowCells)
	d.rowCells = cells
	if n := len(cells); n <= len(d.blocks[table].Align) {
		i := row + n
		from := start + cells[n-1][0]
		b := &d.blocks[i]
		b.Start, b.End = from, end
		if b.segA == b.segB {
			d.appendSeg(i, seg{start: int32(from), end: int32(end), cell: true})
		} else {
			d.segs[b.segA].end = int32(end)
		}
		b.inlOK, b.inl = false, nil
		d.clearBlockText(b)
		d.setBlockLabels(b, nil)
		// Any missing columns after this field have zero-length ranges.
		mark := int32(len(d.segs))
		for j := i + 1; j < len(d.blocks); j++ {
			c := &d.blocks[j]
			c.Start, c.End = end, end
			c.segA, c.segB, c.segMark = mark, mark, mark
		}
		d.blocks[row].End, d.blocks[table].End, d.blocks[0].End = end, end, end
	}
	d.cut = end
	return true
}

const tableResumeMinBlocks = 64

// resumeTable keeps the complete rows of an open top-level table, and
// replays its last row (which may have been shown before it ended).
// Other lines may close the table or open a different block: parse those
// from the normal restart point.
func (d *Document) resumeTable(table int) bool {
	if table >= len(d.blocks) || d.blocks[0].parse.lastChild != int32(table) {
		return false
	}
	b := &d.blocks[table]
	if b.Kind != Table || !b.Open {
		return false
	}
	row := int(b.parse.lastChild)
	// Leave small tables on the regular path.
	if row-table < tableResumeMinBlocks {
		return false
	}
	prev := d.blocks[row].parse.prev
	if prev <= int32(table) || d.blocks[prev].Header {
		return false
	}
	off := int(d.blocks[row].parse.firstLine)
	cut := d.displayCut()
	if off >= cut {
		return false
	}
	src := d.src[:cut]
	// A complete last row can stay too. Keep a final CR provisional:
	// an LF arriving next would make it part of CRLF.
	end, next := lineEndAt(src, off)
	if end < next && next == d.cut && src[next-1] == '\n' {
		prev, row, off = int32(row), len(d.blocks), next
	}
	if off >= cut {
		// An incomplete next line can leave the visible table unchanged.
		return d.streaming && off == d.cut && cut < len(d.src)
	}
	for pos := off; pos < cut; {
		end, next := lineEndAt(src, pos)
		line := src[pos:end]
		if _, ok := tableBodyLineSafe(line, true); !ok {
			if d.streaming {
				return false
			}
			d.parseAfterTableRow(table, prev, row, off)
			return true
		}
		pos = next
	}

	// The old last cell can stop being healed even when its source did
	// not change. Its row must be synchronized again.
	d.retainedTable, d.retainedTableEnd = table, row
	if d.healedAt > table && d.healedAt < row {
		d.retainedTableEnd = d.blocks[d.healedAt].Parent
	}
	removed := d.truncate(row, off, true)
	d.blocks[0].parse.lastChild = int32(table)
	b = &d.blocks[table]
	b.parse.lastChild = prev
	b.parse.setOpen(true)
	b.End = d.blocks[prev].End
	d.inp.reset()
	p := blockParser{d: d, src: src, ext: d.ext, current: table, lineNum: int(d.blocks[prev].parse.startLine)}
	for pos := off; pos < cut; {
		end, next := lineEndAt(src, pos)
		p.processLine(pos, end)
		pos = next
	}
	p.finalize(table)
	d.blocks[0].Next = len(d.blocks)
	d.tail, d.cut = len(d.blocks)-1, cut
	d.refsChanged(removed, row, off)
	d.unheal()
	return true
}

// parseAfterTableRow continues through the normal block parser when
// finished input may close the table. Rows before off cannot change.
func (d *Document) parseAfterTableRow(table int, prev int32, row, off int) {
	removed := d.truncate(row, off, true)
	d.blocks[0].parse.lastChild = int32(table)
	b := &d.blocks[table]
	b.parse.lastChild = prev
	b.parse.setOpen(true)
	b.End, b.Open = d.blocks[prev].End, false
	d.inp.reset()
	d.tail = -1
	p := blockParser{
		d: d, src: d.src, ext: d.ext, current: table,
		lineNum: int(d.blocks[prev].parse.startLine),
	}
	p.parseLines(off)
	d.cut = len(d.src)
	d.refsChanged(removed, row, off)
	d.unheal()
}

// unheal parses anew the inlines of a block parsed healed that is no
// longer the end of a streaming document.
func (d *Document) unheal() {
	h := d.healedAt
	if h < 0 || h == d.tail && d.streaming {
		return
	}
	if h < len(d.blocks) {
		if b := &d.blocks[h]; b.healed {
			b.inlOK, b.inl, b.healed = false, nil, false
			d.setBlockLabels(b, nil)
			b.rev++
		}
	}
	clear(d.healedInl)
	d.healedInl = d.healedInl[:0]
	d.healedAt = -1
}

// parseShown parses from the restart point to the end of what is shown.
func (d *Document) parseShown(resync func(line int) bool) bool {
	cut := d.displayCut()
	if d.parse(d.restart, cut, resync) {
		return true
	}
	if d.streaming && d.ext&ExtTables != 0 {
		// A table's header waits for its delimiter row.
		if c := d.heldTableRow(cut); c < cut {
			d.truncate(d.restartAt, d.restart, true)
			d.parse(d.restart, c, nil)
			cut = c
		}
	}
	d.cut = cut
	return false
}

// edit replaces the source's [from, to) with text, and parses again from
// the top-level block before the one holding from, until a top-level
// block starts, with no block open, where one started after the change,
// from which the blocks parsed before are kept.
func (d *Document) edit(from, to int, text string) {
	d.retainedTable = 0
	if d.editTableRow(from, to, text) {
		return
	}
	old := d.src
	delta := len(text) - (to - from)
	prev := 0
	for j, k := 1, 0; j < len(d.blocks); j = d.blocks[j].Next {
		if int(d.blocks[j].parse.firstLine) > from {
			break
		}
		// A table made of a paragraph's last line goes with the paragraph.
		if d.blocks[j].parse.joined == 0 {
			prev = k
		}
		k = j
	}
	at, off := 1, 0
	if prev > 0 {
		at, off = d.restartOf(prev)
	}
	d.src = old[:from] + text + old[to:]
	if from < d.fmScanned {
		// The lines before the edit's are still those searched.
		d.fmScanned = lineStartOf(old, from)
	}
	if at > 1 && d.frontmatterArrived() {
		at, off = 1, 0
	}

	// Parse only the changed region into scratch slices, then splice the
	// result into d.blocks and d.segs in place without copying the kept tail.
	origBlocks, origSegs := d.blocks, d.segs
	origDefs, origRefs, origNotes := d.defs, d.refs, d.notes
	oldRestart, oldRestartAt, oldTail, oldCut := d.restart, d.restartAt, d.tail, d.cut
	oldRootLastChild := origBlocks[0].parse.lastChild
	segBase := len(origSegs)
	prevOfAt := oldRootLastChild
	if at < len(origBlocks) {
		segBase = int(origBlocks[at].segMark)
		prevOfAt = origBlocks[at].parse.prev
	}

	clear(d.oldInl)
	d.oldInl = d.oldInl[:0]
	d.oldInlSegs = d.oldInlSegs[:0]
	d.lastAlign = nil

	d.blocks = append(d.editBlocks[:0], Block{Kind: Root, Parent: -1, Next: 1})
	d.blocks[0].parse.setOpen(true)
	d.blocks[0].parse.lastChild = -1
	d.segs = d.editSegs[:0]
	d.defs = d.editDefs[:0]
	d.refs = nil
	d.notes = nil
	d.restart, d.restartAt = off, 1

	editEnd := from + len(text)
	tail := origBlocks[at:]
	j, met := 0, -1
	resync := func(line int) bool {
		if line < editEnd {
			return false
		}
		for j < len(tail) && (tail[j].Parent != 0 || int(tail[j].parse.firstLine)+delta < line) {
			j++
		}
		if j < len(tail) && tail[j].parse.quiet() && tail[j].parse.joined == 0 && int(tail[j].parse.firstLine) >= to && int(tail[j].parse.firstLine)+delta == line {
			met = j
			return true
		}
		return false
	}

	synced := d.parseShown(resync)
	nb, ns, newDefs, newNotes := d.blocks, d.segs, d.defs, d.notes
	nbRestart, nbRestartAt, nbTail, nbCut := d.restart, d.restartAt, d.tail, d.cut
	d.blocks, d.segs = origBlocks, origSegs
	d.defs, d.refs, d.notes = origDefs, origRefs, origNotes
	defer func() {
		clear(nb)
		d.editBlocks = nb[:0]
		d.editSegs = ns[:0]
		clear(newDefs)
		d.editDefs = newDefs[:0]
	}()

	inlLimit := len(tail)
	if synced {
		inlLimit = met
	}
	for m := 0; m < inlLimit; m++ {
		b := &d.blocks[at+m]
		if b.inlOK && !b.healed && b.segB > b.segA && (b.Kind == Paragraph || b.Kind == Heading || b.Kind == TableCell) {
			segs := d.segs[b.segA:b.segB]
			sa := int32(len(d.oldInlSegs))
			d.oldInlSegs = append(d.oldInlSegs, segs...)
			d.oldInl = append(d.oldInl, oldInline{int(segs[0].start), b.rev, d.contentOfSrc(old, b, segs), sa, int32(len(d.oldInlSegs)), b.inl, d.blockLabels(b), b.healed})
		}
		d.setBlockLabels(b, nil)
		d.clearBlockText(b)
	}

	newCount := len(nb) - 1
	blockOff := at - 1
	bo32, sb32 := int32(blockOff), int32(segBase)
	for k := 1; k < len(nb); k++ {
		b := &nb[k]
		if b.Parent > 0 {
			b.Parent += blockOff
		}
		b.Next += blockOff
		b.segMark += sb32
		b.segA += sb32
		b.segB += sb32
		if b.parse.joined > 0 {
			b.parse.joined += bo32
		}
		if b.parse.lastChild >= 0 {
			b.parse.lastChild += bo32
		}
		if b.parse.prev >= 0 {
			b.parse.prev += bo32
		}
	}
	if newCount > 0 {
		nb[1].parse.prev = prevOfAt
	}
	lastNewTop := prevOfAt
	if nb[0].parse.lastChild > 0 {
		lastNewTop = nb[0].parse.lastChild + bo32
	}

	var removed map[string]linkRef
	if synced {
		splitAt := int(d.blocks[at+met].parse.firstLine)
		oldSegCount := int(d.blocks[at+met].segMark) - segBase
		newSegCount := len(ns)
		segShift := newSegCount - oldSegCount
		tailSegStart := segBase + oldSegCount
		newTailSegStart := segBase + newSegCount
		if segShift > 0 {
			d.segs = slices.Grow(d.segs, segShift)
			d.segs = d.segs[:len(d.segs)+segShift]
		}
		if segShift != 0 {
			copy(d.segs[newTailSegStart:], d.segs[tailSegStart:])
		}
		if segShift < 0 {
			d.segs = d.segs[:len(d.segs)+segShift]
		}
		copy(d.segs[segBase:], ns)
		if delta != 0 {
			d32 := int32(delta)
			for s := newTailSegStart; s < len(d.segs); s++ {
				d.segs[s].start += d32
				d.segs[s].end += d32
			}
		}

		shift := newCount - met
		oldTailStart := at + met
		newTailStart := at + newCount
		if shift > 0 {
			d.blocks = slices.Grow(d.blocks, shift)
			d.blocks = d.blocks[:len(d.blocks)+shift]
		}
		if shift != 0 {
			copy(d.blocks[newTailStart:], d.blocks[oldTailStart:])
		}
		if shift < 0 {
			newLen := len(d.blocks) + shift
			clear(d.blocks[newLen:])
			d.blocks = d.blocks[:newLen]
		}
		copy(d.blocks[at:], nb[1:])
		d.blocks[newTailStart].parse.prev = lastNewTop
		if shift == 0 && segShift == 0 {
			if delta != 0 {
				d32 := int32(delta)
				for m := newTailStart; m < len(d.blocks); m++ {
					b := &d.blocks[m]
					b.Start += delta
					b.End += delta
					b.parse.firstLine += d32
					for x := range b.inl {
						b.inl[x].Start += delta
						b.inl[x].End += delta
					}
				}
			}
		} else {
			s32, seg32, d32 := int32(shift), int32(segShift), int32(delta)
			for m := newTailStart; m < len(d.blocks); m++ {
				b := &d.blocks[m]
				if shift != 0 {
					if b.Parent > 0 {
						b.Parent += shift
					}
					b.Next += shift
					if b.parse.joined > 0 {
						b.parse.joined += s32
					}
					if b.parse.lastChild >= 0 {
						b.parse.lastChild += s32
					}
					if m > newTailStart && b.parse.prev >= 0 {
						b.parse.prev += s32
					}
				}
				if segShift != 0 {
					b.segMark += seg32
					b.segA += seg32
					b.segB += seg32
				}
				if delta != 0 {
					b.Start += delta
					b.End += delta
					b.parse.firstLine += d32
					for x := range b.inl {
						b.inl[x].Start += delta
						b.inl[x].End += delta
					}
				}
			}
		}
		d.blocks[0].Next = len(d.blocks)
		d.blocks[0].parse.lastChild = oldRootLastChild + int32(shift)
		if lc := d.blocks[0].parse.lastChild; lc > 0 {
			d.blocks[0].End = d.blocks[lc].End
		} else {
			d.blocks[0].End = 0
		}

		removed = d.mergeEditDefsNotes(off, splitAt, at, met, newCount, shift, delta, newDefs, newNotes)

		if oldRestart >= splitAt {
			d.restart, d.restartAt = oldRestart+delta, oldRestartAt+shift
		} else {
			d.restart, d.restartAt = nbRestart, nbRestartAt+blockOff
		}
		if oldTail >= at+met {
			d.tail = oldTail + shift
		} else if nbTail > 0 {
			d.tail = nbTail + blockOff
		} else {
			d.tail = -1
		}
		if d.healedAt >= at+met {
			d.healedAt += shift
		} else if d.healedAt >= at {
			d.healedAt = -1
			clear(d.healedInl)
			d.healedInl = d.healedInl[:0]
		}
		d.cut = oldCut + delta
	} else {
		d.segs = append(d.segs[:segBase], ns...)
		if newLen := at + newCount; newLen < len(d.blocks) {
			clear(d.blocks[newLen:])
		}
		d.blocks = append(d.blocks[:at], nb[1:]...)
		d.blocks[0].Next = len(d.blocks)
		d.blocks[0].parse.lastChild = lastNewTop
		if lastNewTop > 0 {
			d.blocks[0].End = d.blocks[lastNewTop].End
		} else {
			d.blocks[0].End = 0
		}

		removed = d.replaceTailDefsNotes(off, at, blockOff, newDefs, newNotes)

		d.restart, d.restartAt = nbRestart, nbRestartAt+blockOff
		if nbTail > 0 {
			d.tail = nbTail + blockOff
		} else {
			d.tail = -1
		}
		if d.healedAt >= at {
			d.healedAt = -1
			clear(d.healedInl)
			d.healedInl = d.healedInl[:0]
		}
		d.cut = nbCut
	}
	if len(removed) > 0 || len(newDefs) > 0 || len(newNotes) > 0 {
		d.refsChanged(removed, at, off)
	}
	d.unheal()
}

// mergeEditDefsNotes updates link reference definitions and footnotes after a
// resynced edit replaced blocks [at, at+met) covering offsets [off, splitAt).
func (d *Document) mergeEditDefsNotes(off, splitAt, at, met, newCount, shift, delta int, newDefs []definition, newNotes map[string]int) map[string]linkRef {
	var removed map[string]linkRef
	defsAffected := len(newDefs) > 0
	if !defsAffected {
		for _, df := range d.defs {
			if df.at >= off && df.at < splitAt {
				defsAffected = true
				break
			}
		}
	}
	if !defsAffected {
		if delta != 0 {
			for i := range d.defs {
				if d.defs[i].at >= splitAt {
					d.defs[i].at += delta
				}
			}
			for k, lr := range d.refs {
				if lr.at >= splitAt {
					lr.at += delta
					d.refs[k] = lr
				}
			}
		}
	} else {
		for k, r := range d.refs {
			if r.at >= off {
				if removed == nil {
					removed = map[string]linkRef{}
				}
				removed[k] = r
				delete(d.refs, k)
			}
		}
		// Keep definitions before off, add new ones, then re-add those from splitAt on.
		var tailDefs []definition
		k := 0
		for _, df := range d.defs {
			if df.at < off {
				d.defs[k] = df
				k++
			} else if df.at >= splitAt {
				df.at += delta
				tailDefs = append(tailDefs, df)
			}
		}
		d.defs = d.defs[:k]
		for _, df := range newDefs {
			d.define(df)
		}
		for _, df := range tailDefs {
			d.define(df)
		}
	}

	notesAffected := len(newNotes) > 0
	if !notesAffected {
		for _, idx := range d.notes {
			if idx >= at && idx < at+met {
				notesAffected = true
				break
			}
		}
	}
	if !notesAffected {
		if shift != 0 {
			for k, idx := range d.notes {
				if idx >= at+met {
					d.notes[k] = idx + shift
				}
			}
		}
	} else {
		for k, idx := range d.notes {
			if idx >= at {
				if removed == nil {
					removed = map[string]linkRef{}
				}
				removed["^"+k] = linkRef{at: -1}
				delete(d.notes, k)
			}
		}
		blockOff := at - 1
		for k, idx := range newNotes {
			if d.notes == nil {
				d.notes = map[string]int{}
			}
			if _, ok := d.notes[k]; !ok {
				d.notes[k] = idx + blockOff
			}
		}
		for m := at + newCount; m < len(d.blocks); m++ {
			if d.blocks[m].Kind == FootnoteDefinition {
				key := normalizeLabel(d.blocks[m].info)
				if d.notes == nil {
					d.notes = map[string]int{}
				}
				if _, ok := d.notes[key]; !ok {
					d.notes[key] = m
				}
			}
		}
	}
	return removed
}

// replaceTailDefsNotes updates definitions and footnotes when edit parsed to EOF.
func (d *Document) replaceTailDefsNotes(off, at, blockOff int, newDefs []definition, newNotes map[string]int) map[string]linkRef {
	var removed map[string]linkRef
	k := 0
	for _, df := range d.defs {
		if df.at < off {
			d.defs[k] = df
			k++
		}
	}
	d.defs = d.defs[:k]
	for key, r := range d.refs {
		if r.at >= off {
			if removed == nil {
				removed = map[string]linkRef{}
			}
			removed[key] = r
			delete(d.refs, key)
		}
	}
	for _, df := range newDefs {
		d.define(df)
	}
	for key, idx := range d.notes {
		if idx >= at {
			if removed == nil {
				removed = map[string]linkRef{}
			}
			removed["^"+key] = linkRef{at: -1}
			delete(d.notes, key)
		}
	}
	for key, idx := range newNotes {
		if d.notes == nil {
			d.notes = map[string]int{}
		}
		if _, ok := d.notes[key]; !ok {
			d.notes[key] = idx + blockOff
		}
	}
	return removed
}

// tableBodyLineSafe reports whether line is guaranteed to continue a GFM
// table as a body row without opening another block kind, returning the
// byte offset of its first non-space character.
func tableBodyLineSafe(line string, allowLinkStart bool) (int, bool) {
	i := 0
	for i < len(line) && line[i] == ' ' {
		i++
		if i >= codeIndent {
			return 0, false
		}
	}
	if i >= len(line) || line[i] == '\t' {
		return 0, false
	}
	switch line[i] {
	case '[':
		// A link can start a row; a footnote definition can end it.
		if !allowLinkStart || i+1 < len(line) && line[i+1] == '^' {
			return 0, false
		}
	case '>', '#', '`', '~', '<', '-', '_', '*', '+', '$', '\\':
		return 0, false
	}
	if isASCIIDigit(line[i]) {
		return 0, false
	}
	if !rowHasCells(line[i:]) {
		return 0, false
	}
	return i, true
}

// editTableRow updates a single body row of a top-level GFM table in
// place when [from, to) -> text stays on that line, keeps it a plain
// table row, and preserves which cells are non-empty.
func (d *Document) editTableRow(from, to int, text string) bool {
	if d.streaming || d.ext&ExtTables == 0 {
		return false
	}
	old := d.src
	if strings.ContainsAny(text, "\r\n") || strings.ContainsAny(old[from:to], "\r\n") {
		return false
	}
	tbl := -1
	for j := 1; j < len(d.blocks); j = d.blocks[j].Next {
		if int(d.blocks[j].parse.firstLine) > from {
			break
		}
		tbl = j
	}
	if tbl < 0 || d.blocks[tbl].Kind != Table || d.blocks[tbl].parse.joined != 0 {
		return false
	}
	cols := int(d.blocks[tbl].parse.aux1)
	stride := 1 + cols
	numRows := (d.blocks[tbl].Next - (tbl + 1)) / stride
	if cols <= 0 || numRows <= 1 || tbl+1+numRows*stride != d.blocks[tbl].Next {
		return false
	}
	lo, hi := 1, numRows
	for lo < hi {
		mid := lo + (hi-lo)/2
		if int(d.blocks[tbl+1+mid*stride].parse.firstLine) <= from {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	r := lo - 1
	if r < 1 {
		return false
	}
	row := tbl + 1 + r*stride
	rb := &d.blocks[row]
	if rb.Kind != TableRow || rb.Header {
		return false
	}
	rowLineStart := int(rb.parse.firstLine)
	rowLineEnd := lineEndFrom(old, rowLineStart)
	if from < rowLineStart || to > rowLineEnd {
		return false
	}
	newLine := old[rowLineStart:from] + text + old[to:rowLineEnd]
	firstNS, ok := tableBodyLineSafe(newLine, false)
	if !ok {
		return false
	}
	cells := splitRowAppend(newLine[firstNS:], d.rowCells)
	d.rowCells = cells
	for k := range cols {
		newNonEmpty := k < len(cells) && cells[k][1] > cells[k][0]
		cb := &d.blocks[row+1+k]
		if newNonEmpty != (cb.segB > cb.segA) {
			return false
		}
	}

	delta := len(text) - (to - from)
	d.src = old[:from] + text + old[to:]

	base := rowLineStart + firstNS
	lineRestLen := len(newLine) - firstNS
	rb.Start = base
	rowEnd := base
	for k := range cols {
		cb := &d.blocks[row+1+k]
		at := base + lineRestLen
		if k < len(cells) {
			at = base + cells[k][0]
		}
		newEnd := at
		if k < len(cells) && cells[k][1] > cells[k][0] {
			newEnd = base + cells[k][1]
		}
		if newEnd > rowEnd {
			rowEnd = newEnd
		}
		if cb.inlOK && old[cb.Start:cb.End] == d.src[at:newEnd] {
			if cellDelta := at - cb.Start; cellDelta != 0 {
				for x := range cb.inl {
					cb.inl[x].Start += cellDelta
					cb.inl[x].End += cellDelta
				}
			}
		} else {
			cb.inlOK, cb.inl = false, nil
			d.clearBlockText(cb)
			d.setBlockLabels(cb, nil)
		}
		cb.Start, cb.End = at, newEnd
		if cb.segB > cb.segA {
			d.segs[cb.segA].start = int32(at)
			d.segs[cb.segA].end = int32(newEnd)
		}
	}
	rb.End = rowEnd

	if r == numRows-1 {
		d.blocks[tbl].End = rowEnd
	} else {
		d.blocks[tbl].End += delta
	}
	if d.blocks[tbl].Next == len(d.blocks) {
		d.blocks[0].End = d.blocks[tbl].End
	} else {
		d.blocks[0].End += delta
	}

	if delta != 0 {
		next := rb.Next
		for m := next; m < len(d.blocks); m++ {
			b := &d.blocks[m]
			b.Start += delta
			b.End += delta
			b.parse.firstLine += int32(delta)
			if len(b.inl) > 0 {
				for x := range b.inl {
					b.inl[x].Start += delta
					b.inl[x].End += delta
				}
			}
		}
		if next < len(d.blocks) {
			for s := int(d.blocks[next].segMark); s < len(d.segs); s++ {
				d.segs[s].start += int32(delta)
				d.segs[s].end += int32(delta)
			}
		}
		for i := range d.defs {
			if d.defs[i].at >= rowLineEnd {
				d.defs[i].at += delta
			}
		}
		for k, lr := range d.refs {
			if lr.at >= rowLineEnd {
				lr.at += delta
				d.refs[k] = lr
			}
		}
		if d.restart >= rowLineEnd {
			d.restart += delta
		}
		d.cut += delta
		if from < d.fmScanned {
			d.fmScanned = rowLineStart
		}
	}
	clear(d.oldInl)
	d.oldInl = d.oldInl[:0]
	d.oldInlSegs = d.oldInlSegs[:0]
	return true
}

// truncate drops the blocks from index at, parsed from offset off, and
// the definitions made there, which it returns, keeping their inlines
// to reuse.
func (d *Document) truncate(at, off int, saveOldInl bool) map[string]linkRef {
	clear(d.oldInl)
	d.oldInl = d.oldInl[:0]
	d.oldInlSegs = d.oldInlSegs[:0]
	d.lastAlign = nil
	for i := at; i < len(d.blocks); i++ {
		b := &d.blocks[i]
		if saveOldInl {
			if b.Kind == Table && len(b.Align) > 0 {
				d.lastAlign = b.Align
			}
			if b.inlOK && !b.healed && b.segB > b.segA && (b.Kind == Paragraph || b.Kind == Heading || b.Kind == TableCell) {
				text, _ := d.contentOf(i)
				sa := int32(len(d.oldInlSegs))
				d.oldInlSegs = append(d.oldInlSegs, d.segsOf(b)...)
				d.oldInl = append(d.oldInl, oldInline{int(d.segs[b.segA].start), b.rev, text, sa, int32(len(d.oldInlSegs)), b.inl, d.blockLabels(b), b.healed})
			}
		}
		d.setBlockLabels(b, nil)
		d.clearBlockText(b)
	}
	root := &d.blocks[0]
	root.Next = at
	if at < len(d.blocks) {
		root.parse.lastChild = d.blocks[at].parse.prev
		d.segs = d.segs[:d.blocks[at].segMark]
	}
	clear(d.blocks[at:])
	d.blocks = d.blocks[:at]
	k := 0
	for _, df := range d.defs {
		if df.at < off {
			d.defs[k] = df
			k++
		}
	}
	d.defs = d.defs[:k]
	var removed map[string]linkRef
	for k, r := range d.refs {
		if r.at >= off {
			if removed == nil {
				removed = map[string]linkRef{}
			}
			removed[k] = r
			delete(d.refs, k)
		}
	}
	for k, i := range d.notes {
		if i >= at {
			if removed == nil {
				removed = map[string]linkRef{}
			}
			removed["^"+k] = linkRef{at: -1}
			delete(d.notes, k)
		}
	}
	return removed
}

// refsChanged parses anew the inlines of blocks that looked up a
// definition made or unmade by parsing from block at, offset off, which
// removed held before.
func (d *Document) refsChanged(removed map[string]linkRef, at, off int) {
	var changed []string
	for k, r := range removed {
		if strings.HasPrefix(k, "^") {
			if _, ok := d.notes[k[1:]]; !ok {
				changed = append(changed, k)
			}
		} else if n, ok := d.refs[k]; !ok || n.dest != r.dest || n.title != r.title {
			changed = append(changed, k)
		}
	}
	for k, r := range d.refs {
		if r.at >= off {
			if o, ok := removed[k]; !ok || o.dest != r.dest || o.title != r.title {
				changed = append(changed, k)
			}
		}
	}
	for k, i := range d.notes {
		if i >= at {
			if _, ok := removed["^"+k]; !ok {
				changed = append(changed, "^"+k)
			}
		}
	}
	if len(changed) == 0 {
		return
	}
	for k := range d.oldInl {
		for _, l := range d.oldInl[k].labels {
			if containsString(changed, l) {
				d.oldInl[k].text = "" // matches no block
				break
			}
		}
	}
	for i := range d.blocks {
		b := &d.blocks[i]
		if !b.inlOK || b.labelIdx == 0 {
			continue
		}
		for _, l := range d.blockLabels(b) {
			if containsString(changed, l) {
				b.inlOK, b.inl = false, nil
				d.setBlockLabels(b, nil)
				b.rev++
				break
			}
		}
	}
}

func containsString(list []string, s string) bool {
	return slices.Contains(list, s)
}

// lineStartOf returns the offset of the start of the line holding off.
func lineStartOf(src string, off int) int {
	for off > 0 && src[off-1] != '\n' && src[off-1] != '\r' {
		off--
	}
	return off
}

// displayCut returns where the source shown ends: while streaming, a
// rune half received, and a last line that is only a few markers, as -
// or ==, wait for what follows them.
func (d *Document) displayCut() int {
	n := len(d.src)
	if !d.streaming {
		return n
	}
	// A rune half received.
	for i := 1; i <= 3 && i <= n; i++ {
		c := d.src[n-i]
		if c < utf8.RuneSelf {
			break
		}
		if utf8.RuneStart(c) {
			if !utf8.FullRuneInString(d.src[n-i:]) {
				n -= i
			}
			break
		}
	}
	ls := lineStartOf(d.src, n)
	line := strings.Trim(d.src[ls:n], " \t")
	if line != "" && len(line) <= 3 && strings.Trim(line, "-=*+#>|_~`:.)0123456789") == "" {
		return ls
	}
	return n
}

// heldTableRow returns where the source shown ends when the paragraph at
// its end ends in lines starting with a pipe, which may be a table's
// header whose delimiter row is coming: before those lines.
func (d *Document) heldTableRow(cut int) int {
	t := d.tail
	if t <= 0 || t >= len(d.blocks) || d.blocks[t].Kind != Paragraph {
		return cut
	}
	b := &d.blocks[t]
	c := cut
	segs := d.segsOf(b)
	for i := len(segs) - 1; i >= 0; i-- {
		s := segs[i]
		line := d.src[s.start:s.end]
		if !strings.HasPrefix(strings.TrimLeft(line, " \t"), "|") {
			break
		}
		c = lineStartOf(d.src, int(s.start))
	}
	return c
}

// parse parses the source from off, a line's start, to end, with no
// block open but the root, adding blocks after those there are.
func (d *Document) parse(off, end int, resync func(line int) bool) bool {
	p := &blockParser{d: d, src: d.src[:end], ext: d.ext, current: 0, resync: resync}
	d.inp.reset()
	d.tail = -1
	d.restart, d.restartAt = off, len(d.blocks)
	src := p.src
	if off == 0 && d.ext&ExtFrontmatter != 0 {
		if fm, ok := d.frontmatter(src); ok {
			d.addFrontmatter(src, fm)
			off = fm.next
			if fm.complete {
				d.restart, d.restartAt = off, len(d.blocks)
			} else {
				// More text may continue the closing fence's line: parse it
				// again from the top.
				d.restart, d.restartAt = 0, 1
			}
		}
	}
	return p.parseLines(off)
}

func (p *blockParser) parseLines(off int) bool {
	d, src := p.d, p.src
	pos := off
	// The next \n and \r, found once each, so that lines ending in one
	// of them alone take linear time.
	nl, cr := -1, -1
	for pos < len(src) {
		// The line ends at the first \n, \r or \r\n.
		if nl < pos {
			if nl = strings.IndexByte(src[pos:], '\n'); nl < 0 {
				nl = len(src)
			} else {
				nl += pos
			}
			d.steps += nl - pos
		}
		if cr < pos {
			if cr = strings.IndexByte(src[pos:], '\r'); cr < 0 {
				cr = len(src)
			} else {
				cr += pos
			}
			d.steps += cr - pos
		}
		lineEnd, next := nl, nl+1
		if cr < nl {
			lineEnd = cr
			next = lineEnd + 1
			if next < len(src) && src[next] == '\n' {
				next++
			}
		}
		if next > len(src) {
			next = len(src)
		}
		// A line ending in \r at the very end may yet be \r\n.
		complete := next > lineEnd && !(next == len(d.src) && d.src[next-1] == '\r')
		if p.resync != nil && p.quiet() && p.resync(pos) {
			for p.current > 0 {
				p.current = p.finalize(p.current)
			}
			d.lastAlign = nil
			return true
		}
		p.processLine(pos, lineEnd)
		pos = next
		if complete {
			p.noteRestart(next)
		}
	}
	// What is still open at the end is open: finalize it for showing.
	last := p.current
	for p.current > 0 {
		b := &d.blocks[p.current]
		b.Open = !(b.Kind == MathBlock && b.parse.mathDone())
		p.current = p.finalize(p.current)
	}
	if last > 0 && last < len(d.blocks) {
		switch d.blocks[last].Kind {
		case Paragraph, Heading:
			d.tail = last
		case Table, TableRow:
			if n := len(d.blocks) - 1; d.blocks[n].Kind == TableCell {
				d.tail = n
			}
		}
	}
	d.blocks[0].Next = len(d.blocks)
	d.lastAlign = nil
	return false
}

// noteRestart notes, after a complete line ending at next, where parsing
// restarts as text is appended.
func (p *blockParser) noteRestart(next int) {
	d := p.d
	top := d.blocks[0].parse.lastChild
	if top > 0 && d.blocks[top].parse.open() {
		d.restartAt, d.restart = d.restartOf(int(top))
	} else {
		d.restart = next
		d.restartAt = len(d.blocks)
	}
}

// restartOf returns the block parsing anew starts with to give top-level
// block i again, and the offset of its first line: a table made of a
// paragraph's last line starts with the paragraph.
func (d *Document) restartOf(i int) (int, int) {
	if j := d.blocks[i].parse.joined; j > 0 {
		i = int(j)
	}
	return i, int(d.blocks[i].parse.firstLine)
}

// quiet reports whether no block is open that a line could go into: none,
// or a heading, which no line continues.
func (p *blockParser) quiet() bool {
	top := p.d.blocks[0].parse.lastChild
	if top <= 0 || !p.d.blocks[top].parse.open() {
		return true
	}
	b := &p.d.blocks[top]
	return b.Kind == Heading && b.parse.lastChild < 0
}

func (p *blockParser) processLine(start, end int) {
	p.ln = p.src[start:end]
	p.lineStart = start
	p.offset, p.column = 0, 0
	p.firstNonspace, p.firstNonspaceColumn = 0, 0
	p.thematicBreakKillPos = 0
	p.indent = 0
	p.blank = false
	p.partiallyConsumedTab = false
	if start == 0 && strings.HasPrefix(p.ln, "\xef\xbb\xbf") {
		p.offset = 3
	}
	p.lineNum++
	p.lineQuiet = p.quiet()

	allMatched := false
	container, ok := p.checkOpenBlocks(&allMatched)
	if ok {
		p.lastMatchedContainer = container
		p.openNewBlocks(&container, allMatched)
		p.addTextToContainer(container)
	}
	p.prevEnd = end
}

func (p *blockParser) block(i int) *Block { return &p.d.blocks[i] }

// addChild adds a block of kind as the last child of parent, closing
// the blocks that cannot hold it.
func (p *blockParser) addChild(parent int, kind Kind, start int) int {
	// The blocks the line did not match close first, as a block starting
	// leaves no lazy continuation: blocks stay in document order.
	for p.current != parent && p.d.blocks[p.current].parse.open() && p.isBelow(p.current, parent) {
		p.current = p.finalize(p.current)
	}
	for !canContain(p.block(parent).Kind, kind) {
		parent = p.finalize(parent)
	}
	d := p.d
	i := len(d.blocks)
	n := int32(len(d.segs))
	d.blocks = append(d.blocks, Block{Kind: kind, Parent: parent, Start: start, End: start, Next: i + 1, segA: n, segB: n, segMark: n})
	b := &d.blocks[i]
	b.parse.setOpen(true)
	b.parse.lastChild = -1
	b.parse.startLine = int32(p.lineNum)
	b.parse.firstLine = int32(p.lineStart)
	pb := &d.blocks[parent]
	b.parse.prev = pb.parse.lastChild
	pb.parse.lastChild = int32(i)
	if parent == 0 {
		b.parse.setQuiet(p.lineQuiet && lineStartOf(d.src, start) == p.lineStart)
	}
	return i
}

// isBelow reports whether block c is a descendant of block parent.
func (p *blockParser) isBelow(c, parent int) bool {
	for c >= 0 {
		p.d.steps++
		c = p.d.blocks[c].Parent
		if c == parent {
			return true
		}
	}
	return false
}

func canContain(parent, child Kind) bool {
	switch parent {
	case Root, Quote, Item, FootnoteDefinition:
		return child != Item && child != TableRow && child != TableCell
	case List:
		return child == Item
	case Table:
		return child == TableRow
	case TableRow:
		return child == TableCell
	}
	return false
}

func acceptsLines(k Kind) bool {
	return k == Paragraph || k == Heading || k == CodeBlock || k == MathBlock
}

// removeLast removes block i, the last, an empty paragraph.
func (p *blockParser) removeLast(i int) {
	d := p.d
	b := &d.blocks[i]
	d.blocks[b.Parent].parse.lastChild = b.parse.prev
	d.clearBlockText(b)
	d.blocks[i] = Block{}
	d.blocks = d.blocks[:i]
}

// finalize closes block i and returns its parent. The line it ends on
// is the one before the line being parsed, unless it is closed by that
// line, as a fence by its closing fence, or by the end.
func (p *blockParser) finalize(i int) int {
	d := p.d
	b := &d.blocks[i]
	parent := b.Parent
	b.parse.setOpen(false)
	b.Next = len(d.blocks)
	switch {
	case b.Kind == MathBlock && b.parse.mathDone():
	case b.segB > b.segA:
		b.End = int(d.segs[b.segB-1].end)
	case b.parse.lastChild >= 0:
		b.End = max(b.End, d.blocks[b.parse.lastChild].End)
	}
	switch b.Kind {
	case Paragraph:
		if !p.resolveDefinitions(i) {
			p.removeLast(i)
			return parent
		}
		if p.ext&ExtAlerts != 0 {
			p.alertMarker(i)
		}
	case CodeBlock:
		if !b.Fenced {
			// Blank lines at the end are not the code's.
			for b.segB > b.segA && strings.Trim(d.src[d.segs[b.segB-1].start:d.segs[b.segB-1].end], " \t") == "" {
				b.segB--
			}
			if b.segB > b.segA {
				b.End = int(d.segs[b.segB-1].end)
			}
		}
	case HTMLBlock:
		// cmark keeps blank lines at the end of HTML blocks of types 1
		// to 5; they render nothing.
	case List:
		b.Tight = true
		for item := p.firstChild(i); item >= 0 && b.Tight; item = p.nextSibling(item) {
			if d.blocks[item].parse.lastLineBlank() && p.nextSibling(item) >= 0 {
				b.Tight = false
				break
			}
			for sub := p.firstChild(item); sub >= 0; sub = p.nextSibling(sub) {
				if (p.nextSibling(item) >= 0 || p.nextSibling(sub) >= 0) && p.endsWithBlankLine(sub) {
					b.Tight = false
					break
				}
			}
		}
	case Item:
		if b.parse.lastChild < 0 {
			// A childless item spans its own line, so its end is that line's
			// end rather than one byte into a multi-byte marker.
			b.End = max(b.End, lineEndFrom(p.src, b.Start))
		}
	case Quote:
		if Alert(b.parse.extra) != NoAlert {
			p.alertQuote(i)
		}
	}
	if parent >= 0 {
		pb := &d.blocks[parent]
		pb.End = max(pb.End, b.End)
	}
	return parent
}

// alertMarker reads the first line of paragraph i, the first block of a
// top-level quote, as GitHub does an alert's marker: [!NOTE] alone on
// it makes the quote an alert, its text the lines after. A marker alone
// in its paragraph waits for the quote to end (see alertQuote), as a
// quote of the marker alone is no alert.
func (p *blockParser) alertMarker(i int) {
	d := p.d
	b := &d.blocks[i]
	q := b.Parent
	if q <= 0 || d.blocks[q].Kind != Quote || d.blocks[q].Parent != 0 || b.parse.prev >= 0 || b.segB == b.segA {
		return
	}
	s := d.segs[b.segA]
	a := alertOf(d.src[s.start:s.end])
	if a == NoAlert {
		return
	}
	if b.segB-b.segA == 1 {
		d.blocks[q].parse.extra = byte(a)
		return
	}
	b.segA++
	d.clearBlockText(b)
	b.Start = int(d.segs[b.segA].start)
	d.blocks[q].Alert = a
}

// alertQuote makes quote i, whose first paragraph is an alert's marker
// alone, the alert if a block other than a footnote's definition follows
// the marker, or, while streaming, if the quote is still being written.
// The marker's paragraph stays, without lines, which shows nothing.
func (p *blockParser) alertQuote(i int) {
	d := p.d
	q := &d.blocks[i]
	m := i + 1
	if m >= q.Next || d.blocks[m].Kind != Paragraph || d.blocks[m].segB-d.blocks[m].segA != 1 {
		return
	}
	follows := d.streaming && q.Open
	for j := d.blocks[m].Next; j < q.Next && !follows; j = d.blocks[j].Next {
		follows = d.blocks[j].Kind != FootnoteDefinition
	}
	if !follows {
		return
	}
	q.Alert = Alert(q.parse.extra)
	mb := &d.blocks[m]
	mb.segB = mb.segA
	d.clearBlockText(mb)
}

func (p *blockParser) firstChild(i int) int {
	if p.d.blocks[i].parse.lastChild < 0 {
		return -1
	}
	return i + 1
}

// lineEndFrom returns the offset of the line ending that ends the line
// starting at from, or len(src) when that line reaches the end of src.
func lineEndFrom(src string, from int) int {
	from = max(0, min(from, len(src)))
	for at := from; at < len(src); at++ {
		if isLineEnd(src[at]) {
			return at
		}
	}
	return len(src)
}

func (p *blockParser) nextSibling(i int) int {
	b := &p.d.blocks[i]
	n := b.Next
	if n < len(p.d.blocks) && p.d.blocks[n].Parent == b.Parent {
		return n
	}
	return -1
}

// endsWithBlankLine reports whether a block ends with a blank line,
// looking into the last items of lists.
func (p *blockParser) endsWithBlankLine(i int) bool {
	for {
		b := &p.d.blocks[i]
		if b.parse.lineChecked() {
			return b.parse.lastLineBlank()
		}
		b.parse.setLineChecked(true)
		if (b.Kind == List || b.Kind == Item) && b.parse.lastChild >= 0 {
			i = int(b.parse.lastChild)
			continue
		}
		return b.parse.lastLineBlank()
	}
}

// resolveDefinitions takes the link reference definitions off the start
// of paragraph i, and reports whether text remains.
func (p *blockParser) resolveDefinitions(i int) bool {
	d := p.d
	b := &d.blocks[i]
	if b.segB == b.segA {
		return false
	}
	if first := d.segs[b.segA]; d.src[first.start] != '[' || first.pad != 0 {
		return true
	}
	text, textS := d.contentOf(i)
	m := d.sourceMap(i, textS)
	pos := 0
	for pos < len(text) && text[pos] == '[' {
		d.steps++
		n := d.inp.parseReference(d, text[pos:], m.source(pos))
		if n == 0 {
			break
		}
		pos += n
	}
	if pos == 0 {
		return true
	}
	// Drop the lines the definitions took.
	consumed := pos
	for b.segA < b.segB {
		d.steps++
		s := d.segs[b.segA]
		l := int(s.pad) + int(s.end-s.start) + 1
		if consumed < l {
			break
		}
		consumed -= l
		b.segA++
	}
	if b.segA < b.segB && consumed > 0 {
		s := &d.segs[b.segA]
		take := consumed - int(s.pad)
		s.pad = 0
		s.start += int32(max(take, 0))
	}
	d.clearBlockText(b)
	if !hasText(d, d.segsOf(b)) {
		b.segA = b.segB
		return false
	}
	b.Start = int(d.segs[b.segA].start)
	return true
}

func hasText(d *Document, segs []seg) bool {
	for _, s := range segs {
		if strings.Trim(d.src[s.start:s.end], " \t") != "" {
			return true
		}
	}
	return false
}

// segsOf returns the content lines of b.
func (d *Document) segsOf(b *Block) []seg { return d.segs[b.segA:b.segB] }

// appendSeg adds a content line to block i, moving its lines to the end
// of the document's first if others came after them.
func (d *Document) appendSeg(i int, s seg) {
	b := &d.blocks[i]
	if int(b.segB) != len(d.segs) {
		n := b.segB - b.segA
		d.segs = append(d.segs, d.segs[b.segA:b.segB]...)
		b.segB = int32(len(d.segs))
		b.segA = b.segB - n
	}
	d.segs = append(d.segs, s)
	b.segB++
}

// addLine adds the rest of the line to the content of block i.
func (p *blockParser) addLine(i int) {
	s := seg{start: int32(p.lineStart + p.offset), end: int32(p.lineStart + len(p.ln))}
	if p.partiallyConsumedTab {
		p.offset++
		s.start++
		s.pad = int8(tabStop - p.column%tabStop)
	}
	if s.start > s.end {
		s.start = s.end
	}
	p.d.appendSeg(i, s)
	p.d.blocks[i].End = int(s.end)
}

func (p *blockParser) findFirstNonspace() {
	charsToTab := tabStop - p.column%tabStop
	if p.firstNonspace <= p.offset {
		p.firstNonspace = p.offset
		p.firstNonspaceColumn = p.column
		for {
			c := p.peek(p.firstNonspace)
			if c == ' ' {
				p.firstNonspace++
				p.firstNonspaceColumn++
				charsToTab--
				if charsToTab == 0 {
					charsToTab = tabStop
				}
			} else if c == '\t' {
				p.firstNonspace++
				p.firstNonspaceColumn += charsToTab
				charsToTab = tabStop
			} else {
				break
			}
		}
	}
	p.indent = p.firstNonspaceColumn - p.column
	p.blank = isLineEnd(p.peek(p.firstNonspace))
}

// advanceToEnd advances to the end of the current line when column is no
// longer needed for the rest of this line.
func (p *blockParser) advanceToEnd() {
	p.offset = len(p.ln)
	p.firstNonspace = len(p.ln)
	p.firstNonspaceColumn = p.column
	p.partiallyConsumedTab = false
}

// advanceOffset advances by count columns (with columns) or bytes. A tab
// partly consumed sets partiallyConsumedTab.
func (p *blockParser) advanceOffset(count int, columns bool) {
	for count > 0 && p.offset < len(p.ln) {
		c := p.ln[p.offset]
		if c == '\t' {
			charsToTab := tabStop - p.column%tabStop
			if columns {
				p.partiallyConsumedTab = charsToTab > count
				adv := min(count, charsToTab)
				p.column += adv
				if !p.partiallyConsumedTab {
					p.offset++
				}
				count -= adv
			} else {
				p.partiallyConsumedTab = false
				p.column += charsToTab
				p.offset++
				count--
			}
		} else {
			p.partiallyConsumedTab = false
			p.offset++
			p.column++
			count--
		}
	}
}

// checkOpenBlocks matches the line against the open blocks' prefixes,
// returning the last that matched, or false when the line is done (a
// closing fence).
func (p *blockParser) checkOpenBlocks(allMatched *bool) (int, bool) {
	d := p.d
	container := 0
	for {
		d.steps++
		lc := d.blocks[container].parse.lastChild
		if lc < 0 || !d.blocks[lc].parse.open() {
			break
		}
		container = int(lc)
		b := &d.blocks[container]
		p.findFirstNonspace()
		matched := true
		switch b.Kind {
		case Quote:
			matched = p.blockQuotePrefix()
		case Item:
			if w := int(b.parse.aux1) + int(b.parse.aux2); p.indent >= w {
				p.advanceOffset(w, true)
			} else if p.blank && b.parse.lastChild >= 0 {
				p.advanceOffset(p.firstNonspace-p.offset, false)
			} else {
				matched = false
			}
		case FootnoteDefinition:
			if p.indent >= 4 {
				p.advanceOffset(4, true)
			} else if !p.blank {
				matched = false
			}
		case CodeBlock:
			if !b.Fenced {
				if p.indent >= codeIndent {
					p.advanceOffset(codeIndent, true)
				} else if p.blank {
					p.advanceOffset(p.firstNonspace-p.offset, false)
				} else {
					matched = false
				}
			} else {
				n := 0
				if p.indent <= 3 && p.peek(p.firstNonspace) == b.parse.extra {
					n = scanCloseFence(p.ln, p.firstNonspace)
				}
				if n >= int(b.parse.aux1) {
					// The closing fence ends the block and the line.
					p.advanceOffset(n, false)
					b.End = p.lineStart + len(p.ln)
					p.current = p.finalize(container)
					d.blocks[container].End = p.lineStart + len(p.ln)
					return 0, false
				}
				for k := b.parse.aux2; k > 0 && isSpaceOrTab(p.peek(p.offset)); k-- {
					p.advanceOffset(1, true)
				}
			}
		case MathBlock:
			// Lines go into it until its closing line; one that ended is
			// closed by the next line, as a thematic break.
		case Heading:
			matched = false
		case HTMLBlock:
			if int8(b.parse.extra) >= 6 {
				matched = !p.blank
			}
		case Paragraph:
			matched = !p.blank
		case Table:
			matched = !p.blank && rowHasCells(p.ln[p.firstNonspace:])
		}
		if !matched {
			return b.Parent, true
		}
	}
	*allMatched = true
	return container, true
}

func (p *blockParser) blockQuotePrefix() bool {
	if p.indent <= 3 && p.peek(p.firstNonspace) == '>' {
		p.advanceOffset(p.indent+1, true)
		if isSpaceOrTab(p.peek(p.offset)) {
			p.advanceOffset(1, true)
		}
		return true
	}
	return false
}

// openNewBlocks opens the blocks the line starts inside container.
func (p *blockParser) openNewBlocks(container *int, allMatched bool) {
	d := p.d
	maybeLazy := d.blocks[p.current].Kind == Paragraph
	depth := 0
	for p.takesBlocks(*container) {
		depth++
		p.findFirstNonspace()
		indented := p.indent >= codeIndent
		c := p.peek(p.firstNonspace)
		cont := *container
		contKind := d.blocks[cont].Kind
		var n int
		switch {
		case !indented && c == '>' && depth < maxDepth:
			start := p.lineStart + p.firstNonspace
			p.advanceOffset(p.firstNonspace+1-p.offset, false)
			if isSpaceOrTab(p.peek(p.offset)) {
				p.advanceOffset(1, true)
			}
			*container = p.addChild(cont, Quote, start)

		case !indented && c == '#' && func() bool { n = scanATXStart(p.ln, p.firstNonspace); return n > 0 }():
			start := p.lineStart + p.firstNonspace
			level := 0
			for p.peek(p.firstNonspace+level) == '#' {
				level++
			}
			p.advanceOffset(p.firstNonspace+n-p.offset, false)
			*container = p.addChild(cont, Heading, start)
			d.blocks[*container].Level = level

		case !indented && (c == '`' || c == '~') && func() bool { n = scanOpenFence(p.ln, p.firstNonspace); return n > 0 }():
			start := p.lineStart + p.firstNonspace
			*container = p.addChild(cont, CodeBlock, start)
			b := &d.blocks[*container]
			b.Fenced = true
			b.parse.extra = c
			b.parse.aux1 = int32(n)
			b.parse.aux2 = uint8(p.firstNonspace - p.offset)
			b.info = unescapeString(strings.Trim(p.ln[p.firstNonspace+n:], " \t"))
			b.End = p.lineStart + len(p.ln)
			p.advanceToEnd()

		case !indented && c == '<' && func() bool {
			n = scanHTMLBlockStart(p.ln, p.firstNonspace)
			if n == 0 && contKind != Paragraph && !(!allMatched && d.blocks[p.current].Kind == Paragraph) {
				n = scanHTMLBlockStart7(p.ln, p.firstNonspace)
			}
			return n > 0
		}():
			*container = p.addChild(cont, HTMLBlock, p.lineStart+p.firstNonspace)
			d.blocks[*container].parse.extra = byte(n)

		case !indented && contKind == Paragraph && (c == '=' || c == '-') && func() bool { n = scanSetextLine(p.ln, p.firstNonspace); return n > 0 }():
			if p.resolveDefinitionsOpen(cont) {
				b := &d.blocks[cont]
				b.Kind = Heading
				b.Level = n
				b.End = p.lineStart + len(p.ln)
				p.advanceToEnd()
			}

		case !indented && !(contKind == Paragraph && !allMatched) && p.thematicBreakKillPos <= p.firstNonspace && func() bool { n = p.scanThematicBreak(p.firstNonspace); return n > 0 }():
			*container = p.addChild(cont, ThematicBreak, p.lineStart+p.firstNonspace)
			d.blocks[*container].End = p.lineStart + len(p.ln)
			p.advanceToEnd()

		case !indented && p.ext&ExtMath != 0 && (c == '$' || c == '\\') && p.mathStart(container):

		case !indented && p.ext&ExtFootnotes != 0 && c == '[' && depth < maxDepth && func() bool { n = scanFootnoteDef(p.ln, p.firstNonspace); return n > 0 }():
			label := p.ln[p.firstNonspace+2:]
			label = label[:strings.IndexByte(label, ']')]
			start := p.lineStart + p.firstNonspace
			p.advanceOffset(p.firstNonspace+n-p.offset, false)
			*container = p.addChild(cont, FootnoteDefinition, start)
			d.blocks[*container].info = label
			if key := normalizeLabel(label); d.notes[key] == 0 {
				if d.notes == nil {
					d.notes = map[string]int{}
				}
				d.notes[key] = *container
			}

		case (!indented || contKind == List) && p.indent < 4 && depth < maxDepth && p.listItemStart(container):

		case indented && !maybeLazy && !p.blank:
			p.advanceOffset(codeIndent, true)
			*container = p.addChild(cont, CodeBlock, p.lineStart+p.offset)

		case !indented && p.ext&ExtTables != 0 && contKind == Paragraph && p.tableStart(container):

		case !indented && p.ext&ExtTables != 0 && contKind == Table && !p.blank:
			p.tableRow(cont)
			*container = cont

		default:
			return
		}
		if b := &d.blocks[*container]; acceptsLines(b.Kind) && !b.parse.mathDone() || b.Kind == Table {
			return
		}
		maybeLazy = false
	}
}

// takesBlocks reports whether new blocks may start in block i: not in
// code, HTML or math still taking lines.
func (p *blockParser) takesBlocks(i int) bool {
	b := &p.d.blocks[i]
	switch b.Kind {
	case CodeBlock, HTMLBlock:
		return false
	case MathBlock:
		return b.parse.mathDone()
	}
	return true
}

// resolveDefinitionsOpen takes the definitions off the start of the open
// paragraph i before it becomes a setext heading, and reports whether
// text remains.
func (p *blockParser) resolveDefinitionsOpen(i int) bool {
	b := &p.d.blocks[i]
	if b.segB == b.segA {
		return false
	}
	if p.d.src[p.d.segs[b.segA].start] != '[' {
		return true
	}
	return p.resolveDefinitions(i)
}

// listItemStart opens a list item, and its list unless the container is
// a list it continues.
func (p *blockParser) listItemStart(container *int) bool {
	d := p.d
	cont := *container
	interrupts := d.blocks[cont].Kind == Paragraph
	pos := p.firstNonspace
	c := p.peek(pos)
	var ordered bool
	var marker byte
	number := 0
	switch {
	case c == '*' || c == '-' || c == '+':
		pos++
		if !isSpaceOrTab(p.peek(pos)) && !isLineEnd(p.peek(pos)) {
			return false
		}
		if interrupts {
			i := pos
			for isSpaceOrTab(p.peek(i)) {
				i++
			}
			if isLineEnd(p.peek(i)) {
				return false
			}
		}
		marker = c
	case isASCIIDigit(c):
		digits := 0
		for digits < 9 && isASCIIDigit(p.peek(pos)) {
			number = number*10 + int(p.peek(pos)-'0')
			pos++
			digits++
		}
		if interrupts && number != 1 {
			return false
		}
		c = p.peek(pos)
		if c != '.' && c != ')' {
			return false
		}
		pos++
		if !isSpaceOrTab(p.peek(pos)) && !isLineEnd(p.peek(pos)) {
			return false
		}
		if interrupts {
			i := pos
			for isSpaceOrTab(p.peek(i)) {
				i++
			}
			if isLineEnd(p.peek(i)) {
				return false
			}
		}
		ordered, marker = true, c
	default:
		return false
	}
	matched := pos - p.firstNonspace
	start := p.lineStart + p.firstNonspace
	markerOffset := p.indent
	p.advanceOffset(p.firstNonspace+matched-p.offset, false)
	savedTab, savedOffset, savedColumn := p.partiallyConsumedTab, p.offset, p.column
	for p.column-savedColumn <= 5 && isSpaceOrTab(p.peek(p.offset)) {
		p.advanceOffset(1, true)
	}
	i := p.column - savedColumn
	padding := matched + i
	if i >= 5 || i < 1 || isLineEnd(p.peek(p.offset)) {
		padding = matched + 1
		p.offset, p.column, p.partiallyConsumedTab = savedOffset, savedColumn, savedTab
		if i > 0 {
			p.advanceOffset(1, true)
		}
	}
	cb := &d.blocks[cont]
	if cb.Kind != List || cb.Ordered != ordered || cb.Marker != marker {
		cont = p.addChild(cont, List, start)
		l := &d.blocks[cont]
		l.Ordered, l.Marker, l.Number = ordered, marker, number
		l.parse.aux1, l.parse.aux2 = int32(markerOffset), uint8(padding)
	}
	item := p.addChild(cont, Item, start)
	it := &d.blocks[item]
	it.Ordered, it.Marker, it.Number = ordered, marker, number
	it.parse.aux1, it.parse.aux2 = int32(markerOffset), uint8(padding)
	it.End = p.lineStart + p.offset
	if p.ext&ExtTaskLists != 0 {
		p.taskMarker(item)
	}
	*container = item
	return true
}

// taskMarker reads [ ] or [x] at the start of an item's first line,
// followed by a space or a tab, as its task state.
func (p *blockParser) taskMarker(item int) {
	i := p.offset
	if p.partiallyConsumedTab {
		return
	}
	if p.peek(i) != '[' || p.peek(i+2) != ']' {
		return
	}
	c := p.peek(i + 1)
	if c != ' ' && c != 'x' && c != 'X' || !isSpaceOrTab(p.peek(i+3)) {
		return
	}
	// Text must follow, as GitHub asks.
	j := i + 3
	for isSpaceOrTab(p.peek(j)) {
		j++
	}
	if isLineEnd(p.peek(j)) {
		return
	}
	b := &p.d.blocks[item]
	if c == ' ' {
		b.Task = Unchecked
	} else {
		b.Task = Checked
	}
	p.advanceOffset(4, true)
}

// mathStart opens a block of display math at a line starting with $$ or
// \[, unless its closing delimiter comes before the end of the line with
// text after it, when it is math within a paragraph.
func (p *blockParser) mathStart(container *int) bool {
	rest := p.ln[p.firstNonspace:]
	var open, close string
	switch {
	case strings.HasPrefix(rest, "$$"):
		open, close = "$$", "$$"
	case strings.HasPrefix(rest, `\[`):
		open, close = `\[`, `\]`
	default:
		return false
	}
	body := rest[len(open):]
	done := false
	if j := strings.Index(body, close); j >= 0 {
		if strings.Trim(body[j+len(close):], " \t") != "" {
			return false
		}
		done = true
		body = body[:j]
	}
	start := p.lineStart + p.firstNonspace
	m := p.addChild(*container, MathBlock, start)
	b := &p.d.blocks[m]
	b.parse.setMathBracket(close == `\]`)
	b.parse.setMathDone(done)
	bs := start + len(open)
	for body != "" && (body[0] == ' ' || body[0] == '\t') {
		body, bs = body[1:], bs+1
	}
	body = strings.TrimRight(body, " \t")
	if body != "" {
		p.d.appendSeg(m, seg{start: int32(bs), end: int32(bs + len(body))})
		b = &p.d.blocks[m]
	}
	b.End = p.lineStart + len(p.ln)
	p.advanceToEnd()
	*container = m
	return true
}

// tableStart turns the last line of the paragraph container into a
// table's header when the line is a delimiter row of as many cells.
func (p *blockParser) tableStart(container *int) bool {
	d := p.d
	cont := *container
	b := &d.blocks[cont]
	if b.parse.tableTried() || b.segB == b.segA {
		return false
	}
	line := p.ln[p.firstNonspace:]
	var alignBuf [16]Align
	aligns, ok := scanDelimiterRowAppend(line, alignBuf[:0])
	if !ok {
		return false
	}
	h := d.segs[b.segB-1]
	header := d.src[h.start:h.end]
	if h.pad != 0 {
		return false
	}
	cells := splitRowAppend(header, d.rowCells)
	d.rowCells = cells
	if len(cells) != len(aligns) {
		b.parse.setTableTried(true)
		return false
	}
	parent := b.Parent
	var table int
	if b.segB-b.segA > 1 {
		b.segB--
		first := b.parse.firstLine
		p.current = p.finalize(cont)
		kept := len(d.blocks) > cont
		table = p.addChild(parent, Table, int(h.start))
		// Its header was the paragraph's last line: parsing anew starts
		// with the paragraph.
		t := &d.blocks[table]
		t.parse.firstLine = first
		t.parse.setQuiet(false)
		if kept {
			t.parse.joined = int32(cont)
		}
	} else {
		table = cont
		b.Kind = Table
		b.segA = b.segB
		d.clearBlockText(b)
	}
	t := &d.blocks[table]
	if len(d.lastAlign) == len(aligns) && slices.Equal(d.lastAlign, aligns) {
		t.Align = d.lastAlign
		d.lastAlign = nil
	} else {
		t.Align = slices.Clone(aligns)
	}
	t.parse.aux1 = int32(len(aligns))
	row := p.addChild(table, TableRow, int(h.start))
	d.blocks[row].Header = true
	p.addCells(row, int(h.start), header, cells, len(aligns))
	p.finalize(row)
	d.blocks[table].End = p.lineStart + len(p.ln)
	p.advanceToEnd()
	p.current = table
	p.lastMatchedContainer = table
	*container = table
	return true
}

// tableRow adds the line as a row of table t.
func (p *blockParser) tableRow(t int) {
	start := p.lineStart + p.firstNonspace
	line := p.ln[p.firstNonspace:]
	cells := splitRowAppend(line, p.d.rowCells)
	p.d.rowCells = cells
	d := p.d
	cols := int(d.blocks[t].parse.aux1)
	for p.current != t && d.blocks[p.current].parse.open() && p.isBelow(p.current, t) {
		p.current = p.finalize(p.current)
	}
	d.blocks = slices.Grow(d.blocks, 1+cols)
	d.segs = slices.Grow(d.segs, cols)
	row := len(d.blocks)
	segMark := int32(len(d.segs))
	tb := &d.blocks[t]
	prevRow := tb.parse.lastChild
	d.blocks = append(d.blocks, Block{
		Kind:    TableRow,
		Parent:  t,
		Start:   start,
		End:     start,
		Next:    row + 1 + cols,
		segA:    segMark,
		segB:    segMark,
		segMark: segMark,
		parse: blockState{
			firstLine: int32(p.lineStart),
			lastChild: -1,
			prev:      prevRow,
			startLine: int32(p.lineNum),
		},
	})
	tb.parse.lastChild = int32(row)
	p.addCells(row, start, line, cells, cols)
	d.blocks[row].Next = len(d.blocks)
	if end := d.blocks[row].End; end > d.blocks[t].End {
		d.blocks[t].End = end
	}
	p.advanceToEnd()
}

// addCells adds the cells of a row, as many as the table has columns,
// those missing empty.
func (p *blockParser) addCells(row, base int, line string, cells [][2]int, columns int) {
	if columns <= 0 {
		return
	}
	d := p.d
	d.blocks = slices.Grow(d.blocks, columns)
	d.segs = slices.Grow(d.segs, columns)
	lineEnd := base + len(line)
	lineNum := int32(p.lineNum)
	firstLine := int32(p.lineStart)
	prev := d.blocks[row].parse.lastChild
	rowEnd := d.blocks[row].End
	baseIdx := len(d.blocks)
	d.blocks = d.blocks[:baseIdx+columns]
	bs := d.blocks[baseIdx : baseIdx+columns]
	for k := range columns {
		at := lineEnd
		end := lineEnd
		hasText := false
		if k < len(cells) {
			at = base + cells[k][0]
			end = at
			if cells[k][1] > cells[k][0] {
				end = base + cells[k][1]
				hasText = true
			}
		}
		c := baseIdx + k
		segMark := int32(len(d.segs))
		segB := segMark
		if hasText {
			d.segs = append(d.segs, seg{start: int32(at), end: int32(end), cell: true})
			segB = segMark + 1
		}
		bs[k] = Block{
			Kind:    TableCell,
			Parent:  row,
			Start:   at,
			End:     end,
			Next:    c + 1,
			segA:    segMark,
			segB:    segB,
			segMark: segMark,
			parse: blockState{
				firstLine: firstLine,
				lastChild: -1,
				prev:      prev,
				startLine: lineNum,
			},
		}
		prev = int32(c)
		if end > rowEnd {
			rowEnd = end
		}
	}
	d.blocks[row].parse.lastChild = prev
	d.blocks[row].End = rowEnd
}

// addTextToContainer adds what remains of the line to container, or to
// the paragraph it lazily continues.
func (p *blockParser) addTextToContainer(container int) {
	d := p.d
	p.findFirstNonspace()
	cb := &d.blocks[container]
	if p.blank && cb.parse.lastChild >= 0 {
		d.blocks[cb.parse.lastChild].parse.setLastLineBlank(true)
	}
	ck := cb.Kind
	lastLineBlank := p.blank && ck != Quote && ck != Heading && ck != ThematicBreak &&
		!(ck == CodeBlock && cb.Fenced) && ck != MathBlock &&
		!(ck == Item && cb.parse.lastChild < 0 && int(cb.parse.startLine) == p.lineNum)
	cb.parse.setLastLineBlank(lastLineBlank)
	for t := cb.Parent; t >= 0; t = d.blocks[t].Parent {
		d.blocks[t].parse.setLastLineBlank(false)
	}

	if p.current != p.lastMatchedContainer && container == p.lastMatchedContainer && !p.blank && d.blocks[p.current].Kind == Paragraph {
		// A lazy continuation line.
		p.addLine(p.current)
		return
	}
	for p.current != p.lastMatchedContainer {
		p.current = p.finalize(p.current)
	}
	cb = &d.blocks[container]
	switch {
	case cb.Kind == CodeBlock:
		// A fence's opening line holds its info string, not code.
		if !cb.Fenced || int(cb.parse.startLine) != p.lineNum {
			p.addLine(container)
		}
	case cb.Kind == MathBlock && int(cb.parse.startLine) == p.lineNum:
		// Its opening line, which mathStart took.
	case cb.Kind == MathBlock && !cb.parse.mathDone():
		rest := p.ln[p.offset:]
		if cl := cb.parse.mathClose(); true {
			if j := strings.LastIndex(rest, cl); j >= 0 && strings.Trim(rest[j+len(cl):], " \t") == "" {
				if strings.Trim(rest[:j], " \t") != "" {
					p.addLine(container)
					cb = &d.blocks[container]
					d.segs[cb.segB-1].end = int32(p.lineStart + p.offset + j)
				}
				cb.parse.setMathDone(true)
				cb.End = p.lineStart + len(p.ln)
			} else {
				p.addLine(container)
			}
		}
	case cb.Kind == HTMLBlock:
		p.addLine(container)
		if htmlBlockEnds(int(int8(cb.parse.extra)), p.ln[p.firstNonspace:]) {
			container = p.finalize(container)
		}
	case p.blank:
	case acceptsLines(cb.Kind) && cb.Kind != MathBlock:
		if cb.Kind == Heading {
			p.addHeadingText(container)
		} else {
			p.advanceOffset(p.firstNonspace-p.offset, false)
			p.addLine(container)
		}
	default:
		container = p.addChild(container, Paragraph, p.lineStart+p.firstNonspace)
		p.advanceOffset(p.firstNonspace-p.offset, false)
		p.addLine(container)
	}
	p.current = container
}

// addHeadingText adds the text of an ATX heading, without its closing
// sequence of #.
func (p *blockParser) addHeadingText(h int) {
	p.advanceOffset(p.firstNonspace-p.offset, false)
	start, end := p.offset, len(p.ln)
	for end > start && isSpaceOrTab(p.ln[end-1]) {
		end--
	}
	k := end
	for k > start && p.ln[k-1] == '#' {
		k--
	}
	if k == start {
		end = start
	} else if k < end && isSpaceOrTab(p.ln[k-1]) {
		end = k
		for end > start && isSpaceOrTab(p.ln[end-1]) {
			end--
		}
	}
	p.d.appendSeg(h, seg{start: int32(p.lineStart + start), end: int32(p.lineStart + end)})
	p.block(h).End = p.lineStart + len(p.ln)
}

// scanThematicBreak returns the length of a thematic break at i, or 0,
// noting where scanning failed so that later tries on the line stop
// there.
func (p *blockParser) scanThematicBreak(i int) int {
	c := p.peek(i)
	if c != '*' && c != '_' && c != '-' {
		p.thematicBreakKillPos = i
		return 0
	}
	count := 1
	j := i + 1
	for ; j < len(p.ln); j++ {
		if p.ln[j] == c {
			count++
		} else if p.ln[j] != ' ' && p.ln[j] != '\t' {
			break
		}
	}
	if count >= 3 && j == len(p.ln) {
		return j - i + 1
	}
	p.thematicBreakKillPos = j
	return 0
}

// contentOf returns the content of leaf block i, as one string, and the
// source offset of its first byte when it is a slice of the source, else
// -1. Contiguous slices are returned directly from d.src without caching on
// the Block; only non-contiguous built strings are cached in Document.texts.
func (d *Document) contentOf(i int) (string, int) {
	b := &d.blocks[i]
	if b.segB == b.segA {
		return "", -1
	}
	if b.textIdx != 0 {
		return d.texts[b.textIdx-1], -1
	}
	segs := d.segsOf(b)
	if segs[0].cell {
		s := d.src[segs[0].start:segs[0].end]
		if strings.IndexByte(s, '\\') < 0 || !strings.Contains(s, `\|`) {
			return s, int(segs[0].start)
		}
		built := strings.ReplaceAll(s, `\|`, "|")
		d.texts = append(d.texts, built)
		b.textIdx = uint32(len(d.texts))
		return built, -1
	}
	if len(segs) == 1 && segs[0].pad == 0 {
		return d.src[segs[0].start:segs[0].end], int(segs[0].start)
	}
	// A slice of the source when the lines follow each other with \n.
	contiguous := true
	for k, s := range segs {
		if s.pad != 0 {
			contiguous = false
			break
		}
		if k < len(segs)-1 && (int(s.end) >= len(d.src) || d.src[s.end] != '\n' || segs[k+1].start != s.end+1) {
			contiguous = false
			break
		}
	}
	if contiguous {
		// Without the final newline, which nothing needs.
		last := segs[len(segs)-1]
		return d.src[segs[0].start:last.end], int(segs[0].start)
	}
	built := joinSegs(d.src, segs)
	d.texts = append(d.texts, built)
	b.textIdx = uint32(len(d.texts))
	return built, -1
}

// contentOfSrc returns b's content using an earlier source string src and
// its segs, used by edit to save oldInl after d.src has been updated.
func (d *Document) contentOfSrc(src string, b *Block, segs []seg) string {
	if len(segs) == 0 {
		return ""
	}
	if b.textIdx != 0 {
		return d.texts[b.textIdx-1]
	}
	if segs[0].cell {
		s := src[segs[0].start:segs[0].end]
		if strings.IndexByte(s, '\\') < 0 || !strings.Contains(s, `\|`) {
			return s
		}
		return strings.ReplaceAll(s, `\|`, "|")
	}
	if len(segs) == 1 && segs[0].pad == 0 {
		return src[segs[0].start:segs[0].end]
	}
	contiguous := true
	for k, s := range segs {
		if s.pad != 0 {
			contiguous = false
			break
		}
		if k < len(segs)-1 && (int(s.end) >= len(src) || src[s.end] != '\n' || segs[k+1].start != s.end+1) {
			contiguous = false
			break
		}
	}
	if contiguous {
		return src[segs[0].start:segs[len(segs)-1].end]
	}
	return joinSegs(src, segs)
}

func joinSegs(src string, segs []seg) string {
	total := len(segs) - 1
	for _, s := range segs {
		total += int(s.pad) + int(s.end-s.start)
	}
	var sb strings.Builder
	sb.Grow(total)
	for k, s := range segs {
		for range s.pad {
			sb.WriteByte(' ')
		}
		sb.WriteString(src[s.start:s.end])
		if k < len(segs)-1 {
			sb.WriteByte('\n')
		}
	}
	return sb.String()
}

// sourceMap maps offsets in the content of a block to the source.
type sourceMap struct {
	d     *Document
	i     int
	textS int
	// marks are, for content that is not a slice of the source, the
	// offset in it where each line starts, or in a table cell the offsets
	// of the | written \|.
	marks []int
}

// sourceMap returns the map of block i's content, valid until the
// block or the next map changes. Maps of content joined from lines look
// up an offset by binary search, so that the offsets of all the inlines
// of a paragraph of many lines take n log n time, not quadratic.
func (d *Document) sourceMap(i, textS int) sourceMap {
	m := sourceMap{d: d, i: i, textS: textS}
	if textS >= 0 {
		return m
	}
	b := &d.blocks[i]
	marks := d.marks[:0]
	segs := d.segsOf(b)
	if len(segs) > 0 && segs[0].cell {
		src := d.src[segs[0].start:segs[0].end]
		d.steps += len(src)
		o := 0
		for j := 0; j < len(src); j++ {
			if src[j] == '\\' && j+1 < len(src) && src[j+1] == '|' {
				j++
				marks = append(marks, o)
			}
			o++
		}
	} else {
		d.steps += len(segs)
		o := 0
		for _, s := range segs {
			marks = append(marks, o)
			o += int(s.pad) + int(s.end-s.start) + 1
		}
	}
	d.marks, m.marks = marks, marks
	return m
}

// source returns the source offset of byte off of the content.
func (m sourceMap) source(off int) int {
	m.d.steps++
	if m.textS >= 0 {
		return m.textS + off
	}
	b := &m.d.blocks[m.i]
	segs := m.d.segsOf(b)
	if len(segs) == 0 {
		return b.Start
	}
	if s := segs[0]; s.cell {
		// Each \| read as | shifts what follows by one.
		n := int(s.end-s.start) - len(m.marks)
		if off > n {
			return int(s.start) + min(off, int(s.end-s.start))
		}
		k, _ := slices.BinarySearch(m.marks, off)
		return int(s.start) + off + k
	}
	// The line holding off: the last starting at or before it.
	k, _ := slices.BinarySearch(m.marks, off+1)
	s := segs[k-1]
	return int(s.start) + max(min(off-m.marks[k-1]-int(s.pad), int(s.end-s.start)), 0)
}
