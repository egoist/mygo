package richtext

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

const (
	tableAccessKeyNamespace = uint64(0xF) << 60
	tableAccessIDMask       = 1<<36 - 1
	tableAccessPartMask     = 1<<20 - 1
)

func tableAccessKey(id uint64, kind, part int) uint64 {
	return tableAccessKeyNamespace | uint64(kind)<<56 |
		(id&tableAccessIDMask)<<20 | uint64(part)&tableAccessPartMask
}

// tableAccessChildren exposes table rows and cells within the text field's
// accessibility window. Counts cover the whole table, while only intersecting
// rows are built.
func (ed *editor) tableAccessChildren(
	from, to int,
	selection func(start, end int) (int, int),
) []ui.AccessChild {
	seq := ed.text.seq()
	box := ed.el.LayoutBounds()
	var children []ui.AccessChild
	paras := ed.text.ParagraphCount()
	p := ed.text.paraAt(from)
	at := ed.text.paraStart(p)
	for p < paras && at <= to {
		para := seqAt(seq, p)
		if para.style.Row == NoRow {
			p++
			at = ed.text.paraStart(p)
			continue
		}
		first, last := tableOf(ed.text, p)
		bodyRows := last - first + 1
		firstRow := seqAt(seq, first)
		header := firstRow.style.Row == HeaderRow
		if header {
			bodyRows--
		}
		tableStart := ed.text.paraStart(first)
		tableEnd := ed.text.paraStart(last) + seqAt(seq, last).n
		if accessRangeIntersects(tableStart, tableEnd, from, to) {
			tableKey := tableAccessKey(firstRow.id, 0, 0)
			textStart, textEnd := selection(tableStart, tableEnd)
			tableChild := ui.AccessChild{
				Key: tableKey, Role: ui.RoleTable, SetSize: bodyRows,
				TextStart: textStart, TextEnd: textEnd, HasTextRange: true,
			}
			tableBounds := ui.Rect{}
			tableChildren := []ui.AccessChild{tableChild}
			emitRows := make([]int, 0, 9)
			if header {
				emitRows = append(emitRows, first)
			}
			windowFirst := max(first, ed.text.paraAt(max(from, tableStart)))
			windowLast := min(last, ed.text.paraAt(min(to, tableEnd)))
			for i := windowFirst; i <= windowLast; i++ {
				if i != first || !header {
					emitRows = append(emitRows, i)
				}
			}
			for _, i := range emitRows {
				row := seqAt(seq, i)
				rowStart := ed.text.paraStart(i)
				rowEnd := rowStart + row.n
				isHeader := row.style.Row == HeaderRow
				inWindow := accessRangeIntersects(rowStart, rowEnd, from, to)
				if !isHeader && !inWindow {
					continue
				}
				rowKey := tableAccessKey(row.id, 1, 0)
				rowChild := ui.AccessChild{
					Key: rowKey, ParentKey: tableKey, HasParent: true, Role: ui.RoleRow,
					SetSize: bodyRows, ReadOnly: ed.opts.ReadOnly,
					Offscreen: true,
				}
				if inWindow {
					rowChild.TextStart, rowChild.TextEnd = selection(rowStart, rowEnd)
					rowChild.HasTextRange = true
				} else {
					rowChild.TextStart, rowChild.TextEnd = tableChild.TextStart, tableChild.TextStart
				}
				if !isHeader {
					rowChild.PosInSet = i - first + 1
					if header {
						rowChild.PosInSet--
					}
				}
				var rowView *rowText
				if view := ed.rows[row.id]; view != nil && view.el.Valid() {
					b := view.el.LayoutBounds()
					rowChild.Bounds = ui.Rect{X: b.X - box.X, Y: b.Y - box.Y, W: b.W, H: b.H}
					rowChild.Offscreen = false
					tableBounds = unionAccessBounds(tableBounds, rowChild.Bounds)
					rowView, _ = view.t.(*rowText)
				}
				tableChildren = append(tableChildren, rowChild)

				value := []rune(ed.text.Slice(rowStart, rowEnd).String())
				type cellRange struct{ start, end int }
				cells := []cellRange{{}}
				for k, r := range value {
					if r != CellSeparator {
						continue
					}
					cells[len(cells)-1].end = k
					cells = append(cells, cellRange{start: k + 1})
				}
				cells[len(cells)-1].end = len(value)
				for col, cell := range cells {
					cellStart, cellEnd := rowStart+cell.start, rowStart+cell.end
					role := ui.RoleCell
					if isHeader {
						role = ui.RoleColumnHeader
					}
					child := ui.AccessChild{
						Key: tableAccessKey(row.id, 2, col+1), ParentKey: rowKey, HasParent: true,
						Role: role, Label: strings.ReplaceAll(string(value[cell.start:cell.end]), string(CellLineBreak), "\n"),
						ReadOnly:  ed.opts.ReadOnly,
						Offscreen: true,
					}
					cellInWindow := accessRangeIntersects(cellStart, cellEnd, from, to)
					if cellInWindow {
						child.TextStart, child.TextEnd = selection(cellStart, cellEnd)
						child.HasTextRange = true
					} else {
						child.TextStart, child.TextEnd = rowChild.TextStart, rowChild.TextStart
					}
					if rowView != nil && col < len(rowView.cells) && col+1 < len(rowView.edges) {
						view := ed.rows[row.id]
						b := view.el.LayoutBounds()
						child.Bounds = ui.Rect{
							X: b.X - box.X + view.left + rowView.edges[col],
							Y: b.Y - box.Y + view.above,
							W: rowView.edges[col+1] - rowView.edges[col],
							H: rowView.h,
						}
						child.Offscreen = false
					}
					tableChildren = append(tableChildren, child)
				}
			}
			tableChildren[0].Bounds = tableBounds
			tableChildren[0].Offscreen = tableBounds.Empty()
			children = append(children, tableChildren...)
		}
		p = last + 1
		if p < paras {
			at = ed.text.paraStart(p)
		}
	}
	return children
}

func accessRangeIntersects(start, end, from, to int) bool {
	if start == end {
		return start >= from && start <= to
	}
	return start < to && end > from
}

func unionAccessBounds(a, b ui.Rect) ui.Rect {
	if a.Empty() {
		return b
	}
	if b.Empty() {
		return a
	}
	x, y := min(a.X, b.X), min(a.Y, b.Y)
	return ui.Rect{
		X: x, Y: y,
		W: max(a.X+a.W, b.X+b.W) - x,
		H: max(a.Y+a.H, b.Y+b.H) - y,
	}
}
