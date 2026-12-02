package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/internal/platform"
)

func TestTouchFlingUsesHostTimestamps(t *testing.T) {
	enableTouch()
	for _, sample := range []struct {
		name       string
		timestamps [4]float64
		arrival    time.Duration
		wantSpeed  float32
	}{
		{"queued movement", [4]float64{1, 1.04, 1.08, 1.09}, time.Millisecond, 40 / 0.09},
		{"stationary release", [4]float64{1, 1.04, 1.08, 1.25}, time.Millisecond, 0},
		{"no host clock", [4]float64{}, 30 * time.Millisecond, 40 / 0.09},
		{"missing release time", [4]float64{1, 1.04, 1.08, 0}, time.Millisecond, 0},
		{"host time after missing start", [4]float64{0, 1.04, 1.08, 1.09}, time.Millisecond, 20 / 0.05},
	} {
		t.Run(sample.name, func(t *testing.T) {
			var scroll ScrollState
			tt := coreNewTester(func(c *context) {
				coreScroll(c).Fill().TrackScroll(&scroll).Children(func() {
					coreBox(c).Height(1000).Shrink(0)
				})
			}, 200, 200)
			touch := func(kind platform.SurfaceEventKind, y, timestamp float64) {
				tt.Advance(sample.arrival)
				tt.send(platform.SurfaceEvent{Kind: kind, X: 100, Y: y, Touch: true, TouchTime: timestamp})
			}
			tt.send(platform.SurfaceEvent{Kind: platform.PointerMove, X: 100, Y: 150, Touch: true})
			touch(platform.PointerDown, 150, sample.timestamps[0])
			touch(platform.PointerMove, 130, sample.timestamps[1])
			touch(platform.PointerMove, 110, sample.timestamps[2])
			if scroll.Y != 20 {
				t.Fatalf("drag scrolled by %v, want 20", scroll.Y)
			}
			touch(platform.PointerUp, 110, sample.timestamps[3])
			if f := tt.rt.flinging; f.on != (sample.wantSpeed > 0) || abs32(f.vy-sample.wantSpeed) > 1 {
				t.Fatalf("fling active = %v, velocity = %.1f DIPs/s, want %.1f", f.on, f.vy, sample.wantSpeed)
			}
		})
	}
}
