//go:build linux && !android

package drm

import (
	"image"
	"math"
	"unsafe"
)

// geometry is a panel and how far clockwise the content is turned on it.
// Content coordinates are those of the upright picture the app draws; panel
// coordinates those of the scanout buffer and of touchscreens.
type geometry struct {
	panelW, panelH int
	rot            int // 0, 90, 180 or 270
}

// content returns the size of the upright picture in pixels.
func (g geometry) content() (int, int) {
	if g.rot == 90 || g.rot == 270 {
		return g.panelH, g.panelW
	}
	return g.panelW, g.panelH
}

// point returns the panel pixel showing content pixel (x, y).
func (g geometry) point(x, y int) image.Point {
	switch g.rot {
	case 90:
		return image.Pt(g.panelW-1-y, x)
	case 180:
		return image.Pt(g.panelW-1-x, g.panelH-1-y)
	case 270:
		return image.Pt(y, g.panelH-1-x)
	}
	return image.Pt(x, y)
}

// toPanel returns the panel pixels showing the content pixels of r.
func (g geometry) toPanel(r image.Rectangle) image.Rectangle {
	switch g.rot {
	case 90:
		return image.Rect(g.panelW-r.Max.Y, r.Min.X, g.panelW-r.Min.Y, r.Max.X)
	case 180:
		return image.Rect(g.panelW-r.Max.X, g.panelH-r.Max.Y, g.panelW-r.Min.X, g.panelH-r.Min.Y)
	case 270:
		return image.Rect(r.Min.Y, g.panelH-r.Max.X, r.Max.Y, g.panelH-r.Min.X)
	}
	return r
}

// toContent turns a position on the panel, from 0 to 1 along each side,
// into one on the content.
func (g geometry) toContent(nx, ny float64) (float64, float64) {
	switch g.rot {
	case 90:
		return ny, 1 - nx
	case 180:
		return 1 - nx, 1 - ny
	case 270:
		return 1 - ny, nx
	}
	return nx, ny
}

// exactDIPs returns the length in DIPs that package ui, which rounds up the
// float32 product of a length and the scale, turns into pix pixels again.
func exactDIPs(pix int, scale float64) float64 {
	if pix <= 0 || math.IsNaN(scale) || math.IsInf(scale, 0) || scale <= 0 {
		return float64(max(pix, 0))
	}
	s := float32(scale)
	if math.IsInf(float64(s), 0) || s <= 0 {
		return float64(pix)
	}
	w := float32(pix) / s
	if math.IsInf(float64(w), 0) || math.IsNaN(float64(w)) {
		return float64(pix)
	}
	size := func() int { return int(math.Ceil(float64(float32(w * s)))) }
	for i := 0; i < 16 && size() > pix && w > 0; i++ {
		w = math.Nextafter32(w, 0)
	}
	for i := 0; i < 16 && size() < pix; i++ {
		next := math.Nextafter32(w, float32(math.Inf(1)))
		if math.IsInf(float64(next), 0) {
			break
		}
		w = next
	}
	return float64(w)
}

func pixelSlice(b []byte) []uint32 {
	if len(b) < 4 {
		return nil
	}
	return unsafe.Slice((*uint32)(unsafe.Pointer(unsafe.SliceData(b))), len(b)/4)
}

// blit copies the content pixels of r, within the content, from src into the
// panel buffer dst, turned. It writes dst row by row, in order, which
// write-combined memory needs.
func blit(dst []byte, dstStride int, src []byte, srcStride int, g geometry, r image.Rectangle) {
	p := g.toPanel(r)
	if p.Empty() {
		return
	}
	switch g.rot {
	case 0:
		if p.Min.X == 0 && p.Max.X == g.panelW && dstStride == srcStride && dstStride == 4*g.panelW {
			copy(dst[p.Min.Y*dstStride:p.Max.Y*dstStride], src[p.Min.Y*srcStride:p.Max.Y*srcStride])
			return
		}
		for py := p.Min.Y; py < p.Max.Y; py++ {
			row := dst[py*dstStride+4*p.Min.X : py*dstStride+4*p.Max.X]
			copy(row, src[py*srcStride+4*p.Min.X:])
		}
	case 180:
		blit180(pixelSlice(dst), dstStride/4, pixelSlice(src), srcStride/4, g, p)
	case 90:
		blit90(pixelSlice(dst), dstStride/4, pixelSlice(src), srcStride/4, g, p)
	case 270:
		blit270(pixelSlice(dst), dstStride/4, pixelSlice(src), srcStride/4, g, p)
	}
}

func blit180(dst []uint32, dstStep int, src []uint32, srcStep int, g geometry, p image.Rectangle) {
	w := p.Dx()
	sx0 := g.panelW - p.Max.X
	for py := p.Min.Y; py < p.Max.Y; py++ {
		sy := g.panelH - 1 - py
		drow := dst[py*dstStep+p.Min.X : py*dstStep+p.Max.X]
		srow := src[sy*srcStep+sx0 : sy*srcStep+sx0+w]
		_ = drow[w-1]
		for i := range w {
			drow[i] = srow[w-1-i]
		}
	}
}

// blit90 processes 8 destination rows per pass so each strided source row
// yields 8 contiguous pixels from the same cache line while keeping writes to
// the write-combined destination buffer strictly sequential.
func blit90(dst []uint32, dstStep int, src []uint32, srcStep int, g geometry, p image.Rectangle) {
	w := p.Dx()
	py := p.Min.Y
	for ; py+8 <= p.Max.Y; py += 8 {
		d0 := dst[(py+0)*dstStep+p.Min.X : (py+0)*dstStep+p.Max.X]
		d1 := dst[(py+1)*dstStep+p.Min.X : (py+1)*dstStep+p.Max.X]
		d2 := dst[(py+2)*dstStep+p.Min.X : (py+2)*dstStep+p.Max.X]
		d3 := dst[(py+3)*dstStep+p.Min.X : (py+3)*dstStep+p.Max.X]
		d4 := dst[(py+4)*dstStep+p.Min.X : (py+4)*dstStep+p.Max.X]
		d5 := dst[(py+5)*dstStep+p.Min.X : (py+5)*dstStep+p.Max.X]
		d6 := dst[(py+6)*dstStep+p.Min.X : (py+6)*dstStep+p.Max.X]
		d7 := dst[(py+7)*dstStep+p.Min.X : (py+7)*dstStep+p.Max.X]
		_, _, _, _, _, _, _, _ = d0[w-1], d1[w-1], d2[w-1], d3[w-1], d4[w-1], d5[w-1], d6[w-1], d7[w-1]
		at := (g.panelW-1-p.Min.X)*srcStep + py
		_ = src[at+7]
		_ = src[at-(w-1)*srcStep]
		for i := range w {
			s := (*[8]uint32)(unsafe.Pointer(&src[at]))
			d0[i] = s[0]
			d1[i] = s[1]
			d2[i] = s[2]
			d3[i] = s[3]
			d4[i] = s[4]
			d5[i] = s[5]
			d6[i] = s[6]
			d7[i] = s[7]
			at -= srcStep
		}
	}
	for ; py < p.Max.Y; py++ {
		d0 := dst[py*dstStep+p.Min.X : py*dstStep+p.Max.X]
		at := (g.panelW-1-p.Min.X)*srcStep + py
		for i := range w {
			d0[i] = src[at]
			at -= srcStep
		}
	}
}

func blit270(dst []uint32, dstStep int, src []uint32, srcStep int, g geometry, p image.Rectangle) {
	w := p.Dx()
	py := p.Min.Y
	for ; py+8 <= p.Max.Y; py += 8 {
		d0 := dst[(py+0)*dstStep+p.Min.X : (py+0)*dstStep+p.Max.X]
		d1 := dst[(py+1)*dstStep+p.Min.X : (py+1)*dstStep+p.Max.X]
		d2 := dst[(py+2)*dstStep+p.Min.X : (py+2)*dstStep+p.Max.X]
		d3 := dst[(py+3)*dstStep+p.Min.X : (py+3)*dstStep+p.Max.X]
		d4 := dst[(py+4)*dstStep+p.Min.X : (py+4)*dstStep+p.Max.X]
		d5 := dst[(py+5)*dstStep+p.Min.X : (py+5)*dstStep+p.Max.X]
		d6 := dst[(py+6)*dstStep+p.Min.X : (py+6)*dstStep+p.Max.X]
		d7 := dst[(py+7)*dstStep+p.Min.X : (py+7)*dstStep+p.Max.X]
		_, _, _, _, _, _, _, _ = d0[w-1], d1[w-1], d2[w-1], d3[w-1], d4[w-1], d5[w-1], d6[w-1], d7[w-1]
		sx := g.panelH - (py + 8)
		at := p.Min.X*srcStep + sx
		_ = src[at]
		_ = src[at+(w-1)*srcStep+7]
		for i := range w {
			s := (*[8]uint32)(unsafe.Pointer(&src[at]))
			d0[i] = s[7]
			d1[i] = s[6]
			d2[i] = s[5]
			d3[i] = s[4]
			d4[i] = s[3]
			d5[i] = s[2]
			d6[i] = s[1]
			d7[i] = s[0]
			at += srcStep
		}
	}
	for ; py < p.Max.Y; py++ {
		d0 := dst[py*dstStep+p.Min.X : py*dstStep+p.Max.X]
		at := p.Min.X*srcStep + (g.panelH - 1 - py)
		for i := range w {
			d0[i] = src[at]
			at += srcStep
		}
	}
}
