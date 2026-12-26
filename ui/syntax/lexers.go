package syntax

import (
	"strings"
)

// Lexers for languages the general lexer does not fit: JSON's keys,
// TOML's tables, HCL's heredocs, CSS, markup with the scripts and styles
// inside it and Svelte's expressions, ERB's Ruby, Markdown with the code
// of its fenced blocks, and diffs.

// relabel gives the tokens of line covering start to end kind k,
// splitting those that reach past them.
func relabel(toks []Token, start, end int, k TokenKind) []Token {
	var out []Token
	from := 0
	for _, t := range toks {
		a, b := from, t.End
		from = t.End
		if b <= start || a >= end {
			out = appendTok(out, b, t.Kind)
			continue
		}
		if a < start {
			out = appendTok(out, start, t.Kind)
		}
		out = appendTok(out, min(b, end), k)
		if b > end {
			out = appendTok(out, b, t.Kind)
		}
	}
	return out
}

func appendTok(toks []Token, end int, k TokenKind) []Token {
	if n := len(toks); n > 0 {
		if toks[n-1].End >= end {
			return toks
		}
		if toks[n-1].Kind == k {
			toks[n-1].End = end
			return toks
		}
	}
	return append(toks, Token{End: end, Kind: k})
}

// jsonLexer makes the strings before colons keys.
type jsonLexer struct{ lexer }

// Tokenize relabels each key's tokens where they are, in one pass over
// the line: relabeling a key at a time would copy every token after it,
// and a minified file's one line, of thousands of keys, would take
// minutes.
func (j *jsonLexer) Tokenize(line string, state uint64, tokens []Token) ([]Token, uint64) {
	n0 := len(tokens)
	tokens, next := j.lexer.Tokenize(line, state, tokens)
	toks := tokens[n0:]
	out := toks[:0] // written behind where it is read
	for i := 0; i < len(toks); i++ {
		if toks[i].Kind != TokenString {
			out = appendTok(out, toks[i].End, toks[i].Kind)
			continue
		}
		// A string, with its escapes.
		k := i
		for k+1 < len(toks) && (toks[k+1].Kind == TokenString || toks[k+1].Kind == TokenEscape) {
			k++
		}
		end := toks[k].End
		p := end
		for p < len(line) && (line[p] == ' ' || line[p] == '\t') {
			p++
		}
		if p < len(line) && line[p] == ':' {
			out = appendTok(out, end, TokenProperty)
		} else {
			for ; i <= k; i++ {
				out = appendTok(out, toks[i].End, toks[i].Kind)
			}
		}
		i = k
	}
	return tokens[:n0+len(out)], next
}

// tomlLexer makes tables types and keys properties.
type tomlLexer struct{ lexer }

func (t *tomlLexer) Tokenize(line string, state uint64, tokens []Token) ([]Token, uint64) {
	n0 := len(tokens)
	tokens, next := t.lexer.Tokenize(line, state, tokens)
	if state != 0 {
		return tokens, next
	}
	toks := tokens[n0:]
	trimmed := strings.TrimLeft(line, " \t")
	start := len(line) - len(trimmed)
	switch {
	case strings.HasPrefix(trimmed, "["):
		end := strings.LastIndexByte(line, ']')
		if end > start {
			toks = relabel(toks, start, end+1, TokenType)
		}
	default:
		if eq := strings.IndexByte(line, '='); eq > start && !strings.ContainsAny(line[start:eq], "\"'#") {
			key := strings.TrimRight(line[start:eq], " \t")
			toks = relabel(toks, start, start+len(key), TokenProperty)
		}
	}
	return append(tokens[:n0], toks...), next
}

// hclLexer adds HCL's heredocs, <<EOT or <<-EOT ending a line, to the
// general lexer. While in one, its state is the mode hclHeredoc (bits
// 0-7), which the general lexer never uses, and a hash of the word that
// ends it (bits 8-39).
type hclLexer struct{ lexer }

const hclHeredoc = 0xfe

func (h *hclLexer) Tokenize(line string, state uint64, tokens []Token) ([]Token, uint64) {
	if state&0xff == hclHeredoc {
		out := lexOut{toks: tokens}
		out.add(len(line), TokenString)
		if hclHash(strings.TrimSpace(line)) == state>>8 {
			return out.toks, 0
		}
		return out.toks, state
	}
	n0 := len(tokens)
	tokens, next := h.lexer.Tokenize(line, state, tokens)
	// A block word before a dot, as in data.x.id or module.m.out, names
	// a value the way var.x and local.x do.
	for i := n0; i < len(tokens); i++ {
		if t := &tokens[i]; t.Kind == TokenKeyword && t.End < len(line) && line[t.End] == '.' {
			t.Kind = TokenVariable
		}
	}
	if next != 0 {
		return tokens, next
	}
	body := strings.TrimRight(line, " \t\r")
	j := len(body)
	for j > 0 && isIdentByte(body[j-1]) {
		j--
	}
	word := body[j:]
	k := j
	if k > 0 && body[k-1] == '-' {
		k--
	}
	if word == "" || !identStart(word, "") || k < 2 || body[k-2:k] != "<<" || kindAt(tokens[n0:], k-2) != TokenOperator {
		return tokens, next
	}
	toks := relabel(tokens[n0:], k-2, len(body), TokenString)
	return append(tokens[:n0], toks...), hclHeredoc | hclHash(word)<<8
}

// hclHash hashes a heredoc's word into 32 bits, FNV-1a.
func hclHash(s string) uint64 {
	h := uint32(2166136261)
	for i := 0; i < len(s); i++ {
		h = (h ^ uint32(s[i])) * 16777619
	}
	return uint64(h)
}

// templateLexer lexes a template: text in a host language with code in
// tags, as ERB's <% %> or Jinja's {{ }} and {% %}, and comments in others.
// Outside a tag its state is the host's. In a tag that goes on to the next
// line, it is the code's state (bits 0-39), the host's without the state of
// a script or style in it (bits 40-55), and one more than the tag's index
// (bits 62-63). A host whose state needs more bits, as Markdown's in a
// fence, resumes after such a tag from those it kept.
type templateLexer struct {
	// host lexes the text outside tags; without one, it is plain text.
	host, code Tokenizer
	// tags are tried in order where one opens, so a longer opener goes
	// before one it starts with, as <%# before <%. All their openers
	// start with the same byte, and there are at most three.
	tags []templateTag
	// marks are characters after an opener that belong to it, as = and -
	// in <%= and <%-; trims before a closer, as - in -%>.
	marks, trims string
	// escape is an opener written out as text, as <%% in ERB.
	escape string
}

type templateTag struct {
	open, close string
	comment     bool
}

func (t *templateLexer) Tokenize(line string, state uint64, tokens []Token) ([]Token, uint64) {
	out := lexOut{toks: tokens}
	n := len(line)
	tag := int(state >> 62) // the open tag's index plus 1; 0 outside one
	hostState, codeState := state, uint64(0)
	if tag != 0 {
		codeState, hostState = state&(1<<40-1), state>>40&0xffff
	}
	// sub lexes line[from:to] with tk, from state.
	sub := func(tk Tokenizer, from, to int, state uint64) uint64 {
		if from >= to {
			return state
		}
		if tk == nil {
			out.add(to, TokenText)
			return state
		}
		// Lexed into the room after the line's tokens, and each written
		// back behind where it is read.
		toks, next := tk.Tokenize(line[from:to], state, out.toks[len(out.toks):])
		for _, tk := range toks {
			out.add(from+tk.End, tk.Kind)
		}
		return next
	}
	for i := 0; i < n; {
		if tag == 0 {
			j, k := t.opener(line, i)
			hostState = sub(t.host, i, j, hostState)
			if j == n {
				break
			}
			e := j + len(t.tags[k].open)
			if t.tags[k].comment {
				out.add(e, TokenComment)
			} else {
				if e < n && strings.IndexByte(t.marks, line[e]) >= 0 {
					e++
				}
				out.add(e, TokenMeta)
			}
			i, tag, codeState = e, k+1, 0
			continue
		}
		tg := t.tags[tag-1]
		end := strings.Index(line[i:], tg.close)
		stop := n
		if end >= 0 {
			stop = i + end
		}
		if tg.comment {
			out.add(min(stop+len(tg.close), n), TokenComment)
		} else {
			code := stop
			if end >= 0 && code > i && strings.IndexByte(t.trims, line[code-1]) >= 0 {
				code--
			}
			codeState = sub(t.code, i, code, codeState)
			if end >= 0 {
				out.add(stop+len(tg.close), TokenMeta)
			}
		}
		if end < 0 {
			break
		}
		i, tag, codeState = stop+len(tg.close), 0, 0
	}
	if tag != 0 {
		return out.toks, uint64(tag)<<62 | (hostState&0xffff)<<40 | codeState&(1<<40-1)
	}
	return out.toks, hostState
}

// opener returns where the next tag opens in line from i, and which tag,
// skipping escapes; len(line) when none does.
func (t *templateLexer) opener(line string, i int) (int, int) {
	c := t.tags[0].open[0]
	for j := i; ; {
		k := strings.IndexByte(line[j:], c)
		if k < 0 {
			return len(line), 0
		}
		j += k
		if t.escape != "" && strings.HasPrefix(line[j:], t.escape) {
			j += len(t.escape)
			continue
		}
		for k, tg := range t.tags {
			if strings.HasPrefix(line[j:], tg.open) {
				return j, k
			}
		}
		j++
	}
}

// cssLexer lexes CSS, SCSS and Less: selectors, at-rules, properties and
// their values. Its state packs the mode (bits 0-3: 1 a comment) and how
// many blocks the line starts in (bits 8-15).
type cssLexer struct{}

func (cssLexer) Tokenize(line string, state uint64, tokens []Token) ([]Token, uint64) {
	return (cssLexer{}).tokenizeAt(line, 0, state, tokens)
}

func (cssLexer) tokenizeAt(line string, base int, state uint64, tokens []Token) ([]Token, uint64) {
	toks := tokens
	lastKind := noTokenKind
	if k := len(toks); k > 0 {
		lastKind = toks[k-1].Kind
	}
	mode := int(state & 0xf)
	depth := int(state >> 8 & 0xff)
	n := len(line)
	// value: after a property's colon, until ; or }.
	value := false
	for i := 0; i < n; {
		var j int
		var kind TokenKind
		if mode == 1 {
			if end := strings.Index(line[i:], "*/"); end < 0 {
				j, kind = n, TokenComment
			} else {
				j, kind = i+end+2, TokenComment
				mode = 0
			}
			goto emitCSS
		}
		{
			c := line[i]
			switch {
			case c == ' ' || c == '\t' || c == '\r':
				j = i + 1
				for j < n && (line[j] == ' ' || line[j] == '\t' || line[j] == '\r') {
					j++
				}
				kind = TokenText
			case c == '/' && i+1 < n && line[i+1] == '*':
				mode = 1
				j, kind = i+2, TokenComment
			case c == '/' && i+1 < n && line[i+1] == '/' && (i == 0 || line[i-1] != ':'):
				j, kind = n, TokenComment
			case c == '"' || c == '\'':
				j = i + 1
				for j < n && line[j] != c {
					if line[j] == '\\' {
						j++
					}
					j++
				}
				j, kind = min(n, j+1), TokenString
			case c == '{':
				depth = min(depth+1, 255)
				value = false
				j, kind = i+1, TokenPunctuation
			case c == '}':
				depth = max(depth-1, 0)
				value = false
				j, kind = i+1, TokenPunctuation
			case c == ';':
				value = false
				j, kind = i+1, TokenPunctuation
			case c == '@':
				j = i + 1
				for j < n && (identByteTab[line[j]] || line[j] == '-') {
					j++
				}
				kind = TokenKeyword
			case c == '$' && i+1 < n && (identByteTab[line[i+1]] || line[i+1] == '-'):
				j = i + 1
				for j < n && (identByteTab[line[j]] || line[j] == '-') {
					j++
				}
				kind = TokenVariable
			case c == '#' && value:
				j = i + 1
				for j < n && identByteTab[line[j]] {
					j++
				}
				kind = TokenNumber
			case c >= '0' && c <= '9' || (c == '.' || c == '-' || c == '+') && i+1 < n && line[i+1] >= '0' && line[i+1] <= '9' && value:
				j = i + 1
				for j < n && (line[j] >= '0' && line[j] <= '9' || line[j] == '.') {
					j++
				}
				// The unit.
				for j < n && (line[j] >= 'a' && line[j] <= 'z' || line[j] == '%') {
					j++
				}
				kind = TokenNumber
			case identByteTab[c] || c == '-' || c >= 0x80:
				j = i + 1
				for j < n && (identByteTab[line[j]] || line[j] == '-' || line[j] >= 0x80) {
					j++
				}
				k := j
				for k < n && (line[k] == ' ' || line[k] == '\t') {
					k++
				}
				kind = TokenTag
				switch {
				case value && k < n && line[k] == '(':
					kind = TokenFunction
				case value:
					kind = TokenConstant
					if c == '-' && i+1 < n && line[i+1] == '-' {
						kind = TokenVariable
					}
				case depth > 0 && k < n && line[k] == ':' && !cssSelectorAhead(line[k:]):
					kind = TokenProperty
				case c == '-' && i+1 < n && line[i+1] == '-':
					kind = TokenVariable
				}
			case c == ':' && !value && depth > 0 && !cssSelectorAhead(line[i:]):
				value = true
				j, kind = i+1, TokenPunctuation
			case c == ':':
				// A pseudo-class or element.
				j = i + 1
				for j < n && (line[j] == ':' || identByteTab[line[j]] || line[j] == '-') {
					j++
				}
				kind = TokenKeyword
			case (c == '.' || c == '#') && !value && i+1 < n && (identByteTab[line[i+1]] || line[i+1] == '-'):
				j = i + 1
				for j < n && (identByteTab[line[j]] || line[j] == '-') {
					j++
				}
				kind = TokenType
			case c == '!' && strings.HasPrefix(line[i:], "!important"):
				j, kind = i+10, TokenKeyword
			default:
				kind = TokenOperator
				if c == '(' || c == ')' || c == ',' || c == '[' || c == ']' {
					kind = TokenPunctuation
				}
				j = i + 1
			}
		}
	emitCSS:
		toks, lastKind = emitTok(toks, lastKind, base+j, kind)
		i = j
	}
	return toks, uint64(mode) | uint64(depth)<<8
}

// cssSelectorAhead reports whether what follows a colon is a selector
// going on to a block, as a:hover {, rather than a value.
func cssSelectorAhead(s string) bool {
	brace := strings.IndexByte(s, '{')
	semi := strings.IndexByte(s, ';')
	return brace >= 0 && (semi < 0 || brace < semi)
}

// markupLexer lexes HTML and XML: tags, attributes, comments, entities,
// and, in HTML, the scripts and styles inside it with their own
// tokenizers. With braces, as Svelte's, it lexes {expressions} in text,
// in tags and in attribute values with the script's tokenizer, and
// {#blocks}. Its state packs the mode (bits 0-3), what the tag being
// lexed opens (bits 4-5: 1 a script, 2 a style), whether the script is
// TypeScript (bit 6), the braces open in an expression (bits 8-13) and
// the mode it goes back to (bits 14-15: text, a tag, or a double- or
// single-quoted value), and the state of the script, style or
// expression (bits 16-55).
type markupLexer struct {
	html          bool
	script, style Tokenizer
	// braces lexes {…} as expressions, as Svelte's.
	braces bool
	// ts lexes a <script lang="ts">, nil for none.
	ts Tokenizer
}

const (
	mlText = iota
	mlTag
	mlComment
	mlDouble
	mlSingle
	mlCData
	mlScript
	mlStyle
	mlExpr
)

// The modes an expression goes back to when it ends.
var mlExprBack = [...]int{mlText, mlTag, mlDouble, mlSingle}

var markupAttrStop = func() (t [256]bool) {
	for _, c := range []byte(" \t\r=>/\"'{") {
		t[c] = true
	}
	return
}()

var markupTagName = func() (t [256]bool) {
	t['_'] = true
	t['-'] = true
	t[':'] = true
	t['.'] = true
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

var mdInlineStop = func() (t [256]bool) {
	for _, c := range []byte("\\`<[!*_~h|") {
		t[c] = true
	}
	return
}()

func isIdentStartAt(line string, idx int) bool {
	c := line[idx]
	if c < 0x80 {
		return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
	}
	return identStart(line[idx:], "")
}

// emitTok appends or extends the last token in toks when kind matches lastKind.
func emitTok(toks []Token, lastKind TokenKind, end int, kind TokenKind) ([]Token, TokenKind) {
	if kind == lastKind {
		toks[len(toks)-1].End = end
		return toks, lastKind
	}
	return append(toks, Token{End: end, Kind: kind}), kind
}

// svelteBlockEnd returns the end offset of a Svelte block/tag prefix
// (#if, :else, /if, @html) starting at i right after '{', or i if none.
func svelteBlockEnd(line string, i int) int {
	n := len(line)
	if i+1 < n {
		c := line[i]
		if (c == '#' || c == ':' || c == '/' || c == '@') && isIdentStartAt(line, i+1) {
			k := i + 1
			for k < n && identByteTab[line[k]] {
				k++
			}
			return k
		}
	}
	return i
}

func (m *markupLexer) Tokenize(line string, state uint64, tokens []Token) ([]Token, uint64) {
	toks := tokens
	lastKind := noTokenKind
	if k := len(toks); k > 0 {
		lastKind = toks[k-1].Kind
	}
	mode := int(state & 0xf)
	embed := int(state >> 4 & 3)
	ts := state >> 6 & 1
	depth := int(state >> 8 & 0x3f)
	back := int(state >> 14 & 3)
	inner := state >> 16
	n := len(line)
	for i := 0; i < n; {
		switch mode {
		case mlExpr:
			if lx, ok := m.script.(*lexer); ok {
				var end int
				toks, end, inner, depth = lx.tokenizeUntilBrace(line[i:], i, inner, toks, depth)
				if k := len(toks); k > 0 {
					lastKind = toks[k-1].Kind
				}
				if end < 0 {
					i = n
					continue
				}
				// tokenizeUntilBrace already emitted the closing '}' as TokenPunctuation.
				i += end + 1
				mode, depth, back, inner = mlExprBack[back], 0, 0, 0
				continue
			}
			// Lexed into the room after the line's tokens, and each
			// written back behind where it is read.
			out := lexOut{toks: toks}
			subToks, next := m.script.Tokenize(line[i:], inner, out.toks[len(out.toks):])
			end := -1
			from := 0
			for _, tk := range subToks {
				if tk.Kind == TokenPunctuation {
					for k := from; k < tk.End && end < 0; k++ {
						switch line[i+k] {
						case '{':
							depth = min(depth+1, 0x3f)
						case '}':
							if depth == 0 {
								end = k
							}
							depth--
						}
					}
				}
				if end >= 0 {
					// The token up to the expression's }.
					out.add(i+end, tk.Kind)
					break
				}
				out.add(i+tk.End, tk.Kind)
				from = tk.End
			}
			if end < 0 {
				// The expression goes on to the next line.
				toks = out.toks
				if k := len(toks); k > 0 {
					lastKind = toks[k-1].Kind
				}
				inner = next
				i = n
				continue
			}
			out.add(i+end+1, TokenPunctuation)
			toks = out.toks
			if k := len(toks); k > 0 {
				lastKind = toks[k-1].Kind
			}
			i += end + 1
			mode, depth, back, inner = mlExprBack[back], 0, 0, 0
		case mlScript, mlStyle:
			tag := "</script"
			t := m.script
			if ts == 1 && m.ts != nil {
				t = m.ts
			}
			if mode == mlStyle {
				tag, t = "</style", m.style
			}
			end := indexFold(line[i:], tag)
			stop := n
			if end >= 0 {
				stop = i + end
			}
			if t != nil && stop > i {
				switch sub := t.(type) {
				case *lexer:
					toks, inner = sub.tokenizeAt(line[i:stop], i, inner, toks)
				case cssLexer:
					toks, inner = sub.tokenizeAt(line[i:stop], i, inner, toks)
				case *cssLexer:
					toks, inner = sub.tokenizeAt(line[i:stop], i, inner, toks)
				default:
					out := lexOut{toks: toks}
					subToks, next := t.Tokenize(line[i:stop], inner, out.toks[len(out.toks):])
					inner = next
					for _, tk := range subToks {
						out.add(i+tk.End, tk.Kind)
					}
					toks = out.toks
				}
				if k := len(toks); k > 0 {
					lastKind = toks[k-1].Kind
				}
			}
			if stop > i && (len(toks) == 0 || toks[len(toks)-1].End < stop) {
				toks, lastKind = emitTok(toks, lastKind, stop, TokenText)
			}
			i = stop
			if end >= 0 {
				mode, inner, ts = mlText, 0, 0
			}
		case mlComment:
			end := strings.Index(line[i:], "-->")
			if end < 0 {
				toks, lastKind = emitTok(toks, lastKind, n, TokenComment)
				i = n
				continue
			}
			e := i + end + 3
			toks, lastKind = emitTok(toks, lastKind, e, TokenComment)
			i = e
			mode = mlText
		case mlCData:
			end := strings.Index(line[i:], "]]>")
			if end < 0 {
				toks, lastKind = emitTok(toks, lastKind, n, TokenString)
				i = n
				continue
			}
			e := i + end + 3
			toks, lastKind = emitTok(toks, lastKind, e, TokenString)
			i = e
			mode = mlText
		case mlDouble, mlSingle:
			qByte, after := byte('"'), 2
			if mode == mlSingle {
				qByte, after = '\'', 3
			}
			j := i
			if !m.braces {
				for j < n && line[j] != qByte {
					j++
				}
			} else {
				for j < n && line[j] != qByte && line[j] != '{' {
					j++
				}
			}
			if j >= n {
				toks, lastKind = emitTok(toks, lastKind, n, TokenString)
				i = n
				continue
			}
			if line[j] == '{' {
				if j > i {
					toks, lastKind = emitTok(toks, lastKind, j, TokenString)
				}
				mode, back, depth, inner = mlExpr, after, 0, 0
				toks, lastKind = emitTok(toks, lastKind, j+1, TokenPunctuation)
				i = j + 1
				if k := svelteBlockEnd(line, i); k > i {
					toks, lastKind = emitTok(toks, lastKind, k, TokenKeyword)
					i = k
				}
				continue
			}
			e := j + 1
			toks, lastKind = emitTok(toks, lastKind, e, TokenString)
			i = e
			mode = mlTag
		case mlTag:
			// Stay in mlTag across attributes, whitespace, '=', and quoted values
			// without bouncing through the outer mode switch on every token.
			scriptLx, _ := m.script.(*lexer)
		tagLoop:
			for i < n {
				c := line[i]
				var j int
				var kind TokenKind
				switch {
				case c == '>':
					j, kind = i+1, TokenPunctuation
					mode = mlText
					switch embed {
					case 1:
						mode = mlScript
					case 2:
						mode = mlStyle
					}
					embed = 0
				case c == '/' && i+1 < n && line[i+1] == '>':
					j, kind = i+2, TokenPunctuation
					mode, embed = mlText, 0
				case c == '"' || c == '\'':
					qByte, qMode, after := byte('"'), mlDouble, 2
					if c == '\'' {
						qByte, qMode, after = '\'', mlSingle, 3
					}
					j = i + 1
					if !m.braces {
						for j < n && line[j] != qByte {
							j++
						}
						if j >= n {
							j, kind = n, TokenString
							mode = qMode
						} else {
							j, kind = j+1, TokenString
						}
					} else {
						for {
							for j < n && line[j] != qByte && line[j] != '{' {
								j++
							}
							if j >= n {
								if j > i {
									toks, lastKind = emitTok(toks, lastKind, n, TokenString)
								}
								i = n
								mode = qMode
								break tagLoop
							}
							if line[j] == qByte {
								j++
								toks, lastKind = emitTok(toks, lastKind, j, TokenString)
								i = j
								break
							}
							// line[j] == '{'
							if j > i {
								toks, lastKind = emitTok(toks, lastKind, j, TokenString)
							}
							toks, lastKind = emitTok(toks, lastKind, j+1, TokenPunctuation)
							i = j + 1
							if k := svelteBlockEnd(line, i); k > i {
								toks, lastKind = emitTok(toks, lastKind, k, TokenKeyword)
								i = k
							}
							if scriptLx != nil {
								var end int
								toks, end, inner, depth = scriptLx.tokenizeUntilBrace(line[i:], i, 0, toks, 0)
								if k := len(toks); k > 0 {
									lastKind = toks[k-1].Kind
								}
								if end < 0 {
									i = n
									mode, back = mlExpr, after
									break tagLoop
								}
								i += end + 1
								inner, depth = 0, 0
								j = i
								continue
							}
							mode, back, depth, inner = mlExpr, after, 0, 0
							break tagLoop
						}
						continue tagLoop
					}
				case c == '=':
					j, kind = i+1, TokenOperator
				case c == ' ' || c == '\t' || c == '\r':
					j = i + 1
					for j < n && (line[j] == ' ' || line[j] == '\t' || line[j] == '\r') {
						j++
					}
					kind = TokenText
				case c == '{' && m.braces:
					toks, lastKind = emitTok(toks, lastKind, i+1, TokenPunctuation)
					i++
					if k := svelteBlockEnd(line, i); k > i {
						toks, lastKind = emitTok(toks, lastKind, k, TokenKeyword)
						i = k
					}
					if scriptLx != nil {
						var end int
						toks, end, inner, depth = scriptLx.tokenizeUntilBrace(line[i:], i, 0, toks, 0)
						if k := len(toks); k > 0 {
							lastKind = toks[k-1].Kind
						}
						if end < 0 {
							i = n
							mode, back = mlExpr, 1
							break tagLoop
						}
						i += end + 1
						inner, depth = 0, 0
						continue tagLoop
					}
					mode, back, depth, inner = mlExpr, 1, 0, 0
					break tagLoop
				default:
					j = i
					for j < n && !markupAttrStop[line[j]] {
						j++
					}
					if j == i {
						j++
					}
					if embed == 1 && m.ts != nil && j-i == 4 && asciiEqualFold(line[i:j], "lang") {
						ts = 0
						if v := strings.TrimLeft(line[j:], " \t="); len(v) > 0 && (v[0] == '"' || v[0] == '\'') {
							if e := strings.IndexByte(v[1:], v[0]); e >= 0 && (v[1:1+e] == "ts" || v[1:1+e] == "typescript") {
								ts = 1
							}
						}
					}
					kind = TokenAttribute
				}
				toks, lastKind = emitTok(toks, lastKind, j, kind)
				i = j
				if mode != mlTag {
					break
				}
			}
		default:
			scriptLx, _ := m.script.(*lexer)
			for i < n {
				c := line[i]
				switch {
				case c == '<':
					switch {
					case i+3 < n && line[i+1] == '!' && line[i+2] == '-' && line[i+3] == '-':
						end := strings.Index(line[i+4:], "-->")
						var e int
						if end < 0 {
							e = n
							mode = mlComment
						} else {
							e = i + 4 + end + 3
						}
						toks, lastKind = emitTok(toks, lastKind, e, TokenComment)
						i = e
					case i+8 < n && line[i+1] == '!' && line[i+2] == '[' && line[i+3:i+9] == "CDATA[":
						toks, lastKind = emitTok(toks, lastKind, i+9, TokenString)
						i += 9
						mode = mlCData
					case i+1 < n && (line[i+1] == '!' || line[i+1] == '?'):
						j := i + 2
						for j < n && line[j] != '>' && line[j] != ' ' {
							j++
						}
						toks, lastKind = emitTok(toks, lastKind, j, TokenMeta)
						i = j
						mode = mlTag
					case i+1 < n && (line[i+1] == '/' || isIdentStartAt(line, i+1)):
						j := i + 1
						if line[j] == '/' {
							j++
						}
						toks, lastKind = emitTok(toks, lastKind, j, TokenPunctuation)
						k := j
						for k < n && markupTagName[line[k]] {
							k++
						}
						if k > j {
							toks, lastKind = emitTok(toks, lastKind, k, TokenTag)
						}
						embed, ts = 0, 0
						if m.html && line[i+1] != '/' {
							tag := line[j:k]
							if len(tag) == 6 && asciiEqualFold(tag, "script") {
								embed = 1
							} else if len(tag) == 5 && asciiEqualFold(tag, "style") {
								embed = 2
							}
						}
						i = k
						mode = mlTag
					default:
						j := i + 1
						if m.braces {
							for j < n && line[j] != '<' && line[j] != '&' && line[j] != '{' {
								j++
							}
						} else {
							for j < n && line[j] != '<' && line[j] != '&' {
								j++
							}
						}
						toks, lastKind = emitTok(toks, lastKind, j, TokenText)
						i = j
					}
				case c == '&':
					j := i + 1
					for j < n && j-i < 32 && (identByteTab[line[j]] || line[j] == '#') {
						j++
					}
					if j < n && line[j] == ';' {
						toks, lastKind = emitTok(toks, lastKind, j+1, TokenEscape)
						i = j + 1
					} else {
						toks, lastKind = emitTok(toks, lastKind, i+1, TokenText)
						i++
					}
				case c == '{' && m.braces:
					toks, lastKind = emitTok(toks, lastKind, i+1, TokenPunctuation)
					i++
					if k := svelteBlockEnd(line, i); k > i {
						toks, lastKind = emitTok(toks, lastKind, k, TokenKeyword)
						i = k
					}
					if scriptLx != nil {
						var end int
						toks, end, inner, depth = scriptLx.tokenizeUntilBrace(line[i:], i, 0, toks, 0)
						if k := len(toks); k > 0 {
							lastKind = toks[k-1].Kind
						}
						if end < 0 {
							i = n
							mode, back = mlExpr, 0
							break
						}
						i += end + 1
						inner, depth = 0, 0
						continue
					}
					mode, back, depth, inner = mlExpr, 0, 0, 0
				default:
					j := i + 1
					if m.braces {
						for j < n && line[j] != '<' && line[j] != '&' && line[j] != '{' {
							j++
						}
					} else {
						for j < n && line[j] != '<' && line[j] != '&' {
							j++
						}
					}
					toks, lastKind = emitTok(toks, lastKind, j, TokenText)
					i = j
				}
				if mode != mlText {
					break
				}
			}
		}
	}
	return toks, uint64(mode) | uint64(embed)<<4 | ts<<6 | uint64(depth)<<8 | uint64(back)<<14 | inner<<16
}

// asciiEqualFold reports whether a equals lower, where lower is ASCII lowercase.
func asciiEqualFold(a, lower string) bool {
	if len(a) != len(lower) {
		return false
	}
	for i := 0; i < len(a); i++ {
		c := a[i]
		if c != lower[i] {
			if c >= 'A' && c <= 'Z' && c+('a'-'A') == lower[i] {
				continue
			}
			return false
		}
	}
	return true
}

// indexFold returns where sub, in lower case, first is in s, ignoring
// the case of s's ASCII letters, or -1.
func indexFold(s, sub string) int {
	if len(sub) == 0 {
		return 0
	}
	if len(s) < len(sub) {
		return -1
	}
	first := sub[0]
	if first < 'a' || first > 'z' {
		for i := 0; i+len(sub) <= len(s); {
			k := strings.IndexByte(s[i:], first)
			if k < 0 {
				return -1
			}
			i += k
			if i+len(sub) > len(s) {
				return -1
			}
			if asciiEqualFold(s[i:i+len(sub)], sub) {
				return i
			}
			i++
		}
		return -1
	}
	for i := 0; i+len(sub) <= len(s); i++ {
		if asciiEqualFold(s[i:i+len(sub)], sub) {
			return i
		}
	}
	return -1
}

// markdownLexer lexes Markdown: headings, emphasis, code spans and
// blocks, links, lists and quotes, and the code of fenced blocks with
// their language. Its state packs the state of a fenced block's language
// (bits 0-39), whether a fenced block is open (bit 40) and its fence
// (bit 41 tildes; bits 42-45 its length), the block's language (bits
// 46-53, its index in Languages plus one), and whether an HTML comment is
// open (bit 54).
type markdownLexer struct{}

const (
	mdFence   = 1 << 40
	mdTilde   = 1 << 41
	mdComment = 1 << 54
	mdInner   = 1<<40 - 1
)

// MarkdownFenced reports whether a line of Markdown that starts in state,
// as its Tokenizer left it, lies inside a fenced code block: the code
// editor's list continuation leaves those alone.
func MarkdownFenced(state uint64) bool { return state&mdFence != 0 }

func (markdownLexer) Tokenize(line string, state uint64, tokens []Token) ([]Token, uint64) {
	out := lexOut{toks: tokens}
	n := len(line)
	trimmed := strings.TrimLeft(line, " ")
	indent := n - len(trimmed)
	if state&mdComment != 0 {
		end := strings.Index(line, "-->")
		if end < 0 {
			out.add(n, TokenComment)
			return out.toks, state
		}
		out.add(end+3, TokenComment)
		state &^= mdComment
		mdInline(line, end+3, &out)
		return out.toks, state
	}
	if state&mdFence != 0 {
		ch := byte('`')
		if state&mdTilde != 0 {
			ch = '~'
		}
		length := int(state >> 42 & 0xf)
		run := 0
		for run < len(trimmed) && trimmed[run] == ch {
			run++
		}
		if indent < 4 && run >= length && strings.TrimSpace(trimmed[run:]) == "" {
			out.add(n, TokenPunctuation)
			return out.toks, 0
		}
		li := int(state >> 46 & 0xff)
		langs := Languages()
		if li > 0 && li <= len(langs) && langs[li-1].Tokenizer != nil {
			var inner uint64
			out.toks, inner = langs[li-1].Tokenizer.Tokenize(line, state&mdInner, out.toks)
			if inner > mdInner {
				inner = 0
			}
			out.add(n, TokenText)
			return out.toks, state&^mdInner | inner
		}
		out.add(n, TokenCode)
		return out.toks, state
	}
	if indent < 4 && (strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~")) {
		ch := trimmed[0]
		run := 0
		for run < len(trimmed) && trimmed[run] == ch {
			run++
		}
		info := strings.TrimSpace(trimmed[run:])
		if ch == '`' && strings.Contains(info, "`") {
			mdInline(line, 0, &out)
			return out.toks, state
		}
		out.add(indent+run, TokenPunctuation)
		out.add(n, TokenType)
		next := uint64(mdFence) | uint64(min(run, 15))<<42
		if ch == '~' {
			next |= mdTilde
		}
		name := info
		if sp := strings.IndexAny(name, " \t{"); sp >= 0 {
			name = name[:sp]
		}
		if l := LanguageNamed(name); l != nil {
			for k, x := range Languages() {
				if x == l {
					next |= uint64(k+1) << 46
				}
			}
		}
		return out.toks, next
	}
	switch {
	case indent < 4 && strings.HasPrefix(trimmed, "#"):
		h := 0
		for h < len(trimmed) && trimmed[h] == '#' {
			h++
		}
		if h <= 6 && (h == len(trimmed) || trimmed[h] == ' ' || trimmed[h] == '\t') {
			out.add(n, TokenHeading)
			return out.toks, state
		}
	case indent < 4 && len(trimmed) > 0 && strings.Trim(trimmed, "=") == "" || indent < 4 && len(trimmed) > 1 && strings.Trim(trimmed, "- ") == "" && strings.Count(trimmed, "-") >= 2:
		out.add(n, TokenHeading)
		return out.toks, state
	case indent < 4 && len(trimmed) >= 3 && (strings.Trim(trimmed, "* ") == "" || strings.Trim(trimmed, "_ ") == ""):
		out.add(n, TokenPunctuation)
		return out.toks, state
	}
	i := indent
	out.add(i, TokenText)
	// Quotes and list markers.
	for i < n && line[i] == '>' {
		out.add(i+1, TokenPunctuation)
		i++
		for i < n && line[i] == ' ' {
			i++
		}
		out.add(i, TokenText)
	}
	if i+1 < n && (line[i] == '-' || line[i] == '*' || line[i] == '+') && line[i+1] == ' ' {
		out.add(i+1, TokenPunctuation)
		i++
	} else {
		j := i
		for j < n && j-i < 9 && line[j] >= '0' && line[j] <= '9' {
			j++
		}
		if j > i && j+1 < n && (line[j] == '.' || line[j] == ')') && line[j+1] == ' ' {
			out.add(j+1, TokenPunctuation)
			i = j + 1
		}
	}
	rest := line[i:]
	if strings.HasPrefix(strings.TrimLeft(rest, " "), "[ ] ") || strings.HasPrefix(strings.TrimLeft(rest, " "), "[x] ") || strings.HasPrefix(strings.TrimLeft(rest, " "), "[X] ") {
		k := i + strings.IndexByte(rest, '[')
		out.add(k, TokenText)
		out.add(k+3, TokenKeyword)
		i = k + 3
	}
	if open := mdInline(line, i, &out); open {
		state |= mdComment
	}
	return out.toks, state
}

// mdInline lexes Markdown's inline syntax from i, and reports whether an
// HTML comment stays open at the end of the line.
func mdInline(line string, i int, out *lexOut) bool {
	n := len(line)
	for i < n {
		c := line[i]
		switch {
		case c == '\\' && i+1 < n && strings.IndexByte("\\`*_{}[]()#+-.!|<>~", line[i+1]) >= 0:
			out.add(i+2, TokenEscape)
			i += 2
		case c == '`':
			run := 1
			for i+run < n && line[i+run] == '`' {
				run++
			}
			end := strings.Index(line[i+run:], strings.Repeat("`", run))
			if end < 0 {
				out.add(i+run, TokenText)
				i += run
				continue
			}
			out.add(i+run+end+run, TokenCode)
			i += run + end + run
		case strings.HasPrefix(line[i:], "<!--"):
			end := strings.Index(line[i+4:], "-->")
			if end < 0 {
				out.add(n, TokenComment)
				return true
			}
			out.add(i+4+end+3, TokenComment)
			i += 4 + end + 3
		case c == '<' && i+1 < n && (identStart(line[i+1:], "") || line[i+1] == '/'):
			end := strings.IndexByte(line[i:], '>')
			if end < 0 {
				out.add(i+1, TokenText)
				i++
				continue
			}
			kind := TokenTag
			if strings.Contains(line[i:i+end], "://") || strings.Contains(line[i:i+end], "@") {
				kind = TokenLink
			}
			out.add(i+end+1, kind)
			i += end + 1
		case c == '[' || c == '!' && i+1 < n && line[i+1] == '[':
			start := i
			if c == '!' {
				i++
			}
			close := strings.IndexByte(line[i:], ']')
			if close < 0 {
				out.add(i+1, TokenText)
				i++
				continue
			}
			close += i
			out.add(start, TokenText)
			out.add(close+1, TokenLink)
			i = close + 1
			if i < n && (line[i] == '(' || line[i] == '[') {
				q := byte(')')
				if line[i] == '[' {
					q = ']'
				}
				if end := strings.IndexByte(line[i:], q); end >= 0 {
					out.add(i+end+1, TokenString)
					i += end + 1
				}
			}
		case c == '*' || c == '_' || c == '~':
			run := 1
			for i+run < n && line[i+run] == c {
				run++
			}
			if c == '~' && run < 2 || i+run >= n || line[i+run] == ' ' {
				out.add(i+run, TokenText)
				i += run
				continue
			}
			if c == '_' && i > 0 && isIdentByte(line[i-1]) {
				out.add(i+run, TokenText)
				i += run
				continue
			}
			end := strings.Index(line[i+run:], line[i:i+run])
			if end <= 0 || line[i+run+end-1] == ' ' {
				out.add(i+run, TokenText)
				i += run
				continue
			}
			kind := TokenEmphasis
			switch {
			case c == '~':
				kind = TokenDeleted
			case run >= 2:
				kind = TokenStrong
			}
			out.add(i+run+end+run, kind)
			i += run + end + run
		case strings.HasPrefix(line[i:], "http://") || strings.HasPrefix(line[i:], "https://"):
			j := i
			for j < n && line[j] != ' ' && line[j] != ')' && line[j] != '>' {
				j++
			}
			out.add(j, TokenLink)
			i = j
		case c == '|':
			out.add(i+1, TokenPunctuation)
			i++
		default:
			j := i + 1
			for j < n && !mdInlineStop[line[j]] {
				j++
			}
			out.add(j, TokenText)
			i = j
		}
	}
	return false
}

// tokenizeDiff lexes unified diffs by the first characters of their
// lines.
func tokenizeDiff(line string, state uint64, tokens []Token) ([]Token, uint64) {
	kind := TokenText
	switch {
	case line == "":
	case strings.HasPrefix(line, "+++"), strings.HasPrefix(line, "---"), strings.HasPrefix(line, "diff "),
		strings.HasPrefix(line, "index "), strings.HasPrefix(line, "new file"), strings.HasPrefix(line, "deleted file"),
		strings.HasPrefix(line, "similarity"), strings.HasPrefix(line, "rename "), strings.HasPrefix(line, "old mode"), strings.HasPrefix(line, "new mode"):
		kind = TokenMeta
	case strings.HasPrefix(line, "@@"):
		kind = TokenKeyword
		if end := strings.Index(line[2:], "@@"); end >= 0 {
			tokens = append(tokens, Token{End: end + 4, Kind: TokenKeyword})
			if end+4 < len(line) {
				tokens = append(tokens, Token{End: len(line), Kind: TokenFunction})
			}
			return tokens, 0
		}
	case line[0] == '+', line[0] == '>':
		kind = TokenInserted
	case line[0] == '-', line[0] == '<':
		kind = TokenDeleted
	case line[0] == '\\':
		kind = TokenComment
	}
	if line != "" {
		tokens = append(tokens, Token{End: len(line), Kind: kind})
	}
	return tokens, 0
}
