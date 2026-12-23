//go:build linux && !android

package drm

import (
	"errors"
	"image"

	"github.com/egoist/mygo/internal/platform"
)

// maxRects bounds the rectangles kept apart; more become their union.
const maxRects = 16

// addRects merges rectangles into list without duplicating pixels: two
// rectangles become their union whenever the union covers no more pixels
// than their sum, and more than maxRects become one union.
func addRects(list []image.Rectangle, more ...image.Rectangle) []image.Rectangle {
	for _, r := range more {
		if r.Empty() {
			continue
		}
		for {
			merged := false
			rArea := int64(r.Dx()) * int64(r.Dy())
			for i := 0; i < len(list); i++ {
				e := list[i]
				if r.In(e) {
					r = image.Rectangle{}
					break
				}
				u := r.Union(e)
				if int64(u.Dx())*int64(u.Dy()) <= rArea+int64(e.Dx())*int64(e.Dy()) {
					r = u
					list[i] = list[len(list)-1]
					list = list[:len(list)-1]
					merged = true
					break
				}
			}
			if !merged {
				break
			}
		}
		if !r.Empty() {
			list = append(list, r)
		}
	}
	if len(list) > maxRects {
		u := list[0]
		for _, r := range list[1:] {
			u = u.Union(r)
		}
		list = append(list[:0], u)
	}
	return list
}

type scanout struct {
	buf dumbBuffer
	fb  uint32
	// stale is what changed since this buffer was last drawn into, in
	// content pixels.
	stale []image.Rectangle
}

// dumbPresenter draws frames made in memory into two dumb buffers, one
// shown while the other is drawn.
type dumbPresenter struct {
	c    card
	g    geometry
	bufs [2]scanout
	back int
	// single draws into the buffer shown, where flips do not work.
	single bool
	// whole tells that the screen shows nothing of the last frame, so that
	// the next one is shown whole even if it changed nothing.
	whole, dirty bool
	// changed is what the frame changed, in panel pixels, for DIRTYFB.
	changed []image.Rectangle
	// scratch and blitBuf hold per-frame clipped and coalesced damage rects.
	scratch, blitBuf []image.Rectangle
}

func newDumbPresenter(c card, g geometry) (*dumbPresenter, error) {
	p := &dumbPresenter{c: c, g: g}
	for i := range p.bufs {
		b := &p.bufs[i]
		var err error
		if b.buf, err = c.CreateDumb(g.panelW, g.panelH); err != nil {
			p.Close()
			return nil, err
		}
		if int(b.buf.pitch) < 4*g.panelW || len(b.buf.mem) < int(b.buf.pitch)*g.panelH {
			p.Close()
			return nil, errors.New("mygo: the dumb buffer is smaller than the display")
		}
		if b.fb, err = c.AddFB(g.panelW, g.panelH, b.buf.pitch, b.buf.handle); err != nil {
			p.Close()
			return nil, err
		}
	}
	p.MarkAllStale()
	return p, nil
}

func (p *dumbPresenter) Native() platform.SurfaceNative { return platform.SurfaceNative{} }

func (p *dumbPresenter) Begin() error {
	p.changed = p.changed[:0]
	return nil
}

// Damage copies what changed of the frame, and what the back buffer missed,
// into it. It keeps no reference to pix.
func (p *dumbPresenter) Damage(pix []byte, stride, w, h int, rects []image.Rectangle) {
	if w <= 0 || h <= 0 || stride < 4*w || len(pix) < (h-1)*stride+4*w {
		return
	}
	cw, ch := p.g.content()
	full := image.Rect(0, 0, cw, ch)
	bounds := full.Intersect(image.Rect(0, 0, w, h))
	p.scratch = p.scratch[:0]
	for _, r := range rects {
		if r = r.Intersect(bounds); !r.Empty() {
			p.scratch = addRects(p.scratch, r)
		}
	}
	if len(p.scratch) == 0 && !p.whole {
		return
	}
	b := &p.bufs[p.back]
	if !p.single {
		other := &p.bufs[1-p.back]
		other.stale = addRects(other.stale, p.scratch...)
	}
	p.blitBuf = append(p.blitBuf[:0], b.stale...)
	p.blitBuf = addRects(p.blitBuf, p.scratch...)
	for _, r := range p.blitBuf {
		if r = r.Intersect(bounds); r.Empty() {
			continue
		}
		blit(b.buf.mem, int(b.buf.pitch), pix, stride, p.g, r)
		p.changed = addRects(p.changed, p.g.toPanel(r))
	}
	// A frame smaller than the screen leaves the buffer behind.
	if bounds == full {
		b.stale, p.whole = b.stale[:0], false
	}
	p.dirty = true
}

func (p *dumbPresenter) Finish() (uint32, bool, error) {
	if !p.dirty {
		return 0, false, nil
	}
	p.dirty = false
	return p.bufs[p.back].fb, true, nil
}

func (p *dumbPresenter) Shown() {
	if !p.single {
		p.back = 1 - p.back
	}
}

func (p *dumbPresenter) MarkAllStale() {
	cw, ch := p.g.content()
	for i := range p.bufs {
		p.bufs[i].stale = append(p.bufs[i].stale[:0], image.Rect(0, 0, cw, ch))
	}
	p.whole = true
}

// blank clears the back buffer to black and returns its framebuffer ID.
func (p *dumbPresenter) blank() (uint32, bool) {
	if len(p.bufs) == 0 {
		return 0, false
	}
	b := &p.bufs[p.back]
	clear(b.buf.mem)
	b.stale = b.stale[:0]
	if !p.single {
		cw, ch := p.g.content()
		p.bufs[1-p.back].stale = append(p.bufs[1-p.back].stale[:0], image.Rect(0, 0, cw, ch))
	}
	p.changed = append(p.changed[:0], image.Rect(0, 0, p.g.panelW, p.g.panelH))
	p.whole = true
	return b.fb, true
}

func (p *dumbPresenter) Close() {
	for i := range p.bufs {
		b := &p.bufs[i]
		if b.fb != 0 {
			p.c.RemoveFB(b.fb)
		}
		if b.buf.handle != 0 {
			p.c.DestroyDumb(b.buf)
		}
		*b = scanout{}
	}
}
