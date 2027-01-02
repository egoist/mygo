package command

import (
	"math"
	"math/bits"
	"slices"
	"unicode"
	"unicode/utf8"
)

// itemMeta holds per-item search metadata computed once when items change,
// avoiding repeated UTF-8 scanning, accelerating ASCII word-start jumps with
// a 64-bit position mask, and rejecting non-matching fields (both ASCII and
// Unicode) via a 64-bit case-fold-canonical character bloom mask.
type itemMeta struct {
	titleMask, kwMask   uint64
	titleWS, kwWS       uint64 // bit i set iff byte i (< 64) is an ASCII word start
	titleLen, kwLen     int32
	kwFirst             byte // folded first ASCII byte of Keywords when kwASCII && kwLen > 0
	titleASCII, kwASCII bool
}

// searchTerm holds one whitespace-separated query term parsed into reusable
// scratch buffers on results.
type searchTerm struct {
	runes       []rune
	lower       []byte
	mask        uint64
	maxNoPrefix int // upper bound (before -n/4) when first rune does not match
	maxPrefix   int // upper bound (before -n/4) when first rune matches and n > len(runes)
	maxExact    int // upper bound (before -n/4) when first rune matches and n == len(runes)
	ascii       bool
	noFold      bool // true when no rune in runes has any Unicode case-fold equivalent
}

func termsEqual(a, b []searchTerm) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !slices.Equal(a[i].runes, b[i].runes) {
			return false
		}
	}
	return true
}

// termsNarrow reports whether every item matching b must already have matched
// non-empty a: each term of a is a prefix of the corresponding term in b.
func termsNarrow(a, b []searchTerm) bool {
	if len(a) == 0 || len(b) < len(a) {
		return false
	}
	for i := range a {
		if len(b[i].runes) < len(a[i].runes) || !slices.Equal(a[i].runes, b[i].runes[:len(a[i].runes)]) {
			return false
		}
	}
	return true
}

func asciiLower(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + ('a' - 'A')
	}
	return b
}

func isASCIIAlnum(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

func isASCIISpace(b byte) bool {
	return b == ' ' || (b >= '\t' && b <= '\r')
}

func asciiWordStart(prev, b byte, pos int) bool {
	if pos == 0 || !isASCIIAlnum(prev) {
		return true
	}
	return prev >= 'a' && prev <= 'z' && b >= 'A' && b <= 'Z'
}

func asciiMaskBit(b byte) uint64 {
	b = asciiLower(b)
	switch {
	case b >= 'a' && b <= 'z':
		return uint64(1) << (b - 'a')
	case b >= '0' && b <= '9':
		return uint64(1) << (26 + b - '0')
	default:
		return uint64(1) << (36 + b%28)
	}
}

// foldCanon returns the smallest rune in r's unicode.SimpleFold equivalence
// class, so any two runes with foldEqual(a, b) produce the exact same value
// (including cross-ASCII pairs such as 'k'/'K'/'\u212a' and 's'/'S'/'\u017f').
func foldCanon(r rune) rune {
	if r < utf8.RuneSelf {
		if r >= 'a' && r <= 'z' {
			return r - ('a' - 'A')
		}
		return r
	}
	minR := r
	for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
		if f < minR {
			minR = f
		}
	}
	return minR
}

func runeMaskBit(r rune) uint64 {
	c := foldCanon(r)
	if c < utf8.RuneSelf {
		return asciiMaskBit(byte(c))
	}
	return uint64(1) << ((uint32(c) * 2654435761) >> 26)
}

func analyzeText(s string) (mask, wsBits uint64, runeCount int32, first byte, ascii bool) {
	var prev byte
	for i := 0; i < len(s); i++ {
		b := s[i]
		if b >= utf8.RuneSelf {
			// Continue computing the fold-canonical mask and rune count for
			// the non-ASCII remainder; earlier ASCII bytes already set their
			// canonical bits identically to runeMaskBit.
			n := int32(i)
			for j := i; j < len(s); {
				r, sz := utf8.DecodeRuneInString(s[j:])
				mask |= runeMaskBit(r)
				n++
				j += sz
			}
			return mask, 0, n, 0, false
		}
		mask |= asciiMaskBit(b)
		if i < 64 && asciiWordStart(prev, b, i) {
			wsBits |= uint64(1) << uint(i)
		}
		prev = b
	}
	if len(s) > 0 {
		first = asciiLower(s[0])
	}
	return mask, wsBits, int32(len(s)), first, true
}

func buildItemMeta(it Item) itemMeta {
	tm, tws, tl, _, ta := analyzeText(it.Title)
	km, kws, kl, kf, ka := analyzeText(it.Keywords)
	return itemMeta{
		titleMask:  tm,
		kwMask:     km,
		titleWS:    tws,
		kwWS:       kws,
		titleLen:   tl,
		kwLen:      kl,
		kwFirst:    kf,
		titleASCII: ta,
		kwASCII:    ka,
	}
}

// termScoreBounds returns the query-only portions (before subtracting n/4) of
// the upper bounds on fuzzy(text, query) for non-prefix, prefix, and exact
// matches.
func termScoreBounds(qLen int) (noPrefix, prefix, exact int) {
	if qLen == 0 {
		return 0, 0, 0
	}
	base := 24*qLen + 14*(qLen-1) - qLen*(qLen-1)/2
	noPrefix = 9*qLen + base
	prefix = 10*qLen + base + 2000
	exact = prefix + 2000
	return noPrefix, prefix, exact
}

// parseTerms splits query on Unicode whitespace (matching strings.Fields) into
// reusable buffers on s without heap allocations in steady state.
func (s *results) parseTerms(query string) {
	s.terms = s.terms[:0]
	s.termRunes = s.termRunes[:0]
	s.termLower = s.termLower[:0]
	if query == "" {
		return
	}
	type span struct {
		rStart, rEnd int
		lStart, lEnd int
		mask         uint64
		ascii        bool
		noFold       bool
	}
	var stackSpans [8]span
	spans := stackSpans[:0]

	queryASCII := true
	for i := 0; i < len(query); i++ {
		if query[i] >= utf8.RuneSelf {
			queryASCII = false
			break
		}
	}
	if queryASCII {
		for i := 0; i < len(query); {
			for i < len(query) && isASCIISpace(query[i]) {
				i++
			}
			if i >= len(query) {
				break
			}
			rStart := len(s.termRunes)
			lStart := len(s.termLower)
			var mask uint64
			noFold := true
			for i < len(query) && !isASCIISpace(query[i]) {
				b := query[i]
				lb := asciiLower(b)
				if lb >= 'a' && lb <= 'z' {
					noFold = false
				}
				s.termRunes = append(s.termRunes, rune(b))
				s.termLower = append(s.termLower, lb)
				mask |= asciiMaskBit(lb)
				i++
			}
			spans = append(spans, span{
				rStart: rStart, rEnd: len(s.termRunes),
				lStart: lStart, lEnd: len(s.termLower),
				mask: mask, ascii: true, noFold: noFold,
			})
		}
	} else {
		for i := 0; i < len(query); {
			r, sz := utf8.DecodeRuneInString(query[i:])
			if unicode.IsSpace(r) {
				i += sz
				continue
			}
			rStart := len(s.termRunes)
			lStart := len(s.termLower)
			var mask uint64
			termASCII := true
			noFold := true
			for i < len(query) {
				r, sz = utf8.DecodeRuneInString(query[i:])
				if unicode.IsSpace(r) {
					break
				}
				s.termRunes = append(s.termRunes, r)
				mask |= runeMaskBit(r)
				if noFold && unicode.SimpleFold(r) != r {
					noFold = false
				}
				if termASCII {
					if r < utf8.RuneSelf {
						s.termLower = append(s.termLower, asciiLower(byte(r)))
					} else {
						termASCII = false
						s.termLower = s.termLower[:lStart]
					}
				}
				i += sz
			}
			spans = append(spans, span{
				rStart: rStart, rEnd: len(s.termRunes),
				lStart: lStart, lEnd: len(s.termLower),
				mask: mask, ascii: termASCII, noFold: noFold,
			})
		}
	}
	for _, sp := range spans {
		var lower []byte
		if sp.ascii {
			lower = s.termLower[sp.lStart:sp.lEnd]
		}
		qRunes := s.termRunes[sp.rStart:sp.rEnd]
		noPrefix, prefix, exact := termScoreBounds(len(qRunes))
		s.terms = append(s.terms, searchTerm{
			runes:       qRunes,
			lower:       lower,
			mask:        sp.mask,
			maxNoPrefix: noPrefix,
			maxPrefix:   prefix,
			maxExact:    exact,
			ascii:       sp.ascii,
			noFold:      sp.noFold,
		})
	}
}

func (q *searchTerm) upperBound(n int, firstMatches bool) int {
	if n < len(q.runes) {
		return math.MinInt
	}
	if !firstMatches {
		return q.maxNoPrefix - n/4
	}
	if n == len(q.runes) {
		return q.maxExact - n/4
	}
	return q.maxPrefix - n/4
}

func itemScoreMeta(it *Item, m *itemMeta, terms []searchTerm) (int, bool) {
	score := 0
	for i := range terms {
		q := &terms[i]
		qLen := len(q.runes)
		var a int
		var okA bool
		tLen := int(m.titleLen)
		if tLen >= qLen && m.titleMask&q.mask == q.mask {
			if m.titleASCII && q.ascii {
				if tLen <= 64 {
					a, okA = fuzzyASCIIBits(it.Title, q.lower, m.titleWS)
				} else {
					a, okA = fuzzyASCII(it.Title, q.lower)
				}
			} else {
				a, okA = fuzzyUnicode(it.Title, q.runes, tLen, q.noFold)
			}
		}
		if okA {
			a += 500
			// Skip scoring Keywords when even its theoretical maximum score
			// cannot beat the matched Title score.
			kwLen := int(m.kwLen)
			if kwLen < qLen || m.kwMask&q.mask != q.mask {
				score += a
				continue
			}
			if m.kwASCII && q.ascii {
				if a >= q.upperBound(kwLen, m.kwFirst == q.lower[0]) {
					score += a
					continue
				}
				var b int
				var okB bool
				if kwLen <= 64 {
					b, okB = fuzzyASCIIBits(it.Keywords, q.lower, m.kwWS)
				} else {
					b, okB = fuzzyASCII(it.Keywords, q.lower)
				}
				if okB && b > a {
					a = b
				}
			} else {
				r0, _ := utf8.DecodeRuneInString(it.Keywords)
				firstMatches := r0 == q.runes[0]
				if !firstMatches && !q.noFold {
					firstMatches = foldEqual(r0, q.runes[0])
				}
				if a >= q.upperBound(kwLen, firstMatches) {
					score += a
					continue
				}
				if b, okB := fuzzyUnicode(it.Keywords, q.runes, kwLen, q.noFold); okB && b > a {
					a = b
				}
			}
			score += a
			continue
		}
		kwLen := int(m.kwLen)
		if kwLen < qLen || m.kwMask&q.mask != q.mask {
			return 0, false
		}
		var b int
		var okB bool
		if m.kwASCII && q.ascii {
			if kwLen <= 64 {
				b, okB = fuzzyASCIIBits(it.Keywords, q.lower, m.kwWS)
			} else {
				b, okB = fuzzyASCII(it.Keywords, q.lower)
			}
		} else {
			b, okB = fuzzyUnicode(it.Keywords, q.runes, kwLen, q.noFold)
		}
		if !okB {
			return 0, false
		}
		score += b
	}
	return score, true
}

// fuzzy favors contiguous matches and starts of words (including camel
// case). SimpleFold handles Unicode case equivalents without allocating
// a normalized copy of each command for every search term. The match is
// tried from every word start, not only the first letter it finds, so
// "side" reads the whole word "Sidebar" rather than the S of "Show".
func fuzzy(text string, query []rune) (int, bool) {
	qLen := len(query)
	if qLen == 0 {
		return 0, true
	}
	if qLen <= 64 && len(text) >= qLen {
		var lowerBuf [64]byte
		qASCII := true
		for i, r := range query {
			if r < 0 || r >= utf8.RuneSelf {
				qASCII = false
				break
			}
			lowerBuf[i] = asciiLower(byte(r))
		}
		if qASCII {
			tASCII := true
			for i := 0; i < len(text); i++ {
				if text[i] >= utf8.RuneSelf {
					tASCII = false
					break
				}
			}
			if tASCII {
				return fuzzyASCII(text, lowerBuf[:qLen])
			}
		}
	}
	return fuzzyUnicode(text, query, -1, false)
}

// fuzzyASCIIBits scores an ASCII string of length <= 64 using its precomputed
// word-start bitmask wsBits, jumping directly between word starts via TZCNT.
func fuzzyASCIIBits(text string, lower []byte, wsBits uint64) (int, bool) {
	qLen := len(lower)
	if qLen == 0 {
		return 0, true
	}
	n := len(text)
	if n < qLen {
		return 0, false
	}
	q0 := lower[0]
	limit := n - qLen
	best, found := 0, false
	for m := wsBits & ((uint64(2) << uint(limit)) - 1); m != 0; m &= m - 1 {
		i := bits.TrailingZeros64(m)
		if asciiLower(text[i]) == q0 {
			score, ok := fuzzyFromASCIIBits(text, lower, i, wsBits)
			if !ok {
				break
			}
			if !found || score > best {
				best, found = score, true
			}
			if qLen == 1 {
				return best, true
			}
		}
	}
	if found {
		return best, true
	}
	// No word start matched: fall back to the first occurrence of q0 in text
	// (skipping word starts, which were already attempted above).
	for i := 0; i <= limit; i++ {
		if asciiLower(text[i]) == q0 {
			if wsBits&(uint64(1)<<uint(i)) != 0 {
				return 0, false
			}
			return fuzzyFromASCIIBits(text, lower, i, wsBits)
		}
	}
	return 0, false
}

func fuzzyFromASCIIBits(text string, lower []byte, start int, wsBits uint64) (int, bool) {
	n := len(text)
	qLen := len(lower)
	score := -n/4 + (10 - start)
	if wsBits&(uint64(1)<<uint(start)) != 0 {
		score += 24
	}
	if qLen == 1 {
		if start == 0 {
			score += 2000
			if n == 1 {
				score += 2000
			}
		}
		return score, true
	}
	last := start
	at := 1
	target := lower[1]
	for i := start + 1; i < n; i++ {
		if asciiLower(text[i]) == target {
			score += 10 - i
			if wsBits&(uint64(1)<<uint(i)) != 0 {
				score += 24
			}
			if i == last+1 {
				score += 14
			}
			last = i
			at++
			if at == qLen {
				if start == 0 && last == qLen-1 {
					score += 2000
					if n == qLen {
						score += 2000
					}
				}
				return score, true
			}
			target = lower[at]
		}
	}
	return 0, false
}

func fuzzyASCII(text string, lower []byte) (int, bool) {
	qLen := len(lower)
	if qLen == 0 {
		return 0, true
	}
	n := len(text)
	if n < qLen {
		return 0, false
	}
	q0 := lower[0]
	best, found := 0, false
	firstPos := -1
	firstWasWS := false
	limit := n - qLen
	var prev byte
	for i := 0; i <= limit; i++ {
		b := text[i]
		if asciiLower(b) == q0 {
			ws := asciiWordStart(prev, b, i)
			if firstPos < 0 {
				firstPos = i
				firstWasWS = ws
			}
			if ws {
				score, ok := fuzzyFromASCII(text, lower, i, true)
				if !ok {
					break
				}
				if !found || score > best {
					best, found = score, true
				}
				if qLen == 1 {
					return best, true
				}
			}
		}
		prev = b
	}
	if found {
		return best, true
	}
	if firstPos < 0 || firstWasWS {
		return 0, false
	}
	return fuzzyFromASCII(text, lower, firstPos, false)
}

func fuzzyFromASCII(text string, lower []byte, start int, startWS bool) (int, bool) {
	n := len(text)
	qLen := len(lower)
	score := -n/4 + (10 - start)
	if startWS {
		score += 24
	}
	if qLen == 1 {
		if start == 0 {
			score += 2000
			if n == 1 {
				score += 2000
			}
		}
		return score, true
	}
	last := start
	at := 1
	target := lower[1]
	prev := text[start]
	for i := start + 1; i < n; i++ {
		b := text[i]
		if asciiLower(b) == target {
			score += 10 - i
			if asciiWordStart(prev, b, i) {
				score += 24
			}
			if i == last+1 {
				score += 14
			}
			last = i
			at++
			if at == qLen {
				if start == 0 && last == qLen-1 {
					score += 2000
					if n == qLen {
						score += 2000
					}
				}
				return score, true
			}
			target = lower[at]
		}
		prev = b
	}
	return 0, false
}

func fuzzyUnicode(text string, query []rune, runeCount int, noFold bool) (int, bool) {
	qLen := len(query)
	if qLen == 0 {
		return 0, true
	}
	if runeCount >= 0 && runeCount < qLen {
		return 0, false
	}
	q0 := query[0]
	best, found := 0, false
	firstPos := -1
	firstNextByte := 0
	var firstRune rune
	firstWasWS := false
	n := runeCount
	var prev rune
	pos := 0
	for byteOff := 0; byteOff < len(text); {
		r, sz := utf8.DecodeRuneInString(text[byteOff:])
		nextOff := byteOff + sz
		eq := r == q0
		if !eq && !noFold {
			eq = foldEqual(r, q0)
		}
		if eq {
			ws := wordStart(prev, r, pos)
			if firstPos < 0 {
				firstPos = pos
				firstNextByte = nextOff
				firstRune = r
				firstWasWS = ws
				if n < 0 {
					n = utf8.RuneCountInString(text)
				}
				if n < qLen {
					return 0, false
				}
			}
			if ws {
				score, ok := fuzzyFromUnicode(text, query, nextOff, pos, r, n, true, noFold)
				if !ok {
					break
				}
				if !found || score > best {
					best, found = score, true
				}
				if qLen == 1 {
					return best, true
				}
			}
		}
		prev, pos, byteOff = r, pos+1, nextOff
	}
	if found {
		return best, true
	}
	if firstPos < 0 || firstWasWS {
		return 0, false
	}
	return fuzzyFromUnicode(text, query, firstNextByte, firstPos, firstRune, n, false, noFold)
}

func fuzzyFromUnicode(text string, query []rune, nextOff, startPos int, startRune rune, n int, startWS, noFold bool) (int, bool) {
	qLen := len(query)
	score := -n/4 + (10 - startPos)
	if startWS {
		score += 24
	}
	if qLen == 1 {
		if startPos == 0 {
			score += 2000
			if n == 1 {
				score += 2000
			}
		}
		return score, true
	}
	last := startPos
	at := 1
	target := query[1]
	prev := startRune
	pos := startPos + 1
	for byteOff := nextOff; byteOff < len(text); {
		r, sz := utf8.DecodeRuneInString(text[byteOff:])
		byteOff += sz
		eq := r == target
		if !eq && !noFold {
			eq = foldEqual(r, target)
		}
		if eq {
			score += 10 - pos
			if wordStart(prev, r, pos) {
				score += 24
			}
			if pos == last+1 {
				score += 14
			}
			last = pos
			at++
			if at == qLen {
				if startPos == 0 && last == qLen-1 {
					score += 2000
					if n == qLen {
						score += 2000
					}
				}
				return score, true
			}
			target = query[at]
		}
		prev = r
		pos++
	}
	return 0, false
}

// wordStart reports whether a match at pos starts a word: the start of the
// text, the run after something that is not a letter or digit, or a camel
// case hump.
func wordStart(prev, r rune, pos int) bool {
	if pos == 0 {
		return true
	}
	if prev < utf8.RuneSelf {
		if !isASCIIAlnum(byte(prev)) {
			return true
		}
		if r < utf8.RuneSelf {
			return prev >= 'a' && prev <= 'z' && r >= 'A' && r <= 'Z'
		}
		return prev >= 'a' && prev <= 'z' && unicode.IsUpper(r)
	}
	return !unicode.IsLetter(prev) && !unicode.IsDigit(prev) || unicode.IsLower(prev) && unicode.IsUpper(r)
}

func foldEqual(a, b rune) bool {
	if a == b {
		return true
	}
	if a < utf8.RuneSelf && b < utf8.RuneSelf {
		return asciiLower(byte(a)) == asciiLower(byte(b))
	}
	for r := unicode.SimpleFold(a); r != a; r = unicode.SimpleFold(r) {
		if r == b {
			return true
		}
	}
	return false
}
