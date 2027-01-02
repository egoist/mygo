// Package opus decodes Ogg Opus and Opus in MP4 for package audio, with
// github.com/tphakala/go-opus. Import it for its side effect:
//
//	import _ "github.com/egoist/mygo/audio/opus"
package opus

import (
	"encoding/binary"
	"errors"
	"io"
	"math"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/audio/internal/ogg"
	"github.com/egoist/mygo/audio/mp4"
	"github.com/tphakala/go-opus/oggopus"
)

func init() {
	ogg.Register("opus", "OpusHead", NewDecoder)
	mp4.RegisterCodec("Opus", NewCodec)
}

type decoder struct {
	d      *oggopus.Decoder
	frames int64
	scale  float32
	buf    [4096]byte
}

// NewDecoder returns a decoder of the Ogg Opus file r. Its frames are
// counted at 48 kHz from the first sample after the pre-skip. Of a
// surround recording it plays the front left and right.
func NewDecoder(r io.ReadSeeker) (audio.Decoder, error) {
	d, err := oggopus.NewDecoder(r)
	if err != nil {
		return nil, err
	}
	n, err := d.Length()
	if errors.Is(err, oggopus.ErrSeekUnsupported) {
		n = -1
	} else if err != nil {
		return nil, err
	}
	return &decoder{d: d, frames: n, scale: scale(d.Info().OutputGain)}, nil
}

func (d *decoder) SampleRate() int { return oggopus.OutputSampleRate }
func (d *decoder) Channels() int   { return min(2, d.d.Info().Channels) }
func (d *decoder) Len() int64      { return d.frames }

func (d *decoder) Read(dst []float32) (int, error) {
	ch := d.d.Info().Channels
	frames := min(len(dst)/d.Channels(), len(d.buf)/(2*ch))
	if frames == 0 {
		return 0, nil
	}
	n, err := d.d.Read(d.buf[:2*ch*frames])
	right := 2 * rightChannel(ch)
	written := 0
	for i := 0; i < n; i += 2 * ch {
		dst[written] = sample(int16(binary.LittleEndian.Uint16(d.buf[i:])), d.scale)
		written++
		if ch > 1 {
			dst[written] = sample(int16(binary.LittleEndian.Uint16(d.buf[i+right:])), d.scale)
			written++
		}
	}
	return written, err
}

func (d *decoder) SetPosition(frame int64) error {
	_, err := d.d.SeekToSample(max(0, frame))
	return err
}

// In Vorbis channel order the center, if present, comes between the
// front left and right. A mono track plays on both sides in MP4.
func rightChannel(ch int) int {
	switch ch {
	case 1:
		return 0
	case 3, 5, 6, 7, 8:
		return 2
	default:
		return 1
	}
}

// OpusHead and dOps give the output gain in 1/256 dB. go-opus v1.5.0
// reports the gain but leaves its int16 samples unscaled.
func scale(gain int16) float32 {
	return float32(math.Pow(10, float64(gain)/(20*256)) / 32768)
}

func sample(s int16, scale float32) float32 {
	return max(-1, min(1, float32(s)*scale))
}
