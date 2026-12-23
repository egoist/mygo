//go:build linux && !android && (amd64 || arm64 || loong64) && !mygo_drm

package libinput

import (
	"errors"
	"fmt"
	"sync"
	"syscall"
	"unsafe"

	"github.com/ebitengine/purego"
)

// library is the functions of libinput the source calls; tests fill it with
// fakes.
type library struct {
	createContext func(iface unsafe.Pointer, userData uintptr) uintptr
	addDevice     func(li uintptr, path string) uintptr
	removeDevice  func(dev uintptr)
	unref         func(li uintptr) uintptr
	getFD         func(li uintptr) int32
	dispatch      func(li uintptr) int32
	getEvent      func(li uintptr) uintptr
	eventDestroy  func(ev uintptr)
	eventType     func(ev uintptr) int32
	eventDevice   func(ev uintptr) uintptr

	deviceRef     func(dev uintptr) uintptr
	deviceUnref   func(dev uintptr) uintptr
	hasCapability func(dev uintptr, capability int32) int32
	hasMatrix     func(dev uintptr) int32
	setMatrix     func(dev uintptr, matrix *float32) int32

	keyboardEvent func(ev uintptr) uintptr
	keyboardTime  func(k uintptr) uint64
	keyboardKey   func(k uintptr) uint32
	keyboardState func(k uintptr) int32

	touchEvent func(ev uintptr) uintptr
	touchTime  func(t uintptr) uint64
	touchSlot  func(t uintptr) int32
	touchX     func(t uintptr, width uint32) float64
	touchY     func(t uintptr, height uint32) float64

	pointerEvent func(ev uintptr) uintptr
	pointerTime  func(p uintptr) uint64
	pointerDX    func(p uintptr) float64
	pointerDY    func(p uintptr) float64
	absoluteX    func(p uintptr, width uint32) float64
	absoluteY    func(p uintptr, height uint32) float64
	button       func(p uintptr) uint32
	buttonState  func(p uintptr) int32
	hasAxis      func(p uintptr, axis int32) int32
	// The scroll values are nil before libinput 1.19.
	scrollValue    func(p uintptr, axis int32) float64
	scrollValue120 func(p uintptr, axis int32) float64
	axisSource     func(p uintptr) int32
	axisValue      func(p uintptr, axis int32) float64
	axisDiscrete   func(p uintptr, axis int32) float64
}

// load loads libinput.so.10, its soname since 1.0, once. Using sync.Once
// inside a function avoids linking purego at package init when DRM is unused.
var (
	loadOnce  sync.Once
	loadedLib *library
	loadedErr error
)

func load() (*library, error) {
	loadOnce.Do(func() {
		loadedLib, loadedErr = loadLib()
	})
	return loadedLib, loadedErr
}

func loadLib() (*library, error) {
	h, err := purego.Dlopen("libinput.so.10", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return nil, fmt.Errorf("mygo: cannot load libinput: %w", err)
	}
	l := &library{}
	var missing []error
	bind := func(fn any, name string, optional bool) {
		sym, err := purego.Dlsym(h, "libinput_"+name)
		switch {
		case err == nil && sym != 0:
			purego.RegisterFunc(fn, sym)
		case !optional:
			missing = append(missing, fmt.Errorf("mygo: libinput has no %s: %w", name, err))
		}
	}
	for _, f := range []struct {
		fn   any
		name string
	}{
		{&l.createContext, "path_create_context"},
		{&l.addDevice, "path_add_device"},
		{&l.removeDevice, "path_remove_device"},
		{&l.unref, "unref"},
		{&l.getFD, "get_fd"},
		{&l.dispatch, "dispatch"},
		{&l.getEvent, "get_event"},
		{&l.eventDestroy, "event_destroy"},
		{&l.eventType, "event_get_type"},
		{&l.eventDevice, "event_get_device"},
		{&l.deviceRef, "device_ref"},
		{&l.deviceUnref, "device_unref"},
		{&l.hasCapability, "device_has_capability"},
		{&l.hasMatrix, "device_config_calibration_has_matrix"},
		{&l.setMatrix, "device_config_calibration_set_matrix"},
		{&l.keyboardEvent, "event_get_keyboard_event"},
		{&l.keyboardTime, "event_keyboard_get_time_usec"},
		{&l.keyboardKey, "event_keyboard_get_key"},
		{&l.keyboardState, "event_keyboard_get_key_state"},
		{&l.touchEvent, "event_get_touch_event"},
		{&l.touchTime, "event_touch_get_time_usec"},
		{&l.touchSlot, "event_touch_get_slot"},
		{&l.touchX, "event_touch_get_x_transformed"},
		{&l.touchY, "event_touch_get_y_transformed"},
		{&l.pointerEvent, "event_get_pointer_event"},
		{&l.pointerTime, "event_pointer_get_time_usec"},
		{&l.pointerDX, "event_pointer_get_dx"},
		{&l.pointerDY, "event_pointer_get_dy"},
		{&l.absoluteX, "event_pointer_get_absolute_x_transformed"},
		{&l.absoluteY, "event_pointer_get_absolute_y_transformed"},
		{&l.button, "event_pointer_get_button"},
		{&l.buttonState, "event_pointer_get_button_state"},
		{&l.hasAxis, "event_pointer_has_axis"},
		{&l.axisSource, "event_pointer_get_axis_source"},
		{&l.axisValue, "event_pointer_get_axis_value"},
		{&l.axisDiscrete, "event_pointer_get_axis_value_discrete"},
	} {
		bind(f.fn, f.name, false)
	}
	bind(&l.scrollValue, "event_pointer_get_scroll_value", true)
	bind(&l.scrollValue120, "event_pointer_get_scroll_value_v120", true)
	if len(missing) > 0 {
		return nil, errors.Join(missing...)
	}
	return l, nil
}

// restricted is libinput's struct libinput_interface: the functions it opens
// and closes devices with.
type restricted struct{ open, close uintptr }

// theInterface is kept by libinput for as long as a context lives. callbacks
// fills it in.
var (
	theInterface  restricted
	callbacksOnce sync.Once
)

// callbacks makes the two callbacks, which are never freed, once.
func callbacks() restricted {
	callbacksOnce.Do(func() {
		theInterface = restricted{
			open:  purego.NewCallback(openRestricted),
			close: purego.NewCallback(closeRestricted),
		}
	})
	return theInterface
}

// The callbacks find their source by the context's user data.
var (
	sourcesMu sync.Mutex
	sources   = map[uintptr]*source{}
	lastID    uintptr
)

func register(s *source) uintptr {
	sourcesMu.Lock()
	defer sourcesMu.Unlock()
	lastID++
	sources[lastID] = s
	return lastID
}

func unregister(id uintptr) {
	sourcesMu.Lock()
	defer sourcesMu.Unlock()
	delete(sources, id)
}

// openRestricted returns the descriptor of a device, or a negative errno.
func openRestricted(path *byte, flags int32, userData uintptr) int32 {
	n := 0
	for *(*byte)(unsafe.Add(unsafe.Pointer(path), n)) != 0 {
		n++
	}
	fd, err := syscall.Open(unsafe.String(path, n), int(flags)|syscall.O_CLOEXEC, 0)
	if err != nil {
		var errno syscall.Errno
		if !errors.As(err, &errno) {
			errno = syscall.EIO
		}
		return -int32(errno)
	}
	sourcesMu.Lock()
	defer sourcesMu.Unlock()
	if s := sources[userData]; s != nil {
		s.opening = fd
	}
	return int32(fd)
}

func closeRestricted(fd int32, userData uintptr) { syscall.Close(int(fd)) }
