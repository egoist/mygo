package ui

import (
	"math"
	"time"

	"github.com/egoist/mygo/internal/platform"
)

// A finger that holds a text's handle, or its caret, moves the line the
// handle stands at, as far from the finger as where it took it, and held
// near an edge of what scrolls the text, scrolls it on.

const (
	// handleEdge is how near an edge of what scrolls a text a finger drags
	// a handle to scroll it, or a sixth of what shows where that is less,
	// for the lines at the edges of a small text area to be in reach.
	handleEdge = 24
	// handleToward is how far toward an edge a finger goes from where it
	// took a handle before it scrolls: one taken near the edge stays.
	handleToward = 4
	// handleStep is how often it scrolls.
	handleStep = 16 * time.Millisecond
)

// textDrag is the handle or caret a finger holds on its way.
type textDrag struct {
	// at is where the finger is, in the content, from where it took the
	// handle, and off how far from the finger the middle of the line is
	// that it drags.
	at, from, off Point
	// step is the next step of what scrolls an input, nil while nothing
	// does, and edge what scrolls around a text that is not one.
	step func()
	edge *edgeScroll
	// shown is the next time the caret held is kept from blinking.
	shown func()
	// quiet says no edit menu shows as it lets go.
	quiet bool
	// floats says the keyboard moves the caret (floatCaret), and no finger
	// on the text, and pointer where it has its pointer.
	floats  bool
	pointer Point
}

// take starts the drag of the line at, by a finger at p.
func (d *textDrag) take(p Point, line platform.RectF) {
	*d = textDrag{at: p, from: p, off: Point{float32(line.X) - p.X, float32(line.Y+line.H/2) - p.Y}, edge: &edgeScroll{}}
}

// stop ends what the drag scrolls.
func (d *textDrag) stop() {
	if d.step != nil {
		d.step()
	}
	if d.shown != nil {
		d.shown()
	}
	d.step, d.edge, d.shown = nil, nil, nil
}

// line is the middle of the line the finger drags.
func (d *textDrag) line() Point { return Point{d.at.X + d.off.X, d.at.Y + d.off.Y} }

// edgeSpeed returns how far a step scrolls a view from lo to hi along an
// axis, with the finger at at and the line it drags at line: toward an
// edge that either is near or past, faster the further past, once the
// finger went that way from where it took the handle.
func (d *textDrag) edgeSpeed(at, line, from, lo, hi float32) float32 {
	edge := min(handleEdge, (hi-lo)/6)
	speed := func(in float32) float32 { return max(min(in, 2*dragScrollEdge)/4, 0.5) }
	if in := lo + edge - min(at, line); in > 0 && from-at >= handleToward {
		return -speed(in)
	}
	if in := max(at, line) - (hi - edge); in > 0 && at-from >= handleToward {
		return speed(in)
	}
	return 0
}

// uncovered returns what of r, in the content, the system covers not: its
// bars and the keyboard, under which scroll containers go on.
func (e *engine) uncovered(r Rect) Rect {
	in := insetsOf(e.insets)
	return r.Intersect(Rect{in.Left, in.Top, e.width - in.Left - in.Right, e.height - in.Top - in.Bottom})
}

// heldInput returns the client and the selection of the text input whose
// handle a finger holds, which may be scrolled out of sight meanwhile.
func (f *fingers) heldInput() (c contentClient, sel platform.TextRange, ok bool) {
	e, t := f.e, &f.tx
	if t.id == 0 || t.id != e.focused || e.n(t.id).gen != t.gen || e.n(t.id).flags&flagRemoved != 0 {
		return contentClient{}, sel, false
	}
	if c, ok = f.textClient(); !ok {
		return contentClient{}, sel, false
	}
	sel = c.Selection().Range
	if sel.Start == sel.End && c.isReadOnly() {
		// Nothing is typed at a read-only input's caret.
		return contentClient{}, sel, false
	}
	return c, sel, true
}

// dragInput moves the end of the input's selection that the finger holds
// to the line under it, and scrolls the input, or what it is in, while
// the finger is near an edge.
func (f *fingers) dragInput(c contentClient, sel platform.TextRange) {
	e, t, d := f.e, &f.tx, &f.tx.drag
	view := f.heldView()
	if d.step == nil && f.scrollInput(t.id, view) {
		d.step = e.schedule(handleStep, func() {
			d.step = nil
			if t.held == handleNone {
				return
			}
			if c, sel, ok := f.heldInput(); ok {
				f.dragInput(c, sel)
				f.magnifyHeld()
			}
		})
		view = f.heldView()
	}
	if view.Empty() {
		return
	}
	// Of the lines in view: one further on comes as the text scrolls.
	p := d.line()
	p = Point{max(view.X, min(p.X, view.X+view.W)), max(view.Y, min(p.Y, view.Y+view.H))}
	i, found := c.indexAt(p)
	if !found {
		return
	}
	if d.step != nil {
		// One cut off at the edge is coming in: until then, the next to it.
		if b, _, ok := c.BoundsForRange(platform.TextRange{Start: i, End: i}); ok && float32(b.H) < view.H {
			y := p.Y
			if float32(b.Y+b.H) > view.Y+view.H+0.5 {
				y = float32(b.Y) - 1
			} else if float32(b.Y) < view.Y-0.5 {
				y = float32(b.Y+b.H) + 1
			}
			if y != p.Y {
				if i, found = c.indexAt(Point{p.X, y}); !found {
					return
				}
			}
		}
	}
	anchor, caret := i, i
	switch t.held {
	case handleStart:
		anchor, caret = sel.End, min(i, sel.End-1)
	case handleEnd:
		anchor, caret = sel.Start, max(i, sel.Start+1)
	}
	if to := platform.NormalizeTextRange(platform.TextRange{Start: anchor, End: caret}); to != sel && c.dragSelection(anchor, caret) && !d.floats {
		f.haptic("selection")
	}
}

// scrollInput scrolls the text of the input id a step toward the edge of
// view, where it shows, that the finger is near, or else what it is in
// toward the rest of the input, and reports whether something moved.
func (f *fingers) scrollInput(id nodeID, view Rect) bool {
	e, d := f.e, &f.tx.drag
	line := d.line()
	dx := d.edgeSpeed(d.at.X, line.X, d.from.X, view.X, view.X+view.W)
	dy := d.edgeSpeed(d.at.Y, line.Y, d.from.Y, view.Y, view.Y+view.H)
	if dx != 0 || dy != 0 {
		if f.scrollWithin(id, view, dx, dy) {
			return true
		}
	}
	box := e.shownBox(id)
	for in := e.n(id).parent; in != 0; in = e.n(in).parent {
		if e.n(in).kind == kindGroup {
			continue
		}
		if v, _ := f.scrollsAlong(in); !v {
			continue
		}
		r := e.uncovered(e.shownBox(in).Intersect(e.shownClip(in)))
		dy := d.edgeSpeed(d.at.Y, line.Y, d.from.Y, r.Y, r.Y+r.H)
		// As far as the input goes on past the edge.
		if dy > 0 {
			dy = min(dy, box.Y+box.H-(r.Y+r.H))
			if dy <= 0 {
				continue
			}
		} else if dy < 0 {
			dy = max(dy, box.Y-r.Y)
			if dy >= 0 {
				continue
			}
		}
		if dy != 0 && selectEdgeStep(e, in, 0, dy) {
			return true
		}
	}
	return false
}

// scrollWithin scrolls the text of the input id, which shows in view, by
// (dx, dy), and reports whether it moved.
func (f *fingers) scrollWithin(id nodeID, view Rect, dx, dy float32) bool {
	e := f.e
	if ed, ok := e.editor().(*textEdit); ok {
		if ed.multi {
			return ed.scrollXY(dx, dy)
		}
		return ed.scrollSingleX(dx)
	}
	// An editor of its own handles scrolling, or holds a list that does.
	p := view.Center()
	for in := e.scrollHit(p); in != 0 && e.within(in, id); in = e.n(in).parent {
		x := e.ext[in]
		if x == nil || e.n(in).kind == kindGroup {
			continue
		}
		if virtualList(x) == nil && x.scroll.onScroll != nil {
			moved := false
			e.wheel = ScrollEvent{X: p.X, Y: p.Y, DX: dx, DY: dy, Precise: true, Mods: e.mods}
			e.handle(func() { moved = x.scroll.onScroll(dx, dy) })
			if moved {
				return true
			}
		} else if v, h := f.scrollsAlong(in); (v || h) && selectEdgeStep(e, in, dx, dy) {
			return true
		}
	}
	return false
}

// dragAround scrolls what a Selectable text, in the container scope, is in
// while a finger holds its handle near an edge, follow moving the
// selection along.
func (f *fingers) dragAround(from func() nodeID, scope nodeID, follow func()) {
	t := &f.tx
	d := &t.drag
	edge := d.edge
	if edge == nil || max(abs32(d.at.X-d.from.X), abs32(d.at.Y-d.from.Y)) < handleToward {
		return
	}
	edge.drag(f.e, from, scope, d.at, func() bool { return t.held != handleNone && d.edge == edge }, func(Point) { follow() })
}

// indexAt returns the offset nearest p, in the content.
func (c contentClient) indexAt(p Point) (int, bool) {
	return c.IndexForPoint(float64(p.X), float64(p.Y))
}

// dragSelection selects from anchor to caret, with the caret there, which
// a finger drags. The view stays: it is in it.
func (c contentClient) dragSelection(anchor, caret int) bool {
	d, ok := c.c.(TextInputSelectionDragger)
	if !ok {
		return c.setSelection(platform.TextRange{Start: anchor, End: caret})
	}
	c.e.handle(func() { d.DragTextSelection(anchor, caret) })
	c.changed()
	return true
}

// keepCaret has the caret held show, as it is moved, rather than blink,
// also while it stays.
func (f *fingers) keepCaret() {
	d := &f.tx.drag
	d.shown = f.e.schedule(blinkInterval*3/4, func() {
		d.shown = nil
		if f.tx.held != handleCaret {
			return
		}
		if c, sel, ok := f.heldInput(); ok {
			c.dragSelection(sel.Start, sel.Start)
			f.keepCaret()
		} else {
			f.endFloat() // the input went
		}
	})
}

// lineDragged shows all of the line a finger left an end of the selection
// at, as the input does where its caret goes.
func (c contentClient) lineDragged() {
	if ed, ok := c.c.(*textEdit); ok {
		ed.reveal = true
		ed.e.mark(ed.id, dirtyPaint)
	}
}

// dragsCaret reports whether a finger drags the caret of the text input
// id, as it does on iOS: taking it, or held on the text. Android's caret
// has a handle for it, and a finger held there chooses a word.
func (f *fingers) dragsCaret(id nodeID) bool {
	return overscrollKind == overscrollBounce && f.movesCaret(id)
}

// movesCaret reports whether the text input id has a caret to move: not a
// password's, of which the keyboard knows no text.
func (f *fingers) movesCaret(id nodeID) bool {
	e := f.e
	if id == 0 || e.n(id).flags&flagTextInput == 0 || e.disabledIn(id, 0) || e.ext[id] == nil {
		return false
	}
	switch ed := e.ext[id].widget.(type) {
	case *textEdit:
		return !ed.readOnly && !ed.password && ed.code == nil
	case *clientEditor:
		_, moves := ed.c.(TextInputSelectionSetter)
		return moves && !ed.isReadOnly()
	case textEditor:
		a, ok := ed.inputState().Client.(*clientEditor)
		if !ok {
			return false
		}
		_, moves := a.c.(TextInputSelectionSetter)
		return moves && !a.isReadOnly()
	}
	return false
}

// caretAt reports whether a finger landing at p, on the element pressed,
// is on the caret of the input with the focus.
func (f *fingers) caretAt(pressed nodeID, p Point) bool {
	if pressed == 0 || pressed != f.e.focused || !f.dragsCaret(pressed) {
		return false
	}
	line, ok := f.caretLine()
	if !ok {
		return false
	}
	dx := p.X - float32(line.X)
	dy := p.Y - max(float32(line.Y), min(p.Y, float32(line.Y+line.H)))
	return dx*dx+dy*dy < handleReach*handleReach
}

// caretLine returns where the caret of the input with the focus shows,
// with nothing selected.
func (f *fingers) caretLine() (platform.RectF, bool) {
	c, ok := f.textClient()
	if !ok {
		return platform.RectF{}, false
	}
	sel := c.Selection().Range
	if sel.Start != sel.End {
		return platform.RectF{}, false
	}
	b, _, ok := c.BoundsForRange(sel)
	return b, ok
}

// pullsCaret reports whether a finger that landed on the caret drags it
// along axis, rather than panning what is around: an input of one line
// leaves what goes up and down.
func (f *fingers) pullsCaret(axis panAxes) bool {
	if !f.t.onCaret {
		return false
	}
	ed, ok := f.e.editor().(*textEdit)
	return axis == panX || !ok || ed.multi
}

// liftCaret has the finger hold the caret it landed on.
func (f *fingers) liftCaret() {
	e, t := f.e, &f.t
	line, ok := f.caretLine()
	if !ok {
		return
	}
	if t.waiting {
		t.waiting = false // it never pressed
		f.stopTimers()
		f.unhover()
	} else {
		f.cancelPress()
	}
	f.releaseCaught(&touchPan{})
	f.tx.id, f.tx.gen = e.focused, e.n(e.focused).gen
	f.holdHandle(handleCaret)
	f.tx.drag.take(Point{t.x0, t.y0}, line)
	f.tx.drag.quiet = true
	f.keepCaret()
}

// holdCaret has a finger held on the text of the input id at p place the
// caret there and hold it, or the caret it landed on where that is.
func (f *fingers) holdCaret(id nodeID, p Point) {
	e := f.e
	if f.t.onCaret {
		f.liftCaret()
	} else {
		e.ptr = PointerTouch
		e.countAt, e.countBase = 0, 0
		e.pointerDown(p, 0, 1, e.mods)
		f.cancelPressAt(p)
		if e.focused != id {
			return
		}
		f.releaseCaught(&touchPan{})
		f.tx.id, f.tx.gen = id, e.n(id).gen
		f.holdHandle(handleCaret)
		f.tx.drag.take(p, platform.RectF{X: float64(p.X), Y: float64(p.Y)})
		f.keepCaret()
	}
	f.tx.drag.quiet = false
	if f.tx.held != handleNone {
		f.magnifyHeld()
	}
}

// magnifyHeld shows the magnifier over what the finger holds: a handle
// under the finger, a caret at its line.
func (f *fingers) magnifyHeld() {
	if f.tx.drag.floats {
		return
	}
	p := f.tx.drag.at
	if f.tx.held == handleCaret && overscrollKind != overscrollStretch {
		p = f.tx.drag.line()
	}
	f.magnify(p.X, p.Y)
}

// floatCaret follows the phone's keyboard, which moves the caret of the
// input with the focus as a trackpad does, held at its space bar on iOS:
// by as far as its pointer goes, p being where it is, up and down the
// lines too, and held against an edge it scrolls the text on.
func (f *fingers) floatCaret(phase string, p Point) {
	e, t := f.e, &f.tx
	d := &t.drag
	switch phase {
	case "begin":
		f.endFloat()
		c, ok := f.textClient()
		if t.held != handleNone || f.t.down || !ok || !f.movesCaret(e.focused) {
			return
		}
		// It starts from the end of what is selected.
		at := c.Selection().Range.End
		line, _, ok := c.BoundsForRange(platform.TextRange{Start: at, End: at})
		if !ok {
			return
		}
		t.id, t.gen = e.focused, e.n(e.focused).gen
		f.holdHandle(handleCaret)
		mid := Point{float32(line.X), float32(line.Y + line.H/2)}
		d.take(mid, line)
		d.quiet, d.floats, d.pointer = true, true, p
		f.keepCaret()
	case "update":
		if !d.floats {
			return
		}
		c, sel, ok := f.heldInput()
		if !ok {
			f.endFloat()
			return
		}
		// It stops at the edges, and at the first and the last line, for the
		// way back to move it at once, however far the pointer went on.
		to := Point{d.at.X + p.X - d.pointer.X, d.at.Y + p.Y - d.pointer.Y}
		d.pointer = p
		if view := f.heldView(); !view.Empty() {
			top, bottom := view.Y, view.Y+view.H
			_, end := c.TextForRange(platform.TextRange{Start: math.MaxInt32, End: math.MaxInt32})
			if b, _, ok := c.BoundsForRange(platform.TextRange{}); ok {
				top = max(top, float32(b.Y+b.H/2))
			}
			if b, _, ok := c.BoundsForRange(platform.TextRange{Start: end.End, End: end.End}); ok {
				bottom = min(bottom, float32(b.Y+b.H/2))
			}
			to = Point{max(view.X, min(to.X, view.X+view.W)), max(top, min(to.Y, max(top, bottom)))}
		}
		d.at = to
		f.dragInput(c, sel)
	case "end":
		f.endFloat()
	}
}

// endFloat leaves the caret where the keyboard moved it (floatCaret).
func (f *fingers) endFloat() {
	if f.tx.drag.floats {
		f.tx.drag.floats = false
		f.releaseHandle()
	}
}

// heldView returns what shows of the input whose handle a finger holds, in
// the content, clear of the system's bars and the keyboard.
func (f *fingers) heldView() Rect {
	e, id := f.e, f.tx.id
	return e.uncovered(e.shownBox(id).Intersect(e.shownClip(id)))
}
