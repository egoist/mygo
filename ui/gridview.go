package ui

import (
	"math"

	"github.com/egoist/mygo/internal/reactive"
	"github.com/egoist/mygo/style"
)

// gridChunk is a row of a GridView: the items from start, cols of them,
// as of the items' generation gen.
type gridChunk struct {
	start, cols int
	gen         uint32
}

// The look of grids.
var (
	gridStyle     = Style{Overflow: style.Scroll, Grow: 1, Padding: style.Pad(8), Gap: 8}
	gridCellStyle = Style{Grow: 1, Width: style.Px(0), Radius: 6, Padding: style.Pad(6), Align: style.Center, Justify: style.Center, Overflow: style.Clip}
)

// GridElement is a GridView.
type GridElement[T any, K comparable] struct {
	Element
	v        *virtual[gridChunk, int]
	ch       *choice[K]
	items    []T
	key      func(T) K
	label    func(T) string
	activate func(T)
	focus    *Signal[bool]
	styles   chosenStyles
	// cols is how many items a row takes, minW and cellH the size of the
	// cells, and gen the generation of the items.
	cols        int
	minW, cellH float32
	gen         uint32
	// reorder moves items dragged (Reorder); held is a press on an item
	// chosen among several, which chooses it alone as it is released.
	reorder func(items []int, to int)
	held    bool
}

// GridView returns a grid of items, as Photos' library and Finder's icon
// view: as many columns as fit cells at least 120 DIPs wide (CellSize),
// which share the width left, in rows made only as they show, so grids of
// millions of items are as fast as small ones. cell makes the content of
// an item's cell; the grid's Gap spaces them. With Select a click or the
// arrow keys, in both directions, choose an item, with SelectMany several.
//
//	ui.GridView(app.photos, func(p Photo) int { return p.ID }, func(p Photo, r ui.ListRow) {
//		ui.Text(p.Name)
//	}).CellSize(140, 120).Select(app.photo)
func GridView[T any, K comparable, V ListValue[T]](items V, key func(T) K, cell func(item T, r ListRow)) *GridElement[T, K] {
	key = hashableKey(key)
	c := cur()
	e := c.e
	v, el := newVirtual(c, func(ch gridChunk) int { return ch.start }, gridStyle)
	g := &GridElement[T, K]{Element: el, v: v, key: key, focus: NewSignal(false), cols: 1, minW: 120, cellH: 120}
	el.Role(RoleList)
	v.fixed = g.cellH
	v.role = 0
	v.same = func(a, b gridChunk) bool { return a == b }
	v.at = func(i int) gridChunk { return gridChunk{i * g.cols, g.cols, g.gen} }
	v.rowStyle = e.styles.pin(e.styles.intern(Style{Direction: style.Horizontal, Align: style.Stretch}))
	t := &e.styles
	g.styles = chosenStyles{t.pin(t.intern(gridCellStyle)), t.pin(t.intern(gridCellStyle.With(chosenDim))), t.pin(t.intern(gridCellStyle.With(chosenFocus)))}
	v.sized = func(w float32) {
		gap := e.style(el.id).Gap
		cols := max(1, int(math.Floor(float64((w+gap)/(g.minW+gap)))))
		if cols == g.cols {
			return
		}
		// The rows in view keep their first items.
		first := v.anchor * g.cols
		g.cols = cols
		v.count(g.rows())
		v.anchor, v.off, v.keyed = first/cols, 0, false
	}
	v.mount = func(r *vrow[gridChunk, int]) {
		st := t.intern(Style{Direction: style.Horizontal, Align: style.Stretch, Gap: e.style(el.id).Gap})
		e.n(r.node).base = st
		e.setStyle(r.node, st)
		for j := r.item.start; j < r.item.start+r.item.cols; j++ {
			if j >= len(g.items) {
				Box().Style(Style{Grow: 1, Width: style.Px(0)})
				continue
			}
			g.mountCell(c, j, cell)
		}
	}
	g.ch = &choice[K]{
		e:     e,
		count: func() int { return len(g.items) },
		key:   func(i int) K { return key(g.items[i]) },
		show:  func(i int) { v.show(i/g.cols, 0) },
		step:  g.step,
	}
	el.OnFocus(func(on bool) { g.focus.Set(on) })
	el.OnKey(func(k KeyEvent) bool { return g.ch.keyDown(k) || v.pageKeys(k) })
	// The menu key opens the menu of the item chosen.
	e.x(el.id).widget = g
	if e.rowMenu == nil {
		e.rowMenu = chosenRowMenu
	}
	bindItems(items, func(list []T) {
		g.items = list
		g.gen++
		v.setItems(g.rows())
		e.x(el.id).setSize = len(list)
	})
	return g
}

// rows returns how many rows the items take.
func (g *GridElement[T, K]) rows() int { return (len(g.items) + g.cols - 1) / g.cols }

// mountCell makes the cell of item j.
func (g *GridElement[T, K]) mountCell(c *Context, j int, cell func(item T, r ListRow)) {
	e := c.e
	item := g.items[j]
	k := g.key(item)
	el := c.add(kindBox).baseStyle(gridCellStyle).Role(RoleListItem)
	id := el.id
	x := e.x(id)
	x.posInSet, x.setSize = j+1, len(g.items)
	if g.label != nil {
		x.label = g.label(item)
	}
	el.OnPointer(func(ev PointerEvent) {
		if ev.Button != 0 {
			return
		}
		// The items may have changed since the cells were made: the cell
		// is its item's, wherever it went.
		i, ok := g.current(j, k)
		switch ev.Kind {
		case PointerRelease:
			if g.held {
				g.held = false
				if ok {
					g.ch.click(i, 0)
				}
			}
			return
		case PointerCancel:
			g.held = false
			return
		case PointerPress:
			if !ok {
				return
			}
		default:
			return
		}
		if g.reorder != nil && ev.Mods == 0 && ev.Clicks < 2 && g.ch.set != nil && g.ch.set.PeekLen() > 1 && g.ch.set.PeekHas(k) {
			// Dragging the items chosen keeps them.
			g.held = true
			return
		}
		g.ch.click(i, ev.Mods)
		if ev.Clicks == 2 && g.activate != nil {
			g.activate(g.items[i])
		}
	})
	if g.reorder != nil {
		el.DragFrom(func() any {
			if i, ok := g.current(j, k); ok {
				return g.itemDrag(i)
			}
			return nil
		})
	}
	e.x(id).menuPress = func() {
		if i, ok := g.current(j, k); ok {
			g.ch.menuPress(i)
		} else {
			e.menuGone = true
		}
	}
	if g.ch.sel != nil || g.ch.set != nil {
		bindChosen(e, id, k, g.ch.chosen, g.focus, &g.styles)
	}
	el.Children(func() { cell(item, ListRow{gridCell[K]{g.ch, j, k, el}}) })
}

// current returns the index of item k now, whose cell was made as item
// j: the app may have changed the items since.
func (g *GridElement[T, K]) current(j int, k K) (int, bool) {
	return findKey(len(g.items), func(i int) K { return g.key(g.items[i]) }, k, j, true)
}

// menuRow returns the cell of the item chosen that the keys move from, if
// it is made, for the menu key (menuRower).
func (g *GridElement[T, K]) menuRow() nodeID {
	i, ok := g.ch.cursor()
	if !ok || i >= len(g.items) || g.cols <= 0 {
		return 0
	}
	k := g.key(g.items[i])
	r := g.v.rows[i/g.cols*g.cols]
	if r == nil || r.item.gen != g.gen || !reactive.Untrack(func() bool { return g.ch.chosen(k) }) {
		return 0
	}
	cell := g.c.e.n(r.node).first
	for range i - r.item.start {
		if cell == 0 {
			return 0
		}
		cell = g.c.e.n(cell).next
	}
	return cell
}

// gridCell is what a cell's ListRow reads.
type gridCell[K comparable] struct {
	ch *choice[K]
	i  int
	k  K
	el Element
}

func (c gridCell[K]) index() int       { return c.i }
func (c gridCell[K]) selected() bool   { return c.ch.chosen(c.k) }
func (c gridCell[K]) element() Element { return c.el }

// step is how the keys move through the cells, in two directions.
func (g *GridElement[T, K]) step(i int, k Key) int {
	n, cols := len(g.items), g.cols
	if i < 0 {
		switch k {
		case KeyUp, KeyDown, KeyLeft, KeyRight, KeyHome:
			return 0
		}
	}
	switch k {
	case KeyRight:
		return i + 1
	case KeyLeft:
		return i - 1
	case KeyDown:
		if i+cols >= n && i/cols < (n-1)/cols {
			return n - 1 // to the last item, in the last row
		}
		return i + cols
	case KeyUp:
		return i - cols
	case KeyHome:
		return 0
	case KeyEnd:
		return n - 1
	case KeyPageDown, KeyPageUp:
		if macKeys {
			return -1
		}
		page := max(1, int(g.v.h/(g.cellH+g.v.gap))) * cols
		if k == KeyPageUp {
			return max(i-page, 0)
		}
		return min(i+page, n-1)
	}
	return -1
}

// CellSize makes the cells at least minWidth wide, sharing the width
// left, and height high.
func (g *GridElement[T, K]) CellSize(minWidth, height float32) *GridElement[T, K] {
	g.minW, g.cellH = max(minWidth, 1), max(height, 1)
	g.v.fixed = g.cellH
	g.v.w = -1 // the columns are fitted again
	g.c.e.mark(g.id, dirtyLayout)
	return g
}

// Select lets the user choose an item, with a click or the arrow keys.
// sel holds its key, which the app may set too: a key no item has chooses
// none.
func (g *GridElement[T, K]) Select(sel *Signal[K]) *GridElement[T, K] {
	g.ch.sel, g.ch.appSel = sel, true
	if g.ch.set == nil {
		g.ch.selector = NewSelector[K](sel)
	}
	// Assistive technology sees a grid choosing its items.
	g.c.e.x(g.id).states |= accessSelectable
	return g
}

// SelectMany lets the user choose several items, as a List's SelectMany
// does rows.
func (g *GridElement[T, K]) SelectMany(set *Set[K]) *GridElement[T, K] {
	g.ch.set, g.ch.selector = set, nil
	if g.ch.sel == nil {
		var zero K
		g.ch.sel = reactive.NewSignal(zero)
	}
	g.c.e.x(g.id).states |= accessSelectable | accessMultiselectable
	return g
}

// MenuKeepsSelection leaves the items chosen as they are for a
// right-click, as a List's MenuKeepsSelection does.
func (g *GridElement[T, K]) MenuKeepsSelection() *GridElement[T, K] {
	g.ch.keepOnMenu = true
	return g
}

// OnActivate runs fn with an item double clicked, or chosen when Enter
// is pressed.
func (g *GridElement[T, K]) OnActivate(fn func(item T)) *GridElement[T, K] {
	g.activate = fn
	g.ch.activate = func(i int) { fn(g.items[i]) }
	return g
}

// ItemLabel names the items: assistive technology reads a cell's name,
// and typing the first letters of a name chooses its item.
func (g *GridElement[T, K]) ItemLabel(fn func(T) string) *GridElement[T, K] {
	g.label = fn
	g.ch.label = func(i int) string { return fn(g.items[i]) }
	return g
}

// ScrollTo scrolls the grid to show the item of index i, as a List's
// ScrollTo does a row, gliding there given an Animation.
func (g *GridElement[T, K]) ScrollTo(i int, align style.Align, a ...Animation) {
	if g.Valid() {
		g.v.glideTo(i/max(g.cols, 1), align, a)
	}
}

// Style sets the element's style, as Element.Style does.
func (g *GridElement[T, K]) Style[V StyleValue](v V) *GridElement[T, K] {
	g.Element.Style(v)
	return g
}

// Label names the element for assistive technology, as Element.Label
// does.
func (g *GridElement[T, K]) Label[V StringValue](v V) *GridElement[T, K] {
	g.Element.Label(v)
	return g
}
