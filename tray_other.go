//go:build !(linux && !android && (amd64 || arm64 || loong64) && !mygo_drm)

package mygo

// linkTrays is a no-op away from Linux, whose backend links its trays.
func linkTrays() {}
