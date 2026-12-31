//go:build darwin || (windows && (amd64 || arm64))

package text

import (
	"fmt"
	"runtime"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/internal/wait"
	"golang.org/x/image/font/gofont/gomono"
)

// TestUnregisterFontReleasesPin verifies that registering a font pins its
// backing slice in Go's heap, and unregistering it releases the native
// font handles so buffers are unpinned and garbage-collected (via Core
// Foundation's CFData deallocator on darwin or DirectWrite's IUnknown
// Release on Windows) rather than leaking unboundedly across repeated
// document loads. It also checks that invalid font data does not leak a
// pin (#4224).
func TestUnregisterFontReleasesPin(t *testing.T) {
	s := newSystem()
	defer s.CloseEngine()

	// Invalid font data must not leave a leaked pin.
	bad := []byte("not a valid font file")
	if err := s.RegisterFont(bad, "MyGo Test Invalid Pin"); err == nil {
		t.Fatal("expected error for invalid font data")
	}
	if isFontDataPinned(bad) {
		t.Error("invalid font data remained pinned after failed RegisterFont")
	}

	// Register, lay out, rasterize, and unregister N distinct heap-allocated
	// font buffers, cycling GC + EndFrame between documents so each dead
	// *Font's native handle is released before the next document loads.
	// Core Text / Core Graphics keep a bounded ~8-entry internal font cache
	// while DirectWrite releases all of them; with N=32, at least half of
	// the buffers must be unpinned and reclaimed by Go's GC rather than
	// accumulating linearly with every registration.
	const n = 32
	beforePinned := pinnedFontCount()
	var freed atomic.Int32
	for i := range n {
		func() {
			family := fmt.Sprintf("MyGo Test Pin Release Mono %d", i)
			data := slices.Clone(gomono.TTF)
			runtime.AddCleanup(&data[0], func(c *atomic.Int32) { c.Add(1) }, &freed)
			if err := s.RegisterFont(data, family); err != nil {
				t.Fatal(err)
			}
			if !isFontDataPinned(data) {
				t.Fatalf("iteration %d: registered font data is not pinned", i)
			}
			l := s.Layout(Params{Text: "Hello", Style: Style{Size: 18, Family: family}})
			if len(l.Lines) == 0 || len(l.Lines[0].Glyphs) == 0 {
				t.Fatalf("iteration %d: expected glyphs from registered font", i)
			}
			g := l.Lines[0].Glyphs[0]
			s.Glyph(g.Font, g.ID, 1, 0, 0, true, true)
			if err := s.UnregisterFont(family); err != nil {
				t.Fatal(err)
			}
		}()
		runtime.GC()
		s.EndFrame()
	}

	var delta int
	wait.Until(t, "unregistered font buffers to be unpinned and collected", func() bool {
		runtime.GC()
		s.EndFrame()
		delta = pinnedFontCount() - beforePinned
		return delta <= 12 && freed.Load() >= n/2
	})
	t.Logf("after %d register/use/unregister cycles: pinned delta=%d (total=%d), GC-collected=%d/%d",
		n, delta, pinnedFontCount(), freed.Load(), n)
}
