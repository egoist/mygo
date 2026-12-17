package ui

import (
	"slices"
	"time"
)

const (
	// barFlashHold is how long an overlay scroll bar stays visible after
	// scrolling, and barFlashFade how long it takes to fade out (instant
	// when ReduceMotion is set).
	barFlashHold = 700 * time.Millisecond
	barFlashFade = 250 * time.Millisecond
)

// barFlash tracks an overlay scroll bar shown briefly after scrolling.
type barFlash struct {
	id    nodeID
	gen   uint32
	until time.Time
}

// flashBars shows the overlay scroll bars of id briefly after scrolling,
// when the desktop uses overlay scroll bars and the container's bars are
// neither hidden nor kept. Continuous scrolls update the deadline in place
// with zero allocations.
func (e *engine) flashBars(id nodeID) {
	if e.barDrag.id == id || e.prefs.AlwaysShowScrollbars || e.touch != nil && e.lastTouch {
		return
	}
	xe := e.ext[id]
	if xe == nil {
		return
	}
	if b := xe.bars; b != nil && (b.hide&barHideAll != 0 || b.keep) {
		return
	}
	n := e.n(id)
	if n.flags&flagRemoved != 0 {
		return
	}
	base := e.clock()
	if e.inFrame && !e.now.IsZero() {
		base = e.now
	}
	until := base.Add(barFlashHold)
	gen := n.gen
	for i := range e.barFlashes {
		f := &e.barFlashes[i]
		if f.id == id && f.gen == gen {
			f.until = until
			if e.barFlashStop == nil {
				e.armBarFlash()
			}
			return
		}
	}
	e.barFlashes = append(e.barFlashes, barFlash{id: id, gen: gen, until: until})
	if e.barFlashStop == nil {
		e.armBarFlash()
	}
}

// armBarFlash schedules the single hold timer for the earliest pending
// overlay scroll bar flash.
func (e *engine) armBarFlash() {
	if e.barFlashStop != nil {
		e.barFlashStop()
		e.barFlashStop = nil
	}
	var earliest time.Time
	for _, f := range e.barFlashes {
		if earliest.IsZero() || f.until.Before(earliest) {
			earliest = f.until
		}
	}
	if earliest.IsZero() {
		return
	}
	e.barFlashStop = e.schedule(max(earliest.Sub(e.clock()), 0), e.wakeBarFlashes)
}

// wakeBarFlashes runs when the earliest overlay scroll bar hold ends:
// containers still holding re-arm the timer, those already shown by hover
// or drag drop silently without an idle repaint, and the rest wake a frame
// to fade out (or hide at once under ReduceMotion).
func (e *engine) wakeBarFlashes() {
	e.barFlashStop = nil
	now := e.clock()
	kept := e.barFlashes[:0]
	var earliest time.Time
	for _, f := range e.barFlashes {
		if !e.alive(f.id, f.gen) || e.prefs.AlwaysShowScrollbars {
			continue
		}
		xe := e.ext[f.id]
		if xe == nil || xe.bars != nil && (xe.bars.hide&barHideAll != 0 || xe.bars.keep) {
			continue
		}
		if now.Before(f.until) {
			kept = append(kept, f)
			if earliest.IsZero() || f.until.Before(earliest) {
				earliest = f.until
			}
			continue
		}
		if e.barsShown(f.id, xe) {
			continue
		}
		kept = append(kept, f)
		e.mark(f.id, dirtyPaint)
	}
	e.barFlashes = kept
	if !earliest.IsZero() {
		e.barFlashStop = e.schedule(max(earliest.Sub(now), 0), e.wakeBarFlashes)
	}
}

// clearBarFlash drops the overlay scroll flash of id (or all of them when
// id is 0) and cancels the hold timer once none remain.
func (e *engine) clearBarFlash(id nodeID) {
	for i := len(e.barFlashes) - 1; i >= 0; i-- {
		if id == 0 || e.barFlashes[i].id == id {
			e.barFlashes = slices.Delete(e.barFlashes, i, i+1)
		}
	}
	if len(e.barFlashes) == 0 {
		if e.barFlashStop != nil {
			e.barFlashStop()
			e.barFlashStop = nil
		}
		e.barFading = false
	}
}

// tickBarFlashes advances overlay scroll bar flashes to now: silent during
// the hold (the hold timer wakes the frame when fading starts), repainting
// each frame while fading out unless ReduceMotion hides the bar at once.
func (e *engine) tickBarFlashes(now time.Time) {
	e.barFading = false
	if len(e.barFlashes) == 0 {
		return
	}
	kept := e.barFlashes[:0]
	hasHolding := false
	for _, f := range e.barFlashes {
		if !e.alive(f.id, f.gen) || e.prefs.AlwaysShowScrollbars {
			continue
		}
		xe := e.ext[f.id]
		if xe == nil || xe.bars != nil && (xe.bars.hide&barHideAll != 0 || xe.bars.keep) {
			continue
		}
		if now.Before(f.until) {
			hasHolding = true
			kept = append(kept, f)
			continue
		}
		if e.reduceMotion || !now.Before(f.until.Add(barFlashFade)) || e.barsShown(f.id, xe) {
			if !e.barsShown(f.id, xe) {
				e.mark(f.id, dirtyPaint)
			}
			continue
		}
		e.mark(f.id, dirtyPaint)
		e.barFading = true
		kept = append(kept, f)
	}
	e.barFlashes = kept
	if !hasHolding && e.barFlashStop != nil {
		e.barFlashStop()
		e.barFlashStop = nil
	}
}

// barFlashAlpha returns the opacity (0..1) of an overlay scroll bar shown
// briefly after scrolling.
func (e *engine) barFlashAlpha(id nodeID) float32 {
	if len(e.barFlashes) == 0 {
		return 0
	}
	gen := e.n(id).gen
	for _, f := range e.barFlashes {
		if f.id != id || f.gen != gen {
			continue
		}
		now := e.now
		if now.IsZero() {
			now = e.clock()
		}
		if now.Before(f.until) {
			return 1
		}
		if e.reduceMotion {
			return 0
		}
		return max(0, 1-float32(now.Sub(f.until))/float32(barFlashFade))
	}
	return 0
}
