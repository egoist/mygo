package platform

import (
	"errors"
	"sync"
)

var (
	backendMu        sync.Mutex
	installedBackend Backend
	backendLocked    bool
)

// InstallBackend installs an external host backend before any API initializes
// the process backend. A process owns one backend for its entire lifetime.
func InstallBackend(b Backend) error {
	if b == nil {
		return errors.New("mygo: nil native backend")
	}
	backendMu.Lock()
	defer backendMu.Unlock()
	if backendLocked || installedBackend != nil {
		return errors.New("mygo: native backend already initialized")
	}
	installedBackend = b
	return nil
}

// TakeBackend locks and returns the process backend, invoking fallback only
// when no external backend was installed through InstallBackend.
func TakeBackend(fallback func() Backend) Backend {
	backendMu.Lock()
	defer backendMu.Unlock()
	backendLocked = true
	if installedBackend != nil {
		return installedBackend
	}
	installedBackend = fallback()
	return installedBackend
}

// CurrentBackend returns the process backend once installed or initialized,
// or nil before then.
func CurrentBackend() Backend {
	backendMu.Lock()
	defer backendMu.Unlock()
	return installedBackend
}
