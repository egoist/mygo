//go:build darwin && !ios

package darwin

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/internal/platform"
)

type accessActionHandler struct {
	platform.WindowHandler
	events []platform.SurfaceEvent
	reply  bool
}

func (h *accessActionHandler) SurfaceEvent(ev platform.SurfaceEvent) bool {
	h.events = append(h.events, ev)
	return h.reply
}

func TestAccessibilityCustomActions(t *testing.T) {
	s := accessFixture(t)
	h := &accessActionHandler{reply: true}
	s.w.h = h

	tree := &platform.AccessTree{Nodes: []platform.AccessNode{
		{ID: 1, Parent: -1, Role: platform.RoleGroup},
		{
			ID:            2,
			Parent:        0,
			Role:          platform.RoleListItem,
			Label:         "Song 1",
			Actions:       platform.ActionPress,
			CustomActions: []string{"Like", "Add to queue", "Remove"},
		},
		{
			ID:      3,
			Parent:  0,
			Role:    platform.RoleButton,
			Label:   "Plain",
			Actions: platform.ActionPress,
		},
	}}
	s.UpdateAccessibility(tree)

	el := s.elements[2]
	plain := s.elements[3]
	if el == nil || plain == nil {
		t.Fatal("missing accessibility elements")
	}

	var (
		customNames  []string
		allowed      bool
		plainAllowed bool
		targetMatch  bool
		directOK     bool
		staleAction  id
	)
	withPool(func() {
		allowed = sendBool(el.obj, "isAccessibilitySelectorAllowed:", uintptr(sel("accessibilityCustomActions")))
		plainAllowed = sendBool(plain.obj, "isAccessibilitySelectorAllowed:", uintptr(sel("accessibilityCustomActions")))
		items := arrayItems(send(el.obj, "accessibilityCustomActions"))
		for _, item := range items {
			customNames = append(customNames, stringOf(send(item, "name")))
		}
		if len(items) == 3 {
			target := send(items[1], "target")
			targetMatch = target == el.obj
			selector := send(items[1], "selector")
			directOK = selector == id(sel("mygoPerformCustomAction:")) &&
				sendBool(target, "mygoPerformCustomAction:", uintptr(items[1]))
			staleAction = retain(items[1]) // "Add to queue"
		}
	})
	defer func() {
		withPool(func() { release(staleAction) })
	}()

	if !allowed {
		t.Error("isAccessibilitySelectorAllowed(accessibilityCustomActions) = false on element with custom actions")
	}
	if plainAllowed {
		t.Error("isAccessibilitySelectorAllowed(accessibilityCustomActions) = true on element without custom actions")
	}
	wantCustom := []string{"Like", "Add to queue", "Remove"}
	if !slices.Equal(customNames, wantCustom) {
		t.Fatalf("accessibilityCustomActions = %q, want %q", customNames, wantCustom)
	}
	if !targetMatch {
		t.Error("NSAccessibilityCustomAction target does not match accessibility element")
	}
	if !directOK {
		t.Fatal("mygoPerformCustomAction: returned false, want true")
	}
	if len(h.events) != 1 {
		t.Fatalf("got %d surface events %+v, want 1", len(h.events), h.events)
	}
	if ev := h.events[0]; ev.Kind != platform.AccessAction || ev.ID != 2 || ev.Action != platform.AccessCustomAction || ev.Text != "Add to queue" {
		t.Errorf("event = %+v, want AccessCustomAction(2, %q)", ev, "Add to queue")
	}

	// Updating custom actions updates the native list and rejects stale actions.
	h.events = nil
	s.UpdateAccessibility(&platform.AccessTree{Nodes: []platform.AccessNode{
		{ID: 1, Parent: -1, Role: platform.RoleGroup},
		{
			ID:            2,
			Parent:        0,
			Role:          platform.RoleListItem,
			Label:         "Song 1",
			Actions:       platform.ActionPress,
			CustomActions: []string{"Unlike"},
		},
	}})

	var updatedNames []string
	var staleOK bool
	withPool(func() {
		for _, item := range arrayItems(send(el.obj, "accessibilityCustomActions")) {
			updatedNames = append(updatedNames, stringOf(send(item, "name")))
		}
		staleOK = sendBool(el.obj, "mygoPerformCustomAction:", uintptr(staleAction))
	})
	if !slices.Equal(updatedNames, []string{"Unlike"}) {
		t.Fatalf("updated accessibilityCustomActions = %q, want [Unlike]", updatedNames)
	}
	if staleOK || len(h.events) != 0 {
		t.Fatalf("stale action returned %v with events %+v, want false and none", staleOK, h.events)
	}

	// Clearing custom actions clears accessibilityCustomActions and disallows the selector.
	s.UpdateAccessibility(&platform.AccessTree{Nodes: []platform.AccessNode{
		{ID: 1, Parent: -1, Role: platform.RoleGroup},
		{
			ID:      2,
			Parent:  0,
			Role:    platform.RoleListItem,
			Label:   "Song 1",
			Actions: platform.ActionPress,
		},
	}})

	var clearedCount int
	var clearedAllowed bool
	withPool(func() {
		clearedCount = len(arrayItems(send(el.obj, "accessibilityCustomActions")))
		clearedAllowed = sendBool(el.obj, "isAccessibilitySelectorAllowed:", uintptr(sel("accessibilityCustomActions")))
	})
	if clearedCount != 0 || clearedAllowed {
		t.Fatalf("cleared accessibilityCustomActions: count=%d allowed=%v, want 0, false", clearedCount, clearedAllowed)
	}
}
