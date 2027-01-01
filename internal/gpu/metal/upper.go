//go:build darwin

package metal

import (
	"errors"

	"github.com/egoist/mygo/internal/gpu"
	"github.com/egoist/mygo/internal/scene"
)

// overViews draws what a frame has over the views of the platform that show
// above it (scene.Scene.Split), as upper does. A renderer has one once asked
// whether it can split frames (CanSplit), which windows showing such views
// alone do, so that other apps link none of it.
type overViews interface {
	// can reports whether it can now.
	can() bool
	// showing reports whether it shows part of the last frame.
	showing() bool
	// split returns the parts of s under the views and over them.
	split(s *scene.Scene) (under, over *scene.Scene)
	// draw encodes drawing s, the part of a frame over the views, into a
	// drawable, which it returns, autoreleased, or 0 if none came. Its
	// effects show what it drew so far over what under holds, the rest of
	// the frame.
	draw(cb id, s *scene.Scene, under id) (drawable id, err error)
	// readUnder encodes the pass p of readBackdrop, of target over that rest
	// of the frame, and reports whether target is drawn over one.
	readUnder(cb, target id, w, h int, p *gpu.Pass) (bool, error)
	// show returns what shows drawable, or, for 0, what it showed, or with
	// on false hides it: to run on the thread the views move on, in the
	// transaction that shows the rest of the frame.
	show(drawable id, on bool) func()
	// trim frees what drawing uses once the window is idle, and the layer
	// too while it shows nothing; drop frees it all.
	trim()
	drop()
}

// upper is the second layer of a renderer: what a frame draws over the
// views above it, as a menu over a button of the system's. It lies over
// those views, next to the view whose layer the renderer's own is in, and is
// there only while a frame has something for it.
type upper struct {
	r        *Renderer
	layer    id
	attached bool
	shown    bool
	// What the layer was last made for.
	w, h  int
	scale float64
	wide  bool
	reads bool // effects read its drawables
	frame cgRect
	// under, while it is drawn, holds the frame under it, and pipes are the
	// passes of readUnder, for each of the renderer's formats.
	under     id
	overPipes [2]id
	drawState
}

// upperZ is the z position of the upper layer among the layers of the
// window's views, all at 0, and on iOS at 1 for the view that holds those
// above the surface.
const upperZ = 2

// CanSplit reports whether the renderer draws what a scene has from its
// Split on above the views of the platform: it presents both parts with
// the Core Animation transaction that moves the views.
func (r *Renderer) CanSplit() bool {
	if r.up == nil {
		r.up = &upper{r: r}
	}
	return r.up.can()
}

func (u *upper) can() bool {
	r := u.r
	return r.layer != 0 && r.err == nil && (withTransactions || r.handoff != nil) && send(r.superlayer, "superlayer") != 0
}

func (u *upper) showing() bool { return u.shown }

func (*upper) split(s *scene.Scene) (under, over *scene.Scene) {
	u, o := *s, *s
	u.Ops, o.Ops = s.Ops[:s.Split:s.Split], s.Ops[s.Split:]
	// Neither is the scene that its painter compared with the last.
	u.Frame, u.KeptFrom, u.Kept = 0, 0, nil
	o.Frame, o.KeptFrom, o.Kept = 0, 0, nil
	o.Clear, o.Background, o.Canvases, o.Above = scene.Color{}, scene.Color{}, nil, nil
	return &u, &o
}

func (u *upper) draw(cb id, s *scene.Scene, under id) (drawable id, err error) {
	if err := u.fit(s); err != nil {
		return 0, err
	}
	if drawable = frameDrawable(u.layer); drawable == 0 {
		return 0, nil
	}
	return drawable, u.drawInto(cb, s, send(drawable, "texture"), under)
}

// drawInto encodes drawing s over nothing into target.
func (u *upper) drawInto(cb id, s *scene.Scene, target, under id) (err error) {
	r := u.r
	s.EachCanvas(func(c *scene.Image) {
		if err == nil {
			err = r.drawCanvas(cb, c)
		}
	})
	if err != nil {
		return err
	}
	r.sameBuild(&u.b)
	u.b.Wide = r.b.Wide
	u.b.ShareMasks(&r.b)
	u.under = under
	err = r.drawInto(cb, s, target, &u.drawState)
	u.under = 0
	u.b.ReturnMasks(&r.b)
	return err
}

func (u *upper) readUnder(cb, target id, w, h int, p *gpu.Pass) (bool, error) {
	if u.under == 0 {
		return false, nil
	}
	r, f := u.r, u.r.cur
	pipe := &u.overPipes[0]
	if f != &r.formats[0] {
		pipe = &u.overPipes[1]
	}
	if *pipe == 0 {
		var err error
		if *pipe, err = r.passPipeline(r.lib, "down", f.format, blendsOver); err != nil {
			return true, err
		}
	}
	if err := r.pass(cb, f.downPipe, u.under, f.backdrop[0].tex, w, h, p); err != nil {
		return true, err
	}
	return true, r.passOver(cb, *pipe, target, f.backdrop[0].tex, w, h, p, loadActionLoad)
}

// blendsOver has a pipeline blend premultiplied colors over its target.
func blendsOver(attachment id) {
	send(attachment, "setBlendingEnabled:", 1)
	send(attachment, "setSourceRGBBlendFactor:", blendOne)
	send(attachment, "setSourceAlphaBlendFactor:", blendOne)
	send(attachment, "setDestinationRGBBlendFactor:", blendOneMinusSrcA)
	send(attachment, "setDestinationAlphaBlendFactor:", blendOneMinusSrcA)
}

// fit makes the layer, and has it show frames as the renderer's own does.
func (u *upper) fit(s *scene.Scene) error {
	r := u.r
	if u.layer == 0 {
		u.layer = send(send(class("CAMetalLayer"), "alloc"), "init")
		if u.layer == 0 {
			return errors.New("metal: cannot create a layer")
		}
		send(u.layer, "setDevice:", r.device)
		send(u.layer, "setFramebufferOnly:", 1)
		send(u.layer, "setPresentsWithTransaction:", 1)
		send(u.layer, "setOpaque:", 0)
		send(u.layer, "setHidden:", 1)
		msgSetFloat(u.layer, sel("setZPosition:"), upperZ)
		u.w, u.wide = 0, !r.wide
	}
	frame := msgRect(r.superlayer, sel("frame"))
	readable := u.reads || len(s.Effects) > 0
	if readable == u.reads && s.Width == u.w && s.Height == u.h && r.scale == u.scale && r.wide == u.wide && frame == u.frame {
		return nil
	}
	format, space := uintptr(pixelFormatBGRA8Unorm), srgb
	if r.wide {
		format, space = pixelFormatRGBA16Float, extendedSRGB
	}
	tx := class("CATransaction")
	send(tx, "begin")
	send(tx, "setDisableActions:", 1)
	send(u.layer, "setPixelFormat:", format)
	send(u.layer, "setColorspace:", space)
	msgSetRect(u.layer, sel("setFrame:"), frame)
	msgSetFloat(u.layer, sel("setContentsScale:"), r.scale)
	msgSetSize(u.layer, sel("setDrawableSize:"), cgSize{float64(s.Width), float64(s.Height)})
	if readable {
		send(u.layer, "setFramebufferOnly:", 0)
	}
	send(tx, "commit")
	flushTransactions()
	u.reads = readable
	u.w, u.h, u.scale, u.wide, u.frame = s.Width, s.Height, r.scale, r.wide, frame
	return nil
}

func (u *upper) show(drawable id, on bool) func() {
	u.shown = on
	layer, beside, attach := u.layer, u.r.superlayer, on && !u.attached
	u.attached = u.attached || on
	if layer == 0 {
		return func() {}
	}
	send(layer, "retain")
	if drawable != 0 {
		send(drawable, "retain")
	}
	return func() {
		tx := class("CATransaction")
		send(tx, "begin")
		send(tx, "setDisableActions:", 1)
		if attach {
			send(send(beside, "superlayer"), "addSublayer:", layer)
		}
		hidden := uintptr(1)
		if on {
			hidden = 0
		}
		send(layer, "setHidden:", hidden)
		if drawable != 0 {
			send(drawable, "present")
			send(drawable, "release")
		}
		send(tx, "commit")
		send(layer, "release")
	}
}

func (u *upper) trim() {
	u.drawState.release()
	if u.shown {
		return // its contents stay, as the other layer's
	}
	u.drop()
}

func (u *upper) drop() {
	r, layer := u.r, u.layer
	u.drawState.release()
	for i := range u.overPipes {
		release(&u.overPipes[i])
	}
	*u = upper{r: r}
	if layer == 0 {
		return
	}
	remove := func() {
		tx := class("CATransaction")
		send(tx, "begin")
		send(tx, "setDisableActions:", 1)
		send(layer, "removeFromSuperlayer")
		send(tx, "commit")
		flushTransactions()
		release(&layer)
	}
	if r.handoff != nil {
		r.waitHanded()
		r.handoff(func() { pool(remove) })
		return
	}
	remove()
}
