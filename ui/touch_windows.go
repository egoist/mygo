//go:build windows

package ui

// Windows forwards WM_POINTER finger events with Touch: true; enable the
// shared touch gesture engine while keeping macOS and Linux desktop builds
// from linking touch.go until those backends opt in too.
func init() { newTouch = newFingers }
