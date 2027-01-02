package terminal

// ProgressState is what a program does as it reports its progress.
type ProgressState uint8

const (
	ProgressNone          ProgressState = iota // no progress to show, or no longer
	ProgressNormal                             // at a percentage
	ProgressError                              // failed
	ProgressIndeterminate                      // at work, for an unknown time
	ProgressPaused                             // on hold
)

// Progress is a report of a program's progress (OSC 9;4), as ConEmu and
// Windows Terminal take them. HasPercent distinguishes zero from unknown.
type Progress struct {
	State      ProgressState
	Percent    int // 0 to 100
	HasPercent bool
}

// Progress returns the last progress a program reported (OSC 9;4), and
// whether one did. The report stays until the next: a program that ends
// without taking its progress back leaves it.
func (t *Terminal) Progress() (Progress, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.progress == nil {
		return Progress{}, false
	}
	return *t.progress, true
}
