package terminal

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/internal/wait"
	"github.com/egoist/mygo/ui"
)

// A server's terminal has no View, but applications must still be able
// to query the colors configured for it.
func TestHeadlessThemeQueries(t *testing.T) {
	loadLib(t)
	for _, tc := range []struct {
		name  string
		theme *Theme
		mode  int
	}{
		{"light", LightTheme(), 2},
		{"dark", DarkTheme(), 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newPipe()
			term, err := New(Options{Conn: p, Theme: tc.theme})
			if err != nil {
				t.Fatal(err)
			}
			defer term.Close()
			term.Feed([]byte("\x1b]10;?\x1b\\\x1b]11;?\x1b\\\x1b[?996n"))
			got := p.take(term)
			for _, color := range []struct {
				index   int
				r, g, b uint8
			}{
				{10, tc.theme.Foreground.R, tc.theme.Foreground.G, tc.theme.Foreground.B},
				{11, tc.theme.Background.R, tc.theme.Background.G, tc.theme.Background.B},
			} {
				want := fmt.Sprintf("\x1b]%d;rgb:%04x/%04x/%04x\x1b\\", color.index,
					uint16(color.r)*257, uint16(color.g)*257, uint16(color.b)*257)
				if !strings.Contains(got, want) {
					t.Errorf("query OSC %d: got %q, want %q", color.index, got, want)
				}
			}
			if want := fmt.Sprintf("\x1b[?997;%dn", tc.mode); !strings.Contains(got, want) {
				t.Errorf("scheme query: got %q, want %q", got, want)
			}
		})
	}
}

func TestHeadlessAppearanceChanges(t *testing.T) {
	loadLib(t)
	p := newPipe()
	term, err := New(Options{Conn: p, Theme: LightTheme()})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	// Applications that did not subscribe must receive no unsolicited
	// input. Once subscribed, each preference change produces one report.
	term.UseTheme(DarkTheme())
	if got := p.take(term); got != "" {
		t.Fatalf("unsubscribed application received %q", got)
	}
	term.Feed([]byte("\x1b[?2031h"))
	p.take(term)
	term.UseTheme(LightTheme())
	if got, want := p.take(term), "\x1b[?997;2n"; got != want {
		t.Fatalf("light change = %q, want %q", got, want)
	}
	term.UseTheme(LightTheme())
	if got := p.take(term); got != "" {
		t.Fatalf("unchanged preference sent %q", got)
	}
	term.UseTheme(DarkTheme())
	if got, want := p.take(term), "\x1b[?997;1n"; got != want {
		t.Fatalf("dark change = %q, want %q", got, want)
	}
	term.Feed([]byte("\x1b[?996n"))
	if got, want := p.take(term), "\x1b[?997;1n"; got != want {
		t.Fatalf("query after change = %q, want %q", got, want)
	}
	term.Feed([]byte("\x1b[?2031l"))
	term.UseTheme(LightTheme())
	if got := p.take(term); got != "" {
		t.Fatalf("unsubscribed application received %q", got)
	}
}

// A view takes its window's appearance from the start: a program that
// asked to be told of changes (mode 2031) hears of none as a view shows a
// terminal that was dark in a dark window, the first or another.
func TestViewKeepsAppearance(t *testing.T) {
	loadLib(t)
	p := newPipe()
	term, err := New(Options{Conn: p})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	term.UseTheme(DarkTheme())
	term.Feed([]byte("\x1b[?2031h"))
	p.take(term)
	window := func(dark bool) {
		tt := ui.NewTesterWith(func() { show(term) }, 400, 200, ui.TesterOptions{Dark: dark})
		defer tt.Close()
		for range 4 {
			tt.Frame()
		}
	}
	for _, step := range []struct {
		name string
		dark bool
		want string
	}{
		{"the first window, dark", true, ""},
		{"another dark window", true, ""},
		{"a light window", false, "\x1b[?997;2n"},
		{"another light window", false, ""},
		{"a dark window", true, "\x1b[?997;1n"},
	} {
		window(step.dark)
		if got := p.take(term); got != step.want {
			t.Errorf("%s: the program was told %q, want %q", step.name, got, step.want)
		}
	}
}

// A view inside ui.Themed takes the Themed container's appearance before
// its first paint too, and a Conn with UseTheme is given that theme alone
// rather than the window's first.
func TestViewKeepsThemedAppearance(t *testing.T) {
	loadLib(t)
	for _, tc := range []struct {
		name       string
		windowDark bool
		scoped     *ui.Theme
		initial    *Theme
		wantDark   bool
	}{
		{"dark Themed in light window", false, ui.DarkTheme(), DarkTheme(), true},
		{"light Themed in dark window", true, ui.LightTheme(), LightTheme(), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conn := themePipe{newPipe(), make(chan *Theme, 8)}
			term, err := New(Options{Conn: conn})
			if err != nil {
				t.Fatal(err)
			}
			defer term.Close()
			term.UseTheme(tc.initial)
			term.Feed([]byte("\x1b[?2031h"))
			conn.take(term)
			builds := 0
			tt := ui.NewTesterWith(func() {
				ui.Themed(tc.scoped).Style(fill).Children(func() {
					ui.Dynamic(func() {
						builds++
						show(term)
					})
				})
			}, 400, 200, ui.TesterOptions{Dark: tc.windowDark})
			defer tt.Close()
			for range 4 {
				tt.Frame()
				wait.Until(t, "Conn.UseTheme to settle", func() bool {
					term.connMu.Lock()
					defer term.connMu.Unlock()
					return !term.connBusy && term.themeSent != nil
				})
			}
			if u := tt.Untracked(); len(u) != 0 {
				t.Errorf("untracked reads: %q", u)
			}
			if got := conn.take(term); got != "" {
				t.Errorf("the program was told %q, want %q", got, "")
			}
			var gotThemes []*Theme
			for len(conn.themes) > 0 {
				gotThemes = append(gotThemes, <-conn.themes)
			}
			if len(gotThemes) != 1 || gotThemes[0].dark() != tc.wantDark {
				t.Errorf("Conn.UseTheme calls = %d (first dark=%v), want 1 with dark=%v",
					len(gotThemes), len(gotThemes) > 0 && gotThemes[0].dark(), tc.wantDark)
			}
			// Reading the initial theme in viewOf must not subscribe an
			// enclosing Dynamic to window theme changes.
			tt.SetDark(!tc.windowDark)
			tt.Frame()
			if builds != 1 {
				t.Errorf("Dynamic rebuilt %d times after window theme change, want 1", builds)
			}
		})
	}
}
