package ui

import (
	"bytes"
	"errors"
	"testing"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/raster"
	"github.com/egoist/mygo/internal/scene"
	"github.com/egoist/mygo/style"
)

type fakeGLWindow struct {
	current     bool
	makeCurrent int
	swaps       int
	detaches    int
	attaches    []uintptr
	released    int
	swapErr     error
	attachErr   error
}

func (w *fakeGLWindow) MakeCurrent() bool {
	w.makeCurrent++
	return w.current
}

func (w *fakeGLWindow) Swap() error {
	w.swaps++
	return w.swapErr
}

func (w *fakeGLWindow) Detach() {
	w.detaches++
	w.current = false
}

func (w *fakeGLWindow) Attach(native uintptr) error {
	w.attaches = append(w.attaches, native)
	if w.attachErr != nil {
		return w.attachErr
	}
	w.current = true
	return nil
}

func (w *fakeGLWindow) Release() {
	w.released++
	w.current = false
}

type fakePixelPresenter struct {
	presents   int
	releases   int
	lastPix    []byte
	lastStride int
	lastW      int
	lastH      int
	presentErr error
}

func (p *fakePixelPresenter) Present(pix []byte, stride, width, height int) error {
	p.presents++
	if p.presentErr != nil {
		return p.presentErr
	}
	p.lastPix = append(p.lastPix[:0], pix...)
	p.lastStride, p.lastW, p.lastH = stride, width, height
	return nil
}

func (p *fakePixelPresenter) Release() {
	p.releases++
	p.lastPix = nil
}

func TestUseSoftwareGL(t *testing.T) {
	t.Setenv("MYGO_GPU", "")
	if useSoftwareGL(false) {
		t.Fatal("useSoftwareGL(false) = true, want false")
	}
	if !useSoftwareGL(true) {
		t.Fatal("useSoftwareGL(true) = false, want true")
	}
	t.Setenv("MYGO_GPU", "1")
	if useSoftwareGL(true) {
		t.Fatal("useSoftwareGL(true) = true with MYGO_GPU=1, want false")
	}
}

func TestSoftwareWindowLifecycle(t *testing.T) {
	w := &fakeGLWindow{current: true}
	p := &fakePixelPresenter{}
	r := &softwareWindow{w: w, presenter: p}

	if !r.Software() {
		t.Fatal("Software() = false, want true")
	}

	// Zero-size scene is a no-op.
	if err := r.Render(&scene.Scene{}); err != nil {
		t.Fatalf("empty Render: %v", err)
	}
	if p.presents != 0 || w.swaps != 0 {
		t.Fatalf("empty Render presented=%d swapped=%d, want 0", p.presents, w.swaps)
	}

	s := &scene.Scene{}
	bg := scene.Color{R: 240, G: 245, B: 250, A: 255}
	s.Reset(32, 24, bg)
	s.Ops = append(s.Ops, scene.Op{
		Kind:  scene.OpFill,
		Rect:  scene.Rect{X: 4, Y: 4, W: 12, H: 10},
		Color: scene.Color{R: 30, G: 110, B: 220, A: 255},
	})

	if err := r.Render(s); err != nil {
		t.Fatalf("first Render: %v", err)
	}
	if p.presents != 1 || w.swaps != 1 || p.lastW != 32 || p.lastH != 24 {
		t.Fatalf("first Render: presents=%d swaps=%d size=%dx%d", p.presents, w.swaps, p.lastW, p.lastH)
	}
	want := raster.NewImage(32, 24)
	raster.Render(want, s)
	if !bytes.Equal(p.lastPix, want.Pix) {
		t.Fatal("presented pixels differ from raster.Render")
	}

	// Unchanged scene skips Present and Swap.
	if err := r.Render(s); err != nil {
		t.Fatalf("unchanged Render: %v", err)
	}
	if p.presents != 1 || w.swaps != 1 {
		t.Fatalf("unchanged Render presented=%d swapped=%d, want 1", p.presents, w.swaps)
	}

	// Invalidate forces the unchanged scene to draw and present again.
	r.Invalidate()
	if err := r.Render(s); err != nil {
		t.Fatalf("invalidated Render: %v", err)
	}
	if p.presents != 2 || w.swaps != 2 {
		t.Fatalf("invalidated Render presented=%d swapped=%d, want 2", p.presents, w.swaps)
	}

	// Detach + TrimIdle without a current context frees raster only;
	// Attach(0) rejects missing window; Attach(42) invalidates and restores.
	r.Detach()
	if w.detaches != 1 {
		t.Fatalf("detaches = %d, want 1", w.detaches)
	}
	r.TrimIdle()
	if r.raster.Image.Pix != nil || p.releases != 0 {
		t.Fatalf("detached TrimIdle: pix=%v presenterReleases=%d, want nil and 0", r.raster.Image.Pix != nil, p.releases)
	}
	if err := r.Attach(platform.SurfaceNative{}); err == nil {
		t.Fatal("Attach(0) succeeded, want error")
	}
	if err := r.Attach(platform.SurfaceNative{Window: 42}); err != nil {
		t.Fatalf("Attach(42): %v", err)
	}
	if len(w.attaches) != 1 || w.attaches[0] != 42 {
		t.Fatalf("attaches = %v, want [42]", w.attaches)
	}
	if err := r.Render(s); err != nil {
		t.Fatalf("post-Attach Render: %v", err)
	}
	if p.presents != 3 || w.swaps != 3 {
		t.Fatalf("post-Attach Render presented=%d swapped=%d, want 3", p.presents, w.swaps)
	}

	// TrimIdle with a current context frees both raster and presenter.
	r.TrimIdle()
	if r.raster.Image.Pix != nil || p.releases != 1 {
		t.Fatalf("attached TrimIdle: pix=%v presenterReleases=%d, want nil and 1", r.raster.Image.Pix != nil, p.releases)
	}

	// Error paths invalidate so a subsequent retry draws the same scene.
	w.current = false
	if err := r.Render(s); err == nil {
		t.Fatal("Render without current context succeeded, want error")
	}
	w.current = true
	p.presentErr = errors.New("gl error")
	if err := r.Render(s); err == nil {
		t.Fatal("Render with Present error succeeded, want error")
	}
	p.presentErr = nil
	w.swapErr = errors.New("swap error")
	if err := r.Render(s); err == nil {
		t.Fatal("Render with Swap error succeeded, want error")
	}
	w.swapErr = nil
	if err := r.Render(s); err != nil {
		t.Fatalf("recovery Render: %v", err)
	}
	if p.presents != 6 || w.swaps != 5 {
		t.Fatalf("recovery Render: presents=%d swaps=%d, want 6 and 5", p.presents, w.swaps)
	}

	r.Release()
	if r.raster.Image.Pix != nil || p.releases != 2 || w.released != 1 {
		t.Fatalf("Release: pix=%v presenterReleases=%d windowReleases=%d", r.raster.Image.Pix != nil, p.releases, w.released)
	}
}

func TestSoftwareWindowHostIntegration(t *testing.T) {
	w := &fakeGLWindow{current: true}
	p := &fakePixelPresenter{}
	r := &softwareWindow{w: w, presenter: p}
	var accel bool
	var asked bool
	var made int

	h, _, frame := windowGPUHost(t, func() {
		Box().Style(style.Width(20), style.Height(20)).Draw(func(pt *Painter, rc Rect) {
			accel = pt.Accelerated()
			asked = true
			pt.Fill(rc, style.RGB(255, 0, 0), 0)
		})
	}, func() (gpuRenderer, error) {
		made++
		return r, nil
	})
	s := &renewSurface{native: platform.SurfaceNative{Window: 1}}
	h.conn.Surface = s
	defer h.detach()

	frame()
	if !asked || accel {
		t.Fatalf("Painter.Accelerated() = %v (asked=%v), want false", accel, asked)
	}
	if h.onGPU || h.degraded {
		t.Fatalf("host flags: onGPU=%v degraded=%v, want false/false", h.onGPU, h.degraded)
	}
	if p.presents != 1 || w.swaps != 1 {
		t.Fatalf("frame 1: presents=%d swaps=%d, want 1/1", p.presents, w.swaps)
	}

	// SurfaceRenew detaches and re-attaches the same softwareWindow.
	s.native = platform.SurfaceNative{}
	h.event(platform.SurfaceEvent{Kind: platform.SurfaceRenew})
	if w.detaches != 1 || h.parked != r {
		t.Fatalf("after SurfaceRenew: detaches=%d parked=%v", w.detaches, h.parked == r)
	}
	s.native = platform.SurfaceNative{Window: 2}
	frame()
	if made != 1 || len(w.attaches) != 1 || w.attaches[0] != 2 || p.presents != 2 || w.swaps != 2 {
		t.Fatalf("after reattach: made=%d attaches=%v presents=%d swaps=%d, want 1/[2]/2/2", made, w.attaches, p.presents, w.swaps)
	}
}
