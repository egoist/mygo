package ui

import (
	"github.com/egoist/mygo/internal/i18nlink"
	"github.com/egoist/mygo/internal/reactive"
)

// The language the app shows, as its catalogs' messages and MyGo's own
// strings say themselves in it (i18n.Locale): what reads it in a binding,
// a memo or an effect runs again as it changes, in place, keeping the
// state of the view and the focus. A view's body that reads it, saying a
// message once, has its window make the view anew as it changes (mount).
// Apps that registered no catalog show one language, and follow none.

// languageChanged tells what read the app's language that it changed,
// once a window of an app with catalogs mounted; lastLanguage is the
// language it last told of, "" for the first.
var (
	languageChanged func()
	lastLanguage    string
	// views are the windows following the language.
	views []*engine
	// translated reports whether the app registered catalogs, whose
	// language may change.
	translated = i18nlink.Translated.Load
)

// followLanguage has e's view follow the app's language, where the app
// registered catalogs.
func followLanguage(e *engine) {
	if languageChanged == nil {
		if !translated() {
			return
		}
		languageChanged = reactive.Outside(&i18nlink.LocaleReads, bodyReadLanguage)
	}
	views = append(views, e)
}

// bodyReadLanguage marks the window whose view ran body o, which read the
// app's language: it makes the view anew as the language changes. What a
// layer opened from a handler made, as a menu's items, says the language
// it opens in.
func bodyReadLanguage(o *reactive.Owner) {
	top := o.Root()
	for _, e := range views {
		if e.owner == top {
			e.langInBody = true
		}
	}
}

// tellLanguage tells what read the app's language that it changed, as a
// window hears its language is tag: the app's, which every window hears
// of in turn.
func (e *engine) tellLanguage(tag string) {
	if languageChanged != nil && tag != lastLanguage {
		lastLanguage = tag
		e.handle(languageChanged)
	}
}

// stopLanguage stops e's view following the language, as it closes.
//
//go:noinline
func (e *engine) stopLanguage() {
	for i, v := range views {
		if v == e {
			views = append(views[:i], views[i+1:]...)
			break
		}
	}
}

// focusPath is where an element is in a window's tree: the layer it is
// in (-1 for the view's root) and its index among its parent's children
// at each level from there, to find the element in the same place of a
// view made anew.
type focusPath struct {
	layer int
	steps []int
}

// pathOf returns where id is in the tree, false where it is in none.
func (e *engine) pathOf(id nodeID) (focusPath, bool) {
	var steps []int
	k := id
	for p := e.n(k).parent; p != 0; k, p = p, e.n(p).parent {
		i := 0
		for s := e.n(p).first; s != k && s != 0; s = e.n(s).next {
			if e.n(s).flags&flagRemoved == 0 {
				i++
			}
		}
		steps = append(steps, i)
	}
	layer := -1
	if k != e.root {
		layer = -2
		for i, l := range e.layers {
			if l.root == k {
				layer = i
			}
		}
		if layer == -2 {
			return focusPath{}, false
		}
	}
	for i, j := 0, len(steps)-1; i < j; i, j = i+1, j-1 {
		steps[i], steps[j] = steps[j], steps[i]
	}
	return focusPath{layer, steps}, true
}

// at returns the element at path, 0 where there is none.
func (e *engine) at(path focusPath) nodeID {
	k := e.root
	if path.layer >= 0 {
		if path.layer >= len(e.layers) {
			return 0
		}
		k = e.layers[path.layer].root
	}
	for _, i := range path.steps {
		s := e.n(k).first
		for ; s != 0; s = e.n(s).next {
			if e.n(s).flags&flagRemoved != 0 {
				continue
			}
			if i == 0 {
				break
			}
			i--
		}
		if s == 0 {
			return 0
		}
		k = s
	}
	return k
}
