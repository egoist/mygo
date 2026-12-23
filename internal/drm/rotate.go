//go:build linux && !android

package drm

import (
	"encoding/binary"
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
		blit180(dst, dstStride, src, srcStride, g, p)
	case 90:
		blit90(pixelSlice(dst), dstStride/4, pixelSlice(src), srcStride/4, g, p)
	case 270:
		blit270(pixelSlice(dst), dstStride/4, pixelSlice(src), srcStride/4, g, p)
	}
}

// blit180 reverses rows two pixels at a time using 64-bit loads/stores and
// 32-bit word rotations while writing sequentially to dst.
func blit180(dst []byte, dstStride int, src []byte, srcStride int, g geometry, p image.Rectangle) {
	w := p.Dx()
	sx0 := g.panelW - p.Max.X
	for py := p.Min.Y; py < p.Max.Y; py++ {
		sy := g.panelH - 1 - py
		drow := dst[py*dstStride+4*p.Min.X : py*dstStride+4*p.Max.X]
		srow := src[sy*srcStride+4*sx0 : sy*srcStride+4*(sx0+w)]
		di, si := 0, len(srow)
		for ; si >= 32; di, si = di+32, si-32 {
			s := srow[si-32 : si]
			d := drow[di : di+32]
			v3 := binary.NativeEndian.Uint64(s[24:32])
			v2 := binary.NativeEndian.Uint64(s[16:24])
			v1 := binary.NativeEndian.Uint64(s[8:16])
			v0 := binary.NativeEndian.Uint64(s[0:8])
			binary.NativeEndian.PutUint64(d[0:8], v3>>32|v3<<32)
			binary.NativeEndian.PutUint64(d[8:16], v2>>32|v2<<32)
			binary.NativeEndian.PutUint64(d[16:24], v1>>32|v1<<32)
			binary.NativeEndian.PutUint64(d[24:32], v0>>32|v0<<32)
		}
		for ; si >= 8; di, si = di+8, si-8 {
			v := binary.NativeEndian.Uint64(srow[si-8 : si])
			binary.NativeEndian.PutUint64(drow[di:di+8], v>>32|v<<32)
		}
		if si == 4 {
			copy(drow[di:di+4], srow[0:4])
		}
	}
}

// blit90 walks 8 destination rows in lockstep so each source load consumes
// 32 contiguous bytes while keeping writes to the write-combined destination
// buffer strictly sequential.
func blit90(dst []uint32, dstStep int, src []uint32, srcStep int, g geometry, p image.Rectangle) {
	w := p.Dx()
	py := p.Min.Y
	base := unsafe.Pointer(unsafe.SliceData(src))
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
		i := 0
		for ; i+1 < w; i += 2 {
			a := (*[8]uint32)(unsafe.Add(base, uintptr(at)*4))
			b := (*[8]uint32)(unsafe.Add(base, uintptr(at-srcStep)*4))
			d0[i], d0[i+1] = a[0], b[0]
			d1[i], d1[i+1] = a[1], b[1]
			d2[i], d2[i+1] = a[2], b[2]
			d3[i], d3[i+1] = a[3], b[3]
			d4[i], d4[i+1] = a[4], b[4]
			d5[i], d5[i+1] = a[5], b[5]
			d6[i], d6[i+1] = a[6], b[6]
			d7[i], d7[i+1] = a[7], b[7]
			at -= 2 * srcStep
		}
		if i < w {
			a := (*[8]uint32)(unsafe.Add(base, uintptr(at)*4))
			d0[i], d1[i], d2[i], d3[i] = a[0], a[1], a[2], a[3]
			d4[i], d5[i], d6[i], d7[i] = a[4], a[5], a[6], a[7]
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
	base := unsafe.Pointer(unsafe.SliceData(src))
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
		i := 0
		for ; i+1 < w; i += 2 {
			a := (*[8]uint32)(unsafe.Add(base, uintptr(at)*4))
			b := (*[8]uint32)(unsafe.Add(base, uintptr(at+srcStep)*4))
			d0[i], d0[i+1] = a[7], b[7]
			d1[i], d1[i+1] = a[6], b[6]
			d2[i], d2[i+1] = a[5], b[5]
			d3[i], d3[i+1] = a[4], b[4]
			d4[i], d4[i+1] = a[3], b[3]
			d5[i], d5[i+1] = a[2], b[2]
			d6[i], d6[i+1] = a[1], b[1]
			d7[i], d7[i+1] = a[0], b[0]
			at += 2 * srcStep
		}
		if i < w {
			a := (*[8]uint32)(unsafe.Add(base, uintptr(at)*4))
			d0[i], d1[i], d2[i], d3[i] = a[7], a[6], a[5], a[4]
			d4[i], d5[i], d6[i], d7[i] = a[3], a[2], a[1], a[0]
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
