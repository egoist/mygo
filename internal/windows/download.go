//go:build windows && (amd64 || arm64)

package windows

import (
	"unsafe"

	"github.com/egoist/mygo/internal/platform"
)

// download is a download in progress: its URL and the path it is saved
// to, as the core knows them, and its ICoreWebView2DownloadOperation, a
// reference the window owns until the download ends.
type download struct {
	url, path string
	op        uintptr
}

// downloadOperation returns the ICoreWebView2DownloadOperation of the
// download of url saved at path, or 0 when none is running.
func (w *window) downloadOperation(url, path string) uintptr {
	for _, d := range w.downloads {
		if d.url == url && d.path == path {
			return d.op
		}
	}
	return 0
}

// finishDownload forgets the download of op, which ended, releases its
// operation and reports how it ended.
func (w *window) finishDownload(op uintptr, err error) {
	for i, d := range w.downloads {
		if d.op == op {
			last := len(w.downloads) - 1
			w.downloads[i] = w.downloads[last]
			w.downloads = w.downloads[:last]
			release(op)
			w.h.DownloadFinished(d.url, d.path, err)
			return
		}
	}
}

// downloadControl is ControlDownload's code, which LinkDownloadControls
// links: the backend's methods are linked into every app, and only call
// it.
var downloadControl func(w *window, url, path string, action platform.DownloadAction) error

// LinkDownloadControls links the code of download controls, when the app
// first controls a download.
func LinkDownloadControls() { downloadControl = controlDownload }

func (w *window) ControlDownload(url, path string, action platform.DownloadAction) error {
	if downloadControl == nil {
		return platform.ErrUnsupported
	}
	return downloadControl(w, url, path, action)
}

// controlDownload pauses, resumes, cancels or watches a download. A
// paused one is interrupted with the user-paused reason, which Resume
// continues.
func controlDownload(w *window, url, path string, action platform.DownloadAction) error {
	op := w.downloadOperation(url, path)
	if op == 0 {
		return platform.ErrNoDownload
	}
	if action == platform.DownloadWatch {
		var tok int64
		withHandler(func(sender, _ uintptr) {
			var received, total int64
			comCall(sender, dlOpGetBytesReceived, uintptr(unsafe.Pointer(&received)))
			comCall(sender, dlOpGetTotalBytesToReceive, uintptr(unsafe.Pointer(&total)))
			w.h.DownloadProgress(url, path, received, total)
		}, func(h uintptr) uintptr {
			return comCall(op, dlOpAddBytesReceivedChanged, h, uintptr(unsafe.Pointer(&tok)))
		})
		return nil
	}
	method := [...]int{dlOpPause, dlOpResume, dlOpCancel}[action]
	if r := comCall(op, method); failed(r) {
		return hresultError("ICoreWebView2DownloadOperation."+[...]string{"Pause", "Resume", "Cancel"}[action], r)
	}
	return nil
}
