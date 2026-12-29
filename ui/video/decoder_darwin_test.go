//go:build darwin

package video

import (
	"errors"
	"io"
	"os"
	"runtime"
	"slices"
	"syscall"
	"testing"

	"github.com/egoist/mygo/internal/gpu/metal"
	"github.com/egoist/mygo/internal/scene"
	"github.com/egoist/mygo/internal/wait"
)

// TestDecoderMetal draws a decoder's pictures with Metal, which must wrap
// their IOSurfaces as textures and never read them in memory.
func TestDecoderMetal(t *testing.T) {
	f, err := metal.NewFrames()
	if err != nil {
		t.Skip(err)
	}
	defer f.Release()
	c, pkts := loadPackets(t, "h264")
	d := openDecoder(t, c)
	errs := feed(d, pkts)
	for n := range packetFrames {
		p, err := d.Next()
		if err != nil {
			t.Fatal(err)
		}
		img := scene.NewImageRGBA(p.Width, p.Height, nil)
		img.Surface = p.pic.Surface
		img.Restore = func() []byte {
			t.Errorf("Metal read picture %d in memory", n)
			return p.pic.RGBA(nil)
		}
		s := &scene.Scene{Width: 32, Height: 24, Clear: scene.Color{A: 255}}
		s.Ops = append(s.Ops, scene.Op{
			Kind: scene.OpImage, Rect: scene.Rect{W: 32, H: 24}, ImageIdx: s.AddImage(img),
			Src: scene.Rect{W: float32(p.Width), H: float32(p.Height)},
		})
		if err := f.Draw(s); err != nil {
			t.Fatal(err)
		}
		if err := f.Wait(); err != nil {
			t.Fatal(err)
		}
		pix := make([]byte, 4*s.Width*s.Height)
		if err := f.Read(pix); err != nil {
			t.Fatal(err)
		}
		if got := int(float64(pix[4*(12*32+16)])*219/255/4 + 0.5); got != n {
			t.Fatalf("Metal drew frame %d for picture %d", got, n)
		}
		p.Release()
	}
	if err := <-errs; err != nil {
		t.Fatal(err)
	}
}

// TestDecoderLosesSession takes the session from a decoder, as iOS does
// from an app in the background: it goes on from the next keyframe.
func TestDecoderLosesSession(t *testing.T) {
	c, pkts := loadPackets(t, "h264_192x128")
	second := 1 + slices.IndexFunc(pkts[1:], func(p Packet) bool { return p.Key })
	d := openDecoder(t, c)
	if err := d.Decode(pkts[0]); err != nil {
		t.Fatal(err)
	}
	vtSessionWait(d.sys.(*vtDecoder).session)
	vtSessionInvalidate(d.sys.(*vtDecoder).session)
	shots := takeAll(t, d, feed(d, pkts[1:]))
	if len(shots) == 0 || shots[0].frame != 0 {
		t.Fatalf("the picture decoded before is not the first of %v", shots)
	}
	checkShots(t, shots[1:], second, c.Width, c.Height, 0)

	// Lost before a keyframe, which decodes all the same.
	d = openDecoder(t, c)
	vtSessionInvalidate(d.sys.(*vtDecoder).session)
	checkShots(t, takeAll(t, d, feed(d, pkts)), 0, c.Width, c.Height, 0)
}

// TestPictureRelease checks when a picture's buffer goes back.
func TestPictureRelease(t *testing.T) {
	c, pkts := loadPackets(t, "h264")
	d := openDecoder(t, c)
	errs := feed(d, pkts)
	unshown, err := d.Next()
	if err != nil {
		t.Fatal(err)
	}
	unshown.Release()
	unshown.Release()
	if unshown.pic.Surface.Native != 0 || unshown.pic.RGBA(nil) != nil || unshown.pic.Show() {
		t.Error("a picture released before it showed still has its buffer")
	}
	shown, err := d.Next()
	if err != nil {
		t.Fatal(err)
	}
	if !shown.pic.Show() {
		t.Error("a picture does not show")
	}
	shown.Release()
	if shown.pic.Surface.Native == 0 || shown.pic.RGBA(nil) == nil || !shown.pic.Show() {
		t.Error("a picture released while it shows lost its buffer")
	}
	for {
		p, err := d.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		p.Release()
	}
	if err := <-errs; err != nil {
		t.Fatal(err)
	}
}

// In a virtual machine, as GitHub's runners are, the hardware's decoder
// fails at a sound packet now and then, and may not answer after: seen on
// macOS 15 and 26. Software decodes there, which never did.
func init() {
	if vm, err := syscall.SysctlUint32("kern.hv_vmm_present"); runtime.GOOS == "darwin" && err == nil && vm == 1 || os.Getenv("MYGO_VIDEO_SOFTWARE") != "" {
		vtSoftware, noHi10 = true, true
	}
}

// TestDecoderFlushHasPictures checks that a flush returns once the Decoder
// has the pictures, not when VideoToolbox gave them.
func TestDecoderFlushHasPictures(t *testing.T) {
	c, pkts := loadPackets(t, "h264")
	for range 200 {
		d := openDecoder(t, c)
		v := d.sys.(*vtDecoder)
		if err := v.decode(pkts[0]); err != nil {
			t.Fatal(err)
		}
		if err := v.flush(); err != nil {
			t.Fatal(err)
		}
		d.mu.Lock()
		n, err := len(d.held)+len(d.ready), d.err
		d.mu.Unlock()
		if n != 1 || err != nil {
			t.Fatalf("%d pictures and error %v after a flush, want 1", n, err)
		}
		d.Close()
	}
}

// TestDecoderCloseUnanswered closes a decoder that waits for a packet
// VideoToolbox never answers, as it does now and then in a virtual machine.
func TestDecoderCloseUnanswered(t *testing.T) {
	c, pkts := loadPackets(t, "h264")
	for name, call := range map[string]func(*Decoder) error{
		"Flush":  (*Decoder).Flush,
		"Decode": func(d *Decoder) error { return d.Decode(pkts[0]) },
	} {
		t.Run(name, func(t *testing.T) {
			d := openDecoder(t, c)
			d.sys.(*vtDecoder).inFlight[1<<40] = vtPacket{}
			errs := make(chan error, 1)
			go func() { errs <- call(d) }()
			wait.Until(t, name+" waiting", func() bool {
				if d.feeding.TryLock() {
					d.feeding.Unlock()
					return false
				}
				return true
			})
			d.Close()
			if err := <-errs; !errors.Is(err, ErrClosed) {
				t.Errorf("%s returned %v after Close, want ErrClosed", name, err)
			}
		})
	}
}
