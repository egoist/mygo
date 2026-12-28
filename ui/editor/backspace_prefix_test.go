package editor

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/internal/rope"
)

// Only leading ASCII spaces count as indentation. Several carets can
// share the same indentation scan, including after a rope chunk boundary.
func TestBackspaceSharedIndentation(t *testing.T) {
	for _, tc := range []struct {
		text, want string
		indent     IndentStyle
	}{
		{"    |    |x |y", "|x|y", IndentSpaces},
		{"  |  x |y\n    |z", "|  x|y\n|z", IndentSpaces},
		{"\t   |x  |y", "\t  |x |y", IndentSpaces},
		{"    |x |y", "   |x|y", IndentTabs},
		{"a\u0301|  |b", "a| |b", IndentSpaces},
	} {
		ct := newEditorTest(t, "", tc.text)
		ct.st.Indent, ct.st.TabSize = tc.indent, 4
		ct.tt.Frame()
		ct.run(Backspace)
		ct.want(tc.want)
		ct.run(Undo)
		ct.want(tc.text)
	}
	const n = 2 * rope.ChunkBytes
	src := strings.Repeat(" ", n) + "x y"
	st := &State{Buffer: NewBuffer(src), Indent: IndentSpaces, TabSize: 4}
	st.SetSelections(Selection{4, 4}, Selection{n, n}, Selection{n + 2, n + 2})
	if !st.Run(Backspace) || st.Buffer.String() != strings.Repeat(" ", n-8)+"xy" {
		t.Fatal("backspace across rope chunks did not keep indentation and ordinary deletion distinct")
	}
	if !st.Run(Undo) || st.Buffer.String() != src {
		t.Fatal("undo did not restore the original text")
	}
}

func TestBackspaceManyAutoPairs(t *testing.T) {
	ct := newEditorTest(t, "go", "a|\nb|\nc|")
	ct.typ("(")
	ct.want("a(|)\nb(|)\nc(|)")
	ct.run(Backspace)
	ct.want("a|\nb|\nc|")
}
