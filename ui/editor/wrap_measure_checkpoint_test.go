package editor

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestWrapMeasureBudgetCheckpoints(t *testing.T) {
	for _, tc := range []struct {
		name   string
		long   bool
		hidden []lineSpan
		want   int
	}{
		{name: "line count", want: 256},
		{name: "byte count", long: true, want: 4},
		{name: "hidden lines", hidden: []lineSpan{{from: 10, to: 20}}, want: 267},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lines := slices.Repeat([]string{"abc"}, 1024)
			if tc.long {
				// The first three lines supply nine bytes, excluding newlines.
				lines[3] = strings.Repeat("x", (64<<10)-9)
			}
			var v view
			v.wrap = true
			v.setBuffer(NewBuffer(strings.Join(lines, "\n")))
			w := &v.heights.wraps
			// Leave a distant line unmeasured so the background loop runs.
			for i := range len(lines) - 1 {
				w.set(i, 1+i%3)
			}
			v.heights.setHidden(tc.hidden)
			if v.measureWraps(0, -time.Nanosecond) || v.wrapAt != tc.want {
				t.Fatalf("measurement stopped at %d, want %d", v.wrapAt, tc.want)
			}
			if w.known != len(lines)-1 || w.extra[len(lines)-1] != wrapUnknown {
				t.Fatal("measurement changed a cached row")
			}
		})
	}
}

// A skipped known run contributes exactly the same bytes as EachLine,
// including when the previous run ended between budget checkpoints.
func TestSkipKnownWrapsCheckpoint(t *testing.T) {
	for _, tc := range []struct {
		name                                               string
		lines                                              []string
		from, to, count, bytes, want, wantCount, wantBytes int
		stopped                                            bool
	}{
		{name: "line count carry", lines: slices.Repeat([]string{"abc"}, 300), from: 20, to: 300, count: 250, want: 26, wantCount: 256, stopped: true},
		{name: "byte count carry", lines: []string{"abc", "def", "ghi", "jkl"}, from: 1, to: 4, bytes: (64 << 10) - 6, want: 3, wantCount: 2, stopped: true},
		{name: "last line", lines: []string{"a", "b", "cd"}, from: 1, to: 3, bytes: (64 << 10) - 4, want: 3, wantCount: 2, wantBytes: (64 << 10) - 1},
		{name: "empty last line", lines: []string{"a", ""}, from: 0, to: 2, bytes: (64 << 10) - 2, want: 2, wantCount: 2, wantBytes: (64 << 10) - 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var v view
			v.wrap = true
			v.setBuffer(NewBuffer(strings.Join(tc.lines, "\n")))
			for i := range tc.lines {
				v.heights.wraps.set(i, 1)
			}
			end, count, bytes, stopped := v.skipKnownWraps(tc.from, tc.to, tc.count, tc.bytes, time.Now(), -time.Nanosecond)
			if end != tc.want || count != tc.wantCount || bytes != tc.wantBytes || stopped != tc.stopped {
				t.Fatalf("got %d %d %d %v, want %d %d %d %v", end, count, bytes, stopped, tc.want, tc.wantCount, tc.wantBytes, tc.stopped)
			}
		})
	}
}

// The warm-tail shortcut may complete only if no earlier budget checkpoint
// can stop the original traversal.
func TestWrapMeasureTailCheckpoints(t *testing.T) {
	for _, tc := range []struct {
		name         string
		tail         int
		firstUnknown bool
		long         bool
		want         int
	}{
		{name: "short tail", tail: 2, want: 1024},
		{name: "single dirty tail line", tail: 2, firstUnknown: true, want: 1024},
		{name: "single dirty tail line at byte checkpoint", tail: 2, firstUnknown: true, long: true, want: 1023},
		{name: "last line checkpoint", tail: 256, want: 1024},
		{name: "earlier line checkpoint", tail: 257, want: 1023},
		{name: "earlier byte checkpoint", tail: 2, long: true, want: 1023},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lines := slices.Repeat([]string{"abc"}, 1024)
			if tc.long {
				lines[1022] = strings.Repeat("x", 64<<10)
			}
			var v view
			v.wrap = true
			v.setBuffer(NewBuffer(strings.Join(lines, "\n")))
			w := &v.heights.wraps
			v.wrapAt = len(lines) - tc.tail
			unknown := len(lines) - 1
			if tc.firstUnknown {
				unknown = v.wrapAt
			}
			for i := range lines {
				if i != unknown {
					w.set(i, 1+i%3)
				}
			}
			done := v.measureWraps(len(lines)-1, -time.Nanosecond)
			if v.wrapAt != tc.want || done != (tc.want == len(lines)) {
				t.Fatalf("got %d %v, want %d", v.wrapAt, done, tc.want)
			}
			if w.known != len(lines) {
				t.Fatalf("known = %d, want %d", w.known, len(lines))
			}
		})
	}
}
