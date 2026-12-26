package raster

import (
	"encoding/binary"

	"github.com/egoist/mygo/internal/scene"
)

func packBGRA(b, g, r, a byte) uint32 {
	return uint32(b) | uint32(g)<<8 | uint32(r)<<16 | uint32(a)<<24
}

// gradScratch belongs to a raster band renderer and is allocated only when
// drawing multi-row horizontal gradients.
type gradScratch struct {
	pix  []byte
	cols [][4]float32
}

// generalGradients disables the linear gradient span fast paths and initial
// gradient clear elision, for tests that check the pixels they draw are
// bit-identical to the general per-pixel path.
var generalGradients bool

// maxGradRowWidth bounds per-band horizontal gradient scratch storage.
const maxGradRowWidth = 4096

// maxGradCoord bounds gradient endpoints handled by the linear span and
// full-frame clear-elision paths so dot products cannot overflow float32.
const maxGradCoord = 1e15

func finite32(v float32) bool { return v-v == 0 }

func finiteGradCoords(g [4]float32) bool {
	for _, v := range g {
		if !finite32(v) || abs32(v) > maxGradCoord {
			return false
		}
	}
	return true
}

func isOklabPaint(p scene.Paint) bool {
	switch p {
	case scene.PaintOklab, scene.PaintLinearStopsOklab, scene.PaintConicOklab, scene.PaintRadialOklab:
		return true
	}
	return false
}

func isLinearPaint(p scene.Paint) bool {
	switch p {
	case scene.PaintLinear, scene.PaintOklab, scene.PaintLinearStops, scene.PaintLinearStopsOklab:
		return true
	}
	return false
}

// linearInfo holds precomputed geometry and flags for a linear gradient fill.
type linearInfo struct {
	dx, dy, denom float32
	ok            bool
	allOpaque     bool
	stopsSorted   bool
}

func linearInfoOf(p *painter) linearInfo {
	if generalGradients || !isLinearPaint(p.paint) {
		return linearInfo{}
	}
	g := p.g
	if !finiteGradCoords(g) {
		return linearInfo{}
	}
	dx, dy := g[2]-g[0], g[3]-g[1]
	len2 := float32(dx*dx) + dy*dy
	if !finite32(dx) || !finite32(dy) || !finite32(len2) {
		return linearInfo{}
	}
	info := linearInfo{dx: dx, dy: dy, denom: max(len2, 0.0001), ok: true}
	if p.paint == scene.PaintLinear || p.paint == scene.PaintOklab {
		if len2 == 0 && (dx != 0 || dy != 0) {
			return linearInfo{}
		}
		info.allOpaque = p.c1[3] == 1 && p.c2[3] == 1
		return info
	}
	s := p.stops
	if len(s) == 0 {
		return linearInfo{}
	}
	info.allOpaque = true
	info.stopsSorted = true
	for i, st := range s {
		if !finite32(st.at) {
			return linearInfo{}
		}
		info.allOpaque = info.allOpaque && st.c[3] == 1
		if i > 0 && st.at < s[i-1].at {
			info.stopsSorted = false
		}
	}
	return info
}

// fullOpaqueGradient reports whether op is an unclipped, full-frame, opaque
// gradient fill that overwrites every pixel of a w×h target, allowing render
// to skip the initial clear pass.
func fullOpaqueGradient(op *scene.Op, stops []scene.Stop, w, h int) bool {
	if generalGradients || op.Kind != scene.OpFill || op.Transform.Set || (op.Opacity != 0 && op.Opacity != 1) ||
		op.BorderPaint || op.Radii != [4]float32{} || op.Border != [4]float32{} ||
		w <= 0 || h <= 0 || w > 1<<24 || h > 1<<24 || op.Rect != (scene.Rect{W: float32(w), H: float32(h)}) ||
		!finiteGradCoords(op.Gradient) {
		return false
	}
	switch op.Paint {
	case scene.PaintLinear, scene.PaintOklab:
		return op.Color.A == 255 && op.Color2.A == 255
	case scene.PaintLinearStops, scene.PaintLinearStopsOklab, scene.PaintRadial, scene.PaintRadialOklab, scene.PaintConic, scene.PaintConicOklab:
		src := opStops(op, stops)
		if len(src) == 0 {
			return false
		}
		for _, st := range src {
			if st.Color.A != 255 || !finite32(st.At) {
				return false
			}
		}
		return true
	}
	return false
}

func (r *renderer) horizGradPix(pt *painter, lin linearInfo, x0, x1 int) []byte {
	if r.grad == nil {
		r.grad = &gradScratch{}
	}
	nw := x1 - x0
	if cap(r.grad.pix) < 4*nw {
		r.grad.pix = make([]byte, 4*nw)
	}
	pix := r.grad.pix[:4*nw]
	pt.fillLinearOpaqueSpan(lin, pix, x0, x1, 0)
	return pix
}

func (r *renderer) horizGradCols(pt *painter, x0, x1 int) [][4]float32 {
	if r.grad == nil {
		r.grad = &gradScratch{}
	}
	nw := x1 - x0
	if cap(r.grad.cols) < nw {
		r.grad.cols = make([][4]float32, nw)
	}
	cols := r.grad.cols[:nw]
	for i := range cols {
		cols[i] = pt.at(float32(x0+i)+0.5, 0)
	}
	return cols
}

// fillPainted draws a non-solid OpFill (gradient or stripes), keeping the
// stack-allocated stop buffer and gradient span logic out of solid fills.
func (r *renderer) fillPainted(op *scene.Op) {
	opacity := op.Opacity
	if opacity == 0 {
		opacity = 1
	}
	radii := scene.Corners(op.Rect, op.Radii, op.Continuous)
	outer := newShape(op.Rect, radii)
	var stopBuf [scene.MaxStops]paintStop
	var pt, bpVal painter
	var bp *painter
	if op.BorderPaint {
		pt = painter{paint: scene.PaintSolid, c1: op.Color.Premul(opacity)}
		bpVal = newPainterInto(op, opacity, r.s.Stops, stopBuf[:0])
		bp = &bpVal
	} else {
		pt = newPainterInto(op, opacity, r.s.Stops, stopBuf[:0])
	}
	border := op.BorderColor.Premul(opacity)
	bw := op.Border
	if op.BorderColor.A == 0 {
		bw = [4]float32{}
	}
	hasBorder := scene.HasBorder(bw)
	inner := outer
	if hasBorder {
		inner = newShape(scene.InnerRadii(op.Rect, radii, bw))
	}
	hasFill, solid := pt.visible(), pt.solid()
	x0, y0, x1, y1 := r.pixelBounds(op.Rect)
	lin := linearInfoOf(&pt)
	linVert := hasFill && lin.ok && lin.dx == 0
	linHoriz := hasFill && lin.ok && lin.dx != 0 && lin.dy == 0 && x1-x0 > 0 && x1-x0 <= maxGradRowWidth
	var horizPix []byte
	var horizCols [][4]float32
	for y := y0; y < y1; y++ {
		row := r.dst.Pix[y*r.dst.Stride:]
		py := float32(y) + 0.5
		cl, ch := r.clipSolid(y)
		ol, oh := solidSpan(&outer, float32(y), float32(y+1))
		il, ih := ol, oh
		if hasBorder {
			il, ih = 0, 0
			if !inner.r.Empty() {
				il, ih = solidSpan(&inner, float32(y), float32(y+1))
			}
		}
		sl, sh := max(il, cl, x0), min(ih, ch, x1)
		var vertColor [4]float32
		if linVert {
			vertColor = pt.at(0, py)
		}
		spanDone := !hasFill || solid
		if sl < sh && hasFill {
			switch {
			case solid:
				blendSpan(row, sl, sh, pt.c1, 1)
			case linVert:
				blendFloatSpan(row, sl, sh, vertColor)
				spanDone = true
			case linHoriz && lin.allOpaque && (horizPix != nil || y1-y >= 2):
				if horizPix == nil {
					horizPix = r.horizGradPix(&pt, lin, x0, x1)
				}
				copy(row[4*sl:4*sh], horizPix[4*(sl-x0):4*(sh-x0)])
				spanDone = true
			case linHoriz && !lin.allOpaque && (horizCols != nil || y1-y >= 2):
				if horizCols == nil {
					horizCols = r.horizGradCols(&pt, x0, x1)
				}
				blendColorSpan(row, sl, sh, horizCols[sl-x0:sh-x0])
				spanDone = true
			case lin.ok && lin.allOpaque:
				pt.fillLinearOpaqueSpan(lin, row[4*sl:4*sh], sl, sh, py)
				spanDone = true
			}
		}
		for x := x0; x < x1; x++ {
			if x >= sl && x < sh {
				if spanDone {
					x = sh - 1
					continue
				}
				blend(row[4*x:4*x+4], pt.at(float32(x)+0.5, py), 1)
				continue
			}
			px := float32(x) + 0.5
			clipCov := float32(1)
			if x < cl || x >= ch {
				clipCov = r.clipCoverage(x, y)
				if clipCov == 0 {
					continue
				}
			}
			oc := float32(1)
			if x < ol || x >= oh {
				oc = coverage(&outer, px, py)
				if oc == 0 {
					continue
				}
			}
			p := row[4*x : 4*x+4]
			var fc [4]float32
			if hasFill {
				switch {
				case linVert:
					fc = vertColor
				case horizCols != nil:
					fc = horizCols[x-x0]
				case linHoriz && !lin.allOpaque && y1-y >= 2:
					horizCols = r.horizGradCols(&pt, x0, x1)
					fc = horizCols[x-x0]
				default:
					fc = pt.at(px, py)
				}
			}
			if !hasBorder {
				blend(p, fc, oc*clipCov)
				continue
			}
			ic := float32(0)
			if !inner.r.Empty() {
				ic = coverage(&inner, px, py)
			}
			bc := oc - ic
			if bc > 0 && op.Dashed {
				bc *= dash(op.Rect, bw, px, py)
			}
			var bcol [4]float32
			if bc > 0 {
				bcol = borderAt(bp, border, op.BorderColor, px, py)
			}
			blendFilled(p, fc, oc, bcol, max(bc, 0), clipCov)
		}
	}
}

// blendFloatSpan composites a constant premultiplied color over
// row[4*x0 : 4*x1] with coverage 1, matching blend bit for bit.
func blendFloatSpan(row []byte, x0, x1 int, c [4]float32) {
	a := c[3]
	if a <= 0 || x1 <= x0 {
		return
	}
	if a == 1 {
		blendSpan(row, x0, x1, c, 1)
		return
	}
	inv := 1 - a
	cr, cg, cb := c[0], c[1], c[2]
	run := row[4*x0 : 4*x1]
	if len(run) < 4 {
		return
	}
	lastIn := binary.LittleEndian.Uint32(run)
	lastOut := packBGRA(
		to8(cb+u8f[byte(lastIn)]*inv),
		to8(cg+u8f[byte(lastIn>>8)]*inv),
		to8(cr+u8f[byte(lastIn>>16)]*inv),
		to8(a+u8f[byte(lastIn>>24)]*inv),
	)
	binary.LittleEndian.PutUint32(run, lastOut)
	for run = run[4:]; len(run) >= 4; run = run[4:] {
		in := binary.LittleEndian.Uint32(run)
		if in != lastIn {
			lastIn = in
			lastOut = packBGRA(
				to8(cb+u8f[byte(in)]*inv),
				to8(cg+u8f[byte(in>>8)]*inv),
				to8(cr+u8f[byte(in>>16)]*inv),
				to8(a+u8f[byte(in>>24)]*inv),
			)
		}
		binary.LittleEndian.PutUint32(run, lastOut)
	}
}

// blendColorSpan composites per-pixel premultiplied colors cols over
// row[4*x0 : 4*x1] with coverage 1, matching blend bit for bit.
func blendColorSpan(row []byte, x0, x1 int, cols [][4]float32) {
	run := row[4*x0 : 4*x1]
	if len(run) < 4*len(cols) {
		return
	}
	for i, c := range cols {
		a := c[3]
		if a <= 0 {
			continue
		}
		p := run[4*i : 4*i+4 : 4*i+4]
		if a == 1 {
			p[0], p[1], p[2], p[3] = to8(c[2]), to8(c[1]), to8(c[0]), 255
			continue
		}
		inv := 1 - a
		p[0] = to8(c[2] + u8f[p[0]]*inv)
		p[1] = to8(c[1] + u8f[p[1]]*inv)
		p[2] = to8(c[0] + u8f[p[2]]*inv)
		p[3] = to8(a + u8f[p[3]]*inv)
	}
}

func (p *painter) stopIndex(lin linearInfo, t float32, si int) int {
	s := p.stops
	n := len(s)
	if !lin.stopsSorted {
		i := 1
		for i < n-1 && t >= s[i].at {
			i++
		}
		return i
	}
	if lin.dx >= 0 {
		for si < n-1 && t >= s[si].at {
			si++
		}
	} else {
		for si > 1 && t < s[si-1].at {
			si--
		}
	}
	return si
}

// fillLinearOpaqueSpan writes a fully opaque linear gradient directly into dst
// (representing device columns [x0, x1) at row center py) without reading
// destination bytes, matching blend(p, p.at(float32(x)+0.5, py), 1) bit for bit.
func (p *painter) fillLinearOpaqueSpan(lin linearInfo, dst []byte, x0, x1 int, py float32) {
	nPx := x1 - x0
	if nPx <= 0 {
		return
	}
	dst = dst[:4*nPx]
	gx0, dx, base, denom := p.g[0], lin.dx, float32((py-p.g[1])*lin.dy), lin.denom
	switch p.paint {
	case scene.PaintLinear:
		c1, c2 := p.c1, p.c2
		for i, off := 0, 0; i < nPx; i, off = i+1, off+4 {
			t := clamp01(((float32(x0+i)+0.5-gx0)*dx + base) / denom)
			u := 1 - t
			dst[off] = byte((c1[2]*u+float32(c2[2]*t))*255 + 0.5)
			dst[off+1] = byte((c1[1]*u+float32(c2[1]*t))*255 + 0.5)
			dst[off+2] = byte((c1[0]*u+float32(c2[0]*t))*255 + 0.5)
			dst[off+3] = 255
		}
	case scene.PaintOklab:
		lab1, lab2, tbl := p.lab1, p.lab2, ensureSRGBTable()
		for i, off := 0, 0; i < nPx; i, off = i+1, off+4 {
			t := clamp01(((float32(x0+i)+0.5-gx0)*dx + base) / denom)
			u := 1 - t
			r, g, b := fromOklabRGB(tbl, lab1[0]*u+float32(lab2[0]*t), lab1[1]*u+float32(lab2[1]*t), lab1[2]*u+float32(lab2[2]*t))
			dst[off], dst[off+1], dst[off+2], dst[off+3] = to8(b), to8(g), to8(r), 255
		}
	case scene.PaintLinearStops:
		s := p.stops
		n := len(s)
		if n == 0 {
			return
		}
		if n == 1 {
			blendSpan(dst, 0, nPx, s[0].c, 1)
			return
		}
		first, last := s[0], s[n-1]
		firstPx := [4]byte{to8(first.c[2]), to8(first.c[1]), to8(first.c[0]), 255}
		lastPx := [4]byte{to8(last.c[2]), to8(last.c[1]), to8(last.c[0]), 255}
		si := 1
		if dx < 0 {
			si = n - 1
		}
		a, b := &s[si-1], &s[si]
		span := max(b.at-a.at, 1e-6)
		for i, off := 0, 0; i < nPx; i, off = i+1, off+4 {
			t := ((float32(x0+i)+0.5-gx0)*dx + base) / denom
			if t <= first.at {
				dst[off], dst[off+1], dst[off+2], dst[off+3] = firstPx[0], firstPx[1], firstPx[2], 255
				continue
			}
			if t >= last.at {
				dst[off], dst[off+1], dst[off+2], dst[off+3] = lastPx[0], lastPx[1], lastPx[2], 255
				continue
			}
			if !lin.stopsSorted || (dx >= 0 && t >= b.at) || (dx < 0 && t < a.at) {
				si = p.stopIndex(lin, t, si)
				a, b = &s[si-1], &s[si]
				span = max(b.at-a.at, 1e-6)
			}
			k := clamp01((t - a.at) / span)
			u := 1 - k
			dst[off] = byte((a.c[2]*u+float32(b.c[2]*k))*255 + 0.5)
			dst[off+1] = byte((a.c[1]*u+float32(b.c[1]*k))*255 + 0.5)
			dst[off+2] = byte((a.c[0]*u+float32(b.c[0]*k))*255 + 0.5)
			dst[off+3] = 255
		}
	case scene.PaintLinearStopsOklab:
		s := p.stops
		n := len(s)
		if n == 0 {
			return
		}
		if n == 1 {
			blendSpan(dst, 0, nPx, s[0].c, 1)
			return
		}
		tbl := ensureSRGBTable()
		first, last := s[0], s[n-1]
		firstPx := [4]byte{to8(first.c[2]), to8(first.c[1]), to8(first.c[0]), 255}
		lastPx := [4]byte{to8(last.c[2]), to8(last.c[1]), to8(last.c[0]), 255}
		si := 1
		if dx < 0 {
			si = n - 1
		}
		a, b := &s[si-1], &s[si]
		span := max(b.at-a.at, 1e-6)
		for i, off := 0, 0; i < nPx; i, off = i+1, off+4 {
			t := ((float32(x0+i)+0.5-gx0)*dx + base) / denom
			if t <= first.at {
				dst[off], dst[off+1], dst[off+2], dst[off+3] = firstPx[0], firstPx[1], firstPx[2], 255
				continue
			}
			if t >= last.at {
				dst[off], dst[off+1], dst[off+2], dst[off+3] = lastPx[0], lastPx[1], lastPx[2], 255
				continue
			}
			if !lin.stopsSorted || (dx >= 0 && t >= b.at) || (dx < 0 && t < a.at) {
				si = p.stopIndex(lin, t, si)
				a, b = &s[si-1], &s[si]
				span = max(b.at-a.at, 1e-6)
			}
			k := clamp01((t - a.at) / span)
			u := 1 - k
			r, g, bl := fromOklabRGB(tbl, a.lab[0]*u+float32(b.lab[0]*k), a.lab[1]*u+float32(b.lab[1]*k), a.lab[2]*u+float32(b.lab[2]*k))
			dst[off], dst[off+1], dst[off+2], dst[off+3] = to8(bl), to8(g), to8(r), 255
		}
	}
}
