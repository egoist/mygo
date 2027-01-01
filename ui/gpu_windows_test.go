//go:build windows

package ui

import (
	"runtime"
	"syscall"
	"testing"
	"unsafe"

	"github.com/egoist/mygo/internal/gpu/d3d11"
	"github.com/egoist/mygo/internal/pacing"
	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/scene"
)

func TestNewGPURendererWindowsUsesDirectCompositionByDefault(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer func(on bool) { pacing.Uncapped = on }(pacing.Uncapped)

	user32 := syscall.NewLazyDLL("user32.dll")
	class, _ := syscall.UTF16PtrFromString("STATIC")
	const wsPopup = 0x80000000
	newHWND := func() uintptr {
		t.Helper()
		hwnd, _, err := user32.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(class)), 0, wsPopup, 0, 0, 64, 48, 0, 0, 0, 0)
		if hwnd == 0 {
			t.Fatalf("CreateWindowExW: %v", err)
		}
		t.Cleanup(func() { user32.NewProc("DestroyWindow").Call(hwnd) })
		return hwnd
	}

	// Default paced opaque window: uses DirectComposition with premultiplied
	// alpha (#5131) so game overlays do not hook it as an independent-flip game.
	pacing.Uncapped = false
	r, err := newGPURenderer(platform.SurfaceNative{HWND: newHWND()})
	if err != nil {
		t.Skip("no Direct3D 11:", err)
	}
	d3d := r.(*d3d11.Renderer)
	if err := d3d.Render(&scene.Scene{Width: 64, Height: 48}); err != nil {
		d3d.Release()
		t.Fatal(err)
	}
	if !d3d.Composed() {
		d3d.Release()
		t.Fatal("default opaque renderer did not use DirectComposition")
	}
	d3d.Release()

	// MYGO_UNCAPPED=1 keeps the HWND swap chain so tearing remains available.
	pacing.Uncapped = true
	r, err = newGPURenderer(platform.SurfaceNative{HWND: newHWND()})
	if err != nil {
		t.Fatal(err)
	}
	d3d = r.(*d3d11.Renderer)
	if err := d3d.Render(&scene.Scene{Width: 64, Height: 48}); err != nil {
		d3d.Release()
		t.Fatal(err)
	}
	if d3d.Composed() {
		d3d.Release()
		t.Fatal("uncapped opaque renderer used DirectComposition instead of HWND swap chain")
	}
	d3d.Release()
}
