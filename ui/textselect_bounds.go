package ui

import "github.com/egoist/mygo/internal/scene"

// SelectedTextBounds returns the bounding box of the visible selection of
// a Selectable container, in window DIPs, or an empty Rect when none of it
// shows. It uses the last layout, including scroll clips and poses.
// Like Bounds, it is a snapshot, not a reactive read of geometry; use
// SelectedTexts and Selecting to follow changes to the selection itself.
func (el Element) SelectedTextBounds() Rect {
	id := el.node()
	if id == 0 {
		return Rect{}
	}
	e := el.c.e
	sc := e.ext[id].scoped()
	if sc == nil || sc.off || !e.showsScope(id) {
		return Rect{}
	}

	var bounds Rect
	for _, p := range sc.parts() {
		id := p.Element.node()
		if id == 0 || !e.n(id).laid || e.n(id).flags&(flagHidden|flagDisabled|flagExiting) != 0 {
			continue
		}
		l, x, y := sc.layout(id)
		clip := e.shownClip(id)
		add := func(a, b int, m scene.Affine) {
			if a >= b {
				return
			}
			for _, r := range l.Selection(a, b) {
				box := Rect{x + r.X, y + r.Y, r.W, r.H}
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
		a, b := p.Start, p.End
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
	}
	return bounds
}

// ClearTextSelection clears the selection of a Selectable container,
// including a drag still in progress, without changing focus, scrolling or
// copying to the clipboard. Other Selectable containers and inputs are not
// affected.
func (el Element) ClearTextSelection() {
	id := el.node()
	if id == 0 {
		return
	}
	sc := el.c.e.ext[id].scoped()
	if sc == nil || sc.off || sc.anchor.id == 0 && !sc.dragging {
		return
	}
	sc.anchor, sc.caret, sc.start = textPoint{}, textPoint{}, [2]textPoint{}
	sc.dragging, sc.goal = false, false
	if sc.edge.timer != nil {
		sc.edge.timer()
		sc.edge.timer = nil
	}
	sc.sync()
}
