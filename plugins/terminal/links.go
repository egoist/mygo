package terminal

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// urlPattern finds the URLs programs print as text, which a Command+click
// opens as it does hyperlinks. A URL sends what is not ASCII encoded, so it
// ends at the first such character: the CJK text or full-width punctuation
// that often follows one without a space.
var urlPattern = regexp.MustCompile(`(?:(?:https?|ftp|file)://|mailto:)[^\s"'<>` + "`" + `\x00-\x1f\x7f-\x{10ffff}]+`)

// proseDelimiters end a path printed in Chinese or Japanese prose, which
// puts no space around it; a quoted path may hold them.
const proseDelimiters = "，。；：！？、（）【】《》「」『』"

// pathToken finds what may be a file path programs print as text, unquoted:
// a run of anything but spaces, quotes and proseDelimiters.
var pathToken = regexp.MustCompile(`[^\s"'<>` + "`" + proseDelimiters + `]+`)

// pathInToken finds a path inside a token that is not one as a whole, as
// main.go:12 in grep's main.go:12:code, build/app.js in --out=build/app.js
// or /usr/bin in PATH=/usr/bin:/bin.
var pathInToken = regexp.MustCompile(`(?:(?:~|\.{1,2})?/[^\s:]+|[\p{L}\p{N}_.@+-]+(?:/[\p{L}\p{N}_.@+-]+)+/?)(?::\d+(?::\d+)?)?|[\p{L}\p{N}_@+-][\p{L}\p{N}_.@+-]*\.[\p{L}\p{N}_]+(?::\d+(?::\d+)?)?`)

// pathPlace finds the place in the file a path ends with: :line or
// :line:col (compilers, grep), (line,col) (TypeScript, MSBuild), or #Lline
// or #LlineCcol (GitHub).
var pathPlace = regexp.MustCompile(`:(\d+)(?::(\d+))?:?$|\((\d+)(?:,(\d+))?\)$|#L(\d+)(?:C(\d+))?$`)

// linkIndex maps a cell to its unique rune. RowText columns are ordered,
// but several grapheme runes can share one cell, and wide cells can leave
// gaps. Those ambiguous columns keep the original match ordering.
func linkIndex(text []rune, cols []int, col int) (int, bool) {
	if len(text) != len(cols) {
		return 0, false
	}
	i, ok := slices.BinarySearch(cols, col)
	return i, ok && (i+1 == len(cols) || cols[i+1] != col)
}

// pathTokenDelim uses the same delimiters as pathToken.
func pathTokenDelim(r rune) bool {
	switch r {
	case ' ', '\t', '\n', '\f', '\r', '"', '\'', '<', '>', '`':
		return true
	}
	return r >= utf8.RuneSelf && strings.ContainsRune(proseDelimiters, r)
}

// pathAt returns the file path of text at column col, as urlAt, or "":
// absolute, from ~, ./ or ../, with a slash, from a Windows drive, or a
// file name with an extension or a line; the place in the file is written
// path:line:col
// however it was printed, and a quoted path loses its quotes.
func pathAt(text []rune, cols []int, col int) (string, int, int) {
	if len(text) == len(cols) && (len(cols) == 0 || col < cols[0] || col > cols[len(cols)-1]) {
		return "", 0, 0
	}
	i, ok := linkIndex(text, cols, col)
	if !ok {
		return pathAtFull(text, cols, col)
	}
	// A quote at or before the cell can open a path containing it. Preserve
	// the original quote precedence, including reuse of a rejected closer.
	for _, r := range text[:i+1] {
		if r == '"' || r == '\'' {
			if p, a, b := quotedPathAt(string(text), cols, col); p != "" {
				return p, a, b
			}
			break
		}
	}
	if pathTokenDelim(text[i]) {
		return "", 0, 0
	}
	a, b := i, i+1
	for a > 0 && !pathTokenDelim(text[a-1]) {
		a--
	}
	for b < len(text) && !pathTokenDelim(text[b]) {
		b++
	}
	tok := string(text[a:b])
	span := func(lo, hi int) (int, int, bool) {
		start := a + utf8.RuneCountInString(tok[:lo])
		end := start + utf8.RuneCountInString(tok[lo:hi])
		if start <= i && i < end {
			return cols[start], cols[end-1] + 1, true
		}
		return 0, 0, false
	}
	if p, lo, hi := pathOf(tok); p != "" {
		if x0, x1, ok := span(lo, hi); ok {
			return p, x0, x1
		}
		return "", 0, 0
	}
	for _, n := range pathInToken.FindAllStringIndex(tok, -1) {
		if p, lo, hi := pathOf(tok[n[0]:n[1]]); p != "" {
			if x0, x1, ok := span(n[0]+lo, n[0]+hi); ok {
				return p, x0, x1
			}
		}
	}
	return "", 0, 0
}

// pathAtFull preserves first-match ordering for ambiguous cells.
func pathAtFull(text []rune, cols []int, col int) (path string, x0, x1 int) {
	s := string(text)
	span := func(a, b int) (int, int, bool) {
		start := utf8.RuneCountInString(s[:a])
		end := start + utf8.RuneCountInString(s[a:b])
		if end > start && end <= len(cols) && cols[start] <= col && col <= cols[end-1] {
			return cols[start], cols[end-1] + 1, true
		}
		return 0, 0, false
	}
	if p, x0, x1 := quotedPathAt(s, cols, col); p != "" {
		return p, x0, x1
	}
	for _, m := range pathToken.FindAllStringIndex(s, -1) {
		tok := s[m[0]:m[1]]
		if p, a, b := pathOf(tok); p != "" {
			if x0, x1, ok := span(m[0]+a, m[0]+b); ok {
				return p, x0, x1
			}
			continue
		}
		for _, n := range pathInToken.FindAllStringIndex(tok, -1) {
			if p, a, b := pathOf(tok[n[0]:n[1]]); p != "" {
				if x0, x1, ok := span(m[0]+n[0]+a, m[0]+n[0]+b); ok {
					return p, x0, x1
				}
			}
		}
	}
	return "", 0, 0
}

// quotedPathAt preserves quoted-path precedence over unquoted tokens.
func quotedPathAt(s string, cols []int, col int) (string, int, int) {
	span := func(a, b int) (int, int, bool) {
		start := utf8.RuneCountInString(s[:a])
		end := start + utf8.RuneCountInString(s[a:b])
		if end > start && end <= len(cols) && cols[start] <= col && col <= cols[end-1] {
			return cols[start], cols[end-1] + 1, true
		}
		return 0, 0, false
	}
	// A quoted path first, as it may hold spaces and what the tokens below
	// end at.
	for i := 0; i < len(s); i++ {
		j := strings.IndexAny(s[i:], "\"'")
		if j < 0 {
			break
		}
		i += j
		a, b := quotedAt(s, i)
		if b < 0 {
			continue
		}
		p, pa, pb := pathOf(s[a:b])
		if p == "" {
			continue
		}
		if x0, x1, ok := span(a+pa, a+pb); ok {
			return p, x0, x1
		}
		i = b - 1
	}
	return "", 0, 0
}

// quotedAt returns the bytes of s, a up to b, of a quoted run that opens at
// byte i and the place after it, or b < 0. A quote between letters or digits,
// as in don't, is an apostrophe and opens or closes nothing, and the inside
// of a quoted path neither starts nor ends with a space.
func quotedAt(s string, i int) (a, b int) {
	q := s[i]
	if q != '"' && q != '\'' || i > 0 && isAlnum(s[i-1]) {
		return 0, -1
	}
	j := strings.IndexByte(s[i+1:], q)
	if j < 0 {
		return 0, -1
	}
	j += i + 1
	inner := s[i+1 : j]
	if inner == "" || strings.ContainsAny(inner, "\r\n") || strings.TrimSpace(inner) != inner {
		return 0, -1
	}
	b = j + 1
	b += quotedPlaceLen(s[b:])
	if b < len(s) && isAlnum(s[b]) {
		return 0, -1
	}
	return i, b
}

// isAlnum reports whether c is an ASCII letter or digit.
func isAlnum(c byte) bool {
	return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9'
}

// isRE2Space reports whether c matches RE2's \s ([\t\n\f\r ]).
func isRE2Space(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\f' || c == '\r'
}

// quotedPlaceLen returns the byte length of a leading :line or :line:col
// suffix (matching ^:\d+(?::\d+)?).
func quotedPlaceLen(s string) int {
	if len(s) < 2 || s[0] != ':' || !isDigit(s[1]) {
		return 0
	}
	i := 2
	for i < len(s) && isDigit(s[i]) {
		i++
	}
	if i+1 < len(s) && s[i] == ':' && isDigit(s[i+1]) {
		j := i + 2
		for j < len(s) && isDigit(s[j]) {
			j++
		}
		return j
	}
	return i
}

// isDigit reports whether c is an ASCII digit.
func isDigit(c byte) bool {
	return '0' <= c && c <= '9'
}

// hasDrivePrefix reports whether s starts with a Windows drive prefix
// (matching ^[A-Za-z]:[\\/]).
func hasDrivePrefix(s string) bool {
	return len(s) >= 3 && ('a' <= s[0] && s[0] <= 'z' || 'A' <= s[0] && s[0] <= 'Z') && s[1] == ':' && (s[2] == '\\' || s[2] == '/')
}

// hasWindowsPathPrefix reports whether s starts with a Windows drive or UNC
// server prefix (matching ^(?:[A-Za-z]:|\\\\[^\\/\s]+)[\\/]).
func hasWindowsPathPrefix(s string) bool {
	if hasDrivePrefix(s) {
		return true
	}
	if len(s) < 4 || s[0] != '\\' || s[1] != '\\' {
		return false
	}
	i := 2
	for i < len(s) && s[i] != '\\' && s[i] != '/' && !isRE2Space(s[i]) {
		i++
	}
	return i > 2 && i < len(s) && (s[i] == '\\' || s[i] == '/')
}

// mayEndWithPathPlace is a fast O(1) precheck for pathPlace, whose matches
// always end in an ASCII digit, ':', or ')'.
func mayEndWithPathPlace(s string) bool {
	if len(s) == 0 {
		return false
	}
	c := s[len(s)-1]
	return isDigit(c) || c == ':' || c == ')'
}

func hasPathPlace(s string) bool { return mayEndWithPathPlace(s) && pathPlace.MatchString(s) }

func findPathPlace(s string) []int {
	if !mayEndWithPathPlace(s) {
		return nil
	}
	return pathPlace.FindStringSubmatchIndex(s)
}

// pathOf returns the path a token of pathToken, or a quoted run, prints,
// and the bytes of the token it shows in, a up to b, or "".
func pathOf(tok string) (path string, a, b int) {
	a, b = 0, len(tok)
	quoted := tok[0] == '"' || tok[0] == '\''
	if !quoted {
		// Brackets and emphasis around a path are not part of it, nor is
		// the call a path is the argument of, as write(notes.md); a bracket
		// the path opens is, as icon_(copy).png.
		a = len(tok) - len(strings.TrimLeft(tok, "([{*"))
		// The name of an option or a variable the path is the value of,
		// as --out=build/app.js or PATH=/usr/bin, is not part of it.
		if i := strings.IndexByte(tok[a:], '='); i >= 0 && !strings.Contains(tok[a:a+i], "/") {
			a += i + 1
		}
		b = a + len(balanced(tok[a:]))
		if strings.HasSuffix(tok[a:b], ")") && !hasPathPlace(tok[a:b]) {
			if i := opening(tok[a:b]); i > 0 {
				a, b = a+i+1, b-1
			}
		}
		for b > a && strings.IndexByte(",;.!?]", tok[b-1]) >= 0 {
			b--
		}
		if !hasPathPlace(tok[a:b]) {
			b = a + len(trimURL(tok[a:b]))
		}
		if b <= a {
			return "", 0, 0
		}
	}
	name, line, col := tok[a:b], 0, 0
	if loc := findPathPlace(name); loc != nil {
		place := name
		name = place[:loc[0]]
		for i := 2; i < len(loc); i += 4 {
			if loc[i] >= 0 {
				line, _ = strconv.Atoi(place[loc[i]:loc[i+1]])
				if loc[i+2] >= 0 {
					col, _ = strconv.Atoi(place[loc[i+2]:loc[i+3]])
				}
				break
			}
		}
		if strings.HasSuffix(place, ":") {
			b-- // the colon after main.go:12:3: ends a compiler's location
		}
	}
	if quoted {
		name = name[1 : len(name)-1]
	}
	// A path holds a colon only after its drive.
	rest := name
	if hasDrivePrefix(name) {
		rest = name[2:]
	}
	if name == "" || strings.ContainsAny(rest, ":\x00\r\n") ||
		strings.IndexFunc(name, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) < 0 {
		return "", 0, 0
	}
	// Words are not paths: a name without a slash takes a letter, and an
	// extension or a line, so that version 1.2.3 and 12:30 are neither.
	separators := "/"
	if hasWindowsPathPrefix(name) {
		separators = `/\`
	}
	if !strings.ContainsAny(name, separators) {
		dot := strings.LastIndexByte(name, '.')
		if strings.IndexFunc(name, unicode.IsLetter) < 0 || line == 0 && (dot < 0 || dot == len(name)-1) {
			return "", 0, 0
		}
	}
	path = name
	if line > 0 {
		path += ":" + strconv.Itoa(line)
		if col > 0 {
			path += ":" + strconv.Itoa(col)
		}
	}
	return path, a, b
}

// balanced returns s up to a closing bracket it did not open, as the ) of
// "(image.png)已保存".
func balanced(s string) string {
	var depth [3]int
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth[0]++
		case '[':
			depth[1]++
		case '{':
			depth[2]++
		case ')':
			if depth[0] == 0 {
				return s[:i]
			}
			depth[0]--
		case ']':
			if depth[1] == 0 {
				return s[:i]
			}
			depth[1]--
		case '}':
			if depth[2] == 0 {
				return s[:i]
			}
			depth[2]--
		}
	}
	return s
}

// opening returns the index of the ( that opens the ) s ends with, or -1.
func opening(s string) int {
	depth := 0
	for i := len(s) - 1; i >= 0; i-- {
		switch s[i] {
		case ')':
			depth++
		case '(':
			if depth--; depth == 0 {
				return i
			}
		}
	}
	return -1
}

// urlAt returns the URL of text, a row whose runes are in columns cols, at
// column col, and the columns it spans, x0 up to x1, or "".
func urlAt(text []rune, cols []int, col int) (url string, x0, x1 int) {
	if len(text) == len(cols) && (len(cols) == 0 || col < cols[0] || col > cols[len(cols)-1]) {
		return "", 0, 0
	}
	i, ok := linkIndex(text, cols, col)
	if !ok {
		return urlAtFull(text, cols, col)
	}
	if !urlRune(text[i]) {
		return "", 0, 0
	}
	a, b := i, i+1
	colon := text[i] == ':'
	// A long token already makes the original regex search efficient; do
	// not add a separate full-run scan before that search.
	lo, hi := max(0, i-64), min(len(text), i+65)
	for a > lo && urlRune(text[a-1]) {
		a--
		colon = colon || text[a] == ':'
	}
	if a == lo && a > 0 && urlRune(text[a-1]) {
		return urlAtFull(text, cols, col)
	}
	for b < hi && urlRune(text[b]) {
		colon = colon || text[b] == ':'
		b++
	}
	if b == hi && b < len(text) && urlRune(text[b]) {
		return urlAtFull(text, cols, col)
	}
	if !colon {
		return "", 0, 0
	}
	seg := string(text[a:b])
	startByte, endByte := findURL(seg)
	if startByte < 0 {
		return "", 0, 0
	}
	u := trimURL(seg[startByte:endByte])
	start, end := a+startByte, a+startByte+len(u)
	if start <= i && i < end {
		return u, cols[start], cols[end-1] + 1
	}
	return "", 0, 0
}

// urlRune matches the ASCII alphabet allowed by urlPattern.
func urlRune(r rune) bool {
	return r > ' ' && r < 0x7f && r != '"' && r != '\'' && r != '<' && r != '>' && r != '`'
}

// findURL returns the first URL match with urlPattern's ASCII semantics.
func findURL(s string) (int, int) {
	for off := 0; off < len(s); {
		i := strings.IndexByte(s[off:], ':')
		if i < 0 {
			break
		}
		i += off
		off = i + 1
		var a, b int
		if strings.HasSuffix(s[:i], "mailto") {
			a, b = i-6, i+1
		} else if i+2 < len(s) && s[i+1:i+3] == "//" {
			switch {
			case strings.HasSuffix(s[:i], "https"):
				a = i - 5
			case strings.HasSuffix(s[:i], "http"), strings.HasSuffix(s[:i], "file"):
				a = i - 4
			case strings.HasSuffix(s[:i], "ftp"):
				a = i - 3
			default:
				continue
			}
			b = i + 3
		} else {
			continue
		}
		if b == len(s) || !urlRune(rune(s[b])) {
			continue
		}
		for b++; b < len(s) && urlRune(rune(s[b])); b++ {
		}
		return a, b
	}
	return -1, -1
}

// urlAtFull preserves match ordering when multiple runes map to one cell
// or the pointer is over a wide cell.
func urlAtFull(text []rune, cols []int, col int) (string, int, int) {
	s := string(text)
	for off := 0; off < len(s); {
		a, b := findURL(s[off:])
		if a < 0 {
			break
		}
		a, b = a+off, b+off
		u := trimURL(s[a:b])
		off = b
		if u == "" {
			continue
		}
		start := utf8.RuneCountInString(s[:a])
		end := start + len(u)
		if start < len(cols) && cols[start] <= col && col <= cols[end-1] {
			return u, cols[start], cols[end-1] + 1
		}
	}
	return "", 0, 0
}

func matchAt(re *regexp.Regexp, text []rune, cols []int, col int) (string, int, int) {
	s := string(text)
	if re == urlPattern && !strings.Contains(s, ":") {
		return "", 0, 0
	}
	for _, m := range re.FindAllStringIndex(s, -1) {
		u := trimURL(s[m[0]:m[1]])
		if u == "" {
			continue
		}
		start := len([]rune(s[:m[0]]))
		// urlPattern matches ASCII only. Other regexps keep their original rune count.
		end := start + len(u)
		if re != urlPattern {
			end = start + len([]rune(u))
		}
		if start < len(cols) && cols[start] <= col && col <= cols[end-1] {
			return u, cols[start], cols[end-1] + 1
		}
	}
	return "", 0, 0
}

// trimURLSuffix marks bytes that may end a sentence rather than a URL.
var trimURLSuffix = [256]bool{'.': true, ',': true, ';': true, ':': true, '!': true, '?': true, ')': true, ']': true, '}': true}

// trimURL trims what likely ends the sentence around a URL rather than the
// URL: punctuation, and closing brackets that the URL did not open.
func trimURL(u string) string {
	for len(u) > 0 && trimURLSuffix[u[len(u)-1]] {
		switch u[len(u)-1] {
		case ')', ']', '}':
			return trimURLBrackets(u)
		}
		u = u[:len(u)-1]
	}
	return u
}

// Count each bracket pair only if it occurs at the end. Counts remain
// valid as trailing punctuation and other pairs are removed.
func trimURLBrackets(u string) string {
	var excess [3]int
	var counted uint8
	for len(u) > 0 {
		last := u[len(u)-1]
		var k int
		switch last {
		case '.', ',', ';', ':', '!', '?':
			u = u[:len(u)-1]
			continue
		case ')':
			k = 0
		case ']':
			k = 1
		case '}':
			k = 2
		default:
			return u
		}
		bit := uint8(1) << k
		if counted&bit == 0 {
			excess[k] = strings.Count(u, ")]}"[k:k+1]) - strings.Count(u, "([{"[k:k+1])
			counted |= bit
		}
		if excess[k] <= 0 {
			return u
		}
		excess[k]--
		u = u[:len(u)-1]
	}
	return u
}
