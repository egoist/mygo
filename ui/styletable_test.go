package ui

import (
	"math"
	"testing"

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
	// Equal styles share an id, as == takes them: +0 and -0 alike.
	negZero := float32(math.Copysign(0, -1))
	if a, b := tb.intern(Style{Gap: 0, Width: 10}), tb.intern(Style{Gap: negZero, Width: 10}); a != b {
		t.Fatalf("+0 and -0 gaps are ids %d and %d", a, b)
	}
	if n := len(tb.list); n != len(styles)+1 {
		t.Fatalf("the table holds %d styles, not %d", n, len(styles)+1)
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
