package ui

import "github.com/egoist/mygo/internal/reactive"

// ReparentTo moves the element to the end of parent's children, keeping
// its node, state and bindings. It reports whether the element is there
// afterwards: a container that places its children itself, as a Toolbar,
// may refuse the move or choose where the element goes, and a move stays
// in the owner whose bindings made the element, a For's row or a Show's
// branch.
func (el Element) ReparentTo(parent Element) bool {
	return el.reparent(parent, 0)
}

// ReparentBefore moves the element into parent, before before, a live
// child of parent, as ReparentTo moves it last.
func (el Element) ReparentBefore(parent, before Element) bool {
	if el.c != before.c {
		return false
	}
	bid := before.node()
	if bid == 0 {
		return false
	}
	return el.reparent(parent, bid)
}

// reparent moves el into parent before before, 0 for the end. It checks
// everything before changing the tree.
func (el Element) reparent(parent Element, before nodeID) bool {
	id, pid := el.node(), parent.node()
	if id == 0 || pid == 0 || id == pid || el.c != parent.c {
		return false
	}

	e := el.c.e
	if e.within(pid, id) {
		return false
	}
	if e.topOf(id) != e.topOf(pid) || id == e.topOf(id) {
		return false
	}
	switch e.n(pid).kind {
	case kindText, kindRun:
		return false
	}
	switch e.n(id).kind {
	case kindRun, kindGroup:
		return false
	}
	if e.n(id).flags&flagExiting != 0 || e.n(pid).flags&flagExiting != 0 {
		return false
	}
	old := e.n(id).parent
	if old != 0 && e.keepsChildren(old) {
		return false
	}
	if e.keepsChildren(pid) {
		return false
	}

	if before != 0 && (before == id || e.n(before).parent != pid) {
		return false
	}

	if e.ownerOf(id) != e.ownerOf(pid) {
		return false
	}

	if old != pid {
		if h, ok := e.releaserAt(old); ok && !h.releaseChild(e, id, pid) {
			return false
		}
	}
	if h, ok := e.adopterAt(pid); ok {
		b, ok := h.adoptChild(e, id, old, before)
		if !ok {
			return false
		}
		before = b
	}
	if before != 0 && (before == id || e.n(before).parent != pid) {
		return false
	}

	if old == pid {
		if before == 0 && e.n(pid).last == id || before != 0 && e.n(id).next == before {
			return true
		}
	}

	oldText, oldRTL := e.textStyleOf(id), e.rtlAt(id)

	e.unlink(id)
	e.insert(pid, id, before)
	e.restyleMoved(id)
	if e.rtlAt(id) != oldRTL || e.textStyleOf(id) != oldText {
		// It inherits another font, size, color or direction: its texts
		// shape and break again where they are.
		e.bumpTextStyle()
		e.markTree(id, dirtyText|dirtyLayout|dirtyPaint)
	} else {
		e.markTree(id, dirtyPaint)
	}

	// A container above either parent may place what is inside it, as a
	// toolbar its controls, so every container above both hears of it,
	// once.
	seen := map[nodeID]bool{}
	notify := func(p nodeID) {
		for ; p != 0; p = e.n(p).parent {
			if seen[p] {
				return
			}
			seen[p] = true
			if h, ok := e.movedAt(p); ok {
				h.movedChild(e, id, old, pid)
			}
		}
	}
	notify(old)
	notify(pid)
	return true
}

// childReleaser is a container that may refuse to let a child go. It
// answers before the move and changes nothing: what a move costs it it
// does in movedChild.
type childReleaser interface {
	releaseChild(e *engine, child, to nodeID) bool
}

// childAdopter is a container that may refuse a child, or choose where it
// goes, before the move.
type childAdopter interface {
	adoptChild(e *engine, child, from, before nodeID) (nodeID, bool)
}

// childMoved is a container told of a move of a child, or of anything
// below it, once it happened.
type childMoved interface {
	movedChild(e *engine, child, from, to nodeID)
}

func (e *engine) releaserAt(id nodeID) (childReleaser, bool) {
	if id == 0 {
		return nil, false
	}
	if x := e.ext[id]; x != nil {
		h, ok := x.widget.(childReleaser)
		return h, ok
	}
	return nil, false
}

func (e *engine) adopterAt(id nodeID) (childAdopter, bool) {
	if id == 0 {
		return nil, false
	}
	if x := e.ext[id]; x != nil {
		h, ok := x.widget.(childAdopter)
		return h, ok
	}
	return nil, false
}

func (e *engine) keepsChildren(id nodeID) bool {
	x := e.ext[id]
	return x != nil && x.keepChildren
}

func (e *engine) movedAt(id nodeID) (childMoved, bool) {
	if id == 0 {
		return nil, false
	}
	if x := e.ext[id]; x != nil {
		h, ok := x.widget.(childMoved)
		return h, ok
	}
	return nil, false
}

// restyleMoved gives what moved the style it inherits where it is now:
// the sides that swap with the direction, and the widgets' metrics of the
// theme's Spacing (composeStyle).
func (e *engine) restyleMoved(id nodeID) {
	if !e.styles.logical && !e.themed {
		return
	}
	e.eachIn(id, func(n nodeID) {
		if e.n(n).flags&flagExiting != 0 {
			// Leaving: it shows its Exit's style.
			return
		}
		if e.themed && e.n(n).base != 0 {
			e.setStyle(n, e.composeStyle(n))
		}
		if e.styles.logical {
			e.restyle(n)
		}
	})
}

// ownerOf returns the owner whose bindings made the elements of id.
func (e *engine) ownerOf(id nodeID) *reactive.Owner {
	for ; id != 0; id = e.n(id).parent {
		if x := e.ext[id]; x != nil && x.owner != nil {
			return x.owner
		}
	}
	return e.owner
}
