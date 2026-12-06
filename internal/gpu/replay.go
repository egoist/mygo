package gpu

import "github.com/egoist/mygo/internal/scene"

// Replaying ops. Most of a frame is the last one's: typing into a field
// changes its line, and the rest of the window draws what it drew. With a
// Differ (Builder.Differ), Build takes the instances of each op the Differ
// finds the same as one of the last frame from that frame's, rather than
// making them anew, and puts each in its batch as making it did: what
// decides its batch (its image, scissor rectangle, class, clip mask and
// whether it is an opaque core) is kept beside it. The batches are then the
// ones a whole build makes, joined the same, drawn with the same shaders:
// a frame built so draws the bytes a frame built whole does, on any GPU,
// whose drivers round the shaders of classes apart.
//
// An op replays when what its instances depend on beside itself is as it
// was: the builder's settings, the frame's size, atlases and text, and the
// clip it is in, at the same place. Ops whose instances depend on more are
// made anew: images and effects (their textures, backdrops and uniforms),
// ops painting with stops, whose instances hold where the frame's stops
// are, and ops in a clip with a mask, whose texture the builder keeps only
// while a frame asks for it (dropIdleMasks): replayed, they would not ask,
// and might draw with one let go of.
//
// TestReplayBuildsAsWhole and TestReplayLargeScenes build changing scenes
// both ways and require the same instances and batches; the renderers'
// partial-frame tests require the same pixels.

// instMeta is what put an instance in its batch (batchLast).
type instMeta struct {
	image, chroma, mask uintptr
	sc                  Scissor
	class               Class
	continuous, opaque  bool
}

// clipCtx is what an op's instances depend on of the clip they are in.
type clipCtx struct {
	rect    scene.Rect
	radii   [4]float32
	scissor Scissor
}

// opRecord is what a frame keeps of an op, to replay it in the next.
type opRecord struct {
	ok   bool // it replays, from where its clip was
	clip clipCtx
	// cores is how many opaque cores the frame had drawn before it.
	cores int32
}

// frameKey is what the instances of every op depend on beside the op.
type frameKey struct {
	classes, noClasses, opaque, noCull, generalFill, noClipSkip, clipSkip, noJoin, noFold bool
	noShadowSplit, noRingSplit, noCornerSplit, splitCorners, contClips, wide              bool
	generalClasses                                                                        uint32
	width, height                                                                         int
	mask, color                                                                           *scene.Atlas
	maskW, maskH, colorW, colorH                                                          int
	text                                                                                  scene.TextParams
}

// replay is what Build keeps of a frame to replay it in the next.
type replay struct {
	// recording says Build keeps what it built (a Differ is set), valid
	// that it may replay the last frame's ops in this one.
	recording, valid bool
	// last are the last frame's instances, meta what put them in their
	// batches, ops and opStart the records and first instances of its ops;
	// meta and ops are the frame's being built.
	last             []Instance
	meta, lastMeta   []instMeta
	ops, lastOps     []opRecord
	lastOpStart      []int32
	key              frameKey
	diffs, remembers uint64
	builtWithDiffer  bool
}

func (b *Builder) frameKey(s *scene.Scene) frameKey {
	k := frameKey{
		classes: b.Classes, noClasses: b.NoClasses, opaque: b.Opaque, noCull: b.NoCull, generalFill: b.GeneralFill,
		noClipSkip: b.NoClipSkip, clipSkip: b.ClipSkip, noJoin: b.NoJoin, noFold: b.NoFold,
		noShadowSplit: b.NoShadowSplit, noRingSplit: b.NoRingSplit, noCornerSplit: b.NoCornerSplit,
		splitCorners: b.cutCorners != nil, contClips: b.contClips, wide: b.Wide,
		generalClasses: b.GeneralClasses, width: s.Width, height: s.Height,
		mask: s.MaskAtlas, color: s.ColorAtlas, text: s.Text,
	}
	if a := s.MaskAtlas; a != nil {
		k.maskW, k.maskH = a.W, a.H
	}
	if a := s.ColorAtlas; a != nil {
		k.colorW, k.colorH = a.W, a.H
	}
	return k
}

// startReplay readies b to build s: what the last frame built becomes
// what it may replay, if the Differ compared s with that frame.
func (b *Builder) startReplay(s *scene.Scene) {
	rp := &b.rp
	rp.recording = b.Differ != nil && !b.NoReplay
	if !rp.recording {
		rp.valid, rp.builtWithDiffer = false, false
		b.Instances = b.Instances[:0]
		return
	}
	key := b.frameKey(s)
	diffs, remembers := b.Differ.Counts()
	// The Differ compares s with the scene remembered once this builder
	// built it last: remembered once since, and compared since.
	rp.valid = rp.builtWithDiffer && remembers == rp.remembers+1 && diffs > rp.diffs && key == rp.key &&
		(!b.Wide || b.Differ.Wide)
	rp.key, rp.diffs, rp.remembers, rp.builtWithDiffer = key, diffs, remembers, true
	rp.last, b.Instances = b.Instances, rp.last[:0]
	rp.lastMeta, rp.meta = rp.meta, rp.lastMeta[:0]
	rp.lastOps, rp.ops = rp.ops, rp.lastOps[:0]
	rp.lastOpStart = append(rp.lastOpStart[:0], b.OpStart...)
}

// replayable reports whether op's instances depend on nothing but it,
// the frame and its clip.
func replayable(op *scene.Op) bool {
	switch op.Kind {
	case scene.OpFill, scene.OpGlyphs:
		return !op.Paint.HasStops()
	case scene.OpShadow:
		return true
	}
	return false
}

// recordOp notes op i, about to be built within cur, for the next frame
// (its record, Build appended), and replays it from the last frame's,
// reporting whether it did.
func (b *Builder) recordOp(i int, op *scene.Op, cur *clip) bool {
	rp := &b.rp
	if !replayable(op) || cur.masked {
		return false
	}
	ctx := clipCtx{cur.rect, cur.radii, cur.scissor}
	rp.ops[i].ok, rp.ops[i].clip = true, ctx
	if !rp.valid {
		return false
	}
	last, ok := b.Differ.Unchanged(i)
	if !ok || last+1 >= len(rp.lastOps) || last+1 >= len(rp.lastOpStart) {
		return false
	}
	if r := &rp.lastOps[last]; !r.ok || r.clip != ctx {
		return false
	}
	// Its instances and what put them in their batches, copied whole, then
	// put in batches a run of alike ones at a time.
	lo, hi := int(rp.lastOpStart[last]), int(rp.lastOpStart[last+1])
	start := len(b.Instances)
	b.Instances = append(b.Instances, rp.last[lo:hi]...)
	for len(rp.meta) < start {
		rp.meta = append(rp.meta, instMeta{})
	}
	rp.meta = append(rp.meta[:start], rp.lastMeta[lo:hi]...)
	for k := lo; k < hi; {
		m := &rp.lastMeta[k]
		e := k + 1
		for e < hi && rp.lastMeta[e] == *m {
			e++
		}
		b.preparedMask, b.opaque, b.chroma = m.mask, m.opaque, m.chroma
		b.batchRun(start+k-lo, e-k, m.image, m.sc, m.class, m.continuous)
		k = e
	}
	b.opaque, b.chroma = false, 0
	b.OpaqueCores += int(rp.lastOps[last+1].cores - rp.lastOps[last].cores)
	b.Replayed++
	return true
}

// recordMeta notes what put the last instance in its batch.
func (b *Builder) recordMeta(m instMeta) {
	rp := &b.rp
	n := len(b.Instances) - 1
	for len(rp.meta) < n {
		// Instances of effects and holes, which never replay.
		rp.meta = append(rp.meta, instMeta{})
	}
	rp.meta = append(rp.meta[:n], m)
}

// endReplay notes, after the last op, how many opaque cores the frame drew.
func (b *Builder) endReplay() {
	if b.rp.recording {
		b.rp.ops = append(b.rp.ops, opRecord{cores: int32(b.OpaqueCores)})
	}
}
