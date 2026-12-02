//go:build mygo_host

package ui

import (
	"errors"
	"github.com/egoist/mygo/internal/platform"
)

func newGPURenderer(platform.SurfaceNative) (gpuRenderer, error) {
	return nil, errors.New("mygo: host surface must supply a renderer factory")
}
