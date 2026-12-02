//go:generate go run ./internal/gen/cmd ..

// Package host exposes MyGo's native platform contracts for external hosts
// (for example, platforms compiled with -tags mygo_host). Methods run on the
// host's serial UI thread; only methods documented as thread-safe may be called
// from other goroutines.
//
// This package is unstable: it tracks internal/platform with no compatibility
// promise across releases.
//
// Ordinary applications that do not import package host link none of it.
package host

import (
	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/unsupported"
	"github.com/egoist/mygo/internal/watchdriver"
)

// Use installs an external host backend before any MyGo API initializes the
// platform. A process owns one backend for its entire lifetime; calling Use
// after initialization or a previous installation returns an error.
func Use(b Backend) error { return platform.InstallBackend(b) }

// Base supplies explicit unsupported implementations of optional services.
// Hosts embed it and override lifecycle, dispatch, native windows, and the
// services they support.
type Base = unsupported.Backend

// KeyForRune maps a printable Unicode rune to its logical Key.
func KeyForRune(r rune) Key { return platform.KeyForRune(r) }

// KeyCodeForDOM maps a Web UI Events KeyboardEvent.code string to KeyCode.
func KeyCodeForDOM(code string) KeyCode { return platform.KeyCodeForDOM(code) }

// KeyCodeForEvdev maps a Linux evdev key code to KeyCode.
func KeyCodeForEvdev(code uint16) KeyCode { return platform.KeyCodeForEvdev(code) }

// ClientTextContext copies a bounded UTF-16 surrounding-text context.
func ClientTextContext(c TextInputClient) TextContext { return platform.ClientTextContext(c) }

// ClientDeleteRange resolves a relative UTF-16 deletion range around the selection.
func ClientDeleteRange(c TextInputClient, offset, count int) TextRange {
	return platform.ClientDeleteRange(c, offset, count)
}

// NormalizeTextRange clamps negative endpoints and orders Start <= End.
func NormalizeTextRange(r TextRange) TextRange { return platform.NormalizeTextRange(r) }

// FileWatchDriver drives one OS-backed file watch via the shared watchdriver loop.
type FileWatchDriver = watchdriver.Driver

// NewFileWatch starts a FileWatch running d and delivering notices to notify.
func NewFileWatch(d FileWatchDriver, notify func(FileWatchNotice)) FileWatch {
	if notify == nil {
		notify = func(platform.FileWatchNotice) {}
	}
	return watchdriver.New(d, notify)
}
