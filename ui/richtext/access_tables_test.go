package richtext

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestAccessibleTableHierarchyAndRanges(t *testing.T) {
	doc := NewDocument(TextOf(
		Paragraph{Runs: []Run{{Text: "Before"}}},
		Paragraph{Style: ParagraphStyle{Row: HeaderRow, Columns: "--"}, Runs: []Run{{Text: "Name\tCount"}}},
		Paragraph{Style: ParagraphStyle{Row: BodyRow, Columns: "--"}, Runs: []Run{{Text: "Apples\t3"}}},
		Paragraph{Style: ParagraphStyle{Row: BodyRow, Columns: "--"}, Runs: []Run{{Text: "Pears" + string(CellLineBreak) + "green\t2"}}},
		Paragraph{Runs: []Run{{Text: "After"}}},
	))
	tt, _ := editorTester(t, doc, 500, 400)
	defer tt.Close()
	tt.UseScreenReader()
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleTable, ""); !ok {
		t.Fatal("table missing from the UI accessibility tree")
	}
	for _, label := range []string{"Name", "Count"} {
		if _, ok := tt.AccessByRole(ui.RoleColumnHeader, label); !ok {
			t.Fatalf("column header %q missing from the UI accessibility tree", label)
		}
	}
	for _, label := range []string{"Apples", "3", "Pears\ngreen", "2"} {
		if _, ok := tt.AccessByRole(ui.RoleCell, label); !ok {
			t.Fatalf("cell %q missing from the UI accessibility tree", label)
		}
	}

	ed := doc.shown
	var text ui.AccessText
	ed.access(&text)
	var children []ui.AccessChild
	ed.accessChildren(func(child ui.AccessChild) { children = append(children, child) })

	var table *ui.AccessChild
	var headers, cells, rows []ui.AccessChild
	for i := range children {
		child := &children[i]
		switch child.Role {
		case ui.RoleTable:
			table = child
		case ui.RoleRow:
			rows = append(rows, *child)
		case ui.RoleColumnHeader:
			headers = append(headers, *child)
		case ui.RoleCell:
			cells = append(cells, *child)
		}
	}
	if table == nil || len(rows) != 3 || len(headers) != 2 || len(cells) != 4 {
		t.Fatalf("table hierarchy: table=%+v rows=%d headers=%d cells=%d", table, len(rows), len(headers), len(cells))
	}
	if table.HasParent || table.SetSize != 2 || table.Offscreen || table.Bounds.Empty() {
		t.Fatalf("table: %+v", table)
	}
	if rows[0].ParentKey != table.Key || rows[0].PosInSet != 0 ||
		rows[1].PosInSet != 1 || rows[2].PosInSet != 2 ||
		rows[1].SetSize != 2 || rows[2].SetSize != 2 {
		t.Fatalf("rows: %+v", rows)
	}
	wantHeaders := []string{"Name", "Count"}
	wantCells := []string{"Apples", "3", "Pears\ngreen", "2"}
	for i, child := range headers {
		if child.ParentKey != rows[0].Key || child.Label != wantHeaders[i] || child.Offscreen {
			t.Fatalf("header %d: %+v", i, child)
		}
	}
	for i, child := range cells {
		if child.ParentKey != rows[i/2+1].Key || child.Label != wantCells[i] || child.Offscreen {
			t.Fatalf("cell %d: %+v", i, child)
		}
	}
	runes := []rune(text.Value)
	rangeOf := func(child ui.AccessChild) string {
		t.Helper()
		if !child.HasTextRange || child.TextStart < 0 || child.TextEnd < child.TextStart || child.TextEnd > len(runes) {
			t.Fatalf("invalid range: %+v, value length %d", child, len(runes))
		}
		return string(runes[child.TextStart:child.TextEnd])
	}
	if got := rangeOf(*table); got != "Name\tCount\nApples\t3\nPears\u2028green\t2" {
		t.Fatalf("table range = %q", got)
	}
	for i, child := range append(slices.Clone(headers), cells...) {
		label := append(slices.Clone(wantHeaders), wantCells...)[i]
		want := label
		if label == "Pears\ngreen" {
			want = "Pears\u2028green"
		}
		if got := rangeOf(child); got != want {
			t.Fatalf("cell range %q = %q, want %q", child.Label, got, want)
		}
	}
}

func TestAccessibleTableCountsCoverRowsOutsideWindow(t *testing.T) {
	paras := make([]Paragraph, 601)
	paras[0] = Paragraph{Style: ParagraphStyle{Row: HeaderRow, Columns: "--"}, Runs: []Run{{Text: "A\tB"}}}
	for i := 1; i < len(paras); i++ {
		paras[i] = Paragraph{Style: ParagraphStyle{Row: BodyRow, Columns: "--"}, Runs: []Run{{Text: "x\ty"}}}
	}
	doc := NewDocument(TextOf(paras...))
	tt, _ := editorTester(t, doc, 500, 300)
	defer tt.Close()
	tt.UseScreenReader()
	tt.Frame()

	var children []ui.AccessChild
	doc.shown.accessChildren(func(child ui.AccessChild) { children = append(children, child) })
	var table *ui.AccessChild
	bodyRows := 0
	for i := range children {
		child := &children[i]
		switch child.Role {
		case ui.RoleTable:
			table = child
		case ui.RoleRow:
			if child.PosInSet > 0 {
				bodyRows++
				if child.PosInSet > 600 || child.SetSize != 600 {
					t.Fatalf("body row has local count: %+v", child)
				}
			}

		}
	}
	if table == nil || table.SetSize != 600 {
		t.Fatalf("table count = %+v, want 600 body rows", table)
	}
	if bodyRows == 0 || bodyRows >= 600 {
		t.Fatalf("window built %d of 600 body rows", bodyRows)
	}

	doc.ScrollToParagraph(300, style.Start)
	tt.Frame()
	children = nil
	doc.shown.accessChildren(func(child ui.AccessChild) { children = append(children, child) })
	seen := make(map[uint64]bool)
	for _, child := range children {
		if child.HasParent && !seen[child.ParentKey] {
			t.Fatalf("child %d added before parent %d", child.Key, child.ParentKey)
		}
		seen[child.Key] = true
	}
	var headerCount, middleRows int
	table = nil
	for i := range children {
		child := &children[i]
		switch child.Role {
		case ui.RoleTable:
			table = child
		case ui.RoleColumnHeader:
			headerCount += 1
			if !child.Offscreen || child.HasTextRange {
				t.Fatalf("off-window header retained as visible/ranged: %+v", child)
			}
		case ui.RoleRow:
			if child.PosInSet > 250 && child.PosInSet < 350 {
				middleRows++
			}
		}
	}
	if table == nil || table.SetSize != 600 || headerCount != 2 || middleRows == 0 {
		t.Fatalf("middle window table: table=%+v headers=%d rows=%d", table, headerCount, middleRows)
	}
}

func TestAccessibleTablePartialCellRanges(t *testing.T) {
	long := strings.Repeat("x", accessFullRunes)
	doc := NewDocument(TextOf(
		Paragraph{Style: ParagraphStyle{Row: HeaderRow, Columns: "--"}, Runs: []Run{{Text: "A\tB"}}},
		Paragraph{Style: ParagraphStyle{Row: BodyRow, Columns: "--"}, Runs: []Run{{Text: "left\t" + long}}},
	))
	bodyStart := doc.Text().paraStart(1)
	doc.SetSelection(bodyStart+len(long)/2, bodyStart+len(long)/2)
	tt, _ := editorTester(t, doc, 500, 300)
	defer tt.Close()
	tt.UseScreenReader()
	tt.Frame()

	var left, visible *ui.AccessChild
	var children []ui.AccessChild
	doc.shown.accessChildren(func(child ui.AccessChild) { children = append(children, child) })
	for i := range children {
		child := &children[i]
		switch {
		case child.Role == ui.RoleCell && child.Label == "left":
			left = child
		case child.Role == ui.RoleCell && len(child.Label) > accessParaRunes:
			visible = child
		}
	}

	if left == nil || left.HasTextRange {
		t.Fatalf("cell outside partial row window has a range: %+v", left)
	}
	if visible == nil || !visible.HasTextRange || visible.TextEnd <= visible.TextStart {
		t.Fatalf("intersecting cell has no partial range: %+v", visible)
	}
}

func TestAccessRangeIntersects(t *testing.T) {
	for _, tc := range []struct {
		name             string
		start, end       int
		from, to         int
		intersectsWindow bool
	}{
		{"inside", 12, 15, 10, 20, true},
		{"ends at window", 5, 10, 10, 20, false},
		{"starts at window end", 20, 25, 10, 20, false},
		{"covers window", 5, 25, 10, 20, true},
		{"empty inside", 12, 12, 10, 20, true},
		{"empty at end", 20, 20, 10, 20, true},
		{"empty after", 21, 21, 10, 20, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := accessRangeIntersects(tc.start, tc.end, tc.from, tc.to); got != tc.intersectsWindow {
				t.Fatalf("accessRangeIntersects(%d,%d,%d,%d) = %v, want %v",
					tc.start, tc.end, tc.from, tc.to, got, tc.intersectsWindow)
			}
		})
	}
}
