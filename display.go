package mygo

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/internal/platform"
)

// LinuxBackend selects which Linux display backend App.Run uses.
type LinuxBackend string

const (
	// LinuxAuto uses GTK when a display server is available and DRM/KMS otherwise.
	LinuxAuto LinuxBackend = ""
	// LinuxGTK forces the GTK 4 + WebKitGTK desktop backend.
	LinuxGTK LinuxBackend = "gtk"
	// LinuxDRM forces direct Linux DRM/KMS rendering without GTK.
	LinuxDRM LinuxBackend = "drm"
)

// LinuxInput selects the input driver used by the Linux DRM/KMS backend.
type LinuxInput string

const (
	// LinuxInputAuto uses libinput when udev and libinput are available, else pure-Go evdev.
	LinuxInputAuto LinuxInput = ""
	// LinuxInputLibinput forces libinput.
	LinuxInputLibinput LinuxInput = "libinput"
	// LinuxInputEvdev forces pure-Go evdev.
	LinuxInputEvdev LinuxInput = "evdev"
)

// LinuxDisplay configures Linux backend selection and direct DRM/KMS output.
// Call App.SetLinuxDisplay before App.Run to opt into DRM/KMS on standard
// Linux builds (desktop apps that never call it do not link DRM, libinput,
// GBM, or OpenGL). Builds with -tags mygo_drm and 32-bit/embedded Linux
// targets always use DRM. Non-Linux platforms ignore it, and GTK desktop
// sessions ignore all fields except Backend.
//
// Environment variables override individual fields when set: MYGO_BACKEND,
// MYGO_DRM_DEVICE, MYGO_DRM_CONNECTOR, MYGO_SCALE, MYGO_ROTATION,
// MYGO_DRM_GPU, and MYGO_INPUT.
type LinuxDisplay struct {
	// Backend selects LinuxAuto, LinuxGTK, or LinuxDRM.
	Backend LinuxBackend
	// Device is the DRM device path (for example "/dev/dri/card1"). Empty
	// scans /dev/dri/card* for the first card with a connected display.
	Device string
	// Connector selects a DRM connector by name (for example "DSI-1" or
	// "HDMI-A-1"). Empty picks the first connected connector.
	Connector string
	// ScaleFactor sets logical device pixels per DIP (for example 2.5). Zero
	// infers scale from internal panel density (clamped 1..4) or uses 1.0 on
	// external displays.
	ScaleFactor float64
	// Rotation rotates content clockwise in degrees: 0, 90, 180, or 270.
	Rotation int
	// GPU enables GBM + EGL + OpenGL ES 3.0 scanout on DRM instead of CPU
	// dumb buffers. Ignored on builds without purego (such as -tags mygo_drm).
	GPU bool
	// Input selects LinuxInputAuto, LinuxInputLibinput, or LinuxInputEvdev.
	Input LinuxInput
	// TouchCalibration is an optional 2x3 libinput-style calibration matrix
	// applied to touchscreens on both libinput and evdev. Zero uses the udev
	// calibration matrix when present, else identity.
	TouchCalibration [6]float64
}

func (d LinuxDisplay) toPlatform() platform.LinuxDisplay {
	return platform.LinuxDisplay{
		Backend:          platform.LinuxBackend(d.Backend),
		Device:           d.Device,
		Connector:        d.Connector,
		ScaleFactor:      d.ScaleFactor,
		Rotation:         d.Rotation,
		GPU:              d.GPU,
		Input:            platform.LinuxInput(d.Input),
		TouchCalibration: d.TouchCalibration,
	}
}

// SetLinuxDisplay configures Linux backend selection and DRM/KMS options.
// Call it before App.Run; other systems ignore it. On standard Linux builds,
// calling SetLinuxDisplay links the DRM/KMS backend and enables headless
// auto-detection.
func (a *Application) SetLinuxDisplay(d LinuxDisplay) {
	linkLinuxDRM()
	a.mu.Lock()
	a.linuxDisplay = d
	a.mu.Unlock()
}

func (a *Application) linuxDisplayOptions() LinuxDisplay {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.linuxDisplay
}

// hasDisplayServer reports whether the Linux environment has a reachable X11,
// Wayland, or GDK display server.
func hasDisplayServer(getenv func(string) string, stat func(string) (os.FileInfo, error)) bool {
	for _, key := range []string{"DISPLAY", "WAYLAND_DISPLAY", "WAYLAND_SOCKET", "GDK_BACKEND"} {
		if strings.TrimSpace(getenv(key)) != "" {
			return true
		}
	}
	if dir := strings.TrimSpace(getenv("XDG_RUNTIME_DIR")); dir != "" && stat != nil {
		if _, err := stat(filepath.Join(dir, "wayland-0")); err == nil {
			return true
		}
	}
	return false
}
