//go:build linux && !android && (amd64 || arm64)

package linuxgtk3

import (
	"path/filepath"
	"strings"
	"syscall"

	"github.com/egoist/mygo/internal/platform"
)

// Newer platform methods that this reduced GTK 3 backend does not need for
// app1: web-page suspension is a no-op and tray additions are ignored.

func (w *window) SetMemoryTarget(platform.MemoryTarget) {}
func (w *window) Suspend(cb func(error))                { cb(platform.ErrUnsupported) }
func (w *window) Resume()                               {}
func (w *window) IsSuspended() bool                     { return false }

func (t *tray) SetRemovable(bool) {}
func (t *tray) Visible() bool     { return true }
func (t *tray) SetVisible(bool)   {}
func (t *tray) SetImageSize(png []byte, template bool, _, _ int) error {
	return t.SetImage(png, template)
}
func (t *tray) SetAccessibilityLabel(string) {}
func (t *tray) SetFileDropEnabled(bool)      {}

// LinkTrays is a no-op: app1 uses no tray icon.
func LinkTrays() {}

// FileManager is the desktop's file manager bridge (unused by app1).
type FileManager struct{}

func (FileManager) ShowItemInFolder(path string) { shell{}.ShowItemInFolder(path) }
func (f FileManager) RevealItem(path string, done func(error)) {
	if done != nil {
		done(shell{}.OpenPath(path))
	}
}

// NewProxyDataStore returns an error because this reduced backend serves no
// web pages (app1 shows only native UI).
func NewProxyDataStore(platform.AppController, platform.DataStoreOptions) (platform.DataStore, error) {
	return nil, platform.ErrUnsupported
}

// LaunchExecutable starts a program in its own session. A desktop entry
// may activate an existing app over D-Bus and has its own Exec syntax.
func LaunchExecutable(path string, options platform.LaunchOptions) error {
	if strings.EqualFold(filepath.Ext(filepath.Clean(path)), ".desktop") {
		return platform.Unsupported("mygo: a desktop entry cannot take launch options, use the executable path")
	}
	return options.Start(path, &syscall.SysProcAttr{Setsid: true}, nil)
}
