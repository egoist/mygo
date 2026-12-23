//go:build linux && !android && (amd64 || arm64 || loong64) && !mygo_drm

package mygo

import (
	"github.com/egoist/mygo/internal/drm"
	"github.com/egoist/mygo/internal/drm/gbm"
	"github.com/egoist/mygo/internal/drm/libinput"
	"github.com/egoist/mygo/internal/gpu/gl"
	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/scene"
	"github.com/egoist/mygo/internal/surface"
)

type drmGLRenderer struct {
	r *gl.Renderer
	p platform.GLPresenter
}

func (g *drmGLRenderer) Render(s *scene.Scene) error {
	if err := g.r.Render(s); err != nil {
		return err
	}
	g.p.Drawn()
	return nil
}

func (g *drmGLRenderer) Release() { g.r.Release() }

// linkLinuxDRM links the DRM/KMS backend and its optional GBM/libinput/GL
// drivers when the app opts in via App.SetLinuxDisplay. Desktop apps that
// never call SetLinuxDisplay pay none of their binary size.
func linkLinuxDRM() {
	newDRMBackend = func() platform.Backend {
		return drm.New(drm.Drivers{
			Libinput: libinput.Open,
			GPU:      gbm.Open,
		})
	}
	surface.NewLinuxGL = func(p platform.GLPresenter) (any, error) {
		r, err := gl.New()
		if err != nil {
			return nil, err
		}
		return &drmGLRenderer{r: r, p: p}, nil
	}
}
