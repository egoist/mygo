//go:build mygo_host || !(linux && !android && (amd64 || arm64))

package mygo

// linkTrays is a no-op away from Linux, whose backend links its trays.
func linkTrays() {}
