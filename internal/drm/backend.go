//go:build linux && !android

// Package drm is the backend that draws windows of native UI straight onto a
// display with Linux's DRM/KMS and reads input from its devices, without a
// display server, a toolkit or any shared library. Every window fills the
// display; the one on top shows and has the input.
package drm

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/egoist/mygo/internal/platform"
)

var (
	errNotInitialized = errors.New("mygo: the DRM backend is not initialized")
	errNoPages        = errors.New("mygo: web pages need a display server; DRM backend supports WindowOptions.Content only")
)

var platformFrame = platform.SurfaceEvent{Kind: platform.SurfaceFrame}

// system is the machine the backend runs on; tests use a fake one.
type system interface {
	cards() ([]string, error)
	openCard(path string) (card, error)
	// console returns nil for a process on no virtual terminal.
	console() (terminal, error)
	checkInput() error
	// openInput opens the input, keeping the keyboards to the app with grab.
	openInput(cfg platform.LinuxDisplay, grab bool) (InputSource, error)
	getenv(name string) string
}

type linuxSystem struct{ drivers Drivers }

// cards lists the primary nodes, card0 before card10.
func (linuxSystem) cards() ([]string, error) {
	paths, err := filepath.Glob("/dev/dri/card*")
	number := func(p string) int {
		n, _ := strconv.Atoi(filepath.Base(p)[len("card"):])
		return n
	}
	slices.SortFunc(paths, func(a, b string) int { return number(a) - number(b) })
	return paths, err
}

func (linuxSystem) openCard(path string) (card, error) {
	c, err := openKMSCard(path)
	if err != nil {
		return nil, err
	}
	return c, nil
}

func (linuxSystem) console() (terminal, error) { return detectConsole() }
func (linuxSystem) checkInput() error          { return checkInput(inputDir) }
func (linuxSystem) getenv(name string) string  { return os.Getenv(name) }

func (s linuxSystem) openInput(cfg platform.LinuxDisplay, grab bool) (InputSource, error) {
	var src InputSource
	if open := s.drivers.Libinput; open != nil && cfg.Input != platform.LinuxInputEvdev {
		forced := cfg.Input == platform.LinuxInputLibinput
		in, err := open(cfg.TouchCalibration, forced)
		switch {
		case err == nil:
			src = in
		case forced:
			return nil, fmt.Errorf("mygo: libinput: %w", err)
		default:
			log.Printf("mygo: reading input without libinput: %v", err)
		}
	}
	if src == nil {
		in, err := newEvdevSource(inputDir, udevDir, cfg.TouchCalibration)
		if err != nil {
			return nil, err
		}
		src = in
	}
	if grab {
		src.GrabKeyboards()
	}
	return src, nil
}

// Backend implements platform.Backend. Its methods run on the main thread
// but those that say otherwise.
type Backend struct {
	drivers Drivers
	sys     system
	h       platform.AppHandler
	cfg     platform.LinuxDisplay
	now     func() time.Time

	card     card
	cardPath string
	sel      selection
	geom     geometry
	scale    float64
	term     terminal // nil on no virtual terminal
	exitMu   sync.Mutex

	// Set while a window is open and the display taken.
	out       *output
	input     InputSource
	seat      *seat
	suspended bool // another virtual terminal shows

	// windows is the stack, the topmost last, and top the one shown.
	windows        []*window
	top            *window
	inFrame        bool
	frameQueued    bool
	pointerVisible bool

	epfd, wake   int
	setupErr     error
	queue        []queueItem
	queueHead    int
	dispatchSrc  InputSource
	dispatchEmit func(RawEvent)
	signaled     atomic.Bool
	quit         atomic.Bool
	mu           sync.Mutex // guards vtRequests
	vtRequests   []bool

	themeSource string
	clipboard   clipboardData
}

// New returns the backend with the optional drivers of the build.
func New(d Drivers) *Backend { return newBackend(d, linuxSystem{d}) }

func newBackend(d Drivers, sys system) *Backend {
	b := &Backend{drivers: d, sys: sys, now: time.Now, epfd: -1, wake: -1}
	b.dispatchEmit = func(e RawEvent) {
		b.postItem(queueItem{kind: itemInput, src: b.dispatchSrc, raw: e})
	}
	// Made here, so that Signal and Wake work before Init.
	var err error
	if b.wake, err = eventfd(); err == nil {
		if b.epfd, err = syscall.EpollCreate1(syscall.EPOLL_CLOEXEC); err == nil {
			err = EpollAdd(b.epfd, b.wake)
		}
	}
	b.setupErr = err
	return b
}

// close frees what tests make anew for every case; the app's backend lives
// as long as its process.
func (b *Backend) close() {
	b.releaseDisplay()
	syscall.Close(b.epfd)
	syscall.Close(b.wake)
}

// Name identifies the backend.
func (b *Backend) Name() string { return "linux/drm" }

// IsMainThread reports whether the caller runs on the thread the process
// started with, to which package mygo locks the main goroutine. It is safe
// from any goroutine.
func (b *Backend) IsMainThread() bool { return syscall.Gettid() == syscall.Getpid() }

// Init finds the display and takes it, so that an app that cannot draw fails
// in App.Run rather than at its first window.
func (b *Backend) Init(h platform.AppHandler, opts platform.AppOptions) error {
	b.h = h
	if b.setupErr != nil {
		return fmt.Errorf("mygo: cannot make the event loop: %w", b.setupErr)
	}
	cfg, err := opts.LinuxDisplay.WithEnv(b.sys.getenv)
	if err != nil {
		return err
	}
	switch {
	case cfg.Backend == platform.LinuxGTK:
		return errors.New("mygo: the GTK backend is not in this build")
	case cfg.Input == platform.LinuxInputLibinput && b.drivers.Libinput == nil:
		return errors.New("mygo: libinput is not in this build; use evdev input")
	case cfg.GPU && b.drivers.GPU == nil:
		log.Print("mygo: the GPU driver is not in this build; drawing on the CPU")
		cfg.GPU = false
	}
	if b.term, err = b.sys.console(); err != nil {
		log.Printf("mygo: cannot tell the virtual terminal: %v", err)
		b.term = nil
	}
	c, path, sel, err := openOutput(b.sys, cfg, !cfg.GPU)
	if err != nil {
		return err
	}
	if c, err = b.takeMaster(c, path); err == nil {
		err = b.sys.checkInput()
	}
	if err == nil {
		err = EpollAdd(b.epfd, c.FD())
	}
	if err != nil {
		c.Close()
		return err
	}
	b.cfg, b.card, b.cardPath, b.sel = cfg, c, path, sel
	b.geom = geometry{panelW: int(sel.mode.Hdisplay), panelH: int(sel.mode.Vdisplay), rot: cfg.Rotation}
	b.scale = outputScale(cfg.ScaleFactor, sel.connector.typ, sel.connector.mmWidth, sel.connector.mmHeight, b.geom.panelW, b.geom.panelH)
	return nil
}

// takeMaster makes the app the one that sets the display's mode.
func (b *Backend) takeMaster(c card, path string) (card, error) {
	err := c.SetMaster()
	if err != nil && b.term != nil {
		// A display server on the terminal shown lets go when it is
		// switched away from. Reopen the card afterwards: Linux's
		// drm_master_check_perm denies SET_MASTER on an fd opened while
		// another process held master, whereas a fresh open on the active
		// VT acquires master directly.
		if active, _ := b.term.Active(); !active && b.activate() == nil {
			if path != "" {
				if reopened, openErr := b.sys.openCard(path); openErr == nil {
					c.Close()
					c = reopened
				}
			}
			err = c.SetMaster()
		}
	}
	switch {
	case err == nil:
		return c, nil
	case errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.EBUSY):
		return c, fmt.Errorf("mygo: cannot take the display: a compositor or display server holds it (stop it, or run the app on a free virtual terminal): %w", err)
	}
	return c, fmt.Errorf("mygo: cannot take the display: %w", err)
}

// activate switches to the app's terminal.
func (b *Backend) activate() error {
	if err := b.term.Activate(b.term.Number()); err != nil {
		return err
	}
	return b.term.WaitActive()
}

// acquireDisplay takes the terminal, the display and the input, for the
// first window.
func (b *Backend) acquireDisplay() error {
	if b.out != nil {
		return nil
	}
	if b.term != nil {
		if active, err := b.term.Active(); err == nil && !active {
			if err := b.activate(); err != nil {
				return fmt.Errorf("mygo: cannot switch to virtual terminal %d: %w", b.term.Number(), err)
			}
		}
	}
	var gpu func() (Presenter, error)
	if b.cfg.GPU && b.drivers.GPU != nil {
		gpu = func() (Presenter, error) {
			return b.drivers.GPU(b.card.FD(), b.geom.panelW, b.geom.panelH, b.geom.rot)
		}
	}
	out := newOutput(b.card, b.sel, b.geom, gpu, b.now)
	err := out.acquire()
	if err == nil && b.term != nil {
		err = b.term.Graphics(b.vtSignal)
	}
	if err != nil {
		out.release()
		return fmt.Errorf("mygo: cannot take the display: %w", err)
	}
	b.out, b.suspended, b.pointerVisible = out, false, false
	b.seat = newSeat(seatHost{
		now:    b.now,
		emit:   func(e platform.SurfaceEvent) bool { return b.top != nil && b.top.send(e) },
		view:   func() (geometry, float64) { return b.geom, b.scale },
		cursor: b.pointer,
	})
	if b.term != nil {
		b.seat.switchVT = func(n int) {
			if err := b.term.Activate(n); err != nil {
				log.Printf("mygo: cannot switch to virtual terminal %d: %v", n, err)
			}
		}
	}
	if err := b.openInput(); err != nil {
		if b.cfg.Input != platform.LinuxInputAuto {
			b.releaseDisplay()
			return err
		}
		log.Printf("mygo: no input: %v", err)
		if b.term != nil {
			_ = b.term.RestoreKeyboard()
		}
	}
	return nil
}

func (b *Backend) openInput() error {
	src, err := b.sys.openInput(b.cfg, b.term == nil)
	if err == nil {
		if err = EpollAdd(b.epfd, src.FD()); err != nil {
			src.Close()
		}
	}
	if err != nil {
		return err
	}
	b.input = src
	return nil
}

func (b *Backend) closeInput() {
	if b.input != nil {
		epollRemove(b.epfd, b.input.FD())
		b.input.Close()
		b.input = nil
	}
}

// Exiting restores the display and virtual terminal before App.Exit calls
// os.Exit, even when called from a handler inside a frame.
func (b *Backend) Exiting() { b.releaseDisplay() }

// RestoreForExit restores the virtual terminal and drops DRM master from any
// goroutine before an immediate signal exit (second SIGINT/SIGTERM, SIGHUP).
func (b *Backend) RestoreForExit() {
	b.exitMu.Lock()
	defer b.exitMu.Unlock()
	if b.term != nil {
		_ = b.term.Restore()
	}
	if b.card != nil {
		_ = b.card.DropMaster()
	}
}

// renew forces a static native UI window to repaint on the next frame (and
// re-acquire any GPU renderer) after display ownership or mode recovery.
func (b *Backend) renew(w *window) {
	if w == nil || w.closed {
		return
	}
	w.requested = true
	w.send(platform.SurfaceEvent{Kind: platform.SurfaceRenew})
}

// releaseDisplay puts the display and the terminal back as they were.
func (b *Backend) releaseDisplay() {
	if b.out == nil {
		return
	}
	b.closeInput()
	out := b.out
	b.out, b.seat, b.suspended = nil, nil, false
	out.release()
	if b.term != nil {
		if err := b.term.Restore(); err != nil {
			log.Printf("mygo: cannot restore the virtual terminal: %v", err)
		}
	}
}

// vtRelease gives the display to the terminal the kernel switches to.
func (b *Backend) vtRelease() {
	if b.out != nil && !b.suspended {
		b.suspended = true
		if b.seat != nil {
			b.seat.reset()
		}
		if w := b.top; w != nil && !w.closed {
			w.send(platform.SurfaceEvent{Kind: platform.SurfaceBlur})
			w.send(platform.SurfaceEvent{Kind: platform.SurfaceHidden})
		}
		b.closeInput()
		// A handler run during reset, blur, or hide may have closed the last
		// window and released the display.
		if b.out != nil {
			b.out.suspend()
		}
	}
	// The switch waits for this, whatever the app holds.
	if err := b.term.AckRelease(); err != nil {
		log.Printf("mygo: cannot release the virtual terminal: %v", err)
	}
}

// vtAcquire takes the display back.
func (b *Backend) vtAcquire() {
	if err := b.term.AckAcquire(); err != nil {
		log.Printf("mygo: cannot take the virtual terminal: %v", err)
	}
	if b.out == nil || !b.suspended {
		return
	}
	b.suspended = false
	if err := b.out.resume(); err != nil {
		log.Printf("mygo: cannot take the display back yet: %v", err)
	}
	if err := b.openInput(); err != nil {
		log.Printf("mygo: no input: %v", err)
		if b.term != nil {
			_ = b.term.RestoreKeyboard()
		}
	}
	if w := b.top; w != nil && !w.closed {
		w.requested = true
		w.send(platform.SurfaceEvent{Kind: platform.SurfaceRenew})
		w.send(platform.SurfaceEvent{Kind: platform.SurfaceFocus})
		w.send(platform.SurfaceEvent{Kind: platform.SurfaceShown})
	}
}

// pointer follows the seat's pointer with the hardware cursor.
func (b *Backend) pointer(x, y float64, visible bool) {
	b.pointerVisible = visible
	if b.out == nil {
		return
	}
	if !visible || b.top == nil || b.top.cursor == platform.CursorNone {
		b.out.hideCursor()
		return
	}
	b.out.showCursor(int(math.Floor(x*b.scale)), int(math.Floor(y*b.scale)))
}

// restack shows the topmost visible window (preferring AlwaysOnTop windows)
// and gives it the input. When no window is visible, the display is blanked.
func (b *Backend) restack() {
	var top *window
	for _, wantTop := range []bool{true, false} {
		for _, w := range slices.Backward(b.windows) {
			if w.visible && !w.minimized && w.alwaysOnTop == wantTop {
				top = w
				break
			}
		}
		if top != nil {
			break
		}
	}
	old := b.top
	if top == old {
		return
	}
	var releases []platform.SurfaceEvent
	if b.seat != nil {
		releases = b.seat.releaseAll()
	}
	b.top = top
	if b.out != nil && b.out.p != nil {
		b.out.p.MarkAllStale()
	}
	if top != nil {
		top.requested = true
	} else if b.out != nil {
		b.out.blankPending = true
		b.out.hideCursor()
	}
	// The windows are told from the loop, not from within the call that
	// changed the stack, which may come from their own handlers.
	b.post(func() {
		if old != nil && !old.closed {
			for _, e := range releases {
				old.send(e)
			}
			old.send(platform.SurfaceEvent{Kind: platform.SurfaceBlur})
			old.h.Blurred()
		}
		if top == nil || top.closed || b.top != top {
			return
		}
		top.h.Focused()
		if top.wasShown {
			top.send(platform.SurfaceEvent{Kind: platform.SurfaceRenew})
			top.send(platform.SurfaceEvent{Kind: platform.SurfaceShown})
		} else {
			top.wasShown = true
			top.send(platform.SurfaceEvent{Kind: platform.SurfaceResize})
		}
		top.send(platform.SurfaceEvent{Kind: platform.SurfaceFocus})
		if b.pointerVisible && b.seat != nil {
			b.pointer(b.seat.x, b.seat.y, true)
		}
	})
}
