//go:build !windows

package render

// hasDirectNVENC reports whether direct zero-copy GPU->NVENC encoding is
// available on the current platform.
func hasDirectNVENC(ffmpegBin string) bool { return false }
