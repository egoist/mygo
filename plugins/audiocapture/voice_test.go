package audiocapture

import (
	"testing"
)

type processedTestStream struct {
	Stream
	p Processing
}

func (s processedTestStream) Processing() Processing { return s.p }

func TestRecorderVoiceProcessing(t *testing.T) {
	want := Processing{EchoCancellation: true, NoiseSuppression: true}
	for _, tt := range []struct {
		name                    string
		voice, system, reported bool
		want                    Processing
	}{
		{"default", false, false, true, Processing{}},
		{"requested", true, false, true, want},
		{"not-reported", true, false, false, Processing{}},
		{"loopback", true, true, true, Processing{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var opened int
			backend := NewFakeBackend(nil, func(req StreamRequest) (Stream, error) {
				if req.VoiceProcessing != (tt.voice && !tt.system) {
					t.Errorf("request = %+v", req)
				}
				opened++
				s := &sliceStream{format: PresetSpeech, data: make([]float32, 320)}
				if tt.reported && opened == 1 {
					return processedTestStream{s, want}, nil
				}
				return s, nil
			})
			rec, err := Open(Options{Backend: backend, VoiceProcessing: tt.voice, SystemAudio: tt.system, Format: PresetSpeech})
			if err != nil {
				t.Fatal(err)
			}
			defer rec.Close()
			if got := rec.Processing(); got != (Processing{}) {
				t.Fatalf("before Start: %+v", got)
			}
			for i := range 2 {
				if err := rec.Start(); err != nil {
					t.Fatal(err)
				}
				expected := tt.want
				if i == 1 {
					expected = Processing{}
				}
				if got := rec.Processing(); got != expected {
					t.Fatalf("processing = %+v, want %+v", got, expected)
				}
				if err := rec.Stop(); err != nil {
					t.Fatal(err)
				}
				if got := rec.Processing(); got != expected {
					t.Fatalf("after Stop: %+v", got)
				}
			}
		})
	}
}
