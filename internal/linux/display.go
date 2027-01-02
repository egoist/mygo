//go:build linux && !android && (amd64 || arm64 || loong64)

package linux

// displayAnswers reports whether the display that the environment names, or
// the default one, takes a connection, asking the libraries under GDK's
// backends. After a gtk_init_check that failed it tells no display at all
// from one that only GTK did not open, as with a GDK_BACKEND of another
// kind, which is the app's doing.
func displayAnswers() bool {
	for _, d := range [...]struct{ lib, connect, disconnect string }{
		{"libwayland-client.so.0", "wl_display_connect", "wl_display_disconnect"},
		{"libX11.so.6", "XOpenDisplay", "XCloseDisplay"},
	} {
		var connect func(name ptr) ptr
		var disconnect func(display ptr)
		lib, err := open(d.lib)
		if err != nil || !bind(lib, &connect, d.connect) || !bind(lib, &disconnect, d.disconnect) {
			continue
		}
		if display := connect(0); display != 0 {
			disconnect(display)
			return true
		}
	}
	return false
}
