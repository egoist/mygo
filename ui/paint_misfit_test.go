package ui

import (
	"testing"

	"github.com/egoist/mygo/style"
)

// TestPaintMisfitPaintsWhole: a scene painted from the last one whose
// glyph ops point past its glyphs, as a node copied with a glyph range
// that no longer holds all its ops' glyphs makes, is painted again whole,
// so the renderers never read past the scene's lists.
func TestPaintMisfitPaintsWhole(t *testing.T) {
	dark := NewSignal(false)
	tt := NewTester(func() {
		Column().Children(func() {
			Box().Style(style.Width(80), style.Height(20), style.Background(func() style.Color {
				if dark.Get() {
					return style.Hex("#000000")
				}
				return style.Hex("#ffffff")
			}))
			Text("The last text paints the last glyphs")
		})
	}, 400, 200)
	tt.Frame()
	if bad := sceneMisfit(tt.scene()); bad != "" {
		t.Fatalf("the first scene does not fit: %s", bad)
	}
	// The text's range of glyphs, short of its last glyph, as a range
	// gone stale would be.
	var text *node
	for i := range tt.e.nodes {
		if n := &tt.e.nodes[i]; n.kind == kindText && n.painted && n.glN > 1 {
			text = n
		}
	}
	if text == nil {
		t.Fatal("no text painted with glyphs")
	}
	text.glN--
	// The box changes: the next scene is painted from the last one, the
	// text copied from it.
	dark.Set(true)
	tt.Frame()
	s := tt.scene()
	if bad := sceneMisfit(s); bad != "" {
		t.Fatalf("the scene painted from the last one does not fit: %s", bad)
	}
	if s.KeptFrom != 0 {
		t.Errorf("the scene was kept from the last one (%d), not painted whole", s.KeptFrom)
	}
}
