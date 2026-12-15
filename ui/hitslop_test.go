package ui

import (
	"testing"

	st "github.com/egoist/mygo/style"
)

func mustFind(t *testing.T, tt *Tester, id string) Rect {
	t.Helper()
	r, ok := tt.Find(id)
	if !ok {
		t.Fatalf("no element %q", id)
	}
	return r
}

// TestHitSlopGrowsHitArea: st.HitSlop(5) lets an 18x18 box take a click
// 5 DIPs past its bottom edge, hover and press, with its box unchanged;
// a release past the grown box clicks nothing. A neighbour's own box wins
// over the slop that reaches into it.
func TestHitSlopGrowsHitArea(t *testing.T) {
	clicks := 0
	neighbourClicks := 0
	hovered := false
	tt := NewTester(func() {
		Column().Children(func() {
			Row().Children(func() {
				Box().Label("target").Style(st.Width(18), st.Height(18), st.HitSlop(5), st.Cursor(st.CursorPointer)).
					OnClick(func() { clicks++ }).
					OnHover(func(on bool) { hovered = on })
				Box().Style(st.Width(3), st.Height(18))
				Box().Label("neighbour").Style(st.Width(18), st.Height(18)).
					OnClick(func() { neighbourClicks++ })
			})
		})
	}, 200, 100)
	tt.Frame()
	box := mustFind(t, tt, "target")
	nb := mustFind(t, tt, "neighbour")
	if box.W != 18 || box.H != 18 {
		t.Fatalf("box = %v, want 18x18 (slop changes no layout)", box)
	}
	// 4 DIPs past the bottom edge, on the centre line: inside the grown
	// box, outside the box, over no neighbour.
	at := Point{box.X + box.W/2, box.Y + box.H + 4}
	tt.ClickAt(at)
	tt.Frame()
	if clicks != 1 {
		t.Fatalf("click in slop: clicks = %d, want 1", clicks)
	}
	// Hover follows the grown box.
	tt.MoveTo(at)
	tt.Frame()
	if !hovered {
		t.Fatal("not hovered in slop")
	}
	// A release past the grown box clicks nothing: press in the slop,
	// move out, release.
	tt.Press(at, 0)
	out := Point{box.X + box.W/2, box.Y + box.H + 20}
	tt.MoveTo(out)
	tt.Release(out)
	tt.Frame()
	if clicks != 1 {
		t.Fatalf("release past slop clicked: clicks = %d, want 1", clicks)
	}
	// Exact wins: nb.X+1 is in the neighbour's own box and also in the
	// target's grown box (18 + 3 gap + 1 < 18 + 5). The neighbour takes
	// it, not the target.
	if nb.X+1 >= box.X+box.W+5 {
		t.Skipf("test geometry: neighbour point %v not in target grown box %v", nb.X+1, box)
	}
	tt.ClickAt(Point{nb.X + 1, nb.Y + nb.H/2})
	tt.Frame()
	if neighbourClicks != 1 || clicks != 1 {
		t.Fatalf("neighbour's own box lost to slop: neighbour = %d, target = %d, want 1, 1", neighbourClicks, clicks)
	}
}

// TestHitSlopClipAndPassThrough: a slop cut by an ancestor's clip takes
// no clicks past the clip, and neither does a PassThrough element's.
func TestHitSlopClipAndPassThrough(t *testing.T) {
	clicks := 0
	tt := NewTester(func() {
		Column().Label("clipbox").Style(st.Width(60), st.Height(60), st.Overflow(st.Clip)).Children(func() {
			Box().Label("clipped").Style(st.Width(18), st.Height(18), st.HitSlop(50)).
				OnClick(func() { clicks++ })
		})
	}, 200, 100)
	tt.Frame()
	b := mustFind(t, tt, "clipped")
	clip := mustFind(t, tt, "clipbox")
	// 4 DIPs past the clipped box's right edge, inside the clip: clicks.
	tt.ClickAt(Point{b.X + b.W + 4, b.Y + b.H/2})
	tt.Frame()
	if clicks != 1 {
		t.Fatalf("click in slop inside clip: clicks = %d, want 1", clicks)
	}
	// Past the clip's right edge but still in the grown box: no click.
	tt.ClickAt(Point{clip.X + clip.W + 5, b.Y + b.H/2})
	tt.Frame()
	if clicks != 1 {
		t.Fatalf("click past clip through slop: clicks = %d, want 1", clicks)
	}

	clicks = 0
	tt2 := NewTester(func() {
		Box().Label("through").Style(st.Width(18), st.Height(18), st.HitSlop(10)).
			PassThrough(true).
			OnClick(func() { clicks++ })
	}, 200, 100)
	tt2.Frame()
	b2 := mustFind(t, tt2, "through")
	tt2.ClickAt(Point{b2.X + b2.W + 4, b2.Y + b2.H/2})
	tt2.Frame()
	if clicks != 0 {
		t.Fatalf("PassThrough slop clicked: clicks = %d, want 0", clicks)
	}
}
