//go:build linux && !android && (amd64 || arm64 || loong64)

package linux

import "fmt"

// controlsBase is the theme's own sizing of a title bar and its window
// controls, in DIPs: the height of a header bar, and the size of the icon
// a title button draws. background is set when the theme draws that icon
// as the button's background image, as Breeze does, rather than in its
// image child.
type controlsBase struct {
	bar, icon  int
	background bool
}

// controlsClassForHeight names the CSS class that sizes a hidden title
// bar's header bars at height.
func controlsClassForHeight(height int) string {
	return fmt.Sprintf("mygo-height-%d", height)
}

// controlsSizeRequest returns the size a hidden title bar's header bar asks
// GTK for at height: its natural width, and height.
func controlsSizeRequest(height int) (int32, int32) {
	return -1, int32(height)
}

// controlsCSSForHeight returns the CSS that gives a hidden title bar's
// header bars, and their window controls, the sizes TitleBarHeight asks
// for. The theme's own title bar height and icon size, measured before
// TitleBarHeight resizes a bar, keep the buttons at the theme's proportion
// of the bar: GTK stretches a button's box with its header bar but draws
// its icon at the theme's size, so the icon would stay small in a taller
// bar (#4402).
func controlsCSSForHeight(height int, base controlsBase) string {
	if height <= 0 {
		return ""
	}
	class := "headerbar.mygo-window-controls." + controlsClassForHeight(height)
	icon := 0
	if base.bar > 0 && base.icon > 0 {
		icon = (base.icon*height + base.bar/2) / base.bar
	}
	if icon <= 0 {
		return class + " { min-height: 0; }"
	}
	if base.background {
		return fmt.Sprintf(`%[1]s { min-height: 0; }
%[1]s windowcontrols button { background-size: %[2]dpx %[2]dpx; }`, class, icon)
	}
	return fmt.Sprintf(`%[1]s { min-height: 0; }
%[1]s windowcontrols button > image { -gtk-icon-size: %[2]dpx; }`, class, icon)
}

// controlsTheme remembers the metrics measured for a GTK theme, so that
// every window of the theme measures them once. Main thread only.
var controlsTheme struct {
	name string
	base controlsBase
}

// controlsBaseOfTheme returns the theme's own title bar and window control
// sizes, measured from a header bar it never shows. Main thread only.
func controlsBaseOfTheme() controlsBase {
	name := ""
	if settings := gtkSettingsGetDefault(); settings != 0 {
		name = gtkThemeName(settings)
	}
	if name == controlsTheme.name && controlsTheme.base.bar > 0 {
		return controlsTheme.base
	}
	controlsTheme.name, controlsTheme.base = name, measureControlsBase()
	return controlsTheme.base
}

// measureControlsBase measures the theme's own header bar and the icon of
// one of its window controls, in DIPs. GTK lays a header bar's buttons out
// only in a window, which it never shows here. A temporary sheet clears
// the image's min size, so that a theme which pads its image into a hover
// circle, as Default does, gives the icon's own size rather than the
// circle's.
func measureControlsBase() controlsBase {
	clear := gtkCSSProviderNew()
	gtkCSSProviderLoadFromString(clear, cs("headerbar.mygo-measuring windowcontrols button > image { min-width: 0; min-height: 0; }"))
	display := gdkDisplayGetDefault()
	gtkStyleContextAddProviderForDisplay(display, clear, priorityUser)
	defer func() {
		gtkStyleContextRemoveProviderForDisplay(display, clear)
		gObjectUnref(clear)
	}()
	win := gtkWindowNew()
	defer gtkWindowDestroy(win)
	bar := gtkHeaderBarNew()
	gtkWidgetAddCSSClass(bar, cs("mygo-measuring"))
	gtkHeaderBarSetDecorationLayout(bar, cs(":close"))
	gtkWidgetAddCSSClass(bar, cs("titlebar"))
	gtkWindowSetTitlebar(win, bar)
	var minimum, width, height int32
	gtkWidgetMeasure(bar, gtkOrientationHorizontal, -1, &minimum, &width, nil, nil)
	gtkWidgetMeasure(bar, gtkOrientationVertical, width, &minimum, &height, nil, nil)
	base := controlsBase{bar: int(height)}
	_, buttons := buttonsOf(bar)
	if len(buttons) == 0 {
		return base
	}
	button := buttons[0]
	image := gtkWidgetGetFirstChild(button)
	var color gdkRGBA
	background := false
	if controlsStyleBound() {
		if ctx := gtkWidgetGetStyleContext(button); ctx != 0 {
			var padding, border, margin gtkBorder
			gtkStyleContextGetPadding(ctx, &padding)
			gtkStyleContextGetBorder(ctx, &border)
			gtkStyleContextGetMargin(ctx, &margin)
			if image != 0 {
				if ictx := gtkWidgetGetStyleContext(image); ictx != 0 {
					gtkStyleContextGetColor(ictx, &color)
					background = color.A == 0
				}
			}
			if background {
				// The theme draws the icon as the button's background
				// image (Breeze), so the image child's size is not the
				// icon's: the button's content box is.
				var minimumWidth, naturalWidth, minimumHeight, naturalHeight int32
				gtkWidgetMeasure(button, gtkOrientationHorizontal, -1, &minimumWidth, &naturalWidth, nil, nil)
				gtkWidgetMeasure(button, gtkOrientationVertical, naturalWidth, &minimumHeight, &naturalHeight, nil, nil)
				icon := int(naturalHeight) - int(padding.Top) - int(padding.Bottom) -
					int(border.Top) - int(border.Bottom) - int(margin.Top) - int(margin.Bottom)
				if icon > 0 {
					base.icon, base.background = icon, true
				}
				return base
			}
		}
	}
	if image != 0 {
		var imageWidth, imageHeight int32
		gtkWidgetMeasure(image, gtkOrientationHorizontal, -1, nil, &imageWidth, nil, nil)
		gtkWidgetMeasure(image, gtkOrientationVertical, imageWidth, nil, &imageHeight, nil, nil)
		if icon := max(int(imageWidth), int(imageHeight)); icon > 0 {
			base.icon = icon
		}
	}
	return base
}

// GtkBorder holds the padding, border or margin GTK resolves for a
// widget, in its left, right, top and bottom fields.
type gtkBorder struct {
	Left, Right, Top, Bottom int16
}

var (
	gtkStyleContextGetPadding func(ctx ptr, padding *gtkBorder)
	gtkStyleContextGetBorder  func(ctx ptr, border *gtkBorder)
	gtkStyleContextGetMargin  func(ctx ptr, margin *gtkBorder)
	gtkStyleContextGetColor   func(ctx ptr, color *gdkRGBA)
	controlsStyleBindable     bool
	controlsStyleBoundOnce    bool
)

// controlsStyleBound binds what measureControlsBase reads a button's
// padding, border and margin, and its image's color, with.
func controlsStyleBound() bool {
	if !controlsStyleBoundOnce {
		controlsStyleBoundOnce = true
		if gtkWidgetGetStyleContext == nil {
			bind(libGTK, &gtkWidgetGetStyleContext, "gtk_widget_get_style_context")
		}
		controlsStyleBindable = gtkWidgetGetStyleContext != nil &&
			bind(libGTK, &gtkStyleContextGetPadding, "gtk_style_context_get_padding") &&
			bind(libGTK, &gtkStyleContextGetBorder, "gtk_style_context_get_border") &&
			bind(libGTK, &gtkStyleContextGetMargin, "gtk_style_context_get_margin") &&
			bind(libGTK, &gtkStyleContextGetColor, "gtk_style_context_get_color")
	}
	return controlsStyleBindable
}
