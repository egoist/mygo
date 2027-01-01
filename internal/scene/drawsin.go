package scene

import "image"

// DrawsIn reports whether the operations of s from index from to index to
// draw inside r, in device pixels, but for the soft edge of a shadow.
func (s *Scene) DrawsIn(from, to int, r Rect) bool {
	in := image.Rect(int(r.X), int(r.Y), int(r.X+r.W), int(r.Y+r.H))
	if in.Empty() || from < 0 {
		return false
	}
	clips := []image.Rectangle{in}
	for i := from; i < min(to, len(s.Ops)); i++ {
		op := &s.Ops[i]
		switch op.Kind {
		case OpPushClip:
			b := op.Rect
			if op.Transform.Set {
				b = op.Transform.Bounds(b)
			}
			clips = append(clips, clips[len(clips)-1].Intersect(outset(b, 0)))
		case OpPopClip:
			if len(clips) > 1 {
				clips = clips[:len(clips)-1]
			}
		case OpShadow:
		default:
			if b, _ := opRawBounds(s, op, 0, len(s.GlyphTransforms) > 0); b.Overlaps(clips[len(clips)-1]) {
				return true
			}
		}
	}
	return false
}
