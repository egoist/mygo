//go:build linux && !android && (amd64 || arm64)

package linux

import (
	"math"
	"strconv"
)

// GdkToplevelState's tiled edges: a window tiled at any of them is square,
// as the others GTK marks tiled.
const stateTiledEdges = stateTiled | 1<<8 | 1<<10 | 1<<12 | 1<<14

// roundsCorners reports whether the backend rounds the window's corners
// itself, at its CornerRadius: an opaque window without the window
// manager's decorations (a frameless one, or one with a hidden title bar),
// which X11's window managers and Wayland's compositors leave square, or
// whose corners GTK's decorations round at the theme's radius, the top
// ones alone. A transparent window's content draws its own shape
// (contentCorners in package mygo); a flyout has corners of its own.
func (w *window) roundsCorners() bool {
	o := w.opts
	return o.CornerRadius > 0 && w.undecorated() && !o.Transparent && o.Flyout == nil && !w.popover
}

// initCorners rounds the window's corners with a style class of its
// radius: GtkWindow clips what it draws, its content's too, to its
// border-radius, and picks no widget outside it, as it does with its own
// decorations; GTK's decorations draw their shadow around the same corners.
// The rule leaves a maximized, full-screen or tiled window square, as GTK's
// theme does its own corners. GTK before 4.16 makes the surface's opaque
// region of the window's background, its corners left out only for its own
// decorations: the rule clears the background of a window there, which its
// content covers, so that a compositor that trusts the region does not
// fill the corners.
func (w *window) initCorners() {
	r := strconv.Itoa(w.opts.CornerRadius)
	w.cornerClass = "mygo-corners-" + r
	const square = ":not(.maximized):not(.fullscreen):not(.tiled):not(.tiled-top):not(.tiled-right):not(.tiled-bottom):not(.tiled-left)"
	background := ""
	if gtkMinor < 16 {
		background = " background: none;"
	}
	styleOnce("window." + w.cornerClass + square + " { border-radius: " + r + "px;" + background + " }")
	if !cornersWatched {
		// A window manager on X11 may start compositing or stop.
		cornersWatched = true
		b := w.b
		connectInt(gdkDisplayGetDefault(), "notify::composited", func(int32) {
			for _, w := range b.windows {
				if w.cornerClass != "" {
					w.applyCorners()
					w.applyInputShape()
				}
			}
		})
	}
	shapeCorners = (*window).shapeCorners
	w.applyCorners()
}

// cornersWatched tells that the display's compositing is watched.
var cornersWatched bool

// cornersShow reports whether rounded corners show: the display composites
// windows with an alpha channel, always on Wayland, and on X11 with a
// compositing manager. Without one, X draws the corners' clear pixels
// black, and the window stays square.
func cornersShow() bool {
	d := gdkDisplayGetDefault()
	return gdkDisplayIsComposited(d) && gdkDisplayIsRGBA(d)
}

// applyCorners gives the window its corners' style class while they show.
func (w *window) applyCorners() {
	if cornersShow() {
		gtkWidgetAddCSSClass(w.win, cs(w.cornerClass))
	} else {
		gtkWidgetRemoveCSSClass(w.win, cs(w.cornerClass))
	}
}

// CornerRadius is the window's CornerRadius while the backend rounds its
// corners (roundsCorners) and they show, but for a window maximized, in
// full screen or tiled, which is square. Other windows' corners are the
// window manager's, whose radius GTK does not tell: 0.
func (w *window) CornerRadius() float64 {
	if w.cornerClass == "" || w.state&(stateMaximized|stateFullscreen|stateTiledEdges) != 0 || !cornersShow() {
		return 0
	}
	return float64(w.opts.CornerRadius)
}

// shapeCorners is (*window).shapeCorners once a window's corners are
// rounded, for applyInputShape, which every app has, to call.
var shapeCorners func(w *window, surface ptr)

// shapeCorners gives the GdkSurface of a window whose corners the backend
// rounds, which GTK does not decorate, the input region of the window
// without the pixels outside its corners, which draw nothing: a press
// there goes to what is beneath, as it would were the window not there,
// where GtkWindow would pick no widget for it. A pixel partly drawn stays
// the window's.
func (w *window) shapeCorners(surface ptr) {
	width, height := gtkWidgetGetWidth(w.win), gtkWidgetGetHeight(w.win)
	r := int32(w.CornerRadius())
	r = min(r, width/2, height/2)
	if r <= 0 {
		gdkSurfaceSetInputRegion(surface, 0)
		return
	}
	var tx, ty float64
	gtkNativeGetSurfaceTransform(w.win, &tx, &ty)
	x, y := int32(tx), int32(ty)
	region := cairoRegionCreateRectangle(&gdkRectangle{X: x, Y: y + r, Width: width, Height: height - 2*r})
	rf := float64(r)
	for i := range r {
		// Row i from the edge: pixel j is outside the circle when its
		// corner nearest the circle's center, (j+1, i+1), is.
		d := rf - float64(i+1)
		c := int32(rf - math.Sqrt(rf*rf-d*d))
		row := gdkRectangle{X: x + c, Y: y + i, Width: width - 2*c, Height: 1}
		cairoRegionUnionRectangle(region, &row)
		row.Y = y + height - 1 - i
		cairoRegionUnionRectangle(region, &row)
	}
	gdkSurfaceSetInputRegion(surface, region)
	cairoRegionDestroy(region)
}
