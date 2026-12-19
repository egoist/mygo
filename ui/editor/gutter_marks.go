package editor

import (
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// GutterIcon is the shape of a GutterMark.
type GutterIcon uint8

const (
	// GutterDot is a plain dot, as of a breakpoint.
	GutterDot GutterIcon = iota
	// GutterError is a disc with a cross, as of an error.
	GutterError
	// GutterWarning is a triangle with an exclamation mark.
	GutterWarning
	// GutterInfo is a disc with an i, as of information.
	GutterInfo
	// GutterBookmark is a ribbon, as of a bookmark. It shares the icon
	// column with the others: beside one on its line it is a small dot.
	GutterBookmark
)

// gutterTipDelay is how long the pointer rests on a mark before its tooltip shows.
const gutterTipDelay = 350 * time.Millisecond

// markKinds reports whether the gutter has bookmarks (or room kept for them)
// and icons of the other kinds.
func (ed *editor) markKinds() (bookmark, other bool) {
	bookmark = ed.o.bookmarkColumn
	for _, m := range ed.o.gutterMarks {
		switch m.Icon {
		case GutterDot:
		case GutterBookmark:
			bookmark = true
		default:
			other = true
		}
	}
	return bookmark, other
}

// markWidth is the width of the gutter's icon column: a little under a line
// tall, as the icons are, wider when a bookmark can sit beside another icon.
func (ed *editor) markWidth() float32 {
	bookmark, other := ed.markKinds()
	switch {
	case bookmark && other:
		return ed.view.lineHeight * 1.05
	case bookmark || other:
		return ed.view.lineHeight * 0.85
	}
	return 0
}

// bookmarkDotZone is where, from the left of the icon column, a bookmark that
// shares its line with another icon is drawn and answers the pointer.
func (ed *editor) bookmarkDotZone() (from, size float32) {
	lh := ed.view.lineHeight
	return lh * 0.70, lh * 0.24
}

// lineHasIconAndBookmark reports whether line has a bookmark and another icon.
func (ed *editor) lineHasIconAndBookmark(line int) bool {
	var icon, bookmark bool
	for _, m := range ed.o.gutterMarks {
		if m.Line != line {
			continue
		}
		switch m.Icon {
		case GutterBookmark:
			bookmark = true
		case GutterDot:
		default:
			icon = true
		}
	}
	return icon && bookmark
}

// markHintLine reports whether line shows the faint bookmark the gutter offers:
// the pointer is in the gutter on it, and it has no bookmark.
func (ed *editor) markHintLine(line int) bool {
	if ed.o.markHint.A == 0 || !ed.pointerIn || ed.pointer.X >= ed.gutterW || ed.hoverLine != line {
		return false
	}
	for _, m := range ed.o.gutterMarks {
		if m.Line == line && m.Icon == GutterBookmark {
			return false
		}
	}
	return true
}

// lightTheme reports whether the window's theme is a light one.
func (ed *editor) lightTheme() bool { return ed.uiTheme != nil && !ed.uiTheme.Dark }

// paintGutterMark draws a mark in the gutter at x, in the row at y that is lh
// high: a dot, or an icon with its glyph in white (dark on a dark theme's
// pale warning).
func paintGutterMark(p *ui.Painter, m GutterMark, x, y, lh float32, light bool) {
	if m.Icon == GutterDot {
		d := lh * 0.45
		p.Fill(ui.Rect{X: x, Y: y + (lh-d)/2, W: d, H: d}, m.Color, d/2)
		return
	}
	d := lh * 0.66
	top := y + (lh-d)/2
	cx, cy := x+d/2, top+d/2
	dark := style.RGBA(0, 0, 0, 0.78)
	if light {
		// The warning's amber is deep on a light theme: a dark mark would vanish in it.
		dark = style.RGBA(255, 255, 255, 0.96)
	}
	white := style.RGBA(255, 255, 255, 0.96)
	stroke := max(d*0.12, 1.3)
	switch m.Icon {
	case GutterBookmark:
		w := d * 0.62
		left := x + (d-w)/2
		ribbon := ui.Path{}
		ribbon.MoveTo(left, top).LineTo(left+w, top).LineTo(left+w, top+d).LineTo(cx, top+d*0.74).LineTo(left, top+d).Close()
		p.FillPath(&ribbon, m.Color)
	case GutterWarning:
		fillTriangle(p, ui.Point{X: cx, Y: top}, ui.Point{X: x + d, Y: top + d*0.92}, ui.Point{X: x, Y: top + d*0.92}, m.Color)
		p.Line(cx, top+d*0.32, cx, top+d*0.60, stroke, dark)
		p.Fill(ui.Rect{X: cx - stroke/2, Y: top + d*0.68, W: stroke, H: stroke}, dark, stroke/2)
	case GutterError:
		p.Fill(ui.Rect{X: x, Y: top, W: d, H: d}, m.Color, d/2)
		k := d * 0.21
		fillSegment(p, ui.Point{X: cx - k, Y: cy - k}, ui.Point{X: cx + k, Y: cy + k}, stroke, white)
		fillSegment(p, ui.Point{X: cx - k, Y: cy + k}, ui.Point{X: cx + k, Y: cy - k}, stroke, white)
	default:
		p.Fill(ui.Rect{X: x, Y: top, W: d, H: d}, m.Color, d/2)
		p.Fill(ui.Rect{X: cx - stroke/2, Y: top + d*0.20, W: stroke, H: stroke}, white, stroke/2)
		p.Line(cx, top+d*0.42, cx, top+d*0.78, stroke, white)
	}
}

// fillSegment fills a straight stroke of the given width from a to b as a
// polygon, so a slanted one is as solid as an upright one.
func fillSegment(p *ui.Painter, a, b ui.Point, width float32, col style.Color) {
	dx, dy := b.X-a.X, b.Y-a.Y
	length := float32(math.Hypot(float64(dx), float64(dy)))
	if length == 0 {
		return
	}
	nx, ny := -dy/length*width/2, dx/length*width/2
	var path ui.Path
	path.MoveTo(a.X+nx, a.Y+ny).LineTo(b.X+nx, b.Y+ny).LineTo(b.X-nx, b.Y-ny).LineTo(a.X-nx, a.Y-ny).Close()
	p.FillPath(&path, col)
}

// gutterMarkTip is the tooltip of the mark under x, y, and where its card goes.
func (ed *editor) gutterMarkTip(x, y float32) string {
	if len(ed.o.gutterMarks) == 0 || x < 0 || x > 3+ed.markWidth()+6 {
		return ""
	}
	_, cy := ed.toContent(x, y)
	line := ed.view.heights.lineAt(cy)
	geometry := ed.view.heights.geometry(line)
	if cy < geometry.rows || cy >= geometry.below {
		return ""
	}
	both := ed.lineHasIconAndBookmark(line)
	onDot := false
	if both {
		from, _ := ed.bookmarkDotZone()
		onDot = x >= 3+from-2
	}
	for _, m := range ed.o.gutterMarks {
		if m.Line == line && m.Tooltip != "" && (!both || onDot == (m.Icon == GutterBookmark)) {
			ed.gutterTipX = 3 + ed.view.lineHeight*0.3
			ed.gutterTipRow = float32(geometry.rows - ed.scrollY)
			return m.Tooltip
		}
	}
	return ""
}

// hoverGutterMark follows the pointer over the gutter's marks: the tooltip of
// the one it rests on shows after gutterTipDelay. It reports a change.
func (ed *editor) hoverGutterMark(x, y float32) bool {
	tip := ed.gutterMarkTip(x, y)
	if tip == ed.gutterTip {
		return false
	}
	ed.gutterTip, ed.gutterTipSince = tip, ed.now()
	if tip != "" && ed.c != nil {
		ed.c.After(gutterTipDelay, ed.update)
	}
	return true
}

// gutterTipDue reports whether the tooltip shows now.
func (ed *editor) gutterTipDue() bool {
	return ed.gutterTip != "" && ed.pointerIn && ed.now().Sub(ed.gutterTipSince) >= gutterTipDelay
}

// paintGutterTip draws the tooltip of the mark under the resting pointer in a
// small card above its line, or below it at the top. Long lines wrap so the
// card never runs past the editor.
func (ed *editor) paintGutterTip(p *ui.Painter, r ui.Rect) {
	if !ed.gutterTipDue() {
		return
	}
	v := &ed.view
	const padX, padY, gap = float32(9), float32(5), float32(4)
	maxText := max(min(float32(480), r.W-2*gap-2*padX), 80)
	measure := func(text string) float32 { return v.shaped.get(text, v.style).Width }
	var lines []string
	for line := range strings.SplitSeq(ed.gutterTip, "\n") {
		lines = append(lines, wrapTipLine(line, maxText, measure)...)
	}
	var textW float32
	for _, line := range lines {
		textW = max(textW, measure(line))
	}
	w, h := textW+padX*2, v.lineHeight*float32(len(lines))+padY*2
	x := min(max(r.X+ed.gutterTipX-w/2, r.X+gap), r.X+r.W-w-gap)
	y := r.Y + ed.gutterTipRow - h - gap
	if y < r.Y+gap {
		y = r.Y + ed.gutterTipRow + v.lineHeight + gap
	}
	card := ui.Rect{X: x, Y: y, W: w, H: h}
	p.Fill(card, ed.theme.Background, 5)
	p.Border(card, ed.theme.StickyBorder, 1, 5)
	for i, line := range lines {
		l := v.shaped.get(line, v.style)
		row := rowLayout{pieces: []rowPiece{{to: len(line), l: l, ascii: false, width: l.Width}}, to: len(line)}
		var cc runColors
		v.paintRow(p, &lineLayout{disp: line}, &row, x+padX, y+padY+v.lineHeight*float32(i), -1e9, 2e9, &cc,
			func(int, style.Color) style.Color { return ed.theme.Text })
	}
}

// wrapTipLine breaks a line at spaces so each piece is no wider than max, and
// inside a word that is wider on its own.
func wrapTipLine(line string, max float32, measure func(string) float32) []string {
	if line == "" || measure(line) <= max {
		return []string{line}
	}
	var out []string
	current := ""
	flush := func() {
		if current != "" {
			out = append(out, current)
			current = ""
		}
	}
	for word := range strings.FieldsSeq(line) {
		candidate := word
		if current != "" {
			candidate = current + " " + word
		}
		if measure(candidate) <= max {
			current = candidate
			continue
		}
		flush()
		for measure(word) > max {
			cut := 0
			for i := range word {
				if i > 0 && measure(word[:i]) > max {
					break
				}
				cut = i
			}
			if cut == 0 {
				cut = len(word)
				for i := range word {
					if i > 0 {
						cut = i
						break
					}
				}
			}
			out = append(out, word[:cut])
			word = word[cut:]
		}
		current = word
	}
	flush()
	return out
}
