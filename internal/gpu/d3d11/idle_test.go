//go:build windows

package d3d11

import (
	"runtime"
	"testing"
	"weak"

	"github.com/egoist/mygo/internal/gpu/gputest"
	"github.com/egoist/mygo/internal/scene"
)

func TestIdleReleasesCollectedImages(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	r, err := New(hiddenWindow(t, 64, 64))
	if err != nil {
		t.Skip("no Direct3D 11:", err)
	}
	defer r.Release()
	live := scene.NewImageRGBA(16, 16, make([]byte, 16*16*4))
	stale := scene.NewImageRGBA(16, 16, make([]byte, 16*16*4))
	liveID, staleID := live.ID(), stale.ID()
	if r.imageView(live) == 0 || r.imageView(stale) == 0 {
		t.Fatal("could not upload both images")
	}
	liveTexture := r.images[liveID]
	staleSource := weak.Make(stale)
	stale = nil
	runtime.GC()
	if staleSource.Value() != nil {
		t.Fatal("texture cache retains the source image")
	}
	r.TrimIdleImages()
	if r.images[staleID] != nil {
		t.Error("idle renderer retains the collected image's texture")
	}
	if r.images[liveID] != liveTexture || r.imageView(live) != liveTexture.srv {
		t.Error("idle cleanup replaced the texture of a live image")
	}
	runtime.KeepAlive(live)
}

// An idle window gives back the textures of canvases its last frame did
// not show, though they are still about, as a group's layer once its fade
// ended, or an overlay's that closed, which no frame may collect for long;
// those it shows stay, through frames that change nothing. A canvas shown
// again draws anew from its scene.
func TestIdleReleasesCanvasesNotShown(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	s := gputest.CanvasScene()
	r, err := New(hiddenWindow(t, s.Width, s.Height))
	if err != nil {
		t.Skip("no Direct3D 11:", err)
	}
	defer r.Release()
	shown, gone := scene.NewCanvas(16, 16), scene.NewCanvas(16, 16)
	show := func(cs ...*scene.Image) *scene.Scene {
		f := &scene.Scene{Width: s.Width, Height: s.Height}
		for _, c := range cs {
			f.Ops = append(f.Ops, scene.Op{Kind: scene.OpImage, Rect: scene.Rect{W: 16, H: 16}, Image: c, Src: scene.Rect{W: 16, H: 16}})
		}
		return f
	}
	if err := r.draw(show(shown, gone)); err != nil {
		t.Fatal(err)
	}
	if err := r.draw(show(shown)); err != nil {
		t.Fatal(err)
	}
	r.frame++ // a frame that changes nothing
	kept := r.canvases[shown.ID()]
	r.TrimIdleImages()
	if r.canvases[gone.ID()] != nil {
		t.Error("an idle renderer kept the texture of a canvas no frame shows")
	}
	if kept == nil || r.canvases[shown.ID()] != kept {
		t.Error("an idle renderer let go of the texture of the canvas its frame shows")
	}
	runtime.KeepAlive(gone)

	// The canvases of a scene trimmed draw anew where it shows them again.
	if err := r.draw(s); err != nil {
		t.Fatal(err)
	}
	if err := r.draw(show()); err != nil {
		t.Fatal(err)
	}
	r.TrimIdleImages()
	if len(r.canvases) != 0 {
		t.Fatalf("%d canvas textures after an idle frame showing none, want 0", len(r.canvases))
	}
	s.Canvases = nil // only shown
	if err := r.draw(s); err != nil {
		t.Fatal(err)
	}
	pix, stride := r.readBack(t)
	gputest.Compare(t, "d3d11-canvas-idle", pix, stride, s)
}
