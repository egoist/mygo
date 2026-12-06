package ui

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/surface"
)

type glassSurface struct {
	testSurface
	calls int
	last  []platform.GlassPlacement
}

func (s *glassSurface) NativeGlassSupported() bool { return true }

func (s *glassSurface) PlaceGlass(places []platform.GlassPlacement) {
	s.calls++
	s.last = slices.Clone(places)
}

func TestNativeGlassReplacedAfterResize(t *testing.T) {
	s := &glassSurface{}
	h := &windowHost{conn: &surface.Conn{Surface: s}}
	h.rt = newRuntime(func(c *context) {}, h)

	places := []platform.GlassPlacement{{
		ID:           1,
		Frame:        platform.RectF{X: 0, Y: 0, W: 400, H: 60},
		Clip:         platform.RectF{X: 0, Y: 0, W: 400, H: 60},
		CornerRadius: 18,
	}}

	h.placeGlass(places)
	if s.calls != 1 {
		t.Fatalf("initial PlaceGlass calls = %d, want 1", s.calls)
	}

	h.placeGlass(places)
	if s.calls != 1 {
		t.Fatalf("duplicate placeGlass calls = %d, want 1", s.calls)
	}

	h.event(platform.SurfaceEvent{Kind: platform.SurfaceResize})
	h.placeGlass(places)
	if s.calls != 2 {
		t.Fatalf("post-resize PlaceGlass calls = %d, want 2", s.calls)
	}

	h.placeGlass(places)
	if s.calls != 2 {
		t.Fatalf("post-resize duplicate placeGlass calls = %d, want 2", s.calls)
	}

	h.event(platform.SurfaceEvent{Kind: platform.SurfaceResize})
	h.placeGlass(nil)
	if s.calls != 3 || len(s.last) != 0 {
		t.Fatalf("post-resize empty PlaceGlass = (calls=%d, len=%d), want (3, 0)", s.calls, len(s.last))
	}
}
