//go:build linux && !android && (amd64 || arm64 || loong64)

package linux

import (
	"testing"

	"github.com/egoist/mygo/internal/platform"
)

// TestOverlayWindow makes a layer surface of a frameless window above
// others and out of the taskbar, and of no window with a frame, a parent or
// a role of its own.
func TestOverlayWindow(t *testing.T) {
	overlay := func() platform.WindowOptions {
		return platform.WindowOptions{AlwaysOnTop: true, SkipTaskbar: true, Frameless: true}
	}
	if o := overlay(); !overlayWindow(&o) {
		t.Error("a frameless always-on-top window out of the taskbar is no overlay")
	}
	for name, change := range map[string]func(*platform.WindowOptions){
		"not on top":     func(o *platform.WindowOptions) { o.AlwaysOnTop = false },
		"in the taskbar": func(o *platform.WindowOptions) { o.SkipTaskbar = false },
		"with a frame":   func(o *platform.WindowOptions) { o.Frameless = false },
		"a panel":        func(o *platform.WindowOptions) { o.Panel = true },
		"a flyout":       func(o *platform.WindowOptions) { o.Flyout = &platform.Flyout{} },
		"a child":        func(o *platform.WindowOptions) { o.Parent = &window{} },
	} {
		o := overlay()
		change(&o)
		if overlayWindow(&o) {
			t.Errorf("%s: an overlay", name)
		}
	}
}

// TestLayerMode asks for the keyboard of a layer surface alone as Show
// shows a panel, on demand for an overlay, and, as ShowInactive shows one,
// for none on KWin until the first press, which activates a surface on
// demand as it maps, but on demand elsewhere, where only a press on a
// surface already on demand gives it the keyboard.
func TestLayerMode(t *testing.T) {
	for _, c := range []struct {
		focusable, take, overlay, old, kwin bool
		mode                                int32
		waits                               bool
	}{
		{focusable: true, take: true, mode: keyboardExclusive},
		{focusable: true, take: true, kwin: true, mode: keyboardExclusive},
		{focusable: true, take: true, overlay: true, mode: keyboardOnDemand},
		{focusable: true, take: true, overlay: true, kwin: true, mode: keyboardOnDemand},
		{focusable: true, mode: keyboardOnDemand},
		{focusable: true, overlay: true, mode: keyboardOnDemand},
		{focusable: true, kwin: true, mode: keyboardNone, waits: true},
		{focusable: true, overlay: true, kwin: true, mode: keyboardNone, waits: true},
		// Before gtk-layer-shell 0.6: interactive or not.
		{focusable: true, take: true, old: true, mode: keyboardExclusive},
		{focusable: true, old: true, mode: keyboardNone, waits: true},
		{focusable: true, old: true, kwin: true, mode: keyboardNone, waits: true},
		{focusable: true, take: true, overlay: true, old: true, mode: keyboardNone},
		{focusable: true, overlay: true, old: true, mode: keyboardNone},
		// Non-focusable layer surfaces never request the keyboard.
		{focusable: false, take: true, mode: keyboardNone},
		{focusable: false, take: true, overlay: true, mode: keyboardNone},
		{focusable: false, take: true, kwin: true, mode: keyboardNone},
		{focusable: false, take: true, old: true, mode: keyboardNone},
		{focusable: false, overlay: true, kwin: true, mode: keyboardNone},
	} {
		mode, waits := layerMode(c.focusable, c.take, c.overlay, c.old, c.kwin)
		if mode != c.mode || waits != c.waits {
			t.Errorf("layerMode(focusable %v, take %v, overlay %v, old %v, kwin %v) = %d, %v, want %d, %v", c.focusable, c.take, c.overlay, c.old, c.kwin, mode, waits, c.mode, c.waits)
		}
	}
}

// TestLayerResize stops the edges of a layer surface that the pointer
// resizes at the work area's, as window managers stop a toplevel's, keeps
// the opposite edges where they were, shrinks no edge that was past the
// work area's already, and lets the window's minimum size win.
func TestLayerResize(t *testing.T) {
	area := platform.Rect{X: 0, Y: 0, Width: 1920, Height: 1036}
	free := func(width, height int32) (int32, int32) { return width, height }
	least := func(width, height int32) (int32, int32) { return max(width, 100), max(height, 100) }
	start := platform.Rect{X: 200, Y: 200, Width: 400, Height: 300}
	const (
		northWest, north, east, south, southEast = 0, 1, 4, 6, 7
	)
	for _, c := range []struct {
		name      string
		start     platform.Rect
		edge      int32
		dx, dy    int
		area      platform.Rect
		constrain func(int32, int32) (int32, int32)
		want      platform.Rect
	}{
		{"inside", start, southEast, 50, 60, area, free, platform.Rect{X: 200, Y: 200, Width: 450, Height: 360}},
		{"bottom edge past the work area", start, south, 0, 879, area, free, platform.Rect{X: 200, Y: 200, Width: 400, Height: 836}},
		{"top-left corner past the screen's", start, northWest, -205, -205, area, free, platform.Rect{X: 0, Y: 0, Width: 600, Height: 500}},
		{"right edge past the work area", start, east, 2000, 0, area, free, platform.Rect{X: 200, Y: 200, Width: 1720, Height: 300}},
		{"another output", platform.Rect{X: 2120, Y: 200, Width: 400, Height: 300}, east, 2000, 0, platform.Rect{X: 1920, Width: 1280, Height: 1024}, free, platform.Rect{X: 2120, Y: 200, Width: 1080, Height: 300}},
		{"past the edge already", platform.Rect{X: 200, Y: 900, Width: 400, Height: 300}, south, 0, 50, area, free, platform.Rect{X: 200, Y: 900, Width: 400, Height: 300}},
		{"shrinking past the edge", platform.Rect{X: 200, Y: 900, Width: 400, Height: 300}, south, 0, -50, area, free, platform.Rect{X: 200, Y: 900, Width: 400, Height: 250}},
		{"minimum size", start, north, 0, 500, area, least, platform.Rect{X: 200, Y: 400, Width: 400, Height: 100}},
		{"no work area", start, south, 0, 2000, platform.Rect{}, free, platform.Rect{X: 200, Y: 200, Width: 400, Height: 2300}},
	} {
		if got := layerResize(c.start, c.edge, c.dx, c.dy, c.area, c.constrain); got != c.want {
			t.Errorf("%s: layerResize = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestClampPointToRects(t *testing.T) {
	single := []platform.Rect{{X: 0, Y: 0, Width: 1280, Height: 720}}
	dual := []platform.Rect{
		{X: 0, Y: 0, Width: 1920, Height: 1080},
		{X: 1920, Y: 0, Width: 1280, Height: 720},
	}
	for _, tc := range []struct {
		name         string
		x, y         float64
		rects        []platform.Rect
		wantX, wantY float64
	}{
		{"inside single", 580, 166, single, 580, 166},
		{"past left edge", -350, 166, single, 0, 166},
		{"past bottom right", 1500, 900, single, 1280, 720},
		{"across dual seam", 2000, 200, dual, 2000, 200},
		{"below shorter right monitor", 2500, 900, dual, 2500, 720},
		{"empty rects", -100, -50, nil, -100, -50},
		{"zero-size rects", -100, -50, []platform.Rect{{Width: 0, Height: 0}}, -100, -50},
	} {
		gotX, gotY := clampPointToRects(tc.x, tc.y, tc.rects)
		if gotX != tc.wantX || gotY != tc.wantY {
			t.Errorf("%s: clampPointToRects(%v, %v) = (%v, %v), want (%v, %v)",
				tc.name, tc.x, tc.y, gotX, gotY, tc.wantX, tc.wantY)
		}
	}
}

// TestLayerMoveRelative verifies dragging and edge-resizing a layer surface
// with zwp_relative_pointer_v1 deltas (including Sway's initial-origin
// wl_pointer.motion coordinates, screen-edge clamping, fractional deltas, and
// the surface-local fallback without relative motion).
func TestLayerMoveRelative(t *testing.T) {
	free := func(w, h int32) (int32, int32) { return w, h }
	mon := []platform.Rect{{X: 0, Y: 0, Width: 1280, Height: 720}}
	start := platform.Rect{X: 480, Y: 140, Width: 360, Height: 260}

	t.Run("rightward drag matches cumulative relative motion", func(t *testing.T) {
		// Press at local (100, 26); threshold crossed at +4+10 = +14 -> x=494.
		m := &layerMove{
			edge:     -1,
			start:    start,
			monitors: mon,
			pressX:   float64(start.X) + 100,
			pressY:   float64(start.Y) + 26,
			cursorX:  float64(start.X) + 114,
			cursorY:  float64(start.Y) + 26,
		}
		now := m.bounds(14, 0, free)
		if now.X != 494 {
			t.Fatalf("after threshold: X = %d, want 494", now.X)
		}
		steps := []struct {
			relDX     float64
			swayLocal float64
			wantX     int
		}{
			{21, 135, 515},
			{33, 168, 548},
			{28, 196, 576},
		}
		for _, st := range steps {
			now = m.advanceRelative(st.relDX, 0, free)
			if now.X != st.wantX {
				t.Errorf("after relDX=%v: X = %d, want %d", st.relDX, now.X, st.wantX)
			}
			// Subsequent Sway wl_pointer.motion with initial-origin local coords must be ignored.
			if got, ok := m.advanceLocal(now, 100, 26, st.swayLocal, 26, free); ok || got != now {
				t.Errorf("advanceLocal after relative motion returned (%v, %v), want (%v, false)", got, ok, now)
			}
		}
	})

	t.Run("leftward drag matches cumulative relative motion", func(t *testing.T) {
		m := &layerMove{
			edge:     -1,
			start:    start,
			monitors: mon,
			pressX:   float64(start.X) + 100,
			pressY:   float64(start.Y) + 26,
			cursorX:  float64(start.X) + 86, // -14
			cursorY:  float64(start.Y) + 26,
		}
		now := m.bounds(-14, 0, free)
		if now.X != 466 {
			t.Fatalf("after threshold: X = %d, want 466", now.X)
		}
		for _, tc := range []struct {
			dx    float64
			wantX int
		}{{-21, 445}, {-33, 412}, {-28, 384}} {
			now = m.advanceRelative(tc.dx, 0, free)
			if now.X != tc.wantX {
				t.Errorf("after dx=%v: X = %d, want %d", tc.dx, now.X, tc.wantX)
			}
		}
	})

	t.Run("screen edge clamping prevents drift", func(t *testing.T) {
		m := &layerMove{
			edge:     -1,
			start:    start,
			monitors: mon,
			pressX:   float64(start.X) + 100, // 580
			pressY:   float64(start.Y) + 26,
			cursorX:  float64(start.X) + 100,
			cursorY:  float64(start.Y) + 26,
		}
		if r := m.advanceRelative(-10, 0, free); r.X != 470 {
			t.Fatalf("after -10: X = %d, want 470", r.X)
		}
		// Pushing -800 hits left monitor edge x=0 (cursor clamped from -230 to 0 -> panel at -100).
		if r := m.advanceRelative(-800, 0, free); r.X != -100 {
			t.Fatalf("at left edge: X = %d, want -100", r.X)
		}
		// Pushing further left while clamped must not drift panel further off-screen.
		if r := m.advanceRelative(-200, 0, free); r.X != -100 {
			t.Fatalf("pushing at edge: X = %d, want -100", r.X)
		}
		// Moving back right +50 immediately tracks cursor from x=0 to x=50.
		if r := m.advanceRelative(50, 0, free); r.X != -50 {
			t.Fatalf("leaving edge +50: X = %d, want -50", r.X)
		}
	})

	t.Run("fractional relative deltas accumulate without drift", func(t *testing.T) {
		m := &layerMove{
			edge:     -1,
			start:    start,
			monitors: mon,
			pressX:   float64(start.X) + 100,
			pressY:   float64(start.Y) + 26,
			cursorX:  float64(start.X) + 100,
			cursorY:  float64(start.Y) + 26,
		}
		var r platform.Rect
		for range 5 {
			r = m.advanceRelative(0.4, 0, free)
		}
		if r.X != 482 {
			t.Errorf("5 * 0.4 px: X = %d, want 482", r.X)
		}
	})

	t.Run("west edge resize does not double count", func(t *testing.T) {
		const west = 3
		m := &layerMove{
			edge:     west,
			start:    start,
			area:     mon[0],
			monitors: mon,
			pressX:   float64(start.X) + 2,
			pressY:   float64(start.Y) + 60,
			cursorX:  float64(start.X) + 2,
			cursorY:  float64(start.Y) + 60,
		}
		for _, tc := range []struct {
			dx    float64
			wantX int
			wantW int
		}{
			{-10, 470, 370},
			{-20, 450, 390},
			{-30, 420, 420},
		} {
			r := m.advanceRelative(tc.dx, 0, free)
			if r.X != tc.wantX || r.Width != tc.wantW {
				t.Errorf("after dx=%v: got X=%d W=%d, want X=%d W=%d", tc.dx, r.X, r.Width, tc.wantX, tc.wantW)
			}
		}
	})

	t.Run("fallback without relative motion for surface-rebasing compositors", func(t *testing.T) {
		m := &layerMove{
			edge:     -1,
			start:    start,
			monitors: mon,
			pressX:   float64(start.X) + 100,
			pressY:   float64(start.Y) + 26,
			cursorX:  float64(start.X) + 114,
			cursorY:  float64(start.Y) + 26,
		}
		now := m.bounds(14, 0, free) // X = 494
		// On Hyprland/KWin/labwc, after set_margin(494), moving pointer +21 (to global 615)
		// reports surface-local x = 615 - 494 = 121.
		got, ok := m.advanceLocal(now, 100, 26, 121, 26, free)
		if !ok || got.X != 515 {
			t.Errorf("fallback step 1: got (%v, %v), want X=515, true", got, ok)
		}
		now = got
		// Next +33 (global 648) -> surface-local x = 648 - 515 = 133.
		got, ok = m.advanceLocal(now, 100, 26, 133, 26, free)
		if !ok || got.X != 548 {
			t.Errorf("fallback step 2: got (%v, %v), want X=548, true", got, ok)
		}
	})
}
