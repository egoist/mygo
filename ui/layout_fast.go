package ui

import (
	sa "github.com/egoist/mygo/internal/styleattr"
	"github.com/egoist/mygo/style"
)

// layMeta is a compact, single-cache-line (64-byte) precomputed layout summary
// for a style slot in styleTable. Computing it once on style creation lets hot
// layout, absolute-positioning, and flow-indexing paths avoid touching the
// ~640-byte cstyle and eliminates cache-line straddling.
type layMeta struct {
	flags                  uint32
	padL, padT, padR, padB float32
	gapX, gapY             float32
	w, h, grow             float32
	absL, absT             float32
	align, justify         style.Alignment
	extra                  uint8
	_                      [9]byte
}

// Extra metadata flags (in layMeta.extra).
const (
	lmeStickyOrZ uint8 = 1 << iota
	lmeHasInk          // Shadow, Shadows, or Blur > 0
	lmeClipBoth        // Overflow == Clip
	lmeClipX           // Overflow == ClipX
	lmeGridItem        // ColumnStart/RowStart/ColumnSpan/RowSpan/JustifySelf/AlignSelf set
	lmeSimpleAbs       // out-of-flow, Attach==0, Right==0, Bottom==0, fixed/unset Left & Top
)

// Layout metadata flags (32 bits).
const (
	lmRow uint32 = 1 << iota
	lmStacked
	lmGrid
	lmWrap
	lmReverse
	lmScrollX
	lmScrollY
	lmClips
	lmOutOfFlow
	lmRelative
	lmFixedW
	lmFixedH
	lmPctW
	lmPctH
	lmIntrinsicW
	lmIntrinsicH
	lmHasMinMaxW
	lmHasMinMaxH
	lmHasMargin
	lmHasAutoMargin
	lmHasGrow
	lmHasBasis
	lmNoShrink
	lmCustomShrink
	lmHasAspect
	lmHasCollapse
	lmHasAlignSelf
	lmBaseline
	lmHasOrder
	lmYieldGrow
	lmHasAlignContent
	lmHasPad
)

// lmComplexContainer marks any container flag that prevents flexFast's non-wrap paths.
const lmComplexContainer = lmGrid | lmStacked | lmWrap | lmReverse | lmBaseline | lmHasAlignContent

// updateMeta recomputes the precomputed layout summary for slot.
func (t *styleTable) updateMeta(slot uint32) {
	s := &t.list[slot]
	var f uint32
	var ex uint8
	if s.Direction == style.Horizontal {
		f |= lmRow
	} else if s.Direction == style.Stacked {
		f |= lmStacked
	}
	if s.Columns.Len() > 0 || s.Rows.Len() > 0 {
		f |= lmGrid
	}
	if s.Wrap || s.WrapReverse {
		f |= lmWrap
	}
	if s.Reverse {
		f |= lmReverse
	}
	sx, sy := s.scrolls()
	if sx {
		f |= lmScrollX
	}
	if sy {
		f |= lmScrollY
	}
	if s.clips() {
		f |= lmClips
		switch s.Overflow {
		case style.Clip:
			ex |= lmeClipBoth
		case style.ClipX:
			ex |= lmeClipX
		}
	}
	if s.ColumnStart != 0 || s.RowStart != 0 || s.ColumnSpan != 0 || s.RowSpan != 0 || s.JustifySelf != 0 || s.AlignSelf != 0 {
		ex |= lmeGridItem
	}
	var absL, absT float32
	if s.outOfFlow() {
		f |= lmOutOfFlow
		if s.Attach == 0 && s.Right == 0 && s.Bottom == 0 {
			lv, lok := s.Left.Resolve(inf)
			tv, tok := s.Top.Resolve(inf)
			if (s.Left == 0 || lok) && (s.Top == 0 || tok) {
				absL, absT = lv, tv
				ex |= lmeSimpleAbs
			}
		}
	} else if s.Position <= style.Relative && (s.Left != 0 || s.Right != 0 || s.Top != 0 || s.Bottom != 0) {
		f |= lmRelative
	}
	if s.Position == style.Sticky || s.ZIndex != 0 {
		ex |= lmeStickyOrZ
	}
	if s.Shadow.Color.IsSet() || s.Shadows != nil || s.Blur > 0 {
		ex |= lmeHasInk
	}
	l, top, r, b := s.edges()
	if l != 0 || top != 0 || r != 0 || b != 0 {
		f |= lmHasPad
	}
	var w, h float32
	if v, ok := s.Width.Resolve(inf); ok {
		f |= lmFixedW
		w = v
	} else if _, ok := s.Width.Percent(); ok {
		f |= lmPctW
	} else if s.Width.IsIntrinsic() {
		f |= lmIntrinsicW
	}
	if v, ok := s.Height.Resolve(inf); ok {
		f |= lmFixedH
		h = v
	} else if _, ok := s.Height.Percent(); ok {
		f |= lmPctH
	} else if s.Height.IsIntrinsic() {
		f |= lmIntrinsicH
	}
	if s.MinWidth != 0 || s.MaxWidth != 0 {
		f |= lmHasMinMaxW
	} else if f&lmFixedW != 0 && w < l+r {
		w = l + r
	}
	if s.MinHeight != 0 || s.MaxHeight != 0 {
		f |= lmHasMinMaxH
	} else if f&lmFixedH != 0 && h < top+b {
		h = top + b
	}
	if m := &s.Margin; m.IsSet() {
		f |= lmHasMargin
		if style.IsAutoMargin(m.Top) || style.IsAutoMargin(m.Right) || style.IsAutoMargin(m.Bottom) || style.IsAutoMargin(m.Left) {
			f |= lmHasAutoMargin
		}
	}
	if s.Grow > 0 {
		f |= lmHasGrow
	}
	if s.yieldGrow != 0 {
		f |= lmYieldGrow
	}
	if s.Basis != 0 {
		f |= lmHasBasis
	}
	if s.has(sa.UShrink) {
		f |= lmCustomShrink
	}
	if s.NoShrink || (f&lmCustomShrink != 0 && s.Shrink <= 0) {
		f |= lmNoShrink
	}
	if s.AspectRatio > 0 {
		f |= lmHasAspect
	}
	if s.Collapse {
		f |= lmHasCollapse
	}
	if s.AlignSelf != 0 {
		f |= lmHasAlignSelf
	}
	if s.Align == style.Baseline {
		f |= lmBaseline
	}
	if s.Order != 0 {
		f |= lmHasOrder
	}
	if s.AlignContent != 0 {
		f |= lmHasAlignContent
	}
	gx, gy := s.gaps()
	t.meta[slot] = layMeta{
		flags: f,
		padL:  l, padT: top, padR: r, padB: b,
		gapX: gx, gapY: gy,
		w: w, h: h, grow: s.Grow,
		absL: absL, absT: absT,
		align: s.Align, justify: s.Justify,
		extra: ex,
	}
}

// meta returns the precomputed layout summary for id's resolved style.
func (e *engine) meta(id nodeID) *layMeta { return &e.styles.meta[e.nodes[id].rstyle&styleSlotMask] }

// clipsX reports whether a node with meta m clips or scrolls horizontally
// (so its content sets no min-width floor in a flex row).
func clipsX(n *node, m *layMeta) bool {
	return m.flags&(lmScrollX|lmScrollY) != 0 || n.flags&flagVirtual != 0 || m.extra&(lmeClipBoth|lmeClipX) != 0
}

// clipsY reports whether a node with meta m clips or scrolls vertically
// (so its content sets no min-height floor in a flex column).
func clipsY(n *node, m *layMeta) bool {
	return m.flags&(lmScrollX|lmScrollY) != 0 || n.flags&flagVirtual != 0 || m.extra&lmeClipBoth != 0
}

// markPaintFast marks id dirtyPaint without climbing ancestors if the parent
// already knows it or a descendant needs painting. Sized to inline.
func (e *engine) markPaintFast(id nodeID) {
	if !e.access && !e.painting {
		n := &e.nodes[id]
		n.dirty |= dirtyPaint
		if p := n.parent; p != 0 && e.nodes[p].dirty&(dirtyPaint|dirtyPaint<<16) != 0 && e.nodes[p].kind != kindGroup {
			return
		}
	}
	e.mark(id, dirtyPaint)
}

// clearLeafDirty clears cached intrinsic/height measurements on a dirty leaf.
//
//go:noinline
func (e *engine) clearLeafDirty(cid nodeID, kn *node) {
	if kn.ipass != e.pass {
		kn.ipass = 0
	}
	if kn.hpass != e.pass {
		kn.hpass = 0
		kn.hConst = false
	}
	if e.altHeight != nil {
		if ah, ok := e.altHeight[cid]; ok && ah.pass != e.pass {
			delete(e.altHeight, cid)
		}
	}
}

// setTight sets cn.tight when c is eligible to act as a relayout boundary
// given that both its width and height in its parent were independent of c's content.
func (e *engine) setTight(c nodeID, cn *node, cm *layMeta, wIndep, hIndep bool) {
	if !wIndep || !hIndep || e.insets.Bottom > 0 || cn.kind != kindBox || cn.deferred ||
		cn.flags&(flagVirtual|flagHidden|flagExiting|flagMoving|flagEntering|flagCollapsing) != 0 ||
		cm.flags&(lmBaseline|lmHasCollapse|lmHasAspect) != 0 {
		cn.tight = false
		return
	}
	if x := e.ext[c]; x != nil && (x.widget != nil || x.snap != nil) {
		cn.tight = false
		return
	}
	cn.tight = true
}

// placeArrangeLeaf attempts to place and arrange a leaf box directly without
// recursing into arrange, avoiding defer/noteOverflow/mark overhead.
// Returns (handled, movedOrResized, overflowsParent).
func (e *engine) placeArrangeLeaf(cid nodeID, px, py, w, h, pw, ph float32, isTight bool) (handled, changed, over bool) {
	kn := &e.nodes[cid]
	if kn.kind != kindBox || kn.first != 0 ||
		kn.flags&(flagVirtual|flagMoving|flagEntering|flagPosed) != 0 ||
		e.ext[cid] != nil {
		return false, false, false
	}
	cm := &e.styles.meta[kn.rstyle&styleSlotMask]
	if cm.flags&(lmGrid|lmScrollX|lmScrollY) != 0 {
		return false, false, false
	}
	posChanged := !kn.laid || kn.x != px || kn.y != py
	sizeChanged := !kn.laid || kn.w != w || kn.h != h
	if !posChanged && !sizeChanged && !layoutDirty(kn) && !kn.deferred {
		kn.tight = isTight && e.insets.Bottom == 0 && cm.flags&(lmBaseline|lmHasCollapse|lmHasAspect) == 0 &&
			kn.flags&(flagHidden|flagExiting|flagCollapsing) == 0
		over = px < 0 || py < 0 || px+w > pw || py+h > ph
		return true, false, over
	}
	if e.motion != nil && (kn.laid && sizeChanged || kn.flags&flagEntering != 0 || kn.laid && posChanged && !e.resized) {
		return false, false, false
	}
	e.stats.Arranged++
	if sizeChanged || posChanged {
		e.moved++
	}
	kn.x, kn.y, kn.w, kn.h, kn.laid, kn.deferred = px, py, w, h, true, false
	if layoutDirty(kn) {
		e.clearLeafDirty(cid, kn)
	}
	kn.dirty &^= dirtyLayout | dirtyLayout<<16
	kn.dirtyKid = 0
	kn.flags &^= flagOverflows
	kn.tight = isTight && e.insets.Bottom == 0 && cm.flags&(lmBaseline|lmHasCollapse|lmHasAspect) == 0 &&
		kn.flags&(flagHidden|flagExiting|flagCollapsing) == 0
	if sizeChanged || posChanged {
		if e.access || e.painting {
			e.mark(cid, dirtyPaint)
		} else {
			kn.dirty |= dirtyPaint
		}
		changed = true
	}
	over = px < 0 || py < 0 || px+w > pw || py+h > ph
	return true, changed, over
}

// contentHeightFast computes the content height of a non-wrapping, non-grid,
// non-stacked flex container in a single pass without touching kidsBuf/linesBuf
// when possible, and reports whether that height is independent of width cw.
func (e *engine) contentHeightFast(id nodeID, m *layMeta, cw float32) (h float32, constH bool, ok bool) {
	if m.flags&(lmWrap|lmGrid|lmStacked|lmBaseline) != 0 || e.motion != nil {
		return 0, false, false
	}
	sx := m.flags&lmScrollX != 0
	if sx {
		cw = inf
	}
	if m.flags&lmRow == 0 {
		gap := m.gapY
		align := m.align
		if align == 0 {
			align = style.Stretch
		}
		constH = true
		var usedH float32
		count := 0
		for c := e.firstKid(id); c != 0; c = e.nextKid(c, id) {
			cn := &e.nodes[c]
			cm := &e.styles.meta[cn.rstyle&styleSlotMask]
			if cm.flags&lmOutOfFlow != 0 {
				continue
			}
			if cm.flags&lmHasCollapse != 0 {
				return 0, false, false
			}
			var mt, mb, ml, mr float32
			autoX := false
			if cm.flags&lmHasMargin != 0 {
				mg := &e.styles.list[cn.rstyle&styleSlotMask].Margin
				if cm.flags&lmHasAutoMargin != 0 {
					autoX = style.IsAutoMargin(mg.Left) || style.IsAutoMargin(mg.Right)
					mt, mb, ml, mr = noAuto(mg.Top), noAuto(mg.Bottom), noAuto(mg.Left), noAuto(mg.Right)
				} else {
					mt, mb, ml, mr = mg.Top, mg.Bottom, mg.Left, mg.Right
				}
			}
			var chVal float32
			if cm.flags&(lmFixedH|lmHasMinMaxH|lmHasBasis|lmHasAspect|lmHasGrow|lmYieldGrow) == lmFixedH {
				chVal = cm.h
			} else {
				cs := &e.styles.list[cn.rstyle&styleSlotMask]
				al := align
				if cm.flags&lmHasAlignSelf != 0 {
					al = cs.AlignSelf
				}
				var cross float32
				if cm.flags&lmFixedW != 0 && cm.flags&lmHasMinMaxW == 0 {
					cross = cm.w
				} else if v, rok := cs.Width.Resolve(cw); rok {
					cross = e.clampWFor(c, cs, v, cw)
				} else if al == style.Stretch && !autoX && cw < inf && cm.flags&lmIntrinsicW == 0 && !e.isIcon(c) {
					cross = e.clampWFor(c, cs, cw-ml-mr, cw)
				} else {
					cross = e.fitWidthIn(c, cw-ml-mr, cw, inf)
				}
				var base float32
				hasBasis := false
				bLen := cs.basis(false)
				if v, rok := bLen.Resolve(inf); rok {
					base, hasBasis = v, true
				} else if bLen.IsIntrinsic() {
					var cConst bool
					base, cConst = e.naturalHeightConst(c, cs, cm, cross, inf)
					if !cConst {
						constH = false
					}
					hasBasis = true
				} else if cm.flags&lmFixedH != 0 {
					base = cm.h
					if cm.flags&lmHasMinMaxH != 0 {
						base, _ = cs.Height.Resolve(inf)
					}
				} else {
					var cConst bool
					base, cConst = e.naturalHeightConst(c, cs, cm, cross, inf)
					if !cConst {
						constH = false
					}
				}
				pad := cm.padT + cm.padB
				minMain, maxMain := float32(0), inf
				if cm.flags&lmHasMinMaxH != 0 {
					if v, rok := e.resolveHeightBound(c, cs, cs.MaxHeight, cross, inf); rok {
						maxMain = v
					}
					if v, rok := e.resolveHeightBound(c, cs, cs.MinHeight, cross, inf); rok {
						minMain = v
					} else if !e.clipsContent(c, cs, false) && cs.growIn(false) == 0 {
						var mh float32
						if !hasBasis {
							mh = e.clampHFor(c, cs, base, cross, inf)
						} else {
							mh = e.heightAt(c, cross, inf)
							if !e.nodes[c].hConst && cm.flags&lmFixedH == 0 {
								constH = false
							}
						}
						minMain = min(mh, maxMain)
						if own, owns := cs.Height.Resolve(inf); owns {
							minMain = min(minMain, own)
						}
					}
				} else if !e.clipsContent(c, cs, false) && cs.growIn(false) == 0 {
					mh := base
					if hasBasis {
						mh, _ = e.naturalHeightConst(c, cs, cm, cross, inf)
						if !e.nodes[c].hConst && cm.flags&lmFixedH == 0 {
							constH = false
						}
					}
					mh = max(mh, pad)
					minMain = min(mh, maxMain)
					if own, owns := cs.Height.Resolve(inf); owns {
						minMain = min(minMain, own)
					}
				}
				base = max(base, pad)
				minMain, maxMain = max(minMain, pad), max(maxMain, pad)
				chVal = max(minMain, min(base, maxMain))
			}
			if count > 0 {
				usedH += gap
			}
			usedH += chVal + mt + mb
			count++
		}
		return usedH, constH, true
	}

	// Non-wrapping Row with ch == inf: if every in-flow child has a width-
	// independent height, the row's height is max(childH + mt + mb) in ONE pass!
	var maxH float32
	for c := e.firstKid(id); c != 0; c = e.nextKid(c, id) {
		cn := &e.nodes[c]
		cm := &e.styles.meta[cn.rstyle&styleSlotMask]
		if cm.flags&lmOutOfFlow != 0 {
			continue
		}
		if cm.flags&(lmHasAspect|lmHasCollapse) != 0 {
			return 0, false, false
		}
		if cm.flags&lmHasAlignSelf != 0 && e.styles.list[cn.rstyle&styleSlotMask].AlignSelf == style.Baseline {
			return 0, false, false
		}
		var mt, mb float32
		if cm.flags&lmHasMargin != 0 {
			mg := &e.styles.list[cn.rstyle&styleSlotMask].Margin
			if cm.flags&lmHasAutoMargin != 0 {
				mt, mb = noAuto(mg.Top), noAuto(mg.Bottom)
			} else {
				mt, mb = mg.Top, mg.Bottom
			}
		}
		var chVal float32
		if cm.flags&lmFixedH != 0 {
			if cm.flags&lmHasMinMaxH == 0 {
				chVal = cm.h
			} else {
				cs := &e.styles.list[cn.rstyle&styleSlotMask]
				if cs.MinHeight.IsIntrinsic() || cs.MaxHeight.IsIntrinsic() {
					return 0, false, false
				}
				chVal = clampH(cs, cm.h, inf)
			}
		} else if cn.hpass != 0 && cn.hConst && cm.flags&lmHasMinMaxH == 0 {
			chVal = cn.hh
		} else {
			if cm.flags&lmHasMinMaxH != 0 {
				return 0, false, false
			}
			cs := &e.styles.list[cn.rstyle&styleSlotMask]
			hv, cConst := e.naturalHeightConst(c, cs, cm, inf, inf)
			if !cConst {
				return 0, false, false
			}
			chVal = max(hv, cm.padT+cm.padB)
		}
		if chVal+mt+mb > maxH {
			maxH = chVal + mt + mb
		}
	}
	return maxH, true, true
}

// naturalHeightConst is naturalHeight returning whether the computed height is
// independent of width w.
func (e *engine) naturalHeightConst(id nodeID, s *cstyle, m *layMeta, w, cb float32) (float32, bool) {
	if m.flags&lmFixedH != 0 {
		return m.h, true
	}
	if m.flags&lmPctH != 0 {
		if v, ok := s.Height.Resolve(cb); ok {
			return v, true
		}
	}
	if m.flags&lmHasAspect != 0 {
		return w / s.AspectRatio, false
	}
	n := &e.nodes[id]
	if n.kind == kindBox && n.first == 0 && n.flags&flagVirtual == 0 && m.flags&lmGrid == 0 && (e.ext[id] == nil || e.measurer(id) == nil) {
		return m.padT + m.padB, true
	}
	if n.hpass != 0 && (n.hw == w || n.hConst) {
		return n.hh, n.hConst
	}
	if e.altHeight != nil {
		if ah, has := e.altHeight[id]; has && ah.pass != 0 && ah.w == w {
			return ah.h, false
		}
	}
	e.stats.Measured++
	ch, cConst := e.contentHeightWithConst(id, s, m, max(w-m.padL-m.padR, 0))
	h := ch + m.padT + m.padB
	n = &e.nodes[id]
	if !cConst && n.hpass != 0 {
		if e.altHeight == nil {
			e.altHeight = map[nodeID]altHeight{}
		}
		e.altHeight[id] = altHeight{w: n.hw, h: n.hh, pass: n.hpass}
	} else if e.altHeight != nil {
		delete(e.altHeight, id)
	}
	n.hw, n.hh, n.hpass, n.hConst = w, h, e.pass, cConst
	return h, cConst
}

// contentHeightWithConst computes id's content height at content width cw and
// reports whether that height is independent of cw.
func (e *engine) contentHeightWithConst(id nodeID, s *cstyle, m *layMeta, cw float32) (float32, bool) {
	n := &e.nodes[id]
	switch {
	case n.kind == kindText:
		e.textReady(id)
		h := e.textHeight(id, max(cw, 1))
		ts := e.textStyleOf(id)
		return h, ts.noWrap || ts.single || ts.maxLines == 1
	case n.flags&flagVirtual != 0:
		_, h := e.ext[id].virt.contentSize()
		return h, false
	}
	if meas := e.measurer(id); meas != nil {
		_, h := meas.measureContent(cw, inf)
		_, icon := meas.(*iconState)
		return h, icon
	}
	if m.flags&lmGrid != 0 {
		return e.contentHeight(id, s, cw), false
	}
	if m.flags&lmStacked != 0 {
		_, h, _, _ := e.layoutStack(id, s, cw, inf, false, m.flags&lmScrollX != 0, false, 0, 0)
		return h, false
	}
	if h, constH, ok := e.contentHeightFast(id, m, cw); ok {
		return h, constH
	}
	_, h, _, _ := e.flex(id, s, cw, inf, false, m.flags&lmScrollX != 0, false, 0, 0)
	return h, false
}

// canStreamFirst reports whether id's first child looks like a fixed-height
// non-growing item (so bounded streamColumn avoids writing e.fkBuf for large
// fixed-height lists while skipping pre-scans on growing/auto-height columns).
func (e *engine) canStreamFirst(id nodeID) bool {
	c := e.nodes[id].first
	if c == 0 {
		return false
	}
	cn := &e.nodes[c]
	if cn.kind == kindGroup {
		return false
	}
	f := e.styles.meta[cn.rstyle&styleSlotMask].flags
	return f&(lmFixedH|lmHasGrow|lmHasAutoMargin|lmHasOrder|lmHasCollapse|lmHasBasis|lmHasAspect|lmHasMinMaxH|lmHasMargin|lmClips|lmScrollX|lmScrollY) == lmFixedH
}

// flexFast handles common commit==true flex containers using precomputed
// layMeta, engine.fkBuf scratch slices, single-pass streaming for Columns
// and wrapping chip Rows, inline leaf box placement, inline overflow tracking,
// and out-of-flow collection. Returns handled==false to fall back to general flex.
func (e *engine) flexFast(id nodeID, m *layMeta, iw, ih float32, rtl, sx, sy bool, l, t float32) (usedW, usedH, spanX float32, oofStart int, over, handled bool) {
	if e.motion != nil || rtl || sx {
		return 0, 0, 0, len(e.oofBuf), false, false
	}
	row := m.flags&lmRow != 0
	align := m.align
	if align == 0 {
		align = style.Stretch
	}
	justify := m.justify
	nw, nh := e.nodes[id].w, e.nodes[id].h
	oofStart = len(e.oofBuf)

	// Fast wrapping Row path (e.g. chip/tag clouds, responsive wrapping bars).
	if m.flags&lmWrap != 0 {
		if row && m.flags&(lmGrid|lmStacked|lmReverse|lmBaseline|lmHasAlignContent) == 0 &&
			(justify == 0 || justify == style.Start) && !sy && iw < inf && !e.styles.list[e.nodes[id].rstyle&styleSlotMask].WrapReverse {
			if uw, uh, ov, ok := e.fastWrapRow(id, m, align, iw, ih, l, t, nw, nh, oofStart); ok {
				return uw, uh, iw, oofStart, ov, true
			}
			e.oofBuf = e.oofBuf[:oofStart]
		}
		return 0, 0, 0, oofStart, false, false
	}

	if m.flags&lmComplexContainer != 0 {
		return 0, 0, 0, oofStart, false, false
	}
	cw, ch := iw, ih
	if sy {
		ch = inf
	}

	// Fast Row path for simple non-wrapping LTR rows.
	if row {
		if cw < inf && ch < inf {
			if uw, uh, ov, ok := e.fastRow(id, m, align, justify, cw, ch, l, t, nw, nh, oofStart); ok {
				return uw, uh, cw, oofStart, ov, true
			}
			e.oofBuf = e.oofBuf[:oofStart]
		}
		return 0, 0, 0, oofStart, false, false
	}

	// Unbounded Column (e.g. ScrollView) or fixed-height streaming Column.
	if (justify == 0 || justify == style.Start) && (ch >= inf || e.canStreamFirst(id)) {
		if uw, uh, ov, ok := e.streamColumn(id, m, align, cw, ch, l, t, nw, nh, oofStart); ok {
			return uw, uh, cw, oofStart, ov, true
		}
		e.oofBuf = e.oofBuf[:oofStart]
	}

	// Bounded Column: fastCol handles Grow, Shrink, fixed-H, and any child count
	// in one pass without pre-scanning; fall back to streamColumn only if needed.
	if cw < inf && ch < inf {
		if uw, uh, ov, ok := e.fastCol(id, m, align, justify, cw, ch, l, t, nw, nh, oofStart); ok {
			return uw, uh, cw, oofStart, ov, true
		}
		e.oofBuf = e.oofBuf[:oofStart]
	}

	return 0, 0, 0, oofStart, false, false
}

// fastWrapRow lays out a wrapping LTR Row whose children are simple fixed-size
// non-growing boxes in a single streaming pass with inline leaf placement.
func (e *engine) fastWrapRow(id nodeID, m *layMeta, align style.Alignment, cw, ch, l, t, nw, nh float32, oofStart int) (usedW, usedH float32, over, ok bool) {
	nodes := e.nodes
	metas := e.styles.meta
	ext := e.ext
	// Quick eligibility check: verify direct children are simple fixed-size
	// non-growing items without margins, groups, order, aspect ratio, etc.
	const rejectWrap = lmHasGrow | lmHasMargin | lmHasMinMaxW | lmHasMinMaxH | lmHasBasis |
		lmHasAspect | lmHasCollapse | lmHasAlignSelf | lmHasOrder | lmRelative | lmIntrinsicW | lmIntrinsicH
	for c := nodes[id].first; c != 0; c = nodes[c].next {
		cn := &nodes[c]
		if cn.kind == kindGroup {
			return 0, 0, false, false
		}
		if cn.flags&(flagHidden|flagExiting) != 0 {
			continue
		}
		cm := &metas[cn.rstyle&styleSlotMask]
		if cm.flags&lmOutOfFlow != 0 {
			continue
		}
		if cm.flags&(lmFixedW|lmFixedH) != (lmFixedW|lmFixedH) || cm.flags&rejectWrap != 0 || cm.w > cw {
			return 0, 0, false, false
		}
	}
	gapX, gapY := m.gapX, m.gapY
	parentPaintDirty := false
	clipped := e.layClipped
	noAccessPaint := !e.access && !e.painting
	noBottomInset := e.insets.Bottom == 0

	// When align is Start or Stretch (fixed-height items are never stretched),
	// cy is always 0: place every child in ONE single pass with zero flushLine!
	if align == style.Start || align == style.Stretch {
		var lineW, lineH, crossPos float32
		lineCount := 0
		xPos := l
		for c := nodes[id].first; c != 0; c = nodes[c].next {
			cn := &nodes[c]
			if cn.flags&(flagHidden|flagExiting) != 0 {
				continue
			}
			cm := &metas[cn.rstyle&styleSlotMask]
			if cm.flags&lmOutOfFlow != 0 {
				e.oofBuf = append(e.oofBuf, c)
				continue
			}
			w, h := cm.w, cm.h
			if lineCount > 0 && lineW+gapX+w > cw {
				if lineW > usedW {
					usedW = lineW
				}
				if usedH > 0 {
					usedH += gapY
				}
				usedH += lineH
				crossPos = usedH + gapY
				lineW, lineH, lineCount = 0, 0, 0
				xPos = l
			}
			if lineCount == 0 {
				lineW = w
				lineH = h
			} else {
				xPos += gapX
				lineW += gapX + w
				if h > lineH {
					lineH = h
				}
			}
			lineCount++
			py := t + crossPos
			if cn.kind == kindBox && cn.first == 0 && cn.flags&(flagVirtual|flagMoving|flagEntering|flagPosed) == 0 &&
				ext[c] == nil && cm.flags&(lmGrid|lmScrollX|lmScrollY) == 0 {
				posChanged := !cn.laid || cn.x != xPos || cn.y != py
				sizeChanged := !cn.laid || cn.w != w || cn.h != h
				if posChanged || sizeChanged {
					e.stats.Arranged++
					e.moved++
					if layoutDirty(cn) {
						e.clearLeafDirty(c, cn)
					}
					cn.x, cn.y, cn.w, cn.h, cn.laid, cn.deferred = xPos, py, w, h, true, false
					cn.dirty &^= dirtyLayout | dirtyLayout<<16
					cn.dirtyKid = 0
					cn.flags &^= flagOverflows
					cn.tight = noBottomInset && cm.flags&(lmBaseline|lmHasCollapse|lmHasAspect) == 0
					if noAccessPaint {
						cn.dirty |= dirtyPaint
					} else {
						e.mark(c, dirtyPaint)
					}
					parentPaintDirty = true
				} else if layoutDirty(cn) || cn.deferred {
					e.stats.Arranged++
					e.clearLeafDirty(c, cn)
					cn.deferred = false
					cn.dirty &^= dirtyLayout | dirtyLayout<<16
					cn.dirtyKid = 0
					cn.flags &^= flagOverflows
					cn.tight = noBottomInset && cm.flags&(lmBaseline|lmHasCollapse|lmHasAspect) == 0
				} else {
					cn.tight = noBottomInset && cm.flags&(lmBaseline|lmHasCollapse|lmHasAspect) == 0
				}
				if xPos < 0 || py < 0 || xPos+w > nw || py+h > nh {
					over = true
				}
			} else {
				e.place(c, xPos, py)
				if clipped {
					e.layClip.X -= xPos
					e.layClip.Y -= py
					e.arrange(c, w, h)
					e.layClip.X += xPos
					e.layClip.Y += py
				} else {
					e.arrange(c, w, h)
				}
				kn := &e.nodes[c]
				e.setTight(c, kn, &e.styles.meta[kn.rstyle&styleSlotMask], true, true)
				if xPos < 0 || py < 0 || xPos+w > nw || py+h > nh || kn.flags&(flagOverflows|flagPosed|flagMoving) != 0 {
					over = true
				}
			}
			xPos += w
		}
		if lineCount > 0 {
			if lineW > usedW {
				usedW = lineW
			}
			if usedH > 0 {
				usedH += gapY
			}
			usedH += lineH
		}
		if parentPaintDirty {
			e.markPaintFast(id)
		}
		if e.hasFlow {
			e.updateFlowIndex(id, true, false)
		}
		return usedW, usedH, over, true
	}

	var lineW, lineH, crossPos float32
	lineFirst := nodeID(0)
	lineCount := 0
	flushLine := func(end nodeID) {
		if lineCount == 0 {
			return
		}
		if lineW > usedW {
			usedW = lineW
		}
		xPos := l
		first := true
		for c := lineFirst; c != end; c = nodes[c].next {
			cn := &nodes[c]
			if cn.flags&(flagHidden|flagExiting) != 0 {
				continue
			}
			cm := &metas[cn.rstyle&styleSlotMask]
			if cm.flags&lmOutOfFlow != 0 {
				continue
			}
			if !first {
				xPos += gapX
			}
			first = false
			w, h := cm.w, cm.h
			var cy float32
			switch align {
			case style.Center:
				cy = (lineH - h) / 2
			case style.End:
				cy = lineH - h
			}
			py := t + crossPos + cy
			if handled, chg, ov := e.placeArrangeLeaf(c, xPos, py, w, h, nw, nh, true); handled {
				if chg {
					parentPaintDirty = true
				}
				if ov {
					over = true
				}
			} else {
				e.place(c, xPos, py)
				if clipped {
					e.layClip.X -= xPos
					e.layClip.Y -= py
					e.arrange(c, w, h)
					e.layClip.X += xPos
					e.layClip.Y += py
				} else {
					e.arrange(c, w, h)
				}
				kn := &e.nodes[c]
				e.setTight(c, kn, &e.styles.meta[kn.rstyle&styleSlotMask], true, true)
				if xPos < 0 || py < 0 || xPos+w > nw || py+h > nh || kn.flags&(flagOverflows|flagPosed|flagMoving) != 0 {
					over = true
				}
			}
			xPos += w
		}
		if crossPos > 0 || usedH > 0 {
			usedH += gapY
		}
		usedH += lineH
		crossPos = usedH + gapY
		lineW, lineH, lineCount = 0, 0, 0
	}
	for c := nodes[id].first; c != 0; c = nodes[c].next {
		cn := &nodes[c]
		if cn.flags&(flagHidden|flagExiting) != 0 {
			continue
		}
		cm := &metas[cn.rstyle&styleSlotMask]
		if cm.flags&lmOutOfFlow != 0 {
			e.oofBuf = append(e.oofBuf, c)
			continue
		}
		w, h := cm.w, cm.h
		if lineCount > 0 && lineW+gapX+w > cw {
			flushLine(c)
		}
		if lineCount == 0 {
			lineFirst = c
			lineW = w
			lineH = h
		} else {
			lineW += gapX + w
			if h > lineH {
				lineH = h
			}
		}
		lineCount++
	}
	flushLine(0)
	if parentPaintDirty {
		e.markPaintFast(id)
	}
	if e.hasFlow {
		e.updateFlowIndex(id, true, false)
	}
	return usedW, usedH, over, true
}

// streamColumn lays out a vertical non-wrapping LTR column with Justify Start
// in ONE streaming pass without buffering kids when no child grows, has auto
// margins, sets Order, or can shrink when overflowing.
func (e *engine) streamColumn(id nodeID, m *layMeta, align style.Alignment, cw, ch, l, t, nw, nh float32, oofStart int) (usedW, usedH float32, over, ok bool) {
	gap := m.gapY
	pos := float32(0)
	inFlow := 0
	parentPaintDirty := false
	nodes := e.nodes
	styles := e.styles.list
	metas := e.styles.meta
	clipped := e.layClipped
	if ch < inf {
		hasComplex := false
		cnt := 0
		for c := nodes[id].first; c != 0; c = nodes[c].next {
			cn := &nodes[c]
			if cn.kind == kindGroup {
				return 0, 0, false, false
			}
			if cn.flags&(flagHidden|flagExiting) != 0 {
				continue
			}
			cm := &metas[cn.rstyle&styleSlotMask]
			if cm.flags&lmOutOfFlow != 0 {
				e.oofBuf = append(e.oofBuf, c)
				continue
			}
			if cm.flags&(lmHasGrow|lmHasAutoMargin|lmHasOrder|lmHasCollapse|lmHasBasis|lmHasAspect|lmHasMinMaxH|lmHasMargin|lmClips|lmScrollX|lmScrollY) != 0 ||
				cm.flags&lmFixedH == 0 {
				hasComplex = true
				break
			}
			cnt++
		}
		if hasComplex {
			return 0, 0, false, false
		}
		if cnt == 0 {
			return 0, 0, false, true
		}
		// Build flowIndex inline if eligible, eliminating two extra 2000-node walks!
		zOk := !e.zUsed || !e.zOrdered(id)
		var fi *flowIndex
		var spans []flowSpan
		var maxPad, crossMin, crossMax float32
		trackFlow := cnt >= flowIndexMin && zOk
		if trackFlow {
			if x := e.ext[id]; x != nil && x.flow != nil {
				fi = x.flow
				fi.valid = false
				spans = fi.spans[:0]
			} else {
				spans = make([]flowSpan, 0, cnt)
			}
		}
		stretchDefault := align == style.Stretch && cw < inf
		for c := nodes[id].first; c != 0; c = nodes[c].next {
			cn := &nodes[c]
			if cn.flags&(flagHidden|flagExiting) != 0 {
				continue
			}
			cm := &metas[cn.rstyle&styleSlotMask]
			if cm.flags&lmOutOfFlow != 0 {
				trackFlow = false
				continue
			}
			if inFlow > 0 {
				pos += gap
			}
			al := align
			if cm.flags&lmHasAlignSelf != 0 {
				al = styles[cn.rstyle&styleSlotMask].AlignSelf
			}
			var w float32
			wIndep := false
			if cm.flags&lmFixedW != 0 && cm.flags&lmHasMinMaxW == 0 {
				w, wIndep = cm.w, true
			} else if cm.flags&(lmFixedW|lmPctW|lmIntrinsicW|lmHasMinMaxW) == 0 && (stretchDefault && cm.flags&lmHasAlignSelf == 0 || al == style.Stretch && cw < inf) && (e.ext[c] == nil || !e.isIcon(c)) {
				w = max(cw, cm.padL+cm.padR)
				wIndep = true
			} else {
				cs := &styles[cn.rstyle&styleSlotMask]
				noIntMinMax := !cs.MinWidth.IsIntrinsic() && !cs.MaxWidth.IsIntrinsic()
				if v, rok := cs.Width.Resolve(cw); rok {
					w, wIndep = e.clampWFor(c, cs, v, cw), noIntMinMax
				} else if al == style.Stretch && cw < inf && cm.flags&lmIntrinsicW == 0 && !e.isIcon(c) {
					w, wIndep = e.clampWFor(c, cs, cw, cw), noIntMinMax
				} else {
					w = e.fitWidthIn(c, cw, cw, ch)
				}
			}
			h := cm.h
			var crossOff float32
			switch al {
			case style.Center:
				crossOff = (cw - w) / 2
			case style.End:
				crossOff = cw - w
			}
			px, py := l+crossOff, t+pos
			if cm.flags&lmRelative != 0 {
				dx, dy := styles[cn.rstyle&styleSlotMask].relative(false, cw, ch)
				px, py = px+dx, py+dy
			}
			if w > usedW {
				usedW = w
			}
			if handled, chg, ov := e.placeArrangeLeaf(c, px, py, w, h, nw, nh, wIndep); handled {
				if chg {
					parentPaintDirty = true
				}
				if ov {
					over = true
				}
			} else {
				e.place(c, px, py)
				if clipped {
					const deferMargin = 128
					off := px+w <= e.layClip.X-deferMargin || px >= e.layClip.X+e.layClip.W+deferMargin ||
						py+h <= e.layClip.Y-deferMargin || py >= e.layClip.Y+e.layClip.H+deferMargin
					if off && e.canDefer(c) {
						kn := &e.nodes[c]
						if !kn.laid || kn.w != w || kn.h != h || layoutDirty(kn) {
							resized := kn.laid && (kn.w != w || kn.h != h)
							kn.w, kn.h, kn.laid, kn.deferred = w, h, true, true
							kn.tight = false
							if resized {
								e.moved++
								kn.painted = false
								e.markPaintFast(c)
							}
						}
					} else {
						e.layClip.X -= px
						e.layClip.Y -= py
						e.arrange(c, w, h)
						e.layClip.X += px
						e.layClip.Y += py
						kn := &e.nodes[c]
						e.setTight(c, kn, &e.styles.meta[kn.rstyle&styleSlotMask], wIndep, true)
					}
				} else {
					e.arrange(c, w, h)
					kn := &e.nodes[c]
					e.setTight(c, kn, &e.styles.meta[kn.rstyle&styleSlotMask], wIndep, true)
				}
				kn := &e.nodes[c]
				if px < 0 || py < 0 || px+w > nw || py+h > nh || kn.flags&(flagOverflows|flagPosed|flagMoving) != 0 {
					over = true
				}
			}
			if trackFlow {
				kn := &e.nodes[c]
				if kn.flags&(flagExiting|flagPosed|flagMoving|flagEntering|flagCollapsing|flagOverflows) != 0 || kn.lifted || cm.extra&lmeStickyOrZ != 0 {
					trackFlow = false
				} else if tx := e.ext[c]; tx != nil && (tx.draw != nil || tx.drawOver != nil || tx.fx != nil || tx.rules != nil && tx.rules.debug) {
					trackFlow = false
				} else {
					s0, e0 := py, py+h
					if len(spans) > 0 {
						prev := spans[len(spans)-1]
						if s0 < prev.start || e0 < prev.end {
							trackFlow = false
						} else {
							if px < crossMin {
								crossMin = px
							}
							if px+w > crossMax {
								crossMax = px + w
							}
						}
					} else {
						crossMin, crossMax = px, px+w
					}
					if trackFlow {
						if cm.extra&lmeHasInk != 0 {
							cs := &e.styles.list[kn.rstyle&styleSlotMask]
							if im := e.reach(c, false) + 3*max(cs.Blur, 0) + 16; im > maxPad {
								maxPad = im
							}
						}
						spans = append(spans, flowSpan{id: c, start: s0, end: e0})
					}
				}
			}
			pos += h
			inFlow++
		}
		if parentPaintDirty {
			e.markPaintFast(id)
		}
		if trackFlow && len(spans) >= flowIndexMin {
			if fi == nil {
				fi = &flowIndex{}
				e.x(id).flow = fi
			}
			fi.spans = spans
			fi.row = false
			fi.pad = max(maxPad, 32)
			fi.crossMin, fi.crossMax = crossMin, crossMax
			if e.nodes[id].painted {
				fi.visA, fi.visB = 0, len(spans)
			} else {
				fi.visA, fi.visB = 0, 0
			}
			fi.valid = true
			e.hasFlow = true
		} else if e.hasFlow {
			e.invalidateNodeFlow(id)
		}
		return usedW, pos, over, true
	}

	// ch == inf (e.g. ScrollView!): mainSize is unbounded so NO item ever grows
	// or shrinks! Stream every child in ONE pass, building flowIndex inline!
	visH := max(nh-m.padT-m.padB, 0)
	zOk := !e.zUsed || !e.zOrdered(id)
	var fi *flowIndex
	var spans []flowSpan
	var maxPad, crossMin, crossMax float32
	trackFlow := zOk
	if trackFlow {
		if x := e.ext[id]; x != nil && x.flow != nil {
			fi = x.flow
			fi.valid = false
			spans = fi.spans[:0]
		}
	}
	hasGroups := false
	for raw := nodes[id].first; raw != 0; raw = nodes[raw].next {
		if nodes[raw].kind == kindGroup {
			hasGroups = true
			break
		}
	}
	if hasGroups {
		trackFlow = false
	}
	var c nodeID
	if hasGroups {
		c = e.firstKidCommit(id)
	} else {
		c = nodes[id].first
	}
	for c != 0 {
		var nextC nodeID
		if hasGroups {
			nextC = e.nextKidCommit(c, id)
		} else {
			nextC = nodes[c].next
		}
		cn := &e.nodes[c]
		if !hasGroups && cn.flags&(flagHidden|flagExiting) != 0 {
			c = nextC
			continue
		}
		cm := &e.styles.meta[cn.rstyle&styleSlotMask]
		if cm.flags&lmOutOfFlow != 0 {
			e.oofBuf = append(e.oofBuf, c)
			trackFlow = false
			c = nextC
			continue
		}
		if cm.flags&(lmHasOrder|lmHasCollapse|lmHasAutoMargin) != 0 {
			return 0, 0, false, false
		}
		var mt, mb, ml, mr float32
		if cm.flags&lmHasMargin != 0 {
			mg := &e.styles.list[cn.rstyle&styleSlotMask].Margin
			mt, mb, ml, mr = mg.Top, mg.Bottom, mg.Left, mg.Right
		}
		al := align
		if cm.flags&lmHasAlignSelf != 0 {
			al = e.styles.list[cn.rstyle&styleSlotMask].AlignSelf
		}
		var w float32
		wIndep := false
		if cm.flags&lmFixedW != 0 && cm.flags&lmHasMinMaxW == 0 {
			w, wIndep = cm.w, true
		} else if cm.flags&(lmFixedW|lmPctW|lmIntrinsicW|lmHasMinMaxW) == 0 && al == style.Stretch && cw < inf && (e.ext[c] == nil || !e.isIcon(c)) {
			w = max(cw-ml-mr, cm.padL+cm.padR)
			wIndep = true
		} else {
			cs := &e.styles.list[cn.rstyle&styleSlotMask]
			noIntMinMax := !cs.MinWidth.IsIntrinsic() && !cs.MaxWidth.IsIntrinsic()
			if v, rok := cs.Width.Resolve(cw); rok {
				w, wIndep = e.clampWFor(c, cs, v, cw), noIntMinMax
			} else if al == style.Stretch && cw < inf && cm.flags&lmIntrinsicW == 0 && !e.isIcon(c) {
				w, wIndep = e.clampWFor(c, cs, cw-ml-mr, cw), noIntMinMax
			} else {
				w = e.fitWidthIn(c, cw-ml-mr, cw, inf)
			}
		}
		var h float32
		hIndep := false
		if cm.flags&(lmFixedH|lmHasMinMaxH|lmHasBasis|lmHasAspect|lmHasGrow|lmYieldGrow) == lmFixedH {
			h, hIndep = cm.h, true
		} else if cm.flags&(lmFixedH|lmPctH|lmHasMinMaxH|lmHasBasis|lmHasAspect|lmHasGrow|lmYieldGrow) == 0 &&
			cn.hpass != 0 && (cn.hw == w || cn.hConst) {
			// Inline hConst / cached naturalHeight hit — ZERO function calls!
			h = max(cn.hh, cm.padT+cm.padB)
		} else {
			cs := &e.styles.list[cn.rstyle&styleSlotMask]
			var base float32
			hasBasis := false
			bLen := cs.basis(false)
			if v, rok := bLen.Resolve(inf); rok {
				base, hasBasis = v, true
				hIndep = true
			} else if bLen.IsIntrinsic() {
				base, _ = e.naturalHeightConst(c, cs, cm, w, inf)
				hasBasis = true
			} else if cm.flags&lmFixedH != 0 {
				base = cm.h
				if cm.flags&lmHasMinMaxH != 0 {
					base, _ = cs.Height.Resolve(inf)
				}
				hIndep = true
			} else {
				base, _ = e.naturalHeightConst(c, cs, cm, w, inf)
			}
			pad := cm.padT + cm.padB
			minMain, maxMain := float32(0), inf
			if cm.flags&lmHasMinMaxH != 0 {
				if v, rok := e.resolveHeightBound(c, cs, cs.MaxHeight, w, inf); rok {
					maxMain = v
				}
				if v, rok := e.resolveHeightBound(c, cs, cs.MinHeight, w, inf); rok {
					minMain = v
				} else if !e.clipsContent(c, cs, false) && cs.growIn(false) == 0 {
					var mh float32
					if !hasBasis {
						mh = e.clampHFor(c, cs, base, w, inf)
					} else {
						mh = e.heightAt(c, w, inf)
						hIndep = false
					}
					minMain = min(mh, maxMain)
					if own, owns := cs.Height.Resolve(inf); owns {
						minMain = min(minMain, own)
					}
				}
			} else if !e.clipsContent(c, cs, false) && cs.growIn(false) == 0 {
				mh := base
				if hasBasis {
					mh, _ = e.naturalHeightConst(c, cs, cm, w, inf)
					hIndep = false
				}
				minMain = min(max(mh, pad), maxMain)
				if own, owns := cs.Height.Resolve(inf); owns {
					minMain = min(minMain, own)
				}
			}
			base = max(base, pad)
			minMain, maxMain = max(minMain, pad), max(maxMain, pad)
			h = max(minMain, min(base, maxMain))
		}
		if inFlow > 0 {
			pos += gap
		}
		var crossOff float32
		room := cw - w - ml - mr
		switch al {
		case style.Center:
			crossOff = room / 2
		case style.End:
			crossOff = room
		}
		px, py := l+crossOff+ml, t+pos+mt
		if cm.flags&lmRelative != 0 {
			dx, dy := e.styles.list[cn.rstyle&styleSlotMask].relative(false, cw, visH)
			px, py = px+dx, py+dy
		}
		if w+ml+mr > usedW {
			usedW = w + ml + mr
		}
		if handled, chg, ov := e.placeArrangeLeaf(c, px, py, w, h, nw, nh, wIndep && hIndep); handled {
			if chg {
				parentPaintDirty = true
			}
			if ov {
				over = true
			}
		} else {
			e.place(c, px, py)
			if clipped {
				const deferMargin = 128
				off := px+w <= e.layClip.X-deferMargin || px >= e.layClip.X+e.layClip.W+deferMargin ||
					py+h <= e.layClip.Y-deferMargin || py >= e.layClip.Y+e.layClip.H+deferMargin
				if off && e.canDefer(c) {
					kn := &e.nodes[c]
					if !kn.laid || kn.w != w || kn.h != h || layoutDirty(kn) {
						resized := kn.laid && (kn.w != w || kn.h != h)
						kn.w, kn.h, kn.laid, kn.deferred = w, h, true, true
						kn.tight = false
						if resized {
							e.moved++
							kn.painted = false
							e.markPaintFast(c)
						}
					}
				} else {
					e.layClip.X -= px
					e.layClip.Y -= py
					e.arrange(c, w, h)
					e.layClip.X += px
					e.layClip.Y += py
					kn := &e.nodes[c]
					e.setTight(c, kn, &e.styles.meta[kn.rstyle&styleSlotMask], wIndep, hIndep)
				}
			} else {
				e.arrange(c, w, h)
				kn := &e.nodes[c]
				e.setTight(c, kn, &e.styles.meta[kn.rstyle&styleSlotMask], wIndep, hIndep)
			}
			kn := &e.nodes[c]
			if px < 0 || py < 0 || px+w > nw || py+h > nh || kn.flags&(flagOverflows|flagPosed|flagMoving) != 0 {
				over = true
			}
		}
		if trackFlow {
			kn := &e.nodes[c]
			if kn.flags&(flagExiting|flagPosed|flagMoving|flagEntering|flagCollapsing|flagOverflows) != 0 || kn.lifted || cm.extra&lmeStickyOrZ != 0 {
				trackFlow = false
			} else if tx := e.ext[c]; tx != nil && (tx.draw != nil || tx.drawOver != nil || tx.fx != nil || tx.rules != nil && tx.rules.debug) {
				trackFlow = false
			} else {
				s0, e0 := py, py+h
				if len(spans) > 0 {
					prev := spans[len(spans)-1]
					if s0 < prev.start || e0 < prev.end {
						trackFlow = false
					} else {
						if px < crossMin {
							crossMin = px
						}
						if px+w > crossMax {
							crossMax = px + w
						}
					}
				} else {
					crossMin, crossMax = px, px+w
				}
				if trackFlow {
					if cm.extra&lmeHasInk != 0 {
						cs := &e.styles.list[kn.rstyle&styleSlotMask]
						if im := e.reach(c, false) + 3*max(cs.Blur, 0) + 16; im > maxPad {
							maxPad = im
						}
					}
					spans = append(spans, flowSpan{id: c, start: s0, end: e0})
				}
			}
		}
		pos += mt + h + mb
		inFlow++
		c = nextC
	}
	if parentPaintDirty {
		e.markPaintFast(id)
	}
	if trackFlow && len(spans) >= flowIndexMin {
		if fi == nil {
			fi = &flowIndex{}
			e.x(id).flow = fi
		}
		fi.spans = spans
		fi.row = false
		fi.pad = max(maxPad, 32)
		fi.crossMin, fi.crossMax = crossMin, crossMax
		if e.nodes[id].painted {
			fi.visA, fi.visB = 0, len(spans)
		} else {
			fi.visA, fi.visB = 0, 0
		}
		fi.valid = true
		e.hasFlow = true
	} else if hasGroups && inFlow >= flowIndexMin {
		e.updateFlowIndex(id, false, zOk)
	} else if e.hasFlow {
		e.invalidateNodeFlow(id)
	}
	return usedW, pos, over, true
}

// fastKid is a compact 40-byte per-child record stored in engine.fkBuf for
// non-wrapping flex containers of any size (zero stack zeroing).
type fastKid struct {
	id               nodeID
	base, hyp, main  float32
	minMain, maxMain float32
	cross            float32
	grow, shrink     float32
	align            style.Alignment
	flags            uint8
}

const (
	fkCrossKnown uint8 = 1 << iota
	fkStretch
	fkWIndep
	fkHIndep
	fkFrozen
	fkUp
	fkDown
)

// fastRow lays out a simple non-wrapping LTR Row of any size using layMeta and
// engine.fkBuf (never touching cstyle for simple children), single-pass flex
// growth, and inline leaf placement.
func (e *engine) fastRow(id nodeID, m *layMeta, align, justify style.Alignment, cw, ch, l, t, nw, nh float32, oofStart int) (usedW, usedH float32, over, ok bool) {
	start := len(e.fkBuf)
	gap := m.gapX
	var sumHyp, totalGrow, totalShrink float32
	canShrinkAny := false
	needCrossMeasure := false
	nodes := e.nodes
	styles := e.styles.list
	metas := e.styles.meta
	ext := e.ext
	for c := nodes[id].first; c != 0; c = nodes[c].next {
		cn := &nodes[c]
		if cn.kind == kindGroup {
			e.fkBuf = e.fkBuf[:start]
			return 0, 0, false, false
		}
		if cn.flags&(flagHidden|flagExiting) != 0 {
			continue
		}
		cm := &metas[cn.rstyle&styleSlotMask]
		if cm.flags&lmOutOfFlow != 0 {
			e.oofBuf = append(e.oofBuf, c)
			continue
		}
		if cm.flags&(lmHasMargin|lmHasCollapse|lmHasOrder|lmHasAspect|lmIntrinsicW|lmIntrinsicH|lmYieldGrow|lmRelative) != 0 {
			e.fkBuf = e.fkBuf[:start]
			return 0, 0, false, false
		}
		al := align
		if cm.flags&lmHasAlignSelf != 0 {
			al = styles[cn.rstyle&styleSlotMask].AlignSelf
			if al == style.Baseline {
				e.fkBuf = e.fkBuf[:start]
				return 0, 0, false, false
			}
		}
		var fk fastKid
		fk.id = c
		fk.align = al
		// Cross height.
		if cm.flags&lmFixedH != 0 && cm.flags&lmHasMinMaxH == 0 {
			fk.cross = cm.h
			fk.flags |= fkCrossKnown | fkHIndep
		} else if cm.flags&(lmFixedH|lmPctH) != 0 {
			cs := &styles[cn.rstyle&styleSlotMask]
			if v, rok := cs.Height.Resolve(ch); rok {
				fk.cross = clampH(cs, v, ch)
				fk.flags |= fkCrossKnown | fkHIndep
			} else {
				needCrossMeasure = true
			}
		} else if al == style.Stretch && (ext[c] == nil || !e.isIcon(c)) {
			fk.flags |= fkStretch | fkCrossKnown | fkHIndep
			if cm.flags&lmHasMinMaxH == 0 {
				fk.cross = max(ch, cm.padT+cm.padB)
			} else {
				fk.cross = clampH(&styles[cn.rstyle&styleSlotMask], ch, ch)
			}
		} else {
			needCrossMeasure = true
		}
		// Grow & flex base width.
		grow := cm.grow
		if grow > 0 {
			fk.grow = grow
			totalGrow += grow
		}
		var own float32
		var owns, hasBasis bool
		if cm.flags&lmFixedW != 0 {
			own, owns = cm.w, true
			if cm.flags&lmHasMinMaxW != 0 {
				own, _ = styles[cn.rstyle&styleSlotMask].Width.Resolve(cw)
			}
		} else if cm.flags&lmPctW != 0 {
			own, owns = styles[cn.rstyle&styleSlotMask].Width.Resolve(cw)
		}
		if cm.flags&lmHasBasis != 0 {
			if v, rok := styles[cn.rstyle&styleSlotMask].Basis.Resolve(cw); rok {
				fk.base, hasBasis = v, true
			}
		} else if grow > 0 {
			fk.base, hasBasis = 0, true
		}
		pad := cm.padL + cm.padR
		isEmptyLeaf := cn.kind == kindBox && cn.first == 0 && cn.flags&flagVirtual == 0 && ext[c] == nil && cm.flags&lmGrid == 0
		if !hasBasis {
			if owns {
				fk.base = own
			} else if isEmptyLeaf {
				fk.base = pad
			} else {
				fk.base, _ = e.contentWidths(c)
			}
		}
		// Min / max main width.
		fk.maxMain = inf
		wIndep := false
		minFromContent := false
		if cm.flags&lmHasMinMaxW != 0 {
			cs := &styles[cn.rstyle&styleSlotMask]
			if v, rok := cs.MaxWidth.Resolve(cw); rok {
				fk.maxMain = v
			}
			if v, rok := cs.MinWidth.Resolve(cw); rok {
				fk.minMain = v
				wIndep = hasBasis || owns
			} else if !clipsX(cn, cm) {
				var mn float32
				if isEmptyLeaf {
					mn = pad
				} else {
					mn = e.intrinsic(c, false)
				}
				fk.minMain = min(mn, fk.maxMain)
				if owns {
					fk.minMain = min(fk.minMain, own)
				}
				minFromContent = true
			} else {
				wIndep = hasBasis || owns
			}
		} else if !clipsX(cn, cm) {
			if cm.flags&lmFixedW != 0 {
				fk.minMain = cm.w
			} else if isEmptyLeaf {
				fk.minMain = pad
			} else if cn.ipass != 0 {
				// Inline contentWidths cache hit!
				fk.minMain = max(cn.imin, pad)
				if owns {
					fk.minMain = min(fk.minMain, own)
				}
				minFromContent = true
			} else {
				_, mn := e.contentWidths(c)
				fk.minMain = max(mn, pad)
				if owns {
					fk.minMain = min(fk.minMain, own)
				}
				minFromContent = true
			}
		} else {
			wIndep = hasBasis || owns
		}
		if fk.base < pad {
			fk.base = pad
		}
		if fk.minMain < pad {
			fk.minMain = pad
		}
		if fk.maxMain < pad {
			fk.maxMain = pad
		}
		fk.hyp = max(fk.minMain, min(fk.base, fk.maxMain))
		fk.main = fk.hyp
		if cm.flags&lmNoShrink == 0 {
			sf := float32(1)
			if cm.flags&lmCustomShrink != 0 {
				sf = max(styles[cn.rstyle&styleSlotMask].Shrink, 0)
			}
			fk.shrink = sf * max(fk.base-pad, 0)
			totalShrink += fk.shrink
			if fk.shrink > 0 && fk.base > fk.minMain {
				canShrinkAny = true
			}
		}
		if wIndep || (!minFromContent && (hasBasis || owns)) {
			fk.flags |= fkWIndep
		}
		sumHyp += fk.hyp
		e.fkBuf = append(e.fkBuf, fk)
	}
	n := len(e.fkBuf) - start
	if n == 0 {
		return 0, 0, false, true
	}
	buf := e.fkBuf[start:]
	gaps := gap * float32(n-1)
	space := cw - gaps
	growing := sumHyp < space
	var usedMain float32
	lineShrunk := false
	switch {
	case growing && totalGrow == 0:
		usedMain = sumHyp + gaps
	case !growing && (totalShrink == 0 || !canShrinkAny):
		usedMain = sumHyp + gaps
	case growing:
		free := float64(space)
		var gsum float64
		for i := range n {
			k := &buf[i]
			if k.grow == 0 || k.base > k.hyp {
				free -= float64(k.hyp)
			} else {
				free -= float64(k.base)
				gsum += float64(k.grow)
			}
		}
		if gsum == 0 {
			usedMain = sumHyp + gaps
		} else {
			clampedAny := false
			usedMain = gaps
			invSum := free / gsum
			for i := range n {
				k := &buf[i]
				if k.grow > 0 && k.base <= k.hyp {
					v := float32(float64(k.base) + invSum*float64(k.grow))
					if v < k.minMain || v > k.maxMain {
						clampedAny = true
						break
					}
					k.main = v
				}
				usedMain += k.main
			}
			if clampedAny {
				usedMain = resolveFastFlexible(buf, space, true, gaps)
			}
		}
	default:
		lineShrunk = true
		usedMain = resolveFastFlexible(buf, space, false, gaps)
	}
	lineCross := ch
	var usedCross float32
	if needCrossMeasure {
		for i := range n {
			k := &e.fkBuf[start+i]
			if k.flags&fkCrossKnown == 0 {
				k.cross = e.heightAt(k.id, k.main, ch)
				k = &e.fkBuf[start+i]
			}
			if k.cross > usedCross {
				usedCross = k.cross
			}
		}
	}
	free := max(cw-usedMain, 0)
	pos, between := spread(justify, free, n)
	parentPaintDirty := false
	clipped := e.layClipped
	noAccessPaint := !e.access && !e.painting
	noBottomInset := e.insets.Bottom == 0
	for i := range n {
		k := e.fkBuf[start+i]
		if !needCrossMeasure && k.cross > usedCross {
			usedCross = k.cross
		}
		if i > 0 {
			pos += gap + between
		}
		var crossOff float32
		switch k.align {
		case style.Center:
			crossOff = (lineCross - k.cross) / 2
		case style.End:
			crossOff = lineCross - k.cross
		}
		px, py, w, h := l+pos, t+crossOff, k.main, k.cross
		wIndep := k.flags&fkWIndep != 0 && (!lineShrunk || k.shrink == 0)
		hIndep := k.flags&fkHIndep != 0
		kn := &e.nodes[k.id]
		cm := &e.styles.meta[kn.rstyle&styleSlotMask]
		if kn.kind == kindBox && kn.first == 0 && kn.flags&(flagVirtual|flagMoving|flagEntering|flagPosed) == 0 &&
			e.ext[k.id] == nil && cm.flags&(lmGrid|lmScrollX|lmScrollY) == 0 {
			isTight := wIndep && hIndep && noBottomInset && cm.flags&(lmBaseline|lmHasCollapse|lmHasAspect) == 0
			posChanged := !kn.laid || kn.x != px || kn.y != py
			sizeChanged := !kn.laid || kn.w != w || kn.h != h
			if posChanged || sizeChanged {
				e.stats.Arranged++
				e.moved++
				if layoutDirty(kn) {
					e.clearLeafDirty(k.id, kn)
				}
				kn.x, kn.y, kn.w, kn.h, kn.laid, kn.deferred = px, py, w, h, true, false
				kn.dirty &^= dirtyLayout | dirtyLayout<<16
				kn.dirtyKid = 0
				kn.flags &^= flagOverflows
				kn.tight = isTight
				if noAccessPaint {
					kn.dirty |= dirtyPaint
				} else {
					e.mark(k.id, dirtyPaint)
				}
				parentPaintDirty = true
			} else if layoutDirty(kn) || kn.deferred {
				e.stats.Arranged++
				e.clearLeafDirty(k.id, kn)
				kn.deferred = false
				kn.dirty &^= dirtyLayout | dirtyLayout<<16
				kn.dirtyKid = 0
				kn.flags &^= flagOverflows
				kn.tight = isTight
			} else {
				kn.tight = isTight
			}
			if px < 0 || py < 0 || px+w > nw || py+h > nh {
				over = true
			}
		} else {
			e.place(k.id, px, py)
			if clipped {
				e.layClip.X -= px
				e.layClip.Y -= py
				e.arrange(k.id, w, h)
				e.layClip.X += px
				e.layClip.Y += py
			} else {
				e.arrange(k.id, w, h)
			}
			kn = &e.nodes[k.id]
			e.setTight(k.id, kn, &e.styles.meta[kn.rstyle&styleSlotMask], wIndep, hIndep)
			if px < 0 || py < 0 || px+w > nw || py+h > nh || kn.flags&(flagOverflows|flagPosed|flagMoving) != 0 {
				over = true
			}
		}
		pos += w
	}
	e.fkBuf = e.fkBuf[:start]
	if parentPaintDirty {
		e.markPaintFast(id)
	}
	if n >= flowIndexMin {
		e.updateFlowIndex(id, true, !e.zUsed || !e.zOrdered(id))
	} else if e.hasFlow {
		e.invalidateNodeFlow(id)
	}
	return usedMain, usedCross, over, true
}

// fastCol lays out a simple non-wrapping LTR Column of any size using layMeta
// and engine.fkBuf, single-pass flex growth/shrinking, inline leaf placement,
// and inline flowIndex construction for large columns.
func (e *engine) fastCol(id nodeID, m *layMeta, align, justify style.Alignment, cw, ch, l, t, nw, nh float32, oofStart int) (usedW, usedH float32, over, ok bool) {
	start := len(e.fkBuf)
	gap := m.gapY
	var sumHyp, totalGrow, totalShrink float32
	canShrinkAny := false
	nodes := e.nodes
	styles := e.styles.list
	metas := e.styles.meta
	ext := e.ext
	for c := nodes[id].first; c != 0; c = nodes[c].next {
		cn := &nodes[c]
		if cn.kind == kindGroup {
			e.fkBuf = e.fkBuf[:start]
			return 0, 0, false, false
		}
		if cn.flags&(flagHidden|flagExiting) != 0 {
			continue
		}
		cm := &metas[cn.rstyle&styleSlotMask]
		if cm.flags&lmOutOfFlow != 0 {
			e.oofBuf = append(e.oofBuf, c)
			continue
		}
		if cm.flags&(lmHasMargin|lmHasCollapse|lmHasOrder|lmHasAspect|lmIntrinsicW|lmIntrinsicH|lmYieldGrow|lmRelative) != 0 {
			e.fkBuf = e.fkBuf[:start]
			return 0, 0, false, false
		}
		al := align
		if cm.flags&lmHasAlignSelf != 0 {
			al = styles[cn.rstyle&styleSlotMask].AlignSelf
			if al == style.Baseline {
				e.fkBuf = e.fkBuf[:start]
				return 0, 0, false, false
			}
		}
		var fk fastKid
		fk.id = c
		fk.align = al
		// Cross width.
		if cm.flags&lmFixedW != 0 && cm.flags&lmHasMinMaxW == 0 {
			fk.cross = cm.w
			fk.flags |= fkCrossKnown | fkWIndep
		} else if cm.flags&(lmFixedW|lmPctW) != 0 {
			cs := &styles[cn.rstyle&styleSlotMask]
			if v, rok := cs.Width.Resolve(cw); rok {
				fk.cross = clampW(cs, v, cw)
				fk.flags |= fkCrossKnown | fkWIndep
			}
		} else if al == style.Stretch && (ext[c] == nil || !e.isIcon(c)) {
			fk.flags |= fkStretch | fkCrossKnown | fkWIndep
			if cm.flags&lmHasMinMaxW == 0 {
				fk.cross = max(cw, cm.padL+cm.padR)
			} else {
				fk.cross = clampW(&styles[cn.rstyle&styleSlotMask], cw, cw)
			}
		} else {
			fk.cross = e.fitWidth(c, cw, cw)
			fk.flags |= fkCrossKnown
		}
		// Grow & flex base height.
		grow := cm.grow
		if grow > 0 {
			fk.grow = grow
			totalGrow += grow
		}
		var own float32
		var owns, hasBasis bool
		if cm.flags&lmFixedH != 0 {
			own, owns = cm.h, true
			if cm.flags&lmHasMinMaxH != 0 {
				own, _ = styles[cn.rstyle&styleSlotMask].Height.Resolve(ch)
			}
		} else if cm.flags&lmPctH != 0 {
			own, owns = styles[cn.rstyle&styleSlotMask].Height.Resolve(ch)
		}
		if cm.flags&lmHasBasis != 0 {
			if v, rok := styles[cn.rstyle&styleSlotMask].Basis.Resolve(ch); rok {
				fk.base, hasBasis = v, true
			}
		} else if grow > 0 {
			fk.base, hasBasis = 0, true
		}
		pad := cm.padT + cm.padB
		if !hasBasis {
			if owns {
				fk.base = own
			} else if cn.hpass != 0 && (cn.hw == fk.cross || cn.hConst) {
				fk.base = cn.hh
			} else {
				fk.base, _ = e.naturalHeightConst(c, &styles[cn.rstyle&styleSlotMask], cm, fk.cross, ch)
			}
		}
		// Min / max main height.
		fk.maxMain = inf
		hIndep := false
		minFromContent := false
		if cm.flags&lmHasMinMaxH != 0 {
			cs := &styles[cn.rstyle&styleSlotMask]
			if v, rok := cs.MaxHeight.Resolve(ch); rok {
				fk.maxMain = v
			}
			if v, rok := cs.MinHeight.Resolve(ch); rok {
				fk.minMain = v
				hIndep = hasBasis || owns
			} else if !e.clipsContent(c, cs, false) && grow == 0 {
				var mh float32
				if !hasBasis && !owns {
					mh = clampH(cs, fk.base, inf)
				} else {
					mh = e.heightAt(c, fk.cross, inf)
				}
				fk.minMain = min(mh, fk.maxMain)
				if owns {
					fk.minMain = min(fk.minMain, own)
				}
				minFromContent = true
			} else {
				hIndep = hasBasis || owns
			}
		} else if grow == 0 && !clipsY(cn, cm) {
			if cm.flags&lmFixedH != 0 && !hasBasis {
				fk.minMain = cm.h
			} else {
				mh := fk.base
				if hasBasis || owns {
					mh = e.heightAt(c, fk.cross, inf)
				}
				fk.minMain = min(mh, fk.maxMain)
				if owns {
					fk.minMain = min(fk.minMain, own)
				}
				minFromContent = true
			}
		} else {
			hIndep = hasBasis || owns
		}
		if fk.base < pad {
			fk.base = pad
		}
		if fk.minMain < pad {
			fk.minMain = pad
		}
		if fk.maxMain < pad {
			fk.maxMain = pad
		}
		fk.hyp = max(fk.minMain, min(fk.base, fk.maxMain))
		fk.main = fk.hyp
		if cm.flags&lmNoShrink == 0 {
			sf := float32(1)
			if cm.flags&lmCustomShrink != 0 {
				sf = max(styles[cn.rstyle&styleSlotMask].Shrink, 0)
			}
			fk.shrink = sf * max(fk.base-pad, 0)
			totalShrink += fk.shrink
			if fk.shrink > 0 && fk.base > fk.minMain {
				canShrinkAny = true
			}
		}
		if hIndep || (!minFromContent && (hasBasis || owns)) || (owns && cm.flags&lmFixedH != 0 && !hasBasis) {
			fk.flags |= fkHIndep
		}
		sumHyp += fk.hyp
		e.fkBuf = append(e.fkBuf, fk)
	}
	n := len(e.fkBuf) - start
	if n == 0 {
		return 0, 0, false, true
	}
	buf := e.fkBuf[start:]
	gaps := gap * float32(n-1)
	space := ch - gaps
	growing := sumHyp < space
	var usedMain float32
	lineShrunk := false
	switch {
	case growing && totalGrow == 0:
		usedMain = sumHyp + gaps
	case !growing && (totalShrink == 0 || !canShrinkAny):
		usedMain = sumHyp + gaps
	case growing:
		free := float64(space)
		var gsum float64
		for i := range n {
			k := &buf[i]
			if k.grow == 0 || k.base > k.hyp {
				free -= float64(k.hyp)
			} else {
				free -= float64(k.base)
				gsum += float64(k.grow)
			}
		}
		if gsum == 0 {
			usedMain = sumHyp + gaps
		} else {
			clampedAny := false
			usedMain = gaps
			invSum := free / gsum
			for i := range n {
				k := &buf[i]
				if k.grow > 0 && k.base <= k.hyp {
					v := float32(float64(k.base) + invSum*float64(k.grow))
					if v < k.minMain || v > k.maxMain {
						clampedAny = true
						break
					}
					k.main = v
				}
				usedMain += k.main
			}
			if clampedAny {
				usedMain = resolveFastFlexible(buf, space, true, gaps)
			}
		}
	default:
		lineShrunk = true
		usedMain = resolveFastFlexible(buf, space, false, gaps)
	}
	var usedCross float32
	free := max(ch-usedMain, 0)
	pos, between := spread(justify, free, n)
	parentPaintDirty := false
	clipped := e.layClipped
	noAccessPaint := !e.access && !e.painting
	noBottomInset := e.insets.Bottom == 0
	// Inline flowIndex construction for large columns (>= flowIndexMin).
	var fi *flowIndex
	var spans []flowSpan
	var maxPad, crossMin, crossMax float32
	trackFlow := n >= flowIndexMin && len(e.oofBuf) == oofStart && (!e.zUsed || !e.zOrdered(id))
	if trackFlow {
		if x := e.ext[id]; x != nil && x.flow != nil {
			fi = x.flow
			fi.valid = false
			spans = fi.spans[:0]
		} else {
			spans = make([]flowSpan, 0, n)
		}
	}
	for i := range n {
		k := e.fkBuf[start+i]
		if k.cross > usedCross {
			usedCross = k.cross
		}
		if i > 0 {
			pos += gap + between
		}
		var crossOff float32
		switch k.align {
		case style.Center:
			crossOff = (cw - k.cross) / 2
		case style.End:
			crossOff = cw - k.cross
		}
		px, py, w, h := l+crossOff, t+pos, k.cross, k.main
		wIndep := k.flags&fkWIndep != 0
		hIndep := k.flags&fkHIndep != 0 && (!lineShrunk || k.shrink == 0)
		kn := &e.nodes[k.id]
		cm := &e.styles.meta[kn.rstyle&styleSlotMask]
		if !lineShrunk && !hIndep && cm.flags&lmPctH != 0 {
			hIndep = true
		}
		if kn.kind == kindBox && kn.first == 0 && kn.flags&(flagVirtual|flagMoving|flagEntering|flagPosed) == 0 &&
			e.ext[k.id] == nil && cm.flags&(lmGrid|lmScrollX|lmScrollY) == 0 {
			isTight := wIndep && hIndep && noBottomInset && cm.flags&(lmBaseline|lmHasCollapse|lmHasAspect) == 0
			posChanged := !kn.laid || kn.x != px || kn.y != py
			sizeChanged := !kn.laid || kn.w != w || kn.h != h
			if posChanged || sizeChanged {
				e.stats.Arranged++
				e.moved++
				if layoutDirty(kn) {
					e.clearLeafDirty(k.id, kn)
				}
				kn.x, kn.y, kn.w, kn.h, kn.laid, kn.deferred = px, py, w, h, true, false
				kn.dirty &^= dirtyLayout | dirtyLayout<<16
				kn.dirtyKid = 0
				kn.flags &^= flagOverflows
				kn.tight = isTight
				if noAccessPaint {
					kn.dirty |= dirtyPaint
				} else {
					e.mark(k.id, dirtyPaint)
				}
				parentPaintDirty = true
			} else if layoutDirty(kn) || kn.deferred {
				e.stats.Arranged++
				e.clearLeafDirty(k.id, kn)
				kn.deferred = false
				kn.dirty &^= dirtyLayout | dirtyLayout<<16
				kn.dirtyKid = 0
				kn.flags &^= flagOverflows
				kn.tight = isTight
			} else {
				kn.tight = isTight
			}
			if px < 0 || py < 0 || px+w > nw || py+h > nh {
				over = true
			}
		} else {
			e.place(k.id, px, py)
			if clipped {
				e.layClip.X -= px
				e.layClip.Y -= py
				e.arrange(k.id, w, h)
				e.layClip.X += px
				e.layClip.Y += py
			} else {
				e.arrange(k.id, w, h)
			}
			kn = &e.nodes[k.id]
			cm = &e.styles.meta[kn.rstyle&styleSlotMask]
			e.setTight(k.id, kn, cm, wIndep, hIndep)
			if px < 0 || py < 0 || px+w > nw || py+h > nh || kn.flags&(flagOverflows|flagPosed|flagMoving) != 0 {
				over = true
			}
		}
		if trackFlow {
			if kn.flags&(flagExiting|flagPosed|flagMoving|flagEntering|flagCollapsing|flagOverflows) != 0 || kn.lifted || cm.extra&lmeStickyOrZ != 0 {
				trackFlow = false
			} else if tx := e.ext[k.id]; tx != nil && (tx.draw != nil || tx.drawOver != nil || tx.fx != nil || tx.rules != nil && tx.rules.debug) {
				trackFlow = false
			} else {
				s0, e0 := py, py+h
				if len(spans) > 0 {
					prev := spans[len(spans)-1]
					if s0 < prev.start || e0 < prev.end {
						trackFlow = false
					} else {
						if px < crossMin {
							crossMin = px
						}
						if px+w > crossMax {
							crossMax = px + w
						}
					}
				} else {
					crossMin, crossMax = px, px+w
				}
				if trackFlow {
					if cm.extra&lmeHasInk != 0 {
						cs := &e.styles.list[kn.rstyle&styleSlotMask]
						if im := e.reach(k.id, false) + 3*max(cs.Blur, 0) + 16; im > maxPad {
							maxPad = im
						}
					}
					spans = append(spans, flowSpan{id: k.id, start: s0, end: e0})
				}
			}
		}
		pos += h
	}
	e.fkBuf = e.fkBuf[:start]
	if parentPaintDirty {
		e.markPaintFast(id)
	}
	if trackFlow && len(spans) >= flowIndexMin {
		if fi == nil {
			fi = &flowIndex{}
			e.x(id).flow = fi
		}
		fi.spans = spans
		fi.row = false
		fi.pad = max(maxPad, 32)
		fi.crossMin, fi.crossMax = crossMin, crossMax
		if e.nodes[id].painted {
			fi.visA, fi.visB = 0, len(spans)
		} else {
			fi.visA, fi.visB = 0, 0
		}
		fi.valid = true
		e.hasFlow = true
	} else if e.hasFlow {
		e.invalidateNodeFlow(id)
	}
	return usedCross, usedMain, over, true
}

// resolveFastFlexible is CSS flexbox §9.7 on fastKid slices of any length.
func resolveFastFlexible(kids []fastKid, space float32, growing bool, gaps float32) float32 {
	main := gaps
	free, sum := float64(space), float64(0)
	for i := range kids {
		k := &kids[i]
		k.flags &^= fkFrozen | fkUp | fkDown
		k.main = k.hyp
		main += k.main
		factor := k.grow
		if !growing {
			factor = k.shrink
		}
		if factor == 0 || (growing && k.base > k.hyp) || (!growing && k.base < k.hyp) {
			k.flags |= fkFrozen
			free -= float64(k.main)
			continue
		}
		free -= float64(k.base)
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
			if k.flags&fkFrozen != 0 {
				main += k.main
				continue
			}
			k.flags &^= fkUp | fkDown
			if growing {
				k.main = float32(float64(k.base) + free*float64(k.grow)/sum)
			} else {
				k.main = float32(float64(k.base) + free*float64(k.shrink)/sum)
			}
			clamped := max(k.minMain, min(k.main, k.maxMain))
			if clamped > k.main {
				k.flags |= fkUp
				violation += clamped - k.main
			} else if clamped < k.main {
				k.flags |= fkDown
				violation += clamped - k.main
			}
			k.main = clamped
			main += k.main
		}
		if violation == 0 {
			break
		}
		freezeMask := fkDown
		if violation > 0 {
			freezeMask = fkUp
		}
		free, sum = float64(space), 0
		for i := range kids {
			k := &kids[i]
			if k.flags&freezeMask != 0 {
				k.flags |= fkFrozen
			}
			if k.flags&fkFrozen != 0 {
				free -= float64(k.main)
			} else {
				free -= float64(k.base)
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

// arrangeOutOfFlowList places only the out-of-flow children collected in
// e.oofBuf[oofStart:], using layMeta and inline leaf placement, and returns
// whether any child overflows id's box w×h.
func (e *engine) arrangeOutOfFlowList(id nodeID, s *cstyle, w, h float32, rtl bool, oofStart int) (over bool) {
	bt, br, bb, bl := s.borders()
	pw, ph := max(w-bl-br, 0), max(h-bt-bb, 0)
	parentPaintDirty := false
	clipped := e.layClipped
	oofEnd := len(e.oofBuf)
	nodes := e.nodes
	styles := e.styles.list
	metas := e.styles.meta
	ext := e.ext
	noMotion := e.motion == nil
	noAccessPaint := !e.access && !e.painting
	noBottomInset := e.insets.Bottom == 0
	for i := oofStart; i < oofEnd; i++ {
		c := e.oofBuf[i]
		cn := &nodes[c]
		slot := cn.rstyle & styleSlotMask
		cm := &metas[slot]
		if cm.extra&lmeSimpleAbs != 0 && cm.flags&(lmHasMargin|lmHasMinMaxW|lmHasMinMaxH|lmHasAspect|lmIntrinsicW|lmIntrinsicH|lmGrid|lmScrollX|lmScrollY) == 0 &&
			cm.flags&(lmFixedW|lmFixedH) == (lmFixedW|lmFixedH) && !rtl &&
			cn.kind == kindBox && cn.first == 0 && cn.flags&(flagVirtual|flagMoving|flagEntering|flagPosed) == 0 && ext[c] == nil && noMotion {
			// Ultra-fast direct leaf absolute box path using layMeta alone (never touches cstyle!).
			px, py, cw, ch := bl+cm.absL, bt+cm.absT, cm.w, cm.h
			posChanged := !cn.laid || cn.x != px || cn.y != py
			sizeChanged := !cn.laid || cn.w != cw || cn.h != ch
			if posChanged || sizeChanged {
				e.stats.Arranged++
				e.moved++
				if layoutDirty(cn) {
					e.clearLeafDirty(c, cn)
				}
				cn.x, cn.y, cn.w, cn.h, cn.laid, cn.deferred = px, py, cw, ch, true, false
				cn.dirty &^= dirtyLayout | dirtyLayout<<16
				cn.dirtyKid = 0
				cn.flags &^= flagOverflows
				cn.tight = noBottomInset && cm.flags&(lmBaseline|lmHasCollapse|lmHasAspect) == 0
				if noAccessPaint {
					cn.dirty |= dirtyPaint
				} else {
					e.mark(c, dirtyPaint)
				}
				parentPaintDirty = true
			} else if layoutDirty(cn) || cn.deferred {
				e.stats.Arranged++
				e.clearLeafDirty(c, cn)
				cn.deferred = false
				cn.dirty &^= dirtyLayout | dirtyLayout<<16
				cn.dirtyKid = 0
				cn.flags &^= flagOverflows
				cn.tight = noBottomInset && cm.flags&(lmBaseline|lmHasCollapse|lmHasAspect) == 0
			} else {
				cn.tight = noBottomInset && cm.flags&(lmBaseline|lmHasCollapse|lmHasAspect) == 0
			}
			if px < 0 || py < 0 || px+cw > w || py+ch > h {
				over = true
			}
			continue
		}
		cs := &styles[slot]
		left, hasL := cs.Left.Resolve(pw)
		right, hasR := cs.Right.Resolve(pw)
		top, hasT := cs.Top.Resolve(ph)
		bottom, hasB := cs.Bottom.Resolve(ph)
		var mt, mr, mb, ml float32
		if cm.flags&lmHasMargin != 0 {
			mg := &cs.Margin
			mt, mr, mb, ml = noAuto(mg.Top), noAuto(mg.Right), noAuto(mg.Bottom), noAuto(mg.Left)
		}
		if at, self, ok := cs.Attach.Anchors(); ok {
			cw, ch := e.measure(c, pw, ph)
			ax, ay := at.Physical(rtl).Fractions()
			fx, fy := self.Physical(rtl).Fractions()
			px := bl + ax*pw - fx*cw + left - right + ml - mr
			py := bt + ay*ph - fy*ch + top - bottom + mt - mb
			e.place(c, px, py)
			e.arrange(c, cw, ch)
			kn := &e.nodes[c]
			kn.tight = false
			if px < 0 || py < 0 || px+cw > w || py+ch > h || kn.flags&(flagOverflows|flagPosed|flagMoving) != 0 {
				over = true
			}
			continue
		}
		var cw, ch float32
		wIndep, hIndep := false, false
		if v, ok := cs.Width.Resolve(pw); ok {
			cw, wIndep = e.clampWFor(c, cs, v, pw), true
		} else if hasL && hasR {
			cw, wIndep = e.clampWFor(c, cs, pw-left-right-ml-mr, pw), true
		} else {
			cw = e.fitWidth(c, pw-ml-mr, pw)
		}
		if v, ok := cs.Height.Resolve(ph); ok {
			ch, hIndep = e.clampHFor(c, cs, v, cw, ph), true
		} else if hasT && hasB {
			ch, hIndep = e.clampHFor(c, cs, ph-top-bottom-mt-mb, cw, ph), true
		} else {
			ch = e.heightAt(c, cw, ph)
		}
		if cm.flags&lmHasAutoMargin != 0 {
			mg := &cs.Margin
			if hasL && hasR {
				ml += autoShare(mg.Left, mg.Right, pw-left-right-cw-ml-mr)
			}
			if hasT && hasB {
				mt += autoShare(mg.Top, mg.Bottom, ph-top-bottom-ch-mt-mb)
			}
		}
		x, y := left+ml, top+mt
		if !hasL && (hasR || rtl) {
			x = pw - right - cw - mr
		}
		if !hasT && hasB {
			y = ph - bottom - ch - mb
		}
		px, py := bl+x, bt+y
		if handled, chg, ov := e.placeArrangeLeaf(c, px, py, cw, ch, w, h, wIndep && hIndep); handled {
			if chg {
				parentPaintDirty = true
			}
			if ov {
				over = true
			}
		} else {
			e.place(c, px, py)
			if clipped {
				e.layClip.X -= px
				e.layClip.Y -= py
				e.arrange(c, cw, ch)
				e.layClip.X += px
				e.layClip.Y += py
			} else {
				e.arrange(c, cw, ch)
			}
			kn := &e.nodes[c]
			e.setTight(c, kn, &e.styles.meta[kn.rstyle&styleSlotMask], wIndep, hIndep)
			if px < 0 || py < 0 || px+cw > w || py+ch > h || kn.flags&(flagOverflows|flagPosed|flagMoving) != 0 {
				over = true
			}
		}
	}
	if parentPaintDirty {
		e.markPaintFast(id)
	}
	return over
}
