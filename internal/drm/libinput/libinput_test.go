//go:build linux && !android && (amd64 || arm64 || loong64) && !mygo_drm

package libinput

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/egoist/mygo/internal/drm"
)

var _ drm.InputSource = (*source)(nil)

type fakeSpec struct {
	caps      []int32
	hasMatrix bool
}

type fakeDevice struct {
	path   string
	spec   fakeSpec
	refs   int
	matrix []float32
}

type fakeEvent struct {
	typ        int32
	dev        uintptr
	usec       uint64
	slot       int32
	x, y       float64
	code       uint32
	state      int32
	axes       [2]float64 // vertical, horizontal
	has        [2]bool
	axisSource int32
}

// fake is libinput without devices: its context's fd is a pipe.
type fake struct {
	t       *testing.T
	specs   map[string]fakeSpec // by the device's file name
	devices map[uintptr]*fakeDevice
	events  map[uintptr]*fakeEvent
	queue   []uintptr
	next    uintptr
	r, w    int
	added   []string
	removed []string
	unrefs  int // of the context
}

func newFake(t *testing.T, specs map[string]fakeSpec) *fake {
	var p [2]int
	if err := syscall.Pipe2(p[:], syscall.O_NONBLOCK|syscall.O_CLOEXEC); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.Close(p[0]); syscall.Close(p[1]) })
	return &fake{t: t, specs: specs, devices: map[uintptr]*fakeDevice{}, events: map[uintptr]*fakeEvent{}, r: p[0], w: p[1], next: 1000}
}

func (f *fake) device(name string) uintptr {
	for h, d := range f.devices {
		if filepath.Base(d.path) == name && d.refs > 0 {
			return h
		}
	}
	f.t.Fatalf("no device %s", name)
	return 0
}

func (f *fake) push(e fakeEvent) {
	f.next++
	f.events[f.next] = &e
	f.queue = append(f.queue, f.next)
	syscall.Write(f.w, []byte{0})
}

func (f *fake) library() *library {
	ev := func(h uintptr) *fakeEvent { return f.events[h] }
	same := func(h uintptr) uintptr { return h }
	usec := func(h uintptr) uint64 { return ev(h).usec }
	x := func(h uintptr, width uint32) float64 { return ev(h).x * float64(width) }
	y := func(h uintptr, height uint32) float64 { return ev(h).y * float64(height) }
	axis := func(h uintptr, a int32) float64 { return ev(h).axes[a] }
	return &library{
		createContext: func(unsafe.Pointer, uintptr) uintptr { return 1 },
		addDevice: func(_ uintptr, path string) uintptr {
			spec, ok := f.specs[filepath.Base(path)]
			if !ok {
				return 0
			}
			f.next++
			f.devices[f.next] = &fakeDevice{path: path, spec: spec}
			f.added = append(f.added, filepath.Base(path))
			return f.next
		},
		removeDevice: func(dev uintptr) {
			f.removed = append(f.removed, filepath.Base(f.devices[dev].path))
			f.push(fakeEvent{typ: eventDeviceRemoved, dev: dev})
		},
		deviceRef:   func(dev uintptr) uintptr { f.devices[dev].refs++; return dev },
		deviceUnref: func(dev uintptr) uintptr { f.devices[dev].refs--; return 0 },
		unref:       func(uintptr) uintptr { f.unrefs++; return 0 },
		getFD:       func(uintptr) int32 { return int32(f.r) },
		dispatch: func(uintptr) int32 {
			var b [64]byte
			syscall.Read(f.r, b[:])
			return 0
		},
		getEvent: func(uintptr) uintptr {
			if len(f.queue) == 0 {
				return 0
			}
			h := f.queue[0]
			f.queue = f.queue[1:]
			return h
		},
		eventDestroy:  func(h uintptr) { delete(f.events, h) },
		eventType:     func(h uintptr) int32 { return ev(h).typ },
		eventDevice:   func(h uintptr) uintptr { return ev(h).dev },
		hasCapability: func(dev uintptr, c int32) int32 { return b2i(slices.Contains(f.devices[dev].spec.caps, c)) },
		hasMatrix:     func(dev uintptr) int32 { return b2i(f.devices[dev].spec.hasMatrix) },
		setMatrix: func(dev uintptr, m *float32) int32 {
			f.devices[dev].matrix = slices.Clone(unsafe.Slice(m, 6))
			return 0
		},
		keyboardEvent: same, keyboardTime: usec,
		keyboardKey:   func(h uintptr) uint32 { return ev(h).code },
		keyboardState: func(h uintptr) int32 { return ev(h).state },
		touchEvent:    same, touchTime: usec, touchX: x, touchY: y,
		touchSlot:    func(h uintptr) int32 { return ev(h).slot },
		pointerEvent: same, pointerTime: usec, absoluteX: x, absoluteY: y,
		pointerDX:   func(h uintptr) float64 { return ev(h).x },
		pointerDY:   func(h uintptr) float64 { return ev(h).y },
		button:      func(h uintptr) uint32 { return ev(h).code },
		buttonState: func(h uintptr) int32 { return ev(h).state },
		hasAxis:     func(h uintptr, a int32) int32 { return b2i(ev(h).has[a]) },
		scrollValue: axis, scrollValue120: axis,
		axisValue: axis, axisDiscrete: axis,
		axisSource: func(h uintptr) int32 { return ev(h).axisSource },
	}
}

func b2i(b bool) int32 {
	if b {
		return 1
	}
	return 0
}

// setup is a machine with udev and input files named by specs.
func setup(t *testing.T, specs map[string]fakeSpec, files ...string) (paths, *fake) {
	dir := t.TempDir()
	p := paths{udevControl: filepath.Join(dir, "control"), inputDir: filepath.Join(dir, "input")}
	if err := os.Mkdir(p.inputDir, 0o700); err != nil {
		t.Fatal(err)
	}
	touchFile(t, p.udevControl)
	for _, name := range files {
		touchFile(t, filepath.Join(p.inputDir, name))
	}
	return p, newFake(t, specs)
}

func touchFile(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

func openFake(t *testing.T, p paths, f *fake, cal [6]float64) *source {
	t.Helper()
	in, err := open(p, func() (*library, error) { return f.library(), nil }, cal, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(in.Close)
	return in.(*source)
}

func dispatch(t *testing.T, s *source) []drm.RawEvent {
	t.Helper()
	var out []drm.RawEvent
	if err := s.Dispatch(func(e drm.RawEvent) { out = append(out, e) }); err != nil {
		t.Fatal(err)
	}
	return out
}

var (
	keyboard = fakeSpec{caps: []int32{capKeyboard}}
	mouse    = fakeSpec{caps: []int32{capPointer}}
	screen   = fakeSpec{caps: []int32{capTouch}, hasMatrix: true}
	lid      = fakeSpec{caps: []int32{6}} // a switch
)

func TestLibinputUdevGateAndPathTracking(t *testing.T) {
	specs := map[string]fakeSpec{"event0": screen, "event1": keyboard, "event3": mouse}
	p, f := setup(t, specs, "event0", "event1", "event2", "mouse0")

	// Without udev, libinput is not even loaded.
	loaded := false
	gated := p
	gated.udevControl += ".missing"
	if _, err := open(gated, func() (*library, error) { loaded = true; return f.library(), nil }, [6]float64{}, false); err == nil || loaded {
		t.Fatalf("open without udev: err %v, loaded %v", err, loaded)
	}

	s := openFake(t, p, f, [6]float64{})
	if want := []string{"event0", "event1"}; !slices.Equal(f.added, want) {
		t.Fatalf("added %v, want %v", f.added, want)
	}
	if len(s.paths) != 2 {
		t.Fatalf("paths %v", s.paths)
	}

	// A new device is added once, however often its attributes change.
	event3 := filepath.Join(p.inputDir, "event3")
	touchFile(t, event3)
	for _, name := range []string{"event3", "event0"} {
		if err := os.Chmod(filepath.Join(p.inputDir, name), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	dispatch(t, s)
	if want := []string{"event0", "event1", "event3"}; !slices.Equal(f.added, want) {
		t.Fatalf("added %v, want %v", f.added, want)
	}

	// A device going away releases what it held, and can come back.
	kbd := f.device("event1")
	f.push(fakeEvent{typ: eventKeyboardKey, dev: kbd, code: 30, state: 1})
	dispatch(t, s)
	if err := os.Remove(filepath.Join(p.inputDir, "event1")); err != nil {
		t.Fatal(err)
	}
	got := dispatch(t, s)
	if len(got) != 1 || got[0].Kind != drm.RawKey || got[0].Code != 30 || got[0].Pressed {
		t.Fatalf("events on removal: %+v", got)
	}
	if !slices.Equal(f.removed, []string{"event1"}) || f.devices[kbd].refs != 0 {
		t.Fatalf("removed %v, refs %d", f.removed, f.devices[kbd].refs)
	}
	if _, ok := s.paths[filepath.Join(p.inputDir, "event1")]; ok || len(s.devices) != 2 {
		t.Fatalf("still tracked: paths %v", s.paths)
	}
	touchFile(t, filepath.Join(p.inputDir, "event1"))
	dispatch(t, s)
	if n := len(f.added); n != 4 || f.added[3] != "event1" {
		t.Fatalf("added %v", f.added)
	}

	s.Close()
	s.Close()
	for _, d := range f.devices {
		if d.refs != 0 {
			t.Errorf("%s keeps %d references", d.path, d.refs)
		}
	}
	if f.unrefs != 1 {
		t.Errorf("context unreferenced %d times", f.unrefs)
	}
}

func TestLibinputNoUsableDevices(t *testing.T) {
	p, f := setup(t, map[string]fakeSpec{"event0": lid}, "event0", "event1")
	_, err := open(p, func() (*library, error) { return f.library(), nil }, [6]float64{}, false)
	if !errors.Is(err, errNoDevices) {
		t.Fatalf("err %v", err)
	}
	if f.unrefs != 1 || f.devices[f.next].refs != 0 {
		t.Error("the context was not closed")
	}
}

func TestLibinputCalibration(t *testing.T) {
	specs := map[string]fakeSpec{"event0": screen, "event1": keyboard, "event2": {caps: []int32{capTouch}}}
	p, f := setup(t, specs, "event0", "event1", "event2")
	openFake(t, p, f, [6]float64{})
	for _, d := range f.devices {
		if d.matrix != nil {
			t.Fatalf("%s: set %v for a zero matrix", d.path, d.matrix)
		}
	}

	p, f = setup(t, specs, "event0", "event1", "event2")
	openFake(t, p, f, [6]float64{0, -1, 1, 1, 0, 0})
	for _, d := range f.devices {
		var want []float32
		if filepath.Base(d.path) == "event0" {
			want = []float32{0, -1, 1, 1, 0, 0}
		}
		if !slices.Equal(d.matrix, want) {
			t.Errorf("%s: matrix %v, want %v", d.path, d.matrix, want)
		}
	}
}

func TestLibinputEvents(t *testing.T) {
	specs := map[string]fakeSpec{"event0": screen, "event1": screen, "event2": keyboard, "event3": mouse}
	p, f := setup(t, specs, "event0", "event1", "event2", "event3")
	s := openFake(t, p, f, [6]float64{})
	a, b, kbd, m := f.device("event0"), f.device("event1"), f.device("event2"), f.device("event3")

	// Contacts of the same slot on two screens stay apart; calibration can
	// push a position off the panel.
	f.push(fakeEvent{typ: eventTouchDown, dev: a, slot: 0, x: .25, y: .5, usec: 1500})
	f.push(fakeEvent{typ: eventTouchDown, dev: b, slot: 0, x: 1.5, y: -1})
	f.push(fakeEvent{typ: eventTouchFrame, dev: a})
	f.push(fakeEvent{typ: eventTouchMotion, dev: a, slot: 0, x: .75, y: .5})
	f.push(fakeEvent{typ: eventTouchUp, dev: a, slot: 0})
	f.push(fakeEvent{typ: eventTouchCancel, dev: b, slot: 0})
	got := dispatch(t, s)
	if len(got) != 5 {
		t.Fatalf("touches: %+v", got)
	}
	idA, idB := got[0].TouchID, got[1].TouchID
	want := []drm.RawEvent{
		{Kind: drm.RawTouchDown, TouchID: idA, X: .25, Y: .5, Time: 1500 * time.Microsecond},
		{Kind: drm.RawTouchDown, TouchID: idB, X: 1, Y: 0},
		{Kind: drm.RawTouchMove, TouchID: idA, X: .75, Y: .5},
		{Kind: drm.RawTouchUp, TouchID: idA, X: .75, Y: .5},
		{Kind: drm.RawTouchCancel, TouchID: idB, X: 1, Y: 0},
	}
	if idA == idB || !slices.Equal(got, want) {
		t.Errorf("touches:\n got %+v\nwant %+v", got, want)
	}

	// libinput repeats no keys; a second press is not one.
	f.push(fakeEvent{typ: eventKeyboardKey, dev: kbd, code: 30, state: 1})
	f.push(fakeEvent{typ: eventKeyboardKey, dev: kbd, code: 30, state: 1})
	f.push(fakeEvent{typ: eventKeyboardKey, dev: kbd, code: 30, state: 0})
	f.push(fakeEvent{typ: eventPointerMotion, dev: m, x: 3, y: -2})
	f.push(fakeEvent{typ: eventPointerMotionAbsolute, dev: m, x: .5, y: .25})
	f.push(fakeEvent{typ: eventPointerButton, dev: m, code: 0x110, state: 1})
	// Wheels report 120ths of a notch, fingers distances. The deprecated
	// axis event comes as well, and is dropped.
	f.push(fakeEvent{typ: eventPointerScrollWheel, dev: m, has: [2]bool{true, false}, axes: [2]float64{120, 99}})
	f.push(fakeEvent{typ: eventPointerAxis, dev: m, has: [2]bool{true, false}, axes: [2]float64{15, 0}})
	f.push(fakeEvent{typ: eventPointerScrollWheel, dev: m, has: [2]bool{false, true}, axes: [2]float64{0, -30}})
	f.push(fakeEvent{typ: eventPointerScrollFinger, dev: m, has: [2]bool{true, true}, axes: [2]float64{4, 2}})
	f.push(fakeEvent{typ: eventPointerScrollFinger, dev: m, has: [2]bool{true, true}})
	f.push(fakeEvent{typ: eventPointerScrollContinuous, dev: m, has: [2]bool{true, false}, axes: [2]float64{-7, 0}})
	got = dispatch(t, s)
	want = []drm.RawEvent{
		{Kind: drm.RawKey, Code: 30, Pressed: true},
		{Kind: drm.RawKey, Code: 30},
		{Kind: drm.RawPointerMotion, X: 3, Y: -2},
		{Kind: drm.RawPointerMotionAbs, X: .5, Y: .25},
		{Kind: drm.RawPointerButton, Code: 0x110, Pressed: true},
		{Kind: drm.RawPointerScroll, Y: 50},
		{Kind: drm.RawPointerScroll, X: -12.5, Precise: true},
		{Kind: drm.RawPointerScroll, X: 2, Y: 4, Precise: true},
		{Kind: drm.RawPointerScroll, Y: -7, Precise: true},
	}
	if !slices.Equal(got, want) {
		t.Errorf("events:\n got %+v\nwant %+v", got, want)
	}

	// A removal libinput reports by itself cancels and releases too.
	f.push(fakeEvent{typ: eventTouchDown, dev: a, slot: 1})
	f.push(fakeEvent{typ: eventDeviceRemoved, dev: a})
	f.push(fakeEvent{typ: eventDeviceRemoved, dev: m})
	got = dispatch(t, s)
	if len(got) != 3 || got[1].Kind != drm.RawTouchCancel || got[1].TouchID != got[0].TouchID ||
		got[2] != (drm.RawEvent{Kind: drm.RawPointerButton, Code: 0x110, Time: got[2].Time}) {
		t.Errorf("removal: %+v", got)
	}
	if len(s.paths) != 2 {
		t.Errorf("paths %v", s.paths)
	}
}

// Without the events of libinput 1.19, scrolling comes from the axis event.
func TestLibinputOldScroll(t *testing.T) {
	p, f := setup(t, map[string]fakeSpec{"event0": mouse}, "event0")
	lib := f.library()
	lib.scrollValue, lib.scrollValue120 = nil, nil
	in, err := open(p, func() (*library, error) { return lib, nil }, [6]float64{}, false)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	m := f.device("event0")
	f.push(fakeEvent{typ: eventPointerAxis, dev: m, axisSource: axisSourceWheel, has: [2]bool{true, false}, axes: [2]float64{1, 0}})
	f.push(fakeEvent{typ: eventPointerAxis, dev: m, axisSource: 2, has: [2]bool{true, false}, axes: [2]float64{3, 0}})
	got := dispatch(t, in.(*source))
	want := []drm.RawEvent{{Kind: drm.RawPointerScroll, Y: 50}, {Kind: drm.RawPointerScroll, Y: 3, Precise: true}}
	if !slices.Equal(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestLibinputGrabKeyboards(t *testing.T) {
	p, f := setup(t, map[string]fakeSpec{"event0": screen, "event1": keyboard, "event3": keyboard}, "event0", "event1", "event3")
	lib := f.library()
	// libinput opens a device through the callback while adding it.
	add := lib.addDevice
	var s *source
	fds := map[string]int{"event0": 700, "event1": 701, "event2": 702, "event3": 703}
	lib.addDevice = func(li uintptr, path string) uintptr {
		s.opening = fds[filepath.Base(path)]
		return add(li, path)
	}
	var grabbed []int
	s = newSource(p, lib, [6]float64{})
	s.grabFD = func(fd int) error { grabbed = append(grabbed, fd); return nil }
	// event1 (701) and event2 (702) are full keyboards; event3 (703) is a
	// power-button device that reports capKeyboard without letter keys (M9).
	s.isFullKeyboard = func(fd int) bool { return fd == 701 || fd == 702 }
	if err := s.start(false); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.GrabKeyboards()
	f.specs["event2"] = keyboard
	touchFile(t, filepath.Join(p.inputDir, "event2"))
	dispatch(t, s)
	if !slices.Equal(grabbed, []int{701, 702}) {
		t.Errorf("grabbed %v, want [701 702]", grabbed)
	}
}

// The callbacks are made once, and take and return what C does.
func TestLibinputCallbacks(t *testing.T) {
	first, second := callbacks(), callbacks()
	if first != second || first.open == 0 || first.close == 0 {
		t.Fatalf("callbacks %+v then %+v", first, second)
	}
	s := &source{opening: -1}
	id := register(s)
	defer unregister(id)
	call := func(path string) int32 {
		b := append([]byte(path), 0)
		r, _, _ := purego.SyscallN(first.open, uintptr(unsafe.Pointer(&b[0])), uintptr(syscall.O_RDONLY), id)
		return int32(r)
	}
	if got := call(filepath.Join(t.TempDir(), "none")); got != -int32(syscall.ENOENT) {
		t.Errorf("a missing file: %d", got)
	}
	path := filepath.Join(t.TempDir(), "file")
	touchFile(t, path)
	fd := call(path)
	if fd < 0 || s.opening != int(fd) {
		t.Fatalf("fd %d, noted %d", fd, s.opening)
	}
	flags, _, errno := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_GETFD, 0)
	if errno != 0 || flags&syscall.FD_CLOEXEC == 0 {
		t.Errorf("fd flags %#x, %v", flags, errno)
	}
	purego.SyscallN(first.close, uintptr(fd), id)
	if _, _, errno := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_GETFD, 0); errno != syscall.EBADF {
		t.Errorf("not closed: %v", errno)
	}
}

// The system's libinput, where there is one, with no device to read.
func TestLibinputLibrary(t *testing.T) {
	lib, err := load()
	if err != nil {
		t.Skip(err)
	}
	p, _ := setup(t, nil)
	_, err = open(p, func() (*library, error) { return lib, nil }, [6]float64{}, false)
	if !errors.Is(err, errNoDevices) {
		t.Fatalf("open with 0 devices and allowEmpty=false: err = %v, want %v", err, errNoDevices)
	}
	inEmpty, err := open(p, func() (*library, error) { return lib, nil }, [6]float64{}, true)
	if err != nil {
		t.Fatalf("open with 0 devices and allowEmpty=true failed: %v", err)
	}
	inEmpty.Close()
}
