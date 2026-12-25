//go:build linux

package video

import (
	"bytes"
	"image/color"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestPictureDMABUFValidation(t *testing.T) {
	h := testDMABUFHolder{}
	planes := [2]DMABUFPlane{{FD: 10, Stride: 4}, {FD: 11, Stride: 4}}
	if got := PictureDMABUF(0, planes, 1, h, 4, 4, ui.BT709, nil); got == (ui.VideoPicture{}) {
		t.Fatal("valid DMA-BUF description returned an empty picture")
	}
	invalid := [][2]DMABUFPlane{
		{{FD: -1, Stride: 4}, {FD: 11, Stride: 4}},
		{{FD: 10}, {FD: 11, Stride: 4}},
	}
	for _, p := range invalid {
		if got := PictureDMABUF(0, p, 1, h, 4, 4, ui.BT709, nil); got != (ui.VideoPicture{}) {
			t.Fatalf("invalid planes %+v returned a picture", p)
		}
	}
	if got := PictureDMABUF(0, planes, 0, h, 4, 4, ui.BT709, nil); got != (ui.VideoPicture{}) {
		t.Fatal("zero buffer id returned a picture")
	}
}

type testDMABUFHolder struct{}

func (testDMABUFHolder) Hold()    {}
func (testDMABUFHolder) Release() {}

func TestPictureDMABUFCPUFallback(t *testing.T) {
	planes := [2]DMABUFPlane{{FD: 10, Stride: 4}, {FD: 11, Stride: 4}}
	rgba := func(dst []byte) []byte {
		return append(dst, bytes.Repeat([]byte{255, 0, 0, 255}, 4*4)...)
	}
	pic := PictureDMABUF(0, planes, 1, testDMABUFHolder{}, 4, 4, ui.BT709, rgba)
	if got := show(t, pic); got != (color.RGBA{255, 0, 0, 255}) {
		t.Fatalf("CPU fallback shows %v, want opaque red", got)
	}
}
