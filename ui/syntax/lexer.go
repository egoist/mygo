package syntax

import (
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// lexer is a tokenizer of the languages most code is in: identifiers and
// keywords, numbers, strings with escapes and interpolations, line and
// block comments, operators and punctuation, configured per language.
// Its state, which fits in 40 bits so that Markdown can hold it for its
// code blocks, packs:
//
//	bits 0-7    the mode: 0 code, 1+k in block comment k, 32+j in string j
//	bits 8-15   the depth of nested block comments
//	bits 16-39  up to three strings an interpolation is inside, 8 bits
//	            each: the string's index plus one, and the braces open in
//	            the interpolation
type lexer struct {
	lineComments  []string
	blockComments [][2]string
	nestComments  bool
	strings       []lexString
	words         map[string]TokenKind
	// foldCase looks keywords up in lower case, as SQL's.
	foldCase bool
	// identChars are characters other than letters, digits and _ in
	// identifiers, as $ in JavaScript.
	identChars string
	// capitalTypes makes capitalized identifiers types.
	capitalTypes bool
	// calls makes identifiers before ( functions.
	calls bool
	// keys makes identifiers and strings before : properties, as JSON's.
	keys bool
	// assignKeys makes identifiers before = properties, and the first of
	// a path before it, as Nix's a.b.c = 1.
	assignKeys bool
	// decorator starts annotations, as @ in Java and Python.
	decorator byte
	// directives makes # at the start of a line a preprocessor line, as
	// C's.
	directives bool
	// regexps lexes /.../ where an expression may start, as JavaScript.
	regexps bool
	// variables makes $name a variable, as in shells and PHP.
	variables bool
	// lifetimes distinguishes 'ident lifetimes/labels from 'c' char literals, as in Rust.
	lifetimes bool
	operators string

	// Precomputed by compile() at construction time (immutable after).
	compiled         bool
	hasPrefixes      bool
	nonASCIIBlockCmt bool
	nonASCIILineCmt  bool
	nonASCIIStrOpen  bool
	wordNonASCII     bool
	identFlags       uint8
	slashBlockMode   uint8
	minWordLen       int
	maxWordLen       int
	wordFirst        [2]uint64
	prefixOpen       [2]uint64
	wordMask         uint32
	wordShift        uint8
	wordTab          []wordEntry
	ascii            [256]uint8
	fast             [256]uint8
}

const (
	identFlagPrefixes uint8 = 1 << iota
	identFlagKeys
	identFlagAssignKeys
	identFlagCalls
	identFlagCapitalTypes
	identFlagFoldCase
	identFlagExtra = identFlagKeys | identFlagAssignKeys | identFlagCapitalTypes
)

type wordEntry struct {
	word string
	kind TokenKind
}

const (
	fastSlow uint8 = iota
	fastWS
	fastIdentKW
	fastIdent
	fastPunct
	fastOp
	fastDigit
	fastDot
	fastQuoteBS
	fastRawStr
	fastSlashCmt
	fastHashCmt
)

var identByteTab = func() (t [256]bool) {
	t['_'] = true
	for c := byte('a'); c <= 'z'; c++ {
		t[c] = true
	}
	for c := byte('A'); c <= 'Z'; c++ {
		t[c] = true
	}
	for c := byte('0'); c <= '9'; c++ {
		t[c] = true
	}
	return
}()

const (
	lexWS uint8 = 1 << iota
	lexIdentStart
	lexIdentPart
	lexPunct
	lexOp
	lexBlockCmt
	lexLineCmt
	lexStrOpen
)

func (lx *lexer) compile() {
	if lx.compiled {
		return
	}
	lx.compiled = true
	lx.ascii[' '] |= lexWS
	lx.ascii['\t'] |= lexWS
	lx.ascii['\r'] |= lexWS
	lx.ascii['\f'] |= lexWS
	lx.ascii['_'] |= lexIdentStart | lexIdentPart
	for c := byte('a'); c <= 'z'; c++ {
		lx.ascii[c] |= lexIdentStart | lexIdentPart
	}
	for c := byte('A'); c <= 'Z'; c++ {
		lx.ascii[c] |= lexIdentStart | lexIdentPart
	}
	for c := byte('0'); c <= '9'; c++ {
		lx.ascii[c] |= lexIdentPart
	}
	for i := 0; i < len(lx.identChars); i++ {
		c := lx.identChars[i]
		if c < utf8.RuneSelf {
			lx.ascii[c] |= lexIdentPart
			if c != '-' && c != '.' {
				lx.ascii[c] |= lexIdentStart
			}
		}
	}
	for _, c := range []byte("()[]{},;") {
		lx.ascii[c] |= lexPunct
	}
	for i := 0; i < len(lx.operators); i++ {
		if c := lx.operators[i]; c < utf8.RuneSelf {
			lx.ascii[c] |= lexOp
		}
	}
	for _, b := range lx.blockComments {
		if len(b[0]) == 0 {
			continue
		}
		if c := b[0][0]; c < utf8.RuneSelf {
			lx.ascii[c] |= lexBlockCmt
		} else {
			lx.nonASCIIBlockCmt = true
		}
	}
	for _, p := range lx.lineComments {
		if len(p) == 0 {
			continue
		}
		if c := p[0]; c < utf8.RuneSelf {
			lx.ascii[c] |= lexLineCmt
		} else {
			lx.nonASCIILineCmt = true
		}
	}
	for _, s := range lx.strings {
		if s.prefix != "" {
			lx.hasPrefixes = true
			if len(s.open) > 0 && s.open[0] < utf8.RuneSelf {
				c := s.open[0]
				lx.prefixOpen[c>>6] |= 1 << (c & 63)
			}
			continue
		}
		if len(s.open) == 0 {
			continue
		}
		if c := s.open[0]; c < utf8.RuneSelf {
			lx.ascii[c] |= lexStrOpen
		} else {
			lx.nonASCIIStrOpen = true
		}
	}
	var idFlags uint8
	if lx.hasPrefixes {
		idFlags |= identFlagPrefixes
	}
	if lx.keys {
		idFlags |= identFlagKeys
	}
	if lx.assignKeys {
		idFlags |= identFlagAssignKeys
	}
	if lx.calls {
		idFlags |= identFlagCalls
	}
	if lx.capitalTypes {
		idFlags |= identFlagCapitalTypes
	}
	if lx.foldCase {
		idFlags |= identFlagFoldCase
	}
	lx.identFlags = idFlags
	// Build deterministic open-addressed keyword table for fast O(1) lookups
	// before computing fast[] so fastIdentKW vs fastIdent knows wordFirst.
	if len(lx.words) > 0 {
		size := 16
		bits := uint8(4)
		for size < len(lx.words)*3 {
			size *= 2
			bits++
		}
		lx.wordTab = make([]wordEntry, size)
		lx.wordMask = uint32(size - 1)
		lx.wordShift = 32 - bits
		lx.minWordLen = 1 << 30
		for _, w := range slices.Sorted(maps.Keys(lx.words)) {
			if w == "" {
				continue
			}
			if lx.foldCase && w != strings.ToLower(w) {
				continue
			}
			k := lx.words[w]
			if len(w) < lx.minWordLen {
				lx.minWordLen = len(w)
			}
			if len(w) > lx.maxWordLen {
				lx.maxWordLen = len(w)
			}
			c0 := w[0]
			if c0 < utf8.RuneSelf {
				lx.wordFirst[c0>>6] |= 1 << (c0 & 63)
				if lx.foldCase && c0 >= 'a' && c0 <= 'z' {
					u := c0 - ('a' - 'A')
					lx.wordFirst[u>>6] |= 1 << (u & 63)
				}
			} else {
				lx.wordNonASCII = true
			}
			h := wordHash(w)
			for idx := (h >> lx.wordShift) & lx.wordMask; ; idx = (idx + 1) & lx.wordMask {
				if lx.wordTab[idx].word == "" {
					lx.wordTab[idx] = wordEntry{word: w, kind: k}
					break
				}
			}
		}
	}
	// Check whether '/' can use the fast // and /* comment dispatch.
	slashOK := false
	if lx.ascii['/']&(lexWS|lexStrOpen|lexIdentStart) == 0 && lx.decorator != '/' && lx.ascii['/']&lexLineCmt != 0 {
		slashLineOK := true
		for _, p := range lx.lineComments {
			if len(p) > 0 && p[0] == '/' && p != "//" {
				slashLineOK = false
				break
			}
		}
		slashBlockOK := true
		var slashBlk uint8
		if slashLineOK && lx.ascii['/']&lexBlockCmt != 0 {
			if lx.nestComments {
				slashBlockOK = false
			} else {
				count := 0
				for k, b := range lx.blockComments {
					if len(b[0]) > 0 && b[0][0] == '/' {
						count++
						if count == 1 && b[0] == "/*" && b[1] == "*/" {
							slashBlk = uint8(lexModeComment + k)
						} else {
							slashBlockOK = false
						}
					}
				}
			}
		}
		if slashLineOK && slashBlockOK {
			slashOK = true
			lx.slashBlockMode = slashBlk
		}
	}
	// Precompute single-byte dispatch class matching the exact precedence
	// of code() when mode == 0 and stack == 0.
	for c := range utf8.RuneSelf {
		b := byte(c)
		m := lx.ascii[b]
		if m&lexWS != 0 {
			lx.fast[b] = fastWS
			continue
		}
		if b == '/' && slashOK {
			lx.fast[b] = fastSlashCmt
			continue
		}
		if m&lexBlockCmt == 0 && m&lexLineCmt != 0 {
			for _, p := range lx.lineComments {
				if len(p) == 1 && p[0] == b {
					lx.fast[b] = fastHashCmt
					break
				}
			}
			continue
		}
		if m&(lexBlockCmt|lexLineCmt) != 0 {
			continue
		}
		if lx.lifetimes && b == '\'' {
			continue
		}
		if m&lexStrOpen != 0 {
			for _, s := range lx.strings {
				if s.prefix == "" && len(s.open) > 0 && s.open[0] == b {
					if len(s.open) == 1 && s.close == s.open && s.interpOpen == "" && !s.dollar && s.kind == TokenString {
						if s.escape == '\\' && !s.multiline && b != '\\' {
							lx.fast[b] = fastQuoteBS
						} else if s.escape == 0 {
							lx.fast[b] = fastRawStr
						}
					}
					break
				}
			}
			continue
		}
		if lx.directives && b == '#' || lx.decorator != 0 && b == lx.decorator || lx.variables && b == '$' {
			continue
		}
		if b >= '0' && b <= '9' {
			lx.fast[b] = fastDigit
			continue
		}
		if b == '.' {
			lx.fast[b] = fastDot
			continue
		}
		if m&lexIdentStart != 0 {
			if lx.wordFirst[b>>6]&(1<<(b&63)) != 0 {
				lx.fast[b] = fastIdentKW
			} else {
				lx.fast[b] = fastIdent
			}
			continue
		}
		if lx.regexps && b == '/' {
			continue
		}
		if m&lexPunct != 0 {
			lx.fast[b] = fastPunct
			continue
		}
		if m&lexOp != 0 {
			lx.fast[b] = fastOp
		}
	}
}

func wordHash(w string) uint32 {
	n := len(w)
	return (uint32(w[0]) | uint32(w[n>>1])<<8 | uint32(w[n-1])<<16 | uint32(n)<<24) * 2654435761
}

func (lx *lexer) lookupWord(word string) (TokenKind, bool) {
	n := len(word)
	if n < lx.minWordLen || n > lx.maxWordLen {
		return 0, false
	}
	c0 := word[0]
	if c0 < utf8.RuneSelf {
		if lx.wordFirst[c0>>6]&(1<<(c0&63)) == 0 {
			return 0, false
		}
	} else if !lx.wordNonASCII {
		return 0, false
	}
	if lx.foldCase {
		return lx.lookupWordFold(word)
	}
	mask := lx.wordMask
	tab := lx.wordTab
	for idx := (wordHash(word) >> lx.wordShift) & mask; ; idx = (idx + 1) & mask {
		e := &tab[idx]
		if e.word == "" {
			return 0, false
		}
		if e.word == word {
			return e.kind, true
		}
	}
}

func (lx *lexer) lookupWordFold(word string) (TokenKind, bool) {
	n := len(word)
	for i := range n {
		if word[i] >= utf8.RuneSelf {
			k, ok := lx.words[strings.ToLower(word)]
			return k, ok
		}
	}
	b0, bm, bl := word[0], word[n>>1], word[n-1]
	if b0 >= 'A' && b0 <= 'Z' {
		b0 += 'a' - 'A'
	}
	if bm >= 'A' && bm <= 'Z' {
		bm += 'a' - 'A'
	}
	if bl >= 'A' && bl <= 'Z' {
		bl += 'a' - 'A'
	}
	h := (uint32(b0) | uint32(bm)<<8 | uint32(bl)<<16 | uint32(n)<<24) * 2654435761
	mask := lx.wordMask
	tab := lx.wordTab
	for idx := (h >> lx.wordShift) & mask; ; idx = (idx + 1) & mask {
		e := &tab[idx]
		if e.word == "" {
			return 0, false
		}
		if asciiEqualFold(word, e.word) {
			return e.kind, true
		}
	}
}

// lexString is a kind of string literal.
type lexString struct {
	open, close string
	// escape starts escape sequences, 0 for raw strings.
	escape byte
	// doubleClose treats close written twice in a row as literal text,
	// as "" in C# verbatim strings.
	doubleClose bool
	// multiline strings go on past the end of a line.
	multiline bool
	// interpOpen and interpClose enclose code inside the string, as ${
	// and } in JavaScript.
	interpOpen, interpClose string
	// prefix is an identifier that must come right before open, as f in
	// Python's f"…".
	prefix string
	// dollar marks $name variables inside the string, as shells do.
	dollar bool
	kind   TokenKind
}

const (
	lexModeComment = 1
	lexModeString  = 32
)

type lexOut struct {
	toks []Token
	base int
}

func (o *lexOut) add(end int, k TokenKind) {
	if end == 0 && len(o.toks) == 0 {
		return
	}
	end += o.base
	if n := len(o.toks); n > 0 {
		last := &o.toks[n-1]
		if last.End >= end {
			return
		}
		if last.Kind == k {
			last.End = end
			return
		}
	} else if end == 0 {
		return
	}
	o.toks = append(o.toks, Token{End: end, Kind: k})
}

// lexState is what a line of code being lexed knows.
type lexState struct {
	line    string
	out     lexOut
	mode    int
	depth   int
	stack   uint64
	prevDot bool // the last token was a dot
	regexOK bool // an expression may start
}

const noTokenKind = TokenKind(255)

// stepSlow runs one token through inString, inComment, or code without
// taking the address of any local in tokenizeAt's hot loop.
func (lx *lexer) stepSlow(line string, base, i int, toks []Token, mode, depth int, stack uint64, prevDot, regexOK bool) (int, []Token, int, int, uint64, bool, bool) {
	st := lexState{line: line, out: lexOut{toks: toks, base: base}, mode: mode, depth: depth, stack: stack, prevDot: prevDot, regexOK: regexOK}
	switch {
	case mode >= lexModeString:
		i = lx.inString(&st, i)
	case mode >= lexModeComment:
		i = lx.inComment(&st, i)
	default:
		i = lx.code(&st, i)
	}
	return i, st.out.toks, st.mode, st.depth, st.stack, st.prevDot, st.regexOK
}

func (lx *lexer) Tokenize(line string, state uint64, tokens []Token) ([]Token, uint64) {
	return lx.tokenizeAt(line, 0, state, tokens)
}

// tokenizeFast is a leaf fast path for mode == 0 && stack == 0. Because it
// contains no function calls, the Go compiler keeps its hot state in registers
// without per-token stack spills. When braceDepth >= 0 (Svelte expressions),
// it tracks top-level '{'/' }' depth and returns closed >= 0 at the closing
// '}'; when braceDepth < 0, braces are ordinary punctuation. Any complex token
// returns early so the caller can handle it via stepSlow or grow toks.
func (lx *lexer) tokenizeFast(line string, base, i int, buf []Token, t int, lastKind TokenKind, prevDot, regexOK bool, braceDepth int) (int, int, TokenKind, bool, bool, int, int) {
	n := len(line)
	capT := len(buf)
	_ = lx.fast[0]
fastLoop:
	for i < n && t < capT {
		c := line[i]
		var j int
		var kind TokenKind
		fc := lx.fast[c]
		switch fc {
		case fastWS:
			j = i + 1
			for j < n && lx.ascii[line[j]]&lexWS != 0 {
				j++
			}
			kind = TokenText
		case fastIdentKW, fastIdent:
			j = i + 1
			for j < n && lx.ascii[line[j]]&lexIdentPart != 0 {
				j++
			}
			if j < n && line[j] >= utf8.RuneSelf {
				break fastLoop
			}
			idFlags := lx.identFlags
			if idFlags&identFlagPrefixes != 0 && j < n {
				if d := line[j]; d >= utf8.RuneSelf || lx.prefixOpen[d>>6]&(1<<(d&63)) != 0 {
					break fastLoop
				}
			}
			kind = TokenVariable
			if fc == fastIdentKW && !prevDot {
				if wl := j - i; wl >= lx.minWordLen && wl <= lx.maxWordLen {
					wTab := lx.wordTab
					wMask := lx.wordMask
					if idFlags&identFlagFoldCase == 0 {
						h := (uint32(c) | uint32(line[i+wl>>1])<<8 | uint32(line[j-1])<<16 | uint32(wl)<<24) * 2654435761
						for idx := (h >> lx.wordShift) & wMask; ; idx = (idx + 1) & wMask {
							ew := wTab[idx].word
							if ew == "" {
								break
							}
							if len(ew) == wl && ew[0] == c && ew[wl-1] == line[j-1] {
								match := true
								for p := 1; p < wl-1; p++ {
									if ew[p] != line[i+p] {
										match = false
										break
									}
								}
								if match {
									kind = wTab[idx].kind
									prevDot = false
									regexOK = kind == TokenKeyword
									goto emit
								}
							}
						}
					} else {
						b0, bm, bl := c, line[i+wl>>1], line[j-1]
						if b0 >= 'A' && b0 <= 'Z' {
							b0 += 'a' - 'A'
						}
						if bm >= 'A' && bm <= 'Z' {
							bm += 'a' - 'A'
						}
						if bl >= 'A' && bl <= 'Z' {
							bl += 'a' - 'A'
						}
						h := (uint32(b0) | uint32(bm)<<8 | uint32(bl)<<16 | uint32(wl)<<24) * 2654435761
						for idx := (h >> lx.wordShift) & wMask; ; idx = (idx + 1) & wMask {
							ew := wTab[idx].word
							if ew == "" {
								break
							}
							if len(ew) == wl {
								match := true
								for p := range wl {
									ch := line[i+p]
									if ch != ew[p] {
										if ch >= 'A' && ch <= 'Z' && ch+('a'-'A') == ew[p] {
											continue
										}
										match = false
										break
									}
								}
								if match {
									kind = wTab[idx].kind
									prevDot = false
									regexOK = kind == TokenKeyword
									goto emit
								}
							}
						}
					}
				}
			}
			if idFlags&identFlagExtra == 0 {
				if idFlags&identFlagCalls != 0 && j < n {
					d := line[j]
					if d == '(' {
						kind = TokenFunction
					} else if d == ' ' || d == '\t' || d == '!' {
						k := j
						for k < n && (line[k] == ' ' || line[k] == '\t') {
							k++
						}
						if k < n && (line[k] == '(' || line[k] == '!' && k+1 < n && line[k+1] == '(') {
							kind = TokenFunction
						} else if prevDot {
							kind = TokenProperty
						}
					} else if prevDot {
						kind = TokenProperty
					}
				} else if prevDot {
					kind = TokenProperty
				}
			} else {
				k := j
				for k < n && (line[k] == ' ' || line[k] == '\t') {
					k++
				}
				next := byte(0)
				if k < n {
					next = line[k]
				}
				if idFlags&identFlagAssignKeys != 0 && (next == '.' || next == '=') {
					break fastLoop
				}
				switch {
				case idFlags&identFlagKeys != 0 && next == ':' && (k+1 >= n || line[k+1] != ':'):
					kind = TokenProperty
				case idFlags&identFlagCalls != 0 && (next == '(' || next == '!' && k+1 < n && line[k+1] == '('):
					kind = TokenFunction
				case prevDot:
					kind = TokenProperty
				case idFlags&identFlagCapitalTypes != 0 && c >= 'A' && c <= 'Z':
					kind = TokenType
				}
			}
			prevDot = false
			regexOK = false
		case fastPunct:
			if braceDepth >= 0 {
				if TokenPunctuation == lastKind {
					buf[t-1].End = base + i + 1
				} else {
					buf[t] = Token{End: base + i + 1, Kind: TokenPunctuation}
					t++
					lastKind = TokenPunctuation
				}
				if c == '{' {
					braceDepth = min(braceDepth+1, 0x3f)
				} else if c == '}' {
					if braceDepth == 0 {
						return i, t, lastKind, false, false, 0, i
					}
					braceDepth--
				}
				prevDot = false
				regexOK = c != ')' && c != ']' && c != '}'
				i++
				continue
			}
			j = i + 1
			kind = TokenPunctuation
			prevDot = false
			regexOK = c != ')' && c != ']' && c != '}'
		case fastOp:
			j = i + 1
			for j < n && lx.ascii[line[j]]&lexOp != 0 {
				if lx.ascii[line[j]]&(lexBlockCmt|lexLineCmt) != 0 {
					break fastLoop
				}
				j++
			}
			kind = TokenOperator
			prevDot, regexOK = false, true
		case fastDot:
			if i+1 < n && line[i+1] >= '0' && line[i+1] <= '9' && !prevDot {
				j = i + 1
				for j < n {
					d := line[j]
					if identByteTab[d] {
						j++
						continue
					}
					if d == '.' && j+1 < n && line[j+1] >= '0' && line[j+1] <= '9' {
						j++
						continue
					}
					if (d == '+' || d == '-') && (line[j-1] == 'e' || line[j-1] == 'E') {
						j++
						continue
					}
					break
				}
				kind = TokenNumber
				prevDot, regexOK = false, false
			} else {
				j = i + 1
				kind = TokenPunctuation
				prevDot, regexOK = true, false
			}
		case fastDigit:
			hex := c == '0' && i+1 < n && (line[i+1] == 'x' || line[i+1] == 'X')
			j = i + 1
			for j < n {
				d := line[j]
				if identByteTab[d] {
					j++
					continue
				}
				if d == '.' && j+1 < n && line[j+1] >= '0' && line[j+1] <= '9' {
					j++
					continue
				}
				if d == '+' || d == '-' {
					e := line[j-1]
					if !hex && (e == 'e' || e == 'E') || hex && (e == 'p' || e == 'P') {
						j++
						continue
					}
				}
				break
			}
			kind = TokenNumber
			prevDot, regexOK = false, false
		case fastQuoteBS:
			j = i + 1
			for j < n && line[j] != c && line[j] != '\\' {
				j++
			}
			if j < n {
				if line[j] == '\\' {
					break fastLoop
				}
				j++
			}
			kind = TokenString
			prevDot, regexOK = false, false
		case fastRawStr:
			j = i + 1
			for j < n && line[j] != c {
				j++
			}
			if j >= n {
				// Unclosed raw string may be multiline; let stepSlow enter string mode.
				break fastLoop
			}
			j++
			kind = TokenString
			prevDot, regexOK = false, false
		case fastSlashCmt:
			if i+1 < n {
				d := line[i+1]
				if d == '/' {
					j, kind = n, TokenComment
					goto emit
				}
				if d == '*' && lx.slashBlockMode != 0 {
					break fastLoop
				}
			}
			if lx.regexps && regexOK || lx.ascii['/']&lexOp == 0 {
				break fastLoop
			}
			j = i + 1
			for j < n && lx.ascii[line[j]]&lexOp != 0 {
				if lx.ascii[line[j]]&(lexBlockCmt|lexLineCmt) != 0 {
					break fastLoop
				}
				j++
			}
			kind = TokenOperator
			prevDot, regexOK = false, true
		case fastHashCmt:
			j, kind = n, TokenComment
		default:
			break fastLoop
		}
	emit:
		if kind == lastKind {
			buf[t-1].End = base + j
		} else {
			buf[t] = Token{End: base + j, Kind: kind}
			t++
			lastKind = kind
		}
		i = j
	}
	return i, t, lastKind, prevDot, regexOK, braceDepth, -1
}

func (lx *lexer) tokenizeAt(line string, base int, state uint64, tokens []Token) ([]Token, uint64) {
	n := len(line)
	mode := int(state & 0xff)
	depth := int(state >> 8 & 0xff)
	stack := state >> 16 & 0xffffff
	if n == 0 {
		if mode >= lexModeString && !lx.strings[mode-lexModeString].multiline {
			mode = 0
			stack = 0
		}
		return tokens, uint64(mode) | uint64(depth&0xff)<<8 | stack<<16
	}
	toks := tokens
	lastKind := noTokenKind
	if m := len(toks); m > 0 {
		lastKind = toks[m-1].Kind
	}
	prevDot := false
	regexOK := true
	i := 0
	for i < n {
		if uint64(mode)|stack == 0 {
			if len(toks) == cap(toks) {
				toks = slices.Grow(toks, min(max((n-i)/4, 8), 64))
			}
			var t int
			i, t, lastKind, prevDot, regexOK, _, _ = lx.tokenizeFast(line, base, i, toks[:cap(toks)], len(toks), lastKind, prevDot, regexOK, -1)
			toks = toks[:t]
			if i >= n {
				break
			}
			if len(toks) == cap(toks) {
				continue
			}
		}
		i, toks, mode, depth, stack, prevDot, regexOK = lx.stepSlow(line, base, i, toks, mode, depth, stack, prevDot, regexOK)
		if m := len(toks); m > 0 {
			lastKind = toks[m-1].Kind
		}
	}
	if mode >= lexModeString && !lx.strings[mode-lexModeString].multiline {
		mode = 0
		stack = 0
	}
	return toks, uint64(mode) | uint64(depth&0xff)<<8 | stack<<16
}

// tokenizeUntilBrace lexes line from base directly into tokens until a
// top-level '}' punctuation token closes the expression at depth 0, or the
// line ends. It returns the updated token slice, end >= 0 (offset in line of
// the closing '}') if closed else -1, next state, and next brace depth.
func (lx *lexer) tokenizeUntilBrace(line string, base int, state uint64, tokens []Token, depth int) (toks []Token, end int, next uint64, nextDepth int) {
	n := len(line)
	toks = tokens
	lastKind := noTokenKind
	if m := len(toks); m > 0 {
		lastKind = toks[m-1].Kind
	}
	mode := int(state & 0xff)
	cmtDepth := int(state >> 8 & 0xff)
	stack := state >> 16 & 0xffffff
	prevDot := false
	regexOK := true
	i := 0
	for i < n {
		if uint64(mode)|stack == 0 {
			if len(toks) == cap(toks) {
				toks = slices.Grow(toks, min(max((n-i)/4, 8), 64))
			}
			var t, closed int
			i, t, lastKind, prevDot, regexOK, depth, closed = lx.tokenizeFast(line, base, i, toks[:cap(toks)], len(toks), lastKind, prevDot, regexOK, depth)
			toks = toks[:t]
			if closed >= 0 {
				return toks, closed, 0, 0
			}
			if i >= n {
				break
			}
			if len(toks) == cap(toks) {
				continue
			}
		}
		wasCode := mode == 0
		prevEnd := base
		if m := len(toks); m > 0 {
			prevEnd = toks[m-1].End
		}
		var nextI int
		nextI, toks, mode, cmtDepth, stack, prevDot, regexOK = lx.stepSlow(line, base, i, toks, mode, cmtDepth, stack, prevDot, regexOK)
		if m := len(toks); m > 0 {
			lastKind = toks[m-1].Kind
			if wasCode && lastKind == TokenPunctuation && toks[m-1].End > prevEnd {
				for k := i; k < nextI; k++ {
					switch line[k] {
					case '{':
						depth = min(depth+1, 0x3f)
					case '}':
						if depth == 0 {
							if k+1 < nextI {
								toks[m-1].End = base + k + 1
							}
							return toks, k, 0, 0
						}
						depth--
					}
				}
			}
		}
		i = nextI
	}
	if mode >= lexModeString && !lx.strings[mode-lexModeString].multiline {
		mode = 0
		stack = 0
	}
	return toks, -1, uint64(mode) | uint64(cmtDepth&0xff)<<8 | stack<<16, depth
}

func (lx *lexer) inComment(st *lexState, i int) int {
	c := lx.blockComments[st.mode-lexModeComment]
	line := st.line
	if !lx.nestComments && st.depth == 0 {
		if end := strings.Index(line[i:], c[1]); end >= 0 {
			j := i + end + len(c[1])
			st.mode = 0
			st.out.add(j, TokenComment)
			return j
		}
		st.out.add(len(line), TokenComment)
		return len(line)
	}
	open0, close0 := c[0][0], c[1][0]
	j := i
	for j < len(line) {
		b := line[j]
		if lx.nestComments && b == open0 && strings.HasPrefix(line[j:], c[0]) {
			st.depth++
			j += len(c[0])
			continue
		}
		if b == close0 && strings.HasPrefix(line[j:], c[1]) {
			j += len(c[1])
			if st.depth > 0 {
				st.depth--
				continue
			}
			st.mode = 0
			break
		}
		j++
	}
	st.out.add(j, TokenComment)
	return j
}

// inString lexes a string's contents from i until its end, the end of
// the line, or an interpolation, which it enters.
func (lx *lexer) inString(st *lexState, i int) int {
	k := st.mode - lexModeString
	s := &lx.strings[k]
	line := st.line
	n := len(line)
	esc := s.escape
	closeStr := s.close
	if esc == 0 && !s.doubleClose && s.interpOpen == "" && !s.dollar && closeStr != "" {
		if end := strings.Index(line[i:], closeStr); end >= 0 {
			j := i + end + len(closeStr)
			st.out.add(j, s.kind)
			st.mode = 0
			st.regexOK = false
			return j
		}
		st.out.add(n, s.kind)
		return n
	}
	if esc != 0 && !s.doubleClose && len(closeStr) == 1 && s.interpOpen == "" && !s.dollar {
		close0 := closeStr[0]
		for j := i; j < n; {
			c := line[j]
			if c == esc {
				st.out.add(j, s.kind)
				e := min(n, j+2)
				if j+1 < n && line[j+1] >= utf8.RuneSelf {
					_, size := utf8.DecodeRuneInString(line[j+1:])
					e = j + 1 + size
				}
				st.out.add(e, TokenEscape)
				j = e
				continue
			}
			if c == close0 {
				st.out.add(j+1, s.kind)
				st.mode = 0
				st.regexOK = false
				return j + 1
			}
			j++
		}
		st.out.add(n, s.kind)
		return n
	}
	hasClose := closeStr != ""
	var close0 byte
	if hasClose {
		close0 = closeStr[0]
	}
	hasInterp := s.interpOpen != ""
	var interp0 byte
	if hasInterp {
		interp0 = s.interpOpen[0]
	}
	for j := i; j < n; {
		c := line[j]
		if esc != 0 && c == esc {
			st.out.add(j, s.kind)
			e := min(n, j+2)
			if j+1 < n && line[j+1] >= utf8.RuneSelf {
				_, size := utf8.DecodeRuneInString(line[j+1:])
				e = j + 1 + size
			}
			st.out.add(e, TokenEscape)
			j = e
			continue
		}
		if !hasClose || (c == close0 && (len(closeStr) == 1 || strings.HasPrefix(line[j:], closeStr))) {
			if s.doubleClose && hasClose && strings.HasPrefix(line[j+len(closeStr):], closeStr) {
				j += 2 * len(closeStr)
				continue
			}
			st.out.add(j+len(closeStr), s.kind)
			st.mode = 0
			st.regexOK = false
			return j + len(closeStr)
		}
		if hasInterp && c == interp0 && strings.HasPrefix(line[j:], s.interpOpen) {
			st.out.add(j, s.kind)
			e := j + len(s.interpOpen)
			st.out.add(e, TokenEscape)
			// A stack entry holds the string's index plus one in five
			// bits: a string past that lexes its interpolations as text.
			if st.stack>>16 == 0 && k+1 < 1<<5 {
				st.stack = st.stack<<8 | uint64(k+1)<<3
				st.mode = 0
				st.regexOK = true
				return e
			}
			j = e
			continue
		}
		if s.dollar && c == '$' && j+1 < n && (isIdentByte(line[j+1]) || line[j+1] == '{') {
			st.out.add(j, s.kind)
			e := dollarEnd(line, j)
			st.out.add(e, TokenVariable)
			j = e
			continue
		}
		j++
	}
	st.out.add(n, s.kind)
	return n
}

// dollarEnd returns where a $name, ${name} or $1 at i ends.
func dollarEnd(line string, i int) int {
	n := len(line)
	j := i + 1
	if j < n && line[j] == '{' {
		for j < n && line[j] != '}' {
			j++
		}
		return min(n, j+1)
	}
	if j < n && strings.IndexByte("@*#?$!-0123456789", line[j]) >= 0 {
		return j + 1
	}
	for j < n && isIdentByte(line[j]) {
		j++
	}
	return j
}

// code lexes one token of code from i, and returns where it ends.
func (lx *lexer) code(st *lexState, i int) int {
	line := st.line
	n := len(line)
	c := line[i]
	out := &st.out
	var mask uint8
	if c < utf8.RuneSelf {
		mask = lx.ascii[c]
		if mask&lexWS != 0 {
			j := i + 1
			for j < n && line[j] < utf8.RuneSelf && lx.ascii[line[j]]&lexWS != 0 {
				j++
			}
			out.add(j, TokenText)
			return j
		}
	}
	// An interpolation's braces, and its end going back into its string.
	if st.stack != 0 {
		top := st.stack & 0xff
		s := &lx.strings[top>>3-1]
		braces := int(top & 7)
		switch {
		case c == '{' && s.interpClose == "}":
			if braces < 7 {
				st.stack++
			}
			out.add(i+1, TokenPunctuation)
			return i + 1
		case (braces == 0 || s.interpClose != "}") && strings.HasPrefix(line[i:], s.interpClose):
			st.stack >>= 8
			st.mode = lexModeString + int(top>>3) - 1
			out.add(i+len(s.interpClose), TokenEscape)
			return i + len(s.interpClose)
		case c == '}' && braces > 0:
			st.stack--
			out.add(i+1, TokenPunctuation)
			return i + 1
		}
	}
	// Block comments first: Lua's --[[ starts with its line comment's --.
	if mask&lexBlockCmt != 0 || (c >= utf8.RuneSelf && lx.nonASCIIBlockCmt) {
		for k, b := range lx.blockComments {
			if strings.HasPrefix(line[i:], b[0]) {
				st.mode, st.depth = lexModeComment+k, 0
				out.add(i+len(b[0]), TokenComment)
				return i + len(b[0])
			}
		}
	}
	if mask&lexLineCmt != 0 || (c >= utf8.RuneSelf && lx.nonASCIILineCmt) {
		for _, p := range lx.lineComments {
			if strings.HasPrefix(line[i:], p) {
				out.add(n, TokenComment)
				return n
			}
		}
	}
	if lx.lifetimes && c == '\'' {
		if j, ok := lx.lifetimeOrChar(st, i); ok {
			return j
		}
	}
	if mask&lexStrOpen != 0 || (c >= utf8.RuneSelf && lx.nonASCIIStrOpen) {
		if j, ok := lx.stringStart(st, i, ""); ok {
			return j
		}
	}
	if lx.directives && c == '#' && strings.TrimLeft(line[:i], " \t") == "" {
		j := i + 1
		for j < n && (line[j] == ' ' || line[j] == '\t') {
			j++
		}
		for j < n && isIdentByte(line[j]) {
			j++
		}
		out.add(j, TokenMeta)
		return j
	}
	if c == lx.decorator && lx.decorator != 0 && i+1 < n && identStart(line[i+1:], lx.identChars) {
		j := i + 1
		for j < n && (identPart(line[j:], lx.identChars) || line[j] == '.') {
			_, k := utf8.DecodeRuneInString(line[j:])
			j += k
		}
		out.add(j, TokenMeta)
		return j
	}
	if lx.variables && c == '$' && i+1 < n {
		if j := dollarEnd(line, i); j > i+1 {
			out.add(j, TokenVariable)
			st.prevDot, st.regexOK = false, false
			return j
		}
	}
	// Numbers.
	if c >= '0' && c <= '9' || c == '.' && i+1 < n && line[i+1] >= '0' && line[i+1] <= '9' && !st.prevDot {
		hex := c == '0' && i+1 < n && (line[i+1] == 'x' || line[i+1] == 'X')
		j := i + 1
		for j < n {
			d := line[j]
			switch {
			case d >= '0' && d <= '9', d >= 'a' && d <= 'z', d >= 'A' && d <= 'Z', d == '_':
				j++
				continue
			case d == '.' && j+1 < n && line[j+1] >= '0' && line[j+1] <= '9':
				j++
				continue
			case d == '+' || d == '-':
				e := line[j-1]
				if !hex && (e == 'e' || e == 'E') || hex && (e == 'p' || e == 'P') {
					j++
					continue
				}
			}
			break
		}
		out.add(j, TokenNumber)
		st.prevDot, st.regexOK = false, false
		return j
	}
	isIdent := mask&lexIdentStart != 0
	if !isIdent && c >= utf8.RuneSelf {
		r, _ := utf8.DecodeRuneInString(line[i:])
		isIdent = unicode.IsLetter(r)
	}
	if isIdent {
		j := lx.scanIdent(line, i)
		word := line[i:j]
		// A string's prefix, as Python's f"…" or Rust's b"…".
		if j < n && lx.hasPrefixes {
			if k, ok := lx.stringStart(st, j, word); ok {
				return k
			}
		}
		kind := TokenVariable
		if !st.prevDot {
			if k, ok := lx.lookupWord(word); ok {
				kind = k
				goto codeEmitIdent
			}
		}
		{
			k := j
			for k < n && (line[k] == ' ' || line[k] == '\t') {
				k++
			}
			next := byte(0)
			if k < n {
				next = line[k]
			}
			switch {
			case lx.keys && next == ':' && (k+1 >= n || line[k+1] != ':'):
				kind = TokenProperty
			case lx.assignKeys && assignAhead(line, k, lx.identChars):
				kind = TokenProperty
			case lx.calls && (next == '(' || next == '!' && k+1 < n && line[k+1] == '('):
				kind = TokenFunction
			case st.prevDot:
				kind = TokenProperty
			case lx.capitalTypes && (c < utf8.RuneSelf && c >= 'A' && c <= 'Z' || c >= utf8.RuneSelf && unicode.IsUpper(firstRune(word))):
				kind = TokenType
			}
		}
	codeEmitIdent:
		out.add(j, kind)
		st.prevDot = false
		// Receiver keywords end an operand or precede ., [, (; / after them divides, never starts a regexp.
		st.regexOK = kind == TokenKeyword && key != "this" && key != "super"
		return j
	}
	if lx.regexps && c == '/' && st.regexOK && i+1 < n && line[i+1] != '/' && line[i+1] != '*' {
		j := i + 1
		class := false
		for j < n {
			d := line[j]
			if d == '\\' {
				j += 2
				continue
			}
			if d == '[' {
				class = true
			} else if d == ']' {
				class = false
			} else if d == '/' && !class {
				break
			}
			j++
		}
		if j < n {
			j++
			for j < n && line[j] >= 'a' && line[j] <= 'z' {
				j++
			}
			out.add(j, TokenRegexp)
			st.regexOK = false
			return j
		}
	}
	if mask&lexPunct != 0 {
		out.add(i+1, TokenPunctuation)
		st.prevDot = false
		st.regexOK = c != ')' && c != ']' && c != '}'
		return i + 1
	}
	if c == '.' {
		out.add(i+1, TokenPunctuation)
		st.prevDot, st.regexOK = true, false
		return i + 1
	}
	if mask&lexOp != 0 {
		j := i + 1
		for j < n && line[j] < utf8.RuneSelf && lx.ascii[line[j]]&lexOp != 0 {
			if lx.ascii[line[j]]&(lexBlockCmt|lexLineCmt) != 0 && lx.startsComment(line[j:]) {
				break
			}
			j++
		}
		out.add(j, TokenOperator)
		st.prevDot, st.regexOK = false, true
		return j
	}
	k := 1
	if c >= utf8.RuneSelf {
		_, k = utf8.DecodeRuneInString(line[i:])
	}
	out.add(i+k, TokenText)
	st.prevDot = false
	return i + k
}

// assignAhead reports whether an assignment starts at i, after any rest
// of a path, as .b."c".${d}: an = that is no ==.
func assignAhead(line string, i int, identChars string) bool {
	n := len(line)
	for i < n && line[i] == '.' {
		i++
		switch {
		case i < n && line[i] == '"':
			for i++; i < n && line[i] != '"'; i++ {
				if line[i] == '\\' {
					i++
				}
			}
			i++
		case strings.HasPrefix(line[i:], "${"):
			for i < n && line[i] != '}' {
				i++
			}
			i++
		default:
			for i < n && identPart(line[i:], identChars) {
				_, k := utf8.DecodeRuneInString(line[i:])
				i += k
			}
		}
	}
	for i < n && (line[i] == ' ' || line[i] == '\t') {
		i++
	}
	return i < n && line[i] == '=' && (i+1 == n || line[i+1] != '=')
}

func (lx *lexer) startsComment(s string) bool {
	for _, p := range lx.lineComments {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	for _, b := range lx.blockComments {
		if strings.HasPrefix(s, b[0]) {
			return true
		}
	}
	return false
}

// lifetimeOrChar scans a Rust-style lifetime or loop label ('a, 'static,
// 'outer, '_, 'r#async) as TokenType while leaving single-rune and escaped
// char literals ('a', '\n', '🦀') to stringStart.
func (lx *lexer) lifetimeOrChar(st *lexState, i int) (int, bool) {
	line := st.line
	n := len(line)
	if i+1 >= n || line[i+1] == '\\' || line[i+1] == '\'' {
		return 0, false
	}
	_, size := utf8.DecodeRuneInString(line[i+1:])
	if i+1+size < n && line[i+1+size] == '\'' {
		return 0, false
	}
	start := i + 1
	// A raw lifetime, as 'r#async.
	if strings.HasPrefix(line[start:], "r#") && start+2 < n && identStart(line[start+2:], lx.identChars) {
		start += 2
	}
	if !identStart(line[start:], lx.identChars) {
		return 0, false
	}
	j := lx.scanIdent(line, start)
	st.out.add(j, TokenType)
	st.prevDot, st.regexOK = false, false
	return j, true
}

func (lx *lexer) scanIdent(line string, i int) int {
	n := len(line)
	for i < n {
		c := line[i]
		if c < utf8.RuneSelf {
			if lx.ascii[c]&lexIdentPart == 0 {
				break
			}
			i++
		} else {
			return lx.scanIdentUnicode(line, i)
		}
	}
	return i
}

func (lx *lexer) scanIdentUnicode(line string, i int) int {
	n := len(line)
	for i < n {
		c := line[i]
		if c < utf8.RuneSelf {
			if lx.ascii[c]&lexIdentPart == 0 {
				break
			}
			i++
		} else {
			r, k := utf8.DecodeRuneInString(line[i:])
			if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.Is(unicode.Mn, r) {
				break
			}
			i += k
		}
	}
	return i
}

// stringStart starts a string at i, after prefix, which it colors as the
// string.
func (lx *lexer) stringStart(st *lexState, i int, prefix string) (int, bool) {
	line := st.line
	c := line[i]
	for k := range lx.strings {
		s := &lx.strings[k]
		if s.prefix != prefix || len(s.open) == 0 || s.open[0] != c {
			continue
		}
		if len(s.open) > 1 && !strings.HasPrefix(line[i:], s.open) {
			continue
		}
		e := i + len(s.open)
		st.out.add(e, s.kind)
		st.mode = lexModeString + k
		st.prevDot = false
		return e, true
	}
	return i, false
}

func isIdentByte(c byte) bool {
	return identByteTab[c]
}

func identStart(s string, extra string) bool {
	c := s[0]
	if c < utf8.RuneSelf {
		// - and . go on identifiers, but start none.
		return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c != '-' && c != '.' && extra != "" && strings.IndexByte(extra, c) >= 0
	}
	r, _ := utf8.DecodeRuneInString(s)
	return unicode.IsLetter(r)
}

func identPart(s string, extra string) bool {
	c := s[0]
	if c < utf8.RuneSelf {
		return isIdentByte(c) || extra != "" && strings.IndexByte(extra, c) >= 0
	}
	r, _ := utf8.DecodeRuneInString(s)
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r)
}

func firstRune(s string) rune {
	r, _ := utf8.DecodeRuneInString(s)
	return r
}

// words makes a table of keywords: each string lists words of the kind
// before it.
func words(kinds ...any) map[string]TokenKind {
	m := map[string]TokenKind{}
	var k TokenKind
	for _, v := range kinds {
		switch v := v.(type) {
		case TokenKind:
			k = v
		case string:
			for w := range strings.FieldsSeq(v) {
				m[w] = k
			}
		}
	}
	return m
}
