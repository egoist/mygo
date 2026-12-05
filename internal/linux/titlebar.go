//go:build linux && !android && (amd64 || arm64)

package linux

import (
	"errors"
	"os"
	"strings"
	"unsafe"

	"github.com/egoist/mygo/internal/bridge"
	"github.com/egoist/mygo/internal/platform"
)

// A window with a hidden title bar has no decorations, as a frameless one,
// and the outer pixels of its page resize it. GTK's own title buttons go
// over the page, in an overlay: a header bar for each side of the desktop's
// button layout (gtk-decoration-layout) that has buttons, with its
// background cleared. They look and act as the buttons of the desktop's
// header bars do, and only those the layout names show: GNOME, KDE and Xfce
// keep it in step with their window managers, and users of tiling window
// managers empty it to have none.
//
// A tiling Wayland compositor that decorates windows itself gets no buttons
// at all. Hyprland and Sway say so with the default mode of
// org_kde_kwin_server_decoration_manager, and GTK then asks them to decorate
// a window without decorations too. A tiling compositor, which draws no
// buttons, wants none, whatever the button layout says: GTK reads it from
// GNOME's settings on Wayland, and their default shows close. KWin says so
// too, but it draws title bars, and KDE keeps the layout in step with its
// own: there the window decorates itself and has GTK's buttons, as on
// GNOME, rather than KWin's title bar over its page. KWin is told by
// org_kde_kwin_server_decoration_palette_manager, which only it offers.

// controlsCSS clears the bars around the buttons. With TitleBarHeight, the
// bars take that height instead of the theme's.
const controlsCSS = `headerbar.mygo-window-controls { background: none; border: none; box-shadow: none; }
headerbar.mygo-window-controls.mygo-sized { min-height: 0; }`

// breezeCSS keeps the buttons right on hover under KDE's Breeze theme.
// Breeze draws a title button's glyph from an SVG of 36 px, which a rule of
// the button scales to 18 px at its center, and, on hover, a rule of the
// button swaps in the SVG with its circle. A rule for every button of a
// header bar, `headerbar button:hover:not(:checked):not(:active)
// { background: unset; }`, outranks the first, as GTK counts each :not() as
// a class, so on hover the SVG came at 36 px from the button's corner, cut
// off by it (#2794): the scaling is declared for hover again. Only the
// three buttons the desktop's layout names and Breeze gives its SVGs to
// carry the repair, as the theme's own rules do, so a title button of
// another kind, or another sheet's, keeps its own hover.
const breezeCSS = `headerbar.mygo-window-controls button.titlebutton.minimize:hover,
headerbar.mygo-window-controls button.titlebutton.maximize:hover,
headerbar.mygo-window-controls button.titlebutton.close:hover { background-size: 18px 18px; background-position: center; background-repeat: no-repeat; }`

// windowControls are the title buttons of a window with a hidden title bar.
type windowControls struct {
	overlay ptr    // GtkOverlay of the web view and the bars
	bars    [2]ptr // the header bars at the start and the end, or 0
	room    platform.TitleBar
}

var (
	controlsStyled bool
	// controlsProvider holds the sheet of the controls, loaded again as the
	// theme changes (styleControls). Main thread only.
	controlsProvider ptr
	// controlsSheetLoaded is the sheet styleControls loaded last, for the
	// tests to see the theme's changes reach it. Main thread only.
	controlsSheetLoaded string
)

// controlsSheet is the sheet of the controls under a GTK theme: under a
// Breeze theme (Breeze, Breeze-Dark, Breeze-Light), with its repair.
func controlsSheet(theme string) string {
	if strings.HasPrefix(strings.ToLower(theme), "breeze") {
		return controlsCSS + breezeCSS
	}
	return controlsCSS
}

// controlsSheetRepaired reports whether a sheet of the controls carries
// Breeze's repair, the one reading of it that the unit test and the GUI
// test's hook share (#2794).
func controlsSheetRepaired(sheet string) bool {
	return strings.Contains(sheet, breezeCSS)
}

// gtkTheme returns the theme GTK loads: the one GTK_THEME names, else the
// gtk-theme-name setting's, as GTK chooses.
func gtkTheme() string {
	theme := os.Getenv("GTK_THEME")
	if theme == "" {
		var p ptr
		gObjectGetPtr(gtkSettingsGetDefault(), cs("gtk-theme-name"), unsafe.Pointer(&p), 0)
		return takeStr(p)
	}
	// GTK_THEME may end in the theme's variant, as in Adwaita:dark.
	if i := strings.LastIndexByte(theme, ':'); i >= 0 {
		theme = theme[:i]
	}
	return theme
}

// styleControls loads the controls' sheet for the theme GTK loads. It does
// nothing before the first controls exist. The sheet, of rules of our own
// picked by the theme's name, cannot fail to parse: an error here would
// rather be GTK's own failing, and the provider keeps the sheet before such
// a load anyway (style.go), so the error is dropped and the sheet loaded
// last stays the one the provider has.
func styleControls() {
	if controlsProvider == 0 {
		return
	}
	css := controlsSheet(gtkTheme())
	if err := loadSheet(controlsProvider, css); err != nil {
		return
	}
	controlsSheetLoaded = css
}

// loadSheet loads a style sheet into a provider, reporting GTK's error for
// CSS that does not parse, and GTK not taking a sheet without one, which
// style.go's SetStyleSheet tells apart.
func loadSheet(provider ptr, css string) error {
	var gerr ptr
	if !gtkCssProviderLoadFromData(provider, cs(css), len(css), &gerr) || gerr != 0 {
		if gerr == 0 {
			return errors.New("GTK did not load the style sheet")
		}
		return gErr(gerr)
	}
	return nil
}

// newControls puts an overlay, whose bars hold the title buttons, where the
// web view goes. It comes before the web view, whose first page is told the
// room the buttons take.
func (w *window) newControls() {
	if !controlsStyled {
		controlsProvider = gtkCssProviderNew()
		gtkStyleContextAddProviderForScreen(gtkWidgetGetScreen(w.win), controlsProvider, 600) // GTK_STYLE_PROVIDER_PRIORITY_APPLICATION
		styleControls()
		controlsStyled = true
	}
	w.controls = &windowControls{overlay: gtkOverlayNew()}
	// In the window before the bars: a header bar shows window buttons
	// only inside one.
	gtkBoxPackStart(w.box, w.controls.overlay, true, true, 0)
	w.layoutControls()
}

// layoutControls gives the bars the buttons of the desktop's layout: GTK
// shows each only when the window can do it (maximize when it is
// resizable, close when it is deletable).
func (w *window) layoutControls() {
	c := w.controls
	start, end := buttonLayout()
	if w.b.compositorDecorates {
		start, end = "", ""
	}
	for side, buttons := range [2]string{start, end} {
		bar := c.bars[side]
		if buttons == "" {
			if bar != 0 {
				gtkWidgetDestroy(bar)
				c.bars[side] = 0
			}
			continue
		}
		if bar == 0 {
			bar = w.newControlsBar(side)
			c.bars[side] = bar
		}
		layout := buttons + ":"
		if side == 1 {
			layout = ":" + buttons
		}
		// Also rebuilds the buttons for the window's state.
		gtkHeaderBarSetDecorationLayout(bar, cs(layout))
		gtkWidgetShowAll(bar)
		gtkWidgetSetVisible(bar, w.state&stateFullscreen == 0)
	}
	w.measureControls()
}

func (w *window) newControlsBar(side int) ptr {
	bar := gtkHeaderBarNew()
	gtkHeaderBarSetShowCloseButton(bar, true) // the window buttons
	gtkHeaderBarSetHasSubtitle(bar, false)
	// An empty custom title takes the bar's title out: GTK's own title box
	// always asks room for five characters, title or no title (GTK's
	// MIN_TITLE_CHARS), and nothing draws in it here — the bar would hold
	// that phantom, and the page, told the bar's room, would keep clear of
	// it, a gap before the buttons it cannot see.
	gtkHeaderBarSetCustomTitle(bar, gtkBoxNew(0, 0))
	style := gtkWidgetGetStyleContext(bar)
	gtkStyleContextAddClass(style, cs("mygo-window-controls"))
	if h := w.opts.TitleBarHeight; h > 0 {
		gtkStyleContextAddClass(style, cs("mygo-sized"))
		gtkWidgetSetSizeRequest(bar, -1, int32(h))
	}
	const alignStart, alignEnd = 1, 2
	align := int32(alignEnd)
	if side == 0 {
		align = alignStart
	}
	gtkWidgetSetHalign(bar, align)
	gtkWidgetSetValign(bar, alignStart)
	gtkOverlayAddOverlay(w.controls.overlay, bar)
	connect(bar, "size-allocate", cbControlsAllocated, ptr(w.id))
	return bar
}

// measureControls takes note of the room the bars take, from their
// allocations once GTK laid them out and from their natural sizes before,
// and tells the core when it changed.
func (w *window) measureControls() {
	c := w.controls
	room := platform.TitleBar{Height: w.opts.TitleBarHeight}
	for side, bar := range c.bars {
		if bar == 0 {
			continue
		}
		var a gdkRectangle
		gtkWidgetGetAllocation(bar, &a)
		width, height := a.Width, a.Height
		if width <= 1 { // not allocated yet
			var minimum int32
			gtkWidgetGetPreferredWidth(bar, &minimum, &width)
			gtkWidgetGetPreferredHeight(bar, &minimum, &height)
		}
		if side == 0 {
			room.Left = int(width)
		} else {
			room.Right = int(width)
		}
		if w.opts.TitleBarHeight == 0 {
			room.Height = max(room.Height, int(height))
		}
	}
	// The bars, which hold the buttons, take the title bar's height.
	if room.Left > 0 || room.Right > 0 {
		room.Bottom = room.Height
	}
	if room != c.room {
		c.room = room
		w.h.TitleBarChanged()
	}
}

// fullScreenChanged hides the buttons in full screen, and shows them after.
func (w *window) fullScreenChanged() {
	for _, bar := range w.controls.bars {
		if bar != 0 {
			gtkWidgetSetVisible(bar, w.state&stateFullscreen == 0)
		}
	}
	w.h.TitleBarChanged()
}

func (w *window) TitleBar() platform.TitleBar {
	if w.controls == nil || w.state&stateFullscreen != 0 {
		return platform.TitleBar{}
	}
	return w.controls.room
}

// titleBarScript tells the first page the room of the title buttons, at
// document start.
func (w *window) titleBarScript() string { return bridge.TitleBarScript(w.TitleBar(), w.opts.Zoom) }

// buttonLayout returns the window buttons that gtk-decoration-layout puts at
// the start and at the end of a title bar, such as "close,minimize" and
// "minimize,maximize,close", without the icon and menu it may name.
func buttonLayout() (start, end string) {
	var p ptr
	gObjectGetPtr(gtkSettingsGetDefault(), cs("gtk-decoration-layout"), unsafe.Pointer(&p), 0)
	before, after, _ := strings.Cut(takeStr(p), ":")
	return windowButtons(before), windowButtons(after)
}

// WindowButtons returns the buttons of the desktop's layout, none where a
// tiling compositor decorates windows itself (platform.WindowButtonsBackend).
func (b *Backend) WindowButtons() (start, end []string) {
	if b.compositorDecorates {
		return nil, nil
	}
	s, e := buttonLayout()
	split := func(side string) []string {
		if side == "" {
			return nil
		}
		return strings.Split(side, ",")
	}
	return split(s), split(e)
}

func windowButtons(side string) string {
	var kept []string
	for b := range strings.SplitSeq(side, ",") {
		switch b = strings.TrimSpace(b); b {
		case "minimize", "maximize", "close":
			kept = append(kept, b)
		}
	}
	return strings.Join(kept, ",")
}
