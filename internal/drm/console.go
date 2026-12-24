//go:build linux && !android

package drm

import (
	"bytes"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

// The ioctls of linux/kd.h and linux/vt.h.
const (
	kdSetMode  = 0x4b3a
	kdGetMode  = 0x4b3b
	kdGetKbd   = 0x4b44
	kdSetKbd   = 0x4b45
	kdText     = 0
	kdGraphics = 1
	kUnicode   = 3
	kOff       = 4

	vtGetMode    = 0x5601
	vtSetMode    = 0x5602
	vtGetState   = 0x5603
	vtRelDisp    = 0x5605
	vtActivate   = 0x5606
	vtWaitActive = 0x5607
	vtAuto       = 0
	vtProcess    = 1
	vtAckAcquire = 2
)

// The kernel signals a process to give up its terminal and to take it back
// with these: SIGRTMIN+1 and +2, past the ones C libraries keep.
const (
	releaseSignal = syscall.Signal(35)
	acquireSignal = syscall.Signal(36)
)

type vtMode struct {
	Mode, Waitv           uint8
	Relsig, Acqsig, Frsig int16
}

type vtStat struct{ Active, Signal, State uint16 }

// terminal is the virtual terminal the app runs on; tests use a fake one.
type terminal interface {
	Number() int
	// Active reports whether the terminal is the one shown.
	Active() (bool, error)
	Activate(n int) error
	// WaitActive waits until this terminal is shown.
	WaitActive() error
	// Graphics takes the screen and the keyboard from the console. notify
	// is called, from any goroutine, to give the display up (true) and to
	// take it back.
	Graphics(notify func(release bool)) error
	// RestoreKeyboard restores the console keyboard mode while staying in
	// graphics mode (for example when no input device can be opened).
	RestoreKeyboard() error
	// Restore gives the console its screen and keyboard back. It must be
	// safe to call from any goroutine and idempotent.
	Restore() error
	AckRelease() error
	AckAcquire() error
}

type vtConsole struct {
	mu       sync.Mutex
	fd, num  int
	kbdMode  int32
	graphics bool
	signals  chan os.Signal
}

// detectConsole returns the virtual terminal of standard input or of the
// controlling terminal, nil for a process on none, as one in a terminal
// emulator or an SSH session. It never looks at /dev/tty0, which is whatever
// terminal is shown.
func detectConsole() (terminal, error) {
	var st syscall.Stat_t
	if syscall.Fstat(0, &st) == nil {
		if n := terminalNumber(uint64(st.Rdev)); n > 0 && isConsole(0) {
			return &vtConsole{fd: 0, num: n}, nil
		}
	}
	stat, err := os.ReadFile("/proc/self/stat")
	if err != nil {
		return nil, err
	}
	// The seventh field is the controlling terminal; the second, the name
	// of the program, may hold spaces and parentheses.
	fields := strings.Fields(string(stat[bytes.LastIndexByte(stat, ')')+1:]))
	if len(fields) < 5 {
		return nil, nil
	}
	dev, err := strconv.ParseInt(fields[4], 10, 64)
	if err != nil {
		return nil, err
	}
	n := terminalNumber(uint64(dev))
	if n == 0 {
		return nil, nil
	}
	fd, err := syscall.Open("/dev/tty", syscall.O_RDWR|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	if !isConsole(fd) {
		syscall.Close(fd)
		return nil, nil
	}
	// Keep fd open for the life of the process so closing the last window
	// and opening another later can re-enter graphics mode.
	return &vtConsole{fd: fd, num: n}, nil
}

// terminalNumber is the number of the virtual terminal a device is, 0 for
// other devices.
func terminalNumber(dev uint64) int {
	if major, minor := deviceNumbers(dev); major == 4 && minor >= 1 && minor <= 63 {
		return int(minor)
	}
	return 0
}

func isConsole(fd int) bool {
	var mode int32
	return Ioctl(fd, kdGetMode, unsafe.Pointer(&mode)) == nil
}

func (c *vtConsole) Number() int { return c.num }

func (c *vtConsole) Active() (bool, error) {
	var s vtStat
	err := Ioctl(c.fd, vtGetState, unsafe.Pointer(&s))
	return int(s.Active) == c.num, err
}

func (c *vtConsole) Activate(n int) error { return ioctlInt(c.fd, vtActivate, uintptr(n)) }
func (c *vtConsole) WaitActive() error    { return ioctlInt(c.fd, vtWaitActive, uintptr(c.num)) }

func (c *vtConsole) Graphics(notify func(release bool)) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := Ioctl(c.fd, kdGetKbd, unsafe.Pointer(&c.kbdMode)); err != nil {
		return err
	}
	if c.kbdMode == kOff {
		c.kbdMode = kUnicode // left so by a process that did not restore it
	}
	// The signals go through os/signal: a signalfd gets none of them, as
	// the runtime's threads do not block them.
	signals := make(chan os.Signal, 8)
	signal.Notify(signals, releaseSignal, acquireSignal)
	c.signals, c.graphics = signals, true
	go func() {
		for s := range signals {
			notify(s == releaseSignal)
		}
	}()
	mode := vtMode{Mode: vtProcess, Relsig: int16(releaseSignal), Acqsig: int16(acquireSignal)}
	err := Ioctl(c.fd, vtSetMode, unsafe.Pointer(&mode))
	if err == nil {
		err = ioctlInt(c.fd, kdSetMode, kdGraphics)
	}
	if err == nil {
		err = ioctlInt(c.fd, kdSetKbd, kOff)
	}
	if err != nil {
		c.restoreLocked()
	}
	return err
}

func (c *vtConsole) RestoreKeyboard() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.graphics {
		return nil
	}
	return ioctlInt(c.fd, kdSetKbd, uintptr(c.kbdMode))
}

func (c *vtConsole) Restore() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.restoreLocked()
}

func (c *vtConsole) restoreLocked() error {
	if !c.graphics {
		return nil
	}
	c.graphics = false
	first := ioctlInt(c.fd, kdSetMode, kdText)
	if err := ioctlInt(c.fd, kdSetKbd, uintptr(c.kbdMode)); first == nil {
		first = err
	}
	mode := vtMode{Mode: vtAuto}
	if err := Ioctl(c.fd, vtSetMode, unsafe.Pointer(&mode)); first == nil {
		first = err
	}
	signal.Stop(c.signals)
	close(c.signals)
	c.signals = nil
	return first
}

func (c *vtConsole) AckRelease() error { return ioctlInt(c.fd, vtRelDisp, 1) }
func (c *vtConsole) AckAcquire() error { return ioctlInt(c.fd, vtRelDisp, vtAckAcquire) }
