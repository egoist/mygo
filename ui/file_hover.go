package ui

import (
	"slices"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/transfer"
)

// FileDragHover reports whether a native drag offering files is over e
// or a descendant in the topmost hit chain. Read it as the view builds
// to highlight or reveal UI during a drag. Disabled elements report false.
// Hover holds through the build that delivers a drop so that a revealed
// destination can read it. Use DroppedFiles or DropData to take files.
func (e *node) FileDragHover() bool {
	rt := e.c.rt
	if rt.observeFileHover == nil {
		h := &fileHoverState{observers: make(map[uint64]struct{})}
		rt.observeFileHover, rt.updateFileHover = h.observe, h.update
	}
	return rt.observeFileHover(e)
}

func (h *fileHoverState) observe(e *node) bool {
	rt := e.c.rt
	if h.frame != rt.frame || h.pass != rt.pass {
		clear(h.observers)
		h.frame, h.pass = rt.frame, rt.pass
	}
	h.observers[e.id] = struct{}{}
	return !e.IsDisabled() && slices.Contains(h.over, e.id)
}

type fileHoverState struct {
	frame         uint64
	pass          int
	observers     map[uint64]struct{}
	x, y          float64 // window DIPs, so a change of content zoom moves what is under the drag
	active        bool
	over, scratch []uint64
}

// update follows offers and resolves observers against the last
// committed hit tree. SurfaceFrame rechecks a stationary drag after layout.
func (h *fileHoverState) update(rt *engine, kind platform.SurfaceEventKind, x, y float64, drag *platform.DataDragEvent) bool {
	built := h.frame == rt.frame && h.pass == rt.pass && len(h.observers) != 0
	zoom := float64(rt.zoomFactor())
	switch kind {
	case platform.FileDragOver, platform.DataDragOver:
		h.x, h.y = x*zoom, y*zoom
		// An unobserved drag may never deliver a leave on GTK. Avoid
		// reviving that position if an observer is built later.
		h.active = built && x >= 0 && y >= 0
		if kind == platform.DataDragOver {
			h.active = h.active && drag != nil && (drag.HasFiles || slices.Contains(drag.Offer.Formats, transfer.FileList))
			if drag != nil {
				drag.TrackHover = h.active
			}
		}
	case platform.SurfaceFrame:
		// Keep the position from the last drag event.
	case platform.FileDrop, platform.DataDrop:
		// Keep the last answer for the build that reads the drop. Its
		// commit clears it, even when there was no actual destination.
		h.active = false
		return len(h.over) != 0
	default:
		h.active = false
	}
	next := h.scratch[:0]
	if h.active && built {
		chain := rt.appendHitChain(next, float32(h.x/zoom), float32(h.y/zoom))
		// Keep only the observers from the hit chain, in the same buffer.
		next = chain[:0]
		for _, id := range chain {
			if _, watching := h.observers[id]; watching && rt.states[id].flags&flagDisabled == 0 {
				next = append(next, id)
			}
		}
	}
	if slices.Equal(next, h.over) {
		h.scratch = next
		return false
	}
	h.over, h.scratch = next, h.over
	return true
}
