//go:build linux && !android && (amd64 || arm64 || loong64) && !mygo_drm

package mygo

import (
	"errors"
	"fmt"
	"os"
	"sync/atomic"
	"syscall"

	"github.com/egoist/mygo/internal/linux"
	"github.com/egoist/mygo/internal/platform"
)

// newDRMBackend is registered by linkLinuxDRM when App.SetLinuxDisplay is
// called, so desktop apps without DRM do not link internal/drm or its drivers.
var newDRMBackend func() platform.Backend

// linuxBackend defers choosing between GTK and direct DRM/KMS until Init so
// pre-Run calls (such as isMainThread, App.Name, Theme.SetSource, or
// App.SetLinuxDisplay) never freeze the backend before options are applied.
type linuxBackend struct {
	platform.Backend // main thread only
	initial          platform.Backend
	active           atomic.Pointer[platform.Backend]
}

func newBackend() platform.Backend {
	gtk := linux.New()
	return &linuxBackend{Backend: gtk, initial: gtk}
}

func (b *linuxBackend) current() platform.Backend {
	if p := b.active.Load(); p != nil {
		return *p
	}
	return b.initial
}

func (b *linuxBackend) Init(h platform.AppHandler, opts platform.AppOptions) error {
	want, err := opts.LinuxDisplay.ResolveBackend(os.Getenv)
	if err != nil {
		return err
	}
	autoDRM := want == platform.LinuxAuto && newDRMBackend != nil && !hasDisplayServer(os.Getenv, os.Stat)
	if want == platform.LinuxDRM || autoDRM {
		if newDRMBackend == nil {
			return errors.New("mygo: Linux DRM/KMS backend is not linked (call App.SetLinuxDisplay before App.Run, or build with -tags mygo_drm)")
		}
		d, err := opts.LinuxDisplay.WithEnv(os.Getenv)
		if err != nil {
			return err
		}
		opts.LinuxDisplay = d
		b.Backend = newDRMBackend()
	}
	if err := b.Backend.Init(h, opts); err != nil {
		if autoDRM {
			return fmt.Errorf("mygo: no display server found, and DRM/KMS failed: %w", err)
		}
		return err
	}
	chosen := b.Backend
	b.active.Store(&chosen)
	return nil
}

func (b *linuxBackend) IsMainThread() bool {
	return syscall.Gettid() == syscall.Getpid()
}

func (b *linuxBackend) Signal() {
	if p := b.active.Load(); p != nil {
		(*p).Signal()
	}
}

func (b *linuxBackend) Wake() {
	if p := b.active.Load(); p != nil {
		(*p).Wake()
	}
}

func (b *linuxBackend) App() platform.AppController { return b.current().App() }
func (b *linuxBackend) Secrets() platform.Secrets   { return b.current().Secrets() }
func (b *linuxBackend) WebViewAvailable() bool      { return b.current().WebViewAvailable() }
func (b *linuxBackend) Applications() ([]platform.Application, error) {
	return b.current().Applications()
}
func (b *linuxBackend) NewFileWatch(notify func(platform.FileWatchNotice)) (platform.FileWatch, error) {
	return b.current().NewFileWatch(notify)
}
func (b *linuxBackend) ReplaceFile(target, replacement string) error {
	return b.current().ReplaceFile(target, replacement)
}

func (b *linuxBackend) Exiting() {
	if e, ok := b.current().(platform.ExitBackend); ok {
		e.Exiting()
	}
}

func (b *linuxBackend) RestoreForExit() {
	if r, ok := b.current().(platform.SignalRestoreBackend); ok {
		r.RestoreForExit()
	}
}

func (b *linuxBackend) SetStyleSheet(css string) error {
	if s, ok := b.Backend.(platform.StyleBackend); ok {
		return s.SetStyleSheet(css)
	}
	return nil
}

func (b *linuxBackend) WindowButtons() (start, end []string) {
	if wb, ok := b.Backend.(platform.WindowButtonsBackend); ok {
		return wb.WindowButtons()
	}
	return nil, nil
}

func systemFileManager() platform.FileManager { return linux.FileManager{} }

func linkContentRules() { linux.LinkContentRules() }

func linkDownloadControls(progress platform.DownloadProgress) func(platform.Page, string, string, platform.DownloadAction) error {
	return linux.LinkDownloadControls(progress)
}

func linkNowPlaying() { linux.LinkNowPlaying() }

func linkNotificationImages() { linux.LinkNotificationImages() }

func linkMenuIcons() { linux.LinkMenuIcons() }

func linkContextMenus() { linux.LinkContextMenus() }

func linkFileChoosers() { linux.LinkFileChoosers() }

func linkDMABUFProbe() { linux.LinkDMABUFProbe() }

func linkTrays() { linux.LinkTrays() }

var openProxyStore = linux.NewProxyDataStore

func launchExecutable(path string, options platform.LaunchOptions, done func(error)) {
	done(linux.LaunchExecutable(path, options))
}

func supportsSessionProxy() bool { return true }
