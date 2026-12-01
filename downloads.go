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
	// Download controls the download once it runs: its progress, pausing,
	// resuming and canceling. OnDownloadDone receives the same object.
	Download *Download
}

// Download is a download: the handle DownloadEvent carries while it runs,
// and what Page.OnDownloadDone receives once it ended, with Err set.
type Download struct {
	URL  string
	Path string
	// Err is why the download failed, or nil. It is set once the download
	// ended.
	Err error

	w *Window
	// state is downloadRunning while the download registered and has not
	// ended, so that controls reach it, with downloadServed when the core
	// serves it itself (downloadWriter), a custom scheme's download.
	state atomic.Uint32
	// ctl holds the download's *downloadControls, which the first
	// OnProgress, Pause, Resume or Cancel makes: a Value, so that the
	// type of Download leads to none of their types.
	ctl atomic.Value
}

// Download.state's bits.
const (
	downloadRunning = 1 << iota
	downloadServed
)

// downloadHooks is how what every download runs through (DownloadProgress,
// DownloadFinished, a window's teardown, downloadWriter) reaches the
// controls. The first OnProgress, Pause, Resume or Cancel sets it
// (Download.controls), so apps that never call them don't link them.
var downloadHooks atomic.Pointer[downloadHookFuncs]

type downloadHookFuncs struct {
	// progress tells the listeners of the window's download of url saved
	// at path; ended returns how d ended, wrapping ErrDownloadCanceled
	// when the app canceled it; stop lets the writers of the window's
	// scheme downloads go, paused or not, as the window goes away. All
	// run on the main thread.
	progress func(w *Window, url, path string, received, total int64)
	ended    func(d *Download, err error) error
	stop     func(w *Window)
	// started runs once d registered (main thread): an OnProgress called
	// before, from the OnWillDownload listener, has the engine watch it.
	started func(d *Download)
	// write runs before each write of a scheme download, on its writer's
	// goroutine, and with final once its handler returned: it holds the
	// writer while the download is paused, returns ErrDownloadCanceled
	// once it was canceled, and reports the progress. Browsers, which
	// serve no scheme downloads, have none.
	write func(w *downloadWriter, final bool) error
}

// controls makes d's controls, and tells whether d is a scheme download
// and is running.
func (d *Download) controls() (c *downloadControls, scheme, running bool) {
	if downloadHooks.Load() == nil {
		hooks := &downloadHookFuncs{
			progress: func(w *Window, url, path string, received, total int64) {
				if _, d := w.download(url, path); d != nil {
					if c := d.control(); c != nil {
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
			stop: func(w *Window) {
				for _, d := range w.downloads {
					if c := d.control(); c != nil {
						c.stop()
					}
				}
			},
			started: func(d *Download) {
				if c := d.control(); c != nil && c.watch.Load() {
					// The backend keeps the download once DownloadStarted
					// returned: watch it on the next turn.
					postMain(func() { d.watch(c) })
				}
			},
		}
		schemeDownloadHooks(hooks)
		downloadHooks.CompareAndSwap(nil, hooks)
	}
	d.ctl.CompareAndSwap(nil, &downloadControls{})
	state := d.state.Load()
	return d.control(), state&downloadServed != 0, state&downloadRunning != 0
}

// control returns d's controls, nil until an app made them.
func (d *Download) control() *downloadControls {
	c, _ := d.ctl.Load().(*downloadControls)
	return c
}

// errNotRunning is what controls return outside a running download.
var errNotRunning = errors.New("mygo: the download is not running")

// OnProgress registers fn to run as the download's bytes arrive, with the
// bytes received so far and the total the server announced, 0 when it is
// unknown. It runs on the main thread. The returned function removes the
// listener.
func (d *Download) OnProgress(fn func(received, total int64)) (off func()) {
	c, _, running := d.controls()
	off = c.onProgress.add(func() { fn(c.received, c.total) }, false)
	c.watch.Store(true)
	if running {
		d.watch(c)
	}
	return off
}

// watch has the engine report d's progress, once. Scheme downloads report
// their own.
func (d *Download) watch(c *downloadControls) {
	if d.state.Load() == downloadRunning && c.watched.CompareAndSwap(false, true) {
		d.engine(platform.DownloadWatch)
	}
}

// Pause pauses a running download, which Resume continues. It returns
// ErrUnsupported for the engine's downloads on macOS and Linux, whose
// WKWebView and WebKitGTK can only cancel them, and an error once the
// download ended. Downloads of the app's own schemes pause everywhere.
// Pause, Resume and Cancel act on a running download: called from the
// OnWillDownload listener, before it registered, they reach nothing.
func (d *Download) Pause() error { return d.setPaused(true) }

// Resume continues a paused download, with the same limits as Pause.
func (d *Download) Resume() error { return d.setPaused(false) }

func (d *Download) setPaused(paused bool) error {
	c, scheme, running := d.controls()
	switch {
	case !running:
		return errNotRunning
	case scheme:
		c.setPaused(paused)
		return nil
	}
	action := platform.DownloadResume
	if paused {
		action = platform.DownloadPause
	}
	return d.engine(action)
}

// Cancel stops a running download, which ends with ErrDownloadCanceled.
func (d *Download) Cancel() {
	c, scheme, running := d.controls()
	if !running {
		return // nothing to cancel, and no error to relabel
	}
	c.canceled.Store(true)
	if scheme {
		c.stop()
	} else {
		d.engine(platform.DownloadCancel)
	}
}

// engine has the engine pause, resume or cancel d.
func (d *Download) engine(action platform.DownloadAction) (err error) {
	d.w.do(func(n platform.Window) { err = n.ControlDownload(d.URL, d.Path, action) })
	return err
}

// downloadControls is a download's controls and progress listeners.
type downloadControls struct {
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

func (c *downloadControls) setPaused(paused bool) {
	c.mu.Lock()
	if !c.stopped && paused != c.paused {
		if c.paused = paused; paused {
			c.wake = make(chan struct{})
		} else {
			close(c.wake)
		}
	}
	c.mu.Unlock()
}

func (c *downloadControls) stop() {
	c.mu.Lock()
	if !c.stopped {
		c.stopped = true
		if c.paused {
			close(c.wake)
		}
	}
	c.mu.Unlock()
}

// OnWillDownload is called when a page starts a download: a link with the
// download attribute, or a response the page cannot show, such as a file
// sent as an attachment. Without listeners, downloads are saved to the
// Downloads directory, and those of an untrusted page
// (PageOptions.Untrusted) are canceled.
func (p *Page) OnWillDownload(fn func(e *DownloadEvent)) (off func()) {
	return p.w.onWillDownload.add(fn, false)
}

// OnDownloadDone is called when a download ended.
func (p *Page) OnDownloadDone(fn func(d *Download)) (off func()) {
	return p.w.onDownloadDone.add(fn, false)
}

// download returns the window's download of url saved at path, which
// numbered names keep apart, or nil when none is running.
func (w *Window) download(url, path string) (int, *Download) {
	for i, d := range w.downloads {
		if d.URL == url && d.Path == path {
			return i, d
		}
	}
	return -1, nil
}

func (h *windowHandler) DownloadStarted(url, suggested string) string {
	path, _ := h.startDownload(url, suggested, false)
	return path
}

// startDownload asks the listeners where to save a download, and
// registers it, as a scheme download the core serves itself with scheme.
func (h *windowHandler) startDownload(url, suggested string, scheme bool) (string, *Download) {
	if h.w.untrusted && h.w.onWillDownload.len() == 0 {
		return "", nil
	}
	name := filepath.Base(filepath.Clean("/" + strings.ReplaceAll(suggested, `\`, "/")))
	if name == "/" || name == "." || name == "" {
		name = "download"
	}
	e := &DownloadEvent{URL: url, SuggestedName: name}
	if dir, err := App.Path(PathDownloads); err == nil && os.MkdirAll(dir, 0o755) == nil {
		e.Path = uniquePath(filepath.Join(dir, name))
	}
	d := &Download{URL: url, w: h.w}
	e.Download = d
	fire1(&h.w.onWillDownload, e)
	if e.prevented || e.Path == "" {
		return "", nil
	}
	d.Path = e.Path
	h.w.downloads = append(h.w.downloads, d)
	state := uint32(downloadRunning)
	if scheme {
		state |= downloadServed
	}
	d.state.Store(state)
	if hooks := downloadHooks.Load(); hooks != nil {
		hooks.started(d)
	}
	return e.Path, d
}

func (h *windowHandler) DownloadProgress(url, path string, received, total int64) {
	if hooks := downloadHooks.Load(); hooks != nil {
		hooks.progress(h.w, url, path, received, total)
	}
}

func (h *windowHandler) DownloadFinished(url, path string, err error) {
	i, d := h.w.download(url, path)
	if d != nil {
		last := len(h.w.downloads) - 1
		h.w.downloads[i] = h.w.downloads[last]
		h.w.downloads[last] = nil
		h.w.downloads = h.w.downloads[:last]
	} else {
		d = &Download{URL: url, Path: path, w: h.w}
	}
	d.state.Store(0)
	if hooks := downloadHooks.Load(); hooks != nil {
		err = hooks.ended(d, err)
	}
	d.Err = err
	fire1(&h.w.onDownloadDone, d)
}

// stopDownloads lets the writers of the window's scheme downloads go,
// which a paused download holds: the window is going away.
func (w *Window) stopDownloads() {
	if hooks := downloadHooks.Load(); hooks != nil {
		hooks.stop(w)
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
