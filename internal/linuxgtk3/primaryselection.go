//go:build linux && !android && (amd64 || arm64)

package linuxgtk3

import "unsafe"

// The X11 PRIMARY selection is GTK 3's clipboard of its own, whose text
// the input engine offers as the user selects in native UI and reads for
// a middle-click paste.

func primaryBoard() ptr {
	return gtkClipboardGet(gdkAtomIntern(cs("PRIMARY"), false))
}

func (s *surface) SetPrimarySelection(text string) {
	if s == nil || s.area == 0 {
		return
	}
	board := primaryBoard()
	if board == 0 {
		return
	}
	if text == "" {
		if s.primaryOwned {
			gtkClipboardClear(board)
			s.primaryOwned = false
		}
		return
	}
	gtkClipboardSetText(board, cs(text), int32(len(text)))
	s.primaryOwned = true
}

func (s *surface) clearPrimarySelection() {
	if s == nil || !s.primaryOwned {
		return
	}
	if board := primaryBoard(); board != 0 {
		gtkClipboardClear(board)
	}
	s.primaryOwned = false
}

func (s *surface) ReadPrimarySelection() string {
	if s == nil || s.area == 0 {
		return ""
	}
	if settings := gtkSettingsGetDefault(); settings != 0 {
		on := int32(1)
		gObjectGetPtr(settings, cs("gtk-enable-primary-paste"), unsafe.Pointer(&on), 0)
		if on == 0 {
			return ""
		}
	}
	board := primaryBoard()
	if board == 0 {
		return ""
	}
	return takeStr(gtkClipboardWaitForText(board))
}
