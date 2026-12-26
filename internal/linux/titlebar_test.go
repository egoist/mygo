//go:build linux && !android && (amd64 || arm64 || loong64)

package linux

import (
	"strings"
	"testing"
)

// GNOME's button layouts become GTK's as GTK 3 turned them, which MyGo had
// before GTK 4 where the settings portal names none.
func TestGTKButtonLayout(t *testing.T) {
	for _, c := range []struct{ wm, want string }{
		{":minimize,maximize,close", ":minimize,maximize,close"},
		{"appmenu:close", "menu:close"},
		{"menu:minimize,maximize,close", "icon:minimize,maximize,close"},
		{"close,minimize,maximize:", "close,minimize,maximize:"},
		{"close,spacer,minimize:appmenu", "close,minimize:menu"},
		{"close", "close"},
		{"", ""},
		{":", ":"},
	} {
		if got := gtkButtonLayout(c.wm); got != c.want {
			t.Errorf("gtkButtonLayout(%q) = %q, want %q", c.wm, got, c.want)
		}
	}
}

// A 52 DIP title bar scales the theme's title button icons with it: GTK
// stretches the buttons' boxes with the bar but draws their icons at the
// theme's size, so the CSS sizes the icons themselves (#4402). The base is
// the theme's own title bar and icon, here Default's 47 and 16 DIPs:
// 16 * 52 / 47 rounds to 18. Breeze measures 48 and 18 DIPs, which 52
// scales to 20.
func TestControlsCSSForHeight(t *testing.T) {
	base := controlsBase{bar: 47, icon: 16}
	css := controlsCSSForHeight(52, base)
	for _, want := range []string{
		"headerbar.mygo-window-controls.mygo-height-52 { min-height: 0; }",
		"windowcontrols button > image { -gtk-icon-size: 18px; }",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("controlsCSSForHeight(52) does not contain %q:\n%s", want, css)
		}
	}
	for _, unwanted := range []string{"min-width", "min-height: 18px", "background-size"} {
		if strings.Contains(css, unwanted) {
			t.Errorf("controlsCSSForHeight(52) contains %q for a theme that draws its icons in images:\n%s", unwanted, css)
		}
	}
	breeze := controlsCSSForHeight(52, controlsBase{bar: 48, icon: 18, background: true})
	for _, want := range []string{
		"headerbar.mygo-window-controls.mygo-height-52 { min-height: 0; }",
		"windowcontrols button { background-size: 20px 20px; }",
	} {
		if !strings.Contains(breeze, want) {
			t.Errorf("controlsCSSForHeight(52) for Breeze does not contain %q:\n%s", want, breeze)
		}
	}
	if strings.Contains(breeze, "-gtk-icon-size") {
		t.Errorf("controlsCSSForHeight(52) for Breeze sizes an image it draws transparent:\n%s", breeze)
	}
	if got := controlsClassForHeight(52); got != "mygo-height-52" {
		t.Errorf("controlsClassForHeight(52) = %q, want mygo-height-52", got)
	}
	if width, height := controlsSizeRequest(52); width != -1 || height != 52 {
		t.Errorf("controlsSizeRequest(52) = %d, %d; want -1, 52", width, height)
	}
	// TitleBarHeight 0 keeps the theme's title bar as it is.
	if css := controlsCSSForHeight(0, base); css != "" {
		t.Errorf("controlsCSSForHeight(0) = %q, want no CSS", css)
	}
	// A theme that cannot be measured leaves the theme's icon size alone.
	if css := controlsCSSForHeight(52, controlsBase{}); !strings.Contains(css, "min-height: 0;") || strings.Contains(css, "-gtk-icon-size") {
		t.Errorf("controlsCSSForHeight with no theme metrics = %q, want only min-height", css)
	}
}
