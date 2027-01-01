package ui

import "github.com/egoist/mygo/internal/scene"

// SelectedTextBounds returns the bounding box of the visible selection of
// a Selectable container or text, in window DIPs, or an empty Rect when
// none of it shows. It uses the last layout, including scroll clips and
// poses. Like Bounds, it is a snapshot, not a reactive read of geometry;
// use SelectedTexts and Selecting to follow changes to the selection itself.
func (el Element) SelectedTextBounds() Rect {
	id := el.node()
	if id == 0 {
		return Rect{}
	}
	e := el.c.e
	if sc := e.ext[id].scoped(); sc != nil {
		if sc.off || !e.showsScope(id) {
			return Rect{}
		}
		var bounds Rect
		for _, p := range sc.parts() {
			if tid := p.Element.node(); tid != 0 {
				bounds = e.unionSelectionBounds(bounds, tid, p.Start, p.End)
			}
		}
		return bounds
	}
	if tn, ok := e.ext[id].widgetOf().(*textNode); ok && tn.selectable {
		a, b, show := tn.selShown()
		if !show || a >= b {
			return Rect{}
		}
		return e.unionSelectionBounds(Rect{}, id, a, b)
	}
	return Rect{}
}

func (e *engine) unionSelectionBounds(bounds Rect, id nodeID, start, end int) Rect {
	if start >= end || !e.n(id).laid || e.n(id).flags&(flagHidden|flagDisabled|flagExiting) != 0 {
		return bounds
	}
	r := e.absRect(id)
	leftPad, topPad, rightPad, _ := e.style(id).edges()
	l := e.shape(id, max(r.W-leftPad-rightPad, 0))
	x, y := r.X+leftPad, r.Y+topPad
	clip := e.shownClip(id)
	add := func(a, b int, m scene.Affine) {
		if a >= b {
			return
		}
		for _, sr := range l.Selection(a, b) {
			box := Rect{x + sr.X, y + sr.Y, sr.W, sr.H}
			if m.Set {
				q := m.Bounds(rectScene(box))
				box = Rect{q.X, q.Y, q.W, q.H}
			}
			box = e.posedRect(id, box).Intersect(clip)
			if box.Empty() {
				continue
			}
			if bounds.Empty() {
				bounds = box
				continue
			}
			left, top := min(bounds.X, box.X), min(bounds.Y, box.Y)
			right, bottom := max(bounds.X+bounds.W, box.X+box.W), max(bounds.Y+bounds.H, box.Y+box.H)
			bounds = Rect{left, top, right - left, bottom - top}
		}
	}
	// RichText runs may paint apart under their own poses. As in
	// paintSelection, split the range at these runs' boundaries.
	a, b := start, end
	if tn, ok := e.ext[id].widgetOf().(*textNode); ok {
		for _, run := range tn.posedRuns(nil, l, x, y) {
			from, to := tn.runRange(run.id)
			add(a, min(b, from), scene.Affine{})
			if !run.away {
				add(max(a, from), min(b, to), run.m)
			}
			a = max(a, to)
			if a >= b {
				break
			}
		}
	}
	add(a, b, scene.Affine{})
	return bounds
}

// ClearTextSelection clears the selection of a Selectable container or
// text, including a drag still in progress, without changing focus,
// scrolling or copying to the clipboard. Other Selectable containers,
// texts and inputs are not affected.
func (el Element) ClearTextSelection() {
	id := el.node()
	if id == 0 {
		return
	}
	e := el.c.e
	if sc := e.ext[id].scoped(); sc != nil {
		if sc.off || sc.anchor.id == 0 && sc.caret.id == 0 && sc.edge == nil && !sc.handle && !sc.finger && len(sc.shown) == 0 {
			return
		}
		sc.anchor, sc.caret, sc.start = textPoint{}, textPoint{}, [2]textPoint{}
		sc.unit, sc.goal, sc.finger, sc.handle = 0, false, false, false
		if sc.edge != nil {
			if sc.edge.timer != nil {
				sc.edge.timer()
				sc.edge.timer = nil
			}
			sc.edge.waiting = false
			sc.edge = nil
		}
		sc.sync()
		return
	}
	if tn, ok := e.ext[id].widgetOf().(*textNode); ok && tn.selectable {
		was := tn.handle || tn.unit != 0 && tn.press < 0 && tn.scoped == nil
		if tn.anchor == tn.caret && !was && !tn.finger && tn.edge.timer == nil {
			return
		}
		tn.anchor, tn.caret, tn.from, tn.to = 0, 0, 0, 0
		tn.unit, tn.finger, tn.handle = 0, false, false
		if tn.edge.timer != nil {
			tn.edge.timer()
			tn.edge.timer = nil
		}
		tn.edge.waiting = false
		if was {
			tn.selectingChanged()
		}
		e.mark(id, dirtyPaint)
	}
}
