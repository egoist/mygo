package ui

import (
	"slices"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/reactive"
	"github.com/egoist/mygo/style"
)

// findLook is the look of find bars, made as the first of them is
// (lazy).
type findLook struct {
	findBarStyle         style.Attr
	findInputStyle       style.Attr
	findToggleGroupStyle style.Attr
	findToggleStyle      style.Attr
	findStatusStyle      style.Attr
	findStepStyle        style.Attr
}

var findLookOf lazy[findLook]

func findLooks() *findLook {
	return findLookOf.get(func() findLook {
		return findLook{
			findBarStyle: style.Of(
				style.Direction(style.Horizontal), style.Align(style.Center), style.Gap(8), style.Padding(6, 12), style.NoShrink(true),
				style.Background(style.Palette.Surface),
			),
			findInputStyle:       style.Of(style.Grow(1), style.MinWidth(100), style.MaxWidth(360), style.Padding(6, 10, 6, 28)),
			findToggleGroupStyle: style.Of(style.Direction(style.Horizontal), style.Align(style.Center), style.Gap(4), style.NoShrink(true)),
			findToggleStyle: style.Of(
				buttonStyle.get(), style.Padding(6, 8),
				style.Checked(style.Background(style.Palette.Accent), style.BorderColor(style.Palette.Accent), style.TextColor(style.Palette.AccentText)),
			),
			findStatusStyle: style.Of(style.MinWidth(72), style.TextColor(style.Palette.TextMuted), style.NoWrap(true)),
			findStepStyle:   style.Of(buttonStyle.get(), style.Padding(6, 8)),
		}
	})
}

// FindBarElement is a FindBar: the box holding the bar while open, which
// Style lays out, with Focus to bring the keyboard back to its field, and
// chainable methods for search toggles (CaseSensitive, WholeWord, Regexp),
// invalid-query feedback (Invalid), and app-specific controls (Extra).
type FindBarElement struct {
	Element
	open         *Signal[bool]
	refocus      *Signal[uint64]
	focusOpts    []FocusOptions
	optsVer      *Signal[uint64]
	caseSens     *Signal[bool]
	wholeWord    *Signal[bool]
	regex        *Signal[bool]
	extra        func()
	invalid      *Signal[bool]
	invalidOwner *reactive.Owner
}

// Style sets the bar's style, as Element.Style does.
func (f *FindBarElement) Style(attrs ...style.Attr) *FindBarElement {
	if f == nil {
		return nil
	}
	f.Element.Style(attrs...)
	return f
}

// CaseSensitive adds a "Match case" toggle button ("Aa") to the bar,
// bound to on. Passing nil removes it.
func (f *FindBarElement) CaseSensitive(on *Signal[bool]) *FindBarElement {
	if f == nil || !f.Valid() {
		return f
	}
	f.caseSens = on
	f.optsVer.Set(f.optsVer.Peek() + 1)
	return f
}

// WholeWord adds a "Match whole word" toggle button ("ab") to the bar,
// bound to on. Passing nil removes it.
func (f *FindBarElement) WholeWord(on *Signal[bool]) *FindBarElement {
	if f == nil || !f.Valid() {
		return f
	}
	f.wholeWord = on
	f.optsVer.Set(f.optsVer.Peek() + 1)
	return f
}

// Regexp adds a "Use regular expression" toggle button (".*") to the bar,
// bound to on. Passing nil removes it.
func (f *FindBarElement) Regexp(on *Signal[bool]) *FindBarElement {
	if f == nil || !f.Valid() {
		return f
	}
	f.regex = on
	f.optsVer.Set(f.optsVer.Peek() + 1)
	return f
}

// Invalid marks the find field invalid, shows "Invalid" in place of the
// match count, and disables stepping while v is true, as when a regular
// expression query fails to compile. v is a bool, or a function, signal or
// memo giving one.
func (f *FindBarElement) Invalid[V BoolValue](v V) *FindBarElement {
	if f == nil || !f.Valid() {
		return f
	}
	if f.invalidOwner != nil {
		f.invalidOwner.Dispose()
		f.invalidOwner = nil
	}
	owner := reactive.NewRoot()
	f.invalidOwner = owner
	owner.Run(func() { bindBool(v, f.invalid.Set) })
	return f
}

// Extra builds additional app-specific controls (such as a scope picker)
// inside the bar, after any search toggles and before the match count.
// Passing nil removes them.
func (f *FindBarElement) Extra(fn func()) *FindBarElement {
	if f == nil || !f.Valid() {
		return f
	}
	f.extra = fn
	f.optsVer.Set(f.optsVer.Peek() + 1)
	return f
}

// Focus gives the bar's find field the keyboard focus with the query
// selected, ready to type over, while the bar is open. Call it beside
// open.Set(true) in a shortcut or button so pressing Cmd+F again while
// the bar is open returns to its field:
//
//	bar := ui.FindBar(finding, query, func() int { return len(found.Get()) }, match)
//	ui.Shortcut(ui.Cmd, ui.KeyF, func() {
//		finding.Set(true)
//		bar.Focus()
//	})
func (f *FindBarElement) Focus(options ...FocusOptions) {
	if len(options) > 1 {
		panic("ui: Focus takes at most one FocusOptions")
	}
	if f == nil || !f.Valid() || !f.open.Peek() {
		return
	}
	f.focusOpts = slices.Clone(options)
	f.refocus.Set(f.refocus.Peek() + 1)
}

// FindBar shows a bar for finding text while open is true, as Safari's and
// Xcode's: a field of query, which takes the focus as the bar opens with
// the last query selected, how many matches there are, previous and next
// buttons choosing current among them, and Done. Enter in the field goes
// to the next match, Shift+Enter to the previous, as do Cmd+G and
// Shift+Cmd+G on macOS, F3 and Shift+F3 elsewhere, round the ends; Escape
// and Done close the bar. The app finds: matches counts the matches of
// query, which the bar follows, and the app shows match current, from 0,
// which the bar keeps below the count. Assistive technology hears the
// count as it changes.
//
// Chain CaseSensitive, WholeWord, Regexp, Invalid and Extra on the
// returned element to show search option toggles, invalid-query feedback,
// or app-specific controls such as a scope picker.
//
// Call Focus on the returned element beside open.Set(true) so pressing
// Cmd+F again while the bar is open returns to its field with the query
// selected:
//
//	found := ui.NewMemo(func() []int { return find(doc.Get(), query.Get()) })
//	bar := ui.FindBar(finding, query, func() int { return len(found.Get()) }, match)
//	ui.Shortcut(ui.Cmd, ui.KeyF, func() {
//		finding.Set(true)
//		bar.Focus()
//	})
func FindBar(open *Signal[bool], query *Signal[string], matches func() int, current *Signal[int]) *FindBarElement {
	c := cur()
	e := c.e
	f := c.formatsOf()
	fb := &FindBarElement{
		open:    open,
		refocus: NewSignal[uint64](0).OwnedWrite(),
		optsVer: NewSignal[uint64](0).OwnedWrite(),
		invalid: NewSignal(false).OwnedWrite(),
	}
	OnCleanup(func() {
		if fb.invalidOwner != nil {
			fb.invalidOwner.Dispose()
			fb.invalidOwner = nil
		}
	})
	wrap := c.add(kindBox).baseStyle(style.NoShrink(true)).Hidden(func() bool { return !open.Get() })
	fb.Element = wrap
	wrap.Children(func() {
		Show(open, func() {
			OnCleanup(func() { fb.focusOpts = nil })
			bar := c.add(kindBox).baseStyle(findLooks().findBarStyle).Role(RoleToolbar).Label(func() string { return f.texts().Find() })
			count := NewMemo(matches)
			// current stays a match.
			Watch(func() [2]int { return [2]int{count.Get(), current.Get()} }, func(ni, _ [2]int) {
				if n, i := ni[0], ni[1]; i >= n && i > 0 || i < 0 {
					current.Set(max(0, min(i, n-1)))
				}
			})
			step := func(d int) {
				if fb.invalid.Peek() {
					return
				}
				if n := count.Peek(); n > 0 {
					current.Set((current.Peek() + d + n) % n)
				}
			}
			next, prev := Key(KeyF3), Shift
			mods := Modifiers(0)
			if platform.MacKeys {
				next, mods = KeyG, Cmd
			}
			var in *TextInputElement
			bar.Children(func() {
				Shortcut(mods, next, func() { step(1) })
				Shortcut(prev|mods, next, func() { step(-1) })
				in = TextInput(query)
				in.ed.search = true
				in.baseStyle(inputStyle.get(), findLooks().findInputStyle)
				in.Children(func() { magnifier(c) })
				in.Label(func() string { return f.texts().Find() })
				// The placeholder follows the app's language.
				in.Placeholder(func() string { return f.texts().Find() })
				in.Invalid(fb.invalid)
				in.OnSubmit(func() {
					if e.mods&Shift != 0 {
						step(-1)
					} else {
						step(1)
					}
				})
				// Opening the bar focuses its field, with what was found before
				// chosen, ready to type over.
				opts := fb.focusOpts
				fb.focusOpts = nil
				in.ed.anchor, in.ed.caret = 0, in.ed.n()
				in.Focus(opts...)
				DynamicOn(fb.optsVer.Get, func(uint64) {
					if fb.caseSens != nil || fb.wholeWord != nil || fb.regex != nil {
						Box().baseStyle(findLooks().findToggleGroupStyle).Children(func() {
							toggle := func(on *Signal[bool], label string, tip func() string) {
								if on == nil {
									return
								}
								Button(label).baseStyle(findLooks().findToggleStyle).Label(tip).Tooltip(tip).Checked(on).OnClick(func() {
									on.Set(!on.Peek())
								})
							}
							toggle(fb.caseSens, "Aa", func() string { return f.texts().MatchCase() })
							toggle(fb.wholeWord, "ab", func() string { return f.texts().MatchWholeWord() })
							toggle(fb.regex, ".*", func() string { return f.texts().UseRegularExpression() })
						})
					}
					if fb.extra != nil {
						fb.extra()
					}
				})
				Text(func() string {
					if fb.invalid.Get() {
						return f.texts().Invalid()
					}
					n := count.Get()
					switch {
					case query.Get() == "":
						return ""
					case n == 0:
						return f.texts().NoMatches()
					}
					return f.texts().Matches(current.Get()+1, n)
				}).Style(findLooks().findStatusStyle).Role(RoleStatus)
				for _, up := range []bool{true, false} {
					b := c.add(kindBox).baseStyle(findLooks().findStepStyle).Focusable().Role(RoleButton)
					b.Label(func() string {
						if up {
							return f.texts().Previous()
						}
						return f.texts().Next()
					})
					b.Disabled(func() bool { return fb.invalid.Get() || count.Get() == 0 })
					b.OnClick(func() {
						if up {
							step(-1)
						} else {
							step(1)
						}
					})
					b.Children(func() {
						Box().Style(style.Width(12), style.Height(12), style.NoShrink(true)).Draw(func(p *Painter, r Rect) {
							cx, cy, d := r.X+r.W/2, r.Y+r.H/2, r.W/4
							var path Path
							if up {
								path.MoveTo(cx-d, cy+d/2).LineTo(cx, cy-d/2).LineTo(cx+d, cy+d/2)
							} else {
								path.MoveTo(cx-d, cy-d/2).LineTo(cx, cy+d/2).LineTo(cx+d, cy-d/2)
							}
							p.StrokePath(&path, 1.5, style.Palette.Text)
						})
					})
				}
				Button(func() string { return f.texts().Done() }).OnClick(func() { open.Set(false) })
			})
			Watch(fb.refocus.Get, func(uint64, uint64) {
				opts := fb.focusOpts
				fb.focusOpts = nil
				reactive.AfterFlush(func() {
					if in == nil || !in.Valid() {
						return
					}
					in.Focus(opts...)
					if in.ed.alive() && (e.focused == in.id || e.heldIn(in.id)) {
						in.ed.setSelection(0, in.ed.n())
					}
				})
			})
			Divider()
			bar.OnKey(func(k KeyEvent) bool {
				if k.Key == KeyEscape && k.Mods == 0 {
					open.Set(false)
					return true
				}
				return false
			})
		})
	})
	return fb
}
