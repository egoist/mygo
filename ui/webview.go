package ui

import (
	"slices"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/scene"
	"github.com/egoist/mygo/internal/surface"
	"github.com/egoist/mygo/internal/viewhost"
	"github.com/egoist/mygo/style"
)

// NativeWebView is a web view a window made for its content to show,
// as *mygo.WebView, of mygo.Window.NewWebView.
type NativeWebView = surface.WebView

// WebView shows a web view, made with mygo.Window.NewWebView, in the
// element's content box. A web view has no size of its own: the element
// stretches across its container (AlignSelf Stretch), and takes the room
// along it with Grow or a size:
//
//	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
//		sidebar()
//		ui.WebView(app.docs).Style(s.Grow(1))
//	})
//
// The web view shows while its element is in the window and not hidden,
// and hides, keeping its page, while it is not: a Show switching tabs
// shows the web view of the tab shown. The element paints a hole through
// the window's content (the web view is under it, the system's own view),
// as rounded as its Radius and cut by the scroll containers around it, so
// that what paints after it shows over the page: its children, popovers,
// menus, dialogs, tooltips and toasts. The page takes the pointer where it
// shows and nothing painted over it takes it, and the keyboard once
// clicked, focused (mygo.WebView.Focus) or tabbed into: Tab stops at the
// element. The keys the page leaves unhandled come to native UI as if the
// element had the focus, which the OnKey handlers around it and the
// shortcuts see. Its background and border paint around the page, which
// its opacity fades, and assistive technology finds the page inside it.
// The window learns where it shows only in the frames that moved boxes.
//
// The element paints the hole with Draw: an app's Draw on it replaces it.
// To close a *mygo.WebView as its element goes, destroy it in OnCleanup:
//
//	v, _ := win.NewWebView(mygo.WebViewOptions{})
//	ui.OnCleanup(func() { v.Destroy() })
//	ui.WebView(v)
//
// A Tester, having no window, shows a TestWebView in its place.
func WebView(v NativeWebView) Element {
	c := here()
	el := c.add(kindBox).baseStyle(style.AlignSelf(style.Stretch))
	if v != nil {
		c.e.webs().show(el.id, v)
	}
	return el
}

// NativeView shows a view of the platform, a value of a native module's
// interface that embeds native.View (an NSView on macOS, a UIView on iOS),
// in the element's content box, as WebView shows a web view: it is cut to
// the element's Radius, and what paints after it shows over it, its
// children first. Make the view once, outside the view function, and show
// it from there:
//
//	ui.NativeView(app.player).Style(fill).Children(func() {
//		ui.Text(caption).Style(caption)
//	})
//
// Where the app gives the element no size, it takes the view's own, as the
// system knows it (intrinsicContentSize or Auto Layout's, or what it measures
// on Android): a button or a label its width and height, and as high as its
// text wraps to where there is less room, a slider its height. It follows the
// view as that changes.
// A view without one along an axis, as a map or a player, takes its size
// from layout there, and stretches across its parent.
//
// The view takes the pointer where it shows, and the keyboard once
// clicked or tabbed into, as any view of the platform. Disabled takes the
// pointer from it and dims it, as any element. A view whose
// element is not in the window hides and keeps its state; one closed
// leaves the window. Where views of the platform cannot show, as in
// browsers, the element shows nothing.
//
// v is nil where the module has no implementation, its constructor having
// returned errors.ErrUnsupported: the element is then a plain box, which
// paints its background and children, so a view can show something else
// in the view's place.
func NativeView(v PlatformView) Element { return nativeView(v, false) }

// NativeViewAbove is NativeView with the view above what the window draws
// rather than under it, for a view that is more than its box: one that
// draws out of it, as a shadow or a focus ring, or through which shows
// what is behind it, as the system's glass.
//
//	ui.NativeViewAbove(app.playButton).Style(s.Position(s.Absolute), s.Bottom(16))
//
// What the window paints in the same layer is under it, even what comes
// after it, its children too. The layers over it, popovers, menus and dialogs,
// show over it. A dialog that holds a view above in turn is the one exception:
// while it is open, this view shows as NativeView shows it.
//
// It shows all it draws, cut by what the element is in, as a scroll view, and
// to the element's own corners only when it has a Radius.
func NativeViewAbove(v PlatformView) Element { return nativeView(v, true) }

func nativeView(v PlatformView, above bool) Element {
	c := cur()
	var h uintptr
	if v != nil {
		h = v.NativeView()
	}
	el := c.add(kindBox)
	if h == 0 {
		return el.baseStyle(style.AlignSelf(style.Stretch)) // no implementation, or closed
	}
	w := c.e.webs()
	var pv *platformView
	for _, p := range w.views {
		// One gone may have had the address of a view made since.
		if p.view == h && !p.gone {
			pv = p
			break
		}
	}
	if pv == nil {
		pv = &platformView{view: h, webs: w}
		w.views = append(w.views, pv)
	}
	if h, ok := c.e.host.(webHost); ok {
		pv.measure(h)
	}
	if pv.stretches(c.e, c.parent) {
		el.baseStyle(style.AlignSelf(style.Stretch))
	}
	w.show(el.id, pv)
	we := w.elems[len(w.elems)-1]
	w.sized(we)
	if h, ok := c.e.host.(webHost); ok && above {
		we.above = h.viewsAbove()
	}
	return el
}

// PlatformView is a view of the platform, which NativeView shows: a value
// of a native module's interface that embeds native.View.
type PlatformView interface {
	// NativeView returns the view, an NSView* on macOS, or 0 once it is
	// closed. On Windows it is content DirectComposition shows (what
	// IDCompositionVisual::SetContent takes: an IDXGISwapChain1 made with
	// CreateSwapChainForComposition, which is scaled to the element, or an
	// IDCompositionSurface), which the window holds a reference to while
	// it shows it; the app draws it. A swap chain the app resizes is
	// scaled again in the next frame, which Element.Repaint asks for.
	NativeView() uintptr
}

// webHost is the side of a window's host that shows web views and views
// of the platform under its surface.
type webHost interface {
	// webViewOf returns the native side of v in the window, nil when it
	// is of another window or destroyed.
	webViewOf(v NativeWebView) platform.WebView
	// embedView puts the view of the platform h under the surface,
	// returning what stands for it there, or nil where it cannot; gone
	// runs once the view is closed or released.
	embedView(h uintptr, gone func()) platform.WebView
	// viewsAbove reports whether a view embedded can show above the
	// surface.
	viewsAbove() bool
	// splitsFrames reports whether the window shows part of a frame over
	// such views (scene.Scene.Split).
	splitsFrames() bool
	// showsViews tells that the frame about to be presented shows web views.
	showsViews()
	// takeKeyboard gives the content the keyboard a web view has, and
	// reports whether one had it.
	takeKeyboard() bool
	// placeWebViews shows the web views where the last frame shows them.
	placeWebViews(list []platform.WebViewPlacement)
}

func (h *windowHost) webViewOf(v NativeWebView) platform.WebView { return v.SurfaceWebView(h.conn) }

func (h *windowHost) embedView(view uintptr, gone func()) platform.WebView {
	if viewhost.Embed == nil {
		return nil
	}
	return viewhost.Embed(h.conn.Surface, view, gone)
}

func (h *windowHost) viewsAbove() bool {
	s, ok := h.conn.Surface.(platform.ViewSurface)
	return ok && s.ViewsAbove()
}

func (h *windowHost) splitsFrames() bool {
	r, ok := h.gpu.(interface{ CanSplit() bool })
	return ok && r.CanSplit()
}

func (h *windowHost) showsViews() {
	if s, ok := h.conn.Surface.(platform.InWindowSurface); ok {
		s.DrawInWindow()
	}
}

func (h *windowHost) takeKeyboard() bool {
	s, ok := h.conn.Surface.(platform.KeyboardSurface)
	return ok && s.TakeKeyboard()
}

func (h *windowHost) placeWebViews(list []platform.WebViewPlacement) {
	if h.conn.PlaceWebViews != nil {
		h.conn.PlaceWebViews(list)
	} else {
		h.conn.Surface.PlaceWebViews(list)
	}
}

// webViews are the elements of a window showing web views and views of
// the platform, and where the last frame showed them.
type webViews struct {
	e     *engine
	elems []*webElem
	// views are the views of the platform NativeView showed.
	views []*platformView
	// moved is the engine's count of moves the placements were made at,
	// and dirty says they must be made again all the same.
	moved uint32
	dirty bool
	// placed is what the window was last told.
	placed []platform.WebViewPlacement
	shown  []*webElem
	// stretched is that they were placed where Android's overscroll
	// stretched some content.
	stretched bool
	// heard is that the focus is moving to the element of a page that has
	// the keyboard (enter); follows that the focus moved as a frame
	// was made, after which the keyboard follows it; taken that the
	// content took the keyboard from a page, which gets it back with the
	// focus.
	heard, follows, taken bool
}

// webElem is an element showing a web view.
type webElem struct {
	id  nodeID
	gen uint32
	v   NativeWebView
	// native is the web view's native side, as the last placement found
	// it; opacity how opaque the hole painted it.
	native             platform.WebView
	opacity            float32
	contentW, contentH int32
	// above says the view shows above the window's surface
	// (NativeViewAbove), and through that something the window paints is
	// over it, so that it shows through a hole meanwhile (settleAbove).
	above, through bool
	// off is that it was disabled as the view was placed.
	off bool
	// faded says an element around it, or it, faded out whole in the
	// frame that painted it last, which painted no hole.
	faded bool
}

// fader hears of an element faded out whole, which paints nothing of
// what is inside it: the window's web views (webViews), once it has
// any.
type fader interface{ fadedOut(id nodeID) }

// settler paints the frame again where views of the platform go above it
// or through it (webViews.settleAbove).
type settler interface{ settleAbove() bool }

// fadedOut has the web views in id, faded out whole, placed where they
// are at an opacity of none, for the host to fade their pages away by.
func (w *webViews) fadedOut(id nodeID) {
	e := w.e
	for _, we := range w.elems {
		if we.faded || !e.alive(we.id, we.gen) {
			continue
		}
		for a := we.id; a != 0; a = e.n(a).parent {
			if a == id {
				we.faded, we.opacity, w.dirty = true, 0, true
				break
			}
		}
	}
}

// webs returns the window's web views, making their hooks the first time.
func (e *engine) webs() *webViews {
	if w, ok := e.web.(*webViews); ok {
		return w
	}
	w := &webViews{e: e, dirty: true}
	e.web = w
	e.beforeFrame(w.placeGrowing)
	e.beforeFrame(w.noteAbove)
	e.afterFrame(w.place)
	e.afterFrame(func() {
		if w.follows {
			w.follow()
		}
	})
	e.on(platform.WebViewPress, w.press)
	e.on(platform.WebViewKey, w.key)
	e.on(platform.WebViewTabOut, w.tabOut)
	e.on(platform.WebViewFocus, w.focus)
	e.on(platform.WebViewResize, w.resized)
	return w
}

// show makes the element id show v.
func (w *webViews) show(id nodeID, v NativeWebView) {
	e := w.e
	we := &webElem{id: id, gen: e.n(id).gen, v: v, opacity: 1}
	w.elems = append(w.elems, we)
	w.dirty = true
	// Tab stops at it to give its page the keyboard, which shows its own
	// focus.
	e.n(id).flags |= flagFocusable
	x := e.x(id)
	x.widget = we
	x.role = platform.RoleGroup
	x.moreOf().draw = func(p *Painter, r Rect) { w.hole(p, we, r) }
	x.moreOf().onTabIn = func(back bool) {
		if n := w.native(we); n != nil {
			n.TabInto(back)
		}
	}
	x.accOf().accessIn = func(t *platform.AccessTree, parent int) { w.access(we, t, parent) }
	x.moreOf().gone = func() {
		w.elems = slices.DeleteFunc(w.elems, func(o *webElem) bool { return o == we })
		w.dirty = true
		e.wake()
	}
	e.mark(id, dirtyPaint)
}

// native returns the native side of we's web view in the window.
func (w *webViews) native(we *webElem) platform.WebView {
	h, ok := w.e.host.(webHost)
	if !ok {
		return nil
	}
	if pv, ok := we.v.(*platformView); ok {
		return pv.embed(h)
	}
	return h.webViewOf(we.v)
}

// pageNodeID marks the IDs of the nodes standing for pages in the
// accessibility tree, apart from their elements'.
const pageNodeID = 1 << 62

// access adds the node of we's page, which the platform's elements of the
// page are inside, under the node at parent.
func (w *webViews) access(we *webElem, t *platform.AccessTree, parent int) {
	n := w.native(we)
	if n == nil {
		return
	}
	t.Nodes = append(t.Nodes, platform.AccessNode{
		ID: uint64(we.id) | pageNodeID, Parent: parent, Role: platform.RoleGroup, WebView: n,
		Bounds: rectF(w.e.contentBox(we.id)),
	})
}

// hole paints the hole showing we's web view: the element's content box,
// rounded as its border's inner edge less its padding.
func (w *webViews) hole(p *Painter, we *webElem, r Rect) {
	e := w.e
	l, t, rr, bb := e.style(we.id).edges()
	b := Rect{r.X + l, r.Y + t, r.W - l - rr, r.H - t - bb}
	if b.W <= 0 || b.H <= 0 {
		return
	}
	if we.above && !we.through {
		if !p.copying {
			we.faded = false
			if p.opacity != we.opacity {
				we.opacity, w.dirty = p.opacity, true
			}
		}
		return
	}
	// At the painter's opacity, which add gives it.
	p.add(scene.Op{Kind: scene.OpHole, Rect: p.snap(b), Radii: e.holeRadii(we.id, r, p.scale), Continuous: continuousCorners})
	// Nothing over the page is opaque (Painter.covered).
	p.addHole(p.s.Ops[len(p.s.Ops)-1])
	we.faded = false
	if p.copying {
		// A copy, as the one a drag paints under the pointer, tells
		// nothing of the page, which stays where the element is.
		return
	}
	// Where a background was painted under it, opaque or through, the
	// hole's partial erase blends the page with it; where none was, as in
	// a transparent window, the page itself fades.
	fade := p.opacity
	if fade < 1 && w.paintedUnder(we.id) {
		fade = 1
	}
	if fade != we.opacity {
		we.opacity = fade
		w.dirty = true
	}
}

// settleAbove finds, once the frame painted, what it painted over the views
// above the surface, as a menu. Where the renderer can, that shows in a
// layer of its own over them (scene.Scene.Split), all that is over the
// topmost layer of the window with such a view; else, and for the views of
// the layers under that one, they show through the frame meanwhile. It
// reports whether that changed, for the frame to paint again, with their
// holes or without.
func (w *webViews) settleAbove() bool {
	e := w.e
	s := e.prev
	s.Split = 0
	// end is where the scene has painted the layer id is in.
	end := func(id nodeID) int {
		if n := e.n(e.topOf(id)); n.painted {
			return int(n.opA + n.opN)
		}
		return len(s.Ops)
	}
	up := len(s.Ops)
	if h, ok := e.host.(webHost); ok && h.splitsFrames() {
		up = 0
		for _, we := range w.elems {
			if we.above && e.alive(we.id, we.gen) && e.shown(we.id) {
				up = max(up, end(we.id))
			}
		}
	}
	changed := false
	for _, we := range w.elems {
		if !we.above || !e.alive(we.id, we.gen) {
			continue
		}
		b := w.shownRect(we.id, e.contentBox(we.id))
		box := scene.Rect{X: b.X * e.scale, Y: b.Y * e.scale, W: b.W * e.scale, H: b.H * e.scale}
		through := s.DrawsIn(end(we.id), up, box)
		if through != we.through {
			we.through, w.dirty, changed = through, true, true
			e.mark(we.id, dirtyPaint)
		}
		if !through && s.Split == 0 && s.DrawsIn(up, len(s.Ops), box) {
			s.Split = up
		}
	}
	return changed
}

// noteAbove tells the frame where views show above it (scene.Above).
func (w *webViews) noteAbove() {
	e := w.e
	s := e.scale
	e.prev.Above = e.prev.Above[:0]
	for _, we := range w.elems {
		if !we.above || we.through || !e.alive(we.id, we.gen) || !e.shown(we.id) || !e.n(we.id).painted {
			continue
		}
		for _, r := range [2]Rect{e.shownClip(we.id), e.posedRect(we.id, e.contentBox(we.id))} {
			e.prev.Above = append(e.prev.Above, scene.Rect{X: r.X * s, Y: r.Y * s, W: r.W * s, H: r.H * s})
		}
	}
}

// paintedUnder reports whether the window, or an element around id,
// painted a background, opaque or through, under all of id's content box.
func (w *webViews) paintedUnder(id nodeID) bool {
	e := w.e
	if e.theme.Resolve(e.style(e.root).Background).A > 0 {
		return true
	}
	r := e.contentBox(id)
	for a := e.n(id).parent; a != 0; a = e.n(a).parent {
		if e.n(a).kind == kindGroup || e.theme.Resolve(e.style(a).Background).A == 0 {
			continue
		}
		if b := e.absRect(a); r.X >= b.X && r.Y >= b.Y && r.X+r.W <= b.X+b.W && r.Y+r.H <= b.Y+b.H {
			return true
		}
	}
	return false
}

// holeRadii returns the radii of the corners of the hole in id's content
// box, in pixels at scale pixels per DIP: its border's inner edge less its
// padding.
func (e *engine) holeRadii(id nodeID, r Rect, scale float32) [4]float32 {
	st := e.style(id)
	box := scene.Rect{X: round(r.X * scale), Y: round(r.Y * scale), W: round(r.W * scale), H: round(r.H * scale)}
	l, t, rr, b := st.edges()
	in := [4]float32{t * scale, rr * scale, b * scale, l * scale}
	_, radii := scene.InnerRadii(box, scene.Corners(box, scene.Uniform(st.Radius*scale), continuousCorners), in)
	for i := range radii {
		radii[i] = abs32(radii[i])
	}
	return radii
}

// placeGrowing places web views before the frame presents when every
// already-placed view stays covered by its new clip and at least one grows,
// so the underlying visuals expand before the frame opens a larger hole (#2870).
func (w *webViews) placeGrowing() { w.placePhase(true) }

// place tells the window where the frame shows its web views, in the
// order they paint, unless it is where the last frame showed them. Only
// frames that moved boxes make the placements again.
func (w *webViews) place() { w.placePhase(false) }

func (w *webViews) placePhase(growingOnly bool) {
	e := w.e
	if len(w.views) > 0 {
		w.views = slices.DeleteFunc(w.views, func(p *platformView) bool { return p.gone })
	}
	// Android's stretch moves what shows past its end, and nothing else.
	stretched := w.stretched
	w.stretched = e.touch != nil && e.touch.stretching()
	if !w.dirty && w.moved == e.moved && !stretched && !w.stretched {
		// Nothing moved; a web view destroyed, given to another window,
		// or whose swap chain resized since makes placement run again.
		for _, we := range w.shown {
			n := w.native(we)
			if n != we.native || we.off != w.disabled(we) {
				w.dirty = true
				break
			}
			if cs, ok := n.(platform.ContentSizeWebView); ok {
				if cw, ch := cs.ContentSize(); cw != we.contentW || ch != we.contentH {
					w.dirty = true
					break
				}
			}
		}
		if !w.dirty {
			return
		}
	}
	h, ok := e.host.(webHost)
	if !ok {
		w.dirty, w.moved = false, e.moved
		return
	}
	elems := slices.Clone(w.elems)
	slices.SortStableFunc(elems, func(a, b *webElem) int {
		switch {
		case a.id == b.id:
			return 0
		case e.paintsBefore(a.id, b.id):
			return -1
		}
		return 1
	})
	var list []platform.WebViewPlacement
	var shown []*webElem
	var sizes [][2]int32
	contentChanged := false
	for _, we := range elems {
		if !e.alive(we.id, we.gen) || !e.shown(we.id) || !e.n(we.id).painted && !we.faded {
			continue
		}
		n := w.native(we)
		we.native = n
		if n == nil {
			continue
		}
		cw, ch := we.contentW, we.contentH
		if cs, ok := n.(platform.ContentSizeWebView); ok {
			if nw, nh := cs.ContentSize(); nw != cw || nh != ch {
				cw, ch = nw, nh
				contentChanged = true
			}
		}
		b := e.contentBox(we.id)
		// In a posed element, as a panel scaled by half, the page shows
		// where the poses move and scale its box, laid out at its own
		// size: a picture of it, as the platform shows it. What clips it
		// and covers it does where it shows, as a scroll view around.
		lw, lh := b.W, b.H
		b = w.shownRect(we.id, b)
		cut := e.shownClip(we.id)
		clip := cut.Intersect(b)
		above := we.above && !we.through
		if above {
			// What it draws out of its box shows as far as this from it.
			const reach = 64
			clip = cut.Intersect(Rect{b.X - reach, b.Y - reach, b.W + 2*reach, b.H + 2*reach})
		}
		if b.Empty() || clip.Empty() {
			continue
		}
		var covers []platform.RectF
		if we.off = w.disabled(we); we.off {
			// The pointer on it is the window's, as on anything disabled.
			covers = []platform.RectF{rectF(clip)}
		} else if above {
			covers = e.layerCovers(nil, we.id, clip.Intersect(b))
		} else {
			covers = e.covers(we.id, clip)
		}
		// On whole pixels, as the hole is.
		s := e.scale
		px := func(r Rect) Rect {
			return Rect{round(r.X*s) / s, round(r.Y*s) / s, round((r.X+r.W)*s)/s - round(r.X*s)/s, round((r.Y+r.H)*s)/s - round(r.Y*s)/s}
		}
		b, clip = px(b), px(clip)
		p := platform.WebViewPlacement{WebView: n, Frame: rectF(b), Clip: rectF(clip),
			Width: float64(lw), Height: float64(lh), Opacity: float64(we.opacity), Above: above}
		for i, r := range e.holeRadii(we.id, e.absRect(we.id), s) {
			p.Radii[i] = float64(r / s)
		}
		p.Covers = covers
		list = append(list, p)
		shown = append(shown, we)
		sizes = append(sizes, [2]int32{cw, ch})
	}
	if slices.ContainsFunc(list, func(p platform.WebViewPlacement) bool { return p.Above }) {
		list, shown, sizes = aboveLast(list, shown, sizes)
	}
	e.windowWebViews(list)
	if !contentChanged && slices.EqualFunc(list, w.placed, samePlacement) {
		w.dirty, w.moved = false, e.moved
		w.shown = shown
		return
	}
	if growingOnly && len(list) > 0 {
		h.showsViews()
	}
	if growingOnly && !placementsGrow(w.placed, list) {
		if contentChanged {
			w.dirty = true
		}
		return
	}
	for i, we := range shown {
		we.contentW, we.contentH = sizes[i][0], sizes[i][1]
	}
	w.dirty, w.moved = false, e.moved
	w.shown = shown
	w.placed = list
	h.placeWebViews(list)
}

// shownRect is posedRect, where Android's stretch of the content around id
// shows r too.
func (w *webViews) shownRect(id nodeID, r Rect) Rect {
	e := w.e
	if e.touch == nil || !e.touch.stretching() {
		return e.posedRect(id, r)
	}
	for a := id; a != 0; a = e.n(a).parent {
		if e.n(a).kind == kindGroup {
			continue
		}
		if a != id {
			if m, ok := e.touch.stretch(a, e.absRect(a)); ok {
				b := m.Bounds(rectScene(r))
				r = Rect{b.X, b.Y, b.W, b.H}
			}
		}
		if e.n(a).flags&(flagPosed|flagMoving) != 0 {
			if m, ok := e.matrixOf(a, e.absRect(a)); ok {
				b := m.Bounds(rectScene(r))
				r = Rect{b.X, b.Y, b.W, b.H}
			}
		}
		if e.n(a).lifted {
			break // flying, out of what is around it
		}
	}
	return r
}

// disabled reports whether an element shows a view while it, or one around
// it, is disabled.
func (w *webViews) disabled(we *webElem) bool {
	return w.e.alive(we.id, we.gen) && w.e.n(we.id).state&stateDisabled != 0
}

// aboveLast returns the placements with the views above the surface after
// the others, each in the order painted, with what goes with them.
func aboveLast(list []platform.WebViewPlacement, shown []*webElem, sizes [][2]int32) ([]platform.WebViewPlacement, []*webElem, [][2]int32) {
	l, sh, sz := make([]platform.WebViewPlacement, 0, len(list)), make([]*webElem, 0, len(list)), make([][2]int32, 0, len(list))
	for _, above := range [2]bool{false, true} {
		for i, p := range list {
			if p.Above == above {
				l, sh, sz = append(l, p), append(sh, shown[i]), append(sz, sizes[i])
			}
		}
	}
	return l, sh, sz
}

func placementsGrow(old, next []platform.WebViewPlacement) bool {
	if len(old) == 0 || len(next) < len(old) {
		return false
	}
	expanded := len(next) > len(old)
	for _, o := range old {
		idx := slices.IndexFunc(next, func(n platform.WebViewPlacement) bool { return n.WebView == o.WebView })
		if idx < 0 {
			return false
		}
		n := next[idx]
		if n.Above != o.Above || n.Opacity < o.Opacity || !rectFCovers(n.Clip, o.Clip) {
			return false
		}
		if !rectFCovers(o.Clip, n.Clip) {
			expanded = true
		}
	}
	return expanded
}

func rectFCovers(outer, inner platform.RectF) bool {
	return outer.X <= inner.X && outer.Y <= inner.Y &&
		outer.X+outer.W >= inner.X+inner.W && outer.Y+outer.H >= inner.Y+inner.H
}

// samePlacement reports whether a and b place a web view alike.
func samePlacement(a, b platform.WebViewPlacement) bool {
	return a.WebView == b.WebView && a.Frame == b.Frame && a.Clip == b.Clip && a.Width == b.Width &&
		a.Height == b.Height && a.Above == b.Above && a.Radii == b.Radii && a.Opacity == b.Opacity && slices.Equal(a.Covers, b.Covers)
}

// covers returns the boxes, within clip, where what paints over id and
// takes the pointer shows: there the pointer is the surface's, not the page's. Those
// inside a box already found add nothing.
func (e *engine) covers(id nodeID, clip Rect) []platform.RectF {
	var out []platform.RectF
	e.over(id, clip, func(c nodeID, cc Rect) {
		if !e.takesPointer(c) {
			return
		}
		r := e.shownBox(c).Intersect(cc).Intersect(clip)
		if r.Empty() {
			return
		}
		f := rectF(r)
		for _, o := range out {
			if f.X >= o.X && f.Y >= o.Y && f.X+f.W <= o.X+o.W && f.Y+f.H <= o.Y+o.H {
				return
			}
		}
		out = append(out, f)
	})
	return e.layerCovers(out, id, clip)
}

// layerCovers appends to out the boxes, within clip, that the layers above
// id's take the pointer in.
func (e *engine) layerCovers(out []platform.RectF, id nodeID, clip Rect) []platform.RectF {
	// The layers above take the pointer in their panels, and a modal one
	// everywhere.
	for i := e.rootIndex(e.topOf(id)); i < len(e.layers); i++ {
		l := e.layers[i]
		var r Rect
		switch {
		case l.flags&layerNoInput != 0:
			continue
		case l.flags&layerModal != 0:
			r = clip
		case l.panel != 0 && e.shown(l.panel):
			r = e.shownBox(l.panel).Intersect(clip)
		}
		if !r.Empty() {
			out = append(out, rectF(r))
		}
	}
	return out
}

// elemOf returns the element showing the web view whose native side is n,
// as the last placement found it.
func (w *webViews) elemOf(n platform.WebView) *webElem {
	for _, we := range w.shown {
		if we.native == n && w.e.alive(we.id, we.gen) && w.native(we) == n {
			return we
		}
	}
	return nil
}

// keyboardFollower has the keyboard follow the focus between the content
// and the pages of its web views (webViews), once a window has any.
type keyboardFollower interface {
	focusSet(from, to nodeID)
	activated()
}

// focusSet hears the focus set to to, from from, which may be the same.
// The keyboard follows at once, or as the frame being made is done: the
// platform tells the content it has the keyboard as it gets it.
func (w *webViews) focusSet(from, to nodeID) {
	if w.heard || to == 0 && !w.shows(from) {
		return
	}
	if w.e.inFrame {
		w.follows = true
		return
	}
	w.follow()
}

// shows reports whether id is an element showing a web view.
func (w *webViews) shows(id nodeID) bool {
	x := w.e.ext[id]
	return x != nil && webElemOf(x.widget) != nil
}

// follow moves the keyboard where the focus is: from a page to the
// content, as a dialog opens over the page, and back to the page whose
// element has the focus again, as it closes. A window not active, which
// the platform may activate as its page takes the keyboard, gives it none.
func (w *webViews) follow() {
	w.follows = false
	e := w.e
	h, ok := e.host.(webHost)
	if !ok || e.closed {
		return
	}
	if !w.shows(e.focused) {
		w.taken = h.takeKeyboard() || w.taken
		return
	}
	if !w.taken || e.inactive {
		return
	}
	if n := w.native(webElemOf(e.ext[e.focused].widget)); n != nil {
		w.taken = false
		n.Focus()
	}
}

// activated gives the page the keyboard it is owed since the focus went
// back to its element in the window not active (follow).
func (w *webViews) activated() {
	if w.taken && w.shows(w.e.focused) {
		w.follow()
	}
}

// enter moves the focus to the element id showing a web view whose page
// has the keyboard, which needs none given.
func (w *webViews) enter(id nodeID) {
	e, heard := w.e, w.heard
	w.heard, w.follows, w.taken = true, false, false
	e.setFocus(id, false)
	w.heard = heard
	if e.focused != id {
		w.focusSet(id, e.focused) // an OnFocus moved it on
	}
}

// focus moves the focus to the element showing the web view whose page the
// app gave the keyboard.
func (w *webViews) focus(ev platform.SurfaceEvent) bool {
	if we := w.elemOf(ev.WebView); we != nil {
		w.enter(we.id)
	}
	return false
}

// press handles a press that went to a web view: the elements under it
// hover, the layers it is outside of close, and the focus goes to the web
// view's element, as its page has the keyboard, but nothing is pressed.
func (w *webViews) press(ev platform.SurfaceEvent) bool {
	e := w.e
	p := evPoint(ev)
	e.pointer, e.pointerIn = p, true
	e.setHover(e.hit(p))
	if e.pressOutside(p) {
		return false
	}
	if ev.Button != 0 {
		return false
	}
	for id := e.hit(p); id != 0; id = e.n(id).parent {
		if x := e.ext[id]; x != nil {
			if webElemOf(x.widget) != nil {
				w.enter(id)
				return false
			}
		}
	}
	return false
}

// key handles a key pressed in a page that the page left unhandled: the
// content takes it as if the element showing the web view had the focus,
// which it moves there, without showing it, as the page has the keyboard.
// The OnKey handlers around it and the shortcuts see it.
func (w *webViews) key(ev platform.SurfaceEvent) bool {
	if ev.Key == platform.KeyTab || ev.Key == platform.KeyUnknown {
		return false // the page's own, or no key
	}
	we := w.elemOf(ev.WebView)
	if we == nil {
		return false // no element shows it now
	}
	e := w.e
	w.enter(we.id)
	return e.key(KeyEvent{Key: Key(ev.Key), Code: KeyCode(ev.Code), Mods: Modifiers(ev.Mods), Repeat: ev.Repeat})
}

// tabOut moves the focus on from the element showing the web view whose
// page Tab left past its last element, or Shift+Tab past its first.
func (w *webViews) tabOut(ev platform.SurfaceEvent) bool {
	we := w.elemOf(ev.WebView)
	if we == nil {
		return false
	}
	e := w.e
	w.enter(we.id)
	e.moveFocus(ev.Mods&platform.ModShift != 0)
	return false
}

// platformView stands for a view of the platform in a window, which
// places it as it places web views: the surface hosts it (viewhost.Embed,
// which package native sets) the first time a frame shows it. It holds the
// view by its handle, not the Go value: a view the app lets go of is
// released, which tells the window (gone).
type platformView struct {
	view uintptr
	webs *webViews
	n    platform.WebView
	gone bool
	// w and h are the size the view takes by itself, 0 along an axis it
	// has none, and heights those it takes at narrower widths, by width.
	w, h    float32
	heights map[float32]float32
}

// SurfaceWebView is that of surface.WebView, which a platformView is only
// to be shown by an element: the window reaches it through its webHost.
func (p *platformView) SurfaceWebView(*surface.Conn) platform.WebView { return p.n }

// embed puts the view under the surface of h, the first time, and returns
// what stands for it there.
func (p *platformView) embed(h webHost) platform.WebView {
	if p.gone {
		return nil
	}
	if p.n == nil {
		p.n = h.embedView(p.view, p.leave)
	}
	return p.n
}

// leave takes the view out of the window, as it is closed or released.
func (p *platformView) leave() {
	p.gone = true
	if p.n != nil {
		p.n.Close()
		p.n = nil
	}
	p.webs.dirty = true
	// The next frame, placing the views after it paints, lets it go.
	p.webs.e.mark(p.webs.e.root, dirtyPaint)
}
