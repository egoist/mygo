//go:build linux && !android

package drm

import (
	"image"
	"time"

	"github.com/egoist/mygo/internal/platform"
)

// Drivers are the optional drivers, which need shared libraries. A nil one is
// not in the build: input then comes from evdev and frames from the CPU.
type Drivers struct {
	// Libinput opens input through libinput, mapping touchscreens by cal,
	// a libinput calibration matrix, zero for the device's own. When
	// allowEmpty is true (explicit libinput selection), the source stays
	// open watching for hotplugged devices even when none exist at startup.
	Libinput func(cal [6]float64, allowEmpty bool) (InputSource, error)
	// GPU makes a Presenter drawing on the GPU of the card drmFD onto a
	// panel of physW×physH pixels, the content turned rot degrees clockwise.
	GPU func(drmFD int, physW, physH, rot int) (Presenter, error)
}

// InputSource reports the input of the machine's devices.
type InputSource interface {
	// FD is readable when Dispatch has something to do.
	FD() int
	// Dispatch emits the events that arrived, without blocking. A source
	// releases what a device that goes away held.
	Dispatch(emit func(RawEvent)) error
	// GrabKeyboards keeps keyboard events from reaching the underlying
	// console when running off a virtual terminal.
	GrabKeyboards()
	Close()
}

// RawEventKind is the kind of a RawEvent.
type RawEventKind uint8

const (
	RawKey RawEventKind = iota
	RawTouchDown
	RawTouchMove
	RawTouchUp
	RawTouchCancel
	RawPointerMotion
	RawPointerMotionAbs
	RawPointerButton
	RawPointerScroll
)

// RawEvent is an event of a device, before the display's rotation and scale.
type RawEvent struct {
	Kind RawEventKind
	// Time is the device's monotonic timestamp.
	Time time.Duration
	// TouchID identifies a contact, among all devices, while it lasts.
	TouchID int
	// X and Y are, for touches and absolute motion, a position on the panel
	// from 0 to 1; for motion and scrolling, distances in DIPs, a positive Y
	// being down.
	X, Y float64
	// Code is the Linux evdev code of a key or button.
	Code    uint32
	Pressed bool
	// Precise marks scrolling by less than the notches of a wheel.
	Precise bool
}

// Presenter turns frames into framebuffers of the panel.
type Presenter interface {
	// Native returns what package ui draws into on the GPU, zero for one
	// that takes frames drawn in memory.
	Native() platform.SurfaceNative
	// Begin starts a frame.
	Begin() error
	// Damage takes a frame drawn in memory, which changed the last one only
	// within rects; it keeps no reference to pix. A Presenter drawing on the
	// GPU gets none: the surface replaces it with dumb buffers first.
	Damage(pix []byte, stride, w, h int, rects []image.Rectangle)
	// Finish ends the frame and returns its framebuffer, or dirty false
	// when there is nothing new to show.
	Finish() (fb uint32, dirty bool, err error)
	// Blank produces a solid black framebuffer without tearing down the
	// presenter (for when no window is visible).
	Blank() (fb uint32, ok bool, err error)
	// Shown tells that the framebuffer of the last Finish is on screen.
	Shown()
	// MarkAllStale tells that the screen may show nothing of the last frame.
	MarkAllStale()
	Close()
}
