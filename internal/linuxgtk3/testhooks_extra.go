//go:build linux && !android && (amd64 || arm64)

package linuxgtk3

import (
	"bytes"
	"errors"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

// loadStyle binds the screen-wide style provider functions once.
func loadStyle() {
	styleOnce.Do(func() {
		mustBind(libGDK, &gdkScreenGetDefault, "gdk_screen_get_default")
		mustBind(libGTK, &gtkStyleContextRemoveProviderForScreen, "gtk_style_context_remove_provider_for_screen")
	})
}

// TestAddUserCSS loads css at the user's priority, as GTK does the user's
// gtk.css, and returns a function that removes it.
func TestAddUserCSS(css string) (remove func()) {
	loadStyle()
	screen := gdkScreenGetDefault()
	css = gtk3CSS(css)
	provider := gtkCssProviderNew()
	gtkCssProviderLoadFromData(provider, cs(css), len(css), nil)
	gtkStyleContextAddProviderForScreen(screen, provider, priorityUser)
	return func() {
		gtkStyleContextRemoveProviderForScreen(screen, provider)
		gObjectUnref(provider)
	}
}

// --- Theme colors kept with the app's chosen appearance (GTK 3 port of
// internal/linux/themecolors.go).

var (
	themeColorsProvider ptr
	themeColorsOnce     sync.Once
	themeColorsOK       bool

	gtkStyleContextLookupCol func(ctx ptr, name *byte, color *gdkRGBA) bool
	themeSettingSource       bool
)

func bindThemeColors() bool {
	themeColorsOnce.Do(func() {
		themeColorsOK = bind(libGTK, &gtkStyleContextLookupCol, "gtk_style_context_lookup_color")
	})
	return themeColorsOK
}

// keepThemeColors gives the app the theme's colors of the appearance it
// chose where the colors GTK resolves have the other.
func keepThemeColors() {
	if themeSettingSource {
		return
	}
	loadStyle()
	screen := gdkScreenGetDefault()
	if screen == 0 {
		return
	}
	if themeColorsProvider != 0 {
		gtkStyleContextRemoveProviderForScreen(screen, themeColorsProvider)
		gObjectUnref(themeColorsProvider)
		themeColorsProvider = 0
		if styleProvider != 0 {
			gtkStyleContextRemoveProviderForScreen(screen, styleProvider)
			gtkStyleContextAddProviderForScreen(screen, styleProvider, priorityUser)
		}
	}
	if themeSource != "light" && themeSource != "dark" || !bindThemeColors() {
		return
	}
	dark := themeSource == "dark"
	if resolved, ok := resolvedDark(); !ok || resolved == dark {
		return
	}
	colors := colorDefinitions(themeColorsCSS(gtkThemeName(gtkSettingsGetDefault()), dark))
	if colors == "" {
		return
	}
	themeColorsProvider = gtkCssProviderNew()
	gtkCssProviderLoadFromData(themeColorsProvider, cs(colors), len(colors), nil)
	gtkStyleContextAddProviderForScreen(screen, themeColorsProvider, priorityUser)
	if styleProvider != 0 {
		gtkStyleContextRemoveProviderForScreen(screen, styleProvider)
		gtkStyleContextAddProviderForScreen(screen, styleProvider, priorityUser)
	}
}

// themeColorsCSS returns the CSS of theme name in the light or dark variant,
// from the user's theme directories or the theme's gresource in libgtk.
func themeColorsCSS(name string, dark bool) string {
	if name == "" {
		name = "Adwaita"
	}
	home, _ := os.UserHomeDir()
	dirs := []string{filepath.Join(home, ".themes", name)}
	for _, d := range []string{os.Getenv("XDG_DATA_HOME"), "/usr/local/share", "/usr/share"} {
		if d == "" {
			continue
		}
		if strings.HasSuffix(d, "share") {
			dirs = append(dirs, filepath.Join(d, "themes", name))
		} else {
			dirs = append(dirs, filepath.Join(d, "themes", name))
		}
	}
	files := []string{"gtk-3.20/gtk.css", "gtk-3.0/gtk.css"}
	if dark {
		files = []string{"gtk-3.20/gtk-dark.css", "gtk-3.0/gtk-dark.css"}
	}
	var seen []string
	for _, dir := range dirs {
		for _, f := range files {
			path := filepath.Join(dir, f)
			if slices.Contains(seen, path) {
				continue
			}
			seen = append(seen, path)
			if b, err := os.ReadFile(path); err == nil && len(b) > 0 {
				return string(b)
			}
		}
	}
	return builtinThemeCSS(dark)
}

func builtinThemeCSS(dark bool) string {
	var (
		lookupData func(path *byte, flags int32, gerr *ptr) ptr
		getData    func(b ptr, size *uintptr) ptr
		unref      func(b ptr)
	)
	if !bind(libGIO, &lookupData, "g_resources_lookup_data") ||
		!bind(libGIO, &getData, "g_bytes_get_data") ||
		!bind(libGIO, &unref, "g_bytes_unref") {
		return ""
	}
	path := "/org/gtk/libgtk/theme/Adwaita/gtk-contained.css"
	if dark {
		path = "/org/gtk/libgtk/theme/Adwaita/gtk-contained-dark.css"
	}
	b := lookupData(cs(path), 0, nil)
	if b == 0 {
		return ""
	}
	var n uintptr
	p := getData(b, &n)
	out := string(unsafe.Slice((*byte)(unsafe.Pointer(p)), n))
	unref(b)
	return out
}

// resolvedDark reports whether the window background GTK resolves
// (theme_bg_color or window_bg_color) is dark, and whether it resolves one.
func resolvedDark() (dark, ok bool) {
	if !bindThemeColors() {
		return false, false
	}
	win := gtkWindowNew(0)
	defer gtkWidgetDestroy(win)
	ctx := gtkWidgetGetStyleContext(win)
	var c gdkRGBA
	for _, name := range [...]string{"theme_bg_color", "window_bg_color"} {
		if gtkStyleContextLookupCol(ctx, cs(name), &c) {
			return isDarkColor(c), true
		}
	}
	return false, false
}

func isDarkColor(c gdkRGBA) bool {
	return 0.2126*c.R+0.7152*c.G+0.0722*c.B < 0.5
}

func colorDefinitions(css string) string {
	var b strings.Builder
	for line := range strings.Lines(css) {
		if strings.HasPrefix(line, "@define-color ") {
			b.WriteString(line)
		}
	}
	return b.String()
}

// TestResolvedDark reports whether the window background GTK resolves is
// dark, and whether it resolves one.
func TestResolvedDark() (dark, ok bool) { return resolvedDark() }

// --- Menu bar hooks.

// TestMenuItemShownEnabled reports whether an item of a window's menu bar
// is sensitive now, without opening its menu.
func TestMenuItemShownEnabled(handle uintptr, path ...string) (bool, error) {
	item, err := menuItemAt(handle, path)
	if err != nil {
		return false, err
	}
	return gtkWidgetIsSensitive(item), nil
}

// TestPressMenuBar makes the edit items of a window's menu bar as its
// content is, as GTK 3 tells the bar when a press reaches it.
func TestPressMenuBar(handle uintptr) bool {
	w := windowByHandle(handle)
	if w == nil || w.menubar == 0 {
		return false
	}
	w.enableEditItems()
	return true
}

// TestWatchMenuItem watches the widgets of an item of a window's menu bar
// and returns a function reporting how many of them are still alive.
func TestWatchMenuItem(handle uintptr, path ...string) (alive func() int, err error) {
	item, err := menuItemAt(handle, path)
	if err != nil {
		return nil, err
	}
	var malloc0 func(n uintptr) ptr
	var addWeak func(obj, loc ptr)
	if !bind(libGLib, &malloc0, "g_malloc0") || !bind(libGObject, &addWeak, "g_object_add_weak_pointer") {
		return nil, errors.New("mygo: missing GLib weak pointer functions")
	}
	var locs []ptr
	for _, obj := range []ptr{item, gtkMenuItemGetSubmenu(item)} {
		if obj == 0 {
			continue
		}
		loc := malloc0(8)
		*slot(loc, 0) = obj
		addWeak(obj, loc)
		locs = append(locs, loc)
	}
	return func() int {
		n := 0
		for _, loc := range locs {
			if *slot(loc, 0) != 0 {
				n++
			}
		}
		return n
	}, nil
}

// TestConnectedFuncs returns the count of per-menu Go functions connected
// to signals: GTK 3's backend connects shared callbacks, not per-menu
// closures, so none are.
func TestConnectedFuncs() int { return 0 }

// --- Window / dialog hooks.

// TestNotifyActive tells GTK that a window's is-active property changed,
// as GTK 3's GDK does not need to: the backend follows focus events.
func TestNotifyActive(handle uintptr) {
	var notify func(obj ptr, name *byte)
	if !bind(libGObject, &notify, "g_object_notify") {
		return
	}
	if w := windowByHandle(handle); w != nil && !w.closed {
		notify(w.win, cs("is-active"))
	}
}

// TestModals returns how many nested main loops Quit would end now.
func TestModals() int { return len(theBackend.modals) }

// TestEndModals ends the nested main loops as Quit does, without quitting.
func TestEndModals() {
	for _, m := range slices.Clone(theBackend.modals) {
		if m.dismiss != nil {
			m.dismiss()
		} else if m.native {
			gtkNativeDialogHide(m.dialog)
		} else {
			gtkWidgetHide(m.dialog)
		}
	}
}

// --- Title bar hooks.

// TestHoveredTitleButtonColor returns the color, as 8-bit RGBA, that the
// title button name takes while the pointer is over it.
func TestHoveredTitleButtonColor(handle uintptr, name string) ([4]uint8, bool) {
	var setFlags func(w ptr, flags int32, clear bool)
	var unsetFlags func(w ptr, flags int32)
	var getColor func(ctx ptr, state uint32, color *gdkRGBA)
	var getState func(ctx ptr) uint32
	if !bind(libGTK, &setFlags, "gtk_widget_set_state_flags") ||
		!bind(libGTK, &unsetFlags, "gtk_widget_unset_state_flags") ||
		!bind(libGTK, &getColor, "gtk_style_context_get_color") ||
		!bind(libGTK, &getState, "gtk_style_context_get_state") {
		return [4]uint8{}, false
	}
	const prelight = 1 << 1 // GTK_STATE_FLAG_PRELIGHT
	names, buttons := titleButtons(windowByHandle(handle))
	for i, n := range names {
		if n != name {
			continue
		}
		setFlags(buttons[i], prelight, false)
		ctx := gtkWidgetGetStyleContext(buttons[i])
		var c gdkRGBA
		getColor(ctx, getState(ctx), &c)
		unsetFlags(buttons[i], prelight)
		var rgba [4]uint8
		for j, v := range [4]float64{c.R, c.G, c.B, c.A} {
			rgba[j] = uint8(math.Round(v * 255))
		}
		return rgba, true
	}
	return [4]uint8{}, false
}

// TestTitleButtonBoxes returns the sizes of the title buttons over the
// page of a window with a hidden title bar, inside their CSS margins.
func TestTitleButtonBoxes(handle uintptr) [][2]int {
	loadTitleBarStyle()
	_, buttons := titleButtons(windowByHandle(handle))
	sizes := make([][2]int, len(buttons))
	for i, b := range buttons {
		var a gdkRectangle
		gtkWidgetGetAllocation(b, &a)
		sizes[i] = borderBox(b, a.Width, a.Height)
	}
	return sizes
}

// --- Tray pixmaps.

// TrayPixmap is an image the tray icon gives the panel: its size and
// ARGB32 pixels in network byte order (A, R, G, B).
type TrayPixmap struct {
	Width, Height int
	ARGB          []byte
}

func lastTray() *tray {
	var last *tray
	for _, t := range theBackend.trays {
		if last == nil || t.id > last.id {
			last = t
		}
	}
	return last
}

// TestTrayPixmaps returns the image the tray icon made last gives the
// panel, at the icon's size, as ARGB32 in network byte order.
func TestTrayPixmaps() []TrayPixmap {
	t := lastTray()
	if t == nil || len(t.image) == 0 {
		return nil
	}
	img, err := png.Decode(bytes.NewReader(t.image))
	if err != nil {
		return nil
	}
	r := img.Bounds()
	w, h := r.Dx(), r.Dy()
	argb := make([]byte, 4*w*h)
	for y := range h {
		for x := range w {
			cr, cg, cb, ca := img.At(r.Min.X+x, r.Min.Y+y).RGBA()
			i := 4 * (y*w + x)
			argb[i] = uint8(ca >> 8)
			argb[i+1] = uint8(cr >> 8)
			argb[i+2] = uint8(cg >> 8)
			argb[i+3] = uint8(cb >> 8)
		}
	}
	return []TrayPixmap{{Width: w, Height: h, ARGB: argb}}
}

// --- X11 hooks.

// X11Hints are what a window's X window tells the window manager, as its
// properties are on the server.
type X11Hints struct {
	OK       bool
	States   []string
	Desktop  int64
	Input    bool
	HasInput bool
	UserTime int64
	MaxSize  [2]int
	Aspect   [4]int
	Scale    int
}

const (
	xSelectionRequest = 30
	xSelectionNotify  = 31

	xPMaxSize = 1 << 5
	xPAspect  = 1 << 7
)

type xWMHints struct {
	flags                  int64
	input                  int32
	initialState           int32
	iconPixmap, iconWindow uint64
	iconX, iconY           int32
	iconMask, windowGroup  uint64
}

type xSizeHints struct {
	flags                          int64
	x, y, width, height            int32
	minWidth, minHeight            int32
	maxWidth, maxHeight            int32
	widthInc, heightInc            int32
	minAspectX, minAspectY         int32
	maxAspectX, maxAspectY         int32
	baseWidth, baseHeight, gravity int32
}

var x11Hooks struct {
	once sync.Once
	ok   bool

	internAtom    func(dpy ptr, name *byte, onlyIfExists bool) uint64
	atomName      func(dpy ptr, atom uint64) ptr
	getWindowProp func(dpy ptr, w, prop uint64, offset, length int64, del bool, reqType uint64, actualType *uint64, actualFormat *int32, nitems, after *uint64, data *ptr) int32
	free          func(p ptr) int32
	getWMHints    func(dpy ptr, w uint64) ptr
	getWMSize     func(dpy ptr, w uint64, hints *xSizeHints, supplied *int64) int32
	pending       func(dpy ptr) int32
	queryTree     func(dpy ptr, w uint64, root, parent *uint64, children *ptr, n *uint32) int32
}

func loadX11Hooks() bool {
	x11Hooks.once.Do(func() {
		lib, err := open("libX11.so.6")
		if err != nil {
			return
		}
		x11Hooks.ok = bind(lib, &x11Hooks.internAtom, "XInternAtom") &&
			bind(lib, &x11Hooks.atomName, "XGetAtomName") &&
			bind(lib, &x11Hooks.getWindowProp, "XGetWindowProperty") &&
			bind(lib, &x11Hooks.free, "XFree") &&
			bind(lib, &x11Hooks.getWMHints, "XGetWMHints") &&
			bind(lib, &x11Hooks.getWMSize, "XGetWMNormalHints") &&
			bind(lib, &x11Hooks.pending, "XPending") &&
			bind(lib, &x11Hooks.queryTree, "XQueryTree")
	})
	return x11Hooks.ok
}

func xDisplay() ptr {
	if !loadX11() {
		return 0
	}
	return x11.xdisplay(gdkDisplayGetDefault())
}

func xAtom(dpy ptr, name string) uint64 {
	if x11Hooks.internAtom == nil {
		return 0
	}
	return x11Hooks.internAtom(dpy, cs(name), false)
}

func xCardinals(dpy ptr, id uint64, prop string) []uint64 {
	var typ, n, after uint64
	var format int32
	var data ptr
	status := x11Hooks.getWindowProp(dpy, id, xAtom(dpy, prop), 0, 1024, false, 0, &typ, &format, &n, &after, &data)
	if status != 0 || data == 0 {
		return nil
	}
	defer x11Hooks.free(data)
	if format != 32 {
		return nil
	}
	return append([]uint64(nil), unsafe.Slice((*uint64)(unsafe.Pointer(data)), n)...)
}

func windowXID(w *window) (ptr, uint64) {
	if w == nil || w.closed || !theBackend.onX11 || theBackend.x11ID == nil {
		return 0, 0
	}
	gdkWin := gtkWidgetGetWindow(w.win)
	if gdkWin == 0 {
		return 0, 0
	}
	return gdkWin, uint64(theBackend.x11ID(gdkWin))
}

// TestX11Hints reads a window's X properties from the server.
func TestX11Hints(handle uintptr) X11Hints {
	w := windowByHandle(handle)
	dpy := xDisplay()
	if w == nil || dpy == 0 || !loadX11Hooks() {
		return X11Hints{}
	}
	_, id := windowXID(w)
	if id == 0 {
		return X11Hints{}
	}
	scale := int(gtkWidgetGetScaleFactor(w.win))
	if scale < 1 {
		scale = 1
	}
	h := X11Hints{OK: true, Desktop: -1, UserTime: -1, Scale: scale}
	for _, a := range xCardinals(dpy, id, "_NET_WM_STATE") {
		if p := x11Hooks.atomName(dpy, a); p != 0 {
			h.States = append(h.States, goStr(p))
			x11Hooks.free(p)
		}
	}
	if d := xCardinals(dpy, id, "_NET_WM_DESKTOP"); len(d) == 1 {
		h.Desktop = int64(uint32(d[0]))
	}
	windows := []uint64{id}
	if v := xCardinals(dpy, id, "_NET_WM_USER_TIME_WINDOW"); len(v) == 1 {
		windows = []uint64{v[0], id}
	}
	for _, tw := range windows {
		if v := xCardinals(dpy, tw, "_NET_WM_USER_TIME"); len(v) == 1 {
			h.UserTime = int64(uint32(v[0]))
			break
		}
	}
	if p := x11Hooks.getWMHints(dpy, id); p != 0 {
		hints := field[xWMHints](p, 0)
		x11Hooks.free(p)
		h.HasInput, h.Input = hints.flags&1 != 0, hints.input != 0
	}
	var size xSizeHints
	var supplied int64
	if x11Hooks.getWMSize(dpy, id, &size, &supplied) != 0 {
		if size.flags&xPMaxSize != 0 {
			h.MaxSize = [2]int{int(size.maxWidth), int(size.maxHeight)}
		}
		if size.flags&xPAspect != 0 {
			h.Aspect = [4]int{int(size.minAspectX), int(size.minAspectY), int(size.maxAspectX), int(size.maxAspectY)}
		}
	}
	return h
}

// x11Selection reads an X selection from a connection apart from GDK's,
// as another app would, and returns its targets and the bytes of target.
func x11Selection(selection, target string) (targets []string, value []byte, ok bool) {
	lib, err := open("libX11.so.6")
	if err != nil {
		return nil, nil, false
	}
	var (
		openDisplay   func(name *byte) ptr
		closeDisplay  func(dpy ptr) int32
		createWindow  func(dpy ptr, parent uint64, x, y int32, w, h, border uint32, borderPixel, background uint64) uint64
		destroyWindow func(dpy ptr, w uint64) int32
		internAtom    func(dpy ptr, name *byte, onlyIfExists bool) uint64
		atomName      func(dpy ptr, atom uint64) ptr
		convert       func(dpy ptr, selection, target, property, requestor, time uint64) int32
		nextEvent     func(dpy ptr, event unsafe.Pointer) int32
		defaultRoot   func(dpy ptr) uint64
		getProperty   func(dpy ptr, w, prop uint64, offset, length int64, del bool, reqType uint64, actualType *uint64, actualFormat *int32, nitems, after *uint64, data *ptr) int32
		free          func(p ptr) int32
	)
	if !bind(lib, &openDisplay, "XOpenDisplay") || !bind(lib, &closeDisplay, "XCloseDisplay") ||
		!bind(lib, &createWindow, "XCreateSimpleWindow") || !bind(lib, &destroyWindow, "XDestroyWindow") ||
		!bind(lib, &internAtom, "XInternAtom") || !bind(lib, &atomName, "XGetAtomName") ||
		!bind(lib, &convert, "XConvertSelection") || !bind(lib, &nextEvent, "XNextEvent") ||
		!bind(lib, &defaultRoot, "XDefaultRootWindow") || !bind(lib, &getProperty, "XGetWindowProperty") ||
		!bind(lib, &free, "XFree") {
		return nil, nil, false
	}
	dpy := openDisplay(nil)
	if dpy == 0 {
		return nil, nil, false
	}
	defer closeDisplay(dpy)
	win := createWindow(dpy, defaultRoot(dpy), 0, 0, 1, 1, 0, 0, 0)
	defer destroyWindow(dpy, win)
	sel, prop := internAtom(dpy, cs(selection), false), internAtom(dpy, cs("MYGO_SELECTION"), false)
	get := func(t uint64) (format int32, data []byte, n uint64, ok bool) {
		convert(dpy, sel, t, prop, win, 0)
		var event [24]uint64
		for {
			nextEvent(dpy, unsafe.Pointer(&event[0]))
			if int32(event[0]) == xSelectionNotify {
				break
			}
		}
		if event[7] == 0 {
			return 0, nil, 0, false
		}
		var typ, after uint64
		var p ptr
		getProperty(dpy, win, prop, 0, 1<<24, true, 0, &typ, &format, &n, &after, &p)
		if p == 0 {
			return format, nil, 0, true
		}
		defer free(p)
		size := n
		if format == 32 {
			size *= 8
		} else if format == 16 {
			size *= 2
		}
		return format, bytes.Clone(unsafe.Slice((*byte)(unsafe.Pointer(p)), size)), n, true
	}
	_, atoms, n, ok := get(internAtom(dpy, cs("TARGETS"), false))
	if !ok {
		return nil, nil, true
	}
	for i := range n {
		if name := atomName(dpy, *(*uint64)(unsafe.Pointer(&atoms[i*8]))); name != 0 {
			targets = append(targets, goStr(name))
			free(name)
		}
	}
	if slices.Contains(targets, target) {
		_, value, _, _ = get(internAtom(dpy, cs(target), false))
	}
	return targets, value, true
}

// TestX11Selection reads the CLIPBOARD selection as an X client apart from
// GTK does, such as Klipper: its targets, and the bytes of target.
func TestX11Selection(target string) (targets []string, value []byte, ok bool) {
	return x11Selection("CLIPBOARD", target)
}

// TestX11Primary reads PRIMARY with a separate X11 connection.
func TestX11Primary() (value []byte, ok bool) {
	_, value, ok = x11Selection("PRIMARY", "UTF8_STRING")
	return value, ok
}

// TestX11StuckOwner owns the CLIPBOARD selection as an X client apart from
// GTK, offering the target mime and never answering a request for it.
func TestX11StuckOwner(mime string) (stop func(), ok bool) {
	if xDisplay() == 0 {
		return nil, false
	}
	var (
		openDisplay  func(name *byte) ptr
		closeDisplay func(dpy ptr) int32
		createWindow func(dpy ptr, parent uint64, x, y int32, w, h, border uint32, borderPixel, background uint64) uint64
		internAtom   func(dpy ptr, name *byte, onlyIfExists bool) uint64
		setOwner     func(dpy ptr, selection, owner, time uint64) int32
		pending      func(dpy ptr) int32
		nextEvent    func(dpy ptr, event unsafe.Pointer) int32
		change       func(dpy ptr, w, prop, typ uint64, format, mode int32, data unsafe.Pointer, n int32) int32
		send         func(dpy ptr, w uint64, propagate bool, mask int64, event unsafe.Pointer) int32
		flush        func(dpy ptr) int32
		defaultRoot  func(dpy ptr) uint64
	)
	lib, err := open("libX11.so.6")
	if err != nil {
		return nil, false
	}
	if !bind(lib, &openDisplay, "XOpenDisplay") || !bind(lib, &closeDisplay, "XCloseDisplay") ||
		!bind(lib, &createWindow, "XCreateSimpleWindow") || !bind(lib, &internAtom, "XInternAtom") ||
		!bind(lib, &setOwner, "XSetSelectionOwner") || !bind(lib, &pending, "XPending") ||
		!bind(lib, &nextEvent, "XNextEvent") || !bind(lib, &change, "XChangeProperty") ||
		!bind(lib, &send, "XSendEvent") || !bind(lib, &flush, "XFlush") || !bind(lib, &defaultRoot, "XDefaultRootWindow") {
		return nil, false
	}
	dpy := openDisplay(nil)
	if dpy == 0 {
		return nil, false
	}
	win := createWindow(dpy, defaultRoot(dpy), 0, 0, 1, 1, 0, 0, 0)
	atom := func(name string) uint64 { return internAtom(dpy, cs(name), false) }
	clipboard, targets, offered, atomType := atom("CLIPBOARD"), atom("TARGETS"), atom(mime), atom("ATOM")
	setOwner(dpy, clipboard, win, 0)
	flush(dpy)
	done, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		defer closeDisplay(dpy)
		var ev [24]uint64
		for {
			select {
			case <-done:
				return
			default:
			}
			if pending(dpy) == 0 {
				time.Sleep(5 * time.Millisecond)
				continue
			}
			nextEvent(dpy, unsafe.Pointer(&ev[0]))
			if int32(ev[0]) != xSelectionRequest || ev[7] != targets {
				continue
			}
			requestor, property := ev[5], ev[8]
			list := []uint64{targets, offered}
			change(dpy, requestor, property, atomType, 32, 0, unsafe.Pointer(&list[0]), int32(len(list)))
			var reply [24]uint64
			reply[0] = xSelectionNotify
			reply[2] = 1
			reply[3] = uint64(dpy)
			reply[4], reply[5], reply[6], reply[7], reply[8] = requestor, ev[6], targets, property, ev[9]
			send(dpy, requestor, false, 0, unsafe.Pointer(&reply[0]))
			flush(dpy)
		}
	}()
	return func() {
		close(done)
		<-stopped
	}, true
}

// TestHoldClipboardRead is a no-op in GTK 3: paste waits synchronously for
// the clipboard, so keys typed after the paste key stay after the text.
func TestHoldClipboardRead() (stop func()) { return func() {} }

// TestMiddleClickSurface clicks (x, y), in DIPs, in a window showing native
// UI with the middle mouse button, through XTEST.
func TestMiddleClickSurface(handle uintptr, x, y float64) bool {
	return clickSurface(handle, x, y, 2)
}

var gtkCriticals struct {
	once sync.Once
	n    atomic.Int32
	cb   ptr
}

// TestGTKCriticals returns how many criticals GTK logged about
// GTK_IS_WINDOW failures since it was first called.
func TestGTKCriticals() int {
	gtkCriticals.once.Do(func() {
		var setHandler func(domain *byte, levels uint32, fn, data ptr) uint32
		var defaultHandler func(domain ptr, level uint32, message, data ptr)
		if !bind(libGLib, &setHandler, "g_log_set_handler") || !bind(libGLib, &defaultHandler, "g_log_default_handler") {
			return
		}
		gtkCriticals.cb = purego.NewCallback(func(domain ptr, level uint32, message, data ptr) {
			if strings.Contains(goStr(message), "GTK_IS_WINDOW") {
				gtkCriticals.n.Add(1)
			}
			defaultHandler(domain, level, message, data)
		})
		const critical = 1 << 3
		setHandler(cs("Gtk"), critical, gtkCriticals.cb, 0)
	})
	return int(gtkCriticals.n.Load())
}

// TestFocusStates is GTK 4.18+ only: GTK 3 tells no platform focus state.
func TestFocusStates() (focused func() []string, stop func(), ok bool) {
	return nil, func() {}, false
}

// x11Reparented reports whether the window manager has taken the window
// into a frame, its X window's parent no longer the root: a window shown
// with XMapWindow is the root's child until the manager reparents it, and
// the manager may then move it below a title bar. It reports true when no
// manager is running or the tree cannot be asked.
func x11Reparented(dpy ptr, xid uint64) bool {
	if dpy == 0 || xid == 0 || !loadX11Hooks() || x11Hooks.queryTree == nil {
		return true
	}
	var root, parent uint64
	var children ptr
	var n uint32
	if x11Hooks.queryTree(dpy, xid, &root, &parent, &children, &n) == 0 {
		return true
	}
	if children != 0 {
		x11Hooks.free(children)
	}
	if parent == 0 || parent == root {
		if len(xCardinals(dpy, root, "_NET_SUPPORTING_WM_CHECK")) == 0 {
			return true // no window manager: nothing reparents it
		}
		return false
	}
	return true
}
