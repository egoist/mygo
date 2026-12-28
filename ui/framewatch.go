package ui

import "time"

// FrameWatch is what one window tells an app that asked to watch its frames
// (#4860). Zero when nothing is watching, and then a frame measures nothing
// for it. GPU execution time and the moment the display showed the frame are
// not here: a present can include waiting on the driver, and those two stay
// separate and may be unavailable.
type FrameWatch struct {
	// ID counts the frames this window presented while it was watched.
	ID int
	// Paint and Present are how long the frame spent painting and presenting.
	Paint, Present time.Duration
	// Path says how the window drew the frame: on the GPU, with what its
	// renderer says, or on the CPU. Empty where the window says nothing.
	Path string
	// Software reports a frame that did not draw on a GPU.
	Software bool
}

// frameWatchFn is the app's function for one window, set while it watches.
type frameWatchFn func(FrameWatch)

// setFrameWatch starts or stops watching this window's frames. Measuring
// starts with the watch, and a window that was only measuring for it stops
// when the watch does.
func (e *engine) setFrameWatch(fn frameWatchFn) {
	e.watched = fn
	if fn != nil && e.fstats == nil {
		e.fstats = newFrameStats(frameStatsThreshold)
	}
	if fn == nil && e.fstats != nil && !frameStatsOn {
		e.fstats = nil
	}
}

// watchFrame tells fn about the frame that just presented, when one is
// watching. Nothing is read or timed for it while fn is nil.
func (e *engine) watchFrame(fn frameWatchFn, path string, software bool) {
	if fn == nil || e.fstats == nil {
		return
	}
	fn(FrameWatch{
		ID:       e.stats.Frames,
		Paint:    e.fstats.laps[phasePaint],
		Present:  e.fstats.laps[phasePresent],
		Path:     path,
		Software: software,
	})
}
