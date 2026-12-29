// Package audioroute coordinates opt-in voice capture with the audio mixer's
// playback. It is internal so capture backends can supply a render reference
// without depending on the mixer or changing the app's audio API.
package audioroute

import (
	"sync/atomic"
	"time"
)

// Device is an alternate render stream owned by the output goroutine.
type Device interface {
	Write([]float32) error
	Close()
}

// Route is immutable once installed. The mixer reopens its render stream
// when the active route changes. PulseSink names a virtual PulseAudio sink;
// Open supplies a render stream for a duplex AudioUnit on macOS.
type Route struct {
	PulseSink string
	Open      func(ahead time.Duration, rate int) (Device, int, int, error)
}

var current atomic.Pointer[Route]

// Acquire installs a route only if no other capture session has one.
func Acquire(r *Route) bool { return current.CompareAndSwap(nil, r) }

// Release removes only this session's route.
func Release(r *Route) { current.CompareAndSwap(r, nil) }

// Current returns the current route, nil for the ordinary system output.
func Current() *Route { return current.Load() }
