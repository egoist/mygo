package opus_test

import (
	"bytes"
	"io"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/audio/internal/audiotest"
	"github.com/egoist/mygo/audio/mp4"
	"github.com/egoist/mygo/audio/opus"
	_ "github.com/egoist/mygo/audio/vorbis"
)

// ffmpeg encoded 257 ms of a mono 440 Hz sine with libopus, with a
// -6 dB output gain. The MP4 holds the same packets. Both drop the
// first 312 frames and keep only 168 frames of the last packet.
func TestDecode(t *testing.T) {
	const frames = 12336
	b := audiotest.Read(t, "testdata/tone.mp4")
	tr, err := mp4.ReadTrack(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	if tr.Codec != "Opus" || tr.Duration != 257*time.Millisecond || !tr.Decodable() {
		t.Fatalf("%+v", tr)
	}
	decode := func(name string, data []byte, ch int) []float32 {
		t.Helper()
		d := audiotest.Open(t, data, name)
		if d.SampleRate() != 48000 || d.Channels() != ch || d.Len() != frames {
			t.Fatalf("%s: %d Hz, %d channels, %d frames", name, d.SampleRate(), d.Channels(), d.Len())
		}
		got := audiotest.ReadAll(t, d)
		if len(got) != frames*ch {
			t.Fatalf("%s: decoded %d samples", name, len(got))
		}
		// The first 960-frame packet has 648 frames after pre-skip.
		audiotest.SeekLands(t, d, got, 0, 0, 647, 648, 649, 10001, frames-1, 13)
		if err := d.SetPosition(frames); err != nil {
			t.Fatal(err)
		}
		if n, err := d.Read(make([]float32, 16)); n != 0 || err != io.EOF {
			t.Fatalf("%s: at end got %d, %v", name, n, err)
		}
		p, err := audio.OpenStream(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		defer p.Close()
		p.Seek(125 * time.Millisecond)
		if p.Position() != 125*time.Millisecond || p.Duration() != 257*time.Millisecond {
			t.Errorf("%s: at %v of %v", name, p.Position(), p.Duration())
		}
		return got
	}
	mono := decode("opus", audiotest.Read(t, "testdata/tone.opus"), 1)
	stereo := decode("mp4", b, 2)
	var sum float64
	for i, v := range mono {
		if stereo[2*i] != v || stereo[2*i+1] != v {
			t.Fatalf("MP4 differs from Ogg at frame %d", i)
		}
		sum += float64(v * v)
	}
	if rms := math.Sqrt(sum / frames); math.Abs(rms-0.044) > 0.002 {
		t.Errorf("RMS after output gain = %g", rms)
	}
}

// The front channels sweep from 270 Hz to 436 Hz on the left and
// twice that on the right. The center, second in Opus order, is silent.
func TestSurround(t *testing.T) {
	var ref []float32
	for _, name := range []string{"opus", "mp4"} {
		d := audiotest.Open(t, audiotest.Read(t, "testdata/front."+name), name)
		got := audiotest.ReadAll(t, d)
		if d.Channels() != 2 || d.Len() != 79680 || len(got) != 79680*2 {
			t.Fatalf("%s: %d channels, %d frames, %d samples", name, d.Channels(), d.Len(), len(got))
		}
		if ref != nil && !slices.Equal(got, ref) {
			t.Fatal("MP4 differs from Ogg")
		}
		ref = got
		// Far enough in to seek from a later page or packet.
		audiotest.SeekLands(t, d, got, 0.002, 70123, 7)
	}
	for ch, want := range []int{586, 1172} {
		rising := 0
		for i := ch + 2; i < len(ref); i += 2 {
			if ref[i-2] < 0 && ref[i] >= 0 {
				rising++
			}
		}
		if rising < want-10 || rising > want+10 {
			t.Errorf("channel %d: %d rising zero crossings, want about %d", ch, rising, want)
		}
	}
}

func TestSharedOgg(t *testing.T) {
	audiotest.Open(t, audiotest.Read(t, "../vorbis/testdata/tone.ogg"), "vorbis")
	// OpusHead but no tags page: still an Opus error.
	b := audiotest.Read(t, "testdata/tone.opus")
	if _, name, err := audio.NewDecoder(bytes.NewReader(b[:47])); name != "opus" || err == nil || err == audio.ErrFormat {
		t.Fatalf("truncated Opus: got %q, %v", name, err)
	}
}

func TestConfig(t *testing.T) {
	b := []byte("\x00\x00\x00\x13dOps\x00\x02\x01\x38\x00\x00\xbb\x80\x00\x00\x00")
	if _, err := opus.NewCodec(append([]byte("\x00\x00\x00\x08free"), b...)); err != nil {
		t.Fatal(err)
	}
	for _, data := range [][]byte{nil, b[:18], b[:8]} {
		if _, err := opus.NewCodec(data); err == nil {
			t.Errorf("accepted %x", data)
		}
	}
	// A newer version, three channels in family 0, a missing mapping table.
	for _, i := range []int{8, 9, 18} {
		b[i]++
		if _, err := opus.NewCodec(b); err == nil {
			t.Errorf("accepted %x", b)
		}
		b[i]--
	}
}
