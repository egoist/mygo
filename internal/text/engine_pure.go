//go:build linux && !android && (!(amd64 || arm64 || loong64) || mygo_drm)

package text

func newEngine() engine { return newGoText() }
