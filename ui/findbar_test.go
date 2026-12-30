package ui

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/internal/l10n"
	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/style"
)

func TestFindBar(t *testing.T) {
	open, query, current := NewSignal(false), NewSignal(""), NewSignal(0)
	text := "the cat sat on the mat with the hat"
	count := func() int {
		if q := query.Get(); q != "" {
			return strings.Count(text, q)
		}
		return 0
	}
	var moves *int
	tt := NewTester(func() {
		moves = changes(current)
		Column().Style(style.Grow(1)).Children(func() {
			bar := FindBar(open, query, count, current)
			Shortcut(Cmd, KeyF, func() {
				open.Set(true)
				bar.Focus()
			})
			Text(text)
		})
	}, 600, 300)
	tt.Key(Cmd, KeyF)
	if !open.Peek() || !focusedRole(tt, RoleTextField, "Find") {
		t.Fatalf("Cmd+F: open %v, the field focused %v", open.Peek(), focusedRole(tt, RoleTextField, "Find"))
	}
	tt.Type("the")
	if !tt.HasText("1 of 3") {
		t.Fatalf("typed: %q", tt.Texts())
	}
	tt.Key(0, KeyEnter)
	tt.Key(0, KeyEnter)
	if current.Peek() != 2 || !tt.HasText("3 of 3") {
		t.Fatalf("Enter twice: %d", current.Peek())
	}
	tt.Key(0, KeyEnter)
	if current.Peek() != 0 {
		t.Fatalf("round the end: %d", current.Peek())
	}
	tt.Key(Shift, KeyEnter)
	if current.Peek() != 2 || *moves != 4 {
		t.Fatalf("Shift+Enter: %d (%d moves)", current.Peek(), *moves)
	}
	if macKeys {
		tt.Key(Cmd, KeyG)
	} else {
		// From the field, which leaves function keys to shortcuts.
		tt.Key(0, KeyF3)
	}
	if current.Peek() != 0 {
		t.Errorf("the next match's shortcut: %d", current.Peek())
	}
	if macKeys {
		tt.Key(Shift|Cmd, KeyG)
	} else {
		tt.Key(Shift, KeyF3)
	}
	if current.Peek() != 2 {
		t.Errorf("the previous match's shortcut: %d", current.Peek())
	}
	tt.Click("Next")
	if current.Peek() != 0 {
		t.Errorf("Next: %d", current.Peek())
	}
	// Fewer matches keep the current one among them.
	current.Set(2)
	query.Set("the c")
	tt.Frame()
	if current.Peek() != 0 || !tt.HasText("1 of 1") {
		t.Errorf("one match: %d, %q", current.Peek(), tt.Texts())
	}
	tt.Click("Find")
	tt.Key(0, KeyEscape)
	if open.Peek() {
		t.Error("Escape left the bar open")
	}
	// Opened again, it focuses the field with what was found before chosen.
	tt.Key(Cmd, KeyF)
	tt.Type("x")
	if query.Peek() != "x" {
		t.Errorf("typed over the last query: %q", query.Peek())
	}
	tt.Type("yz")
	if !tt.HasText("No matches") {
		t.Errorf("no matches: %q", tt.Texts())
	}
	tree := accessOn(tt)
	accessNode(t, tree, RoleStatus, "No matches")
	accessNode(t, tree, RoleToolbar, "Find")
	if n := accessNode(t, tree, RoleButton, "Next"); n.States&platform.AccessDisabled == 0 {
		t.Errorf("Next with no matches: %+v", n)
	}
	tt.Click("Done")
	if open.Peek() {
		t.Error("Done left the bar open")
	}
}

func TestFindBarFocusAgain(t *testing.T) {
	finding, query, match := NewSignal(false), NewSignal(""), NewSignal(0)
	text := NewSignal("")
	var focusText func()
	var bar *FindBarElement
	tt := NewTester(func() {
		Shortcut(Cmd, KeyF, func() {
			finding.Set(true)
			bar.Focus()
		})
		Column().Children(func() {
			bar = FindBar(finding, query, func() int { return 0 }, match)
			in := TextInput(text).Label("Text")
			focusText = func() { in.Focus() }
		})
	}, 600, 300)
	tt.Key(Cmd, KeyF)
	tt.Frame()
	tt.Type("a")
	focusText()
	tt.Frame()
	// With the bar already open and focus in the document, Cmd+F returns to
	// the find field with its query selected to type over.
	tt.Key(Cmd, KeyF)
	tt.Frame()
	tt.Type("b")
	if query.Peek() != "b" || text.Peek() != "" {
		t.Fatalf("Cmd+F from document: query %q, text %q", query.Peek(), text.Peek())
	}
	// With the find field already focused and nothing selected, Cmd+F selects
	// the whole query again.
	tt.Key(Cmd, KeyF)
	tt.Type("c")
	if query.Peek() != "c" {
		t.Fatalf("Cmd+F while focused: query %q, want c", query.Peek())
	}
	// Setting query and calling Focus in the same batch (in either order)
	// selects the full new query rather than the old length.
	focusText()
	handle(func() {
		bar.Focus()
		query.Set("hello world")
	})
	tt.Type("x")
	if query.Peek() != "x" {
		t.Fatalf("Focus before query.Set: query %q, want x", query.Peek())
	}
	focusText()
	handle(func() {
		query.Set("second query")
		bar.Focus()
	})
	tt.Type("y")
	if query.Peek() != "y" {
		t.Fatalf("query.Set before Focus: query %q, want y", query.Peek())
	}
}

func TestFindBarFocusClosedAndInvalid(t *testing.T) {
	show, open, query, match := NewSignal(true), NewSignal(false), NewSignal("abc"), NewSignal(0)
	text := NewSignal("")
	var bar *FindBarElement
	var doc Element
	tt := NewTester(func() {
		Column().Children(func() {
			Show(show, func() {
				bar = FindBar(open, query, func() int { return 0 }, match)
			})
			doc = TextInput(text).Label("Doc")
		})
	}, 600, 300)
	doc.Focus()
	tt.Frame()
	// Calling Focus while closed leaves the bar closed and focus untouched.
	bar.Focus()
	if open.Peek() {
		t.Fatal("Focus opened a closed FindBar")
	}
	tt.Type("ok")
	if text.Peek() != "ok" {
		t.Fatalf("Focus while closed stole focus: doc %q", text.Peek())
	}
	// Nil and unmounted FindBarElements are safe no-ops.
	(*FindBarElement)(nil).Focus()
	open.Set(true)
	tt.Frame()
	show.Set(false)
	tt.Frame()
	bar.Focus()
	// Passing more than one FocusOptions panics like Element.Focus.
	func() {
		defer func() {
			if recover() == nil {
				t.Error("Focus with two FocusOptions did not panic")
			}
		}()
		bar.Focus(FocusOptions{}, FocusOptions{})
	}()
}

func TestFindBarClosedTakesNoSpaceAndStyle(t *testing.T) {
	open, query, match := NewSignal(false), NewSignal(""), NewSignal(0)
	var content Element
	var bar *FindBarElement
	tt := NewTester(func() {
		Column().Style(style.Gap(12)).Children(func() {
			bar = FindBar(open, query, func() int { return 0 }, match).Style(style.Padding(4))
			content = Text("Body")
		})
	}, 600, 300)
	if y := content.Bounds().Y; y != 0 {
		t.Fatalf("closed FindBar shifted sibling to Y=%v", y)
	}
	open.Set(true)
	tt.Frame()
	if bar.Bounds().H <= 0 || content.Bounds().Y <= bar.Bounds().H {
		t.Fatalf("open FindBar bounds %+v, body %+v", bar.Bounds(), content.Bounds())
	}
}

func TestFindBarOptionsAndExtra(t *testing.T) {
	open := NewSignal(false)
	query := NewSignal("")
	current := NewSignal(0)
	caseSens := NewSignal(false)
	wholeWord := NewSignal(false)
	useRegex := NewSignal(false)
	scope := NewSignal("all")
	found := &TextHighlight{
		Terms:         func() []string { return []string{query.Get()} },
		Current:       current.Get,
		CaseSensitive: caseSens.Get,
		WholeWord:     wholeWord.Get,
		Regexp: func(expr string) (TextMatcher, error) {
			if !useRegex.Get() {
				return nil, nil
			}
			return regexp.Compile(expr)
		},
	}
	tt := NewTester(func() {
		Column().Style(style.Grow(1)).Children(func() {
			bar := FindBar(open, query, found.Count, current).
				CaseSensitive(caseSens).
				WholeWord(wholeWord).
				Regexp(useRegex).
				Invalid(func() bool { return found.Err() != nil }).
				Extra(func() {
					SelectNamed(scope, []string{"all", "body"}, func(v string) string {
						if v == "body" {
							return "Body"
						}
						return "All"
					}).Label("Scope")
				})
			Shortcut(Cmd, KeyF, func() {
				open.Set(true)
				bar.Focus()
			})
			Column().HighlightText(found).Children(func() {
				Show(func() bool { return scope.Get() == "all" }, func() {
					Text("Header FOO")
				})
				Text("Body foo foobar bar [x")
			})
		})
	}, 800, 300)
	t.Cleanup(func() { tt.SetLocale("") })
	step := func() {
		tt.Advance(16 * time.Millisecond)
		tt.Advance(16 * time.Millisecond)
	}

	tt.Key(Cmd, KeyF)
	step()
	tt.Type("foo")
	step()
	// "Header FOO" + "Body foo foobar" => 3 case-insensitive substring matches.
	if !tt.HasText("1 of 3") {
		t.Fatalf("initial foo: texts=%q", tt.Texts())
	}

	// Toggle Match case: misses "FOO", leaving "foo" and "foobar" (2 matches).
	tt.Click("Match case")
	step()
	if !caseSens.Peek() || !tt.HasText("1 of 2") {
		t.Fatalf("after Match case: caseSens=%v texts=%q", caseSens.Peek(), tt.Texts())
	}
	tree := accessOn(tt)
	if n := accessNode(t, tree, RoleButton, "Match case"); n.States&platform.AccessChecked == 0 {
		t.Errorf("Match case button not checked: %+v", n)
	}

	// Toggle Match whole word: misses "foobar", leaving only "foo" (1 match).
	tt.Click("Match whole word")
	step()
	if !wholeWord.Peek() || !tt.HasText("1 of 1") {
		t.Fatalf("after Match whole word: wholeWord=%v texts=%q", wholeWord.Peek(), tt.Texts())
	}

	// Toggle Use regular expression and type "foo|bar": matches "foo" and "bar" (2 matches).
	tt.Click("Use regular expression")
	step()
	// Cmd+F returns focus to the query field with the existing query selected.
	tt.Key(Cmd, KeyF)
	step()
	tt.Type("foo|bar")
	step()
	if !useRegex.Peek() || query.Peek() != "foo|bar" || !tt.HasText("1 of 2") {
		t.Fatalf("after Regexp foo|bar: useRegex=%v query=%q texts=%q", useRegex.Peek(), query.Peek(), tt.Texts())
	}

	// Invalid regular expression: field marked invalid, status says "Invalid", Next/Previous disabled.
	query.Set("[")
	step()
	if !tt.HasText("Invalid") {
		t.Fatalf("invalid regex status: texts=%q", tt.Texts())
	}
	tree = accessOn(tt)
	if field := accessNode(t, tree, RoleTextField, "Find"); field.States&platform.AccessInvalid == 0 {
		t.Errorf("invalid regex did not mark field invalid: %+v", field)
	}
	if next := accessNode(t, tree, RoleButton, "Next"); next.States&platform.AccessDisabled == 0 {
		t.Errorf("Next should be disabled while invalid: %+v", next)
	}
	accessNode(t, tree, RoleStatus, "Invalid")

	// Locale changes translate toggle labels and Invalid status dynamically.
	tt.SetLocale("ja")
	step()
	tx := l10n.In("ja")
	tree = accessOn(tt)
	accessNode(t, tree, RoleButton, tx.MatchCase())
	accessNode(t, tree, RoleButton, tx.MatchWholeWord())
	accessNode(t, tree, RoleButton, tx.UseRegularExpression())
	accessNode(t, tree, RoleStatus, tx.Invalid())
	tt.SetLocale("")
	step()

	// Turning Regexp off recovers from invalid state and matches literal "[" (wholeWord off).
	tt.Click("Match whole word")
	tt.Click("Use regular expression")
	step()
	if !tt.HasText("1 of 1") {
		t.Fatalf("literal [ after turning regex off: texts=%q", tt.Texts())
	}
	tree = accessOn(tt)
	if field := accessNode(t, tree, RoleTextField, "Find"); field.States&platform.AccessInvalid != 0 {
		t.Errorf("field stayed invalid after recovery: %+v", field)
	}

	// Extra slot control (SelectNamed scope picker) works inside the bar,
	// Escape closes its popup without closing FindBar, and picking a scope updates matches.
	caseSens.Set(false)
	query.Set("foo")
	step()
	if !tt.HasText("1 of 3") {
		t.Fatalf("all scope foo: texts=%q", tt.Texts())
	}
	tt.Click("Scope")
	step()
	tt.Key(0, KeyEscape)
	step()
	if !open.Peek() {
		t.Fatal("Escape while Select popup was open closed FindBar")
	}
	tt.Click("Scope")
	step()
	tt.Click("Body")
	step()
	if scope.Peek() != "body" || !tt.HasText("1 of 2") {
		t.Fatalf("body scope foo: scope=%q texts=%q", scope.Peek(), tt.Texts())
	}

	// Closing and reopening preserves toggle states and extra controls.
	tt.Click("Done")
	step()
	if open.Peek() {
		t.Fatal("Done left bar open")
	}
	tt.Key(Cmd, KeyF)
	step()
	if !tt.HasText("Aa") || !tt.HasText("ab") || !tt.HasText(".*") || !tt.HasText("Body") {
		t.Fatalf("reopened bar lost controls: %q", tt.Texts())
	}
	if u, w, s := tt.Untracked(), tt.OwnedWrites(), tt.StaticEffects(); len(u) != 0 || len(w) != 0 || len(s) != 0 {
		t.Errorf("reactivity issues: untracked=%v ownedWrites=%v staticEffects=%v", u, w, s)
	}
}

func TestFindBarOptionsAlreadyOpenAndNil(t *testing.T) {
	open := NewSignal(true)
	query := NewSignal("a")
	current := NewSignal(0)
	cs, ww, re := NewSignal(true), NewSignal(false), NewSignal(false)
	bad := NewSignal(true)
	var bar *FindBarElement
	tt := NewTester(func() {
		Column().Children(func() {
			// Options chained after FindBar when open is already true must render immediately.
			bar = FindBar(open, query, func() int { return 2 }, current).
				CaseSensitive(cs).
				WholeWord(ww).
				Regexp(re).
				Invalid(bad).
				Extra(func() { Text("ExtraSlot") })
		})
	}, 800, 200)
	if !tt.HasText("Aa") || !tt.HasText("ab") || !tt.HasText(".*") || !tt.HasText("ExtraSlot") || !tt.HasText("Invalid") {
		t.Fatalf("already-open chained options missing: %q", tt.Texts())
	}
	// While Invalid is true, Enter must not step current even though matches returns 2.
	tt.Key(0, KeyEnter)
	if current.Peek() != 0 {
		t.Fatalf("stepped while invalid: current=%d", current.Peek())
	}
	bad.Set(false)
	tt.Frame()
	if !tt.HasText("1 of 2") {
		t.Fatalf("clearing invalid did not show count: %q", tt.Texts())
	}
	// Passing nil removes options cleanly.
	bar.CaseSensitive(nil).WholeWord(nil).Regexp(nil).Extra(nil)
	tt.Frame()
	if tt.HasText("Aa") || tt.HasText("ab") || tt.HasText(".*") || tt.HasText("ExtraSlot") {
		t.Fatalf("nil options remained visible: %q", tt.Texts())
	}
	// Nil receiver is a safe no-op.
	var nilBar *FindBarElement
	nilBar.Style(style.Padding(4)).CaseSensitive(cs).WholeWord(ww).Regexp(re).Invalid(true).Extra(func() {})
}
