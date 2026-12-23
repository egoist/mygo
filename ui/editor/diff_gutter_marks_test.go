package editor

import (
	"bytes"
	"testing"

	"github.com/egoist/mygo/style"
)

// A diff's gutter marks show on their side, and a unified view shows the
// old side's on its rows: an unchanged line's, and a deleted line's in its
// block. A mark's Tooltip is found under the pointer; taken away, the view
// paints as before.
func TestDiffGutterMarks(t *testing.T) {
	const old, nw = "a\ngone\nb\nc\n", "a\nb\nnew\nc\n"
	const tip = "Looks like a secret"
	warn := style.RGB(200, 160, 0)
	for _, layout := range []DiffLayout{DiffSplit, DiffUnified} {
		for _, m := range []DiffGutterMark{
			{DiffNew, GutterMark{Line: 2, Color: warn, Icon: GutterWarning, Tooltip: tip}}, // added
			{DiffNew, GutterMark{Line: 1, Color: warn, Icon: GutterWarning, Tooltip: tip}}, // unchanged
			{DiffOld, GutterMark{Line: 1, Color: warn, Icon: GutterWarning, Tooltip: tip}}, // deleted
			{DiffOld, GutterMark{Line: 2, Color: warn, Icon: GutterWarning, Tooltip: tip}}, // unchanged
		} {
			d := &DiffState{Old: NewBuffer(old), New: NewBuffer(nw), Layout: layout}
			tt := newTester(func() { DiffView(d).Style(fillStyle) }, 600, 300)
			tt.Frame()
			tt.Frame()
			plain := bytes.Clone(tt.Image().Pix)
			gutter := d.eds[1].gutterW
			d.GutterMarks = []DiffGutterMark{m}
			d.Refresh()
			tt.Frame()
			if bytes.Equal(tt.Image().Pix, plain) {
				t.Errorf("layout %v, %+v: the mark shows nothing", layout, m)
			}
			if d.eds[1].gutterW <= gutter {
				t.Errorf("layout %v, %+v: the gutter %v did not widen from %v", layout, m, d.eds[1].gutterW, gutter)
			}
			if layout == DiffSplit && d.eds[0].gutterW != d.eds[1].gutterW {
				t.Errorf("%+v: the sides' gutters differ: %v and %v", m, d.eds[0].gutterW, d.eds[1].gutterW)
			}
			// The editor that shows the line, and where its row is.
			ed := &d.eds[1]
			var y float32
			switch {
			case layout == DiffSplit && m.Side == DiffOld:
				ed = &d.eds[0]
				y = float32(ed.view.heights.geometry(m.Line).rows - ed.scrollY)
			case layout == DiffUnified && m.Side == DiffOld && m.Line == 1:
				// The deleted line, in the block above the new side's line 1.
				y = float32(d.LineTop(DiffOld, 1) - ed.scrollY)
			case layout == DiffUnified && m.Side == DiffOld:
				n, _ := d.model.newLineOf(m.Line)
				y = float32(ed.view.heights.geometry(n).rows - ed.scrollY)
			default:
				y = float32(ed.view.heights.geometry(m.Line).rows - ed.scrollY)
			}
			if got, _ := ed.gutterMarkTip(4, y+ed.view.lineHeight/2); got != tip {
				t.Errorf("layout %v, %+v: the mark's tooltip %q", layout, m, got)
			}
			d.GutterMarks = nil
			d.Refresh()
			tt.Frame()
			if !bytes.Equal(tt.Image().Pix, plain) {
				t.Errorf("layout %v, %+v: the mark stays once taken away", layout, m)
			}
		}
	}
}
