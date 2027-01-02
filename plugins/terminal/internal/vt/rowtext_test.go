package vt

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"unsafe"
)

func (t *Terminal) rowTextReference(y int) (text []rune, cols []int) {
	c, _ := t.Size()
	var buf [16]uint32
	for x := range c {
		ref, found := t.CellAt(x, y)
		if !found {
			break
		}
		var raw uint64
		if ok(call(fnGridRefCell, uintptr(unsafe.Pointer(&ref)), uintptr(unsafe.Pointer(&raw)))) {
			if w := Wide(cell.wide.of(raw)); w == SpacerTail || w == SpacerHead {
				continue
			}
		}
		var n uintptr
		if !ok(call(fnGridRefGraphemes, uintptr(unsafe.Pointer(&ref)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&n)))) || n == 0 {
			text, cols = append(text, ' '), append(cols, x)
			continue
		}
		for _, r := range buf[:n] {
			text, cols = append(text, rune(r)), append(cols, x)
		}
	}
	return text, cols
}

func TestRowTextReference(t *testing.T) {
	loadLib(t)
	term, e := NewTerminal(80, 12, Effects{})
	if e != nil {
		t.Fatal(e)
	}
	defer term.Free()
	check := func() {
		_, rows := term.Size()
		for y := -1; y <= rows; y++ {
			a, b := term.rowTextReference(y)
			x, z := term.RowText(y)
			if !slices.Equal(a, x) || !slices.Equal(b, z) || (a == nil) != (x == nil) || (b == nil) != (z == nil) {
				t.Fatalf("row %d %q/%v != %q/%v", y, string(a), b, string(x), z)
			}
		}
	}
	check()
	for _, s := range []string{"hello world\r\n", "中😀 á 👩‍💻 ⚠️\r\n", "\x1b[41m    \x1b[0m\r\n", "\x1b[48;2;12;34;56m    \x1b[0m\r\n", "\x1b[0;31mstyled\x1b[0m\r\n", "\x1b]8;;https://x.org\x1b\\url\x1b]8;;\x1b\\\r\n", strings.Repeat("a", 79) + "中\r\n", strings.Repeat("á", 100) + "\r\n", "a" + strings.Repeat("́", 20) + "\r\n", "\xff\x00abc\r\n", "\x1b[2J", "\x1b[?1049hALT 中文\r\n", "\x1b[?1049l"} {
		term.Write([]byte(s))
		check()
	}
	r := rand.New(rand.NewPCG(231, 432))
	tokens := []string{"a", "中", "🙂", "👩‍💻", "á", "⚠️", " ", "\r\n", "\t", "\b", "\xff", "\x1b[0m", "\x1b[44m", "\x1b[2K", "\x1b[1A", "\x1b[1B", "\x1b[2D", "\x1b[2C"}
	for i := range 300 {
		var b strings.Builder
		for range 50 {
			b.WriteString(tokens[r.IntN(len(tokens))])
		}
		term.Write([]byte(b.String()))
		if i%17 == 0 {
			term.ScrollToTop()
		}
		if i%11 == 0 {
			term.ScrollToBottom()
		}
		if i%19 == 0 {
			if err := term.Resize(20+r.IntN(100), 5+r.IntN(15), 8, 16); err != nil {
				t.Fatal(err)
			}
		}
		check()
	}
}
