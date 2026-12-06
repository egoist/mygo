package ui

import (
	sa "github.com/egoist/mygo/internal/styleattr"
	"github.com/egoist/mygo/style"
)

// What the app's style of a node is made of (node.styled).
const (
	// appNone: no Style call.
	appNone uint8 = iota
	// appStatic and appBound: one layer, node.app, a Style given, or
	// one a binding redoes.
	appStatic
	appBound
	// appLayers: more than one, in x.layers, node.app their merge.
	appLayers
)

// A layer of the app's style (x.layers) is the id of what a Style call
// gave, with layerBound set where a binding redoes it.
const layerBound = 1 << 32

// addLayer returns the index of the layer of the app's style of id that a
// Style call sets, bound for one a binding redoes. A Style given after
// one given merges into its layer, so that an app setting a style again
// and again, as from a handler, adds no layers.
func (e *engine) addLayer(id nodeID, bound bool) int {
	n := e.n(id)
	switch n.styled {
	case appNone:
		n.styled = appStatic
		if bound {
			n.styled = appBound
		}
		return 0
	case appStatic, appBound:
		if n.styled == appStatic && !bound {
			return 0
		}
		first := uint64(n.app)
		if n.styled == appBound {
			first |= layerBound
		}
		e.x(id).layers = []uint64{first, styleLayer(bound)}
		n.styled = appLayers
		return 1
	}
	x := e.x(id)
	if k := len(x.layers) - 1; !bound && x.layers[k]&layerBound == 0 {
		return k
	}
	x.layers = append(x.layers, styleLayer(bound))
	return len(x.layers) - 1
}

// styleLayer returns a new layer, bound or given.
func styleLayer(bound bool) uint64 {
	if bound {
		return layerBound
	}
	return 0
}

// setLayer sets layer k of the app's style of id to the style v, which a
// given Style merges over, a bound one replaces, and returns the style of
// id it makes.
func (e *engine) setLayer(id nodeID, k int, v uint32) uint32 {
	n := e.n(id)
	t := &e.styles
	if n.styled != appLayers {
		if n.styled == appStatic && n.app != 0 {
			n.app = t.merged(n.app, v)
		} else {
			n.app = v
		}
		return e.composeStyle(id)
	}
	ls := e.ext[id].layers
	l := &ls[k]
	if old := uint32(*l); *l&layerBound == 0 && old != 0 {
		v = t.merged(old, v)
	}
	*l = *l&layerBound | uint64(v)
	var app uint32
	for _, l := range ls {
		if uint32(l) != 0 {
			app = t.merged(app, uint32(l))
		}
	}
	n.app = app
	return e.composeStyle(id)
}

// composeStyle returns the style of id: the app's merged over its
// base.
func (e *engine) composeStyle(id nodeID) uint32 {
	n := e.n(id)
	f := e.theme.Space(1) / 4
	if n.app == 0 && (f == 1 || id == e.root) {
		return n.base
	}
	if id == e.root {
		return e.compose(n.base, n.app, 1)
	}
	if n.base == 0 && f == 1 {
		// Over no style of its own, at the default spacing, the app's
		// is its style (TestComposeOverNothing): nothing to merge, nor
		// another style to make, as a Dynamic's changes each frame.
		return n.app
	}
	t := &e.styles
	if f != t.composedAt {
		for i := range t.pairs {
			if t.pairs[i].op == pairCompose {
				t.pairs[i] = stylePair{}
			}
		}
		t.composedAt = f
	}
	p := t.pair(n.base, n.app, pairCompose)
	if p.id == 0 {
		p.id = e.compose(n.base, n.app, f) + 1
	}
	return p.id - 1
}

// compose returns the style of app merged over base, base's metrics
// scaled by f.
func (e *engine) compose(base, app uint32, f float32) uint32 {
	m := *e.styles.get(base)
	if f != 1 && !m.natural {
		// A widget's metrics are made for the default Spacing of 4, and
		// follow the theme's, as an app's elements sized with Space do;
		// the root's padding is the window's insets.
		m.spaced(f)
	}
	if app == 0 {
		return e.styles.internp(&m)
	}
	s := e.styles.get(app)
	if m.Grow != 0 && !s.has(sa.UGrow) {
		// The widget's own Grow gives way to a size the app sets.
		if s.has(sa.UWidth) {
			m.yieldGrow |= 1
		}
		if s.has(sa.UHeight) {
			m.yieldGrow |= 2
		}
	}
	if m.natural && s.Position == style.Absolute && s.Attach == 0 {
		// The size of an Image's picture gives way to insets on both
		// sides of an axis, as a box's auto size does: placed with all
		// four, it fills between them, fitted as its Fit says.
		if s.Width == 0 && (s.Left != 0 || s.Start != 0) && (s.Right != 0 || s.End != 0) {
			m.Width = 0
		}
		if s.Height == 0 && s.Top != 0 && s.Bottom != 0 {
			m.Height = 0
		}
	}
	if m.NoShrink && s.has(sa.UMinWidth) {
		// And its NoShrink to a least width the app sets, as a
		// button's that keeps its label whole.
		m.NoShrink = false
	}
	e.styles.merge(&m, s)
	return e.styles.internp(&m)
}

// spaced scales the room the style sets in DIPs by f: its padding,
// margins (but automatic ones), gaps, and its sizes and their bounds.
func (s *cstyle) spaced(f float32) {
	for _, ed := range [2]*style.Edges{&s.Padding, &s.Margin} {
		for _, v := range [4]*float32{&ed.Top, &ed.Right, &ed.Bottom, &ed.Left} {
			if !style.IsAutoMargin(*v) {
				*v *= f
			}
		}
	}
	s.Gap, s.GapX, s.GapY = s.Gap*f, s.GapX*f, s.GapY*f
	for _, l := range [6]*style.Length{&s.Width, &s.Height, &s.MinWidth, &s.MinHeight, &s.MaxWidth, &s.MaxHeight} {
		if *l > 0 { // DIPs, not a percentage, Auto or Px(0)
			*l *= style.Length(f)
		}
	}
}

// restyleAll composes every element's style again, as the theme's
// Spacing changes the widgets' metrics.
func (e *engine) restyleAll() {
	for i := 1; i < len(e.nodes); i++ {
		if e.nodes[i].flags&flagRemoved == 0 && e.nodes[i].base != 0 {
			e.setStyle(nodeID(i), e.composeStyle(nodeID(i)))
		}
	}
}
