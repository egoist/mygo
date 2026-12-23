//go:build linux && !android

package drm

import (
	"image"
	"math"
	"slices"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/transfer"
)

// window is a window of the stack. It always fills the display, so most of
// what moves and sizes windows does nothing.
type window struct {
	b *Backend
	h platform.WindowHandler

	title                      string
	visible, minimized, closed bool
	closable, alwaysOnTop      bool
	// requested tells that the content asked for a frame, wasShown that it
	// was on top before.
	requested, wasShown bool
	cursor              platform.Cursor
}

// NewWindow makes a window of native UI, the only kind there is.
func (b *Backend) NewWindow(opts *platform.WindowOptions, h platform.WindowHandler) (platform.Window, error) {
	switch {
	case b.card == nil:
		return nil, errNotInitialized
	case !opts.Surface:
		return nil, errNoPages
	}
	if err := b.acquireDisplay(); err != nil {
		return nil, err
	}
	w := &window{b: b, h: h, title: opts.Title, closable: opts.Closable, alwaysOnTop: opts.AlwaysOnTop}
	// Hidden until shown, at the bottom of the stack.
	b.windows = slices.Insert(b.windows, 0, w)
	return w, nil
}

// send delivers an event to the content, unless the window is closed.
func (w *window) send(e platform.SurfaceEvent) bool { return !w.closed && w.h.SurfaceEvent(e) }

func (w *window) raise() {
	if i := slices.Index(w.b.windows, w); i >= 0 {
		w.b.windows = append(slices.Delete(w.b.windows, i, i+1), w)
	}
}

func (w *window) Show() {
	if w.closed {
		return
	}
	w.visible, w.minimized = true, false
	w.raise()
	w.b.restack()
}

// ShowInactive shows the window under the one that has the input.
func (w *window) ShowInactive() {
	if w.closed || w.visible {
		return
	}
	w.visible = true
	if top := w.b.top; top != nil {
		if i := slices.Index(w.b.windows, w); i >= 0 {
			w.b.windows = slices.Delete(w.b.windows, i, i+1)
			w.b.windows = slices.Insert(w.b.windows, slices.Index(w.b.windows, top), w)
		}
	}
	w.b.restack()
}

func (w *window) Hide() {
	w.visible = false
	w.b.restack()
}

func (w *window) Focus() {
	if w.visible {
		w.Show()
	}
}

func (w *window) Minimize() {
	if w.closed || w.minimized {
		return
	}
	w.minimized = true
	w.h.Minimized()
	w.b.restack()
}

func (w *window) Restore() {
	if w.closed || !w.minimized {
		return
	}
	w.minimized = false
	w.h.Restored()
	w.raise()
	w.b.restack()
}

func (w *window) Close() {
	if w.closed {
		return
	}
	w.closed = true
	b := w.b
	if i := slices.Index(b.windows, w); i >= 0 {
		b.windows = slices.Delete(b.windows, i, i+1)
	}
	b.restack()
	w.h.Closed()
	// The handler may have opened another. A frame being drawn finishes
	// first.
	if len(b.windows) == 0 && !b.inFrame {
		b.releaseDisplay()
	}
}

func (w *window) Surface() platform.Surface { return surface{w} }

// bounds is the display's area in DIPs.
func (b *Backend) bounds() platform.Rect {
	cw, ch := b.geom.content()
	return platform.Rect{Width: int(math.Round(float64(cw) / b.scale)), Height: int(math.Round(float64(ch) / b.scale))}
}

func (w *window) Handle() uintptr                { return 0 }
func (w *window) WebViewHandle() uintptr         { return 0 }
func (w *window) SetTitle(title string)          { w.title = title }
func (w *window) Title() string                  { return w.title }
func (w *window) SetRepresentedFile(string)      {}
func (w *window) SetDocumentEdited(bool)         {}
func (w *window) SetBounds(platform.Rect)        {}
func (w *window) Bounds() platform.Rect          { return w.b.bounds() }
func (w *window) SetContentBounds(platform.Rect) {}
func (w *window) ContentBounds() platform.Rect   { return w.b.bounds() }
func (w *window) SetMinimumSize(platform.Size)   {}
func (w *window) SetMaximumSize(platform.Size)   {}
func (w *window) SetResizable(bool)              {}
func (w *window) IsResizable() bool              { return false }
func (w *window) SetMovable(bool)                {}
func (w *window) IsMovable() bool                { return false }
func (w *window) SetMinimizable(bool)            {}
func (w *window) IsMinimizable() bool            { return true }
func (w *window) SetMaximizable(bool)            {}
func (w *window) IsMaximizable() bool            { return false }
func (w *window) SetClosable(v bool)             { w.closable = v }
func (w *window) IsClosable() bool               { return w.closable }
func (w *window) SetAlwaysOnTop(v bool) {
	if w.alwaysOnTop == v {
		return
	}
	w.alwaysOnTop = v
	w.b.restack()
}
func (w *window) IsAlwaysOnTop() bool                        { return w.alwaysOnTop }
func (w *window) IsVisible() bool                            { return w.visible }
func (w *window) Blur()                                      {}
func (w *window) IsFocused() bool                            { return w.b.top == w }
func (w *window) CornerRadius() float64                      { return 0 }
func (w *window) IsMinimized() bool                          { return w.minimized }
func (w *window) Maximize()                                  {}
func (w *window) Unmaximize()                                {}
func (w *window) IsMaximized() bool                          { return true }
func (w *window) SetFullScreen(bool)                         {}
func (w *window) IsFullScreen() bool                         { return true }
func (w *window) Center()                                    {}
func (w *window) SetBackgroundColor(platform.Color)          {}
func (w *window) SetOpacity(float64)                         {}
func (w *window) Opacity() float64                           { return 1 }
func (w *window) SetHasShadow(bool)                          {}
func (w *window) HasShadow() bool                            { return false }
func (w *window) SetIgnoreMouseEvents(bool)                  {}
func (w *window) IgnoresMouseEvents() bool                   { return false }
func (w *window) SetContentProtection(bool)                  {}
func (w *window) SetVibrancy(string)                         {}
func (w *window) SetVibrancyTint(*platform.Color)            {}
func (w *window) SetActiveAppearance(bool)                   {}
func (w *window) SetWindowButtonsTheme(string)               {}
func (w *window) SetProgressBar(string, float64)             {}
func (w *window) FlashFrame(bool)                            {}
func (w *window) SetAspectRatio(float64)                     {}
func (w *window) SetSkipTaskbar(bool)                        {}
func (w *window) SetVisibleOnAllWorkspaces(bool)             {}
func (w *window) SetIcon([]byte) error                       { return nil }
func (w *window) SetMenu(*platform.Menu)                     {}
func (w *window) SetAutoHideMenu(bool)                       {}
func (w *window) TitleBar() platform.TitleBar                { return platform.TitleBar{} }
func (w *window) StartDrag()                                 {}
func (w *window) TitleBarDoubleClicked()                     {}
func (w *window) PlaceFlyout(platform.Flyout, platform.Size) {}

// The window shows no web page.
func (w *window) LoadURL(string)                       {}
func (w *window) LoadHTML(string, string)              {}
func (w *window) LoadFile(string, string)              {}
func (w *window) Reload(bool)                          {}
func (w *window) StopLoading()                         {}
func (w *window) GoBack()                              {}
func (w *window) GoForward()                           {}
func (w *window) CanGoBack() bool                      { return false }
func (w *window) CanGoForward() bool                   { return false }
func (w *window) URL() string                          { return "" }
func (w *window) IsLoading() bool                      { return false }
func (w *window) Eval(string)                          {}
func (w *window) SetUserScripts([]platform.UserScript) {}
func (w *window) SetContentRules([]any)                {}
func (w *window) SetZoom(float64)                      {}
func (w *window) Zoom() float64                        { return 1 }
func (w *window) SetUserAgent(string)                  {}
func (w *window) UserAgent() string                    { return "" }
func (w *window) ProcessID() int                       { return 0 }
func (w *window) GPUProcessID() int                    { return 0 }
func (w *window) IsAudible() bool                      { return false }
func (w *window) SetAudioMuted(bool)                   {}
func (w *window) IsAudioMuted() bool                   { return false }
func (w *window) CaptureState(platform.CaptureKind) platform.CaptureState {
	return platform.CaptureNone
}
func (w *window) SetCaptureState(platform.CaptureKind, platform.CaptureState) {}
func (w *window) TogglePictureInPicture()                                     {}
func (w *window) PictureInPictureActive(cb func(bool))                        { cb(false) }
func (w *window) SetMemoryTarget(platform.MemoryTarget)                       {}
func (w *window) Suspend(cb func(error))                                      { cb(platform.ErrUnsupported) }
func (w *window) Resume()                                                     {}
func (w *window) IsSuspended() bool                                           { return false }
func (w *window) SessionState() []byte                                        { return nil }
func (w *window) RestoreSessionState([]byte) bool                             { return false }
func (w *window) OpenDevTools()                                               {}
func (w *window) CloseDevTools()                                              {}
func (w *window) IsDevToolsOpened() bool                                      { return false }
func (w *window) DroppedFiles() []string                                      { return nil }
func (w *window) Print()                                                      {}

func (w *window) CallAsyncFunction(_ string, cb func(string, error)) {
	cb("", platform.ErrUnsupported)
}
func (w *window) CapturePage(cb func([]byte, error)) { cb(nil, platform.ErrUnsupported) }
func (w *window) PrintToPDF(_ platform.PDFOptions, cb func([]byte, error)) {
	cb(nil, platform.ErrUnsupported)
}

// surface is the drawing area of a window: the whole display.
type surface struct{ w *window }

func (s surface) Native() platform.SurfaceNative {
	if o := s.w.b.out; o != nil && o.p != nil && s.w.b.inFrame {
		return o.p.Native()
	}
	return platform.SurfaceNative{}
}

func (s surface) Size() (float64, float64, float64) {
	b := s.w.b
	cw, ch := b.geom.content()
	return exactDIPs(cw, b.scale), exactDIPs(ch, b.scale), b.scale
}

func (s surface) RequestFrame()                    { s.w.requested = true }
func (s surface) RefreshRate() float64             { return refreshRate(s.w.b.sel.mode) }
func (s surface) NoNativeMenus() bool              { return true }
func (s surface) PureText() bool                   { return true }
func (s surface) Occluded() bool                   { return s.w.b.top != s.w || s.w.b.suspended }
func (s surface) CancelDataDrag()                  {}
func (s surface) SetDropFormats([]transfer.Format) {}

func (s surface) PresentPixels(pix []byte, stride, width, height int) {
	s.PresentDamage(pix, stride, width, height, []image.Rectangle{image.Rect(0, 0, width, height)})
}

func (s surface) PresentDamage(pix []byte, stride, width, height int, damage []image.Rectangle) {
	if b := s.w.b; b.out != nil && b.top == s.w && !s.w.closed {
		b.out.damage(pix, stride, width, height, damage)
	}
}

func (s surface) SetCursor(c platform.Cursor) {
	s.w.cursor = c
	if b := s.w.b; b.top == s.w && b.seat != nil {
		b.pointer(b.seat.x, b.seat.y, b.pointerVisible)
	}
}

// There is no input method or assistive technology to tell.
func (s surface) SetTextInput(platform.TextInputState)     {}
func (s surface) UpdateAccessibility(*platform.AccessTree) {}

// StartDataDrag cancels at once: there is no other app to drag to.
func (s surface) StartDataDrag(r platform.DragRequest) {
	if r.Done != nil {
		s.w.b.post(func() { r.Done(transfer.Result{Canceled: true}) })
	}
}

func (s surface) NewWebView(*platform.WindowOptions, platform.WindowHandler) (platform.WebView, error) {
	return nil, errNoPages
}

func (s surface) PlaceWebViews([]platform.WebViewPlacement) {}
