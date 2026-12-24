//go:build linux && !android

package drm

import (
	"image"
	"math"
	"unsafe"
)

// arrow is the outline of the pointer in a 32×32 square, its tip at the top
// left.
var arrow = [][2]float64{{0, 0}, {0, 22}, {5.5, 17}, {9, 25}, {13.5, 23}, {10, 15.5}, {17, 15.5}}

// arrowPixel returns the premultiplied ARGB8888 of a pixel of the arrow:
// white with a black edge.
func arrowPixel(x, y int) uint32 {
	const samples = 4
	var inside, white int
	for i := range samples * samples {
		px := float64(x) + (float64(i%samples)+0.5)/samples
		py := float64(y) + (float64(i/samples)+0.5)/samples
		in, distance := false, math.MaxFloat64
		for j, a := range arrow {
			b := arrow[(j+1)%len(arrow)]
			if (a[1] > py) != (b[1] > py) && px < a[0]+(py-a[1])/(b[1]-a[1])*(b[0]-a[0]) {
				in = !in
			}
			dx, dy := b[0]-a[0], b[1]-a[1]
			t := min(max(((px-a[0])*dx+(py-a[1])*dy)/(dx*dx+dy*dy), 0), 1)
			distance = min(distance, math.Hypot(px-a[0]-t*dx, py-a[1]-t*dy))
		}
		if in {
			inside++
			if distance > 1.3 {
				white++
			}
		}
	}
	alpha := uint32(255 * inside / (samples * samples))
	grey := uint32(255 * white / (samples * samples))
	return alpha<<24 | grey<<16 | grey<<8 | grey
}

// cursorPlane is the hardware cursor, where the display has one.
type cursorPlane struct {
	buf  dumbBuffer
	size int
	// hot is the arrow's tip in the buffer, turned as the content is.
	hot                         image.Point
	at, pos                     image.Point // content pixels, and last panel pos sent
	wanted, shown, placed, none bool
}

func (c *cursorPlane) close(card card) {
	if c.buf.handle != 0 {
		card.DestroyDumb(c.buf)
	}
	*c = cursorPlane{}
}

// load makes the cursor's buffer and shows it. Most hardware takes only
// 64×64 cursors; some old ones 32×32.
func (o *output) loadCursor() {
	c := &o.cursor
	for _, size := range []int{64, 32} {
		buf, err := o.c.CreateDumb(size, size)
		if err != nil {
			continue
		}
		g := geometry{panelW: size, panelH: size, rot: o.geom.rot}
		src := make([]uint32, size*size)
		for y := range 32 {
			for x := range 32 {
				src[y*size+x] = arrowPixel(x, y)
			}
		}
		blit(buf.mem, int(buf.pitch), unsafe.Slice((*byte)(unsafe.Pointer(&src[0])), 4*len(src)), 4*size, g, image.Rect(0, 0, size, size))
		if err := o.c.SetCursor(o.sel.crtc, buf.handle, size, size); err != nil {
			o.c.DestroyDumb(buf)
			continue
		}
		c.buf, c.size, c.hot, c.shown, c.placed = buf, size, g.point(0, 0), true, false
		return
	}
	c.none = true
}

func (o *output) applyCursor() {
	c := &o.cursor
	if !o.active || !c.wanted || c.none {
		return
	}
	if c.buf.handle == 0 {
		if o.loadCursor(); c.none {
			return
		}
	} else if !c.shown {
		if o.c.SetCursor(o.sel.crtc, c.buf.handle, c.size, c.size) != nil {
			return
		}
		c.shown, c.placed = true, false
	}
	w, h := o.geom.content()
	p := o.geom.point(min(max(c.at.X, 0), w-1), min(max(c.at.Y, 0), h-1)).Sub(c.hot)
	if c.placed && c.pos == p {
		return
	}
	if o.c.MoveCursor(o.sel.crtc, p.X, p.Y) == nil {
		c.pos, c.placed = p, true
	}
}

// showCursor shows the pointer's tip at content pixel (x, y).
func (o *output) showCursor(x, y int) {
	o.cursor.wanted, o.cursor.at = true, image.Pt(x, y)
	o.applyCursor()
}

func (o *output) hideCursor() {
	o.cursor.wanted = false
	if o.active && o.cursor.shown {
		_ = o.c.SetCursor(o.sel.crtc, 0, 0, 0)
		o.cursor.shown, o.cursor.placed = false, false
	}
}
