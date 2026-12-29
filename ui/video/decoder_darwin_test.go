//go:build darwin

package video

import (
	"io"
	"slices"
	"testing"

	"github.com/egoist/mygo/internal/gpu/metal"
	"github.com/egoist/mygo/internal/scene"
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
