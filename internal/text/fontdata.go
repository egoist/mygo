//go:build darwin || (windows && (amd64 || arm64))

package text

import (
	"runtime"
	"sync"
	"unsafe"
)

// pinnedFonts keeps the data of the fonts engines register pinned in Go's
// heap until their native consumer releases its last reference to it:
// Core Foundation's CFData deallocator on macOS/iOS (cfFontData) and
// DirectWrite's IUnknown Release on Windows (keepFontData). Each distinct
// backing address is pinned in its own runtime.Pinner so unregistering a
// font lets its memory be unpinned and collected without disturbing other
// registered fonts.
var pinnedFonts struct {
	mu      sync.Mutex
	entries map[uintptr]*pinnedFont
}

type pinnedFont struct {
	data   []byte
	pinner runtime.Pinner
	refs   int
}

// pinFontData pins data, which is not empty, and increments its reference
// count until a matching unpinFontData releases it. Data outside Go's heap,
// as a package's font, needs none, and Pin leaves it.
func pinFontData(data []byte) {
	pinnedFonts.mu.Lock()
	defer pinnedFonts.mu.Unlock()
	p := &data[0]
	key := uintptr(unsafe.Pointer(p))
	if e := pinnedFonts.entries[key]; e != nil {
		e.refs++
		return
	}
	if pinnedFonts.entries == nil {
		pinnedFonts.entries = map[uintptr]*pinnedFont{}
	}
	e := &pinnedFont{data: data, refs: 1}
	e.pinner.Pin(p)
	pinnedFonts.entries[key] = e
}

// unpinFontData releases one reference to the font data at ptr, unpinning
// and dropping the slice reference once its last native consumer lets go.
func unpinFontData(ptr uintptr) {
	pinnedFonts.mu.Lock()
	defer pinnedFonts.mu.Unlock()
	e := pinnedFonts.entries[ptr]
	if e == nil {
		return
	}
	e.refs--
	if e.refs <= 0 {
		e.pinner.Unpin()
		e.data = nil
		delete(pinnedFonts.entries, ptr)
	}
}

// isFontDataPinned reports whether data's backing buffer is currently pinned.
func isFontDataPinned(data []byte) bool {
	if len(data) == 0 {
		return false
	}
	pinnedFonts.mu.Lock()
	defer pinnedFonts.mu.Unlock()
	return pinnedFonts.entries[uintptr(unsafe.Pointer(&data[0]))] != nil
}

// pinnedFontCount reports how many distinct font buffers are currently
// pinned. Used in tests to verify unregistered fonts are released.
func pinnedFontCount() int {
	pinnedFonts.mu.Lock()
	defer pinnedFonts.mu.Unlock()
	return len(pinnedFonts.entries)
}
