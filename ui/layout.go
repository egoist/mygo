package ui

import (
	sa "github.com/egoist/mygo/internal/styleattr"
	"math"

	"github.com/egoist/mygo/internal/gridlayout"
	"github.com/egoist/mygo/style"
)

// inf is an unbounded size.
const inf = float32(1e30)

// layout lays out what changed since the last frame, and the whole window
// when it resized. A node whose layout and subtree are clean, arranged at
// the size it had, keeps its children where they were.
func (e *engine) layout() {
	e.resized = e.width != e.laidW || e.height != e.laidH
	defer func() { e.resized = false }()
	if e.resized {
		e.mark(e.root, dirtyLayout)
		for _, l := range e.layers {
			e.mark(l.root, dirtyLayout)
		}
		e.laidW, e.laidH = e.width, e.height
	}
	// A virtual container placing its rows may find that its content's
	// height changed its own, and lay it out anew: a few rounds settle it.
	e.pass++
	moved := e.moved
	defer func() {
		if e.insets.Bottom > 0 && (e.moved != moved || e.resized) {
			e.extendUnderBottom()
		}
	}()
rounds:
	for range 4 {
		root := e.n(e.root)
		switch {
		case layoutDirty(root):
			w, h := e.width, e.height
			if inspectorBuilt {
				// Beside the inspector's panel, or above it.
				w -= e.dock
				h -= e.dockH
			}
			e.arrange(e.root, w, h)
		case root.dirty&(dirtyWindow|dirtyWindow<<16) != 0:
			// Only virtual containers place rows again: scrolled, or a row
			// in them laid out anew. Nothing around them lays out.
			e.window(e.root)
		case e.placeShown != nil && e.placeShown():
			// What shows of an element placing only that changed, as a
			// container around it scrolled.
			e.window(e.root)
		default:
			break rounds
		}
		e.pass++
	}
	// The layers after the view, which they may be placed by, settled as
	// the view is: a virtual container in one places its rows again.
	for _, l := range e.layers {
		if l.ghost {
			continue
		}
		var saved Stats
		if inspectorBuilt {
			saved = e.stats
		}
		e.layoutLayer(l)
		for range 4 {
			r := e.n(l.root)
			if layoutDirty(r) {
				e.layoutLayer(l)
			} else if r.dirty&(dirtyWindow|dirtyWindow<<16) != 0 {
				e.window(l.root)
			} else {
				break
			}
			e.pass++
		}
		if inspectorBuilt && l.flags&layerUncounted != 0 {
			e.stats = saved
		}
	}
}

// window has the virtual containers marked dirtyWindow in id's subtree
// place their rows again.
func (e *engine) window(id nodeID) {
	n := e.n(id)
	if n.dirty&dirtyWindow != 0 {
		n.dirty &^= dirtyWindow
		if x := e.ext[id]; x != nil && x.virt != nil && n.laid {
			x.virt.layout(false)
			if r, ok := x.virt.(rowsOwner); ok && r.empty() != r.laidEmpty() {
				// Its other children show, or hide, as it empties or
				// fills (arrangeListExtras).
				e.mark(id, dirtyLayout)
			}
		}
	}
	if n = e.n(id); n.dirty&(dirtyWindow<<16) == 0 {
		return
	}
	n.dirty &^= dirtyWindow << 16
	for c := n.first; c != 0; c = e.n(c).next {
		if e.n(c).dirty&(dirtyWindow|dirtyWindow<<16) != 0 {
			e.window(c)
		}
	}
}

// layoutDirty reports whether id or a node inside it lays out again.
func layoutDirty(n *node) bool { return n.dirty&(dirtyLayout|dirtyLayout<<16) != 0 }

// firstKid returns the first child of p in the flow: groups give their
// children in their place, and hidden nodes are skipped.
func (e *engine) firstKid(p nodeID) nodeID { return e.flowFrom(e.n(p).first, p) }

// nextKid returns the child of p in the flow after c.
func (e *engine) nextKid(c, p nodeID) nodeID { return e.flowFrom(e.after(c, p), p) }

func (e *engine) flowFrom(c, p nodeID) nodeID {
	for c != 0 {
		n := e.n(c)
		switch {
		case n.flags&flagHidden != 0 || n.kind != kindGroup && n.flags&(flagExiting|flagCollapsing) == flagExiting:
			// Leaving nodes take no room: they stay where they were,
			// but for the room they collapse from. A group leaving, as a
			// row of a For, holds nodes leaving, which say so.
			c = e.after(c, p)
		case n.kind == kindGroup:
			if n.first != 0 {
				c = n.first
			} else {
				c = e.after(c, p)
			}
		default:
			return c
		}
	}
	return 0
}

// after returns the node after c among the children of p, groups
// flattened: c's next sibling, or that of the group it ends.
func (e *engine) after(c, p nodeID) nodeID {
	for c != 0 && c != p {
		n := e.n(c)
		if n.next != 0 {
			return n.next
		}
		c = n.parent
	}
	return 0
}

// edges returns the room padding and border take on each side.
func (s *cstyle) edges() (l, t, r, b float32) {
	bt, br, bb, bl := s.borders()
	return s.Padding.Left + bl, s.Padding.Top + bt, s.Padding.Right + br, s.Padding.Bottom + bb
}

// padAlong returns the room padding and border take along a row's
// direction or a column's.
func (s *cstyle) padAlong(row bool) float32 {
	l, t, r, b := s.edges()
	if row {
		return l + r
	}
	return t + b
}

// borders returns the widths of the border's sides: its Borders', or
// BorderWidth on each.
func (s *cstyle) borders() (t, r, b, l float32) {
	if s.Borders.IsSet() {
		return s.Borders.Top, s.Borders.Right, s.Borders.Bottom, s.Borders.Left
	}
	bw := s.BorderWidth
	return bw, bw, bw, bw
}

// borderSides returns the widths of the border's sides, top, right,
// bottom and left, as a scene.Op's.
func (s *cstyle) borderSides() [4]float32 {
	t, r, b, l := s.borders()
	return [4]float32{t, r, b, l}
}

// bordered reports whether the style has a border of some width.
func (s *cstyle) bordered() bool {
	t, r, b, l := s.borders()
	return t > 0 || r > 0 || b > 0 || l > 0
}

// clampSize bounds v by the min and max lengths within base.
func clampSize(v float32, mn, mx style.Length, base float32) float32 {
	if m, ok := mx.Resolve(base); ok && v > m {
		v = m
	}
	if m, ok := mn.Resolve(base); ok && v < m {
		v = m
	}
	return max(v, 0)
}

// scrolls reports whether the style scrolls horizontally and vertically.
func (s *cstyle) scrolls() (x, y bool) {
	switch s.Overflow {
	case style.Scroll:
		return false, true
	case style.ScrollX:
		return true, false
	case style.ScrollBoth:
		return true, true
	}
	return false, false
}

// clips reports whether the style clips what is inside it, along either
// axis: Clip, ClipX, ClipY or a scroll.
func (s *cstyle) clips() bool { return s.Overflow != 0 && s.Overflow != style.Visible }

// clipsBoth reports whether the style clips what is inside it along both
// axes: all but ClipX and ClipY.
func (s *cstyle) clipsBoth() bool {
	return s.clips() && s.Overflow != style.ClipX && s.Overflow != style.ClipY
}

// clipsX reports whether the style clips what is inside it at its left
// and right edges.
func (s *cstyle) clipsX() bool { return s.clips() && s.Overflow != style.ClipY }

// clipTo returns r, a box of an element of the style, as far as it
// clips: reaching far beyond it along an axis it does not clip (ClipX,
// ClipY).
func (s *cstyle) clipTo(r Rect) Rect {
	const far = 1e6
	switch s.Overflow {
	case style.ClipX:
		r.Y, r.H = -far, 2*far
	case style.ClipY:
		r.X, r.W = -far, 2*far
	}
	return r
}

// measure returns the size id takes within maxW×maxH, which percentages
// are of too (inf for unbounded).
func (e *engine) measure(id nodeID, maxW, maxH float32) (float32, float32) {
	n := e.n(id)
	if n.mpass != 0 && (!layoutDirty(n) || n.mpass == e.pass) && n.maxW == maxW && n.maxH == maxH {
		return n.mw, n.mh
	}
	if n.mpass2 != 0 && (!layoutDirty(n) || n.mpass2 == e.pass) && n.maxW2 == maxW && n.maxH2 == maxH {
		return n.mw2, n.mh2
	}
	e.stats.Measured++
	s := e.style(id)
	w, hasW := s.Width.Resolve(maxW)
	h, hasH := s.Height.Resolve(maxH)
	if hasW {
		// What is inside lays out within the width it is bounded to, as
		// arranging it does.
		w = clampSize(w, s.MinWidth, s.MaxWidth, maxW)
	}
	if hasH {
		// The same for the height, before an aspect ratio takes the width
		// from it.
		h = clampSize(h, s.MinHeight, s.MaxHeight, maxH)
	}
	if ar := s.AspectRatio; ar > 0 {
		// One side known, the other follows.
		switch {
		case hasW && !hasH:
			h, hasH = w/ar, true
		case hasH && !hasW:
			w, hasW = clampSize(h*ar, s.MinWidth, s.MaxWidth, maxW), true
		}
	}
	l, t, r, b := s.edges()
	var cw, ch float32
	if !hasW || !hasH {
		iw, ih := maxW, maxH
		if hasW {
			iw = w
		}
		if hasH {
			ih = h
		}
		if iw < inf {
			iw = max(iw-l-r, 0)
		}
		if ih < inf {
			ih = max(ih-t-b, 0)
		}
		if mx, ok := s.MaxWidth.Resolve(maxW); ok && !hasW {
			// What is inside lays out within its widest, as arranging it
			// does: a text wraps there.
			iw = min(iw, max(mx-l-r, 0))
		}
		if n.kind == kindText {
			if n.dirty&dirtyText != 0 {
				// Shaped anew here, which arranging it need not do again.
				e.tcache[id].ok = false
				n.dirty &^= dirtyText
			}
			tl := e.shape(id, iw)
			cw, ch = tl.Width, tl.Height
			if len(tl.Lines) == 0 {
				_, _, lh := e.text.Metrics(e.textStyleOf(id).ts)
				ch = lh
			}
			cw = float32(math.Ceil(float64(cw)))
		} else if m := e.measurer(id); m != nil {
			cw, ch = m.measureContent(iw, ih)
		} else {
			cw, ch = e.content(id, s, iw, ih, hasH)
		}
	}
	if !hasW {
		w = cw + l + r
	}
	if !hasH {
		h = ch + t + b
		if s.AspectRatio > 0 {
			h = w / s.AspectRatio
		}
	}
	sx, sy := s.scrolls()
	if n.flags&flagVirtual != 0 {
		sy = true
	}
	if sx && maxW < inf && !hasW {
		w = min(w, maxW)
	}
	if sy && maxH < inf && !hasH {
		h = min(h, maxH)
	}
	// No smaller than its padding and border, whatever its size says, as
	// in CSS.
	w = max(clampSize(w, s.MinWidth, s.MaxWidth, maxW), l+r)
	h = max(clampSize(h, s.MinHeight, s.MaxHeight, maxH), t+b)
	n = e.n(id)
	if n.mpass == e.pass || !layoutDirty(n) {
		// The last measure stays good beside this one.
		n.maxW2, n.maxH2, n.mw2, n.mh2, n.mpass2 = n.maxW, n.maxH, n.mw, n.mh, n.mpass
	} else {
		n.mpass2 = 0
	}
	n.maxW, n.maxH, n.mw, n.mh, n.mpass = maxW, maxH, w, h, e.pass
	return w, h
}

// contentMeasurer is a widget that sizes its element's content itself,
// as a text area does its text, in place of children.
type contentMeasurer interface {
	measureContent(maxW, maxH float32) (w, h float32)
}

// contentFitter is a widget that chooses the children of its element
// that show at the size it is given, before they are laid out in it, as
// a toolbar hides those that do not fit.
type contentFitter interface {
	fit(iw, ih float32)
}

// measurer returns the widget of id that sizes its content, if it has
// one.
func (e *engine) measurer(id nodeID) contentMeasurer {
	if x := e.ext[id]; x != nil {
		m, _ := x.widget.(contentMeasurer)
		return m
	}
	return nil
}

// content returns the size of the children of id laid out in its content
// box of iw×ih: a height that is not definite (its Height not set) is
// only room, which the children's percentage heights are not of.
func (e *engine) content(id nodeID, s *cstyle, iw, ih float32, definite bool) (float32, float32) {
	if e.n(id).flags&flagVirtual != 0 {
		// What a virtual container holds is as high as its rows, known or
		// estimated: it does not measure them.
		return e.ext[id].virt.contentSize()
	}
	row := s.Direction == style.Horizontal
	sx, sy := s.scrolls()
	if sx {
		iw = inf
	}
	if sy {
		ih = inf
	}
	if s.isGrid() && gridlayout.Layout != nil {
		// Its rows as high as their content asks, unless its height is
		// set: they share the room only as it is laid out.
		if _, set := s.Height.Resolve(ih); !set {
			ih = inf
		}
		return e.layoutGrid(id, iw, ih, false)
	}
	gap, lineGap := s.flexGaps(row)
	mainSize := ih
	if row {
		mainSize = iw
	}
	wrap := s.Wrap && mainSize < inf
	// Lines: along, as long as the longest; across, their heights and
	// the gaps between them. A child collapsing takes part of its room
	// and of the gap before it.
	var main, cross, lineMain, lineCross, shrinkable, ascent, descent float32
	count := 0
	start := len(e.kidsBuf)
	defer func() { e.kidsBuf = e.kidsBuf[:start] }()
	for c := e.firstKid(id); c != 0; c = e.nextKid(c, id) {
		cs := e.style(c)
		if cs.outOfFlow() {
			continue
		}
		kh := ih
		if !definite && cs.percentHeight() {
			// Its height is a percentage of one not known yet: it is
			// as high as its content, as in CSS.
			kh = inf
		}
		cw, ch := e.measure(c, iw, kh)
		if w, h, ok := stretchedRatio(s, cs, iw, ih); ok {
			cw, ch = w, h
		}
		if row && !wrap {
			cw, ch = e.floored(c, cs, cw, ch, iw, ih)
		}
		f := e.collapsed(c)
		if f == 1 {
			if shown, ok := e.sizing(c, cs, row); ok {
				// Resizing: it takes the room it shows.
				if row {
					cw = shown
				} else {
					ch = shown
				}
			}
		}
		k := kid{id: c, main: cw, cross: ch, basis: cw, f: f}
		k.margins(cs, row, false, false)
		m, x := ch, cw
		if row {
			m, x = cw, ch
		}
		m += k.ms + k.me
		x += k.cs + k.ce
		if count > 0 && wrap && lineMain+(gap+m)*f > mainSize+0.01 {
			main, cross = max(main, lineMain), cross+max(lineCross, ascent+descent)+lineGap
			lineMain, lineCross, ascent, descent, count = 0, 0, 0, 0, 0
		}
		if count > 0 {
			lineMain += gap * f
		}
		lineMain += m * f
		lineCross = max(lineCross, x)
		if row && k.auto&(autoCS|autoCE) == 0 {
			if a := cs.AlignSelf; a == style.Baseline || a == 0 && s.Align == style.Baseline {
				// Its baseline, laid out to find it, lines up with the
				// others'.
				if cn := e.n(c); cn.laid && (cn.w != cw || cn.h != ch) {
					// At another size than its row gave it: the row lays
					// out again to give it back.
					e.relaid(id)
				}
				e.arrange(c, cw, ch)
				b, ok := e.baselineOf(c)
				if !ok {
					b = ch
				}
				b += k.cs
				ascent, descent = max(ascent, b), max(descent, x-b)
			}
		}
		if row && !wrap {
			if !cs.NoShrink {
				shrinkable += cw
			}
			e.kidsBuf = append(e.kidsBuf, k)
		}
		count++
	}
	main, cross = max(main, lineMain), cross+max(lineCross, ascent+descent)
	if over := main - iw; row && !wrap && !sx && iw < inf && over > 0 && shrinkable > 0 {
		// Wider than the room: the children shrink as arrange shrinks
		// them, and a text wraps at its narrower width, taller.
		main, cross = 0, 0
		e.shrinkKids(e.kidsBuf[start:], over, true, iw)
		for i, k := range e.kidsBuf[start:] {
			cs := e.style(k.id)
			if !cs.NoShrink {
				k.main = clampSize(k.main, cs.MinWidth, cs.MaxWidth, iw)
				if k.main != k.basis {
					kh := ih
					if !definite && cs.percentHeight() {
						kh = inf
					}
					_, k.cross = e.measure(k.id, k.main, kh)
				}
			}
			if i > 0 {
				main += gap * k.f
			}
			main += (k.main + k.ms + k.me) * k.f
			cross = max(cross, k.cross+k.cs+k.ce)
		}
	}
	if row {
		return main, cross
	}
	return cross, main
}

// percentHeight reports whether the style's height, or its minimum or
// maximum, is a percentage of its container's.
func (s *cstyle) percentHeight() bool {
	_, h := s.Height.Percent()
	_, mn := s.MinHeight.Percent()
	_, mx := s.MaxHeight.Percent()
	return h || mn || mx
}

// isGrid reports whether the style lays its children out in a grid.
func (s *cstyle) isGrid() bool { return s.Columns.Len() > 0 || s.Rows.Len() > 0 }

// gaps returns the room between the children horizontally and
// vertically.
func (s *cstyle) gaps() (x, y float32) {
	x, y = s.Gap, s.Gap
	if s.has(sa.UGapX) {
		x = s.GapX
	}
	if s.has(sa.UGapY) {
		y = s.GapY
	}
	return x, y
}

// flexGaps returns the room between the children along the direction and
// between lines.
func (s *cstyle) flexGaps(row bool) (along, lines float32) {
	x, y := s.gaps()
	if row {
		return x, y
	}
	return y, x
}

// arrange gives id the size w×h, and lays its children out in it.
func (e *engine) arrange(id nodeID, w, h float32) {
	n := e.n(id)
	if (n.laid && (n.w != w || n.h != h || n.flags&flagMoving != 0) || n.flags&flagEntering != 0) && e.motion != nil {
		// A Size transition gives it the size it shows on the way.
		w, h = e.motion.sized(e, id, w, h)
		n = e.n(id)
	}
	if !layoutDirty(n) && n.laid && n.w == w && n.h == h {
		return
	}
	defer e.noteOverflow(id)
	resized := n.w != w || n.h != h
	n.w, n.h, n.laid = w, h, true
	if resized {
		e.moved++
		// What it paints, and what is inside it that it clips, changes.
		n.dirty |= dirtyPaint
		e.mark(id, dirtyPaint)
		if n.flags&flagPosed != 0 && n.first != 0 {
			// Its pose turns and scales around its middle, and moves by
			// shares of its size: what is inside it paints anew posed so.
			e.repose(id)
		}
		n = e.n(id)
	}
	n.dirty &^= dirtyLayout | dirtyLayout<<16
	if n.kind == kindText {
		if n.dirty&dirtyText != 0 {
			e.tcache[id].ok = false
			n.dirty &^= dirtyText
		}
		if e.inline != nil && n.first != 0 {
			// The elements inside it, where their objects went.
			l, t, r, _ := e.style(id).edges()
			e.inline.place(id, l, t, max(w-l-r, 0))
		}
		return
	}
	e.stats.Arranged++
	outer := e.arranging
	e.arranging = id
	defer func() { e.arranging = outer }()
	if n.flags&flagVirtual != 0 {
		n.dirty &^= dirtyWindow
		v := e.ext[id].virt
		v.layout(true)
		if r, ok := v.(rowsOwner); ok {
			e.arrangeListExtras(id, w, h, r)
		}
		return
	}
	s := e.style(id)
	l, t, r, b := s.edges()
	iw, ih := max(w-l-r, 0), max(h-t-b, 0)
	x := e.ext[id]
	if x != nil && x.widget != nil {
		if f, ok := x.widget.(contentFitter); ok {
			// It chooses the children that show at this size, as a
			// toolbar those that fit.
			f.fit(iw, ih)
			s = e.style(id)
		}
	}
	row := s.Direction == style.Horizontal
	sx, sy := s.scrolls()
	var extentW, extentH float32
	// Right to left, the children's boxes mirror across the content box,
	// or across what scrolls of it.
	rtl := e.rtlAt(id)
	span := iw
	if s.isGrid() && gridlayout.Layout != nil {
		gw, gh := iw, ih
		if sx {
			gw = inf
		}
		if sy {
			gh = inf
		}
		extentW, extentH = e.layoutGrid(id, gw, gh, true)
	} else {
		var em, ec float32
		em, ec, span = e.arrangeFlex(id, s, row, sx, sy, rtl, l, t, iw, ih)
		extentW, extentH = ec, em
		if row {
			extentW, extentH = em, ec
		}
	}
	if x != nil && x.widget != nil {
		if a, ok := x.widget.(childAligner); ok {
			a.alignChildren()
		}
	}
	e.arrangeOutOfFlow(id, s, w, h, rtl, nil)
	if sx || sy {
		x := e.x(id)
		was := x.contentW
		x.contentW, x.contentH = extentW+l+r, extentH+t+b
		switch {
		case rtl && sx:
			// Right to left, scrolling sideways starts at the right, and
			// keeps the right where it is as what it holds grows.
			x.contentW = max(x.contentW, span+l+r)
			if was == 0 || !x.scrollRTL {
				x.scrollX = x.contentW - w
			} else {
				x.scrollX += x.contentW - was
			}
			x.scrollRTL = true
		case x.scrollRTL:
			x.scrollX, x.scrollRTL = 0, false
		}
		e.clampScroll(id)
	}
}

// arrangeOutOfFlow places id's children out of the flow from the edges
// inside its border, as CSS places them in the padding box; w and h are
// id's size. rows, if not nil, lays out id's rows itself, which this
// leaves to it.
func (e *engine) arrangeOutOfFlow(id nodeID, s *cstyle, w, h float32, rtl bool, rows rowsOwner) {
	bt, br, bb, bl := s.borders()
	pw, ph := max(w-bl-br, 0), max(h-bt-bb, 0)
	for c := e.firstKid(id); c != 0; c = e.nextKid(c, id) {
		if rows != nil && rows.isRow(c) {
			continue
		}
		cs := e.style(c)
		if !cs.outOfFlow() {
			continue
		}
		cw, ch := e.measure(c, pw, ph)
		left, hasL := cs.Left.Resolve(pw)
		right, hasR := cs.Right.Resolve(pw)
		top, hasT := cs.Top.Resolve(ph)
		bottom, hasB := cs.Bottom.Resolve(ph)
		var mt, mr, mb, ml float32
		if m := &cs.Margin; m.IsSet() {
			mt, mr, mb, ml = noAuto(m.Top), noAuto(m.Right), noAuto(m.Bottom), noAuto(m.Left)
		}
		if at, self, ok := cs.Attach.Anchors(); ok {
			// Its point self on the point at of the padding box, moved by
			// its insets.
			ax, ay := at.Physical(rtl).Fractions()
			fx, fy := self.Physical(rtl).Fractions()
			x := bl + ax*pw - fx*cw + left - right + ml - mr
			y := bt + ay*ph - fy*ch + top - bottom + mt - mb
			e.place(c, x, y)
			e.arrange(c, cw, ch)
			continue
		}
		if hasL && hasR {
			if _, fixed := cs.Width.Resolve(pw); !fixed {
				cw = max(pw-left-right-ml-mr, 0)
			}
		}
		if hasT && hasB {
			if _, fixed := cs.Height.Resolve(ph); !fixed {
				ch = max(ph-top-bottom-mt-mb, 0)
			}
		}
		if m := &cs.Margin; m.IsSet() {
			// Automatic margins take the room left between the insets
			// on both sides, as CSS's: both center it.
			if hasL && hasR {
				ml += autoShare(m.Left, m.Right, pw-left-right-cw-ml-mr)
			}
			if hasT && hasB {
				mt += autoShare(m.Top, m.Bottom, ph-top-bottom-ch-mt-mb)
			}
		}
		x, y := left+ml, top+mt
		if !hasL && (hasR || rtl) {
			x = pw - right - cw - mr
		}
		if !hasT && hasB {
			y = ph - bottom - ch - mb
		}
		e.place(c, bl+x, bt+y)
		e.arrange(c, cw, ch)
	}
}

// rowsOwner is a virtual layout that makes its children, as a list its
// rows, and tells them from children given it besides.
type rowsOwner interface {
	isRow(c nodeID) bool
	// empty reports whether it has no rows to show, and laidEmpty
	// whether it had none as its other children were last laid out.
	empty() bool
	laidEmpty() bool
	setLaidEmpty(bool)
}

// arrangeListExtras lays out the children list id was given besides its
// rows (Children), w by h being its size. Those out of the flow lie over
// the rows, as in any box. Those in the flow show only while the list
// has no rows, as its content, as a message that it is empty: with rows,
// they are hidden as a toolbar hides what does not fit (nodeExt.over).
func (e *engine) arrangeListExtras(id nodeID, w, h float32, rows rowsOwner) {
	empty := rows.empty()
	rows.setLaidEmpty(empty)
	s := e.style(id)
	shows := false
	for c := e.n(id).first; c != 0; c = e.n(c).next {
		shows = e.showListExtra(id, c, empty, rows) || shows
	}
	rtl := e.rtlAt(id)
	if empty && shows {
		l, t, r, b := s.edges()
		sx, sy := s.scrolls()
		e.arrangeFlex(id, s, s.Direction == style.Horizontal, sx, sy, rtl, l, t, max(w-l-r, 0), max(h-t-b, 0))
	}
	e.arrangeOutOfFlow(id, s, w, h, rtl, rows)
}

// showListExtra shows c, a child of list id or inside a group of it, in
// the flow, while the list has no rows, and hides it while it has, and
// reports whether c shows in the flow.
func (e *engine) showListExtra(id, c nodeID, empty bool, rows rowsOwner) bool {
	n := e.n(c)
	if n.kind == kindGroup {
		shows := false
		for k := n.first; k != 0; k = e.n(k).next {
			shows = e.showListExtra(id, k, empty, rows) || shows
		}
		return shows
	}
	if rows.isRow(c) || n.flags&flagRemoved != 0 || e.style(c).outOfFlow() {
		return false
	}
	hidden := n.flags&flagHidden != 0
	switch {
	case empty && hidden && e.overHidden(c):
		n.flags &^= flagHidden
		e.ext[c].over = false
		e.mark(c, dirtyLayout|dirtyPaint|dirtyAccess)
		return true
	case empty:
		return !hidden
	case !hidden:
		n.flags |= flagHidden
		e.x(c).over = true
		if e.focused != 0 && e.within(e.focused, c) {
			e.setFocus(0, false)
		}
		e.mark(id, dirtyPaint|dirtyAccess)
	}
	return false
}

// flexLine is a line of the children of a flex container: those from a
// to b in the engine's stack, across it cross DIPs from the first line's
// start, size DIPs high; base is how far below its start the baselines of
// the children aligned by them are.
type flexLine struct {
	a, b       int
	at, size   float32
	free, grow float32
	base       float32
}

// stretchedRatio returns the size of cs's element, a child of a column of
// style s whose content box is iw×ih, where it has an aspect ratio and
// neither side set, and the column stretches it across: as wide as the
// column but for its margins, its height following, as CSS's. ok is false
// for any other, and in a row, where its width follows its height.
func stretchedRatio(s, cs *cstyle, iw, ih float32) (w, h float32, ok bool) {
	ar := cs.AspectRatio
	if ar <= 0 || iw >= inf || s.Direction == style.Horizontal || s.Wrap || s.WrapReverse {
		return 0, 0, false
	}
	align := cs.AlignSelf
	if align == 0 {
		align = s.Align
	}
	if align != 0 && align != style.Stretch {
		return 0, 0, false
	}
	if _, set := cs.Width.Resolve(iw); set {
		return 0, 0, false
	}
	if _, set := cs.Height.Resolve(ih); set {
		return 0, 0, false
	}
	ml, mr := cs.Margin.Left, cs.Margin.Right
	if style.IsAutoMargin(ml) || style.IsAutoMargin(mr) {
		// Automatic margins across place it rather than stretch it.
		return 0, 0, false
	}
	w = clampSize(max(iw-ml-mr, 0), cs.MinWidth, cs.MaxWidth, iw)
	return w, clampSize(w/ar, cs.MinHeight, cs.MaxHeight, ih), true
}

// spread returns where the first of n things goes in room free, and the
// room between them, as a places them.
func spread(a style.Alignment, free float32, n int) (start, between float32) {
	f := float32(n)
	switch a {
	case style.Center:
		return free / 2, 0
	case style.End:
		return free, 0
	case style.SpaceBetween:
		if n > 1 {
			return 0, free / (f - 1)
		}
	case style.SpaceAround:
		return free / f / 2, free / f
	case style.SpaceEvenly:
		return free / (f + 1), free / (f + 1)
	}
	return 0, 0
}

// flips returns whether a flex container's children mirror across its
// content box horizontally and vertically: right to left, reversed, or
// wrapping in reverse.
func (s *cstyle) flips(row, rtl, wrap bool) (x, y bool) {
	wrapRev := s.WrapReverse && wrap
	if row {
		return rtl != s.Reverse, wrapRev
	}
	return rtl != wrapRev, s.Reverse
}

// arrangeFlex lays the children of id out along its direction in its
// content box of iw×ih from (l, t), on lines as many as Wrap needs, and
// returns how far they reach along it and across it, and the width the
// children mirror across right to left.
func (e *engine) arrangeFlex(id nodeID, s *cstyle, row, sx, sy, rtl bool, l, t, iw, ih float32) (extentMain, extentCross, span float32) {
	mainSize, crossSize := ih, iw
	if row {
		mainSize, crossSize = iw, ih
	}
	scrollMain := row && sx || !row && sy
	scrollCross := row && sy || !row && sx
	gap, lineGap := s.flexGaps(row)
	wrap := (s.Wrap || s.WrapReverse) && !scrollMain
	// The children are laid out from the start of each axis, then
	// mirrored across what flips: right to left, Reverse, WrapReverse.
	flipX, flipY := s.flips(row, rtl, wrap)
	flipMain, flipCross := flipX, flipY
	if !row {
		flipMain, flipCross = flipY, flipX
	}

	// The children's sizes along the direction, from what they measure.
	// The children go on a stack the engine keeps, which the children's
	// own arranging grows past them and gives back; their lines on
	// another.
	start, lstart := len(e.kidsBuf), len(e.linesBuf)
	defer func() { e.kidsBuf, e.linesBuf = e.kidsBuf[:start], e.linesBuf[:lstart] }()
	mw, mh := iw, ih
	if sx {
		mw = inf
	}
	if sy {
		mh = inf
	}
	line := flexLine{a: start}
	// gaps counts the gaps between the line's children, each the part
	// of it the child after it takes as it collapses.
	var total, grow, shrinkable, gaps float32
	endLine := func(b int) {
		total += gap * gaps
		line.b = b
		line.free, line.grow = mainSize-total, grow
		if line.free < 0 && shrinkable > 0 && !scrollMain {
			// Shrunk below their sizes, in proportion to them.
			e.shrinkKids(e.kidsBuf[line.a:b], -line.free, row, mainSize)
			line.free = 0
		}
		e.linesBuf = append(e.linesBuf, line)
		line = flexLine{a: b}
		total, grow, shrinkable, gaps = 0, 0, 0, 0
	}
	for c := e.firstKid(id); c != 0; c = e.nextKid(c, id) {
		cs := e.style(c)
		if cs.outOfFlow() {
			continue
		}
		cw, ch := e.measure(c, mw, mh)
		if w, h, ok := stretchedRatio(s, cs, mw, mh); ok {
			cw, ch = w, h
		}
		if row && !wrap {
			cw, ch = e.floored(c, cs, cw, ch, mw, mh)
		}
		k := kid{id: c, main: ch, cross: cw, f: 1}
		if row {
			k.main, k.cross = cw, ch
		}
		if !scrollMain && mainSize < inf && cs.growIn(row) > 0 && cs.AspectRatio == 0 && !sizedAlong(cs, row, mainSize) {
			// As before 1.0, what grows from no size of its own starts
			// from none (CSS's flex: 1) in a parent of a known size: the
			// room left is shared by what grows, not by what its content
			// asks, which would take it from its siblings.
			if row {
				k.natural = max(k.main, 1)
			}
			// None but its padding and border, as in CSS.
			k.main = cs.padAlong(row)
		}
		k.margins(cs, row, flipMain, flipCross)
		if f := e.collapsed(c); f < 1 {
			// Collapsing: laid out at its size, taking part of its room.
			k.f, k.full = f, k.main
			k.main *= f
		} else if shown, ok := e.sizing(c, cs, row); ok {
			// Resizing: laid out at its size, taking the room it shows.
			k.full, k.main, k.sizing = k.main, shown, true
		}
		k.basis = k.main
		outer := k.main + (k.ms+k.me)*k.f
		n := len(e.kidsBuf)
		if wrap && n > line.a && total+gap*(gaps+k.f)+outer > mainSize+0.01 {
			endLine(n)
		}
		if n > line.a {
			gaps += k.f
		}
		total += outer
		if g := cs.growIn(row); g > 0 {
			// A Grow below 0 grows nothing, as CSS's flex-grow, rather
			// than taking from what its siblings share.
			grow += g
		}
		if !cs.NoShrink && !k.sizing {
			shrinkable += k.main
		}
		e.kidsBuf = append(e.kidsBuf, k)
	}
	endLine(len(e.kidsBuf))
	lines := e.linesBuf[lstart:]

	// Along: grown into the room left. Across: as measured at the size
	// along, a line as high as its highest child. One walk of a line's
	// children does both, each child's growth its own.
	for li := range lines {
		ln := &lines[li]
		growing := ln.free > 0 && ln.grow > 0 && !scrollMain
		var ascent, descent float32
		baselines := false
		for i := ln.a; i < ln.b; i++ {
			k := &e.kidsBuf[i]
			cs := e.style(k.id)
			if g := cs.growIn(row); growing && g > 0 {
				k.main += ln.free * g / ln.grow
			}
			if k.natural > k.main {
				// Given less than its content asks, it keeps its widest
				// word, as a row's other children do.
				if f := min(e.minWidth(k.id, iw), k.natural); k.main < f {
					k.main = f
				}
			}
			align := cs.AlignSelf
			if align == 0 {
				align = s.Align
			}
			if align == 0 {
				align = style.Stretch
			}
			if row {
				k.main = clampSize(k.main, cs.MinWidth, cs.MaxWidth, iw)
			} else {
				k.main = clampSize(k.main, cs.MinHeight, cs.MaxHeight, ih)
			}
			if k.main != k.basis || k.natural > 0 {
				switch {
				case cs.AspectRatio > 0:
					// Its other side follows its ratio.
					if row {
						k.cross = k.main / cs.AspectRatio
					} else {
						k.cross = k.main * cs.AspectRatio
					}
				case row:
					// A text wraps anew at its new width, and so is taller.
					_, cross := e.measure(k.id, k.main, mh)
					// Measuring may grow kidsBuf, and move it.
					k = &e.kidsBuf[i]
					k.cross = cross
				case e.n(k.id).kind == kindText:
					k.cross, _ = e.measure(k.id, mw, k.main)
				}
			}
			if align == style.Baseline && (row && flipCross || !row && wrap && s.WrapReverse || k.auto&(autoCS|autoCE) != 0) {
				// Wrapping in reverse or with automatic margins across,
				// it is Start.
				align = style.Start
			}
			k.align = align
			if align == style.Baseline && !row {
				// Across a column, the left edges are the baselines, as
				// in Chrome, even right to left, where the cross axis
				// starts at the right.
				k.base = k.cs
				if flipCross {
					k.base += k.cross
				}
				ascent = max(ascent, k.base)
				descent = max(descent, k.cross+k.cs+k.ce-k.base)
				baselines = true
			} else if align == style.Baseline {
				// Laid out to find its baseline, below its margin's top.
				e.arrange(k.id, k.main, k.cross)
				// Arranging it may grow kidsBuf, and move it.
				k = &e.kidsBuf[i]
				b, ok := e.baselineOf(k.id)
				if !ok {
					b = k.cross
				}
				k.base = k.cs + b
				ascent = max(ascent, k.base)
				descent = max(descent, k.cross+k.cs+k.ce-k.base)
				baselines = true
			}
			ln.size = max(ln.size, k.cross+k.cs+k.ce)
		}
		if baselines {
			ln.size = max(ln.size, ascent+descent)
			ln.base = ascent
		}
		if growing {
			ln.free = 0
		}
	}
	tallest := lines[0].size
	// The lines across, as AlignContent places them: a container that
	// does not wrap is one line as high as itself.
	if !wrap {
		lines[0].size = max(crossSize, 0)
		if crossSize >= inf {
			lines[0].size = tallest
		}
	} else {
		var used float32
		for _, ln := range lines {
			used += ln.size
		}
		used += lineGap * float32(len(lines)-1)
		free := crossSize - used
		var at, between float32
		if free > 0 && crossSize < inf && !scrollCross {
			at, between = spread(s.AlignContent, free, len(lines))
			if s.AlignContent == style.Stretch {
				for i := range lines {
					lines[i].size += free / float32(len(lines))
				}
			}
		}
		for i := range lines {
			lines[i].at = at
			at += lines[i].size + lineGap + between
		}
	}
	// The lengths the children mirror across: the content box, or what
	// scrolls of it.
	mainSpan, crossSpan := mainSize, crossSize
	if flipMain && scrollMain {
		for _, ln := range lines {
			var along float32
			for i := ln.a; i < ln.b; i++ {
				k := &e.kidsBuf[i]
				if i > ln.a {
					along += gap * k.f
				}
				along += k.main + (k.ms+k.me)*k.f
			}
			mainSpan = max(mainSpan, along)
		}
	}
	if flipCross && scrollCross {
		if wrap {
			last := lines[len(lines)-1]
			crossSpan = max(crossSpan, last.at+last.size)
		} else {
			crossSpan = max(crossSpan, tallest)
		}
	}
	spanX, spanY := crossSpan, mainSpan
	if row {
		spanX, spanY = mainSpan, crossSpan
	}
	for _, ln := range lines {
		lineCross := ln.size
		// Along: where the first goes, and the room between. Automatic
		// margins take the room left first.
		var pos, between float32
		if ln.free > 0 {
			autos := 0
			for i := ln.a; i < ln.b; i++ {
				a := e.kidsBuf[i].auto
				autos += int(a&autoMS) + int(a&autoME>>1)
			}
			if autos > 0 {
				share := ln.free / float32(autos)
				for i := ln.a; i < ln.b; i++ {
					k := &e.kidsBuf[i]
					if k.auto&autoMS != 0 {
						k.ms += share
					}
					if k.auto&autoME != 0 {
						k.me += share
					}
				}
			} else {
				pos, between = spread(s.Justify, ln.free, ln.b-ln.a)
			}
		}
		for i := ln.a; i < ln.b; i++ {
			k := &e.kidsBuf[i]
			if i > ln.a {
				pos += (gap + between) * k.f
			}
			pos += k.ms * k.f
			cs := e.style(k.id)
			_, fixedCross := cs.Height.Resolve(ih)
			if !row {
				_, fixedCross = cs.Width.Resolve(iw)
			}
			if k.align == style.Stretch && !fixedCross && !scrollCross && k.auto&(autoCS|autoCE) == 0 && cs.AspectRatio == 0 {
				if row {
					k.cross = clampSize(lineCross-k.cs-k.ce, cs.MinHeight, cs.MaxHeight, ih)
				} else {
					k.cross = clampSize(lineCross-k.cs-k.ce, cs.MinWidth, cs.MaxWidth, iw)
				}
			}
			off := ln.at + k.cs
			room := lineCross - k.cross - k.cs - k.ce
			switch {
			case scrollCross:
			case k.auto&(autoCS|autoCE) == autoCS|autoCE:
				off += room / 2
			case k.auto&autoCS != 0:
				off += room
			case k.auto&autoCE != 0:
			case k.align == style.Baseline:
				off = ln.at + ln.base - k.base + k.cs
			case k.align == style.Center:
				off += room / 2
			case k.align == style.End:
				off += room
			}
			var x, y, cw, ch float32
			full := k.main
			switch {
			case k.f < 1:
				full = max(k.full, k.main)
			case k.sizing:
				full = k.full
			}
			if row {
				x, y, cw, ch = l+pos, t+off, full, k.cross
			} else {
				x, y, cw, ch = l+off, t+pos, k.cross, full
			}
			if flipX {
				x = 2*l + spanX - x - cw
			}
			if flipY {
				y = 2*t + spanY - y - ch
			}
			dx, dy := cs.relative(rtl, iw, ih)
			e.place(k.id, x+dx, y+dy)
			e.arrange(k.id, cw, ch)
			k = &e.kidsBuf[i] // arranging it may have moved kidsBuf
			if k.f < 1 {
				e.collapseBox(k.id, row, k.main)
			}
			pos += k.main + k.me*k.f
			extentCross = max(extentCross, off+k.cross+k.ce)
		}
		extentMain = max(extentMain, pos)
	}
	return extentMain, extentCross, spanX
}

// kid is a child being laid out.
type kid struct {
	id                 nodeID
	main, cross, basis float32
	align              style.Alignment
	// f is the part of its room it takes as it collapses, full the room
	// it collapses from, or the size it is laid out at as a Size
	// transition moves it (sizing), its room the size it shows.
	f, full float32
	sizing  bool
	// ms and me are its margins along the direction, at its start and
	// end as laid out before mirroring, cs and ce across it; auto says
	// which are automatic. base is how far below its margin's top its
	// baseline is, aligned by its baseline.
	ms, me, cs, ce float32
	auto           uint8
	base           float32
	// natural is how wide a child of a row growing from none would be,
	// as its content asks, 0 for the others: one given less is held at
	// its widest word.
	natural float32
}

// sizedAlong reports whether s sets the element's size along its parent's
// direction, a row's Width or a column's Height, in a parent main wide or
// high.
func sizedAlong(s *cstyle, row bool, main float32) bool {
	l := s.Height
	if row {
		l = s.Width
	}
	_, ok := l.Resolve(main)
	return ok
}

// shrinkKids shrinks kids by over along the direction, in proportion to
// their sizes less their padding and border (CSS flexbox §9.7), but those
// that keep theirs (NoShrink): the children of a row no narrower than
// minWidth, as CSS's flexible lengths, one reaching it staying there as
// the others shrink by the rest. A column's shrink to their padding, as
// what scrolls in them does. No child goes below its padding and border.
// pw is the row's width.
func (e *engine) shrinkKids(kids []kid, over float32, row bool, pw float32) {
	// Two numbers a child: the narrowest it goes (-1 when it keeps its
	// size), then the room of its own it shrinks in proportion to.
	fl := e.floors[:0]
	for i := range kids {
		k := &kids[i]
		cs := e.style(k.id)
		f, own := float32(-1), float32(0)
		if !cs.NoShrink && !k.sizing {
			pad := cs.padAlong(row)
			f = 0
			if row {
				f = min(e.minWidth(k.id, pw), k.basis)
			}
			f = max(f, min(pad, k.basis))
			own = max(k.basis-pad, 0)
		}
		fl = append(fl, f, own)
	}
	e.floors = fl
	for over > 0.001 {
		var sum float32
		for i := range kids {
			if fl[2*i] >= 0 {
				sum += fl[2*i+1]
			}
		}
		if sum <= 0 {
			return
		}
		clamped := false
		for i := range kids {
			k := &kids[i]
			if f := fl[2*i]; f >= 0 && k.basis-over*fl[2*i+1]/sum < f {
				clamped = true
				over -= k.basis - f
				k.main, fl[2*i] = f, -1
			}
		}
		if !clamped {
			for i := range kids {
				if k := &kids[i]; fl[2*i] >= 0 {
					k.main = max(k.basis-over*fl[2*i+1]/sum, 0)
				}
			}
			return
		}
	}
}

// floored returns the size w×h child c of a row measured at in iw×ih,
// widened to minWidth when a text in it wrapped: laid out within less,
// its words would break, as they do not in CSS, where the row overflows.
func (e *engine) floored(c nodeID, cs *cstyle, w, h, iw, ih float32) (float32, float32) {
	if iw >= inf || cs.NoShrink || !e.wrapped(c) {
		return w, h
	}
	if f := e.minWidth(c, iw); f > w {
		_, h = e.measure(c, f, ih)
		return f, h
	}
	return w, h
}

// wrapped reports whether a text in id, as just measured, is on more
// lines than one: only then may it have broken a word to fit, which
// minWidth looks for, shaping it again.
func (e *engine) wrapped(id nodeID) bool {
	n := e.n(id)
	if n.kind == kindText {
		l := e.tcache[id].l
		return l != nil && len(l.Lines) > 1
	}
	for k := e.firstKid(id); k != 0; k = e.nextKid(k, id) {
		if e.wrapped(k) {
			return true
		}
	}
	return false
}

// minWidth returns the narrowest id lays out at in a row, CSS's
// automatic minimum size of a flex item: as wide as its widest word and
// its children's, its MinWidth when set (MinWidth 0 shrinks it to
// nothing), and no wider than its Width. What scrolls, a virtual
// list, a widget sizing its own content and a grid shrink to nothing. pw
// is the width of the row's content box.
func (e *engine) minWidth(id nodeID, pw float32) float32 {
	s := e.style(id)
	if mw, ok := s.MinWidth.Resolve(pw); ok {
		return mw
	}
	n := e.n(id)
	// What scrolls, either way, or clips sideways has no floor of its
	// content's, as CSS's scroll containers: its content scrolls, or is
	// cut, in the room it is given.
	if s.clipsX() || n.flags&flagVirtual != 0 || s.isGrid() || e.measurer(id) != nil {
		return 0
	}
	w := e.contentMin(id, s)
	if sw, ok := s.Width.Resolve(pw); ok {
		w = min(w, sw)
	}
	if mx, ok := s.MaxWidth.Resolve(pw); ok {
		w = min(w, mx)
	}
	return w
}

// contentMin returns the narrowest the content of id lays out at, with
// its padding and border: its widest word, or its children's minWidth,
// side by side in a row.
func (e *engine) contentMin(id nodeID, s *cstyle) float32 {
	n := e.n(id)
	l, _, r, _ := s.edges()
	var c float32
	switch {
	case n.kind == kindText:
		if n.first == 0 {
			c = e.textWidest(id)
		}
	case n.first != 0:
		row := s.Direction == style.Horizontal && !s.Wrap
		gap, _ := s.flexGaps(row)
		count := 0
		for k := e.firstKid(id); k != 0; k = e.nextKid(k, id) {
			ks := e.style(k)
			if ks.outOfFlow() {
				continue
			}
			w := e.minWidth(k, inf)
			if m := &ks.Margin; m.IsSet() {
				w += noAuto(m.Left) + noAuto(m.Right)
			}
			if row {
				if count > 0 {
					w += gap
				}
				c += w
			} else {
				c = max(c, w)
			}
			count++
		}
	}
	return c + l + r
}

// The automatic margins of a kid.
const (
	autoMS uint8 = 1 << iota
	autoME
	autoCS
	autoCE
)

// margins sets the kid's margins from its style, along a row or a column,
// its sides swapped where its parent mirrors it.
func (k *kid) margins(cs *cstyle, row, flipMain, flipCross bool) {
	m := &cs.Margin
	if !m.IsSet() {
		return
	}
	ms, me, xs, xe := m.Left, m.Right, m.Top, m.Bottom
	if !row {
		ms, me, xs, xe = m.Top, m.Bottom, m.Left, m.Right
	}
	if flipMain {
		ms, me = me, ms
	}
	if flipCross {
		xs, xe = xe, xs
	}
	side := func(v float32, bit uint8) float32 {
		if style.IsAutoMargin(v) {
			k.auto |= bit
			return 0
		}
		return v
	}
	k.ms, k.me, k.cs, k.ce = side(ms, autoMS), side(me, autoME), side(xs, autoCS), side(xe, autoCE)
}

// autoShare returns how much of free, the room left beside an element
// placed between insets on both its sides, its start margin a takes, the
// other side's being b: all of it when only a is automatic, half when
// both are, none when a is not or no room is left.
func autoShare(a, b, free float32) float32 {
	if free <= 0 || !style.IsAutoMargin(a) {
		return 0
	}
	if style.IsAutoMargin(b) {
		return free / 2
	}
	return free
}

// noAuto returns a side of a margin, 0 for an automatic one.
func noAuto(v float32) float32 {
	if style.IsAutoMargin(v) {
		return 0
	}
	return v
}

// relative returns how far the insets of s move its element, in its
// parent's flow, from where the layout puts it, its siblings staying
// where they are, as CSS's relative positioning: Left over Right (Right
// over Left right to left), Top over Bottom, their percentages of the
// parent's content box iw×ih.
func (s *cstyle) relative(rtl bool, iw, ih float32) (dx, dy float32) {
	if s.Left == 0 && s.Right == 0 && s.Top == 0 && s.Bottom == 0 || s.Position > style.Relative {
		return 0, 0
	}
	left, hasL := s.Left.Resolve(iw)
	right, hasR := s.Right.Resolve(iw)
	switch {
	case hasR && (rtl || !hasL):
		dx = -right
	case hasL:
		dx = left
	}
	if top, ok := s.Top.Resolve(ih); ok {
		dy = top
	} else if bottom, ok := s.Bottom.Resolve(ih); ok {
		dy = -bottom
	}
	return dx, dy
}

// outOfFlow reports whether the style takes its element out of its
// parent's flow: Absolute, or attached.
func (s *cstyle) outOfFlow() bool { return s.Position == style.Absolute || s.Attach != 0 }

// relaid marks id, a row whose children measuring it laid out at sizes
// other than those it gives them, to lay out again, and the nodes around
// it up to the one arranging them, or the virtual container placing them,
// which arranges them after measuring them: the row, though its size
// stays, gives its children theirs back. The nodes around the one
// arranging, laid out already, are left alone.
func (e *engine) relaid(id nodeID) {
	n := e.n(id)
	n.dirty |= dirtyLayout
	for p := n.parent; p != 0 && p != e.arranging; p = e.n(p).parent {
		pn := e.n(p)
		if pn.flags&flagVirtual != 0 {
			break
		}
		if pn.kind != kindGroup {
			pn.dirty |= dirtyLayout << 16
		}
	}
}

// baselineOf returns how far below the top of id, as laid out, its first
// baseline is, as CSS's: that of its first line of text, or of its first
// child in the flow (in a row, of the first aligned by its baseline),
// which a child without one takes from its bottom; false for an element
// with neither text nor children.
func (e *engine) baselineOf(id nodeID) (float32, bool) {
	n := e.n(id)
	s := e.style(id)
	if n.kind == kindText {
		l, t, r, _ := s.edges()
		tl := e.shape(id, max(n.w-l-r, 0))
		if tl == nil || len(tl.Lines) == 0 {
			return 0, false
		}
		return t + tl.Lines[0].Baseline, true
	}
	if x := e.ext[id]; x != nil {
		if b, ok := x.widget.(baseliner); ok {
			return b.firstBaseline()
		}
	}
	if e.measurer(id) != nil {
		return 0, false
	}
	var first nodeID
	row := s.Direction == style.Horizontal && !s.isGrid()
	for c := e.firstKid(id); c != 0; c = e.nextKid(c, id) {
		cs := e.style(c)
		if cs.outOfFlow() {
			continue
		}
		if first == 0 {
			first = c
		}
		if !row {
			break
		}
		if a := cs.AlignSelf; a == style.Baseline || a == 0 && s.Align == style.Baseline || e.ext[c] != nil && e.ext[c].baseline {
			first = c
			break
		}
	}
	if first == 0 {
		return 0, false
	}
	fn := e.n(first)
	b, ok := e.baselineOf(first)
	if !ok {
		b = fn.h
	}
	return fn.y + b, true
}

// baseliner is what draws its own text, as a text input does, and has
// the baseline of its first line, below its top.
type baseliner interface {
	firstBaseline() (float32, bool)
}

// childAligner moves its element's children once they are laid out,
// as a Form's row lines a label up with its control's first line.
type childAligner interface {
	alignChildren()
}

// sizing returns the size along its parent's direction that c shows as
// its Size transition moves it, which is the room it takes there, so that
// what is beside a panel sliding open moves with it. One that grows takes
// the room the layout gives it.
func (e *engine) sizing(c nodeID, cs *cstyle, row bool) (float32, bool) {
	if e.n(c).flags&flagMoving == 0 || cs.growIn(row) != 0 {
		return 0, false
	}
	m := e.ext[c].motion
	if m.tracks[propSize] == nil || m.match != nil {
		return 0, false
	}
	if tr := transitionOf(cs); tr == nil || tr.ScaleContent {
		return 0, false
	}
	if row {
		return m.w, true
	}
	return m.h, true
}

// collapsed returns the part of its room along its parent's direction
// that c takes, from 0 to 1, as it collapses (s.Collapse).
func (e *engine) collapsed(c nodeID) float32 {
	if e.n(c).flags&flagMoving != 0 {
		return e.ext[c].motion.collapse
	}
	if e.style(c).Collapse {
		return 0
	}
	return 1
}

// collapseBox notes the part of id that shows as it collapses: main
// along its parent's direction.
func (e *engine) collapseBox(id nodeID, row bool, main float32) {
	n := e.n(id)
	if n.flags&flagMoving == 0 {
		return
	}
	m := e.ext[id].motion
	m.cw, m.ch = n.w, main
	if row {
		m.cw, m.ch = main, n.h
	}
}

// visiblePart returns the part of id's box that shows, box where the layout
// put it, and whether it is not all of it: none of it with its back
// turned to the viewer (s.BackfaceHidden), or as it collapses
// (s.Collapse) the part that takes room, none of it at rest. Paint and
// hit testing share it.
func (e *engine) visiblePart(id nodeID, box Rect) (Rect, bool) {
	st := e.paintStyle(id)
	if p := &st.Pose; st.BackfaceHidden && (p.RotateX != 0 || p.RotateY != 0 || st.Transforms != nil) {
		// Its front faces away from the viewer: its normal, turned by
		// RotateX and RotateY, points away; or its Transforms turn it
		// away, which the Pose may turn back.
		_, cx := math.Sincos(float64(p.RotateX) * math.Pi / 180)
		_, cy := math.Sincos(float64(p.RotateY) * math.Pi / 180)
		if (cx*cy < -1e-9) != transformsFaceAway(st) {
			return Rect{box.X, box.Y, 0, 0}, true
		}
	}
	if e.n(id).flags&flagMoving != 0 {
		m := e.ext[id].motion
		if m.collapse >= 1 {
			return box, false
		}
		return Rect{box.X, box.Y, min(m.cw, box.W), min(m.ch, box.H)}, true
	}
	if st.Collapse {
		return Rect{box.X, box.Y, 0, 0}, true
	}
	return box, false
}

// place moves id to (x, y) in its flow parent, marking it to paint where
// it moved.
func (e *engine) place(id nodeID, x, y float32) {
	n := e.n(id)
	if n.x == x && n.y == y {
		return
	}
	ox, oy := n.x, n.y
	n.x, n.y = x, y
	e.moved++
	// Its parent paints again, and it where it moved to: anew, or what it
	// painted translated, when it moved by whole device pixels
	// (Painter.copyMoved).
	if n.parent != 0 {
		e.mark(n.parent, dirtyPaint)
	} else {
		e.mark(id, dirtyPaint)
	}
	// The groups between it and its flow parent stay at the origin.
	if n.laid && e.motion != nil && !e.resized {
		// A Position transition glides it from where it showed.
		e.motion.glide(e, id, ox-x, oy-y)
	}
}

// clampScroll keeps the scroll offset of id within its content.
func (e *engine) clampScroll(id nodeID) {
	x := e.ext[id]
	if x == nil {
		return
	}
	n := e.n(id)
	sx := max(min(x.scrollX, x.contentW-n.w), 0)
	sy := max(min(x.scrollY, x.contentH-n.h), 0)
	if sx != x.scrollX || sy != x.scrollY {
		x.scrollX, x.scrollY = sx, sy
		e.moved++
		// What it holds paints anew where it moved to (Painter.node sees
		// that they moved): nothing inside it needs marking.
		e.mark(id, dirtyPaint)
	}
}

// noteOverflow notes whether something inside id reaches out of its box
// (flagOverflows), for hit testing to skip what does not.
func (e *engine) noteOverflow(id nodeID) {
	n := e.n(id)
	over := false
	for c := e.firstKid(id); c != 0 && !over; c = e.nextKid(c, id) {
		cn := e.n(c)
		over = cn.x < 0 || cn.y < 0 || cn.x+cn.w > n.w || cn.y+cn.h > n.h ||
			cn.flags&(flagOverflows|flagPosed|flagMoving) != 0
	}
	if !over && n.kind == kindText && e.inline != nil && n.first != 0 {
		// Its runs, out of the flow, show their words where their poses
		// put them.
		over = e.inline.posed(id)
	}
	n = e.n(id)
	if over {
		n.flags |= flagOverflows
	} else {
		n.flags &^= flagOverflows
	}
}
