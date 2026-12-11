package ui

import "github.com/egoist/mygo/internal/platform"

// FocusDirection is which way MoveFocus moves the keyboard focus: toward
// the top of the window, the bottom, the left or the right. Left and right
// are the sides of the window, as a directional pad's are, in a
// right-to-left layout too.
type FocusDirection uint8

const (
	FocusUp FocusDirection = iota + 1
	FocusDown
	FocusLeft
	FocusRight
)

// MoveFocus moves the keyboard focus in dir and reports whether that
// direction was taken. It uses the layout the last frame committed, so a
// call in an OnFrame loop, an event handler or a posted closure is not a
// frame behind the boxes on screen.
//
// Where the focus can go is the focus order of the current scope: the
// modal dialog on top, or the open popover the focus is inside. Disabled,
// hidden, exiting, inert, TabStop(false) and fully clipped controls are
// skipped. Nothing wraps: with nowhere further, the focus stays and
// MoveFocus reports false.
//
// A focus group steps the way its arrow keys do, including around from
// the last control to the first. A slider, stepper or text field in the
// group keeps the directions the group moves with, and MoveFocus reports
// false so the app can apply them itself (a step of the slider, a move of
// the caret). Outside a group, MoveFocus leaves a slider or a text field
// for the control in that direction; it does not change a value or a
// caret. Check FocusTakesText before calling it when the pad should edit
// text.
//
// An open select, combobox or menu keeps the focus and moves its highlight
// the way the arrow keys do. Up and Down do that in a select or combobox;
// every direction does in a menu. ActivateFocused then chooses the
// highlighted option, as Enter does. A closed select or menu button does
// not open: ActivateFocused opens it, and MoveFocus moves on to the next
// control.
//
// Taken means the focus moved, or an open menu, select or combobox took
// the direction: up and down move a select's or combobox's highlight, and
// every direction moves a menu's, while left and right stay in an open
// select or combobox so the popup does not lose the focus. The focus ring
// shows, and a control the focus moves to scrolls into view with room for
// the ring, as Tab does.
//
// Call it when the direction is pressed, not on every frame. A List keeps
// one focus and moves its own cursor with the arrow keys; MoveFocus leaves
// the list for another control, and the app moves the cursor itself when
// the list is focused.
func (c *Context) MoveFocus(dir FocusDirection) bool {
	if c == nil || c.e == nil || c.e.closed {
		return false
	}
	e := c.e
	defer c.enter()()
	defer e.focusInput()
	return moveFocusDirection(e, dir)
}

// ActivateFocused does what a press of the focused control does, as
// assistive technology's press does, and reports whether it did.
//
// A button, link, checkbox, switch, radio, tab or toggle clicks. A menu
// button or closed select opens its popup. An open select, combobox or
// menu chooses the option its highlight is on, as Enter does, and reports
// true. A text field, a disabled control, one that ignores input or is
// unavailable to assistive technology, and a focus with nothing to press
// report false, so the app can do what the control does not: open an
// on-screen keyboard when the focus takes text.
//
// Call it when the button is pressed, not on every frame.
func (c *Context) ActivateFocused() bool {
	if c == nil || c.e == nil || c.e.closed {
		return false
	}
	e := c.e
	defer c.enter()()
	defer e.focusInput()
	return activateFocused(e)
}

func moveFocusDirection(e *engine, dir FocusDirection) bool {
	key, ok := navDirectionKey(dir)
	if !ok {
		return false
	}
	if directionInPopup(e, dir, key) {
		return true
	}
	if e.focused != 0 {
		if g := e.focusGroupOf(e.focused); g != 0 && groupUses(e, g, dir) {
			// The arrows would move inside the group, or the control would
			// take them. Either way they would not leave the group.
			if focusKeepsDirection(e, key) {
				return false
			}
			if e.focusGroupKey(KeyEvent{Key: key}) {
				return true
			}
		}
	}
	return spatialFocus(e, dir)
}

// directionInPopup reports whether an open select, combobox or menu took
// dir, moving its highlight the way the arrow keys do. A select or
// combobox takes up and down only; left and right stay in the popup so it
// does not lose the focus. A menu takes every direction.
func directionInPopup(e *engine, dir FocusDirection, key Key) bool {
	id := e.focused
	if id == 0 || !e.shown(id) || e.disabledIn(id, 0) || e.inert(id) || inertAncestor(e, id) || invisibleIn(e, id) {
		return false
	}
	m := e.topModal()
	li := e.layerIndex(id)
	if m >= 0 && li < m {
		return false
	}
	// An open menu (drawnMenu, MenuBase) or select (SelectBase, Select,
	// MultiSelect) lives in a layer whose root has RoleMenu or RoleListBox.
	if li >= 0 {
		l := e.layers[li]
		if l.flags&layerNoInput == 0 {
			if tx := e.ext[l.root]; tx != nil && tx.onKey != nil {
				switch tx.role {
				case RoleMenu:
					took := false
					e.handle(func() { took = tx.onKey(KeyEvent{Key: key}) })
					if took {
						if !e.closed && !e.closing && e.focused != 0 {
							e.setFocus(e.focused, true)
						}
						return true
					}
					return false
				case RoleListBox:
					if dir != FocusUp && dir != FocusDown {
						e.setFocus(id, true)
						return true // the open popup keeps the focus
					}
					took := false
					e.handle(func() { took = tx.onKey(KeyEvent{Key: key}) })
					if took {
						if !e.closed && !e.closing && e.focused != 0 {
							e.setFocus(e.focused, true)
						}
						return true
					}
					return false
				}
			}
		}
	}
	// An open combobox keeps focus on its input while its popup is expanded
	// (AccessExpanded) or an option is highlighted (ActiveDescendant).
	if x := e.ext[id]; x != nil && x.role == RoleComboBox && x.onKey != nil && (x.states&platform.AccessExpanded != 0 || activeDescendant(e, id) != 0) {
		if dir != FocusUp && dir != FocusDown {
			e.setFocus(id, true)
			return true
		}
		took := false
		e.handle(func() { took = x.onKey(KeyEvent{Key: key}) })
		if took {
			if !e.closed && !e.closing && e.focused != 0 {
				e.setFocus(e.focused, true)
			}
			return true
		}
	}
	return false
}

// activeDescendant returns the explicit ActiveDescendant node of id (such
// as a combobox's highlighted option), 0 when none is shown.
func activeDescendant(e *engine, id nodeID) nodeID {
	x := e.ext[id]
	if x == nil || x.rel == nil {
		return 0
	}
	if h, ok := x.rel.(activeHolder); ok {
		if a := h.activeNode(); a != 0 && e.shown(a) {
			return a
		}
	}
	return 0
}

// groupUses reports whether focus group g moves the focus with dir, as its
// arrow keys do.
func groupUses(e *engine, g nodeID, dir FocusDirection) bool {
	x := e.ext[g]
	if x == nil {
		return false
	}
	switch dir {
	case FocusLeft, FocusRight:
		return x.group&Horizontal != 0
	case FocusUp, FocusDown:
		return x.group&Vertical != 0
	default:
		return false
	}
}

// focusKeepsDirection reports whether the focused control takes key itself
// inside a focus group, as a text field takes the arrows that move its
// caret and a slider or stepper the arrows that change its value. A closed
// select or menu button registers arrows too, to open; those stay with
// MoveFocus, and ActivateFocused opens them.
func focusKeepsDirection(e *engine, key Key) bool {
	id := e.focused
	if id == 0 {
		return false
	}
	n := e.n(id)
	x := e.ext[id]
	if n.flags&flagTextInput != 0 {
		if x != nil {
			if ed, ok := x.widget.(*textEdit); ok {
				return key == KeyLeft || key == KeyRight || ed.multi || ed.onTextKey != nil
			}
		}
		return true
	}
	if x == nil {
		return false
	}
	switch x.role {
	case RolePopUpButton, RoleMenuButton:
		return false
	case RoleSlider, RoleStepper:
		return true
	case RoleSeparator:
		return x.onKey != nil
	}
	return false
}

func navDirectionKey(dir FocusDirection) (Key, bool) {
	switch dir {
	case FocusUp:
		return KeyUp, true
	case FocusDown:
		return KeyDown, true
	case FocusLeft:
		return KeyLeft, true
	case FocusRight:
		return KeyRight, true
	default:
		return 0, false
	}
}

type navCandidate struct {
	id  nodeID
	box Rect
}

// spatialFocus moves the focus to the nearest visible control in dir.
// The score is Android's FocusFinder: a control in the beam cast from the
// focused one wins over one merely nearby, then the distance along dir
// outweighs the distance across it. The same score keeps the earlier
// control in the focus order, so a tie does not flicker.
func spatialFocus(e *engine, dir FocusDirection) bool {
	modal := e.topModal()
	inWin := false
	popover := nodeID(0)
	if e.focused != 0 {
		if li := e.layerIndex(e.focused); li >= 0 && (modal < 0 || li >= modal) {
			l := e.layers[li]
			if l.flags&layerNoInput == 0 {
				if l.flags&layerWindow != 0 {
					inWin = true
					popover = l.root
				} else if l.flags&layerModal == 0 && (l.anchor != 0 || l.flags&layerOutside != 0) {
					// Stay inside the open popover the focus is in.
					popover = l.root
				}
			}
		}
	}
	window := navViewport(e, inWin)
	src, ok := navSource(e, dir, modal, window)
	if !ok {
		return false
	}
	candidates := navCandidates(e, modal, popover, window)
	best, found := pickSpatial(src, dir, candidates)
	if !found && e.focused != 0 {
		// A TabStop(false) container holding the focus (a Router page, an
		// AlertDialog with no default button, or a card) wraps its own
		// controls; with nothing outside it in dir, enter it from its edge.
		if x := e.ext[e.focused]; x != nil && x.noTab {
			var inside []navCandidate
			for _, cand := range candidates {
				if e.within(cand.id, e.focused) {
					inside = append(inside, cand)
				}
			}
			if len(inside) > 0 {
				best, found = pickSpatial(edgeOf(src, dir), dir, inside)
			}
		}
	}
	if !found {
		return false
	}
	landFocus(e, best)
	return true
}

// pickSpatial returns the best candidate in dir from src using Android's
// FocusFinder beam preference and weighted squared distance.
func pickSpatial(src Rect, dir FocusDirection, candidates []navCandidate) (nodeID, bool) {
	var best nodeID
	bestScore := float64(0)
	bestIndex := 0
	found, beamOnly := false, false
	for i, c := range candidates {
		if !inFocusDirection(src, c.box, dir) {
			continue
		}
		beam := focusBeamsOverlap(src, c.box, dir)
		if beam && !beamOnly {
			// The first control in the beam drops every one beside it.
			beamOnly = true
			found = false
		}
		if beamOnly && !beam {
			continue
		}
		major, minor := focusDistances(src, c.box, dir)
		score := 13*float64(major)*float64(major) + float64(minor)*float64(minor)
		if !found || score < bestScore || score == bestScore && i < bestIndex {
			found = true
			best, bestScore, bestIndex = c.id, score, i
		}
	}
	return best, found
}

// navViewport returns the visible viewport rectangle in content DIPs.
func navViewport(e *engine, inWin bool) Rect {
	w, h := e.width, e.height
	if inspectorBuilt && !inWin {
		w -= e.dock
		h -= e.dockH
	}
	if w < 0 {
		w = 0
	}
	if h < 0 {
		h = 0
	}
	return Rect{0, 0, w, h}
}

// navSource is the box MoveFocus measures from: the focused control's
// visible box, or its full posed box when it has scrolled out of view, or
// an edge of the window when nothing in the active scope is focused.
func navSource(e *engine, dir FocusDirection, modal int, window Rect) (Rect, bool) {
	if id := e.focused; id != 0 && e.shown(id) && !invisibleIn(e, id) {
		if modal < 0 || e.layerIndex(id) >= modal {
			if r, ok := navVisibleBox(e, id, window); ok {
				return r, true
			}
		}
	}
	if window.W <= 0 || window.H <= 0 {
		return Rect{}, false
	}
	return edgeOf(window, dir), true
}

// edgeOf returns the thin band just outside r on the side opposite dir, so
// searching in dir from it enters r at the nearest edge.
func edgeOf(r Rect, dir FocusDirection) Rect {
	switch dir {
	case FocusDown:
		return Rect{r.X, r.Y - 1, r.W, 0}
	case FocusUp:
		return Rect{r.X, r.Y + r.H + 1, r.W, 0}
	case FocusRight:
		return Rect{r.X - 1, r.Y, 0, r.H}
	case FocusLeft:
		return Rect{r.X + r.W + 1, r.Y, 0, r.H}
	default:
		return Rect{}
	}
}

// navVisibleBox returns id's visible clipped box within window, or its full
// posed box when it has been scrolled or clipped out of view.
func navVisibleBox(e *engine, id nodeID, window Rect) (Rect, bool) {
	var chain [64]nodeID
	var heap []nodeID
	count := 0
	for a := id; a != 0; a = e.n(a).parent {
		if count < len(chain) {
			chain[count] = a
		} else {
			if heap == nil {
				heap = append(make([]nodeID, 0, 128), chain[:]...)
			}
			heap = append(heap, a)
		}
		count++
		if e.n(a).lifted {
			break
		}
	}
	anc := chain[:count]
	if heap != nil {
		anc = heap
	}
	clip := window
	for i := len(anc) - 1; i > 0; i-- {
		a := anc[i]
		if e.n(a).kind == kindGroup {
			continue
		}
		st := e.paintStyle(a)
		raw := e.absRect(a)
		part, cut := e.visiblePart(a, raw)
		if ci := st.ClipInset; ci.IsSet() {
			in := ci.Edges(raw.W, raw.H)
			ir := Rect{raw.X + in[3], raw.Y + in[0], max(raw.W-in[1]-in[3], 0), max(raw.H-in[0]-in[2], 0)}
			part, cut = part.Intersect(ir), true
		}
		if cut {
			clip = clip.Intersect(e.posedRect(a, part))
		}
		if st.clips() {
			clip = clip.Intersect(st.clipTo(e.innerBox(a)))
		}
	}
	raw := e.absRect(id)
	part, _ := e.visiblePart(id, raw)
	if st := e.paintStyle(id); st.ClipInset.IsSet() {
		in := st.ClipInset.Edges(raw.W, raw.H)
		ir := Rect{raw.X + in[3], raw.Y + in[0], max(raw.W-in[1]-in[3], 0), max(raw.H-in[0]-in[2], 0)}
		part = part.Intersect(ir)
	}
	shown := e.posedRect(id, part)
	vis := shown.Intersect(clip)
	if vis.W > 0 && vis.H > 0 {
		return vis, true
	}
	full := e.shownBox(id)
	if full.W > 0 && full.H > 0 {
		return full, true
	}
	return Rect{}, false
}

// navCandidates returns the visible focusable controls in the current
// scope, in focus order, with each control's clipped visible box.
func navCandidates(e *engine, modal int, popover nodeID, window Rect) []navCandidate {
	var out []navCandidate
	var anchored map[nodeID][]nodeID
	var walk func(id nodeID, clip Rect)
	walk = func(id nodeID, clip Rect) {
		n := e.n(id)
		if n.flags&(flagHidden|flagRemoved|flagExiting|flagDisabled) != 0 || e.inertRoot(id) {
			return
		}
		x := e.ext[id]
		if x != nil && x.ignore {
			return
		}
		st := e.paintStyle(id)
		if st.Invisible {
			return
		}
		if n.lifted {
			clip = window
		}
		if n.kind == kindGroup {
			for c := n.first; c != 0; c = e.n(c).next {
				walk(c, clip)
			}
			return
		}
		raw := e.absRect(id)
		if poseCollapsed(e, id, raw) {
			return
		}
		part, cut := e.visiblePart(id, raw)
		if ci := st.ClipInset; ci.IsSet() {
			in := ci.Edges(raw.W, raw.H)
			ir := Rect{raw.X + in[3], raw.Y + in[0], max(raw.W-in[1]-in[3], 0), max(raw.H-in[0]-in[2], 0)}
			part, cut = part.Intersect(ir), true
		}
		shown := e.posedRect(id, part)
		vis := shown.Intersect(clip)
		if id != e.focused && n.flags&(flagFocusable|flagTextInput) != 0 && (x == nil || !x.noTab) && vis.W > 0 && vis.H > 0 {
			out = append(out, navCandidate{id: id, box: vis})
		}
		childClip := clip
		if cut {
			childClip = childClip.Intersect(shown)
		}
		if st.clips() {
			childClip = childClip.Intersect(st.clipTo(e.innerBox(id)))
		}
		walkKids := !childClip.Empty() || e.matches != nil
		if walkKids && n.deferred {
			if vis.Empty() && n.flags&(flagOverflows|flagPosed|flagMoving) == 0 && e.matches == nil && len(anchored) == 0 {
				walkKids = false
			} else {
				e.realize(id)
				n = e.n(id)
			}
		}
		if walkKids {
			for c := n.first; c != 0; c = e.n(c).next {
				walk(c, childClip)
			}
		}
		for _, r := range anchored[id] {
			walk(r, window)
		}
	}
	if popover != 0 {
		walk(popover, window)
		return out
	}
	from, start := e.root, 0
	if modal >= 0 {
		from, start = e.layers[modal].root, modal+1
	}
	for _, l := range e.layers[start:] {
		if l.anchor != 0 && !l.waits && l.flags&(layerNoInput|layerNoTab|layerWindow) == 0 {
			if anchored == nil {
				anchored = map[nodeID][]nodeID{}
			}
			anchored[l.anchor] = append(anchored[l.anchor], l.root)
		}
	}
	walk(from, window)
	for _, l := range e.layers[start:] {
		if l.anchor == 0 && !l.waits && l.flags&(layerNoInput|layerNoTab|layerWindow) == 0 {
			walk(l.root, window)
		}
	}
	return out
}

// inFocusDirection reports whether dst lies in dir from src, as Android's
// FocusFinder.isCandidate does: its far edge is past src's, and it is not
// only beside src.
func inFocusDirection(src, dst Rect, dir FocusDirection) bool {
	sl, sr := src.X, src.X+src.W
	st, sb := src.Y, src.Y+src.H
	dl, dr := dst.X, dst.X+dst.W
	dt, db := dst.Y, dst.Y+dst.H
	switch dir {
	case FocusLeft:
		return (sr > dr || sl >= dr) && sl > dl
	case FocusRight:
		return (sl < dl || sr <= dl) && sr < dr
	case FocusUp:
		return (sb > db || st >= db) && st > dt
	case FocusDown:
		return (st < dt || sb <= dt) && sb < db
	default:
		return false
	}
}

// focusBeamsOverlap reports whether dst meets the beam cast from src in
// dir: the band across dir as wide as src, going out from it.
func focusBeamsOverlap(src, dst Rect, dir FocusDirection) bool {
	switch dir {
	case FocusLeft, FocusRight:
		return dst.Y+dst.H > src.Y && dst.Y < src.Y+src.H
	case FocusUp, FocusDown:
		return dst.X+dst.W > src.X && dst.X < src.X+src.W
	default:
		return false
	}
}

// focusDistances returns how far dst is from src along dir and across it.
// Overlap on an axis is no distance.
func focusDistances(src, dst Rect, dir FocusDirection) (major, minor float32) {
	switch dir {
	case FocusLeft:
		major = src.X - (dst.X + dst.W)
		minor = axisGap(src.Y, src.Y+src.H, dst.Y, dst.Y+dst.H)
	case FocusRight:
		major = dst.X - (src.X + src.W)
		minor = axisGap(src.Y, src.Y+src.H, dst.Y, dst.Y+dst.H)
	case FocusUp:
		major = src.Y - (dst.Y + dst.H)
		minor = axisGap(src.X, src.X+src.W, dst.X, dst.X+dst.W)
	case FocusDown:
		major = dst.Y - (src.Y + src.H)
		minor = axisGap(src.X, src.X+src.W, dst.X, dst.X+dst.W)
	}
	if major < 0 {
		major = 0
	}
	return major, minor
}

// axisGap returns the gap between two intervals, or 0 when they overlap.
func axisGap(a0, a1, b0, b1 float32) float32 {
	if a1 < b0 {
		return b0 - a1
	}
	if b1 < a0 {
		return a0 - b1
	}
	return 0
}

// landFocus gives id the keyboard focus the way Tab does: the ring shows,
// scroll containers reveal it with room for the ring, and onTabIn runs
// (selecting text in a field, tabbing into a web view, focusing a link in
// a RichText).
func landFocus(e *engine, id nodeID) {
	e.setFocus(id, true)
	if e.focused != id {
		return
	}
	e.reveal(id)
	if x := e.ext[id]; x != nil && x.onTabIn != nil {
		e.handle(func() { x.onTabIn(false) })
	}
}

func activateFocused(e *engine) bool {
	id := e.focused
	if id == 0 || !e.shown(id) || e.disabledIn(id, 0) || e.inert(id) || inertAncestor(e, id) || invisibleIn(e, id) {
		return false
	}
	if m := e.topModal(); m >= 0 && e.layerIndex(id) < m {
		return false
	}
	if hidden, unavail := e.unread(id); hidden || unavail {
		return false
	}
	n := e.n(id)
	x := e.ext[id]
	if x == nil {
		return false
	}
	// An open combobox chooses its highlighted option, as Enter does.
	if x.role == RoleComboBox && x.onKey != nil && activeDescendant(e, id) != 0 {
		took := false
		e.handle(func() { took = x.onKey(KeyEvent{Key: KeyEnter}) })
		if took {
			if !e.closed && !e.closing && e.focused != 0 {
				e.setFocus(e.focused, true)
			}
			return true
		}
	}
	// Text fields report false so the app can open an on-screen keyboard.
	if n.flags&flagTextInput != 0 {
		return false
	}
	// An inline link of a RichText.
	if tn, ok := x.widget.(*textNode); ok && tn.links && tn.isLink(tn.fl) {
		e.setFocus(id, true)
		e.handle(func() { tn.open(tn.fl) })
		if !e.closed && !e.closing && e.tips != nil {
			e.tips.keyed(id)
		}
		return true
	}
	if e.pointerOnly(id) || x.onClick == nil {
		return false
	}
	// A menu item inside an open drawn menu or MenuBase activates through
	// the menu's Enter path so submenus open with the keyboard highlight.
	if isMenuItemRole(x.role) {
		if li := e.layerIndex(id); li >= 0 {
			l := e.layers[li]
			if l.flags&layerNoInput == 0 {
				if tx := e.ext[l.root]; tx != nil && tx.role == RoleMenu && tx.onKey != nil {
					e.setFocus(id, true)
					took := false
					e.handle(func() { took = tx.onKey(KeyEvent{Key: KeyEnter}) })
					if took {
						if !e.closed && !e.closing && e.tips != nil {
							e.tips.keyed(id)
						}
						return true
					}
				}
			}
		}
	}
	e.setFocus(id, true)
	e.activate(id)
	if !e.closed && !e.closing && e.tips != nil {
		e.tips.keyed(id)
	}
	return true
}

func isMenuItemRole(r AccessRole) bool {
	return r == RoleMenuItem || r == RoleMenuItemCheckBox || r == RoleMenuItemRadio
}

// poseCollapsed reports whether id's pose flattens it to nothing on screen,
// as style.Scale(0) (encoded as 1e-6) or an edge-on 3D turn does.
func poseCollapsed(e *engine, id nodeID, raw Rect) bool {
	if e.n(id).flags&(flagPosed|flagMoving) == 0 {
		return false
	}
	m, ok := e.matrixOf(id, raw)
	if !ok {
		return false
	}
	if _, inv := m.Inverse(); !inv {
		return true
	}
	if !m.Perspective() {
		return m.A*m.A+m.B*m.B <= 1e-10 || m.C*m.C+m.D*m.D <= 1e-10
	}
	b := m.Bounds(rectScene(raw))
	return b.W <= 1e-3 || b.H <= 1e-3
}

// invisibleIn reports whether id or an ancestor is styled Invisible.
func invisibleIn(e *engine, id nodeID) bool {
	for ; id != 0; id = e.n(id).parent {
		if e.paintStyle(id).Invisible {
			return true
		}
	}
	return false
}

// inertAncestor reports whether id or an ancestor is in engine.inertRoots.
func inertAncestor(e *engine, id nodeID) bool {
	if len(e.inertRoots) == 0 {
		return false
	}
	for ; id != 0; id = e.n(id).parent {
		if e.inertRoot(id) {
			return true
		}
	}
	return false
}
