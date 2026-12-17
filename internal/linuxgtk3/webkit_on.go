//go:build linux && !android && (amd64 || arm64) && !mygo_nowebview

package linuxgtk3

// webViewBuilt tells that the backend has web views: apps built with the
// tag mygo_nowebview have none (webkit_off.go), and the compiler leaves
// out WebKitGTK's loading and what creates web views behind it.
const webViewBuilt = true

// errBuiltWithoutWebView is nil: web views are built.
var errBuiltWithoutWebView error
