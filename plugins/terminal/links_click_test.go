package terminal

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestCommandClickAmbiguousLinks(t *testing.T) {
	loadLib(t)
	for _, c := range []struct {
		name, row, want string
		col             int
	}{
		{"CombiningURL", "https://x.org/a\u0301", "https://x.org/a", 14},
		{"QuotedPath", `"word-"/tmp/my file.txt"`, "/tmp/my file.txt", 17},
	} {
		t.Run(c.name, func(t *testing.T) {
			var links []string
			term, err := New(Options{Conn: newPipe(), OpenLink: func(s string) bool { links = append(links, s); return true }})
			if err != nil {
				t.Fatal(err)
			}
			defer term.Close()
			term.Feed([]byte(c.row))
			tt := newTester(func() { show(term) }, 800, 200)
			tt.Frame()
			x, y := cellCenter(term, c.col, 0)
			tt.ClickAtWith(ui.Cmd, x, y)
			if len(links) != 1 || links[0] != c.want {
				t.Errorf("expected %q, got %q", c.want, links)
			}
		})
	}
}
