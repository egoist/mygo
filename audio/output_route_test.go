package audio

import (
	"testing"
	"time"

	"github.com/egoist/mygo/internal/audioroute"
	"github.com/egoist/mygo/internal/wait"
)

type routeTestOutput struct{}

func (routeTestOutput) Write([]float32) error { time.Sleep(time.Millisecond); return nil }
func (routeTestOutput) Close()                {}

func TestOutputFollowsVoiceRoute(t *testing.T) {
	setup(t)
	ordinary := make(chan struct{}, 8)
	routed := make(chan struct{}, 8)
	liveOutput(t, func(_ time.Duration, rate int) (device, int, int, error) {
		ordinary <- struct{}{}
		return pacedDevice{}, nullFrames, rate, nil
	})
	route := &audioroute.Route{Open: func(_ time.Duration, _ int) (audioroute.Device, int, int, error) {
		routed <- struct{}{}
		return routeTestOutput{}, nullFrames, sampleRate, nil
	}}
	t.Cleanup(func() { audioroute.Release(route) })
	p := NewSound(sampleRate, 1, make([]float32, sampleRate)).NewPlayer().SetLoop(true)
	defer p.Close()
	p.Play()
	wait.For(t, "ordinary output", ordinary)
	if !audioroute.Acquire(route) {
		t.Fatal("route occupied")
	}
	wait.For(t, "voice render route", routed)
	audioroute.Release(route)
	wait.For(t, "ordinary output restored", ordinary)
}
