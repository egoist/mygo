//go:build windows

package d3d11

import "sync"

// The renderers sharing a device also share what they upload unchanged
// (#4857): the texture of an image no frame changed since, by the image's
// ID, and the texture of an atlas glyphs draw from, by its generation,
// which is distinct for every atlas and every reset or repack of one
// (scene.Atlas) — the atlases of another DPI layout are of their own. Two
// windows showing the same slide upload its 3840×2160 pixels once: the
// renderer drawing it second takes the texture the first made, holding it
// with it, and only what a renderer alone changes — its targets, its
// canvases, its video surfaces — stays its own.
//
// An image that changes while another renderer holds it gets a new
// texture, leaving the other renderer's resource valid until it redraws,
// where it takes the new upload and frees the old one with the last
// holder. An atlas changed wholesale, as a reset or a repack, has a new
// generation, and the renderer still drawing from the old texture keeps
// it until it draws again, where it takes the generation's new texture
// and frees the old one with the last renderer that held it.
//
// Renderers draw on the main thread one frame at a time (shared.go), so
// the textures they share need no lock as they draw; the lock keeps the
// tables and their holders whole should another thread ever touch a
// device (Prepare's goroutine, which makes none).

// uploads are the textures a device's renderers hold as their uploads of
// unchanged images and of the atlases glyphs draw from: images by the
// image's ID, atlases by their generation, each held by the renderers
// drawing it (texture.holders), which frees it as its last one lets go.
type uploads struct {
	sync.Mutex
	images  map[uint64]*texture
	atlases map[uint64]*texture
}

// takeImage returns the texture the device's renderers share as their
// upload of the image of id at ver and w×h, held by the caller, or nil
// when none matches.
func (d *sharedDevice) takeImage(id, ver uint64, w, h int) (t *texture) {
	if id == 0 {
		return nil
	}
	d.uploads.Lock()
	defer d.uploads.Unlock()
	if cur := d.uploads.images[id]; cur != nil && cur.ver == ver && cur.w == w && cur.h == h {
		cur.holders++
		return cur
	}
	return nil
}

// isShared reports whether another renderer also holds t.
func (d *sharedDevice) isShared(t *texture) bool {
	d.uploads.Lock()
	defer d.uploads.Unlock()
	return t.holders > 1
}

// shareImage shares t as the device's upload of the image of id, held by
// the caller, which the renderers drawing the image take (takeImage).
func (d *sharedDevice) shareImage(id uint64, t *texture) {
	if id == 0 {
		return
	}
	d.uploads.Lock()
	defer d.uploads.Unlock()
	if d.uploads.images == nil {
		d.uploads.images = map[uint64]*texture{}
	}
	t.device, t.holders = d, 1
	d.uploads.images[id] = t
}

// updateImage records an in-place version update on an unshared texture t
// and ensures d.uploads.images[id] points to t so other renderers can reuse
// the updated upload.
func (d *sharedDevice) updateImage(id uint64, t *texture, ver uint64) {
	if id == 0 {
		t.ver = ver
		return
	}
	d.uploads.Lock()
	defer d.uploads.Unlock()
	t.ver = ver
	if d.uploads.images == nil {
		d.uploads.images = map[uint64]*texture{}
	}
	d.uploads.images[id] = t
}

// releaseImage drops a renderer's hold of the device's upload of an image,
// freeing the texture with the last of its holders.
func (d *sharedDevice) releaseImage(id uint64, t *texture) {
	d.uploads.Lock()
	defer d.uploads.Unlock()
	t.holders--
	if t.holders == 0 {
		if d.uploads.images[id] == t {
			delete(d.uploads.images, id)
		}
		t.device = nil
		free(&t.srv)
		free(&t.tex)
	}
}

// takeAtlas returns the texture the device's renderers share as their
// upload of the atlas of generation gen, size w×h and format, held by the
// caller, or nil when none matches.
func (d *sharedDevice) takeAtlas(gen uint64, w, h int, format uint32) (t *texture) {
	if gen == 0 {
		return nil
	}
	d.uploads.Lock()
	defer d.uploads.Unlock()
	if cur := d.uploads.atlases[gen]; cur != nil && cur.w == w && cur.h == h && cur.format == format {
		cur.holders++
		return cur
	}
	return nil
}

// shareAtlas shares t as the device's upload of the atlas of generation
// gen, held by the caller, which the renderers drawing the atlas take.
func (d *sharedDevice) shareAtlas(gen uint64, t *texture) {
	if gen == 0 {
		return
	}
	d.uploads.Lock()
	defer d.uploads.Unlock()
	if d.uploads.atlases == nil {
		d.uploads.atlases = map[uint64]*texture{}
	}
	t.device, t.holders = d, 1
	d.uploads.atlases[gen] = t
}

// releaseAtlas drops a renderer's hold of the device's upload of the atlas
// a texture is of (its generation), freeing the texture with the last of
// its holders.
func (d *sharedDevice) releaseAtlas(t *texture) {
	d.uploads.Lock()
	defer d.uploads.Unlock()
	t.holders--
	if t.holders == 0 {
		if d.uploads.atlases[t.gen] == t {
			delete(d.uploads.atlases, t.gen)
		}
		t.device = nil
		free(&t.srv)
		free(&t.tex)
	}
}

// freeUploads frees the uploads the device's renderers left behind, as ones
// they never released: the device goes with its last renderer, which lets
// go of its uploads first.
func (d *sharedDevice) freeUploads() {
	d.uploads.Lock()
	defer d.uploads.Unlock()
	for _, t := range d.uploads.images {
		free(&t.srv)
		free(&t.tex)
	}
	for _, t := range d.uploads.atlases {
		free(&t.srv)
		free(&t.tex)
	}
	d.uploads.images, d.uploads.atlases = nil, nil
}
