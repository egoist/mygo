package ui

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
)

// textColor returns the color a text element shows its text in.
func textColor(el Element) style.Color {
	e := el.c.e
	return e.themeOf(el.id).Resolve(e.textStyleOf(el.id).color)
}

// themePixel returns the color of the Tester's last frame at (x, y).
func themePixel(tt *Tester, x, y float32) style.Color {
	c := tt.Image().RGBAAt(int(x), int(y))
	return style.RGBA(c.R, c.G, c.B, float32(c.A)/255)
}

func TestThemedScopesItsChildren(t *testing.T) {
	dark, light := DarkTheme(), LightTheme()
	var panel, text, ok, later Element
	var inside, after *Theme
	tt := NewTester(func() {
		Current().SetTheme(dark)
		Row().Style(style.Gap(16), style.Align(style.Start)).Children(func() {
			Text("dark side")
			panel = Themed(light).Style(style.Padding(8)).Children(func() {
				inside = Current().Theme()
				text = Text("preview")
				ok = Button("OK")
			})
			after = Current().Theme()
			later = Text("later")
			Button("Later")
		})
	}, 400, 300)
	if got := textColor(text); got != light.Text {
		t.Errorf("bare text in the scope is %v, want the light theme's %v", got, light.Text)
	}
	if inside != light || after != dark {
		t.Errorf("Context.Theme() is %p inside and %p after the scope, want %p and %p", inside, after, light, dark)
	}
	if got := textColor(later); got != dark.Text {
		t.Errorf("a text after the scope is %v, want the dark theme's %v", got, dark.Text)
	}
	p := panel.Bounds()
	if got := themePixel(tt, p.X+2, p.Y+2); got != light.Background {
		t.Errorf("the panel paints %v, want the light background %v", got, light.Background)
	}
	if got := themePixel(tt, p.X+p.W+4, 290); got != dark.Background {
		t.Errorf("the window paints %v beside the panel, want the dark background %v", got, dark.Background)
	}
	// The button's face is the light theme's Surface.
	b := ok.Bounds()
	if got := themePixel(tt, b.X+3, b.Y+b.H/2); got != light.Surface {
		t.Errorf("the button's face is %v, want the light theme's %v", got, light.Surface)
	}
	lb, _ := tt.Find("Later")
	if got := themePixel(tt, lb.X+3, lb.Y+lb.H/2); got != dark.Surface {
		t.Errorf("a button after the scope has the face %v, want the dark theme's %v", got, dark.Surface)
	}
}

func TestThemedTransparent(t *testing.T) {
	dark, light := DarkTheme(), LightTheme()
	var panel Element
	tt := NewTester(func() {
		Current().SetTheme(dark)
		panel = Themed(light).Style(style.Background(style.Transparent), style.Width(100), style.Height(100)).Children(func() {
			Text("x")
		})
	}, 200, 200)
	p := panel.Bounds()
	if got := themePixel(tt, p.X+90, p.Y+90); got != dark.Background {
		t.Errorf("a transparent Themed paints %v, want the window's %v behind it", got, dark.Background)
	}
}

func TestThemedNilTakesTheThemeAround(t *testing.T) {
	dark := DarkTheme()
	var text Element
	var inside *Theme
	NewTester(func() {
		Current().SetTheme(dark)
		Themed((*Theme)(nil)).Children(func() {
			inside = Current().Theme()
			text = Text("x")
		})
	}, 200, 200)
	if inside != dark || textColor(text) != dark.Text {
		t.Errorf("a nil theme scopes %p, text %v; want the window's", inside, textColor(text))
	}
}

func TestThemedNested(t *testing.T) {
	dark, light := DarkTheme(), LightTheme()
	var outer, inner, back Element
	var themes [3]*Theme
	NewTester(func() {
		Themed(light).Children(func() {
			outer = Text("outer")
			themes[0] = Current().Theme()
			Themed(dark).Children(func() {
				themes[1] = Current().Theme()
				inner = Text("inner")
			})
			themes[2] = Current().Theme()
			back = Text("back")
		})
	}, 400, 300)
	if themes != [3]*Theme{light, dark, light} {
		t.Errorf("Context.Theme() before, inside and after the inner scope is %p, want %p", themes, [3]*Theme{light, dark, light})
	}
	for _, tc := range []struct {
		name string
		el   Element
		want style.Color
	}{{"before the inner scope", outer, light.Text}, {"in it", inner, dark.Text}, {"after it", back, light.Text}} {
		if got := textColor(tc.el); got != tc.want {
			t.Errorf("the text %s is %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestThemedMetrics(t *testing.T) {
	big := LightTheme()
	big.FontSize = 20
	var in, out Element
	NewTester(func() {
		out = Text("out")
		Themed(big).Children(func() {
			in = Text("in")
		})
	}, 400, 400)
	if got := out.c.e.textStyleOf(out.id).ts.Size; got == 20 {
		t.Errorf("the text outside is 20 large")
	}
	if got := in.c.e.textStyleOf(in.id).ts.Size; got != 20 {
		t.Errorf("the text inside is %v large, want the scope's 20", got)
	}
	if in.Bounds().H <= out.Bounds().H {
		t.Errorf("the text inside is %v high, not higher than outside, %v", in.Bounds().H, out.Bounds().H)
	}
}

func TestThemedPainterTheme(t *testing.T) {
	dark, light := DarkTheme(), LightTheme()
	var in, out *Theme
	NewTester(func() {
		Current().SetTheme(dark)
		Themed(light).Children(func() {
			Box().Style(style.Width(10), style.Height(10)).Draw(func(p *Painter, r Rect) { in = p.Theme() })
		})
		Box().Style(style.Width(10), style.Height(10)).Draw(func(p *Painter, r Rect) { out = p.Theme() })
	}, 200, 200)
	if in != light || out != dark {
		t.Errorf("Painter.Theme() is %p inside and %p outside, want %p and %p", in, out, light, dark)
	}
}

// Changing the theme of a Themed paints what it holds anew, and lays it
// out again when the font changes.
func TestThemedFollowsASignal(t *testing.T) {
	light, big := LightTheme(), LightTheme()
	big.FontSize = 24
	th := NewSignal(light)
	var text Element
	tt := NewTester(func() {
		Themed(th).Children(func() { text = Text("grows") })
	}, 300, 200)
	h := text.Bounds().H
	th.Set(DarkTheme())
	tt.Frame()
	if got := textColor(text); got != DarkTheme().Text {
		t.Errorf("after the change the text is %v, want the dark theme's", got)
	}
	th.Set(big)
	tt.Frame()
	if text.Bounds().H <= h {
		t.Errorf("a larger font left the text %v high, was %v", text.Bounds().H, h)
	}
}

// A popover and a tooltip opened from inside the scope are layers above
// the view: they take the scope's theme.
func TestThemedOverlays(t *testing.T) {
	dark, light := DarkTheme(), LightTheme()
	open := NewSignal(true)
	var panel, text, outside Element
	var painted *Theme
	tt := NewTester(func() {
		Current().SetTheme(dark)
		Column().Style(style.Padding(40), style.Gap(80)).Children(func() {
			Themed(light).Children(func() {
				anchor := Button("Open").Tooltip("Tip")
				Popover(anchor, open, func(p Element) {
					panel = p
					text = Text("in the popover")
					Box().Style(style.Width(4), style.Height(4)).Draw(func(p *Painter, r Rect) { painted = p.Theme() })
				})
			})
			Overlay(func() {
				outside = Text("outside").Style(style.Position(style.Absolute), style.Left(300), style.Top(250))
			})
		})
	}, 400, 300)
	if got := textColor(text); got != light.Text {
		t.Errorf("bare text in the popover is %v, want the light theme's %v", got, light.Text)
	}
	if painted != light {
		t.Errorf("Painter.Theme() in the popover is %p, want the scope's %p", painted, light)
	}
	pb := panel.Bounds()
	if got := themePixel(tt, pb.X+pb.W/2, pb.Y+pb.H-3); got != light.Background && got != light.Surface {
		t.Errorf("the popover's panel paints %v, not in the light theme", got)
	}
	if got := textColor(outside); got != dark.Text {
		t.Errorf("an overlay made outside the scope has text %v, want the window's %v", got, dark.Text)
	}
	// The tooltip is the scope's theme turned over: light's dark text.
	open.Set(false)
	tt.Frame()
	tt.Hover("Open")
	tt.Advance(time.Second)
	r, ok := tt.Find("Tip")
	if !ok {
		t.Fatalf("no tooltip; texts %q", tt.Texts())
	}
	if got := themePixel(tt, r.X-3, r.Y+r.H/2); got != light.Text {
		t.Errorf("the tooltip is filled with %v, want the light theme's text color %v", got, light.Text)
	}
}

// TestThemedDimsWhenInactive: a Themed's accent fades to its theme's
// InactiveAccent while the window is not drawn active, as the window's
// own theme does, and comes back as it is active again; Context.Theme
// inside it stays the theme given.
func TestThemedDimsWhenInactive(t *testing.T) {
	dark, light := DarkTheme(), LightTheme()
	var outside, inside Element
	var painted *Theme
	tt := NewTester(func() {
		Current().SetTheme(dark)
		Row().Style(style.Gap(8), style.Align(style.Start)).Children(func() {
			outside = Box().Style(style.Width(20), style.Height(20), style.Background(style.Palette.Accent))
			Themed(light).Style(style.Padding(4)).Children(func() {
				inside = Box().Style(style.Width(20), style.Height(20), style.Background(style.Palette.Accent)).Draw(func(p *Painter, _ Rect) {
					painted = p.Theme()
				})
			})
		})
	}, 200, 100)
	center := func(el Element) style.Color {
		b := el.Bounds()
		return themePixel(tt, b.X+b.W/2, b.Y+b.H/2)
	}
	if got := center(inside); got != light.Accent {
		t.Fatalf("active, the scope's accent paints %v, want %v", got, light.Accent)
	}
	tt.SetWindowActive(false)
	if got, want := center(inside), light.Resolve(light.InactiveAccent); got != want {
		t.Errorf("inactive, the scope's accent paints %v, want its InactiveAccent %v", got, want)
	}
	if got, want := center(outside), dark.Resolve(dark.InactiveAccent); got != want {
		t.Errorf("inactive, the window's accent paints %v, want %v", got, want)
	}
	if painted.Accent != light.Resolve(light.InactiveAccent) {
		t.Errorf("Painter.Theme inside is %v, want the dimmed accent", painted.Accent)
	}
	tt.SetWindowActive(true)
	if got := center(inside); got != light.Accent {
		t.Errorf("active again, the scope's accent paints %v, want %v", got, light.Accent)
	}
	if painted != light {
		t.Errorf("active again, Painter.Theme inside is not the scope's theme")
	}
}

// TestThemedDimsWithoutTheWindow: a Themed whose theme has an
// InactiveAccent dims even when the window's theme has none.
func TestThemedDimsWithoutTheWindow(t *testing.T) {
	plain := *DarkTheme()
	plain.InactiveAccent = style.Color{}
	light := LightTheme()
	var inside Element
	tt := NewTester(func() {
		Current().SetTheme(&plain)
		Themed(light).Children(func() {
			inside = Box().Style(style.Width(20), style.Height(20), style.Background(style.Palette.Accent))
		})
	}, 200, 100)
	tt.SetWindowActive(false)
	b := inside.Bounds()
	if got, want := themePixel(tt, b.X+10, b.Y+10), light.Resolve(light.InactiveAccent); got != want {
		t.Errorf("inactive, the scope's accent paints %v, want %v", got, want)
	}
}

// TestWidgetsFollowTheFontSize checks that the widgets sized by the
// theme's font size follow it as the texts around them do: as the app
// sets another theme, the desktop another text size, or a Themed another
// theme. They are then as big as ones made at that size, and those in a
// Themed keep to its theme as the window's changes.
func TestWidgetsFollowTheFontSize(t *testing.T) {
	sized := func(size float32) *Theme {
		th := *LightTheme()
		th.FontSize = size
		return &th
	}
	type look struct {
		window, themed *Theme
		prefs          Preferences
	}
	names := []string{"spin", "Ada Love", "AL", "stars", "42", "Section", "2"}
	view := func(looks ...look) []Rect {
		l := looks[0]
		window, themed, shown := NewSignal(l.window), NewSignal(l.themed), NewSignal(false)
		widgets := func() {
			Spinner().Label("spin")
			Avatar("Ada Love", nil)
			Rating(NewSignal(2), 5).Label("stars")
			Badge("42")
			SidebarSection("Section", nil, func() {})
			by := NewSignalFunc([]SortOrder{{Column: "A"}, {Column: "B"}}, slices.Equal[[]SortOrder])
			cols := []TableColumn{{Title: "A", Width: 80, Sortable: true}, {Title: "B", Width: 80, Sortable: true}}
			Table([]int{1}, func(i int) int { return i }, cols, func(int, int) { Text("cell") }).
				SortBy(by).Style(style.Width(200), style.Height(100))
		}
		tt := NewTester(func() {
			c := Current()
			Effect(func() { c.SetTheme(window.Get()) })
			Show(shown, func() {
				if l.themed != nil {
					Themed(themed).Style(style.Align(style.Start)).Children(widgets)
				} else {
					Column().Style(style.Align(style.Start)).Children(widgets)
				}
			})
		}, 600, 900)
		defer tt.Close()
		for i, l := range looks {
			window.Set(l.window)
			themed.Set(l.themed)
			tt.SetPreferences(l.prefs)
			shown.Set(true)
			tt.Frame()
			if i == 0 && len(looks) > 1 {
				tt.Image()
			}
		}
		var rects []Rect
		for _, n := range names {
			r, ok := tt.Find(n)
			if !ok {
				t.Fatalf("no %q in %q", n, tt.Texts())
			}
			rects = append(rects, r)
		}
		return rects
	}
	for _, c := range []struct {
		name     string
		from, to look
	}{
		{"the app's theme", look{window: sized(13)}, look{window: sized(26)}},
		{"the desktop's text size", look{}, look{prefs: Preferences{TextScale: 2}}},
		{"a Themed's theme", look{window: sized(13), themed: sized(13)}, look{window: sized(13), themed: sized(26)}},
		{"the window's theme around a Themed", look{window: sized(13), themed: sized(20)}, look{window: sized(26), themed: sized(20)}},
	} {
		got, want := view(c.from, c.to), view(c.to)
		for i, n := range names {
			if got[i] != want[i] {
				t.Errorf("%s: %q is at %v, want %v as when made so", c.name, n, got[i], want[i])
			}
		}
	}
}

// TestThemedNestedDerivesParentTheme checks that a nested Themed whose
// function derives from ui.Current().Theme() (or a captured Context)
// follows accent and ThemeKey changes on its enclosing Themed on the
// next frame without remounting its children, ignores window theme
// changes while shadowed, and resumes following the window when the
// enclosing Themed switches to nil.
func TestThemedNestedDerivesParentTheme(t *testing.T) {
	base := LightTheme()
	blue := base.WithAccent(style.Hex("#1444ff"))
	pink := base.WithAccent(style.Hex("#db2777"))
	green := base.WithAccent(style.Hex("#16a34a"))
	key := NewThemeKey[bool]()

	t.Run("current", func(t *testing.T) {
		parent := NewSignal(blue)
		flag := NewSignal(true)
		runs := 0
		var seen *Theme
		var box Element
		var input *TextInputElement
		tt := NewTester(func() {
			c := Current()
			c.SetTheme(base)
			Themed(parent).Children(func() {
				Themed(func() *Theme {
					runs++
					seen = c.Theme()
					return key.With(seen, flag.Get())
				}).Children(func() {
					box = Box().Style(style.Width(20), style.Height(20), style.Background(style.Palette.Accent))
					input = TextInput(NewSignal("hello"))
					input.Label("field")
				})
			})
		}, 200, 120)
		defer tt.Close()
		tt.Frame()
		if seen != blue || runs != 1 {
			t.Fatalf("initial: seen=%p want %p, runs=%d", seen, blue, runs)
		}
		if v, ok := key.Lookup(tt.e.themeOf(box.id)); !ok || !v {
			t.Fatalf("initial ThemeKey: %v, %v", v, ok)
		}
		// Focus and select text so we verify the children stay mounted.
		tt.Click("field")
		tt.e.handle(func() { input.SetTextSelection(1, 4) })
		tt.Frame()
		if !input.Focused() {
			t.Fatal("input not focused")
		}

		// Accent-only change on parent updates on the very first frame.
		parent.Set(pink)
		tt.Frame()
		if seen != pink || runs != 2 {
			t.Fatalf("after pink: seen=%p want %p, runs=%d", seen, pink, runs)
		}
		b := box.Bounds()
		if got := themePixel(tt, b.X+b.W/2, b.Y+b.H/2); got != pink.Accent {
			t.Fatalf("painted %v, want pink %v", got, pink.Accent)
		}
		if v, ok := key.Lookup(tt.e.themeOf(box.id)); !ok || !v {
			t.Fatalf("ThemeKey after pink: %v, %v", v, ok)
		}
		if start, end := input.TextSelection(); !input.Focused() || start != 1 || end != 4 {
			t.Fatalf("input lost focus/selection after accent change: focused=%v sel=%d..%d", input.Focused(), start, end)
		}

		// Window theme changes do not wake a nested Themed shadowed by parent.
		tt.e.ctx.SetTheme(green)
		tt.Frame()
		if runs != 2 || seen != pink {
			t.Fatalf("shadowed by parent: runs=%d seen=%p, want 2 %p", runs, seen, pink)
		}

		// Local signal change inside the nested binding still sees parent, not window.
		flag.Set(false)
		tt.Frame()
		if seen != pink || runs != 3 {
			t.Fatalf("after flag toggle: seen=%p want %p, runs=%d", seen, pink, runs)
		}
		if v, ok := key.Lookup(tt.e.themeOf(box.id)); !ok || v {
			t.Fatalf("ThemeKey after flag=false: %v, %v", v, ok)
		}

		// Switching parent from an explicit theme equal to the window theme to nil
		// re-subscribes the nested Themed to the window theme.
		parent.Set(green)
		tt.Frame()
		if seen != green || runs != 4 {
			t.Fatalf("after parent=green: seen=%p want %p, runs=%d", seen, green, runs)
		}
		parent.Set(nil)
		tt.Frame()
		if seen != green || runs != 5 {
			t.Fatalf("after parent=nil: seen=%p want %p, runs=%d", seen, green, runs)
		}
		tt.e.ctx.SetTheme(blue)
		tt.Frame()
		if seen != blue || runs != 6 {
			t.Fatalf("after window=blue with parent=nil: seen=%p want %p, runs=%d", seen, blue, runs)
		}
	})

	t.Run("copied context", func(t *testing.T) {
		parent := NewSignal(blue)
		runs := 0
		var outer Context
		var seen *Theme
		tt := NewTester(func() {
			Themed(parent).Children(func() {
				outer = *Current()
				Themed(func() *Theme {
					runs++
					seen = outer.Theme()
					return key.With(seen, true)
				}).Children(func() { Text("Preview") })
			})
		}, 200, 100)
		defer tt.Close()
		tt.Frame()
		if seen != blue || runs != 1 {
			t.Fatalf("initial: seen=%p want %p, runs=%d", seen, blue, runs)
		}
		parent.Set(pink)
		tt.Frame()
		if seen != pink || runs != 2 {
			t.Fatalf("after pink: seen=%p want %p, runs=%d", seen, pink, runs)
		}
	})

	t.Run("popover and reparent", func(t *testing.T) {
		parent := NewSignal(blue)
		other := NewSignal(green)
		var popSeen, movedSeen *Theme
		var moved, target Element
		tt := NewTester(func() {
			Column().Children(func() {
				Themed(parent).Children(func() {
					anchor := Button("Open")
					Popover(anchor, NewSignal(true), func(Element) {
						Themed(func() *Theme {
							popSeen = Current().Theme()
							return key.With(popSeen, true)
						}).Children(func() { Text("in popover") })
					})
					moved = Themed(func() *Theme {
						movedSeen = Current().Theme()
						return key.With(movedSeen, true)
					}).Children(func() { Text("moved") })
				})
				target = Themed(other)
			})
		}, 300, 200)
		defer tt.Close()
		tt.Frame()
		if popSeen != blue || movedSeen != blue {
			t.Fatalf("initial: popSeen=%p movedSeen=%p want %p", popSeen, movedSeen, blue)
		}
		parent.Set(pink)
		tt.Frame()
		if popSeen != pink || movedSeen != pink {
			t.Fatalf("after pink: popSeen=%p movedSeen=%p want %p", popSeen, movedSeen, pink)
		}
		if !moved.ReparentTo(target) {
			t.Fatal("reparent failed")
		}
		tt.Frame()
		if movedSeen != green {
			t.Fatalf("after reparent: movedSeen=%p want %p", movedSeen, green)
		}
		other.Set(blue)
		tt.Frame()
		if movedSeen != blue {
			t.Fatalf("after target change: movedSeen=%p want %p", movedSeen, blue)
		}
	})
}

// TestThemedDynamicAndPrimaryButtonFollowAccent checks that Dynamic
// inside a Themed follows accent-only theme changes without waking
// outside Dynamic readers, and PrimaryButton updates its faded look
// when a Themed changes InactiveAccent in an inactive window.
func TestThemedDynamicAndPrimaryButtonFollowAccent(t *testing.T) {
	base := LightTheme()
	blue := base.WithAccent(style.Hex("#1444ff"))
	pink := base.WithAccent(style.Hex("#db2777"))
	noDim := *pink
	noDim.InactiveAccent = style.Color{}

	parent := NewSignal(blue)
	inRuns, outRuns := 0, 0
	var inSeen *Theme
	var btn Element
	tt := NewTester(func() {
		Current().SetTheme(base)
		Column().Children(func() {
			Dynamic(func() {
				outRuns++
				_ = Current().Theme()
				Text("out")
			})
			Themed(parent).Children(func() {
				Dynamic(func() {
					inRuns++
					inSeen = Current().Theme()
					Text("in")
				})
				btn = PrimaryButton("Save")
			})
		})
	}, 240, 140)
	defer tt.Close()
	tt.Frame()
	if inRuns != 1 || outRuns != 1 || inSeen != blue {
		t.Fatalf("initial: inRuns=%d outRuns=%d inSeen=%p", inRuns, outRuns, inSeen)
	}

	parent.Set(pink)
	tt.Frame()
	if inRuns != 2 || inSeen != pink {
		t.Fatalf("after parent=pink: inRuns=%d inSeen=%p, want 2 %p", inRuns, inSeen, pink)
	}
	if outRuns != 1 {
		t.Fatalf("outside Dynamic woke on Themed change: outRuns=%d, want 1", outRuns)
	}

	// Inactive window: PrimaryButton is faded with pink (has InactiveAccent),
	// then unfades when parent switches to noDim (zero InactiveAccent).
	tt.SetWindowActive(false)
	b := btn.Bounds()
	fadedColor := themePixel(tt, b.X+3, b.Y+b.H/2)
	if fadedColor == pink.Accent {
		t.Fatalf("inactive primary button painted accent %v, want faded plain face", fadedColor)
	}
	parent.Set(&noDim)
	tt.Frame()
	if got := themePixel(tt, b.X+3, b.Y+b.H/2); got != noDim.Accent {
		t.Fatalf("after clearing InactiveAccent in Themed: painted %v, want %v", got, noDim.Accent)
	}
}
