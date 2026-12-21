// Package command builds a searchable command palette on ui's public API.
//
//	pal := command.NewState()
//	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyP, func() { pal.Open.Set(true) })
//	command.Palette(pal, app.commands, func(id string) { app.run(id) })
package command

import (
	"cmp"
	"slices"

	"github.com/egoist/mygo/internal/l10n"
	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Item is an app command. ID must be nonempty and unique in a palette;
// Title is its name, Detail optional secondary text, and Keywords search
// aliases. Shortcut is the key that runs the item, drawn as a menu draws
// one: the app owns the binding itself. A disabled item remains visible but
// cannot be chosen.
type Item struct {
	ID, Title, Detail, Keywords string
	Shortcut                    Shortcut
	Disabled                    bool
}

// Shortcut is a key with modifiers, drawn as a menu draws one: Cmd and K
// read "⌘K" on a Mac and "Ctrl+K" elsewhere. The zero value draws nothing.
// It is ui's KeyShortcut, which a ui.ShortcutRecorder records.
type Shortcut = ui.KeyShortcut

// State is a palette's state, kept by the app: whether it shows, and what
// is typed in it. Set Open to show it; closing clears Query, so an app
// can fill one in before opening the palette.
type State struct {
	Open  *ui.Signal[bool]
	Query *ui.Signal[string]
	// Label names the dialog and input; Placeholder and EmptyText override
	// their text. Empty strings use MyGo's localized Search and No results.
	Label, Placeholder, EmptyText string
	// Width and Height are DIPs: 560 and 320 by default, capped by the
	// window. Height is the results list's height, not the whole dialog.
	Width, Height float32
}

// NewState returns the state of a closed palette.
func NewState() *State {
	return &State{Open: ui.NewSignal(false), Query: ui.NewSignal("")}
}

// Palette shows a modal palette while s.Open is true, of items, which may
// be a slice or a function, signal or memo of one: they can change while
// it shows, and the keyboard's choice follows its ID unless the query
// changes or the item goes. Typing searches titles and keywords by
// case-insensitive subsequences, with exact/prefix and word-boundary
// matches ranked first; whitespace separates search terms. Up/Down and
// Page Up/Down move past disabled results, Enter or a click chooses, and
// Escape or a click outside closes. Only the result rows in view are
// made. The input keeps the focus.
//
// A choice closes the palette, then calls choose with the item's ID.
// Invalid (empty or duplicate) IDs panic when items change.
func Palette[V ui.ListValue[Item]](s *State, items V, choose func(id string)) {
	c := ui.Current()
	read := reader[Item](items)
	ui.Watch(s.Open.Get, func(open, _ bool) {
		if !open {
			s.Query.Set("")
		}
	})
	ui.Dialog(s.Open, func(panel ui.Element) { palette(c, s, read, panel, choose) })
}

// reader returns a function reading a ListValue.
func reader[T any, V ui.ListValue[T]](v V) func() []T {
	switch x := any(v).(type) {
	case []T:
		return func() []T { return x }
	case func() []T:
		return x
	case *ui.Signal[[]T]:
		return x.Get
	case *ui.Memo[[]T]:
		return x.Get
	case *ui.Async[[]T]:
		return x.Get
	}
	return func() []T { return nil }
}

// palette makes the content of an open palette.
func palette(c *ui.Context, s *State, items func() []Item, panel ui.Element, choose func(id string)) {
	texts := l10n.In(c.Locale())
	label, placeholder, empty := s.Label, s.Placeholder, s.EmptyText
	if label == "" {
		label = texts.Search()
	}
	if placeholder == "" {
		placeholder = texts.Search()
	}
	if empty == "" {
		empty = texts.NoResults()
	}
	width, height := s.Width, s.Height
	if width <= 0 {
		width = 560
	}
	if height <= 0 {
		height = 320
	}
	panel.Label(label).Style(style.Width(width), style.MaxWidth(style.Percent(100)), style.MaxHeight(style.Percent(100)),
		style.Padding(8), style.Gap(8), style.Radius(12))
	// r searches the items; shown are the items matching the query, in
	// order, and chosen the ID of the one the keys choose.
	r := &results{}
	// The palette writes these as the matches change.
	shown := ui.NewSignalFunc[[]Item](nil, nil).OwnedWrite()
	chosen := ui.NewSignal("").OwnedWrite()
	var list *ui.ListElement[Item, string]
	first := true
	sync := func() {
		out := make([]Item, len(r.matches))
		for i, m := range r.matches {
			out[i] = r.items[m.index]
		}
		shown.Set(out)
		chosen.Set(r.chosenID())
		if r.focus && r.selected >= 0 && list != nil {
			list.ScrollTo(r.selected, 0)
		}
		r.focus = false
	}
	pick := func(id string) {
		i := slices.IndexFunc(r.items, func(it Item) bool { return it.ID == id })
		if i < 0 || r.items[i].Disabled {
			return
		}
		s.Open.Set(false)
		choose(id)
	}
	step := func(n int) {
		for range max(n, -n) {
			r.step(sign(n))
		}
		r.focus = true
		sync()
	}
	var in *ui.TextInputElement
	field := ui.Box()
	field.Children(func() {
		in = ui.TextInput(s.Query).Placeholder(placeholder).OnSubmit(func() {
			if id := r.chosenID(); id != "" {
				pick(id)
			}
		})
		in.Label(label).Role(ui.RoleComboBox).Focus()
		// Its options always show, the matches of what is typed, in a
		// list box.
		in.AutoComplete(ui.AutoCompleteList).HasPopup(ui.PopupListBox)
		in.Access(func(n *platform.AccessNode) { n.States |= platform.AccessExpanded })
	})
	// The keys the field leaves move the choice.
	field.OnKey(func(k ui.KeyEvent) bool {
		if k.Mods != 0 {
			return false
		}
		switch k.Key {
		case ui.KeyDown:
			step(1)
		case ui.KeyUp:
			step(-1)
		case ui.KeyPageDown:
			step(8)
		case ui.KeyPageUp:
			step(-8)
		default:
			return false
		}
		return true
	})
	list = ui.List(shown, func(it Item) string { return it.ID }, func(it Item, row ui.ListRow) {
		row.Element().OnClick(func() { pick(it.ID) }).Disabled(it.Disabled)
		if it.Detail != "" {
			// Read after the title, which names the option.
			row.Element().Description(it.Detail)
		}
		// Assistive technology reads the item chosen, as the field keeps
		// the focus: the field's active descendant.
		ui.Effect(func() {
			if row.Selected() {
				in.ActiveDescendant(row.Element())
			}
		})
		ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
			ui.Text(it.Title).Style(style.FontWeight(style.Medium), style.SingleLine(true))
			if it.Detail != "" {
				ui.Text(it.Detail).Style(style.Dynamic(func() style.Attr {
					st := style.Of(style.FontSize(12), style.SingleLine(true))
					if !row.Selected() {
						st = style.Of(st, style.TextColor(style.Palette.TextMuted))
					}
					return st
				}))
			}
		})
		if it.Shortcut.Key != ui.KeyUnknown {
			ui.Text(ui.ShortcutText(it.Shortcut.Mods, it.Shortcut.Key)).Style(style.FontSize(12))
		}
	}).Select(chosen).RowLabel(func(it Item) string { return it.Title }).
		RowStyle(style.Of(style.Direction(style.Horizontal), style.Align(style.Center), style.Gap(12), style.Padding(5, 10), style.Radius(6),
			style.Hover(style.Background(style.Palette.SurfaceHover)),
			style.Checked(style.Background(style.Palette.Accent), style.TextColor(style.Palette.AccentText))))
	in.Controls(list.Element)
	// A row is as tall as the theme's text needs: it follows the theme as
	// it changes, as the text in it does.
	ui.Watch(func() float32 { return max(48, c.Theme().FontSize*1.5+28) }, func(h, _ float32) { list.RowHeight(h) })
	// The field keeps the focus, as a combo box's: the list chooses its
	// rows without taking it, from a press or by the field's keys, and Tab
	// passes it.
	list.KeepFocus()
	ui.Effect(func() {
		if chosen.Get() == "" {
			in.ActiveDescendant(ui.Element{})
		}
	})
	list.Label(label).Style(style.Height(height), style.MinHeight(0), style.Padding(0))
	ui.Show(func() bool { return len(shown.Get()) == 0 }, func() {
		ui.Text(empty).Role(ui.RoleStatus).Style(style.Padding(12), style.TextColor(style.Palette.TextMuted))
	})
	ui.Effect(func() {
		items, q := items(), s.Query.Get()
		ui.Untrack(func() struct{} {
			r.refresh(items, q, first)
			first = false
			sync()
			return struct{}{}
		})
	})
}

func sign(n int) int {
	if n < 0 {
		return -1
	}
	return 1
}

// results searches a palette's items.
type results struct {
	query         string
	items         []Item
	meta          []itemMeta
	matches       []match
	terms         []searchTerm
	prevTerms     []searchTerm
	termRunes     []rune
	prevTermRunes []rune
	termLower     []byte
	prevTermLower []byte
	selected      int
	// focus says the choice moved, to scroll to it.
	focus bool
}

type match struct{ index, score int }

// chosenID returns the ID of the item chosen, "" for none.
func (s *results) chosenID() string {
	if s.selected < 0 || s.selected >= len(s.matches) {
		return ""
	}
	return s.items[s.matches[s.selected].index].ID
}

func (s *results) refresh(items []Item, query string, force bool) {
	changed := !slices.Equal(s.items, items)
	queryChanged := query != s.query
	if !force && !changed && !queryChanged {
		return
	}
	selected := ""
	if !force && !queryChanged && s.selected >= 0 && s.selected < len(s.matches) {
		selected = s.items[s.matches[s.selected].index].ID
	}
	if changed {
		ids := make(map[string]bool, len(items))
		for _, it := range items {
			if it.ID == "" || ids[it.ID] {
				panic("command: item IDs must be nonempty and unique")
			}
			ids[it.ID] = true
		}
		old := s.items
		s.items = append(s.items[:0], items...)
		if len(items) < len(old) {
			clear(old[len(items):])
		}
	}
	if changed || len(s.meta) != len(s.items) {
		if cap(s.meta) < len(s.items) {
			s.meta = make([]itemMeta, len(s.items))
		} else {
			s.meta = s.meta[:len(s.items)]
		}
		for i, it := range s.items {
			s.meta[i] = buildItemMeta(it)
		}
	}
	s.query = query
	s.prevTerms, s.terms = s.terms, s.prevTerms
	s.prevTermRunes, s.termRunes = s.termRunes, s.prevTermRunes
	s.prevTermLower, s.termLower = s.termLower, s.prevTermLower
	s.parseTerms(query)
	if len(s.terms) == 0 {
		if cap(s.matches) < len(s.items) {
			s.matches = make([]match, len(s.items))
		} else {
			s.matches = s.matches[:len(s.items)]
		}
		for i := range s.items {
			s.matches[i] = match{i, 0}
		}
	} else if !force && !changed && termsEqual(s.prevTerms, s.terms) {
		// Whitespace-only query edit (e.g. trailing space): matches and scores
		// are unchanged.
	} else if !force && !changed && termsNarrow(s.prevTerms, s.terms) {
		items, meta, terms := s.items, s.meta, s.terms
		w := 0
		sorted := true
		var prev match
		for _, m := range s.matches {
			score, ok := itemScoreMeta(&items[m.index], &meta[m.index], terms)
			if ok {
				cur := match{m.index, score}
				if w > 0 && (cur.score > prev.score || (cur.score == prev.score && cur.index < prev.index)) {
					sorted = false
				}
				prev = cur
				s.matches[w] = cur
				w++
			}
		}
		s.matches = s.matches[:w]
		if !sorted {
			slices.SortFunc(s.matches, func(a, b match) int {
				if c := cmp.Compare(b.score, a.score); c != 0 {
					return c
				}
				return cmp.Compare(a.index, b.index)
			})
		}
	} else {
		s.matches = s.matches[:0]
		sorted := true
		prevScore := 0
		items, meta, terms := s.items, s.meta, s.terms
		matches := s.matches
		for i := range items {
			score, ok := itemScoreMeta(&items[i], &meta[i], terms)
			if ok {
				if len(matches) > 0 && score > prevScore {
					sorted = false
				}
				prevScore = score
				matches = append(matches, match{i, score})
			}
		}
		s.matches = matches
		if !sorted {
			slices.SortStableFunc(s.matches, func(a, b match) int { return cmp.Compare(b.score, a.score) })
		}
	}
	s.selected = -1
	if selected == "" {
		for i, m := range s.matches {
			if !s.items[m.index].Disabled {
				s.selected = i
				break
			}
		}
	} else {
		for i, m := range s.matches {
			it := &s.items[m.index]
			if it.Disabled {
				continue
			}
			if s.selected < 0 || it.ID == selected {
				s.selected = i
			}
			if it.ID == selected {
				break
			}
		}
	}
	// Scroll only when the choice itself moves, not when items arrive while
	// the user is reading another part of the list, nor when an item
	// inserted or removed above it only moves its index.
	if force || queryChanged || selected == "" || s.selected < 0 || s.items[s.matches[s.selected].index].ID != selected {
		s.focus = true
	}
}

func (s *results) step(delta int) {
	// Stop at the ends; a held arrow must not wrap unexpectedly.
	for i := s.selected + delta; i >= 0 && i < len(s.matches); i += delta {
		if !s.items[s.matches[i].index].Disabled {
			s.selected = i
			return
		}
	}
}
