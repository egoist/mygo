//go:build linux && !android && (amd64 || arm64 || loong64) && !mygo_drm

// Package gbm is the DRM backend's Presenter on the GPU: package ui draws
// with OpenGL ES 3.0, through EGL, into buffers of a GBM surface that the
// display scans out. libgbm, libEGL and libGLESv2 are loaded with purego.
package gbm

import (
	"errors"
	"fmt"
	"image"
	"log"
	"os"
	"strings"
	"unsafe"

	"github.com/egoist/mygo/internal/drm"
	"github.com/egoist/mygo/internal/platform"
)

var errSoftware = errors.New("mygo: OpenGL draws on the CPU")

// Pixel formats of drm_fourcc.h, which GBM shares.
const (
	formatXRGB8888 = 0x34325258 // XR24
	formatARGB8888 = 0x34325241 // AR24

	gbmUseScanout   = 1 << 0
	gbmUseRendering = 1 << 2
)

// EGL enumerations.
const (
	eglPlatformGBM         = 0x31D7
	eglOpenGLESAPI         = 0x30A0
	eglNone                = 0x3038
	eglSurfaceType         = 0x3033
	eglWindowBit           = 0x0004
	eglRenderableType      = 0x3040
	eglOpenGLES3Bit        = 0x0040
	eglRedSize             = 0x3024
	eglGreenSize           = 0x3023
	eglBlueSize            = 0x3022
	eglNativeVisualID      = 0x302E
	eglContextMajorVersion = 0x3098
	eglContextMinorVersion = 0x30FB
)

// ioctlAddFB2 is the one ioctl of drm_mode.h the presenter makes that
// package drm does not.
var ioctlAddFB2 = drm.IOWR(0xb8, unsafe.Sizeof(fbCmd2{}))

// fbCmd2 is drm_mode_fb_cmd2, padded as 64-bit C pads it.
type fbCmd2 struct {
	FbID, Width, Height, PixelFormat, Flags uint32
	Handles, Pitches, Offsets               [4]uint32
	_                                       uint32
	Modifier                                [4]uint64
}

type presenter struct {
	lib   *library
	ioctl func(fd int, request uintptr, arg unsafe.Pointer) error
	fd    int
	// w and h are the panel's size, logicalW and logicalH the content's.
	w, h               int
	logicalW, logicalH int
	rot                int

	device, gbmSurface            uintptr
	display, context, eglSurface  uintptr
	texture, framebufferObj, prog uint32

	// framebuffers holds that of each buffer of the surface seen. front is
	// the buffer on screen and pending the one of the last frame, both
	// locked, 0 for none.
	framebuffers   map[uintptr]uint32
	front, pending uintptr
	current        bool
	drawing        bool
	drawn          bool
}

// Open returns a Presenter drawing on the GPU of the card drmFD onto a
// panel of physW×physH pixels, the content turned rot degrees clockwise. It
// fails where OpenGL would draw on the CPU, which dumb buffers do faster;
// MYGO_GPU_SW=1 lets it, for tests.
func Open(drmFD int, physW, physH, rot int) (drm.Presenter, error) {
	lib, err := load()
	if err != nil {
		return nil, err
	}
	p, err := open(lib, drm.Ioctl, drmFD, physW, physH, rot)
	if err != nil {
		return nil, err
	}
	return p, nil
}

func open(lib *library, ioctl func(int, uintptr, unsafe.Pointer) error, fd, physW, physH, rot int) (p *presenter, err error) {
	switch rot {
	case 0, 90, 180, 270:
	default:
		return nil, fmt.Errorf("mygo: cannot turn the display %d degrees", rot)
	}
	if physW <= 0 || physH <= 0 {
		return nil, fmt.Errorf("mygo: a display of %d×%d pixels", physW, physH)
	}
	p = &presenter{lib: lib, ioctl: ioctl, fd: fd, w: physW, h: physH, rot: rot, framebuffers: map[uintptr]uint32{}}
	p.logicalW, p.logicalH = logicalSize(physW, physH, rot)
	defer func() {
		if err != nil {
			p.Close()
			p = nil
		}
	}()
	if p.device = lib.createDevice(int32(fd)); p.device == 0 {
		return p, errors.New("mygo: cannot make a GBM device of the card")
	}
	p.display = lib.getPlatformDisplay(eglPlatformGBM, p.device, nil)
	if p.display == 0 {
		return p, p.eglError("no EGL display of the card")
	}
	if lib.initialize(p.display, nil, nil) == 0 {
		err := p.eglError("cannot initialize EGL")
		p.display = 0
		return p, err
	}
	if lib.bindAPI(eglOpenGLESAPI) == 0 {
		return p, p.eglError("EGL has no OpenGL ES")
	}
	config, format, err := p.config()
	if err != nil {
		return p, err
	}
	attribs := []int32{eglContextMajorVersion, 3, eglContextMinorVersion, 0, eglNone}
	if p.context = lib.createContext(p.display, config, 0, &attribs[0]); p.context == 0 {
		return p, p.eglError("no OpenGL ES 3.0 context")
	}
	if p.gbmSurface = lib.createSurface(p.device, uint32(physW), uint32(physH), format, gbmUseScanout|gbmUseRendering); p.gbmSurface == 0 {
		return p, errors.New("mygo: cannot make a GBM surface the display can scan out")
	}
	if p.eglSurface = lib.createWindowSurface(p.display, config, p.gbmSurface, nil); p.eglSurface == 0 {
		return p, p.eglError("cannot draw into the GBM surface")
	}
	if err := p.makeCurrent(); err != nil {
		return p, err
	}
	name := goString(lib.getString(glRenderer))
	if softwareRenderer(name) && os.Getenv("MYGO_GPU_SW") != "1" {
		return p, fmt.Errorf("%w (%s)", errSoftware, name)
	}
	if rot != 0 {
		if err := p.makeRotation(); err != nil {
			return p, err
		}
	}
	return p, nil
}

func softwareRenderer(name string) bool {
	name = strings.ToLower(name)
	for _, s := range []string{"llvmpipe", "softpipe", "swrast", "software rasterizer"} {
		if strings.Contains(name, s) {
			return true
		}
	}
	return false
}

func (p *presenter) eglError(what string) error {
	return fmt.Errorf("mygo: %s (EGL error %#x)", what, p.lib.eglGetError())
}

// config returns the configuration whose buffers the display can scan out,
// and their format: eglChooseConfig does not match it.
func (p *presenter) config() (uintptr, uint32, error) {
	attribs := []int32{
		eglSurfaceType, eglWindowBit, eglRenderableType, eglOpenGLES3Bit,
		eglRedSize, 8, eglGreenSize, 8, eglBlueSize, 8, eglNone,
	}
	var n int32
	if p.lib.chooseConfig(p.display, &attribs[0], nil, 0, &n) == 0 || n <= 0 {
		return 0, 0, p.eglError("no EGL configuration for OpenGL ES 3.0")
	}
	configs := make([]uintptr, n)
	if p.lib.chooseConfig(p.display, &attribs[0], &configs[0], n, &n) == 0 {
		return 0, 0, p.eglError("cannot list the EGL configurations")
	}
	config, format, ok := pickConfig(configs[:n], func(c uintptr) (uint32, bool) {
		var v int32
		ok := p.lib.getConfigAttrib(p.display, c, eglNativeVisualID, &v) != 0
		return uint32(v), ok
	})
	if !ok {
		return 0, 0, errors.New("mygo: no EGL configuration with the display's pixel format")
	}
	return config, format, nil
}

// pickConfig returns the first configuration of XRGB8888 buffers, or else
// of ARGB8888 ones, whose memory is laid out alike.
func pickConfig(configs []uintptr, visual func(config uintptr) (uint32, bool)) (uintptr, uint32, bool) {
	for _, format := range []uint32{formatXRGB8888, formatARGB8888} {
		for _, c := range configs {
			if v, ok := visual(c); ok && v == format {
				return c, format, true
			}
		}
	}
	return 0, 0, false
}

func goString(p *byte) string {
	if p == nil {
		return ""
	}
	n := 0
	for *(*byte)(unsafe.Add(unsafe.Pointer(p), n)) != 0 {
		n++
	}
	return unsafe.String(p, n)
}

func (p *presenter) makeCurrent() error {
	if p.lib.makeCurrent(p.display, p.eglSurface, p.eglSurface, p.context) == 0 {
		return p.eglError("cannot make the context current")
	}
	p.current = true
	return nil
}

// Native tells package ui to draw with OpenGL between Begin and Finish.
func (p *presenter) Native() platform.SurfaceNative {
	if !p.drawing {
		return platform.SurfaceNative{}
	}
	return platform.SurfaceNative{GL: p}
}

// Drawn records that the GL renderer rendered into the current frame's target.
func (p *presenter) Drawn() { p.drawn = true }

// Begin makes the context current, with the framebuffer of the content
// bound.
func (p *presenter) Begin() error {
	// The last frame never reached the screen, so its buffer is free.
	if p.pending != 0 {
		p.lib.releaseBuffer(p.gbmSurface, p.pending)
		p.pending = 0
	}
	if !p.current {
		if err := p.makeCurrent(); err != nil {
			return err
		}
	}
	p.lib.bindFramebuffer(glFramebuffer, p.framebufferObj) // 0 unrotated
	if p.framebufferObj != 0 && p.lib.invalidateFramebuffer != nil {
		// ui clears the whole target every frame; discarding the previous
		// offscreen contents avoids a DRAM tile load on embedded GPUs.
		att := uint32(glColorAttachment0)
		p.lib.invalidateFramebuffer(glFramebuffer, 1, &att)
	}
	p.drawing, p.drawn = true, false
	return nil
}

// Damage does nothing: the surface takes dumb buffers before it is given
// frames drawn in memory.
func (p *presenter) Damage([]byte, int, int, int, []image.Rectangle) {}

// Finish returns the framebuffer of what was drawn since Begin, or dirty false
// if the content had nothing to render.
func (p *presenter) Finish() (uint32, bool, error) {
	if !p.drawing {
		return 0, false, nil
	}
	p.drawing = false
	if !p.drawn {
		return 0, false, nil
	}
	p.drawn = false
	if p.rot != 0 {
		p.blit()
	}
	return p.swap()
}

// Blank clears the scanout framebuffer to opaque black without tearing down
// the GPU presenter.
func (p *presenter) Blank() (uint32, bool, error) {
	if p.pending != 0 {
		p.lib.releaseBuffer(p.gbmSurface, p.pending)
		p.pending = 0
	}
	if !p.current {
		if err := p.makeCurrent(); err != nil {
			return 0, false, err
		}
	}
	p.lib.bindFramebuffer(glFramebuffer, 0)
	p.lib.disable(glScissorTest)
	p.lib.clearColor(0, 0, 0, 1)
	p.lib.clear(glColorBufferBit)
	return p.swap()
}

func (p *presenter) swap() (uint32, bool, error) {
	if p.lib.swapBuffers(p.display, p.eglSurface) == 0 {
		return 0, false, p.eglError("cannot swap the buffers")
	}
	bo := p.lib.lockFront(p.gbmSurface)
	if bo == 0 {
		return 0, false, errors.New("mygo: the GBM surface has no buffer to show")
	}
	fb, err := p.addFramebuffer(bo)
	if err != nil {
		p.lib.releaseBuffer(p.gbmSurface, bo)
		return 0, false, err
	}
	p.pending = bo
	return fb, true, nil
}

// addFramebuffer returns the framebuffer of the buffer bo, made the first
// time it comes. The surface keeps its buffers for as long as it lives.
func (p *presenter) addFramebuffer(bo uintptr) (uint32, error) {
	if fb, ok := p.framebuffers[bo]; ok {
		return fb, nil
	}
	handle, pitch := uint32(p.lib.boHandle(bo)), p.lib.boStride(bo)
	f := fbCmd2{Width: uint32(p.w), Height: uint32(p.h), PixelFormat: formatXRGB8888, Handles: [4]uint32{handle}, Pitches: [4]uint32{pitch}}
	err := p.ioctl(p.fd, ioctlAddFB2, unsafe.Pointer(&f))
	fb := f.FbID
	if err != nil {
		old := drm.FBCmd{Width: uint32(p.w), Height: uint32(p.h), Pitch: pitch, Bpp: 32, Depth: 24, Handle: handle}
		if p.ioctl(p.fd, drm.IoctlAddFB, unsafe.Pointer(&old)) != nil {
			return 0, fmt.Errorf("mygo: cannot make a framebuffer of the GPU's buffer: %w", err)
		}
		fb = old.FbID
	}
	p.framebuffers[bo] = fb
	return fb, nil
}

// Shown releases the buffer the screen showed before.
func (p *presenter) Shown() {
	if p.pending == 0 {
		return
	}
	if p.front != 0 {
		p.lib.releaseBuffer(p.gbmSurface, p.front)
	}
	p.front, p.pending = p.pending, 0
}

// MarkAllStale does nothing: every frame is drawn whole.
func (p *presenter) MarkAllStale() {}

// Close frees the framebuffers, the context and the buffers. It may be
// called again.
func (p *presenter) Close() {
	for _, fb := range p.framebuffers {
		if err := p.ioctl(p.fd, drm.IoctlRmFB, unsafe.Pointer(&fb)); err != nil {
			log.Printf("mygo: cannot remove a framebuffer: %v", err)
		}
	}
	clear(p.framebuffers)
	for _, bo := range []*uintptr{&p.pending, &p.front} {
		if *bo != 0 {
			p.lib.releaseBuffer(p.gbmSurface, *bo)
			*bo = 0
		}
	}
	p.drawing = false
	if p.display != 0 {
		if p.eglSurface != 0 && (p.current || p.makeCurrent() == nil) {
			p.freeRotation()
		}
		p.lib.makeCurrent(p.display, 0, 0, 0)
		p.current = false
		if p.eglSurface != 0 {
			p.lib.destroyEGLSurface(p.display, p.eglSurface)
		}
		if p.context != 0 {
			p.lib.destroyContext(p.display, p.context)
		}
		p.lib.terminate(p.display)
		p.display, p.context, p.eglSurface = 0, 0, 0
	}
	if p.gbmSurface != 0 {
		p.lib.destroySurface(p.gbmSurface)
		p.gbmSurface = 0
	}
	if p.device != 0 {
		p.lib.destroyDevice(p.device)
		p.device = 0
	}
}
