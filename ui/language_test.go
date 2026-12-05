package ui

import (
	"testing"
	"testing/fstest"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/internal/i18nlink"
	"github.com/egoist/mygo/internal/reactive"
)

// translatedApp has the Testers of the test follow the app's language as
// an app with catalogs does, saying messages of a catalog in English and
// German, as its generated functions do: in i18n.Locale's language. It
// returns the function saying a message and the one changing the app's
// language, which tells tt's window as an app does.
func translatedApp(t *testing.T) (say func(key string, args ...any) string, setLang func(tt *Tester, tag string)) {
	t.Helper()
	cat, err := i18n.NewCatalog(fstest.MapFS{
		"en.json": {Data: []byte(`{"hello": "Hello", "items": "{n} items", "more": "More"}`)},
		"de.json": {Data: []byte(`{"hello": "Hallo", "items": "{n} Dinge", "more": "Mehr"}`)},
	}, "en")
	if err != nil {
		t.Fatal(err)
	}
	lang := "en"
	i18n.SetLocaleFunc(func() string { return lang })
	translated = func() bool { return true }
	t.Cleanup(func() {
		i18n.SetLocaleFunc(nil)
		translated = i18nlink.Translated.Load
		languageChanged, views, lastLanguage = nil, nil, ""
		reactive.Outside(nil, nil)
	})
	say = func(key string, args ...any) string {
		var m map[string]any
		if len(args) > 0 {
			m = map[string]any{"n": args[0]}
		}
		return cat.Format(i18n.Locale(), key, m)
	}
	setLang = func(tt *Tester, tag string) {
		lang = tag
		tt.SetLocale(tag)
	}
	return say, setLang
}

// As the app's language changes, a binding that says a message says it
// again in place: the view is not made anew, so what it made itself (a
// signal made in its body), the focus and an open menu stay.
func TestLanguageSaysBindingsAgainInPlace(t *testing.T) {
	say, setLang := translatedApp(t)
	made := 0
	var count *Signal[int]
	tt := NewTester(func() {
		made++
		count = NewSignal(0)
		text := NewSignal("")
		Column().Children(func() {
			Text(func() string { return say("hello") })
			Text(func() string { return say("items", count.Get()) })
			TextInput(text).Label("Name")
			PopoverMenuButton("File", func(m *Menu) { m.Item("Open") })
		})
	}, 300, 200)
	count.Set(4)
	if err := tt.Focus("Name"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasExactText("Hello") || !tt.HasExactText("4 items") {
		t.Fatalf("before: %q", tt.Texts())
	}
	setLang(tt, "de")
	tt.Frame()
	if !tt.HasExactText("Hallo") || !tt.HasExactText("4 Dinge") || tt.HasExactText("Hello") {
		t.Errorf("after the language changed: %q", tt.Texts())
	}
	if !tt.Focused("Name") {
		t.Error("the focus left the field")
	}
	if err := tt.Click("File"); err != nil {
		t.Fatal(err)
	}
	setLang(tt, "en")
	tt.Frame()
	if !tt.HasExactText("Open") || !tt.HasExactText("Hello") {
		t.Errorf("the menu closed, or the text stayed: %q", tt.Texts())
	}
	if made != 1 {
		t.Errorf("the view was made %d times", made)
	}
	if len(tt.Untracked()) > 0 {
		t.Errorf("untracked reads: %v", tt.Untracked())
	}
}

// A body that says a message once, as views written before 1.0 did, has
// the view made anew as the language changes, so that it says it in the
// new language; the focus stays where it was, what shows of the app's
// signals stays, an open dialog shows again at once, and the same
// language again makes nothing anew.
func TestLanguageRemakesWhatABodySaid(t *testing.T) {
	say, setLang := translatedApp(t)
	made := 0
	count := NewSignal(3)
	open := NewSignal(false)
	name := NewSignal("")
	tt := NewTester(func() {
		made++
		Column().Children(func() {
			Text(say("hello"))
			Textf("%d items", count)
			TextInput(name).Label("Name")
			Dialog(open, func(Element) { Text(say("more")) })
		})
	}, 300, 200)
	count.Set(4)
	if err := tt.Focus("Name"); err != nil {
		t.Fatal(err)
	}
	setLang(tt, "de")
	if made != 2 || !tt.HasExactText("Hallo") || tt.HasExactText("Hello") || !tt.HasExactText("4 items") {
		t.Fatalf("after the language changed: made %d times, %q", made, tt.Texts())
	}
	if !tt.Focused("Name") {
		t.Error("the focus left the field as the view was made anew")
	}
	// A dialog's body that says a message makes the view anew too, and
	// shows again at once, with no motion.
	open.Set(true)
	tt.Frame()
	tt.Advance(time.Second)
	setLang(tt, "en")
	if made != 3 || !tt.HasExactText("More") || tt.Animating() {
		t.Errorf("with the dialog open: made %d times, animating %v, %q", made, tt.Animating(), tt.Texts())
	}
	setLang(tt, "en")
	if made != 3 {
		t.Errorf("the same language made the view %d times", made)
	}
}

// A branch of a Show made after the view, whose body reads the language
// once, has the view made anew as it changes too, as one made with the
// view does.
func TestLanguageRemakesABranchMadeLater(t *testing.T) {
	say, setLang := translatedApp(t)
	made := 0
	on := NewSignal(false)
	tt := NewTester(func() {
		made++
		Show(on, func() { Text(say("hello")) })
	}, 300, 100)
	on.Set(true)
	tt.Frame()
	setLang(tt, "de")
	tt.Frame()
	if made != 2 || !tt.HasExactText("Hallo") {
		t.Errorf("made %d times: %q", made, tt.Texts())
	}
}

// A body that reads the window's language once (Context.Locale) has the
// view made anew as it changes, in an app with no catalogs too.
func TestLanguageRemakesWhatABodyRead(t *testing.T) {
	made := 0
	tt := NewTester(func() {
		made++
		Text("in " + Current().Locale())
	}, 300, 100)
	defer tt.SetLocale("")
	tt.SetLocale("de")
	if made != 2 || !tt.HasExactText("in de") {
		t.Errorf("made %d times: %q", made, tt.Texts())
	}
	// One that reads it only in bindings is not made anew.
	made = 0
	tt2 := NewTester(func() {
		made++
		c := Current()
		Text(func() string { return "in " + c.Locale() })
	}, 300, 100)
	defer tt2.SetLocale("")
	tt2.SetLocale("fr")
	if made != 1 || !tt2.HasExactText("in fr") {
		t.Errorf("made %d times: %q", made, tt2.Texts())
	}
}
