package ui

import (
	"fmt"
	"image"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"

	sty "github.com/egoist/mygo/style"
)

// lcNode is an element of a random tree: its kind, a choice for each of
// the styles lcStyles sets, its text and its children, each in a signal,
// so that the tree laid out frame after frame changes as the model does.
type lcNode struct {
	id       int
	kind     int // lcBox, lcText, lcInput, lcRich
	text     *Signal[int]
	styles   *Signal[[]uint8]
	children *Signal[[]*lcNode]
	value    *Signal[string]
}

const (
	lcBox = iota
	lcText
	lcInput
	lcRich
)

var lcTexts = []string{"", "7", "Hello", "a line of text that wraps in a narrow box", "two\nlines", "مرحبا بالعالم", "1234567890"}

// lcStyles are the styles of the random trees' elements, each a list of
// choices, the first of which sets nothing.
var lcStyles = [][]func(s *cstyle){
	{nil, func(s *cstyle) { s.Direction = sty.Horizontal }, func(s *cstyle) { s.Columns = sty.Repeat(2, sty.Fr(1)) },
		func(s *cstyle) { s.Direction, s.Wrap = sty.Horizontal, true }, func(s *cstyle) { s.Reverse = true },
		func(s *cstyle) { s.Direction, s.WrapReverse = sty.Horizontal, true },
		func(s *cstyle) { s.Columns = sty.Tracks(sty.Fixed(40), sty.Fr(1), sty.Fr(2)) }},
	{nil, func(s *cstyle) { s.Padding = sty.Pad(4) }, func(s *cstyle) { s.Padding = sty.Pad(2, 8, 0, 3) },
		func(s *cstyle) { s.Padding = sty.Pad(0, 0, 0, 9).Logical() }},
	{nil, func(s *cstyle) { s.Margin = sty.Pad(5) }, func(s *cstyle) { s.Margin = sty.Pad(0, sty.AutoMargin) },
		func(s *cstyle) { s.Margin = sty.Pad(0, 0, 0, 7).Logical() }, func(s *cstyle) { s.Margin = sty.Pad(sty.AutoMargin, 3) }},
	{nil, func(s *cstyle) { s.Gap = 6 }, func(s *cstyle) { s.GapX, s.GapY = 3, 11 }},
	{nil, func(s *cstyle) { s.Width = 50 }, func(s *cstyle) { s.Width = 130 }, func(s *cstyle) { s.Width = sty.Percent(40) },
		func(s *cstyle) { s.Width = sty.Fill }},
	{nil, func(s *cstyle) { s.Height = 30 }, func(s *cstyle) { s.Height = 90 }, func(s *cstyle) { s.Height = sty.Percent(50) },
		func(s *cstyle) { s.Height = sty.Fill }},
	{nil, func(s *cstyle) { s.MinWidth = 60 }, func(s *cstyle) { s.MaxWidth = 80 }, func(s *cstyle) { s.MinHeight = 20 },
		func(s *cstyle) { s.MaxHeight = 40 }, func(s *cstyle) { s.MaxWidth = sty.Percent(50) }, func(s *cstyle) { s.MinWidth = sty.Px(0) }},
	{nil, func(s *cstyle) { s.Grow = 1 }, func(s *cstyle) { s.Grow = 2 }},
	{nil, func(s *cstyle) { s.NoShrink = true }},
	{nil, func(s *cstyle) { s.Justify = sty.Center }, func(s *cstyle) { s.Justify = sty.End }, func(s *cstyle) { s.Justify = sty.SpaceBetween },
		func(s *cstyle) { s.Justify = sty.SpaceEvenly }},
	{nil, func(s *cstyle) { s.Align = sty.Center }, func(s *cstyle) { s.Align = sty.End }, func(s *cstyle) { s.Align = sty.Start },
		func(s *cstyle) { s.Align = sty.Baseline }, func(s *cstyle) { s.Align = sty.Stretch }},
	{nil, func(s *cstyle) { s.AlignSelf = sty.Center }, func(s *cstyle) { s.AlignSelf = sty.End }, func(s *cstyle) { s.AlignSelf = sty.Baseline },
		func(s *cstyle) { s.JustifySelf = sty.End }},
	{nil, func(s *cstyle) { s.Position, s.Top, s.Left = sty.Absolute, sty.Px(4), sty.Px(6) },
		func(s *cstyle) { s.Position, s.Right, s.Bottom = sty.Absolute, sty.Px(3), sty.Px(9) },
		func(s *cstyle) { s.Position, s.Left, s.Right = sty.Absolute, sty.Percent(10), sty.Percent(20) },
		func(s *cstyle) { s.Position, s.Start, s.Top, s.Bottom = sty.Absolute, 5, sty.Px(0), sty.Px(0) },
		func(s *cstyle) { s.Attach = sty.Attach(sty.AnchorBottomEnd, sty.AnchorCenter) }},
	{nil, func(s *cstyle) { s.Overflow = sty.Scroll }, func(s *cstyle) { s.Overflow = sty.ScrollX }, func(s *cstyle) { s.Overflow = sty.Clip }},
	{nil, func(s *cstyle) { s.AspectRatio = 1.5 }},
	{nil, func(s *cstyle) { s.FontSize = 18 }, func(s *cstyle) { s.FontWeight = sty.Bold }, func(s *cstyle) { s.FontSize, s.LineHeight = 11, 1.6 },
		func(s *cstyle) { s.LetterSpacing = 1 }, func(s *cstyle) { s.TextAlign = sty.Center }, func(s *cstyle) { s.FixedLineHeight = 24 },
		func(s *cstyle) { s.Italic = true }},
	// What does not lay out.
	{nil, func(s *cstyle) { s.Pose = sty.Transform{X: 5, Y: 7} }, func(s *cstyle) { s.Background = sty.RGB(200, 0, 0) },
		func(s *cstyle) { s.TextColor = sty.RGB(0, 0, 200) }, func(s *cstyle) { s.Opacity = sty.Frac(0.5) },
		func(s *cstyle) { s.Radius = 4 }, func(s *cstyle) { s.Underline = true }},
	{nil, func(s *cstyle) { s.MaxLines = 1 }, func(s *cstyle) { s.NoWrap = true }, func(s *cstyle) { s.MaxLines, s.Ellipsis = 2, "~" },
		func(s *cstyle) { s.Balance = true }},
	{nil, func(s *cstyle) { s.ColumnSpan = 2 }, func(s *cstyle) { s.ColumnStart = 2 }, func(s *cstyle) { s.RowStart, s.RowSpan = 2, 2 }},
	{nil, func(s *cstyle) { s.BorderWidth = 3 }, func(s *cstyle) { s.Borders = sty.Pad(1, 0, 6, 2) }},
	{nil, func(s *cstyle) { s.Top = sty.Px(5) }, func(s *cstyle) { s.Left = sty.Px(-3) }, func(s *cstyle) { s.End = 4 },
		func(s *cstyle) { s.Position, s.Top = sty.Sticky, sty.Px(5) }},
	{nil, func(s *cstyle) { s.Invisible = true }, func(s *cstyle) { s.Collapse = true }},
}

// lcHidden is the index of the style choice that hides an element, past
// those of lcStyles.
var lcHidden = len(lcStyles)

// lcModel is a random tree changing at random.
type lcModel struct {
	rng  *rand.Rand
	root *lcNode
	ids  int
	w, h float32
	// at is the window's size as last laid out.
	at [2]float32
}

func newLCModel(seed uint64) *lcModel {
	m := &lcModel{rng: rand.New(rand.NewPCG(seed, 7)), w: 400, h: 300}
	m.root = m.newNode(lcBox)
	for range 12 {
		m.insert()
	}
	return m
}

func (m *lcModel) newNode(kind int) *lcNode {
	m.ids++
	styles := make([]uint8, len(lcStyles)+1)
	for i := range lcStyles {
		if m.rng.IntN(4) == 0 {
			styles[i] = uint8(m.rng.IntN(len(lcStyles[i])))
		}
	}
	if m.rng.IntN(12) == 0 {
		styles[lcHidden] = 1
	}
	return &lcNode{id: m.ids, kind: kind, text: NewSignal(m.rng.IntN(len(lcTexts))), styles: NewSignalFunc(styles, slices.Equal[[]uint8]),
		children: NewSignalFunc([]*lcNode(nil), slices.Equal[[]*lcNode]), value: NewSignal("")}
}

// all returns the nodes of the tree, with their parents.
func (m *lcModel) all() (nodes, parents []*lcNode) {
	var walk func(n, p *lcNode)
	walk = func(n, p *lcNode) {
		nodes, parents = append(nodes, n), append(parents, p)
		for _, c := range n.children.Peek() {
			walk(c, n)
		}
	}
	walk(m.root, nil)
	return nodes, parents
}

func (m *lcModel) insert() {
	var boxes []*lcNode
	nodes, _ := m.all()
	for _, n := range nodes {
		if n.kind == lcBox || n.kind == lcRich {
			boxes = append(boxes, n)
		}
	}
	p := boxes[m.rng.IntN(len(boxes))]
	kind := lcBox
	switch v := m.rng.IntN(12); {
	case v < 5:
		kind = lcText
	case v == 5:
		kind = lcInput
	case v == 6:
		kind = lcRich
	}
	if p.kind == lcRich {
		kind = lcText // only text goes inside text
	}
	kids := append([]*lcNode(nil), p.children.Peek()...)
	at := m.rng.IntN(len(kids) + 1)
	kids = append(kids[:at], append([]*lcNode{m.newNode(kind)}, kids[at:]...)...)
	p.children.Set(kids)
}

// mutate changes the tree at random, and tells how.
func (m *lcModel) mutate() string {
	nodes, parents := m.all()
	i := m.rng.IntN(len(nodes))
	n, p := nodes[i], parents[i]
	switch v := m.rng.IntN(18); {
	case v < 9:
		styles := append([]uint8(nil), n.styles.Peek()...)
		s := m.rng.IntN(len(styles))
		if s == lcHidden {
			styles[s] ^= 1
		} else {
			styles[s] = uint8(m.rng.IntN(len(lcStyles[s])))
		}
		n.styles.Set(styles)
		return fmt.Sprintf("style %d of n%d to %d", s, n.id, styles[s])
	case v < 12:
		n.text.Set(m.rng.IntN(len(lcTexts)))
		n.value.Set(lcTexts[m.rng.IntN(len(lcTexts))])
		return fmt.Sprintf("text of n%d", n.id)
	case v < 14:
		m.insert()
		return "insert"
	case v < 15 && p != nil:
		kids := append([]*lcNode(nil), p.children.Peek()...)
		for j, c := range kids {
			if c == n {
				kids = append(kids[:j], kids[j+1:]...)
				break
			}
		}
		p.children.Set(kids)
		return fmt.Sprintf("remove n%d", n.id)
	case v < 16 && p != nil && len(p.children.Peek()) > 1:
		kids := append([]*lcNode(nil), p.children.Peek()...)
		a, b := m.rng.IntN(len(kids)), m.rng.IntN(len(kids))
		kids[a], kids[b] = kids[b], kids[a]
		p.children.Set(kids)
		return fmt.Sprintf("swap in n%d", p.id)
	case v < 17:
		m.w, m.h = float32(200+m.rng.IntN(400)), float32(150+m.rng.IntN(300))
		return "window"
	}
	return "nothing"
}

func (n *lcNode) style() cstyle {
	var s cstyle
	for i, c := range n.styles.Get()[:lcHidden] {
		if c > 0 {
			lcStyles[i][c](&s)
		}
	}
	return s
}

func (n *lcNode) label() string { return "n" + strconv.Itoa(n.id) }

// build makes the element of n, and of what is inside it.
func (n *lcNode) build() {
	hidden := func() bool { return n.styles.Get()[lcHidden] != 0 }
	var el Element
	switch n.kind {
	case lcBox:
		el = Box().Children(func() { For(n.children, (*lcNode).label, (*lcNode).build) })
	case lcText:
		el = Text(func() string { return lcTexts[n.text.Get()] })
	case lcInput:
		el = TextInput(n.value).Element
	case lcRich:
		el = RichText(func() { For(n.children, (*lcNode).label, (*lcNode).build) })
	}
	el.Label(n.label()).Style(n.style).Hidden(hidden)
}

// lcBoxes returns the box of every element of the model as t shows it.
func lcBoxes(m *lcModel, tt *Tester) map[string]Rect {
	nodes, _ := m.all()
	out := make(map[string]Rect, len(nodes))
	for _, n := range nodes {
		if r, ok := tt.Find(n.label()); ok {
			out[n.label()] = r
		}
	}
	return out
}

// lcDiff tells how the boxes of a tree laid out frame after frame differ
// from those of one laid out anew.
func lcDiff(kept, fresh map[string]Rect) string {
	var d []string
	for k, r := range fresh {
		if kr, ok := kept[k]; !ok {
			d = append(d, fmt.Sprintf("%s missing, laid out anew at %v", k, r))
		} else if !nearRect(kr, r) {
			d = append(d, fmt.Sprintf("%s at %v, laid out anew at %v", k, kr, r))
		}
	}
	for k, r := range kept {
		if _, ok := fresh[k]; !ok {
			d = append(d, fmt.Sprintf("%s at %v, missing laid out anew", k, r))
		}
	}
	if len(d) > 4 {
		d = append(d[:4], fmt.Sprintf("and %d more", len(d)-4))
	}
	return strings.Join(d, "; ")
}

// A tree laid out frame after frame as it changes, by what the layout
// keeps of what did not change, is laid out as a tree made anew is.
func TestLayoutCacheMatches(t *testing.T) {
	seeds, frames := 30, 60
	if testing.Short() || raceEnabled {
		seeds = 8
	}
	var measured, made int
	for seed := range uint64(seeds) {
		m := newLCModel(seed)
		view := func() {
			Box().Style(sty.Width(sty.Fill), sty.Height(sty.Fill)).Children(m.root.build)
		}
		kept := NewTester(view, m.w, m.h)
		m.at = [2]float32{m.w, m.h}
		var log []string
		for f := range frames {
			if m.rng.IntN(3) > 0 {
				for range 1 + m.rng.IntN(3) {
					log = append(log, m.mutate())
				}
			} else {
				log = append(log, "unchanged")
			}
			before := kept.Stats()
			if m.at != [2]float32{m.w, m.h} {
				m.at = [2]float32{m.w, m.h}
				kept.Resize(m.w, m.h)
			} else {
				kept.Frame()
			}
			d := diff(kept.Stats(), before)
			measured += d.Measured
			fresh := NewTester(view, m.w, m.h)
			made += fresh.Stats().Measured
			if dd := lcDiff(lcBoxes(m, kept), lcBoxes(m, fresh)); dd != "" {
				if len(log) > 6 {
					log = log[len(log)-6:]
				}
				t.Fatalf("seed %d, frame %d, after %s: %s", seed, f, strings.Join(log, ", "), dd)
			}
		}
	}
	if measured >= made {
		t.Errorf("the trees kept measured %d elements, as many as laid out anew, %d: the layout kept nothing", measured, made)
	}
}

// What does not change the layout lays out nothing anew, and what changes
// it lays out what it changes.
func TestLayoutCacheReuses(t *testing.T) {
	dy, size := NewSignal[float32](0), NewSignal[float32](13)
	label, color := NewSignal("Row"), NewSignal(sty.RGB(0, 0, 0))
	tt := NewTester(func() {
		Box().Style(sty.Width(sty.Fill), sty.Height(sty.Fill), sty.Overflow(sty.Clip)).Children(func() {
			Column().Style(sty.Dynamic(func() sty.Attr { return sty.Of(sty.Y(dy.Get()), sty.FontSize(size.Get())) })).Children(func() {
				for i := range 100 {
					Row().Style(sty.Dynamic(func() sty.Attr { return sty.Of(sty.Height(28), sty.Gap(8), sty.TextColor(color.Get())) })).Children(func() {
						Text(func() string { return label.Get() + " " + strconv.Itoa(i) })
						Spacer()
						Text(strconv.Itoa(i * 7 % 100))
					})
				}
			})
		})
	}, 400, 300)
	frame := func(what string, want func(d Stats) bool) {
		t.Helper()
		before := tt.Stats()
		tt.Frame()
		if d := diff(tt.Stats(), before); !want(d) {
			t.Errorf("%s: measured %d, arranged %d, shaped %d", what, d.Measured, d.Arranged, d.Shaped)
		}
	}
	none := func(d Stats) bool { return d.Measured == 0 && d.Arranged == 0 && d.Shaped == 0 }
	frame("an unchanged frame", none)
	dy.Set(-40)
	frame("a column moved", none)
	color.Set(sty.RGB(255, 0, 0))
	frame("a text color", none)
	label.Set("Item")
	frame("the rows' first texts", func(d Stats) bool { return d.Shaped == 100 && d.Arranged >= 100 })
	size.Set(15)
	frame("the column's font size", func(d Stats) bool { return d.Shaped == 200 })
	frame("an unchanged frame again", none)
	before := tt.Stats()
	tt.Resize(500, 300)
	// The rows widen; their texts keep their shapes.
	if d := diff(tt.Stats(), before); d.Arranged < 100 || d.Shaped != 0 {
		t.Errorf("a wider window: arranged %d, shaped %d", d.Arranged, d.Shaped)
	}
}

// Each change lays out anew what it changes, as laying out anew does.
func TestLayoutCacheInvalidates(t *testing.T) {
	bitmap := NewBitmap(image.NewRGBA(image.Rect(0, 0, 20, 10)))
	v := NewSignal(false)
	pick := func(a, b float32) func() float32 {
		return func() float32 {
			if v.Get() {
				return b
			}
			return a
		}
	}
	cases := []struct {
		name   string
		build  func()
		change func(tt *Tester)
	}{
		{"a span's weight", func() {
			Row().Children(func() {
				RichText(func() {
					Text("plain ")
					Text("bold").Style(sty.Dynamic(func() sty.Attr { return sty.FontWeight(sty.Weight(pick(400, 800)())) }))
				})
				Text("after").Label("after")
			})
		}, nil},
		{"a bitmap's size", func() {
			Row().Children(func() { Image(bitmap); Text("after").Label("after") })
		}, func(*Tester) { bitmap.Update(image.NewRGBA(image.Rect(0, 0, 50, 30))) }},
		{"an inherited font size", func() {
			Column().Style(sty.Dynamic(func() sty.Attr { return sty.FontSize(pick(13, 20)()) })).Children(func() {
				Row().Children(func() { Text("deep").Label("deep"); Text("after").Label("after") })
			})
		}, nil},
		{"a direction", func() {
			Row().Style(sty.Width(300)).Children(func() { Text("one").Label("one"); Text("two").Label("two") })
		}, func(tt *Tester) { tt.SetDirection(RightToLeft) }},
		{"a grid's tracks", func() {
			Box().Style(sty.Dynamic(func() sty.Attr { return sty.Columns(sty.Tracks(sty.Fixed(pick(40, 90)()), sty.Fr(1))) })).Children(func() {
				Text("a").Label("a")
				Text("b").Label("b")
			})
		}, nil},
		{"keyed children reordered", func() {
			Row().Children(func() {
				For(func() []string {
					if v.Get() {
						return []string{"b", "wide one"}
					}
					return []string{"wide one", "b"}
				}, func(s string) string { return s }, func(s string) { Text(s).Label(s) })
			})
		}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v.Set(false)
			bitmap.Update(image.NewRGBA(image.Rect(0, 0, 20, 10)))
			view := func() { Column().Children(tc.build) }
			kept := NewTester(view, 300, 200)
			if tc.change != nil {
				tc.change(kept)
			} else {
				v.Set(true)
			}
			before := kept.Stats()
			kept.Frame()
			fresh := NewTester(view, 300, 200)
			if tc.name == "a direction" {
				fresh.SetDirection(RightToLeft)
			}
			for _, l := range []string{"after", "deep", "one", "two", "a", "b", "wide one"} {
				k, okK := kept.Find(l)
				f, okF := fresh.Find(l)
				if okK != okF || !nearRect(k, f) {
					t.Errorf("%s at %v, laid out anew at %v", l, k, f)
				}
			}
			if d := diff(kept.Stats(), before); d.Arranged == 0 && tc.name != "a direction" {
				t.Error("nothing was laid out anew")
			}
		})
	}
}
