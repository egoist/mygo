package ui

import (
	"testing"

	"github.com/egoist/mygo/style"
)

func TestElementThemeFirstFrame(t *testing.T) {
	light, dark := LightTheme(), DarkTheme()
	local := NewSignal(light)
	var box Element
	var bound, painted *Theme
	var mounts, reads, sibling int
	tt := NewTester(func() {
		Themed(local).Children(func() {
			mounts++
			box = ButtonBase().Label("keep")
			box.Style(style.Height(24), style.Width(func() float32 {
				reads++
				bound = box.Theme()
				if bound.Dark {
					return 120
				}
				return 40
			})).Draw(func(p *Painter, _ Rect) { painted = p.Theme() })
		})
		Themed(light).Children(func() {
			other := Box()
			Effect(func() { sibling++; other.Theme() })
		})
	}, 280, 160)
	defer tt.Close()
	if err := tt.Focus("keep"); err != nil {
		t.Fatal(err)
	}
	tt.SetDark(true)
	if bound != light || painted != light || box.Bounds().W != 40 || reads != 1 {
		t.Fatal("fixed scope followed the window")
	}
	tt.SetDark(false)
	local.Set(dark)
	tt.Frame()
	if bound != dark || painted != dark || box.Bounds().W != 120 || reads != 2 {
		t.Fatalf("first frame: bound %p painted %p want %p width %g reads %d", bound, painted, dark, box.Bounds().W, reads)
	}
	if mounts != 1 || sibling != 1 || !tt.Focused("keep") || len(tt.OwnedWrites()) > 0 || len(tt.Untracked()) > 0 {
		t.Fatalf("mounts %d sibling %d focus %v writes %v reads %v", mounts, sibling, tt.Focused("keep"), tt.OwnedWrites(), tt.Untracked())
	}
}

func TestElementThemeInheritance(t *testing.T) {
	light, dark := LightTheme(), DarkTheme()
	parent := NewSignal(light)
	child := NewSignal[*Theme](nil)
	var inner, pop, nested *Theme
	tt := NewTester(func() {
		Themed(parent).Children(func() {
			Themed(child).Children(func() {
				a := Button("anchor")
				m := NewMemo(a.Theme)
				Effect(func() { inner = m.Get() })
				Popover(a, NewSignal(true), func(p Element) {
					Effect(func() { pop = p.Theme() })
					b := Button("more")
					Popover(b, NewSignal(true), func(q Element) {
						Effect(func() { nested = q.Theme() })
					}, Placement{Side: SideRight})
				})
			})
		})
	}, 600, 400)
	defer tt.Close()
	check := func(want *Theme) {
		t.Helper()
		tt.Frame()
		if inner != want || pop != want || nested != want {
			t.Fatalf("got %p %p %p, want %p", inner, pop, nested, want)
		}
	}
	check(light)
	child.Set(light) // inherited and explicit themes are the same pointer
	parent.Set(dark)
	check(light)
	child.Set(nil)
	check(dark)
	child.Set(dark)
	child.Set(nil)
	parent.Set(light)
	check(light)
}

func TestElementThemeWindowAndInactive(t *testing.T) {
	base := LightTheme()
	base.InactiveAccent = style.RGB(17, 18, 19)
	var bound, painted [2]*Theme
	var c *Context
	tt := NewTester(func() {
		c = Current()
		c.SetTheme(base)
		observe := func(i int) {
			box := Box().Style(style.Width(16), style.Height(16))
			Effect(func() { bound[i] = box.Theme() })
			box.Draw(func(p *Painter, _ Rect) { painted[i] = p.Theme() })
		}
		observe(0)
		Themed(base).Children(func() { observe(1) })
	}, 100, 100)
	defer tt.Close()
	for _, active := range []bool{true, false, true} {
		tt.SetWindowActive(active)
		tt.Frame()
		for i, v := range bound {
			if v == nil || v != painted[i] || (v == base) != active || !active && v.Accent != base.InactiveAccent {
				t.Fatalf("active=%v scope %d got %p paint %p", active, i, v, painted[i])
			}
		}
	}
	dark := DarkTheme()
	c.SetTheme(dark)
	tt.Frame()
	if bound[0] != dark || bound[1] != base {
		t.Fatal("window subscription crossed scope")
	}
}

func TestElementThemeMoveAndDispose(t *testing.T) {
	source := NewSignal(LightTheme())
	target := NewSignal(DarkTheme())
	var box, to Element
	var got *Theme
	var reads int
	tt := NewTester(func() {
		Themed(source).Children(func() {
			box = Box()
			Effect(func() { reads++; got = box.Theme() })
		})
		to = Themed(target)
	}, 260, 160)
	if !box.ReparentTo(to) {
		t.Fatal("move refused")
	}
	tt.Frame()
	if got != target.Peek() {
		t.Fatal("missed move")
	}
	before := reads
	source.Set(DarkTheme())
	if reads != before {
		t.Fatal("still watching previous scope")
	}
	target.Set(LightTheme())
	tt.Frame()
	if got != target.Peek() || reads != before+1 {
		t.Fatal("missed new scope")
	}
	tt.Close()
	target.Set(DarkTheme())
	if box.Theme() != nil || (Element{}).Theme() != nil || reads != before+1 {
		t.Fatal("theme outlived element")
	}
}

func TestElementThemeClipped(t *testing.T) {
	local := NewSignal[*Theme](nil)
	var box Element
	var c *Context
	var painted, bound *Theme
	tt := NewTester(func() {
		c = Current()
		Themed(local).Children(func() {
			ScrollView().Style(style.Width(160), style.Height(80)).Children(func() {
				box = Box().Style(style.Height(600), style.Shrink(0))
				box.Style(style.Width(func() float32 {
					bound = box.Theme()
					if bound.Dark {
						return 120
					}
					return 40
				})).Draw(func(p *Painter, _ Rect) { painted = p.Theme() })
			})
		})
	}, 180, 120)
	defer tt.Close()
	tt.Scroll(Point{X: 20, Y: 40}, 0, 250)
	tt.Frame()
	if box.Bounds().Y >= 0 {
		t.Fatal("did not scroll")
	}
	dark := DarkTheme()
	local.Set(dark)
	tt.Frame()
	if box.Bounds().W != 120 || bound != dark || painted != dark {
		t.Fatal("clipped origin delayed theme change")
	}
	local.Set(nil)
	c.SetTheme(LightTheme())
	tt.Frame()
	if box.Bounds().W != 40 || bound != painted {
		t.Fatal("failed to follow the window")
	}
}
