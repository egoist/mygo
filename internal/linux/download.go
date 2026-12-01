//go:build linux && !android && (amd64 || arm64)

package linux

import (
	"fmt"
	"net/url"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo/internal/platform"
)

// Downloads: the web context reports them, WebKit asks each where to save
// the file, and reports how it ended ("failed" comes before "finished").
// Progress of a watched download comes from the estimated-progress
// property's notifications, read as bytes received of the response's
// content length. WebKitGTK cannot pause a download, only cancel it.

type download struct {
	w         *window
	url, path string
	err       error
}

var (
	downloads       = map[ptr]*download{}
	downloadsHooked bool

	cbDownloadStarted, cbDownloadDestination, cbDownloadProgress, cbDownloadFinished, cbDownloadFailed ptr
)

func initDownloadCallbacks() {
	cbDownloadStarted = purego.NewCallback(func(ctx, d, data ptr) {
		w := theBackend.byWebView[webkitDownloadGetWebView(d)]
		if w == nil {
			return
		}
		downloads[d] = &download{w: w, url: goStr(webkitURIRequestGetURI(webkitDownloadGetRequest(d)))}
		connect(d, "decide-destination", cbDownloadDestination, 0)
		connect(d, "finished", cbDownloadFinished, 0)
		connect(d, "failed", cbDownloadFailed, 0)
	})
	cbDownloadDestination = purego.NewCallback(func(d, suggested, data ptr) bool {
		dl := downloads[d]
		if dl == nil {
			return false
		}
		dl.path = dl.w.h.DownloadStarted(dl.url, goStr(suggested))
		if dl.path == "" {
			delete(downloads, d)
			webkitDownloadCancel(d)
			return true
		}
		webkitDownloadSetAllowOverwrite(d, true)
		webkitDownloadSetDestination(d, cs((&url.URL{Scheme: "file", Path: dl.path}).String()))
		return true
	})
	cbDownloadFailed = purego.NewCallback(func(d, gerr, data ptr) {
		if dl := downloads[d]; dl != nil {
			// GError: domain, code, then the message.
			dl.err = fmt.Errorf("mygo: download failed: %s", goStr(*(*ptr)(unsafe.Add(*(*unsafe.Pointer)(unsafe.Pointer(&gerr)), 8))))
		}
	})
	cbDownloadFinished = purego.NewCallback(func(d, data ptr) {
		if dl := downloads[d]; dl != nil {
			delete(downloads, d)
			dl.w.h.DownloadFinished(dl.url, dl.path, dl.err)
		}
	})
}

// hookDownloads listens to the downloads of the web context once.
func hookDownloads() {
	if !downloadsHooked {
		downloadsHooked = true
		connect(webkitWebContextGetDefault(), "download-started", cbDownloadStarted, 0)
	}
}

// downloadFor returns the WebKitDownload of url saved at path, or 0 when
// none is running.
func downloadFor(url, path string) ptr {
	for d, dl := range downloads {
		if dl.url == url && dl.path == path {
			return d
		}
	}
	return 0
}

// downloadControl is ControlDownload's code, which LinkDownloadControls
// links: the backend's methods are linked into every app, and only call
// it.
var downloadControl func(url, path string, action platform.DownloadAction) error

// LinkDownloadControls links the code of download controls, when the app
// first controls a download.
func LinkDownloadControls() { downloadControl = controlDownload }

func (w *window) ControlDownload(url, path string, action platform.DownloadAction) error {
	if downloadControl == nil {
		return platform.ErrUnsupported
	}
	return downloadControl(url, path, action)
}

// controlDownload cancels or watches a download; WebKitGTK cannot pause
// one.
func controlDownload(url, path string, action platform.DownloadAction) error {
	if action == platform.DownloadPause || action == platform.DownloadResume {
		return platform.ErrUnsupported
	}
	d := downloadFor(url, path)
	if d == 0 {
		return platform.ErrNoDownload
	}
	if action == platform.DownloadCancel {
		webkitDownloadCancel(d)
		return nil
	}
	if cbDownloadProgress == 0 { // the first watch: made once, as callbacks are
		cbDownloadProgress = purego.NewCallback(func(d, pspec, data ptr) {
			if dl := downloads[d]; dl != nil && dl.path != "" {
				var total uint64
				if resp := webkitDownloadGetResponse(d); resp != 0 {
					total = webkitURIResponseGetContentLength(resp)
				}
				dl.w.h.DownloadProgress(dl.url, dl.path, int64(webkitDownloadGetReceivedDataLength(d)), int64(total))
			}
		})
	}
	connect(d, "notify::estimated-progress", cbDownloadProgress, 0)
	return nil
}
