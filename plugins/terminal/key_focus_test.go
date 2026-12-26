package terminal

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// A key whose OnKey moves the focus away leaves nothing behind: the first text
// an input method commits after the focus is back is typed.
func TestOnKeyMovingTheFocusKeepsTheNextText(t *testing.T) {
	loadLib(t)
	conn := newPipe()
	var other, pane ui.Element
	term, err := New(Options{Conn: conn, OnKey: func(mods ui.Modifiers, key ui.Key) bool {
		if mods == ui.Ctrl && key == ui.KeyX {
			other.Focus()
			return true
		}
		return false
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	text := ui.NewSignal("")
	tt := newTester(func() {
		ui.TextInput(text).Ref(&other)
		View(term).Ref(&pane)
	}, 400, 200)
	tt.Frame()
	pane.Focus()
	tt.Frame()
	tt.Key(ui.Ctrl, ui.KeyX)
	tt.Frame()
	pane.Focus()
	tt.Frame()
	tt.Type("你好")
	tt.Frame()
	if got := conn.take(term); got != "你好" {
		t.Errorf("sent %q, want the text", got)
	}
}
