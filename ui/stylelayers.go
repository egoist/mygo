package ui

import "github.com/egoist/mygo/style"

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

// setLayer sets layer k of the app's style of id to s, which a given
// Style merges over, a bound one replaces, and returns the style of id
// it makes.
func (e *engine) setLayer(id nodeID, k int, s Style) uint32 {
	n := e.n(id)
	if n.styled != appLayers {
		if n.styled == appStatic && n.app != 0 {
			m := *e.styles.get(n.app)
			e.styles.merge(&m, &s)
			s = m
		}
		n.app = e.styles.intern(s)
		return e.composeStyle(id)
	}
	ls := e.ext[id].layers
	l := &ls[k]
	if old := uint32(*l); *l&layerBound == 0 && old != 0 {
		m := *e.styles.get(old)
		e.styles.merge(&m, &s)
		s = m
	}
	*l = *l&layerBound | uint64(e.styles.intern(s))
	var app Style
	for _, l := range ls {
		if uint32(l) != 0 {
			e.styles.merge(&app, e.styles.get(uint32(l)))
		}
	}
	n.app = e.styles.intern(app)
	return e.composeStyle(id)
}

// composeStyle returns the style of id: the app's merged over its
// base.
func (e *engine) composeStyle(id nodeID) uint32 {
	n := e.n(id)
	if n.app == 0 {
		return n.base
	}
	m := *e.styles.get(n.base)
	s := e.styles.get(n.app)
	if m.Grow != 0 && s.Grow == 0 {
		// The widget's own Grow gives way to a size the app sets.
		if s.Width != 0 {
			m.yieldGrow |= 1
		}
		if s.Height != 0 {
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
	if m.NoShrink && s.MinWidth != 0 {
		// And its NoShrink to a least width the app sets, as a
		// button's that keeps its label whole.
		m.NoShrink = false
	}
	e.styles.merge(&m, s)
	return e.styles.intern(m)
}
