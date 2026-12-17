//go:build linux && !android && (amd64 || arm64)

package linuxgtk3

import "sync"

// Window properties on X11 that GTK 3 has no API of its own for, or writes
// differently from the GTK 4 backend:
//
//   - _NET_WM_USER_TIME, set to 0 as a window maps without the keyboard
//     (ShowInactive) and to the server time as it shows with it (mapsActive).
//   - WM_NORMAL_HINTS' aspect ratio: GDK writes it in 16.16 fixed point,
//     while GTK 4's backend keeps it as thousandths (1.5 as 1500:1000).
//   - the input shape, cleared through Xlib where GDK 3 leaves the old one:
//     SetInputRegion(nil) passes every click to the window again.
var wmX11 struct {
	once sync.Once
	ok   bool

	setUserTime  func(win ptr, t uint32)
	serverTime   func(win ptr) uint32
	setSizeHints func(dpy ptr, w uint64, hints *xSizeHints)
	// shapeCombineMask is nil where neither libX11 nor libXext has it.
	shapeCombineMask func(dpy ptr, w uint64, kind, x, y int32, src uint64, op int32)
}

func loadWMX11() bool {
	wmX11.once.Do(func() {
		if !loadX11Hooks() {
			return
		}
		if !bind(libGDK, &wmX11.setUserTime, "gdk_x11_window_set_user_time") ||
			!bind(libGDK, &wmX11.serverTime, "gdk_x11_get_server_time") {
			return
		}
		xlib, err := open("libX11.so.6")
		if err != nil {
			return
		}
		if !bind(xlib, &wmX11.setSizeHints, "XSetWMNormalHints") {
			return
		}
		if !bind(xlib, &wmX11.shapeCombineMask, "XShapeCombineMask") {
			if xext, err := open("libXext.so.6"); err == nil {
				bind(xext, &wmX11.shapeCombineMask, "XShapeCombineMask")
			}
		}
		wmX11.ok = true
	})
	return wmX11.ok
}

// syncAspectHint puts the window's aspect ratio, as after SetAspectRatio,
// into WM_NORMAL_HINTS in thousandths, keeping the rest of the hints GDK
// wrote: the maximum size and the position. Without an aspect ratio it
// takes the hint away. GDK writes the aspect ratio in 16.16 fixed point
// when GtkWindow's geometry hints change, and GDK 3 keeps it as the window
// is laid out again, so the window's size-allocate calls this after GTK's
// handler.
func (w *window) syncAspectHint() {
	if !w.b.onX11 || w.closed || !loadWMX11() || wmX11.setSizeHints == nil || x11Hooks.getWMSize == nil {
		return
	}
	gdkWin := gtkWidgetGetWindow(w.win)
	if gdkWin == 0 || w.b.x11ID == nil {
		return
	}
	id := uint64(w.b.x11ID(gdkWin))
	dpy := xDisplay()
	if id == 0 || dpy == 0 {
		return
	}
	var hints xSizeHints
	var supplied int64
	if x11Hooks.getWMSize(dpy, id, &hints, &supplied) == 0 {
		return
	}
	was := hints
	if w.aspect > 0 {
		n := int32(w.aspect*1000 + 0.5)
		hints.flags |= xPAspect
		hints.minAspectX, hints.minAspectY = n, 1000
		hints.maxAspectX, hints.maxAspectY = n, 1000
	} else {
		hints.flags &^= xPAspect
		hints.minAspectX, hints.minAspectY, hints.maxAspectX, hints.maxAspectY = 0, 0, 0, 0
	}
	if hints == was {
		return
	}
	wmX11.setSizeHints(dpy, id, &hints)
}

// resetX11InputShape removes the window's input shape, which passes every
// click to it again. GDK 3 stores the input shape it was last given and
// gdk_window_input_shape_combine_region with none does not always take it
// off the X window, so the shape is reset on the server too.
func (w *window) resetX11InputShape(gdkWin ptr) {
	if !w.b.onX11 || !loadWMX11() || wmX11.shapeCombineMask == nil || w.b.x11ID == nil {
		return
	}
	id := uint64(w.b.x11ID(gdkWin))
	dpy := xDisplay()
	if id == 0 || dpy == 0 {
		return
	}
	const shapeInput, shapeSet = 2, 0 // ShapeInput; ShapeSet
	wmX11.shapeCombineMask(dpy, id, shapeInput, 0, 0, 0, shapeSet)
	x11.flush(dpy)
}
