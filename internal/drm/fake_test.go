//go:build linux && !android

package drm

import (
	"errors"
	"fmt"
	"image"
	"slices"
	"strings"
	"syscall"
	"testing"
)

// fakeCard is a card without hardware. It records what is asked of it,
// keeps the memory of its buffers, and reports flips through an eventfd, as
// the DRM file does: at once with autoFlip, else when complete is called.
type fakeCard struct {
	efd int

	res   resources
	conns map[uint32]connector
	encs  map[uint32]encoder
	crtc  crtcState
	crtcs map[uint32]crtcState

	log     []string
	errs    map[string]error
	handles uint32
	mem     map[uint32][]byte // by framebuffer
	dumbs   map[uint32][]byte // by handle
	front   uint32            // framebuffer scanned out
	master  bool
	closed  bool

	autoFlip bool
	pending  []uint64
	ready    []uint64
	clips    []image.Rectangle
	cursorAt image.Point
	cursorOn bool
	cursor   []byte
}

var testMode = drmModeModeInfo{Clock: 74250, Hdisplay: 64, Htotal: 100, Vdisplay: 48, Vtotal: 60, Vrefresh: 60, Type: modeTypePreferred}

func newFakeCard(t testing.TB) *fakeCard {
	t.Helper()
	efd, err := eventfd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.Close(efd) })
	return &fakeCard{
		efd:   efd,
		res:   resources{crtcs: []uint32{40}, connectors: []uint32{30}},
		conns: map[uint32]connector{30: {id: 30, typ: connectorHDMIA, typeID: 1, connection: connected, encoderID: 20, encoders: []uint32{20}, modes: []drmModeModeInfo{testMode}}},
		encs:  map[uint32]encoder{20: {id: 20, crtcID: 40, possibleCrtcs: 1}},
		crtc:  crtcState{id: 40, fbID: 7, modeValid: true, mode: testMode},
		errs:  map[string]error{},
		mem:   map[uint32][]byte{},
		dumbs: map[uint32][]byte{},
	}
}

func (c *fakeCard) note(format string, args ...any) error {
	s := fmt.Sprintf(format, args...)
	c.log = append(c.log, s)
	name, _, _ := strings.Cut(s, " ")
	return c.errs[name]
}

// count returns how many logged calls start with prefix.
func (c *fakeCard) count(prefix string) int {
	n := 0
	for _, s := range c.log {
		if strings.HasPrefix(s, prefix) {
			n++
		}
	}
	return n
}

func (c *fakeCard) FD() int { return c.efd }
func (c *fakeCard) Resources() (resources, error) {
	return c.res, c.errs["Resources"]
}
func (c *fakeCard) Connector(id uint32) (connector, error) {
	v, ok := c.conns[id]
	if !ok {
		return v, syscall.ENOENT
	}
	return v, nil
}
func (c *fakeCard) Encoder(id uint32) (encoder, error) {
	v, ok := c.encs[id]
	if !ok {
		return v, syscall.ENOENT
	}
	return v, nil
}
func (c *fakeCard) CRTC(id uint32) (crtcState, error) {
	if s, ok := c.crtcs[id]; ok {
		return s, c.errs["CRTC"]
	}
	return c.crtc, c.errs["CRTC"]
}

func (c *fakeCard) SetCRTC(s crtcState, connectors []uint32) error {
	if err := c.note("SetCRTC %d", s.fbID); err != nil {
		return err
	}
	c.front = s.fbID
	return nil
}

func (c *fakeCard) CreateDumb(w, h int) (dumbBuffer, error) {
	if err := c.note("CreateDumb %dx%d", w, h); err != nil {
		return dumbBuffer{}, err
	}
	c.handles++
	pitch := uint32(w*4+63) &^ 63
	mem := make([]byte, int(pitch)*h)
	c.dumbs[c.handles] = mem
	return dumbBuffer{handle: c.handles, pitch: pitch, mem: mem}, nil
}

func (c *fakeCard) DestroyDumb(b dumbBuffer) error {
	delete(c.dumbs, b.handle)
	return c.note("DestroyDumb %d", b.handle)
}

func (c *fakeCard) AddFB(w, h int, pitch, handle uint32) (uint32, error) {
	if err := c.note("AddFB %d", handle); err != nil {
		return 0, err
	}
	id := 100 + handle
	c.mem[id] = c.dumbs[handle]
	return id, nil
}

func (c *fakeCard) RemoveFB(id uint32) error {
	delete(c.mem, id)
	return c.note("RemoveFB %d", id)
}

func (c *fakeCard) PageFlip(crtc, fb uint32, user uint64) error {
	if err := c.note("PageFlip %d", fb); err != nil {
		return err
	}
	if len(c.pending) > 0 {
		return syscall.EBUSY
	}
	c.front = fb
	c.pending = append(c.pending, user)
	if c.autoFlip {
		c.complete()
	}
	return nil
}

// complete finishes the pending flip, as a vertical blank does.
func (c *fakeCard) complete() {
	c.ready = append(c.ready, c.pending...)
	c.pending = nil
	signalFD(c.efd)
}

func (c *fakeCard) FlipEvents() ([]uint64, error) {
	drainFD(c.efd)
	out := c.ready
	c.ready = nil
	return out, nil
}

func (c *fakeCard) DirtyFB(fb uint32, clips []image.Rectangle) error {
	c.clips = slices.Clone(clips)
	return c.note("DirtyFB %d", fb)
}

func (c *fakeCard) SetCursor(crtc, handle uint32, w, h int) error {
	if err := c.note("SetCursor %d %dx%d", handle, w, h); err != nil {
		return err
	}
	c.cursorOn = handle != 0
	if handle != 0 {
		c.cursor = c.dumbs[handle]
	}
	return nil
}

func (c *fakeCard) MoveCursor(crtc uint32, x, y int) error {
	c.cursorAt = image.Pt(x, y)
	return c.note("MoveCursor %d %d", x, y)
}

func (c *fakeCard) SetMaster() error {
	if err := c.note("SetMaster"); err != nil {
		return err
	}
	c.master = true
	return nil
}

func (c *fakeCard) DropMaster() error {
	c.master = false
	return c.note("DropMaster")
}

func (c *fakeCard) Close() error { c.closed = true; return nil }

var errTest = errors.New("test error")
