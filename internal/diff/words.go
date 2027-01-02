package diff

import (
	"unicode"
	"unicode/utf8"
)

// Range is a range of bytes, Start to End.
type Range struct{ Start, End int }

// Words compares two texts word by word, as review tools highlight what
// changed within lines: words (letters, digits and underscores), runs of
// whitespace and other characters one at a time. It returns the byte
// ranges of a and b that changed, joined across the whitespace between
// them, and how much of the two texts stayed the same, from 0 to 1, by
// their bytes.
func Words(a, b string) (ra, rb []Range, same float64) {
	return tokens(a, b, false)
}

// Chars compares two texts character by character, as Words does by words.
func Chars(a, b string) (ra, rb []Range, same float64) {
	return tokens(a, b, true)
}

func tokens(a, b string, byChar bool) (ra, rb []Range, same float64) {
	if a == b {
		return nil, nil, 1
	}
	var stackA, stackB [64]Range
	var ta, tb []Range
	if byChar {
		ta = charTokens(a, stackA[:0])
		tb = charTokens(b, stackB[:0])
	} else {
		ta = wordTokens(a, stackA[:0])
		tb = wordTokens(b, stackB[:0])
	}
	// Trim common token prefix and suffix before interning.
	p := 0
	for p < len(ta) && p < len(tb) && a[ta[p].Start:ta[p].End] == b[tb[p].Start:tb[p].End] {
		p++
	}
	s := 0
	for len(ta)-s > p && len(tb)-s > p &&
		a[ta[len(ta)-1-s].Start:ta[len(ta)-1-s].End] == b[tb[len(tb)-1-s].Start:tb[len(tb)-1-s].End] {
		s++
	}
	taMid, tbMid := ta[p:len(ta)-s], tb[p:len(tb)-s]
	changed := 0
	if len(taMid) == 0 || len(tbMid) == 0 {
		if len(taMid) > 0 {
			ra = join(ra, Range{taMid[0].Start, taMid[len(taMid)-1].End}, a)
			changed += taMid[len(taMid)-1].End - taMid[0].Start
		}
		if len(tbMid) > 0 {
			rb = join(rb, Range{tbMid[0].Start, tbMid[len(tbMid)-1].End}, b)
			changed += tbMid[len(tbMid)-1].End - tbMid[0].Start
		}
	} else {
		var stackIDs [64]int32
		var buf []int32
		if total := len(taMid) + len(tbMid); total <= len(stackIDs) {
			buf = stackIDs[:total]
		} else {
			buf = make([]int32, total)
		}
		ia, ib, numIDs := internRanges(a, taMid, b, tbMid, buf)
		var stackDense [64]denseRec
		var stackMarks [128]byte
		d := differ{a: ia, b: ib, numIDs: numIDs}
		if numIDs <= len(stackDense) {
			d.dense = stackDense[:numIDs]
		}
		if len(ia)+len(ib) <= len(stackMarks) {
			d.da, d.db = stackMarks[:len(ia):len(ia)], stackMarks[len(ia):len(ia)+len(ib)]
		}
		d.histogram(0, len(ia), 0, len(ib), 0)
		// Consume marks directly without allocating an intermediate []Hunk.
		da, db := d.da, d.db
		for i, j := 0, 0; i < len(da) || j < len(db); {
			if i < len(da) && j < len(db) && da[i] == 0 && db[j] == 0 {
				i++
				j++
				continue
			}
			a0, b0 := i, j
			for i < len(da) && da[i] != 0 {
				i++
			}
			for j < len(db) && db[j] != 0 {
				j++
			}
			if a0 < i {
				ra = join(ra, Range{taMid[a0].Start, taMid[i-1].End}, a)
				changed += taMid[i-1].End - taMid[a0].Start
			}
			if b0 < j {
				rb = join(rb, Range{tbMid[b0].Start, tbMid[j-1].End}, b)
				changed += tbMid[j-1].End - tbMid[b0].Start
			}
			if a0 == i && b0 == j {
				if i < len(da) {
					i++
				}
				if j < len(db) {
					j++
				}
			}
		}
	}
	if total := len(a) + len(b); total > 0 {
		same = 1 - float64(changed)/float64(total)
	} else {
		same = 1
	}
	return ra, rb, same
}

func internRanges(a string, ta []Range, b string, tb []Range, buf []int32) ([]int32, []int32, int) {
	ia, ib := buf[:len(ta):len(ta)], buf[len(ta):]
	initSize := 32
	if want := max(len(ta), len(tb)) * 2; want > initSize {
		for initSize < want && initSize < 256 {
			initSize *= 2
		}
	}
	var stackSlots [64]internSlot
	var slots []internSlot
	if initSize <= len(stackSlots) {
		slots = stackSlots[:initSize]
	} else {
		slots = make([]internSlot, initSize)
	}
	mask := uint32(len(slots) - 1)
	limit := len(slots) / 2
	seed := hashSeed
	numIDs := int32(0)
	for i, r := range ta {
		v := a[r.Start:r.End]
		h := hashString(v, seed)
		for idx := h & mask; ; idx = (idx + 1) & mask {
			sl := slots[idx]
			if sl.val == 0 {
				id := numIDs
				numIDs++
				slots[idx] = internSlot{hash: h, val: int32(i + 1)}
				ia[i] = id
				if int(numIDs) >= limit {
					slots = growInternSlots(slots, len(slots)*2)
					mask = uint32(len(slots) - 1)
					limit = len(slots) / 2
				}
				break
			}
			if sl.hash == h {
				rr := ta[sl.val-1]
				if a[rr.Start:rr.End] == v {
					ia[i] = ia[sl.val-1]
					break
				}
			}
		}
	}
	for i, r := range tb {
		v := b[r.Start:r.End]
		h := hashString(v, seed)
		for idx := h & mask; ; idx = (idx + 1) & mask {
			sl := slots[idx]
			if sl.val == 0 {
				id := numIDs
				numIDs++
				slots[idx] = internSlot{hash: h, val: ^int32(i)}
				ib[i] = id
				if int(numIDs) >= limit {
					slots = growInternSlots(slots, len(slots)*2)
					mask = uint32(len(slots) - 1)
					limit = len(slots) / 2
				}
				break
			}
			if sl.hash == h {
				if sl.val > 0 {
					rr := ta[sl.val-1]
					if a[rr.Start:rr.End] == v {
						ib[i] = ia[sl.val-1]
						break
					}
				} else {
					rr := tb[^sl.val]
					if b[rr.Start:rr.End] == v {
						ib[i] = ib[^sl.val]
						break
					}
				}
			}
		}
	}
	return ia, ib, int(numIDs)
}

// join appends r to rs, merged with the last range when only whitespace
// is between them.
func join(rs []Range, r Range, s string) []Range {
	if n := len(rs); n > 0 {
		last := &rs[n-1]
		gap := s[last.End:r.Start]
		blank := true
		for i := 0; i < len(gap); {
			c := gap[i]
			if c < utf8.RuneSelf {
				if asciiTokClass[c] != asciiSpace {
					blank = false
					break
				}
				i++
				continue
			}
			ch, size := utf8.DecodeRuneInString(gap[i:])
			if !unicode.IsSpace(ch) {
				blank = false
				break
			}
			i += size
		}
		if blank {
			last.End = r.End
			return rs
		}
	}
	return append(rs, r)
}

const (
	asciiOther uint8 = iota
	asciiWord
	asciiSpace
	asciiNewline
)

var asciiTokClass = func() (t [128]uint8) {
	t['_'] = asciiWord
	for c := byte('a'); c <= 'z'; c++ {
		t[c] = asciiWord
	}
	for c := byte('A'); c <= 'Z'; c++ {
		t[c] = asciiWord
	}
	for c := byte('0'); c <= '9'; c++ {
		t[c] = asciiWord
	}
	t[' '] = asciiSpace
	t['\t'] = asciiSpace
	t['\v'] = asciiSpace
	t['\f'] = asciiSpace
	t['\r'] = asciiSpace
	t['\n'] = asciiNewline
	return
}()

func isWord(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

func wordTokens(s string, out []Range) []Range {
	n := len(s)
	for i := 0; i < n; {
		c := s[i]
		if c < utf8.RuneSelf {
			cls := asciiTokClass[c]
			j := i + 1
			if cls == asciiWord {
				for j < n {
					b := s[j]
					if b < utf8.RuneSelf {
						if asciiTokClass[b] != asciiWord {
							break
						}
						j++
					} else {
						r, sz := utf8.DecodeRuneInString(s[j:])
						if !isWord(r) {
							break
						}
						j += sz
					}
				}
			} else if cls == asciiSpace {
				for j < n {
					b := s[j]
					if b < utf8.RuneSelf {
						if asciiTokClass[b] != asciiSpace {
							break
						}
						j++
					} else {
						r, sz := utf8.DecodeRuneInString(s[j:])
						if r == '\n' || !unicode.IsSpace(r) {
							break
						}
						j += sz
					}
				}
			}
			out = append(out, Range{i, j})
			i = j
			continue
		}
		r, sz := utf8.DecodeRuneInString(s[i:])
		j := i + sz
		switch {
		case isWord(r):
			for j < n {
				b := s[j]
				if b < utf8.RuneSelf {
					if asciiTokClass[b] != asciiWord {
						break
					}
					j++
				} else {
					r, sz := utf8.DecodeRuneInString(s[j:])
					if !isWord(r) {
						break
					}
					j += sz
				}
			}
		case r != '\n' && unicode.IsSpace(r):
			for j < n {
				b := s[j]
				if b < utf8.RuneSelf {
					if asciiTokClass[b] != asciiSpace {
						break
					}
					j++
				} else {
					r, sz := utf8.DecodeRuneInString(s[j:])
					if r == '\n' || !unicode.IsSpace(r) {
						break
					}
					j += sz
				}
			}
		}
		out = append(out, Range{i, j})
		i = j
	}
	return out
}

func charTokens(s string, out []Range) []Range {
	n := len(s)
	for i := 0; i < n; {
		if s[i] < utf8.RuneSelf && (i+1 >= n || s[i+1] < utf8.RuneSelf) {
			out = append(out, Range{i, i + 1})
			i++
			continue
		}
		_, sz := utf8.DecodeRuneInString(s[i:])
		// Combining marks stay with their base.
		j := i + sz
		for j < n {
			if s[j] < utf8.RuneSelf {
				break
			}
			r, sz := utf8.DecodeRuneInString(s[j:])
			if !unicode.Is(unicode.Mn, r) && !unicode.Is(unicode.Me, r) && r != 0x200d && !(r >= 0xfe00 && r <= 0xfe0f) {
				break
			}
			j += sz
		}
		out = append(out, Range{i, j})
		i = j
	}
	return out
}
