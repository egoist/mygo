package terminal

import (
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"
)

func TestURLScanner(t *testing.T) {
	r := rand.New(rand.NewPCG(215, 782))
	parts := []string{"http:", "http://", "https://", "FTP://", "ftp://", "file://", "mailto:", "mailto", ":", "//", "/", "!", "?", "..", ")", "]", "}", "a", "A", "0", " ", "\t", "\v", "\x00", "\x7f", "\xff", "中", "\u0301", "🧪", "<", ">", "'", "\"", "`", "abcdef", "ftp", "https", "file"}
	check := func(s string) {
		var got [][]int
		for off := 0; off < len(s); {
			a, b := findURL(s[off:])
			if a < 0 {
				break
			}
			got = append(got, []int{a + off, b + off})
			off += b
		}
		want := urlPattern.FindAllStringIndex(s, -1)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%q: %v vs %v", s, got, want)
		}
	}
	for _, scheme := range []string{"http://", "https://", "ftp://", "file://", "mailto:"} {
		for b := range 256 {
			check(scheme + string([]byte{byte(b)}) + "a " + scheme + "b")
		}
	}
	for range 200000 {
		var b strings.Builder
		for n := 1 + r.IntN(30); n > 0; n-- {
			b.WriteString(parts[r.IntN(len(parts))])
		}
		check(b.String())
	}
}
