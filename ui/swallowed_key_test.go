package ui

import (
	"testing"

	"github.com/egoist/mygo/internal/platform"
)

// swallowedKey is the keyup of a chord whose keydown an input method
// swallowed: only letting go arrives.
func swallowedKey(tt *Tester, mods Modifiers, key Key) {
	tt.send(platform.SurfaceEvent{Kind: platform.KeyReleased, Key: platform.Key(key), Mods: platform.Modifiers(mods)})
}

// TestSwallowedChordReplaysOnRelease walks the chords an input method
// swallows: a Ctrl+comma whose keydown never reached the window still
// opens the app's shortcut from its release alone; a chord pressed and
// let go of here fires once, its release striking the key off; a lone
// release without a shortcut modifier, and the release of a key pressed
// before the window lost the keyboard, stand for nothing.
func TestSwallowedChordReplaysOnRelease(t *testing.T) {
	hits := 0
	tt := NewTester(func() { Shortcut(Ctrl, KeyComma, func() { hits++ }) }, 200, 100)
	swallowedKey(tt, Ctrl, KeyComma)
	if hits != 1 {
		t.Fatalf("a swallowed Ctrl+comma fired %d times, want 1", hits)
	}
	// A normal chord: the press is on the ledger, the release a normal
	// one — fired once, not twice.
	tt.Key(Ctrl, KeyComma)
	if hits != 2 {
		t.Fatalf("a normal Ctrl+comma fired %d times, want 2", hits)
	}
	// Without a shortcut modifier a lone release is nothing.
	swallowedKey(tt, 0, KeyComma)
	if hits != 2 {
		t.Fatalf("a lone comma release fired a shortcut: %d hits", hits)
	}
	// A key held while the window lost the keyboard lets go as a normal
	// release: fired at its press, not again.
	tt.send(platform.SurfaceEvent{Kind: platform.KeyPressed, Key: platform.KeyComma, Mods: platform.ModCtrl})
	tt.SetFocused(false)
	tt.SetFocused(true)
	tt.send(platform.SurfaceEvent{Kind: platform.KeyReleased, Key: platform.KeyComma, Mods: platform.ModCtrl})
	if hits != 3 {
		t.Fatalf("the release of a key held over a blur fired again: %d hits", hits)
	}
	// A chorded letter swallowed whole works the same as the comma.
	hits = 0
	tt = NewTester(func() { Shortcut(Ctrl, KeyN, func() { hits++ }) }, 200, 100)
	swallowedKey(tt, Ctrl, KeyN)
	if hits != 1 {
		t.Fatalf("a swallowed Ctrl+N fired %d times, want 1", hits)
	}
}
