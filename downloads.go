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
	// type of Download leads to none of their types. A scheme download's
	// writer holds it too.
	ctl atomic.Value
}

// Download.state's bits.
const (
	downloadRunning = 1 << iota
	downloadServed
)

// downloadHooks is how what every app runs when a page downloads
// (DownloadStarted, DownloadProgress, DownloadFinished, a window's
// teardown, downloadWriter) reaches the listeners, the Download they get
// and its controls. The first OnWillDownload or OnDownloadDone sets the
// listeners' (listenDownloads), the first OnProgress, Pause, Resume or
// Cancel the controls' (Download.controls): apps that never call them
// link none of it.
var downloadHooks atomic.Pointer[downloadHookFuncs]

type downloadHookFuncs struct {
	// start, finish and closed are the listeners' (startHeardDownload,
	// finishHeardDownload, closeHeardDownloads).
	start  func(w *Window, url, suggested string, scheme bool) (string, *atomic.Value)
	finish func(w *Window, url, path string, err error)
	closed func(w *Window)

	// The controls' hooks, nil until there are controls. progress tells
	// the listeners of the window's download of url saved at path; ended
	// returns how d ended, wrapping ErrDownloadCanceled when the app
	// canceled it; stop lets the writer of a scheme download go, paused
	// or not, as its window goes away. All run on the main thread.
	progress func(w *Window, url, path string, received, total int64)
	ended    func(d *Download, err error) error
	stop     func(d *Download)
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
	for old := downloadHooks.Load(); old == nil || old.progress == nil; old = downloadHooks.Load() {
		hooks := &downloadHookFuncs{
			progress: func(w *Window, url, path string, received, total int64) {
				if _, _, d := findDownload(w, url, path); d != nil {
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
			stop: func(d *Download) {
				if c := d.control(); c != nil {
					c.stop()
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
		if old != nil {
			hooks.start, hooks.finish, hooks.closed = old.start, old.finish, old.closed
		}
		schemeDownloadHooks(hooks)
		downloadHooks.CompareAndSwap(old, hooks)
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
	return p.w.listenDownloads().will.add(fn, false)
}

// OnDownloadDone is called when a download ended.
func (p *Page) OnDownloadDone(fn func(d *Download)) (off func()) {
	return p.w.listenDownloads().done.add(fn, false)
}

// downloadEvents are a window's download listeners, which the first
// OnWillDownload or OnDownloadDone makes, and the downloads they heard of
// that have not ended (running, main thread). The window holds them in an
// atomic.Value, so that its type leads to none of the download types.
type downloadEvents struct {
	will    listeners[func(*DownloadEvent)]
	done    listeners[func(*Download)]
	running []*Download
}

// listenDownloads returns w's download listeners, made on first use.
func (w *Window) listenDownloads() *downloadEvents {
	for old := downloadHooks.Load(); old == nil || old.start == nil; old = downloadHooks.Load() {
		hooks := &downloadHookFuncs{}
		if old != nil {
			*hooks = *old
		}
		hooks.start, hooks.finish, hooks.closed = startHeardDownload, finishHeardDownload, closeHeardDownloads
		downloadHooks.CompareAndSwap(old, hooks)
	}
	w.downloadEvents.CompareAndSwap(nil, &downloadEvents{})
	return w.downloadListeners()
}

// downloadListeners returns w's download listeners, nil when none were
// ever added.
func (w *Window) downloadListeners() *downloadEvents {
	l, _ := w.downloadEvents.Load().(*downloadEvents)
	return l
}

func (h *windowHandler) DownloadStarted(url, suggested string) string {
	path, _ := startDownload(h.w, url, suggested, false)
	return path
}

// startDownload returns where to save a download, "" to cancel it, and the
// Value of its controls (Download.ctl), nil when nobody listens; scheme
// tells that the core serves it itself (downloadWriter).
func startDownload(w *Window, url, suggested string, scheme bool) (string, *atomic.Value) {
	if hooks := downloadHooks.Load(); hooks != nil && hooks.start != nil {
		return hooks.start(w, url, suggested, scheme)
	}
	if w.untrusted {
		return "", nil
	}
	return defaultDownloadPath(downloadName(suggested)), nil
}

// startHeardDownload is startDownload once an app listens: it asks the
// listeners where to save the download, and registers it.
func startHeardDownload(w *Window, url, suggested string, scheme bool) (string, *atomic.Value) {
	l := w.downloadListeners()
	if l == nil { // another window's page listens
		if w.untrusted {
			return "", nil
		}
		return defaultDownloadPath(downloadName(suggested)), nil
	}
	if w.untrusted && l.will.len() == 0 {
		return "", nil
	}
	name := downloadName(suggested)
	e := &DownloadEvent{URL: url, SuggestedName: name, Path: defaultDownloadPath(name)}
	d := &Download{URL: url, w: w}
	e.Download = d
	fire1(&l.will, e)
	if e.prevented || e.Path == "" {
		return "", nil
	}
	d.Path = e.Path
	l.running = append(l.running, d)
	state := uint32(downloadRunning)
	if scheme {
		state |= downloadServed
	}
	d.state.Store(state)
	if hooks := downloadHooks.Load(); hooks.started != nil {
		hooks.started(d)
	}
	return e.Path, &d.ctl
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

// findDownload returns w's running download of url saved at path, which
// numbered names keep apart, and its index in l.running; l is nil when
// w's page never listened.
func findDownload(w *Window, url, path string) (l *downloadEvents, i int, d *Download) {
	if l = w.downloadListeners(); l != nil {
		for i, d := range l.running {
			if d.URL == url && d.Path == path {
				return l, i, d
			}
		}
	}
	return l, -1, nil
}

func (h *windowHandler) DownloadProgress(url, path string, received, total int64) {
	if hooks := downloadHooks.Load(); hooks != nil && hooks.progress != nil {
		hooks.progress(h.w, url, path, received, total)
	}
}

func (h *windowHandler) DownloadFinished(url, path string, err error) {
	if hooks := downloadHooks.Load(); hooks != nil && hooks.start != nil {
		hooks.finish(h.w, url, path, err)
	}
}

// finishHeardDownload tells the listeners how a download ended.
func finishHeardDownload(w *Window, url, path string, err error) {
	l, i, d := findDownload(w, url, path)
	if l == nil {
		return // another window's page listens
	}
	if d != nil {
		last := len(l.running) - 1
		l.running[i] = l.running[last]
		l.running[last] = nil
		l.running = l.running[:last]
	} else {
		d = &Download{URL: url, Path: path, w: w}
	}
	d.state.Store(0)
	if hooks := downloadHooks.Load(); hooks.ended != nil {
		err = hooks.ended(d, err)
	}
	d.Err = err
	fire1(&l.done, d)
}

// stopDownloads lets the window's downloads go: it is going away.
func (w *Window) stopDownloads() {
	if hooks := downloadHooks.Load(); hooks != nil && hooks.start != nil {
		hooks.closed(w)
	}
}

// closeHeardDownloads lets the writers of w's scheme downloads go, which
// a paused one holds: w is going away.
func closeHeardDownloads(w *Window) {
	hooks := downloadHooks.Load()
	if l := w.downloadListeners(); l != nil && hooks.stop != nil {
		for _, d := range l.running {
			hooks.stop(d)
		}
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
