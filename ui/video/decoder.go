package video

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"sync"
	"time"

	"github.com/egoist/mygo/internal/videobridge"
	"github.com/egoist/mygo/ui"
)

// A Codec names how a stream of video is compressed, as MP4 names it.
type Codec string

const (
	H264 Codec = "avc1"
	HEVC Codec = "hvc1"
	AV1  Codec = "av01"
	VP9  Codec = "vp09"
)

// A PacketFormat is how the packets of H.264 and HEVC separate their NAL
// units. Those of AV1 and VP9 have one format, whatever it says.
type PacketFormat uint8

const (
	// LengthPrefixed has each NAL unit after its length, as MP4 and
	// Matroska store them, with the parameter sets in
	// StreamConfig.Config.
	LengthPrefixed PacketFormat = iota
	// AnnexB has each NAL unit after a start code, as MPEG-TS, RTP
	// (WebRTC, RTSP) and encoders give them, with the parameter sets in
	// the packets of keyframes. The parameter sets may change along the
	// stream, and with them the size of its pictures.
	AnnexB
)

// A StreamConfig describes a stream of video for NewDecoder.
type StreamConfig struct {
	Codec Codec
	// Config is the stream's configuration record, as MP4 and Matroska
	// store it: avcC for H.264, hvcC for HEVC, av1C for AV1. For AnnexB
	// it is the parameter sets known before the first packet, in Annex B
	// too, or nil. VP9 needs none.
	Config []byte
	Format PacketFormat
	// Width and Height are the size of AV1's pictures in pixels. Streams
	// of the other codecs say it themselves.
	Width, Height int
}

// A Packet is one compressed picture of a stream.
type Packet struct {
	// Data is the packet's bytes, with the NAL units of H.264 and HEVC
	// as StreamConfig.Format says, or the OBUs of an AV1 temporal unit.
	// Decode does not keep them.
	Data []byte
	// PTS is when the picture shows, on whatever clock the app has.
	PTS time.Duration
	// Key reports a picture that decoding may start from. AV1's need it;
	// those of the other codecs may leave it out, but for H.264's that
	// start with no IDR picture, as an open GOP's.
	Key bool
}

// A Decoder decodes a stream of video packet by packet, for an app that
// gets packets rather than a file or a URL: a call, a remote desktop, a
// camera, a container the system does not read. It decodes with the
// system's decoder, in hardware where it can, and gives each picture
// where the decoder left it, for Bitmap.UpdatePicture to show without a
// copy where the system allows it.
//
// One goroutine gives it packets, in decoding order, with Decode, then
// Flush. Another takes the pictures with Next, in the order they show,
// however the stream orders its packets. Decode waits while pictures wait
// to be taken, so one goroutine doing both would wait for itself.
//
// A packet damaged or lost costs the pictures that need it: the decoder
// gives those it can, and all of them again from the next keyframe.
//
// It decodes with VideoToolbox on macOS and iOS and with GStreamer on
// Linux. Elsewhere NewDecoder returns an error wrapping ErrUnsupported.
type Decoder struct {
	cfg        StreamConfig
	sets       *paramSets // of AnnexB
	lengthSize int        // of LengthPrefixed's H.264 and HEVC

	// feeding is held while a packet, Flush or Close uses the system's
	// decoder. What follows it is under it.
	feeding sync.Mutex
	// record is what sys was made for; renew asks for another at the
	// next keyframe, and waitKey passes over packets until one.
	record  []byte
	renew   bool
	waitKey bool
	flushed bool
	skipped bool // a packet came before any keyframe

	mu   sync.Mutex
	cond sync.Cond
	sys  packetDecoder // set under feeding too
	// held are pictures decoded, in the order they show, that one still
	// to come may show before: at most reorder of them. ready are those
	// for Next.
	held, ready []*Picture
	reorder     int
	last        time.Duration // the PTS of the last picture made ready
	any         bool          // one was
	decoded     bool          // the system's decoder gave a picture
	done        bool
	closed      bool
	err         error
}

// packetDecoder is a system's decoder of one run of packets, with one
// configuration, made by newPacketDecoder. It gives its Decoder pictures
// from goroutines or threads of its own (put), and what stops it (fail).
type packetDecoder interface {
	// decode takes a packet whose NAL units come after lengths. It may
	// wait for room, until abort. It returns errSessionLost for a packet
	// it did not take, as only another decoder decodes on.
	decode(Packet) error
	// flush has it give every picture it holds, and returns once it did,
	// or once aborted.
	flush() error
	// abort has a decode or a flush that waits return, and those after
	// it: called from any goroutine.
	abort()
	// close frees it. No picture comes after.
	close()
}

// errSessionLost reports a system's decoder that decodes no more, though
// the stream goes on: iOS takes the hardware from an app in the
// background, and VideoToolbox's decoders in software fail for good at a
// damaged packet. Another goes on from the next keyframe.
var errSessionLost = errors.New("video: the system's decoder stopped")

// decodedAhead is how many pictures wait for Next before Decode waits.
const decodedAhead = 4

// NewDecoder makes a decoder of a stream. A system without a decoder of
// the stream's codec gives an error wrapping errors.ErrUnsupported: from
// NewDecoder, or, where only the stream's packets tell, from Decode, Next
// or Flush.
func NewDecoder(c StreamConfig) (*Decoder, error) {
	c.Config = slices.Clone(c.Config)
	d := &Decoder{cfg: c, waitKey: true, lengthSize: 4}
	d.cond.L = &d.mu
	switch c.Codec {
	case H264, HEVC:
		if c.Format == AnnexB {
			d.sets = &paramSets{codec: c.Codec}
			d.sets.packet(c.Config)
			if d.record = d.sets.record(); d.record == nil {
				// The first keyframe has them.
				return d, decoderSupported()
			}
			break
		}
		_, n, ok := parseRecord(c.Codec, c.Config)
		if !ok {
			return nil, fmt.Errorf("video: StreamConfig.Config is no configuration record of %s", c.Codec)
		}
		d.lengthSize, d.record = n, c.Config
	case AV1:
		if len(c.Config) < 4 || c.Config[0] != 0x81 {
			return nil, errors.New("video: StreamConfig.Config is no configuration record of av01")
		}
		d.record = c.Config
	case VP9:
		return d, decoderSupported()
	default:
		return nil, fmt.Errorf("video: no decoder of %q (%w)", string(c.Codec), errors.ErrUnsupported)
	}
	if err := d.start(); err != nil {
		return nil, err
	}
	return d, nil
}

// start makes the system's decoder for d.record, after having the one
// before it give all it holds.
func (d *Decoder) start() error {
	if err := d.stop(); err != nil {
		return err
	}
	c := d.cfg
	c.Config, c.Format = d.record, LengthPrefixed
	reorder := 0
	if c.Codec == H264 || c.Codec == HEVC {
		info, _, ok := parseRecord(c.Codec, c.Config)
		if !ok {
			return fmt.Errorf("video: the parameter sets of the %s stream do not parse", c.Codec)
		}
		reorder, c.Width, c.Height = info.reorder, info.w, info.h
	}
	d.mu.Lock()
	d.reorder = reorder
	d.mu.Unlock()
	sys, err := newPacketDecoder(c, d)
	if err != nil {
		return err
	}
	d.mu.Lock()
	d.sys = sys
	closed := d.closed
	d.mu.Unlock()
	if closed {
		return ErrClosed // fed frees it
	}
	d.renew = false
	return nil
}

// stop has the system's decoder give what it holds, and frees it.
func (d *Decoder) stop() error {
	sys := d.sys
	if sys == nil {
		return nil
	}
	err := sys.flush()
	d.mu.Lock()
	d.giveHeld(0)
	d.sys = nil
	d.mu.Unlock()
	sys.close()
	if errors.Is(err, errSessionLost) {
		return nil
	}
	return err
}

// Decode decodes a packet. Packets come in decoding order; those before
// the first keyframe are passed over. It waits while pictures wait for
// Next, and returns the error that stopped the decoder, if one did.
func (d *Decoder) Decode(p Packet) error {
	d.feeding.Lock()
	defer d.fed()
	if err := d.state(); err != nil {
		return err
	}
	if d.flushed {
		return errors.New("video: Decode after Flush")
	}
	switch {
	case d.sets != nil:
		data, key, changed := d.sets.packet(p.Data)
		p.Data, p.Key = data, p.Key || key
		if changed {
			if r := d.sets.record(); r != nil && !slices.Equal(r, d.record) {
				d.record, d.renew = r, true
			}
		}
	case d.cfg.Codec == VP9:
		if r, w, h := vpcC(p.Data); r != nil {
			p.Key = true
			if w != d.cfg.Width || h != d.cfg.Height || !slices.Equal(r, d.record) {
				d.cfg.Width, d.cfg.Height, d.record, d.renew = w, h, r, true
			}
		}
	case d.cfg.Codec == H264 || d.cfg.Codec == HEVC:
		eachLengthPrefixed(p.Data, d.lengthSize, func(nal []byte) {
			p.Key = p.Key || isKeyNAL(d.cfg.Codec, nalType(d.cfg.Codec, nal))
		})
	}
	if len(p.Data) == 0 {
		return nil
	}
	if p.Key && d.record != nil {
		if d.renew || d.sys == nil {
			if err := d.start(); err != nil {
				return d.lose(err)
			}
		}
		d.waitKey = false
	}
	if d.waitKey || d.sys == nil {
		d.skipped = true
		return nil
	}
	if !d.wait(0) {
		return d.state()
	}
	err := d.sys.decode(p)
	if errors.Is(err, errSessionLost) && p.Key {
		if err = d.start(); err == nil {
			err = d.sys.decode(p)
		}
	}
	if err != nil {
		return d.lose(err)
	}
	return d.state()
}

// lose has another decoder go on from the next keyframe after
// errSessionLost, and fails with any other error.
func (d *Decoder) lose(err error) error {
	if errors.Is(err, errSessionLost) {
		d.renew, d.waitKey = true, true
		return d.state()
	}
	return d.fail(err)
}

// Flush tells that no more packets come: Next gives the pictures left,
// then io.EOF. It waits as Decode does. To seek, or to go on after it,
// make another Decoder and give it packets from a keyframe.
func (d *Decoder) Flush() error {
	d.feeding.Lock()
	defer d.fed()
	if err := d.state(); err != nil {
		return err
	}
	if d.flushed {
		return nil
	}
	d.flushed = true
	if err := d.stop(); err != nil {
		return d.fail(err)
	}
	if err := d.state(); err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.decoded && d.skipped {
		d.err = errors.New("video: the stream has no keyframe to decode from")
	}
	d.done = true
	d.cond.Broadcast()
	return d.err
}

// Next returns the next picture, in the order they show, waiting for it.
// After Flush it returns io.EOF once there is none left, and otherwise
// the error that stopped the decoder. Release the picture when done.
func (d *Decoder) Next() (*Picture, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for {
		switch {
		case d.closed:
			return nil, ErrClosed
		case len(d.ready) > 0:
			p := d.ready[0]
			d.ready = slices.Delete(d.ready, 0, 1)
			d.cond.Broadcast()
			return p, nil
		case d.err != nil:
			return nil, d.err
		case d.done:
			return nil, io.EOF
		}
		d.cond.Wait()
	}
}

// Close stops the decoder and frees what it holds. A Decode, a Flush or a
// Next that waits returns ErrClosed. Pictures that Next returned stay as
// they are. It may be called from any goroutine, and does not wait for a
// Decode or a Flush that the system holds up.
func (d *Decoder) Close() error {
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return nil
	}
	d.closed = true
	sys := d.sys
	for _, p := range append(d.held, d.ready...) {
		p.Release()
	}
	d.held, d.ready = nil, nil
	d.cond.Broadcast()
	d.mu.Unlock()
	if sys != nil {
		sys.abort()
	}
	d.free()
	return nil
}

// fed ends a Decode or a Flush, and frees the system's decoder if Close
// left it to them.
func (d *Decoder) fed() {
	d.feeding.Unlock()
	if errors.Is(d.state(), ErrClosed) {
		d.free()
	}
}

// free frees the system's decoder once closed, unless a Decode or a Flush
// uses it, which does as it ends.
func (d *Decoder) free() {
	if !d.feeding.TryLock() {
		return
	}
	defer d.feeding.Unlock()
	d.mu.Lock()
	sys := d.sys
	d.sys = nil
	d.mu.Unlock()
	if sys != nil {
		sys.close()
	}
}

// state is why the decoder takes no more, if it does not.
func (d *Decoder) state() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return ErrClosed
	}
	return d.err
}

// fail stops the decoder with an error, unless one did already, and
// returns what stopped it.
func (d *Decoder) fail(err error) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return ErrClosed
	}
	if d.err == nil {
		d.err = err
		d.cond.Broadcast()
	}
	return d.err
}

// wait waits until fewer than decodedAhead pictures, and extra more, wait
// for Next; false says that the decoder closed or failed.
func (d *Decoder) wait(extra int) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	for !d.closed && d.err == nil && len(d.ready) >= decodedAhead+extra {
		d.cond.Wait()
	}
	return !d.closed && d.err == nil
}

// put takes a picture from the system's decoder.
func (d *Decoder) put(p *Picture) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed || d.err != nil {
		p.Release()
		return
	}
	d.decoded = true
	i := len(d.held)
	for i > 0 && d.held[i-1].PTS > p.PTS {
		i--
	}
	d.held = slices.Insert(d.held, i, p)
	d.giveHeld(d.reorder)
	d.cond.Broadcast()
}

// lost takes a packet the system's decoder gave no picture of. One is
// passed over, but for the keyframe a stream starts with, which no
// picture came before: the system does not decode such a stream.
func (d *Decoder) lost(key bool, err error) {
	d.mu.Lock()
	first := key && !d.decoded
	d.mu.Unlock()
	if first {
		d.fail(err)
	}
}

// giveHeld makes the first pictures held ready for Next, but for the last
// n, under mu.
func (d *Decoder) giveHeld(n int) {
	for len(d.held) > n {
		p := d.held[0]
		d.held = slices.Delete(d.held, 0, 1)
		if d.any && p.PTS < d.last {
			// One that shows after it went already: the stream holds more
			// back than it says.
			d.reorder = min(d.reorder+1, 16)
			n = min(n+1, d.reorder)
			p.Release()
			continue
		}
		d.any, d.last = true, p.PTS
		d.ready = append(d.ready, p)
	}
}

// A Picture is a decoded picture, where the system's decoder left it.
type Picture struct {
	// PTS is its packet's.
	PTS time.Duration
	// Width and Height are its size in pixels.
	Width, Height int

	pic     *videobridge.Picture
	release func()
}

// VideoPicture is the picture for Bitmap.UpdatePicture to show, or for a
// ui.VideoEngine to return from Frame.
func (p *Picture) VideoPicture() ui.VideoPicture {
	return videobridge.New(p.pic).(ui.VideoPicture)
}

// Release gives the picture's memory back to the decoder, which has few:
// call it once done with the picture, shown or not. A bitmap showing it
// goes on showing it; one that does not yet, no longer can.
func (p *Picture) Release() {
	if p.release != nil {
		p.release()
	}
}
