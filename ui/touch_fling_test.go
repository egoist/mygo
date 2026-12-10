package ui

import (
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/style"
)

// flingRecorder makes a finger fling over an element that takes scrolling
// itself, so a test can measure the whole curve without a content height.
func flingRecorder(t *testing.T, density float32) (*Tester, *fingers, *float64) {
	t.Helper()
	var el Element
	tt := NewTester(func() {
		el = Box().Style(style.Width(style.Fill), style.Height(style.Fill))
	}, 200, 200)
	tt.SetScale(density)
	tt.e.enableTouch()
	var got float64
	tt.e.x(el.id).onScroll = func(dx, dy float32) bool {
		got += float64(dy)
		return true
	}
	return tt, tt.e.touch.(*fingers), &got
}

// Android's spline at 440 dpi, from #2928. The other densities are reference
// values from the same OverScroller formula, in DIPs after the pixel conversion.
func TestFlingAndroidCurve(t *testing.T) {
	tests := []struct {
		name        string
		density     float32
		pxPerSecond float32
		wait        time.Duration
		wantDIP     float64
	}{
		{"500px/s", 2.75, 500, 10 * time.Second, 27.692883862444212 / 2.75},
		{"1000px/s", 2.75, 1000, 10 * time.Second, 92.26496354047568 / 2.75},
		{"2000px/s", 2.75, 2000, 10 * time.Second, 307.4011193420704 / 2.75},
		{"3000px/s", 2.75, 3000, 10 * time.Second, 621.5083867675878 / 2.75},
		{"5000px/s", 2.75, 5000, 10 * time.Second, 1508.814298319902 / 2.75},
		{"8000px/s", 2.75, 8000, 10 * time.Second, 3412.26463239201 / 2.75},
		{"negative", 2.75, -2000, 10 * time.Second, -307.4011193420704 / 2.75},
		{"zero", 2.75, 0, time.Second, 0},
		{"tiny", 2.75, 1e-6, time.Second, 7.930410363805408e-15},
		{"huge", 2.75, 1e9, 7200 * time.Second, 877626565173.2538},
		{"density1", 1, 500, 10 * time.Second, 58.32229635721353},
		{"density4", 4, 2000, 10 * time.Second, 58.32229635721353},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			withOverscroll(t, overscrollStretch)
			_, f, got := flingRecorder(t, tc.density)
			start := f.now()
			f.fl = fling{on: true, x: 100, y: 100, vy: tc.pxPerSecond / tc.density, at: start}
			if moving := f.flingStep(start.Add(tc.wait)); moving {
				t.Fatal("fling did not stop")
			}
			tol := math.Max(1e-9, math.Abs(tc.wantDIP)*1e-5)
			if math.Abs(*got-tc.wantDIP) > tol {
				t.Fatalf("fling of %g px/s at %gx moved %g DIPs, want %g", tc.pxPerSecond, tc.density, *got, tc.wantDIP)
			}
		})
	}
}

// The distance at fractions of Android's spline duration, not only its final
// value: OverScroller has already covered about 86% at half duration.
func TestFlingAndroidCurveProgress(t *testing.T) {
	withOverscroll(t, overscrollStretch)
	_, f, got := flingRecorder(t, 2.75)
	start := f.now()
	f.fl = fling{on: true, x: 100, y: 100, vy: 2000 / 2.75, at: start}
	f.initAndroidFling()
	duration := f.fl.splineDuration
	wantTotal := 307.4011193420704 / 2.75
	steps := []struct {
		at       time.Duration
		progress float64
	}{
		{duration / 4, 0.5838148096465687},
		{duration / 2, 0.858404943934298},
		{duration * 3 / 4, 0.9710654272927144},
		{duration - time.Nanosecond, 0.999999999969129},
		{duration, 1},
	}
	for i, step := range steps {
		moving := f.flingStep(start.Add(step.at))
		if moving != (i < len(steps)-1) {
			t.Fatalf("at %v: moving %v", step.at, moving)
		}
		want := wantTotal * step.progress
		if math.Abs(*got-want) > math.Abs(want)*2e-4 {
			t.Fatalf("at %v: moved %g DIPs, want %g", step.at, *got, want)
		}
	}
}

// iOS keeps UIKit's exponential deceleration rather than Android's spline.
func TestFlingIOSCurveUnchanged(t *testing.T) {
	withOverscroll(t, overscrollBounce)
	_, f, got := flingRecorder(t, 2.75)
	start := f.now()
	const velocity = 2000.0 / 2.75
	f.fl = fling{on: true, x: 100, y: 100, vy: velocity, at: start}
	const elapsed = 100 * time.Millisecond
	if !f.flingStep(start.Add(elapsed)) {
		t.Fatal("fling ended too soon")
	}
	k := math.Pow(flingDecay, float64(elapsed)/float64(time.Millisecond))
	want := velocity * (1 - k) / -math.Log(flingDecay) / 1000
	if math.Abs(*got-want) > 1e-4 {
		t.Fatalf("iOS fling moved %g DIPs, want %g", *got, want)
	}
}

// Android's scroll-to-top picks the spline velocity that covers exactly the
// distance back to the start.
func TestFlingAndroidScrollToTop(t *testing.T) {
	withOverscroll(t, overscrollStretch)
	var sv Element
	tt := NewTester(tallScroller(&sv, 5000), 200, 200)
	tt.SetScale(2.75)
	tt.e.enableTouch()
	tt.Scroll(Point{100, 100}, 0, 500)
	if y, _ := scrollOf(tt, sv); y != 500 {
		t.Fatalf("scrolled to %v", y)
	}
	tt.send(platform.SurfaceEvent{Kind: platform.SurfaceScrollToTop})
	for range 200 {
		tt.Advance(16 * time.Millisecond)
	}
	if y, _ := scrollOf(tt, sv); math.Abs(float64(y)) > 1e-3 {
		t.Fatalf("after Android scroll-to-top: at %v", y)
	}
}
