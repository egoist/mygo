package ui

import (
	"sync"

	"github.com/egoist/mygo/internal/text"
)

// openHosts are the windows of package ui open, from AttachContent until
// they detach. Guarded by openHostsMu so UnregisterFont can wake open
// windows from any goroutine.
var (
	openHostsMu sync.Mutex
	openHosts   = map[*windowHost]struct{}{}
)

// windowOpened counts h among the windows open.
func windowOpened(h *windowHost) {
	openHostsMu.Lock()
	openHosts[h] = struct{}{}
	openHostsMu.Unlock()
}

// windowClosed takes h out of the windows open. Once none is left, the
// text system the windows share lets go of what it keeps for them to draw
// with (text.System.Release): its layouts, fonts and glyph atlases, which
// would otherwise stay as long as an app staying in the menu bar or the
// tray runs (#3375). Each window's renderer goes with the window already;
// the next window lays out and draws its text anew. It does so on the
// main loop's next turn, once the frame or the handler that closed the
// window ended, unless a window opened meanwhile.
func windowClosed(h *windowHost) {
	openHostsMu.Lock()
	if _, ok := openHosts[h]; !ok {
		openHostsMu.Unlock()
		return
	}
	delete(openHosts, h)
	remaining := len(openHosts)
	openHostsMu.Unlock()
	if remaining > 0 || h.conn.PostMain == nil {
		return
	}
	h.conn.PostMain(releaseSharedText)
}

// releaseSharedText has the shared text system let go of what it keeps
// for windows to draw with, unless a window is open.
func releaseSharedText() {
	openHostsMu.Lock()
	empty := len(openHosts) == 0
	openHostsMu.Unlock()
	if empty {
		text.Shared().Release()
	}
}

// notifyFontUnregistered asks every open window to re-shape and repaint its
// text after UnregisterFont removes a family.
func notifyFontUnregistered() {
	openHostsMu.Lock()
	hosts := make([]*windowHost, 0, len(openHosts))
	for h := range openHosts {
		hosts = append(hosts, h)
	}
	openHostsMu.Unlock()
	for _, h := range hosts {
		h.post(func() {
			if !h.detached {
				h.e.shapeAnew()
				h.e.wake()
			}
		})
	}
}
