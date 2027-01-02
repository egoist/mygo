package diff

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

func internCountRef(a, b []string, key func(string) string) ([]int32, []int32, int) {
	ids := make(map[string]int32, max(len(a), len(b)))
	ia := make([]int32, len(a))
	ib := make([]int32, len(b))
	lookup := func(v string) int32 {
		if key != nil {
			v = key(v)
		}
		id, ok := ids[v]
		if !ok {
			id = int32(len(ids))
			ids[v] = id
		}
		return id
	}
	for i, v := range a {
		ia[i] = lookup(v)
	}
	for i, v := range b {
		ib[i] = lookup(v)
	}
	return ia, ib, len(ids)
}

func TestInternMatchesMapReference(t *testing.T) {
	rng := rand.New(rand.NewPCG(77, 88))
	longA := strings.Repeat("abcdefghij", 20)
	longB := strings.Repeat("abcdefghij", 20) + "!"

	cases := []struct {
		name string
		a, b []string
		key  func(string) string
	}{
		{"empty", nil, nil, nil},
		{"long-lines-maphash", []string{longA, longB, longA}, []string{longB, longA, longA + "?"}, nil},
		{"short-a-large-b", []string{"x", "y"}, func() []string {
			out := make([]string, 400)
			for i := range out {
				out[i] = fmt.Sprintf("b_%d", i)
			}
			return out
		}(), nil},
		{"high-cardinality-projection", func() []string {
			out := make([]string, 1200)
			for i := range out {
				if i%4 == 0 {
					out[i] = "}"
				} else {
					out[i] = fmt.Sprintf("  line_%d()", i)
				}
			}
			return out
		}(), func() []string {
			out := make([]string, 1205)
			for i := range out {
				if i%4 == 0 {
					out[i] = "\t}"
				} else {
					out[i] = fmt.Sprintf("\tline_%d()", i)
				}
			}
			out[500] = "  brand_new_line()"
			return out
		}(), strings.TrimSpace},
	}
	for _, tc := range cases {
		ia, ib, n := internCount(tc.a, tc.b, tc.key)
		ra, rb, rn := internCountRef(tc.a, tc.b, tc.key)
		if n != rn || !slices.Equal(ia, ra) || !slices.Equal(ib, rb) {
			t.Fatalf("%s: got n=%d, want n=%d (ia eq=%v, ib eq=%v)", tc.name, n, rn, slices.Equal(ia, ra), slices.Equal(ib, rb))
		}
	}

	// Random shifted edits with both nil and TrimSpace keys.
	pool := []string{"", "a", "b", "  a", "\ta", "c", longA, longB}
	for iter := range 100 {
		na := rng.IntN(300)
		a := make([]string, na)
		for i := range a {
			if rng.IntN(3) == 0 {
				a[i] = fmt.Sprintf("u_%d", rng.IntN(400))
			} else {
				a[i] = pool[rng.IntN(len(pool))]
			}
		}
		b := slices.Clone(a)
		for range rng.IntN(8) {
			if len(b) == 0 || rng.IntN(2) == 0 {
				at := rng.IntN(len(b) + 1)
				b = append(b[:at], append([]string{fmt.Sprintf("ins_%d", rng.IntN(200))}, b[at:]...)...)
			} else {
				at := rng.IntN(len(b))
				b = append(b[:at], b[at+1:]...)
			}
		}
		for _, key := range []func(string) string{nil, strings.TrimSpace} {
			ia, ib, n := internCount(a, b, key)
			ra, rb, rn := internCountRef(a, b, key)
			if n != rn || !slices.Equal(ia, ra) || !slices.Equal(ib, rb) {
				t.Fatalf("iter %d (key=%v): internCount mismatch", iter, key != nil)
			}
		}
	}
}

func TestMyersDynamicWindowGrowth(t *testing.T) {
	// Edit distances past the initial 64-diagonal half-window (n=100 -> ec~100,
	// n=200 -> ec~200, both below maxCostMin=256 so Myers finds the exact minimal
	// diff preserving the middle anchor; n=700 exercises the cost-limit split).
	for _, tc := range []struct {
		n             int
		expectMinimal bool
	}{
		{100, true},
		{200, true},
		{700, false},
	} {
		n := tc.n
		a := make([]string, n)
		b := make([]string, n)
		for i := range n {
			a[i] = fmt.Sprintf("a_%d", i%3)
			b[i] = fmt.Sprintf("b_%d", i%3)
		}
		a[n/2] = "anchor"
		b[n/2] = "anchor"
		ia, ib := Intern(a, b)
		d := differ{a: ia, b: ib}
		d.myers(0, len(ia), 0, len(ib))
		hunks := d.hunks()
		apply(t, a, b, hunks)
		if tc.expectMinimal {
			for _, h := range hunks {
				if h.A0 <= n/2 && n/2 < h.A1 {
					t.Fatalf("n=%d: anchor at %d was marked changed in %v", n, n/2, hunks)
				}
			}
		}
	}
}

func TestCompactSparseAndBoundaryMarks(t *testing.T) {
	cases := [][2][]string{
		{{"a", "b", "c", "d", "e"}, {"a", "b", "c", "d", "e"}},
		{{"a", "b", "c"}, {"a", "b", "c", "d"}},
		{{"a", "b", "c", "d"}, {"a", "b", "c"}},
		{{"a", "", "b", "", "c", "", "d"}, {"a", "", "b", "", "x", "", "c", "", "d"}},
	}
	for i, c := range cases {
		got := Lines(c[0], c[1])
		want := LinesBy(c[0], c[1], nil)
		if !slices.Equal(got, want) {
			t.Fatalf("case %d: Lines %v != LinesBy(nil) %v", i, got, want)
		}
		apply(t, c[0], c[1], got)
	}
}

func TestWordsAndCharsASCIITableAndEdgeCases(t *testing.T) {
	for c := range 128 {
		r := rune(c)
		want := asciiOther
		switch {
		case isWord(r):
			want = asciiWord
		case r == '\n':
			want = asciiNewline
		case unicode.IsSpace(r):
			want = asciiSpace
		}
		if asciiTokClass[c] != want {
			t.Fatalf("asciiTokClass[%d] = %d, want %d", c, asciiTokClass[c], want)
		}
	}

	// Combining marks, non-ASCII whitespace, newlines breaking joins, invalid UTF-8,
	// and strings exceeding the 64-token stack buffer.
	pairs := [][2]string{
		{"", "abc"},
		{"abc", ""},
		{"a\nb c", "a\nx y"},
		{"café\u00a0world naïve", "cafe\u00a0mygo naive"},
		{"e\u0301clair 👨\u200d👩\u200d👧\u200d👦", "eclair 👨\u200d👩\u200d👦"},
		{"bad\xffutf8\xfe test", "bad\xffutf8\xfd test2"},
		{strings.Repeat("tok ", 90) + "end", strings.Repeat("tok ", 40) + "mid " + strings.Repeat("tok ", 49) + "fin"},
	}
	for _, p := range pairs {
		ra, rb, same := Words(p[0], p[1])
		if same < 0 || same > 1 {
			t.Fatalf("Words(%q, %q) same=%v out of [0,1]", p[0], p[1], same)
		}
		for _, r := range ra {
			if r.Start < 0 || r.End > len(p[0]) || r.Start >= r.End {
				t.Fatalf("Words invalid ra range %+v for len %d", r, len(p[0]))
			}
		}
		for _, r := range rb {
			if r.Start < 0 || r.End > len(p[1]) || r.Start >= r.End {
				t.Fatalf("Words invalid rb range %+v for len %d", r, len(p[1]))
			}
		}
		cra, crb, csame := Chars(p[0], p[1])
		if csame < 0 || csame > 1 {
			t.Fatalf("Chars(%q, %q) same=%v out of [0,1]", p[0], p[1], csame)
		}
		for _, r := range cra {
			if r.Start < 0 || r.End > len(p[0]) || r.Start >= r.End {
				t.Fatalf("Chars invalid ra range %+v for len %d", r, len(p[0]))
			}
		}
		for _, r := range crb {
			if r.Start < 0 || r.End > len(p[1]) || r.Start >= r.End {
				t.Fatalf("Chars invalid rb range %+v for len %d", r, len(p[1]))
			}
		}
	}
}

func TestHashStringDistribution(t *testing.T) {
	// Strings whose lengths are multiples of 8 (and 4) differing only in their
	// last byte must still avalanche into low bucket bits (h & mask).
	for _, length := range []int{4, 8, 12, 16, 24, 32} {
		prefix := strings.Repeat("a", length-1)
		const buckets = 256
		var counts [buckets]int
		for b := range 256 {
			s := prefix + string(byte(b))
			h := hashString(s, hashSeed)
			counts[h&(buckets-1)]++
		}
		used := 0
		maxBucket := 0
		for _, c := range counts {
			if c > 0 {
				used++
			}
			if c > maxBucket {
				maxBucket = c
			}
		}
		if used < 100 || maxBucket > 12 {
			t.Fatalf("len=%d last-byte hash distribution poor: used=%d/256, maxBucket=%d", length, used, maxBucket)
		}
	}
}

// myersRef is the canonical full-vector Myers algorithm for exact differential
// verification of the dynamic-window implementation.
func myersRef(a, b []int32) []Hunk {
	n := len(a) + len(b) + 3
	v := make([]int, 2*n)
	cost := 1
	for cost*cost < n {
		cost <<= 1
	}
	extra := max(cost, maxCostMin)
	const refMax = int(^uint(0) >> 2)
	marks := make([]byte, len(a)+len(b))
	da, db := marks[:len(a):len(a)], marks[len(a):]

	splitRef := func(off1, lim1, off2, lim2 int, needMin bool) (int, int, bool, bool) {
		dmin, dmax := off1-lim2, lim1-off2
		nd := (lim1 - off1) + (lim2 - off2) + 3
		base := 1 - dmin
		vf, vb := v[:nd], v[nd:2*nd]
		fmid, bmid := off1-off2, lim1-lim2
		odd := (fmid-bmid)&1 != 0
		fmin, fmax := fmid, fmid
		bmin, bmax := bmid, bmid
		vf[base+fmid] = off1
		vb[base+bmid] = lim1
		for ec := 1; ; ec++ {
			if fmin > dmin {
				fmin--
				vf[base+fmin-1] = -1
			} else {
				fmin++
			}
			if fmax < dmax {
				fmax++
				vf[base+fmax+1] = -1
			} else {
				fmax--
			}
			for k := fmax; k >= fmin; k -= 2 {
				var i1 int
				if vf[base+k-1] >= vf[base+k+1] {
					i1 = vf[base+k-1] + 1
				} else {
					i1 = vf[base+k+1]
				}
				i2 := i1 - k
				for i1 < lim1 && i2 < lim2 && a[i1] == b[i2] {
					i1++
					i2++
				}
				vf[base+k] = i1
				if odd && bmin <= k && k <= bmax && vb[base+k] <= i1 {
					return i1, i2, true, true
				}
			}
			if bmin > dmin {
				bmin--
				vb[base+bmin-1] = refMax
			} else {
				bmin++
			}
			if bmax < dmax {
				bmax++
				vb[base+bmax+1] = refMax
			} else {
				bmax--
			}
			for k := bmax; k >= bmin; k -= 2 {
				var i1 int
				if vb[base+k-1] < vb[base+k+1] {
					i1 = vb[base+k-1]
				} else {
					i1 = vb[base+k+1] - 1
				}
				i2 := i1 - k
				for i1 > off1 && i2 > off2 && a[i1-1] == b[i2-1] {
					i1--
					i2--
				}
				vb[base+k] = i1
				if !odd && fmin <= k && k <= fmax && i1 <= vf[base+k] {
					return i1, i2, true, true
				}
			}
			if needMin || ec < extra {
				continue
			}
			fbest, fbest1 := -1, -1
			for k := fmax; k >= fmin; k -= 2 {
				i1 := min(vf[base+k], lim1)
				i2 := i1 - k
				if lim2 < i2 {
					i1, i2 = lim2+k, lim2
				}
				if fbest < i1+i2 {
					fbest, fbest1 = i1+i2, i1
				}
			}
			bbest, bbest1 := refMax, refMax
			for k := bmax; k >= bmin; k -= 2 {
				i1 := max(off1, vb[base+k])
				i2 := i1 - k
				if i2 < off2 {
					i1, i2 = off2+k, off2
				}
				if i1+i2 < bbest {
					bbest, bbest1 = i1+i2, i1
				}
			}
			if (lim1+lim2)-bbest < fbest-(off1+off2) {
				return fbest1, fbest - fbest1, true, false
			}
			return bbest1, bbest - bbest1, false, true
		}
	}

	var rec func(off1, lim1, off2, lim2 int, needMin bool)
	rec = func(off1, lim1, off2, lim2 int, needMin bool) {
		for off1 < lim1 && off2 < lim2 && a[off1] == b[off2] {
			off1++
			off2++
		}
		for off1 < lim1 && off2 < lim2 && a[lim1-1] == b[lim2-1] {
			lim1--
			lim2--
		}
		if off1 == lim1 || off2 == lim2 {
			for i := off1; i < lim1; i++ {
				da[i] = 1
			}
			for i := off2; i < lim2; i++ {
				db[i] = 1
			}
			return
		}
		i1, i2, minLo, minHi := splitRef(off1, lim1, off2, lim2, needMin)
		rec(off1, i1, off2, i2, minLo)
		rec(i1, lim1, i2, lim2, minHi)
	}
	rec(0, len(a), 0, len(b), false)
	return hunksFromMarks(da, db)
}

func TestMyersDynamicMatchesFullReference(t *testing.T) {
	check := func(name string, a, b []int32) {
		t.Helper()
		d := differ{a: a, b: b}
		d.myers(0, len(a), 0, len(b))
		got := d.hunks()
		want := myersRef(a, b)
		if !slices.Equal(got, want) {
			t.Fatalf("%s: dynamic myers %v != ref %v", name, got, want)
		}
	}

	// Asymmetric shapes & multi-grow disjoint shapes (exceeding initial half=64).
	for _, tc := range [][2]int{{1, 500}, {500, 1}, {10, 300}, {300, 10}, {70, 70}, {140, 140}, {220, 220}, {400, 400}} {
		a := make([]int32, tc[0])
		b := make([]int32, tc[1])
		for i := range a {
			a[i] = int32(i % 3)
		}
		for i := range b {
			b[i] = int32(10 + i%3)
		}
		a[tc[0]/2] = 99
		b[tc[1]/2] = 99
		check(fmt.Sprintf("disjoint-%dx%d", tc[0], tc[1]), a, b)
	}

	// Random inputs including cost-limit cases.
	rng := rand.New(rand.NewPCG(314, 159))
	for iter := range 150 {
		na := rng.IntN(320)
		nb := rng.IntN(320)
		vocab := 2 + rng.IntN(6)
		a := make([]int32, na)
		b := make([]int32, nb)
		for i := range a {
			a[i] = int32(rng.IntN(vocab))
		}
		for i := range b {
			b[i] = int32(rng.IntN(vocab))
		}
		check(fmt.Sprintf("rand-%d", iter), a, b)
	}
}

// compactRef is the canonical step-by-step compact without zeroRun skipping.
func compactRef(r, ro []byte, ids []int32, lines []string) {
	g, gOther := groupInit(r), groupInit(ro)
	for {
		if g.end != g.start {
			var size, earliestEnd int
			endMatchingOther := -1
			for {
				size = g.end - g.start
				endMatchingOther = -1
				for g.slideUp(r, ids, lines) {
					gOther.previous(ro)
				}
				earliestEnd = g.end
				if gOther.end > gOther.start {
					endMatchingOther = g.end
				}
				for g.slideDown(r, ids, lines) {
					gOther.next(ro)
					if gOther.end > gOther.start {
						endMatchingOther = g.end
					}
				}
				if size == g.end-g.start {
					break
				}
			}
			switch {
			case g.end == earliestEnd:
			case endMatchingOther != -1:
				for gOther.end == gOther.start {
					if !g.slideUp(r, ids, lines) || !gOther.previous(ro) {
						break
					}
				}
			default:
				shift := max(earliestEnd, g.end-size-1, g.end-maxSliding)
				best := -1
				var bestScore score
				for ; shift <= g.end; shift++ {
					var s score
					s.add(measure(lines, shift))
					s.add(measure(lines, shift-size))
					if best == -1 || s.cmp(bestScore) <= 0 {
						bestScore, best = s, shift
					}
				}
				for g.end > best {
					if !g.slideUp(r, ids, lines) || !gOther.previous(ro) {
						break
					}
				}
			}
		}
		if !g.next(r) || !gOther.next(ro) {
			return
		}
	}
}

func TestCompactZeroRunMatchesReference(t *testing.T) {
	rng := rand.New(rand.NewPCG(271, 828))
	pool := []string{"", "a", "b", "  a", "\tx", "}", "{"}
	for iter := range 400 {
		// Build valid paired unchanged/changed mark slices of arbitrary lengths.
		unchanged := rng.IntN(40)
		var r, ro []byte
		var lines []string
		for range unchanged {
			for range rng.IntN(4) {
				r = append(r, 1)
				lines = append(lines, pool[rng.IntN(len(pool))])
			}
			for range rng.IntN(4) {
				ro = append(ro, 1)
			}
			r = append(r, 0)
			ro = append(ro, 0)
			lines = append(lines, pool[rng.IntN(len(pool))])
		}
		for range rng.IntN(4) {
			r = append(r, 1)
			lines = append(lines, pool[rng.IntN(len(pool))])
		}
		for range rng.IntN(4) {
			ro = append(ro, 1)
		}
		rGot, roGot := slices.Clone(r), slices.Clone(ro)
		rWant, roWant := slices.Clone(r), slices.Clone(ro)
		compact(rGot, roGot, nil, lines)
		compactRef(rWant, roWant, nil, lines)
		if !slices.Equal(rGot, rWant) {
			t.Fatalf("iter %d: compact mismatch\n got=%v\nwant=%v", iter, rGot, rWant)
		}
	}
}

func TestLCSDenseMaxChainBoundary(t *testing.T) {
	// Exercise exact repeat counts around maxChain (63, 64, 65, 66, 100)
	// both with and without rare anchors, verifying lcsDense == lcsMap.
	for _, rep := range []int{maxChain - 1, maxChain, maxChain + 1, maxChain + 2, 100} {
		for _, withRare := range []bool{false, true} {
			a := make([]int32, 0, rep*2+4)
			b := make([]int32, 0, rep*2+4)
			for i := range rep {
				a = append(a, 0, 1)
				b = append(b, 1, 0)
				if withRare && i == rep/2 {
					a = append(a, 2)
					b = append(b, 2)
				}
			}
			gotDense := intsWithDense(a, b, 3)
			gotMap := intsWithDense(a, b, 0)
			if !slices.Equal(gotDense, gotMap) {
				t.Fatalf("rep=%d withRare=%v: dense %v != map %v", rep, withRare, gotDense, gotMap)
			}
		}
	}
}

func TestWordAndCharTokensMatchReference(t *testing.T) {
	wordRef := func(s string) []Range {
		var out []Range
		for i := 0; i < len(s); {
			r, n := utf8.DecodeRuneInString(s[i:])
			j := i + n
			switch {
			case isWord(r):
				for j < len(s) {
					r, n := utf8.DecodeRuneInString(s[j:])
					if !isWord(r) {
						break
					}
					j += n
				}
			case r != '\n' && unicode.IsSpace(r):
				for j < len(s) {
					r, n := utf8.DecodeRuneInString(s[j:])
					if r == '\n' || !unicode.IsSpace(r) {
						break
					}
					j += n
				}
			}
			out = append(out, Range{i, j})
			i = j
		}
		return out
	}
	charRef := func(s string) []Range {
		var out []Range
		for i := 0; i < len(s); {
			_, n := utf8.DecodeRuneInString(s[i:])
			j := i + n
			for j < len(s) {
				r, n := utf8.DecodeRuneInString(s[j:])
				if !unicode.Is(unicode.Mn, r) && !unicode.Is(unicode.Me, r) && r != 0x200d && !(r >= 0xfe00 && r <= 0xfe0f) {
					break
				}
				j += n
			}
			out = append(out, Range{i, j})
			i = j
		}
		return out
	}
	samples := []string{
		"",
		"return foo_1(bar, baz)\n\t  x",
		"café\u00a0world naïve\u2003tab\t\r\v\f",
		"e\u0301clair 👨\u200d👩\u200d👧\u200d👦 ☀️ a\u0300\u0323b",
		"bad\xffutf8\xfe\x80ascii_word日本語123",
	}
	for _, s := range samples {
		if got, want := wordTokens(s, nil), wordRef(s); !slices.Equal(got, want) {
			t.Fatalf("wordTokens(%q) = %v, want %v", s, got, want)
		}
		if got, want := charTokens(s, nil), charRef(s); !slices.Equal(got, want) {
			t.Fatalf("charTokens(%q) = %v, want %v", s, got, want)
		}
	}
}

func BenchmarkLinesUniqueCode(b *testing.B) {
	a := make([]string, 20000)
	for i := range a {
		switch i % 8 {
		case 0:
			a[i] = fmt.Sprintf("func handler%d(ctx context.Context, req *Request) error {", i)
		case 1:
			a[i] = fmt.Sprintf("\tval := computeItem(%d, req.ID)", i)
		case 2:
			a[i] = "\tif val == 0 {"
		case 3:
			a[i] = "\t\treturn nil"
		case 4:
			a[i] = "\t}"
		case 5:
			a[i] = fmt.Sprintf("\tlog.Printf(\"item %%d = %%v\", %d, val)", i)
		case 6:
			a[i] = "}"
		case 7:
			a[i] = ""
		}
	}
	c := make([]string, 0, len(a)+100)
	for i, s := range a {
		if i > 0 && i%1000 == 100 {
			c = append(c, fmt.Sprintf("\t// inserted comment %d", i))
			c = append(c, fmt.Sprintf("\tif err := validate(%d); err != nil { return err }", i))
		}
		if i%1000 == 500 {
			continue
		}
		if i%1000 == 750 {
			c = append(c, s+" // edited")
			continue
		}
		c = append(c, s)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		Lines(a, c)
	}
}

func BenchmarkLinesUnrelated(b *testing.B) {
	rng := rand.New(rand.NewPCG(11, 22))
	gen := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = fmt.Sprintf("stmt_%d := call(%d)", rng.IntN(200), rng.IntN(50))
		}
		return out
	}
	a, c := gen(5000), gen(5000)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		Lines(a, c)
	}
}

func BenchmarkLinesByTrim(b *testing.B) {
	a := make([]string, 10000)
	c := make([]string, 10000)
	for i := range a {
		a[i] = fmt.Sprintf("\tline_%d := value(%d)", i, i%500)
		c[i] = fmt.Sprintf("    line_%d := value(%d)", i, i%500)
	}
	for i := 50; i < len(c); i += 500 {
		c[i] = "    changed_line()"
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		LinesBy(a, c, strings.TrimSpace)
	}
}

func BenchmarkWords(b *testing.B) {
	pairs := [][2]string{
		{"func (s *server) handle(w http.ResponseWriter, r *http.Request) error {", "func (s *Server) handleRequest(w http.ResponseWriter, r *http.Request) error {"},
		{"\tif err := s.check(r.Context(), \"hello world\", 0x1f); err != nil {", "\tif err := s.verify(ctx, \"hello mygo\", 0x2f); err != nil {"},
		{"\t\treturn fmt.Errorf(\"failed to load %s: %w\", name, err)", "\t\treturn fmt.Errorf(\"failed to open %s: %w\", path, err)"},
		{"\tconst total = items.filter(x => x.active).map(x => x.price).reduce((a, b) => a + b, 0)", "\tconst sum = items.filter(x => x.enabled).map(x => x.cost).reduce((a, b) => a + b, 0)"},
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		for _, p := range pairs {
			Words(p[0], p[1])
		}
	}
}
