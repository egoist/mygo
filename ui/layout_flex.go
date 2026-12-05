package ui

import (
	"math"

	"github.com/egoist/mygo/internal/gridlayout"
	sa "github.com/egoist/mygo/internal/styleattr"
	"github.com/egoist/mygo/style"
)

// The flex layout is CSS flexbox with box-sizing: border-box, as MyGo
// laid boxes out before 1.0: sizes are border boxes (padding and border
// included, margins not), and inf marks a size not known yet, such as the
// height of a column that grows with its content. An element's least
// width in a row is its content's min-content width (its widest word, or
// its Width when set), and its least height in a column is the height of
// its content, unless it scrolls, clips that way or grows.

// clampW and clampH bound a width or a height by the style's minimum and
// maximum against a containing block cb wide or high (inf when it is not
// known, where percentages do not apply), no smaller than the padding and
// border, as in CSS.
func clampW(s *cstyle, w, cb float32) float32 {
	l, _, r, _ := s.edges()
	return max(clampSize(w, s.MinWidth, s.MaxWidth, cb), l+r)
}

func clampH(s *cstyle, h, cb float32) float32 {
	_, t, _, b := s.edges()
	return max(clampSize(h, s.MinHeight, s.MaxHeight, cb), t+b)
}

// basis returns the size the element starts from along its parent's
// direction before growing or shrinking: its Basis, or none (a percentage
// of 0) when it grows, as CSS's flex: 1.
func (s *cstyle) basis(row bool) style.Length {
	if s.Basis != 0 {
		return s.Basis
	}
	if s.growIn(row) > 0 {
		return style.Percent(0)
	}
	return 0
}

// shrinkFactor returns how much the element gives up of its size where
// its siblings do not fit, against theirs: its Shrink, 1 unless set, or 0
// with NoShrink.
func (s *cstyle) shrinkFactor() float32 {
	switch {
	case s.NoShrink:
		return 0
	case s.has(sa.UShrink):
		return max(s.Shrink, 0)
	}
	return 1
}

// measure returns the size id takes within maxW×maxH, which percentages
// are of too (inf for unbounded): as wide as its content, no narrower
// than its min-content width and no wider than maxW unless that is, and
// as high as its content is at that width.
func (e *engine) measure(id nodeID, maxW, maxH float32) (float32, float32) {
	w := e.fitWidth(id, maxW, maxW)
	return w, e.heightAt(id, w, maxH)
}

// measureWidth returns the width measure returns, without the height.
func (e *engine) measureWidth(id nodeID, maxW float32) float32 { return e.fitWidth(id, maxW, maxW) }

// textReady forgets the shaping of text id when its text changed.
func (e *engine) textReady(id nodeID) {
	if n := e.n(id); n.dirty&dirtyText != 0 {
		e.tcache[id].ok = false
		n.dirty &^= dirtyText
	}
}

// intrinsic returns id's max-content (most) or min-content width, its
// border box: its Width when set, else its content's, within its bounds.
func (e *engine) intrinsic(id nodeID, most bool) float32 {
	s := e.style(id)
	if v, ok := s.Width.Resolve(inf); ok {
		return clampW(s, v, inf)
	}
	mx, mn := e.contentWidths(id)
	if most {
		return clampW(s, mx, inf)
	}
	return clampW(s, mn, inf)
}

// contentWidths returns the max-content and min-content widths of id's
// content with its padding and border, before its Width and its bounds:
// its flex base size in a row. They are measured once while id and what
// is inside it stay as they are.
func (e *engine) contentWidths(id nodeID) (most, least float32) {
	n := e.n(id)
	if n.ipass != 0 && (!layoutDirty(n) || n.ipass == e.pass) {
		return n.imax, n.imin
	}
	e.stats.Measured++
	most, least = e.measureWidths(id)
	n = e.n(id)
	n.imax, n.imin, n.ipass = most, least, e.pass
	return most, least
}

// measureWidths measures the widths contentWidths returns.
func (e *engine) measureWidths(id nodeID) (most, least float32) {
	n := e.n(id)
	s := e.style(id)
	l, _, r, _ := s.edges()
	pad := l + r
	switch {
	case n.kind == kindText:
		e.textReady(id)
		most = float32(math.Ceil(float64(e.shape(id, inf).Width)))
		least = e.textLeast(id, most)
		return most + pad, least + pad
	case n.flags&flagVirtual != 0:
		// It scrolls: its rows take no room of their own.
		w, _ := e.ext[id].virt.contentSize()
		return w + pad, pad
	}
	if m := e.measurer(id); m != nil {
		most, _ = m.measureContent(inf, inf)
		if _, icon := m.(*iconState); icon {
			// An icon keeps its size where room is short, as text does.
			least = most
		}
		return most + pad, least + pad
	}
	sx, sy := s.scrolls()
	if s.isGrid() && gridlayout.Layout != nil {
		most, _ = e.layoutGrid(id, inf, inf, false)
		if !sx && !sy {
			least, _ = e.layoutGrid(id, 0, inf, false)
		}
		return most + pad, least + pad
	}
	row := s.Direction == style.Horizontal
	wrap := s.Wrap || s.WrapReverse
	gap, _ := s.flexGaps(row)
	count := 0
	for c := e.firstKid(id); c != 0; c = e.nextKid(c, id) {
		cs := e.style(c)
		if cs.outOfFlow() {
			continue
		}
		cm, cl := e.intrinsic(c, true), e.intrinsic(c, false)
		f := float32(1)
		if row {
			// An item that cannot grow takes no more than its flex base
			// size, and one that cannot shrink no less (CSS flexbox
			// §9.9.1), neither below its minimum.
			if b, ok := cs.basis(true).Resolve(inf); ok {
				b = clampW(cs, b, inf)
				if cs.growIn(true) == 0 {
					am := e.autoMinWidth(c)
					cm, cl = max(min(cm, b), am), max(min(cl, b), am)
				}
				if cs.shrinkFactor() == 0 {
					cm, cl = max(cm, b), max(cl, b)
				}
			}
			if f = e.collapsed(c); f == 1 {
				if shown, ok := e.sizing(c, cs, true); ok {
					// Resizing: it takes the room it shows.
					cm, cl = shown, shown
				}
			}
		}
		mx := noAuto(cs.Margin.Left) + noAuto(cs.Margin.Right)
		cm, cl = (cm+mx)*f, (cl+mx)*f
		if row {
			if count > 0 {
				most += gap * f
				if !wrap {
					least += gap * f
				}
			}
			most += cm
			if wrap {
				least = max(least, cl)
			} else {
				least += cl
			}
		} else {
			most, least = max(most, cm), max(least, cl)
		}
		count++
	}
	if sx || sy {
		least = 0
	}
	return most + pad, least + pad
}

// textLeast returns the min-content width of text id, most being its
// max-content one: its widest word; all of it where it does not wrap; none
// where it is cut on one line.
func (e *engine) textLeast(id nodeID, most float32) float32 {
	p, _ := e.textParams(id, 0)
	switch {
	case p.NoWrap:
		return most
	case p.MaxLines == 1:
		return 0
	}
	return e.textWidest(id)
}

// clipsContent reports whether the element of style s scrolls, or clips what is
// inside it, along a row's direction (row) or a column's: its content
// then sets no least size of it.
func (e *engine) clipsContent(id nodeID, s *cstyle, row bool) bool {
	sx, sy := s.scrolls()
	// ClipX cuts what is inside sideways: a row's item of it shrinks
	// below its content's width, as before 1.0.
	return sx || sy || s.Overflow == style.Clip || row && s.Overflow == style.ClipX || e.n(id).flags&flagVirtual != 0
}

// autoMinWidth returns the least width of an item of a row whose width is
// not known: its MinWidth, or its content's min-content width unless it
// scrolls or clips, no wider than its Width.
func (e *engine) autoMinWidth(c nodeID) float32 {
	s := e.style(c)
	l, _, r, _ := s.edges()
	if v, ok := s.MinWidth.Resolve(inf); ok {
		return max(v, l+r)
	}
	if e.clipsContent(c, s, true) {
		return l + r
	}
	w := e.intrinsic(c, false)
	if v, ok := s.Width.Resolve(inf); ok {
		w = min(w, v)
	}
	return max(w, l+r)
}

// fitWidth returns the width of id sized by its content within avail
// DIPs, against a containing block cb wide.
func (e *engine) fitWidth(id nodeID, avail, cb float32) float32 {
	s := e.style(id)
	if v, ok := s.Width.Resolve(cb); ok {
		return clampW(s, v, cb)
	}
	if ar := s.AspectRatio; ar > 0 {
		if h, ok := s.Height.Resolve(inf); ok {
			return clampW(s, h*ar, cb)
		}
	}
	if m := e.measurer(id); m != nil {
		// It sizes its content within the room it has.
		l, _, r, _ := s.edges()
		iw := avail
		if iw < inf {
			iw = max(iw-l-r, 0)
		}
		if mx, ok := s.MaxWidth.Resolve(cb); ok {
			iw = min(iw, max(mx-l-r, 0))
		}
		w, _ := m.measureContent(iw, inf)
		return clampW(s, w+l+r, cb)
	}
	mx := e.intrinsic(id, true)
	if avail >= inf {
		return clampW(s, mx, cb)
	}
	mn := e.intrinsic(id, false)
	return clampW(s, min(mx, max(mn, avail)), cb)
}

// heightAt returns the height of id when it is w wide, against a
// containing block cb high.
func (e *engine) heightAt(id nodeID, w, cb float32) float32 {
	s := e.style(id)
	return clampH(s, e.naturalHeight(id, s, w, cb), cb)
}

// naturalHeight returns the height of id when it is w wide, before its
// minimum and maximum: its flex base size in a column. What it measures
// it keeps at two widths while id and what is inside it stay as they are.
func (e *engine) naturalHeight(id nodeID, s *cstyle, w, cb float32) float32 {
	if v, ok := s.Height.Resolve(cb); ok {
		return v
	}
	if ar := s.AspectRatio; ar > 0 {
		return w / ar
	}
	n := e.n(id)
	_, t, _, b := s.edges()
	if n.kind == kindBox && n.first == 0 && n.flags&flagVirtual == 0 && e.measurer(id) == nil && !s.isGrid() {
		// Nothing in it: as high as its padding at any width.
		return t + b
	}
	ok := !layoutDirty(n)
	if n.hpass != 0 && (ok || n.hpass == e.pass) && n.hw == w {
		return n.hh
	}
	if n.hpass2 != 0 && (ok || n.hpass2 == e.pass) && n.hw2 == w {
		return n.hh2
	}
	e.stats.Measured++
	l, _, r, _ := s.edges()
	h := e.contentHeight(id, s, max(w-l-r, 0)) + t + b
	n = e.n(id)
	if n.hpass != 0 && (!layoutDirty(n) || n.hpass == e.pass) {
		// The last measure stays good beside this one.
		n.hw2, n.hh2, n.hpass2 = n.hw, n.hh, n.hpass
	} else {
		n.hpass2 = 0
	}
	n.hw, n.hh, n.hpass = w, h, e.pass
	return h
}

// contentHeight returns the height id's content takes in a content box cw
// wide.
func (e *engine) contentHeight(id nodeID, s *cstyle, cw float32) float32 {
	n := e.n(id)
	switch {
	case n.kind == kindText:
		e.textReady(id)
		tl := e.shape(id, max(cw, 1))
		if len(tl.Lines) == 0 {
			_, _, lh := e.text.Metrics(e.textStyleOf(id).ts)
			return lh
		}
		return tl.Height
	case n.flags&flagVirtual != 0:
		// As high as its rows, known or estimated: it does not measure
		// them.
		_, h := e.ext[id].virt.contentSize()
		return h
	}
	if m := e.measurer(id); m != nil {
		_, h := m.measureContent(cw, inf)
		return h
	}
	if s.isGrid() && gridlayout.Layout != nil {
		_, h := e.layoutGrid(id, cw, inf, false)
		return h
	}
	_, h, _ := e.flex(id, s, cw, inf, false, false, false, 0, 0)
	return h
}

// content returns the size of the children of id laid out in its content
// box of iw×ih, as the window sizes to its content (fit.go).
func (e *engine) content(id nodeID, s *cstyle, iw, ih float32, _ bool) (float32, float32) {
	if iw >= inf {
		l, _, r, _ := s.edges()
		mx, _ := e.contentWidths(id)
		return mx - l - r, 0
	}
	return iw, e.contentHeight(id, s, iw)
}

// kid is a child being laid out in a flex container: what the first walk
// over the children resolved of it, which the passes after it read.
type kid struct {
	id               nodeID
	base, hyp        float32
	minMain, maxMain float32
	main, cross      float32
	grow, shrink     float32 // what the line's flexible lengths grow and shrink it by
	ms, me, xs, xe   float32 // its margins along and across, at their starts and ends, automatic ones 0
	baseline         float32 // below its margin's top, aligned by its baseline
	f, full          float32 // the part of its room it takes collapsing, and its size then
	flags            uint16
	auto             uint8
	align            style.Alignment
}

// The flags of a kid.
const (
	kidCrossKnown uint16 = 1 << iota
	kidStretch
	kidFrozen
	kidByBase
	kidLaidOut
	kidUp
	kidDown
	// kidFixed is a kid whose room along the line its transition sets:
	// collapsing, or resizing.
	kidFixed
)

func (k *kid) has(f uint16) bool { return k.flags&f != 0 }

// The automatic margins of a kid.
const (
	autoMS uint8 = 1 << iota
	autoME
	autoCS
	autoCE
)

// flexLine is a line of the children of a flex container: those from a
// to b in the engine's stack, main long along it with their gaps, cross
// across it, at pos from the start of the first line; base is how far
// below its start the baselines of the children aligned by them are.
type flexLine struct {
	a, b        int
	main, cross float32
	pos, base   float32
}

// flex lays the children of id out in its content box cw×ch (inf when not
// known, or where it scrolls) and returns the size they take, and the
// width they mirror across right to left. With commit it gives them their
// boxes, from (l, t) in id, and lays them out in turn; sx and sy say that
// id scrolls sideways or down in a content box of the size id has.
func (e *engine) flex(id nodeID, s *cstyle, cw, ch float32, commit, sx, sy bool, l, t float32) (usedW, usedH, spanX float32) {
	row := s.Direction == style.Horizontal
	visW, visH := cw, ch
	if commit {
		n := e.n(id)
		pl, pt, pr, pb := s.edges()
		visW, visH = max(n.w-pl-pr, 0), max(n.h-pt-pb, 0)
	}
	if sx {
		cw = inf
	}
	if sy {
		ch = inf
	}
	mainSize, crossSize := ch, cw
	if row {
		mainSize, crossSize = cw, ch
	}
	gap, crossGap := s.flexGaps(row)
	align := s.Align
	if align == 0 {
		align = style.Stretch
	}
	rtl := commit && e.rtlAt(id)
	sWrap := s.Wrap || s.WrapReverse
	wrap := sWrap && mainSize < inf
	baselines := align == style.Baseline
	start, lstart := len(e.kidsBuf), len(e.linesBuf)
	defer func() { e.kidsBuf, e.linesBuf = e.kidsBuf[:start], e.linesBuf[:lstart] }()

	// The items, and the lines they break into as they come.
	cur := flexLine{a: start}
	for c := e.firstKid(id); c != 0; c = e.nextKid(c, id) {
		cs := e.style(c)
		if cs.outOfFlow() {
			continue
		}
		k := kid{id: c, f: 1}
		m := &cs.Margin
		if m.IsSet() {
			ms, me, xs, xe := m.Left, m.Right, m.Top, m.Bottom
			if !row {
				ms, me, xs, xe = m.Top, m.Bottom, m.Left, m.Right
			}
			side := func(v float32, bit uint8) float32 {
				if style.IsAutoMargin(v) {
					k.auto |= bit
					return 0
				}
				return v
			}
			k.ms, k.me, k.xs, k.xe = side(ms, autoMS), side(me, autoME), side(xs, autoCS), side(xe, autoCE)
		}
		autoCross := k.auto&(autoCS|autoCE) != 0
		k.align = cs.AlignSelf
		if k.align == 0 {
			k.align = align
		}
		stretch := k.align == style.Stretch && !autoCross && !e.isIcon(c)
		grow := cs.growIn(row)
		k.grow = max(grow, 0)
		marginCr := k.xs + k.xe
		var own float32
		var owns bool
		if row {
			own, owns = cs.Width.Resolve(cw)
			// Across the row it is as high as it says, or as the row
			// where it stretches to its one line; the others are as high
			// as their width, known once the line's flexible lengths are,
			// makes them.
			v, ok := cs.Height.Resolve(ch)
			if stretch && !ok && cs.AspectRatio == 0 {
				k.flags |= kidStretch
			}
			if ok {
				k.cross = clampH(cs, v, ch)
				k.flags |= kidCrossKnown
			} else if k.has(kidStretch) && ch < inf && !sWrap {
				k.cross = clampH(cs, ch-marginCr, ch)
				k.flags |= kidCrossKnown
			}
		} else {
			own, owns = cs.Height.Resolve(ch)
			// Across the column it is as wide as it says, as the column
			// where it stretches to it, or as its content. In a column
			// that wraps it fits its content, and stretches only to its
			// line.
			v, ok := cs.Width.Resolve(cw)
			if stretch && !ok {
				k.flags |= kidStretch
			}
			switch {
			case ok:
				k.cross = clampW(cs, v, cw)
			case k.has(kidStretch) && cw < inf && !sWrap:
				k.cross = clampW(cs, cw-marginCr, cw)
			default:
				k.cross = e.fitWidth(c, cw-marginCr, cw)
			}
			k.flags |= kidCrossKnown
		}
		// The flex base size.
		if v, ok := cs.basis(row).Resolve(mainSize); ok {
			k.base = v
		} else if owns {
			k.base = own
		} else if row {
			k.base, _ = e.contentWidths(c)
		} else {
			k.base = e.naturalHeight(c, cs, k.cross, ch)
		}
		// The automatic minimum is the content's, unless it scrolls or
		// clips that way. Measuring the content cannot see the main size
		// this container has, so a maximum that is a percentage of it does
		// not bind there: clamp the minimum by the maximum here. A minimum
		// the element asked for itself still wins over the maximum.
		k.minMain, k.maxMain = 0, inf
		if row {
			if v, ok := cs.MaxWidth.Resolve(cw); ok {
				k.maxMain = v
			}
			if v, ok := cs.MinWidth.Resolve(cw); ok {
				k.minMain = v
			} else if !e.clipsContent(c, cs, true) {
				k.minMain = min(e.intrinsic(c, false), k.maxMain)
				if owns {
					k.minMain = min(k.minMain, own)
				}
			}
		} else {
			if v, ok := cs.MaxHeight.Resolve(ch); ok {
				k.maxMain = v
			}
			if v, ok := cs.MinHeight.Resolve(ch); ok {
				k.minMain = v
			} else if !e.clipsContent(c, cs, false) && grow == 0 {
				k.minMain = min(e.heightAt(c, k.cross, inf), k.maxMain)
				if owns {
					k.minMain = min(k.minMain, own)
				}
			}
		}
		pad := cs.padAlong(row)
		// No size along it goes below the padding and border, as in CSS.
		k.base = max(k.base, pad)
		k.minMain, k.maxMain = max(k.minMain, pad), max(k.maxMain, pad)
		k.hyp = max(k.minMain, min(k.base, k.maxMain))
		// What it shrinks by is what it has of its own, less its padding
		// and border (CSS flexbox §9.7).
		k.shrink = cs.shrinkFactor() * max(k.base-pad, 0)
		if f := e.collapsed(c); f < 1 {
			// Collapsing: laid out at its size, taking part of its room.
			k.f, k.full = f, k.hyp
			k.base, k.hyp = k.hyp*f, k.hyp*f
			k.ms, k.me = k.ms*f, k.me*f
			k.flags |= kidFixed
		} else if shown, ok := e.sizing(c, cs, row); ok {
			// Resizing: laid out at its size, taking the room it shows.
			k.full, k.base, k.hyp = k.hyp, shown, shown
			k.flags |= kidFixed
		}
		baselines = baselines || cs.AlignSelf == style.Baseline
		n := len(e.kidsBuf)
		outer := k.hyp + k.ms + k.me
		if wrap && n > cur.a && cur.main+gap*k.f+outer > mainSize {
			cur.b = n
			e.linesBuf = append(e.linesBuf, cur)
			cur = flexLine{a: n}
		}
		if n > cur.a {
			cur.main += gap * k.f
		}
		cur.main += outer
		e.kidsBuf = append(e.kidsBuf, k)
	}
	if len(e.kidsBuf) > start {
		cur.b = len(e.kidsBuf)
		e.linesBuf = append(e.linesBuf, cur)
	}
	nlines := len(e.linesBuf) - lstart

	// The flexible lengths of each line.
	for li := lstart; li < lstart+nlines; li++ {
		ln := &e.linesBuf[li]
		kids := e.kidsBuf[ln.a:ln.b]
		if mainSize >= inf {
			// The line takes the size each item has of its own: there is
			// no size to resolve the flexible lengths against.
			for i := range kids {
				kids[i].main = kids[i].hyp
			}
			continue
		}
		var gaps float32
		for i := 1; i < len(kids); i++ {
			gaps += gap * kids[i].f
		}
		ln.main = resolveFlexible(kids, mainSize-gaps, ln.main-gaps < mainSize-gaps, gaps)
	}

	// Across: natural sizes first, then stretched ones fill the line.
	for li := lstart; li < lstart+nlines; li++ {
		a, b := e.linesBuf[li].a, e.linesBuf[li].b
		var lineCross float32
		for i := a; i < b; i++ {
			k := &e.kidsBuf[i]
			if !k.has(kidCrossKnown) {
				size := k.main
				if k.has(kidFixed) {
					size = k.full
				}
				cross := e.heightAt(k.id, size, ch)
				k = &e.kidsBuf[i] // measuring may have moved the stack
				k.cross = cross
			}
			lineCross = max(lineCross, k.cross+k.xs+k.xe)
		}
		// The items aligned by their baselines line them up: the line is
		// as high as the highest baseline above and the deepest descent
		// below. Across a column, their left edges are their baselines,
		// as in Chrome, even laid out right to left.
		ascent, descent := float32(-1), float32(-1)
		found := false
		for i := a; i < b && baselines; i++ {
			k := &e.kidsBuf[i]
			if k.align != style.Baseline || k.auto&(autoCS|autoCE) != 0 || s.WrapReverse {
				continue
			}
			switch {
			case row:
				c, main, cross := k.id, k.main, k.cross
				if cn := e.n(c); !commit && cn.laid && (cn.w != main || cn.h != cross) {
					// At another size than its row gives it: the row lays
					// out again to give it back.
					e.relaid(id)
				}
				e.arrange(c, main, cross)
				bl, ok := e.baselineOf(c)
				if !ok {
					bl = cross
				}
				k = &e.kidsBuf[i]
				k.flags |= kidLaidOut
				k.baseline = k.xs + bl
			case rtl:
				k.baseline = k.xe + k.cross
			default:
				k.baseline = k.xs
			}
			k.flags |= kidByBase
			if !found {
				ascent, descent, found = k.baseline, k.cross+k.xs+k.xe-k.baseline, true
			} else {
				ascent, descent = max(ascent, k.baseline), max(descent, k.cross+k.xs+k.xe-k.baseline)
			}
		}
		ln := &e.linesBuf[li]
		ln.cross = lineCross
		if found {
			ln.base = ascent
			ln.cross = max(ln.cross, ascent+descent)
		}
	}
	lines := e.linesBuf[lstart : lstart+nlines]
	if len(lines) == 1 && crossSize < inf && !sWrap {
		lines[0].cross = crossSize
	}
	// The lines across the container, as AlignContent places them.
	var linesCross float32
	for li, ln := range lines {
		if li > 0 {
			linesCross += crossGap
		}
		linesCross += ln.cross
	}
	var crossStart, crossBetween float32
	if ac := s.AlignContent; ac != 0 && crossSize < inf && len(lines) > 0 && (sWrap || len(lines) > 1) {
		free := crossSize - linesCross
		if ac == style.Stretch {
			if free > 0 {
				for li := range lines {
					lines[li].cross += free / float32(len(lines))
				}
				linesCross = crossSize
			}
		} else {
			crossStart, crossBetween = spread(ac, max(free, 0), len(lines))
			if free < 0 && (ac == style.Center || ac == style.End) {
				crossStart, _ = spread(ac, free, len(lines))
			}
		}
	}
	for _, ln := range lines {
		for i := ln.a; i < ln.b; i++ {
			k := &e.kidsBuf[i]
			if !k.has(kidStretch) {
				continue
			}
			cs := e.style(k.id)
			if row {
				k.cross = clampH(cs, ln.cross-k.xs-k.xe, ch)
			} else {
				k.cross = clampW(cs, ln.cross-k.xs-k.xe, cw)
			}
		}
	}

	// The size the lines take.
	var usedMain float32
	for _, ln := range lines {
		usedMain = max(usedMain, ln.main)
	}
	if row {
		usedW, usedH = usedMain, linesCross
	} else {
		usedW, usedH = linesCross, usedMain
	}
	if !commit {
		return usedW, usedH, 0
	}

	// Place the items, along the main axis from its start (the right of a
	// reversed row, the bottom of a reversed column), and the lines across
	// it from theirs (the bottom of a row wrapping in reverse). Right to
	// left, a row starts at the right, as does a column across it. Where
	// it scrolls, they mirror across what scrolls.
	flipMain := s.Reverse != (row && rtl)
	flipCross := s.WrapReverse != (!row && rtl)
	contentMain, contentCross := mainSize, crossSize
	visMain, visCross := visH, visW
	if row {
		visMain, visCross = visW, visH
	}
	if contentMain >= inf {
		contentMain = usedMain
		if row && sx || !row && sy {
			contentMain = max(usedMain, visMain)
		}
	}
	if contentCross >= inf {
		contentCross = linesCross
		if row && sy || !row && sx {
			contentCross = max(linesCross, visCross)
		}
	}
	spanX = contentCross
	if row {
		spanX = contentMain
	}
	autoStart, autoEnd := autoMS, autoME
	if flipMain {
		autoStart, autoEnd = autoEnd, autoStart
	}
	autoStartC, autoEndC := autoCS, autoCE
	if flipCross {
		autoStartC, autoEndC = autoEndC, autoStartC
	}
	iw, ih := visW, visH
	crossPos := crossStart
	for li := range lines {
		ln := e.linesBuf[lstart+li]
		free := max(contentMain-ln.main, 0)
		// Automatic margins take the free space first.
		autos := 0
		for i := ln.a; i < ln.b; i++ {
			a := e.kidsBuf[i].auto
			autos += int(a&autoMS) + int(a&autoME>>1)
		}
		pos, between := spread(s.Justify, free, ln.b-ln.a)
		auto := float32(0)
		if autos > 0 {
			pos, between, auto = 0, 0, free/float32(autos)
		}
		for i := ln.a; i < ln.b; i++ {
			k := e.kidsBuf[i]
			if i > ln.a {
				pos += (gap + between) * k.f
			}
			startM, endM := k.ms, k.me
			if flipMain {
				startM, endM = endM, startM
			}
			if k.auto&autoStart != 0 {
				startM = auto
			}
			if k.auto&autoEnd != 0 {
				endM = auto
			}
			// Collapsing, it keeps the size it had; resizing, it has the
			// size it goes to, which the transition reads.
			size := k.main
			switch {
			case k.f < 1:
				size = max(k.full, k.main)
			case k.has(kidFixed):
				size = k.full
			}
			mainOff := pos + startM
			if flipMain {
				mainOff = contentMain - mainOff - size
			}
			var crossOff float32
			room := ln.cross - k.cross - k.xs - k.xe
			switch autoS, autoE := k.auto&autoStartC != 0, k.auto&autoEndC != 0; {
			case autoS && autoE:
				crossOff = max(room, 0) / 2
			case autoS:
				crossOff = max(room, 0)
			case autoE:
			case k.has(kidByBase):
				crossOff = ln.base - k.baseline
			case k.align == style.Center:
				crossOff = room / 2
			case k.align == style.End:
				crossOff = room
			}
			xStart := k.xs
			if flipCross {
				xStart = k.xe
			}
			crossOff += crossPos + xStart
			if flipCross {
				crossOff = contentCross - crossOff - k.cross
			}
			var x, y, w, h float32
			if row {
				x, y, w, h = l+mainOff, t+crossOff, size, k.cross
			} else {
				x, y, w, h = l+crossOff, t+mainOff, k.cross, size
			}
			cs := e.style(k.id)
			dx, dy := cs.relative(rtl, iw, ih)
			e.place(k.id, x+dx, y+dy)
			if !k.has(kidLaidOut) || e.n(k.id).w != w || e.n(k.id).h != h {
				e.arrange(k.id, w, h)
			}
			if k.f < 1 {
				e.collapseBox(k.id, row, k.main)
			}
			pos += startM + k.main + endM
		}
		crossPos += ln.cross + crossGap + crossBetween
	}
	return usedW, usedH, spanX
}

// resolveFlexible grows or shrinks the kids of a line to fill space,
// honoring their minimum and maximum sizes (CSS flexbox §9.7), and returns
// the size the line takes along its main axis, gaps included.
func resolveFlexible(kids []kid, space float32, growing bool, gaps float32) float32 {
	main := gaps
	// The space left is counted in float64: a list a billion DIPs high
	// shrunk to a window loses its last rows in float32's steps of 64.
	free, sum := float64(space), float64(0)
	for i := range kids {
		k := &kids[i]
		k.flags &^= kidFrozen
		k.main = k.hyp
		main += k.main + k.ms + k.me
		factor := k.grow
		if !growing {
			factor = k.shrink
		}
		if factor == 0 || k.has(kidFixed) || (growing && k.base > k.hyp) || (!growing && k.base < k.hyp) {
			k.flags |= kidFrozen
			free -= float64(k.main) + float64(k.ms) + float64(k.me)
			continue
		}
		free -= float64(k.base) + float64(k.ms) + float64(k.me)
		sum += float64(factor)
	}
	for range kids {
		if sum == 0 {
			break
		}
		main = gaps
		var violation float32
		for i := range kids {
			k := &kids[i]
			if k.has(kidFrozen) {
				main += k.main + k.ms + k.me
				continue
			}
			if growing {
				k.main = float32(float64(k.base) + free*float64(k.grow)/sum)
			} else {
				k.main = float32(float64(k.base) + free*float64(k.shrink)/sum)
			}
			clamped := max(k.minMain, min(k.main, k.maxMain))
			k.flags &^= kidUp | kidDown
			if clamped > k.main {
				k.flags |= kidUp
				violation += clamped - k.main
			} else if clamped < k.main {
				k.flags |= kidDown
				violation += clamped - k.main
			}
			k.main = clamped
			main += k.main + k.ms + k.me
		}
		if violation == 0 {
			break
		}
		// Freeze the kids clamped the way the total moved.
		for i := range kids {
			k := &kids[i]
			if !k.has(kidFrozen) && (violation > 0 && k.has(kidUp) || violation < 0 && k.has(kidDown)) {
				k.flags |= kidFrozen
			}
		}
		free, sum = float64(space), 0
		for i := range kids {
			k := &kids[i]
			if k.has(kidFrozen) {
				free -= float64(k.main) + float64(k.ms) + float64(k.me)
			} else {
				free -= float64(k.base) + float64(k.ms) + float64(k.me)
				if growing {
					sum += float64(k.grow)
				} else {
					sum += float64(k.shrink)
				}
			}
		}
	}
	return main
}

// isIcon reports whether id is an icon, which keeps its size across its
// parent's direction rather than stretch.
func (e *engine) isIcon(id nodeID) bool {
	if x := e.ext[id]; x != nil {
		_, ok := x.widget.(*iconState)
		return ok
	}
	return false
}
