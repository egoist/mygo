//go:build linux && !android && (amd64 || arm64)

package linux

import (
	"unsafe"

	"github.com/ebitengine/purego"
)

// Corners are what TestCorners reports of a window's corners.
type Corners struct {
	// Rounds tells that the backend rounds the window's corners
	// (roundsCorners), and Shown that their style class is on the window.
	Rounds, Shown bool
	// Composited tells that the display composites windows with an alpha
	// channel, which the corners need to show (cornersShow).
	Composited bool
	// CSD tells that GTK decorates the window itself (useCSD).
	CSD bool
	// WindowManager is the name of X11's window manager, "" without one
	// or on Wayland.
	WindowManager string
	// Origin is where the window's top-left corner is on X11's screen, in
	// pixels.
	Origin [2]int
	// Opaque are the rectangles of the window's opaque region on X11
	// (_NET_WM_OPAQUE_REGION), which GDK sets as GTK says, x, y, width and
	// height in pixels: a compositing manager may skip what is beneath
	// them, the corners' clear pixels too were they in one.
	Opaque [][4]int
}

// TestCorners reports how the backend rounds a window's corners.
func TestCorners(handle uintptr) Corners {
	w := windowByHandle(handle)
	if w == nil {
		return Corners{}
	}
	c := Corners{Rounds: w.cornerClass != "", Composited: cornersShow(), CSD: w.csd}
	if c.Rounds {
		c.Shown = gtkWidgetHasCSSClass(w.win, cs(w.cornerClass))
	}
	if theBackend.onX11 && xlib.ok {
		if name := goStr(xlib.wmName(xlib.getScreen(gdkDisplayGetDefault()))); name != "unknown" {
			c.WindowManager = name
		}
		if x, y, ok := onScreen(w, w.win, 0, 0); ok {
			c.Origin = [2]int{x, y}
		}
		if id := w.xid(); id != 0 {
			v := xCardinals(id, "_NET_WM_OPAQUE_REGION")
			for i := 0; i+3 < len(v); i += 4 {
				c.Opaque = append(c.Opaque, [4]int{int(v[i]), int(v[i+1]), int(v[i+2]), int(v[i+3])})
			}
		}
	}
	return c
}

// TestWindowAlpha renders a window as GTK draws it into its surface, and
// returns the alpha of the pixels at points, in DIPs from the top-left
// corner of the window, inside the shadow GTK draws around a window it
// decorates; ok is false where GTK does not render it.
func TestWindowAlpha(handle uintptr, points [][2]int) (alpha []uint8, ok bool) {
	w := windowByHandle(handle)
	if w == nil || !w.realized() {
		return nil, false
	}
	var (
		paintableNew   func(widget ptr) ptr
		paintableSnap  func(p, snapshot ptr, width, height float64)
		snapshotNew    func() ptr
		snapshotToNode func(s ptr) ptr
		nativeRenderer func(n ptr) ptr
		renderTexture  func(r, node ptr, viewport *grapheneRect) ptr
		nodeUnref      func(n ptr)
	)
	if !bind(libGTK, &paintableNew, "gtk_widget_paintable_new") || !bind(libGTK, &paintableSnap, "gdk_paintable_snapshot") ||
		!bind(libGTK, &snapshotNew, "gtk_snapshot_new") || !bind(libGTK, &snapshotToNode, "gtk_snapshot_free_to_node") ||
		!bind(libGTK, &nativeRenderer, "gtk_native_get_renderer") || !bind(libGTK, &renderTexture, "gsk_renderer_render_texture") ||
		!bind(libGTK, &nodeUnref, "gsk_render_node_unref") {
		return nil, false
	}
	width, height := gtkWidgetGetWidth(w.win), gtkWidgetGetHeight(w.win)
	paintable := paintableNew(w.win)
	defer gObjectUnref(paintable)
	snapshot := snapshotNew()
	paintableSnap(paintable, snapshot, float64(width), float64(height))
	node := snapshotToNode(snapshot)
	if node == 0 {
		return nil, false
	}
	defer nodeUnref(node)
	texture := renderTexture(nativeRenderer(w.win), node, &grapheneRect{Width: float32(width), Height: float32(height)})
	if texture == 0 {
		return nil, false
	}
	defer gObjectUnref(texture)
	tw, th := gdkTextureGetWidth(texture), gdkTextureGetHeight(texture)
	// GDK_MEMORY_DEFAULT: B, G, R, A in memory, premultiplied.
	pixels := make([]byte, int(tw)*int(th)*4)
	gdkTextureDownload(texture, unsafe.Pointer(&pixels[0]), uintptr(tw)*4)
	scale := float64(tw) / float64(width)
	for _, p := range points {
		x, y := int(float64(p[0])*scale), int(float64(p[1])*scale)
		if x < 0 || y < 0 || x >= int(tw) || y >= int(th) {
			return nil, false
		}
		alpha = append(alpha, pixels[(y*int(tw)+x)*4+3])
	}
	return alpha, true
}

// TestScreenColor returns the color of the screen's pixel at (x, y), as
// X11's compositing manager composites it, and false on Wayland.
func TestScreenColor(x, y int) (rgb [3]uint8, ok bool) {
	if !theBackend.onX11 {
		return rgb, false
	}
	lib, err := open("libX11.so.6")
	if err != nil {
		return rgb, false
	}
	var (
		openDisplay  func(name *byte) ptr
		closeDisplay func(dpy ptr) int32
		defaultRoot  func(dpy ptr) uint64
		getImage     func(dpy ptr, d uint64, x, y int32, width, height uint32, planes uint64, format int32) ptr
	)
	if !bind(lib, &openDisplay, "XOpenDisplay") || !bind(lib, &closeDisplay, "XCloseDisplay") ||
		!bind(lib, &defaultRoot, "XDefaultRootWindow") || !bind(lib, &getImage, "XGetImage") {
		return rgb, false
	}
	dpy := openDisplay(nil)
	if dpy == 0 {
		return rgb, false
	}
	defer closeDisplay(dpy)
	const allPlanes, zPixmap = ^uint64(0), 2
	img := getImage(dpy, defaultRoot(dpy), int32(x), int32(y), 1, 1, allPlanes, zPixmap)
	if img == 0 {
		return rgb, false
	}
	// XImage: data at 16, bits_per_pixel at 48, then the masks of red,
	// green and blue at 56, 64 and 72, and its functions from 88, the
	// second destroy_image (XDestroyImage).
	defer purego.SyscallN(field[ptr](img, 96), img)
	data, bpp := field[*byte](img, 16), field[int32](img, 48)
	if data == nil || bpp != 32 {
		return rgb, false
	}
	pixel := *(*uint32)(unsafe.Pointer(data))
	for i, off := range [3]uintptr{56, 64, 72} {
		mask := uint32(field[uint64](img, off))
		v := pixel & mask
		for m := mask; m != 0 && m&1 == 0; m >>= 1 {
			v >>= 1
		}
		rgb[i] = uint8(v)
	}
	return rgb, true
}
