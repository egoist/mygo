package mygo

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLinuxDisplayOptionsAndAutoDetect(t *testing.T) {
	app := &Application{}
	app.SetLinuxDisplay(LinuxDisplay{
		Backend:          LinuxDRM,
		Device:           "/dev/dri/card1",
		Connector:        "DSI-1",
		ScaleFactor:      2.5,
		Rotation:         90,
		GPU:              true,
		Input:            LinuxInputEvdev,
		TouchCalibration: [6]float64{1, 0, 0, 0, 1, 0},
	})
	got := app.linuxDisplayOptions()
	if got.Backend != LinuxDRM || got.ScaleFactor != 2.5 || got.Rotation != 90 || !got.GPU || got.Input != LinuxInputEvdev {
		t.Fatalf("linuxDisplayOptions = %+v", got)
	}

	// Calling SetLinuxDisplay after Run starts must panic.
	app.running = true
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("SetLinuxDisplay after Run did not panic")
			}
		}()
		app.SetLinuxDisplay(LinuxDisplay{})
	}()

	// Display-server auto-detection checks DISPLAY, WAYLAND_DISPLAY,
	// WAYLAND_SOCKET, GDK_BACKEND, and $XDG_RUNTIME_DIR/wayland-0.
	noFile := func(string) (os.FileInfo, error) { return nil, os.ErrNotExist }
	wantSock := filepath.Join("/run/user/1000", "wayland-0")
	hasWayland0 := func(p string) (os.FileInfo, error) {
		if p == wantSock {
			return nil, nil
		}
		return nil, os.ErrNotExist
	}
	cases := []struct {
		name string
		env  map[string]string
		stat func(string) (os.FileInfo, error)
		want bool
	}{
		{"none", nil, noFile, false},
		{"DISPLAY", map[string]string{"DISPLAY": ":0"}, noFile, true},
		{"WAYLAND_DISPLAY", map[string]string{"WAYLAND_DISPLAY": "wayland-1"}, noFile, true},
		{"WAYLAND_SOCKET", map[string]string{"WAYLAND_SOCKET": "3"}, noFile, true},
		{"GDK_BACKEND", map[string]string{"GDK_BACKEND": "broadway"}, noFile, true},
		{"wayland-0 socket", map[string]string{"XDG_RUNTIME_DIR": "/run/user/1000"}, hasWayland0, true},
		{"XDG_RUNTIME_DIR without socket", map[string]string{"XDG_RUNTIME_DIR": "/run/user/1000"}, noFile, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := hasDisplayServer(func(k string) string { return tc.env[k] }, tc.stat)
			if got != tc.want {
				t.Fatalf("hasDisplayServer(%v) = %v, want %v", tc.env, got, tc.want)
			}
		})
	}
}
