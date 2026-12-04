package ui

import (
	"unicode/utf8"

	"github.com/egoist/mygo/style"
)

// setScroll scrolls a text area's text to y, kept as the paragraph at the
// top of the view and how far into it the view starts.
func (ed *textEdit) setScroll(y float32) {
	ed.top = ed.paraAt(y)
	ed.topOff = y - ed.paraTop(ed.top)
	ed.scrollY = y
}

// layVisible lays out the paragraphs of a text area in a view h high,
// from the one at its top, and sets scrollY from where that one is now.
func (ed *textEdit) layVisible(h float32) {
	ed.top = max(0, min(ed.top, len(ed.paras)-1))
	y := -ed.topOff
	for k := ed.top; k < len(ed.paras) && y <= h; k++ {
		ed.layoutOf(k)
		y += ed.paras[k].h
	}
	ed.scrollY = ed.paraTop(ed.top) + ed.topOff
}

// scrollBy scrolls a text area's text.
func (ed *textEdit) scrollBy(dx, dy float32) bool {
	if !ed.multi {
		return false
	}
	y := max(0, min(ed.scrollY+dy, ed.height()-ed.viewH))
	if y == ed.scrollY {
		return false
	}
	ed.setScroll(y)
	ed.e.mark(ed.id, dirtyPaint)
	return true
}

// place scrolls the text so that the caret shows, and lays out the
// paragraphs in view, in a view w×h, with a caret cw wide.
func (ed *textEdit) place(w, h, cw float32) {
	cx, cy, ch := ed.caretXY(ed.caret)
	if !ed.multi {
		// The caret stays in view, and the text fills the input as it can.
		tw := ed.layoutOf(0).Width + cw
		ed.scrollX = max(0, min(ed.scrollX, tw-w))
		if cx-ed.scrollX > w-cw {
			ed.scrollX = cx - w + cw
		} else if cx < ed.scrollX {
			ed.scrollX = cx
		}
		// Its line is centered in a taller input, as it was before 1.0:
		// a negative scroll, which everything that reads it follows.
		ed.scrollY = min(0, (ed.layoutOf(0).Height-h)/2)
		ed.reveal = false
		return
	}
	ed.layVisible(h)
	if ed.reveal {
		_, cy, ch = ed.caretXY(ed.caret)
		switch {
		case cy < ed.scrollY:
			ed.setScroll(cy)
			ed.layVisible(h)
		case cy+ch > ed.scrollY+h:
			ed.setScroll(cy + ch - h)
			ed.layVisible(h)
		}
		ed.reveal = false
	}
	// Within the text, as its heights are known now: what comes into
	// view at its end is measured, which may move the end again.
	for range 3 {
		y := max(0, min(ed.scrollY, ed.height()-h))
		if y == ed.scrollY {
			break
		}
		ed.setScroll(y)
		ed.layVisible(h)
	}
	_ = cx
}

// draw paints the text, the selection, the composition and the caret.
func (ed *textEdit) draw(p *Painter, r Rect) {
	e := ed.e
	st := e.style(ed.id)
	l, t, rr, b := st.edges()
	x0, y0 := r.X+l, r.Y+t
	w, h := max(r.W-l-rr, 0), max(r.H-t-b, 0)
	ed.viewW, ed.viewH = w, h
	ts := e.textStyleOf(ed.id)
	caretW := ts.caretWidth()
	ed.setWidth(caretRoom(w, caretW))
	ed.place(w, h, caretW)
	caret := e.caretShown(ed.id) && !ed.readOnly
	selected := e.focused == ed.id && !e.unfocused
	cx, cy, ch := ed.caretXY(ed.caret)
	bw := st.BorderWidth
	color, sel := ts.color, ts.selectionColor()
	caretColor := style.Palette.Text
	if ts.caret.IsSet() {
		caretColor = ts.caret
	}
	placeholder := style.Palette.TextMuted
	if ts.placeholder.IsSet() {
		placeholder = ts.placeholder
	}
	last := ed.top
	p.Clip(Rect{r.X + bw, r.Y + bw, max(r.W-2*bw, 0), max(r.H-2*bw, 0)}, max(st.Radius-bw, 0), func() {
		ox, oy := x0-ed.scrollX, y0-ed.scrollY
		if ed.n() == 0 && ed.composing == "" && ed.placeholder != "" {
			pl := e.text.Layout(ed.params(ed.placeholder))
			p.Text(pl, ox, oy, placeholder)
		}
		a, b := ed.sel()
		cp := -1
		if ed.composing != "" {
			cp = ed.paraOf(ed.caret)
		}
		first := 0
		if ed.multi {
			first = ed.top
		}
		for k := first; k < len(ed.paras); k++ {
			py := ed.paraTop(k)
			if py > ed.scrollY+h {
				break
			}
			last = k
			pl := ed.layoutOf(k)
			pa, pb := ed.edges(k)
			y := oy + py
			if selected && a != b && b >= pa && a <= pb {
				la, lb := max(a-pa, 0), min(b-pa, pb-pa)
				for _, s := range pl.SelectionOn(la, lb, b > pb) {
					p.Fill(Rect{ox + s.X, y + s.Y, s.W, s.H}, sel, 0)
				}
			}
			p.Text(pl, ox, y, color)
			if k == cp {
				at := ed.caret - pa
				for _, s := range pl.Selection(at, at+utf8.RuneCountInString(ed.composing)) {
					p.Fill(Rect{ox + s.X, y + s.Y + s.H - 1.5, s.W, 1}, color, 0)
				}
			}
		}
		if caret && (a == b || ed.composing != "") {
			p.Fill(Rect{ox + cx, oy + cy, caretW, max(ch, 1)}, caretColor, 0)
		}
	})
	if ed.multi {
		ed.forget(ed.top, last)
		if total := ed.height(); total > h+0.5 && h > 0 {
			const sw, inset = 6, 2
			th := max(h*h/total, 24)
			ty := r.Y + t + (h-th)*ed.scrollY/(total-h)
			p.Fill(Rect{r.X + r.W - sw - inset, ty, sw, th}, p.Theme().Scrollbar, sw/2)
		}
	}
}
