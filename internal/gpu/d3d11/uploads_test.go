//go:build windows

package d3d11

import (
	"image"
	"math"
	"runtime"
	"testing"

	"github.com/egoist/mygo/internal/scene"
)

// sharedBitmap returns the pixels of a w×h bitmap in the pattern of
// version k, as a slide's are its file's.
func sharedBitmap(w, h, k int) []byte {
	pix := make([]byte, 4*w*h)
	for y := range h {
		for x := range w {
			i := (y*w + x) * 4
			pix[i+3] = 255
			switch (x + y + k) % 3 {
			case 0:
				pix[i] = byte(255 * x / w)
			case 1:
				pix[i+1] = byte(255 * y / h)
			case 2:
				pix[i+2] = byte((x*x + y*y) * 255 / (w*w + h*h))
			}
		}
	}
	return pix
}

// showingScene returns a scene of w×h pixels drawing img's whole bitmap in
// dw×dh at (x, y): one window's view of the bitmap two windows show.
func showingScene(w, h int, img *scene.Image, x, y, dw, dh float32) *scene.Scene {
	s := &scene.Scene{Width: w, Height: h, Clear: scene.Color{R: 246, G: 247, B: 249, A: 255}}
	s.Ops = append(s.Ops, scene.Op{Kind: scene.OpImage, Rect: scene.Rect{X: x, Y: y, W: dw, H: dh},
		ImageIdx: s.AddImage(img), Src: scene.Rect{W: float32(img.W), H: float32(img.H)}})
	return s
}

// TestUploadsShareBetweenWindows checks #4857's case: the renderers of two
// windows on the device they share, as a presenter's and an audience's,
// draw the same unchanged bitmap at different sizes, and the second takes
// the texture the first uploaded, uploading the bitmap once between them;
// whichever trims or closes first leaves the other drawing with it, and
// the last frees it, with the device.
func TestUploadsShareBetweenWindows(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	img := scene.NewImageRGBA(64, 40, sharedBitmap(64, 40, 0))
	s1 := showingScene(320, 200, img, 20, 20, 240, 160)
	s2 := showingScene(240, 150, img, 30, 10, 120, 75)
	restores, drops := 0, 0
	releaseImages(s1, &restores, &drops)
	r1 := newRendererFor(t, s1)
	defer r1.Release()
	r2 := newRendererFor(t, s2)
	defer r2.Release()
	if r1.dev != r2.dev {
		t.Skip("the renderers share no device")
	}
	d, id := r1.dev, img.ID()

	drawAndCompare(t, "d3d11 shared upload", r1, s1)
	entry := r1.images[id]
	if entry == nil || entry.tex == 0 {
		t.Fatal("the first window uploaded no texture")
	}
	drawAndCompare(t, "d3d11 shared upload, second window", r2, s2)
	if drops != 1 {
		t.Fatalf("two windows drawing one bitmap uploaded it %d times; want once", drops)
	}
	if r2.images[id] != entry || entry.holders != 2 {
		t.Fatal("the second window made a texture of its own")
	}

	// As many frames follow as drew before: still one upload.
	drawAndCompare(t, "d3d11 shared upload, first window again", r1, s1)
	drawAndCompare(t, "d3d11 shared upload, second window again", r2, s2)
	if drops != 1 {
		t.Fatalf("a later frame uploaded the bitmap again (%d uploads)", drops)
	}

	// A window trimming idle gives up its hold alone: the other keeps
	// drawing with the texture, and the trimming one takes it back, with
	// its pixels, as it draws again.
	r1.TrimIdle()
	if entry.holders != 1 || entry.tex == 0 {
		t.Fatalf("an idle renderer freed the bitmap's texture, which the other window holds (%d holders)", entry.holders)
	}
	drawAndCompare(t, "d3d11 shared upload, after the other trimmed", r2, s2)
	drawAndCompare(t, "d3d11 shared upload, trimmed window again", r1, s1)
	if drops != 1 {
		t.Fatalf("the trimmed window uploaded the bitmap again (%d uploads)", drops)
	}

	// Whichever closes first leaves the other its texture; the last closed
	// frees it, with the device.
	r1.Release()
	if entry.holders != 1 || entry.tex == 0 {
		t.Fatalf("closing a window freed the bitmap's texture, which the other window holds (%d holders)", entry.holders)
	}
	drawAndCompare(t, "d3d11 shared upload, last window", r2, s2)
	r2.Release()
	if entry.tex != 0 || entry.srv != 0 {
		t.Fatal("the upload outlived the last window holding it")
	}
	d.uploads.Lock()
	uploads := len(d.uploads.images) + len(d.uploads.atlases)
	d.uploads.Unlock()
	if uploads != 0 {
		t.Errorf("the device shares %d uploads no renderer holds", uploads)
	}
	if d.refs != 0 || d.device != 0 {
		t.Errorf("the device outlives its last renderer (%d renderers)", d.refs)
	}
}

// TestUploadsShareOnChangedImage checks #4857's mutation safety: a bitmap
// that changes, the window redrawing it first uploads its new pixels into
// a new texture while leaving the other window's old resource valid until
// it redraws, where it takes the new pixels, uploading none of them.
func TestUploadsShareOnChangedImage(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	img := scene.NewImageRGBA(64, 40, sharedBitmap(64, 40, 0))
	s1 := showingScene(320, 200, img, 0, 0, 320, 200)
	s2 := showingScene(280, 180, img, 10, 10, 250, 150)
	restores, drops := 0, 0
	releaseImages(s1, &restores, &drops)
	r1 := newRendererFor(t, s1)
	defer r1.Release()
	r2 := newRendererFor(t, s2)
	defer r2.Release()
	if r1.dev != r2.dev {
		t.Skip("the renderers share no device")
	}
	id := img.ID()

	drawAndCompare(t, "d3d11 shared upload", r1, s1)
	entry := r1.images[id]
	drawAndCompare(t, "d3d11 shared upload, second window", r2, s2)
	if drops != 1 {
		t.Fatalf("two windows drawing one bitmap uploaded it %d times; want once", drops)
	}

	// The bitmap's pixels change; the first window to redraw uploads a new
	// texture while leaving the other window's old resource valid until it
	// redraws.
	oldVer := img.Version()
	next := sharedBitmap(64, 40, 1)
	img.Restore = func() []byte { restores++; return next }
	img.Pix = next
	img.Changed()
	drawAndCompare(t, "d3d11 shared upload, changed", r1, s1)
	if drops != 2 {
		t.Fatalf("the changed bitmap was uploaded %d times; want twice, once for each version", drops)
	}
	updated := r1.images[id]
	if updated == nil || updated == entry || updated.ver != img.Version() {
		t.Fatalf("first window did not switch to a new texture for version %d", img.Version())
	}
	if r2.images[id] != entry || entry.tex == 0 || entry.ver != oldVer || entry.holders != 1 {
		t.Fatalf("second window's previous texture did not stay valid before redraw (tex=%#x ver=%d holders=%d)",
			entry.tex, entry.ver, entry.holders)
	}

	// The other window redraws: it reuses the first window's new upload
	// without uploading again, and frees the old resource as its last holder.
	drawAndCompare(t, "d3d11 shared upload, changed, second window", r2, s2)
	if drops != 2 {
		t.Fatalf("the second window uploaded the changed bitmap again (%d uploads)", drops)
	}
	if r2.images[id] != updated || updated.holders != 2 {
		t.Fatalf("second window did not reuse the updated upload (holders=%d)", holdersOf(updated))
	}
	if entry.tex != 0 || entry.srv != 0 || entry.holders != 0 {
		t.Fatal("the old version's texture outlived its last holder")
	}

	r1.Release()
	if updated.holders != 1 || updated.tex == 0 {
		t.Fatalf("closing a window freed the upload the other holds (%d holders)", updated.holders)
	}
	r2.Release()
	if updated.tex != 0 || updated.srv != 0 {
		t.Fatal("the upload outlived the last window holding it")
	}
}

// atlasGlyph puts a disc's coverage into the mask atlas, as the text
// system rasterizes a glyph into it, and returns its rectangle there.
func atlasGlyph(mask *scene.Atlas) image.Rectangle {
	disc := make([]byte, 16*16)
	for y := range 16 {
		for x := range 16 {
			d := math.Sqrt(math.Pow(float64(x)-7.5, 2) + math.Pow(float64(y)-7.5, 2))
			disc[y*16+x] = byte(255 * math.Max(0, 7.5-d))
		}
	}
	x, y, _ := mask.Alloc(16, 16)
	mask.Put(x, y, 16, 16, disc, 16)
	return image.Rect(x, y, x+16, y+16)
}

// colorGlyph puts a square of color into the color atlas, as an emoji's
// bitmap, and returns its rectangle there.
func colorGlyph(color *scene.Atlas) image.Rectangle {
	square := make([]byte, 10*10*4)
	for i := 0; i < len(square); i += 4 {
		x, y := (i/4)%10, (i/4)/10
		square[i], square[i+1], square[i+2], square[i+3] = byte(x*20+40), byte(y*20+40), 200, 255
	}
	x, y, _ := color.Alloc(10, 10)
	color.Put(x, y, 10, 10, square, 40)
	return image.Rect(x, y, x+10, y+10)
}

// glyphScene returns a scene of w×h pixels drawing the discs and the
// square from the atlases given, at their rects there, as text draws
// glyphs from the atlases of the layout it is in.
func glyphScene(w, h int, mask, color *scene.Atlas, discs []image.Rectangle, square image.Rectangle) *scene.Scene {
	s := &scene.Scene{Width: w, Height: h, Clear: scene.Color{R: 246, G: 247, B: 249, A: 255}}
	s.MaskAtlas, s.ColorAtlas = mask, color
	start := int32(len(s.Glyphs))
	for i, d := range discs {
		s.Glyphs = append(s.Glyphs, scene.Glyph{X: float32(24 + i*40), Y: 24, W: 16, H: 16,
			U: uint16(d.Min.X), V: uint16(d.Min.Y), UW: 16, VH: 16, Color: scene.Color{R: 20, G: 24, B: 32, A: 255}})
	}
	s.Glyphs = append(s.Glyphs, scene.Glyph{X: 200, Y: 26, W: 10, H: 10,
		U: uint16(square.Min.X), V: uint16(square.Min.Y), UW: 10, VH: 10, Color: scene.Color{A: 255}, Colored: true})
	s.Ops = append(s.Ops, scene.Op{Kind: scene.OpGlyphs, Start: start, End: int32(len(s.Glyphs))})
	return s
}

// TestUploadsShareGlyphAtlases checks #4857's glyph atlases: two renderers
// on the device they share, drawing glyphs from the same atlases, take the
// textures of them the other uploaded — the atlas of another layout, as
// another DPI's own, stays a texture of its own — and a change in an
// atlas, whichever window draws it first, is uploaded once between them.
func TestUploadsShareGlyphAtlases(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	mask, color := scene.NewAtlas(1, 64, 64), scene.NewAtlas(4, 64, 64)
	disc, square := atlasGlyph(mask), colorGlyph(color)
	atlasScene := func(w, h int, discs []image.Rectangle) *scene.Scene {
		return glyphScene(w, h, mask, color, discs, square)
	}
	s1, s2 := atlasScene(320, 200, []image.Rectangle{disc}), atlasScene(240, 150, []image.Rectangle{disc})
	r1 := newRendererFor(t, s1)
	defer r1.Release()
	r2 := newRendererFor(t, s2)
	defer r2.Release()
	if r1.dev != r2.dev {
		t.Skip("the renderers share no device")
	}
	d := r1.dev

	drawAndCompare(t, "d3d11 shared atlas", r1, s1)
	drawAndCompare(t, "d3d11 shared atlas, second window", r2, s2)
	if r2.mask != r1.mask || r2.color != r1.color {
		t.Fatal("the second window uploaded an atlas of its own")
	}
	if r1.mask == nil || r1.color == nil || r1.mask.holders != 2 || r1.color.holders != 2 {
		t.Fatalf("the atlases' textures are held by %d and %d renderers; want 2 each", holdersOf(r1.mask), holdersOf(r1.color))
	}
	d.uploads.Lock()
	atlases := len(d.uploads.atlases)
	d.uploads.Unlock()
	if atlases != 2 {
		t.Fatalf("the device holds %d atlas textures for two windows' two atlases; want 2", atlases)
	}

	// A glyph is added to the atlas: whichever window draws it first
	// uploads the change, and the other takes it as it redraws.
	discs := []image.Rectangle{disc, atlasGlyph(mask)}
	s1, s2 = atlasScene(320, 200, discs), atlasScene(240, 150, discs)
	drawAndCompare(t, "d3d11 shared atlas, changed", r1, s1)
	if r1.mask.ver != mask.Version() {
		t.Fatalf("the shared atlas texture holds version %d of %d", r1.mask.ver, mask.Version())
	}
	drawAndCompare(t, "d3d11 shared atlas, changed, second window", r2, s2)
	if r2.mask != r1.mask || r1.mask.ver != mask.Version() {
		t.Fatal("the second window uploaded the atlas's change")
	}

	// The atlas of another layout, as another DPI's, is one of its own:
	// no window takes another layout's texture.
	otherMask, otherColor := scene.NewAtlas(1, 64, 64), scene.NewAtlas(4, 64, 64)
	otherDisc, otherSquare := atlasGlyph(otherMask), colorGlyph(otherColor)
	s3 := glyphScene(320, 200, otherMask, otherColor, []image.Rectangle{otherDisc}, otherSquare)
	r3 := newRendererFor(t, s3)
	drawAndCompare(t, "d3d11 other layout's atlas", r3, s3)
	if r3.mask == r1.mask || r3.mask.gen == r1.mask.gen {
		t.Fatal("a window took another layout's atlas texture")
	}
	r3.Release()
	r2.Release()
	r1.Release()
}

// TestUploadsReleaseOldAtlasGeneration checks #4857's atlas replacement: an
// atlas reset (scene.Atlas.Reset), which changes its generation, uploads
// anew, and the renderers still drawing from its old texture keep it —
// their frames may be on their way to the screen — until they draw again,
// where they take the generation's new texture, freeing the old one with
// the last renderer that holds it.
func TestUploadsReleaseOldAtlasGeneration(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	mask, color := scene.NewAtlas(1, 64, 64), scene.NewAtlas(4, 64, 64)
	disc, square := atlasGlyph(mask), colorGlyph(color)
	atlasScene := func(w, h int, disc image.Rectangle) *scene.Scene {
		return glyphScene(w, h, mask, color, []image.Rectangle{disc}, square)
	}
	s1, s2 := atlasScene(320, 200, disc), atlasScene(240, 150, disc)
	r1 := newRendererFor(t, s1)
	defer r1.Release()
	r2 := newRendererFor(t, s2)
	defer r2.Release()
	if r1.dev != r2.dev {
		t.Skip("the renderers share no device")
	}
	drawAndCompare(t, "d3d11 shared atlas", r1, s1)
	drawAndCompare(t, "d3d11 shared atlas, second window", r2, s2)
	old, oldColor := r1.mask, r1.color
	if old == nil || old.holders != 2 {
		t.Fatal("the atlas texture is held by no renderer")
	}

	// The atlas resets: the first window to redraw uploads it anew, in a
	// texture of the new generation; the second keeps the old one.
	mask.Reset()
	redisc := atlasGlyph(mask)
	drawAndCompare(t, "d3d11 shared atlas, reset", r1, atlasScene(320, 200, redisc))
	if r1.mask == old || r1.mask.gen == old.gen {
		t.Fatal("the reset atlas drew from its old generation's texture")
	}
	if old.holders != 1 || old.tex == 0 {
		t.Fatalf("the old generation's texture went with the reset (%d holders)", old.holders)
	}

	// The second window redraws: it takes the generation's new texture,
	// which frees the old one, it the last renderer holding it.
	drawAndCompare(t, "d3d11 shared atlas, reset, second window", r2, atlasScene(240, 150, redisc))
	if r2.mask != r1.mask {
		t.Fatal("the second window drew the reset atlas from a texture of its own")
	}
	if old.tex != 0 || old.srv != 0 || old.holders != 0 {
		t.Fatal("the old generation's texture outlived the last renderer holding it")
	}
	if oldColor.tex == 0 {
		t.Fatal("the atlas that did not reset lost its texture")
	}

	r2.Release()
	r1.Release()
}

// TestUploadsStayOnTheirDevice checks the other side of #4857's sharing:
// renderers with devices of their own (Frames, on threads of their own:
// shared.go) upload their bitmaps each, sharing none between devices.
func TestUploadsStayOnTheirDevice(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	img := scene.NewImageRGBA(64, 40, sharedBitmap(64, 40, 0))
	s1 := showingScene(64, 40, img, 0, 0, 64, 40)
	s2 := showingScene(64, 40, img, 0, 0, 64, 40)
	f1, err := NewFrames(s1.Width, s1.Height)
	if err != nil {
		t.Skip("no Direct3D 11:", err)
	}
	f2, err := NewFrames(s2.Width, s2.Height)
	if err != nil {
		f1.Release()
		t.Fatal(err)
	}
	if f1.r.dev == f2.r.dev {
		f1.Release()
		f2.Release()
		t.Fatal("Frames share a device")
	}
	if err := f1.r.draw(s1); err != nil {
		t.Fatal(err)
	}
	if err := f2.r.draw(s2); err != nil {
		t.Fatal(err)
	}
	e1, e2 := f1.r.images[img.ID()], f2.r.images[img.ID()]
	if e1 == nil || e2 == nil || e1 == e2 {
		f1.Release()
		f2.Release()
		t.Fatal("renderers on devices of their own share one upload")
	}
	if e1.tex == e2.tex {
		f1.Release()
		f2.Release()
		t.Fatal("one texture serves two devices")
	}
	f1.Release()
	f2.Release()
	if e1.tex != 0 || e2.tex != 0 {
		t.Fatal("an upload outlived the renderer alone holding it")
	}
}

// TestUploadsNotTakenFromARemovedDevice checks that a device removed,
// which a renderer made again replaces (shared.go), leaves no upload to
// take: the uploads of the removed device go with its last renderer, and
// the renderers on the new one share none but their own.
func TestUploadsNotTakenFromARemovedDevice(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	img := scene.NewImageRGBA(64, 40, sharedBitmap(64, 40, 0))
	s := showingScene(64, 40, img, 0, 0, 64, 40)
	old := newRendererFor(t, s)
	if err := old.draw(s); err != nil {
		old.Release()
		t.Fatal(err)
	}
	d, entry := old.dev, old.images[img.ID()]
	if entry == nil || entry.tex == 0 {
		old.Release()
		t.Fatal("the renderer uploaded no texture")
	}
	removed := deviceRemoved
	defer func() { deviceRemoved = removed }()
	deviceRemoved = func(d *sharedDevice) bool { return d == old.dev }

	next := newRendererFor(t, s)
	if next.dev == d {
		old.Release()
		next.Release()
		t.Fatal("the renderer made again draws on the removed device")
	}
	if err := next.draw(s); err != nil {
		t.Fatal(err)
	}
	fresh := next.images[img.ID()]
	if fresh == entry || fresh.tex == 0 {
		t.Fatal("the renderer took the removed device's upload, or made none")
	}
	old.Release()
	if entry.tex != 0 || entry.srv != 0 {
		t.Fatal("the removed device's upload outlived its last renderer")
	}
	if err := next.draw(s); err != nil {
		t.Fatal(err)
	}
	next.Release()
	if d.refs != 0 || d.device != 0 {
		t.Errorf("the removed device outlives its last renderer (%d renderers)", d.refs)
	}
}

// TestUploadsIndependentSweep checks that renderers with very different
// frame counts track per-renderer lastFrame independently and never evict
// a shared texture early due to unsigned underflow.
func TestUploadsIndependentSweep(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	img := scene.NewImageRGBA(64, 40, sharedBitmap(64, 40, 0))
	s1 := showingScene(160, 100, img, 0, 0, 160, 100)
	s2 := showingScene(160, 100, img, 0, 0, 160, 100)
	r1 := newRendererFor(t, s1)
	defer r1.Release()
	r2 := newRendererFor(t, s2)
	defer r2.Release()
	defer r1.Release()
	defer r2.Release()
	if r1.dev != r2.dev {
		t.Skip("the renderers share no device")
	}
	id := img.ID()
	r1.frame = 5000
	r2.frame = 10
	if err := r1.draw(s1); err != nil {
		t.Fatal(err)
	}
	if err := r2.draw(s2); err != nil {
		t.Fatal(err)
	}
	r1.sweep()
	r2.sweep()
	if r1.images[id] == nil || r2.images[id] == nil || r1.images[id] != r2.images[id] {
		t.Fatalf("sweep evicted active shared texture: r1=%v r2=%v", r1.images[id], r2.images[id])
	}
	// TestUploadsDetachedUpdateReshares checks that a texture detached from
	// d.uploads after a version split is re-registered when updated in place,
	// so subsequent windows still reuse it, and that resized shared bitmaps
	// keep old holders valid until redraw.
	t.Run("detached reshare and resize", func(t *testing.T) {
		r1 := newRendererFor(t, s1)
		defer r1.Release()
		r2 := newRendererFor(t, s2)
		defer r2.Release()
		if r1.dev != r2.dev {
			t.Skip("the renderers share no device")
		}
		im := scene.NewImageRGBA(32, 20, sharedBitmap(32, 20, 0))
		sc1 := showingScene(160, 100, im, 0, 0, 160, 100)
		sc2 := showingScene(160, 100, im, 0, 0, 160, 100)
		if err := r1.draw(sc1); err != nil {
			t.Fatal(err)
		}
		if err := r2.draw(sc2); err != nil {
			t.Fatal(err)
		}
		// Version 2: r1 creates a new texture, detaching r2's v1 texture.
		im.Pix = sharedBitmap(32, 20, 1)
		im.Changed()
		if err := r1.draw(sc1); err != nil {
			t.Fatal(err)
		}
		// r1 drops its hold, clearing d.uploads.images[id].
		r1.TrimIdle()
		// r2 updates its detached texture in-place to v2 and must re-register it.
		if err := r2.draw(sc2); err != nil {
			t.Fatal(err)
		}
		if err := r1.draw(sc1); err != nil {
			t.Fatal(err)
		}
		if r1.images[im.ID()] != r2.images[im.ID()] {
			t.Fatal("r1 did not reuse r2's in-place updated detached texture")
		}
		// Resize while shared: old texture stays valid for r2 until r2 redraws.
		beforeResize := r2.images[im.ID()]
		im.W, im.H = 48, 30
		im.Pix = sharedBitmap(48, 30, 2)
		im.Changed()
		sc1 = showingScene(160, 100, im, 0, 0, 160, 100)
		sc2 = showingScene(160, 100, im, 0, 0, 160, 100)
		if err := r1.draw(sc1); err != nil {
			t.Fatal(err)
		}
		if r2.images[im.ID()] != beforeResize || beforeResize.tex == 0 || beforeResize.holders != 1 {
			t.Fatalf("resize invalidated r2's held texture: tex=%#x holders=%d", beforeResize.tex, beforeResize.holders)
		}
		if err := r2.draw(sc2); err != nil {
			t.Fatal(err)
		}
		if r2.images[im.ID()] != r1.images[im.ID()] || beforeResize.tex != 0 {
			t.Fatal("r2 did not reuse resized upload or free old texture")
		}
	})
}

func holdersOf(t *texture) int {
	if t == nil {
		return 0
	}
	return t.holders
}
