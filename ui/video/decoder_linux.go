//go:build linux && !android && (amd64 || arm64 || loong64)

package video

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/egoist/mygo/internal/videobridge"
)

// On Linux, a pipeline of GStreamer decodes the packets: an appsrc they go
// into, with the stream's configuration record in its caps, a decodebin,
// which takes VA-API's decoders where they are installed and else those in
// software, and an appsink taking NV12, whose planes a goroutine copies
// out. GStreamer's decoders give their pictures in the order they show.

var (
	gstDecOnce sync.Once
	gstDecErr  error

	gstParseLaunch       func(desc string, err *uintptr) uintptr
	gstAppSrcPushBuffer  func(src, buf uintptr) int32
	gstAppSrcEndOfStream func(src uintptr) int32
	gstBufferNewAllocate func(alloc, size, params uintptr) uintptr
	gstBufferFill        func(buf, offset uintptr, src unsafe.Pointer, size uintptr) uintptr
)

// gstDecoderStart is the time of a pipeline's first packet: GStreamer has
// no times before 0, and a packet after the first may show before it.
const gstDecoderStart = time.Hour

func loadDecoder() error {
	if err := loadGStreamerReader(); err != nil {
		return err
	}
	gstDecOnce.Do(func() {
		defer func() {
			if v := recover(); v != nil {
				gstDecErr = fmt.Errorf("%w: %v", ErrUnsupported, v)
			}
		}()
		open := func(name string) uintptr {
			h, err := purego.Dlopen(name, purego.RTLD_NOW|purego.RTLD_GLOBAL)
			if err != nil {
				panic(err)
			}
			return h
		}
		gst, app := open("libgstreamer-1.0.so.0"), open("libgstapp-1.0.so.0")
		purego.RegisterLibFunc(&gstParseLaunch, gst, "gst_parse_launch")
		purego.RegisterLibFunc(&gstBufferNewAllocate, gst, "gst_buffer_new_allocate")
		purego.RegisterLibFunc(&gstBufferFill, gst, "gst_buffer_fill")
		purego.RegisterLibFunc(&gstAppSrcPushBuffer, app, "gst_app_src_push_buffer")
		purego.RegisterLibFunc(&gstAppSrcEndOfStream, app, "gst_app_src_end_of_stream")
	})
	return gstDecErr
}

func decoderSupported() error { return loadDecoder() }

// gstDecoder is a pipeline decoding one run of packets.
type gstDecoder struct {
	d                    *Decoder
	codec                Codec
	pipe, src, sink, bus uintptr
	// base is the PTS of the first packet, which the pipeline has at
	// gstDecoderStart.
	base    time.Duration
	started bool
	aborted atomic.Bool
	// pulled is closed as pull returns, with what stopped it in err.
	pulled chan struct{}
	err    error
}

func newPacketDecoder(c StreamConfig, d *Decoder) (packetDecoder, error) {
	if err := loadDecoder(); err != nil {
		return nil, err
	}
	caps := map[Codec]string{
		H264: "video/x-h264,stream-format=avc,alignment=au",
		HEVC: "video/x-h265,stream-format=hvc1,alignment=au",
		AV1:  "video/x-av1,stream-format=obu-stream,alignment=tu",
		VP9:  "video/x-vp9,alignment=super-frame",
	}[c.Codec]
	if c.Width > 0 && c.Height > 0 {
		caps += fmt.Sprintf(",width=%d,height=%d", c.Width, c.Height)
	}
	if c.Codec != VP9 {
		caps += fmt.Sprintf(",codec_data=(buffer)%x", c.Config)
	}
	var gerr uintptr
	g := &gstDecoder{d: d, codec: c.Codec, pulled: make(chan struct{})}
	g.pipe = gstParseLaunch(`appsrc name=src format=time block=true caps="`+caps+`" ! decodebin ! videoconvert ! video/x-raw,format=NV12 ! `+
		`appsink name=sink sync=false max-buffers=2 enable-last-sample=false`, &gerr)
	if gerr != 0 {
		text := goString(*(**byte)(cptr(gerr + 8)))
		gErrorFree(gerr)
		if g.pipe != 0 {
			gstObjectUnref(g.pipe)
		}
		return nil, fmt.Errorf("%w: GStreamer: %s (gst-plugins-base)", ErrUnsupported, text)
	}
	g.src, g.sink, g.bus = gstBinGetByName(g.pipe, "src"), gstBinGetByName(g.pipe, "sink"), gstElementGetBus(g.pipe)
	gstElementSetState(g.pipe, gstStatePlaying)
	go g.pull()
	return g, nil
}

// pull takes the pictures as the appsink has them, until the stream's end,
// an error or abort, and stops the pipeline, so that a push waiting for
// room returns. It alone stops it: GStreamer may hang when two threads do
// at once. While enough pictures wait for Next it takes none, and the
// pipeline, full, has decode wait.
func (g *gstDecoder) pull() {
	defer close(g.pulled)
	defer gstElementSetState(g.pipe, gstStateNull)
	noDecoder := ""
	for g.d.wait(0) && !g.aborted.Load() {
		if msg := gstBusTimedPopFiltered(g.bus, 0, gstMessageError|gstMessageElement); msg != 0 {
			if *(*uint32)(cptr(msg + gstMessageTypeOffset)) == gstMessageElement {
				if t := missingDecoder(msg); t != "" {
					noDecoder = t
				}
				gstMiniObjectUnref(msg)
				continue
			}
			var gerr, debug uintptr
			gstMessageParseError(msg, &gerr, &debug)
			text := "the system cannot decode the stream"
			if gerr != 0 {
				text = goString(*(**byte)(cptr(gerr + 8)))
				gErrorFree(gerr)
			}
			if debug != 0 {
				gFree(debug)
			}
			gstMiniObjectUnref(msg)
			g.err = errors.New("video: " + text)
			if noDecoder != "" {
				g.err = fmt.Errorf("video: GStreamer has no decoder of %s (%w)", noDecoder, errors.ErrUnsupported)
			}
			g.d.fail(g.err)
			return
		}
		s := gstAppSinkTryPullSample(g.sink, uint64(20*time.Millisecond))
		if s == 0 {
			if gstAppSinkIsEOS(g.sink) {
				return
			}
			continue
		}
		img, err := sampleImage(s, 0, 0)
		pts := samplePTS(s) - gstDecoderStart + g.base
		gstMiniObjectUnref(s)
		if err != nil {
			continue
		}
		m := img.Matrix
		if img.FullRange {
			m += FullRange
		}
		w, h := img.Width, img.Height
		surface := nv12Surface(img.Planes[0], img.Planes[1], img.Strides[0], img.Strides[1], m)
		g.d.put(&Picture{PTS: pts, Width: w, Height: h, pic: &videobridge.Picture{
			Surface: surface, W: w, H: h,
			RGBA: func(dst []byte) []byte { return surface.RGBA(dst, w, h) },
		}})
	}
}

func (g *gstDecoder) decode(p Packet) error {
	if !g.started {
		g.started, g.base = true, p.PTS
	}
	pts := p.PTS - g.base + gstDecoderStart
	if pts < 0 {
		return nil // over an hour before the first
	}
	buf := gstBufferNewAllocate(0, uintptr(len(p.Data)), 0)
	if buf == 0 {
		return errors.New("video: out of memory")
	}
	gstBufferFill(buf, 0, unsafe.Pointer(&p.Data[0]), uintptr(len(p.Data)))
	*(*uint64)(cptr(buf + gstBufferPTSOffset)) = uint64(pts)
	if ret := gstAppSrcPushBuffer(g.src, buf); ret < 0 && !g.aborted.Load() { // it takes the buffer
		<-g.pulled // what stopped the pipeline is there, or on its way
		if g.err != nil {
			return g.err
		}
		return fmt.Errorf("video: GStreamer took no packet (%d)", ret)
	}
	return nil
}

func (g *gstDecoder) flush() error {
	gstAppSrcEndOfStream(g.src)
	<-g.pulled
	return g.err
}

func (g *gstDecoder) abort() { g.aborted.Store(true) }

func (g *gstDecoder) close() {
	g.abort()
	<-g.pulled
	for _, o := range []uintptr{g.src, g.sink, g.bus, g.pipe} {
		gstObjectUnref(o)
	}
}
