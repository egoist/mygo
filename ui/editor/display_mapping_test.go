package editor

import (
	"strings"
	"testing"
)

// The caret's after position can be before its before position at a suffix
// hint. Seeking the segments must still visit the previous run's end.
func TestDisplayMappingAtGhostHint(t *testing.T) {
	for _, suffix := range []string{"", strings.Repeat("\tc", 20)} {
		l := lineLayout{text: "ab" + suffix}
		v := view{tabSize: 4, inlays: []inlay{{at: 1, text: "+", suffix: true}}}
		v.display(&l)
		if suffix != "" && len(l.segs) <= 16 {
			t.Fatal("fixture did not exercise indexed mapping")
		}
		if before, after := l.toDisp(1, false), l.toDisp(1, true); before != 2 || after != 1 {
			t.Fatalf("ghost boundary: before %d, after %d; want 2, 1", before, after)
		}
		for _, c := range []struct{ a, b, da, db int }{{0, 1, 0, 1}, {1, 2, 2, 3}, {0, 2, 0, 3}} {
			if a, b := l.dispSpan(c.a, c.b); a != c.da || b != c.db {
				t.Fatalf("range %d..%d: got %d..%d, want %d..%d", c.a, c.b, a, b, c.da, c.db)
			}
		}
	}
}
