package audio

import (
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/internal/wait"
)

// TestDeviceSampleRate opens the system's audio output at several rates.
// Unit tests never reach a device; set MYGO_AUDIO_DEVICE=1 to run it. It
// logs the rate each opened at, which is a fallback when the device
// refuses the rate asked for.
//
//	MYGO_AUDIO_DEVICE=1 go test -run TestDeviceSampleRate -v ./audio
func TestDeviceSampleRate(t *testing.T) {
	if os.Getenv("MYGO_AUDIO_DEVICE") == "" {
		t.Skip("set MYGO_AUDIO_DEVICE=1 to open the system's audio output")
	}
	setup(t)
	defer SetSampleRate(0)
	opened := make(chan int, 16)
	liveOutput(t, func(ahead time.Duration, rate int) (device, int, int, error) {
		dev, n, at, err := openDevice(ahead, rate)
		if err == nil {
			opened <- at
		}
		return dev, n, at, err
	})
	p := NewSound(96000, 2, make([]float32, 96000*2)).NewPlayer().SetLoop(true)
	defer p.Close()
	for i, rate := range []int{96000, 192000, 48000, 44100, 0} {
		SetSampleRate(rate)
		if i == 0 {
			p.Play()
		}
		at := wait.For(t, fmt.Sprintf("the output to open at %d Hz", rate), opened)
		wait.Until(t, "the output's rate", func() bool { return OutputRate() == at })
		t.Logf("requested %d Hz: opened at %d Hz, Err = %v", rate, at, Err())
		if at <= 0 {
			t.Fatalf("requested %d Hz: opened at %d Hz", rate, at)
		}
		allowed := outputRates(96000) // the looping sound's 96 kHz, followed when rate is 0
		if rate != 0 {
			allowed = outputRates(rate)
		}
		if !slices.Contains(allowed, at) {
			t.Errorf("requested %d Hz: opened at %d Hz, not one of %v", rate, at, allowed)
		}
	}
}
