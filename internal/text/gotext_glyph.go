//go:build linux && !android

package text

import (
	"bytes"
	"image"
	"image/png"
	"math"

	"github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
	"github.com/go-text/typesetting/font/opentype/tables"
	"golang.org/x/image/draw"
)

// slant is how far right of its baseline a made-up italic leans per unit of
// height.
const slant = 0.2

// maxGlyph is the largest side of a glyph's bitmap, in pixels.
const maxGlyph = 2048

// maxOutlines bounds cached glyph outlines per face.
const maxOutlines = 512

// cachedOutline holds a glyph's parsed outline and its raw unscaled bounds
// (with oblique shear already applied when the face is synthetic italic).
type cachedOutline struct {
	o              font.GlyphOutline
	x0, y0, x1, y1 float32
	ok             bool
}

// points returns how many points a segment has.
func points(op ot.SegmentOp) int {
	switch op {
	case ot.SegmentOpQuadTo:
		return 2
	case ot.SegmentOpCubeTo:
		return 3
	}
	return 1
}

func (f *gtFace) outline(gid font.GID) cachedOutline {
	if c, ok := f.outlines[gid]; ok {
		return c
	}
	o, ok := f.face.GlyphDataOutline(gid)
	var c cachedOutline
	if ok {
		x0, y0 := float32(math.MaxFloat32), float32(math.MaxFloat32)
		x1, y1 := float32(-math.MaxFloat32), float32(-math.MaxFloat32)
		for _, s := range o.Segments {
			for _, p := range s.Args[:points(s.Op)] {
				x := p.X
				if f.oblique {
					x += slant * p.Y
				}
				x0, y0, x1, y1 = min(x0, x), min(y0, p.Y), max(x1, x), max(y1, p.Y)
			}
		}
		if x0 < x1 && y0 < y1 {
			c = cachedOutline{o: o, x0: x0, y0: y0, x1: x1, y1: y1, ok: true}
		}
	}
	if f.outlines == nil {
		f.outlines = map[font.GID]cachedOutline{}
	} else if len(f.outlines) >= maxOutlines {
		clear(f.outlines)
	}
	f.outlines[gid] = c
	return c
}

// box scales the cached outline's raw font-unit bounds into pixels.
func (c cachedOutline) box(k, dx float32) image.Rectangle {
	if !c.ok {
		return image.Rectangle{}
	}
	return pixelBox(c.x0*k+dx, -c.y1*k, c.x1*k+dx, -c.y0*k)
}

// glyph draws a glyph from its color layers (COLR version 0), its PNG
// bitmap, or its outline, in that order.
func (e *gotextEngine) glyph(f *Font, id uint32, scale, dx float32, _ Shade, _ bool) bitmap {
	face, _ := f.data.(*gtFace)
	gid := font.GID(id)
	if face == nil || gid == font.EmptyGlyph {
		return bitmap{}
	}
	ppem := f.Size * scale
	if face.src.hasColor {
		if paint, ok := face.face.GlyphDataColor(gid); ok {
			if layers, ok := paint.Paint.(tables.PaintColrLayersResolved); ok {
				return e.layers(face, layers, ppem, dx)
			}
		}
	}
	if face.src.hasBitmaps {
		if b, ok := face.bitmap(gid, ppem, dx); ok {
			return b
		}
	}
	c := face.outline(gid)
	if !c.ok {
		return bitmap{}
	}
	k := ppem / upemOf(face)
	box := c.box(k, dx)
	if face.embolden {
		box.Max.X++
	}
	if box.Empty() || box.Dx() > maxGlyph || box.Dy() > maxGlyph {
		return bitmap{}
	}
	pix := e.fill(face, c.o, k, dx, box)
	if face.embolden {
		// The glyph again a pixel to the right.
		for y := range box.Dy() {
			row := pix[y*box.Dx():][:box.Dx()]
			for x := len(row) - 1; x > 0; x-- {
				row[x] = max(row[x], row[x-1])
			}
		}
	}
	return bitmap{left: box.Min.X, top: box.Min.Y, w: box.Dx(), h: box.Dy(), pix: pix}
}

func pixelBox(x0, y0, x1, y1 float32) image.Rectangle {
	return image.Rect(int(math.Floor(float64(x0))), int(math.Floor(float64(y0))), int(math.Ceil(float64(x1))), int(math.Ceil(float64(y1))))
}

// fill returns the coverage of an outline over the pixels of box.
func (e *gotextEngine) fill(f *gtFace, o font.GlyphOutline, k, dx float32, box image.Rectangle) []byte {
	ox, oy := dx-float32(box.Min.X), -float32(box.Min.Y)
	z := &e.raster
	z.Reset(box.Dx(), box.Dy())
	if !f.oblique {
		for _, s := range o.Segments {
			ax, ay := s.Args[0].X*k+ox, -s.Args[0].Y*k+oy
			switch s.Op {
			case ot.SegmentOpMoveTo:
				z.MoveTo(ax, ay)
			case ot.SegmentOpLineTo:
				z.LineTo(ax, ay)
			case ot.SegmentOpQuadTo:
				z.QuadTo(ax, ay, s.Args[1].X*k+ox, -s.Args[1].Y*k+oy)
			case ot.SegmentOpCubeTo:
				z.CubeTo(ax, ay, s.Args[1].X*k+ox, -s.Args[1].Y*k+oy, s.Args[2].X*k+ox, -s.Args[2].Y*k+oy)
			}
		}
	} else {
		at := func(p font.SegmentPoint) (float32, float32) {
			return (p.X+slant*p.Y)*k + ox, -p.Y*k + oy
		}
		for _, s := range o.Segments {
			ax, ay := at(s.Args[0])
			switch s.Op {
			case ot.SegmentOpMoveTo:
				z.MoveTo(ax, ay)
			case ot.SegmentOpLineTo:
				z.LineTo(ax, ay)
			case ot.SegmentOpQuadTo:
				bx, by := at(s.Args[1])
				z.QuadTo(ax, ay, bx, by)
			case ot.SegmentOpCubeTo:
				bx, by := at(s.Args[1])
				cx, cy := at(s.Args[2])
				z.CubeTo(ax, ay, bx, by, cx, cy)
			}
		}
	}
	n := box.Dx() * box.Dy()
	if cap(e.glyphPix) < n {
		e.glyphPix = make([]byte, n)
	}
	pix := e.glyphPix[:n]
	z.Mask(pix, box.Dx())
	return pix
}

// layers draws a color glyph of COLR version 0: its layers' outlines, each
// in a color of the font's first palette, or white for the text's color.
func (e *gotextEngine) layers(f *gtFace, layers tables.PaintColrLayersResolved, ppem, dx float32) bitmap {
	k := ppem / upemOf(f)
	var box image.Rectangle
	outlines := make([]cachedOutline, len(layers))
	for i, l := range layers {
		outlines[i] = f.outline(font.GID(l.GlyphID))
		box = box.Union(outlines[i].box(k, dx))
	}
	if box.Empty() || box.Dx() > maxGlyph || box.Dy() > maxGlyph {
		return bitmap{}
	}
	out := image.NewRGBA(image.Rect(0, 0, box.Dx(), box.Dy()))
	palette := f.face.CPAL[0]
	for i, l := range layers {
		if !outlines[i].ok {
			continue
		}
		c := tables.ColorRecord{Red: 255, Green: 255, Blue: 255, Alpha: 255}
		if int(l.PaletteIndex) < len(palette) {
			c = palette[l.PaletteIndex]
		}
		for j, cover := range e.fill(f, outlines[i].o, k, dx, box) {
			a := (int(cover)*int(c.Alpha) + 127) / 255
			p := out.Pix[4*j : 4*j+4]
			for n, v := range [4]uint8{c.Red, c.Green, c.Blue, 255} {
				p[n] = uint8((int(v)*a + int(p[n])*(255-a) + 127) / 255)
			}
		}
	}
	return bitmap{left: box.Min.X, top: box.Min.Y, w: box.Dx(), h: box.Dy(), pix: out.Pix, color: true}
}

// bitmap draws the PNG of a glyph, as of color emoji, scaled from the
// font's nearest size.
func (f *gtFace) bitmap(gid font.GID, ppem, dx float32) (bitmap, bool) {
	if f.bitmaps == nil {
		f.bitmaps = font.NewFace(f.src.font)
	}
	size := uint16(min(max(math.Round(float64(ppem)), 1), math.MaxUint16))
	if x, _ := f.bitmaps.Ppem(); x != size {
		f.bitmaps.SetPpem(size, size)
	}
	data, ok := f.bitmaps.GlyphDataBitmap(gid)
	if !ok || data.Format != font.PNG {
		return bitmap{}, false
	}
	ext, ok := f.bitmaps.GlyphExtents(gid)
	if !ok {
		return bitmap{}, false
	}
	img, err := png.Decode(bytes.NewReader(data.Data))
	if err != nil {
		return bitmap{}, false
	}
	k := ppem / upemOf(f)
	x0, y0 := ext.XBearing*k+dx, -ext.YBearing*k
	// Heights are negative: the bitmap goes down from its bearing.
	x1, y1 := x0+ext.Width*k, y0-ext.Height*k
	box := pixelBox(x0, y0, x1, y1)
	if box.Empty() || box.Dx() > maxGlyph || box.Dy() > maxGlyph {
		return bitmap{}, false
	}
	out := image.NewRGBA(image.Rect(0, 0, box.Dx(), box.Dy()))
	draw.CatmullRom.Scale(out, out.Bounds(), img, img.Bounds(), draw.Src, nil)
	return bitmap{left: box.Min.X, top: box.Min.Y, w: box.Dx(), h: box.Dy(), pix: out.Pix, color: true}, true
}
