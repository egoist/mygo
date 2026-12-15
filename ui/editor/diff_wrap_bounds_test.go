package editor

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/internal/rope"
	"github.com/egoist/mygo/style"
)

func TestDiffWrapHints(t *testing.T) {
	var v view
	v.setStyle(Font{}, 0, 1, 4)
	v.text = rope.New(strings.Repeat("a\tb\n", 200))
	var c diffWrapBounds
	for _, mode := range []WrapIndent{WrapIndentNone, WrapIndentDeeper, WrapIndentSame} {
		v.setWrapIndent(mode)
		for _, s := range []string{"", "    a b  (foo) == x", strings.Repeat("a", 63) + " " + strings.Repeat("b", 63) + "!", strings.Repeat("a b ", 32), strings.Repeat("x", 128)} {
			var h wrapHint
			h.init(s)
			for i := 1; i <= 129; i++ {
				v.setWrap(true, float32(i)*v.widths.mono)
				if v.wrapWidth <= 0 {
					continue
				}
				if got, want := h.rows(&v, v.diffColumns(0)), len(v.wrapBreaks(s, nil, false))+1; got != want {
					t.Fatalf("%q width %v: %d != %d", s, v.wrapWidth, got, want)
				}
			}
		}
	}
	for _, s := range []string{"中文", strings.Repeat("x", 129), "a\r"} {
		var h wrapHint
		h.init(s)
		if h.size != 0 {
			t.Fatal("unsafe hint")
		}
	}
	v.setWrap(true, 500)
	a := c.scratch(&v)
	if len(a.hints) == 0 {
		t.Fatal("no hints")
	}
	v.wrapLineNow(0, &a)
	if a.hints[0].size != 6 {
		t.Fatal("tab expansion")
	}
	v.tabSize = 8
	if c.scratch(&v).hints[0].size != 0 {
		t.Fatal("stale tab")
	}
	a.hints[0].size = 8
	v.text = rope.New(strings.Repeat("other\n", 200))
	if c.scratch(&v).hints[0].size != 0 {
		t.Fatal("stale text")
	}
	v.inlays = []inlay{{}}
	if c.scratch(&v).hints != nil {
		t.Fatal("inlay")
	}
}
func TestDiffPaletteUpdates(t *testing.T) {
	var s diffSide
	ed := editor{theme: &Theme{}}
	for _, p := range []*style.Color{&ed.theme.Added, &ed.theme.Deleted, &ed.theme.Modified, &ed.theme.Background} {
		*p = style.RGB(170, 190, 80)
		if s.colors(&ed) != ed.theme.diff(isDark(ed.theme.Background)) {
			t.Fatal("stale colors")
		}
	}
}

func TestDiffWrapCacheLifetime(t *testing.T) {
	d := &DiffState{Old: NewBuffer(""), New: NewBuffer(strings.Repeat("a\tb\n", 2000)), Layout: DiffSplit, Wrap: true, FitContent: true}
	tt := newTester(func() { DiffView(d) }, 800, 500)
	defer tt.Close()
	for range 3 {
		tt.Frame()
	}
	cache := &d.wrapBounds[1]
	if len(cache.lines) != 2001 {
		t.Fatalf("cached %d lines", len(cache.lines))
	}
	d.New.Set(strings.Repeat("next\n", 200))
	for range 3 {
		tt.Frame()
	}
	if len(cache.lines) != 201 || cap(cache.lines) > 402 {
		t.Fatalf("old cache retained: %d/%d", len(cache.lines), cap(cache.lines))
	}
	d.Wrap = false
	d.prepared = diffPrepared{}
	d.prepare()
	if cache.lines != nil || !cache.text.Same(rope.Text{}) {
		t.Fatal("cache retained when wrap disabled")
	}
}
