//go:build darwin

package video

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"

	"github.com/egoist/mygo/internal/videobridge"
)

// On macOS and iOS, a VTDecompressionSession decodes the packets, in
// hardware where the Mac or the phone has a decoder of the codec, into
// CVPixelBuffers in NV12 on IOSurfaces, which Metal wraps without a copy.
// It decodes several packets at once, twice as fast as one by one, and
// gives H.264's and HEVC's pictures in decoding order, on threads of its
// own: the Decoder orders them.

var (
	decOnce sync.Once
	decErr  error

	cmFormatCreate     func(alloc uintptr, codec uint32, w, h int32, extensions objc.ID, out *uintptr) int32
	cmBlockCreate      func(structAlloc, mem, blockLen, blockAlloc, custom, offset, dataLen uintptr, flags uint32, out *uintptr) int32
	cmBlockReplace     func(src unsafe.Pointer, dst, offset, n uintptr) int32
	cmSampleCreate     func(alloc, data, format uintptr, samples, timings int, timing *cmSampleTiming, sizes int, size *uintptr, out *uintptr) int32
	vtSessionFinish    func(session uintptr) int32
	vtRegisterDecoder  func(codec uint32) // nil on systems without it
	cmExtensionAtoms   uintptr
	cvIOSurfacePropKey uintptr
)

// cmSampleTiming is CMSampleTimingInfo.
type cmSampleTiming struct{ Duration, PTS, DTS cmTime }

const (
	vtDecodeAsync = 1 << 0 // kVTDecodeFrame_EnableAsynchronousDecompression
	// The OSStatuses of a session that decodes no more, whose app went to
	// the background or whose decoder crashed, and of one that cannot be
	// made for now.
	vtInvalidSession  = -12903
	vtMalfunction     = -12911
	vtNotAvailableNow = -12913
	// vtInFlight is how many packets decode at once.
	vtInFlight = 8
)

func loadDecoder() error {
	if err := loadKeyframes(); err != nil {
		return err
	}
	decOnce.Do(func() {
		defer func() {
			if v := recover(); v != nil {
				decErr = errors.Join(ErrUnsupported, errors.New("video: VideoToolbox: "+toString(v)))
			}
		}()
		open := func(path string) uintptr {
			h, err := purego.Dlopen(path, purego.RTLD_GLOBAL|purego.RTLD_NOW)
			if err != nil {
				panic(err)
			}
			return h
		}
		cm := open("/System/Library/Frameworks/CoreMedia.framework/CoreMedia")
		cv := open("/System/Library/Frameworks/CoreVideo.framework/CoreVideo")
		vt := open("/System/Library/Frameworks/VideoToolbox.framework/VideoToolbox")
		purego.RegisterLibFunc(&cmFormatCreate, cm, "CMVideoFormatDescriptionCreate")
		purego.RegisterLibFunc(&cmBlockCreate, cm, "CMBlockBufferCreateWithMemoryBlock")
		purego.RegisterLibFunc(&cmBlockReplace, cm, "CMBlockBufferReplaceDataBytes")
		purego.RegisterLibFunc(&cmSampleCreate, cm, "CMSampleBufferCreateReady")
		purego.RegisterLibFunc(&vtSessionFinish, vt, "VTDecompressionSessionFinishDelayedFrames")
		if fn, err := purego.Dlsym(vt, "VTRegisterSupplementalVideoDecoderIfAvailable"); err == nil {
			purego.RegisterFunc(&vtRegisterDecoder, fn)
		}
		constant := func(lib uintptr, name string) uintptr {
			p, err := purego.Dlsym(lib, name)
			if err != nil {
				panic(err)
			}
			return *(*uintptr)(cptr(p))
		}
		cmExtensionAtoms = constant(cm, "kCMFormatDescriptionExtension_SampleDescriptionExtensionAtoms")
		cvIOSurfacePropKey = constant(cv, "kCVPixelBufferIOSurfacePropertiesKey")
	})
	return decErr
}

func decoderSupported() error { return loadDecoder() }

// vtDecoder is a VTDecompressionSession.
// vtSoftware has sessions decode in software: for tests in virtual
// machines, whose hardware decoders fail at a sound packet now and then.
var vtSoftware bool

// A vtPacket is one a session decodes.
type vtPacket struct {
	pts time.Duration
	key bool
	// answered says that its picture, or why there is none, came.
	answered bool
}

type vtDecoder struct {
	d               *Decoder
	format, session uintptr
	forget          func()

	mu   sync.Mutex
	cond sync.Cond
	// inFlight are the packets decoding, by the number each was given,
	// until the Decoder has their pictures.
	inFlight map[uintptr]vtPacket
	next     uintptr
	lost     bool
	// failed says that a packet failed, after which a decoder in software
	// decodes nothing, not even a keyframe.
	failed  bool
	aborted bool
	closed  bool
}

func newPacketDecoder(c StreamConfig, d *Decoder) (packetDecoder, error) {
	if err := loadDecoder(); err != nil {
		return nil, err
	}
	defer pooled()()
	fourCC := uint32(c.Codec[0])<<24 | uint32(c.Codec[1])<<16 | uint32(c.Codec[2])<<8 | uint32(c.Codec[3])
	if c.Codec == VP9 && vtRegisterDecoder != nil {
		vtRegisterDecoder(fourCC) // apps ask for it
	}
	atom := map[Codec]string{H264: "avcC", HEVC: "hvcC", AV1: "av1C", VP9: "vpcC"}[c.Codec]
	data := send(class("NSData"), "dataWithBytes:length:", unsafe.Pointer(&c.Config[0]), uint(len(c.Config)))
	atoms := send(class("NSDictionary"), "dictionaryWithObject:forKey:", data, nsString(atom))
	extensions := send(class("NSDictionary"), "dictionaryWithObject:forKey:", atoms, objc.ID(cmExtensionAtoms))
	v := &vtDecoder{d: d, inFlight: map[uintptr]vtPacket{}}
	v.cond.L = &v.mu
	if st := cmFormatCreate(0, fourCC, int32(c.Width), int32(c.Height), extensions, &v.format); st != 0 {
		return nil, vtError(st)
	}
	attrs := send(class("NSDictionary"), "dictionaryWithObjects:forKeys:count:",
		unsafe.Pointer(&[3]objc.ID{
			send(class("NSNumber"), "numberWithUnsignedInt:", uint32(pixelFormat420v)),
			send(class("NSNumber"), "numberWithBool:", true),
			send(class("NSDictionary"), "dictionary"),
		}),
		unsafe.Pointer(&[3]uintptr{cvPixelFormatKey, cvMetalCompatibilityKey, cvIOSurfacePropKey}), uint(3))
	var spec uintptr
	if vtSoftware {
		spec = uintptr(send(class("NSDictionary"), "dictionaryWithObject:forKey:",
			send(class("NSNumber"), "numberWithBool:", false), nsString("EnableHardwareAcceleratedVideoDecoder")))
	}
	record, forget := vtRoute(v.output)
	if st := vtSessionCreate(0, v.format, spec, uintptr(attrs), record, &v.session); st != 0 {
		forget()
		cfRelease(v.format)
		if st == vtInvalidSession || st == vtNotAvailableNow {
			return nil, errSessionLost
		}
		return nil, fmt.Errorf("video: the system has no decoder of the %s stream (%w, %d)", c.Codec, errors.ErrUnsupported, st)
	}
	v.forget = forget
	return v, nil
}

// output takes the picture of the packet of a number, on a thread of
// VideoToolbox's.
func (v *vtDecoder) output(n uintptr, status int32, image uintptr) {
	v.mu.Lock()
	p, ok := v.inFlight[n]
	first := ok && !p.answered
	if first {
		p.answered = true
		v.inFlight[n] = p
	}
	v.failed = v.failed || status != 0
	gone := status == vtInvalidSession || status == vtMalfunction
	if gone {
		v.lost = true
		v.cond.Broadcast()
	}
	drop := gone || v.closed
	v.mu.Unlock()
	if !first {
		return
	}
	defer func() {
		v.mu.Lock()
		defer v.mu.Unlock()
		delete(v.inFlight, n)
		v.cond.Broadcast()
	}()
	switch {
	case drop:
	case status != 0:
		v.d.lost(p.key, vtError(status))
	case image != 0:
		if pic := bufferPicture(image); pic != nil {
			pic.PTS = p.pts
			v.d.put(pic)
		}
	}
}

func (v *vtDecoder) decode(p Packet) error {
	most := vtInFlight - 1
	if p.Key {
		most = 0 // a keyframe needs to know whether those before it failed
	}
	v.mu.Lock()
	for len(v.inFlight) > most && !v.aborted && !v.lost && !(v.failed && p.Key) {
		v.cond.Wait()
	}
	if v.lost || v.aborted || v.failed && p.Key {
		v.mu.Unlock()
		return errSessionLost
	}
	v.next++
	id := v.next
	v.inFlight[id] = vtPacket{pts: p.PTS, key: p.Key}
	v.mu.Unlock()

	st := v.submit(p, id)
	if st == 0 {
		return nil
	}
	// Refused, with or without a call of output.
	v.output(id, st, 0)
	if st == vtInvalidSession || st == vtMalfunction {
		return errSessionLost
	}
	return nil
}

// submit gives the session a packet by the number id.
func (v *vtDecoder) submit(p Packet, id uintptr) int32 {
	var block, sample uintptr
	n := uintptr(len(p.Data))
	if st := cmBlockCreate(0, 0, n, 0, 0, 0, n, 1, &block); st != 0 { // kCMBlockBufferAssureMemoryNowFlag
		return st
	}
	defer cfRelease(block)
	if st := cmBlockReplace(unsafe.Pointer(&p.Data[0]), block, 0, n); st != 0 {
		return st
	}
	timing := cmSampleTiming{PTS: cmTimeOf(p.PTS)}
	if st := cmSampleCreate(0, block, v.format, 1, 1, &timing, 1, &n, &sample); st != 0 {
		return st
	}
	defer cfRelease(sample)
	var info uint32
	return vtSessionDecode(v.session, sample, vtDecodeAsync, id, &info)
}

func (v *vtDecoder) flush() error {
	if vtSessionFinish(v.session) != 0 {
		// It failed so that it may never answer the packets in flight.
		return errSessionLost
	}
	// VTDecompressionSessionWaitForAsynchronousFrames would wait too, but
	// abort could not end it, were the system to never answer.
	v.mu.Lock()
	defer v.mu.Unlock()
	for len(v.inFlight) > 0 && !v.aborted && !v.lost {
		v.cond.Wait()
	}
	if v.lost {
		return errSessionLost
	}
	return nil
}

func (v *vtDecoder) abort() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.aborted = true
	v.cond.Broadcast()
}

func (v *vtDecoder) close() {
	v.mu.Lock()
	v.closed = true
	failed := v.failed
	v.mu.Unlock()
	free := func() {
		vtSessionInvalidate(v.session)
		v.forget()
		cfRelease(v.session)
		cfRelease(v.format)
	}
	if failed {
		// Invalidating a session that failed may never return: seen of
		// the hardware's decoder in a virtual machine.
		go free()
		return
	}
	free()
}

// bufferPicture is the picture of a pixel buffer a decoder gave, which it
// retains; nil for one that renderers do not take.
func bufferPicture(buf uintptr) *Picture {
	s, w, h := pixelBufferSurface(buf)
	if s == nil || cvBufferRetain(buf) == 0 {
		return nil
	}
	// The collector does not see how much memory a buffer has: Release
	// gives back one that no bitmap took, and otherwise it goes as the
	// surface does, once no renderer refers to it.
	cleanup := runtime.AddCleanup(s, func(b uintptr) { cvBufferRelease(b) }, buf)
	var mu sync.Mutex
	var shown, released bool
	pic := &videobridge.Picture{
		Surface: s, W: w, H: h,
		RGBA: func(dst []byte) []byte { return pixelBufferPixels(s, dst, w, h) },
		Show: func() bool {
			mu.Lock()
			defer mu.Unlock()
			shown = shown || !released
			return shown
		},
	}
	return &Picture{Width: w, Height: h, pic: pic, release: func() {
		mu.Lock()
		defer mu.Unlock()
		if !shown && !released {
			cleanup.Stop()
			s.Native = 0
			cvBufferRelease(buf)
		}
		released = true
	}}
}
