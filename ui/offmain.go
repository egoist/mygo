package ui

import (
	"sync"

	"github.com/egoist/mygo/internal/reactive"
)

type offMainUse struct {
	at    string
	write bool
}

func (u offMainUse) String() string {
	if u.write {
		return "A signal is written on a goroutine at " + u.at + ": signals belong to the main thread, and the app may panic later, anywhere in MyGo."
	}
	return "A signal is read on a goroutine at " + u.at + ": signals belong to the main thread, and the app may panic later, anywhere in MyGo."
}

var offMain struct {
	sync.Mutex
	seen  map[offMainUse]int
	order []offMainUse
	from  int
}

func noteOffMain(u offMainUse) {
	offMain.Lock()
	defer offMain.Unlock()
	if i, ok := offMain.seen[u]; ok && i >= offMain.from {
		return
	}
	if offMain.seen == nil {
		offMain.seen = map[offMainUse]int{}
	}
	offMain.seen[u] = len(offMain.order)
	offMain.order = append(offMain.order, u)
}

func offMainBegin() int {
	offMain.Lock()
	defer offMain.Unlock()
	offMain.from = len(offMain.order)
	return offMain.from
}

// reportOffMain records signal uses from non-driving goroutines while Testers
// run, exempting Recorder frames and real windows' main threads.
func reportOffMain(write bool) bool {
	if onTesterMain() {
		return false
	}
	if recordingHeld.Load() != 0 {
		return false
	}
	if h := windowsMain.Load(); h != nil && h.isMain() {
		return false
	}
	at := untrackedAt()
	if at == "" {
		return true
	}
	noteOffMain(offMainUse{at: at, write: write})
	return true
}

// OffMain returns where a signal was read or written on a goroutine other than
// the Tester's since it was made, each place once. Builds with mygo_noinspector
// return nil.
func (t *Tester) OffMain() []string {
	if !reactive.DisposedMemoDiagnostics {
		return nil
	}
	offMain.Lock()
	defer offMain.Unlock()
	out := make([]string, len(offMain.order)-t.offMainFrom)
	for i, u := range offMain.order[t.offMainFrom:] {
		out[i] = u.String()
	}
	return out
}
