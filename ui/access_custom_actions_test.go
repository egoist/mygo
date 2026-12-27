package ui

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/style"
)

func TestAccessCustomActionsBasicAndOrder(t *testing.T) {
	type track struct {
		ID    int
		Title string
	}
	tracks := []track{{1, "Song 1"}, {2, "Song 2"}}
	var log []string
	tt := NewTester(func() {
		List(tracks, func(tr track) int { return tr.ID }, func(tr track, r ListRow) {
			r.Element().
				AccessAction("Like", func() { log = append(log, "like:"+tr.Title) }).
				AccessAction("Add to queue", func() { log = append(log, "queue:"+tr.Title) }).
				AccessAction("Remove", func() { log = append(log, "remove:"+tr.Title) })
			Text(tr.Title)
		}).Label("Tracks").Style(style.Height(160))
	}, 300, 200)
	tt.Frame()

	info, ok := tt.AccessByRole(RoleListItem, "Song 1")
	if !ok {
		t.Fatal("Song 1 list item not found")
	}
	want := []string{"Like", "Add to queue", "Remove"}
	if !slices.Equal(info.CustomActions, want) {
		t.Fatalf("CustomActions = %q, want %q", info.CustomActions, want)
	}
	// Mutating the returned slice must not affect engine state.
	info.CustomActions[0] = "Mutated"
	info2, _ := tt.AccessByRole(RoleListItem, "Song 1")
	if !slices.Equal(info2.CustomActions, want) {
		t.Fatalf("engine CustomActions mutated: %q", info2.CustomActions)
	}

	if err := tt.AccessAction("Song 1", "Add to queue"); err != nil {
		t.Fatalf("AccessAction(Add to queue): %v", err)
	}
	if err := tt.AccessAction("Song 2", "Remove"); err != nil {
		t.Fatalf("AccessAction(Remove): %v", err)
	}
	if !slices.Equal(log, []string{"queue:Song 1", "remove:Song 2"}) {
		t.Errorf("log = %q, want [queue:Song 1 remove:Song 2]", log)
	}
	if err := tt.AccessAction("Song 1", "Missing"); err == nil || !strings.Contains(err.Error(), "no accessibility action") {
		t.Errorf("missing action err = %v, want clear error", err)
	}
	if err := tt.AccessAction("Unknown", "Like"); err == nil || !strings.Contains(err.Error(), "no accessible element") {
		t.Errorf("missing element err = %v, want clear error", err)
	}
	if err := tt.AccessAction("Song 1", ""); err == nil {
		t.Error("empty action name should error")
	}
}

func TestAccessCustomActionsPlainGroupAndReactiveNames(t *testing.T) {
	liked := NewSignal(false)
	canCancel := NewSignal(false)
	toggles, cancels := 0, 0
	tt := NewTester(func() {
		Column().Children(func() {
			Row().
				AccessAction(func() string {
					if liked.Get() {
						return "Unlike"
					}
					return "Like"
				}, func() {
					toggles++
					liked.Set(!liked.Peek())
				}).
				AccessAction(func() string {
					if canCancel.Get() {
						return "Cancel"
					}
					return ""
				}, func() {
					cancels++
				}).
				Children(func() {
					Text("Invoice #42")
				})
		})
	}, 300, 200)
	tt.UseScreenReader()
	tt.Frame()

	toldBefore := tt.h.access
	info, ok := tt.AccessNamed("Invoice #42")
	if !ok {
		t.Fatal("plain group with custom actions missing from access tree")
	}
	if !slices.Equal(info.CustomActions, []string{"Like"}) {
		t.Fatalf("initial CustomActions = %q, want [Like]", info.CustomActions)
	}

	// Previous snapshot must keep ["Like"] even after the action label changes.
	var prevActions []string
	for _, n := range toldBefore.Nodes {
		if n.ID == info.ID {
			prevActions = n.CustomActions
		}
	}

	if err := tt.AccessAction("Invoice #42", "Like"); err != nil {
		t.Fatalf("AccessAction(Like): %v", err)
	}
	if toggles != 1 || !liked.Peek() {
		t.Fatalf("toggles=%d liked=%v, want 1, true", toggles, liked.Peek())
	}
	if !slices.Equal(prevActions, []string{"Like"}) {
		t.Errorf("previous told snapshot was mutated in place: %q", prevActions)
	}
	info, _ = tt.AccessNamed("Invoice #42")
	if !slices.Equal(info.CustomActions, []string{"Unlike"}) {
		t.Fatalf("after toggle CustomActions = %q, want [Unlike]", info.CustomActions)
	}

	// Stale action name ("Like") must not run now that the label changed to "Unlike".
	if tt.send(platform.SurfaceEvent{Kind: platform.AccessAction, ID: info.ID, Action: platform.AccessCustomAction, Text: "Like"}) {
		t.Error("stale custom action name ran")
	}
	if toggles != 1 {
		t.Errorf("stale action incremented toggles to %d", toggles)
	}

	// Conditional action appears when name becomes non-empty and disappears when empty.
	canCancel.Set(true)
	tt.Frame()
	info, _ = tt.AccessNamed("Invoice #42")
	if !slices.Equal(info.CustomActions, []string{"Unlike", "Cancel"}) {
		t.Fatalf("with Cancel CustomActions = %q, want [Unlike Cancel]", info.CustomActions)
	}
	if err := tt.AccessAction("Invoice #42", "Cancel"); err != nil {
		t.Fatalf("AccessAction(Cancel): %v", err)
	}
	if cancels != 1 {
		t.Errorf("cancels = %d, want 1", cancels)
	}

	canCancel.Set(false)
	tt.Frame()
	if tt.send(platform.SurfaceEvent{Kind: platform.AccessAction, ID: info.ID, Action: platform.AccessCustomAction, Text: "Cancel"}) {
		t.Error("omitted action ran after becoming empty")
	}
	if cancels != 1 {
		t.Errorf("omitted action incremented cancels to %d", cancels)
	}

	if u := tt.Untracked(); len(u) != 0 {
		t.Errorf("untracked reads: %q", u)
	}
	if w := tt.OwnedWrites(); len(w) != 0 {
		t.Errorf("owned writes: %q", w)
	}
	if s := tt.StoreWrites(); len(s) != 0 {
		t.Errorf("store writes: %q", s)
	}
	if e := tt.StaticEffects(); len(e) != 0 {
		t.Errorf("static effects: %q", e)
	}
}

func TestAccessCustomActionsNilAndDuplicates(t *testing.T) {
	first := NewSignal("Pin")
	calls := []string{}
	tt := NewTester(func() {
		Button("Card").
			AccessAction("Ignored", nil).
			AccessAction(first, func() { calls = append(calls, "first") }).
			AccessAction("Pin", func() { calls = append(calls, "second") })
	}, 200, 100)
	tt.Frame()

	info, ok := tt.AccessByRole(RoleButton, "Card")
	if !ok {
		t.Fatal("Card button not found")
	}
	if !slices.Equal(info.CustomActions, []string{"Pin"}) {
		t.Fatalf("CustomActions = %q, want [Pin]", info.CustomActions)
	}
	if err := tt.AccessAction("Card", "Pin"); err != nil {
		t.Fatal(err)
	}
	// When the first duplicate turns empty, the second still handles "Pin".
	first.Set("")
	tt.Frame()
	if err := tt.AccessAction("Card", "Pin"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(calls, []string{"first", "second"}) {
		t.Errorf("calls = %q, want [first second]", calls)
	}
}

func TestAccessCustomActionsRespectDisabledHiddenAndModal(t *testing.T) {
	disabled := NewSignal(false)
	accessDisabled := NewSignal(false)
	modalOpen := NewSignal(false)
	var ran []string
	tt := NewTester(func() {
		Column().Children(func() {
			Button("One").Disabled(disabled).AccessAction("Run", func() { ran = append(ran, "one") })
			Button("Two").AccessDisabled(accessDisabled).AccessAction("Run", func() { ran = append(ran, "two") })
			Button("Three").AccessHidden(true).AccessAction("Run", func() { ran = append(ran, "three") })
		})
		Dialog(modalOpen, func(panel Element) {
			panel.Label("Confirm")
			Button("OK").OnClick(func() { modalOpen.Set(false) })
		})
	}, 300, 200)
	tt.Frame()

	one, ok := tt.AccessByRole(RoleButton, "One")
	if !ok || !slices.Equal(one.CustomActions, []string{"Run"}) {
		t.Fatalf("One = %+v, want CustomActions [Run]", one)
	}
	two, ok := tt.AccessByRole(RoleButton, "Two")
	if !ok || !slices.Equal(two.CustomActions, []string{"Run"}) {
		t.Fatalf("Two = %+v, want CustomActions [Run]", two)
	}
	if _, ok := tt.AccessByRole(RoleButton, "Three"); ok {
		t.Error("AccessHidden button appeared in access tree")
	}

	// Disabled and AccessDisabled strip CustomActions and reject direct dispatch.
	disabled.Set(true)
	accessDisabled.Set(true)
	tt.Frame()
	one, _ = tt.AccessByRole(RoleButton, "One")
	two, _ = tt.AccessByRole(RoleButton, "Two")
	if len(one.CustomActions) != 0 || len(two.CustomActions) != 0 {
		t.Errorf("disabled CustomActions: one=%q two=%q, want empty", one.CustomActions, two.CustomActions)
	}
	if tt.send(platform.SurfaceEvent{Kind: platform.AccessAction, ID: one.ID, Action: platform.AccessCustomAction, Text: "Run"}) {
		t.Error("disabled element ran custom action")
	}
	if tt.send(platform.SurfaceEvent{Kind: platform.AccessAction, ID: two.ID, Action: platform.AccessCustomAction, Text: "Run"}) {
		t.Error("AccessDisabled element ran custom action")
	}

	// Re-enable, then cover with a modal dialog.
	disabled.Set(false)
	modalOpen.Set(true)
	tt.Frame()
	if tt.send(platform.SurfaceEvent{Kind: platform.AccessAction, ID: one.ID, Action: platform.AccessCustomAction, Text: "Run"}) {
		t.Error("element behind modal dialog ran custom action")
	}
	if len(ran) != 0 {
		t.Errorf("unexpected runs %q", ran)
	}
}

func TestAccessCustomActionsRemovedElementBindingSafe(t *testing.T) {
	show := NewSignal(true)
	label := NewSignal("Archive")
	tt := NewTester(func() {
		Show(show, func() {
			Button("Row").AccessAction(label, func() {})
		})
	}, 200, 100)
	tt.UseScreenReader()
	tt.Frame()

	show.Set(false)
	tt.Frame()
	// Changing the signal after the element is removed must not panic or resurrect actions.
	label.Set("Delete")
	tt.Frame()
	if _, ok := tt.AccessNamed("Row"); ok {
		t.Error("removed Row still in access tree")
	}
}
