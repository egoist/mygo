package ui

import (
	"math"

	"github.com/egoist/mygo/internal/scene"
)

// Effect draws an element from what it renders, as SwiftUI's colorEffect,
// distortionEffect and layerEffect do: package ui/shader's effects
// (shader.Effect), which change each pixel's color, move the pixels, or
// read the content anywhere. The element and its children render into a
// bitmap, which the effect then draws over the element's box, in its
// place. Hit testing, focus and accessibility do not change: only what
// shows.
type Effect interface {
	// EffectMargin returns how far beyond the element's box, in DIPs
	// across and down, the effect reads its content: the content renders
	// that much around the box, as shadows painted beyond it, and reads as
	// transparent further away.
	EffectMargin() Point
	// PaintEffect paints the element, its box in DIPs, from content, the
	// element and its children rendered with p's scale, the box and the
	// margin around it: inset is where the box's corner lies in content,
	// in its pixels.
	PaintEffect(p *Painter, box Rect, content *Bitmap, inset Point)
}

// Effect draws the element, with its children, through fx, an effect of
// package ui/shader, in place of drawing it as it is; nil draws it as it
// is:
//
//	ui.Text(c, "Wavy").Effect(wave.Effect(shader.Options{
//		Uniforms:        map[string]any{"Time": t},
//		MaxSampleOffset: ui.Point{Y: 8},
//	}))
//
// What the element renders, with its children, shadows and what its Draw
// callbacks paint, renders into a bitmap of the GPU, the size of its box
// and the effect's margin (Effect.EffectMargin) around it, every frame
// the element paints, which the effect then draws over the box and the
// margin, transformed, clipped and faded as the element would be. Web views
// inside the element do not show through an effect.
func (e *node) Effect(fx Effect) *node { e.effect = fx; return e }

// maxEffectLayer is the largest side of an effect's bitmap, in pixels,
// which every GPU renderer's textures allow.
const maxEffectLayer = 8192

// effectLayerStep is the multiple of pixels an effect's bitmap is made
// in, as Chromium makes the textures of its render passes: one made a
// little larger than the content holds it as the element's edges cross
// pixels on the way of an animation, or as its text grows, rather than a
// texture made for each size. A bitmap two steps larger than the content
// is made smaller again.
const effectLayerStep = 64

// layerSide is the side of an effect's bitmap holding n pixels: n rounded
// up to a step.
func layerSide(n int) int {
	return min((n+effectLayerStep-1)/effectLayerStep*effectLayerStep, maxEffectLayer)
}

// paintEffect paints e through its effect, or blurred (Blur), and reports
// whether it did: e's subtree rendered into its state's canvas, then the
// effect over its box, or the canvas blurred. It paints nothing of e
// outside p's clip.
func (p *Painter) paintEffect(e *node) bool {
	if e.effect == nil && e.blur <= 0 && e.cache == nil || e.effecting {
		return false
	}
	// A blur reaches 3 sigma: as far as it shows.
	m := Point{3 * e.blur, 3 * e.blur}
	if e.effect != nil {
		m = e.effect.EffectMargin()
	}
	m.X, m.Y = max(m.X, 0), max(m.Y, 0)
	grown := func(r Rect) Rect { return Rect{r.X - m.X, r.Y - m.Y, r.W + 2*m.X, r.H + 2*m.Y} }
	box := Rect{e.x, e.y, e.w, e.h}
	// What the layer holds: the box for an effect, which draws over it;
	// for a blur or a Cache, what the element paints, as far as it
	// painted the last time too (inkArea), blurred as far as the blur
	// shows.
	content, view := box, Rect{}
	if e.effect == nil {
		// Out of view, but for what the blur brings into it, nothing
		// shows; but a kept layer holds what it holds wherever it shows,
		// so as not to be drawn again as it moves.
		view = grown(p.clipIn(e))
		if e.cache != nil {
			content, view = e.cache.area(e), everywhere
		}
		content = p.inkArea(e, content)
	}
	from := grown(content)
	if box.W <= 0 || box.H <= 0 || !p.visible(from, 4) {
		return true
	}
	if e.effect == nil && p.opacity*e.fade() <= 0.001 {
		return true // faded out
	}
	s := p.scale
	// A kept layer alone renders at the scale its transform shows it at
	// (layerScale), ls pixels a DIP; an effect's and a blur's at the
	// window's.
	q, still := float32(1), false
	if e.cache != nil {
		q, still = p.layerScale(e, from)
	}
	ls := s * q
	var cv *Canvas
	var x0, y0 float32
	var w, h int
	for again := false; ; again = true {
		if cv, x0, y0, w, h = p.layer(e, from, ls); cv == nil {
			return false // too large to render apart: as it is
		}
		render := layerPaint(e, -x0/ls, -y0/ls, p.lifting, view)
		if e.cache != nil {
			e.cache.draw(cv, p, ls, w, h, render)
		} else {
			cv.drawPart(p, s, w, h, render)
		}
		if e.effect != nil || again {
			break
		}
		// What it painted beyond the layer, as a shadow or a blur inside
		// it, which the layer cut: drawn again, holding it.
		more := grown(inkUnion(content, p.keepInk(e, cv, x0, y0, ls)))
		if layerHolds(x0, y0, w, h, ls, more) {
			break
		}
		from = more
	}
	if e.effect != nil {
		// The content is the bitmap's top left w×h pixels: the effect
		// draws over those, and reads it transparent beyond.
		e.effect.PaintEffect(p, box, cv.region(w, h), Point{box.X*s - x0, box.Y*s - y0})
		return true
	}
	if e.blurMask != nil && e.blur > 0 {
		p.layerGradedBlur(e, cv, x0, y0, w, h, p.opacity*e.fade(), e.blur*s, *e.blurMask)
		return true
	}
	// The canvas, blurred unless kept alone, in its pixels, where it was
	// drawn from, faded with e's opacity as one image (paintGroup).
	p.layerOp(cv, x0, y0, w, h, p.opacity*e.fade(), e.blur*s, q, still)
	return true
}

// gradedBlurLevels is how many blurs a graded blur blends: the sharp
// content, then 3/4, 1/2 and 1/4 of its sigma, each drawn where the mask is
// more opaque than the one before, so one cross-fades into the next.
const gradedBlurLevels = 4

// layerGradedBlur draws e's layer as GradedBlur asks: the content into a
// second canvas once per blur level, each level masked to the part of g
// where its blur shows, then that canvas once, with e's opacity and mask.
//
// The levels composite into a canvas of their own rather than onto p, so
// that the element's fade and mask apply to the result once: drawn one by
// one onto p, each would fade what is under it again, and a translucent
// window would show the content's edges through a haze of them.
func (p *Painter) layerGradedBlur(e *node, cv *Canvas, x0, y0 float32, w, h int, opacity, blur float32, g LinearGradient) {
	s := p.scale
	dst := e.st.blurLayer
	switch {
	case dst == nil:
		dst = NewCanvas(layerSide(w), layerSide(h))
		e.st.blurLayer = dst
	case dst.img.W < w || dst.img.H < h || dst.img.W-w >= 2*effectLayerStep || dst.img.H-h >= 2*effectLayerStep:
		dst.resize(layerSide(w), layerSide(h))
	}
	dst.img.Transient = true
	// The element's box in the layer's space, where the mask's line runs.
	box := Rect{X: e.x - x0/s, Y: e.y - y0/s, W: e.w, H: e.h}
	dst.drawPart(p, s, w, h, func(cp *Painter) {
		cp.layerOp(cv, 0, 0, w, h, 1, 0, 1, false)
		for i := 1; i < gradedBlurLevels; i++ {
			t := float32(i) / float32(gradedBlurLevels-1)
			op := scene.Op{Kind: scene.OpPushClip, Rect: cp.snap(box)}
			cp.gradient(&op, blurBand(g, t))
			cp.add(op)
			cp.layerOp(cv, 0, 0, w, h, 1, blur*t, 1, false)
			cp.add(scene.Op{Kind: scene.OpPopClip})
		}
	})
	p.layerOp(dst, x0, y0, w, h, opacity, 0, 1, false)
}

// blurBand returns g with its alpha made the band where t of a graded
// blur's sigma shows: none below the band, all above it, blended across
// it, as a step of the blur that the levels cross-fade over.
func blurBand(g LinearGradient, t float32) LinearGradient {
	a0, a1 := float32(g.From.A)/255, float32(g.To.A)/255
	start, end := g.Start, g.End
	if start == 0 && end == 0 {
		end = 1
	}
	d := float32(0.5) / float32(gradedBlurLevels-1)
	band := LinearGradient{Angle: g.Angle}
	if a1 == a0 {
		// The mask is one alpha: the blur is not graded.
		band.Start, band.End = 0, 0
		if a0 >= t {
			band.From, band.To = RGB(0, 0, 0), RGB(0, 0, 0)
		} else {
			band.From, band.To = Transparent, Transparent
		}
		return band
	}
	pos := func(want float32) float32 {
		u := (want - a0) / (a1 - a0)
		u = min(max(u, 0), 1)
		return start + u*(end-start)
	}
	// Where the mask's alpha falls to lo and rises to hi: the band shows
	// t of the blur between them, its ends in whichever order they lie
	// along the mask's line.
	lo, hi := pos(t-d), pos(t+d)
	if lo < hi {
		band.From, band.To = Transparent, RGB(0, 0, 0)
		band.Start, band.End = lo, hi
	} else {
		band.From, band.To = RGB(0, 0, 0), Transparent
		band.Start, band.End = hi, lo
	}
	return band
}

// layer returns e's state's canvas, made or resized to hold the pixels
// of from, an area of e's own space, on the grid of s pixels a DIP: their
// corner and their size, or a nil canvas when too large to render apart.
func (p *Painter) layer(e *node, from Rect, s float32) (cv *Canvas, x0, y0 float32, w, h int) {
	x0 = float32(math.Floor(float64(from.X * s)))
	y0 = float32(math.Floor(float64(from.Y * s)))
	x1 := float32(math.Ceil(float64((from.X + from.W) * s)))
	y1 := float32(math.Ceil(float64((from.Y + from.H) * s)))
	w, h = int(x1-x0), int(y1-y0)
	if w <= 0 || h <= 0 || w > maxEffectLayer || h > maxEffectLayer {
		return nil, 0, 0, 0, 0
	}
	cv = e.st.effectLayer
	switch {
	case cv == nil:
		cv = NewCanvas(layerSide(w), layerSide(h))
		e.st.effectLayer = cv
	case cv.img.W < w || cv.img.H < h || cv.img.W-w >= 2*effectLayerStep || cv.img.H-h >= 2*effectLayerStep:
		cv.resize(layerSide(w), layerSide(h))
	}
	// Drawn anew whenever it shows, unless kept (Cache).
	cv.img.Transient = e.cache == nil
	return cv, x0, y0, w, h
}

// layerPaint returns what paints e's subtree into its layer, moved by dx,
// dy to the layer's corner, with lifting the element flying that the
// painter paints (Painter.lifting), as it paints e in its place. Unless
// empty, view is the area of e's own space that may show, out of which it
// leaves things out rather than out of the layer: what it paints beyond
// the layer then tells how large the layer has to be (keepInk).
func layerPaint(e *node, dx, dy float32, lifting *node, view Rect) func(cp *Painter) {
	world := e.world
	return func(cp *Painter) {
		e.effecting = true
		cp.lifting = lifting
		if view.W > 0 && view.H > 0 {
			cp.clip = Rect{view.X + dx, view.Y + dy, view.W, view.H}
		}
		// The subtree in e's own space, moved to the bitmap's corner:
		// positions shift, and the transforms of those transformed are
		// rebased into the layer's space, losing e's own if it has one,
		// as a layer of e's content.
		shift(e, dx, dy)
		unworld(e, world, dx, dy)
		cp.element(e)
		restoreVisual(e)
		shift(e, -dx, -dy)
		e.effecting = false
	}
}

// layerOp paints the top left w×h pixels of cv where they were drawn from,
// at x0, y0 pixels, with opacity and blurred by blur pixels. Its pixels
// are q times the painter's (layerScale): drawn q times smaller under the
// painter's transform, or, still, and then only moved, on whole pixels.
func (p *Painter) layerOp(cv *Canvas, x0, y0 float32, w, h int, opacity, blur, q float32, still bool) {
	s := p.scale
	if q != 1 {
		p.scaledLayerOp(scene.Op{Kind: scene.OpImage, Rect: scene.Rect{X: x0, Y: y0, W: float32(w), H: float32(h)}, Image: cv.img,
			Src: scene.Rect{W: float32(w), H: float32(h)}, Opacity: opacity, Blur: blur}, q, still)
		return
	}
	area := Rect{X: x0 / s, Y: y0 / s, W: float32(w) / s, H: float32(h) / s}
	rect := p.snap(area)
	if p.transform.Set {
		rect = scene.Rect{X: x0, Y: y0, W: float32(w), H: float32(h)}
	}
	p.add(scene.Op{Kind: scene.OpImage, Rect: rect, Image: cv.img, Src: scene.Rect{W: float32(w), H: float32(h)}, Opacity: opacity, Blur: blur})
}

// unworld takes off the transform w of e's subtree, laid out as it moved
// by (dx, dy): each one's maps its layout, moved, as w's inverse does
// what it mapped before, so that e itself draws untransformed. An unset w
// is the identity: the transforms are only conjugated by the shift.
func unworld(e *node, w scene.Affine, dx, dy float32) {
	inv, ok := w.Inverse()
	if !ok {
		return
	}
	pre, post := scene.Translation(dx, dy).Mul(inv), scene.Translation(-dx, -dy)
	var walk func(n *node)
	walk = func(n *node) {
		if n.world.Set {
			m := pre.Mul(n.world).Mul(post)
			if nearIdentity(m) {
				m = scene.Affine{}
			}
			n.world = m
		}
		for ch := n.first; ch != nil; ch = ch.next {
			walk(ch)
		}
	}
	walk(e)
}

// nearIdentity reports whether m is the identity within rounding, as
// undoing a transform leaves it.
func nearIdentity(m scene.Affine) bool {
	const eps = 1e-4
	near := func(a, b float32) bool { return abs32(a-b) < eps }
	return near(m.A, 1) && near(m.B, 0) && near(m.C, 0) && near(m.D, 1) && near(m.X, 0) && near(m.Y, 0) && near(m.G, 0) && near(m.H, 0)
}
