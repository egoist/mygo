package video

import (
	"image/color"
	"testing"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/egoist/mygo/ui"
)

// TestPicturePixelBuffer checks that a pixel buffer in NV12 or BGRA shows
// its colors, and that one in a format the renderers do not draw, as the
// 10-bit frames of HDR video, gives an empty picture rather than its bytes
// read as NV12.
func TestPicturePixelBuffer(t *testing.T) {
	if err := loadCoreVideo(); err != nil {
		t.Fatal(err)
	}
	cv, err := purego.Dlopen("/System/Library/Frameworks/CoreVideo.framework/CoreVideo", purego.RTLD_GLOBAL|purego.RTLD_NOW)
	if err != nil {
		t.Fatal(err)
	}
	var create func(alloc uintptr, w, h uint, format uint32, attrs uintptr, out *uintptr) int32
	purego.RegisterLibFunc(&create, cv, "CVPixelBufferCreate")
	for _, tc := range []struct {
		name   string
		format uint32
		planes []byte // what each plane is filled with, white
		empty  bool
	}{
		{"BGRA", cvPixelFormatBGRA, []byte{255}, false},
		{"420v", cvPixelFormat420v, []byte{235, 128}, false},
		{"420f", cvPixelFormat420f, []byte{255, 128}, false},
		{"x420, 10 bits", 0x78343230, nil, true},
		{"2vuy", 0x32767579, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var buf uintptr
			if create(0, 4, 4, tc.format, 0, &buf) != 0 {
				t.Fatal("cannot create a CVPixelBuffer")
			}
			defer cvBufferRelease(buf)
			cvPixelBufferLock(buf, 0)
			for p, v := range tc.planes {
				rows := 4 >> p
				pix := unsafe.Slice((*byte)(cvPixelBufferPlaneBase(buf, uint(p))), rows*int(cvPixelBufferPlaneStride(buf, uint(p))))
				for i := range pix {
					pix[i] = v
				}
			}
			cvPixelBufferUnlock(buf, 0)
			pic := PicturePixelBuffer(buf)
			if empty := pic == (ui.VideoPicture{}); empty != tc.empty {
				t.Fatalf("empty %v, want %v", empty, tc.empty)
			}
			if tc.empty {
				return
			}
			if got, want := show(t, pic), (color.RGBA{255, 255, 255, 255}); !closeColor(got, want) {
				t.Errorf("shows %v, want %v", got, want)
			}
		})
	}
}

type swapPicEngine struct {
	pic     ui.VideoPicture
	changed bool
	wake    func()
}

func (e *swapPicEngine) Play()                             {}
func (e *swapPicEngine) Pause()                            {}
func (e *swapPicEngine) Seek(time.Duration)                {}
func (e *swapPicEngine) SetLoop(bool)                      {}
func (e *swapPicEngine) SetRate(float64)                   {}
func (e *swapPicEngine) SetVolume(float64)                 {}
func (e *swapPicEngine) SetMuted(bool)                     {}
func (e *swapPicEngine) Duration() time.Duration           { return time.Second }
func (e *swapPicEngine) Position() time.Duration           { return 0 }
func (e *swapPicEngine) Size() (int, int)                  { return 4, 4 }
func (e *swapPicEngine) State() (ui.VideoState, error)     { return ui.VideoReady, nil }
func (e *swapPicEngine) Interval() time.Duration           { return 0 }
func (e *swapPicEngine) SetWake(fn func())                 { e.wake = fn }
func (e *swapPicEngine) Close() error                      { return nil }
func (e *swapPicEngine) Frame(time.Time) (ui.VideoPicture, bool, bool) {
	c := e.changed
	e.changed = false
	return e.pic, c, e.pic != (ui.VideoPicture{})
}

// TestPicturePixelBufferReleasesOnReplace checks that moving to a newer
// picture releases the previous CVPixelBuffer immediately rather than
// waiting for Go's garbage collector to run runtime.AddCleanup.
func TestPicturePixelBufferReleasesOnReplace(t *testing.T) {
	if err := loadCoreVideo(); err != nil {
		t.Fatal(err)
	}
	cv, err := purego.Dlopen("/System/Library/Frameworks/CoreVideo.framework/CoreVideo", purego.RTLD_GLOBAL|purego.RTLD_NOW)
	if err != nil {
		t.Fatal(err)
	}
	cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_GLOBAL|purego.RTLD_NOW)
	if err != nil {
		t.Fatal(err)
	}
	var create func(alloc uintptr, w, h uint, format uint32, attrs uintptr, out *uintptr) int32
	var retainCount func(cf uintptr) int64
	purego.RegisterLibFunc(&create, cv, "CVPixelBufferCreate")
	purego.RegisterLibFunc(&retainCount, cf, "CFGetRetainCount")

	var buf1, buf2 uintptr
	if create(0, 4, 4, cvPixelFormat420v, 0, &buf1) != 0 {
		t.Fatal("cannot create buf1")
	}
	defer cvBufferRelease(buf1)
	if create(0, 4, 4, cvPixelFormat420v, 0, &buf2) != 0 {
		t.Fatal("cannot create buf2")
	}
	defer cvBufferRelease(buf2)

	eng := &swapPicEngine{pic: PicturePixelBuffer(buf1), changed: true}
	p := ui.NewEngineVideoPlayer(eng)
	defer p.Close()
	tt := ui.NewTester(func() { ui.Video(p) }, 16, 16)
	defer tt.Close()

	tt.Frame()
	if got := retainCount(buf1); got != 2 {
		t.Fatalf("buf1 retain count while shown = %d, want 2", got)
	}

	eng.pic = PicturePixelBuffer(buf2)
	eng.changed = true
	eng.wake()
	tt.Frame()

	if got := retainCount(buf1); got != 1 {
		t.Fatalf("buf1 retain count after replace = %d, want 1 (released without GC)", got)
	}
	if got := retainCount(buf2); got != 2 {
		t.Fatalf("buf2 retain count while shown = %d, want 2", got)
	}
}
