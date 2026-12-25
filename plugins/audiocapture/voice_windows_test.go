//go:build windows && (amd64 || arm64)

package audiocapture

import "testing"

func TestEnabledAudioEffects(t *testing.T) {
	got := enabledAudioEffects([]audioEffect{
		{id: audioEffectTypeAEC, state: 1},
		{id: audioEffectTypeNS, state: 0, canSetState: 1},
		{id: audioEffectTypeAGC, state: 1},
		{id: guid{}, state: 1},
	})
	want := Processing{EchoCancellation: true, AutoGainControl: true}
	if got != want {
		t.Fatalf("effects = %+v, want %+v", got, want)
	}
}
