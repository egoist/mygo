//go:build linux

package video

import (
	"github.com/egoist/mygo/internal/gpu/vulkan"
	"github.com/egoist/mygo/internal/scene"
	"github.com/egoist/mygo/ui"
)

// DMABUFNV12Modifiers returns the DRM format modifiers for which the window's
// Vulkan device can import both planes of an NV12 DMA-BUF picture. An empty
// result means no GPU import is available; a live decoder should offer only
// these modifiers or provide a CPU/readback fallback rather than show black.
// The returned slice is independent and may be modified by the caller.
func DMABUFNV12Modifiers() []uint64 { return vulkan.NV12Modifiers() }

// DMABUFPlane is one of the two planes of an NV12 DMA-BUF picture. FD stays
// open while the engine's current picture refers to it. Offset and Stride are
// in bytes, as described by the picture's DRM format modifier.
type DMABUFPlane struct {
	FD             int
	Offset, Stride uint32
}

// DMABUFHolder prevents a decoder from overwriting a DMA-BUF while the GPU is
// still reading it. Hold and Release may be called from any goroutine and must
// be safe for concurrent use. Every successful Hold is paired with Release.
type DMABUFHolder interface {
	Hold()
	Release()
}

// PictureDMABUF returns an NV12 picture whose two planes remain in DMA-BUFs.
// The window's Vulkan renderer imports them without a CPU copy and handles
// their read/write fences. modifier is the DRM format modifier shared by both
// planes. id uniquely identifies the reusable buffer allocation for the life
// of the process; use a new id when the allocation changes. holder retains the
// decoder's buffer while frames in flight may read it.
//
// The engine keeps the descriptors and buffer valid from the Frame call that
// returns the picture until Frame returns another, or the engine closes. rgba,
// unless nil, provides a premultiplied-RGBA fallback for the CPU renderer,
// captures and smaller levels. With nil those paths get no pixels.
//
// Invalid dimensions, descriptors, strides, a zero id or a nil holder return
// an empty picture rather than risking a renderer import of invalid memory.
func PictureDMABUF(modifier uint64, planes [2]DMABUFPlane, id uint64, holder DMABUFHolder, w, h int, m ui.YUVMatrix, rgba func(dst []byte) []byte) ui.VideoPicture {
	if w <= 0 || h <= 0 || id == 0 || holder == nil {
		return ui.VideoPicture{}
	}
	internal := [2]scene.DMABUFPlane{}
	for i, p := range planes {
		if p.FD < 0 || p.Stride == 0 {
			return ui.VideoPicture{}
		}
		internal[i] = scene.DMABUFPlane{FD: p.FD, Offset: p.Offset, Stride: p.Stride}
	}
	s := &scene.Surface{
		Format: scene.SurfaceNV12, Matrix: scene.YUVMatrix(m),
		DMABUF: &scene.DMABUF{Modifier: modifier, Planes: internal, ID: id, Holder: holder},
	}
	return picture(s, w, h, rgba)
}
