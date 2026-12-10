package ui

import (
	"bytes"
	"log"
	"strings"
	"testing"

	sty "github.com/egoist/mygo/style"
)

// childPlacer is a Placer of a w×h content whose Place is a function.
type childPlacer struct {
	w, h  float32
	place func(w, h float32)
}

func (p childPlacer) ContentSize() (float32, float32) { return p.w, p.h }
func (p childPlacer) Place(w, h float32)              { p.place(w, h) }

// logged runs fn with the log written to a buffer, and returns it.
func logged(fn func()) string {
	var buf bytes.Buffer
	out, flags := log.Writer(), log.Flags()
	log.SetOutput(&buf)
	log.SetFlags(0)
	defer func() { log.SetOutput(out); log.SetFlags(flags) }()
	fn()
	return buf.String()
}

// A Placer that places what is inside a scroll view it holds, past the
// scroll view, leaves the view unable to scroll over it: the inspector's
// builds say where, once. The scroll view's child with a Placer of its own
// is placed by it, and the view scrolls over it; a Placer may place what
// is inside a plain box it placed, as the code editor does, and that
// logs nothing.
func TestAScrollViewsChildIsPlacedFromInside(t *testing.T) {
	if !inspectorBuilt {
		t.Skip("the inspector's builds say it")
	}
	var scroll, content, pic Element
	stray := NewScrollState()
	var tt *Tester
	out := logged(func() {
		tt = NewTester(func() {
			Column().Style(sty.Width(sty.Fill), sty.Height(sty.Fill)).Children(func() {
				room := Box().Style(sty.Grow(1))
				room.Placer(childPlacer{place: func(w, h float32) {
					scroll.Place(0, 0, w, h)
					content.Place(0, 0, 2*w, 2*h) // not the room's child
				}})
				room.Children(func() {
					scroll = ScrollView().Style(sty.Overflow(sty.ScrollBoth)).TrackScroll(stray)
					scroll.Children(func() { content = Box() })
				})
			})
		}, 400, 300)
		tt.Resize(500, 300)
	})
	if n := strings.Count(out, "place_children_test.go"); n != 1 {
		t.Errorf("logged the stray Place %d times, want once:\n%s", n, out)
	}
	if !strings.Contains(out, "places the child of a scroll container from a Placer outside it") {
		t.Errorf("the log does not say what is wrong:\n%s", out)
	}
	if stray.MaxX() != 0 {
		t.Fatalf("the view scrolls to %v over what was placed from outside: a Place of deeper elements works now, and this test and Place's doc are out of date", stray.MaxX())
	}

	// The scroll view's child places what it holds itself.
	st := NewScrollState()
	out = logged(func() {
		tt = NewTester(func() {
			Column().Style(sty.Width(sty.Fill), sty.Height(sty.Fill)).Children(func() {
				ScrollView().Style(sty.Grow(1), sty.Overflow(sty.ScrollBoth)).TrackScroll(st).Children(func() {
					content = Box()
					content.Placer(childPlacer{w: 800, h: 600, place: func(w, h float32) {
						pic.Place((w-700)/2, (h-500)/2, 700, 500)
					}})
					content.Children(func() {
						Show(func() bool { return true }, func() { pic = Box().Label("pic") })
					})
				})
			})
		}, 400, 300)
	})
	if out != "" {
		t.Errorf("placing the element's own children logged:\n%s", out)
	}
	if st.MaxX() != 400 || st.MaxY() != 300 {
		t.Errorf("the view scrolls to %v, %v, want 400, 300", st.MaxX(), st.MaxY())
	}
	if r := box(t, tt, "pic"); r != (Rect{50, 50, 700, 500}) {
		t.Errorf("the picture is %v, want {50 50 700 500}", r)
	}
	tt.Wheel(Point{200, 150}, 0, 100, true, 0)
	if st.Y() == 0 {
		t.Errorf("the view did not scroll")
	}

	// Deeper inside a plain box it placed.
	var layer, line Element
	out = logged(func() {
		tt = NewTester(func() {
			ed := Box().Style(sty.Width(300), sty.Height(200))
			ed.Placer(childPlacer{place: func(w, h float32) {
				layer.Place(0, 0, w, h)
				line.Place(10, 20, w-20, 16)
			}})
			ed.Children(func() {
				layer = Box()
				layer.Children(func() { line = Box().Label("line") })
			})
		}, 300, 200)
	})
	if out != "" {
		t.Errorf("placing inside a plain box placed logged:\n%s", out)
	}
	if r := box(t, tt, "line"); r != (Rect{10, 20, 280, 16}) {
		t.Errorf("the line is %v, want {10 20 280 16}", r)
	}
}

// fitPlacer is the custom widgets guide's: a picture nw×nh in a scroll
// view's child, at zoom, or fitted to the view (zoom 0) up to most
// times its size, centered, a padding of pad around it; shown is the
// scale it shows at.
type fitPlacer struct {
	nw, nh, pad, most float32
	zoom              func() float32
	shown             *Signal[float32]
	pic               *Element
}

func (p fitPlacer) ContentSize() (float32, float32) {
	z := Untrack(p.zoom)
	if z == 0 {
		return 0, 0 // fitted: the view's size, its MinWidth and MinHeight
	}
	return p.nw*z + 2*p.pad, p.nh*z + 2*p.pad
}

func (p fitPlacer) Place(w, h float32) {
	sc := Untrack(p.zoom)
	if sc == 0 {
		sc = min(p.most, (w-2*p.pad)/p.nw, (h-2*p.pad)/p.nh)
	}
	pw, ph := p.nw*sc, p.nh*sc
	p.pic.Place((w-pw)/2, (h-ph)/2, pw, ph)
	p.shown.Set(sc)
}

// A picture fitted to its room, or zoomed in it, with one Placer: on its
// first frame, as it zooms and as the room changes, the scale it shows
// at said in the same frame, without making a node.
func TestAPictureFitsItsRoomWithOnePlacer(t *testing.T) {
	zoom := NewSignal[float32](0)
	shown := NewSignal[float32](0)
	st := NewScrollState()
	var content, pic Element
	tt := NewTester(func() {
		Column().Style(sty.Width(sty.Fill), sty.Height(sty.Fill)).Children(func() {
			Box().Label("says").Style(sty.Position(sty.Absolute), sty.Height(1), sty.Width(func() float32 { return 100 * shown.Get() }))
			ScrollView().Style(sty.Grow(1), sty.Overflow(sty.ScrollBoth)).TrackScroll(st).Children(func() {
				content = Box().Style(sty.MinWidth(sty.Percent(100)), sty.MinHeight(sty.Percent(100)))
				content.Placer(fitPlacer{nw: 1000, nh: 500, pad: 10, most: 1, zoom: zoom.Get, shown: shown, pic: &pic})
				content.Children(func() { pic = Box().Label("pic") })
			})
			Watch(zoom.Get, func(_, _ float32) { content.Relayout() })
		})
	}, 520, 270)
	want := func(when string, r Rect, sc, mx, my float32) {
		t.Helper()
		if got := box(t, tt, "pic"); got != r {
			t.Errorf("%s: the picture is %v, want %v", when, got, r)
		}
		if w := box(t, tt, "says").W; w != 100*sc {
			t.Errorf("%s: it says it shows at %v, want %v", when, w/100, sc)
		}
		if st.MaxX() != mx || st.MaxY() != my {
			t.Errorf("%s: it scrolls to %v, %v, want %v, %v", when, st.MaxX(), st.MaxY(), mx, my)
		}
	}
	want("first frame", Rect{10, 10, 500, 250}, 0.5, 0, 0)
	made, frames := tt.Stats().Made, tt.Stats().Frames
	zoom.Set(1)
	tt.Frame()
	want("at 100%", Rect{10, 10, 1000, 500}, 1, 500, 250)
	zoom.Set(0)
	tt.Frame()
	want("fitted again", Rect{10, 10, 500, 250}, 0.5, 0, 0)
	tt.Resize(1020, 520)
	want("fitted in a larger room", Rect{10, 10, 1000, 500}, 1, 0, 0)
	tt.Resize(2020, 1020)
	// Up to most, centered in the room.
	want("in a room larger than it", Rect{510, 260, 1000, 500}, 1, 0, 0)
	if n := tt.Stats().Made - made; n != 0 {
		t.Errorf("made %d nodes", n)
	}
	if n := tt.Stats().Frames - frames; n != 4 {
		t.Errorf("four changes took %d frames", n)
	}
}
