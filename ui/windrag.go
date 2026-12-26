package ui

import (
	"math"
	"slices"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/reactive"
	"github.com/egoist/mygo/style"
)

// DragGesture describes a window-level directional drag gesture, such as
// pulling a navigation drawer open from a screen edge or across a page
// (Context.OnDrag).
type DragGesture struct {
	// Axis is the direction the gesture moves along: style.Horizontal or
	// style.Vertical.
	Axis style.Axis
	// Toward is the sign of the drag that starts it: +1 for right or down,
	// -1 for left or up, or 0 for either direction.
	Toward int
	// Start reports whether a drag beginning at p (in window DIPs) may
	// start this gesture. Nil allows starting anywhere in the window.
	Start func(p Point) bool
	// OnPointer hears the drag once claimed: PointerPress at the start
	// point, PointerMove as the pointer moves, and PointerRelease or
	// PointerCancel when it ends.
	OnPointer func(PointerEvent)
	// Exclude, when set, returns rectangles (in window DIPs) to exclude
	// from the system's edge gestures (such as Android's back gesture)
	// while this gesture is active and unobstructed.
	Exclude func() []Rect
}

// OnDrag registers a window-level directional drag gesture for the lifetime
// of the current component (removed when its cleanup runs). It claims a
// touch or primary mouse drag along g.Axis in direction g.Toward when no
// closer element takes it — such as an inner DragAxis element, a scrollable
// container that can still scroll that way, or a Router edge-swipe back —
// and no modal layer covers the component.
func (c *Context) OnDrag(g DragGesture) {
	if g.OnPointer == nil {
		return
	}
	e := c.e
	w, ok := e.winDrag.(*winDragState)
	if !ok {
		w = &winDragState{e: e, touchModal: -1}
		e.winDrag = w
		e.afterFrame(w.tellExclusion)
	}
	entry := &winDragEntry{
		at: e.kept(c.parent),
		g:  g,
	}
	w.entries = append(w.entries, entry)
	e.mark(e.root, dirtyPaint)
	if g.Exclude != nil {
		first := true
		reactive.NewEffect(func() {
			_ = g.Exclude()
			if first {
				first = false
				return
			}
			w.tellExclusion()
		})
	}
	reactive.OnCleanup(func() {
		if w.activeEntry == entry {
			w.end(e.pointer, true)
		}
		if i := slices.Index(w.entries, entry); i >= 0 {
			w.entries = slices.Delete(w.entries, i, i+1)
		}
		w.tellExclusion()
	})
}

// winDragger is the engine's interface to window-level drag gestures, kept
// behind an interface so apps that never call Context.OnDrag do not link it.
type winDragger interface {
	touchDown()
	touchEnd()
	has(p Point, axis panAxes, toward float32) bool
	start(start, cur Point, axis panAxes, toward float32, ptr PointerType) bool
	active() bool
	move(p Point)
	end(p Point, canceled bool)
	mouseDown(p Point)
	mouseMove(p Point) bool
	mouseEnd(p Point, canceled bool) bool
}

type winDragEntry struct {
	at nodeID
	g  DragGesture
}

type winDragState struct {
	e       *engine
	entries []*winDragEntry

	// activeEntry is the gesture currently holding the pointer, nil when idle.
	activeEntry *winDragEntry
	activePtr   PointerType
	// touchModal is the topmost modal layer index when the current finger
	// landed (-1 for none), so a finger that dismisses a modal on press
	// cannot start a drag gesture that was covered by that modal.
	touchModal int

	// Mouse drag tracking before slop is passed.
	mousePressed bool
	mouseSettled bool
	mouseAt      Point

	// Last reported system gesture exclusion rectangles.
	exclTold bool
	lastExcl []platform.RectF
}

func (w *winDragState) active() bool { return w.activeEntry != nil }

func (w *winDragState) touchDown() { w.touchModal = w.e.topModal() }
func (w *winDragState) touchEnd()  { w.touchModal = -1 }

func (w *winDragState) match(p Point, axis panAxes, toward float32) *winDragEntry {
	e := w.e
	// Walk from most recently registered to oldest so inner/newer views win.
	for i := len(w.entries) - 1; i >= 0; i-- {
		en := w.entries[i]
		if !e.shown(en.at) || e.shortcutHeld(en.at) {
			continue
		}
		if w.touchModal >= 0 && e.layerIndex(en.at) < w.touchModal {
			continue
		}
		want := panY
		if en.g.Axis == style.Horizontal {
			want = panX
		}
		if axis&want == 0 {
			continue
		}
		if en.g.Toward > 0 && toward <= 0 {
			continue
		}
		if en.g.Toward < 0 && toward >= 0 {
			continue
		}
		if en.g.Start != nil && !en.g.Start(p) {
			continue
		}
		return en
	}
	return nil
}

func (w *winDragState) has(p Point, axis panAxes, toward float32) bool {
	return w.match(p, axis, toward) != nil
}

func (w *winDragState) start(start, cur Point, axis panAxes, toward float32, ptr PointerType) bool {
	en := w.match(start, axis, toward)
	if en == nil {
		return false
	}
	w.activeEntry = en
	w.activePtr = ptr
	w.deliver(en, PointerPress, start, 0, 1)
	if w.activeEntry == en {
		w.deliver(en, PointerMove, cur, 0, 0)
	}
	return true
}

func (w *winDragState) move(p Point) {
	if en := w.activeEntry; en != nil {
		w.deliver(en, PointerMove, p, 0, 0)
	}
}

func (w *winDragState) end(p Point, canceled bool) {
	en := w.activeEntry
	if en == nil {
		return
	}
	w.activeEntry = nil
	kind := PointerRelease
	if canceled {
		kind = PointerCancel
	}
	w.deliver(en, kind, p, 0, 0)
}

func (w *winDragState) deliver(en *winDragEntry, kind PointerEventKind, p Point, button, clicks int) {
	e := w.e
	ev := PointerEvent{
		Kind:     kind,
		X:        p.X,
		Y:        p.Y,
		Window:   p,
		Button:   button,
		Clicks:   clicks,
		Mods:     e.mods,
		Pointer:  w.activePtr,
		Pressure: e.pressure,
		Time:     e.pointerTime,
	}
	if kind == PointerRelease || kind == PointerCancel {
		ev.Pressure = 0
	}
	if kind == PointerCancel {
		ev.Time = 0
	}
	e.handle(func() { en.g.OnPointer(ev) })
}

func (w *winDragState) mouseDown(p Point) {
	w.touchModal = -1
	w.mousePressed = true
	w.mouseSettled = false
	w.mouseAt = p
}

func (w *winDragState) mouseMove(p Point) bool {
	if w.activeEntry != nil {
		w.move(p)
		return true
	}
	if !w.mousePressed || w.mouseSettled {
		return false
	}
	dx, dy := p.X-w.mouseAt.X, p.Y-w.mouseAt.Y
	if math.Hypot(float64(dx), float64(dy)) < touchSlop {
		return false
	}
	w.mouseSettled = true
	e := w.e
	// If the pressed element itself handles pointer drags or text selection,
	// leave it alone.
	if e.pressed != 0 {
		if xe := e.ext[e.pressed]; e.n(e.pressed).flags&flagTextInput != 0 ||
			xe != nil && xe.onPointer != nil && (xe.fingerPans || xe.onClick == nil && xe.role != RoleButton) {
			return false
		}
	}
	if g := e.gesture; g != nil {
		start := e.pressed
		if start == 0 {
			start = e.pressHit(w.mouseAt)
		}
		for in := start; in != 0; in = e.n(in).parent {
			if g.lifts(in) {
				return false
			}
		}
	}
	axis, toward := panY, dy
	if abs32(dx) > abs32(dy) {
		axis, toward = panX, dx
	}
	f := &fingers{e: e}
	if f.innerTakesDrag(w.mouseAt.X, w.mouseAt.Y, axis, toward) {
		return false
	}
	if w.match(w.mouseAt, axis, toward) == nil {
		return false
	}
	if e.pressed != 0 {
		e.cancelPress(p)
	}
	return w.start(w.mouseAt, p, axis, toward, PointerMouse)
}

func (w *winDragState) mouseEnd(p Point, canceled bool) bool {
	w.mousePressed = false
	w.mouseSettled = false
	if w.activeEntry != nil {
		w.end(p, canceled)
		return true
	}
	return false
}

// innerTakesDrag reports whether an element under (x, y) claims a drag along
// axis in direction toward (>0 right/down, <0 left/up) ahead of window-level
// drag gestures: an inner DragAxis, a pointer-following widget (Slider,
// Zoomable), an editor/terminal scrolling itself, or a scroll container that
// can still scroll in that direction.
func (f *fingers) innerTakesDrag(x, y float32, axis panAxes, toward float32) bool {
	e := f.e
	start := e.pressHit(Point{x, y})
	if e.pressed != 0 && !e.within(start, e.pressed) {
		start = e.pressed
	}
	for id := start; id != 0; id = e.n(id).parent {
		if e.disabledIn(id, 0) {
			continue
		}
		if f.scrollsItself(id) || f.handlesScroll(id) {
			return true
		}
		if xe := e.ext[id]; xe != nil {
			if xe.touch != nil && xe.touch.drags&axis != 0 && xe.onPointer != nil {
				return true
			}
			if f.follows(id) {
				if xe.touch != nil && xe.touch.drags != 0 {
					if xe.touch.drags&axis != 0 {
						return true
					}
				} else if xe.onClick == nil && xe.role != RoleButton {
					n := e.n(id)
					if axis == panX && n.w >= n.h || axis == panY && n.h >= n.w {
						return true
					}
				}
			}
		}
		if v, h := f.scrollsAlong(id); axis == panY && v || axis == panX && h {
			if axis == panY && f.pulls(id) {
				return true
			}
			if !f.atEdge(id, axis, toward) {
				return true
			}
		}
	}
	return false
}

// atEdge reports whether container id is already at its scroll boundary for
// a finger dragging in direction toward (>0 toward start, <0 toward end).
func (f *fingers) atEdge(id nodeID, axis panAxes, toward float32) bool {
	if toward > 0 {
		return f.atStart(id, axis)
	}
	if toward < 0 {
		sx, sy, mx, my, _ := f.e.scrollLimits(id)
		if axis == panX {
			return sx >= mx-0.5
		}
		return sy >= my-0.5
	}
	return true
}

type exclusionSurfaceHost interface {
	exclusionSurface() platform.GestureExclusionSurface
}

func (h *windowHost) exclusionSurface() platform.GestureExclusionSurface {
	s, _ := h.conn.Surface.(platform.GestureExclusionSurface)
	return s
}

func (w *winDragState) tellExclusion() {
	h, ok := w.e.host.(exclusionSurfaceHost)
	if !ok {
		return
	}
	surf := h.exclusionSurface()
	if surf == nil {
		return
	}
	var rects []platform.RectF
	reactive.Untrack(func() struct{} {
		for _, en := range w.entries {
			if en.g.Exclude == nil || !w.e.shown(en.at) || w.e.shortcutHeld(en.at) {
				continue
			}
			for _, r := range en.g.Exclude() {
				if r.W > 0 && r.H > 0 {
					rects = append(rects, platform.RectF{
						X: float64(r.X), Y: float64(r.Y),
						W: float64(r.W), H: float64(r.H),
					})
				}
			}
		}
		return struct{}{}
	})
	if w.exclTold && slices.Equal(rects, w.lastExcl) {
		return
	}
	w.exclTold = true
	w.lastExcl = rects
	surf.SetGestureExclusion(rects)
}
