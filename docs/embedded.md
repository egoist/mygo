# Embedded Linux (DRM/KMS)

MyGo can run native UI apps (`WindowOptions.Content`, package `ui`) directly on Linux DRM/KMS with `libinput` or `evdev` input — with **no GTK, no X11, no Wayland compositor, and no cgo** (`CGO_ENABLED=0`).

This is designed for wall panels, kiosks, recycled phones/tablets, and single-board computers that need low memory (~25–45 MB RSS in CPU mode), 0% idle CPU, and a single self-contained binary while letting you develop the exact same Go app in a desktop window on macOS, Windows, or Linux.

## Quick start

```go
package main

import (
	_ "embed"
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

//go:embed InterVariable.ttf
var interFont []byte

func init() {
	if err := ui.RegisterFont(interFont, "Inter"); err != nil {
		log.Fatal(err)
	}
}

func main() {
	mygo.App.SetLinuxDisplay(mygo.LinuxDisplay{
		ScaleFactor: 2.5,
		Rotation:    90,
	})
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title:   "Wall Panel",
			Width:   432, // used for desktop preview; DRM is always fullscreen
			Height:  898,
			Content: ui.View(view),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
```

- On macOS, Windows, or a Linux desktop with `DISPLAY`, `WAYLAND_DISPLAY`, `WAYLAND_SOCKET`, `GDK_BACKEND`, or `$XDG_RUNTIME_DIR/wayland-0`, the app opens a normal desktop window.
- On Linux with no display server (or with `Backend: mygo.LinuxDRM` / `MYGO_BACKEND=drm`), MyGo renders directly to `/dev/dri/card*` without loading GTK, Pango, or Cairo.
- On standard Linux `amd64`/`arm64`/`loong64` builds, calling `App.SetLinuxDisplay` is what links the DRM/KMS backend and enables headless auto-detection — desktop apps that never call it pay zero DRM/GBM/libinput/GL binary size. Builds with `-tags mygo_drm` and embedded Linux architectures (`arm`, `386`, `riscv64`) always use DRM.

## Configuration

Configure Linux display options before `App.Run` with `mygo.App.SetLinuxDisplay(mygo.LinuxDisplay{...})` (non-Linux platforms ignore it, and GTK sessions ignore all fields except `Backend` and do not validate DRM-only environment variables).

Environment variables override individual fields when set:

| Field | Environment variable | Values | Default |
|---|---|---|---|
| `Backend` | `MYGO_BACKEND` | `""` (`LinuxAuto`), `"gtk"` (`LinuxGTK`), `"drm"` (`LinuxDRM`) | Auto (GTK if display server present, else DRM when linked) |
| `Device` | `MYGO_DRM_DEVICE` | Path such as `/dev/dri/card1` | First `/dev/dri/card*` with a connected display |
| `Connector` | `MYGO_DRM_CONNECTOR` | Connector name such as `DSI-1`, `HDMI-A-1` | First connected connector |
| `ScaleFactor` | `MYGO_SCALE` | Number in `(0, 16]` (e.g. `2.5`) | Internal panels (`DSI`/`eDP`/`LVDS`/`DPI`): physical density ÷ 160 rounded to 0.25 (`1..4`); external displays: `1.0` |
| `Rotation` | `MYGO_ROTATION` | `0`, `90`, `180`, `270` (clockwise degrees) | `0` (rotates both display and touch coordinates) |
| `GPU` | `MYGO_DRM_GPU` | `0`/`false`/`off`, `1`/`true`/`on` | `false` (CPU dumb buffers) |
| `Input` | `MYGO_INPUT` | `""` (`LinuxInputAuto`), `"libinput"` (`LinuxInputLibinput`), `"evdev"` (`LinuxInputEvdev`) | Auto (`libinput.so.10` when `/run/udev/control` is present, else pure-Go `evdev`) |
| `TouchCalibration` | — | `[6]float64` finite 2×3 libinput calibration matrix | Reads `LIBINPUT_CALIBRATION_MATRIX` from udev when zero, else identity |

Invalid field values or environment variables (when DRM is selected) cause `App.Run` to return a descriptive error.

## CPU vs. GPU rendering

- **CPU dumb buffers (default):** Pure-Go KMS dumb buffers (`ADDFB` + double buffering + per-buffer dirty-rect tracking + `PAGE_FLIP` vsync + `DIRTYFB` fallback) driven by MyGo's multi-core `internal/raster` renderer. Requires **zero** Mesa, LLVM, EGL, or GPU driver libraries.
- **GPU scanout (`GPU: true` or `MYGO_DRM_GPU=1`):** Uses `libgbm.so.1` + `libEGL.so.1` + `libGLESv2.so.2` (OpenGL ES 3.0, no `libepoxy` required) on standard dynamic `linux/amd64` and `linux/arm64` builds. At `0°` rotation scenes render directly into the scanout framebuffer; at `90°`/`180°`/`270°` scenes render upright into an offscreen FBO and blit via a single rotated quad so clips and `plugins/glass` backdrop blur work identically. Software GL renderers (`llvmpipe`, `softpipe`, `swrast`) are rejected automatically in favor of CPU dumb buffers.

## Static & cross-compiled builds (`-tags mygo_drm`)

Standard `linux/amd64` and `linux/arm64` builds support runtime switching between GTK and DRM (dynamically loading GTK, `libinput`, or `GBM`/`EGL` via `purego` only when selected). You do **not** need GTK installed to run DRM mode with a standard build.

For **100% statically linked `CGO_ENABLED=0` binaries** with zero `.so` dependencies (musl, Alpine, Buildroot, initramfs, minimal NixOS), build with `-tags mygo_drm`:

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -tags mygo_drm -ldflags "-s -w" .
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -tags mygo_drm -ldflags "-s -w" .
```

Little-endian 32-bit and other embedded Linux architectures (`arm`, `386`, `riscv64`) automatically compile the zero-`purego` DRM backend without needing `-tags mygo_drm`:

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -ldflags "-s -w" .
CGO_ENABLED=0 GOOS=linux GOARCH=riscv64 go build -ldflags "-s -w" .
```

> [!NOTE]
> `-tags mygo_drm` excludes `purego`, `libinput`, and `GBM`/`EGL` (using pure-Go `evdev`, CPU dumb buffers, and the pure-Go text engine). Plugins that load native libraries through `purego` (such as `plugins/sqlite` or `plugins/terminal`) make the binary dynamically linked.

## Text, touch, menus, and testing

- **Pure-Go text engine:** DRM windows always use MyGo's built-in pure-Go text engine (`go-text/typesetting` + `internal/vec`), so text looks consistent between standard and `-tags mygo_drm` builds without loading Pango or Cairo. Register embedded TTF/OTF/variable/icon fonts with `ui.RegisterFont` (safe in `init()`). On standard Linux builds (without `-tags mygo_drm`), avoid calling `ui.FontFamilies()` before the first DRM window opens, as querying system font families before then initializes the default text engine (Pango if installed). An embedded Go Regular fallback guarantees text renders even on fontless root filesystems. Subset large icon fonts to keep RSS low.
- **Touch gestures:** `ui` handles single-finger tap, 8 DIP drag slop, touch drag-to-scroll on `Scroll` and `List`, inertial fling, catch-fling without firing a tap, long-press (500 ms) for context menus, no sticky hover on lift, directional disambiguation for horizontal sliders inside vertical scrollers, and two-finger pinch zoom (`PointerZoom`).
- **Hardware keys:** `ui.KeyVolumeUp`, `ui.KeyVolumeDown`, `ui.KeyMute`, and `ui.KeyPower` work with `ui.Shortcut` on DRM. Note that `systemd-logind` acts on the power key unless `HandlePowerKey=ignore` is set in `/etc/systemd/logind.conf`.
- **Fallback menus:** `ui.MenuButton` and `ui` context menus automatically draw in-window overlay menus on DRM when native menus are unavailable.
- **Headless testing:** `ui.Tester` supports touch gesture testing (taps, swipes, flings, long press, pinch) without hardware.

## Running as a systemd kiosk service

The user running the app needs read/write access to `/dev/dri/card*` and `/dev/input/event*` (typically the `video`, `render`, and `input` groups).

When launched on a virtual terminal, MyGo switches it to `KD_GRAPHICS` and disables console keyboard echo (`K_OFF`), handling `Ctrl+Alt+F1..F12` for VT switching and restoring the previous CRTC mode and `KD_TEXT` on clean exit (`Quit`, `App.Exit`, `SIGINT`, `SIGTERM`, `SIGHUP`). Because `SIGKILL`, `SIGABRT`, or an unrecovered panic on another goroutine cannot restore the VT, configure `systemd` with `TTYReset=yes`:

```ini
[Unit]
Description=MyGo Kiosk Panel
After=systemd-user-sessions.service
Conflicts=getty@tty1.service

[Service]
ExecStart=/usr/local/bin/my-panel
User=kiosk
SupplementaryGroups=video render input
TTYPath=/dev/tty1
StandardInput=tty
StandardOutput=journal
StandardError=journal
TTYReset=yes
TTYVHangup=yes
Restart=always
RestartSec=2
MemoryMax=256M

[Install]
WantedBy=multi-user.target
```

## Current v1 limits

- **Native UI only:** `WindowOptions.URL` (web pages) is not supported on DRM; `NewWindow` panics when called without `WindowOptions.Content` (as on any backend window-creation error, including if the display cannot be re-acquired after the last window closed).
- **Window model:** Windows stack fullscreen; the top visible window renders and receives input while covered windows are occluded. Public `Menu.Popup` is unsupported on DRM (use `ui.MenuButton` / `ui` context menus).
- **Single display, no hotplug:** The connector is selected during `App.Run`'s initialization; a display that is disconnected or powered off at startup causes `Init` to fail.
- **Keyboard & input:** Built-in US QWERTY layout only (no `libxkbcommon` or on-screen keyboard yet). Pure-Go `evdev` ignores touchpads (use `libinput` for touchpad pointers/scrolling). Mouse pointers use the DRM hardware cursor plane with no software cursor fallback if the display driver has no hardware cursor plane. When running off a virtual terminal (e.g. over SSH), typing keyboards (devices with letter keys, excluding power/volume button devices) are grabbed with `EVIOCGRAB` so keystrokes do not reach the console behind the app, and `Ctrl+Alt+Fn` reaches the app instead of switching VTs.
- **Desktop services:** File replacement (`Document` saves) and inotify file watches work on DRM; desktop-only services (system dialogs, keychains/secrets, network status, notifications, trays, shell open, global hotkeys) return `ErrUnsupported` or no-op.
- **Session management:** Uses device permissions (`video`/`render`/`input`) and VT ioctls rather than `libseat` / `logind`.
- **Emoji:** PNG bitmap emoji (`CBDT`/`sbix`) and `COLR` v0 layers are supported; `COLR` v1 and SVG glyph tables fall back to outlines.
