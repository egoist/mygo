//go:build linux && !android && (amd64 || arm64)

package linux

import (
	"runtime"
	"testing"
	"unsafe"

	"github.com/egoist/mygo/internal/platform"
)

// testScroll is what the accessors of GdkScrollEvent read in these tests.
// device is a stand-in for the event's GdkDevice: 0 for none, or one of
// the testDevice values gdkDeviceGetSource tells apart.
type testScroll struct {
	direction int32
	state     uint32
	dx, dy    float64
	unit      int32
	device    ptr
}

const (
	testDeviceMouse    = ptr(0x10)
	testDeviceTouchpad = ptr(0x20)
)

// scrollSurface stands in for the library for one scroll event, as
// keySurface does for a key.
func scrollSurface(t *testing.T) {
	t.Helper()
	direction, state, deltas, unit, device, deviceSource := gdkScrollEventGetDirection, gdkEventGetModifierState, gdkScrollEventGetDeltas, gdkScrollEventGetUnit, gdkEventGetDevice, gdkDeviceGetSource
	t.Cleanup(func() {
		gdkScrollEventGetDirection, gdkEventGetModifierState, gdkScrollEventGetDeltas, gdkScrollEventGetUnit, gdkEventGetDevice, gdkDeviceGetSource = direction, state, deltas, unit, device, deviceSource
	})
	read := func(e ptr) *testScroll { return at[testScroll](e, 0) }
	gdkScrollEventGetDirection = func(e ptr) int32 { return read(e).direction }
	gdkEventGetModifierState = func(e ptr) uint32 { return read(e).state }
	gdkScrollEventGetDeltas = func(e ptr, dx, dy *float64) { s := read(e); *dx, *dy = s.dx, s.dy }
	gdkScrollEventGetUnit = func(e ptr) int32 { return read(e).unit }
	gdkEventGetDevice = func(e ptr) ptr { return read(e).device }
	gdkDeviceGetSource = func(dev ptr) int32 {
		if dev == testDeviceTouchpad {
			return gdkSourceTouchpad
		}
		return gdkSourceMouse
	}
}

func sendScroll(direction int32, unit int32, device ptr, dx, dy float64) platform.SurfaceEvent {
	ev := testScroll{direction: direction, unit: unit, device: device, dx: dx, dy: dy}
	defer runtime.KeepAlive(&ev)
	return scrollEvent(ptr(unsafe.Pointer(&ev)), 12, 34)
}

// A wheel's notches glide: GDK hands even a physical wheel's notches over
// as smooth deltas, a notch and a half on some devices, but they step as
// the discrete directions do, not as a touchpad's precise scroll.
func TestScrollEventWheelGlides(t *testing.T) {
	scrollSurface(t)
	for _, c := range []struct {
		name   string
		dx, dy float64
		DX, DY float64
	}{
		{"a whole notch", 0, 1, 0, 50},
		{"a notch and a half", 0, 1.5, 0, 75},
		{"sideways", -1.5, 0, -75, 0},
	} {
		got := sendScroll(4 /* smooth */, 0 /* GDK_SCROLL_UNIT_WHEEL */, testDeviceMouse, c.dx, c.dy)
		checkEvents(t, []platform.SurfaceEvent{got}, []platform.SurfaceEvent{
			{Kind: platform.PointerScroll, X: 12, Y: 34, DX: c.DX, DY: c.DY},
		})
	}
}

// A touchpad keeps scrolling precisely, by its surface units, and stays
// precise even where its deltas come in the wheel's unit.
func TestScrollEventTouchpadStaysPrecise(t *testing.T) {
	scrollSurface(t)
	for _, c := range []struct {
		name   string
		unit   int32
		device ptr
		dx, dy float64
	}{
		{"a finger", gdkScrollUnitSurface, testDeviceTouchpad, 0, 3.25},
		{"a wheel's unit, still a touchpad", 0, testDeviceTouchpad, 0, 1.5},
	} {
		got := sendScroll(4 /* smooth */, c.unit, c.device, c.dx, c.dy)
		checkEvents(t, []platform.SurfaceEvent{got}, []platform.SurfaceEvent{
			{Kind: platform.PointerScroll, X: 12, Y: 34, DX: c.dx, DY: c.dy, Precise: true},
		})
	}
}

// The discrete directions scroll a step each, as they did.
func TestScrollEventDiscreteSteps(t *testing.T) {
	scrollSurface(t)
	for _, c := range []struct {
		name      string
		direction int32
		DX, DY    float64
	}{
		{"up", 0, 0, -50},
		{"down", 1, 0, 50},
		{"left", 2, -50, 0},
		{"right", 3, 50, 0},
	} {
		got := sendScroll(c.direction, 0, testDeviceMouse, 0, 0)
		checkEvents(t, []platform.SurfaceEvent{got}, []platform.SurfaceEvent{
			{Kind: platform.PointerScroll, X: 12, Y: 34, DX: c.DX, DY: c.DY},
		})
	}
}
