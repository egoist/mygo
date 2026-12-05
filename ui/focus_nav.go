package ui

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
// call at the start of the view, or between frames, is not a frame behind
// the boxes on screen.
//
// Where the focus can go is the focus order of the current scope: the
// dialog on top, or the open popover the focus is inside. Disabled, hidden
// and fully clipped controls are skipped. Nothing wraps: with nowhere
// further, the focus stays and MoveFocus reports false.
//
// A focus group steps the way its arrow keys do, including around from
// the last control to the first. A slider or a text field in the group
// keeps the directions the group moves with, and MoveFocus reports false
// so the app can apply them itself (a step of the slider, a move of the
// caret). Outside a group, MoveFocus leaves a slider or a text field for
// the control in that direction; it does not change a value or a caret.
// Check FocusTakesText before calling it when the pad should edit text.
//
// An open select or menu keeps the focus and moves its highlight the way
// the arrow keys do. Up and Down do that in a select; every direction does
// in a menu. ActivateFocused then chooses the highlighted option, as Enter
// does. A closed select or menu button does not open: ActivateFocused
// opens it, and MoveFocus moves on to the next control.
//
// Taken means the focus moved, or an open menu or select took the
// direction: up and down move a select's highlight, and every direction
// moves a menu's, while left and right stay on an open select's trigger
// so the popup does not lose the focus. The focus ring shows, and a
// control the focus moves to scrolls into view with room for the ring,
// as Tab does.
//
// Call it when the direction is pressed, not on every frame. A List keeps
// one focus and moves its own cursor with the arrow keys; MoveFocus leaves
// the list for another control, and the app moves the cursor itself when
// the list is focused.
func (c *Context) MoveFocus(dir FocusDirection) bool {
	if c == nil {
		return false
	}
	rt := c.runtime()
	if rt == nil {
		return false
	}
	return rt.moveFocusDirection(dir)
}

// ActivateFocused does what a press of the focused control does, as
// assistive technology's press does, and reports whether it did.
//
// A button, link, checkbox, switch, radio or toggle clicks. A menu button
// opens its menu. An open select or menu chooses the option its highlight
// is on, as Enter does, and reports true. A text field, a disabled
// control, one that ignores input, and a focus with nothing to press
// report false, so the app can do what the control does not: open an
// on-screen keyboard when the focus takes text.
//
// Call it when the button is pressed, not on every frame: at the start of
// the view, or between frames. The control built afterwards reports the
// click.
func (c *Context) ActivateFocused() bool {
	if c == nil {
		return false
	}
	rt := c.runtime()
	if rt == nil {
		return false
	}
	return rt.activateFocused()
}

func (rt *engine) moveFocusDirection(dir FocusDirection) bool {
	key, ok := dir.key()
	if !ok {
		return false
	}
	if rt.directionInPopup(dir, key) {
		return true
	}
	if g := rt.groupOf(rt.focused); g != 0 && rt.groupUses(g, dir) {
		// The arrows would move inside the group, or the control would
		// take them. Either way they would not leave the group.
		if rt.focusKeepsDirection(key) {
			return false
		}
		if rt.groupKey(0, key) {
			return true
		}
	}
	return rt.spatialFocus(dir)
}

// directionInPopup reports whether an open select or menu took dir, and
// moves its highlight the way the arrow keys do. A select takes up and
// down only; the other directions stay on its trigger. A menu takes every
// direction.
func (rt *engine) directionInPopup(dir FocusDirection, key Key) bool {
	s := rt.states[rt.focused]
	if s == nil || s.activeDescendant == 0 {
		return false
	}
	switch s.role {
	case RoleMenu:
		rt.queueKey(key)
		return true
	case RolePopUpButton:
		if dir != FocusUp && dir != FocusDown {
			return true // the open popup keeps the focus
		}
		rt.queueKey(key)
		return true
	default:
		return false
	}
}

// groupUses reports whether group g moves the focus with dir, as its
// arrow keys do.
func (rt *engine) groupUses(g uint64, dir FocusDirection) bool {
	info := rt.groups[g]
	switch dir {
	case FocusLeft, FocusRight:
		return info.orient&Horizontal != 0
	case FocusUp, FocusDown:
		return info.orient&Vertical != 0
	default:
		return false
	}
}

// focusKeepsDirection reports whether the focused control takes key itself,
// as a text field takes the arrows that move its caret and a slider the
// arrows that change its value. A select or a menu button registers the
// arrows too, to open; those stay with MoveFocus, and ActivateFocused
// opens them.
func (rt *engine) focusKeepsDirection(key Key) bool {
	s := rt.states[rt.focused]
	if s == nil {
		return false
	}
	k := keyEvent{key: key}
	if s.editor != nil && s.flags&flagEditable != 0 && s.editor.wants(k) {
		return true
	}
	if s.role == RolePopUpButton || s.role == RoleMenuButton || s.flags&flagMenuButton != 0 {
		return false
	}
	for _, r := range rt.regs {
		if r.id == s.id && !r.overlay && r.mods == 0 && r.key == key {
			return true
		}
	}
	return false
}

// queueKey hands key to the focused control on the next frame, as a key
// press does. Menus and selects read it while they build.
func (rt *engine) queueKey(key Key) {
	rt.keys = append(rt.keys, keyEvent{key: key})
	rt.focusVisible = true
	rt.requestFrame()
}

func (dir FocusDirection) key() (Key, bool) {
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

// spatialFocus moves the focus to the nearest visible control in dir.
// The score is Android's FocusFinder: a control in the beam cast from the
// focused one wins over one merely nearby, then the distance along dir
// outweighs the distance across it. The same score keeps the earlier
// control in the focus order, so a tie does not flicker.
func (rt *engine) spatialFocus(dir FocusDirection) bool {
	src, ok := rt.navSource(dir)
	if !ok {
		return false
	}
	modal := rt.modal
	anchor := rt.focusAnchor(rt.focused)
	bestScore := float32(0)
	bestIndex := 0
	var best uint64
	found, beamOnly := false, false
	for i, id := range rt.focusOrder {
		if id == rt.focused {
			continue
		}
		sc := rt.focusScopes[i]
		if modal != 0 && sc.modal != modal || anchor != 0 && sc.anchor != anchor {
			continue
		}
		s := rt.states[id]
		if s == nil || s.vw <= 0 || s.vh <= 0 {
			continue
		}
		box := Rect{s.vx, s.vy, s.vw, s.vh}
		if !inFocusDirection(src, box, dir) {
			continue
		}
		beam := focusBeamsOverlap(src, box, dir)
		if beam && !beamOnly {
			// The first control in the beam drops every one beside it.
			beamOnly = true
			found = false
		}
		if beamOnly && !beam {
			continue
		}
		major, minor := focusDistances(src, box, dir)
		score := 13*major*major + minor*minor
		if !found || score < bestScore || score == bestScore && i < bestIndex {
			found = true
			best, bestScore, bestIndex = id, score, i
		}
	}
	if !found {
		return false
	}
	rt.landFocus(best)
	return true
}

// navSource is the box MoveFocus measures from: the focused control's
// visible box, or its full box when it has scrolled out of view, or an
// edge of the window when nothing is focused.
func (rt *engine) navSource(dir FocusDirection) (Rect, bool) {
	if s := rt.states[rt.focused]; s != nil {
		if s.vw > 0 && s.vh > 0 {
			return Rect{s.vx, s.vy, s.vw, s.vh}, true
		}
		r := transformRect(s.world, Rect{s.x, s.y, s.w, s.h})
		if r.W > 0 && r.H > 0 {
			return r, true
		}
	}
	w, h := rt.painted[0], rt.painted[1]
	if w <= 0 || h <= 0 {
		return Rect{}, false
	}
	switch dir {
	case FocusDown:
		return Rect{0, -1, w, 0}, true
	case FocusUp:
		return Rect{0, h + 1, w, 0}, true
	case FocusRight:
		return Rect{-1, 0, 0, h}, true
	case FocusLeft:
		return Rect{w + 1, 0, 0, h}, true
	default:
		return Rect{}, false
	}
}

// focusAnchor returns the popover the focused element is inside, 0 when
// it is not in one. MoveFocus stays there, as it stays in a dialog.
func (rt *engine) focusAnchor(id uint64) uint64 {
	for i, fid := range rt.focusOrder {
		if fid == id {
			return rt.focusScopes[i].anchor
		}
	}
	return 0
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
// an editor selects its text, and the containers around it scroll it into
// view with room for the ring.
func (rt *engine) landFocus(id uint64) {
	rt.focused = id
	rt.focusVisible = true
	rt.blinkStart = rt.now()
	s := rt.states[id]
	if s != nil && s.editor != nil {
		s.editor.selectAll()
	}
	rt.reveal(id)
	if s != nil && s.webView != nil {
		rt.host.tabIntoWebView(s.webView, false)
	}
	rt.requestFrame()
}

func (rt *engine) activateFocused() bool {
	s := rt.states[rt.focused]
	if s == nil || s.flags&flagDisabled != 0 || s.ignoreInput || s.accessHidden || s.accessDisabled {
		return false
	}
	// The highlight stands for the focus while a select or a menu is open.
	// Enter chooses it; clicking the trigger would only close the popup.
	if s.activeDescendant != 0 && (s.role == RoleMenu || s.role == RolePopUpButton) {
		rt.queueKey(KeyEnter)
		return true
	}
	if s.flags&flagMenuButton != 0 {
		rt.openMenuButton(s, true)
		rt.focusVisible = true
		rt.requestFrame()
		return true
	}
	if s.flags&flagClickable != 0 {
		s.click(0)
		rt.focusVisible = true
		rt.requestFrame()
		return true
	}
	return false
}
