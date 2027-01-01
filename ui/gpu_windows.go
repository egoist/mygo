package ui

import (
	"errors"

	"github.com/egoist/mygo/internal/gpu/d3d11"
	"github.com/egoist/mygo/internal/pacing"
	"github.com/egoist/mygo/internal/platform"
)

func init() {
	prepareGPU = func(_ platform.Surface, ready func()) bool { return d3d11.Prepare(ready) }
	dropPreparedGPU = d3d11.DropPrepared
}

func newGPURenderer(n platform.SurfaceNative) (gpuRenderer, error) {
	if n.HWND == 0 {
		return nil, errors.New("the surface has no window")
	}
	if n.Composed {
		// The window shows its material or embedded web views where the frames are transparent.
		return d3d11.NewComposed(n.HWND)
	}
	if !pacing.Uncapped {
		// Present opaque windows through DirectComposition with premultiplied
		// alpha so DWM composes them rather than promoting them to independent
		// flip, which causes game overlays such as the NVIDIA App overlay to
		// hook non-Vibrancy windows as games (#5131). Falls back to an HWND
		// swap chain when DirectComposition is unavailable.
		return d3d11.NewOpaqueComposed(n.HWND)
	}
	return d3d11.New(n.HWND)
}
