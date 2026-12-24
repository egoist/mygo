//go:build linux && !android && (amd64 || arm64 || loong64) && !mygo_drm

package ui

import (
	"errors"

	"github.com/egoist/mygo/internal/gpu/vulkan"
	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/surface"
)

// Making the device takes tens of milliseconds, which the first frame
// of a window then does not wait out.
func init() {
	prepareGPU = func(s platform.Surface, ready func()) bool {
		var p platform.DMABUFPresenter
		if s != nil {
			n := s.Native()
			if n.GL != nil {
				return true
			}
			p = n.DMABUF
		}
		return vulkan.Prepare(p, ready)
	}
}

// newGPURenderer returns a Vulkan renderer for a surface showing frames
// as DMA-BUFs (GTK 4's), which draws them into memory the surface shows
// where GTK takes none of the device's, or an OpenGL ES renderer where
// a surface binds a current context directly (Linux DRM/KMS with GBM).
// Surfaces draw on the CPU where they show neither, or no GPU is usable.
func newGPURenderer(n platform.SurfaceNative) (gpuRenderer, error) {
	if n.GL != nil {
		if surface.NewLinuxGL == nil {
			return nil, nil
		}
		r, err := surface.NewLinuxGL(n.GL)
		if err != nil || r == nil {
			return nil, err
		}
		return r.(gpuRenderer), nil
	}
	if n.DMABUF == nil {
		return nil, nil
	}
	r, err := vulkan.New(n.DMABUF)
	if errors.Is(err, vulkan.ErrNoGPU) {
		return nil, nil
	}
	return r, err
}
