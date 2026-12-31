package richtext

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/uihook"
	"github.com/egoist/mygo/ui"
)

func taskNode(t *testing.T, tt *ui.Tester, name string) (platform.AccessNode, platform.AccessNode) {
	t.Helper()
	tree := uihook.AccessTree(tt)
	for _, n := range tree.Nodes {
		if n.Role == platform.RoleCheckBox && n.Label == name {
			return n, tree.Nodes[n.Parent]
		}
	}
	t.Fatalf("no checkbox %q", name)
	return platform.AccessNode{}, platform.AccessNode{}
}

func TestTaskAccessibility(t *testing.T) {
	doc := NewDocument(TextOf(
		para("😀 introduction"),
		Paragraph{Style: ParagraphStyle{List: Tasks}, Runs: []Run{{Text: "milk"}}},
		Paragraph{Style: ParagraphStyle{List: Tasks, Checked: true}, Runs: []Run{{Text: "tea"}}},
	))
	tt, changes := richTester(t, doc)
	defer tt.Close()
	tt.UseScreenReader()
	tt.Frame()
	milk, field := taskNode(t, tt, "milk")
	tea, _ := taskNode(t, tt, "tea")
	if field.Role != platform.RoleTextField || !milk.HasTextRange ||
		string([]rune(field.Value)[milk.TextStart:milk.TextEnd]) != "milk" ||
		milk.States&platform.AccessChecked != 0 || tea.States&platform.AccessChecked == 0 ||
		milk.Actions&platform.ActionPress == 0 {
		t.Fatalf("field=%+v milk=%+v tea=%+v", field, milk, tea)
	}
	at := len([]rune("😀 introduction\n"))
	doc.SetSelection(at, at)
	tt.Frame()
	tt.Key(ui.Cmd|ui.Shift, ui.KeySpace)
	after, _ := taskNode(t, tt, "milk")
	if after.ID != milk.ID || after.States&platform.AccessChecked == 0 || *changes != 1 {
		t.Fatalf("after toggle: %+v, changes=%d", after, *changes)
	}
}

func TestTaskAccessibilityPress(t *testing.T) {
	doc := NewDocument(TextOf(
		para("before"),
		Paragraph{Style: ParagraphStyle{List: Tasks}, Runs: []Run{{Text: "milk"}}},
	))
	tt, changes := richTester(t, doc)
	defer tt.Close()
	doc.SetSelection(1, 1)
	tt.UseScreenReader()
	tt.Frame()
	child, _ := taskNode(t, tt, "milk")
	uihook.Send(tt, platform.SurfaceEvent{Kind: platform.AccessAction, ID: child.ID, Action: platform.AccessPress})
	tt.Frame()
	if !doc.Text().ParagraphStyleAt(7).Checked || *changes != 1 {
		t.Fatalf("press: checked=%v changes=%d", doc.Text().ParagraphStyleAt(7).Checked, *changes)
	}
	if a, c := doc.Selection(); a != 1 || c != 1 {
		t.Fatalf("press moved selection: %d-%d", a, c)
	}
	doc.Undo()
	if doc.Text().ParagraphStyleAt(7).Checked {
		t.Fatal("undo did not restore the checked state")
	}
	doc.SetText(NewText("replaced"))
	tt.Frame()
	uihook.Send(tt, platform.SurfaceEvent{Kind: platform.AccessAction, ID: child.ID, Action: platform.AccessPress})
	if *changes != 1 || doc.Text().String() != "replaced" {
		t.Fatal("a stale checkbox action changed a replaced document")
	}
}

func TestTaskAccessibilityWindow(t *testing.T) {
	var paras []Paragraph
	for i := range 600 {
		paras = append(paras, Paragraph{
			Style: ParagraphStyle{List: Tasks},
			Runs:  []Run{{Text: fmt.Sprintf("task %d", i)}},
		})
	}
	doc := NewDocument(TextOf(paras...))
	tt, _ := editorTester(t, doc, 500, 300)
	defer tt.Close()
	doc.SetSelection(doc.Text().Len(), doc.Text().Len())
	tt.UseScreenReader()
	tt.Frame()
	child, field := taskNode(t, tt, "task 599")
	value := []rune(field.Value)
	if !child.HasTextRange || child.TextStart < 0 || child.TextEnd > len(value) ||
		string(value[child.TextStart:child.TextEnd]) != "task 599" || strings.Contains(field.Value, "task 0\n") {
		t.Fatalf("window range %d-%d in %q", child.TextStart, child.TextEnd, field.Value)
	}
}

func TestTaskAccessibilityReadOnly(t *testing.T) {
	doc := NewDocument(TextOf(Paragraph{Style: ParagraphStyle{List: Tasks}, Runs: []Run{{Text: "milk"}}}))
	tt, _ := editorTester(t, doc, 500, 300, EditorOptions{ReadOnly: true})
	defer tt.Close()
	tt.UseScreenReader()
	tt.Frame()
	child, _ := taskNode(t, tt, "milk")
	if child.States&platform.AccessReadOnly == 0 || child.Actions&platform.ActionPress != 0 {
		t.Fatalf("read-only checkbox: %+v", child)
	}
}

func TestEmptyTaskAccessibility(t *testing.T) {
	doc := NewDocument(TextOf(Paragraph{Style: ParagraphStyle{List: Tasks}}))
	tt, _ := richTester(t, doc)
	defer tt.Close()
	tt.UseScreenReader()
	tt.Frame()
	child, field := taskNode(t, tt, "")
	if !child.HasTextRange || child.TextStart != 0 || child.TextEnd != 0 || field.Value != "" {
		t.Fatalf("empty task: child=%+v field=%+v", child, field)
	}
	uihook.Send(tt, platform.SurfaceEvent{Kind: platform.AccessAction, ID: child.ID, Action: platform.AccessPress})
	tt.Frame()
	child, _ = taskNode(t, tt, "")
	if child.States&platform.AccessChecked == 0 {
		t.Fatal("empty task was not checked")
	}
}
