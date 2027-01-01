package terminal

import (
	"regexp"
	"strings"
	"testing"
)

func TestLinkAmbiguousColumns(t *testing.T) {
	cases := []struct {
		row       string
		col       int
		duplicate bool
		path      bool
		want      string
		a, b      int
	}{
		{"https://x.org/a\u0301", 14, true, false, "https://x.org/a", 0, 15},
		{"https://x.org/a\uFE0F", 14, true, false, "https://x.org/a", 0, 15},
		{"\"word-\"/tmp/my file.txt\"", 17, false, true, "/tmp/my file.txt", 6, 24},
		{"\"word-\"/tmp/my file.txt\":12", 25, false, true, "/tmp/my file.txt:12", 6, 27},
		{"中/foo.go", 1, false, true, "中/foo.go", 0, 9},
	}
	for _, c := range cases {
		text := []rune(c.row)
		cols := make([]int, len(text))
		for i := range cols {
			cols[i] = i
			if strings.HasPrefix(c.row, "中") && i > 0 {
				cols[i]++
			}
		}
		if c.duplicate {
			cols[len(cols)-1] = cols[len(cols)-2]
		}
		f := urlAt
		if c.path {
			f = pathAt
		}
		got, a, b := f(text, cols, c.col)
		if got != c.want || a != c.a || b != c.b {
			t.Errorf("%q col %d: got %q [%d,%d), want %q [%d,%d)", c.row, c.col, got, a, b, c.want, c.a, c.b)
		}
	}
}

func TestLinkMatchAtAnchors(t *testing.T) {
	r := regexp.MustCompile("a|^b")
	if got, _, _ := matchAt(r, []rune("ab"), []int{0, 1}, 1); got != "" {
		t.Fatalf("matched anchored suffix: %q", got)
	}
}

func TestTrimURLRepeatedClosers(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"https://x.org/a" + strings.Repeat(")", 4096), "https://x.org/a"},
		{"https://x.org/a" + strings.Repeat(")]}.", 1024), "https://x.org/a"},
		{"https://x.org/a_(b)", "https://x.org/a_(b)"},
		{"https://x.org/a_(b))]..", "https://x.org/a_(b)"},
		{"https://x.org/" + strings.Repeat("a", 4096) + "(b)", "https://x.org/" + strings.Repeat("a", 4096) + "(b)"},
	} {
		if got := trimURL(c.in); got != c.want {
			t.Errorf("trimURL returned %q, want %q", got, c.want)
		}
	}
}
