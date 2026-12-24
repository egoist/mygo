// Package bartime times the scroll bars that show while a view scrolls and
// for a moment after (ui.ScrollbarsWhileScrolling), alike for ui's scroll
// containers and for the views that paint their own bars.
package bartime

import "time"

const (
	// Hold is how long a bar stays after its view scrolled, and Fade how
	// long it takes to fade out then.
	Hold = 700 * time.Millisecond
	Fade = 250 * time.Millisecond
)

// Alpha returns the opacity, 0 to 1, at now of a bar held until until; still
// has it go at once rather than fade, as less motion asks.
func Alpha(until, now time.Time, still bool) float32 {
	switch {
	case until.IsZero():
		return 0
	case now.Before(until):
		return 1
	case still:
		return 0
	}
	return max(0, 1-float32(now.Sub(until))/float32(Fade))
}

// Timer times the bars of a view that paints its own.
type Timer struct {
	until time.Time
	held  bool
}

// Step follows the view to now: moved, it scrolled since the last step;
// held, the pointer is over a bar that shows, or drags its thumb, which
// keeps the bars, and starts their moment again as it lets them go.
func (t *Timer) Step(now time.Time, moved, held bool) {
	if moved || t.held && !held {
		t.until = now.Add(Hold)
	}
	t.held = held
}

// Alpha returns the bars' opacity at now.
func (t *Timer) Alpha(now time.Time, still bool) float32 {
	if t.held {
		return 1
	}
	return Alpha(t.until, now, still)
}

// Going reports whether the bars are on their way out at now: a view paints
// them frame after frame then, until their Alpha at the frame's time, which
// may lag now, is 0.
func (t *Timer) Going(now time.Time) bool {
	return !t.held && !now.Before(t.until) && now.Before(t.until.Add(Fade))
}

// Wait returns how long after now the bars start to go, 0 when nothing is
// to wait for: they are held, going or gone.
func (t *Timer) Wait(now time.Time) time.Duration {
	if t.held {
		return 0
	}
	return max(0, t.until.Sub(now))
}
