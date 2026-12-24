package editor

import (
	"time"

	"github.com/egoist/mygo/internal/bartime"
	"github.com/egoist/mygo/ui"
)

// scrollbar is one of the editor's scroll bars: along the right edge of
// Box, or its bottom edge when Horizontal, showing View of Content
// scrolled by Offset.
type scrollbar struct {
	Box                   ui.Rect
	Horizontal            bool
	View, Content, Offset float32
	Style                 ScrollbarStyle
}

// scrollbarState is how a thumb paints: dragged, or under the pointer.
type scrollbarState struct {
	Dragging, Hovered bool
}

// Scrolls reports whether the bar has anywhere to scroll, and so shows.
func (s scrollbar) Scrolls() bool { return s.Content > s.View+0.5 }

func (s scrollbar) along() (pos, track float32) {
	if s.Horizontal {
		return s.Box.X, max(s.Box.W, 0)
	}
	return s.Box.Y, max(s.Box.H, 0)
}

func (s ScrollbarStyle) inset() float32 {
	if s.Flush {
		return 0
	}
	return 2
}

// Thumb returns where the thumb starts along the bar and how long it is.
func (s scrollbar) Thumb() (start, length float32) {
	pos, track := s.along()
	inset := s.Style.inset()
	room := max(track-2*inset, 0)
	content := max(s.Content, s.View)
	length = room
	if content > 0 {
		length = room * s.View / content
		if r := s.Style.MaxLengthRatio; r > 0 && r < 1 {
			length = min(length, room*r)
		}
		length = min(max(length, s.Style.MinLength), room)
	}
	start = pos + inset
	if reach := content - s.View; reach > 0 {
		start += (room - length) * max(0, min(s.Offset/reach, 1))
	}
	return start, length
}

// OffsetAt returns the offset that brings the thumb's start to start.
func (s scrollbar) OffsetAt(start float32) float32 {
	pos, track := s.along()
	_, length := s.Thumb()
	inset := s.Style.inset()
	travel := track - 2*inset - length
	reach := s.Content - s.View
	if travel <= 0 || reach <= 0 {
		return 0
	}
	return max(0, min((start-pos-inset)/travel, 1)) * reach
}

func (s scrollbar) trackRect() ui.Rect {
	w := s.Style.TrackWidth
	if s.Horizontal {
		return ui.Rect{X: s.Box.X, Y: s.Box.Y + s.Box.H - w, W: s.Box.W, H: w}
	}
	return ui.Rect{X: s.Box.X + s.Box.W - w, Y: s.Box.Y, W: w, H: s.Box.H}
}

func (s scrollbar) thumbRect() ui.Rect {
	t0, n := s.Thumb()
	st := s.Style
	across := (st.TrackWidth - st.ThumbWidth) / 2
	if s.Horizontal {
		return ui.Rect{X: t0, Y: s.Box.Y + s.Box.H - st.TrackWidth + across, W: n, H: st.ThumbWidth}
	}
	return ui.Rect{X: s.Box.X + s.Box.W - st.TrackWidth + across, Y: t0, W: st.ThumbWidth, H: n}
}

// paintTrack paints the bar's track, under the marks on it.
func paintTrack(p *ui.Painter, s scrollbar) {
	if s.Scrolls() && s.Style.Track.A > 0 {
		p.Fill(s.trackRect(), s.Style.Track, 0)
	}
}

// paintThumb paints the bar's thumb, widened while dragged, as opaque as
// alpha says.
func paintThumb(p *ui.Painter, s scrollbar, alpha float32, st scrollbarState) {
	if !s.Scrolls() {
		return
	}
	c := s.Style.Thumb
	switch {
	case st.Dragging:
		c = s.Style.Active
	case st.Hovered:
		c = s.Style.Hover
	}
	r := s.thumbRect()
	if st.Dragging && s.Style.ThumbWidth+2 <= s.Style.TrackWidth {
		if s.Horizontal {
			r.Y, r.H = r.Y-2, r.H+2
		} else {
			r.X, r.W = r.X-2, r.W+2
		}
	}
	p.Fill(r, c.Alpha(alpha), s.Style.Radius)
}

// barTime times bars that show as the editor scrolls
// (ui.ScrollbarsWhileScrolling).
type barTime struct {
	bartime.Timer
	// x and y are the offset as of the last frame, once known.
	x     float32
	y     float64
	known bool
	// look is what of the timing the overlay paints, which paints again as
	// it changes, and frame after frame while they go.
	look barLook
	// cancel stops the timer that wakes the editor as the bars start to go.
	cancel func()
}

type barLook uint8

const (
	barsGone barLook = iota
	barsHeld
	barsGoing
)

// timeBars follows the editor's scrolling, by any means, in a frame.
func (ed *editor) timeBars() {
	b := &ed.barTime
	moved := b.known && (b.x != ed.scrollX || b.y != ed.scrollY)
	b.x, b.y, b.known = ed.scrollX, ed.scrollY, true
	b.look = barsGone
	if ed.barStyle.Show != ui.ScrollbarsWhileScrolling {
		return
	}
	now := ed.now()
	b.Step(now, moved, ed.scrollbar.active || ed.overBar())
	switch still := ed.preferences().ReduceMotion; {
	case b.Going(now):
		b.look = barsGoing
	case b.Alpha(now, still) > 0:
		b.look = barsHeld
	}
	if d := b.Wait(now); d > 0 && b.cancel == nil && ed.c != nil {
		b.cancel = ed.c.After(d, func() {
			b.cancel = nil
			ed.update()
		})
	}
}

// stopBars forgets the bars' timing, as the editor detaches.
func (ed *editor) stopBars() {
	if cancel := ed.barTime.cancel; cancel != nil {
		cancel()
	}
	ed.barTime = barTime{}
}

// barsAlpha returns how opaque the thumbs are at now: 1 while they show, 0
// while they don't, and between as they go after the editor scrolled.
func (ed *editor) barsAlpha(now time.Time, pr ui.Preferences) float32 {
	switch {
	case ed.scrollbar.active, ed.o.keepScrollbars, pr.AlwaysShowScrollbars:
		return 1
	case ed.barStyle.Show == ui.ScrollbarsWhileScrolling:
		return ed.barTime.Alpha(now, pr.ReduceMotion)
	case ed.barsHovered():
		return 1
	}
	return 0
}

// overBar reports whether the pointer is over a bar that takes it.
func (ed *editor) overBar() bool {
	return ed.pointerIn && (ed.region == regionVScroll || ed.region == regionHScroll)
}

// preferences returns the desktop's settings, none outside a window.
func (ed *editor) preferences() ui.Preferences {
	if ed.c == nil {
		return ui.Preferences{}
	}
	return ed.c.Preferences()
}
