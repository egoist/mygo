package mobile

import (
	"testing"

	"github.com/egoist/mygo/internal/mobile/wire"
	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/wait"
)

// A frame that moves views presents on the UI thread, once they moved,
// whether it was handed over before they were placed or after; without a
// handoff, as on Android, they move as the frame places them.
func TestHandoff(t *testing.T) {
	handoffForTests = true
	defer func() { handoffForTests = false }()
	for _, tc := range []struct {
		name         string
		hands, first bool
	}{
		{"handed over before the views are placed", true, true},
		{"handed over after", true, false},
		{"not handed over", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, h := startBackend(t)
			w, wh := surfaceWindow(t, b, h)
			presented := make(chan bool, 1)
			onMain(b, func() {
				v, err := w.s.NewWebView(&platform.WindowOptions{}, &winHandler{})
				if err != nil {
					t.Error(err)
					return
				}
				var handoff func(func())
				if tc.hands {
					handoff = w.s.Handoff()
				}
				place := func() {
					r := platform.RectF{W: 10, H: 10}
					w.s.PlaceWebViews([]platform.WebViewPlacement{{WebView: v, Clip: r, Frame: r}})
				}
				wh.hears = func(ev platform.SurfaceEvent) {
					if ev.Kind != platform.SurfaceFrame {
						return
					}
					present := func() { presented <- h.called(wire.CallPlaceViews) }
					if tc.first {
						handoff(present)
					}
					place()
					if tc.hands && !tc.first {
						handoff(present)
					}
					if held := w.s.places != nil; held != tc.hands {
						t.Errorf("the placements wait for the frame's end: %v, want %v", held, tc.hands)
					}
				}
				w.s.draw(true, 0)
				wh.hears = nil
				if w.s.places != nil || w.s.present != nil {
					t.Error("something is left of the frame")
				}
			})
			if !tc.hands {
				wait.Until(t, "the views to move", func() bool { return h.called(wire.CallPlaceViews) })
				return
			}
			if !wait.For(t, "the present", presented) {
				t.Error("presented before the views moved")
			}
		})
	}
}
