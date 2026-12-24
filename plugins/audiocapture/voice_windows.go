//go:build windows && (amd64 || arm64)

package audiocapture

import "unsafe"

// Adapted from Alma's MIT-licensed voice processing patch (see NOTICE.md).
// Ask WASAPI for a communications stream before Initialize; Windows and the
// endpoint's APOs choose the effects. IAudioEffectsManager (Windows 11 22H2+)
// reports what is actually enabled, rather than assuming the request worked.
var (
	iidIAudioClient2        = guid{0x726778cd, 0xf60a, 0x4eda, [8]byte{0x82, 0xde, 0xe4, 0x76, 0x10, 0xcd, 0x78, 0xaa}}
	iidIAudioEffectsManager = guid{0x4460b3ae, 0x4b44, 0x4527, [8]byte{0x86, 0x76, 0x75, 0x48, 0xa8, 0xac, 0xd2, 0x60}}
	audioEffectTypeAEC      = guid{0x6f64adbe, 0x8211, 0x11e2, [8]byte{0x8c, 0x70, 0x2c, 0x27, 0xd7, 0xf0, 0x01, 0xfa}}
	audioEffectTypeNS       = guid{0x6f64adbf, 0x8211, 0x11e2, [8]byte{0x8c, 0x70, 0x2c, 0x27, 0xd7, 0xf0, 0x01, 0xfa}}
	audioEffectTypeAGC      = guid{0x6f64adc0, 0x8211, 0x11e2, [8]byte{0x8c, 0x70, 0x2c, 0x27, 0xd7, 0xf0, 0x01, 0xfa}}
)

type audioClientProperties struct{ size, offload, category, options uint32 }
type audioEffect struct {
	id          guid
	canSetState int32
	state       uint32
}

func requestCommunications(client uintptr) bool {
	var c2 uintptr
	if hr := comCall(client, 0, uintptr(unsafe.Pointer(&iidIAudioClient2)), uintptr(unsafe.Pointer(&c2))); hrFailed(hr) {
		return false
	}
	defer comRelease(c2)
	p := audioClientProperties{size: uint32(unsafe.Sizeof(audioClientProperties{})), category: 3} // AudioCategory_Communications
	return !hrFailed(comCall(c2, 16, uintptr(unsafe.Pointer(&p))))
}

func audioEffects(client uintptr) Processing {
	var manager uintptr
	if hr := comCall(client, 14, uintptr(unsafe.Pointer(&iidIAudioEffectsManager)), uintptr(unsafe.Pointer(&manager))); hrFailed(hr) {
		return Processing{}
	}
	defer comRelease(manager)
	var list *audioEffect
	var n uint32
	if hr := comCall(manager, 5, uintptr(unsafe.Pointer(&list)), uintptr(unsafe.Pointer(&n))); hrFailed(hr) || list == nil {
		return Processing{}
	}
	defer procCoTaskMemFree.Call(uintptr(unsafe.Pointer(list)))
	return enabledAudioEffects(unsafe.Slice(list, n))
}

func enabledAudioEffects(effects []audioEffect) (p Processing) {
	for _, e := range effects {
		if e.state != 1 { // AUDIO_EFFECT_STATE_ON
			continue
		}
		switch e.id {
		case audioEffectTypeAEC:
			p.EchoCancellation = true
		case audioEffectTypeNS:
			p.NoiseSuppression = true
		case audioEffectTypeAGC:
			p.AutoGainControl = true
		}
	}
	return
}
