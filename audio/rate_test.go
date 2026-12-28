package audio

import (
	"fmt"
	"math"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/internal/wait"
)

// renderRate mixes n frames at the output's rate.
func renderRate(n, rate int) []float32 {
	out := make([]float32, n*channels)
	mixAtRate(out, rate)
	return out
}

func TestSetSampleRateClamps(t *testing.T) {
	setup(t)
	defer SetSampleRate(0)
	for _, tc := range []struct{ in, want int }{
		{0, 0}, {1, minRate}, {-100, minRate}, {7999, minRate}, {8000, 8000},
		{96000, 96000}, {192000, maxRate}, {192001, maxRate}, {1 << 20, maxRate},
	} {
		SetSampleRate(tc.in)
		mu.Lock()
		got := requestedRate
		mu.Unlock()
		if got != tc.want {
			t.Errorf("SetSampleRate(%d) asks for %d Hz, want %d", tc.in, got, tc.want)
		}
	}
	// The same rate again leaves the output as it is.
	SetSampleRate(96000)
	mu.Lock()
	gen := sampleRateGen
	mu.Unlock()
	SetSampleRate(96000)
	mu.Lock()
	again := sampleRateGen
	mu.Unlock()
	if again != gen {
		t.Errorf("SetSampleRate(96000) twice bumped the generation %d to %d", gen, again)
	}
	SetSampleRate(0)
	if wanted := wantedRateLocked(); wanted != 0 {
		t.Errorf("wanted rate with nothing playing = %d, want 0", wanted)
	}
}

func TestOutputRates(t *testing.T) {
	for _, tc := range []struct {
		rate int
		want []int
	}{
		{192000, []int{192000, 96000, 48000, 44100}},
		{176400, []int{176400, 88200, 44100, 48000}},
		{96000, []int{96000, 48000, 44100}},
		{88200, []int{88200, 44100, 48000}},
		{48000, []int{48000, 44100}},
		{44100, []int{44100, 48000}},
		{8000, []int{8000, 48000, 44100}},
	} {
		if got := outputRates(tc.rate); !slices.Equal(got, tc.want) {
			t.Errorf("outputRates(%d) = %v, want %v", tc.rate, got, tc.want)
		}
	}
}

// With no rate asked for, the output opens at the voice's rate, 48 kHz for
// a 48 kHz sound, as it did before SetSampleRate existed.
func TestDefaultOutputRateUnchanged(t *testing.T) {
	setup(t)
	opened := make(chan int, 8)
	liveOutput(t, func(ahead time.Duration, rate int) (device, int, int, error) {
		opened <- rate
		return pacedDevice{}, max(2, rate/100), rate, nil
	})
	p := NewSound(sampleRate, 1, make([]float32, sampleRate)).NewPlayer().SetLoop(true)
	p.Play()
	defer p.Close()
	if got := wait.For(t, "the output to open", opened); got != sampleRate {
		t.Errorf("opened at %d Hz, want %d", got, sampleRate)
	}
	wait.Until(t, "the output's rate", func() bool { return OutputRate() == sampleRate })
}

// SetSampleRate pins the output to the rate asked for, over the primary
// voice's rate, and opens it there.
func TestSetSampleRateOpensOutput(t *testing.T) {
	setup(t)
	opened := make(chan int, 8)
	liveOutput(t, func(ahead time.Duration, rate int) (device, int, int, error) {
		opened <- rate
		return pacedDevice{}, max(2, rate/100), rate, nil
	})
	defer SetSampleRate(0)
	SetSampleRate(96000)
	p := NewSound(44100, 1, make([]float32, 44100)).NewPlayer().SetLoop(true).SetPrimary(true)
	p.Play()
	defer p.Close()
	if got := wait.For(t, "the output to open", opened); got != 96000 {
		t.Errorf("opened at %d Hz, want 96000", got)
	}
	wait.Until(t, "the output's rate", func() bool { return OutputRate() == 96000 })
}

// An output already open opens again at a new requested rate, and back at
// the voices' rate when the request is cleared.
func TestSetSampleRateReopens(t *testing.T) {
	setup(t)
	opened := make(chan int, 16)
	liveOutput(t, func(ahead time.Duration, rate int) (device, int, int, error) {
		opened <- rate
		return pacedDevice{}, max(2, rate/100), rate, nil
	})
	defer SetSampleRate(0)
	p := NewSound(48000, 1, make([]float32, 48000)).NewPlayer().SetLoop(true)
	p.Play()
	defer p.Close()
	if got := wait.For(t, "the output to open", opened); got != 48000 {
		t.Errorf("opened at %d Hz, want 48000", got)
	}
	for _, rate := range []int{96000, 192000, 44100} {
		SetSampleRate(rate)
		if got := wait.For(t, fmt.Sprintf("the output to open at %d", rate), opened); got != rate {
			t.Errorf("opened at %d Hz, want %d", got, rate)
		}
		wait.Until(t, fmt.Sprintf("OutputRate %d", rate), func() bool { return OutputRate() == rate })
	}
	SetSampleRate(0)
	if got := wait.For(t, "the output to open at the voice's rate", opened); got != 48000 {
		t.Errorf("opened again at %d Hz, want 48000", got)
	}
	wait.Until(t, "OutputRate 48000", func() bool { return OutputRate() == 48000 })
}

// A device that refuses a requested rate takes the lower one, and
// OutputRate says which it was; sound plays, so Err stays nil.
func TestOutputFallsBackWhenRateRefused(t *testing.T) {
	for _, tc := range []struct {
		request, take int
		want          []int
	}{
		{192000, 96000, []int{192000, 96000}},
		{192000, 48000, []int{192000, 96000, 48000}},
		{96000, 48000, []int{96000, 48000}},
		{96000, 44100, []int{96000, 48000, 44100}},
		{88200, 44100, []int{88200, 44100}},
		{44100, 48000, []int{44100, 48000}},
	} {
		t.Run(fmt.Sprintf("asked_%d_took_%d", tc.request, tc.take), func(t *testing.T) {
			setup(t)
			var attemptsMu sync.Mutex
			var attempts []int
			opened := make(chan int, 8)
			liveOutput(t, func(ahead time.Duration, rate int) (device, int, int, error) {
				attemptsMu.Lock()
				attempts = append(attempts, rate)
				attemptsMu.Unlock()
				if rate != tc.take {
					return nil, 0, 0, fmt.Errorf("the device refuses %d Hz", rate)
				}
				opened <- rate
				return pacedDevice{}, max(2, rate/100), rate, nil
			})
			defer SetSampleRate(0)
			SetSampleRate(tc.request)
			p := NewSound(tc.request, 1, make([]float32, tc.request)).NewPlayer().SetLoop(true)
			p.Play()
			defer p.Close()
			if got := wait.For(t, "the output to open", opened); got != tc.take {
				t.Errorf("opened at %d Hz, want %d", got, tc.take)
			}
			wait.Until(t, "OutputRate", func() bool { return OutputRate() == tc.take })
			attemptsMu.Lock()
			got := slices.Clone(attempts)
			attemptsMu.Unlock()
			if !slices.Equal(got, tc.want) {
				t.Errorf("opened at %v Hz, want %v", got, tc.want)
			}
			if err := Err(); err != nil {
				t.Errorf("Err = %v, want nil while sound plays", err)
			}
		})
	}
}

// A null device takes frames at the rate it stands in for.
func TestNullDeviceKeepsTimeAtRate(t *testing.T) {
	start := time.Date(2026, 10, 16, 12, 0, 0, 0, time.UTC)
	for _, rate := range []int{48000, 96000, 192000} {
		clock := start
		d := newNullDevice(false, rate)
		d.next = start
		d.now = func() time.Time { return clock }
		d.sleep = func(dt time.Duration) { clock = clock.Add(max(dt, 0)) }
		chunk := make([]float32, rate/100*channels) // 10 ms
		for range 10 {
			if err := d.write(chunk); err != nil {
				t.Fatal(err)
			}
		}
		if got := clock.Sub(start); got != 100*time.Millisecond {
			t.Errorf("at %d Hz: 100 ms of frames played in %v", rate, got)
		}
	}
}

// A voice of the output's rate plays as decoded, channel for channel, with
// no resampler in the path.
func TestMixAt96kPassesThrough(t *testing.T) {
	setup(t)
	samples := sine(96000, 0.05, 1000, 3000)
	p := NewSound(96000, 2, samples).NewPlayer()
	p.Play()
	n := len(samples) / 2
	out := renderRate(n, 96000)
	for i := range out {
		if out[i] != samples[i] {
			t.Fatalf("frame %d channel %d = %v, want %v", i/2, i%2, out[i], samples[i])
		}
	}
	if got, want := p.Position(), frames(int64(n), 96000); got != want {
		t.Errorf("Position = %v, want %v", got, want)
	}
}

// A 192 kHz sound downsampled to a 96 kHz output keeps what is below the
// filter's cutoff, channel for channel, at its frequencies.
func TestMix192kTo96k(t *testing.T) {
	setup(t)
	p := NewSound(192000, 2, sine(192000, 0.25, 1000, 40000)).Play()
	n := 14400
	out := renderRate(n, 96000)
	seg := out[2*4800:] // 50 ms in, clear of startup
	for c, hz := range []int{1000, 40000} {
		db := hannDB(seg, 96000, c, hz)
		t.Logf("%d Hz: %.3f dB", hz, db)
		if math.Abs(db) > 0.1 {
			t.Errorf("%d Hz at 96 kHz plays at %+.3f dB", hz, db)
		}
	}
	// Neither channel leaks into the other.
	for _, tc := range []struct{ c, hz int }{{1, 1000}, {0, 40000}} {
		if db := hannDB(seg, 96000, tc.c, tc.hz); db > -80 {
			t.Errorf("channel %d has %d Hz at %.1f dB", tc.c, tc.hz, db)
		}
	}
	if got, want := p.Position(), frames(int64(n), 96000); (got - want).Abs() > time.Microsecond {
		t.Errorf("Position = %v, want %v", got, want)
	}
}

// Downsampled to 96 kHz, what is above the cutoff does not fold back: a
// 50 kHz tone of the 192 kHz source would alias to 46 kHz.
func TestMix192kTo96kRejectsAlias(t *testing.T) {
	setup(t)
	NewSound(192000, 2, sine(192000, 0.25, 1000, 50000)).Play()
	out := renderRate(14400, 96000)
	seg := out[2*4800:]
	if db := hannDB(seg, 96000, 0, 1000); math.Abs(db) > 0.1 {
		t.Errorf("1 kHz control at %+.3f dB", db)
	}
	db := hannDB(seg, 96000, 1, 46000)
	t.Logf("50 kHz alias at 46 kHz: %.3f dB", db)
	if db > -80 {
		t.Errorf("50 kHz aliases to 46 kHz at %.1f dB", db)
	}
}

// Upsampled to 96 kHz, what is below 20 kHz plays as it is, at its own
// place in time, and the images above the source's Nyquist are gone.
func TestMix44kTo96k(t *testing.T) {
	setup(t)
	p := NewSound(44100, 2, sine(44100, 0.5, 1000, 19000)).Play()
	n := 28800 // 0.3 s at 96 kHz, inside the 0.5 s sound
	out := renderRate(n, 96000)
	seg := out[2*4800:]
	for c, hz := range []int{1000, 19000} {
		if db := hannDB(seg, 96000, c, hz); math.Abs(db) > 0.1 {
			t.Errorf("%d Hz at 96 kHz plays at %+.3f dB", hz, db)
		}
	}
	// The first image of 19 kHz is at 44.1 - 19 = 25.1 kHz.
	db := hannDB(seg, 96000, 1, 25100)
	t.Logf("44.1k->96k: 19 kHz image at 25.1 kHz: %.3f dB", db)
	if db > -80 {
		t.Errorf("19 kHz image at 25.1 kHz is %.1f dB", db)
	}
	if got, want := p.Position(), frames(int64(n), 96000); (got - want).Abs() > time.Microsecond {
		t.Errorf("Position = %v, want %v", got, want)
	}
}

// Speed changes at a 96 kHz output filter against the output's Nyquist.
func TestSpeedChangeAt96k(t *testing.T) {
	setup(t)
	p := NewSound(96000, 2, sine(96000, 1, 2000, 20000)).NewPlayer().SetSpeed(3)
	p.Play()
	if p.Speed() != 3 {
		t.Fatalf("Speed = %v", p.Speed())
	}
	out := renderRate(28800, 96000)
	seg := out[2*4800:]
	if db := hannDB(seg, 96000, 0, 6000); math.Abs(db) > 0.1 {
		t.Errorf("2 kHz at 3x (6 kHz) plays at %+.3f dB", db)
	}
	// 20 kHz at 3x is 60 kHz, which folds to 36 kHz at 96 kHz.
	db := hannDB(seg, 96000, 1, 36000)
	t.Logf("96k at 3x: 60 kHz alias at 36 kHz: %.3f dB", db)
	if db > -80 {
		t.Errorf("60 kHz aliases to 36 kHz at %.1f dB", db)
	}
}

// A sound of any rate plays for its own time at any output rate: it takes
// as many output frames as the rate makes of its duration.
func TestFramesAtOutputRates(t *testing.T) {
	for _, tc := range []struct{ src, out int }{
		{96000, 96000}, {44100, 96000}, {192000, 96000}, {48000, 192000},
		{96000, 192000}, {44100, 192000}, {192000, 192000},
	} {
		t.Run(fmt.Sprintf("%d_to_%d", tc.src, tc.out), func(t *testing.T) {
			setup(t)
			const secs = 0.25
			in := int(secs * float64(tc.src))
			want := int64(secs*float64(tc.out) + 0.5)
			p := NewSound(tc.src, 1, make([]float32, in)).Play()
			var got int64
			buf := make([]float32, 8*channels)
			mu.Lock()
			for {
				got += int64(len(buf) / channels)
				if !mixLocked(buf, tc.out) {
					break
				}
			}
			mu.Unlock()
			if d := got - want; d < -8 || d > 8 {
				t.Errorf("took %d output frames, want %d", got, want)
			}
			if pos := p.Position(); pos != frames(int64(in), tc.src) {
				t.Errorf("Position = %v, want %v", pos, frames(int64(in), tc.src))
			}
		})
	}
}

// Volume changes ramp over 5 ms at whatever rate the output plays at.
func TestRampsAtOutputRate(t *testing.T) {
	for _, rate := range []int{48000, 96000, 192000} {
		t.Run(fmt.Sprint(rate), func(t *testing.T) {
			setup(t)
			samples := make([]float32, 2*rate)
			for i := range samples {
				samples[i] = 0.5
			}
			p := NewSound(rate, 1, samples).Play()
			renderRate(10, rate)
			p.SetVolume(0.5)
			ramp := rampFramesAt(rate)
			if ramp != rate/200 {
				t.Fatalf("rampFramesAt(%d) = %d", rate, ramp)
			}
			out := renderRate(ramp+20, rate)
			if out[0] < 0.45 {
				t.Errorf("ramp starts at %v, want near 0.5", out[0])
			}
			if !near(out[2*(ramp+10)], 0.25) {
				t.Errorf("after the ramp at %d frames = %v, want 0.25", ramp, out[2*(ramp+10)])
			}
			if rate != sampleRate {
				// The old fixed 48 kHz ramp (240 frames) is too short here.
				if mid := out[2*(rampFrames+10)]; !(mid > 0.3) {
					t.Errorf("after %d frames at %d Hz = %v, ramp already over", rampFrames, rate, mid)
				}
			}
		})
	}
}

// A seek while playing crossfades over 5 ms at the output's rate.
func TestSeekRampAtOutputRate(t *testing.T) {
	for _, rate := range []int{48000, 96000, 192000} {
		t.Run(fmt.Sprint(rate), func(t *testing.T) {
			setup(t)
			samples := make([]float32, 2*rate)
			for i := range samples {
				if i >= rate {
					samples[i] = -0.8
				} else {
					samples[i] = 0.8
				}
			}
			p := NewSound(rate, 1, samples).Play()
			before := renderRate(1000, rate)
			p.Seek(time.Second)
			ramp := rampFramesAt(rate)
			out := renderRate(ramp+20, rate)
			maxJump := 2 / float64(ramp)
			if jump := math.Abs(float64(out[0] - before[len(before)-channels])); jump > maxJump+1e-4 {
				t.Fatalf("seek boundary jump = %v, want <= %v", jump, maxJump)
			}
			for i := 1; i < len(out)/channels; i++ {
				jump := math.Abs(float64(out[i*channels] - out[(i-1)*channels]))
				if jump > maxJump+1e-4 {
					t.Fatalf("frame %d jump = %v, want <= %v", i, jump, maxJump)
				}
			}
			if got := out[(ramp+10)*channels]; !near(got, -0.8) {
				t.Fatalf("frame %d after seeking = %v, want -0.8", ramp+10, got)
			}
		})
	}
}
