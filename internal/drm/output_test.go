//go:build linux && !android

package drm

import (
	"image"
	"syscall"
	"testing"
	"time"

	"github.com/egoist/mygo/internal/platform"
)

type testClock struct{ t time.Time }

func (c *testClock) now() time.Time          { return c.t }
func (c *testClock) advance(d time.Duration) { c.t = c.t.Add(d) }

func newTestOutput(t *testing.T) (*fakeCard, *output, *testClock) {
	t.Helper()
	c := newFakeCard(t)
	clock := &testClock{t: time.Unix(1000, 0)}
	sel := selection{connector: c.conns[30], crtc: 40, mode: testMode, name: "HDMI-A-1"}
	o := newOutput(c, sel, geometry{panelW: 64, panelH: 48}, nil, clock.now)
	if err := o.acquire(); err != nil {
		t.Fatal(err)
	}
	return c, o, clock
}

// draw draws a frame that changed rects in one color.
func draw(o *output, rects ...image.Rectangle) {
	o.frame(func() { o.damage(testFrame(64, 48, 0), 256, 64, 48, rects) })
}

var all = image.Rect(0, 0, 64, 48)

func TestOutputPacingAndWatchdog(t *testing.T) {
	c, o, clock := newTestOutput(t)
	const interval = time.Second / 60
	if !o.ready(clock.now()) {
		t.Fatal("a new output is not ready")
	}

	// The first frame sets the mode, which queues no flip event.
	draw(o, all)
	if c.count("SetCRTC") != 1 || c.count("PageFlip") != 0 || o.flipPending {
		t.Fatalf("first frame: %v", c.log)
	}
	if o.ready(clock.now()) {
		t.Fatal("ready before a refresh passed without a flip event")
	}
	if d, ok := o.deadline(); !ok || d.Sub(clock.now()) != interval {
		t.Fatalf("deadline %v %v", d.Sub(clock.now()), ok)
	}
	clock.advance(interval)

	// Then flips pace.
	draw(o, all)
	if c.count("PageFlip") != 1 || !o.flipPending || o.ready(clock.now()) {
		t.Fatalf("second frame: %v", c.log)
	}
	stale := c.pending[0] + 100
	o.flipped(stale)
	if !o.flipPending {
		t.Fatal("an event of another flip ends this one")
	}
	c.complete()
	events, _ := c.FlipEvents()
	o.flipped(events[0])
	if o.flipPending || !o.ready(clock.now()) {
		t.Fatal("not ready after the flip event")
	}

	// A frame without changes queues nothing and throttles.
	draw(o)
	if c.count("PageFlip") != 1 || o.ready(clock.now()) {
		t.Fatalf("empty frame: %v", c.log)
	}
	clock.advance(interval)

	// A flip event that never comes resets the mode after a second.
	draw(o, all)
	if d, ok := o.deadline(); !ok || d.Sub(clock.now()) != time.Second {
		t.Fatalf("watchdog deadline %v %v", d.Sub(clock.now()), ok)
	}
	clock.advance(999 * time.Millisecond)
	if o.checkWatchdog() {
		t.Fatal("watchdog early")
	}
	clock.advance(time.Millisecond)
	if !o.checkWatchdog() || o.flipPending {
		t.Fatal("watchdog did not reset")
	}
	c.pending = nil
	sets := c.count("SetCRTC")
	draw(o) // even with zero new damage, watchdog marked buffers stale
	if c.count("SetCRTC") != sets+1 {
		t.Fatalf("no modeset after the watchdog: %v", c.log)
	}

	// Across a VT switch the watchdog holds still and nothing flips.
	clock.advance(interval)
	draw(o, all)
	o.suspend()
	if o.flipPending || c.master {
		t.Fatal("suspend keeps the flip or master")
	}
	clock.advance(time.Hour)
	if o.checkWatchdog() || o.ready(clock.now()) {
		t.Fatal("a suspended output runs")
	}
	if _, ok := o.deadline(); ok {
		t.Fatal("a suspended output has a deadline")
	}
	calls := len(c.log)
	draw(o, all)
	if len(c.log) != calls {
		t.Fatalf("a suspended output draws: %v", c.log[calls:])
	}
	if err := o.resume(); err != nil {
		t.Fatal(err)
	}
	sets = c.count("SetCRTC")
	draw(o, image.Rect(0, 0, 1, 1))
	if !c.master || c.count("SetCRTC") != sets+1 {
		t.Fatalf("no modeset after resume: %v", c.log)
	}
	if pixelAt(c.mem[c.front], 256, 63, 47) != 64*48 {
		t.Error("the buffer was not copied whole after resume")
	}

	// Release restores what showed before and frees everything.
	o.release()
	if c.front != 7 || c.master || len(c.mem) != 0 || len(c.dumbs) != 0 {
		t.Errorf("release: front %d, master %v, %d fbs, %d buffers", c.front, c.master, len(c.mem), len(c.dumbs))
	}
}

func TestOutputDirtyFBFallback(t *testing.T) {
	for _, errno := range []syscall.Errno{syscall.EINVAL, syscall.ENOSYS} {
		c, o, clock := newTestOutput(t)
		c.errs["PageFlip"] = errno
		draw(o, all)
		clock.advance(time.Second)
		draw(o, all)
		if o.flipPending {
			t.Fatal("a flip pends that failed")
		}
		front := c.front
		clock.advance(time.Second)
		draw(o, image.Rect(2, 3, 5, 7))
		if c.front != front || c.count("PageFlip") != 1 || c.count("DirtyFB") != 1 {
			t.Fatalf("fallback: front %d was %d, %v", c.front, front, c.log)
		}
		if len(c.clips) != 1 || c.clips[0] != image.Rect(2, 3, 5, 7) {
			t.Errorf("clips = %v", c.clips)
		}
		if o.ready(clock.now()) {
			t.Error("DIRTYFB does not throttle")
		}
		o.release()
	}
}

func TestOutputCursor(t *testing.T) {
	c, o, clock := newTestOutput(t)
	draw(o, all)
	clock.advance(time.Second)
	o.showCursor(10, 20)
	if !c.cursorOn || c.cursorAt != image.Pt(10, 20) {
		t.Fatalf("cursor on %v at %v: %v", c.cursorOn, c.cursorAt, c.log)
	}
	sets := c.count("SetCursor")
	o.showCursor(11, 21)
	if c.count("SetCursor") != sets {
		t.Error("moving sets the image again")
	}
	moves := c.count("MoveCursor")
	o.showCursor(11, 21)
	if c.count("MoveCursor") != moves {
		t.Error("same position issued another MoveCursor ioctl")
	}
	o.hideCursor()
	if c.cursorOn {
		t.Error("cursor stays")
	}
	o.release()
	if len(c.dumbs) != 0 {
		t.Error("release keeps the cursor's buffer")
	}

	// Without hardware cursors nothing fails, and it is not tried again.
	c, o, _ = newTestOutput(t)
	c.errs["SetCursor"] = syscall.ENXIO
	o.showCursor(1, 1)
	o.showCursor(2, 2)
	if n := c.count("SetCursor"); n > 2 {
		t.Errorf("SetCursor tried %d times: %v", n, c.log)
	}
	o.release()
	if len(c.dumbs) != 0 {
		t.Error("the unsupported cursor's buffer stays")
	}
}

type fakeGPUPresenter struct {
	fb      uint32
	drawn   bool
	blanks  int
	closed  bool
	staled  int
	blankFB uint32
}

func (p *fakeGPUPresenter) Native() platform.SurfaceNative { return platform.SurfaceNative{GL: p} }
func (p *fakeGPUPresenter) Drawn()                         { p.drawn = true }
func (p *fakeGPUPresenter) Begin() error                   { p.drawn = false; return nil }
func (p *fakeGPUPresenter) Damage([]byte, int, int, int, []image.Rectangle) {
}
func (p *fakeGPUPresenter) Finish() (uint32, bool, error) {
	if !p.drawn {
		return 0, false, nil
	}
	p.drawn = false
	return p.fb, true, nil
}
func (p *fakeGPUPresenter) Blank() (uint32, bool, error) {
	p.blanks++
	return p.blankFB, true, nil
}
func (p *fakeGPUPresenter) Shown()        {}
func (p *fakeGPUPresenter) MarkAllStale() { p.staled++ }
func (p *fakeGPUPresenter) Close()        { p.closed = true }

func TestOutputGPUBlankAndSetCRTCFallback(t *testing.T) {
	// M2: Blank on GPU uses Presenter.Blank without dropping GPU mode.
	c := newFakeCard(t)
	clock := &testClock{t: time.Unix(1000, 0)}
	sel := selection{connector: c.conns[30], crtc: 40, mode: testMode, name: "HDMI-A-1"}
	gp := &fakeGPUPresenter{fb: 500, blankFB: 501}
	o := newOutput(c, sel, geometry{panelW: 64, panelH: 48}, func() (Presenter, error) { return gp, nil }, clock.now)
	if err := o.acquire(); err != nil {
		t.Fatal(err)
	}
	o.blankPending = true
	o.blank()
	if !o.onGPU || gp.closed || gp.blanks != 1 || c.front != 501 || o.blankPending {
		t.Fatalf("GPU blank: onGPU=%v closed=%v blanks=%d front=%d pending=%v", o.onGPU, gp.closed, gp.blanks, c.front, o.blankPending)
	}
	o.release()

	// M3: SetCRTC failure on a GPU framebuffer falls back to CPU dumb buffers.
	c = newFakeCard(t)
	c.errs["SetCRTC"] = syscall.EINVAL
	gp = &fakeGPUPresenter{fb: 600, blankFB: 601}
	o = newOutput(c, sel, geometry{panelW: 64, panelH: 48}, func() (Presenter, error) { return gp, nil }, clock.now)
	if err := o.acquire(); err != nil {
		t.Fatal(err)
	}
	again := o.frame(func() { gp.Drawn() })
	if !again || o.onGPU || !gp.closed {
		t.Fatalf("GPU SetCRTC EINVAL did not fall back to CPU: again=%v onGPU=%v closed=%v", again, o.onGPU, gp.closed)
	}
	o.release()
}
