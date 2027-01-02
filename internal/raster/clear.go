package raster

import (
	"image"

	"github.com/egoist/mygo/internal/scene"
)

// lastOpaqueCover returns the index and clip depth of the last solid opaque
// fill in ops whose interior covers every pixel of area under clips that also
// cover area. Clearing area to that fill's color and starting after it skips
// all earlier draw operations.
func lastOpaqueCover(ops []scene.Op, area image.Rectangle) (idx, depth int, ok bool) {
	if area.Empty() || area.Min.X < 0 || area.Min.Y < 0 || area.Max.X > 1<<24 || area.Max.Y > 1<<24 {
		return -1, 0, false
	}
	ax0, ay0, ax1, ay1 := float32(area.Min.X), float32(area.Min.Y), float32(area.Max.X), float32(area.Max.Y)
	var bad [64]bool
	curDepth, badDepth := 0, 0
	idx = -1
	for i := range ops {
		op := &ops[i]
		switch op.Kind {
		case scene.OpPushClip:
			if curDepth < len(bad) {
				covers := clipCovers(op, area, ax0, ay0, ax1, ay1)
				bad[curDepth] = !covers
				if !covers {
					badDepth++
				}
			} else {
				badDepth++
			}
			curDepth++
		case scene.OpPopClip:
			if curDepth > 0 {
				curDepth--
				if curDepth >= len(bad) || bad[curDepth] {
					badDepth--
				}
			}
		case scene.OpFill:
			if badDepth == 0 && opaqueCovers(op, area, ax0, ay0, ax1, ay1) {
				idx, depth = i, curDepth
			}
		}
	}
	return idx, depth, idx >= 0
}

func opaqueCovers(op *scene.Op, area image.Rectangle, ax0, ay0, ax1, ay1 float32) bool {
	if op.Kind != scene.OpFill || op.Paint != scene.PaintSolid || op.Transform.Set ||
		op.Color.A != 255 || (op.Opacity != 0 && op.Opacity != 1) || op.BorderPaint {
		return false
	}
	rc := op.Rect
	if !(rc.X <= ax0 && rc.Y <= ay0 && rc.X+rc.W >= ax1 && rc.Y+rc.H >= ay1) {
		return false
	}
	bw := op.Border
	if op.BorderColor.A == 0 {
		bw = [4]float32{}
	}
	if !scene.HasBorder(bw) {
		return rectCovers(rc, op.Radii, op.Continuous, area, ax0, ay0, ax1, ay1)
	}
	radii := scene.Corners(rc, op.Radii, op.Continuous)
	innerRect, innerRadii := scene.InnerRadii(rc, radii, bw)
	if innerRect.Empty() {
		return false
	}
	sh := newShape(innerRect, innerRadii)
	lo, hi := solidSpan(&sh, ay0, ay1)
	return lo < hi && lo <= area.Min.X && hi >= area.Max.X
}

func clipCovers(op *scene.Op, area image.Rectangle, ax0, ay0, ax1, ay1 float32) bool {
	if op.Paint != scene.PaintSolid || op.Image != nil {
		return false
	}
	if op.Transform.Set {
		o := scene.MovedClipOp(op)
		if o.Transform.Set {
			return false
		}
		op = &o
	}
	return rectCovers(op.Rect, op.Radii, op.Continuous, area, ax0, ay0, ax1, ay1)
}

func rectCovers(rc scene.Rect, radii [4]float32, continuous bool, area image.Rectangle, ax0, ay0, ax1, ay1 float32) bool {
	if !(rc.X <= ax0 && rc.Y <= ay0 && rc.X+rc.W >= ax1 && rc.Y+rc.H >= ay1) {
		return false
	}
	if !hasRadii(radii) {
		return true
	}
	sh := newShape(rc, scene.Corners(rc, radii, continuous))
	lo, hi := solidSpan(&sh, ay0, ay1)
	return lo < hi && lo <= area.Min.X && hi >= area.Max.X
}
