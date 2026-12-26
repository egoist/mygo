//go:build !windows || !amd64

// NVENC is nvEncodeAPI64.dll, which NVIDIA ships for 64-bit x86 Windows
// alone (nvenc_windows_amd64.go): elsewhere the FFmpeg encoder pipes.

package render

// hasDirectNVENC reports whether direct zero-copy GPU->NVENC encoding is
// available on the current platform.
func hasDirectNVENC(ffmpegBin string) bool { return false }
