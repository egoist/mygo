package ui

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
)

// TestSelectableContainerFrameHookCleanup verifies that Selectable containers
// do not leak per-scope engine.framed callbacks after unmount, do not run
// stale selection checks against recycled nodeIDs, and still re-arm after a
// selection is cleared and made again.
func TestSelectableContainerFrameHookCleanup(t *testing.T) {
	t.Run("unmount does not leak framed hooks", func(t *testing.T) {
		open := NewSignal(false)
		tt := NewTester(func() {
			Column().Style(style.Padding(12), style.Gap(8)).Children(func() {
				Show(open.Get, func() {
					payload := make([]byte, 1024)
					Column().Selectable().CopyData(func(parts []SelectedText) transfer.Data {
						_ = payload[0]
						return transfer.TextData("copied")
					}).Children(func() {
						Text("hello world")
					})
				})
			})
		}, 300, 160)
		defer tt.Close()

		before := len(tt.e.framed)
		for range 10 {
			handle(func() { open.Set(true) })
			tt.Frame()
			tt.ClickAt(textAt(t, tt, "hello world", 2))
			tt.Key(Cmd, KeyA)
			if got := copied(tt); got != "copied" {
				t.Fatalf("copied %q, want %q", got, "copied")
			}
			tt.Frame()

			handle(func() { open.Set(false) })
			tt.Frame()
		}

		if got := len(tt.e.framed); got > before+1 {
			t.Fatalf("engine.framed grew from %d to %d across 10 mount/select/unmount cycles (leaked per-scope hooks)", before, got)
		}
		if v, _ := tt.e.selScopes.(*selScopes); v != nil {
			if len(v.list) != 0 {
				t.Fatalf("selScopes.list has %d entries after unmount, want 0", len(v.list))
			}
			for i, sc := range v.list[:cap(v.list)] {
				if sc != nil {
					t.Fatalf("selScopes.list backing array still retains retired scope at index %d", i)
				}
			}
		}
	})

	t.Run("recycled nodeID does not wake retired scope check", func(t *testing.T) {
		mode := NewSignal(1)
		watch := NewSignal(Element{})
		var doc Element
		runs := 0
		tt := NewTester(func() {
			Effect(func() {
				el := watch.Get()
				if el.Valid() {
					_ = el.SelectedTexts()
					runs++
				} else if el.c != nil {
					// Keep observing sc.sig even after el is retired so a
					// spurious sc.sync() from a stale check() is caught.
					runs++
				}
			})
			Column().Style(style.Padding(12), style.Gap(8)).Children(func() {
				Show(func() bool { return mode.Get() == 1 }, func() {
					doc = Column().Selectable().Children(func() {
						Text("first doc")
					})
				})
				Show(func() bool { return mode.Get() == 2 }, func() {
					Column().Children(func() {
						Text("unrelated replacement")
						Text("second unrelated")
					})
				})
			})
		}, 300, 160)
		defer tt.Close()

		handle(func() { watch.Set(doc) })
		tt.Frame()

		oldID := doc.id
		oldScope := tt.e.ext[oldID].scoped()
		if oldScope == nil {
			t.Fatal("missing selScope on doc")
		}

		tt.ClickAt(textAt(t, tt, "first doc", 2))
		tt.Key(Cmd, KeyA)
		if got := copied(tt); got != "first doc" {
			t.Fatalf("copied %q, want %q", got, "first doc")
		}
		tt.Frame()

		// Unmount doc so oldID is retired and pushed onto engine.free.
		handle(func() { mode.Set(0) })
		tt.Frame()

		runsBeforeRecycle := runs

		// Mount an unrelated subtree that recycles oldID and clears flagRemoved.
		handle(func() { mode.Set(2) })
		tt.Frame()

		if tt.e.n(oldID).flags&flagRemoved != 0 || tt.e.n(oldID).gen == doc.gen {
			t.Fatalf("expected nodeID %d to be recycled (flags=%#x gen=%d oldGen=%d)", oldID, tt.e.n(oldID).flags, tt.e.n(oldID).gen, doc.gen)
		}
		if runs != runsBeforeRecycle {
			t.Errorf("retired selScope fired its signal after nodeID %d was recycled (runs %d -> %d)", oldID, runsBeforeRecycle, runs)
		}
		unrelated := tt.find("unrelated replacement")
		if slices.Contains(oldScope.texts, unrelated) {
			t.Errorf("retired selScope walked recycled nodeID %d and collected unrelated text %d", oldID, unrelated)
		}
	})

	t.Run("re-selecting after clearing still drops selection on text change", func(t *testing.T) {
		msg := NewSignal("initial text")
		tt := NewTester(func() {
			Column().Style(style.Padding(12), style.Gap(8)).Children(func() {
				Column().Selectable().Children(func() {
					Text(msg.Get)
				})
			})
		}, 300, 160)
		defer tt.Close()

		// First selection, then clear it by clicking without dragging.
		tt.ClickAt(textAt(t, tt, "initial text", 2))
		tt.Key(Cmd, KeyA)
		if got := copied(tt); got != "initial text" {
			t.Fatalf("first selection copied %q", got)
		}
		tt.Frame()
		tt.ClickAt(textAt(t, tt, "initial text", 2))
		tt.Frame()
		if v, _ := tt.e.selScopes.(*selScopes); v == nil || len(v.list) != 0 {
			t.Fatalf("expected cleared selection to be compacted from selScopes (v=%v)", v)
		}

		// Select again after the idle frame compacted the tracker, then clear
		// and re-select within the same frame to verify no duplicate tracking.
		tt.Key(Cmd, KeyA)
		tt.ClickAt(textAt(t, tt, "initial text", 2))
		tt.Key(Cmd, KeyA)
		if got := copied(tt); got != "initial text" {
			t.Fatalf("second selection copied %q", got)
		}
		tt.Frame()
		if v, _ := tt.e.selScopes.(*selScopes); v == nil || len(v.list) != 1 {
			t.Fatalf("expected exactly 1 tracked scope after re-select, got %v", v)
		}

		// Non-prefix text change must still drop the selection.
		handle(func() { msg.Set("replaced text") })
		tt.Frame()
		tt.SetClipboard("kept")
		tt.Key(Cmd, KeyC)
		if got := tt.Clipboard(); got != "kept" {
			t.Fatalf("selection survived non-prefix text change after re-arming: copied %q", got)
		}
	})
}
