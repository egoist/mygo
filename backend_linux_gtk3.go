//go:build linux && !android && (amd64 || arm64) && mygo_gtk3

package mygo

import (
	"github.com/egoist/mygo/internal/linuxgtk3"
	"github.com/egoist/mygo/internal/platform"
)

// The GTK 3 backend for older distributions (Kylin V10 SP1 ships GTK 3.24
// and no GTK 4). It covers the APIs app1 uses: windows showing native UI,
// dialogs, clipboard, theme and screen queries.

func newBackend() platform.Backend { return linuxgtk3.New() }

func systemFileManager() platform.FileManager { return linuxgtk3.FileManager{} }

func linkContentRules() { linuxgtk3.LinkContentRules() }

func linkDownloadControls(progress platform.DownloadProgress) func(platform.Page, string, string, platform.DownloadAction) error {
	return linuxgtk3.LinkDownloadControls(progress)
}

func linkNowPlaying() { linuxgtk3.LinkNowPlaying() }

func linkNotificationImages() { linuxgtk3.LinkNotificationImages() }

func linkMenuIcons() { linuxgtk3.LinkMenuIcons() }

func linkContextMenus() { linuxgtk3.LinkContextMenus() }

func linkDMABUFProbe() { linuxgtk3.LinkDMABUFProbe() }

func linkTrays() { linuxgtk3.LinkTrays() }

var openProxyStore = linuxgtk3.NewProxyDataStore

func launchExecutable(path string, options platform.LaunchOptions, done func(error)) {
	done(linuxgtk3.LaunchExecutable(path, options))
}

func supportsSessionProxy() bool { return false }
