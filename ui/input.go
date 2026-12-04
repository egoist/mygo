package ui

import (
	"runtime"
	"slices"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/reactive"
	"github.com/egoist/mygo/style"
)

// macOS is set on macOS, where Control-click is a right-click.
const macOS = runtime.GOOS == "darwin"

// contextMenu opens the context menu of id or the innermost element
// around it with one at p, for the keyboard when keys is set, and reports
// whether there was one.
func (e *engine) contextMenu(id nodeID, p Point, keys bool) bool {
	for at := id; at != 0; at = e.n(at).parent {
		n := e.n(at)
		if n.flags&flagDisabled != 0 {
			return false
		}
		if x := e.ext[at]; x != nil && x.onMenu != nil {
			e.handle(func() {
				if !keys {
					// What a right-click chooses, as a row, before the
					// menu acting on it opens: none for a row whose item
					// went since it was placed (menuGone).
					e.menuGone = false
					for c := id; c != 0; c = e.n(c).parent {
						if x := e.ext[c]; x != nil && x.menuPress != nil {
							x.menuPress()
						}
					}
					if e.menuGone {
						e.menuGone = false
						return
					}
				}
				x.onMenu(p, keys)
			})
			return true
		}
	}
	return false
}

// KeyEvent is a key pressed. Key is what the layout names it, and Code
// where it is on the keyboard. A key with no name, as a modifier pressed
// on its own (Shift, Super), a lock key or one of the keypad's, comes by
// Code alone, Key KeyUnknown, to OnKey and OnKeyUp and nowhere else:
// taking it keeps it from the system, as Alt opening the menu bar.
type KeyEvent struct {
	Key  Key
	Code KeyCode
	// Physical is the key by its place on the keyboard, whatever the
	// layout, where the platform tells it: KeyW for the key in W's place,
	// as games read WASD. KeyUnknown where it does not.
	Physical Key
	Mods     Modifiers
	Repeat   bool
}

// PointerEvent is the pointer pressing, moving or releasing on an element.
type PointerEvent struct {
	Kind PointerEventKind
	// X and Y are where the pointer is, in the element's box; Window in the
	// window.
	X, Y   float32
	Window Point
	// Button is the button pressed or released: 0 the primary, 1 the
	// secondary, 2 the middle. The moves of a press tell the button
	// pressing, which is how a drag tells the primary button from the
	// others.
	Button int
	Clicks int
	Mods   Modifiers
	// Pointer is the device pressing or moving, as Pointer Events'
	// pointerType, and Pressure how hard it presses, from 0 to 1: a
	// pen's or a finger's where the system tells it, else, as for a
	// mouse, 0.5 while a button is down and 0 while none is. A pen's
	// pressure changing where it stands comes as a PointerMove: a
	// signature pad widens its stroke with it.
	Pointer  PointerType
	Pressure float32
}

// PointerEventKind is what the pointer did.
type PointerEventKind uint8

const (
	PointerPress PointerEventKind = iota + 1
	PointerMove
	PointerRelease
	PointerCancel
)

// shortcut is a key a component listens to while it lasts.
type shortcut struct {
	mods Modifiers
	key  Key
	fn   func()
	// at is the element it was made in, which a modal layer above holds
	// it in.
	at nodeID
	// when, unless nil, reports whether it takes the key now, as a
	// router's back only while it can go back: a key no shortcut takes
	// goes on, as Android's back leaves the app.
	when func() bool
	// router is the *Router whose back it is, which a gesture going back
	// takes the page of (router_swipe.go): an any, as a field of type
	// *Router would have every app link the Router's methods.
	router any
}

// Shortcut runs fn when key is pressed with mods, anywhere in the window,
// unless the element with the focus takes it, for as long as the component
// calling it lasts.
func Shortcut(mods Modifiers, key Key, fn func()) {
	shortcutWhen(here(), mods, key, nil, fn)
}

// shortcutWhen is Shortcut taking the key only while when reports true.
func shortcutWhen(c *Context, mods Modifiers, key Key, when func() bool, fn func()) *shortcut {
	if c.parent == 0 {
		panic(madeOutside())
	}
	e := c.e
	s := &shortcut{mods: mods, key: key, fn: fn, at: c.parent, when: when}
	e.shortcuts = append(e.shortcuts, s)
	reactive.OnCleanup(func() {
		for i, o := range e.shortcuts {
			if o == s {
				e.shortcuts = append(e.shortcuts[:i], e.shortcuts[i+1:]...)
				return
			}
		}
	})
	return s
}

// takes reports whether the shortcut takes its key now.
func (s *shortcut) takes() bool {
	if s.when == nil {
		return true
	}
	on := false
	reactive.Untrack(func() struct{} { on = s.when(); return struct{}{} })
	return on
}

// shortcutTakes reports whether a shortcut of the window takes k now,
// which an element typing to choose leaves to it.
func (e *engine) shortcutTakes(k KeyEvent) bool {
	for _, s := range e.shortcuts {
		if s.key == k.Key && s.mods == k.Mods && !e.shortcutHeld(s.at) && s.takes() {
			return true
		}
	}
	return false
}

// handle runs an event handler: untracked, outside any owned scope, its
// changes batched.
func handle(fn func()) { reactive.Handle(fn) }

// hit returns the topmost node at p that takes the pointer, 0 for none.
func (e *engine) hit(p Point) nodeID {
	if len(e.layers) > 0 {
		if h, took := e.hitLayers(p); took {
			return h
		}
	}
	return e.hitIn(e.root, p, 0, 0)
}

func (e *engine) hitIn(id nodeID, p Point, ox, oy float32) nodeID {
	n := e.n(id)
	if n.flags&(flagHidden|flagRemoved|flagExiting) != 0 || len(e.inertRoots) > 0 && slices.Contains(e.inertRoots, id) {
		return 0
	}
	if x := e.ext[id]; x != nil && x.ignore {
		return 0
	}
	x, y := ox+n.x, oy+n.y
	if len(e.stickies) > 0 && e.isSticky(id) {
		dx, dy := e.stickyShift(id)
		x, y = x+dx, y+dy
	}
	if n.kind != kindGroup {
		p = e.unposeAt(id, Rect{x, y, n.w, n.h}, p)
		st := e.style(id)
		if st.Invisible {
			return 0
		}
		if st.ClipInset.IsSet() && insetHides(st, Rect{x, y, n.w, n.h}, p) {
			return 0 // what the clip hides takes no clicks
		}
		if cr, ok := e.visiblePart(id, Rect{x, y, n.w, n.h}); ok && !cr.Contains(p) {
			return 0
		}
	}
	if n.kind == kindGroup {
		x, y = ox, oy
	} else if !(Rect{x, y, n.w, n.h}).Contains(p) {
		if n.first == 0 || n.flags&(flagOverflows|flagPosed|flagMoving) == 0 {
			return 0
		}
		if st := e.style(id); st.Overflow != 0 && st.Overflow != style.Visible {
			return 0
		}
	}
	cx, cy := x, y
	if xe := e.ext[id]; xe != nil {
		cx -= xe.scrollX + xe.overX
		cy -= xe.scrollY + xe.overY
	}
	if n.kind == kindGroup {
		cx, cy = ox, oy
	}
	if e.zUsed && n.kind != kindGroup && e.zOrdered(id) {
		// Those painted last first, groups flattened.
		base := e.zKids(id)
		for i := len(e.zBuf) - 1; i >= base; i-- {
			if h := e.hitIn(e.zBuf[i], p, cx, cy); h != 0 {
				e.zBuf = e.zBuf[:base]
				return h
			}
		}
		e.zBuf = e.zBuf[:base]
	} else {
		for c := n.last; c != 0; c = e.n(c).prev {
			if h := e.hitIn(c, p, cx, cy); h != 0 {
				return h
			}
		}
	}
	if n.kind != kindGroup && (Rect{x, y, n.w, n.h}).Contains(p) && n.flags&(flagClickable|flagHovers|flagFocusable|flagTextInput|flagDragWindow) != 0 && e.takesAt(id, p, Rect{x, y, n.w, n.h}) {
		return id
	}
	if n.kind != kindGroup && (Rect{x, y, n.w, n.h}).Contains(p) && e.ext[id] != nil {
		if e.ext[id].onScroll != nil && e.takesAt(id, p, Rect{x, y, n.w, n.h}) {
			return id
		}
		if e.hitScroller == 0 && e.overflowing(id) {
			// The innermost scroll container at p, whose bars show, though
			// it takes no clicks.
			e.hitScroller = id
		}
	}
	return 0
}

// targets returns the node at p and its ancestors, innermost first, in
// buf.
func (e *engine) chain(id nodeID, fn func(nodeID) bool) {
	for ; id != 0; id = e.n(id).parent {
		if fn(id) {
			return
		}
	}
}

// event handles an input event of the surface, and reports whether the
// content took it (for dragged files).
func (e *engine) event(ev platform.SurfaceEvent) bool {
	defer e.ctx.enter()()
	defer e.focusInput()
	if e.zoomed() {
		e.fromWindow(&ev)
	}
	if inspectorBuilt && e.insp != nil {
		if e.insp.event(&ev) {
			return false
		}
		defer e.insp.handled()
	}
	for _, w := range e.watchers {
		// What features see of the events first (keys held, ObserveInput,
		// presses outside elements).
		w(&ev)
	}
	switch ev.Kind {
	case platform.PointerDown:
		e.byFinger = ev.Touch
	case platform.KeyPressed:
		e.byFinger = false
		fallthrough
	case platform.TextInput, platform.SurfaceCommand:
		if e.touch != nil {
			e.touch.typed()
		}
	}
	if ev.Kind >= platform.PointerMove && ev.Kind <= platform.PointerUp {
		e.ptr, e.pressure = pointerOf(&ev, e.pressed != 0 || ev.Kind == platform.PointerDown)
	}
	if ev.Touch && e.touch != nil && ev.Kind >= platform.PointerMove && ev.Kind <= platform.PointerLeave && e.touch.pointer(&ev) {
		// What a finger does beyond a press (touch.go): it pans, flings
		// and long-presses.
		return false
	}
	switch ev.Kind {
	case platform.PointerMove:
		e.pointerMoved(Point{float32(ev.X), float32(ev.Y)}, Modifiers(ev.Mods))
	case platform.PointerLeave:
		e.pointerIn = false
		e.setHover(0)
	case platform.PointerDown:
		e.pointerDown(Point{float32(ev.X), float32(ev.Y)}, ev.Button, ev.Clicks, Modifiers(ev.Mods))
	case platform.PointerUp:
		e.pointerUp(Point{float32(ev.X), float32(ev.Y)}, ev.Button, ev.Canceled, Modifiers(ev.Mods))
		if ev.Touch {
			// A finger has no hover: nothing stays under it as it lifts.
			e.pointerIn = false
			e.setHover(0)
		}
	case platform.PointerCancel:
		e.pointerUp(e.pointer, 0, true, 0)
	case platform.PointerScroll:
		e.setMods(Modifiers(ev.Mods))
		e.wheel = ScrollEvent{X: float32(ev.X), Y: float32(ev.Y), DX: float32(ev.DX), DY: float32(ev.DY),
			Precise: ev.Precise, Momentum: ev.Momentum, Mods: Modifiers(ev.Mods)}
		return e.scroll(Point{float32(ev.X), float32(ev.Y)}, float32(ev.DX), float32(ev.DY), ev.Precise)
	case platform.KeyPressed:
		took := e.key(KeyEvent{Key: Key(ev.Key), Code: KeyCode(ev.Code), Physical: Key(ev.PhysicalKey), Mods: Modifiers(ev.Mods), Repeat: ev.Repeat})
		if ev.Handled != nil {
			// A key that types, taken by an element taking text itself,
			// still goes to the input method (keyTypes).
			*ev.Handled = took && !e.keyTypes
		}
		// The backends hear whether the content took the key: a menu's
		// shortcut does not run for a key a field acted on (Ctrl+V on
		// Windows pastes once), nor Android's back close the app a
		// Router went back in.
		return took
	case platform.RawKeyPressed:
		return e.rawKey(KeyEvent{Code: KeyCode(ev.Code), Physical: Key(ev.PhysicalKey), Mods: Modifiers(ev.Mods), Repeat: ev.Repeat})
	case platform.ModifiersChanged:
		e.setMods(Modifiers(ev.Mods))
		// What the pointer is over hears of them, as a link shown while
		// Cmd is held.
		if e.pointerIn && e.pressed == 0 {
			e.track(e.pointer)
		}
	case platform.TextInput:
		e.textEvent(ev)
	case platform.TextComposition:
		e.compositionEvent(ev)
	case platform.SurfaceBlur, platform.SurfaceFocus:
		on := ev.Kind == platform.SurfaceFocus
		if !on {
			e.setHover(0)
		}
		e.unfocused = !on
		if e.activeFn != nil {
			e.activeFn(on)
		}
	case platform.AccessibilityOn:
		e.access, e.live = true, nil
		e.mark(e.root, dirtyAccess)
	case platform.AccessAction:
		e.accessAction(ev)
	default:
		// What a feature the view uses handles (platform.go): files and
		// data dragged over, web views' keys, fingers.
		if fn := e.events[ev.Kind]; fn != nil {
			return fn(ev)
		}
	}
	return false
}

// pointerMoved follows the pointer: hover, and a press's moves.
func (e *engine) pointerMoved(p Point, mods Modifiers) {
	e.pointer, e.pointerIn = p, true
	e.setMods(mods)
	if e.gesture != nil && e.gesture.move(p) {
		return
	}
	if e.barDrag.id != 0 {
		e.dragBar(p)
		return
	}
	if e.pressed != 0 {
		// The moves of a press tell the button pressing, as a slider
		// moves for the primary button's alone.
		e.pointerTo(e.pressed, PointerMove, p, e.pressButton, 0)
		return
	}
	e.hoverAt(p)
	e.track(p)
	e.overBars(p)
}

// hoverAt moves the hover to what is at p.
func (e *engine) hoverAt(p Point) {
	h, under := e.hitUnder(p)
	e.setHover(h)
	e.setUnder(under)
}

// hitUnder returns the node at p, as hit does, and the innermost node at
// p within the scroll containers p is over, which take no clicks but show
// their bars to the pointer (scrollbar.go).
func (e *engine) hitUnder(p Point) (hit, under nodeID) {
	e.hitScroller = 0
	h := e.hit(p)
	s := e.hitScroller
	e.hitScroller = 0
	if s == 0 || h == s {
		return h, h
	}
	for a := s; a != 0; a = e.n(a).parent {
		if a == h {
			return h, s
		}
	}
	if h == 0 {
		return h, s
	}
	return h, h
}

// setUnder moves what the pointer is over, for the scroll bars, to id:
// the scroll containers it entered or left paint anew.
func (e *engine) setUnder(id nodeID) {
	if id == e.under {
		return
	}
	for _, c := range [2]nodeID{e.under, id} {
		for a := c; a != 0; a = e.n(a).parent {
			if e.n(a).flags&flagRemoved != 0 {
				break
			}
			e.barsHover(a)
		}
	}
	e.under = id
}

// pointerTracker is a widget that follows the pointer over its element,
// not only while pressed, as a rich text does over its links: it returns
// the cursor there, 0 for its element's.
type pointerTracker interface {
	pointerOver(x, y float32) style.Cursor
}

// track tells the hovered node's widget where the pointer is, if it
// follows it.
func (e *engine) track(p Point) {
	// The innermost element following the pointer's moves hears them.
	for id := e.hovered; id != 0; id = e.n(id).parent {
		if xe := e.ext[id]; xe != nil && xe.onMove != nil {
			r := e.absRect(id)
			fn := xe.onMove
			e.handle(func() { fn(p.X-r.X, p.Y-r.Y) })
			break
		}
	}
	// The innermost that follows it, as an editor whose rows the pointer
	// is over.
	var t pointerTracker
	id := e.hovered
	for ; id != 0 && t == nil; id = e.n(id).parent {
		if x := e.ext[id]; x != nil {
			t, _ = x.widget.(pointerTracker)
		}
		if t != nil {
			break
		}
	}
	if t == nil {
		return
	}
	r := e.absRect(id)
	p = e.unpose(id, p)
	var c style.Cursor
	e.handle(func() { c = t.pointerOver(p.X-r.X, p.Y-r.Y) })
	if c == 0 {
		e.updateCursor()
	} else if c != e.cursor {
		e.cursor = c
		e.host.setCursor(c)
	}
}

// rehover finds what is under the pointer after a frame moved things.
func (e *engine) rehover() {
	if e.pointerIn && e.pressed == 0 {
		e.hoverAt(e.pointer)
	}
	if e.hoverLost {
		// The hovered node went, the pointer elsewhere or pressing: what
		// held it is left.
		e.setHover(e.hovered)
	}
}

// setHover moves the hover to id and its ancestors.
func (e *engine) setHover(id nodeID) {
	if id == 0 {
		e.setUnder(0)
	}
	if id == e.hovered && !e.hoverLost {
		return
	}
	e.hovered, e.hoverLost = id, false
	// Leave what the pointer left, enter what it entered: the chains of
	// the nodes it was in, as entered, and is in now. A handler moving
	// the hover again makes its own chain.
	old := e.hoverChain
	next := e.hoverNext[:0]
	for a := id; a != 0; a = e.n(a).parent {
		next = append(next, movingRef{a, e.n(a).gen})
	}
	e.hoverChain, e.hoverNext = next, nil
	for _, r := range old {
		if !e.alive(r.id, r.gen) || hoverHas(next, r) {
			continue
		}
		e.setState(r.id, stateHover, false)
		if x := e.ext[r.id]; x != nil && x.onHover != nil {
			e.handle(func() { x.onHover(false) })
		}
	}
	for _, r := range next {
		if hoverHas(old, r) || !e.alive(r.id, r.gen) {
			continue
		}
		if e.n(r.id).flags&flagDisabled == 0 {
			e.setState(r.id, stateHover, true)
		}
		if x := e.ext[r.id]; x != nil && x.onHover != nil {
			e.handle(func() { x.onHover(true) })
		}
	}
	if e.hoverNext == nil {
		e.hoverNext = old[:0]
	}
	if id == 0 && e.barOver != 0 {
		e.overBars(e.pointer)
	}
	e.updateCursor()
	if e.tips != nil {
		e.tips.update()
	}
}

// hoverHas reports whether the chain of the hover holds r.
func hoverHas(chain []movingRef, r movingRef) bool {
	for _, c := range chain {
		if c == r {
			return true
		}
	}
	return false
}

// updateCursor shows the cursor of the innermost hovered node that sets
// one.
func (e *engine) updateCursor() {
	c := style.CursorDefault
	// Over a scroll bar, the arrow.
	e.chain(e.hovered, func(a nodeID) bool {
		if e.barOver != 0 {
			return true
		}
		if cur := e.style(a).Cursor; cur != 0 {
			c = cur
			return true
		}
		if x := e.ext[a]; x != nil && x.props != nil {
			// What it tells, as being busy (access_props.go).
			if cur := x.props.cursor(); cur != 0 {
				c = cur
				return true
			}
		}
		return false
	})
	if c != e.cursor {
		e.cursor = c
		e.host.setCursor(c)
	}
}

// pointerDown presses the node under the pointer: focuses it, and tells
// it.
func (e *engine) pointerDown(p Point, button, clicks int, mods Modifiers) {
	e.pointer = p
	e.setMods(mods)
	e.menuRelease = nil
	if e.tips != nil {
		e.tips.pressed()
	}
	// A press outside the layers dismisses them, and a modal one or a
	// menu takes it.
	if e.pressOutside(p) {
		return
	}
	if button == 0 && e.barPress(p) {
		return
	}
	if e.gesture != nil {
		e.gesture.press(p, button)
	}
	id := e.hit(p)
	// The secondary button, or Control with the primary one on macOS,
	// opens the innermost context menu.
	if button == 1 || button == 0 && mods&Ctrl != 0 && macOS {
		if e.contextMenu(e.deepHit(p), p, false) {
			return
		}
	}
	// The innermost that takes presses, or the focus, unless it or what
	// holds it is disabled.
	var target nodeID
	e.chain(id, func(a nodeID) bool {
		n := e.n(a)
		if n.flags&flagDisabled != 0 {
			target = 0
			return true
		}
		if target == 0 && n.flags&(flagClickable|flagFocusable|flagTextInput|flagDragWindow) != 0 {
			target = a
		}
		return false
	})
	// A handle that moves the window (DragWindow) and takes nothing else
	// moves it, or does what a double click on a title bar does.
	if target != 0 && button == 0 && e.dragWin != nil && e.n(target).flags&(flagClickable|flagFocusable|flagTextInput|flagDragWindow) == flagDragWindow {
		e.setFocus(0, false)
		e.dragWin(target, clicks)
		return
	}
	focus := target
	for focus != 0 && e.n(focus).flags&(flagFocusable|flagTextInput) == 0 {
		focus = e.n(focus).parent
	}
	// A press in a layer that keeps the focus, as a combobox's options,
	// or on what keeps it, leaves it where it is.
	keep := false
	if x := e.ext[target]; target != 0 && x != nil {
		keep = x.keepFocus
	}
	if i := e.layerIndex(id); !keep && (id == 0 || i < 0 || e.layers[i].flags&layerKeepFocus == 0) {
		e.setFocus(focus, false)
	}
	if target == 0 {
		return
	}
	e.pressed, e.pressButton = target, button
	e.pressTaken = false
	if button == 0 {
		e.setState(target, statePressed, true)
	}
	e.pointerTo(target, PointerPress, p, button, clicks)
}

// pointerTo tells id's pointer handler of an event.
func (e *engine) pointerTo(id nodeID, k PointerEventKind, p Point, button, clicks int) {
	x := e.ext[id]
	if x == nil || x.onPointer == nil {
		return
	}
	r := e.absRect(id)
	at := e.unpose(id, p)
	ev := PointerEvent{Kind: k, X: at.X - r.X, Y: at.Y - r.Y, Window: p, Button: button, Clicks: clicks, Mods: e.mods,
		Pointer: e.ptr, Pressure: e.pressure}
	if k == PointerRelease || k == PointerCancel {
		ev.Pressure = 0
	}
	e.handle(func() { x.onPointer(ev) })
}

// pointerUp releases a press, clicking what it pressed if the pointer is
// still on it.
func (e *engine) pointerUp(p Point, button int, canceled bool, mods Modifiers) {
	if p != e.pointer && (e.pressed != 0 || e.gesture != nil || e.barDrag.id != 0) {
		// A release away from where the pointer last moved, as one the
		// system sent no moves before, moves the press there first: a
		// text selected from the press to the release, an element
		// dragged to it.
		e.pointerMoved(p, mods)
	}
	e.pointer = p
	e.setMods(mods)
	if e.gesture != nil && e.gesture.release(p, canceled) {
		e.rehover()
		return
	}
	if d := e.barDrag.id; d != 0 {
		e.endBarDrag(d)
		e.rehover()
		e.overBars(p)
		return
	}
	id := e.pressed
	if id == 0 {
		if f := e.menuRelease; f != nil {
			e.menuRelease = nil
			e.handle(func() { f(p) })
			e.rehover()
		}
		return
	}
	e.pressed = 0
	e.setState(id, statePressed, false)
	if e.n(id).flags&flagRemoved != 0 {
		return
	}
	kind := PointerRelease
	if canceled {
		kind = PointerCancel
	}
	e.pointerTo(id, kind, p, button, 0)
	if !canceled && button == 0 && !e.pressTaken && e.absRect(id).Contains(e.unpose(id, p)) {
		if x := e.ext[id]; x != nil && x.onClick != nil && e.n(id).flags&flagDisabled == 0 {
			e.click(x)
		}
	}
	e.rehover()
}

// activate clicks id, as Space or Enter on it does.
func (e *engine) activate(id nodeID) bool {
	if e.disabledIn(id, 0) {
		return false
	}
	if x := e.ext[id]; x != nil && x.onClick != nil {
		e.click(x)
		return true
	}
	return false
}

// click runs what clicking a node does: what choosing it does as an
// option of a popup (choose), then its OnClick.
func (e *engine) click(x *nodeExt) {
	if x.choose == nil {
		e.handle(x.onClick)
		return
	}
	choose, then := x.choose, x.onClick
	e.handle(func() {
		choose()
		then()
	})
}

// setFocus moves the keyboard focus to id (0 for none); keyboard says the
// keyboard moved it, which shows its ring.
func (e *engine) setFocus(id nodeID, keyboard bool) {
	// As the web's focus(): none for what a disabled, hidden or inert
	// element holds.
	if id != 0 && (e.disabledIn(id, 0) || !e.shown(id) || e.inert(id)) {
		return
	}
	if id == e.focused {
		if keyboard != e.focusVisible && id != 0 {
			e.focusVisible = keyboard
			e.setState(id, stateFocusVisible, keyboard)
			e.mark(id, dirtyPaint)
			if e.wakeFocus != nil {
				e.wakeFocus(id, id)
			}
		}
		return
	}
	old := e.focused
	e.focused, e.focusVisible = id, keyboard
	if old != 0 && e.n(old).flags&flagRemoved == 0 {
		if x := e.ext[old]; x != nil {
			if ed, ok := x.widget.(textEditor); ok {
				e.handle(ed.blur)
			}
		}
		e.setState(old, stateFocused|stateFocusVisible, false)
		e.mark(old, dirtyPaint)
		if x := e.ext[old]; x != nil && x.onFocus != nil {
			e.handle(func() { x.onFocus(false) })
		}
	}
	if id != 0 {
		e.setState(id, stateFocused, true)
		e.setState(id, stateFocusVisible, keyboard)
		e.mark(id, dirtyPaint)
		if x := e.ext[id]; x != nil && x.onFocus != nil {
			e.handle(func() { x.onFocus(true) })
		}
	}
	e.mark(e.root, dirtyAccess)
	if e.wakeFocus != nil {
		e.wakeFocus(old, id)
	}
	if e.tips != nil {
		e.tips.update()
	}
	for _, fn := range e.focusMoved {
		fn(old, id)
	}
}

// key handles a key: the focus and its ancestors, then shortcuts, then
// Tab and activation.
// rawKey gives a key no shortcut can name (KeyEvent) to the OnKey of the
// element with the focus, or of the innermost around it that takes it,
// and reports whether one did. It goes nowhere else in the window.
func (e *engine) rawKey(k KeyEvent) bool {
	e.setMods(k.Mods)
	took := false
	e.chain(e.focused, func(a nodeID) bool {
		if x := e.ext[a]; x != nil && x.onKey != nil {
			e.handle(func() { took = x.onKey(k) })
		}
		return took
	})
	return took
}

func (e *engine) key(k KeyEvent) bool {
	e.setMods(k.Mods)
	if k.Key == KeyEscape && e.gesture != nil && e.gesture.escape() {
		return true
	}
	took := false
	e.keyTypes = false
	e.chain(e.focused, func(a nodeID) bool {
		if x := e.ext[a]; x != nil && x.onKey != nil {
			e.handle(func() { took = x.onKey(k) })
			// An element taking text itself (TextClient), as a terminal,
			// takes the keys that type to wait for their text, which the
			// input method brings after them: kept to type, as a text
			// input keeps them. It drops the text of one it acted on.
			if took && a == e.focused && typingKey(k) {
				_, e.keyTypes = x.widget.(textClient)
			}
		}
		return took
	})
	if took {
		return true
	}
	// The arrows a focus group moves the focus with (FocusGroup), and the
	// keys of overlays (OverlayShortcut).
	if e.groupKeys != nil && e.groupKeys(k) || e.overlayKeys != nil && e.overlayKeys(k) {
		return true
	}
	// Escape closes the layer on top, the menu key or Shift+F10 opens the
	// context menu of the focus.
	if k.Key == KeyEscape && k.Mods == 0 && e.escapeLayer() {
		return true
	}
	if (k.Key == KeyContextMenu && k.Mods == 0 || k.Key == KeyF10 && k.Mods == Shift) && e.focused != 0 {
		if e.rowMenu != nil {
			// In a list, the row chosen takes it, with the menu below the
			// row, as a right-click on the row would.
			if m, at := e.rowMenu(e, e.focused); m != 0 && e.contextMenu(m, at, true) {
				return true
			}
		}
		r := e.absRect(e.focused)
		if e.contextMenu(e.focused, Point{r.X, r.Y + min(r.H, 32)}, true) {
			return true
		}
	}
	for i := len(e.shortcuts) - 1; i >= 0; i-- {
		s := e.shortcuts[i]
		if s.key == k.Key && s.mods == k.Mods && !e.shortcutHeld(s.at) && s.takes() {
			e.repeat = k.Repeat
			e.handle(s.fn)
			e.repeat = false
			return true
		}
	}
	switch {
	case k.Key == KeyTab && k.Mods&^Shift == 0:
		e.moveFocus(k.Mods&Shift != 0)
		return true
	case (k.Key == KeySpace || k.Key == KeyEnter) && k.Mods == 0 && e.focused != 0:
		// A link takes Enter alone, as in a web page: Space scrolls, as
		// elsewhere.
		x := e.ext[e.focused]
		link := k.Key == KeySpace && x != nil && x.role == RoleLink
		if e.n(e.focused).flags&flagTextInput == 0 && !link && e.activate(e.focused) {
			return true
		}
	case k.Key == KeyEscape && (e.focused != 0 || k.Mods == 0 && e.escape != nil):
		e.setFocus(0, false)
		// An Escape nothing took is the window's too: a flyout closes on
		// it (surface.Conn.Escape).
		if k.Mods == 0 && e.escape != nil {
			e.escape()
			return true
		}
		// On a touch screen it is the system's back (Android's), which
		// goes on to the Back key: letting go of the focus is not taking
		// it.
		return e.touch == nil
	}
	// What nothing took scrolls the container around the focus, or under
	// the pointer.
	return e.scrollKey(k)
}

// typingKey reports whether k is one that types a character, as a
// letter, a digit or a punctuation mark, with Shift or Option at most.
func typingKey(k KeyEvent) bool {
	if k.Mods&^(Shift|Alt) != 0 {
		return false
	}
	switch k.Key {
	case KeyUnknown, KeySpace, KeyMinus, KeyEqual, KeyComma, KeyPeriod, KeySlash, KeySemicolon, KeyQuote,
		KeyBracketLeft, KeyBracketRight, KeyBackslash, KeyBackquote:
		return true
	}
	return k.Key >= Key0 && k.Key <= Key9 || k.Key >= KeyA && k.Key <= KeyZ
}

// moveFocus moves the focus to the next node that takes it, in tree
// order, or the one before.
func (e *engine) moveFocus(back bool) {
	order := e.focusOrder()
	if len(order) == 0 {
		return
	}
	at := -1
	for i, id := range order {
		if id == e.focused {
			at = i
		}
	}
	switch {
	case at < 0 && back:
		at = len(order) - 1
	case at < 0:
		at = 0
	case back:
		at = (at - 1 + len(order)) % len(order)
	default:
		at = (at + 1) % len(order)
	}
	e.setFocus(order[at], true)
	e.reveal(order[at])
	if x := e.ext[order[at]]; x != nil && x.onTabIn != nil {
		x.onTabIn(back)
	}
}

// focusInput tells the window at once that the focus went to or left a
// text input, as a menu closing gives it back: keys typed before the next
// frame then reach the input method, which the frame would tell only as
// it ends.
func (e *engine) focusInput() {
	if e.inFrame || e.closed || e.closing || e.host == nil || e.textInput == e.focused {
		return
	}
	e.updateTextInput()
}

// reveal scrolls the scroll containers around id to show it: of a text
// input taking the focus, its caret, as an editor as high as its lines
// shows the line it is on rather than its last.
func (e *engine) reveal(id nodeID) {
	r := e.shownBox(id)
	if x := e.ext[id]; x != nil && e.focused == id && e.n(id).flags&flagTextInput != 0 {
		if ed, ok := x.widget.(textEditor); ok {
			var st platform.TextInputState
			e.handle(func() { st = ed.inputState() })
			if c := st.Caret; st.Active && c.H > 0 {
				r = Rect{float32(c.X), float32(c.Y), max(float32(c.W), 1), float32(c.H)}
			}
		}
	}
	e.revealRect(id, r)
}

// revealRect scrolls the scroll containers around id to show r, in
// window DIPs.
func (e *engine) revealRect(id nodeID, r Rect) {
	for p := e.n(id).parent; p != 0; p = e.n(p).parent {
		x := e.ext[p]
		if pa, ok := x.virtual().(placesAlone); ok && pa.placesAlone() {
			// A Placer's element does not scroll: those around it do.
			continue
		}
		if x == nil || x.virt == nil && x.contentH == 0 && x.contentW == 0 {
			continue
		}
		// r is where id shows, posed: the container too, whose poses (a
		// popup growing in, say) scale what it scrolls by.
		box, k := e.shownBox(p), float32(1)
		if lay := e.absRect(p); lay.H > 0 && box.H > 0 {
			k = box.H / lay.H
		}
		if x.virt != nil {
			// A virtual container scrolls itself; where the row lands is
			// known once it has placed its rows again.
			x.virt.reveal((r.Y-box.Y)/k, r.H/k)
			if s, ok := x.virt.(sideRevealer); ok {
				s.revealX((r.X-box.X)/k, r.W/k)
			}
			return
		}
		var dx, dy float32
		if sx, sy := e.style(p).scrolls(); sx || sy {
			if sy {
				dy = intoView(r.Y, r.H, box.Y, box.H, 0)
			}
			if sx {
				dx = intoView(r.X, r.W, box.X, box.W, 0)
			}
		} else if x.contentH > 0 {
			// What scrolls itself by its content, as a text area.
			dy = intoView(r.Y, r.H, box.Y, box.H, 0)
		}
		if e.snap != nil && x.snap != nil {
			// A container that snaps lines up the place of what comes
			// into view.
			ox, oy := x.scrollX, x.scrollY
			_, _, mx, my, _ := e.scrollLimits(p)
			tx, ty := max(0, min(ox+dx/k, mx)), max(0, min(oy+dy/k, my))
			if sx, sy, ok := e.snap.reveal(p, id, tx, ty, nil); ok {
				r.X -= (sx - ox) * k
				r.Y -= (sy - oy) * k
				continue
			}
		}
		if dx != 0 || dy != 0 {
			ox, oy := x.scrollX, x.scrollY
			e.scrollBy(p, dx/k, dy/k)
			r.X -= (x.scrollX - ox) * k
			r.Y -= (x.scrollY - oy) * k
		}
	}
}

// scroll scrolls the innermost scroll container under p that can scroll
// that way.
// scroll scrolls what is at p by the wheel, and reports whether a handler
// or a scroll container took it: a swipe nothing took goes back on macOS,
// and a page scrolls on in a browser.
func (e *engine) scroll(p Point, dx, dy float32, precise bool) bool {
	// Handlers hear the wheel as it turned; Shift turns it sideways for
	// the scroll containers, which move only for what handlers leave.
	hdx, hdy := dx, dy
	if e.mods&Shift != 0 && dx == 0 {
		dx, dy = dy, 0
	}
	id := e.deepHit(p)
	for ; id != 0; id = e.n(id).parent {
		if x := e.ext[id]; x != nil && x.onScroll != nil {
			if x.snap != nil && !precise && e.snap.notch(id, 0, hdy) {
				// A list that snaps, to the next place it rests at.
				return true
			}
			took := false
			e.handle(func() { took = x.onScroll(hdx, hdy) })
			if took {
				if x.snap != nil && precise {
					e.snap.scrolled(id)
				}
				return true
			}
		}
		st := e.style(id)
		sx, sy := st.scrolls()
		if !sx && !sy {
			continue
		}
		x := e.x(id)
		n := e.n(id)
		can := sy && (dy > 0 && x.scrollY < x.contentH-n.h || dy < 0 && x.scrollY > 0) ||
			sx && (dx > 0 && x.scrollX < x.contentW-n.w || dx < 0 && x.scrollX > 0)
		if can {
			if !sx {
				dx = 0
			}
			if !sy {
				dy = 0
			}
			if !precise && e.snap != nil && e.snap.notch(id, dx, dy) {
				// To the next place it rests at.
				return true
			}
			if !precise && !e.reduceMotion {
				// A wheel's notches glide, as browsers scroll them; a
				// touchpad's small moves already follow the fingers.
				e.wheelScroll(id, dx, dy)
				return true
			}
			e.scrollBy(id, dx, dy)
			if e.snap != nil {
				e.snap.scrolled(id)
			}
			e.rehover()
			return true
		}
	}
	return false
}

// hitAny returns the innermost node at p that shows there, whatever it
// takes; inert, those of inert elements too (inertRoots), as the
// inspector picks them.
func (e *engine) hitAny(id nodeID, p Point, ox, oy float32, inert bool) nodeID {
	n := e.n(id)
	if n.flags&(flagHidden|flagRemoved|flagExiting) != 0 || !inert && len(e.inertRoots) > 0 && slices.Contains(e.inertRoots, id) {
		return 0
	}
	if x := e.ext[id]; x != nil && x.ignore {
		return 0
	}
	x, y := ox+n.x, oy+n.y
	group := n.kind == kindGroup
	if group {
		x, y = ox, oy
	} else {
		if len(e.stickies) > 0 && e.isSticky(id) {
			dx, dy := e.stickyShift(id)
			x, y = x+dx, y+dy
		}
		p = e.unposeAt(id, Rect{x, y, n.w, n.h}, p)
		st := e.style(id)
		if st.Invisible {
			return 0
		}
		if st.ClipInset.IsSet() && insetHides(st, Rect{x, y, n.w, n.h}, p) {
			return 0 // what the clip hides shows what is under it
		}
		if cr, ok := e.visiblePart(id, Rect{x, y, n.w, n.h}); ok && !cr.Contains(p) {
			return 0
		}
	}
	in := group || (Rect{x, y, n.w, n.h}).Contains(p)
	if !in {
		// Outside its box, what is inside it may reach p, as hitIn finds
		// it, unless it clips it.
		if n.first == 0 || n.flags&(flagOverflows|flagPosed|flagMoving) == 0 {
			return 0
		}
		if st := e.style(id); st.Overflow != 0 && st.Overflow != style.Visible {
			return 0
		}
	}
	cx, cy := x, y
	if xe := e.ext[id]; xe != nil && !group {
		cx -= xe.scrollX + xe.overX
		cy -= xe.scrollY + xe.overY
	}
	if e.zUsed && !group && e.zOrdered(id) {
		base := e.zKids(id)
		for i := len(e.zBuf) - 1; i >= base; i-- {
			if h := e.hitAny(e.zBuf[i], p, cx, cy, inert); h != 0 {
				e.zBuf = e.zBuf[:base]
				return h
			}
		}
		e.zBuf = e.zBuf[:base]
	} else {
		for c := n.last; c != 0; c = e.n(c).prev {
			if h := e.hitAny(c, p, cx, cy, inert); h != 0 {
				return h
			}
		}
	}
	if group || !in || !e.takesAt(id, p, Rect{x, y, n.w, n.h}) {
		return 0
	}
	return id
}

// scrollBy scrolls a scroll container by (dx, dy), within its content.
func (e *engine) scrollBy(id nodeID, dx, dy float32) {
	x := e.x(id)
	if e.n(id).flags&flagMoving != 0 && x.motion != nil && x.motion.tracks[propScroll] != nil && !e.inFrame {
		// The wheel, a finger or the keyboard takes over from a scroll
		// on its way.
		x.motion.tracks[propScroll] = nil
	}
	n := e.n(id)
	sx := max(min(x.scrollX+dx, x.contentW-n.w), 0)
	sy := max(min(x.scrollY+dy, x.contentH-n.h), 0)
	if sx == x.scrollX && sy == x.scrollY {
		return
	}
	x.scrollX, x.scrollY = sx, sy
	e.moved++
	// What it holds moves: it paints anew, and its children where they
	// now are, as Painter.node sees that they moved. Nothing inside it is
	// marked, which would cost as much as it holds.
	e.mark(id, dirtyPaint|dirtyAccess)
}

// pointerOf returns the device of a pointer event and how hard it
// presses: a device telling no pressure, as a mouse, presses 0.5 while
// down, as Pointer Events have it.
func pointerOf(ev *platform.SurfaceEvent, down bool) (PointerType, float32) {
	pr := float32(min(max(ev.Pressure, 0), 1))
	if pr == 0 && down && ev.Kind != platform.PointerUp {
		pr = 0.5
	}
	return PointerType(ev.Pointer), pr
}

// takesAt reports whether id takes the pointer at p, in its box r, as
// its PassThrough and HitTest say (inputmore.go): only where its hit
// test reports true, nowhere passing through.
func (e *engine) takesAt(id nodeID, p Point, r Rect) bool {
	x := e.ext[id]
	if x == nil || x.in == nil {
		return true
	}
	return x.in.takes(p, r)
}
