//go:build !windows && !darwin && !(linux && !android && (amd64 || arm64 || loong64) && !mygo_drm) && !js && !android

package ui

import (
	"errors"

	"github.com/egoist/mygo/internal/platform"
)

func newGPURenderer(platform.SurfaceNative) (gpuRenderer, error) {
	return nil, errors.New("no GPU renderer for this platform yet")
}
