package ui

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/transfer"
)

func TestFileDragHoverWithoutDropTarget(t *testing.T) {
	var hovered bool
	tt := NewTester(func(c *Context) {
		hovered = Box(c).Size(100, 100).FileDragHover()
	}, 200, 200)

	if tt.rt.event(platform.SurfaceEvent{Kind: platform.FileDragOver, X: 20, Y: 20}) {
		t.Fatal("reading file hover accepted the drag")
	}
	if !tt.FramePending() {
		t.Fatal("entering the observed element did not request a frame")
	}
	tt.settle()
	if !hovered {
		t.Fatal("the unclaimed drag did not hover")
	}
	if tt.rt.event(platform.SurfaceEvent{Kind: platform.FileDragOver, X: 30, Y: 30}) || tt.FramePending() {
		t.Fatal("motion inside the same element accepted the drag or requested a frame")
	}
	if tt.rt.event(platform.SurfaceEvent{Kind: platform.FileDragLeave}) || !tt.FramePending() {
		t.Fatal("drag leave was accepted or did not request a frame")
	}
	tt.settle()
	if hovered {
		t.Fatal("hover persisted after the drag left")
	}
	if tt.DragFiles(20, 20) || !hovered {
		t.Fatal("the unclaimed drag did not hover on reentry")
	}
	if tt.DropFiles(20, 20, "/tmp/a") || hovered {
		t.Fatal("the unclaimed drop was accepted or left hover behind")
	}
}

func TestFileDragHoverInsideDropTarget(t *testing.T) {
	var hovered [2]bool
	var dropped []string
	tt := NewTester(func(c *Context) {
		zone := Row(c).Size(200, 100)
		if files := zone.DroppedFiles(); files != nil {
			dropped = append(dropped, files...)
		}
		zone.Children(func() {
			for i := range hovered {
				hovered[i] = Box(c).Size(100, 100).FileDragHover()
			}
		})
	}, 200, 200)

	if !tt.DragFiles(20, 20) || hovered != [2]bool{true, false} {
		t.Fatalf("hover over the first child is %v", hovered)
	}
	if !tt.rt.event(platform.SurfaceEvent{Kind: platform.FileDragOver, X: 120, Y: 20}) || !tt.FramePending() {
		t.Fatal("moving between children changed acceptance or failed to request a frame")
	}
	tt.settle()
	if hovered != [2]bool{false, true} {
		t.Fatalf("hover over the second child is %v", hovered)
	}
	if !tt.DropFiles(120, 20, "/tmp/a") || !slices.Equal(dropped, []string{"/tmp/a"}) || hovered != [2]bool{} {
		t.Fatalf("files delivered to the parent %q, hover after drop %v", dropped, hovered)
	}
}

func TestFileDragHoverRevealsDropTarget(t *testing.T) {
	var revealed bool
	var dropped []string
	tt := NewTester(func(c *Context) {
		parent := Column(c).Size(12, 100)
		revealed = parent.FileDragHover()
		if revealed {
			parent.Width(100).Children(func() {
				if files := Box(c).Fill().DroppedFiles(); files != nil {
					dropped = append(dropped, files...)
				}
			})
		}
	}, 200, 200)

	if tt.DragFiles(6, 20) || !revealed {
		t.Fatal("the initial drag accepted files or failed to reveal the target")
	}
	if !tt.DropFiles(80, 20, "/tmp/a") || !slices.Equal(dropped, []string{"/tmp/a"}) || revealed {
		t.Fatalf("revealed target got files %q, still revealed %v", dropped, revealed)
	}
}

func TestFileDragHoverWithTypedDrop(t *testing.T) {
	var hovered bool
	var drops []transfer.Drop
	reads := 0
	const payload = "file:///tmp/a"
	data := transfer.New(transfer.NewItem(transfer.Lazy(transfer.FileList, func() ([]byte, error) {
		reads++
		return []byte(payload), nil
	})))
	options := transfer.DropOptions{Formats: []transfer.Format{transfer.FileList}, Operations: transfer.Move}
	tt := NewTester(func(c *Context) {
		parent := Box(c).Size(150, 100)
		hovered = parent.FileDragHover()
		parent.Children(func() {
			if drop, ok := DropData(Box(c).Size(100, 100), options); ok {
				drops = append(drops, drop)
			}
		})
	}, 200, 200)

	over := platform.SurfaceEvent{Kind: platform.DataDragOver, X: 20, Y: 20}
	over.Drag = &platform.DataDragEvent{Offer: transfer.Offer{Formats: []transfer.Format{transfer.Text}, Operations: transfer.Move}}
	if tt.send2(over) || hovered {
		t.Fatal("a text offer hovered as files or was accepted")
	}
	over.Drag = &platform.DataDragEvent{Offer: transfer.Offer{Formats: data.Formats(), Operations: transfer.Move}, Data: data}
	if !tt.send2(over) || !hovered || over.Drag.Operation != transfer.Move || reads != 0 {
		t.Fatalf("file hover %v, negotiated operation %v, provider reads %d", hovered, over.Drag.Operation, reads)
	}
	tt.send2(platform.SurfaceEvent{Kind: platform.DataDragLeave})
	if hovered || reads != 0 {
		t.Fatalf("hover after leave %v, provider reads %d", hovered, reads)
	}
	if !tt.send2(over) || !hovered {
		t.Fatal("the typed file offer did not hover on reentry")
	}
	over.Kind = platform.DataDrop
	if !tt.send2(over) || hovered || len(drops) != 1 || drops[0].Operation != transfer.Move || reads != 1 {
		t.Fatalf("typed drops %v, hover after drop %v, provider reads %d", drops, hovered, reads)
	}
	got, err := drops[0].Data.Read(transfer.FileList)
	if err != nil || string(got) != payload {
		t.Fatalf("dropped file representation %q, error %v", got, err)
	}

	over.Kind, over.X = platform.DataDragOver, 125
	over.Drag = &platform.DataDragEvent{HasFiles: true, Offer: transfer.Offer{Formats: []transfer.Format{transfer.URIList}, Operations: transfer.Copy}}
	if tt.send2(over) || !hovered || over.Drag.Operation != transfer.None || len(over.Drag.Formats) != 0 {
		t.Fatalf("unclaimed native file offer hovered %v, operation %v, requested formats %v", hovered, over.Drag.Operation, over.Drag.Formats)
	}
}

func TestFileDragHoverFollowsClippingAndDisabled(t *testing.T) {
	var hovered, disabled bool
	width := float32(50)
	tt := NewTester(func(c *Context) {
		Box(c).Size(width, 100).Clip().Disabled(disabled).Children(func() {
			hovered = Box(c).Absolute().Left(0).Top(0).Size(100, 100).FileDragHover()
		})
	}, 200, 200)

	if tt.DragFiles(80, 20) || hovered {
		t.Fatal("the clipped part of the element hovered or accepted files")
	}
	width = 100
	tt.Frame()
	if !hovered || tt.FramePending() {
		t.Fatal("revealing the element under the stationary drag did not settle with hover")
	}
	disabled = true
	tt.Frame()
	if hovered {
		t.Fatal("a descendant of a disabled element hovered")
	}
	disabled = false
	tt.Frame()
	if !hovered {
		t.Fatal("reenabling the element did not restore hover under the stationary drag")
	}
	width = 50
	tt.Frame()
	if hovered {
		t.Fatal("clipping the element hid it but left its hover")
	}
}

func TestFileDragHoverFollowsContentZoom(t *testing.T) {
	var hovered bool
	zoom := float32(1)
	tt := NewTester(func(c *Context) {
		c.SetZoom(zoom)
		hovered = Box(c).Size(50, 50).FileDragHover()
	}, 200, 200)

	if tt.DragFiles(80, 20) || hovered {
		t.Fatal("the drag outside the box hovered or accepted files")
	}
	zoom = 2
	tt.Frame()
	if !hovered {
		t.Fatal("zooming the box under the stationary drag did not restore hover")
	}
}

func TestFileDragHoverDoesNotResumeAnUntrackedDrag(t *testing.T) {
	observing := true
	var hovered bool
	tt := NewTester(func(c *Context) {
		box := Box(c).Fill()
		if observing {
			hovered = box.FileDragHover()
		}
	}, 100, 100)

	observing = false
	tt.Frame()
	drag := &platform.DataDragEvent{HasFiles: true}
	if tt.send2(platform.SurfaceEvent{Kind: platform.DataDragOver, X: 30, Y: 30, Drag: drag}) || drag.TrackHover {
		t.Fatal("a file offer was accepted or tracked without an observer")
	}
	// The desktop window handler can also forward the legacy file event.
	// With neither an observer nor a destination, GTK can omit drag-leave.
	tt.DragFiles(30, 30)
	observing = true
	tt.Frame()
	if hovered {
		t.Fatal("the new observer picked up a drag for which leave was not tracked")
	}
}
