//go:build linux && !android && (amd64 || arm64)

package linux

import (
	"strings"
	"testing"
	"unsafe"
)

// The controls' sheet carries Breeze's repair under a Breeze theme only:
// under another theme, the buttons hover as the theme draws them (#2794).
func TestControlsSheet(t *testing.T) {
	for _, tc := range []struct {
		theme  string
		breeze bool
	}{
		{"Breeze", true},
		{"Breeze-Dark", true},
		{"Breeze-Light", true},
		{"breeze-light", true},
		{"Adwaita", false},
		{"Yaru", false},
		{"", false},
	} {
		sheet := controlsSheet(tc.theme)
		if !strings.HasPrefix(sheet, controlsCSS) {
			t.Errorf("controlsSheet(%q) does not start with the controls' own rules", tc.theme)
		}
		if got := controlsSheetRepaired(sheet); got != tc.breeze {
			t.Errorf("controlsSheet(%q) carries Breeze's repair: %v, want %v", tc.theme, got, tc.breeze)
		}
	}
}

// Every sheet the controls can load parses, under Breeze and not, so that
// the buttons are never without their rules (#2794): a sheet that does not
// parse would leave the provider empty.
func TestControlsSheetLoads(t *testing.T) {
	if err := load(); err != nil {
		t.Skip(err)
	}
	for _, sheet := range []string{controlsCSS, controlsCSS + breezeCSS} {
		provider := gtkCssProviderNew()
		if err := loadSheet(provider, sheet); err != nil {
			t.Errorf("the controls' sheet does not load: %v", err)
		}
		gObjectUnref(provider)
	}
}

// GTK_THEME names the theme GTK loads over the setting, without the variant
// it may end in: under GTK_THEME=Adwaita:dark, a Breeze setting repairs
// nothing, and GTK_THEME=Breeze:dark names Breeze still.
func TestGTKThemeFromEnvironment(t *testing.T) {
	for env, want := range map[string]string{
		"Breeze": "Breeze", "Breeze:dark": "Breeze",
		"Adwaita:dark": "Adwaita", "Yaru:light": "Yaru",
	} {
		t.Setenv("GTK_THEME", env)
		if got := gtkTheme(); got != want {
			t.Errorf("gtkTheme() with GTK_THEME=%s = %q, want %q", env, got, want)
		}
	}
}

// Without GTK_THEME, the theme comes from the gtk-theme-name setting, and
// the sheet of the controls follows it; that a change of the setting
// reloads the sheet itself is the GUI test's (internal/e2e). The setting
// changes in-process only, restored after.
func TestGTKThemeFollowsSetting(t *testing.T) {
	if err := load(); err != nil {
		t.Skip(err)
	}
	if !gtkInitCheck(0, 0) {
		t.Skip("no display for GTK's settings")
	}
	// The setting counts only without GTK_THEME naming a theme over it.
	t.Setenv("GTK_THEME", "")
	settings := gtkSettingsGetDefault()
	var name ptr
	gObjectGetPtr(settings, cs("gtk-theme-name"), unsafe.Pointer(&name), 0)
	before := takeStr(name)
	if before == "" {
		t.Skip("the desktop names no theme")
	}
	defer gObjectSetStr(settings, cs("gtk-theme-name"), cs(before), 0)
	for _, theme := range []string{before, "Breeze", "Adwaita", before} {
		gObjectSetStr(settings, cs("gtk-theme-name"), cs(theme), 0)
		if got := gtkTheme(); got != theme {
			t.Errorf("gtkTheme() with the setting at %q = %q", theme, got)
			break
		}
		// The sheet follows the theme: under Breeze it carries the repair.
		if got, want := controlsSheetRepaired(controlsSheet(gtkTheme())), strings.HasPrefix(strings.ToLower(theme), "breeze"); got != want {
			t.Errorf("the controls' sheet under %q carries the repair: %v, want %v", theme, got, want)
		}
	}
}
