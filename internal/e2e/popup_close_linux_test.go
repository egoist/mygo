//go:build linux && !android && (amd64 || arm64 || loong64)

package e2e

import (
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/internal/linux"
	"github.com/egoist/mygo/internal/wait"
	"github.com/egoist/mygo/ui"
)

// A window that closes while context menus show over it, one opened while
// the other was, closes them, and their popovers outlive nothing they use.
func TestPopupMenuWindowCloses(t *testing.T) {
	criticals := func() (n int) {
		mygo.RunOnMain(func() { n = linux.TestGTKCriticals() })
		return n
	}
	for name, opts := range map[string]mygo.WindowOptions{
		"native UI": {Width: 300, Height: 200, Content: ui.View(func() { ui.Text("menu") })},
		"page":      {Width: 300, Height: 200},
	} {
		t.Run(name, func(t *testing.T) {
			before := criticals()
			w := newWindow(t, opts)
			if opts.Content == nil {
				w.Page().LoadHTML("<p>menu</p>", "")
				waitFor(t, w, "document.readyState === 'complete'")
			}
			done := make(chan struct{}, 2)
			for i := range 2 {
				menu := mygo.NewMenu([]*mygo.MenuItem{{Label: "One"}, {Label: "Two"}})
				go func() { menu.PopupAt(w, 20+40*i, 20); done <- struct{}{} }()
				eventually(t, "the context menu", func() bool {
					menus, _ := popupMenus()
					return len(menus) == i+1
				})
			}
			t.Cleanup(func() { dismissPopups() })
			w.Close()
			for range 2 {
				select {
				case <-done:
				case <-time.After(wait.Guard):
					t.Fatal("a context menu did not return as its window closed")
				}
			}
			if n := criticals() - before; n != 0 {
				t.Errorf("GTK was given a widget that is freed %d times", n)
			}
		})
	}
}
