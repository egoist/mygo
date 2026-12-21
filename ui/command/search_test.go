package command

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// Reference implementation matching the original unoptimized algorithm,
// used by differential tests to verify exact score and ranking parity.
func refWordStart(prev, r rune, pos int) bool {
	return pos == 0 || !unicode.IsLetter(prev) && !unicode.IsDigit(prev) || unicode.IsLower(prev) && unicode.IsUpper(r)
}

func refFoldEqual(a, b rune) bool {
	if a == b {
		return true
	}
	if a < utf8.RuneSelf && b < utf8.RuneSelf {
		if a >= 'A' && a <= 'Z' {
			a += 'a' - 'A'
		}
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		return a == b
	}
	for r := unicode.SimpleFold(a); r != a; r = unicode.SimpleFold(r) {
		if r == b {
			return true
		}
	}
	return false
}

func refFuzzyFrom(text string, query []rune, start int) (int, bool) {
	n := utf8.RuneCountInString(text)
	score, at, last, first := -n/4, 0, -2, -1
	var prev rune
	pos := 0
	for _, r := range text {
		if pos < start {
			prev, pos = r, pos+1
			continue
		}
		if refFoldEqual(r, query[at]) {
			if first < 0 {
				first = pos
			}
			score += 10 - pos
			if refWordStart(prev, r, pos) {
				score += 24
			}
			if pos == last+1 {
				score += 14
			}
			last = pos
			at++
			if at == len(query) {
				if first == 0 && last == len(query)-1 {
					score += 2000
					if n == len(query) {
						score += 2000
					}
				}
				return score, true
			}
		}
		prev = r
		pos++
	}
	return 0, false
}

func refFuzzy(text string, query []rune) (int, bool) {
	if len(query) == 0 {
		return 0, true
	}
	best, found := 0, false
	var prev rune
	pos := 0
	for _, r := range text {
		if refFoldEqual(r, query[0]) && refWordStart(prev, r, pos) {
			if score, ok := refFuzzyFrom(text, query, pos); ok && (!found || score > best) {
				best, found = score, true
			}
		}
		prev, pos = r, pos+1
	}
	if found {
		return best, true
	}
	return refFuzzyFrom(text, query, 0)
}

func refItemScore(it Item, terms [][]rune) (int, bool) {
	score := 0
	for _, q := range terms {
		a, okA := refFuzzy(it.Title, q)
		b, okB := refFuzzy(it.Keywords, q)
		if !okA && !okB {
			return 0, false
		}
		if okA {
			a += 500
		}
		if !okA {
			a = b
		} else if okB {
			a = max(a, b)
		}
		score += a
	}
	return score, true
}

func refSearch(items []Item, query string) []match {
	terms := strings.Fields(query)
	queries := make([][]rune, len(terms))
	for i, term := range terms {
		queries[i] = []rune(term)
	}
	var out []match
	for i, it := range items {
		if score, ok := refItemScore(it, queries); ok {
			out = append(out, match{i, score})
		}
	}
	slices.SortStableFunc(out, func(a, b match) int { return cmp.Compare(b.score, a.score) })
	return out
}

func TestFoldCanonEquivalence(t *testing.T) {
	for b := range byte(utf8.RuneSelf) {
		if got, want := asciiMaskBit(b), runeMaskBit(rune(b)); got != want {
			t.Fatalf("ASCII byte 0x%02x: asciiMaskBit=%x != runeMaskBit=%x", b, got, want)
		}
		lb := asciiLower(b)
		if !(lb >= 'a' && lb <= 'z') && unicode.SimpleFold(rune(b)) != rune(b) {
			t.Fatalf("non-letter ASCII byte 0x%02x has unexpected SimpleFold partner %U", b, unicode.SimpleFold(rune(b)))
		}
	}
	for r := rune(0); r <= unicode.MaxRune; r++ {
		f := unicode.SimpleFold(r)
		if f == r {
			continue
		}
		if foldCanon(r) != foldCanon(f) {
			t.Fatalf("foldCanon(%U)=%U != foldCanon(%U)=%U", r, foldCanon(r), f, foldCanon(f))
		}
		if runeMaskBit(r) != runeMaskBit(f) {
			t.Fatalf("runeMaskBit(%U)=%x != runeMaskBit(%U)=%x", r, runeMaskBit(r), f, runeMaskBit(f))
		}
	}
}

func TestFuzzyExactScoreMatchesReference(t *testing.T) {
	longASCII := strings.Repeat("openFile ", 10) + "TargetEnd"
	longCamel := "prefix" + strings.Repeat("aB", 50)
	longQuery := strings.Repeat("ab", 45)
	texts := []string{
		"",
		"a",
		"Open File",
		"Show Sidebar",
		"Toggle Sidebar",
		"xab a",
		"xa az",
		"a xab",
		"az",
		"ab x",
		"camelCaseWordHump",
		"foo_bar-baz.qux/0123",
		longASCII,
		longCamel,
		"Kelvin K",
		"\u212aelvin",  // Kelvin sign U+212A folding to k/K
		"\u017fetting", // Latin small letter long s U+017F folding to s/S
		"Σ Settings 中文",
		"aΣ bΩ αB open文件Name",
		"🚀 Launch Rocket",
		"bad\xffutf8\xc3text",
		"caf\xc3\xa9 menu",
	}
	queries := []string{
		"",
		"a",
		"k",
		"K",
		"\u212a", // Kelvin sign
		"s",
		"\u017f", // long s
		"ab",
		"of",
		"side",
		"cw",
		"0123",
		"te",
		"targetend",
		"σ",
		"ς",
		"中文",
		"aσ",
		"αb",
		"🚀",
		"\xff",
		"\xc3",
		"\xc3\xa9",
		longQuery,
	}
	for _, text := range texts {
		mask, wsBits, rLen, _, ascii := analyzeText(text)
		for _, q := range queries {
			qr := []rune(q)
			wantScore, wantOK := refFuzzy(text, qr)
			gotScore, gotOK := fuzzy(text, qr)
			if gotScore != wantScore || gotOK != wantOK {
				t.Fatalf("fuzzy(%q, %q) = (%d, %v), want (%d, %v)", text, q, gotScore, gotOK, wantScore, wantOK)
			}
			// Also test the bitmask-accelerated path directly when both are ASCII.
			qMask, _, _, _, qASCII := analyzeText(q)
			if ascii && qASCII {
				lower := make([]byte, len(q))
				for i := range q {
					lower[i] = asciiLower(q[i])
				}
				var got2 int
				var ok2 bool
				if len(q) == 0 {
					got2, ok2 = 0, true
				} else if mask&qMask == qMask {
					if int(rLen) <= 64 {
						got2, ok2 = fuzzyASCIIBits(text, lower, wsBits)
					} else {
						got2, ok2 = fuzzyASCII(text, lower)
					}
				}
				if got2 != wantScore || ok2 != wantOK {
					t.Fatalf("fuzzyASCII/Bits(%q, %q) = (%d, %v), want (%d, %v)", text, q, got2, ok2, wantScore, wantOK)
				}
			}
		}
	}
}

func TestRefreshIncrementalAndEdgeCasesMatchReference(t *testing.T) {
	items := []Item{
		{ID: "1", Title: "Open File", Keywords: "read browse file"},
		{ID: "2", Title: "Open Folder", Keywords: "dir browse"},
		{ID: "3", Title: "Show Sidebar", Keywords: "panel layout"},
		{ID: "4", Title: "Toggle Sidebar", Keywords: "side"}, // Keywords exact match beats Title+500!
		{ID: "5", Title: "Settings", Keywords: "preferences configuration"},
		{ID: "6", Title: "Format Document", Keywords: "format"}, // Keywords exact match vs Title prefix
		{ID: "7", Title: strings.Repeat("Long Title Word ", 6) + "Tail", Keywords: strings.Repeat("kw ", 30) + "tail"},
		{ID: "8", Title: "Σ Settings 中文", Keywords: "\u212aelvin \u017fetting"},
		{ID: "9", Title: "Kelvin K", Keywords: "temperature"},
		{ID: "10", Title: "xab a", Keywords: ""},
		{ID: "11", Title: "", Keywords: "only keyword"},
		{ID: "12", Title: "caf\xc3\xa9", Keywords: "bad\xffutf8", Disabled: true},
	}

	var s results
	sequence := []string{
		"",
		"   ",
		"s",
		"si",
		"sid",
		"side",
		"side ",
		"side\u00a0",
		"side p",
		"side pa",
		"side",
		"o",
		"of",
		"of ",
		"op f",
		"op fi",
		"opf",
		"format",
		"tail",
		"k",
		"\u212a",
		"s",
		"\u017f",
		"σ 中文",
		"ab",
		"only",
		"zzzz",
		"zzzzz",
		"\xc3",
		"\xc3\xa9",
		"",
	}
	for step, q := range sequence {
		s.refresh(items, q, step == 0)
		want := refSearch(items, q)
		if !slices.Equal(s.matches, want) {
			t.Fatalf("step %d query %q:\ngot  %v\nwant %v", step, q, s.matches, want)
		}
	}

	// Verify in-place mutation of caller's items slice invalidates cached metadata.
	mut := slices.Clone(items)
	s.refresh(mut, "format", false)
	mut[0].Title = "Format Now"
	mut[0].Keywords = "instant"
	s.refresh(mut, "format", false)
	if want := refSearch(mut, "format"); !slices.Equal(s.matches, want) {
		t.Fatalf("after in-place mutation:\ngot  %v\nwant %v", s.matches, want)
	}

	// Verify shrinking items clears trailing references and matches reference.
	shorter := mut[:4]
	s.refresh(shorter, "op", false)
	if want := refSearch(shorter, "op"); !slices.Equal(s.matches, want) {
		t.Fatalf("after shrink:\ngot  %v\nwant %v", s.matches, want)
	}
}

func TestSearchRandomizedMatchesReference(t *testing.T) {
	rng := rand.New(rand.NewPCG(42, 99))
	words := []string{
		"Open", "File", "Save", "Format", "Sidebar", "Toggle", "Show", "Git", "Commit",
		"Branch", "Search", "Replace", "camelCase", "sub_word", "123", "Σ", "ς", "中文",
		"设置", "\u212aelvin", "\u017fync", "xab", "a",
	}
	makeText := func(maxWords int) string {
		n := rng.IntN(maxWords + 1)
		var b strings.Builder
		for i := range n {
			if i > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(words[rng.IntN(len(words))])
		}
		return b.String()
	}
	items := make([]Item, 120)
	for i := range items {
		maxW := 5
		if i%17 == 0 {
			maxW = 20 // exercises > 64-byte ASCII and Unicode paths
		}
		items[i] = Item{
			ID:       fmt.Sprint(i),
			Title:    makeText(maxW),
			Keywords: makeText(maxW),
			Disabled: i%11 == 0,
		}
	}
	alphabet := []rune{'o', 'f', 's', 'i', 'd', 'e', 't', 'g', 'c', 'a', 'b', 'k', ' ', '1', 'Σ', 'ς', '中', '\u212a', '\u017f', 'z'}
	var s results
	q := ""
	for step := range 400 {
		switch rng.IntN(5) {
		case 0, 1: // append rune (tests narrowing)
			if len(q) < 12 {
				q += string(alphabet[rng.IntN(len(alphabet))])
			}
		case 2: // backspace
			if rs := []rune(q); len(rs) > 0 {
				q = string(rs[:len(rs)-1])
			}
		case 3: // whitespace suffix
			q += " "
		case 4: // fresh short query
			n := rng.IntN(5)
			var b strings.Builder
			for range n {
				b.WriteRune(alphabet[rng.IntN(len(alphabet))])
			}
			q = b.String()
		}
		s.refresh(items, q, step == 0)
		want := refSearch(items, q)
		if !slices.Equal(s.matches, want) {
			t.Fatalf("step %d query %q:\ngot  %v\nwant %v", step, q, s.matches, want)
		}
	}
}

func TestSteadyQueryAllocs(t *testing.T) {
	items := make([]Item, 500)
	for i := range items {
		items[i] = Item{
			ID:       fmt.Sprint(i),
			Title:    fmt.Sprintf("Open File %04d", i),
			Keywords: "read browse file",
		}
	}
	var s results
	s.refresh(items, "of", true)
	s.refresh(items, "op fi", false)
	s.refresh(items, "Σ 中文", false)
	i := 0
	queries := []string{"of", "op", "op f", "op fi", "Σ 中文", ""}
	if n := testing.AllocsPerRun(100, func() {
		s.refresh(items, queries[i%len(queries)], false)
		i++
	}); n != 0 {
		t.Fatalf("steady-state search allocated %.1f times/refresh, want 0", n)
	}
}

func FuzzFuzzyExactScore(f *testing.F) {
	for _, s := range [][2]string{
		{"Open File", "of"},
		{"Toggle Sidebar", "side"},
		{"xab a", "ab"},
		{"Σ ς σ", "Σσ"},
		{"中文设置", "中设"},
		{"Kelvin K", "\u212a"},
		{"\u212aelvin", "k"},
		{"\u017fetting", "s"},
		{"bad\xff\xc3utf8", "\xff"},
	} {
		f.Add(s[0], s[1])
	}
	f.Fuzz(func(t *testing.T, text, query string) {
		if len(text) > 512 || len(query) > 512 {
			return
		}
		qr := []rune(query)
		wantScore, wantOK := refFuzzy(text, qr)
		gotScore, gotOK := fuzzy(text, qr)
		if gotScore != wantScore || gotOK != wantOK {
			t.Fatalf("fuzzy(%q, %q) = (%d, %v), want (%d, %v)", text, query, gotScore, gotOK, wantScore, wantOK)
		}
		// Also verify itemScoreMeta matches refItemScore on the same strings.
		it := Item{ID: "x", Title: text, Keywords: query}
		m := buildItemMeta(it)
		var r results
		r.parseTerms(query)
		wantItem, wantItemOK := refItemScore(it, func() [][]rune {
			ts := strings.Fields(query)
			out := make([][]rune, len(ts))
			for i, term := range ts {
				out[i] = []rune(term)
			}
			return out
		}())
		gotItem, gotItemOK := itemScoreMeta(&it, &m, r.terms)
		if gotItem != wantItem || gotItemOK != wantItemOK {
			t.Fatalf("itemScoreMeta(%q, %q) = (%d, %v), want (%d, %v)", text, query, gotItem, gotItemOK, wantItem, wantItemOK)
		}
	})
}

func diverseItems(n int) []Item {
	verbs := []string{"Open", "Close", "Toggle", "Show", "Hide", "Format", "Search", "Replace", "Run", "Build", "Debug", "Inspect", "Rename", "Delete", "Copy", "Paste", "Split", "Merge", "Commit", "Push"}
	nouns := []string{"File", "Folder", "Sidebar", "Terminal", "Editor", "Panel", "Document", "Workspace", "Settings", "Preferences", "Branch", "Diff", "Timeline", "Outline", "Problems", "Output", "Console", "Tab", "Window", "Layout"}
	kws := []string{"read browse", "git scm", "code style", "view ui", "project tree", "find grep", "exec task", "config env", "pane split", "clipboard edit"}
	items := make([]Item, n)
	for i := range items {
		items[i] = Item{
			ID:       fmt.Sprint(i),
			Title:    fmt.Sprintf("%s %s %04d", verbs[i%len(verbs)], nouns[(i/len(verbs))%len(nouns)], i),
			Keywords: kws[i%len(kws)],
		}
	}
	return items
}

func BenchmarkSearch10000Selective(b *testing.B) {
	items := diverseItems(10000)
	var s results
	s.refresh(items, "", true)
	queries := []string{"format doc", "git commit", "toggle side", "settings env"}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.refresh(items, queries[i%len(queries)], false)
	}
}

func BenchmarkSearch10000Incremental(b *testing.B) {
	items := diverseItems(10000)
	var s results
	s.refresh(items, "", true)
	steps := []string{"f", "fo", "for", "form", "forma", "format", "format d", "format do"}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		s.refresh(items, "", false)
		for _, q := range steps {
			s.refresh(items, q, false)
		}
	}
}

func BenchmarkSearch10000Unicode(b *testing.B) {
	verbs := []string{"打开", "关闭", "切换", "显示", "格式化", "搜索", "替换", "运行", "构建", "调试"}
	nouns := []string{"文件", "侧边栏", "终端", "编辑器", "设置", "工作区", "分支", "差异视图", "大纲", "窗口"}
	items := make([]Item, 10000)
	for i := range items {
		items[i] = Item{
			ID:       fmt.Sprint(i),
			Title:    fmt.Sprintf("%s %s %04d", verbs[i%len(verbs)], nouns[(i/len(verbs))%len(nouns)], i),
			Keywords: "中文 命令 palette",
		}
	}
	var s results
	s.refresh(items, "", true)
	queries := []string{"打开 文件", "切换 侧边"}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.refresh(items, queries[i%len(queries)], false)
	}
}
