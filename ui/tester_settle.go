package ui

import (
	"reflect"
	"slices"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/scene"
)

// frameShown is what a frame of a Tester showed: its pixels, which diff
// remembers, its layout, and what a test reads of it.
type frameShown struct {
	diff          scene.Differ
	labels        []labelNode
	hits          []hit
	places, spare []hitPlace
	focused       uint64
	cursor        Cursor
	caret         platform.RectF
	said          int
	access        *platform.AccessTree
}

// hitPlace is where hit testing finds a hit box: the transform and the
// visible box its state had at the frame, as the state changes after.
type hitPlace struct {
	world          scene.Affine
	vx, vy, vw, vh float32
}

// repeated remembers the frame t ran last in place of the one before it,
// and reports whether it showed all that one did.
func (f *frameShown) repeated(t *Tester) bool {
	rt, h := t.rt, t.h
	f.diff.Reach = 1 // as the CPU renderer compares: an antialiased edge, no wide colors
	damage, ok := f.diff.Diff(h.last)
	f.spare = f.spare[:0]
	for _, x := range rt.hits {
		s := x.st
		f.spare = append(f.spare, hitPlace{s.world, s.vx, s.vy, s.vw, s.vh})
	}
	said := len(h.told) + len(h.announced) + len(h.alerts)
	same := ok && len(damage) == 0 && slices.Equal(f.labels, rt.labels) && slices.Equal(f.hits, rt.hits) &&
		slices.Equal(f.places, f.spare) && f.focused == rt.focused && f.cursor == h.cursor &&
		f.caret == h.ime.Caret && f.said == said &&
		(f.access == h.access || reflect.DeepEqual(f.access, h.access))
	f.diff.Remember(h.last)
	f.labels = append(f.labels[:0], rt.labels...)
	f.hits = append(f.hits[:0], rt.hits...)
	f.places, f.spare = f.spare, f.places
	f.focused, f.cursor, f.caret = rt.focused, h.cursor, h.ime.Caret
	f.said, f.access = said, h.access
	return same
}

// forget lets go of the frame remembered, of its images, the states of its
// elements and what a screen reader got of it, for the next settle to
// start anew.
func (f *frameShown) forget() {
	f.diff.Forget()
	clear(f.labels[:cap(f.labels)])
	clear(f.hits[:cap(f.hits)])
	f.labels, f.hits, f.places, f.access = f.labels[:0], f.hits[:0], f.places[:0], nil
}
