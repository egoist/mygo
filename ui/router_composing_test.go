package ui

import "testing"

// Leaving a page while an input method still composes a word in one of its
// text inputs asks about it with the word in the input's value, and keeps
// the focus where the page stays.
func TestRouterAsksWithComposedText(t *testing.T) {
	for _, tc := range []struct {
		name  string
		leave func(r *Router)
	}{
		{"back", (*Router).Back},
		{"push", func(r *Router) { r.Push("/other") }},
		{"replace", func(r *Router) { r.Replace("/other") }},
		{"reset", func(r *Router) { r.Reset("/other") }},
		{"gesture", func(r *Router) { r.BeginBack().Finish() }},
	} {
		for _, stay := range []bool{false, true} {
			tt, r, v := composingPage(t, nil)
			var asked []string
			r.BeforeNavigate = func(NavigationEvent) bool {
				asked = append(asked, v.Peek())
				return !stay
			}
			handle(func() { tc.leave(r) })
			tt.Frame()
			if len(asked) != 1 || asked[0] != "one two" {
				t.Errorf("%s, stay %v: asked with %q, want one %q", tc.name, stay, asked, "one two")
			}
			if v.Peek() != "one two" {
				t.Errorf("%s, stay %v: the value is %q", tc.name, stay, v.Peek())
			}
			if stay {
				tt.Type(" three")
				if v.Peek() != "one two three" {
					t.Errorf("%s: typed on into %q, want the input focused, the word once", tc.name, v.Peek())
				}
			}
			tt.Close()
		}
	}
}

// PreventPop follows the word composed, and OnPopAttempt finds it.
func TestRouterPreventPopWithComposedText(t *testing.T) {
	var attempts []string
	var tt *Tester
	tt, r, v := composingPage(t, func(rt *Route, v *Signal[string]) {
		rt.PreventPop(func() bool { return v.Get() == "one two" })
		rt.OnPopAttempt(func() { attempts = append(attempts, v.Peek()) })
	})
	defer tt.Close()
	handle(func() { r.BeginBack().Finish() })
	tt.Frame()
	if len(attempts) != 1 || attempts[0] != "one two" || r.Path() != "/edit" {
		t.Errorf("attempts %q at %s, want one of %q at /edit; the value is %q", attempts, r.Path(), "one two", v.Peek())
	}
}

// Another query is the same page: a word composed in it, as in a search
// field, goes on being composed.
func TestRouterKeepsComposingOnTheSamePage(t *testing.T) {
	tt, r, v := composingPage(t, nil)
	defer tt.Close()
	asked := 0
	r.BeforeNavigate = func(NavigationEvent) bool { asked++; return true }
	handle(func() { r.Replace("/edit?q=one") })
	tt.Frame()
	if asked != 1 || v.Peek() != "one " {
		t.Errorf("asked %d times, the value %q; want 1 and the word still composed", asked, v.Peek())
	}
	tt.Compose("twos", 4)
	tt.Type("twos")
	if v.Peek() != "one twos" {
		t.Errorf("the value is %q, want %q", v.Peek(), "one twos")
	}
}

// composingPage shows a page with a text input holding "one ", and "two"
// composed after it, over another page. page makes more of it.
func composingPage(t *testing.T, page func(rt *Route, v *Signal[string])) (*Tester, *Router, *Signal[string]) {
	t.Helper()
	v := NewSignal("")
	r := NewRouter("/")
	r.Push("/edit")
	tt := NewTester(func() {
		r.View(func(rt *Route) {
			if rt.Path() != "/edit" {
				Text("other")
				return
			}
			if page != nil {
				page(rt, v)
			}
			TextInput(v).Label("Note")
		})
	}, 300, 300)
	tt.Click("Note")
	tt.Type("one ")
	tt.Compose("two", 3)
	if v.Peek() != "one " {
		t.Fatalf("composing: the value is %q", v.Peek())
	}
	return tt, r, v
}
