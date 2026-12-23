//go:build linux && !android

package drm

import (
	"errors"
	"image"
	"log"
	"syscall"
	"time"
)

// flipTimeout is how long a flip event may take before the mode is set anew.
const flipTimeout = time.Second

// output shows the frames of a Presenter on a CRTC and paces them.
type output struct {
	c    card
	sel  selection
	geom geometry
	gpu  func() (Presenter, error) // nil to draw on the CPU
	now  func() time.Time

	p     Presenter
	onGPU bool
	// interval is a refresh of the display.
	interval time.Duration
	// saved is what the CRTC showed before the backend took it.
	saved *crtcState
	// active is false while another virtual terminal has the display.
	active, master, modeSet bool
	noFlip, failing         bool
	flipPending             bool
	blankPending            bool
	flip                    uint64 // the userData of the flip pending
	flipStart, notBefore    time.Time
	cursor                  cursorPlane
}

func newOutput(c card, sel selection, geom geometry, gpu func() (Presenter, error), now func() time.Time) *output {
	return &output{c: c, sel: sel, geom: geom, gpu: gpu, now: now,
		interval: time.Duration(float64(time.Second) / refreshRate(sel.mode))}
}

// acquire takes the CRTC and makes the buffers.
func (o *output) acquire() error {
	if err := o.c.SetMaster(); err != nil {
		return err
	}
	o.master = true
	if s, err := o.c.CRTC(o.sel.crtc); err == nil {
		o.saved = &s
	}
	if o.gpu != nil {
		p, err := o.gpu()
		if err == nil {
			o.p, o.onGPU = p, true
		} else {
			log.Printf("mygo: drawing without the GPU: %v", err)
		}
	}
	if o.p == nil {
		p, err := newDumbPresenter(o.c, o.geom)
		if err != nil {
			return err
		}
		o.p = p
	}
	o.active, o.modeSet, o.flipPending, o.noFlip = true, false, false, false
	o.notBefore = time.Time{}
	return nil
}

// release puts back what the CRTC showed, frees the buffers and gives the
// card up.
func (o *output) release() {
	if o.active {
		o.hideCursor()
		if s := o.saved; s != nil && s.modeValid && s.fbID != 0 {
			if err := o.c.SetCRTC(*s, []uint32{o.sel.connector.id}); err != nil {
				log.Printf("mygo: cannot restore the display: %v", err)
			}
		}
	}
	o.cursor.close(o.c)
	if o.p != nil {
		o.p.Close()
		o.p, o.onGPU = nil, false
	}
	if o.master {
		o.c.DropMaster()
		o.master = false
	}
	o.active, o.flipPending = false, false
}

// suspend gives the display to another virtual terminal.
func (o *output) suspend() {
	if !o.active {
		return
	}
	if o.cursor.shown {
		o.c.SetCursor(o.sel.crtc, 0, 0, 0)
		o.cursor.shown, o.cursor.placed = false, false
	}
	o.active, o.modeSet, o.flipPending = false, false, false
	o.c.DropMaster()
	o.master = false
}

// resume takes the display back.
func (o *output) resume() error {
	o.active, o.modeSet, o.flipPending = true, false, false
	o.notBefore = time.Time{}
	if o.p != nil {
		o.p.MarkAllStale()
	}
	err := o.c.SetMaster()
	o.master = err == nil
	return err
}

// ready reports whether a frame can be drawn at now.
func (o *output) ready(now time.Time) bool {
	return o.active && !o.flipPending && !now.Before(o.notBefore)
}

// deadline returns when the output next needs the loop: for the flip that
// should have completed, or for the refresh a frame waits for.
func (o *output) deadline() (time.Time, bool) {
	switch {
	case !o.active:
		return time.Time{}, false
	case o.flipPending:
		return o.flipStart.Add(flipTimeout), true
	case o.now().Before(o.notBefore):
		return o.notBefore, true
	}
	return time.Time{}, false
}

// checkWatchdog gives up on a flip whose event did not come, and reports
// that it did: the next frame sets the mode.
func (o *output) checkWatchdog() bool {
	if !o.active || !o.flipPending || o.now().Sub(o.flipStart) < flipTimeout {
		return false
	}
	log.Print("mygo: the display did not report a page flip; setting the mode again")
	o.flipPending, o.modeSet = false, false
	if o.p != nil {
		o.p.MarkAllStale()
	}
	return true
}

// blank shows a solid black frame when no window is visible.
func (o *output) blank() {
	if !o.active || !o.blankPending || o.p == nil {
		return
	}
	fb, ok, err := o.p.Blank()
	if err != nil {
		o.fail("cannot blank the display", err)
		if !o.onGPU {
			return
		}
		o.useCPU()
		if o.onGPU {
			return
		}
		fb, ok, err = o.p.Blank()
		if err != nil {
			o.fail("cannot blank the display", err)
			return
		}
	}
	if !ok {
		o.blankPending = false
		return
	}
	if o.show(fb) {
		o.blankPending = false
	}
}

// throttle paces the next frame where no flip event will.
func (o *output) throttle() { o.notBefore = o.now().Add(o.interval) }

// frame has draw draw a frame and shows it. It reports whether the frame is
// to be drawn again, as it could not be shown.
func (o *output) frame(draw func()) (again bool) {
	if !o.active {
		return false
	}
	if err := o.p.Begin(); err != nil {
		o.fail("cannot draw", err)
		if o.onGPU {
			o.useCPU()
		}
		return true
	}
	draw()
	if !o.active {
		return false
	}
	fb, dirty, err := o.p.Finish()
	switch {
	case err != nil:
		o.fail("cannot draw", err)
		if o.onGPU {
			o.useCPU()
		}
		return true
	case !dirty:
		o.throttle()
		return false
	}
	return !o.show(fb)
}

// damage gives the frame drawn in memory to the presenter. One drawing on
// the GPU gives way to dumb buffers: the content lost the GPU.
func (o *output) damage(pix []byte, stride, w, h int, rects []image.Rectangle) {
	if !o.active {
		return
	}
	if o.onGPU {
		o.useCPU()
		if o.onGPU {
			return
		}
	}
	o.p.Damage(pix, stride, w, h, rects)
}

func (o *output) useCPU() {
	p, err := newDumbPresenter(o.c, o.geom)
	if err != nil {
		o.fail("cannot draw without the GPU", err)
		return
	}
	o.p.Close()
	o.p, o.onGPU, o.gpu = p, false, nil
	o.modeSet, o.noFlip = false, false
}

// fail logs the first of a run of failures, and tries again in a while.
func (o *output) fail(what string, err error) {
	if !o.failing {
		log.Printf("mygo: %s: %v", what, err)
		o.failing = true
	}
	o.p.MarkAllStale()
	o.throttle()
}

func (o *output) setMode(fb uint32) error {
	return o.c.SetCRTC(crtcState{id: o.sel.crtc, fbID: fb, modeValid: true, mode: o.sel.mode}, []uint32{o.sel.connector.id})
}

// shown marks a frame on the screen without a flip event.
func (o *output) shown() {
	o.p.Shown()
	o.failing = false
	o.throttle()
}

// show puts fb on the screen and reports whether it could.
func (o *output) show(fb uint32) bool {
	if !o.master {
		if err := o.c.SetMaster(); err != nil {
			o.fail("cannot take the display", err)
			return false
		}
		o.master = true
	}
	if !o.modeSet {
		if err := o.setMode(fb); err != nil {
			o.fail("cannot set the mode", err)
			if o.onGPU {
				o.useCPU()
			}
			return false
		}
		o.modeSet = true
		o.shown()
		o.cursor.placed = false
		o.applyCursor()
		return true
	}
	if o.noFlip {
		if d, ok := o.p.(*dumbPresenter); ok {
			// Drivers that scan out the buffer itself need no DIRTYFB, and
			// may refuse it.
			_ = o.c.DirtyFB(fb, d.changed)
		} else if err := o.setMode(fb); err != nil {
			o.fail("cannot show the frame", err)
			if o.onGPU {
				o.useCPU()
			}
			return false
		}
		o.shown()
		return true
	}
	o.flip++
	err := o.c.PageFlip(o.sel.crtc, fb, o.flip)
	switch {
	case err == nil:
		o.flipPending, o.flipStart, o.failing = true, o.now(), false
		return true
	case errors.Is(err, syscall.EINVAL), errors.Is(err, syscall.ENOSYS):
		log.Printf("mygo: the display cannot flip pages (%v); drawing into the buffer shown", err)
		if err := o.setMode(fb); err != nil {
			o.fail("cannot set the mode", err)
			if o.onGPU {
				o.useCPU()
			}
			return false
		}
		o.noFlip = true
		if d, ok := o.p.(*dumbPresenter); ok {
			d.single = true
		}
		o.shown()
		return true
	}
	if !errors.Is(err, syscall.EBUSY) {
		o.modeSet = false
	}
	o.fail("cannot flip the page", err)
	return false
}

// flipped ends the flip whose event carries userData.
func (o *output) flipped(userData uint64) {
	if !o.flipPending || userData != o.flip {
		return
	}
	o.flipPending = false
	o.p.Shown()
}
