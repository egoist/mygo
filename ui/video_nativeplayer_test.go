package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/internal/media"
)

// fakeEnginePlayer is a media.Engine whose native player is a fixed id.
type fakeEnginePlayer struct {
	id     uintptr
	closed bool
}

func (e *fakeEnginePlayer) SetWake(func()) {}
func (e *fakeEnginePlayer) Frame(time.Time) (media.Picture, bool, bool) {
	return media.Picture{}, false, false
}
func (e *fakeEnginePlayer) Interval() time.Duration     { return 0 }
func (e *fakeEnginePlayer) State() (media.State, error) { return media.Ready, nil }
func (e *fakeEnginePlayer) Size() (int, int)            { return 0, 0 }
func (e *fakeEnginePlayer) Duration() time.Duration     { return 0 }
func (e *fakeEnginePlayer) Position() time.Duration     { return 0 }
func (e *fakeEnginePlayer) Play()                       {}
func (e *fakeEnginePlayer) Pause()                      {}
func (e *fakeEnginePlayer) Seek(time.Duration)          {}
func (e *fakeEnginePlayer) SetLoop(bool)                {}
func (e *fakeEnginePlayer) SetRate(float64)             {}
func (e *fakeEnginePlayer) SetVolume(float64)           {}
func (e *fakeEnginePlayer) SetMuted(bool)               {}
func (e *fakeEnginePlayer) Close() error                { e.closed = true; return nil }
func (e *fakeEnginePlayer) NativePlayer() uintptr {
	if e.closed {
		return 0
	}
	return e.id
}

// plainEnginePlayer is a media.Engine with no native player.
type plainEnginePlayer struct{ fakeEnginePlayer }

func (e *plainEnginePlayer) NativePlayer() uintptr { return 0 }

// TestVideoPlayerNativePlayer: a system engine's player object is the one
// NativePlayer returns, and a closed player, a decoder player, and an
// engine without one return 0.
func TestVideoPlayerNativePlayer(t *testing.T) {
	eng := &fakeEnginePlayer{id: 0x1234}
	p := &VideoPlayer{eng: eng, rate: 1, volume: 1}
	if got := p.NativePlayer(); got != 0x1234 {
		t.Fatalf("NativePlayer() = %#x, want 0x1234", got)
	}
	eng.Close()
	if got := p.NativePlayer(); got != 0 {
		t.Fatalf("NativePlayer() after engine close = %#x, want 0", got)
	}
	p.closed = true
	if got := p.NativePlayer(); got != 0 {
		t.Fatalf("NativePlayer() on a closed player = %#x, want 0", got)
	}
	plain := &VideoPlayer{eng: &plainEnginePlayer{}, rate: 1, volume: 1}
	if got := plain.NativePlayer(); got != 0 {
		t.Fatalf("NativePlayer() on an engine without one = %#x, want 0", got)
	}
	decoder := &VideoPlayer{rate: 1, volume: 1}
	if got := decoder.NativePlayer(); got != 0 {
		t.Fatalf("NativePlayer() on a decoder player = %#x, want 0", got)
	}
}
