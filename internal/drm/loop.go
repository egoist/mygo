//go:build linux && !android

package drm

import (
	"encoding/binary"
	"log"
	"syscall"
	"time"
	"unsafe"
)

// The event loop waits with epoll for the flips of the display, the input
// devices and an eventfd that other goroutines write. What it finds goes
// into one queue, run an item at a time, so that a loop run while an item
// waits (Step, within a handler) goes on in order.

func eventfd() (int, error) {
	fd, _, errno := syscall.Syscall(syscall.SYS_EVENTFD2, 0, uintptr(syscall.O_CLOEXEC|syscall.O_NONBLOCK), 0)
	if errno != 0 {
		return -1, errno
	}
	return int(fd), nil
}

func signalFD(fd int) {
	var one [8]byte
	binary.NativeEndian.PutUint64(one[:], 1)
	// It fails only when the counter is full: the loop wakes anyway.
	_, _ = syscall.Write(fd, one[:])
}

func drainFD(fd int) {
	var b [8]byte
	_, _ = syscall.Read(fd, b[:])
}

func EpollAdd(epfd, fd int) error {
	ev := syscall.EpollEvent{Events: syscall.EPOLLIN, Fd: int32(fd)}
	return syscall.EpollCtl(epfd, syscall.EPOLL_CTL_ADD, fd, &ev)
}

func epollRemove(epfd, fd int) {
	var ev syscall.EpollEvent
	_ = syscall.EpollCtl(epfd, syscall.EPOLL_CTL_DEL, fd, &ev)
}

// Monotonic is the time of the clock input events carry.
func Monotonic() time.Duration {
	var ts syscall.Timespec
	_, _, errno := syscall.Syscall(syscall.SYS_CLOCK_GETTIME, clockMono, uintptr(unsafe.Pointer(&ts)), 0)
	if errno != 0 {
		return 0
	}
	return time.Duration(ts.Nano())
}

type queueKind uint8

const (
	itemFunc queueKind = iota
	itemFlip
	itemInput
	itemFrame
	itemTick
	itemDispatch
	itemVTRelease
	itemVTAcquire
)

// queueItem avoids allocating per-event closures on the main event loop.
type queueItem struct {
	kind queueKind
	fn   func()
	flip uint64
	src  InputSource
	raw  RawEvent
}

// post queues fn for the loop. Main thread only.
func (b *Backend) post(fn func()) { b.queue = append(b.queue, queueItem{kind: itemFunc, fn: fn}) }

func (b *Backend) postItem(it queueItem) { b.queue = append(b.queue, it) }

// Signal is safe from any goroutine.
func (b *Backend) Signal() {
	if b.signaled.CompareAndSwap(false, true) {
		signalFD(b.wake)
	}
}

// Wake is safe from any goroutine.
func (b *Backend) Wake() { signalFD(b.wake) }

func (b *Backend) Quit() {
	b.quit.Store(true)
	b.Wake()
}

// vtSignal tells the loop of a request of the kernel's, from any goroutine.
func (b *Backend) vtSignal(release bool) {
	b.mu.Lock()
	b.vtRequests = append(b.vtRequests, release)
	b.mu.Unlock()
	signalFD(b.wake)
}

// Run runs the loop until Quit. The display is put back as it was when it
// returns, also by a panic.
func (b *Backend) Run() error {
	if b.card == nil {
		return errNotInitialized
	}
	defer b.releaseDisplay()
	b.post(b.h.Ready)
	for !b.quit.Load() {
		b.iterate()
	}
	return nil
}

// Step runs one item of the queue, or waits for something to happen.
func (b *Backend) Step() { b.iterate() }

func (b *Backend) iterate() {
	if !b.runNext() {
		b.poll()
		b.runNext()
	}
}

func (b *Backend) runNext() bool {
	if b.queueHead >= len(b.queue) {
		return false
	}
	it := b.queue[b.queueHead]
	b.queue[b.queueHead] = queueItem{}
	b.queueHead++
	if b.queueHead == len(b.queue) {
		b.queue = b.queue[:0]
		b.queueHead = 0
	}
	switch it.kind {
	case itemFunc:
		it.fn()
	case itemFlip:
		if b.out != nil {
			b.out.flipped(it.flip)
		}
	case itemInput:
		// Events of devices given up since are dropped.
		if b.input == it.src && b.seat != nil {
			b.seat.handle(it.raw)
		}
	case itemFrame:
		b.frame()
	case itemTick:
		b.tick()
	case itemDispatch:
		if b.h != nil {
			b.h.Dispatch()
		}
	case itemVTRelease:
		b.vtRelease()
	case itemVTAcquire:
		b.vtAcquire()
	}
	return true
}

// frameWanted reports whether a frame or blank waits to be drawn, but for its time.
func (b *Backend) frameWanted() bool {
	if b.inFrame || b.frameQueued || b.out == nil || !b.out.active || b.out.flipPending {
		return false
	}
	return b.top != nil && b.top.requested || b.top == nil && b.out.blankPending
}

// timeout is how long, in milliseconds, the loop may sleep: until a key
// repeats, a flip is overdue or a frame's time comes; -1 for no limit.
func (b *Backend) timeout() int {
	var next time.Time
	soonest := func(t time.Time) {
		if next.IsZero() || t.Before(next) {
			next = t
		}
	}
	if b.seat != nil {
		if t, ok := b.seat.deadline(); ok {
			soonest(t)
		}
	}
	if o := b.out; o != nil {
		if t, ok := o.deadline(); ok && (o.flipPending || b.frameWanted()) {
			soonest(t)
		}
	}
	if b.frameWanted() && b.out.ready(b.now()) {
		return 0
	}
	if next.IsZero() {
		return -1
	}
	// Rounded up, not to spin until the time comes.
	return int((max(next.Sub(b.now()), 0) + time.Millisecond - 1) / time.Millisecond)
}

// poll waits for events and queues what they ask for.
func (b *Backend) poll() {
	var ready [16]syscall.EpollEvent
	var n int
	for {
		var err error
		if n, err = syscall.EpollWait(b.epfd, ready[:], b.timeout()); err == nil {
			break
		}
		if err != syscall.EINTR {
			log.Printf("mygo: cannot wait for events: %v", err)
			time.Sleep(10 * time.Millisecond)
			n = 0
			break
		}
	}
	for _, e := range ready[:n] {
		switch fd := int(e.Fd); {
		case fd == b.wake:
			drainFD(fd)
		case b.card != nil && fd == b.card.FD():
			b.readFlips()
		case b.input != nil && fd == b.input.FD():
			b.readInput()
		}
	}

	b.mu.Lock()
	requests := b.vtRequests
	b.vtRequests = nil
	b.mu.Unlock()
	for _, release := range requests {
		if release {
			b.postItem(queueItem{kind: itemVTRelease})
		} else {
			b.postItem(queueItem{kind: itemVTAcquire})
		}
	}
	if b.signaled.Swap(false) && b.h != nil {
		b.postItem(queueItem{kind: itemDispatch})
	}
	now := b.now()
	if b.seat != nil {
		if t, ok := b.seat.deadline(); ok && !now.Before(t) {
			b.postItem(queueItem{kind: itemTick})
		}
	}
	if o := b.out; o != nil && o.checkWatchdog() && b.top != nil {
		b.top.requested = true
		b.post(func() { b.renew(b.top) })
	}
	if b.frameWanted() && b.out.ready(now) {
		b.frameQueued = true
		b.postItem(queueItem{kind: itemFrame})
	}
}

func (b *Backend) readFlips() {
	flips, err := b.card.FlipEvents()
	if err != nil {
		log.Printf("mygo: cannot read the display's events: %v", err)
		epollRemove(b.epfd, b.card.FD()) // the watchdog paces from now on
	}
	for _, flip := range flips {
		b.postItem(queueItem{kind: itemFlip, flip: flip})
	}
}

func (b *Backend) readInput() {
	src := b.input
	b.dispatchSrc = src
	err := src.Dispatch(b.dispatchEmit)
	b.dispatchSrc = nil
	if err != nil {
		log.Printf("mygo: input stopped: %v", err)
		b.closeInput()
		if b.seat != nil {
			b.seat.reset()
		}
		if b.term != nil {
			_ = b.term.RestoreKeyboard()
		}
	}
}

func (b *Backend) tick() {
	if b.seat != nil {
		b.seat.tick()
	}
}

// frame has the window on top draw a frame, or blanks the screen when no
// window is visible.
func (b *Backend) frame() {
	b.frameQueued = false
	w, o := b.top, b.out
	if b.inFrame || o == nil || !o.ready(b.now()) {
		return
	}
	if w == nil {
		if o.blankPending {
			o.blank()
		}
		return
	}
	o.blankPending = false
	if !w.requested {
		return
	}
	w.requested = false
	again := false
	func() {
		b.inFrame = true
		defer func() { b.inFrame = false }()
		again = o.frame(func() { w.h.SurfaceEvent(platformFrame) })
	}()
	// The last window closed while drawing.
	if len(b.windows) == 0 {
		b.releaseDisplay()
		return
	}
	if again && b.top == w && !w.closed {
		b.renew(w)
	}
}
