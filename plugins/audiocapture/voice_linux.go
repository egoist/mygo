//go:build linux && !android && (amd64 || arm64 || loong64)

package audiocapture

import (
	"crypto/rand"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo/internal/audioroute"
)

// Adapted from Alma's MIT-licensed module-echo-cancel patch (see NOTICE.md).
// The capture stream uses a private virtual source and MyGo's audio mixer
// uses its paired sink. No default-device setting is changed by MyGo.
var (
	voicePulseOnce                                                     sync.Once
	voicePulseErr                                                      error
	paGetServerInfo                                                    func(c, cb, user uintptr) uintptr
	paLoadModule                                                       func(c uintptr, name, args *byte, cb, user uintptr) uintptr
	paUnloadModule                                                     func(c uintptr, index uint32, cb, user uintptr) uintptr
	paVoiceServerCB, paVoiceSourceCB, paVoiceIndexCB, paVoiceSuccessCB uintptr
	voiceReplyID                                                       atomic.Uintptr
	voiceReplies                                                       sync.Map // handle -> chan pulseVoiceReply
)

type paServerInfo struct {
	userName, hostName, serverVersion, serverName *byte
	spec                                          paSampleSpec
	defaultSink, defaultSource                    *byte
}

type pulseVoiceReply struct {
	index                uint32
	ok                   bool
	server, sink, source string
}

func sendVoiceReply(user uintptr, reply pulseVoiceReply) {
	if v, ok := voiceReplies.Load(user); ok {
		select {
		case v.(chan pulseVoiceReply) <- reply:
		default:
		}
	}
}

func loadPulseVoice() error {
	if err := loadPulse(); err != nil {
		return err
	}
	voicePulseOnce.Do(func() {
		lib, err := purego.Dlopen("libpulse.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			voicePulseErr = err
			return
		}
		purego.RegisterLibFunc(&paGetServerInfo, lib, "pa_context_get_server_info")
		purego.RegisterLibFunc(&paLoadModule, lib, "pa_context_load_module")
		purego.RegisterLibFunc(&paUnloadModule, lib, "pa_context_unload_module")
		paVoiceServerCB = purego.NewCallback(func(_ uintptr, info *paServerInfo, user uintptr) {
			if info == nil {
				sendVoiceReply(user, pulseVoiceReply{})
				return
			}
			sendVoiceReply(user, pulseVoiceReply{ok: true, server: goCString(info.serverName), sink: goCString(info.defaultSink), source: goCString(info.defaultSource)})
		})
		paVoiceSourceCB = purego.NewCallback(func(_ uintptr, info *paSourceInfoPrefix, eol int32, user uintptr) {
			if eol == 0 && info != nil {
				sendVoiceReply(user, pulseVoiceReply{ok: true, index: info.monitorOfSink})
			} else {
				sendVoiceReply(user, pulseVoiceReply{})
			}
		})
		paVoiceIndexCB = purego.NewCallback(func(_ uintptr, idx uint32, user uintptr) {
			sendVoiceReply(user, pulseVoiceReply{ok: idx != paInvalidIndex, index: idx})
		})
		paVoiceSuccessCB = purego.NewCallback(func(_ uintptr, success int32, user uintptr) {
			sendVoiceReply(user, pulseVoiceReply{ok: success != 0})
		})
	})
	return voicePulseErr
}

// Separate control connection: the ordinary capture stream keeps its stop and
// source-verification lifecycle. All native lock/unlock pairs stay on one OS
// thread; response waits in Go have a bounded deadline.
type pulseVoiceControl struct {
	ml, ctx uintptr
	started bool
}

func (p *pulseVoiceControl) locked(f func()) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	paMainloopLock(p.ml)
	defer paMainloopUnlock(p.ml)
	f()
}

func dialVoicePulse() (*pulseVoiceControl, error) {
	if err := loadPulseVoice(); err != nil {
		return nil, err
	}
	p := &pulseVoiceControl{ml: paMainloopNew()}
	if p.ml == 0 {
		return nil, errors.New("audiocapture: no PulseAudio mainloop")
	}
	p.ctx = paContextNew(paMainloopGetAPI(p.ml), cstr(appName()+" voice processing"))
	if p.ctx == 0 {
		p.close()
		return nil, errors.New("audiocapture: no PulseAudio context")
	}
	if paContextConnect(p.ctx, nil, 1, 0) < 0 || paMainloopStart(p.ml) < 0 { // PA_CONTEXT_NOAUTOSPAWN
		p.close()
		return nil, errors.New("audiocapture: cannot connect for voice processing")
	}
	p.started = true
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	for {
		var state int32
		p.locked(func() { state = paContextGetState(p.ctx) })
		switch state {
		case paContextReady:
			return p, nil
		case paContextFailed, paContextTerminated:
			p.close()
			return nil, errors.New("audiocapture: PulseAudio voice context failed")
		}
		select {
		case <-tick.C:
		case <-deadline.C:
			p.close()
			return nil, errors.New("audiocapture: PulseAudio voice context timed out")
		}
	}
}

func (p *pulseVoiceControl) close() {
	cleanup := func() {
		if p.ctx != 0 {
			paContextDisconn(p.ctx)
			paContextUnref(p.ctx)
			p.ctx = 0
		}
	}
	if p.started {
		p.locked(cleanup)
		paMainloopStop(p.ml)
	} else {
		cleanup()
	}
	paMainloopFree(p.ml)
}

func (p *pulseVoiceControl) call(start func(user uintptr) uintptr) (pulseVoiceReply, error) {
	user := voiceReplyID.Add(1)
	ch := make(chan pulseVoiceReply, 1)
	voiceReplies.Store(user, ch)
	defer voiceReplies.Delete(user)
	var op uintptr
	p.locked(func() { op = start(user) })
	if op == 0 {
		return pulseVoiceReply{}, errors.New("audiocapture: PulseAudio operation failed")
	}
	defer p.locked(func() {
		if paOpGetState(op) == paOperationRunning {
			paOpCancel(op)
		}
		paOpUnref(op)
	})
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	select {
	case reply := <-ch:
		if !reply.ok {
			return reply, errors.New("audiocapture: PulseAudio voice operation refused")
		}
		return reply, nil
	case <-timer.C:
		return pulseVoiceReply{}, errors.New("audiocapture: PulseAudio voice operation timed out")
	}
}

// Module arguments are a separate syntax from device names. Never interpolate
// arbitrary server strings or page-supplied DeviceIDs into that syntax.
func safePulseName(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

func openVoicePulse(req StreamRequest) (Stream, error) {
	p, err := dialVoicePulse()
	if err != nil {
		return nil, err
	}
	info, err := p.call(func(user uintptr) uintptr { return paGetServerInfo(p.ctx, paVoiceServerCB, user) })
	if err != nil {
		p.close()
		return nil, err
	}
	if !safePulseName(info.source) || !safePulseName(info.sink) {
		p.close()
		return nil, errors.New("audiocapture: unsupported default PulseAudio device name")
	}
	// Verify the physical source kind BEFORE wrapping it in a virtual source:
	// a monitor must not be transformed into an apparently authorized mic.
	src, err := p.call(func(user uintptr) uintptr { return paContextGetSrc(p.ctx, cstr(info.source), paVoiceSourceCB, user) })
	if err != nil || src.index != paInvalidIndex {
		p.close()
		return nil, fmt.Errorf("%w: default voice source is not verified as a microphone", errSourceKindMismatch)
	}
	token := strings.ToLower(rand.Text())
	source, sink := "mygo_voice_"+token+"_source", "mygo_voice_"+token+"_sink"
	args := fmt.Sprintf("source_master=%s sink_master=%s source_name=%s sink_name=%s", info.source, info.sink, source, sink)
	route := &audioroute.Route{PulseSink: sink}
	// Only one duplex voice-processing route per process. A second recorder
	// may still record plain PCM, but cannot steal the first's playback.
	// Acquire after the module is available, so playback never targets a sink
	// that is still being created.
	type attempt struct {
		args       string
		processing Processing
	}
	ns := Processing{EchoCancellation: true, NoiseSuppression: true}
	attempts := []attempt{
		{args + ` aec_method=webrtc aec_args="analog_gain_control=0 digital_gain_control=1"`, Processing{EchoCancellation: true, NoiseSuppression: true, AutoGainControl: true}},
		{args + " aec_method=webrtc", ns},
		{args + " aec_method=speex", ns},
	}
	if strings.Contains(strings.ToLower(info.server), "pipewire") {
		attempts = attempts[1:2]
	}
	var idx uint32 = paInvalidIndex
	var processing Processing
	for _, a := range attempts {
		reply, loadErr := p.call(func(user uintptr) uintptr {
			return paLoadModule(p.ctx, cstr("module-echo-cancel"), cstr(a.args), paVoiceIndexCB, user)
		})
		if loadErr == nil {
			idx, processing = reply.index, a.processing
			break
		}
		// An unsuccessful callback (invalid index) allows the next method.
		// A timeout/transport failure does not: the server may still load it.
		if reply.index != paInvalidIndex {
			break
		}
	}
	if idx == paInvalidIndex {
		p.close()
		return nil, errors.New("audiocapture: no PulseAudio echo-cancel module")
	}
	unload := func() error {
		defer p.close()
		_, err := p.call(func(user uintptr) uintptr { return paUnloadModule(p.ctx, idx, paVoiceSuccessCB, user) })
		return err
	}
	stream, err := openPulseCapture(source, false, req)
	if err != nil {
		_ = unload()
		return nil, err
	}
	if !audioroute.Acquire(route) {
		_ = stream.Close()
		_ = unload()
		return nil, errors.New("audiocapture: a voice-processing route is already in use")
	}
	return &voicePulseStream{Stream: stream, processing: processing, route: route, unload: unload}, nil
}

type voicePulseStream struct {
	Stream
	processing Processing
	route      *audioroute.Route
	unload     func() error
	once       sync.Once
	err        error
}

func (s *voicePulseStream) Processing() Processing { return s.processing }
func (s *voicePulseStream) Close() error {
	s.once.Do(func() {
		err := s.Stream.Close()
		audioroute.Release(s.route)
		s.err = errors.Join(err, s.unload())
	})
	return s.err
}
