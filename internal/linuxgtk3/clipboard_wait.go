//go:build linux && !android && (amd64 || arm64)

package linuxgtk3

import (
	"sync"

	"github.com/ebitengine/purego"
)

// Synchronous clipboard reads run the main loop of the app until the data
// came or Quit ends them, as GTK 4's await does: a clipboard owner that
// offers a target and never answers must not hold the app for good.

var (
	clipboardWaitOnce    sync.Once
	gtkClipboardReqImage func(cb, fn, data ptr)
	cbClipboardGotImage  ptr
	clipboardWaits       = map[uintptr]*clipboardWait{}
	clipboardWaitSeq     uintptr
)

type clipboardWait struct {
	loop  ptr
	done  bool
	image ptr
}

func loadClipboardWait() {
	clipboardWaitOnce.Do(func() {
		mustBind(libGTK, &gtkClipboardReqImage, "gtk_clipboard_request_image")
		cbClipboardGotImage = purego.NewCallback(func(cb, pix, data ptr) {
			w := clipboardWaits[uintptr(data)]
			if w == nil {
				return
			}
			if pix != 0 {
				w.image = gObjectRef(pix)
			}
			w.done = true
			gMainLoopQuit(w.loop)
		})
	})
}

// readClipboardImage reads the clipboard's image, as gtk_clipboard_wait_for_image
// does, while Quit can end the wait.
func readClipboardImage() []byte {
	loadClipboardWait()
	board := clip()
	loop := gMainLoopNew(0, false)
	defer gMainLoopUnref(loop)
	clipboardWaitSeq++
	id := clipboardWaitSeq
	w := &clipboardWait{loop: loop}
	clipboardWaits[id] = w
	defer delete(clipboardWaits, id)
	b := theBackend
	b.quitLoops = append(b.quitLoops, loop)
	defer func() { b.quitLoops = b.quitLoops[:len(b.quitLoops)-1] }()
	b.modals = append(b.modals, modal{dismiss: func() { gMainLoopQuit(loop) }})
	defer func() { b.modals = b.modals[:len(b.modals)-1] }()
	gtkClipboardReqImage(board, cbClipboardGotImage, ptr(id))
	if !w.done {
		gMainLoopRun(loop)
	}
	if !w.done || w.image == 0 {
		return nil
	}
	defer gObjectUnref(w.image)
	return pngFromPixbuf(w.image)
}
