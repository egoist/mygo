//go:build linux && !android

package drm

import (
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/wait"
)

// fakeSystem is the machine a test backend runs on.
type fakeSystem struct {
	cardPaths    []string
	byPath       map[string]*fakeCard
	openErr      error
	opened       []string
	openCardHook func(path string) (card, error)
	term         *fakeTerminal
	inputs       []*fakeInput
	inputErr     error
	openInputErr error
}

func (s *fakeSystem) cards() ([]string, error) { return s.cardPaths, nil }
func (s *fakeSystem) openCard(path string) (card, error) {
	s.opened = append(s.opened, path)
	if s.openCardHook != nil {
		return s.openCardHook(path)
	}
	if s.openErr != nil {
		return nil, s.openErr
	}
	c, ok := s.byPath[path]
	if !ok {
		return nil, syscall.ENOENT
	}
	return c, nil
}
func (s *fakeSystem) console() (terminal, error) {
	if s.term == nil {
		return nil, nil
	}
	return s.term, nil
}
func (s *fakeSystem) checkInput() error { return s.inputErr }
func (s *fakeSystem) openInput(platform.LinuxDisplay, bool) (InputSource, error) {
	if s.openInputErr != nil {
		return nil, s.openInputErr
	}
	in, err := newFakeInput()
	if err != nil {
		return nil, err
	}
	s.inputs = append(s.inputs, in)
	return in, nil
}
func (s *fakeSystem) getenv(string) string { return "" }

// fakeInput is an input source a test types into.
type fakeInput struct {
	efd         int
	queue       []RawEvent
	closed      bool
	dispatchErr error
}

func newFakeInput() (*fakeInput, error) {
	fd, err := eventfd()
	return &fakeInput{efd: fd}, err
}

func (i *fakeInput) FD() int { return i.efd }
func (i *fakeInput) send(events ...RawEvent) {
	i.queue = append(i.queue, events...)
	signalFD(i.efd)
}
func (i *fakeInput) Dispatch(emit func(RawEvent)) error {
	drainFD(i.efd)
	if i.dispatchErr != nil {
		return i.dispatchErr
	}
	q := i.queue
	i.queue = nil
	for _, e := range q {
		emit(e)
	}
	return nil
}
func (i *fakeInput) GrabKeyboards() {}
func (i *fakeInput) Close()         { i.closed = true; syscall.Close(i.efd) }

type fakeTerminal struct {
	active   bool
	graphics bool
	log      []string
	notify   func(release bool)
}

func (t *fakeTerminal) Number() int           { return 2 }
func (t *fakeTerminal) Active() (bool, error) { return t.active, nil }
func (t *fakeTerminal) Activate(n int) error {
	t.log = append(t.log, fmt.Sprintf("activate %d", n))
	if n == 2 {
		t.active = true
	}
	return nil
}
func (t *fakeTerminal) WaitActive() error { t.log = append(t.log, "wait"); return nil }
func (t *fakeTerminal) Graphics(notify func(bool)) error {
	t.graphics, t.notify = true, notify
	t.log = append(t.log, "graphics")
	return nil
}
func (t *fakeTerminal) RestoreKeyboard() error {
	t.log = append(t.log, "restore kbd")
	return nil
}
func (t *fakeTerminal) Restore() error {
	t.graphics = false
	t.log = append(t.log, "restore")
	return nil
}
func (t *fakeTerminal) AckRelease() error { t.log = append(t.log, "ack release"); return nil }
func (t *fakeTerminal) AckAcquire() error { t.log = append(t.log, "ack acquire"); return nil }

type fakeApp struct {
	platform.AppHandler
	log        *[]string
	dispatch   func()
	ready      func()
	themeCalls int
}

func (a *fakeApp) Ready() {
	if a.ready != nil {
		a.ready()
	}
}
func (a *fakeApp) Dispatch() {
	if a.dispatch != nil {
		a.dispatch()
	}
}
func (a *fakeApp) ThemeChanged() { a.themeCalls++ }

type fakeWindow struct {
	platform.WindowHandler
	name  string
	log   *[]string
	w     platform.Window
	event func(platform.SurfaceEvent)
}

var surfaceKinds = map[platform.SurfaceEventKind]string{
	platform.SurfaceFrame: "frame", platform.SurfaceResize: "resize", platform.SurfaceFocus: "focus",
	platform.SurfaceBlur: "blur", platform.SurfaceShown: "shown",
	platform.SurfaceHidden: "hidden", platform.SurfaceRenew: "renew",
}

func (w *fakeWindow) SurfaceEvent(e platform.SurfaceEvent) bool {
	s := surfaceKinds[e.Kind]
	if s == "" {
		s = describe(e)
	}
	*w.log = append(*w.log, w.name+" "+s)
	if w.event != nil {
		w.event(e)
	}
	return false
}
func (w *fakeWindow) Focused()          {}
func (w *fakeWindow) Blurred()          {}
func (w *fakeWindow) ShouldClose() bool { return true }
func (w *fakeWindow) Closed()           { *w.log = append(*w.log, w.name+" closed") }

type harness struct {
	t    *testing.T
	b    *Backend
	sys  *fakeSystem
	card *fakeCard
	app  *fakeApp
	log  []string
}

func newHarness(t *testing.T, setup func(*fakeSystem)) *harness {
	t.Helper()
	c := newFakeCard(t)
	c.autoFlip = true
	sys := &fakeSystem{cardPaths: []string{"/dev/dri/card0"}, byPath: map[string]*fakeCard{"/dev/dri/card0": c}, term: &fakeTerminal{active: true}}
	if setup != nil {
		setup(sys)
	}
	h := &harness{t: t, sys: sys, card: c}
	h.app = &fakeApp{log: &h.log}
	h.b = newBackend(Drivers{}, sys)
	t.Cleanup(h.b.close)
	return h
}

func (h *harness) init() {
	h.t.Helper()
	if err := h.b.Init(h.app, platform.AppOptions{}); err != nil {
		h.t.Fatal(err)
	}
}

// until steps the loop until cond holds, bounded by wait.Guard.
func (h *harness) until(what string, cond func() bool) {
	h.t.Helper()
	timer := time.AfterFunc(wait.Guard, h.b.Wake)
	defer timer.Stop()
	deadline := time.Now().Add(wait.Guard)
	for !cond() {
		if time.Now().After(deadline) {
			h.t.Fatalf("waiting for %s: %q %v", what, h.log, h.card.log)
		}
		h.b.Step()
	}
}

// settle steps until the loop has nothing to do for a while.
func (h *harness) settle() {
	for range 100 {
		timer := time.AfterFunc(40*time.Millisecond, h.b.Wake)
		start := time.Now()
		h.b.Step()
		idle := time.Since(start) >= 35*time.Millisecond
		timer.Stop()
		if idle {
			return
		}
	}
}

func (h *harness) window(name string) *fakeWindow {
	h.t.Helper()
	w := &fakeWindow{name: name, log: &h.log}
	n, err := h.b.NewWindow(&platform.WindowOptions{Surface: true, Title: name}, w)
	if err != nil {
		h.t.Fatal(err)
	}
	w.w = n
	n.Show()
	return w
}

// present draws a frame of one color whenever w is asked for one.
func present(w *fakeWindow) {
	w.event = func(e platform.SurfaceEvent) {
		if e.Kind != platform.SurfaceFrame {
			return
		}
		s := w.w.Surface().(platform.DamageSurface)
		s.PresentDamage(testFrame(64, 48, 0), 256, 64, 48, []image.Rectangle{image.Rect(0, 0, 64, 48)})
	}
}

func (h *harness) take() []string {
	out := h.log
	h.log = nil
	return out
}

func TestBackendLoopAndWindowStack(t *testing.T) {
	h := newHarness(t, nil)
	h.init()

	if _, err := h.b.NewWindow(&platform.WindowOptions{}, &fakeWindow{log: &h.log}); err == nil || !strings.Contains(err.Error(), "Content") {
		t.Fatalf("a web page window: %v", err)
	}
	if h.sys.term.graphics {
		t.Fatal("the console is taken before a window")
	}

	a := h.window("a")
	present(a)
	s := a.w.Surface()
	for _, ok := range []bool{
		s.(platform.NoNativeMenusSurface).NoNativeMenus(), s.(platform.PureTextSurface).PureText(),
		!s.(platform.OccludableSurface).Occluded(), a.w.IsVisible(), a.w.IsFocused(),
	} {
		if !ok {
			t.Error("a top window's surface is wrong")
		}
	}
	if w, ht, scale := s.Size(); w != 64 || ht != 48 || scale != 1 {
		t.Errorf("size %v %v %v", w, ht, scale)
	}
	if s.RefreshRate() != 60 || s.Native() != (platform.SurfaceNative{}) {
		t.Error("refresh rate or native")
	}
	if _, ok := s.(platform.IdleSurface); ok {
		t.Error("the surface is an IdleSurface")
	}
	if !h.sys.term.graphics {
		t.Fatal("the console is not in graphics mode")
	}

	s.RequestFrame()
	s.RequestFrame()
	h.until("a frame", func() bool { return h.card.count("SetCRTC") == 1 })
	h.settle()
	if got := h.take(); !slices.Equal(got, []string{"a resize", "a focus", "a frame"}) {
		t.Errorf("events = %q", got)
	}

	// A frame flips, and the next one waits for the flip.
	h.card.autoFlip = false
	s.RequestFrame()
	h.until("a flip", func() bool { return h.card.count("PageFlip") == 1 })
	s.RequestFrame()
	h.settle()
	if h.card.count("PageFlip") != 1 {
		t.Fatal("a frame did not wait for the flip")
	}
	h.card.complete()
	h.until("the next flip", func() bool { return h.card.count("PageFlip") == 2 })
	h.card.autoFlip = true
	h.card.complete()
	h.settle()
	h.take()

	// Input goes to the window on top, in order, also when its handler
	// waits in a loop of its own, which draws no frame inside a frame.
	in := h.sys.inputs[0]
	depth, frames := 0, 0
	a.event = func(e platform.SurfaceEvent) {
		if e.Kind != platform.SurfaceFrame {
			return
		}
		depth++
		defer func() { depth-- }()
		if depth > 1 {
			t.Error("a frame inside a frame")
		}
		frames++
		if frames > 1 {
			return
		}
		in.send(RawEvent{Kind: RawPointerScroll, Y: 1}, RawEvent{Kind: RawPointerScroll, Y: 2}, RawEvent{Kind: RawPointerScroll, Y: 3})
		s.RequestFrame()
		h.until("events in a nested loop", func() bool { return len(h.log) >= 4 })
	}
	s.RequestFrame()
	h.until("both frames", func() bool { return frames == 2 })
	if got := h.take(); !slices.Equal(got, []string{"a frame", "a scroll 0,1", "a scroll 0,2", "a scroll 0,3", "a frame"}) {
		t.Errorf("events = %q", got)
	}
	present(a)

	// A second window covers the first.
	in.send(RawEvent{Kind: RawKey, Code: 30, Pressed: true})
	h.until("the key", func() bool { return len(h.log) >= 2 })
	h.take()
	b := h.window("b")
	present(b)
	b.w.Surface().RequestFrame()
	s.RequestFrame()
	h.settle()
	got := h.take()
	want := []string{fmt.Sprintf("a release %d 0", platform.KeyA), "a blur", "b resize", "b focus", "b frame"}
	if !slices.Equal(got, want) {
		t.Errorf("events = %q, want %q", got, want)
	}
	if !s.(platform.OccludableSurface).Occluded() || a.w.IsFocused() || !b.w.IsFocused() || !a.w.IsVisible() {
		t.Error("the covered window is not occluded")
	}

	// Closing it shows the first again.
	b.w.Close()
	h.settle()
	got = h.take()
	want = []string{"b closed", "a renew", "a shown", "a focus", "a frame"}
	if !slices.Equal(got, want) {
		t.Errorf("events = %q, want %q", got, want)
	}

	// Signal dispatches on the loop; Wake ends a Step.
	dispatched := false
	h.app.dispatch = func() { dispatched = true }
	go h.b.Signal()
	h.until("the dispatch", func() bool { return dispatched })
	done := make(chan struct{})
	go func() { h.b.Wake(); close(done) }()
	<-done
	h.b.Step()

	// Closing the last window puts the display back as it was.
	a.w.Close()
	if h.card.front != 7 || h.card.master || h.sys.term.graphics || !in.closed {
		t.Errorf("release: front %d, master %v, graphics %v, input closed %v", h.card.front, h.card.master, h.sys.term.graphics, in.closed)
	}
	// And a later window takes it again.
	c := h.window("c")
	present(c)
	c.w.Surface().RequestFrame()
	h.until("a frame again", func() bool { return h.card.front != 7 })
	if !h.card.master || !h.sys.term.graphics || len(h.sys.inputs) != 2 {
		t.Error("the display is not taken again")
	}
}

func TestBackendVTSwitch(t *testing.T) {
	h := newHarness(t, func(s *fakeSystem) { s.term.active = false })
	h.init()
	a := h.window("a")
	present(a)
	s := a.w.Surface()
	s.RequestFrame()
	h.until("a frame", func() bool { return h.card.count("SetCRTC") == 1 })
	if log := h.sys.term.log; !slices.Equal(log, []string{"activate 2", "wait", "graphics"}) {
		t.Errorf("an inactive terminal is switched to first: %q", log)
	}
	h.settle()
	h.sys.term.log, h.log = nil, nil
	in := h.sys.inputs[0]
	in.send(RawEvent{Kind: RawTouchDown, TouchID: 1, X: 0.5, Y: 0.5})
	h.until("the touch", func() bool { return len(h.log) >= 3 })

	occludedOnBlur := false
	origEvent := a.event
	a.event = func(e platform.SurfaceEvent) {
		if e.Kind == platform.SurfaceBlur {
			occludedOnBlur = s.(platform.OccludableSurface).Occluded()
		}
		origEvent(e)
	}

	go h.sys.term.notify(true)
	h.until("the release", func() bool { return slices.Contains(h.sys.term.log, "ack release") })
	if !occludedOnBlur {
		t.Error("Occluded() was false during SurfaceBlur on VT release (L1)")
	}
	if h.card.master || !in.closed || !s.(platform.OccludableSurface).Occluded() {
		t.Errorf("master %v, input closed %v", h.card.master, in.closed)
	}
	calls := len(h.card.log)
	s.RequestFrame()
	h.settle()
	if len(h.card.log) != calls {
		t.Errorf("drawing on another terminal: %v", h.card.log[calls:])
	}

	go h.sys.term.notify(false)
	h.until("a frame after the switch", func() bool { return h.card.count("SetCRTC") == 2 })
	if got := h.take(); !slices.Equal(got, []string{
		"a tdown 1 32,24", "a pmove 32,24", "a pdown 0 x1 32,24",
		"a tcancel 1", "a pcancel", "a pleave", "a blur", "a hidden",
		"a renew", "a focus", "a shown", "a frame",
	}) {
		t.Errorf("events = %q", got)
	}
	if !h.card.master || len(h.sys.inputs) != 2 || !slices.Contains(h.sys.term.log, "ack acquire") {
		t.Errorf("master %v, %d inputs, %v", h.card.master, len(h.sys.inputs), h.sys.term.log)
	}

	// Ctrl+Alt+F3 asks for that terminal.
	h.sys.inputs[1].send(RawEvent{Kind: RawKey, Code: keyLeftCtrl, Pressed: true}, RawEvent{Kind: RawKey, Code: keyLeftAlt, Pressed: true}, RawEvent{Kind: RawKey, Code: 61, Pressed: true})
	h.until("the switch", func() bool { return slices.Contains(h.sys.term.log, "activate 3") })
}

func TestBackendRunRestoresOnPanic(t *testing.T) {
	h := newHarness(t, nil)
	h.init()
	h.app.ready = func() {
		a := h.window("a")
		present(a)
		a.w.Surface().RequestFrame()
		a.event = func(e platform.SurfaceEvent) {
			if e.Kind == platform.SurfaceFrame {
				panic("boom")
			}
		}
	}
	func() {
		defer func() {
			if recover() != "boom" {
				t.Error("the panic is swallowed")
			}
		}()
		_ = h.b.Run()
	}()
	if h.card.master || h.sys.term.graphics {
		t.Error("a panic leaves the display taken")
	}
}

func TestBackendRunAndQuit(t *testing.T) {
	h := newHarness(t, nil)
	h.init()
	var order []string
	h.app.ready = func() { order = append(order, "ready") }
	h.app.dispatch = func() { order = append(order, "dispatch"); h.b.Quit() }
	h.b.Signal()
	if err := h.b.Run(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(order, []string{"ready", "dispatch"}) {
		t.Errorf("order = %q", order)
	}
}

func TestBackendInitErrors(t *testing.T) {
	for _, c := range []struct {
		name  string
		setup func(*fakeSystem)
		opts  platform.LinuxDisplay
		want  string
	}{
		{"no permission", func(s *fakeSystem) { s.openErr = syscall.EACCES }, platform.LinuxDisplay{}, "video"},
		{"compositor", func(s *fakeSystem) { s.byPath["/dev/dri/card0"].errs["SetMaster"] = syscall.EBUSY }, platform.LinuxDisplay{}, "compositor"},
		{"input", func(s *fakeSystem) { s.inputErr = errors.New("mygo: add the user to the input group") }, platform.LinuxDisplay{}, "input"},
		{"libinput", nil, platform.LinuxDisplay{Input: platform.LinuxInputLibinput}, "libinput"},
		{"gtk", nil, platform.LinuxDisplay{Backend: platform.LinuxGTK}, "GTK"},
		{"rotation", nil, platform.LinuxDisplay{Rotation: 45}, "rotation"},
	} {
		h := newHarness(t, c.setup)
		err := h.b.Init(h.app, platform.AppOptions{LinuxDisplay: c.opts})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v", c.name, err)
		}
	}
}

func TestBackendRotationAndScale(t *testing.T) {
	h := newHarness(t, nil)
	if err := h.b.Init(h.app, platform.AppOptions{LinuxDisplay: platform.LinuxDisplay{Rotation: 90, ScaleFactor: 1.5}}); err != nil {
		t.Fatal(err)
	}
	a := h.window("a")
	w, ht, s := a.w.Surface().Size()
	if s != 1.5 || w != exactDIPs(48, 1.5) || ht != exactDIPs(64, 1.5) {
		t.Errorf("size %v %v %v", w, ht, s)
	}
	d := h.b.Screen().Displays()
	if len(d) != 1 || d[0].Bounds != (platform.Rect{Width: 32, Height: 43}) || d[0].Rotation != 90 || !d[0].Primary || d[0].ScaleFactor != 1.5 {
		t.Errorf("displays = %+v", d)
	}
	if a.w.Bounds() != d[0].Bounds || a.w.ContentBounds() != d[0].Bounds {
		t.Errorf("bounds = %v", a.w.Bounds())
	}
}

func TestBackendServices(t *testing.T) {
	h := newHarness(t, nil)
	h.init()
	th := h.b.Theme()
	if th.IsDark() {
		t.Error("dark by default")
	}
	th.SetSource("dark")
	th.SetSource("dark")
	if !th.IsDark() || h.app.themeCalls != 1 {
		t.Errorf("dark %v, %d changes", th.IsDark(), h.app.themeCalls)
	}
	th.SetSource("system")
	if th.IsDark() {
		t.Error("system is light")
	}
	c := h.b.Clipboard()
	c.WriteText("hi")
	if c.ReadText() != "hi" || len(c.AvailableFormats()) != 1 {
		t.Error("clipboard")
	}
	c.Clear()
	if c.ReadText() != "" {
		t.Error("clear")
	}
	if _, err := h.b.NewTray("", nil); !errors.Is(err, platform.ErrUnsupported) {
		t.Error("tray", err)
	}
	var got error
	h.b.Dialogs().ShowMessageBox(nil, &platform.MessageBoxOptions{}, func(_ platform.MessageBoxResult, err error) { got = err })
	if !errors.Is(got, platform.ErrUnsupported) || !errors.Is(h.b.Shell().OpenPath("x"), platform.ErrUnsupported) {
		t.Error("services")
	}
}

type noopWindowHandler struct{ platform.WindowHandler }

func (noopWindowHandler) SurfaceEvent(platform.SurfaceEvent) bool { return true }
func (noopWindowHandler) Focused()                                {}
func (noopWindowHandler) Blurred()                                {}
func (noopWindowHandler) ShouldClose() bool                       { return true }
func (noopWindowHandler) Closed()                                 {}

func TestEventLoopQueueZeroAlloc(t *testing.T) {
	h := newHarness(t, nil)
	h.init()
	w, err := h.b.NewWindow(&platform.WindowOptions{Surface: true}, noopWindowHandler{})
	if err != nil {
		t.Fatal(err)
	}
	w.Show()
	// Put one touch contact down, then verify steady-state touch moves + flips
	// allocate nothing in the queue or seat.
	h.b.dispatchSrc = h.b.input
	h.b.dispatchEmit(RawEvent{Kind: RawTouchDown, TouchID: 1, X: 0.5, Y: 0.5})
	h.b.runNext()
	move := RawEvent{Kind: RawTouchMove, TouchID: 1, X: 0.6, Y: 0.4}
	h.b.dispatchEmit(move)
	h.b.postItem(queueItem{kind: itemFlip, flip: 1})
	for h.b.runNext() {
	}
	allocs := testing.AllocsPerRun(200, func() {
		h.b.dispatchEmit(move)
		h.b.postItem(queueItem{kind: itemFlip, flip: 1})
		for h.b.runNext() {
		}
	})
	h.b.dispatchSrc = nil
	if allocs != 0 {
		t.Fatalf("event loop queue allocated %.1f times per run, want 0", allocs)
	}
	if cap(h.b.queue) == 0 || h.b.queueHead != 0 || len(h.b.queue) != 0 {
		t.Fatalf("queue not cleanly reset: len=%d cap=%d head=%d", len(h.b.queue), cap(h.b.queue), h.b.queueHead)
	}
}

// TestBackendStaticWindowRecovery verifies H2: a static native UI window that
// only presents when dirty (SurfaceResize/SurfaceRenew) redraws after VT
// switch, flip watchdog expiry, and failed SetCRTC retries.
func TestBackendStaticWindowRecovery(t *testing.T) {
	h := newHarness(t, nil)
	clock := &testClock{t: time.Unix(2000, 0)}
	h.b.now = clock.now
	h.init()

	dirty := false
	w := h.window("static")
	w.event = func(e platform.SurfaceEvent) {
		switch e.Kind {
		case platform.SurfaceResize, platform.SurfaceRenew:
			dirty = true
		case platform.SurfaceFrame:
			if !dirty {
				return
			}
			dirty = false
			s := w.w.Surface().(platform.DamageSurface)
			s.PresentDamage(testFrame(64, 48, 0), 256, 64, 48, []image.Rectangle{image.Rect(0, 0, 64, 48)})
		}
	}
	h.until("initial modeset", func() bool { return h.card.count("SetCRTC") == 1 })

	// VT release + acquire must trigger SurfaceRenew so the static window repaints.
	go h.sys.term.notify(true)
	h.until("vt release", func() bool { return slices.Contains(h.sys.term.log, "ack release") })
	go h.sys.term.notify(false)
	h.until("modeset after VT return", func() bool { return h.card.count("SetCRTC") == 2 })

	// Flip watchdog expiry must trigger SurfaceRenew so the static window repaints.
	h.card.autoFlip = false
	clock.advance(time.Second)
	dirty = true
	w.w.Surface().RequestFrame()
	h.until("flip pending", func() bool { return h.b.out.flipPending })
	clock.advance(flipTimeout)
	h.card.pending = nil
	h.b.Wake()
	h.until("modeset after watchdog", func() bool { return h.card.count("SetCRTC") == 3 })

	// Failed SetCRTC must trigger SurfaceRenew so the static window retries.
	h.card.errs["SetCRTC"] = syscall.EAGAIN
	h.b.out.modeSet = false
	clock.advance(time.Second)
	dirty = true
	w.w.Surface().RequestFrame()
	h.until("SetCRTC failure", func() bool { return h.card.count("SetCRTC") == 4 })
	delete(h.card.errs, "SetCRTC")
	clock.advance(time.Second)
	h.b.Wake()
	h.until("SetCRTC recovery", func() bool { return h.card.count("SetCRTC") == 5 })
}

// TestBackendTakeMasterReopensCard verifies M4: when SetMaster fails on an
// inactive VT, takeMaster switches VT and reopens the DRM card so the kernel
// grants master on the fresh fd.
func TestBackendTakeMasterReopensCard(t *testing.T) {
	first := newFakeCard(t)
	first.errs["SetMaster"] = syscall.EACCES
	second := newFakeCard(t)
	opens := 0
	h := newHarness(t, func(s *fakeSystem) {
		s.term.active = false
		s.openCardHook = func(path string) (card, error) {
			opens++
			if opens == 1 {
				return first, nil
			}
			return second, nil
		}
	})
	h.init()
	if opens != 2 || !first.closed || !second.master || h.b.card != card(second) {
		t.Fatalf("opens=%d first.closed=%v second.master=%v", opens, first.closed, second.master)
	}
}

// TestBackendInputFailureAndRestoreKeyboard verifies M5.
func TestBackendInputFailureAndRestoreKeyboard(t *testing.T) {
	// Explicit input driver failure fails acquireDisplay and restores VT.
	h := newHarness(t, func(s *fakeSystem) { s.openInputErr = errors.New("no evdev") })
	if err := h.b.Init(h.app, platform.AppOptions{LinuxDisplay: platform.LinuxDisplay{Input: platform.LinuxInputEvdev}}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.b.NewWindow(&platform.WindowOptions{Surface: true}, &fakeWindow{log: &h.log}); err == nil {
		t.Fatal("NewWindow succeeded despite explicit input driver failure")
	}
	if h.sys.term.graphics || h.card.master {
		t.Errorf("display not released on explicit input failure: graphics=%v master=%v", h.sys.term.graphics, h.card.master)
	}

	// Auto input failure keeps display but restores console keyboard mode.
	h2 := newHarness(t, func(s *fakeSystem) { s.openInputErr = errors.New("no input") })
	h2.init()
	_ = h2.window("a")
	if !slices.Contains(h2.sys.term.log, "restore kbd") {
		t.Errorf("auto input failure did not restore keyboard: %v", h2.sys.term.log)
	}

	// Runtime input dispatch failure also restores console keyboard mode.
	h3 := newHarness(t, nil)
	h3.init()
	_ = h3.window("a")
	in := h3.sys.inputs[0]
	in.dispatchErr = syscall.EIO
	signalFD(in.efd)
	h3.until("runtime input failure", func() bool { return h3.b.input == nil })
	if !slices.Contains(h3.sys.term.log, "restore kbd") {
		t.Errorf("runtime input failure did not restore keyboard: %v", h3.sys.term.log)
	}
}

// TestBackendRestoreForExitAndFileServices verifies M6 and M8.
func TestBackendRestoreForExitAndFileServices(t *testing.T) {
	h := newHarness(t, nil)
	h.init()
	_ = h.window("a")
	if !h.sys.term.graphics || !h.card.master {
		t.Fatal("display not acquired")
	}
	h.b.RestoreForExit()
	if h.sys.term.graphics || h.card.master {
		t.Errorf("RestoreForExit left graphics=%v master=%v", h.sys.term.graphics, h.card.master)
	}

	// M8: ReplaceFile preserves permissions and replaces target.
	dir := t.TempDir()
	target := filepath.Join(dir, "doc.txt")
	repl := filepath.Join(dir, "doc.tmp")
	if err := os.WriteFile(target, []byte("old"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(repl, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.b.ReplaceFile(target, repl); err != nil {
		t.Fatalf("ReplaceFile: %v", err)
	}
	data, err := os.ReadFile(target)
	if err != nil || string(data) != "new" {
		t.Fatalf("target = %q, %v", data, err)
	}
	info, err := os.Stat(target)
	if err != nil || info.Mode().Perm() != 0o640 {
		t.Fatalf("mode = %o, %v; want 0640", info.Mode().Perm(), err)
	}

	// M8: NewFileWatch opens an inotify watcher.
	fw, err := h.b.NewFileWatch(func(platform.FileWatchNotice) {})
	if err != nil {
		t.Fatalf("NewFileWatch: %v", err)
	}
	fw.Close()
}
