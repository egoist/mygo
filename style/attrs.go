package style

//go:generate go run gen.go

import (
	"unsafe"

	"github.com/egoist/mygo/internal/reactive"
	sa "github.com/egoist/mygo/internal/styleattr"
)

// The attributes that set more than one unit, or take more than one
// value: edges and corners as CSS's shorthands take them, shadows, the
// parts of a pose, an attachment and the underlines. The attributes of
// one value each are generated (attrs_gen.go, from gen.go).

// f64 marks a number attribute's source as one of float64.
const f64 = 1 << 8

// readNumber returns the number a reactive number attribute reads.
func readNumber(a uint64, p unsafe.Pointer) float32 {
	if a&f64 != 0 {
		return float32(sa.Read[float64](sa.Src(a&0xff), p))
	}
	return sa.Read[float32](sa.Src(a), p)
}

// colorWords returns the words holding c.
func colorWords(c Color) (a, b uint64) {
	var w [2]uint64
	*(*Color)(unsafe.Pointer(&w)) = c
	return w[0], w[1]
}

// wordsColor returns the color the words hold.
func wordsColor(a, b uint64) Color {
	w := [2]uint64{a, b}
	return *(*Color)(unsafe.Pointer(&w))
}

// EdgesValue is what Padding, Margin and BorderWidth take: a number of
// DIPs for every side (more for the others, as CSS's shorthands), Edges,
// or a function, signal or memo giving one of them.
type EdgesValue interface {
	int | float32 | float64 | Edges | func() float32 | func() float64 | func() Edges |
		*reactive.Signal[float32] | *reactive.Signal[float64] | *reactive.Signal[Edges] |
		*reactive.Memo[float32] | *reactive.Memo[float64] | *reactive.Memo[Edges]
}

// The units of the sides of edges, from the top, and of its flags.
type edgeUnits struct {
	op                       [3]sa.Op // constant, constant logical, reactive
	off                      uintptr  // the edges' offset
	top, right, bottom, left uint8
	flags                    uint8
}

// edgesSrc marks the source of a reactive edges attribute as one of
// Edges, not of a number.
const edgesSrc = 1 << 9

// edgesAttr returns the attribute of edges set as v and more say, as
// CSS's padding takes them.
func edgesAttr[V EdgesValue](u *edgeUnits, v V, more []float32) Attr {
	var e Edges
	switch x := any(v).(type) {
	case int:
		e = Pad(append([]float32{float32(x)}, more...)...)
	case float32:
		e = Pad(append([]float32{x}, more...)...)
	case float64:
		e = Pad(append([]float32{float32(x)}, more...)...)
	case Edges:
		e = x
		e.set = true
	default:
		if len(more) > 0 {
			panic("style: s." + u.op[0].Name + " given a function, signal or memo and more values")
		}
		src, p, _ := numberSource(x)
		switch x := x.(type) {
		case func() Edges:
			src, p = uint64(sa.SrcFunc)|edgesSrc, sa.FuncPtr(x)
		case *reactive.Signal[Edges]:
			src, p = uint64(sa.SrcSignal)|edgesSrc, unsafe.Pointer(x)
		case *reactive.Memo[Edges]:
			src, p = uint64(sa.SrcMemo)|edgesSrc, unsafe.Pointer(x)
		}
		return sa.Make(&u.op[2], src, 0, p)
	}
	k := 0
	if e.logical {
		k = 1
	}
	return sa.Make(&u.op[k], w32(e.Top)|w32(e.Right)<<32, w32(e.Bottom)|w32(e.Left)<<32, nil)
}

// put writes the sides of edges and their flags.
func (u *edgeUnits) put(d unsafe.Pointer, e Edges) {
	sa.Put(d, u.off, uint(u.top), e.Top)
	sa.Put(d, u.off+4, uint(u.right), e.Right)
	sa.Put(d, u.off+8, uint(u.bottom), e.Bottom)
	sa.Put(d, u.off+12, uint(u.left), e.Left)
	sa.Put(d, sa.Units[u.flags].Off, uint(u.flags), [2]bool{true, e.logical})
}

// decodeEdges writes constant edges.
func decodeEdges(u *edgeUnits, d unsafe.Pointer, x *Attr, logical bool) {
	a, b, _ := sa.Words(x)
	u.put(d, Edges{Top: f32(a), Right: f32(a >> 32), Bottom: f32(b), Left: f32(b >> 32), set: true, logical: logical})
}

// evalEdges writes reactive edges.
func evalEdges(u *edgeUnits, d unsafe.Pointer, x *Attr) {
	a, _, p := sa.Words(x)
	if a&edgesSrc != 0 {
		e := sa.Read[Edges](sa.Src(a&0xff), p)
		e.set = true
		u.put(d, e)
		return
	}
	v := readNumber(a, p)
	u.put(d, Edges{Top: v, Right: v, Bottom: v, Left: v, set: true})
}

func edgeOps(name string, u *edgeUnits) [3]sa.Op {
	return [3]sa.Op{
		{Name: name, Unit: u.top, Decode: func(d unsafe.Pointer, x *Attr) { decodeEdges(u, d, x, false) }},
		{Name: name, Unit: u.top, Decode: func(d unsafe.Pointer, x *Attr) { decodeEdges(u, d, x, true) }},
		{Name: name, Kind: sa.KindReactive, Unit: u.top, Eval: func(d unsafe.Pointer, x *Attr) { evalEdges(u, d, x) }},
	}
}

var padding = &edgeUnits{off: sa.OffPaddingTop, top: sa.UPaddingTop, right: sa.UPaddingRight,
	bottom: sa.UPaddingBottom, left: sa.UPaddingLeft, flags: sa.UPaddingFlags}

var margin = &edgeUnits{off: sa.OffMarginTop, top: sa.UMarginTop, right: sa.UMarginRight,
	bottom: sa.UMarginBottom, left: sa.UMarginLeft, flags: sa.UMarginFlags}

var borders = &edgeUnits{off: sa.OffBordersTop, top: sa.UBordersTop, right: sa.UBordersRight,
	bottom: sa.UBordersBottom, left: sa.UBordersLeft, flags: sa.UBordersFlags}

func init() {
	padding.op = edgeOps("Padding", padding)
	margin.op = edgeOps("Margin", margin)
	borders.op = edgeOps("BorderWidth", borders)
}

// Padding is the room inside the element's edges, around its children,
// in DIPs, as CSS's padding takes it: one value for all four sides; two
// for the top and bottom, then the sides; three for the top, the sides,
// then the bottom; or four for the top, right, bottom and left. It takes
// Edges too, s.Padding(s.Pad(8, 12, 8, 24).Logical()) for sides that
// swap right to left, and a function, signal or memo of a number or of
// Edges. PaddingX, PaddingTop and the others set some sides.
func Padding[V EdgesValue](v V, more ...float32) Attr { return edgesAttr(padding, v, more) }

// Margin is the room outside the element's edges, which its parent keeps
// around it, as Padding takes it: a side of AutoMargin takes the room
// left on it, as CSS's margin: auto.
func Margin[V EdgesValue](v V, more ...float32) Attr { return edgesAttr(margin, v, more) }

// A side of edges: the units it writes, and whether it makes the edges
// logical.
type sideOp struct {
	op      [2]sa.Op
	units   [2]uint8 // the sides it sets, the second 0xff for one
	offs    [2]uintptr
	flags   uint8
	logical bool
}

func (s *sideOp) put(d unsafe.Pointer, v float32) {
	for i, u := range s.units {
		if u != 0xff {
			sa.Put(d, s.offs[i], uint(u), v)
		}
	}
	if s.logical {
		sa.Put(d, sa.Units[s.flags].Off, uint(s.flags), [2]bool{true, true})
	}
}

func sideAttr[V NumberValue](s *sideOp, v V) Attr { return numAttr(&s.op, v) }

func side(name string, flags uint8, logical bool, units ...uint8) *sideOp {
	s := &sideOp{flags: flags, logical: logical, units: [2]uint8{0xff, 0xff}}
	for i, u := range units {
		s.units[i], s.offs[i] = u, sa.Units[u].Off
	}
	s.op = [2]sa.Op{
		{Name: name, Unit: units[0], Decode: func(d unsafe.Pointer, x *Attr) { a, _, _ := sa.Words(x); s.put(d, f32(a)) }},
		{Name: name, Kind: sa.KindReactive, Unit: units[0], Eval: func(d unsafe.Pointer, x *Attr) { a, _, p := sa.Words(x); s.put(d, readNumber(a, p)) }},
	}
	return s
}

var (
	paddingX      = side("PaddingX", sa.UPaddingFlags, false, sa.UPaddingLeft, sa.UPaddingRight)
	paddingY      = side("PaddingY", sa.UPaddingFlags, false, sa.UPaddingTop, sa.UPaddingBottom)
	paddingTop    = side("PaddingTop", sa.UPaddingFlags, false, sa.UPaddingTop)
	paddingRight  = side("PaddingRight", sa.UPaddingFlags, false, sa.UPaddingRight)
	paddingBottom = side("PaddingBottom", sa.UPaddingFlags, false, sa.UPaddingBottom)
	paddingLeft   = side("PaddingLeft", sa.UPaddingFlags, false, sa.UPaddingLeft)
	paddingStart  = side("PaddingStart", sa.UPaddingFlags, true, sa.UPaddingLeft)
	paddingEnd    = side("PaddingEnd", sa.UPaddingFlags, true, sa.UPaddingRight)
	marginX       = side("MarginX", sa.UMarginFlags, false, sa.UMarginLeft, sa.UMarginRight)
	marginY       = side("MarginY", sa.UMarginFlags, false, sa.UMarginTop, sa.UMarginBottom)
	marginTop     = side("MarginTop", sa.UMarginFlags, false, sa.UMarginTop)
	marginRight   = side("MarginRight", sa.UMarginFlags, false, sa.UMarginRight)
	marginBottom  = side("MarginBottom", sa.UMarginFlags, false, sa.UMarginBottom)
	marginLeft    = side("MarginLeft", sa.UMarginFlags, false, sa.UMarginLeft)
	marginStart   = side("MarginStart", sa.UMarginFlags, true, sa.UMarginLeft)
	marginEnd     = side("MarginEnd", sa.UMarginFlags, true, sa.UMarginRight)
)

// PaddingX is the padding on the left and the right, the other sides
// staying.
func PaddingX[V NumberValue](v V) Attr { return sideAttr(paddingX, v) }

// PaddingY is the padding on the top and the bottom, the other sides
// staying.
func PaddingY[V NumberValue](v V) Attr { return sideAttr(paddingY, v) }

// PaddingTop is the padding on the top, the other sides staying.
func PaddingTop[V NumberValue](v V) Attr { return sideAttr(paddingTop, v) }

// PaddingRight is the padding on the right, the other sides staying.
func PaddingRight[V NumberValue](v V) Attr { return sideAttr(paddingRight, v) }

// PaddingBottom is the padding on the bottom, the other sides staying.
func PaddingBottom[V NumberValue](v V) Attr { return sideAttr(paddingBottom, v) }

// PaddingLeft is the padding on the left, the other sides staying.
func PaddingLeft[V NumberValue](v V) Attr { return sideAttr(paddingLeft, v) }

// PaddingStart is the padding where lines start, the left, or the right
// right to left, as CSS's padding-inline-start: it makes the padding's
// sides logical, its left the start and its right the end.
func PaddingStart[V NumberValue](v V) Attr { return sideAttr(paddingStart, v) }

// PaddingEnd is the padding where lines end, as PaddingStart.
func PaddingEnd[V NumberValue](v V) Attr { return sideAttr(paddingEnd, v) }

// MarginX is the margin on the left and the right, the other sides
// staying: s.MarginX(s.AutoMargin) centers the element across a column.
func MarginX[V NumberValue](v V) Attr { return sideAttr(marginX, v) }

// MarginY is the margin on the top and the bottom, the other sides
// staying.
func MarginY[V NumberValue](v V) Attr { return sideAttr(marginY, v) }

// MarginTop is the margin on the top, the other sides staying.
func MarginTop[V NumberValue](v V) Attr { return sideAttr(marginTop, v) }

// MarginRight is the margin on the right, the other sides staying.
func MarginRight[V NumberValue](v V) Attr { return sideAttr(marginRight, v) }

// MarginBottom is the margin on the bottom, the other sides staying.
func MarginBottom[V NumberValue](v V) Attr { return sideAttr(marginBottom, v) }

// MarginLeft is the margin on the left, the other sides staying: a row's
// child with s.MarginLeft(s.AutoMargin) goes to its end with those after
// it.
func MarginLeft[V NumberValue](v V) Attr { return sideAttr(marginLeft, v) }

// MarginStart is the margin where lines start, as PaddingStart.
func MarginStart[V NumberValue](v V) Attr { return sideAttr(marginStart, v) }

// MarginEnd is the margin where lines end, as PaddingStart.
func MarginEnd[V NumberValue](v V) Attr { return sideAttr(marginEnd, v) }

// numberSource returns the source of v if it is a function, signal or
// memo of a number, as a reactive number attribute holds it.
func numberSource(v any) (src uint64, p unsafe.Pointer, ok bool) {
	switch x := v.(type) {
	case func() float32:
		return uint64(sa.SrcFunc), sa.FuncPtr(x), true
	case *reactive.Signal[float32]:
		return uint64(sa.SrcSignal), unsafe.Pointer(x), true
	case *reactive.Memo[float32]:
		return uint64(sa.SrcMemo), unsafe.Pointer(x), true
	case func() float64:
		return uint64(sa.SrcFunc) | f64, sa.FuncPtr(x), true
	case *reactive.Signal[float64]:
		return uint64(sa.SrcSignal) | f64, unsafe.Pointer(x), true
	case *reactive.Memo[float64]:
		return uint64(sa.SrcMemo) | f64, unsafe.Pointer(x), true
	}
	return 0, nil, false
}

// constNumber returns v if it is a number.
func constNumber(v any) (float32, bool) {
	switch x := v.(type) {
	case int:
		return float32(x), true
	case float32:
		return x, true
	case float64:
		return float32(x), true
	}
	return 0, false
}

var borderWidthOps = [2]sa.Op{
	{Name: "BorderWidth", Unit: sa.UBorderWidth, Decode: func(d unsafe.Pointer, x *Attr) {
		a, _, _ := sa.Words(x)
		putBorderWidth(d, f32(a))
	}},
	{Name: "BorderWidth", Kind: sa.KindReactive, Unit: sa.UBorderWidth, Eval: func(d unsafe.Pointer, x *Attr) {
		a, _, p := sa.Words(x)
		putBorderWidth(d, readNumber(a, p))
	}},
}

// putBorderWidth writes the border's width, taking away the sides
// BorderWidth gave each.
func putBorderWidth(d unsafe.Pointer, v float32) {
	sa.Put(d, sa.OffBorderWidth, sa.UBorderWidth, v)
	for _, u := range [...]uint{sa.UBordersTop, sa.UBordersRight, sa.UBordersBottom, sa.UBordersLeft, sa.UBordersFlags} {
		sa.Clear(d, u)
	}
}

// BorderWidth outlines the element inside its edges, in DIPs, with
// BorderColor: one width for every side, or one for each, as Padding
// takes them (a line below a header: s.BorderWidth(0, 0, 1, 0)).
func BorderWidth[V EdgesValue](v V, more ...float32) Attr {
	if len(more) == 0 {
		if w, ok := constNumber(any(v)); ok {
			return sa.Make(&borderWidthOps[0], w32(w), 0, nil)
		}
		if src, p, ok := numberSource(any(v)); ok {
			return sa.Make(&borderWidthOps[1], src, 0, p)
		}
	}
	return edgesAttr(borders, v, more)
}

var radiusOps = [3]sa.Op{
	{Name: "Radius", Unit: sa.URadius, Decode: func(d unsafe.Pointer, x *Attr) {
		a, _, _ := sa.Words(x)
		sa.Put(d, sa.OffRadius, sa.URadius, f32(a))
		sa.Clear(d, sa.UCorners)
	}},
	{Name: "Radius", Kind: sa.KindReactive, Unit: sa.URadius, Eval: func(d unsafe.Pointer, x *Attr) {
		a, _, p := sa.Words(x)
		sa.Put(d, sa.OffRadius, sa.URadius, readNumber(a, p))
		sa.Clear(d, sa.UCorners)
	}},
	{Name: "Radius", Unit: sa.UCorners, Decode: func(d unsafe.Pointer, x *Attr) {
		a, b, _ := sa.Words(x)
		sa.Put(d, sa.OffCorners, sa.UCorners, Round(f32(a), f32(a>>32), f32(b), f32(b>>32)))
		sa.Clear(d, sa.URadius)
	}},
}

// CornersValue is what Radius takes: a radius, or a function, signal or
// memo of one.
type CornersValue interface {
	int | float32 | float64 | func() float32 | func() float64 |
		*reactive.Signal[float32] | *reactive.Signal[float64] | *reactive.Memo[float32] | *reactive.Memo[float64]
}

// Radius rounds the element's corners by v DIPs, or each by its own
// radius as CSS's border-radius takes them: the top left and bottom
// right, then the top right and bottom left; the top left, the top right
// and bottom left, then the bottom right; or the top left, top right,
// bottom right and bottom left (s.Radius(12, 12, 0, 0): a sheet's top).
func Radius[V CornersValue](v V, more ...float32) Attr {
	r, ok := constNumber(any(v))
	if !ok {
		if len(more) > 0 {
			panic("style: s.Radius given a function, signal or memo and more radii")
		}
		src, p, _ := numberSource(any(v))
		return sa.Make(&radiusOps[1], src, 0, p)
	}
	if len(more) == 0 {
		return sa.Make(&radiusOps[0], w32(r), 0, nil)
	}
	c := Round(append([]float32{r}, more...)...)
	return sa.Make(&radiusOps[2], w32(c.TopLeft)|w32(c.TopRight)<<32, w32(c.BottomRight)|w32(c.BottomLeft)<<32, nil)
}

// ShadowValue is what Shadow takes: a shadow, or a function, signal or
// memo of one.
type ShadowValue interface {
	BoxShadow | func() BoxShadow | *reactive.Signal[BoxShadow] | *reactive.Memo[BoxShadow]
}

// shadowList is the shadows of a Shadow given more than one.
type shadowList struct {
	first BoxShadow
	rest  *[]BoxShadow
}

var shadowOps = [2]sa.Op{
	{Name: "Shadow", Unit: sa.UShadow, Decode: func(d unsafe.Pointer, x *Attr) {
		_, _, p := sa.Words(x)
		l := (*shadowList)(p)
		sa.Put(d, sa.OffShadow, sa.UShadow, l.first)
		sa.Put(d, sa.OffShadows, sa.UShadows, l.rest)
	}},
	{Name: "Shadow", Kind: sa.KindReactive, Unit: sa.UShadow, Eval: func(d unsafe.Pointer, x *Attr) {
		a, _, p := sa.Words(x)
		sa.Put(d, sa.OffShadow, sa.UShadow, sa.Read[BoxShadow](sa.Src(a), p))
		sa.Clear(d, sa.UShadows)
	}},
}

// Shadow is the shadows the element casts, painted in order, each over
// those before it, outer ones under the background and inset ones over
// it, as CSS's box-shadow lists them. It sets all of them:
// s.Shadow(s.BoxShadow{}) casts none.
//
//	var raised = s.Shadow(
//		s.BoxShadow{Y: 1, Blur: 2, Color: s.RGBA(0, 0, 0, 0.12)},
//		s.BoxShadow{Y: 8, Blur: 24, Color: s.RGBA(0, 0, 0, 0.08)},
//	)
//
// It holds its shadows by pointer: share them as package variables.
func Shadow[V ShadowValue](v V, more ...BoxShadow) Attr {
	switch x := any(v).(type) {
	case BoxShadow:
		l := &shadowList{first: x}
		if len(more) > 0 {
			rest := append([]BoxShadow(nil), more...)
			l.rest = &rest
		}
		return sa.Make(&shadowOps[0], 0, 0, unsafe.Pointer(l))
	case func() BoxShadow:
		return sa.Make(&shadowOps[1], uint64(sa.SrcFunc), 0, sa.FuncPtr(x))
	case *reactive.Signal[BoxShadow]:
		return sa.Make(&shadowOps[1], uint64(sa.SrcSignal), 0, unsafe.Pointer(x))
	case *reactive.Memo[BoxShadow]:
		return sa.Make(&shadowOps[1], uint64(sa.SrcMemo), 0, unsafe.Pointer(x))
	}
	panic("unreachable")
}

var opacityOps = [2]sa.Op{
	{Name: "Opacity", Unit: sa.UOpacity, Decode: func(d unsafe.Pointer, x *Attr) {
		a, _, _ := sa.Words(x)
		sa.Put(d, sa.OffOpacity, sa.UOpacity, Frac(f32(a)))
	}},
	{Name: "Opacity", Kind: sa.KindReactive, Unit: sa.UOpacity, Eval: func(d unsafe.Pointer, x *Attr) {
		a, _, p := sa.Words(x)
		sa.Put(d, sa.OffOpacity, sa.UOpacity, Frac(readNumber(a, p)))
	}},
}

// Opacity fades the element and what is inside it as one group, from 0
// (not shown) to 1 (opaque, the default), as CSS's opacity does: what
// overlaps inside it, children or its own background, renders into a
// layer drawn at the opacity, rather than each faded through the others.
// An animated value fades it at paint, with no binding: ui.LiveOpacity.
func Opacity[V NumberValue](v V) Attr { return numAttr(&opacityOps, v) }

// TransformValue is what Pose takes: a transform, or a function, signal
// or memo of one.
type TransformValue interface {
	Transform | func() Transform | *reactive.Signal[Transform] | *reactive.Memo[Transform]
}

// The units of a pose, in the order of Transform's fields.
var poseUnits = [...]uint{
	sa.UPoseX, sa.UPoseY, sa.UPoseXPercent, sa.UPoseYPercent, sa.UPoseScale, sa.UPoseRotate,
	sa.UPoseOriginX, sa.UPoseOriginY, sa.UPoseScaleX, sa.UPoseScaleY, sa.UPoseSkewX, sa.UPoseSkewY,
	sa.UPoseRotateX, sa.UPoseRotateY, sa.UPoseZ, sa.UPosePerspective,
}

// putPose writes every part of a pose.
func putPose(d unsafe.Pointer, t *Transform) {
	*(*Transform)(unsafe.Add(d, sa.OffPoseX)) = *t
	for _, u := range poseUnits {
		sa.Mark(d, u)
	}
}

var poseOps = [2]sa.Op{
	{Name: "Pose", Unit: sa.UPoseX, Decode: func(d unsafe.Pointer, x *Attr) {
		_, _, p := sa.Words(x)
		putPose(d, (*Transform)(p))
	}},
	{Name: "Pose", Kind: sa.KindReactive, Unit: sa.UPoseX, Eval: func(d unsafe.Pointer, x *Attr) {
		a, _, p := sa.Words(x)
		t := sa.Read[Transform](sa.Src(a), p)
		putPose(d, &t)
	}},
}

// Pose moves, scales and turns the element and what is inside it where
// it paints, after layout, and where the pointer finds it: every part of
// it, those it does not set going back to none, so that
// s.Pose(s.Transform{}) takes away the pose of the attributes before
// it. Translate, X, Y, Scale, Rotate and the others set one part each,
// as CSS's translate, scale and rotate, which a state or a transition
// sets over the others:
//
//	s.Of(s.Scale(0.98), s.Hover(s.Y(-2)))
//
// An animated value poses it at paint, with no binding: ui.LivePose.
func Pose[V TransformValue](v V) Attr {
	switch x := any(v).(type) {
	case Transform:
		return sa.Make(&poseOps[0], 0, 0, unsafe.Pointer(&x))
	case func() Transform:
		return sa.Make(&poseOps[1], uint64(sa.SrcFunc), 0, sa.FuncPtr(x))
	case *reactive.Signal[Transform]:
		return sa.Make(&poseOps[1], uint64(sa.SrcSignal), 0, unsafe.Pointer(x))
	case *reactive.Memo[Transform]:
		return sa.Make(&poseOps[1], uint64(sa.SrcMemo), 0, unsafe.Pointer(x))
	}
	panic("unreachable")
}

// A part of a pose of one number.
func posePart(name string, off uintptr, u uint, conv func(float32) float32) [2]sa.Op {
	return [2]sa.Op{
		{Name: name, Unit: uint8(u), Decode: func(d unsafe.Pointer, x *Attr) {
			a, _, _ := sa.Words(x)
			sa.Put(d, off, u, conv(f32(a)))
		}},
		{Name: name, Kind: sa.KindReactive, Unit: uint8(u), Eval: func(d unsafe.Pointer, x *Attr) {
			a, _, p := sa.Words(x)
			sa.Put(d, off, u, conv(readNumber(a, p)))
		}},
	}
}

func same(v float32) float32 { return v }

// scaled is a scale as a Transform holds it, where 0 keeps the size: the
// least scale for 0, which shows nothing.
func scaled(v float32) float32 {
	if v == 0 {
		return 1e-6
	}
	return v
}

var (
	xOps           = posePart("X", sa.OffPoseX, sa.UPoseX, same)
	yOps           = posePart("Y", sa.OffPoseY, sa.UPoseY, same)
	scaleOps       = posePart("Scale", sa.OffPoseScale, sa.UPoseScale, scaled)
	scaleXOps      = posePart("ScaleX", sa.OffPoseScaleX, sa.UPoseScaleX, scaled)
	scaleYOps      = posePart("ScaleY", sa.OffPoseScaleY, sa.UPoseScaleY, scaled)
	rotateOps      = posePart("Rotate", sa.OffPoseRotate, sa.UPoseRotate, same)
	rotateXOps     = posePart("RotateX", sa.OffPoseRotateX, sa.UPoseRotateX, same)
	rotateYOps     = posePart("RotateY", sa.OffPoseRotateY, sa.UPoseRotateY, same)
	translateZOps  = posePart("TranslateZ", sa.OffPoseZ, sa.UPoseZ, same)
	perspectiveOps = posePart("Perspective", sa.OffPosePerspective, sa.UPosePerspective, same)
)

// X moves the element v DIPs right where it paints (Pose), the pose's
// other parts staying.
func X[V NumberValue](v V) Attr { return numAttr(&xOps, v) }

// Y moves the element v DIPs down where it paints (Pose), the pose's
// other parts staying: s.Enter(s.Opacity(0), s.Y(12)) comes up from
// below.
func Y[V NumberValue](v V) Attr { return numAttr(&yOps, v) }

// Scale scales the element by v where it paints (Pose), around its
// origin: s.Scale(0) shows nothing.
func Scale[V NumberValue](v V) Attr { return numAttr(&scaleOps, v) }

// ScaleX scales the element horizontally by v more, after Scale.
func ScaleX[V NumberValue](v V) Attr { return numAttr(&scaleXOps, v) }

// ScaleY scales the element vertically by v more, after Scale.
func ScaleY[V NumberValue](v V) Attr { return numAttr(&scaleYOps, v) }

// Rotate turns the element by v degrees, clockwise, around its origin
// (Pose).
func Rotate[V NumberValue](v V) Attr { return numAttr(&rotateOps, v) }

// RotateX turns the element in 3D around the horizontal axis through its
// origin, its top going away for positive degrees, as CSS's rotateX():
// see it in Perspective.
func RotateX[V NumberValue](v V) Attr { return numAttr(&rotateXOps, v) }

// RotateY turns the element in 3D around the vertical axis through its
// origin, its right side going away for positive degrees, as CSS's
// rotateY().
func RotateY[V NumberValue](v V) Attr { return numAttr(&rotateYOps, v) }

// TranslateZ moves the element v DIPs toward the viewer, as CSS's
// translateZ().
func TranslateZ[V NumberValue](v V) Attr { return numAttr(&translateZOps, v) }

// Perspective sees the element's 3D pose from v DIPs in front of it (800
// looks natural for a card turning over), without which a turn only
// looks narrower. Each element flattens its 3D pose into its parent's
// plane, as CSS's flat transform-style.
func Perspective[V NumberValue](v V) Attr { return numAttr(&perspectiveOps, v) }

// Two parts of a pose, set by a constant.
func posePair(name string, offX, offY uintptr, ux, uy uint, frac bool) sa.Op {
	return sa.Op{Name: name, Unit: uint8(ux), Decode: func(d unsafe.Pointer, x *Attr) {
		a, _, _ := sa.Words(x)
		if frac {
			sa.Put(d, offX, ux, Frac(f32(a)))
			sa.Put(d, offY, uy, Frac(f32(a>>32)))
			return
		}
		sa.Put(d, offX, ux, f32(a))
		sa.Put(d, offY, uy, f32(a>>32))
	}}
}

var (
	translateOp        = posePair("Translate", sa.OffPoseX, sa.OffPoseY, sa.UPoseX, sa.UPoseY, false)
	translatePercentOp = posePair("TranslatePercent", sa.OffPoseXPercent, sa.OffPoseYPercent, sa.UPoseXPercent, sa.UPoseYPercent, false)
	skewOp             = posePair("Skew", sa.OffPoseSkewX, sa.OffPoseSkewY, sa.UPoseSkewX, sa.UPoseSkewY, false)
	originOp           = posePair("Origin", sa.OffPoseOriginX, sa.OffPoseOriginY, sa.UPoseOriginX, sa.UPoseOriginY, true)
)

// Translate moves the element x DIPs right and y down where it paints
// (Pose), as CSS's translate: the elements around it stay where the
// layout put them. X and Y move it along one axis, and take a function,
// signal or memo.
func Translate(x, y float32) Attr { return sa.Make(&translateOp, w32(x)|w32(y)<<32, 0, nil) }

// TranslatePercent moves the element by x and y percent of its own width
// and height where it paints, as CSS's translate(-50%, -50%).
func TranslatePercent(x, y float32) Attr {
	return sa.Make(&translatePercentOp, w32(x)|w32(y)<<32, 0, nil)
}

// Skew slants the element by x degrees along the horizontal axis and y
// along the vertical, as CSS's skew().
func Skew(x, y float32) Attr { return sa.Make(&skewOp, w32(x)|w32(y)<<32, 0, nil) }

// Origin is the point the element scales and turns around: x and y are
// parts of its box from its left and top edges (0.5, 0.5, its center,
// by default), as CSS's transform-origin.
func Origin(x, y float32) Attr { return sa.Make(&originOp, w32(x)|w32(y)<<32, 0, nil) }

var attachOp = sa.Op{Name: "Attach", Unit: sa.UAttach, Decode: func(d unsafe.Pointer, x *Attr) {
	a, _, _ := sa.Words(x)
	sa.Put(d, sa.OffAttach, sa.UAttach, Attachment(a))
}}

// Attach takes the element out of its parent's flow, as Position
// Absolute does, and puts its point self on the point at of its parent's
// padding box: s.Attach(s.AnchorTopRight, s.AnchorCenter) centers a
// badge on its parent's top right corner, and s.Attach(s.AnchorBottomRight,
// s.AnchorBottomRight) puts a button in its bottom right corner. Top,
// Right, Bottom and Left then move it from there; it keeps its own size.
func Attach(at, self Anchor) Attr { return sa.Make(&attachOp, uint64(attachment(at, self)), 0, nil) }

// putUnderline writes a wavy or dotted underline, taking the other away
// when on.
func putUnderline(d unsafe.Pointer, on, wavy bool) {
	off, u, other := sa.OffWavyUnderline, uint(sa.UWavyUnderline), uint(sa.UDottedUnderline)
	if !wavy {
		off, u, other = sa.OffDottedUnderline, sa.UDottedUnderline, sa.UWavyUnderline
	}
	sa.Put(d, off, u, on)
	if on {
		sa.Clear(d, other)
	}
}

func wavyDottedOps(name string, wavy bool) [2]sa.Op {
	u := uint8(sa.UWavyUnderline)
	if !wavy {
		u = sa.UDottedUnderline
	}
	return [2]sa.Op{
		{Name: name, Unit: u, Decode: func(d unsafe.Pointer, x *Attr) { a, _, _ := sa.Words(x); putUnderline(d, a != 0, wavy) }},
		{Name: name, Kind: sa.KindReactive, Unit: u, Eval: func(d unsafe.Pointer, x *Attr) {
			a, _, p := sa.Words(x)
			putUnderline(d, sa.Read[bool](sa.Src(a), p), wavy)
		}},
	}
}

var (
	wavyOps   = wavyDottedOps("WavyUnderline", true)
	dottedOps = wavyDottedOps("DottedUnderline", false)
)

// WavyUnderline underlines the text in a wave, as spell checkers mark a
// word, over a DottedUnderline.
func WavyUnderline[V BoolValue](v V) Attr { return boolAttr(&wavyOps, v) }

// DottedUnderline underlines the text in dots, over a WavyUnderline.
func DottedUnderline[V BoolValue](v V) Attr { return boolAttr(&dottedOps, v) }
