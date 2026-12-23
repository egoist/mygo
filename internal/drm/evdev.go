//go:build linux && !android

package drm

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

const (
	inputDir  = "/dev/input"
	udevDir   = "/run/udev/data"
	clockMono = 1 // CLOCK_MONOTONIC
)

// The ioctls of linux/input.h.
func evdevRead(nr uintptr, size int) uintptr { return ioc(iocRead, 'E', nr, uintptr(size)) }

func eviocgname(n int) uintptr    { return evdevRead(0x06, n) }
func eviocgprop(n int) uintptr    { return evdevRead(0x09, n) }
func eviocgmtslots(n int) uintptr { return evdevRead(0x0a, n) }
func eviocgkey(n int) uintptr     { return evdevRead(0x18, n) }
func eviocgbit(ev, n int) uintptr { return evdevRead(0x20+uintptr(ev), n) }
func eviocgabs(code uint16) uintptr {
	return evdevRead(0x40+uintptr(code), int(unsafe.Sizeof(absInfo{})))
}

const (
	eviocgrab     = uintptr(iocWrite<<30 | 4<<16 | 'E'<<8 | 0x90)
	eviocsclockid = uintptr(iocWrite<<30 | 4<<16 | 'E'<<8 | 0xa0)
)

// evdevFile is the state of an open device.
type evdevFile struct{ fd int }

func (f evdevFile) read(request uintptr, b []byte) error {
	return Ioctl(f.fd, request, unsafe.Pointer(&b[0]))
}

func (f evdevFile) bits(request func(n int) uintptr, n int) bitset {
	b := make(bitset, n)
	if f.read(request(n), b) != nil {
		clear(b)
	}
	return b
}

func (f evdevFile) capabilities() evCaps {
	of := func(ev, n int) bitset {
		return f.bits(func(n int) uintptr { return eviocgbit(ev, n) }, n)
	}
	return evCaps{ev: of(0, 4), key: of(evKey, keyBytes), rel: of(evRel, 2), abs: of(evAbs, 8), prop: f.bits(eviocgprop, 4)}
}

func (f evdevFile) absState(code uint16) (absInfo, error) {
	var a absInfo
	err := Ioctl(f.fd, eviocgabs(code), unsafe.Pointer(&a))
	return a, err
}

func (f evdevFile) mtSlots(code uint16, n int) ([]int32, error) {
	// The request is the code, followed by room for a value per slot.
	b := make([]int32, n+1)
	b[0] = int32(code)
	err := Ioctl(f.fd, eviocgmtslots(4*len(b)), unsafe.Pointer(&b[0]))
	return b[1:], err
}

func (f evdevFile) keyState() (bitset, error) {
	b := make(bitset, keyBytes)
	err := f.read(eviocgkey(len(b)), b)
	return b, err
}

type evDevice struct {
	evdevFile
	path    string
	decoder *decoder
}

// evdevSource reads the kernel's input devices, without udev or libinput.
type evdevSource struct {
	dir, udev string
	cal       [6]float64
	grab      bool
	// epfd gathers the devices and ino, which tells of those plugged in.
	epfd, ino int
	devices   map[int]*evDevice // by file descriptor
	ids       int
	denied    bool
}

func newEvdevSource(dir, udev string, cal [6]float64) (*evdevSource, error) {
	s := &evdevSource{dir: dir, udev: udev, cal: cal, ino: -1, devices: map[int]*evDevice{}}
	var err error
	if s.epfd, err = syscall.EpollCreate1(syscall.EPOLL_CLOEXEC); err != nil {
		return nil, fmt.Errorf("mygo: cannot watch input: %w", err)
	}
	if s.ino, err = WatchInput(s.epfd, dir); err != nil {
		log.Printf("mygo: input devices plugged in later are not seen: %v", err)
	}
	paths, _ := filepath.Glob(filepath.Join(dir, "event*"))
	for _, p := range paths {
		s.open(p)
	}
	return s, nil
}

// checkInput fails when there are input devices and the app may read none.
func checkInput(dir string) error {
	paths, _ := filepath.Glob(filepath.Join(dir, "event*"))
	var denied error
	for _, p := range paths {
		fd, err := syscall.Open(p, syscall.O_RDONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
		if err == nil {
			syscall.Close(fd)
			return nil
		}
		if errors.Is(err, fs.ErrPermission) {
			denied = fmt.Errorf("%s: %w", p, err)
		}
	}
	if denied != nil {
		return fmt.Errorf("mygo: cannot read the input devices; add the user to the input group: %w", denied)
	}
	return nil
}

func (s *evdevSource) FD() int { return s.epfd }

// open adds the device at path, unless it is open or of no use.
func (s *evdevSource) open(path string) {
	for _, d := range s.devices {
		if d.path == path {
			return
		}
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		// A new device may get its permissions a moment later (IN_ATTRIB).
		if errors.Is(err, fs.ErrPermission) && !s.denied {
			s.denied = true
			log.Printf("mygo: cannot read %s: %v", path, err)
		}
		return
	}
	f := evdevFile{fd}
	caps := f.capabilities()
	cfg := decoderConfig{class: classify(caps)}
	if cfg.class == 0 {
		syscall.Close(fd)
		return
	}
	clock := int32(clockMono)
	if err := Ioctl(fd, eviocsclockid, unsafe.Pointer(&clock)); err != nil {
		log.Printf("mygo: %s keeps the wall clock: %v", path, err)
	}
	s.describe(&cfg, f, caps)
	d := &evDevice{evdevFile: f, path: path}
	d.decoder = newDecoder(cfg, f, &s.ids)
	d.decoder.prime()
	if err := EpollAdd(s.epfd, fd); err != nil {
		log.Printf("mygo: cannot watch %s: %v", path, err)
		syscall.Close(fd)
		return
	}
	s.devices[fd] = d
	s.grabDevice(d)
}

// describe fills in what the decoder needs of a device.
func (s *evdevSource) describe(cfg *decoderConfig, f evdevFile, caps evCaps) {
	cfg.hiResWheel, cfg.hiResHWheel = caps.rel.has(relWheelHiRes), caps.rel.has(relHWheelHiRes)
	if cfg.class&(classTouch|classPointerAbs) == 0 {
		return
	}
	x, y := uint16(absX), uint16(absY)
	if cfg.class&classTouch != 0 && caps.abs.has(absMTSlot) && caps.abs.has(absMTPositionX) {
		if a, err := f.absState(absMTSlot); err == nil {
			cfg.slots = int(a.Maximum) + 1
			x, y = absMTPositionX, absMTPositionY
		}
	}
	cfg.x, _ = f.absState(x)
	cfg.y, _ = f.absState(y)
	if cfg.class&classTouch == 0 {
		return
	}
	if cfg.calibration = s.cal; cfg.calibration != ([6]float64{}) {
		return
	}
	var st syscall.Stat_t
	if syscall.Fstat(f.fd, &st) != nil {
		return
	}
	major, minor := deviceNumbers(uint64(st.Rdev))
	record, err := os.ReadFile(filepath.Join(s.udev, fmt.Sprintf("c%d:%d", major, minor)))
	if err == nil {
		cfg.calibration, _ = parseCalibration(string(record))
	}
}

// deviceNumbers splits a device number as the C library's major and minor.
func deviceNumbers(dev uint64) (major, minor uint64) {
	return dev>>8&0xfff | dev>>32&^0xfff, dev&0xff | dev>>12&^0xff
}

func (s *evdevSource) grabDevice(d *evDevice) {
	if !s.grab || d.decoder.class&classKeyboard == 0 {
		return
	}
	if err := ioctlInt(d.fd, eviocgrab, 1); err != nil {
		log.Printf("mygo: cannot grab %s: %v", d.path, err)
	}
}

// GrabKeyboards keeps the keyboards from the rest of the system.
func (s *evdevSource) GrabKeyboards() {
	s.grab = true
	for _, d := range s.devices {
		s.grabDevice(d)
	}
}

func (s *evdevSource) remove(d *evDevice, emit func(RawEvent)) {
	d.decoder.release(Monotonic(), emit)
	delete(s.devices, d.fd)
	syscall.Close(d.fd) // which takes it out of the epoll and lets go of it
}

func (s *evdevSource) Dispatch(emit func(RawEvent)) error {
	var ready [16]syscall.EpollEvent
	n, err := syscall.EpollWait(s.epfd, ready[:], 0)
	if err != nil {
		if err == syscall.EINTR {
			return nil // epfd stays readable
		}
		return err
	}
	for _, e := range ready[:n] {
		fd := int(e.Fd)
		if fd == s.ino {
			s.hotplug(emit)
		} else if d := s.devices[fd]; d != nil {
			s.read(d, emit)
		}
	}
	return nil
}

func (s *evdevSource) read(d *evDevice, emit func(RawEvent)) {
	var events [64]inputEvent
	size := int(unsafe.Sizeof(events[0]))
	buf := unsafe.Slice((*byte)(unsafe.Pointer(&events[0])), len(events)*size)
	for {
		n, err := syscall.Read(d.fd, buf)
		switch {
		case err == syscall.EINTR:
			continue
		case err == syscall.EAGAIN:
			return
		case err != nil || n <= 0:
			if err != nil && err != syscall.ENODEV {
				log.Printf("mygo: cannot read %s: %v", d.path, err)
			}
			s.remove(d, emit)
			return
		}
		for _, e := range events[:n/size] {
			d.decoder.handle(e, emit)
		}
	}
}

func (s *evdevSource) hotplug(emit func(RawEvent)) {
	ReadHotplug(s.ino, s.dir, s.open, func(path string) {
		for _, d := range s.devices {
			if d.path == path {
				s.remove(d, emit)
			}
		}
	})
}

func (s *evdevSource) Close() {
	for _, d := range s.devices {
		syscall.Close(d.fd)
	}
	clear(s.devices)
	if s.ino >= 0 {
		syscall.Close(s.ino)
	}
	syscall.Close(s.epfd)
}
