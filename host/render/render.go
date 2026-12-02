// Package render defines the optional GPU renderer capabilities for external hosts.
// Importing package host alone does not link UI rendering code.
package render

import (
	"github.com/egoist/mygo/internal/gpu"
	"github.com/egoist/mygo/internal/scene"
)

type (
	Renderer  = gpu.Renderer
	Renewable = gpu.RenewableRenderer
	Wide      = gpu.WideRenderer
	Capturer  = gpu.Capturer
	Factory   = gpu.RendererFactory
	Scene     = scene.Scene
)
