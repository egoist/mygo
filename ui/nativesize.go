package ui

import (
	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/style"
)

// sizedView is the widget of an element showing a view of the platform
// with a size of its own, as a button (platform.SizedWebView): the element
// takes it where the app gives it none.
type sizedView struct {
	*webElem
	v *platformView
}

// contentKeeper is a contentMeasurer whose content keeps its width where
// room is short, rather than shrink to none.
type contentKeeper interface{ keepsWidth() }

func (s *sizedView) keepsWidth() {}

func (s *sizedView) measureContent(maxW, maxH float32) (float32, float32) {
	v := s.v
	if v.w <= maxW || v.h <= 0 || maxW <= 0 {
		return min(v.w, max(maxW, 0)), v.h
	}
	return maxW, v.heightAt(maxW)
}

// webElemOf returns the element showing a web view or a view of the
// platform whose widget w is, or nil.
func webElemOf(w any) *webElem {
	switch w := w.(type) {
	case *webElem:
		return w
	case *sizedView:
		return w.webElem
	}
	return nil
}

// measure asks the view the size it takes by itself.
func (p *platformView) measure(h webHost) {
	p.w, p.h, p.heights = 0, 0, nil
	if s, ok := p.embed(h).(platform.SizedWebView); ok {
		w, h := s.NaturalSize()
		p.w, p.h = float32(w), float32(h)
	}
}

// heightAt returns the height of the view w wide, which it asks the view,
// on another thread on phones, once for each width.
func (p *platformView) heightAt(w float32) float32 {
	if h, ok := p.heights[w]; ok {
		return h
	}
	s, ok := p.n.(platform.SizedWebView)
	if !ok {
		return p.h
	}
	// A window being resized asks at each width it goes through.
	if p.heights == nil || len(p.heights) >= 16 {
		p.heights = map[float32]float32{}
	}
	h := float32(s.HeightAt(float64(w)))
	p.heights[w] = h
	return h
}

// stretches reports whether an element showing the view in parent
// stretches across it, over the parent's Align, as the view has no size of
// its own there.
func (p *platformView) stretches(e *engine, parent nodeID) bool {
	for e.n(parent).kind == kindGroup && e.n(parent).parent != 0 {
		parent = e.n(parent).parent // what a Show or an Each makes lays out in what they are in
	}
	switch s := e.style(parent); {
	case s.isGrid() || s.Direction == style.Stacked:
		return p.w <= 0 || p.h <= 0
	case s.Direction == style.Horizontal:
		return p.h <= 0
	}
	return p.w <= 0
}

// sized has we's element take the size of the view it shows, or none when
// it has none.
func (w *webViews) sized(we *webElem) {
	p, ok := we.v.(*platformView)
	if !ok {
		return
	}
	x := w.e.x(we.id)
	if p.w > 0 || p.h > 0 {
		x.widget = &sizedView{we, p}
	} else {
		x.widget = we
	}
}

// resized lays out the elements showing a view whose own size changed.
func (w *webViews) resized(ev platform.SurfaceEvent) bool {
	h, ok := w.e.host.(webHost)
	if !ok {
		return false
	}
	for _, p := range w.views {
		if p.n == nil || p.n != ev.WebView || p.gone {
			continue
		}
		p.measure(h)
		for _, we := range w.elems {
			if we.v == NativeWebView(p) && w.e.alive(we.id, we.gen) {
				w.sized(we)
				w.e.mark(we.id, dirtyLayout|dirtyPaint)
			}
		}
	}
	return false
}
