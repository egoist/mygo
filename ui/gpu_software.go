package ui

import (
	"errors"
	"os"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/raster"
	"github.com/egoist/mygo/internal/scene"
)

// glWindow is the EGL window lifecycle softwareWindow drives (satisfied
// by *gl.Window on Android and fakes in tests).
type glWindow interface {
	MakeCurrent() bool
	Swap() error
	Detach()
	Attach(native uintptr) error
	Release()
}

// pixelPresenter uploads and blits a CPU framebuffer into the current GL
// framebuffer (satisfied by *gl.Presenter on Android and fakes in tests).
type pixelPresenter interface {
	Present(pix []byte, stride, width, height int) error
	Release()
}

// useSoftwareGL reports whether a software GL driver should fall back to
// CPU rasterization presented through gl.Presenter rather than running
// the full GLSL shader pipeline over software GL (#5009). Setting
// MYGO_GPU=1 opts into the GL shader pipeline on software drivers,
// matching Linux's Vulkan override.
func useSoftwareGL(soft bool) bool {
	return soft && os.Getenv("MYGO_GPU") != "1"
}

// softwareWindow draws scenes on the CPU with raster.Renderer and blits
// the pixels into an EGL window surface with gl.Presenter when the GL
// driver is software (such as SwiftShader or llvmpipe on Android),
// avoiding running the full GLSL pipeline in software while keeping the
// SurfaceView's EGL lifecycle (#5009).
type softwareWindow struct {
	w         glWindow
	presenter pixelPresenter
	raster    raster.Renderer
}

var (
	_ renewableRenderer            = (*softwareWindow)(nil)
	_ invalidator                  = (*softwareWindow)(nil)
	_ idleTrimmer                  = (*softwareWindow)(nil)
	_ interface{ Software() bool } = (*softwareWindow)(nil)
)

func (r *softwareWindow) Software() bool { return true }

func (r *softwareWindow) FrameInfo() string { return "software raster" }

func (r *softwareWindow) Render(s *scene.Scene) error {
	if s.Width <= 0 || s.Height <= 0 {
		return nil
	}
	r.raster.Snap = true
	if len(r.raster.Render(s)) == 0 {
		return nil
	}
	if !r.w.MakeCurrent() {
		r.Invalidate()
		return errors.New("ui: EGL context is not current")
	}
	m := &r.raster.Image
	if err := r.presenter.Present(m.Pix, m.Stride, m.W, m.H); err != nil {
		r.Invalidate()
		return err
	}
	if err := r.w.Swap(); err != nil {
		r.Invalidate()
		return err
	}
	return nil
}

func (r *softwareWindow) Invalidate() { r.raster.Invalidate() }

func (r *softwareWindow) TrimIdle() {
	r.raster.Release()
	if r.w.MakeCurrent() {
		r.presenter.Release()
	}
}

func (r *softwareWindow) Detach() { r.w.Detach() }

func (r *softwareWindow) Attach(n platform.SurfaceNative) error {
	if n.Window == 0 {
		return errors.New("ui: no window to draw into")
	}
	r.Invalidate()
	return r.w.Attach(n.Window)
}

func (r *softwareWindow) Release() {
	r.raster.Release()
	r.w.MakeCurrent()
	r.presenter.Release()
	r.w.Release()
}
