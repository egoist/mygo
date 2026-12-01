package mygo

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo/internal/platform"
)

// ErrDownloadCanceled is what a download the app canceled ends with: the
// errors DownloadFinished reports wrap it, whatever the engine's own cause.
var ErrDownloadCanceled = platform.ErrDownloadCanceled

// DownloadEvent is passed to Page.OnWillDownload listeners. Setting Path
// chooses where the file goes; preventing the event cancels the download.
type DownloadEvent struct {
	Preventable
	// URL of the download.
	URL string
	// SuggestedName is the file name the page or the server suggests.
	SuggestedName string
	// Path is where the file is saved: by default SuggestedName in the
	// Downloads directory, numbered when a file has that name. A file
	// already at a Path listeners set is replaced.
	Path string
	// Download is the download, which ControlDownload follows and
	// controls while it runs. Page.OnDownloadDone receives the same
	// *Download once it ended.
	Download *Download
}

// Download is a page's download: DownloadEvent.Download while it runs,
// and what Page.OnDownloadDone receives once it ended, with Err set.
// ControlDownload reports its progress, and pauses, resumes or cancels it.
type Download struct {
	URL  string
	Path string
	// Err is why the download failed, or nil. It is set once the download
	// ended.
	Err error

	w *Window
	// served tells that the core serves the download itself, a custom
	// scheme's (downloadWriter); running that it registered and has not
	// ended, so that its controls reach it.
	served  bool
	running atomic.Bool
	// ctl holds its *DownloadControl, which ControlDownload makes: a
	// Value, so that the type of Download, which Page's methods name,
	// leads to none of the controls' methods ("Binary size" in the
	// architecture guide: Bind keeps every method that type reaches).
	ctl atomic.Value
}

// OnWillDownload is called when a page starts a download: a link with the
// download attribute, or a response the page cannot show, such as a file
// sent as an attachment. Without listeners, downloads are saved to the
// Downloads directory, and those of an untrusted page
// (PageOptions.Untrusted) are canceled.
func (p *Page) OnWillDownload(fn func(e *DownloadEvent)) (off func()) {
	listenDownloads()
	return p.w.onWillDownload.add(fn, false)
}

// OnDownloadDone is called when a download ended.
func (p *Page) OnDownloadDone(fn func(d *Download)) (off func()) {
	listenDownloads()
	return p.w.onDownloadDone.add(fn, false)
}

// heardDownloads holds what a page's downloads run once an app listens to
// them, which the first OnWillDownload or OnDownloadDone sets: apps that
// never do link none of it.
var heardDownloads atomic.Pointer[heardDownloadFuncs]

type heardDownloadFuncs struct {
	start  func(w *Window, url, suggested string, served bool) (string, *Download)
	finish func(w *Window, url, path string, err error)
}

func listenDownloads() {
	if heardDownloads.Load() == nil {
		heardDownloads.Store(&heardDownloadFuncs{startHeardDownload, finishHeardDownload})
	}
}

func (h *windowHandler) DownloadStarted(url, suggested string) string {
	path, _ := startDownload(h.w, url, suggested, false)
	return path
}

// startDownload returns where to save a download, "" to cancel it, and
// the Download the listeners heard of, nil without listeners; served
// tells that the core serves it itself (downloadWriter). Main thread.
func startDownload(w *Window, url, suggested string, served bool) (string, *Download) {
	if heard := heardDownloads.Load(); heard != nil {
		return heard.start(w, url, suggested, served)
	}
	return unheardDownloadPath(w, suggested), nil
}

// unheardDownloadPath is where a download nobody listens to goes.
func unheardDownloadPath(w *Window, suggested string) string {
	if w.untrusted {
		return ""
	}
	return defaultDownloadPath(downloadName(suggested))
}

// startHeardDownload is startDownload once an app listens: it asks the
// listeners where to save the download, and keeps it until it ends.
func startHeardDownload(w *Window, url, suggested string, served bool) (string, *Download) {
	if w.onWillDownload.len() == 0 && (w.untrusted || w.onDownloadDone.len() == 0) {
		return unheardDownloadPath(w, suggested), nil
	}
	name := downloadName(suggested)
	d := &Download{URL: url, w: w, served: served}
	e := &DownloadEvent{URL: url, SuggestedName: name, Path: defaultDownloadPath(name), Download: d}
	fire1(&w.onWillDownload, e)
	if e.prevented || e.Path == "" {
		return "", nil
	}
	d.Path = e.Path
	w.downloads = append(w.downloads, d)
	d.running.Store(true)
	if c := downloadControls.Load(); c != nil {
		c.started(d)
	}
	return e.Path, d
}

// downloadName is the file name of a download the page or the server
// suggests, without directories.
func downloadName(suggested string) string {
	name := filepath.Base(filepath.Clean("/" + strings.ReplaceAll(suggested, `\`, "/")))
	if name == "/" || name == "." || name == "" {
		name = "download"
	}
	return name
}

// defaultDownloadPath is where a download of name goes without listeners:
// the Downloads directory, numbered when a file has that name.
func defaultDownloadPath(name string) string {
	if dir, err := App.Path(PathDownloads); err == nil && os.MkdirAll(dir, 0o755) == nil {
		return uniquePath(filepath.Join(dir, name))
	}
	return ""
}

// findDownload returns the index in w.downloads of its running download
// of url saved at path, which numbered names keep apart, or -1.
func findDownload(w *Window, url, path string) int {
	for i, d := range w.downloads {
		if d.URL == url && d.Path == path {
			return i
		}
	}
	return -1
}

func (h *windowHandler) DownloadProgress(url, path string, received, total int64) {
	if c := downloadControls.Load(); c != nil {
		c.progress(h.w, url, path, received, total)
	}
}

func (h *windowHandler) DownloadFinished(url, path string, err error) {
	if heard := heardDownloads.Load(); heard != nil {
		heard.finish(h.w, url, path, err)
	}
}

// finishHeardDownload tells the listeners how a download ended.
func finishHeardDownload(w *Window, url, path string, err error) {
	d := &Download{URL: url, Path: path, w: w}
	if i := findDownload(w, url, path); i >= 0 {
		d = w.downloads[i]
		last := len(w.downloads) - 1
		w.downloads[i] = w.downloads[last]
		w.downloads[last] = nil
		w.downloads = w.downloads[:last]
		d.running.Store(false)
		if c := downloadControls.Load(); c != nil {
			err = c.ended(d, err)
		}
	}
	d.Err = err
	fire1(&w.onDownloadDone, d)
}

// stopDownloads lets the writers of w's scheme downloads go, which a
// paused one holds: w is going away.
func (w *Window) stopDownloads() {
	if c := downloadControls.Load(); c != nil {
		c.closed(w)
	}
}

// uniquePath numbers path, like "name (2).ext", when a file has that name.
func uniquePath(path string) string {
	if _, err := os.Lstat(path); err != nil {
		return path
	}
	ext := filepath.Ext(path)
	base := strings.TrimSuffix(path, ext)
	for i := 2; ; i++ {
		p := base + " (" + strconv.Itoa(i) + ")" + ext
		if _, err := os.Lstat(p); err != nil {
			return p
		}
	}
}

// DownloadControl follows and controls a download: its progress, pausing,
// resuming and canceling. ControlDownload returns it.
type DownloadControl struct {
	d *Download
	// onProgress's listeners read the progress from received and total
	// (main thread), which spares apps an instantiation of listeners.
	onProgress      listeners[func()]
	received, total int64
	// canceled records that the app canceled the download, so that how it
	// ended is reported as ErrDownloadCanceled whatever the engine names;
	// watch that it has progress listeners, watched that the engine was
	// asked to report its progress (DownloadWatch).
	canceled, watch, watched atomic.Bool
	// reported is the bytes a scheme download reported last (its writer's
	// goroutine).
	reported int64

	// mu guards a scheme download's state: paused holds its writer until
	// wake closes, which Resume and stop do; stopped ends it.
	mu      sync.Mutex
	paused  bool
	stopped bool
	wake    chan struct{}
}

// ControlDownload returns the controls of d, a download that a
// DownloadEvent handed the app: they report its progress, and pause,
// resume or cancel it while it runs. It returns the same controls for the
// same download, from any goroutine.
//
// Controls are a function rather than methods of Download so that apps
// that never call it link none of them.
func ControlDownload(d *Download) *DownloadControl {
	if downloadControls.Load() == nil {
		onMain(linkDownloadControlFuncs)
	}
	d.ctl.CompareAndSwap(nil, &DownloadControl{d: d})
	return d.control()
}

// control returns d's controls, nil until the app made them.
func (d *Download) control() *DownloadControl {
	c, _ := d.ctl.Load().(*DownloadControl)
	return c
}

// downloadControls holds what a page's downloads run once the app
// controls one, which the first ControlDownload sets. All but write run
// on the main thread.
var downloadControls atomic.Pointer[downloadControlFuncs]

type downloadControlFuncs struct {
	// started runs once d registered: an OnProgress called before, from
	// the OnWillDownload listener, has the engine watch it.
	started func(d *Download)
	// progress tells the listeners of w's download of url saved at path.
	progress func(w *Window, url, path string, received, total int64)
	// ended returns how d ended, wrapping ErrDownloadCanceled when the
	// app canceled it.
	ended func(d *Download, err error) error
	// closed lets the writers of w's scheme downloads go, paused or not,
	// as w goes away.
	closed func(w *Window)
	// write runs before each write of a scheme download, on its writer's
	// goroutine, and with final once its handler returned: it holds the
	// writer while the download is paused, returns ErrDownloadCanceled
	// once it was canceled, and reports the progress. Browsers, which
	// serve no scheme downloads, have none.
	write func(w *downloadWriter, final bool) error
}

// linkDownloadControlFuncs links the controls' code, the backend's too
// (main thread).
func linkDownloadControlFuncs() {
	if downloadControls.Load() != nil {
		return
	}
	linkDownloadControls()
	c := &downloadControlFuncs{
		started: func(d *Download) {
			if c := d.control(); c != nil && c.watch.Load() {
				// The backend keeps the download once DownloadStarted
				// returned: watch it on the next turn.
				postMain(c.watchEngine)
			}
		},
		progress: func(w *Window, url, path string, received, total int64) {
			if i := findDownload(w, url, path); i >= 0 {
				if c := w.downloads[i].control(); c != nil {
					c.received, c.total = received, total
					fire(&c.onProgress)
				}
			}
		},
		ended: func(d *Download, err error) error {
			if c := d.control(); c != nil && err != nil && c.canceled.Load() && !errors.Is(err, ErrDownloadCanceled) {
				err = fmt.Errorf("%w: %w", ErrDownloadCanceled, err)
			}
			return err
		},
		closed: func(w *Window) {
			for _, d := range w.downloads {
				if c := d.control(); c != nil {
					c.stop()
				}
			}
		},
	}
	schemeDownloadControls(c)
	downloadControls.Store(c)
}

// errNotRunning is what controls return outside a running download.
var errNotRunning = errors.New("mygo: the download is not running")

// OnProgress registers fn to run as the download's bytes arrive, with the
// bytes received so far and the total the server announced, 0 when it is
// unknown. It runs on the main thread. The returned function removes the
// listener.
func (c *DownloadControl) OnProgress(fn func(received, total int64)) (off func()) {
	off = c.onProgress.add(func() { fn(c.received, c.total) }, false)
	c.watch.Store(true)
	if c.d.running.Load() {
		c.watchEngine()
	}
	return off
}

// watchEngine has the engine report the download's progress, once.
// Scheme downloads report their own.
func (c *DownloadControl) watchEngine() {
	if c.d.running.Load() && !c.d.served && c.watched.CompareAndSwap(false, true) {
		c.engine(platform.DownloadWatch)
	}
}

// Pause pauses a running download, which Resume continues. It returns
// ErrUnsupported for the engine's downloads on macOS and Linux, whose
// WKWebView and WebKitGTK can only cancel them, and an error once the
// download ended. Downloads of the app's own schemes pause everywhere.
// Pause, Resume and Cancel act on a running download: called from the
// OnWillDownload listener, before it registered, they reach nothing
// (prevent the event to cancel the download there).
func (c *DownloadControl) Pause() error { return c.setPaused(true) }

// Resume continues a paused download, with the same limits as Pause.
func (c *DownloadControl) Resume() error { return c.setPaused(false) }

func (c *DownloadControl) setPaused(paused bool) error {
	switch {
	case !c.d.running.Load():
		return errNotRunning
	case c.d.served:
		c.mu.Lock()
		if !c.stopped && paused != c.paused {
			if c.paused = paused; paused {
				c.wake = make(chan struct{})
			} else {
				close(c.wake)
			}
		}
		c.mu.Unlock()
		return nil
	}
	action := platform.DownloadResume
	if paused {
		action = platform.DownloadPause
	}
	return c.engine(action)
}

// Cancel stops a running download, which ends with ErrDownloadCanceled.
func (c *DownloadControl) Cancel() {
	if !c.d.running.Load() {
		return // nothing to cancel, and no error to relabel
	}
	c.canceled.Store(true)
	if c.d.served {
		c.stop()
	} else {
		c.engine(platform.DownloadCancel)
	}
}

// engine has the engine pause, resume, cancel or watch the download.
func (c *DownloadControl) engine(action platform.DownloadAction) (err error) {
	d := c.d
	d.w.do(func(n platform.Window) { err = n.ControlDownload(d.URL, d.Path, action) })
	return err
}

// stop ends a scheme download's writer, paused or not.
func (c *DownloadControl) stop() {
	c.mu.Lock()
	if !c.stopped {
		c.stopped = true
		if c.paused {
			close(c.wake)
		}
	}
	c.mu.Unlock()
}
