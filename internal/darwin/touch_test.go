//go:build darwin && !ios

package darwin

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/internal/platform"
)

type touchTestHandler struct {
	platform.WindowHandler
	events []platform.SurfaceEvent
	drag   platform.RectF
}

func (h *touchTestHandler) SurfaceEvent(ev platform.SurfaceEvent) bool {
	if ev.Kind == platform.DragRegionAt {
		return h.drag.Contains(ev.X, ev.Y)
	}
	h.events = append(h.events, ev)
	return false
}

func TestDirectTouchMessages(t *testing.T) {
	load()
	const (
		touchDown   = platform.TouchDown
		touchMove   = platform.TouchMove
		touchUp     = platform.TouchUp
		touchCancel = platform.TouchCancel
		movePtr     = platform.PointerMove
		press       = platform.PointerDown
		release     = platform.PointerUp
		zoom        = platform.PointerZoom
		leave       = platform.PointerLeave
	)
	type step struct {
		kind  platform.SurfaceEventKind
		ident string
		x, y  float64
		ts    float64
	}
	for _, c := range []struct {
		name  string
		steps []step
		taken []bool
		want  []platform.SurfaceEventKind
		check func(t *testing.T, evs []platform.SurfaceEvent)
	}{
		{
			name: "drag forwards Touch: true pointer stream",
			steps: []step{
				{touchDown, "f1", 100, 200, 1.000},
				{touchMove, "f1", 100, 180, 1.016},
				{touchMove, "f1", 100, 150, 1.032},
				{touchUp, "f1", 100, 150, 1.080},
			},
			taken: []bool{true, true, true, true},
			want:  []platform.SurfaceEventKind{touchDown, movePtr, press, touchMove, movePtr, touchMove, movePtr, touchUp, release, leave},
			check: func(t *testing.T, evs []platform.SurfaceEvent) {
				for _, ev := range evs {
					if ev.Kind >= movePtr && ev.Kind <= leave {
						if !ev.Touch {
							t.Errorf("pointer event %v missing Touch: true: %+v", ev.Kind, ev)
						}
						if ev.Kind != leave && ev.Pointer != platform.PointerTouch {
							t.Errorf("pointer event %v missing PointerTouch: %+v", ev.Kind, ev)
						}
					}
				}
				if got := evs[6]; got.Kind != movePtr || got.X != 100 || got.Y != 150 || got.TouchTime != 1.032 || got.Time != 1032 {
					t.Errorf("drag move %+v: want x=100 y=150 time=1032 touchTime=1.032", got)
				}
			},
		},
		{
			name: "double tap increments click count and matches equal identities",
			steps: []step{
				{touchDown, "tap-finger", 120, 220, 2.000},
				{touchUp, "tap-finger", 120, 220, 2.050},
				{touchDown, "tap-finger-2", 124, 222, 2.150},
				{touchUp, "tap-finger-2", 124, 222, 2.200},
			},
			taken: []bool{true, true, true, true},
			want:  []platform.SurfaceEventKind{touchDown, movePtr, press, touchUp, release, leave, touchDown, movePtr, press, touchUp, release, leave},
			check: func(t *testing.T, evs []platform.SurfaceEvent) {
				if evs[2].Clicks != 1 {
					t.Errorf("first tap clicks = %d, want 1", evs[2].Clicks)
				}
				if evs[8].Clicks != 2 {
					t.Errorf("second tap clicks = %d, want 2", evs[8].Clicks)
				}
				if evs[0].ID != evs[3].ID {
					t.Errorf("touch IDs mismatch across distinct NSString instances with equal value: %d vs %d", evs[0].ID, evs[3].ID)
				}
			},
		},
		{
			name: "pinch cancels active press and zooms",
			steps: []step{
				{touchDown, "a", 100, 200, 3.000},
				{touchDown, "b", 200, 200, 3.010},
				{touchMove, "b", 300, 200, 3.030},
				{touchUp, "b", 300, 200, 3.100},
				{touchUp, "a", 100, 200, 3.110},
			},
			taken: []bool{true, true, true, true, true},
			want:  []platform.SurfaceEventKind{touchDown, movePtr, press, touchDown, release, leave, touchMove, movePtr, zoom, touchUp, touchUp},
			check: func(t *testing.T, evs []platform.SurfaceEvent) {
				if !evs[4].Canceled || !evs[4].Touch {
					t.Errorf("second finger should cancel active press: %+v", evs[4])
				}
				if evs[8].Kind != zoom || evs[8].Scale != 2 {
					t.Errorf("pinch zoom %+v, want scale=2", evs[8])
				}
			},
		},
		{
			name: "canceled touch does not click",
			steps: []step{
				{touchDown, "c1", 100, 200, 4.000},
				{touchCancel, "c1", 100, 200, 4.050},
			},
			taken: []bool{true, true},
			want:  []platform.SurfaceEventKind{touchDown, movePtr, press, touchCancel, release, leave},
			check: func(t *testing.T, evs []platform.SurfaceEvent) {
				if !evs[4].Canceled || !evs[4].Touch {
					t.Errorf("canceled up %+v, want Canceled: true, Touch: true", evs[4])
				}
			},
		},
		{
			name: "finger on drag region left out while second finger hits content",
			steps: []step{
				{touchDown, "drag", 100, 20, 5.000},
				{touchDown, "body", 100, 200, 5.010},
				{touchUp, "body", 100, 200, 5.060},
				{touchUp, "drag", 100, 60, 5.070},
			},
			taken: []bool{false, true, true, false},
			want:  []platform.SurfaceEventKind{touchDown, movePtr, press, touchUp, release, leave},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			withPool(func() {
				h := &touchTestHandler{drag: platform.RectF{W: 400, H: 40}}
				s := &surface{w: &window{h: h, opts: &platform.WindowOptions{}}}
				defer s.touch.reset()
				for i, st := range c.steps {
					// Allocate a fresh NSString per step to verify isEqual: identity matching.
					ident := nsString(st.ident)
					if got := s.directTouchMessage(st.kind, ident, st.x, st.y, st.ts, 0); got != c.taken[i] {
						t.Errorf("step %d (%v %q): taken %v, want %v", i, st.kind, st.ident, got, c.taken[i])
					}
				}
				var kinds []platform.SurfaceEventKind
				for _, ev := range h.events {
					kinds = append(kinds, ev.Kind)
				}
				if !slices.Equal(kinds, c.want) {
					t.Fatalf("sent %v, want %v", kinds, c.want)
				}
				if c.check != nil {
					c.check(t, h.events)
				}
			})
		})
	}
}

func TestDirectTouchRecognizerAttachment(t *testing.T) {
	load()
	withPool(func() {
		registerTouchClass()
		v := msgInitRect(send(class("NSView"), "alloc"), sel("initWithFrame:"), NSRect{Size: NSSize{Width: 200, Height: 200}})
		defer release(v)
		s := &surface{view: v}
		s.attachTouchRecognizer()
		if s.touchRecognizer == 0 {
			t.Fatal("attachTouchRecognizer left touchRecognizer nil")
		}
		if respondsTo(s.touchRecognizer, "allowedTouchTypes") {
			if got := send(s.touchRecognizer, "allowedTouchTypes"); got != nsTouchTypeMaskDirect {
				t.Errorf("allowedTouchTypes = %#x, want %#x (NSTouchTypeMaskDirect)", got, nsTouchTypeMaskDirect)
			}
		}
		if respondsTo(s.touchRecognizer, "delaysPrimaryMouseButtonEvents") && sendBool(s.touchRecognizer, "delaysPrimaryMouseButtonEvents") {
			t.Error("delaysPrimaryMouseButtonEvents = true, want false")
		}
		if respondsTo(s.touchRecognizer, "cancelsTouchesInView") && sendBool(s.touchRecognizer, "cancelsTouchesInView") {
			t.Error("cancelsTouchesInView = true, want false")
		}
		if n := sendInt(send(v, "gestureRecognizers"), "count"); n != 1 {
			t.Errorf("gestureRecognizers count = %d, want 1", n)
		}
		s.destroyTouchRecognizer()
		if s.touchRecognizer != 0 {
			t.Error("destroyTouchRecognizer did not clear touchRecognizer")
		}
		if n := sendInt(send(v, "gestureRecognizers"), "count"); n != 0 {
			t.Errorf("gestureRecognizers count after destroy = %d, want 0", n)
		}
	})
}
