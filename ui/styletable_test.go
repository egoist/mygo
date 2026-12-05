package ui

import (
	"math"
	"reflect"
	"strings"
	"testing"
	"unsafe"

	"github.com/egoist/mygo/style"
)

// The style table keeps one copy of each distinct style, telling apart
// styles that differ only in fields its hash leaves out.
func TestStyleTableIntern(t *testing.T) {
	tb := newStyleTable()
	if id := tb.intern(Style{}); id != 0 {
		t.Fatalf("the empty style is id %d, not 0", id)
	}
	hover := &Style{Background: style.RGB(1, 2, 3)}
	styles := []Style{
		{Width: 10},
		{Width: 10, Hover: hover},
		{Width: 10, Pose: style.Pose{SkewX: 10}}, // fields the hash leaves out
		{Width: 10, Pose: style.Pose{SkewX: 20}},
		{Width: 10, Collapse: true},
		{Width: 10, Shadows: &style.Shadows{}},
		{Width: 10, Gradient: &LinearGradient{}},
	}
	ids := map[uint32]bool{}
	for _, s := range styles {
		id := tb.intern(s)
		if ids[id] {
			t.Fatalf("%+v shares id %d with another style", s, id)
		}
		ids[id] = true
		if again := tb.intern(s); again != id {
			t.Fatalf("%+v is id %d, then %d", s, id, again)
		}
		if *tb.get(id) != s {
			t.Fatalf("id %d holds another style", id)
		}
	}
	if n := len(tb.list); n != len(styles)+1 {
		t.Fatalf("the table holds %d styles, not %d", n, len(styles)+1)
	}
	// Styles equal by == but not by their bytes take two ids, which
	// change nothing an element does.
	negZero := float32(math.Copysign(0, -1))
	a, b := tb.intern(Style{Gap: 0, Width: 10}), tb.intern(Style{Gap: negZero, Width: 10})
	if d := styleDiff(tb.get(a), tb.get(b)); d != 0 {
		t.Fatalf("+0 and -0 gaps differ by %b", d)
	}
}

// Colors of Palette and of LightDark differ only in what they name, not
// in R, G, B and A: they hash apart, so that the table does not compare
// every themed style under one hash.
func TestStyleHashThemedColors(t *testing.T) {
	pair := style.LightDark(style.Hex("#123456"), style.Hex("#654321"))
	other := style.LightDark(style.Hex("#abcdef"), style.Hex("#fedcba"))
	colors := []style.Color{style.Palette.Text, style.Palette.TextMuted, style.Palette.Accent, pair, other}
	seen := map[uint64]style.Color{}
	for _, c := range colors {
		s := Style{TextColor: c}
		h := s.hash()
		if was, ok := seen[h]; ok {
			t.Fatalf("%+v and %+v hash the same", was, c)
		}
		seen[h] = c
	}
}

// A sweep frees the styles nothing holds, and keeps the held and the
// pinned; a slot made again has a new id, which the old one never names.
func TestStyleTableSweep(t *testing.T) {
	tb := newStyleTable()
	held := tb.intern(Style{Width: 1, Hover: &Style{Opacity: style.Frac(0.5)}})
	pinned := tb.pin(tb.intern(Style{Width: 2}))
	gone := tb.intern(Style{Width: 3})
	hovered := tb.resolve(held, uint16(stateHover), false)
	goneHovered := tb.resolve(tb.intern(Style{Width: 4, Hover: &Style{Width: 5}}), uint16(stateHover), false)
	tb.sweep(func(keep func(uint32)) { keep(held); keep(hovered) })
	if len(tb.free) != 3 {
		t.Fatalf("%d slots freed, not 3 (Width 3 and 4, and 4 hovered)", len(tb.free))
	}
	if tb.get(held).Width != 1 || tb.get(pinned).Width != 2 || tb.get(hovered).Opacity != style.Frac(0.5) {
		t.Fatal("a held style was swept")
	}
	if *tb.get(gone) != (Style{}) || *tb.get(goneHovered) != (Style{}) {
		t.Fatal("a swept style was kept")
	}
	if again := tb.intern(Style{Width: 1, Hover: tb.get(held).Hover}); again != held {
		t.Fatalf("a kept style is %d, not %d", again, held)
	}
	if r := tb.resolve(held, uint16(stateHover), false); r != hovered {
		t.Fatalf("a kept resolved style is %d, not %d", r, hovered)
	}
	if len(tb.resolved) != 1 {
		t.Fatalf("%d resolved styles kept, not 1", len(tb.resolved))
	}
	slots := len(tb.list)
	made := tb.intern(Style{Width: 6})
	if made == gone || made == goneHovered || int(made&styleSlotMask) >= slots {
		t.Fatalf("a new style is %d: a swept id, or not a swept slot", made)
	}
	if tb.get(made).Width != 6 || tb.intern(Style{Width: 6}) != made {
		t.Fatal("a style made in a swept slot is not found")
	}
	if len(tb.list) != slots {
		t.Fatalf("the table grew to %d slots, not reusing a swept one", len(tb.list))
	}
}

// A style a binding changes on every frame, as a dragged width, keeps
// the window's style table bounded.
func TestStyleTableBounded(t *testing.T) {
	w := NewSignal(float32(0))
	tt := NewTester(func() {
		Box().Style(func() Style {
			return Style{Width: style.Px(w.Get()), Height: 10, Hover: &Style{Opacity: style.Frac(0.5)}}
		})
	}, 400, 300)
	tt.Frame()
	for i := range 3 * styleSweepAt {
		w.Set(float32(i) / 4)
		tt.Frame()
	}
	if n, most := len(tt.e.styles.list), 2*styleSweepAt+64; n > most {
		t.Fatalf("the style table holds %d styles, more than %d", n, most)
	}
}

// Equal styles have one id however they were made: a literal, merged,
// copied, set field by field, with garbage between their fields, or with
// the same text in strings at other addresses.
func TestStyleTableInternEqual(t *testing.T) {
	tb := newStyleTable()
	hover := &Style{Underline: true}
	want := Style{Gap: 8, Padding: style.Pad(4, 8), Radius: 6, Background: style.Palette.Surface,
		Width: style.Fill, Font: "Inter", Opacity: style.Frac(0.5), Hover: hover}
	id := tb.intern(want)
	merged := Style{Gap: 8, Padding: style.Pad(4, 8), Font: "Inter"}.With(Style{Radius: 6, Background: style.Palette.Surface,
		Width: style.Fill, Opacity: style.Frac(0.5), Hover: hover})
	copied := want
	var fields Style
	fields.Width = style.Fill
	fields.Gap = 8
	fields.Padding = style.Pad(4, 8)
	fields.Radius = 6
	fields.Background = style.Palette.Surface
	fields.Opacity = style.Frac(0.5)
	fields.Font = strings.Clone("Inter")
	fields.Hover = hover
	garbage := want
	w := garbage.words()
	for _, p := range styleLayout.pads {
		w[p.i] |= ^p.keep // what a copy made field by field may leave
	}
	for _, s := range []Style{merged, copied, fields, garbage} {
		if got := tb.intern(s); got != id {
			t.Fatalf("%+v is id %d, not %d", s, got, id)
		}
	}
	// And through the table's merges, which it keeps by the two merged.
	a, b := tb.intern(Style{Gap: 8, Padding: style.Pad(4, 8), Font: "Inter"}), tb.intern(Style{Radius: 6,
		Background: style.Palette.Surface, Width: style.Fill, Opacity: style.Frac(0.5), Hover: hover})
	for range 2 {
		if got := tb.merged(a, b); got != id {
			t.Fatalf("merged, the style is id %d, not %d", got, id)
		}
	}
	if s := *tb.get(id); s != want {
		t.Fatalf("id %d holds %+v", id, s)
	}
}

// Styles that differ in any field, exported or not, have ids of their
// own, from each other and from the empty style.
func TestStyleTableInternDifferent(t *testing.T) {
	tb := newStyleTable()
	ids := map[uint32]string{tb.intern(Style{}): "the empty style"}
	ty := reflect.TypeFor[Style]()
	for i := range ty.NumField() {
		f := ty.Field(i)
		for _, s := range styleVariants(f) {
			id := tb.intern(s)
			if other, ok := ids[id]; ok {
				t.Fatalf("a style setting %s is id %d, as %s", f.Name, id, other)
			}
			ids[id] = f.Name
			if again := tb.intern(s); again != id {
				t.Fatalf("a style setting %s is id %d, then %d", f.Name, id, again)
			}
		}
	}
}

// styleVariants returns styles that set the field f of Style, each
// differently.
func styleVariants(f reflect.StructField) []Style {
	var out []Style
	set := func(v any) {
		var s Style
		reflect.NewAt(f.Type, unsafe.Add(unsafe.Pointer(&s), f.Offset)).Elem().Set(reflect.ValueOf(v))
		out = append(out, s)
	}
	switch f.Type {
	case reflect.TypeFor[*Style]():
		set(&Style{})
		set(&Style{})
	case reflect.TypeFor[Gradient]():
		set(Gradient(&LinearGradient{}))
		set(Gradient(&RadialGradient{}))
	case reflect.TypeFor[TransitionValue]():
		set(TransitionValue(&Transition{}))
	case reflect.TypeFor[*style.Shadows]():
		set(&style.Shadows{})
	case reflect.TypeFor[style.TrackList]():
		set(style.Tracks(style.Fr(1)))
		set(style.Tracks(style.Fr(2)))
	case reflect.TypeFor[string]():
		set("a")
		set("b")
		set("ab")
	default:
		// Each byte of the field, set alone, but for padding.
		for b := range f.Type.Size() {
			if stylePadding(f.Offset + b) {
				continue
			}
			var s Style
			*(*byte)(unsafe.Add(unsafe.Pointer(&s), f.Offset+b)) = 1
			out = append(out, s)
		}
	}
	return out
}

// The table's shortcuts, the styles it interned last and the merges it
// made, name no style a sweep freed.
func TestStyleTableSweepShortcuts(t *testing.T) {
	tb := newStyleTable()
	a, b := tb.intern(Style{Width: 1}), tb.intern(Style{Height: 2})
	m := tb.merged(a, b)
	gone := tb.intern(Style{Gap: 3})
	tb.sweep(func(keep func(uint32)) { keep(a); keep(b) })
	if again := tb.intern(Style{Gap: 3}); again == gone || tb.get(again).Gap != 3 {
		t.Fatalf("a swept style interned again is id %d (was %d), holding %+v", again, gone, *tb.get(again))
	}
	if again := tb.merged(a, b); again == m || *tb.get(again) != (Style{Width: 1, Height: 2}) {
		t.Fatalf("a swept merge made again is id %d (was %d), holding %+v", again, m, *tb.get(again))
	}
	if tb.intern(Style{Width: 1}) != a || tb.intern(Style{Height: 2}) != b {
		t.Fatal("a kept style has another id")
	}
}

// stylePadding reports whether the byte of a Style at off is padding
// between fields.
func stylePadding(off uintptr) bool {
	for _, p := range styleLayout.pads {
		if uintptr(p.i) == off/8 {
			return p.keep>>(off%8*8)&0xff == 0
		}
	}
	return false
}
