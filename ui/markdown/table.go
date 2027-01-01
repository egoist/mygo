package markdown

import (
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/internal/tablehook"
	"github.com/egoist/mygo/ui/markdown/parser"
)

// tableState keeps a table's column widths, which only grow while the
// table is being written, so that its columns do not jump as its cells
// fill, and the widths of its cells' text, by the cells' rows.
type tableState struct {
	cols  *ui.Signal[tableCols]
	cells map[*blockRow]cellWidth
	// buf and minBuf are where a sync measures the natural and minimum widths.
	buf    []float32
	minBuf []float32
	base   spanStyle
	lines  bool
}

// tableCols are a table's column widths: natural widths capped by
// Theme.TableMaxColumn, and, when Theme.TableFill or Theme.TableFit is set,
// minimum widths (each column's widest unbreakable word) and their sums.
type tableCols struct {
	widths    []float32
	minWidths []float32
	sumNat    float32
	sumMin    float32
}

func equalTableCols(a, b tableCols) bool {
	return slices.Equal(a.widths, b.widths) && slices.Equal(a.minWidths, b.minWidths)
}

// cellWidth is the width of a cell's text as it was at a revision.
type cellWidth struct {
	rev      uint32
	end      int
	width    float32
	minWidth float32
}

// syncTable makes a table's rows and cells follow it, and its columns'
// widths their cells': as wide as their widest, up to
// Theme.TableMaxColumn, beyond which they wrap.
func (st *viewState) syncTable(r *blockRow, j int, base spanStyle) {
	d := st.doc
	th := &st.th
	b := d.Block(j)
	ts := r.tab
	if ts == nil {
		ts = &tableState{cols: ui.NewSignalFunc(tableCols{}, equalTableCols), cells: map[*blockRow]cellWidth{}}
		r.tab = ts
	}
	cols := len(b.Align)
	padX := th.em(th.TableCellPadding[0])
	maxW := th.em(th.TableMaxColumn)
	flex := th.TableFill || th.TableFit
	// The widths are measured in the table's buffers, and become the
	// columns' only as they change.
	widths := slices.Grow(ts.buf[:0], cols)[:cols]
	clear(widths)
	var minWidths []float32
	if flex {
		minWidths = slices.Grow(ts.minBuf[:0], cols)[:cols]
		clear(minWidths)
	}
	// A table that ends the document stays open once written.
	writing := b.Open && d.Streaming()
	if writing {
		cur := ts.cols.Peek()
		copy(widths, cur.widths)
		if flex {
			copy(minWidths, cur.minWidths)
		}
	}
	ts.buf = widths
	ts.minBuf = minWidths
	rows := st.kidsOf(r)
	keep := 0
	// For small tables, the regular sync costs less than managing a
	// retained prefix. A custom resolver may change an earlier cell.
	if len(rows.cur)*cols >= 256 && st.tableAppend && writing &&
		st.synced == nil && st.o.Block == nil && st.o.LinkIcon == nil &&
		st.o.InlineMath == nil && ts.base == base && ts.lines == st.o.PreserveLineBreaks {
		keep = min(tablehook.RetainedRows(d, j), len(rows.cur))
		// Rows near the end may have changed opacity even though their
		// source did not. Their last cell marks their end in the source.
		if keep > 0 && d.Block(j+keep*(cols+1)).End > st.tableStable {
			lo, hi := 0, keep
			for lo < hi {
				mid := (lo + hi + 1) / 2
				if d.Block(j+mid*(cols+1)).End <= st.tableStable {
					lo = mid
				} else {
					hi = mid - 1
				}
			}
			keep = lo
		}
	}
	ts.base, ts.lines = base, st.o.PreserveLineBreaks
	// Keep selection, copy and anchors able to find the retained rows.
	// These rows need no parsing, style updates or width lookups.
	for _, row := range rows.cur[:keep] {
		row.pass = st.pass
		for _, cell := range row.kidRows() {
			cell.pass = st.pass
		}
	}
	rows.n = keep
	for k := j + 1 + keep*(cols+1); k < b.Next; k = d.Block(k).Next {
		row := st.rowOf(r, k)
		if row.number == nil {
			row.number = ui.NewSignal(0)
		}
		row.number.Set(rows.n)
		rb := d.Block(k)
		s := base
		if rb.Header {
			s.weight = th.StrongWeight
		}
		cells := st.kidsOf(row)
		for cell := k + 1; cell < rb.Next && cells.n < cols; cell = d.Block(cell).Next {
			cr := st.rowOf(row, cell)
			if cr.number == nil {
				cr.number, cr.plain = ui.NewSignal(0), ui.NewSignal("")
			}
			cr.number.Set(cells.n)
			built := st.syncPara(cr, cell, s)
			cb := d.Block(cell)
			cw, ok := ts.cells[cr]
			if !ok || built && (cw.rev != cb.Revision() || cw.end != cb.End || cb.Healed() || !cr.para.fading) {
				// As wide as what the cell shows: its spans, code in its
				// own font, and its objects.
				w, minW := st.measure(&cr.para, s, flex)
				cw = cellWidth{cb.Revision(), cb.End, w, minW}
				ts.cells[cr] = cw
			}
			k := cells.n
			widths[k] = max(widths[k], min(cw.width, maxW)+2*padX+1)
			if flex {
				minWidths[k] = max(minWidths[k], min(cw.minWidth, maxW)+2*padX+1)
			}
			cells.add(cr)
		}
		if keep != 0 {
			for _, cell := range cells.cur {
				if cell.pass != st.pass {
					delete(ts.cells, cell)
				}
			}
		}
		st.setKids(row, &cells)
		rows.add(row)
	}
	if keep == 0 {
		st.setKids(r, &rows)
		for cr := range ts.cells {
			if cr.pass != st.pass {
				delete(ts.cells, cr)
			}
		}
	} else {
		for _, row := range rows.cur[keep:] {
			if row.pass != st.pass {
				delete(r.kidMap, row.key)
				for _, cell := range row.kidRows() {
					delete(ts.cells, cell)
				}
			}
		}
		publishKids(r, &rows)
	}
	next := tableCols{widths: widths}
	if flex {
		var sumNat, sumMin float32
		for k := range widths {
			minWidths[k] = min(minWidths[k], widths[k])
			sumNat += widths[k]
			sumMin += minWidths[k]
		}
		next.minWidths = minWidths
		next.sumNat = sumNat
		next.sumMin = sumMin
	}
	if !equalTableCols(next, ts.cols.Peek()) {
		next.widths = slices.Clone(widths)
		if flex {
			next.minWidths = slices.Clone(minWidths)
		}
		ts.cols.Set(next)
	}
}

// measure returns the width of paragraph p in base style s, on one line,
// and, when needMin is true, its minimum content width (its widest
// unbreakable word or inline object).
func (st *viewState) measure(p *para, s spanStyle, needMin bool) (width, minWidth float32) {
	th := &st.th
	spans := p.spans
	if len(p.objects) > 0 {
		// An object is as wide as it draws.
		spans = slices.Clone(spans)
		for _, pc := range p.pieces {
			if pc.obj > 0 {
				spans[pc.end-1].ObjectWidth = p.objects[pc.obj-1].w
			}
		}
	}
	attrs := style.Of(style.Font(th.Font), style.FontSize(th.FontSize), style.FontWeight(s.weight))
	width = st.c.ShapeRichText(spans, attrs, 0).Width
	if needMin {
		minWidth = min(st.c.ShapeRichTextWith(spans, attrs, ui.TextShape{Width: 0.01, NoBreakWords: true}).Width, width)
	}
	return width, minWidth
}

// A column rule paints only inside its cell. A Draw has unknown bounds
// after a resize, forcing offscreen cells and their text to paint too.
type columnRule struct {
	color  Color
	column *ui.Signal[int]
}

func (r columnRule) PaintMaterial(p *ui.Painter, b ui.Rect, _ [4]float32) {
	if r.column.Peek() == 0 {
		return
	}
	b.W = 1
	p.Fill(b, r.color, 0)
}

// table makes a table: rows of cells as wide as their columns, scrolling
// sideways when wider than the view.
func (st *viewState) table(r *blockRow) {
	th := &st.th
	ts := r.tab
	padX, padY := th.em(th.TableCellPadding[0]), th.em(th.TableCellPadding[1])
	border := th.TableBorder
	flex := th.TableFill || th.TableFit
	// With TableFill or TableFit, a horizontal scroll container resolves
	// the grid's percentage MinWidth/MaxWidth against the viewport while
	// still letting a fixed pixel MinWidth win over MaxWidth(Fill).
	var scroller ui.Element
	if flex {
		scroller = ui.Row()
	} else {
		scroller = ui.Column()
	}
	scroller.Style(style.Overflow(style.ScrollX), style.Align(style.Start)).Children(func() {
		gridStyle := style.Of(style.BorderWidth(1), style.BorderColor(border), style.Radius(th.em(0.3)), style.Overflow(style.Clip), style.NoShrink(true))
		if th.TableFill {
			gridStyle = style.Of(gridStyle,
				style.MinWidth(style.Fill),
				style.Width(func() float32 { return ts.cols.Get().sumMin + 2 }),
			)
		} else if th.TableFit {
			gridStyle = style.Of(gridStyle,
				style.MaxWidth(style.Fill),
				style.Width(func() float32 { return ts.cols.Get().sumNat + 2 }),
				style.MinWidth(func() float32 { return ts.cols.Get().sumMin + 2 }),
			)
		}
		grid := ui.Column().Style(gridStyle).Role(ui.RoleTable)
		grid.Children(func() {
			ui.For(kidsSignal(r), rowKey, func(row *blockRow) {
				header := row.key.header
				el := ui.Row().Role(ui.RoleRow).Style(style.Dynamic(func() style.Attr {
					s := style.Align(style.Stretch)
					if header {
						s = style.Of(s, style.Background(th.TableHeader))
					} else if row.number.Get()%2 == 1 && th.TableStripe.IsSet() {
						// Every other row after the header.
						s = style.Of(s, style.Background(th.TableStripe))
					}
					return s
				}))
				el.Draw(func(p *ui.Painter, b ui.Rect) {
					if row.number.Peek() > 0 {
						p.Fill(ui.Rect{X: b.X, Y: b.Y, W: b.W, H: 1}, border, 0)
					}
				})
				el.Children(func() {
					ui.For(kidsSignal(row), rowKey, func(cell *blockRow) {
						role := ui.RoleCell
						if header {
							role = ui.RoleColumnHeader
						}
						box := ui.Column().Role(role).Style(style.Dynamic(func() style.Attr {
							k := cell.number.Get()
							c := ts.cols.Get()
							s := style.Padding(padY, padX)
							if k >= len(c.widths) {
								return style.Of(s, style.NoShrink(true))
							}
							nat := c.widths[k]
							if !flex {
								return style.Of(s, style.NoShrink(true), style.Width(nat))
							}
							minW := c.minWidths[k]
							s = style.Of(s, style.Basis(nat), style.MinWidth(minW))
							if th.TableFill {
								s = style.Of(s, style.Grow(nat))
							}
							if slack := nat - minW; slack > 0 {
								// flex weights Shrink by basis minus horizontal padding;
								// dividing by it makes each column's shrink weight equal
								// its slack (nat - minW), matching CSS table distribution.
								s = style.Of(s, style.Shrink(slack/max(nat-2*padX, 1)))
							} else {
								s = style.Of(s, style.NoShrink(true))
							}
							return s
						}))
						box.Label(cell.plain)
						box.Material(columnRule{border, cell.number})
						box.Children(func() {
							align := style.Start
							switch cell.key.align {
							case parser.AlignCenter:
								align = style.Center
							case parser.AlignRight:
								align = style.End
							}
							s := style.TextAlign(align)
							if header {
								s = style.Of(s, style.FontWeight(th.StrongWeight))
							}
							st.text(cell, s)
						})
					})
				})
			})
		})
	})
}

// spansText returns the text of spans.
func spansText(spans []ui.Span) string {
	n := 0
	for _, s := range spans {
		n += len(s.Text)
	}
	b := make([]byte, 0, n)
	for _, s := range spans {
		b = append(b, s.Text...)
	}
	return string(b)
}
