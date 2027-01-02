//go:build linux && !android && (amd64 || arm64 || loong64)

package ui

import (
	"image"
	"strings"
	"testing"

	"github.com/egoist/mygo/internal/gpu/gputest"
	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/scene"
	"github.com/egoist/mygo/internal/surface"
	"github.com/egoist/mygo/internal/wait"
	"github.com/egoist/mygo/style"
)

// dmabufSurface is GTK 4's surface for tests: it shows DMA-BUFs of the
// formats it takes, and frames in memory, of which it keeps the pixels.
type dmabufSurface struct {
	platform.Surface
	formats   []platform.DMABUFFormat
	presented int
	pix       []byte
	w, h      int
}

func (s *dmabufSurface) RequestFrame()                          {}
func (s *dmabufSurface) Native() platform.SurfaceNative         { return platform.SurfaceNative{DMABUF: s} }
func (s *dmabufSurface) DMABUFFormats() []platform.DMABUFFormat { return s.formats }
func (s *dmabufSurface) PresentDMABUF(platform.DMABUF, []image.Rectangle, func()) bool {
	s.presented++
	return true
}

func (s *dmabufSurface) PresentDamage(pix []byte, stride, w, h int, damage []image.Rectangle) {
	if s.w != w || s.h != h {
		s.pix, s.w, s.h = make([]byte, w*h*4), w, h
	}
	for _, r := range damage {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			copy(s.pix[(y*w+r.Min.X)*4:(y*w+r.Max.X)*4], pix[y*stride+r.Min.X*4:])
		}
	}
}

// gpuHost returns a window's host on s with its GPU renderer, or skips t
// where Vulkan has no device on a GPU.
func gpuHost(t *testing.T, s platform.Surface) *windowHost {
	t.Helper()
	t.Setenv("MYGO_GPU", "")
	h := &windowHost{conn: &surface.Conn{Surface: s}, shown: true, last: &scene.Scene{}}
	h.e = newEngine(h)
	h.makeGPU()
	if h.gpu == nil {
		t.Skip("no Vulkan device on a GPU")
	}
	t.Cleanup(func() { h.gpu.Release() })
	return h
}

// TestVulkanFramesInMemory draws frames with Vulkan for a surface that
// takes none of the DMA-BUFs the device draws, which then get the pixels
// in memory, as the CPU renderer draws them.
func TestVulkanFramesInMemory(t *testing.T) {
	s := &dmabufSurface{}
	h := gpuHost(t, s)
	sc := gputest.CardsScene(320, 240)
	for frame := range 2 {
		if frame == 1 {
			sc.Ops[len(sc.Ops)-1].Color.R += 40
		}
		if !h.render(sc) {
			t.Fatal("the frame was not drawn on the GPU")
		}
		gputest.Compare(t, "ui-vulkan-memory", s.pix, sc.Width*4, sc)
	}
	if s.presented != 0 {
		t.Errorf("%d DMA-BUFs presented", s.presented)
	}
	if path := h.framePath(); !strings.Contains(path, "memory") {
		t.Errorf("frame path %q", path)
	}
}

// TestVulkanFramesInDMABUFs draws frames with Vulkan for a surface that
// takes DMA-BUFs of linear BGRA, as every driver draws.
func TestVulkanFramesInDMABUFs(t *testing.T) {
	s := &dmabufSurface{formats: []platform.DMABUFFormat{{Fourcc: 0x34325241, Modifier: 0}}}
	h := gpuHost(t, s)
	if !h.render(gputest.CardsScene(320, 240)) {
		t.Fatal("the frame was not drawn on the GPU")
	}
	if s.presented == 0 {
		t.Skipf("the device draws no linear DMA-BUF: %s", h.framePath())
	}
	if path := h.framePath(); !strings.Contains(path, "DMA-BUFs AR24") {
		t.Errorf("frame path %q", path)
	}
}

type vulkanWindowSurface struct {
	dmabufSurface
	occluded bool
}

func (s *vulkanWindowSurface) Occluded() bool                             { return s.occluded }
func (s *vulkanWindowSurface) Size() (float64, float64, float64)          { return 320, 240, 1 }
func (s *vulkanWindowSurface) RefreshRate() float64                       { return 60 }
func (s *vulkanWindowSurface) SetCursor(platform.Cursor)                  {}
func (s *vulkanWindowSurface) SetTextInput(platform.TextInputState)       {}
func (s *vulkanWindowSurface) UpdateAccessibility(*platform.AccessTree)   {}
func (s *vulkanWindowSurface) PresentPixels(pix []byte, stride, w, h int) {}

// TestVulkanHiddenRestoreKeepsCanvasOffCPU exercises the real Vulkan
// Prepare / DropKept / New lifecycle across releaseHiddenGPU and restore,
// verifying a GPU-recorded canvas is never replayed on the CPU (#5155).
func TestVulkanHiddenRestoreKeepsCanvasOffCPU(t *testing.T) {
	t.Setenv("MYGO_GPU", "")
	s := &vulkanWindowSurface{}
	s.formats = []platform.DMABUFFormat{{Fourcc: 0x34325241, Modifier: 0}}
	posted := make(chan func(), 16)
	var canvas *Canvas
	var box Element
	h := &windowHost{conn: &surface.Conn{
		Surface: s,
		Post:    func(fn func()) { posted <- fn },
	}}
	h.e = newEngine(h)
	h.view = func() {
		box = Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Draw(func(p *Painter, r Rect) {
			if canvas == nil {
				if !p.Accelerated() {
					return
				}
				canvas = NewCanvas(320, 240)
				canvas.Draw(p, func(cp *Painter) {
					cp.Fill(Rect{W: 320, H: 240}, style.RGB(40, 120, 220), 0)
				})
			}
			p.ImageRegion(canvas.Bitmap(), Rect{}, r)
		})
	}
	windowOpened(h)
	t.Cleanup(func() {
		h.detach()
		windowClosed(h)
	})
	drain := func() {
		for {
			select {
			case fn := <-posted:
				fn()
			default:
				return
			}
		}
	}
	frame := func() { h.event(platform.SurfaceEvent{Kind: platform.SurfaceFrame}) }

	// Reach the initial Vulkan GPU frame.
	frame()
	if h.gpuWaiting {
		wait.For(t, "initial vulkan.Prepare", posted)()
		drain()
		frame()
	}
	if h.gpu == nil || !h.onGPU {
		t.Skip("no Vulkan device on a GPU")
	}
	if canvas == nil || canvas.img.Pix != nil {
		t.Fatalf("after initial GPU frame: canvas=%v pix=%d", canvas != nil, len(canvas.img.Pix))
	}

	// Hide past hiddenIdle and drop the renderer and shared Vulkan device.
	s.occluded = true
	h.event(platform.SurfaceEvent{Kind: platform.SurfaceHidden})
	h.releaseHiddenGPU()
	drain()
	if h.gpu != nil {
		t.Fatal("releaseHiddenGPU did not release the Vulkan renderer")
	}

	// Restore and repaint before Vulkan preparation finishes: must never
	// rasterize the retained canvas on the CPU.
	s.occluded = false
	h.event(platform.SurfaceEvent{Kind: platform.SurfaceShown})
	box.Repaint()
	frame()
	if canvas.img.Pix != nil || h.soft.Image.Pix != nil {
		t.Fatalf("restored frame fell back to CPU: canvasPix=%d softPix=%d path=%q",
			len(canvas.img.Pix), len(h.soft.Image.Pix), h.framePath())
	}
	if h.gpuWaiting {
		wait.For(t, "restore vulkan.Prepare", posted)()
		drain()
		frame()
	}
	if h.gpu == nil || h.deferred || canvas.img.Pix != nil || h.soft.Image.Pix != nil {
		t.Fatalf("after restore GPU frame: gpu=%v deferred=%v canvasPix=%d softPix=%d path=%q",
			h.gpu != nil, h.deferred, len(canvas.img.Pix), len(h.soft.Image.Pix), h.framePath())
	}
}

// TestPrepareGPUSkipsNilDMABUF verifies that prepareGPU returns true
// synchronously without invoking ready or starting Vulkan when a Linux
// surface has no DMABUF presenter (matching newGPURenderer's nil DMABUF check).
func TestPrepareGPUSkipsNilDMABUF(t *testing.T) {
	if prepareGPU == nil {
		t.Fatal("prepareGPU is nil on Linux")
	}
	t.Setenv("MYGO_GPU", "1")
	for _, tc := range []struct {
		name string
		s    platform.Surface
	}{
		{"nil surface", nil},
		{"memory-only surface without DMABUF", &testSurface{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			if !prepareGPU(tc.s, func() { called = true }) {
				t.Fatalf("prepareGPU(%s) = false, want true", tc.name)
			}
			if called {
				t.Fatalf("prepareGPU(%s) invoked ready callback", tc.name)
			}
		})
	}
}
