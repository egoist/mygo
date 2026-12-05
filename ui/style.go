package ui

import (
	"math/bits"
	"reflect"
	"unsafe"

	"github.com/egoist/mygo/style"
)

// Style is how an element looks and lays out: one value, set with
// Element.Style, shared between elements and compared as a whole. The
// values of its fields are in package style (imported as s):
// ui.Style{Width: s.Fill, Align: s.Center, Padding: s.Pad(16)}. The zero
// value of every field means "not set", so that a literal names only what
// it sets and Style.With merges styles field by field. Text properties
// (Font, FontSize, FontWeight, Italic, TextColor, LineHeight, TextAlign,
// LetterSpacing, Underline, Strikethrough) are inherited by the text inside the element, as in CSS.
//
// The window keeps one copy of every distinct style: a thousand rows with
// the same style share it.
type cstyle struct {
	// Direction lays the children out side by side (Horizontal) or top to
	// bottom (Vertical, the default); Reverse lays them out the other way,
	// a row from its end, a column from its bottom, as CSS's row-reverse
	// and column-reverse: Justify's Start is then the end or the bottom.
	Direction style.Axis
	Reverse   bool
	// Width and Height size the element: a number of DIPs, Percent of the
	// parent's content box, Fill (all of it) or Auto (its content's size,
	// the default). Min and Max bound them.
	Width, Height       style.Length
	MinWidth, MinHeight style.Length
	MaxWidth, MaxHeight style.Length
	// Padding is the room inside the element's edges, around its
	// children; Margin the room outside them, which its parent keeps
	// around it, a side of s.AutoMargin taking the room left on it, as
	// CSS's margin: auto. Logical edges (Edges.Logical) swap their left
	// and right right to left.
	Padding style.Edges
	Margin  style.Edges
	// Gap is the room between the children: along the direction, between
	// the lines of a Wrap, and between the columns and the rows of a grid.
	// GapX and GapY set the room horizontally and vertically over it: a
	// row's GapX is between its children, its GapY between its lines.
	Gap        float32
	GapX, GapY float32
	// Wrap breaks the children onto more lines where they do not fit along
	// the direction, as chips do, the lines placed across it by
	// AlignContent; WrapReverse wraps them onto lines that stack the other
	// way, up in a row and to the start in a column.
	Wrap, WrapReverse bool
	// Grow takes a share of the room left in the parent's direction, in
	// proportion to the other children's; NoShrink keeps the element from
	// shrinking below its size when the room is short. In a row, none
	// shrinks below its widest word, or its MinWidth when set (CSS's
	// min-width: auto). A widget's own
	// Grow, as a list's, gives way to a Width or Height the app sets
	// along the parent's direction, unless the app sets Grow too.
	Grow     float32
	NoShrink bool
	// yieldGrow says along which axes (1 across, 2 down) the widget's own
	// Grow gives way to a size the app set.
	yieldGrow uint8
	// natural says the widget's Width and Height are the size of what it
	// shows, an Image's picture's, which give way to the app's insets on
	// both sides of an axis as an auto size does (composeStyle).
	natural bool
	// AspectRatio makes the element's height its width divided by it, or
	// its width its height times it when only the height is known, as
	// CSS's aspect-ratio: 16.0 / 9 for a video. With neither set, a column
	// that stretches it gives it its width: a card's square cover.
	AspectRatio float32
	// Align places the children across the direction (Stretch by
	// default), Justify along it; AlignSelf places the element in its
	// parent, over the parent's Align.
	Align     style.Alignment
	Justify   style.Alignment
	AlignSelf style.Alignment
	// AlignContent places the lines of a Wrap across the direction, and a
	// grid's rows down it, in the room they leave: Start by default for
	// lines, and for a grid's rows sharing the room among those that fit
	// their content; Stretch grows the lines to fill it.
	AlignContent style.Alignment

	// Columns and Rows lay the children out in a grid, as CSS grid does:
	// they fill its cells row by row, or go where ColumnStart and RowStart
	// put them, and the grid adds rows, fitting their content, as they
	// need them. s.Repeat(3, s.Fr(1)) is three columns of equal width,
	// s.Tracks(s.Fixed(220), s.Fr(1)) a sidebar and the rest. A grid's
	// Justify places its columns in the room they leave (sharing it among
	// those that fit their content when not set), AlignContent its rows;
	// JustifyItems places its children in their cells horizontally
	// (Stretch by default), Align vertically.
	Columns, Rows style.TrackList
	JustifyItems  style.Alignment
	// JustifySelf places the element in its grid cell horizontally, over
	// its grid's JustifyItems, as AlignSelf does vertically.
	JustifySelf style.Alignment
	// ColumnStart and RowStart put the element in a column and a row of
	// its grid, counting from 1 (0 places it); ColumnSpan and RowSpan
	// make it span that many, a negative span every track to the last the
	// grid sets.
	ColumnStart, RowStart, ColumnSpan, RowSpan int16
	// Position Absolute takes the element out of its parent's flow, and
	// places it by Top, Right, Bottom and Left from the parent's edges
	// inside its border (CSS's padding box), of which their percentages
	// are; Sticky leaves it in the flow and holds it that far in from the
	// edges of the scroll containers around it while its parent shows.
	// Otherwise they move the element from where its parent's flow puts
	// it, its siblings staying, as CSS's relative positioning. Start and
	// End are the left and the right, the right and the left right to
	// left, over Left and Right.
	Position                 style.PositionMode
	Top, Right, Bottom, Left style.Length
	Start, End               style.Length
	// Attach takes the element out of its parent's flow, as Absolute
	// does, and puts a point of it on a point of its parent's padding box
	// (s.Attach(s.AnchorTopRight, s.AnchorCenter): a badge centered on the
	// corner), which Top, Right, Bottom and Left then move it from.
	Attach style.Attachment
	// ZIndex orders the element among its siblings where they paint and
	// take the pointer, as CSS's z-index: a higher value paints above, a
	// negative one under its siblings, still above its parent's
	// background. The layout, Tab and assistive technology follow the
	// tree.
	ZIndex int16
	// Overflow clips the children to the element, or scrolls them.
	Overflow style.OverflowMode
	// SnapAlign marks a place where the scroll container around the
	// element comes to rest, if it snaps (Element.ScrollSnap): where the
	// element's Start, Center or End lines up with the container's content
	// box, as CSS's scroll-snap-align; SnapAlignX and SnapAlignY on one
	// axis only.
	SnapAlign, SnapAlignX, SnapAlignY style.Alignment
	// Invisible hides the element and what is inside it, which keep their
	// room but paint nothing and take neither the pointer, the focus nor
	// assistive technology, as CSS's visibility: hidden. Element.Hidden
	// takes the room away too.
	Invisible bool

	// Background fills the element; BorderWidth and BorderColor outline
	// it, inside its edges; Radius rounds its corners, and Corners each
	// corner by its own radius (s.Round(12, 12, 0, 0)), over Radius.
	// Borders sets the border's width on each side, over BorderWidth (a
	// line below a header: s.Pad(0, 0, 1, 0)), and BorderStyle draws it
	// Solid or Dashed.
	Background  style.Color
	BorderWidth float32
	Borders     style.Edges
	BorderStyle style.LineStyle
	BorderColor style.Color
	Radius      float32
	Corners     style.Corners
	// Gradient fills the element in place of Background: a
	// *LinearGradient, *RadialGradient or *ConicGradient, or *Stripes,
	// which paint over Background. BorderGradient paints the border in
	// place of BorderColor. A style holds them by pointer: make them
	// once, as package variables, as the styles of states are.
	Gradient       Gradient
	BorderGradient Gradient
	// Shadow is cast under the element (or inside it, Inset), and Shadows
	// after it, each over those before. A style that sets Shadows sets
	// all the shadows: merged over another (With), it takes off the
	// other's Shadow too, so that Shadows: &s.Shadows{} has none, as
	// CSS's box-shadow: none.
	Shadow  style.BoxShadow
	Shadows *[]style.BoxShadow
	// ClipInset clips the element and what is inside it, its shadows
	// included, to its box inset by so much on each side, as CSS's
	// clip-path: inset(): what the clip hides takes no clicks.
	ClipInset style.Inset
	// Opacity fades the element and what is inside it as one group, as
	// CSS's opacity does (opaque by default): what overlaps inside it,
	// children or its own background, renders into a layer drawn at the
	// opacity, rather than each faded through the others.
	Opacity style.Fraction
	// Pose moves, scales and turns the element and what is inside it
	// where it paints, after layout, and where the pointer finds it.
	Pose style.Transform
	// BackfaceHidden hides the element, and takes it from the pointer,
	// while its Pose turns its back to the viewer, as CSS's
	// backface-visibility: hidden: the two faces of a card turning over,
	// the back turned 180 degrees more than the front, show one at a time.
	BackfaceHidden bool
	// Collapse takes the element's room along its parent's direction
	// away, its height in a column or its width in a row, its content
	// clipped rather than laid out smaller: in an Enter or an Exit, it
	// grows in and collapses out, moving its siblings, and changing, it
	// opens and closes a panel, with a Transition.
	Collapse bool
	// Cursor is the pointer's shape over the element.
	Cursor style.CursorShape
	// Blur blurs the element and what is in it by that many DIPs, as an
	// Enter or Exit crossing through a blur. Its code comes with
	// transitions': it blurs in apps with a Transition.
	Blur float32

	// Font is the family of the text ("" inherits, and the theme's at the
	// top); FontSize its size in DIPs; FontWeight its weight, from 100 to
	// 900.
	Font       string
	FontSize   float32
	FontWeight style.Weight
	Italic     bool
	TextAlign  style.Alignment
	TextColor  style.Color
	// LineHeight is the height of a line as a multiple of FontSize.
	LineHeight    float32
	LetterSpacing float32
	// MaxLines cuts the text to that many lines, ending it with "…";
	// NoWrap keeps it on one line per paragraph.
	MaxLines int
	NoWrap   bool
	// Underline and Strikethrough draw lines along the text, as a link's
	// on hover: Hover: &ui.Style{Underline: true}.
	Underline, Strikethrough bool
	// FixedLineHeight is the height of a line in DIPs, whatever the font
	// size, over LineHeight: rows of text that line up with a grid.
	FixedLineHeight float32
	// WavyUnderline and DottedUnderline underline the text in a wave, as
	// spell checkers mark a word, or in dots. DecorationColor and
	// DecorationThickness are the color and thickness in DIPs of its
	// underlines and strikethroughs, and UnderlineOffset puts its
	// underlines that many DIPs below the baseline, or above it when
	// negative, as CSS's text-decoration-color, text-decoration-thickness
	// and text-underline-offset: a link underlined clear of the
	// descenders. Zero leaves them where the font puts them.
	WavyUnderline, DottedUnderline       bool
	DecorationColor                      style.Color
	DecorationThickness, UnderlineOffset float32
	// BaselineShift raises a run of a RichText that many DIPs above the
	// baseline, or lowers it when negative, as superscripts and
	// subscripts with a smaller FontSize: footnote references, exponents,
	// chemical formulas. The line makes room for it, and its underline
	// and strikethrough go with it. It moves an element in a RichText's
	// lines as much, as CSS's vertical-align: a formula reaching below the
	// baseline. It is not inherited.
	BaselineShift float32
	// TextBackground fills the lines of the text behind it, as a
	// highlight.
	TextBackground style.Color
	// TextStroke strokes the outlines of the glyphs under their fill
	// (NewTextStroke), a halo that keeps a label readable over what is
	// behind it, and TextShadow casts a shadow of them (NewTextShadow),
	// as a caption over a photo: the text of the elements inside takes
	// them too, unless it sets its own.
	TextStroke TextStroke
	TextShadow TextShadow
	// FontFeatures turns on OpenType features of the font by tag, or sets
	// them with tag=value, comma separated: "tnum" gives digits of one
	// width for numbers that change, "liga=0" turns ligatures off. A font
	// without a feature ignores it.
	FontFeatures string
	// TabSize puts tab stops every TabSize spaces of the font from the
	// start of each line, as CSS's tab-size: a code block's tabs indent 2
	// or 4 columns. Without it, tabs stop where the system's text stack
	// puts them, which differs between systems.
	TabSize float32
	// Balance wraps the element's text in lines of about the same length,
	// as CSS's text-wrap: balance, a heading of two lines splitting near
	// its middle; Pretty keeps the last line of each paragraph from
	// holding a single word, as text-wrap: pretty. Ellipsis ends text that
	// MaxLines cuts in place of "…". Like MaxLines, they apply to the
	// element's own text.
	Balance, Pretty bool
	Ellipsis        string
	// SelectionColor is the highlight of selected text in place of the
	// theme's Selection, as text on a colored bubble needs one that shows
	// on it; CaretColor the color of the caret of text inputs, as CSS's
	// caret-color, and PlaceholderColor that of the placeholder an empty
	// input shows, in place of the theme's TextMuted.
	SelectionColor, CaretColor, PlaceholderColor style.Color
	// CaretWidth is how wide the caret of text inputs is, in DIPs, 1
	// when 0: a terminal-like field's block or a thicker caret on a large
	// font. It is painted on whole device pixels, one at least; a
	// negative width hides the caret, as a field drawing its own does.
	CaretWidth float32

	// The styles merged over this one while the element is hovered,
	// pressed, has the focus, has the focus the keyboard gave it, is
	// disabled, checked or invalid (its value is not valid:
	// Element.Invalid, a Field's Error). FocusVisible is CSS's
	// :focus-visible, Focused its :focus: a ring or a highlight that
	// shows as Tab reaches the element, but not as a click does.
	// FocusWithin applies while the element or one inside it has the
	// focus, as CSS's :focus-within: a field's frame lit while its input
	// is typed in.
	//
	// GroupHover, GroupPressed and GroupFocusWithin apply while the
	// nearest group around the element (Element.Group) is hovered,
	// pressed (it or one inside it, as CSS's :active) or has the focus
	// inside it, as Tailwind's group-hover, group-active and
	// group-focus-within: a row's actions that show as the row is
	// hovered, with no binding.
	//
	// They merge in this order, each over those before it: GroupFocusWithin,
	// GroupHover, GroupPressed, FocusWithin, Hover, Pressed, Focused,
	// FocusVisible, Disabled, Checked, Invalid. An element's own states
	// win over its group's.
	//
	// Merging a style over another merges their states' styles field by
	// field too, as their own fields: the Hover an app gives a Link keeps
	// its underline. An empty one, &ui.Style{}, takes away the state's
	// style under it, as a widget's.
	Hover, Pressed, Focused, FocusVisible, Disabled, Checked, Invalid *cstyle
	FocusWithin, GroupHover, GroupPressed, GroupFocusWithin           *cstyle

	// Transition, a *Transition, animates the changes of the element's
	// style: of its states', its bindings', the theme's. Enter is the
	// style merged over this one that the element comes from as it
	// appears, and Exit the one it goes to as it leaves, with the
	// Transition. They merge as the states' styles do: an empty one
	// takes a widget's away, as a menu that should not move.
	Transition  TransitionValue
	Enter, Exit *cstyle
}

// With returns s with the fields o sets put over its own.
//
// (Not inlined: copying the large styles in and out at each call site,
// as styles of package variables are made, costs more than the call.)
//
//go:noinline
func (s cstyle) With(o cstyle) cstyle {
	s.merge(&o)
	return s
}

// merge puts the fields o sets over those of s: With, without copying
// the styles, which are large, in and out.
func (s *cstyle) merge(o *cstyle) {
	s.mergeOwn(o)
	s.mergeStates(o, nil)
}

// mergeOwn is merge of all but the states' styles.
func (s *cstyle) mergeOwn(o *cstyle) {
	if o.Direction != 0 {
		s.Direction = o.Direction
	}
	s.Reverse = s.Reverse || o.Reverse
	setLen := func(dst *style.Length, v style.Length) {
		if v != 0 {
			*dst = v
		}
	}
	setLen(&s.Width, o.Width)
	setLen(&s.Height, o.Height)
	setLen(&s.MinWidth, o.MinWidth)
	setLen(&s.MinHeight, o.MinHeight)
	setLen(&s.MaxWidth, o.MaxWidth)
	setLen(&s.MaxHeight, o.MaxHeight)
	if o.Padding.IsSet() {
		s.Padding = o.Padding
	}
	if o.Margin.IsSet() {
		s.Margin = o.Margin
	}
	setF := func(dst *float32, v float32) {
		if v != 0 {
			*dst = v
		}
	}
	setF(&s.Gap, o.Gap)
	setF(&s.GapX, o.GapX)
	setF(&s.GapY, o.GapY)
	s.Wrap = s.Wrap || o.Wrap
	s.WrapReverse = s.WrapReverse || o.WrapReverse
	setF(&s.Grow, o.Grow)
	s.NoShrink = s.NoShrink || o.NoShrink
	setF(&s.AspectRatio, o.AspectRatio)
	if o.Align != 0 {
		s.Align = o.Align
	}
	if o.Justify != 0 {
		s.Justify = o.Justify
	}
	if o.AlignSelf != 0 {
		s.AlignSelf = o.AlignSelf
	}
	if o.AlignContent != 0 {
		s.AlignContent = o.AlignContent
	}
	if o.Columns.Len() > 0 {
		s.Columns = o.Columns
	}
	if o.Rows.Len() > 0 {
		s.Rows = o.Rows
	}
	if o.JustifyItems != 0 {
		s.JustifyItems = o.JustifyItems
	}
	if o.JustifySelf != 0 {
		s.JustifySelf = o.JustifySelf
	}
	setI := func(dst *int16, v int16) {
		if v != 0 {
			*dst = v
		}
	}
	setI(&s.ColumnStart, o.ColumnStart)
	setI(&s.RowStart, o.RowStart)
	setI(&s.ColumnSpan, o.ColumnSpan)
	setI(&s.RowSpan, o.RowSpan)
	if o.Position != 0 {
		s.Position = o.Position
	}
	setLen(&s.Top, o.Top)
	setLen(&s.Right, o.Right)
	setLen(&s.Bottom, o.Bottom)
	setLen(&s.Left, o.Left)
	setLen(&s.Start, o.Start)
	setLen(&s.End, o.End)
	if o.Attach != 0 {
		s.Attach = o.Attach
	}
	setI(&s.ZIndex, o.ZIndex)
	if o.Overflow != 0 {
		s.Overflow = o.Overflow
	}
	if o.SnapAlign != 0 {
		s.SnapAlign = o.SnapAlign
	}
	if o.SnapAlignX != 0 {
		s.SnapAlignX = o.SnapAlignX
	}
	if o.SnapAlignY != 0 {
		s.SnapAlignY = o.SnapAlignY
	}
	s.Invisible = s.Invisible || o.Invisible
	if o.Background.IsSet() {
		s.Background = o.Background
	}
	setF(&s.BorderWidth, o.BorderWidth)
	if o.Borders.IsSet() {
		s.Borders = o.Borders
	}
	if o.BorderStyle != 0 {
		s.BorderStyle = o.BorderStyle
	}
	if o.BorderColor.IsSet() {
		s.BorderColor = o.BorderColor
	}
	setF(&s.Radius, o.Radius)
	if o.Corners.IsSet() {
		s.Corners = o.Corners
	}
	if o.Gradient != nil {
		s.Gradient = o.Gradient
	}
	if o.BorderGradient != nil {
		s.BorderGradient = o.BorderGradient
	}
	if o.Shadow != (style.BoxShadow{}) {
		s.Shadow = o.Shadow
	}
	if o.Shadows != nil {
		s.Shadow, s.Shadows = o.Shadow, o.Shadows
	}
	if o.ClipInset.IsSet() {
		s.ClipInset = o.ClipInset
	}
	if _, ok := o.Opacity.Value(); ok {
		s.Opacity = o.Opacity
	}
	if o.Pose != (style.Transform{}) {
		s.Pose = o.Pose
	}
	s.BackfaceHidden = s.BackfaceHidden || o.BackfaceHidden
	s.Collapse = s.Collapse || o.Collapse
	setF(&s.Blur, o.Blur)
	if o.Cursor != 0 {
		s.Cursor = o.Cursor
	}
	if o.Font != "" {
		s.Font = o.Font
	}
	setF(&s.FontSize, o.FontSize)
	if o.FontWeight != 0 {
		s.FontWeight = o.FontWeight
	}
	s.Italic = s.Italic || o.Italic
	if o.TextColor.IsSet() {
		s.TextColor = o.TextColor
	}
	setF(&s.LineHeight, o.LineHeight)
	setF(&s.LetterSpacing, o.LetterSpacing)
	if o.TextAlign != 0 {
		s.TextAlign = o.TextAlign
	}
	if o.MaxLines != 0 {
		s.MaxLines = o.MaxLines
	}
	s.NoWrap = s.NoWrap || o.NoWrap
	s.Underline = s.Underline || o.Underline
	s.Strikethrough = s.Strikethrough || o.Strikethrough
	s.mergeText(o)
	if o.Transition != nil {
		s.Transition = o.Transition
	}
}

// mergeStates merges the styles of o's states over those of s, field by
// field, as merge does s's own: the Hover an app gives a link keeps the
// link's underline. join, when not nil, makes the style of two merged,
// the same each time for the same two (styleTable.join).
func (s *cstyle) mergeStates(o *cstyle, join func(a, b *cstyle) *cstyle) {
	if o.Hover == nil && o.Pressed == nil && o.Focused == nil && o.FocusVisible == nil &&
		o.Disabled == nil && o.Checked == nil && o.Invalid == nil && o.Enter == nil && o.Exit == nil &&
		o.FocusWithin == nil && o.GroupHover == nil && o.GroupPressed == nil && o.GroupFocusWithin == nil {
		return
	}
	for _, p := range [...]struct{ dst, src **cstyle }{
		{&s.Hover, &o.Hover}, {&s.Pressed, &o.Pressed}, {&s.Focused, &o.Focused},
		{&s.FocusVisible, &o.FocusVisible}, {&s.Disabled, &o.Disabled}, {&s.Checked, &o.Checked},
		{&s.Invalid, &o.Invalid}, {&s.Enter, &o.Enter}, {&s.Exit, &o.Exit},
		{&s.FocusWithin, &o.FocusWithin}, {&s.GroupHover, &o.GroupHover},
		{&s.GroupPressed, &o.GroupPressed}, {&s.GroupFocusWithin, &o.GroupFocusWithin},
	} {
		*p.dst = mergeState(*p.dst, *p.src, join)
	}
}

// mergeState returns the style of a state, o merged over a: o where a is
// nil, empty or o itself, and where o is empty, which clears the state's
// style under it (Hover: &ui.Style{} takes a widget's hover look away).
func mergeState(a, o *cstyle, join func(a, b *cstyle) *cstyle) *cstyle {
	switch {
	case o == nil:
		return a
	case a == nil || a == o || *a == (cstyle{}) || *o == (cstyle{}):
		return o
	case join != nil:
		return join(a, o)
	}
	m := *a
	m.merge(o)
	return &m
}

// mergeText merges the text fields of o past the commonest, apart from
// merge to keep it short.
func (s *cstyle) mergeText(o *cstyle) {
	setF := func(dst *float32, v float32) {
		if v != 0 {
			*dst = v
		}
	}
	setC := func(dst *style.Color, v style.Color) {
		if v.IsSet() {
			*dst = v
		}
	}
	setF(&s.FixedLineHeight, o.FixedLineHeight)
	if o.WavyUnderline || o.DottedUnderline {
		s.WavyUnderline, s.DottedUnderline = o.WavyUnderline, o.DottedUnderline
	}
	setC(&s.DecorationColor, o.DecorationColor)
	setF(&s.DecorationThickness, o.DecorationThickness)
	setF(&s.UnderlineOffset, o.UnderlineOffset)
	setF(&s.BaselineShift, o.BaselineShift)
	setC(&s.TextBackground, o.TextBackground)
	if o.TextStroke != (TextStroke{}) {
		s.TextStroke = o.TextStroke
	}
	if o.TextShadow != (TextShadow{}) {
		s.TextShadow = o.TextShadow
	}
	if o.FontFeatures != "" {
		s.FontFeatures = o.FontFeatures
	}
	setF(&s.TabSize, o.TabSize)
	s.Balance = s.Balance || o.Balance
	s.Pretty = s.Pretty || o.Pretty
	if o.Ellipsis != "" {
		s.Ellipsis = o.Ellipsis
	}
	setC(&s.SelectionColor, o.SelectionColor)
	setC(&s.CaretColor, o.CaretColor)
	setC(&s.PlaceholderColor, o.PlaceholderColor)
	setF(&s.CaretWidth, o.CaretWidth)
}

// Styles merges styles, each over those before it.
func Styles(styles ...style.Attr) style.Attr {
	var s cstyle
	for _, o := range styles {
		s = style.Of(s, o)
	}
	return s
}

// The interaction states of an element, which pick the styles merged over
// its own.
const (
	stateHover uint8 = 1 << iota
	statePressed
	stateFocused
	stateDisabled
	stateChecked
	// stateFocusVisible is set with stateFocused when the focus came from
	// the keyboard, which shows the ring.
	stateFocusVisible
	// stateInvalid is set while the element's value is not valid
	// (Element.Invalid).
	stateInvalid
	// stateFocusWithin is set while the element or one inside it has the
	// focus (moveWithin).
	stateFocusWithin
)

// The states of the group around an element (Element.Group, groups.go),
// in node.grp, which pick its group styles: as states (node.states), they
// follow the element's own, shifted by 8.
const (
	groupFocusWithin uint8 = 1 << iota
	groupHover
	groupPressed
	// groupStates are the bits above.
	groupStates = groupFocusWithin | groupHover | groupPressed
	// groupDep says the node is in its group's list of dependents: its
	// style has group styles, and a group is around it.
	groupDep uint8 = 1 << 6
	// groupIs says the node is a group (Element.Group).
	groupIs uint8 = 1 << 7
)

// The states of a node as resolve takes them: its own, and its group's.
const (
	stateGroupFocusWithin = uint16(groupFocusWithin) << 8
	stateGroupHover       = uint16(groupHover) << 8
	stateGroupPressed     = uint16(groupPressed) << 8
)

// states returns the states that pick the node's style: its own, and its
// group's.
func (n *node) states() uint16 { return uint16(n.state) | uint16(n.grp&groupStates)<<8 }

// styleTable keeps one copy of every distinct style of a window, by id.
// Id 0 is the empty style.
//
// An id is a slot of the table and the slot's generation: the styles no
// element holds any more (a dragged width, an animated pose a binding
// gave) are swept between frames (sweep), and their slots made again
// under a new generation, so that an id kept by mistake past its sweep
// never names another style.
//
// Styles are told apart by their bytes (styleLayout), their strings by
// their text: applying one costs about what the fluent methods of styles
// before 1.0 did, a compare of memory, where hashing and comparing a
// style field by field cost more than all else in making an element.
// Styles equal by == but not by their bytes (+0 and -0) take two ids,
// which make an element do nothing again (styleDiff).
type styleTable struct {
	// ids finds styles by their hash (Style.hash): it maps a hash to the
	// last id with it, plus one, and same, by slot, to the id before it
	// with the same hash, plus one, 0 for none. A map keyed by Style
	// would link the hash Go makes for it, of each of its many fields,
	// into every app.
	ids  map[uint64]uint32
	same []uint32
	list []cstyle
	// gens are the generations of the slots; free are the slots swept.
	gens []uint16
	free []uint32
	// pinned are the slots of ids kept outside elements (a list's row
	// styles), which sweep keeps.
	pinned []bool
	// grown counts the styles made since the last sweep, which sweeps
	// once it passes next.
	grown, next int
	// resolved maps a style id, states and a direction (resolveKey) to the id of the
	// style with its states' styles merged over it, its logical sides
	// made physical.
	resolved map[uint64]uint32
	// logical says a style with sides that swap right to left was made.
	logical bool
	// joined are the styles of states merged (join), by the two merged,
	// so that merging the same styles makes the same style, and one id:
	// a binding giving the same Hover over a widget's restyles nothing.
	// Sweeps empty it.
	joined map[[2]*cstyle]*cstyle
	// recent are the ids of the styles last interned, plus one, which a
	// style the same to the byte finds without hashing it: the thousand
	// rows given one style, or two, each one after the other.
	recent [4]uint32
	turn   uint8
	// pairs are merges (merged), compositions (engine.composeStyle) and
	// diffs (diff) of two ids, by the two: what a thousand rows each make
	// again. Sweeps empty it, and a change of the theme's spacing
	// (composedAt) its compositions.
	pairs      *[256]stylePair
	composedAt float32
}

// A stylePair is an entry of styleTable.pairs: what op made of a and b,
// an id or styleDiff's bits, plus one.
type stylePair struct {
	a, b, op, id uint32
}

// The ops of stylePair.
const (
	pairMerge uint32 = iota
	pairCompose
	pairDiff
)

// An id's low styleSlotBits are its slot, the rest its generation.
const (
	styleSlotBits = 22
	styleSlotMask = 1<<styleSlotBits - 1
	styleGenMask  = 1<<(32-styleSlotBits) - 1
	// styleSweepAt is the fewest styles made between sweeps.
	styleSweepAt = 4096
)

func newStyleTable() styleTable {
	var empty cstyle
	return styleTable{ids: map[uint64]uint32{empty.hash(): 1}, same: []uint32{0}, list: []cstyle{empty},
		gens: []uint16{0}, pinned: []bool{true}, next: styleSweepAt, resolved: map[uint64]uint32{}, pairs: new([256]stylePair), composedAt: 1}
}

// merge puts o over s, as Style.merge, its states' styles merged the
// same each time for the same two (joined).
func (t *styleTable) merge(s, o *cstyle) {
	s.mergeOwn(o)
	s.mergeStates(o, t.join)
}

// join returns o merged over a, the same style each time for the same
// two.
func (t *styleTable) join(a, o *cstyle) *cstyle {
	k := [2]*cstyle{a, o}
	if m, ok := t.joined[k]; ok {
		return m
	}
	m := new(cstyle)
	*m = *a
	t.merge(m, o)
	if t.joined == nil {
		t.joined = map[[2]*cstyle]*cstyle{}
	}
	t.joined[k] = m
	return m
}

// pair returns the entry of pairs for op of a and b, which holds what op
// made of them when its id is not 0.
func (t *styleTable) pair(a, b, op uint32) *stylePair {
	h := (a*0x9e3779b1 ^ b*0x85ebca77 ^ op*0xc2b2ae3d) >> 24
	p := &t.pairs[h]
	if p.a != a || p.b != b || p.op != op {
		*p = stylePair{a: a, b: b, op: op}
	}
	return p
}

// merged returns the id of the style of b merged over that of a, as
// merge.
func (t *styleTable) merged(a, b uint32) uint32 {
	p := t.pair(a, b, pairMerge)
	if p.id == 0 {
		m := *t.get(a)
		t.merge(&m, t.get(b))
		p.id = t.internp(&m) + 1
	}
	return p.id - 1
}

// diff returns what an element must do again when its style goes from
// the style of a to that of b (styleDiff).
func (t *styleTable) diff(a, b uint32) uint32 {
	p := t.pair(a, b, pairDiff)
	if p.id == 0 {
		p.id = styleDiff(t.get(a), t.get(b)) + 1
	}
	return p.id - 1
}

// intern returns the id of s.
func (t *styleTable) intern(s cstyle) uint32 { return t.internp(&s) }

// internp returns the id of *s, which it copies. It may zero the padding
// of *s (canon).
func (t *styleTable) internp(s *cstyle) uint32 {
	for _, r := range t.recent {
		if r != 0 && sameBytes(s, &t.list[(r-1)&styleSlotMask]) {
			return r - 1
		}
	}
	id := t.find(s)
	t.recent[t.turn%uint8(len(t.recent))] = id + 1
	t.turn++
	return id
}

// find returns the id of *s, making one if no style is equal to it. It
// zeroes the padding of *s (canon).
func (t *styleTable) find(s *cstyle) uint32 {
	s.canon()
	h := s.hash()
	for i := t.ids[h]; i != 0; i = t.same[(i-1)&styleSlotMask] {
		if s.equal(&t.list[(i-1)&styleSlotMask]) {
			return i - 1
		}
	}
	if !t.logical && s.anyLogical() {
		t.logical = true
	}
	var id uint32
	if n := len(t.free); n > 0 {
		slot := t.free[n-1]
		t.free = t.free[:n-1]
		t.gens[slot] = (t.gens[slot] + 1) & styleGenMask
		id = slot | uint32(t.gens[slot])<<styleSlotBits
		t.list[slot], t.same[slot], t.pinned[slot] = *s, t.ids[h], false
	} else {
		id = uint32(len(t.list))
		if id > styleSlotMask {
			panic("ui: more than 4M distinct styles in a window")
		}
		t.list = append(t.list, *s)
		t.same = append(t.same, t.ids[h])
		t.gens = append(t.gens, 0)
		t.pinned = append(t.pinned, false)
	}
	t.ids[h] = id + 1
	t.grown++
	return id
}

// pin keeps the style of id through sweeps, for an id kept outside the
// elements, which sweep does not see.
func (t *styleTable) pin(id uint32) uint32 {
	t.pinned[id&styleSlotMask] = true
	return id
}

// sweepStyles frees the styles no element holds, between frames, but
// for those the inspector keeps the ids of (its edits').
func (e *engine) sweepStyles() {
	e.styles.sweep(func(keep func(uint32)) {
		for i := range e.nodes {
			n := &e.nodes[i]
			keep(n.base)
			keep(n.app)
			keep(n.style)
			keep(n.rstyle)
			if n.styled == appLayers {
				for _, l := range e.ext[i].layers {
					keep(uint32(l))
				}
			}
		}
		if inspectorBuilt && e.insp != nil {
			e.insp.keepStyles(keep)
		}
	})
}

// due reports whether enough styles were made since the last sweep to
// sweep again.
func (t *styleTable) due() bool { return t.grown > t.next }

// sweep frees the styles of the ids that neither an element (held, as
// each calls with its ids) nor a pin holds, and the resolved styles of
// those, between frames, when no id is held in a variable. It keeps the
// table within twice the styles held, and the new styles made between
// sweeps.
func (t *styleTable) sweep(held func(keep func(id uint32))) {
	live := make([]bool, len(t.list))
	copy(live, t.pinned)
	held(func(id uint32) {
		if slot := id & styleSlotMask; slot < uint32(len(live)) && t.gens[slot] == uint16(id>>styleSlotBits) {
			live[slot] = true
		}
	})
	// A resolved style lives while what it was resolved from does and an
	// element shows it.
	alive := func(id uint32) bool {
		slot := id & styleSlotMask
		return live[slot] && t.gens[slot] == uint16(id>>styleSlotBits)
	}
	for k, r := range t.resolved {
		if !alive(uint32(k>>resolveIDShift)) || !alive(r) {
			delete(t.resolved, k)
		}
	}
	free := make([]bool, len(t.list))
	for _, slot := range t.free {
		free[slot] = true
	}
	clear(t.ids)
	clear(t.joined)
	t.recent = [4]uint32{}
	clear(t.pairs[:])
	n := 0
	for slot := range t.list {
		switch {
		case free[slot]:
			continue
		case !live[slot]:
			t.list[slot] = cstyle{} // drops what it points to
			t.free = append(t.free, uint32(slot))
			continue
		}
		n++
		h := t.list[slot].hash()
		t.same[slot] = t.ids[h]
		t.ids[h] = uint32(slot) | uint32(t.gens[slot])<<styleSlotBits + 1
	}
	t.grown, t.next = 0, max(styleSweepAt, n)
}

// styleWords is the size of a Style in 8-byte words.
const styleWords = unsafe.Sizeof(cstyle{}) / 8

// styleLayout is where a Style holds its value, from its type: which
// bytes of a word are padding between fields (canon zeroes them), where
// its strings are, which compare by their text, and the spans of bytes
// between them. Pointers and interfaces compare by address, as == takes
// them.
var styleLayout = func() (l struct {
	// pads are the words with padding, and the bits of their fields'.
	pads []stylePad
	// strs are the offsets of the strings; spans the bytes between them.
	strs  []uintptr
	spans [][2]uintptr
	// strWords are where the strings' words go in hash's lanes.
	strWords []styleWord
}) {
	if unsafe.Sizeof(cstyle{})%8 != 0 || unsafe.Alignof(cstyle{}) != 8 {
		panic("ui: Style is not made of whole words")
	}
	var mask [styleWords]uint64
	var walk func(t reflect.Type, at uintptr)
	walk = func(t reflect.Type, at uintptr) {
		switch t.Kind() {
		case reflect.Struct:
			for i := range t.NumField() {
				f := t.Field(i)
				walk(f.Type, at+f.Offset)
			}
			return
		case reflect.Array:
			for i := range t.Len() {
				walk(t.Elem(), at+uintptr(i)*t.Elem().Size())
			}
			return
		case reflect.String:
			l.strs = append(l.strs, at)
		case reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
			reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
			reflect.Float32, reflect.Float64, reflect.Pointer, reflect.Interface, reflect.UnsafePointer:
		default:
			panic("ui: a Style holds a " + t.String())
		}
		for b := at; b < at+t.Size(); b++ {
			mask[b/8] |= 0xff << (b % 8 * 8)
		}
	}
	walk(reflect.TypeFor[cstyle](), 0)
	for i, m := range mask {
		if m != ^uint64(0) {
			l.pads = append(l.pads, stylePad{uint32(i), m})
		}
	}
	from := uintptr(0)
	for _, at := range l.strs {
		l.spans = append(l.spans, [2]uintptr{from, at})
		from = at + unsafe.Sizeof("")
		for w := at / 8; w < from/8; w++ {
			l.strWords = append(l.strWords, styleWordAt(int(w)))
		}
	}
	l.spans = append(l.spans, [2]uintptr{from, unsafe.Sizeof(cstyle{})})
	return l
}()

// A stylePad is a word of a Style with padding: its index, and the bits
// of the fields in it.
type stylePad struct {
	i    uint32
	keep uint64
}

// A styleWord is where a word of a Style goes in hash: its lane, and how
// far later words of the lane turn it.
type styleWord struct {
	lane, rot int
}

// styleWordAt returns where word i goes in hash's lanes.
func styleWordAt(i int) styleWord {
	steps := (int(styleWords) - 1 - i) / 8 // the lane's words after it
	return styleWord{i % 8, steps * 7 % 64}
}

// words returns the words of s.
func (s *cstyle) words() *[styleWords]uint64 { return (*[styleWords]uint64)(unsafe.Pointer(s)) }

// canon zeroes the padding between the fields of s, which copies of a
// style made field by field may not have kept zero, so that equal styles
// have the same bytes, but for the addresses of their strings.
func (s *cstyle) canon() {
	w := s.words()
	for _, p := range styleLayout.pads {
		w[p.i] &= p.keep
	}
}

// sameBytes reports whether a and b are the same to the byte, and so
// equal.
func sameBytes(a, b *cstyle) bool {
	return unsafe.String((*byte)(unsafe.Pointer(a)), unsafe.Sizeof(*a)) ==
		unsafe.String((*byte)(unsafe.Pointer(b)), unsafe.Sizeof(*b))
}

// equal reports whether s and o, both canon, are equal: the same bytes
// but for their strings, which have the same text.
func (s *cstyle) equal(o *cstyle) bool {
	if sameBytes(s, o) {
		return true
	}
	a, b := unsafe.Pointer(s), unsafe.Pointer(o)
	for _, sp := range styleLayout.spans {
		n := sp[1] - sp[0]
		if unsafe.String((*byte)(unsafe.Add(a, sp[0])), n) != unsafe.String((*byte)(unsafe.Add(b, sp[0])), n) {
			return false
		}
	}
	for _, at := range styleLayout.strs {
		if *(*string)(unsafe.Add(a, at)) != *(*string)(unsafe.Add(b, at)) {
			return false
		}
	}
	return true
}

// hash returns a hash of s, canon: of its bytes, and its strings' text
// in place of their addresses, so that equal styles hash the same.
//
// It folds the words into eight lanes, turning each lane as it goes, at
// a cycle a word, then mixes the lanes; equal styles hash the same, and
// the table compares those that collide.
func (s *cstyle) hash() uint64 {
	w := s.words()
	var a, b, c, d, e, f, g, h uint64
	i := 0
	for ; i+8 <= len(w); i += 8 {
		a = bits.RotateLeft64(a, 7) ^ w[i]
		b = bits.RotateLeft64(b, 7) ^ w[i+1]
		c = bits.RotateLeft64(c, 7) ^ w[i+2]
		d = bits.RotateLeft64(d, 7) ^ w[i+3]
		e = bits.RotateLeft64(e, 7) ^ w[i+4]
		f = bits.RotateLeft64(f, 7) ^ w[i+5]
		g = bits.RotateLeft64(g, 7) ^ w[i+6]
		h = bits.RotateLeft64(h, 7) ^ w[i+7]
	}
	lanes := [8]uint64{a, b, c, d, e, f, g, h}
	for ; i < len(w); i++ {
		lanes[i%8] = bits.RotateLeft64(lanes[i%8], 7) ^ w[i]
	}
	// The strings by their text: their words, which fold in as any
	// other, folded out.
	for k, at := range styleLayout.strs {
		p := unsafe.Add(unsafe.Pointer(s), at)
		for j, sw := range styleLayout.strWords[2*k : 2*k+2] {
			lanes[sw.lane&7] ^= bits.RotateLeft64(*(*uint64)(unsafe.Add(p, 8*j)), sw.rot)
		}
		if str := *(*string)(p); str != "" {
			lanes[k&7] ^= uint64(len(str)) | uint64(str[0])<<32 | uint64(str[len(str)/2])<<40 | uint64(str[len(str)-1])<<48
		}
	}
	mix := func(x, y uint64) uint64 {
		hi, lo := bits.Mul64(x^0xa0761d6478bd642f, y^0xe7037ed1a0b428db)
		return hi ^ lo
	}
	return mix(mix(lanes[0], lanes[1])^mix(lanes[2], lanes[3]), mix(lanes[4], lanes[5])^mix(lanes[6], lanes[7]))
}

// get returns the style of an id.
func (t *styleTable) get(id uint32) *cstyle { return &t.list[id&styleSlotMask] }

// radii returns the radii of the element's corners, in DIPs, from the
// top left clockwise: its Corners', or its Radius for each.
func (s *cstyle) radii() [4]float32 {
	if s.Corners.IsSet() {
		return s.Corners.Radii()
	}
	return [4]float32{s.Radius, s.Radius, s.Radius, s.Radius}
}

// hasStates reports whether the style changes with any of states.
func (s *cstyle) hasStates(states uint16) bool {
	return states&uint16(stateHover) != 0 && s.Hover != nil ||
		states&uint16(statePressed) != 0 && s.Pressed != nil ||
		states&uint16(stateFocused|stateFocusVisible) != 0 && s.Focused != nil ||
		states&uint16(stateFocusVisible) != 0 && s.FocusVisible != nil ||
		states&uint16(stateDisabled) != 0 && s.Disabled != nil ||
		states&uint16(stateChecked) != 0 && s.Checked != nil ||
		states&uint16(stateInvalid) != 0 && s.Invalid != nil ||
		states&^0xff != 0 && s.groupStyled() ||
		states&uint16(stateFocusWithin) != 0 && s.FocusWithin != nil
}

// groupStyled reports whether the style has styles of its group's states.
func (s *cstyle) groupStyled() bool {
	return s.GroupHover != nil || s.GroupPressed != nil || s.GroupFocusWithin != nil
}

// logical reports whether the style has sides that swap right to left:
// logical edges, Start or End.
func (s *cstyle) logical() bool {
	return s.Start != 0 || s.End != 0 || s.Padding.IsLogical() || s.Margin.IsLogical() || s.Borders.IsLogical()
}

// anyLogical reports whether the style or one of its states' has sides
// that swap right to left.
func (s *cstyle) anyLogical() bool {
	if s.logical() {
		return true
	}
	for _, st := range [...]*cstyle{s.Hover, s.Pressed, s.Focused, s.FocusVisible, s.Disabled, s.Checked, s.Invalid,
		s.FocusWithin, s.GroupHover, s.GroupPressed, s.GroupFocusWithin} {
		if st != nil && st.logical() {
			return true
		}
	}
	return false
}

// physical puts the logical sides of s where they go, right to left
// (rtl) or left to right: Start and End on Left and Right.
func (s *cstyle) physical(rtl bool) {
	s.Padding, s.Margin, s.Borders = s.Padding.Physical(rtl), s.Margin.Physical(rtl), s.Borders.Physical(rtl)
	start, end := &s.Left, &s.Right
	if rtl {
		start, end = end, start
	}
	if s.Start != 0 {
		*start = s.Start
	}
	if s.End != 0 {
		*end = s.End
	}
	s.Start, s.End = 0, 0
}

// resolveKey is the key of a resolved style (styleTable.resolved): the
// style's id over its states, over whether it was resolved right to left.
const resolveIDShift = 1 + 16

func resolveKey(id uint32, states uint16, rtl bool) uint64 {
	k := uint64(id)<<resolveIDShift | uint64(states)<<1
	if rtl {
		k |= 1
	}
	return k
}

// resolve returns the id of the style of id with the styles of states
// merged over it, its logical sides put where they go right to left (rtl)
// or left to right.
func (t *styleTable) resolve(id uint32, states uint16, rtl bool) uint32 {
	s := &t.list[id&styleSlotMask]
	logical := t.logical && s.anyLogical()
	if (states == 0 || !s.hasStates(states)) && !logical {
		return id
	}
	key := resolveKey(id, states, logical && rtl)
	if r, ok := t.resolved[key]; ok {
		return r
	}
	m := *s
	// The group's states first, the element's own over them.
	for _, st := range [...]struct {
		on    bool
		style *cstyle
	}{
		{states&stateGroupFocusWithin != 0, s.GroupFocusWithin},
		{states&stateGroupHover != 0, s.GroupHover},
		{states&stateGroupPressed != 0, s.GroupPressed},
		{states&uint16(stateFocusWithin) != 0, s.FocusWithin},
		{states&uint16(stateHover) != 0, s.Hover},
		{states&uint16(statePressed) != 0, s.Pressed},
		{states&uint16(stateFocused) != 0, s.Focused},
		{states&uint16(stateFocusVisible) != 0, s.FocusVisible},
		{states&uint16(stateDisabled) != 0, s.Disabled},
		{states&uint16(stateChecked) != 0, s.Checked},
		{states&uint16(stateInvalid) != 0, s.Invalid},
	} {
		if st.on && st.style != nil {
			m.merge(st.style)
		}
	}
	m.Hover, m.Pressed, m.Focused, m.FocusVisible, m.Disabled, m.Checked, m.Invalid = nil, nil, nil, nil, nil, nil, nil
	m.FocusWithin, m.GroupHover, m.GroupPressed, m.GroupFocusWithin = nil, nil, nil, nil
	if logical {
		m.physical(rtl)
	}
	r := t.intern(m)
	t.resolved[key] = r
	return r
}

// What a change of style makes the element do again.
const (
	dirtyLayout uint32 = 1 << iota
	dirtyText
	dirtyPaint
	dirtyAccess
	// dirtyInherit says the text properties its descendants inherit
	// changed.
	dirtyInherit
	// dirtyWindow says a virtual container (virtual.go) must place its
	// rows again: it scrolled, its items changed, or a row in it laid out
	// anew. Unlike dirtyLayout it does not climb as layout, as the
	// container's own size does not follow its rows': its ancestors get
	// only the high bit, which leads the layout pass down to it.
	dirtyWindow
	// dirtyRedraw says the node paints anew, as dirtyPaint does, but
	// what it renders into a layer of its own (Effect, Cache, Blur, a
	// group's fade) stays: its effect, its pose, its opacity or its blur
	// changed, or Repaint asked for its Draw, which a layer keeps. Its
	// ancestors get dirtyPaint's high bit.
	dirtyRedraw
)

// growIn returns the share of the room left the element takes in a parent
// laying out in rows (row) or in a column.
func (s *cstyle) growIn(row bool) float32 {
	if row && s.yieldGrow&1 != 0 || !row && s.yieldGrow&2 != 0 {
		return 0
	}
	return s.Grow
}

// styleDiff returns what the element must do again when its style goes
// from a to b.
func styleDiff(a, b *cstyle) uint32 {
	if a == b {
		return 0
	}
	var d uint32
	if a.Direction != b.Direction || a.Width != b.Width || a.Height != b.Height ||
		a.MinWidth != b.MinWidth || a.MinHeight != b.MinHeight || a.MaxWidth != b.MaxWidth ||
		a.MaxHeight != b.MaxHeight || a.Padding != b.Padding || a.Gap != b.Gap || a.Grow != b.Grow || a.yieldGrow != b.yieldGrow ||
		a.GapX != b.GapX || a.GapY != b.GapY || a.Wrap != b.Wrap || a.AlignContent != b.AlignContent ||
		a.Columns != b.Columns || a.Rows != b.Rows || a.JustifyItems != b.JustifyItems ||
		a.JustifySelf != b.JustifySelf || a.ColumnStart != b.ColumnStart || a.RowStart != b.RowStart ||
		a.ColumnSpan != b.ColumnSpan || a.RowSpan != b.RowSpan ||
		a.NoShrink != b.NoShrink || a.Align != b.Align || a.Justify != b.Justify ||
		a.AlignSelf != b.AlignSelf || a.Position != b.Position || a.Top != b.Top ||
		a.Right != b.Right || a.Bottom != b.Bottom || a.Left != b.Left || a.Overflow != b.Overflow ||
		a.BorderWidth != b.BorderWidth || a.Collapse != b.Collapse ||
		a.Reverse != b.Reverse || a.Margin != b.Margin || a.WrapReverse != b.WrapReverse ||
		a.AspectRatio != b.AspectRatio || a.Start != b.Start || a.End != b.End || a.Attach != b.Attach ||
		a.Borders != b.Borders || a.SnapAlign != b.SnapAlign ||
		a.SnapAlignX != b.SnapAlignX || a.SnapAlignY != b.SnapAlignY {
		d |= dirtyLayout | dirtyPaint
	}
	if a.Font != b.Font || a.FontSize != b.FontSize || a.FontWeight != b.FontWeight ||
		a.Italic != b.Italic || a.LineHeight != b.LineHeight || a.LetterSpacing != b.LetterSpacing ||
		a.TextAlign != b.TextAlign || a.MaxLines != b.MaxLines || a.NoWrap != b.NoWrap ||
		a.FixedLineHeight != b.FixedLineHeight || a.FontFeatures != b.FontFeatures || a.TabSize != b.TabSize ||
		a.Balance != b.Balance || a.Pretty != b.Pretty || a.Ellipsis != b.Ellipsis || a.BaselineShift != b.BaselineShift {
		d |= dirtyText | dirtyLayout | dirtyPaint | dirtyInherit
	}
	if a.TextColor != b.TextColor || a.Underline != b.Underline || a.Strikethrough != b.Strikethrough ||
		a.WavyUnderline != b.WavyUnderline || a.DottedUnderline != b.DottedUnderline ||
		a.DecorationColor != b.DecorationColor || a.DecorationThickness != b.DecorationThickness ||
		a.UnderlineOffset != b.UnderlineOffset || a.TextBackground != b.TextBackground ||
		a.TextStroke != b.TextStroke || a.TextShadow != b.TextShadow ||
		a.SelectionColor != b.SelectionColor || a.CaretColor != b.CaretColor ||
		a.PlaceholderColor != b.PlaceholderColor || a.CaretWidth != b.CaretWidth {
		d |= dirtyPaint | dirtyInherit
	}
	if a.Background != b.Background || a.BorderColor != b.BorderColor || a.Radius != b.Radius ||
		a.Shadow != b.Shadow || a.Opacity != b.Opacity || a.Cursor != b.Cursor || a.Pose != b.Pose ||
		a.Corners != b.Corners || a.Gradient != b.Gradient || a.BorderGradient != b.BorderGradient ||
		a.Shadows != b.Shadows || a.ClipInset != b.ClipInset ||
		a.BackfaceHidden != b.BackfaceHidden || a.Blur != b.Blur || a.BorderStyle != b.BorderStyle ||
		a.ZIndex != b.ZIndex {
		d |= dirtyPaint
	}
	if a.Invisible != b.Invisible {
		d |= dirtyPaint | dirtyAccess | dirtyInherit
	}
	return d
}
