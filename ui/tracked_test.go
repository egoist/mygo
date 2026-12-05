package ui

import (
	"fmt"
	"slices"
	"testing"
)

// A binding reading the window's theme, preferences, zoom, language,
// modifier keys or direction runs again when they change; the view runs
// once, and again only as the language changes (TestLanguageRemakesTheView).
func TestContextGettersTrack(t *testing.T) {
	var made int
	var ctx *Context
	tt := NewTester(func() {
		c := Current()
		ctx = c
		made++
		Text(func() string {
			if c.Theme().Dark {
				return "dark"
			}
			return "light"
		}).Label("theme")
		Text(func() string { return fmt.Sprint(c.Preferences().HighContrast) }).Label("contrast")
		Text(func() string { return fmt.Sprint(c.Zoom()) }).Label("zoom")
		Text(func() string { return c.Locale() }).Label("locale")
		Text(func() string { return fmt.Sprint(c.Modifiers()&Shift != 0) }).Label("shift")
		Text(func() string { return c.Direction().String() }).Label("dir")
	}, 400, 300)
	defer tt.SetLocale("")
	text := func(label, want string) {
		t.Helper()
		if got := tt.e.texts[tt.find(label)]; got != want {
			t.Errorf("%s reads %q, want %q", label, got, want)
		}
	}
	text("theme", "light")
	ctx.SetTheme(DarkTheme())
	tt.Frame()
	text("theme", "dark")
	tt.SetPreferences(Preferences{HighContrast: true})
	tt.Frame()
	text("contrast", "true")
	tt.SetZoom(2)
	text("zoom", "2")
	tt.SetLocale("de-DE")
	text("locale", "de-DE")
	tt.KeyPress(Shift, KeyA)
	tt.Frame()
	text("shift", "true")
	tt.e.setDirection(true)
	tt.Frame()
	text("dir", "rtl")
	if made != 2 {
		t.Errorf("the view ran %d times, want once and once more for the language", made)
	}
}

// As the window's language changes, the view is made anew, so that what
// its body says (a catalog's message) says it in the new language, as
// before 1.0, when the view ran every frame; what it shows from signals
// stays, and a change of the language to the same one remakes nothing.
func TestLanguageRemakesTheView(t *testing.T) {
	hello := map[string]string{"": "Hello", "de": "Hallo"}
	lang := ""
	count := NewSignal(3)
	open := NewSignal(true)
	made := 0
	tt := NewTester(func() {
		made++
		Column().Children(func() {
			Text(hello[lang]) // as locales.Hello() says it
			Textf("%d items", count)
			Dialog(open, func(Element) { Text("In a dialog") })
		})
	}, 300, 100)
	count.Set(4)
	tt.Frame()
	lang = "de"
	tt.SetLocale("de")
	if made != 2 || !tt.HasExactText("Hallo") || tt.HasExactText("Hello") || !tt.HasExactText("4 items") {
		t.Fatalf("after the language changed: made %d times, %q", made, tt.Texts())
	}
	// The dialog the view showed goes, and the one it shows again stays.
	if tt.Animating() {
		t.Error("the view made anew moves in")
	}
	if n := len(tt.e.layers); n != 1 || len(slices.DeleteFunc(tt.Texts(), func(s string) bool { return s != "In a dialog" })) != 1 {
		t.Errorf("%d layers, texts %q", n, tt.Texts())
	}
	tt.SetLocale("de")
	if made != 2 {
		t.Errorf("the same language made the view %d times", made)
	}
	if len(tt.Untracked()) > 0 {
		t.Errorf("untracked reads: %v", tt.Untracked())
	}
}
