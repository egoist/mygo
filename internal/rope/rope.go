// Package rope stores text as a persistent tree of chunks of UTF-8: an
// AVL tree whose leaves own up to 4 KB of the text each, and whose nodes
// sum the bytes, runes, UTF-16 units and newlines below them, as Zed's
// rope sums its chunks. An edit copies the chunks it touches and the path
// to them and shares the rest of the tree with the text before it, so a
// version of the text is a pointer, kept as long as wanted and read from
// any goroutine while others are made. ui.TextBuffer and ui/editor's
// buffers keep their text in it.
package rope

import (
	"encoding/binary"
	"fmt"
	"io"
	"strings"
	"sync/atomic"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"
)

// ChunkBytes is the most bytes a leaf holds.
const ChunkBytes = 4096

// Node is a node of the tree: a leaf holding text, or a branch of two.
// A nil node is the empty text.
type Node struct {
	left, right *Node
	text        string // only leaves own bytes
	sum         Summary
	height      int
	// newlines, of a leaf, is where its line feeds are (*lineIndex), made
	// the first time a line is looked for in it (lines): a leaf never
	// changes, and versions of a text share it.
	newlines unsafe.Pointer
}

// lineIndex is where the line feeds of a leaf are: at bytes and at runes.
type lineIndex struct{ bytes, runes []uint16 }

var emptyLineIndex lineIndex

// lines returns where the line feeds of leaf n are, in bytes and runes.
func (n *Node) lines() *lineIndex {
	if n.sum.Lines == 0 {
		return &emptyLineIndex
	}
	if p := atomic.LoadPointer(&n.newlines); p != nil {
		return (*lineIndex)(p)
	}
	var x *lineIndex
	if n.sum.Bytes == n.sum.Runes {
		// Every rune in the leaf is one byte, so byte and rune offsets match.
		bytes := make([]uint16, n.sum.Lines)
		j := 0
		for i := 0; j < len(bytes) && i < len(n.text); {
			k := strings.IndexByte(n.text[i:], '\n')
			if k < 0 {
				break
			}
			bytes[j] = uint16(i + k)
			j++
			i += k + 1
		}
		bytes = bytes[:j]
		x = &lineIndex{bytes: bytes, runes: bytes}
	} else {
		buf := make([]uint16, 2*n.sum.Lines)
		bytes, runesIdx := buf[:n.sum.Lines], buf[n.sum.Lines:]
		runes, j := 0, 0
		for i := 0; j < len(bytes) && i < len(n.text); {
			k := strings.IndexByte(n.text[i:], '\n')
			if k < 0 {
				break
			}
			runes += utf8.RuneCountInString(n.text[i : i+k])
			bytes[j] = uint16(i + k)
			runesIdx[j] = uint16(runes)
			runes++
			j++
			i += k + 1
		}
		x = &lineIndex{bytes: bytes[:j], runes: runesIdx[:j]}
	}
	atomic.StorePointer(&n.newlines, unsafe.Pointer(x))
	return x
}

// countLess returns the number of entries in sorted slice a strictly less than x.
func countLess(a []uint16, x uint16) int {
	lo, hi := 0, len(a)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if a[mid] < x {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return lo
}

// leafLinesBefore returns the number of '\n' bytes in leaf n.text[:off],
// where 0 <= off <= len(n.text).
func leafLinesBefore(n *Node, off int) int {
	if off <= 0 || n.sum.Lines == 0 {
		return 0
	}
	if off >= len(n.text) {
		return n.sum.Lines
	}
	if p := atomic.LoadPointer(&n.newlines); p != nil {
		return countLess((*lineIndex)(p).bytes, uint16(off))
	}
	if off <= len(n.text)-off {
		return strings.Count(n.text[:off], "\n")
	}
	return n.sum.Lines - strings.Count(n.text[off:], "\n")
}

// LineStartRunes returns the rune line starts at, as Prefix of LineStart
// counts it, without counting the runes before it in its chunk.
func LineStartRunes(n *Node, line int) int {
	if line <= 0 {
		return 0
	}
	if line > Sum(n).Lines {
		return Sum(n).Runes
	}
	runes := 0
	for n.left != nil {
		if line <= n.left.sum.Lines {
			n = n.left
		} else {
			line -= n.left.sum.Lines
			runes += n.left.sum.Runes
			n = n.right
		}
	}
	return runes + int(n.lines().runes[line-1]) + 1
}

// Summary counts a text: its bytes, runes, UTF-16 units and newlines.
type Summary struct{ Bytes, Runes, Units, Lines int }

func (a Summary) add(b Summary) Summary {
	return Summary{a.Bytes + b.Bytes, a.Runes + b.Runes, a.Units + b.Units, a.Lines + b.Lines}
}

func (a Summary) sub(b Summary) Summary {
	return Summary{a.Bytes - b.Bytes, a.Runes - b.Runes, a.Units - b.Units, a.Lines - b.Lines}
}

// Sum returns the summary of the text of n.
func Sum(n *Node) Summary {
	if n == nil {
		return Summary{}
	}
	return n.sum
}

func height(n *Node) int {
	if n == nil {
		return 0
	}
	return n.height
}

// Summarize counts s.
func Summarize(s string) Summary {
	i := firstNonASCII(s)
	if i == len(s) {
		return Summary{len(s), len(s), len(s), strings.Count(s, "\n")}
	}
	runes, extra, lines := i, 0, 0
	if i > 0 {
		lines = strings.Count(s[:i], "\n")
	}
	n := len(s)
	for i < n {
		b := s[i]
		if b < utf8.RuneSelf {
			for {
				if b == '\n' {
					lines++
				}
				runes++
				i++
				if i >= n {
					return Summary{n, runes, runes + extra, lines}
				}
				b = s[i]
				if b >= utf8.RuneSelf {
					break
				}
			}
		}
		if b < 0xE0 {
			if b >= 0xC2 && i+1 < n && s[i+1]^0x80 < 0x40 {
				i += 2
			} else {
				i++
			}
			runes++
			continue
		}
		if b < 0xF0 {
			if i+2 < n {
				c := s[i : i+3]
				b1, b2 := c[1], c[2]
				if b != 0xE0 && b != 0xED {
					if (b1^0x80)|(b2^0x80) < 0x40 {
						i += 3
						runes++
						continue
					}
				} else if b2^0x80 < 0x40 &&
					(b == 0xE0 && b1-0xA0 < 0x20 || b == 0xED && b1-0x80 < 0x20) {
					i += 3
					runes++
					continue
				}
			}
			i++
			runes++
			continue
		}
		if b <= 0xF4 && i+3 < n {
			c := s[i : i+4]
			b1, b2, b3 := c[1], c[2], c[3]
			if (b2^0x80)|(b3^0x80) < 0x40 &&
				(b != 0xF0 && b != 0xF4 && b1^0x80 < 0x40 ||
					b == 0xF0 && b1-0x90 < 0x30 ||
					b == 0xF4 && b1-0x80 < 0x10) {
				i += 4
				runes++
				extra++
				continue
			}
		}
		i++
		runes++
	}
	return Summary{n, runes, runes + extra, lines}
}

// CountRunes counts the runes of s, ASCII eight bytes at a time, as most
// code and logs are.
func CountRunes(s string) int {
	if isASCII(s) {
		return len(s)
	}
	return utf8.RuneCountInString(s)
}

func isASCII(s string) bool {
	for len(s) >= 8 {
		if binary.LittleEndian.Uint64([]byte(s))&0x8080808080808080 != 0 {
			return false
		}
		s = s[8:]
	}
	for i := range len(s) {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// firstNonASCII returns the byte index of the first byte >= utf8.RuneSelf,
// or len(s) if s is pure ASCII.
func firstNonASCII(s string) int {
	n := len(s)
	if n == 0 {
		return 0
	}
	rem := unsafe.Slice(unsafe.StringData(s), n)
	for len(rem) >= 32 {
		c := rem[:32:32]
		w := binary.LittleEndian.Uint64(c[0:8]) |
			binary.LittleEndian.Uint64(c[8:16]) |
			binary.LittleEndian.Uint64(c[16:24]) |
			binary.LittleEndian.Uint64(c[24:32])
		if w&0x8080808080808080 != 0 {
			break
		}
		rem = rem[32:]
	}
	for len(rem) >= 8 {
		c := rem[:8:8]
		if binary.LittleEndian.Uint64(c)&0x8080808080808080 != 0 {
			break
		}
		rem = rem[8:]
	}
	for i, b := range rem {
		if b >= utf8.RuneSelf {
			return n - len(rem) + i
		}
	}
	return n
}

func leaf(s string) *Node {
	if s == "" {
		return nil
	}
	return &Node{text: strings.Clone(s), sum: Summarize(s), height: 1}
}

func branch(a, b *Node) *Node {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	return &Node{left: a, right: b, sum: a.sum.add(b.sum), height: 1 + max(a.height, b.height)}
}

func balance(n *Node) *Node {
	if height(n.left)-height(n.right) > 1 {
		a := n.left
		if height(a.left) < height(a.right) {
			b := a.right
			a = branch(branch(a.left, b.left), b.right)
		}
		return branch(a.left, branch(a.right, n.right))
	}
	if height(n.right)-height(n.left) > 1 {
		b := n.right
		if height(b.right) < height(b.left) {
			a := b.left
			b = branch(a.left, branch(a.right, b.right))
		}
		return branch(branch(n.left, b.left), b.right)
	}
	return n
}

// Join returns the text of a followed by that of b.
func Join(a, b *Node) *Node {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	if a.left == nil && b.left == nil && a.sum.Bytes+b.sum.Bytes <= ChunkBytes {
		return mergeLeaves(a, b)
	}
	if a.height > b.height+1 {
		return balance(branch(a.left, Join(a.right, b)))
	}
	if b.height > a.height+1 {
		return balance(branch(Join(a, b.left), b.right))
	}
	return branch(a, b)
}

func mergeLeaves(a, b *Node) *Node {
	buf := make([]byte, len(a.text)+len(b.text))
	copy(buf, a.text)
	copy(buf[len(a.text):], b.text)
	s := unsafe.String(unsafe.SliceData(buf), len(buf))
	var sum Summary
	if utf8.RuneStart(b.text[0]) {
		sum = a.sum.add(b.sum)
	} else {
		sum = Summarize(s)
	}
	return &Node{text: s, sum: sum, height: 1}
}

// buildSubtreeLeaves caps the leaves per contiguous subtree slab in Build
// (at most 8 leaves + 7 internal branches = 15 Nodes, referencing only
// those 8 leaves so a surviving fragment cannot pin unrelated subtrees).
const buildSubtreeLeaves = 8

// Build returns a tree of s, owning its bytes, so that a small surviving
// fragment cannot pin a large input string.
func Build(s string) *Node {
	if s == "" {
		return nil
	}
	if len(s) <= ChunkBytes {
		return leaf(s)
	}
	var cutsBuf [buildSubtreeLeaves + 1]int
	cuts := cutsBuf[:1] // cuts[0] = 0
	if est := len(s)/ChunkBytes + 2; est > len(cutsBuf) {
		cuts = make([]int, 1, est)
	}
	for start := 0; start < len(s); {
		end := start + min(ChunkBytes, len(s)-start)
		if end < len(s) && !utf8.RuneStart(s[end]) {
			// Only a rune starting in the preceding three bytes can cross
			// the cut. Decode forward to keep malformed bytes one byte each.
			cut := end
			end -= utf8.UTFMax - 1
			for end < cut {
				_, n := utf8.DecodeRuneInString(s[end:])
				end += n
			}
		}
		cuts = append(cuts, end)
		start = end
	}
	return buildNodes(s, cuts, 0, len(cuts)-1)
}

func buildNodes(s string, cuts []int, a, z int) *Node {
	if z-a <= buildSubtreeLeaves {
		slab := make([]Node, 2*(z-a)-1)
		n, _ := buildSlab(s, cuts, a, z, slab, 0)
		return n
	}
	m := (a + z) / 2
	return branch(buildNodes(s, cuts, a, m), buildNodes(s, cuts, m, z))
}

func buildSlab(s string, cuts []int, a, z int, slab []Node, next int) (*Node, int) {
	if z-a == 1 {
		chunk := s[cuts[a]:cuts[a+1]]
		n := &slab[next]
		*n = Node{text: strings.Clone(chunk), sum: Summarize(chunk), height: 1}
		return n, next + 1
	}
	m := (a + z) / 2
	l, next := buildSlab(s, cuts, a, m, slab, next)
	r, next := buildSlab(s, cuts, m, z, slab, next)
	n := &slab[next]
	*n = Node{left: l, right: r, sum: l.sum.add(r.sum), height: 1 + max(l.height, r.height)}
	return n, next + 1
}

// Split returns the text before byte at and the text from it.
func Split(n *Node, at int) (*Node, *Node) {
	if n == nil {
		return nil, nil
	}
	if at <= 0 {
		return nil, n
	}
	if at >= n.sum.Bytes {
		return n, nil
	}
	if n.left == nil {
		return splitLeaf(n, at)
	}
	if at < n.left.sum.Bytes {
		a, b := Split(n.left, at)
		return a, Join(b, n.right)
	}
	a, b := Split(n.right, at-n.left.sum.Bytes)
	return Join(n.left, a), b
}

func leafClone(s string, sum Summary) *Node {
	return &Node{text: strings.Clone(s), sum: sum, height: 1}
}

func splitLeaf(n *Node, at int) (*Node, *Node) {
	var leftSum, rightSum Summary
	if n.sum.Bytes == n.sum.Runes {
		leftLines := leafLinesBefore(n, at)
		leftSum = Summary{at, at, at, leftLines}
		rightSum = n.sum.sub(leftSum)
	} else if utf8.RuneStart(n.text[at]) {
		if at <= len(n.text)-at {
			leftSum = Summarize(n.text[:at])
			rightSum = n.sum.sub(leftSum)
		} else {
			rightSum = Summarize(n.text[at:])
			leftSum = n.sum.sub(rightSum)
		}
	} else {
		leftSum = Summarize(n.text[:at])
		rightSum = Summarize(n.text[at:])
	}
	return leafClone(n.text[:at], leftSum), leafClone(n.text[at:], rightSum)
}

// ReplaceBytes returns the text with bytes a to b replaced by s.
func ReplaceBytes(n *Node, a, b int, s string) *Node {
	total := Sum(n).Bytes
	a, b = max(0, min(a, total)), max(0, min(b, total))
	if a > b {
		a, b = b, a
	}
	if n == nil {
		return Build(s)
	}
	// Fast path: when [a, b] lies within one leaf and the resulting leaf
	// stays in [1, max(ChunkBytes, len(cur.text))], rebuild just that leaf
	// and its ancestors in a single descent without splitting, joining, or
	// rescanning the chunk.
	const maxDepth = 64
	var path [maxDepth]*Node
	var wentLeft uint64
	depth := 0
	cur, lo, hi := n, a, b
	inLeaf := true
	for cur.left != nil {
		if depth >= maxDepth {
			inLeaf = false
			break
		}
		lb := cur.left.sum.Bytes
		if hi <= lb {
			path[depth] = cur
			wentLeft |= 1 << depth
			depth++
			cur = cur.left
		} else if lo >= lb {
			path[depth] = cur
			depth++
			lo -= lb
			hi -= lb
			cur = cur.right
		} else {
			inLeaf = false
			break
		}
	}
	if inLeaf {
		newLen := len(cur.text) - (hi - lo) + len(s)
		if newLen > 0 && (newLen <= ChunkBytes || newLen <= len(cur.text)) {
			buf := make([]byte, newLen)
			copy(buf, cur.text[:lo])
			copy(buf[lo:], s)
			copy(buf[lo+len(s):], cur.text[hi:])
			newText := unsafe.String(unsafe.SliceData(buf), newLen)
			newSum := replaceLeafSummary(cur, lo, hi, s, newText)
			child := &Node{text: newText, sum: newSum, height: 1}
			delta := newSum.sub(cur.sum)
			for i := depth - 1; i >= 0; i-- {
				p := path[i]
				if wentLeft&(1<<i) != 0 {
					child = &Node{left: child, right: p.right, sum: p.sum.add(delta), height: p.height}
				} else {
					child = &Node{left: p.left, right: child, sum: p.sum.add(delta), height: p.height}
				}
			}
			return child
		}
	}
	left, rest := Split(n, a)
	_, right := Split(rest, b-a)
	return Join(Join(left, Build(s)), right)
}

func replaceLeafSummary(cur *Node, lo, hi int, s, newText string) Summary {
	loClean := lo == 0 || cur.text[lo-1] < utf8.RuneSelf
	if !loClean && cur.sum.Bytes != cur.sum.Runes {
		_, sz := utf8.DecodeLastRuneInString(cur.text[:lo])
		loClean = sz > 1
	}
	hiClean := hi == len(cur.text) || utf8.RuneStart(cur.text[hi])
	if !loClean || !hiClean {
		return Summarize(newText)
	}
	var delSum Summary
	if lo < hi {
		if cur.sum.Bytes == cur.sum.Runes {
			delLines := 0
			if cur.sum.Lines > 0 {
				if hi-lo == 1 {
					if cur.text[lo] == '\n' {
						delLines = 1
					}
				} else {
					delLines = strings.Count(cur.text[lo:hi], "\n")
				}
			}
			delSum = Summary{hi - lo, hi - lo, hi - lo, delLines}
		} else {
			delSum = Summarize(cur.text[lo:hi])
		}
	}
	var addSum Summary
	if len(s) == 1 && s[0] < utf8.RuneSelf {
		addLines := 0
		if s[0] == '\n' {
			addLines = 1
		}
		addSum = Summary{1, 1, 1, addLines}
	} else if s != "" {
		addSum = Summarize(s)
	}
	return cur.sum.sub(delSum).add(addSum)
}

// Replace returns the text with runes start to end replaced by s.
func Replace(n *Node, start, end int, s string) *Node {
	total := Sum(n).Runes
	a, z := max(0, min(start, end, total)), max(0, min(max(start, end), total))
	return ReplaceBytes(n, ByteOfRune(n, a), ByteOfRune(n, z), s)
}

// ByteOfRune returns the byte rune index starts at.
func ByteOfRune(n *Node, index int) int {
	index = max(0, min(index, Sum(n).Runes))
	offset := 0
	for n != nil && n.left != nil {
		if index < n.left.sum.Runes {
			n = n.left
		} else {
			index -= n.left.sum.Runes
			offset += n.left.sum.Bytes
			n = n.right
		}
	}
	if n == nil {
		return offset
	}
	if n.sum.Bytes == n.sum.Runes {
		return offset + index
	}
	for at := range n.text {
		if index == 0 {
			return offset + at
		}
		index--
	}
	return offset + len(n.text)
}

// ByteAfterRunes returns the byte count runes after byte from, which
// starts a rune, or the end of the text: it reads on from from rather
// than from the start of the chunk holding it, as ByteOfRune does, so a
// walk through the text in order reads each byte once.
func ByteAfterRunes(n *Node, from, count int) int {
	end := Sum(n).Bytes
	at := max(0, min(from, end))
	if count <= 0 || at >= end {
		return at
	}
	at, _ = byteAfterRunes(n, 0, at, count)
	return at
}

func byteAfterRunes(n *Node, off, at, count int) (int, int) {
	if n == nil || count <= 0 || off+n.sum.Bytes <= at {
		return at, count
	}
	if off >= at && count >= n.sum.Runes {
		return off + n.sum.Bytes, count - n.sum.Runes
	}
	if n.left == nil {
		lo := max(at-off, 0)
		if n.sum.Bytes == n.sum.Runes {
			avail := len(n.text) - lo
			if count <= avail {
				return off + lo + count, 0
			}
			return off + len(n.text), count - avail
		}
		if lo > 0 && lo < len(n.text)-lo && count >= n.sum.Runes && utf8.RuneStart(n.text[lo]) {
			avail := n.sum.Runes - CountRunes(n.text[:lo])
			return off + len(n.text), count - avail
		}
		s := n.text[lo:]
		for i := range s {
			if count == 0 {
				return off + lo + i, 0
			}
			count--
		}
		return off + len(n.text), count
	}
	at, count = byteAfterRunes(n.left, off, at, count)
	if count <= 0 {
		return at, 0
	}
	return byteAfterRunes(n.right, off+n.left.sum.Bytes, at, count)
}

// RuneOfUnit returns the rune holding UTF-16 unit index, or after it.
func RuneOfUnit(n *Node, index int) int {
	if index <= 0 {
		return 0
	}
	offset := 0
	for n != nil && n.left != nil {
		if index < n.left.sum.Units {
			n = n.left
		} else {
			index -= n.left.sum.Units
			offset += n.left.sum.Runes
			n = n.right
		}
	}
	if n == nil {
		return offset
	}
	if n.sum.Runes == n.sum.Units {
		return offset + min(index, n.sum.Runes)
	}
	for _, r := range n.text {
		count := utf16.RuneLen(r)
		if index < count {
			break
		}
		index -= count
		offset++
	}
	return offset
}

// ByteOfUnit returns the byte of UTF-16 unit index, rounded down to a
// rune.
func ByteOfUnit(n *Node, index int) int {
	if index <= 0 {
		return 0
	}
	off := 0
	for n != nil && n.left != nil {
		if index < n.left.sum.Units {
			n = n.left
		} else {
			index -= n.left.sum.Units
			off += n.left.sum.Bytes
			n = n.right
		}
	}
	if n == nil {
		return off
	}
	if n.sum.Bytes == n.sum.Runes {
		return off + min(index, n.sum.Bytes)
	}
	for i, c := range n.text {
		k := utf16.RuneLen(c)
		if k < 0 {
			k = 1
		}
		if index < k {
			return off + i
		}
		index -= k
	}
	return off + len(n.text)
}

// Prefix returns the summary of the text before byte at.
func Prefix(n *Node, at int) Summary {
	if n == nil || at <= 0 {
		return Summary{}
	}
	if at >= n.sum.Bytes {
		return n.sum
	}
	var sum Summary
	for n.left != nil {
		lb := n.left.sum.Bytes
		if at < lb {
			n = n.left
		} else if at == lb {
			return sum.add(n.left.sum)
		} else {
			at -= lb
			sum = sum.add(n.left.sum)
			n = n.right
		}
	}
	if at >= n.sum.Bytes {
		return sum.add(n.sum)
	}
	if n.sum.Bytes == n.sum.Runes {
		return sum.add(Summary{at, at, at, leafLinesBefore(n, at)})
	}
	if at > len(n.text)-at && utf8.RuneStart(n.text[at]) {
		return sum.add(n.sum.sub(Summarize(n.text[at:])))
	}
	return sum.add(Summarize(n.text[:at]))
}

// LineStart returns the byte line starts at, the end of the text past
// the last line.
func LineStart(n *Node, line int) int {
	if line <= 0 {
		return 0
	}
	if line > Sum(n).Lines {
		return Sum(n).Bytes
	}
	offset := 0
	for n.left != nil {
		if line <= n.left.sum.Lines {
			n = n.left
		} else {
			line -= n.left.sum.Lines
			offset += n.left.sum.Bytes
			n = n.right
		}
	}
	from := 0
	if line > 0 {
		from = int(n.lines().bytes[line-1]) + 1
	}
	return offset + from
}

// Read writes the bytes start to end to out.
func Read(n *Node, start, end int, out *strings.Builder) {
	if n == nil {
		return
	}
	start, end = max(0, start), min(end, n.sum.Bytes)
	if start >= end {
		return
	}
	if n.left == nil {
		out.WriteString(n.text[start:end])
		return
	}
	split := n.left.sum.Bytes
	if start < split {
		Read(n.left, start, min(end, split), out)
	}
	if end > split {
		Read(n.right, max(0, start-split), end-split, out)
	}
}

// Chunks calls fn with the text from a to b, a piece at a time, until fn
// returns false.
func Chunks(n *Node, a, b int, fn func(s string) bool) {
	a, b = max(0, a), min(b, Sum(n).Bytes)
	if a >= b {
		return
	}
	chunksWalk(n, 0, a, b, fn)
}

func chunksWalk(n *Node, off, a, b int, fn func(s string) bool) bool {
	if n == nil || off >= b || off+n.sum.Bytes <= a {
		return true
	}
	if n.left == nil {
		lo, hi := max(a-off, 0), min(b-off, len(n.text))
		return fn(n.text[lo:hi])
	}
	return chunksWalk(n.left, off, a, b, fn) && chunksWalk(n.right, off+n.left.sum.Bytes, a, b, fn)
}

// WriteTo writes the text to w, a chunk at a time.
func WriteTo(n *Node, w io.Writer) (int64, error) {
	var total int64
	var err error
	Chunks(n, 0, Sum(n).Bytes, func(s string) bool {
		var k int
		k, err = io.WriteString(w, s)
		total += int64(k)
		if err == nil && k != len(s) {
			err = io.ErrShortWrite
		}
		return err == nil
	})
	return total, err
}

// Check reports what is wrong with the tree, for tests: an oversized or
// miscounted leaf, or an unbalanced or miscounted branch.
func Check(n *Node) error {
	_, err := check(n)
	return err
}

func check(n *Node) (Summary, error) {
	if n == nil {
		return Summary{}, nil
	}
	if n.left == nil {
		if len(n.text) > ChunkBytes+3 || n.sum != Summarize(n.text) || n.height != 1 {
			return Summary{}, fmt.Errorf("rope: invalid leaf %q", n.text)
		}
		return n.sum, nil
	}
	a, err := check(n.left)
	if err != nil {
		return a, err
	}
	b, err := check(n.right)
	if err != nil {
		return b, err
	}
	d := n.left.height - n.right.height
	if d < -1 || d > 1 || n.height != 1+max(n.left.height, n.right.height) || n.sum != a.add(b) {
		return Summary{}, fmt.Errorf("rope: invalid branch of height %d", n.height)
	}
	return n.sum, nil
}
