package mobile

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// SwipeAction is a button a SwipeRow reveals.
type SwipeAction struct {
	Label string
	// Icon, when set, shows above the label, as Mail's swipe actions.
	Icon *ui.SVG
	// Color is its background, the theme's Danger for one that is
	// Destructive, or else its Accent, when not set.
	Color       style.Color
	Destructive bool
	OnTap       func()
}

// SwipeOptions are the actions a SwipeRow reveals.
type SwipeOptions struct {
	Leading, Trailing []SwipeAction
	// Rounded draws each action as a rounded tile, a little apart from
	// the next and from the row's edges, as iOS 26's Mail does; else they
	// fill the row's height edge to edge.
	Rounded bool
	// LeadingFullSwipe and TrailingFullSwipe let a finger run the action at
	// the row's edge, the first of Leading and the last of Trailing, by
	// swiping the row at least half its width that way, past all of the
	// side's actions, as Mail's swipe to delete. There the action fills what
	// the row uncovers, with a tick on phones, and lifting the finger slides
	// the row off, runs its OnTap and closes the row. Back under that before
	// it lifts, nothing runs, nor does a flick that ends short of it.
	LeadingFullSwipe, TrailingFullSwipe bool
}

// SwipeState is how a SwipeRow rests, for the app to close it: its zero
// value is a closed row.
type SwipeState struct {
	rest *ui.Signal[float32]
}

func (s *SwipeState) offset() *ui.Signal[float32] {
	if s.rest == nil {
		s.rest = ui.NewSignal[float32](0)
	}
	return s.rest
}

// Close puts the row back, hiding its actions.
func (s *SwipeState) Close() { s.offset().Set(0) }

// Open reports whether the row shows its actions.
func (s *SwipeState) Open() bool { return s.offset().Get() != 0 }

const swipeActionWidth = 80

// tick is what a full swipe plays as it crosses where letting go runs it.
var tick = mygo.Haptics.Selection

// swipeTileInset is the room around a Rounded action's tile.
const swipeTileInset = 6

// SwipeRow shows content that a finger swipes aside to reveal actions
// behind it, as UITableView's swipe actions: Trailing as it goes left,
// Leading as it goes right. A finger going down the list scrolls the list
// instead. s keeps how it rests, nil for the row's own.
//
//	mobile.SwipeRow(nil, mobile.SwipeOptions{
//		Trailing: []mobile.SwipeAction{{Label: "Delete", Destructive: true, OnTap: func() { app.remove(id) }}},
//	}, func() { ui.Text(title) })
func SwipeRow(s *SwipeState, o SwipeOptions, content func()) ui.Element {
	c := ui.Current()
	if s == nil {
		s = &SwipeState{}
	}
	rest := s.offset()
	// How far the face opens: over the actions, and over the room around
	// Rounded tiles, which keeps the first apart from the face too.
	width := func(list []SwipeAction) float32 {
		if len(list) == 0 {
			return 0
		}
		w := float32(len(list)) * swipeActionWidth
		if o.Rounded {
			w += swipeTileInset
		}
		return w
	}
	trailing, leading := width(o.Trailing), width(o.Leading)
	box := ui.Box().BaseStyle(style.Width(style.Fill), style.Overflow(style.Clip))
	d := newDrag(c, style.Horizontal)
	// full returns the action a full swipe runs with the face at pos, nil
	// short of one.
	full := func(pos float32) *SwipeAction {
		far := func(width float32) bool {
			return abs(pos) >= max(box.LayoutBounds().W/2, width+swipeActionWidth/2)
		}
		switch {
		case pos < 0 && o.TrailingFullSwipe && trailing > 0 && far(trailing):
			return &o.Trailing[len(o.Trailing)-1]
		case pos > 0 && o.LeadingFullSwipe && leading > 0 && far(leading):
			return &o.Leading[0]
		}
		return nil
	}
	// at is where the face is, or was last as it closes, for the actions
	// to keep their widths until it is back over them.
	var last float32
	at := ui.NewMemo(func() float32 {
		if pos := rest.Get() + d.at.Get(); pos != 0 {
			last = pos
		}
		return last
	})
	// sliding says the face of a full swipe is leaving the row, which no
	// finger then takes.
	sliding := false
	if o.LeadingFullSwipe || o.TrailingFullSwipe {
		ui.Watch(func() bool { return d.dragging.Get() && full(rest.Get()+d.at.Get()) != nil }, func(_, _ bool) {
			if d.dragging.Peek() && !sliding {
				tick()
			}
		})
	}
	// The actions show only while the face is off its rest: dragged, or
	// resting open. At rest they would sit behind the face, whose edges an
	// over-scrolling list scales, and a line of the actions' color shows
	// through them (#2931); without them, a row at rest also spares
	// building its actions in every frame.
	// Each side shows alone: the face, far across, uncovers the other's.
	shows := func(end bool) func() bool {
		return func() bool {
			pos := rest.Get() + d.at.Get()
			return end && pos < 0 || !end && pos > 0
		}
	}
	box.Children(func() {
		actions := func(list []SwipeAction, end bool) {
			if len(list) == 0 {
				return
			}
			// Closing, they leave as the face slides back over them:
			// clipped away toward the row's edge with the face's
			// spring, so they stay under it until it is back.
			st := style.Of(style.Direction(style.Horizontal), style.Position(style.Absolute), style.Top(0), style.Bottom(0), style.Align(style.Stretch))
			if end {
				st = style.Of(st, style.Right(0), style.Exit(style.ClipInset(style.Inset{Left: 100, Percent: true})))
			} else {
				st = style.Of(st, style.Left(0), style.Exit(style.ClipInset(style.Inset{Right: 100, Percent: true})))
			}
			if o.Rounded {
				st = style.Of(st, style.Padding(swipeTileInset, swipeTileInset/2))
			}
			ui.Show(shows(end), func() {
				ui.Row().Style(st, ui.Animate(coverTransition())).Children(func() {
					edge, fullSwipe, open := 0, o.LeadingFullSwipe, leading
					if end {
						edge, fullSwipe, open = len(list)-1, o.TrailingFullSwipe, trailing
					}
					for i, a := range list {
						bg := a.Color
						if !bg.IsSet() {
							bg = style.Palette.Accent
							if a.Destructive {
								bg = style.Palette.Danger
							}
						}
						dir, size := style.Horizontal, float32(14)
						if a.Icon != nil {
							dir, size = style.Vertical, 12.5
						}
						shape := style.Of(style.Width(swipeActionWidth))
						if o.Rounded {
							shape = style.Of(style.Width(swipeActionWidth-swipeTileInset), style.Margin(0, swipeTileInset/2), style.Radius(14))
						}
						if fullSwipe {
							base := shape
							shape = style.Dynamic(func() style.Attr {
								pos := at.Get()
								if !end {
									pos = -pos
								}
								// pos is now negative toward this side.
								return style.Of(base, fullSwipeShape(o, i == edge, end, len(list), max(0, -pos-open), pos < 0 && full(at.Get()) != nil), ui.Animate(widthTransition(d)))
							})
						}
						ui.Row().Style(style.Direction(dir), style.Gap(4), shape, style.Align(style.Center), style.Justify(style.Center), style.Background(bg)).
							Role(ui.RoleButton).Label(a.Label).OnClick(func() {
							if sliding {
								return
							}
							s.Close()
							if a.OnTap != nil {
								a.OnTap()
							}
						}).Children(func() {
							if a.Icon != nil {
								ui.Icon(a.Icon).Style(style.Width(22), style.Height(22), style.TextColor(style.RGB(255, 255, 255)))
							}
							ui.Text(a.Label).Style(style.TextColor(style.RGB(255, 255, 255)), style.FontSize(size), style.TextAlign(style.Center))
						})
					}
				})
			})
		}
		actions(o.Leading, false)
		actions(o.Trailing, true)
		// The content, over them.
		face := ui.Box().Style(style.Dynamic(func() style.Attr {
			return style.Of(style.Width(style.Fill), style.Background(style.Palette.Background),
				style.X(rest.Get()+d.at.Get()), style.Scale(1), ui.Animate(d.transition()))
		}))
		d.on(face).OnClick(func() {
			// A tap on the content of an open row closes it.
			if !d.moved && !sliding && rest.Peek() != 0 {
				s.Close()
			}
		})
		d.bounds = func() (float32, float32) {
			if sliding {
				return 0, 0
			}
			r, lo, hi := rest.Peek(), -trailing, leading
			// A full swipe follows the finger all the way across.
			if w := box.LayoutBounds().W; w > 0 {
				if o.TrailingFullSwipe && trailing > 0 {
					lo = min(lo, -w)
				}
				if o.LeadingFullSwipe && leading > 0 {
					hi = max(hi, w)
				}
			}
			return lo - r, hi - r
		}
		d.release = func(pos, velocity float32) {
			if sliding {
				return
			}
			if a := full(rest.Peek() + pos); a != nil && !d.canceled {
				// Off the row first, for one that OnTap removes not to
				// come back before it goes.
				sliding = true
				off := box.LayoutBounds().W
				if rest.Peek()+pos < 0 {
					off = -off
				}
				rest.Set(off)
				c.After(closing, func() {
					sliding = false
					if a.OnTap != nil {
						a.OnTap()
					}
					s.Close()
				})
				return
			}
			to := rest.Peek() + pos + throw(velocity)
			points := []float32{0}
			if trailing > 0 {
				points = append(points, -trailing)
			}
			if leading > 0 {
				points = append(points, leading)
			}
			rest.Set(points[nearest(to, points)])
		}
		face.Children(content)
	})
	return box
}

// fullSwipeShape is what a full swipe changes in the shape of one of its
// side's n actions, with the face extra past them all. The one at the row's
// edge fills what the face uncovers, its label staying by the edge until
// armed, when letting go would run it: it then covers the others, and its
// label goes to the face, to say so.
func fullSwipeShape(o SwipeOptions, edge, end bool, n int, extra float32, armed bool) style.Attr {
	if !edge {
		if armed {
			return style.Of(style.Width(0), style.Margin(0), style.Overflow(style.Clip))
		}
		return style.Attr{}
	}
	width := float32(swipeActionWidth)
	if o.Rounded {
		width -= swipeTileInset
	}
	if armed {
		extra += float32(n-1) * swipeActionWidth
	}
	// The room beside the label: toward the face for one by the edge.
	pad := style.PaddingRight(extra)
	if end != armed {
		pad = style.PaddingLeft(extra)
	}
	return style.Of(style.Width(width+extra), pad)
}

// stretch is how an action a full swipe widened goes back to its width:
// with the face's spring (settleTransition), and at once under the finger.
var stretch *ui.Transition

func widthTransition(d *drag) *ui.Transition {
	if d.dragging.Get() {
		return nil
	}
	if stretch == nil {
		stretch = &ui.Transition{Animation: ui.Snappy, Width: true}
	}
	return stretch
}

// cover is how a SwipeRow's actions leave as its face closes over them:
// with the face's spring (settleTransition), clipped from the face's side.
var cover *ui.Transition

func coverTransition() *ui.Transition {
	if cover == nil {
		cover = &ui.Transition{Animation: ui.Snappy, ClipInset: true}
	}
	return cover
}
