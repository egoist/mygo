package terminal

import (
	"fmt"
	"strings"
	"testing"
)

func TestProgress(t *testing.T) {
	loadLib(t)
	term, err := New(Options{Conn: newPipe()})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	term.Feed([]byte("\x1b]9;a notification\a"))
	if got, ok := term.Progress(); ok {
		t.Fatalf("progress without a report: %+v", got)
	}
	for _, c := range []struct {
		body string
		want Progress
	}{
		{"4;1;42", Progress{ProgressNormal, 42, true}},
		{"4;1;-1", Progress{State: ProgressNormal}},
		{"4;2", Progress{State: ProgressError}},
		{"4;3", Progress{State: ProgressIndeterminate}},
		{"4;3;", Progress{State: ProgressIndeterminate}},
		{"4;4", Progress{State: ProgressPaused}},
		{"4;0;0", Progress{}},
		{"4;0;", Progress{}},
	} {
		for _, end := range []string{"\a", "\x1b\\"} {
			term.Feed([]byte("\x1b]9;" + c.body + end))
			if got, ok := term.Progress(); !ok || got != c.want {
				t.Errorf("%q: %+v, %v, want %+v", c.body, got, ok, c.want)
			}
		}
	}
}

func TestScreenTextWhileScrolledBack(t *testing.T) {
	loadLib(t)
	term, err := New(Options{Conn: newPipe()})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	for i := range 100 {
		term.Feed(fmt.Appendf(nil, "line %d\r\n", i))
	}
	_, rows := term.Size()
	term.ScrollToRow(0)
	if got := strings.TrimRight(term.RowText(0), " "); got != "line 0" {
		t.Fatalf("shown first: %q", got)
	}
	lines := strings.Split(term.ScreenText(), "\n")
	if len(lines) != rows-1 || lines[0] != fmt.Sprintf("line %d", 101-rows) || lines[rows-2] != "line 99" {
		t.Fatalf("the screen: %q", lines)
	}
	if term.Viewport().AtBottom {
		t.Error("reading the screen scrolled the terminal")
	}
}

// ScreenText gives what the rows do one by one.
func TestScreenTextIsItsRows(t *testing.T) {
	loadLib(t)
	term, err := New(Options{Conn: newPipe()})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	cols, rows := term.Size()
	for name, output := range map[string]string{
		"blank":   "",
		"gaps":    "\r\n\r\n  indented\r\n\r\nafter a gap  \r\n\r\n",
		"wide":    "\u4f60\u597d \u280b work \U0001F600 e\u0301 \u2502 x\r\n",
		"wrapped": strings.Repeat("x", cols+5) + "\r\n",
		"apart":   "a\x1b[10;20Hb\x1b[31mred\x1b[0m",
		"full":    "\x1b[?1049h\x1b[2J\x1b[5;3H\u256d\u2500\u2500\u256e\x1b[24;1Hlast",
	} {
		term.Feed([]byte("\x1bc" + output))
		want := make([]string, rows)
		for y := range want {
			want[y] = strings.TrimRight(term.RowText(y), " ")
		}
		if got := term.ScreenText(); got != strings.TrimRight(strings.Join(want, "\n"), "\n") {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}

func BenchmarkScreenText(b *testing.B) {
	term, err := New(Options{Conn: newPipe()})
	if err != nil {
		b.Fatal(err)
	}
	defer term.Close()
	for range 60 {
		term.Feed([]byte(strings.Repeat("abc \u280b de ", 7) + "\r\n"))
	}
	for b.Loop() {
		term.ScreenText()
	}
}
