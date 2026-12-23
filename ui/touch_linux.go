//go:build linux && !android

package ui

// Linux touchscreens on DRM/KMS send fingers as Touch: true pointer events
// (internal/drm/seat.go). A window follows them once the first lands, leaving
// pointer-only windows as desktop windows.
func init() { touchOnDemand = (*engine).enableTouch }
