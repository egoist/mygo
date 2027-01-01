//go:build darwin

package metal

import (
	"errors"
	"fmt"
	"runtime"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/egoist/mygo/internal/scene"
)

// RenderOffscreen draws s with a renderer of its own into a texture,
// without a layer, and returns its premultiplied BGRA rows: for tests, as
// packages drawing effects have. A scene that splits (scene.Scene.Split)
// draws in two parts, and they return as the layers show them, one over
// the other.
func RenderOffscreen(s *scene.Scene) ([]byte, error) {
	r, err := newRenderer()
	if err != nil {
		return nil, err
	}
	defer r.Release()
	if s.Split > 0 {
		return r.renderSplit(s)
	}
	return r.renderOffscreen(s)
}

// renderSplit draws the two parts of s, and returns the one over the
// views over the other.
func (r *Renderer) renderSplit(s *scene.Scene) (pix []byte, err error) {
	u := &upper{r: r}
	r.up = u
	under, over := u.split(s)
	pool(func() {
		r.cur = &r.formats[0]
		var texs [2]id
		for i := range texs {
			texs[i] = r.newTexture(s.Width, s.Height, pixelFormatBGRA8Unorm, usageRenderTarget|usageShaderRead, nil, 0)
			if texs[i] == 0 {
				err = errors.New("metal: cannot create a target")
				return
			}
			defer release(&texs[i])
		}
		var cb id
		if cb, err = r.encode(under, texs[0]); err != nil {
			return
		}
		if err = u.drawInto(cb, over, texs[1], texs[0]); err != nil {
			return
		}
		if runtime.GOOS != "ios" {
			blit := send(cb, "blitCommandEncoder")
			send(blit, "synchronizeResource:", texs[0])
			send(blit, "synchronizeResource:", texs[1])
			send(blit, "endEncoding")
		}
		send(cb, "commit")
		send(cb, "waitUntilCompleted")
		if int(send(cb, "status")) == statusError {
			err = fmt.Errorf("metal: the frame failed: %s", describe(send(cb, "error")))
			return
		}
		var parts [2][]byte
		for i, tex := range texs {
			parts[i] = make([]byte, s.Width*s.Height*4)
			msgGetBytes(tex, sel("getBytes:bytesPerRow:fromRegion:mipmapLevel:"), unsafe.Pointer(&parts[i][0]), uint(s.Width*4),
				mtlRegion{W: uint(s.Width), H: uint(s.Height), D: 1}, 0)
		}
		pix = parts[0]
		for i, c := range parts[1] {
			a := int(parts[1][i|3])
			pix[i] = uint8(min(int(c)+(int(pix[i])*(255-a)+127)/255, 255))
		}
	})
	return pix, err
}

// Offscreen draws frames with a renderer of its own into a texture,
// without a layer, waiting for each and timing it on the GPU: for
// benchmarks, as those of package ui drawing its frames.
type Offscreen struct {
	r    *Renderer
	tex  id
	w, h int
	// encoded is how long encoding the last frame took on the CPU.
	encoded time.Duration
}

var msgDouble func(obj id, sel uintptr) float64

// NewOffscreen returns an Offscreen drawing frames of w×h pixels.
func NewOffscreen(w, h int) (*Offscreen, error) {
	r, err := newRenderer()
	if err != nil {
		return nil, err
	}
	if msgDouble == nil {
		purego.RegisterFunc(&msgDouble, msgSend)
	}
	o := &Offscreen{r: r}
	pool(func() { err = o.target(w, h) })
	if err != nil {
		o.Release()
		return nil, err
	}
	return o, nil
}

// target makes the texture drawn into w×h pixels.
func (o *Offscreen) target(w, h int) error {
	if o.tex != 0 && o.w == w && o.h == h {
		return nil
	}
	release(&o.tex)
	o.r.cur = &o.r.formats[0]
	o.tex = o.r.newTexture(w, h, pixelFormatBGRA8Unorm, usageRenderTarget|usageShaderRead, nil, 0)
	if o.tex == 0 {
		return errors.New("metal: cannot create a target")
	}
	o.w, o.h = w, h
	return nil
}

// Render draws s, a texture of its size taking the place of one of
// another, waits for the GPU to finish it, and returns the time the GPU
// spent on it, by its command buffer's timestamps.
func (o *Offscreen) Render(s *scene.Scene) (gpu time.Duration, err error) {
	pool(func() {
		r := o.r
		r.waitLast()
		if err = o.target(s.Width, s.Height); err != nil {
			return
		}
		var cb id
		start := time.Now()
		if cb, err = r.encode(s, o.tex); err != nil {
			return
		}
		o.encoded = time.Since(start)
		send(cb, "commit")
		send(cb, "waitUntilCompleted")
		r.finishOffscreenVideo()
		if int(send(cb, "status")) == statusError {
			err = fmt.Errorf("metal: the frame failed: %s", describe(send(cb, "error")))
			return
		}
		secs := msgDouble(cb, uintptr(sel("GPUEndTime"))) - msgDouble(cb, uintptr(sel("GPUStartTime")))
		gpu = time.Duration(secs * float64(time.Second))
	})
	return gpu, err
}

// Encoded returns how long the CPU took to encode the last frame Render
// drew: building its instances (gpu.Builder), uploading what changed in
// its atlases, and encoding its passes, before committing them.
func (o *Offscreen) Encoded() time.Duration { return o.encoded }

// Release frees the texture and the renderer.
func (o *Offscreen) Release() {
	pool(func() { release(&o.tex) })
	o.r.Release()
}
