//go:build linux && !android && (amd64 || arm64 || loong64) && !mygo_drm

package gbm

import (
	"os"
	"runtime"
	"strconv"
	"syscall"
	"testing"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/egoist/mygo/internal/gpu/gl"
	"github.com/egoist/mygo/internal/gpu/gputest"
)

// TestRenderNode draws a scene on the GPU of the render node MYGO_GBM_TEST
// names, such as /dev/dri/renderD128, turned every way, and compares what
// would be scanned out with the CPU renderer's picture. A render node
// cannot set a mode, so the framebuffers are faked and no display is
// touched.
func TestRenderNode(t *testing.T) {
	node := os.Getenv("MYGO_GBM_TEST")
	if node == "" {
		t.Skip("MYGO_GBM_TEST names no render node")
	}
	fd, err := syscall.Open(node, syscall.O_RDWR|syscall.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(fd)
	lib, err := load()
	if err != nil {
		t.Fatal(err)
	}
	handle, err := purego.Dlopen("libgbm.so.1", purego.RTLD_NOW)
	if err != nil {
		t.Fatal(err)
	}
	var (
		boMap   func(bo uintptr, x, y, w, h, flags uint32, stride *uint32, data *uintptr) *byte
		boUnmap func(bo, data uintptr)
	)
	purego.RegisterLibFunc(&boMap, handle, "gbm_bo_map")
	purego.RegisterLibFunc(&boUnmap, handle, "gbm_bo_unmap")

	for _, rot := range []int{0, 90, 180, 270} {
		t.Run(strconv.Itoa(rot), func(t *testing.T) {
			// The current context belongs to a thread.
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			s := gputest.Scene()
			physW, physH := logicalSize(s.Width, s.Height, rot) // its own inverse
			f := &fake{}
			p, err := open(lib, f.ioctl, fd, physW, physH, rot)
			if err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			_, format, err := p.config()
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("format %#x, %s", format, goString(lib.getString(glRenderer)))
			var r *gl.Renderer
			// Two frames, as buffers go round.
			for range 2 {
				if err := p.Begin(); err != nil {
					t.Fatal(err)
				}
				if r == nil {
					if r, err = gl.New(); err != nil {
						t.Fatal(err)
					}
					defer r.Release()
				}
				if err := r.Render(s); err != nil {
					t.Fatal(err)
				}
				p.Drawn()
				if _, _, err := p.Finish(); err != nil {
					t.Fatal(err)
				}
				p.Shown()
			}
			var stride uint32
			var data uintptr
			mapped := boMap(p.front, 0, 0, uint32(physW), uint32(physH), 1 /* GBM_BO_TRANSFER_READ */, &stride, &data)
			if mapped == nil {
				t.Fatal("cannot map the front buffer")
			}
			defer boUnmap(p.front, data)
			panel := unsafe.Slice(mapped, int(stride)*physH)
			// Turn what the panel shows upright again.
			got := make([]byte, 4*s.Width*s.Height)
			for y := range s.Height {
				for x := range s.Width {
					px, py := x, y
					switch rot {
					case 90:
						px, py = physW-1-y, x
					case 180:
						px, py = physW-1-x, physH-1-y
					case 270:
						px, py = y, physH-1-x
					}
					out := got[4*(y*s.Width+x):][:4]
					copy(out, panel[py*int(stride)+4*px:])
					out[3] = 255 // XRGB8888 scans out no alpha
				}
			}
			gputest.Compare(t, "gbm-"+strconv.Itoa(rot), got, 4*s.Width, s)
		})
	}
}
