//go:build linux && !android && (amd64 || arm64 || loong64) && !mygo_drm

package gbm

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"
	"unsafe"

	"github.com/egoist/mygo/internal/drm"
	"github.com/egoist/mygo/internal/platform"
)

var _ drm.Presenter = (*presenter)(nil)

func TestGBMConfigAndRotationMatrices(t *testing.T) {
	visuals := map[uintptr]uint32{1: 0x34325241 /* AR24 */, 2: 0x30335258 /* XR30 */, 3: formatXRGB8888, 4: formatXRGB8888}
	visual := func(c uintptr) (uint32, bool) { v, ok := visuals[c]; return v, ok }
	for _, c := range []struct {
		configs []uintptr
		config  uintptr
		format  uint32
		ok      bool
	}{
		{[]uintptr{1, 2, 3, 4}, 3, formatXRGB8888, true},
		{[]uintptr{2, 1}, 1, formatARGB8888, true},
		{[]uintptr{2, 9}, 0, 0, false},
	} {
		config, format, ok := pickConfig(c.configs, visual)
		if config != c.config || format != c.format || ok != c.ok {
			t.Errorf("pickConfig(%v) = %d, %#x, %v", c.configs, config, format, ok)
		}
	}
}

func TestDRMModeFBCmd2ABI(t *testing.T) {
	var f fbCmd2
	for _, c := range []struct {
		name      string
		got, want uintptr
	}{
		{"size", unsafe.Sizeof(f), 104},
		{"pixel format", unsafe.Offsetof(f.PixelFormat), 12},
		{"handles", unsafe.Offsetof(f.Handles), 20},
		{"pitches", unsafe.Offsetof(f.Pitches), 36},
		{"offsets", unsafe.Offsetof(f.Offsets), 52},
		{"modifier", unsafe.Offsetof(f.Modifier), 72},
		{"fb_cmd size", unsafe.Sizeof(drm.FBCmd{}), 28},
		// The numbers of drm.h, on every architecture of the build.
		{"ADDFB2", ioctlAddFB2, 0xc06864b8},
		{"ADDFB", drm.IoctlAddFB, 0xc01c64ae},
		{"RMFB", drm.IoctlRmFB, 0xc00464af},
	} {
		if c.got != c.want {
			t.Errorf("%s = %#x, want %#x", c.name, c.got, c.want)
		}
	}
}

func TestRotationQuad(t *testing.T) {
	// Where the content's top left and top right corners show on the panel,
	// whose x goes right and y down, turned clockwise.
	for _, c := range []struct {
		rot               int
		w, h              int
		topLeft, topRight [2]float32
	}{
		{0, 800, 480, [2]float32{0, 0}, [2]float32{1, 0}},
		{90, 480, 800, [2]float32{1, 0}, [2]float32{1, 1}},
		{180, 800, 480, [2]float32{1, 1}, [2]float32{0, 1}},
		{270, 480, 800, [2]float32{0, 1}, [2]float32{0, 0}},
	} {
		if w, h := logicalSize(800, 480, c.rot); w != c.w || h != c.h {
			t.Errorf("%d°: logical size %d×%d", c.rot, w, h)
		}
		q := quad(c.rot)
		corners := map[[2]float32][2]float32{} // content to panel
		var order [][2]float32
		for _, v := range q {
			panel := [2]float32{(v[0] + 1) / 2, (1 - v[1]) / 2}
			// The texture's first row is the content's bottom one.
			corners[[2]float32{v[2], 1 - v[3]}] = panel
			order = append(order, panel)
		}
		if want := [][2]float32{{0, 0}, {0, 1}, {1, 0}, {1, 1}}; !slices.Equal(order, want) {
			t.Errorf("%d°: strip %v", c.rot, order)
		}
		if len(corners) != 4 || corners[[2]float32{0, 0}] != c.topLeft || corners[[2]float32{1, 0}] != c.topRight {
			t.Errorf("%d°: corners %v", c.rot, corners)
		}
	}
}

func TestSoftwareRenderer(t *testing.T) {
	for name, want := range map[string]bool{
		"llvmpipe (LLVM 19.1, 256 bits)": true, "softpipe": true, "SWRast": true, "Software Rasterizer": true,
		"Mali-G52 (Panfrost)": false, "V3D 4.2.14": false, "Mesa Intel(R) UHD Graphics": false,
	} {
		if softwareRenderer(name) != want {
			t.Errorf("softwareRenderer(%q) = %v", name, !want)
		}
	}
}

// fake is the libraries and the card of a presenter without a GPU.
type fake struct {
	log         []string
	renderer    []byte
	formats     []uint32
	front       uintptr // the next front buffer
	fbs         uint32
	noFB2       bool
	swapFail    bool
	makeCurrent int
	invalidated int
}

// library returns functions that do nothing but what the fake watches.
func (f *fake) library() *library {
	l := &library{}
	v := reflect.ValueOf(l).Elem()
	for i := range v.NumField() {
		typ := v.Field(i).Type()
		// The fields are unexported.
		field := reflect.NewAt(typ, unsafe.Pointer(v.Field(i).UnsafeAddr())).Elem()
		field.Set(reflect.MakeFunc(typ, func([]reflect.Value) []reflect.Value {
			out := make([]reflect.Value, typ.NumOut())
			for i := range out {
				out[i] = reflect.Zero(typ.Out(i))
			}
			return out
		}))
	}
	note := func(format string, args ...any) { f.log = append(f.log, fmt.Sprintf(format, args...)) }
	l.createDevice = func(int32) uintptr { return 1 }
	l.destroyDevice = func(uintptr) { note("destroy device") }
	l.createSurface = func(_ uintptr, w, h, format, _ uint32) uintptr {
		note("surface %d×%d", w, h)
		f.formats = append(f.formats, format)
		return 2
	}
	l.destroySurface = func(uintptr) { note("destroy gbm surface") }
	l.lockFront = func(uintptr) uintptr { note("lock %d", f.front); return f.front }
	l.releaseBuffer = func(_, bo uintptr) { note("release %d", bo) }
	l.boHandle = func(bo uintptr) uint64 { return 0xdead_0000_0000 | uint64(bo+100) }
	l.boStride = func(uintptr) uint32 { return 4096 }
	l.getPlatformDisplay = func(uint32, uintptr, *uintptr) uintptr { return 3 }
	l.initialize = func(uintptr, *int32, *int32) uint32 { return 1 }
	l.bindAPI = func(uint32) uint32 { return 1 }
	l.chooseConfig = func(_ uintptr, _ *int32, configs *uintptr, _ int32, n *int32) uint32 {
		*n = 1
		if configs != nil {
			*configs = 4
		}
		return 1
	}
	l.getConfigAttrib = func(_, _ uintptr, _ int32, value *int32) uint32 { *value = formatXRGB8888; return 1 }
	l.createContext = func(_, _, _ uintptr, _ *int32) uintptr { return 5 }
	l.createWindowSurface = func(_, _, _ uintptr, _ *int32) uintptr { return 6 }
	l.makeCurrent = func(_, _, _, ctx uintptr) uint32 {
		if ctx != 0 {
			f.makeCurrent++
		}
		return 1
	}
	l.swapBuffers = func(uintptr, uintptr) uint32 {
		if f.swapFail {
			return 0
		}
		return 1
	}
	l.terminate = func(uintptr) uint32 { note("terminate"); return 1 }
	l.getString = func(uint32) *byte { return &f.renderer[0] }
	l.getShaderiv = func(_, _ uint32, out *int32) { *out = 1 }
	l.getProgramiv = func(_, _ uint32, out *int32) { *out = 1 }
	l.checkFramebufferStatus = func(uint32) uint32 { return glFramebufferComplete }
	l.genTextures = func(_ int32, out *uint32) { *out = 7 }
	l.genFramebuffers = func(_ int32, out *uint32) { *out = 8 }
	l.createProgram = func() uint32 { return 9 }
	l.bindFramebuffer = func(_, fb uint32) { note("framebuffer %d", fb) }
	l.invalidateFramebuffer = func(_ uint32, _ int32, _ *uint32) { f.invalidated++ }
	l.clearColor = func(r, g, b, a float32) { note("clearColor %g,%g,%g,%g", r, g, b, a) }
	l.clear = func(mask uint32) { note("clear %#x", mask) }
	l.drawArrays = func(uint32, int32, int32) { note("blit") }
	return l
}

func (f *fake) ioctl(_ int, request uintptr, arg unsafe.Pointer) error {
	switch request {
	case ioctlAddFB2:
		c := (*fbCmd2)(arg)
		if f.noFB2 {
			return syscall.EINVAL
		}
		f.fbs++
		c.FbID = f.fbs
		f.log = append(f.log, fmt.Sprintf("addfb2 %d×%d %#x handle %d pitch %d", c.Width, c.Height, c.PixelFormat, c.Handles[0], c.Pitches[0]))
	case drm.IoctlAddFB:
		c := (*drm.FBCmd)(arg)
		f.fbs++
		c.FbID = f.fbs
		f.log = append(f.log, fmt.Sprintf("addfb depth %d bpp %d handle %d", c.Depth, c.Bpp, c.Handle))
	case drm.IoctlRmFB:
		f.log = append(f.log, fmt.Sprintf("rmfb %d", *(*uint32)(arg)))
	default:
		return syscall.ENOTTY
	}
	return nil
}

func (f *fake) open(t *testing.T, rot int) *presenter {
	t.Helper()
	p, err := open(f.library(), f.ioctl, 3, 800, 480, rot)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func (f *fake) take() string {
	out := strings.Join(f.log, "; ")
	f.log = nil
	return out
}

// frame draws one frame whose front buffer is bo.
func (f *fake) frame(t *testing.T, p *presenter, bo uintptr) uint32 {
	t.Helper()
	f.front = bo
	if err := p.Begin(); err != nil {
		t.Fatal(err)
	}
	n := p.Native()
	if n.GL == nil {
		t.Error("no GL while drawing")
	}
	n.GL.Drawn()
	fb, dirty, err := p.Finish()
	if err != nil || !dirty {
		t.Fatalf("finish: %d, %v, %v", fb, dirty, err)
	}
	if p.Native() != (platform.SurfaceNative{}) {
		t.Error("GL after the frame")
	}
	return fb
}

func TestPresenterBuffers(t *testing.T) {
	f := &fake{renderer: []byte("Mali\x00"), front: 0}
	p := f.open(t, 0)
	f.take()
	if _, dirty, err := p.Finish(); dirty || err != nil {
		t.Error("a frame without Begin")
	}

	// H1: Begin without Drawn must not swap or flip an undrawn buffer.
	f.front = 99
	if err := p.Begin(); err != nil {
		t.Fatal(err)
	}
	if fb, dirty, err := p.Finish(); fb != 0 || dirty || err != nil {
		t.Fatalf("undrawn frame: fb=%d dirty=%v err=%v", fb, dirty, err)
	}
	if got := f.take(); got != "framebuffer 0" {
		t.Errorf("undrawn frame swapped or locked: %s", got)
	}

	// M2: Blank clears scanout framebuffer 0 to black without losing GPU state.
	f.front = 13
	fb, ok, err := p.Blank()
	if err != nil || !ok || fb == 0 {
		t.Fatalf("Blank: fb=%d ok=%v err=%v", fb, ok, err)
	}
	p.Shown()
	wantBlank := "framebuffer 0; clearColor 0,0,0,1; clear 0x4000; lock 13; addfb2 800×480 0x34325258 handle 113 pitch 4096"
	if got := f.take(); got != wantBlank {
		t.Errorf("Blank:\n got %s\nwant %s", got, wantBlank)
	}
	f.fbs, f.makeCurrent = 0, 0
	p.Close()
	f.take()
	p = f.open(t, 0)
	f.take()

	// A buffer is released once the next one is on screen, and keeps its
	// framebuffer.
	for _, step := range []struct {
		bo    uintptr
		fb    uint32
		shown bool
		log   string
	}{
		{10, 1, true, "framebuffer 0; lock 10; addfb2 800×480 0x34325258 handle 110 pitch 4096"},
		{11, 2, true, "framebuffer 0; lock 11; addfb2 800×480 0x34325258 handle 111 pitch 4096; release 10"},
		{10, 1, false, "framebuffer 0; lock 10"},
		// It was never shown: it goes back before the next is drawn.
		{12, 3, true, "release 10; framebuffer 0; lock 12; addfb2 800×480 0x34325258 handle 112 pitch 4096; release 11"},
	} {
		if fb := f.frame(t, p, step.bo); fb != step.fb {
			t.Errorf("buffer %d: framebuffer %d, want %d", step.bo, fb, step.fb)
		}
		if step.shown {
			p.Shown()
			p.Shown() // the same frame again changes nothing
		}
		if got := f.take(); got != step.log {
			t.Errorf("buffer %d:\n got %s\nwant %s", step.bo, got, step.log)
		}
	}

	f.frame(t, p, 10)
	if f.makeCurrent != 1 {
		t.Errorf("makeCurrent called %d times across frames, want 1 (open only)", f.makeCurrent)
	}
	if f.invalidated != 0 {
		t.Errorf("unrotated frame invalidated offscreen FBO %d times", f.invalidated)
	}
	f.take()
	p.Close()
	p.Close()
	got := f.take()
	for _, want := range []string{"rmfb 1", "rmfb 2", "rmfb 3", "release 10", "release 12", "destroy gbm surface", "destroy device", "terminate"} {
		if strings.Count(got, want) != 1 {
			t.Errorf("close: %q not once in %s", want, got)
		}
	}
}

func TestPresenterRotated(t *testing.T) {
	f := &fake{renderer: []byte("V3D\x00")}
	p := f.open(t, 90)
	// The surface is the panel's size.
	if got := f.take(); !strings.Contains(got, "surface 800×480") {
		t.Errorf("open: %s", got)
	}
	f.frame(t, p, 10)
	want := "framebuffer 8; framebuffer 0; blit; lock 10; addfb2 800×480 0x34325258 handle 110 pitch 4096"
	if got := f.take(); got != want {
		t.Errorf("\n got %s\nwant %s", got, want)
	}
	if f.makeCurrent != 1 {
		t.Errorf("rotated makeCurrent called %d times, want 1", f.makeCurrent)
	}
	if f.invalidated != 1 {
		t.Errorf("rotated frame invalidated offscreen FBO %d times, want 1", f.invalidated)
	}
}

func TestPresenterFailures(t *testing.T) {
	// Without ADDFB2, the older call does.
	f := &fake{renderer: []byte("Mali\x00"), noFB2: true}
	p := f.open(t, 0)
	f.take()
	f.frame(t, p, 10)
	if got := f.take(); !strings.Contains(got, "addfb depth 24 bpp 32 handle 110") {
		t.Errorf("fallback: %s", got)
	}
	f.swapFail = true
	p.Shown()
	if err := p.Begin(); err != nil {
		t.Fatal(err)
	}
	p.Drawn()
	if _, _, err := p.Finish(); err == nil {
		t.Error("a failed swap went unnoticed")
	}
	f.swapFail, f.front = false, 0
	p.Begin()
	p.Drawn()
	if _, _, err := p.Finish(); err == nil {
		t.Error("no front buffer went unnoticed")
	}

	for _, rot := range []int{45, -90} {
		if _, err := open(f.library(), f.ioctl, 3, 800, 480, rot); err == nil {
			t.Errorf("rotation %d", rot)
		}
	}
	software := &fake{renderer: []byte("llvmpipe\x00")}
	t.Setenv("MYGO_GPU_SW", "")
	if _, err := open(software.library(), software.ioctl, 3, 800, 480, 90); !errors.Is(err, errSoftware) {
		t.Errorf("llvmpipe: %v", err)
	} else if got := software.take(); !strings.Contains(got, "destroy device") {
		t.Errorf("not closed: %s", got)
	}
	t.Setenv("MYGO_GPU_SW", "1")
	software.open(t, 0).Close()
}
