package rope

import (
	"math/rand/v2"
	"runtime"
	"strings"
	"testing"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"
	"weak"
)

func refSummary(s string) Summary {
	return Summary{
		Bytes: len(s),
		Runes: utf8.RuneCountInString(s),
		Units: len(utf16.Encode([]rune(s))),
		Lines: strings.Count(s, "\n"),
	}
}

func TestSummarizeExhaustiveUTF8(t *testing.T) {
	// Every single byte value.
	for b := range 256 {
		s := string([]byte{byte(b)})
		if got, want := Summarize(s), refSummary(s); got != want || CountRunes(s) != want.Runes {
			t.Fatalf("byte 0x%02x: got %+v (%d), want %+v", b, got, CountRunes(s), want)
		}
	}

	// Key 2-, 3-, and 4-byte boundary sequences (valid, overlong, surrogates, >MaxRune, truncated).
	leads := []byte{0x7F, 0x80, 0xBF, 0xC0, 0xC1, 0xC2, 0xDF, 0xE0, 0xE1, 0xED, 0xEE, 0xEF, 0xF0, 0xF1, 0xF4, 0xF5, 0xFF}
	conts := []byte{0x0A, 0x7F, 0x80, 0x8F, 0x90, 0x9F, 0xA0, 0xBF, 0xC0}
	for _, b0 := range leads {
		for _, b1 := range conts {
			s2 := string([]byte{b0, b1})
			if got, want := Summarize(s2), refSummary(s2); got != want || CountRunes(s2) != want.Runes {
				t.Fatalf("2-byte %x: got %+v, want %+v", s2, got, want)
			}
			for _, b2 := range []byte{0x0A, 0x80, 0xBF, 0xC0} {
				s3 := string([]byte{b0, b1, b2})
				if got, want := Summarize(s3), refSummary(s3); got != want || CountRunes(s3) != want.Runes {
					t.Fatalf("3-byte %x: got %+v, want %+v", s3, got, want)
				}
				for _, b3 := range []byte{0x0A, 0x80, 0xBF, 0xC0} {
					s4 := string([]byte{b0, b1, b2, b3})
					if got, want := Summarize(s4), refSummary(s4); got != want || CountRunes(s4) != want.Runes {
						t.Fatalf("4-byte %x: got %+v, want %+v", s4, got, want)
					}
				}
			}
		}
	}

	// Late non-ASCII byte across every alignment offset (0..70) to exercise firstNonASCII word loops.
	for prefixLen := range 70 {
		prefix := strings.Repeat("a\n", prefixLen/2)
		if prefixLen%2 == 1 {
			prefix += "x"
		}
		for _, suffix := range []string{"", "é", "中\n", "🌍a\n", "\x80\xf0\x9f\n"} {
			s := prefix + suffix
			if got, want := Summarize(s), refSummary(s); got != want || CountRunes(s) != want.Runes {
				t.Fatalf("prefixLen=%d suffix=%x: got %+v (%d), want %+v", prefixLen, suffix, got, CountRunes(s), want)
			}
		}
	}
}

func TestReplaceBytesFastPathAndAdversarialUTF8(t *testing.T) {
	// Nil root cases.
	if got := ReplaceBytes(nil, 0, 0, ""); got != nil {
		t.Fatalf("ReplaceBytes(nil, 0, 0, empty) = %v, want nil", got)
	}
	if got := ReplaceBytes(nil, -5, 10, "hello\n"); got == nil || TextOf(got).String() != "hello\n" || Check(got) != nil {
		t.Fatalf("ReplaceBytes(nil, -5, 10, hello) failed")
	}

	// No-op ReplaceBytes on non-empty single-leaf and multi-leaf must return a distinct root.
	for _, s := range []string{"abc", strings.Repeat("line\n", 2000)} {
		old := New(s)
		for _, at := range []int{0, len(s) / 2, len(s)} {
			got := old.Replace(at, at, "")
			if old.Same(got) {
				t.Fatalf("no-op Replace at %d (len %d) returned same root", at, len(s))
			}
			if got.String() != s || Check(got.Root()) != nil {
				t.Fatalf("no-op Replace at %d corrupted text", at)
			}
		}
	}

	// Leaf growth to ChunkBytes, overflow to ChunkBytes+1, shrink to 1 and 0.
	base := strings.Repeat("a", ChunkBytes-1)
	tx := New(base)
	tx = tx.Replace(10, 10, "b") // exact ChunkBytes
	if tx.Len() != ChunkBytes || tx.Root().left != nil || Check(tx.Root()) != nil {
		t.Fatalf("expected single ChunkBytes leaf, got len=%d left=%v err=%v", tx.Len(), tx.Root().left, Check(tx.Root()))
	}
	tx = tx.Replace(10, 10, "c") // ChunkBytes+1 -> splits
	if tx.Len() != ChunkBytes+1 || tx.Root().left == nil || Check(tx.Root()) != nil {
		t.Fatalf("expected split above ChunkBytes, got len=%d left=%v err=%v", tx.Len(), tx.Root().left, Check(tx.Root()))
	}
	tx = tx.Replace(0, tx.Len()-1, "") // shrink to 1
	if tx.String() != "a" || Check(tx.Root()) != nil {
		t.Fatalf("shrink to 1: got %q", tx.String())
	}
	tx = tx.Replace(0, 1, "") // shrink to 0
	if tx.Root() != nil || tx.String() != "" {
		t.Fatalf("shrink to 0: got %v %q", tx.Root(), tx.String())
	}

	// Adversarial cross-boundary invalid UTF-8 splices that change rune counts.
	adversarial := []struct {
		init string
		a, b int
		ins  string
	}{
		{"\xf0\x9f", 2, 2, "\x98\x80"},       // forms "😀"
		{"\xc2a\x80", 1, 2, ""},              // deletes 'a', forms U+0080
		{"a\x80", 1, 1, "\xc2"},              // inserts lead before continuation
		{"😀", 1, 2, "a"},                     // corrupts middle of 4-byte rune
		{"😀", 0, 2, "\xf0\x9f"},              // replaces first half of emoji
		{"😀", 2, 4, ""},                      // truncates emoji
		{"你好", 3, 3, "世"},                    // valid CJK boundary insert
		{"a\xe4\xb8\xadb", 1, 4, "x"},        // replace CJK between ASCII
		{"\xef\xbf\xbda", 3, 3, "\x80"},      // valid U+FFFD before continuation
		{"\xc2a", 1, 2, "\x80"},              // invalid lead + deleted ASCII + continuation
		{"a\xf0\x9f", 1, 2, ""},              // delete invalid lead before continuation
		{"\xf0\x9f\x98\x80\n", 0, 4, "a\nb"}, // replace emoji before newline
	}
	for _, tc := range adversarial {
		want := tc.init[:tc.a] + tc.ins + tc.init[tc.b:]
		got := New(tc.init).Replace(tc.a, tc.b, tc.ins)
		if got.String() != want {
			t.Fatalf("adversarial %x[%d:%d]=%x: got %x, want %x", tc.init, tc.a, tc.b, tc.ins, got.String(), want)
		}
		if err := Check(got.Root()); err != nil {
			t.Fatalf("adversarial %x[%d:%d]=%x: %v", tc.init, tc.a, tc.b, tc.ins, err)
		}
		if Sum(got.Root()) != refSummary(want) {
			t.Fatalf("adversarial %x[%d:%d]=%x: sum=%+v want=%+v", tc.init, tc.a, tc.b, tc.ins, Sum(got.Root()), refSummary(want))
		}
	}

	// Randomized byte-arbitrary fuzzing including invalid UTF-8 and multi-chunk trees.
	rng := rand.New(rand.NewPCG(42, 99))
	pieces := []string{
		"", "x", "\n", "abc\ndef", "é", "中文", "🌍",
		"\x80", "\x9f", "\xc2", "\xe0", "\xed", "\xf0", "\xf0\x9f", "\x98\x80", "\xff",
		strings.Repeat("k", ChunkBytes+50),
	}
	s := strings.Repeat("ab\n中🌍\x80\xf0", 1200)
	cur := New(s)
	for step := range 1500 {
		a := rng.IntN(len(s) + 1)
		var b int
		if rng.IntN(4) == 0 {
			b = a + rng.IntN(min(len(s)-a, 6000)+1)
		} else {
			b = a + rng.IntN(min(len(s)-a, 16)+1)
		}
		ins := pieces[rng.IntN(len(pieces))]
		prev := cur
		prevS := s
		cur = cur.Replace(a, b, ins)
		s = s[:a] + ins + s[b:]
		if prevS != "" && prev.Same(cur) {
			t.Fatalf("step %d: Replace returned same root", step)
		}
		if err := Check(cur.Root()); err != nil {
			t.Fatalf("step %d: %v", step, err)
		}
		if Sum(cur.Root()) != refSummary(s) {
			t.Fatalf("step %d: sum=%+v want=%+v", step, Sum(cur.Root()), refSummary(s))
		}
		if cur.String() != s {
			t.Fatalf("step %d: text mismatch", step)
		}
		if step%100 == 0 && prev.String() != prevS {
			t.Fatalf("step %d: previous version mutated", step)
		}
	}
}

func TestBuildSplitJoinInvariants(t *testing.T) {
	// Sizes around ChunkBytes and buildSubtreeLeaves (16 chunks).
	for _, n := range []int{0, 1, 17, ChunkBytes - 1, ChunkBytes, ChunkBytes + 1, 2 * ChunkBytes, 16 * ChunkBytes, 17 * ChunkBytes, 35 * ChunkBytes} {
		var s string
		if n > 0 {
			pat := "abc\n中🌍"
			s = strings.Repeat(pat, n/len(pat)+1)[:n]
		}
		root := Build(s)
		if err := Check(root); err != nil {
			t.Fatalf("Build(len=%d): %v", n, err)
		}
		if TextOf(root).String() != s || Sum(root) != refSummary(s) {
			t.Fatalf("Build(len=%d): content or summary mismatch", n)
		}
	}

	// Split and Join across valid and invalid UTF-8 at every byte offset.
	for _, s := range []string{"abcdef\ngh\n", "中🌍a\n\xf0\x9f\x98\x80\xc2\x80", strings.Repeat("a", 50) + "🌍\x80\xf0\x9f" + strings.Repeat("b\n", 30)} {
		root := Build(s)
		for at := -1; at <= len(s)+1; at++ {
			l, r := Split(root, at)
			if err := Check(l); err != nil {
				t.Fatalf("Split(%d) left: %v", at, err)
			}
			if err := Check(r); err != nil {
				t.Fatalf("Split(%d) right: %v", at, err)
			}
			clamped := max(0, min(at, len(s)))
			if TextOf(l).String() != s[:clamped] || TextOf(r).String() != s[clamped:] {
				t.Fatalf("Split(%d) text mismatch", at)
			}
			joined := Join(l, r)
			if err := Check(joined); err != nil {
				t.Fatalf("Join after Split(%d): %v", at, err)
			}
			if TextOf(joined).String() != s || Sum(joined) != refSummary(s) {
				t.Fatalf("Join after Split(%d) mismatch", at)
			}
		}
	}
}

func TestQueriesColdWarmAndCrossLeafRunes(t *testing.T) {
	cases := []string{
		"",
		"no newlines at all",
		strings.Repeat("x", ChunkBytes*2+5), // multi-chunk, zero newlines
		"a\nb\n\nc",
		"hello 世界\n🌍 emoji\n\x80\xf0\x9f\nlast",
		strings.Repeat("func f() { /* 中文 🌍 */ }\n", 400),
		strings.Repeat("\x80\x9f\n", 1500), // invalid UTF-8 with Bytes == Runes
	}
	for _, s := range cases {
		// Check both cold (before lines() is built) and warm (after LineRange populates lines()).
		for _, warm := range []bool{false, true} {
			tx := New(s)
			if warm {
				for i := range tx.LineCount() {
					tx.LineRange(i)
				}
			}
			lines := strings.Split(s, "\n")
			for i := -1; i <= len(lines); i++ {
				want := ""
				if i >= 0 && i < len(lines) {
					want = lines[i]
				}
				if got := tx.Line(i); got != want {
					t.Fatalf("warm=%v Line(%d) = %q, want %q", warm, i, got, want)
				}
			}
			// Sample offsets including edges and every byte for short strings.
			step := max(1, len(s)/250)
			for off := -1; off <= len(s)+1; off += step {
				clamped := max(0, min(off, len(s)))
				wantSum := refSummary(s[:clamped])
				if got := Prefix(tx.Root(), off); got != wantSum {
					t.Fatalf("warm=%v Prefix(%d) = %+v, want %+v", warm, off, got, wantSum)
				}
				if got := tx.LineOf(off); got != wantSum.Lines {
					t.Fatalf("warm=%v LineOf(%d) = %d, want %d", warm, off, got, wantSum.Lines)
				}
			}
			// Check ByteOfUnit, RuneOfUnit, ByteOfRune, RuneAt, RuneBefore.
			units := 0
			runeIdx := 0
			for off, r := range s {
				if got := ByteOfRune(tx.Root(), runeIdx); got != off {
					t.Fatalf("ByteOfRune(%d) = %d, want %d", runeIdx, got, off)
				}
				if got := ByteOfUnit(tx.Root(), units); got != off {
					t.Fatalf("ByteOfUnit(%d) = %d, want %d", units, got, off)
				}
				if got := RuneOfUnit(tx.Root(), units); got != runeIdx {
					t.Fatalf("RuneOfUnit(%d) = %d, want %d", units, got, runeIdx)
				}
				gotR, gotSz := tx.RuneAt(off)
				wantR, wantSz := utf8.DecodeRuneInString(s[off:])
				if gotR != wantR || gotSz != wantSz {
					t.Fatalf("RuneAt(%d) = (%q,%d), want (%q,%d)", off, gotR, gotSz, wantR, wantSz)
				}
				if off > 0 {
					br, bsz := tx.RuneBefore(off)
					wbr, wbsz := utf8.DecodeLastRuneInString(s[:off])
					if br != wbr || bsz != wbsz {
						t.Fatalf("RuneBefore(%d) = (%q,%d), want (%q,%d)", off, br, bsz, wbr, wbsz)
					}
				}
				units += len(utf16.Encode([]rune{r}))
				runeIdx++
			}
			if got := ByteOfUnit(tx.Root(), -5); got != 0 {
				t.Fatalf("ByteOfUnit(-5) = %d, want 0", got)
			}
			if got := ByteOfUnit(tx.Root(), units+10); got != len(s) {
				t.Fatalf("ByteOfUnit(past end) = %d, want %d", got, len(s))
			}
		}
	}

	// Cross-leaf multi-byte rune for RuneAt and RuneBefore (constructed via Join of full leaves).
	leftText := strings.Repeat("a", ChunkBytes-2) + "\xf0\x9f"
	rightText := "\x98\x80" + strings.Repeat("b", ChunkBytes-2)
	joined := TextOf(Join(leaf(leftText), leaf(rightText)))
	if joined.Root().left == nil {
		t.Fatal("expected two leaves")
	}
	boundary := ChunkBytes - 2
	if r, sz := joined.RuneAt(boundary); r != '😀' || sz != 4 {
		t.Fatalf("cross-leaf RuneAt = (%q, %d), want ('😀', 4)", r, sz)
	}
	if r, sz := joined.RuneBefore(boundary + 4); r != '😀' || sz != 4 {
		t.Fatalf("cross-leaf RuneBefore = (%q, %d), want ('😀', 4)", r, sz)
	}
	// Verify RuneAt and RuneBefore allocate nothing on non-ASCII (same-leaf and cross-leaf).
	if allocs := testing.AllocsPerRun(50, func() { joined.RuneAt(boundary) }); allocs != 0 {
		t.Fatalf("cross-leaf RuneAt allocs = %v, want 0", allocs)
	}
	if allocs := testing.AllocsPerRun(50, func() { joined.RuneBefore(boundary + 4) }); allocs != 0 {
		t.Fatalf("cross-leaf RuneBefore allocs = %v, want 0", allocs)
	}
	nonASCII := New("prefix😀suffix")
	if allocs := testing.AllocsPerRun(50, func() { nonASCII.RuneAt(6) }); allocs != 0 {
		t.Fatalf("same-leaf RuneAt allocs = %v, want 0", allocs)
	}
	if allocs := testing.AllocsPerRun(50, func() { nonASCII.RuneBefore(10) }); allocs != 0 {
		t.Fatalf("same-leaf RuneBefore allocs = %v, want 0", allocs)
	}
}

func makeAlternatingEdits() (Text, weak.Pointer[byte]) {
	base := New(strings.Repeat("a", ChunkBytes) + strings.Repeat("b", ChunkBytes))
	// Edit left leaf, then capture weak pointer to its text backing array.
	v1 := base.Replace(10, 11, "L")
	leftLeaf := v1.Root().left
	wp := weak.Make(unsafe.StringData(leftLeaf.text))
	// Edit right leaf (shares leftLeaf), then edit left leaf again (replaces leftLeaf).
	v2 := v1.Replace(ChunkBytes+10, ChunkBytes+11, "R")
	v3 := v2.Replace(10, 11, "X")
	return v3, wp
}

func makeSmallSlice() (string, weak.Pointer[byte]) {
	tx := New(strings.Repeat("z", ChunkBytes))
	wp := weak.Make(unsafe.StringData(tx.Root().text))
	return tx.Slice(10, 15), wp
}

func TestMemoryOwnershipAndNoPinning(t *testing.T) {
	tx, wp := makeAlternatingEdits()
	runtime.GC()
	runtime.GC()
	if wp.Value() != nil {
		t.Fatal("alternating in-leaf edits pinned replaced leaf from earlier version")
	}
	runtime.KeepAlive(tx)

	sub, leafWP := makeSmallSlice()
	runtime.GC()
	runtime.GC()
	if leafWP.Value() != nil {
		t.Fatal("small Text.Slice pinned its source 4 KB leaf")
	}
	if sub != "zzzzz" {
		t.Fatalf("sub = %q", sub)
	}
	runtime.KeepAlive(sub)
}

func BenchmarkBuild(b *testing.B) {
	code100K := strings.Repeat("func f() int { return 42 }\n", 4000)
	mixed100K := strings.Repeat("hello 世界 中文测试 🌍\n", 4000)
	for _, tc := range []struct {
		name string
		s    string
	}{
		{"Small", "hello world\n"},
		{"Code100K", code100K},
		{"Mixed100K", mixed100K},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.SetBytes(int64(len(tc.s)))
			b.ReportAllocs()
			for b.Loop() {
				Build(tc.s)
			}
		})
	}
}

func BenchmarkReplaceInLeaf(b *testing.B) {
	code := New(strings.Repeat("func main() { println(123) }\n", 10000))
	mixed := New(strings.Repeat("hello 世界 中文测试 🌍\n", 10000))
	small := New(strings.Repeat("hello world\n", 100))
	for _, tc := range []struct {
		name string
		tx   Text
	}{
		{"ASCII", code},
		{"Mixed", mixed},
		{"SingleLeaf", small},
	} {
		b.Run(tc.name, func(b *testing.B) {
			// Replace one ASCII byte inside a full leaf of the immutable rope
			// so every iteration measures a realistic ~4 KB (or 1.2 KB) in-leaf edit.
			mid := tc.tx.Len() / 2
			for mid < tc.tx.Len() && tc.tx.ByteAt(mid) >= utf8.RuneSelf {
				mid++
			}
			b.ReportAllocs()
			for b.Loop() {
				_ = tc.tx.Replace(mid, mid+1, "y")
			}
		})
	}
}

func BenchmarkLinesIndex(b *testing.B) {
	asciiChunk := strings.Repeat("func f() int { return 42 }\n", ChunkBytes/27)
	mixedChunk := strings.Repeat("hello 世界 中文测试 🌍\n", ChunkBytes/26)
	for _, tc := range []struct {
		name string
		s    string
	}{
		{"ASCII", asciiChunk},
		{"Mixed", mixedChunk},
	} {
		b.Run(tc.name, func(b *testing.B) {
			n := &Node{text: tc.s, sum: Summarize(tc.s), height: 1}
			b.ReportAllocs()
			for b.Loop() {
				n.newlines = nil
				n.lines()
			}
		})
	}
}

func BenchmarkLineOf(b *testing.B) {
	tx := New(strings.Repeat("func main() { println(123) }\n", 10000))
	offs := make([]int, 256)
	for i := range offs {
		offs[i] = (i * tx.Len()) / len(offs)
	}
	b.Run("Cold", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; b.Loop(); i++ {
			tx.LineOf(offs[i&255])
		}
	})
	for i := range tx.LineCount() {
		tx.LineRange(i)
	}
	b.Run("Warm", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; b.Loop(); i++ {
			tx.LineOf(offs[i&255])
		}
	})
}

func BenchmarkPrefix(b *testing.B) {
	code := New(strings.Repeat("func main() { println(123) }\n", 10000))
	mixed := New(strings.Repeat("hello 世界 中文测试 🌍\n", 10000))
	for _, tc := range []struct {
		name string
		tx   Text
	}{
		{"ASCII", code},
		{"Mixed", mixed},
	} {
		b.Run(tc.name, func(b *testing.B) {
			root := tc.tx.Root()
			for i := range tc.tx.LineCount() {
				tc.tx.LineRange(i)
			}
			offs := make([]int, 256)
			for i := range offs {
				off := (i * tc.tx.Len()) / len(offs)
				for off > 0 && !utf8.RuneStart(tc.tx.ByteAt(off)) {
					off--
				}
				offs[i] = off
			}
			b.ReportAllocs()
			for i := 0; b.Loop(); i++ {
				Prefix(root, offs[i&255])
			}
		})
	}
}

func BenchmarkByteAfterRunes(b *testing.B) {
	code := New(strings.Repeat("func main() { println(123) }\n", 10000))
	mixed := New(strings.Repeat("hello 世界 中文测试 🌍\n", 10000))
	for _, tc := range []struct {
		name string
		tx   Text
	}{
		{"ASCII", code},
		{"Mixed", mixed},
	} {
		b.Run(tc.name, func(b *testing.B) {
			root := tc.tx.Root()
			b.ReportAllocs()
			for b.Loop() {
				ByteAfterRunes(root, 100, 20000)
			}
		})
	}
}

func BenchmarkByteOfUnit(b *testing.B) {
	code := New(strings.Repeat("func main() { println(123) }\n", 10000))
	root := code.Root()
	total := Sum(root).Units
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		ByteOfUnit(root, (i*997)%total)
	}
}

func BenchmarkSliceAndLine(b *testing.B) {
	tx := New(strings.Repeat("func main() { println(123) }\n", 10000))
	nLines := tx.LineCount() - 1
	b.Run("Line", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; b.Loop(); i++ {
			tx.Line(i % nLines)
		}
	})
	b.Run("SliceShort", func(b *testing.B) {
		total := tx.Len() - 32
		b.ReportAllocs()
		for i := 0; b.Loop(); i++ {
			off := (i * 997) % total
			tx.Slice(off, off+16)
		}
	})
	b.Run("RuneAtMixed", func(b *testing.B) {
		mixed := New(strings.Repeat("hello 世界 中文测试 🌍\n", 10000))
		off := mixed.Len() / 2
		for off > 0 && !utf8.RuneStart(mixed.ByteAt(off)) {
			off--
		}
		// Advance to a non-ASCII rune.
		for mixed.ByteAt(off) < utf8.RuneSelf {
			off++
		}
		b.ReportAllocs()
		for b.Loop() {
			mixed.RuneAt(off)
		}
	})
}
