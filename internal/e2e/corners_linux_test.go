//go:build linux && !android && (amd64 || arm64)

package e2e

import (
	"fmt"
	"os"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/internal/linux"
	"github.com/egoist/mygo/internal/wait"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func windowCorners(w *mygo.Window) (c linux.Corners) {
	mygo.RunOnMain(func() { c = linux.TestCorners(w.NativeHandle()) })
	return c
}

// composited waits, with MYGO_E2E_COMPOSITED set, for the display to
// composite windows and, on X11, for a window manager, which CI starts
// beside the tests, and returns the window's corners then.
func composited(t *testing.T, w *mygo.Window) linux.Corners {
	t.Helper()
	if os.Getenv("MYGO_E2E_COMPOSITED") != "" {
		eventually(t, "a compositing manager and a window manager", func() bool {
			c := windowCorners(w)
			return c.Shown && (c.Origin == [2]int{} || c.WindowManager != "")
		})
	}
	return windowCorners(w)
}

func windowAlpha(w *mygo.Window, points ...[2]int) (alpha []uint8, ok bool) {
	mygo.RunOnMain(func() { alpha, ok = linux.TestWindowAlpha(w.NativeHandle(), points) })
	return alpha, ok
}

func desktopPixel(x, y int) (rgb [3]uint8, ok bool) {
	mygo.RunOnMain(func() { rgb, ok = linux.TestScreenColor(x, y) })
	return rgb, ok
}

var red = style.RGB(255, 0, 0)

// redView fills the window with red, counting its clicks in n.
func redView(n *atomic.Int32) *ui.Content {
	return ui.View(func() {
		setBackground(red)
		b := ui.Box().Style(fill, style.Background(red))
		if n != nil {
			b.OnClick(func() { n.Add(1) })
		}
	})
}

// TestRoundedCorners rounds the corners of opaque windows that the window
// manager does not decorate, with a hidden title bar or frameless, native
// UI's and a page's, at their CornerRadius: GTK draws nothing outside the
// corners, which show what is beneath where the display composites
// windows, and CornerRadius tells the radius. Without compositing (X11
// without a compositing manager) the window stays square, and says so.
// Maximized and in full screen it is square too.
func TestRoundedCorners(t *testing.T) {
	const width, height, radius = 300, 200, 16
	for _, tc := range []struct {
		name string
		opts mygo.WindowOptions
		page bool
	}{
		{"hidden title bar", mygo.WindowOptions{TitleBarStyle: mygo.TitleBarHidden, HideWindowButtons: true}, false},
		{"hidden inset title bar with buttons", mygo.WindowOptions{TitleBarStyle: mygo.TitleBarHiddenInset}, false},
		{"frameless", mygo.WindowOptions{Frameless: true}, false},
		{"frameless without a shadow", mygo.WindowOptions{Frameless: true, DisableShadow: true}, false},
		{"page", mygo.WindowOptions{Frameless: true}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := tc.opts
			opts.X, opts.Y, opts.Width, opts.Height, opts.UseContentSize = 100, 100, width, height, true
			opts.CornerRadius = radius
			if !tc.page {
				opts.Content = redView(nil)
			}
			w := newWindow(t, opts)
			if tc.page {
				w.Page().LoadHTML(`<body style="margin:0;background:#ff0000"><script>requestAnimationFrame(() => requestAnimationFrame(() => { window.ready = true }))</script></body>`, "")
				waitForPage(t, w.Page(), "window.ready")
			}
			eventually(t, "the window shown", w.IsVisible)
			c := composited(t, w)
			if !c.Rounds {
				t.Fatalf("the backend does not round the corners: %+v", c)
			}
			if c.Shown != c.Composited {
				t.Fatalf("corners shown %v, the display composites %v", c.Shown, c.Composited)
			}
			t.Logf("corners: %+v", c)
			wantRadius := 0.0
			if c.Composited {
				wantRadius = radius
			}
			if r := w.CornerRadius(); r != wantRadius {
				t.Errorf("CornerRadius() = %v, want %v", r, wantRadius)
			}

			corners := [][2]int{{0, 0}, {width - 1, 0}, {width - 1, height - 1}, {0, height - 1}}
			inside := [][2]int{{6, 6}, {width - 7, 6}, {width - 7, height - 7}, {6, height - 7}, {width / 2, height / 2}}
			// drawn waits for GTK to draw the window's corners clear, or
			// opaque, and the inside opaque. GTK's decorations draw their
			// faint shadow (an alpha of 23 at most) under clear corners.
			drawn := func(what string, clear bool) {
				t.Helper()
				var got []uint8
				if !wait.Poll(func() bool {
					a, ok := windowAlpha(w, append(corners, inside...)...)
					if !ok {
						return false
					}
					got = a
					for i, v := range a {
						if want := i < len(corners) && clear; want && v >= 64 || !want && v != 255 {
							return false
						}
					}
					return true
				}) {
					t.Fatalf("%s: alpha at the corners and inside %v (clear corners: %v)", what, got, clear)
				}
			}
			drawn("the window", c.Composited)

			// Where X11's compositing manager composites the screen, the
			// corners show the desktop, and the rest is the window's red.
			// No rectangle of the window's opaque region covers them,
			// which GTK before 4.16 makes of the window's background.
			if c.Composited && c.Origin != [2]int{} {
				var opaque [][4]int
				if !wait.Poll(func() bool {
					opaque = windowCorners(w).Opaque
					for _, r := range opaque {
						for _, p := range corners {
							if p[0] >= r[0] && p[0] < r[0]+r[2] && p[1] >= r[1] && p[1] < r[1]+r[3] {
								return false
							}
						}
					}
					return true
				}) {
					t.Fatalf("the opaque region %v covers a corner", opaque)
				}
				if !wait.Poll(func() bool {
					corner, ok1 := desktopPixel(c.Origin[0], c.Origin[1])
					in, ok2 := desktopPixel(c.Origin[0]+6, c.Origin[1]+6)
					return ok1 && ok2 && corner != [3]uint8{255, 0, 0} && in == [3]uint8{255, 0, 0}
				}) {
					corner, _ := desktopPixel(c.Origin[0], c.Origin[1])
					in, _ := desktopPixel(c.Origin[0]+6, c.Origin[1]+6)
					t.Fatalf("on screen: %v at the corner, %v inside it; want the desktop, then red", corner, in)
				}
			}

			// Maximized and in full screen the window is square: that
			// takes a window manager on X11.
			if !c.Composited || c.Origin != [2]int{} && c.WindowManager == "" {
				return
			}
			for _, state := range []struct {
				name      string
				set, undo func()
				is        func() bool
			}{
				{"maximized", w.Maximize, w.Unmaximize, w.IsMaximized},
				{"full screen", func() { w.SetFullScreen(true) }, func() { w.SetFullScreen(false) }, w.IsFullScreen},
			} {
				state.set()
				eventually(t, fmt.Sprintf("a window %s", state.name), state.is)
				eventually(t, fmt.Sprintf("CornerRadius 0 %s", state.name), func() bool { return w.CornerRadius() == 0 })
				drawn(state.name, false)
				state.undo()
				eventually(t, fmt.Sprintf("a window no longer %s", state.name), func() bool { return !state.is() })
				eventually(t, fmt.Sprintf("CornerRadius %d again", radius), func() bool { return w.CornerRadius() == radius })
				drawn("restored", true)
			}
		})
	}
}

// TestSquareCorners: a window without a CornerRadius, a transparent one,
// whose content rounds its own corners, and one the window manager
// decorates keep the corners the backend leaves alone.
func TestSquareCorners(t *testing.T) {
	for _, tc := range []struct {
		name string
		opts mygo.WindowOptions
	}{
		{"without a radius", mygo.WindowOptions{Frameless: true}},
		{"transparent", mygo.WindowOptions{Frameless: true, Transparent: true, CornerRadius: 16}},
		{"title bar", mygo.WindowOptions{CornerRadius: 16}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := tc.opts
			opts.Width, opts.Height, opts.Content = 200, 150, redView(nil)
			w := newWindow(t, opts)
			eventually(t, "the window shown", w.IsVisible)
			if c := windowCorners(w); c.Rounds || c.Shown {
				t.Errorf("the backend rounds the corners: %+v", c)
			}
			if r := w.CornerRadius(); r != 0 {
				t.Errorf("CornerRadius() = %v, want 0", r)
			}
		})
	}
}

// TestRoundedCornersInput clicks the corner of a rounded window over
// another: the clear pixels outside the corner let the click through to
// the window behind, through the X server's input shape, and the window
// takes those inside. An input region of the app's, and ignoring the
// mouse, take the shape's place while they last.
func TestRoundedCornersInput(t *testing.T) {
	var behind, front atomic.Int32
	back := newWindow(t, mygo.WindowOptions{Title: "Behind", X: 80, Y: 80, Width: 400, Height: 300, Content: ui.View(func() {
		ui.Box().Style(fill, style.Background(style.RGB(240, 240, 240))).OnClick(func() { behind.Add(1) })
	})})
	w := newWindow(t, mygo.WindowOptions{Title: "Rounded", X: 120, Y: 120, Width: 300, Height: 200, UseContentSize: true,
		Frameless: true, DisableResize: true, AlwaysOnTop: true, CornerRadius: 16, Content: redView(&front)})
	eventually(t, "both windows shown", func() bool { return back.IsVisible() && w.IsVisible() })
	c := composited(t, w)
	if !c.Shown || c.Origin == [2]int{} {
		t.Skip("rounded corners and clicks through XTEST need X11 with a compositing manager")
	}
	clicks := func(x, y float64, n *atomic.Int32, want int32, what string) {
		t.Helper()
		if !click(w, x, y) {
			t.Skip("surface click automation unavailable")
		}
		eventually(t, what, func() bool { return n.Load() == want })
	}
	// The pixel (1, 1) is outside a corner of 16, (6, 6) inside it.
	clicks(1, 1, &behind, 1, "the window behind clicked through the corner")
	clicks(6, 6, &front, 1, "the window clicked inside its corner")
	clicks(150, 100, &front, 2, "the window clicked in its middle")
	clicks(298, 198, &behind, 2, "the window behind clicked through the bottom right corner")

	// The app's input region replaces the corners' shape, and they come
	// back once it is gone; as with ignoring the mouse. (GTK picks no
	// widget outside the corners: a region over them takes their clicks
	// for none.)
	w.SetInputRegion([]mygo.Rectangle{{X: 0, Y: 0, Width: 40, Height: 40}})
	clicks(150, 100, &behind, 3, "the window behind clicked outside the input region")
	clicks(6, 6, &front, 3, "the input region clicked")
	w.SetInputRegion(nil)
	clicks(150, 100, &front, 4, "the window clicked in its middle again")
	clicks(1, 1, &behind, 4, "the window behind clicked through the corner again")
	w.SetIgnoreMouseEvents(true)
	clicks(150, 100, &behind, 5, "the window behind clicked through the window")
	w.SetIgnoreMouseEvents(false)
	clicks(1, 1, &behind, 6, "the window behind clicked through the corner once more")
	clicks(150, 100, &front, 5, "the window clicked again")
}
