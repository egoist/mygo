// Package diff compares sequences: the lines of two texts, or the words
// of two lines. It finds the changes with the histogram algorithm of git
// (xhistogram.c), which anchors on lines that occur rarely and so keeps
// the matches people expect in source code, falling back to Myers's O(ND)
// algorithm, with xdiff's cost limit, where every line repeats too often.
// Groups of changed lines are then slid to start and end where blank
// lines and indentation make them read as whole blocks, with git's indent
// heuristic.
package diff

import "hash/maphash"

var (
	internSeed = maphash.MakeSeed()
	hashSeed   = maphash.String(internSeed, "mygo/diff") | 1
)

const (
	hashPrime1 = 0x9e3779b185ebca87
	hashPrime2 = 0xc2b2ae3d27d4eb4f
)

// hashString hashes s with a per-process random seed. Short and typical lines
// use an unaligned 64-bit/32-bit word mixer that compiles to MOVQ/MOVL loads;
// very long lines delegate to maphash.
func hashString(s string, seed uint64) uint32 {
	n := len(s)
	if n > 128 {
		return uint32(maphash.String(internSeed, s))
	}
	h := seed ^ uint64(n)*hashPrime1
	for len(s) >= 8 {
		_ = s[7]
		w := uint64(s[0]) | uint64(s[1])<<8 | uint64(s[2])<<16 | uint64(s[3])<<24 |
			uint64(s[4])<<32 | uint64(s[5])<<40 | uint64(s[6])<<48 | uint64(s[7])<<56
		h = (h ^ w) * hashPrime2
		s = s[8:]
	}
	if len(s) >= 4 {
		w := uint64(uint32(s[0])|uint32(s[1])<<8|uint32(s[2])<<16|uint32(s[3])<<24) |
			uint64(uint32(s[len(s)-4])|uint32(s[len(s)-3])<<8|uint32(s[len(s)-2])<<16|uint32(s[len(s)-1])<<24)<<32
		h = (h ^ w) * hashPrime2
	} else if len(s) > 0 {
		w := uint64(s[0]) | uint64(s[len(s)>>1])<<8 | uint64(s[len(s)-1])<<16
		h = (h ^ w) * hashPrime2
	}
	h ^= h >> 33
	h *= hashPrime1
	h ^= h >> 32
	return uint32(h)
}

// Hunk is a change: the elements A0 to A1 of the old sequence replaced by
// B0 to B1 of the new one. A0 == A1 is an insertion before A0, B0 == B1 a
// deletion.
type Hunk struct{ A0, A1, B0, B1 int }

// Ints compares two sequences of interned elements, equal elements having
// equal values, and returns the hunks turning a into b, in order.
func Ints(a, b []int32) []Hunk {
	return intsWithDense(a, b, denseIDCount(a, b))
}

func intsWithDense(a, b []int32, numIDs int) []Hunk {
	d := differ{a: a, b: b, numIDs: numIDs}
	d.histogram(0, len(a), 0, len(b), 0)
	return d.hunks()
}

// denseIDCount returns max(a, b)+1 when all elements are non-negative and
// dense enough for a flat slice indexed by element ID, or 0 to use a map.
func denseIDCount(a, b []int32) int {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	limit := int32(min(2*(len(a)+len(b))+256, 1<<20))
	var maxID int32 = -1
	for _, v := range a {
		if v < 0 || v >= limit {
			return 0
		}
		if v > maxID {
			maxID = v
		}
	}
	for _, v := range b {
		if v < 0 || v >= limit {
			return 0
		}
		if v > maxID {
			maxID = v
		}
	}
	return int(maxID) + 1
}

// Lines compares the lines of two texts and returns the hunks of lines
// turning a into b, slid to read as blocks of code.
func Lines(a, b []string) []Hunk {
	p := 0
	for p < len(a) && p < len(b) && a[p] == b[p] {
		p++
	}
	s := 0
	for len(a)-s > p && len(b)-s > p && a[len(a)-1-s] == b[len(b)-1-s] {
		s++
	}
	if p+s == len(a) && len(a) == len(b) {
		return nil
	}
	aMid, bMid := a[p:len(a)-s], b[p:len(b)-s]
	marks := make([]byte, len(a)+len(b))
	da, db := marks[:len(a):len(a)], marks[len(a):]
	if len(aMid) == 0 || len(bMid) == 0 {
		for i := p; i < len(a)-s; i++ {
			da[i] = 1
		}
		for i := p; i < len(b)-s; i++ {
			db[i] = 1
		}
	} else {
		ia, ib, numIDs := internCount(aMid, bMid, nil)
		d := differ{
			a:      ia,
			b:      ib,
			da:     da[p : len(a)-s],
			db:     db[p : len(b)-s],
			numIDs: numIDs,
		}
		d.histogram(0, len(ia), 0, len(ib), 0)
	}
	compact(da, db, nil, a)
	compact(db, da, nil, b)
	return hunksFromMarks(da, db)
}

// LinesBy compares lines by key (a pure mapping from line text to comparison
// key) and uses the original lines to score where to start and end each block.
func LinesBy(a, b []string, key func(string) string) []Hunk {
	ia, ib, numIDs := internCount(a, b, key)
	return lineHunks(a, b, ia, ib, numIDs)
}

func lineHunks(a, b []string, ia, ib []int32, numIDs int) []Hunk {
	d := differ{a: ia, b: ib, numIDs: numIDs}
	d.histogram(0, len(ia), 0, len(ib), 0)
	if d.da == nil {
		return nil
	}
	compact(d.da, d.db, ia, a)
	compact(d.db, d.da, ib, b)
	return d.hunks()
}

// Intern numbers the distinct strings of a and b, equal strings sharing a
// number.
func Intern(a, b []string) ([]int32, []int32) {
	ia, ib, _ := internCount(a, b, nil)
	return ia, ib
}

// internSlot is an 8-byte open-addressed table entry:
//   - when key == nil: val == 0 is empty, val > 0 indexes a[val-1] (ID in ia[val-1]),
//     val < 0 indexes b[^val] (ID in ib[^val]).
//   - when key != nil: val == 0 is empty, val > 0 is the 1-based ID in repStrs[val-1].
type internSlot struct {
	hash uint32
	val  int32
}

func growInternSlots(slots []internSlot, targetCap int) []internSlot {
	newCap := len(slots) * 2
	for newCap < targetCap {
		newCap *= 2
	}
	newSlots := make([]internSlot, newCap)
	mask := uint32(newCap - 1)
	for _, s := range slots {
		if s.val == 0 {
			continue
		}
		for idx := s.hash & mask; ; idx = (idx + 1) & mask {
			if newSlots[idx].val == 0 {
				newSlots[idx] = s
				break
			}
		}
	}
	return newSlots
}

// projectInternCap projects the final table size from the unique density seen
// so far at index i of total elements, avoiding repeated doubling on large
// high-cardinality files while keeping small/repetitive files in L1 cache.
func projectInternCap(curCap, numIDs, i, total int) int {
	want := curCap * 2
	if i+1 < total {
		est := int(int64(numIDs) * int64(total) / int64(i+1))
		estCap := est*2 + 16
		maxCap := min(max(total*2, curCap*2), 1<<21)
		if estCap > maxCap {
			estCap = maxCap
		}
		if estCap > want {
			want = estCap
		}
	}
	return want
}

func internCount(a, b []string, key func(string) string) ([]int32, []int32, int) {
	buf := make([]int32, len(a)+len(b))
	ia, ib := buf[:len(a):len(a)], buf[len(a):]
	if len(a) == 0 && len(b) == 0 {
		return ia, ib, 0
	}
	initSize := 64
	if max(len(a), len(b)) > 32 {
		initSize = 128
	}
	var stackSlots [128]internSlot
	slots := stackSlots[:initSize]
	mask := uint32(initSize - 1)
	limit := initSize / 2
	seed := hashSeed
	numIDs := int32(0)

	if key == nil {
		for i, v := range a {
			if i > 0 && v == a[i-1] {
				ia[i] = ia[i-1]
				continue
			}
			h := hashString(v, seed)
			for idx := h & mask; ; idx = (idx + 1) & mask {
				s := slots[idx]
				if s.val == 0 {
					id := numIDs
					numIDs++
					slots[idx] = internSlot{hash: h, val: int32(i + 1)}
					ia[i] = id
					if int(numIDs) >= limit {
						slots = growInternSlots(slots, projectInternCap(len(slots), int(numIDs), i, len(a)))
						mask = uint32(len(slots) - 1)
						limit = len(slots) / 2
					}
					break
				}
				if s.hash == h && a[s.val-1] == v {
					ia[i] = ia[s.val-1]
					break
				}
			}
		}
		shift := 0
		for i, v := range b {
			ai := i + shift
			if uint(ai) < uint(len(a)) && v == a[ai] {
				ib[i] = ia[ai]
				continue
			}
			if uint(ai+1) < uint(len(a)) && v == a[ai+1] {
				shift++
				ib[i] = ia[ai+1]
				continue
			}
			if uint(ai-1) < uint(len(a)) && v == a[ai-1] {
				shift--
				ib[i] = ia[ai-1]
				continue
			}
			if i > 0 && v == b[i-1] {
				ib[i] = ib[i-1]
				continue
			}
			h := hashString(v, seed)
			for idx := h & mask; ; idx = (idx + 1) & mask {
				s := slots[idx]
				if s.val == 0 {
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
				if s.hash == h {
					if s.val > 0 {
						if a[s.val-1] == v {
							ib[i] = ia[s.val-1]
							break
						}
					} else if b[^s.val] == v {
						ib[i] = ib[^s.val]
						break
					}
				}
			}
		}
		return ia, ib, int(numIDs)
	}

	repStrs := make([]string, 0, min(len(a), initSize))
	internKey := func(v string, i, total int) int32 {
		h := hashString(v, seed)
		for idx := h & mask; ; idx = (idx + 1) & mask {
			s := slots[idx]
			if s.val == 0 {
				id := int32(len(repStrs))
				repStrs = append(repStrs, v)
				slots[idx] = internSlot{hash: h, val: id + 1}
				if len(repStrs) >= limit {
					target := len(slots) * 2
					if total > 0 {
						target = projectInternCap(len(slots), len(repStrs), i, total)
					}
					slots = growInternSlots(slots, target)
					mask = uint32(len(slots) - 1)
					limit = len(slots) / 2
					if want := min(limit, len(a)+len(b)); cap(repStrs) < want {
						grown := make([]string, len(repStrs), want)
						copy(grown, repStrs)
						repStrs = grown
					}
				}
				return id
			}
			if s.hash == h && repStrs[s.val-1] == v {
				return s.val - 1
			}
		}
	}
	for i, v := range a {
		if i > 0 && v == a[i-1] {
			ia[i] = ia[i-1]
			continue
		}
		ia[i] = internKey(key(v), i, len(a))
	}
	shift := 0
	for i, v := range b {
		ai := i + shift
		if uint(ai) < uint(len(a)) && v == a[ai] {
			ib[i] = ia[ai]
			continue
		}
		kv := key(v)
		if uint(ai) < uint(len(a)) && kv == repStrs[ia[ai]] {
			ib[i] = ia[ai]
			continue
		}
		if uint(ai+1) < uint(len(a)) && kv == repStrs[ia[ai+1]] {
			shift++
			ib[i] = ia[ai+1]
			continue
		}
		if uint(ai-1) < uint(len(a)) && kv == repStrs[ia[ai-1]] {
			shift--
			ib[i] = ia[ai-1]
			continue
		}
		ib[i] = internKey(kv, 0, 0)
	}
	return ia, ib, len(repStrs)
}

// differ marks the elements of a and b that the hunks change.
type differ struct {
	a, b       []int32
	da, db     []byte  // changed elements: strictly 0 (unchanged) or 1 (changed)
	next, cnt  []int32 // histogram scratch, by position in a
	numIDs     int     // > 0 when all IDs in a and b are in [0, numIDs)
	dense      []denseRec
	gen        uint32
	recs       map[int32]record
	recsCap    int
	myersV     []int32
	myersExtra int
}

type record struct{ first, count int32 }

type denseRec struct {
	gen   uint32
	first int32
	count int32
}

func (d *differ) mark(a0, a1, b0, b1 int) {
	if a0 == a1 && b0 == b1 {
		return
	}
	if d.da == nil {
		marks := make([]byte, len(d.a)+len(d.b))
		d.da, d.db = marks[:len(d.a):len(d.a)], marks[len(d.a):]
	}
	for i := a0; i < a1; i++ {
		d.da[i] = 1
	}
	for i := b0; i < b1; i++ {
		d.db[i] = 1
	}
}

// hunks turns the marks into hunks.
func (d *differ) hunks() []Hunk {
	if d.da == nil {
		return nil
	}
	return hunksFromMarks(d.da, d.db)
}

func hunksFromMarks(da, db []byte) []Hunk {
	var out []Hunk
	i, j := 0, 0
	for i < len(da) || j < len(db) {
		if i < len(da) && j < len(db) && da[i] == 0 && db[j] == 0 {
			zi := zeroRun(da[i:])
			zj := zeroRun(db[j:])
			skip := min(zi, zj)
			i += skip
			j += skip
			continue
		}
		h := Hunk{A0: i, B0: j}
		for i < len(da) && da[i] != 0 {
			i++
		}
		for j < len(db) && db[j] != 0 {
			j++
		}
		h.A1, h.B1 = i, j
		if h.A0 == h.A1 && h.B0 == h.B1 {
			// Unpaired unchanged elements cannot happen; never loop.
			if i < len(da) {
				i++
			}
			if j < len(db) {
				j++
			}
			continue
		}
		if out == nil {
			out = make([]Hunk, 0, 8)
		}
		out = append(out, h)
	}
	return out
}
