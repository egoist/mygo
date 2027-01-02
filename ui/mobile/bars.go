package mobile

import (
	"math"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TopBarOptions are what a TopBar shows.
type TopBarOptions struct {
	Title string
	// Leading and Trailing make what goes at its ends, as buttons.
	Leading, Trailing func()
	// Large shows the title large, under the bar, as UINavigationBar's
	// large titles.
	Large bool
	// Background is its color, the theme's Background when not set.
	Background style.Color
}

// TopBar shows a bar across the top of a screen, drawn by the app rather
// than the system: its title centered on Cupertino and from the start on
// Material, for screens of one window that route within it (ui.Router).
func TopBar(o TopBarOptions) ui.Element {
	cupertino := Current() == Cupertino
	bg := o.Background
	if !bg.IsSet() {
		bg = style.Palette.Background
	}
	height, size := float32(44), float32(17)
	if !cupertino {
		height, size = 56, 22
	}
	bar := ui.Column().BaseStyle(style.Width(style.Fill), style.Background(bg), style.NoShrink(true)).Role(ui.RoleGroup)
	bar.Children(func() {
		ui.Row().Style(style.Direction(style.Horizontal), style.Height(height), style.Align(style.Center), style.Padding(0, 4), style.Gap(4)).Children(func() {
			ui.Row().Style(style.Direction(style.Horizontal), style.Align(style.Center), style.MinWidth(48)).Children(func() {
				if o.Leading != nil {
					o.Leading()
				}
			})
			title := style.Of(style.Direction(style.Horizontal), style.Grow(1), style.Align(style.Center))
			if cupertino {
				title = style.Of(title, style.Justify(style.Center))
			}
			ui.Row().Style(title).Children(func() {
				if !o.Large {
					ui.Text(o.Title).Style(style.FontSize(size), style.FontWeight(style.Semibold), style.MaxLines(1))
				}
			})
			ui.Row().Style(style.Direction(style.Horizontal), style.Align(style.Center), style.Justify(style.End), style.MinWidth(48)).Children(func() {
				if o.Trailing != nil {
					o.Trailing()
				}
			})
		})
		if o.Large {
			ui.Text(o.Title).Style(style.FontSize(34), style.FontWeight(style.Bold), style.Padding(0, 16, 8, 16))
		}
	})
	return bar
}

// BarButton is a destination of a BottomBar.
type BarButton struct {
	Label string
	// Icon draws it, in color, in r: lines and shapes (ui.Painter).
	Icon func(p *ui.Painter, r ui.Rect, color style.Color)
	// Badge shows a count or a word on it.
	Badge string
}

// BottomBar shows a bar of destinations across the bottom of a screen,
// choosing selected: UITabBar's on Cupertino, Material's navigation bar on
// Material, drawn by the app rather than the system, its background
// reaching down under the home indicator (Context.SafeArea). It hides
// while the keyboard shows.
func BottomBar(selected *ui.Signal[int], buttons ...BarButton) ui.Element {
	cupertino := Current() == Cupertino
	height, size := float32(49), float32(10)
	if !cupertino {
		height, size = 80, 12
	}
	safe := ui.Current().SafeArea()
	bar := ui.Row().BaseStyle(style.Direction(style.Horizontal), style.Width(style.Fill), style.Background(style.Palette.Surface), style.NoShrink(true)).Role(ui.RoleTabList).
		FocusGroup(ui.Horizontal)
	// The keyboard covers it, as it does the system's.
	bar.Hidden(func() bool { return safe.Get().Bottom > keyboardAtLeast })
	bar.Children(func() {
		// Down to the screen's edge, under the home indicator or the
		// system's bar: the window's root keeps the bar above it.
		ui.Box().Style(style.Dynamic(func() style.Attr {
			return style.Of(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Top(style.Percent(100)),
				style.Height(safe.Get().Bottom), style.Background(style.Palette.Surface))
		}))
		for i, b := range buttons {
			on := func() bool { return selected.Get() == i }
			color := func() style.Color {
				if on() {
					return style.Palette.Accent
				}
				return style.Palette.TextMuted
			}
			item := ui.Column().Style(style.Grow(1), style.Height(height), style.Align(style.Center), style.Justify(style.Center), style.Gap(2)).
				Role(ui.RoleTab).Label(b.Label).Checked(on).Focusable().FocusRingOffset(insideRing).OnClick(func() { selected.Set(i) })
			item.Children(func() {
				icon := ui.Box().Style(style.Dynamic(func() style.Attr {
					if !cupertino && on() {
						return style.Of(style.Width(56), style.Height(32), style.Radius(16), style.Background(style.Palette.Accent.Alpha(0.18)))
					}
					return style.Of(style.Width(28), style.Height(24))
				}))
				if b.Icon != nil {
					icon.Draw(func(p *ui.Painter, r ui.Rect) {
						s := float32(24)
						col := ui.Untrack(color)
						b.Icon(p, ui.Rect{X: r.X + (r.W-s)/2, Y: r.Y + (r.H-s)/2, W: s, H: s}, col)
					})
					ui.Effect(func() {
						on()
						icon.Repaint()
					})
				}
				if b.Badge != "" {
					icon.Children(func() {
						ui.Text(b.Badge).Style(style.Position(style.Absolute), style.Top(-2), style.Right(-6), style.FontSize(10), style.Padding(0, 4),
							style.Radius(8), style.Background(style.Palette.Danger), style.TextColor(style.RGB(255, 255, 255)))
					})
				}
				ui.Text(b.Label).Style(style.Dynamic(func() style.Attr { return style.Of(style.FontSize(size), style.TextColor(color()), style.NoWrap(true)) }))
			})
		}
	})
	return bar
}

// keyboardAtLeast tells a keyboard from the system's bars in the window's
// inset at the bottom, in DIPs.
const keyboardAtLeast = 120

// DrawerOptions are how a Drawer or PushDrawer shows.
type DrawerOptions struct {
	// Width is how wide it is in DIPs, 300 by default.
	Width float32
	// WidthFraction, when in (0, 1], sizes the drawer to that fraction of
	// the window or container width (e.g. 0.5 for half), taking precedence
	// over Width.
	WidthFraction float32
	// End puts it at the end of the window, rather than the start: the
	// right, or the left right to left.
	End bool
	// Background is its color, the theme's Background when not set.
	Background style.Color
}

func (o DrawerOptions) fraction() (float32, bool) {
	if o.WidthFraction > 0 && !math.IsNaN(float64(o.WidthFraction)) {
		return min(o.WidthFraction, 1), true
	}
	return 0, false
}

func (o DrawerOptions) fixedWidth() float32 {
	if o.Width > 0 && !math.IsNaN(float64(o.Width)) && !math.IsInf(float64(o.Width), 0) {
		return o.Width
	}
	return 300
}

// Drawer shows a panel sliding in from the side of the window while open
// is true, over what is under it, dimmed, as Material's navigation drawer:
// a finger drags it away, and a tap outside and back close it, which set
// open to false.
func Drawer(open *ui.Signal[bool], o DrawerOptions, content func()) {
	c := ui.Current()
	frac, useFrac := o.fraction()
	fixedW := o.fixedWidth()
	width := func() float32 {
		if useFrac {
			return c.Size().Get().Width * frac
		}
		return fixedW
	}
	peekWidth := func() float32 {
		if useFrac {
			return c.Size().Peek().Width * frac
		}
		return fixedW
	}
	bg := o.Background
	if !bg.IsSet() {
		bg = style.Palette.Background
	}
	in := ui.NewSignal(false)
	shown := ui.NewSignal(false)
	d := newDrag(c, style.Horizontal)
	stop := func() {} // cancels the timer set, as the drawer goes
	ui.OnCleanup(func() { stop() })
	ui.Watch(open.Get, func(o, _ bool) {
		if o {
			stop()
			// Shown, it slides back from where it is; otherwise in from
			// off the window once laid out there (AfterFrame below).
			if shown.Peek() {
				in.Set(true)
			}
			shown.Set(true)
		} else if shown.Peek() {
			in.Set(false)
			d.stop()
			stop()
			stop = c.After(closing, func() {
				if !open.Peek() {
					shown.Set(false)
				}
			})
		}
	})
	ui.Show(shown, func() {
		// Laid out off the window, it slides in from there: set before
		// then, it would show open at once.
		ui.AfterFrame(func() {
			if open.Peek() && !in.Peek() {
				in.Set(true)
			}
		})
		// Made anew as the direction turns, as a PageView's pages.
		ui.Dynamic(func() {
			// The side it slides in from, physical: the start is the right
			// right to left.
			right := o.End != (c.Direction() == ui.RightToLeft)
			sign := float32(-1)
			if right {
				sign = 1
			}
			ui.Overlay(func() {
				back := ui.Box().Style(style.Dynamic(func() style.Attr {
					frac := float32(0)
					if w := width(); in.Get() && w > 0 {
						frac = 1 - abs(d.at.Get())/w
					}
					return style.Of(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0),
						style.Background(scrim(frac)), ui.Animate(d.transition()))
				})).Modal().OverlayShortcut(0, ui.KeyEscape, func() { open.Set(false) }).OnClick(func() { open.Set(false) })
				back.Children(func() {
					st := style.Of(style.Position(style.Absolute), style.Top(0), style.Bottom(0), style.Background(bg),
						style.Shadow(style.BoxShadow{Blur: 16, Color: style.RGBA(0, 0, 0, 0.2)}))
					if right {
						st = style.Of(st, style.Right(0))
					} else {
						st = style.Of(st, style.Left(0))
					}
					safe := c.SafeArea()
					panel := ui.Column().Style(style.Dynamic(func() style.Attr {
						w := width()
						s := style.Of(st, style.Width(w))
						area := safe.Get()
						s = style.Of(s, style.Padding(area.Top, 0, area.Bottom, 0))
						x := d.at.Get()
						if !in.Get() {
							x = sign * w
						}
						s = style.Of(s, style.X(x), style.Scale(1), ui.Animate(d.transition()))
						return s
					})).Role(ui.RoleDialog).OnClick(func() {})
					d.on(panel)
					d.bounds = func() (float32, float32) {
						w := peekWidth()
						if right {
							return 0, w
						}
						return -w, 0
					}
					d.release = func(pos, velocity float32) {
						if w := peekWidth(); w > 0 && abs(pos+throw(velocity)) > w/2 {
							open.Set(false)
						}
					}
					panel.Children(func() {
						// Its color goes on a window out from its middle: pulled
						// on past open, as far as band lets it, it leaves no gap
						// at the window's edge.
						ui.Box().Style(style.Dynamic(func() style.Attr {
							st := style.Of(style.Position(style.Absolute), style.Top(0), style.Bottom(0), style.Width(width()/2+c.Size().Get().Width),
								style.Background(bg))
							if right {
								return style.Of(st, style.Left(style.Percent(50)))
							}
							return style.Of(st, style.Right(style.Percent(50)))
						}))
						content()
					})
				})
			})
		})
	})
}

const pushDrawerSpringDuration = 350 * time.Millisecond

func pushSpring(velocity float32) ui.Animation {
	return ui.Animation{Spring: ui.SpringOptions{
		Duration: pushDrawerSpringDuration,
		Bounce:   0,
		Velocity: velocity,
	}}
}

// PushDrawer lays out a side panel beside content on the same plane: while
// open is true, the panel slides in from the start edge (or the end when
// o.End is set, reversed right to left) and pushes content aside by the
// same distance. A finger or mouse drags horizontally to open or close it,
// a tap on the pushed content closes it, and Escape (or back on Android)
// closes it, each updating open. It fills its parent by default: size it
// with its Style.
//
//	mobile.PushDrawer(app.menu, mobile.DrawerOptions{WidthFraction: 0.5}, sidebar, mainPage)
func PushDrawer(open *ui.Signal[bool], o DrawerOptions, drawer, content func()) ui.Element {
	c := ui.Current()
	bg := o.Background
	if !bg.IsSet() {
		bg = style.Palette.Background
	}
	frac, useFrac := o.fraction()
	fixedW := o.fixedWidth()

	box := ui.Box().BaseStyle(style.Width(style.Fill), style.Height(style.Fill), style.Overflow(style.Clip))
	boxSize := box.Size()

	drawerWidth := func() float32 {
		bw := boxSize.Peek().Width
		if bw <= 0 {
			bw = box.Bounds().W
		}
		if bw <= 0 {
			bw = c.Size().Peek().Width
		}
		if useFrac {
			return bw * frac
		}
		if bw > 0 {
			return min(fixedW, bw)
		}
		return fixedW
	}

	box.Children(func() {
		// Made anew as the direction turns, as a PageView's pages.
		ui.Dynamic(func() {
			// The side it slides in from, physical: the start is the right
			// right to left.
			right := o.End != (c.Direction() == ui.RightToLeft)
			dir := float32(1) // +1 opens rightward (left drawer), -1 opens leftward (right drawer)
			if right {
				dir = -1
			}
			initX := float32(0)
			if open.Peek() {
				initX = dir * drawerWidth()
			}
			anim := ui.NewAnimated(initX, pushSpring(0))
			d := newDrag(c, style.Horizontal)
			var startX float32
			releasing := false

			// omega is the angular frequency of pushSpring's critically damped
			// spring. Clamping closing velocity to omega*dist prevents
			// overshooting past 0 into a blank gap on the far edge; clamping
			// opening velocity keeps any overshoot within the outer-edge fill.
			omega := float32(2 * math.Pi / pushDrawerSpringDuration.Seconds())
			springTo := func(target, vel float32) {
				if target == 0 {
					dist := max(0, dir*anim.Peek())
					if closingVel := -dir * vel; closingVel > omega*dist {
						vel = -dir * omega * dist
					}
				} else if w := drawerWidth(); w > 0 {
					maxVel := 2 * omega * w
					if openingVel := dir * vel; openingVel > maxVel {
						vel = dir * maxVel
					}
				}
				anim.Stop()
				anim.Animate(target, pushSpring(vel))
			}

			ui.Watch(open.Get, func(isOpen, _ bool) {
				if releasing {
					return
				}
				if d.dragging.Peek() {
					d.dragging.Set(false)
					anim.Stop()
				}
				target := float32(0)
				if isOpen {
					target = dir * drawerWidth()
				}
				anim.Animate(target, pushSpring(0))
			})

			// Keep the open offset in sync when the container resizes.
			ui.Watch(boxSize.Get, func(sz ui.Size, _ ui.Size) {
				if d.dragging.Peek() || !open.Peek() || sz.Width <= 0 {
					return
				}
				target := dir * drawerWidth()
				if anim.Settled() {
					anim.Jump(target)
					anim.Stop()
				} else {
					anim.Set(target)
				}
			})

			// Mount the sidebar while open, dragging, or animating closed so
			// it costs nothing and holds no focus while closed at rest.
			shown := ui.NewMemo(func() bool {
				return open.Get() || d.dragging.Get() || !anim.Settled()
			})

			pointer := func(ev ui.PointerEvent) {
				v := ev.Window.X
				now, hostTimed := d.sampleTime(ev)
				switch ev.Kind {
				case ui.PointerPress:
					if ev.Button != 0 {
						return
					}
					startX = anim.Peek()
					anim.Stop()
					d.from, d.moved = v, false
					d.n = 0
					d.sample(now, hostTimed, v)
					d.dragging.Set(true)
				case ui.PointerMove:
					if !d.dragging.Peek() {
						return
					}
					d.sample(now, hostTimed, v)
					if abs(v-d.from) > 8 {
						d.moved = true
					}
					w := drawerWidth()
					raw := startX + (v - d.from)
					var x float32
					if right {
						room := float32(0)
						if raw < -w {
							room = w
						}
						x = ui.Rubberband(raw, -w, 0, room)
					} else {
						room := float32(0)
						if raw > w {
							room = w
						}
						x = ui.Rubberband(raw, 0, w, room)
					}
					anim.Jump(x)
				case ui.PointerRelease, ui.PointerCancel:
					if !d.dragging.Peek() {
						return
					}
					pos := anim.Peek()
					vel := float32(0)
					if ev.Kind == ui.PointerRelease {
						d.sample(now, hostTimed, v)
						vel = d.velocity(now)
					}
					d.dragging.Set(false)
					w := drawerWidth()
					wantOpen := open.Peek()
					if w > 0 {
						wantOpen = dir*(pos+throw(vel)) >= w/2
					}
					target := float32(0)
					if wantOpen {
						target = dir * w
					}
					releasing = true
					open.Set(wantOpen)
					releasing = false
					springTo(target, vel)
				}
			}

			track := ui.Box().Style(
				style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0),
				ui.LivePose(ui.AnimatedPose{X: anim}),
			).DragAxis(style.Horizontal).OnPointer(pointer)

			track.Children(func() {
				// Main content fills the container on the same plane.
				ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
					ui.Untrack(func() struct{} { content(); return struct{}{} })
				})
				// While open, a transparent cover over the main content closes
				// the drawer on tap or Escape without dimming it.
				ui.Show(open, func() {
					ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0)).
						OverlayShortcut(0, ui.KeyEscape, func() { open.Set(false) }).
						OnClick(func() { open.Set(false) })
				})
				// Side panel sits immediately outside the start (or end) edge
				// of the track and slides into view with it.
				ui.Show(shown, func() {
					var sidePos, sideW style.Attr
					if right {
						sidePos = style.Left(style.Percent(100))
					} else {
						sidePos = style.Right(style.Percent(100))
					}
					if useFrac {
						sideW = style.Width(style.Percent(frac * 100))
					} else {
						sideW = style.Of(style.Width(fixedW), style.MaxWidth(style.Percent(100)))
					}
					ui.Column().Style(
						style.Position(style.Absolute), style.Top(0), style.Bottom(0),
						sidePos, sideW, style.Background(bg),
					).Role(ui.RoleDialog).Children(func() {
						// Outer-edge fill prevents a gap when rubberbanding past open.
						ext := style.Of(style.Position(style.Absolute), style.Top(0), style.Bottom(0),
							style.Width(style.Percent(100)), style.Background(bg))
						if right {
							ext = style.Of(ext, style.Left(style.Percent(100)))
						} else {
							ext = style.Of(ext, style.Right(style.Percent(100)))
						}
						ui.Box().Style(ext)
						ui.Untrack(func() struct{} { drawer(); return struct{}{} })
					})
				})
			})
		})
	})
	return box
}

// FloatingButton shows Material's floating action button, or a round
// button on Cupertino: place it with Position Absolute.
func FloatingButton(label string, icon func(p *ui.Painter, r ui.Rect, color style.Color)) ui.Element {
	radius := float32(16)
	if Current() == Cupertino {
		radius = 28
	}
	el := ui.Box().BaseStyle(style.Width(56), style.Height(56), style.Radius(radius), style.Background(style.Palette.Accent),
		style.Shadow(style.BoxShadow{Y: 3, Blur: 8, Color: style.RGBA(0, 0, 0, 0.3)}), style.Pressed(style.Background(style.Palette.AccentPressed))).
		Role(ui.RoleButton).Label(label).Focusable()
	if icon != nil {
		el.Draw(func(p *ui.Painter, r ui.Rect) {
			icon(p, ui.Rect{X: r.X + 16, Y: r.Y + 16, W: 24, H: 24}, p.Theme().AccentText)
		})
	}
	return press(el)
}
