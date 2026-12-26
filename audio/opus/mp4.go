package opus

import (
	"encoding/binary"
	"errors"
	"slices"

	"github.com/egoist/mygo/audio/internal/mp4box"
	"github.com/egoist/mygo/audio/mp4"
	"github.com/tphakala/go-opus/oggopus"
	"github.com/tphakala/go-opus/opus"
)

// NewCodec returns an MP4 Opus decoder from the boxes of the sample entry.
func NewCodec(config []byte) (mp4.Codec, error) {
	for typ, b := range mp4box.All(config) {
		if typ == "dOps" {
			return newCodec(b)
		}
	}
	return nil, errors.New("opus: no dOps box")
}

type packetDecoder interface {
	Decode(packet []byte, pcm []int16) (int, error)
	Reset()
}

type codec struct {
	packetDecoder
	ch, right int
	scale     float32
	pcm       []int16
}

func newCodec(b []byte) (mp4.Codec, error) {
	if len(b) < 11 || b[0] != 0 {
		return nil, errors.New("opus: invalid dOps box")
	}
	// The edit list already tells mp4 how much priming to drop. The
	// pre-skip and original sample rate in dOps are informational.
	ch := int(b[1])
	var d packetDecoder
	var err error
	switch b[10] {
	case 0:
		d, err = opus.NewDecoder(oggopus.OutputSampleRate, ch)
	case 1:
		if ch > 8 || len(b) < 13+ch {
			return nil, errors.New("opus: invalid channel mapping")
		}
		d, err = opus.NewMultistreamDecoder(oggopus.OutputSampleRate, ch, int(b[11]), int(b[12]), b[13:13+ch])
	default:
		return nil, errors.New("opus: unsupported channel mapping")
	}
	if err != nil {
		return nil, err
	}
	gain := int16(binary.BigEndian.Uint16(b[8:]))
	const maxFrames = 120 * oggopus.OutputSampleRate / 1000
	return &codec{d, ch, rightChannel(ch), scale(gain), make([]int16, maxFrames*ch)}, nil
}

func (c *codec) SampleRate() int   { return oggopus.OutputSampleRate }
func (c *codec) PacketFrames() int { return 0 } // packet durations can vary

// Decode at least 80 ms before the target, even with 2.5 ms packets.
func (c *codec) Preroll() int { return 32 }

func (c *codec) Decode(dst []float32, packet []byte) ([]float32, error) {
	if len(packet) == 0 {
		return dst, opus.ErrInvalidPacket
	}
	n, err := c.packetDecoder.Decode(packet, c.pcm)
	if err != nil {
		return dst, err
	}
	dst = slices.Grow(dst, 2*n)
	for i := 0; i < n*c.ch; i += c.ch {
		dst = append(dst, sample(c.pcm[i], c.scale), sample(c.pcm[i+c.right], c.scale))
	}
	return dst, nil
}
