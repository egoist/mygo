//go:build darwin && !ios

package audiocapture

import (
	"errors"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo/internal/audioroute"
)

// Adapted from Alma's MIT-licensed VoiceProcessingIO patch (see NOTICE.md).
// VPIO is duplex: send the audio mixer's playback through its render bus so
// the unit has the reference it needs to remove playback from the input.
const (
	vpioRate                       = 48000
	vpioMaxFrames                  = 4096
	vpioBusOutput           uint32 = 0
	vpioBusInput            uint32 = 1
	auScopeGlobal           uint32 = 0
	auScopeInput            uint32 = 1
	auScopeOutput           uint32 = 2
	auStreamFormat          uint32 = 8
	auMaximumFramesPerSlice uint32 = 14
	auSetRenderCallback     uint32 = 23
	auEnableIO              uint32 = 2003
	auSetInputCallback      uint32 = 2005
	auBypassVoiceProcessing uint32 = 2100
	auEnableAGC             uint32 = 2101
	auDuckingConfigProperty uint32 = 2108
	auOutputIsSilence       uint32 = 1 << 4
)

type audioComponentDescription struct {
	componentType, componentSubType, componentManufacturer, componentFlags, componentFlagsMask uint32
}
type vpioBuffer struct {
	channels, size uint32
	data           unsafe.Pointer
}
type vpioBufferList struct {
	count uint32
	buf   vpioBuffer // input uses one interleaved buffer
}
type auRenderCallback struct{ proc, refCon uintptr }
type auDuckingConfig struct {
	advanced bool
	_        [3]byte
	level    uint32
}

var (
	vpioOnce                      sync.Once
	vpioErr                       error
	audioComponentFindNext        func(c uintptr, desc *audioComponentDescription) uintptr
	audioComponentInstanceNew     func(c uintptr, out *uintptr) int32
	audioComponentInstanceDispose func(u uintptr) int32
	audioUnitSetProperty          func(u uintptr, id, scope, element uint32, data unsafe.Pointer, size uint32) int32
	audioUnitInitialize           func(u uintptr) int32
	audioUnitUninitialize         func(u uintptr) int32
	audioOutputUnitStart          func(u uintptr) int32
	audioOutputUnitStop           func(u uintptr) int32
	audioUnitRender               func(u uintptr, flags *uint32, ts unsafe.Pointer, bus, frames uint32, data *vpioBufferList) int32
	vpioInputCB, vpioOutputCB     uintptr
	vpioNext                      atomic.Uintptr
	vpioStreams                   sync.Map // handle -> *vpioCapture
)

type vpioCapture struct {
	*aqCaptureStream     // reuse the native-callback ring and interruptible Read
	unit                 uintptr
	initialized, started bool
	route                *audioroute.Route
	output               atomic.Pointer[vpioOutput]
	buf                  []float32
	list                 vpioBufferList
	processing           Processing
	done                 chan struct{}
}

func loadVPIO() error {
	vpioOnce.Do(func() {
		lib, err := purego.Dlopen("/System/Library/Frameworks/AudioToolbox.framework/AudioToolbox", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			vpioErr = err
			return
		}
		purego.RegisterLibFunc(&audioComponentFindNext, lib, "AudioComponentFindNext")
		purego.RegisterLibFunc(&audioComponentInstanceNew, lib, "AudioComponentInstanceNew")
		purego.RegisterLibFunc(&audioComponentInstanceDispose, lib, "AudioComponentInstanceDispose")
		purego.RegisterLibFunc(&audioUnitSetProperty, lib, "AudioUnitSetProperty")
		purego.RegisterLibFunc(&audioUnitInitialize, lib, "AudioUnitInitialize")
		purego.RegisterLibFunc(&audioUnitUninitialize, lib, "AudioUnitUninitialize")
		purego.RegisterLibFunc(&audioOutputUnitStart, lib, "AudioOutputUnitStart")
		purego.RegisterLibFunc(&audioOutputUnitStop, lib, "AudioOutputUnitStop")
		purego.RegisterLibFunc(&audioUnitRender, lib, "AudioUnitRender")
		vpioInputCB = purego.NewCallback(onVPIOInput)
		vpioOutputCB = purego.NewCallback(onVPIOOutput)
	})
	return vpioErr
}

func onVPIOInput(ref uintptr, flags *uint32, ts unsafe.Pointer, _ uint32, frames uint32, _ unsafe.Pointer) int32 {
	v, ok := vpioStreams.Load(ref)
	if !ok {
		return 0
	}
	s := v.(*vpioCapture)
	if s.stopping.Load() || frames == 0 {
		return 0
	}
	if int(frames) > len(s.buf) {
		s.fail(errors.New("audiocapture: VoiceProcessingIO exceeded maximum frames"))
		return -50
	}
	s.list = vpioBufferList{count: 1, buf: vpioBuffer{channels: 1, size: frames * 4, data: unsafe.Pointer(&s.buf[0])}}
	if st := audioUnitRender(s.unit, flags, ts, vpioBusInput, frames, &s.list); st != 0 {
		if !s.stopping.Load() {
			s.fail(darwinOSStatusError("AudioUnitRender", st))
		}
		return st
	}
	b := s.list.buf
	if b.data != nil && b.size <= frames*4 {
		s.ring.Write(unsafe.Slice((*float32)(b.data), int(b.size/4)))
		select {
		case s.readyCh <- struct{}{}:
		default:
		}
	}
	return 0
}

func onVPIOOutput(ref uintptr, flags *uint32, _ unsafe.Pointer, _ uint32, _ uint32, data *vpioBufferList) int32 {
	if data == nil || data.count == 0 {
		return 0
	}
	v, ok := vpioStreams.Load(ref)
	var out *vpioOutput
	if ok {
		out = v.(*vpioCapture).output.Load()
	}
	if out != nil && data.count == 1 && data.buf.data != nil {
		b := unsafe.Slice((*float32)(data.buf.data), int(data.buf.size/4))
		n := out.ring.Read(b)
		clear(b[n:])
		select {
		case out.space <- struct{}{}:
		default:
		}
		if n != 0 {
			return 0
		}
	} else {
		for _, b := range unsafe.Slice(&data.buf, data.count) {
			if b.data != nil {
				clear(unsafe.Slice((*byte)(b.data), b.size))
			}
		}
	}
	if flags != nil {
		*flags |= auOutputIsSilence
	}
	return 0
}

func openVoiceProcessingIO(req StreamRequest) (*vpioCapture, error) {
	if err := loadVPIO(); err != nil {
		return nil, err
	}
	component := audioComponentFindNext(0, &audioComponentDescription{componentType: 0x61756f75, componentSubType: 0x7670696f, componentManufacturer: 0x6170706c})
	if component == 0 {
		return nil, errors.ErrUnsupported
	}
	s := &vpioCapture{
		aqCaptureStream: &aqCaptureStream{
			handle: vpioNext.Add(1), format: Format{SampleRate: vpioRate, Channels: 1},
			ring: NewRingBuffer(vpioRate), readyCh: make(chan struct{}, 1),
			closedCh: make(chan struct{}), errCh: make(chan struct{}),
		},
		buf: make([]float32, vpioMaxFrames), done: make(chan struct{}),
	}
	if st := audioComponentInstanceNew(component, &s.unit); st != 0 || s.unit == 0 {
		s.Close()
		return nil, darwinOSStatusError("AudioComponentInstanceNew(VoiceProcessingIO)", st)
	}
	fail := func(what string, st int32) (*vpioCapture, error) {
		s.Close()
		return nil, darwinOSStatusError("VoiceProcessingIO "+what, st)
	}
	set := func(id, scope, bus uint32, p unsafe.Pointer, size uintptr) int32 {
		return audioUnitSetProperty(s.unit, id, scope, bus, p, uint32(size))
	}
	one, zero := uint32(1), uint32(0)
	if st := set(auEnableIO, auScopeInput, vpioBusInput, unsafe.Pointer(&one), 4); st != 0 {
		return fail("EnableIO(input)", st)
	}
	if st := set(auEnableIO, auScopeOutput, vpioBusOutput, unsafe.Pointer(&one), 4); st != 0 {
		return fail("EnableIO(output)", st)
	}
	format := func(ch uint32) audioStreamBasicDescription {
		return audioStreamBasicDescription{sampleRate: vpioRate, formatID: kAudioFormatLinearPCM, formatFlags: kAudioFormatFlagIsFloat | kAudioFormatFlagIsPacked, bytesPerPacket: ch * 4, framesPerPacket: 1, bytesPerFrame: ch * 4, channelsPerFrame: ch, bitsPerChannel: 32}
	}
	input, output := format(1), format(2)
	if st := set(auStreamFormat, auScopeOutput, vpioBusInput, unsafe.Pointer(&input), unsafe.Sizeof(input)); st != 0 {
		return fail("StreamFormat(input)", st)
	}
	if st := set(auStreamFormat, auScopeInput, vpioBusOutput, unsafe.Pointer(&output), unsafe.Sizeof(output)); st != 0 {
		return fail("StreamFormat(output)", st)
	}
	maxFrames := uint32(vpioMaxFrames)
	if st := set(auMaximumFramesPerSlice, auScopeGlobal, 0, unsafe.Pointer(&maxFrames), 4); st != 0 {
		return fail("MaximumFramesPerSlice", st)
	}
	vpioStreams.Store(s.handle, s)
	icb, ocb := auRenderCallback{vpioInputCB, s.handle}, auRenderCallback{vpioOutputCB, s.handle}
	if st := set(auSetInputCallback, auScopeGlobal, vpioBusInput, unsafe.Pointer(&icb), unsafe.Sizeof(icb)); st != 0 {
		return fail("SetInputCallback", st)
	}
	if st := set(auSetRenderCallback, auScopeInput, vpioBusOutput, unsafe.Pointer(&ocb), unsafe.Sizeof(ocb)); st != 0 {
		return fail("SetRenderCallback", st)
	}
	if st := set(auBypassVoiceProcessing, auScopeGlobal, vpioBusInput, unsafe.Pointer(&zero), 4); st != 0 {
		return fail("BypassVoiceProcessing", st)
	}
	agc := set(auEnableAGC, auScopeGlobal, vpioBusInput, unsafe.Pointer(&one), 4) == 0
	// macOS 14+: minimize ducking of other apps, optional on older systems.
	duck := auDuckingConfig{level: 10}
	set(auDuckingConfigProperty, auScopeGlobal, 0, unsafe.Pointer(&duck), unsafe.Sizeof(duck))
	if st := audioUnitInitialize(s.unit); st != 0 {
		return fail("Initialize", st)
	}
	s.initialized = true
	route := &audioroute.Route{Open: s.openOutput}
	s.route = route
	if !audioroute.Acquire(route) {
		s.Close()
		return nil, errors.New("audiocapture: a voice-processing route is already in use")
	}
	if st := audioOutputUnitStart(s.unit); st != 0 {
		return fail("Start", st)
	}
	s.started = true
	s.processing = Processing{EchoCancellation: true, NoiseSuppression: true, AutoGainControl: agc}
	return s, nil
}

func (s *vpioCapture) Processing() Processing { return s.processing }

func (s *vpioCapture) Close() error {
	s.closeOnce.Do(func() {
		s.stopping.Store(true)
		close(s.done)
		if s.route != nil {
			audioroute.Release(s.route)
		}
		if s.started {
			audioOutputUnitStop(s.unit)
		}
		if s.initialized {
			audioUnitUninitialize(s.unit)
		}
		if s.unit != 0 {
			audioComponentInstanceDispose(s.unit)
		}
		vpioStreams.Delete(s.handle)
		close(s.closedCh)
	})
	return nil
}

// A render stream is a private ring. The mixer is the only writer; the
// native render callback is the only reader. Waiting for space never holds
// a native callback or a lock. The mixer resamples to the unit's fixed rate.
type vpioOutput struct {
	owner *vpioCapture
	ring  *RingBuffer
	space chan struct{}
	timer *time.Timer
}

func (s *vpioCapture) openOutput(ahead time.Duration, _ int) (audioroute.Device, int, int, error) {
	if s.stopping.Load() {
		return nil, 0, 0, errors.New("audiocapture: voice processing stopped")
	}
	const frames = 480
	out := &vpioOutput{owner: s, ring: NewRingBuffer(max(frames*4, int(ahead)*vpioRate*2/int(time.Second))), space: make(chan struct{}, 1), timer: time.NewTimer(time.Second)}
	out.timer.Stop()
	s.output.Store(out)
	return out, frames, vpioRate, nil
}

func (o *vpioOutput) Write(samples []float32) error {
	if o.ring.Cap() < len(samples) {
		return errors.New("audiocapture: oversized render buffer")
	}
	if o.owner.stopping.Load() {
		return errors.New("audiocapture: voice processing stopped")
	}
	if o.ring.Cap()-o.ring.Available() < len(samples) {
		o.timer.Reset(time.Second)
		defer o.timer.Stop()
		for o.ring.Cap()-o.ring.Available() < len(samples) {
			select {
			case <-o.space:
			case <-o.owner.done:
				return errors.New("audiocapture: voice processing stopped")
			case <-o.timer.C:
				return errors.New("audiocapture: voice output stopped taking frames")
			}
		}
	}
	if o.owner.stopping.Load() {
		return errors.New("audiocapture: voice processing stopped")
	}
	o.ring.WriteAligned(samples, 2)
	return nil
}

func (o *vpioOutput) Close() {
	o.owner.output.CompareAndSwap(o, nil)
	o.timer.Stop()
}
