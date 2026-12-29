package editor

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// Reference each bracket independently, as the small-batch path does.
func referenceCodeBrackets(oldLine string, oldToks []Token, newLine string, newToks []Token, a, z, n int, opens, closes string) bool {
	isBracket := func(c byte) bool { return indexByte(opens, c) >= 0 || indexByte(closes, c) >= 0 }
	for i := range len(oldLine) {
		if !isBracket(oldLine[i]) {
			continue
		}
		before := bracketToken(kindAt(oldToks, i))
		switch {
		case i < a:
			if before != bracketToken(kindAt(newToks, i)) {
				return false
			}
		case i < z:
			if before {
				return false
			}
		default:
			if before != bracketToken(kindAt(newToks, i+n-z)) {
				return false
			}
		}
	}
	for i := a; i < n; i++ {
		if isBracket(newLine[i]) && bracketToken(kindAt(newToks, i)) {
			return false
		}
	}
	return true
}

func TestSameLineCodeBracketsMany(t *testing.T) {
	lang := LanguageNamed("javascript")
	// Both long code and quoted bracket runs, edits at every boundary.
	prefix := strings.Repeat(`f(42, "[x]"); `, 80)
	text := prefix + `call("(foo)", [1,2]); // trailing }`
	for _, e := range []struct {
		a, z int
		rep  string
	}{{0, 0, "//"}, {0, 0, "x"}, {len(prefix), len(prefix), "("}, {len(prefix) + 6, len(prefix) + 6, "["}, {len(prefix) + 7, len(prefix) + 8, ""}, {len(prefix) + 15, len(prefix) + 16, ""}, {len(text), len(text), "x"}, {0, len(text), ""}} {
		newLine := text[:e.a] + e.rep + text[e.z:]
		ot, _ := lang.Tokenizer.Tokenize(text, 0, nil)
		nt, _ := lang.Tokenizer.Tokenize(newLine, 0, nil)
		if len(ot)+len(nt) <= 64 {
			t.Fatal("fixture did not hit dense path")
		}
		oldCopy, newCopy := slices.Clone(ot), slices.Clone(nt)
		want := referenceCodeBrackets(text, ot, newLine, nt, e.a, e.z, e.a+len(e.rep), "([{", ")]}")
		if got := sameLineCodeBrackets(text, ot, newLine, nt, e.a, e.z, e.a+len(e.rep), "([{", ")]}"); got != want {
			t.Fatalf("edit %v: got %v want %v", e, got, want)
		}
		if !slices.Equal(ot, oldCopy) || !slices.Equal(nt, newCopy) {
			t.Fatal("mutated token storage")
		}
	}
}

func TestSameLineCodeBracketsManyDifferential(t *testing.T) {
	r := rand.New(rand.NewPCG(123, 987))
	alphabet := []byte("abc {}[]()\"'/*xyz\xff\x00\t")
	gen := func(n int) string {
		b := make([]byte, n)
		for i := range b {
			b[i] = alphabet[r.IntN(len(alphabet))]
		}
		return string(b)
	}
	for i := range 5000 {
		oldLine := gen(r.IntN(500))
		a := r.IntN(len(oldLine) + 1)
		z := a + r.IntN(len(oldLine)-a+1)
		rep := gen(r.IntN(40))
		newLine := oldLine[:a] + rep + oldLine[z:]
		tokens := func(s string) []Token {
			ts := make([]Token, 40+r.IntN(100))
			end := 0
			for j := range ts {
				if i%3 == 0 {
					end = r.IntN(len(s) + 3)
				} else {
					end += r.IntN(8)
				}
				ts[j] = Token{End: end, Kind: TokenKind(r.IntN(int(tokenKinds)))}
			}
			return ts
		}
		ot, nt := tokens(oldLine), tokens(newLine)
		if i%3 == 1 {
			lang := LanguageNamed("javascript")
			ot, _ = lang.Tokenizer.Tokenize(oldLine, 0, nil)
			nt, _ = lang.Tokenizer.Tokenize(newLine, 0, nil)
		}
		opens, closes := "([{", ")]}"
		if i%3 == 2 {
			opens, closes = "(\xff", ")\x00"
		}
		want := referenceCodeBrackets(oldLine, ot, newLine, nt, a, z, a+len(rep), opens, closes)
		if got := sameLineCodeBracketsMany(oldLine, ot, newLine, nt, a, z, a+len(rep), opens, closes); got != want {
			t.Fatalf("case %d: got %v want %v", i, got, want)
		}
		if got := sameLineCodeBrackets(oldLine, ot, newLine, nt, a, z, a+len(rep), opens, closes); got != want {
			t.Fatalf("dispatch case %d: got %v want %v", i, got, want)
		}
	}
}
