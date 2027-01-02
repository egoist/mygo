//go:build linux && !android && (amd64 || arm64 || loong64)

package linux

import (
	"net"
	"path/filepath"
	"testing"
)

// Names that nothing listens on do not answer, and a socket that a Wayland
// compositor listens on does. It leaves GTK alone: once gtk_init_check
// failed, its next call in the process reports success.
func TestDisplayAnswers(t *testing.T) {
	if _, err := open("libwayland-client.so.0"); err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	t.Setenv("DISPLAY", ":64999")
	t.Setenv("WAYLAND_DISPLAY", filepath.Join(dir, "none"))
	if displayAnswers() {
		t.Error("a display that is not there answers")
	}
	l, err := net.Listen("unix", filepath.Join(dir, "wl"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	t.Setenv("WAYLAND_DISPLAY", l.Addr().String())
	if !displayAnswers() {
		t.Error("a compositor that listens does not answer")
	}
}
