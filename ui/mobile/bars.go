package mobile

import (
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

// defaultDrawerEdgeWidth is how wide the screen-edge strip is, in DIPs,
// from which EdgeSwipe pulls a Drawer open.
const defaultDrawerEdgeWidth = 24

// DrawerOptions are how a Drawer shows.
type DrawerOptions struct {
	// Width is how wide it is, 300 by default.
	Width float32
	// End puts it at the end of the window, rather than the start: the
	// right, or the left right to left.
	End bool
	// SwipeOpen lets a finger or primary mouse drag pull the drawer open
	// by dragging toward its open direction from anywhere in the window
	// where no inner control or scrollable container takes the drag.
	SwipeOpen bool
	// EdgeSwipe lets a finger or primary mouse drag pull the drawer open
	// from the window edge on its side (within EdgeWidth DIPs, 24 by
	// default). On Android, the strip is also excluded from the system's
	// edge-back gesture while the drawer can be pulled open.
	EdgeSwipe bool
	// EdgeWidth is the width, in DIPs, of the EdgeSwipe strip; 24 by
	// default. Ignored when EdgeSwipe is false.
	EdgeWidth float32
	// SwipeDisabled, when set, suspends swipe-to-open (and its Android
	// gesture exclusion) while it returns true, such as when a Router is
	// not on its root page.
	SwipeDisabled func() bool
}

// Drawer shows a panel sliding in from the side of the window while open
// is true, over what is under it, dimmed, as Material's navigation drawer:
// a finger drags it away, and a tap outside and back close it, which set
// open to false. With EdgeSwipe or SwipeOpen set, a finger can also pull
// it open from the edge or across the window.
func Drawer(open *ui.Signal[bool], o DrawerOptions, content func()) {
	c := ui.Current()
	width := o.Width
	if width <= 0 {
		width = 300
	}
	edgeW := o.EdgeWidth
	if edgeW <= 0 {
		edgeW = defaultDrawerEdgeWidth
	}
	in := ui.NewSignal(false)
	shown := ui.NewSignal(false)
	d := newDrag(c, style.Horizontal)
	pull := newDrag(c, style.Horizontal)
	var pullCanceled bool
	stop := func() {} // cancels the timer set, as the drawer goes
	ui.OnCleanup(func() { stop() })
	ui.Watch(open.Get, func(o, _ bool) {
		if o {
			stop()
			pull.stop()
			// Shown, it slides back from where it is; otherwise in from
			// off the window once laid out there (AfterFrame below).
			if shown.Peek() {
				in.Set(true)
			}
			shown.Set(true)
		} else if shown.Peek() {
			in.Set(false)
			d.stop()
			pull.stop()
			stop()
			stop = c.After(closing, func() {
				if !open.Peek() && !pull.dragging.Peek() {
					shown.Set(false)
				}
			})
		}
	})
	if o.SwipeOpen || o.EdgeSwipe {
		ui.Dynamic(func() {
			right := o.End != (c.Direction() == ui.RightToLeft)
			sign := float32(-1)
			toward := +1
			if right {
				sign = 1
				toward = -1
			}
			var exclude func() []ui.Rect
			if o.EdgeSwipe {
				exclude = func() []ui.Rect {
					if open.Get() || (o.SwipeDisabled != nil && o.SwipeDisabled()) {
						return nil
					}
					sz := c.Size().Get()
					if sz.Width <= 0 || sz.Height <= 0 {
						return nil
					}
					x := float32(0)
					if right {
						x = max(0, sz.Width-edgeW)
					}
					return []ui.Rect{{X: x, Y: 0, W: min(edgeW, sz.Width), H: sz.Height}}
				}
			}
			c.OnDrag(ui.DragGesture{
				Axis:   style.Horizontal,
				Toward: toward,
				Start: func(p ui.Point) bool {
					if open.Peek() || (o.SwipeDisabled != nil && o.SwipeDisabled()) {
						return false
					}
					if o.SwipeOpen {
						return true
					}
					if !right {
						return p.X <= edgeW
					}
					w := ui.Untrack(c.Size().Get).Width
					return w > 0 && p.X >= w-edgeW
				},
				OnPointer: func(ev ui.PointerEvent) {
					switch ev.Kind {
					case ui.PointerPress:
						stop()
						pullCanceled = false
						pull.bounds = func() (float32, float32) {
							if right {
								return -width, 0
							}
							return 0, width
						}
						pull.release = func(pos, velocity float32) {
							if !pullCanceled && -sign*(pos+throw(velocity)) > width/2 {
								in.Set(true)
								open.Set(true)
							} else {
								in.Set(false)
								stop()
								stop = c.After(closing, func() {
									if !open.Peek() && !pull.dragging.Peek() {
										shown.Set(false)
									}
								})
							}
						}
						pull.pointer(ev)
						shown.Set(true)
					case ui.PointerCancel:
						pullCanceled = true
						pull.pointer(ev)
					default:
						pull.pointer(ev)
					}
				},
				Exclude: exclude,
			})
		})
	}
	transition := func() *ui.Transition {
		if d.dragging.Get() || pull.dragging.Get() {
			return nil
		}
		return settleTransition()
	}
	dismiss := func() {
		if open.Peek() {
			open.Set(false)
		} else if pull.dragging.Peek() {
			pull.stop()
			in.Set(false)
			stop()
			stop = c.After(closing, func() {
				if !open.Peek() && !pull.dragging.Peek() {
					shown.Set(false)
				}
			})
		}
	}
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
					if pull.dragging.Get() {
						frac = max(0, min(1, (-sign*pull.at.Get())/width))
					} else if in.Get() {
						frac = 1 - abs(d.at.Get())/width
					}
					return style.Of(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0),
						style.Background(scrim(frac)), ui.Animate(transition()))
				})).Modal().OverlayShortcut(0, ui.KeyEscape, dismiss).OnClick(dismiss)
				back.Children(func() {
					st := style.Of(style.Position(style.Absolute), style.Top(0), style.Bottom(0), style.Width(width), style.Background(style.Palette.Background),
						style.Shadow(style.BoxShadow{Blur: 16, Color: style.RGBA(0, 0, 0, 0.2)}))
					if right {
						st = style.Of(st, style.Right(0))
					} else {
						st = style.Of(st, style.Left(0))
					}
					safe := c.SafeArea()
					panel := ui.Column().Style(style.Dynamic(func() style.Attr {
						s := st
						area := safe.Get()
						s = style.Of(s, style.Padding(area.Top, 0, area.Bottom, 0))
						x := d.at.Get()
						if pull.dragging.Get() {
							x = sign*width + pull.at.Get()
						} else if !in.Get() {
							x = sign * width
						}
						s = style.Of(s, style.X(x), style.Scale(1), ui.Animate(transition()))
						return s
					})).Role(ui.RoleDialog).OnClick(func() {})
					d.on(panel)
					d.bounds = func() (float32, float32) {
						if right {
							return 0, width
						}
						return -width, 0
					}
					d.release = func(pos, velocity float32) {
						if abs(pos+throw(velocity)) > width/2 {
							open.Set(false)
						}
					}
					panel.Children(func() {
						// Its color goes on a window out from its middle: pulled
						// on past open, as far as band lets it, it leaves no gap
						// at the window's edge.
						ui.Box().Style(style.Dynamic(func() style.Attr {
							st := style.Of(style.Position(style.Absolute), style.Top(0), style.Bottom(0), style.Width(width/2+c.Size().Get().Width),
								style.Background(style.Palette.Background))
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
