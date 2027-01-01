//go:build darwin && !ios

package darwin

import (
	"math"

	"github.com/ebitengine/purego/objc"

	"github.com/egoist/mygo/internal/platform"
)

// nativeSize is the size a view of a native module takes by itself, as
// AppKit has it: its intrinsicContentSize, or what its constraints give it.
// Auto Layout lays such a view out in its pane: free along an axis the view
// shows at its own size, at most as large as its box where it is cut, and
// as large where it is stretched. So its pane lays out again as the view's
// own size changes (layout), which AppKit tells nobody otherwise.
type nativeSize struct {
	w, h float64 // 0 for none
	// cutW is the width HeightAt was last asked, and cutH its answer.
	cutW, cutH float64
	// left and top hold the view at the pane's corner; the others, at most
	// one active along each axis, bound its size. Retained.
	left, top, width, maxWidth, height, maxHeight id
	// busy says the layouts are ours; posted that check is to run.
	busy, posted bool
}

// sizedViews are the windows whose panes lay their views out, by the view:
// one another window takes leaves the first's constraints.
var sizedViews = map[id]*window{}

// Only apps with a view of a native module link these (EmbedView).
var (
	placeSized func(w *window, width, height float64)
	closeSized func(w *window)
)

func registerNativePaneClass() {
	if placeSized != nil {
		return
	}
	placeSized, closeSized = (*window).fit, (*window).unconstrain
	classDef("MyGoNativePane", "MyGoClipView", nil, []objc.MethodDef{
		method("layout", func(self id, cmd objc.SEL) {
			sendSuper(self, "MyGoNativePane", cmd)
			if w := clipWebView(self); w != nil {
				w.laidOut()
			}
		}),
	})
	// Above the surface, the clip view takes up more than the view it
	// shows: the pointer is the view's only where the placement says.
	classDef("MyGoNativeClip", "MyGoClipView", nil, []objc.MethodDef{
		method("hitTest:", func(self id, cmd objc.SEL, p NSPoint) id {
			if w := clipWebView(self); w != nil && w.above && w.host.surface != nil {
				s := w.host.surface
				at := msgPointFromView(s.view, sel("convertPoint:fromView:"), p, send(self, "superview"))
				if s.webViewAt(at.X, at.Y) != w {
					return 0
				}
			}
			return sendSuperPoint(self, "MyGoNativeClip", cmd, p)
		}),
	})
}

// NaturalSize returns the size the view takes by itself
// (platform.SizedWebView).
func (w *window) NaturalSize() (float64, float64) {
	if !w.foreign || w.closed {
		return 0, 0
	}
	withPool(func() {
		if send(w.web, "superview") != w.pane {
			return // another window's, as it was
		}
		w.measure()
		b := msgRect(w.pane, sel("bounds")).Size
		w.fit(b.Width, b.Height)
	})
	return w.size.w, w.size.h
}

// HeightAt returns the height the view takes width wide
// (platform.SizedWebView).
func (w *window) HeightAt(width float64) float64 {
	s := &w.size
	if !w.foreign || w.closed || s.h <= 0 || width <= 0 {
		return s.h
	}
	withPool(func() {
		if send(w.web, "superview") != w.pane {
			return
		}
		s.cutW, s.cutH = width, w.heightAt(width)
		b := msgRect(w.pane, sel("bounds")).Size
		w.fit(b.Width, b.Height)
	})
	return s.cutH
}

// measure finds the size the view takes by itself.
func (w *window) measure() {
	s := &w.size
	own := msgSize(w.web, sel("intrinsicContentSize"))
	if own.Width <= 0 && own.Height <= 0 {
		own = msgSize(w.web, sel("fittingSize"))
	}
	s.w, s.h = 0, 0
	if own.Width <= 0 && own.Height <= 0 {
		w.unconstrain()
		return
	}
	w.constrain()
	b := msgRect(w.pane, sel("bounds")).Size
	bw, bh := b.Width, b.Height
	if own.Width > 0 {
		bw = free
	}
	if own.Height > 0 {
		bh = free
	}
	f := w.layOut(bw, bh)
	if own.Width > 0 {
		s.w = f.Width
	}
	if own.Height > 0 {
		s.h = f.Height
	}
}

func (w *window) heightAt(width float64) float64 {
	w.constrain()
	return w.layOut(-width, free).Height
}

// free is a bound of an axis that has none, and a negative one the most the
// view may take.
const free = 0

// layOut lays the view out bounded by width and height, and returns its
// size.
func (w *window) layOut(width, height float64) NSSize {
	s := &w.size
	in := msgRect(w.web, sel("alignmentRectInsets")) // top, left, bottom, right
	msgSetFloat(s.top, sel("setConstant:"), in.Origin.X)
	msgSetFloat(s.left, sel("setConstant:"), in.Origin.Y)
	bound := func(v, insets float64, exact, most id) {
		e, m := exact, most
		if v < 0 {
			e, m = most, exact
		}
		send(m, "setActive:", 0)
		if v == free {
			send(e, "setActive:", 0)
			return
		}
		msgSetFloat(e, sel("setConstant:"), max(math.Abs(v)-insets, 0))
		send(e, "setActive:", 1)
	}
	s.busy = true
	bound(width, in.Origin.Y+in.Size.Height, s.width, s.maxWidth)
	bound(height, in.Origin.X+in.Size.Width, s.height, s.maxHeight)
	send(w.pane, "layoutSubtreeIfNeeded")
	s.busy = false
	return msgRect(w.web, sel("frame")).Size
}

// fit lays the view out in its box, width by height.
func (w *window) fit(width, height float64) {
	s := &w.size
	if s.w <= 0 && s.h <= 0 {
		msgSetRect(w.web, sel("setFrame:"), NSRect{Size: NSSize{width, height}})
		return
	}
	w.constrain()
	bw, bh := width, height
	switch {
	case s.w <= 0:
	case math.Abs(width-s.w) < 1:
		bw = free
	case width < s.w:
		bw = -width
	}
	// Cut, it is as high as its lines, if the content gives it that.
	own, narrow := s.h, s.w > 0 && width < s.w-1
	if narrow {
		own = 0
		if math.Abs(width-s.cutW) < 1 {
			own = s.cutH
		}
	}
	switch {
	case s.h <= 0:
	case math.Abs(height-own) < 1:
		bh = free
		if narrow && own > s.h+1 {
			// Lines fill the width, for those centered or at its end: fewer
			// tell by their height.
			bw = width
		}
	case height < max(own, s.h)+1:
		bh = -height
	}
	w.layOut(bw, bh)
}

// constrain has Auto Layout lay the view out in the pane.
func (w *window) constrain() {
	s := &w.size
	if s.left != 0 && sizedViews[w.web] == w && sendBool(s.left, "isActive") {
		return
	}
	w.unconstrain()
	if o := sizedViews[w.web]; o != nil {
		o.unconstrain()
	}
	sizedViews[w.web] = w
	send(w.web, "setTranslatesAutoresizingMaskIntoConstraints:", 0)
	at := func(anchor string) id {
		c := retain(send(send(w.web, anchor), "constraintEqualToAnchor:", uintptr(send(w.pane, anchor))))
		send(c, "setActive:", 1)
		return c
	}
	s.left, s.top = at("leftAnchor"), at("topAnchor")
	bound := func(anchor, selector string) id { return retain(msgFloatID(send(w.web, anchor), sel(selector), 0)) }
	s.width, s.maxWidth = bound("widthAnchor", "constraintEqualToConstant:"), bound("widthAnchor", "constraintLessThanOrEqualToConstant:")
	s.height, s.maxHeight = bound("heightAnchor", "constraintEqualToConstant:"), bound("heightAnchor", "constraintLessThanOrEqualToConstant:")
}

// unconstrain leaves the view to its frame again.
func (w *window) unconstrain() {
	s := &w.size
	if s.left == 0 {
		return
	}
	for _, c := range []*id{&s.left, &s.top, &s.width, &s.maxWidth, &s.height, &s.maxHeight} {
		send(*c, "setActive:", 0)
		release(*c)
		*c = 0
	}
	if sizedViews[w.web] == w {
		delete(sizedViews, w.web)
		send(w.web, "setTranslatesAutoresizingMaskIntoConstraints:", 1)
	}
}

// laidOut hears that AppKit laid the pane out, maybe as the view's own size
// changed, which it finds out after: measuring lays it out.
func (w *window) laidOut() {
	s := &w.size
	if s.busy || s.posted || w.closed {
		return
	}
	s.posted = true
	w.b.post(func() {
		s.posted = false
		if !w.closed {
			withPool(w.checkSize)
		}
	})
}

// checkSize tells the content when the size the view takes by itself
// changed, or its height at the width the content gives it.
func (w *window) checkSize() {
	s := &w.size
	if send(w.web, "superview") != w.pane {
		return
	}
	oldW, oldH, oldCut := s.w, s.h, s.cutH
	w.measure()
	if s.cutW > 0 && s.h > 0 {
		s.cutH = w.heightAt(s.cutW)
	}
	b := msgRect(w.pane, sel("bounds")).Size
	w.fit(b.Width, b.Height)
	if (s.w != oldW || s.h != oldH || s.cutH != oldCut) && w.host.surface != nil && !w.host.closed {
		w.host.surface.send(platform.SurfaceEvent{Kind: platform.WebViewResize, WebView: w})
	}
}
