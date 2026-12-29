package remux

import (
	"bytes"
	"encoding/binary"
	"math"
)

// CodecError is a file whose picture is of a codec that MP4 has no place
// for here, or whose track lacks what a decoder needs.
type CodecError struct{ Codec string }

func (e *CodecError) Error() string { return "remux: a video in " + e.Codec }

// box is an MP4 box: its size, its type and its parts.
func box(kind string, parts ...[]byte) []byte {
	n := 8
	for _, p := range parts {
		n += len(p)
	}
	b := make([]byte, 0, n)
	b = binary.BigEndian.AppendUint32(b, uint32(n))
	b = append(b, kind...)
	for _, p := range parts {
		b = append(b, p...)
	}
	return b
}

// be is numbers in a row, big-endian, each as wide as its type.
func be(vs ...any) []byte {
	var b []byte
	for _, v := range vs {
		switch v := v.(type) {
		case uint8:
			b = append(b, v)
		case uint16:
			b = binary.BigEndian.AppendUint16(b, v)
		case uint32:
			b = binary.BigEndian.AppendUint32(b, v)
		case int32:
			b = binary.BigEndian.AppendUint32(b, uint32(v))
		case uint64:
			b = binary.BigEndian.AppendUint64(b, v)
		case int64:
			b = binary.BigEndian.AppendUint64(b, uint64(v))
		case string:
			b = append(b, v...)
		case []byte:
			b = append(b, v...)
		default:
			panic("remux: be")
		}
	}
	return b
}

// videoEntry is the sample entry of a track's picture: the codec's box
// around the configuration Matroska keeps as MP4 does.
func videoEntry(t *mkvTrack, first []byte) ([]byte, error) {
	var kind string
	var config []byte
	switch t.codec {
	case "V_MPEG4/ISO/AVC":
		if len(t.private) < 7 || t.private[0] != 1 {
			return nil, &CodecError{"avc1"}
		}
		kind, config = "avc1", box("avcC", t.private)
	case "V_MPEGH/ISO/HEVC":
		if len(t.private) < 23 {
			return nil, &CodecError{"hvc1"}
		}
		kind, config = "hvc1", box("hvcC", hvcC(t.private))
	case "V_AV1":
		if len(t.private) < 4 || t.private[0] != 0x81 {
			return nil, &CodecError{"av01"}
		}
		kind, config = "av01", box("av1C", t.private)
	case "V_VP9":
		kind, config = "vp09", box("vpcC", vpcC(t, first))
	default:
		return nil, &CodecError{t.codec}
	}
	if t.width <= 0 || t.height <= 0 || t.width > math.MaxUint16 || t.height > math.MaxUint16 {
		return nil, &CodecError{kind}
	}
	entry := be(uint32(0), uint16(0), uint16(1), // reserved, the data's reference
		make([]byte, 16), uint16(t.width), uint16(t.height),
		uint32(72<<16), uint32(72<<16), uint32(0), uint16(1),
		make([]byte, 32), uint16(24), uint16(0xffff))
	parts := [][]byte{entry, config}
	said := func(v uint64) bool { return v != 0 && v != 2 }
	if c := t.colour; said(c.matrix) || said(c.transfer) || said(c.primaries) || c.rng == 2 {
		or := func(v uint64) uint16 { // 2 is unspecified
			if v == 0 || v > 255 {
				return 2
			}
			return uint16(v)
		}
		parts = append(parts, box("colr", be("nclx", or(c.primaries), or(c.transfer), or(c.matrix), uint8(b2u(c.rng == 2))<<7)))
	}
	if w, h := t.display(); w != t.width || h != t.height {
		// A pixel's shape, w/width by h/height.
		x, y := uint32(w*t.height), uint32(h*t.width)
		g := gcd(x, y)
		parts = append(parts, box("pasp", be(x/g, y/g)))
	}
	return box(kind, parts...), nil
}

func b2u(b bool) uint8 {
	if b {
		return 1
	}
	return 0
}

func gcd(a, b uint32) uint32 {
	for b != 0 {
		a, b = b, a%b
	}
	return max(a, 1)
}

// display is the size a track's pictures show at, in square pixels: the
// file gives it in pixels, or as a shape alone.
func (t *mkvTrack) display() (w, h int) {
	if t.displayW <= 0 || t.displayH <= 0 {
		return t.width, t.height
	}
	if t.displayUnit != 0 { // a size on paper, or an aspect ratio
		return max(t.height*t.displayW/t.displayH, 1), t.height
	}
	// Pictures whose shape is off by the rounding of their size alone, as
	// a display size of 1280×719 of ones of 1920×1080, have none.
	if d := t.displayW*t.height - t.displayH*t.width; max(d, -d) <= max(t.width, t.height) {
		return t.width, t.height
	}
	return t.displayW, t.displayH
}

// hvcC is HEVC's configuration for an "hvc1" entry, which holds every
// parameter set of the stream: Matroska's does, and may not say so.
func hvcC(b []byte) []byte {
	b = bytes.Clone(b)
	for i, n := 23, int(b[22]); n > 0 && i+3 <= len(b); n-- {
		b[i] |= 0x80 // array_completeness
		count := int(binary.BigEndian.Uint16(b[i+1:]))
		for i += 3; count > 0 && i+2 <= len(b); count-- {
			i += 2 + int(binary.BigEndian.Uint16(b[i:]))
		}
	}
	return b
}

// vpcC is VP9's configuration, which Matroska need not have, from what it
// has and the first frame's header.
func vpcC(t *mkvTrack, first []byte) []byte {
	profile, level, depth, chroma := uint8(0), uint8(41), uint8(8), uint8(1)
	if len(first) > 0 && first[0]>>6 == 2 {
		profile = first[0]>>5&1 | first[0]>>4&1<<1
	}
	if profile >= 2 {
		depth = 10
	}
	// CodecPrivate is a list of features: an ID, a length, a byte.
	for b := t.private; len(b) >= 3 && b[1] == 1; b = b[3:] {
		switch b[0] {
		case 1:
			profile = b[2]
		case 2:
			level = b[2]
		case 3:
			depth = b[2]
		case 4:
			chroma = b[2]
		}
	}
	c := t.colour
	u := func(v uint64) uint8 {
		if v == 0 || v > 255 {
			return 2
		}
		return uint8(v)
	}
	return be(uint32(1<<24), profile, level, depth<<4|chroma&7<<1|b2u(c.rng == 2), u(c.primaries), u(c.transfer), u(c.matrix), uint16(0))
}

// sound is how a track's sound goes in MP4.
type sound struct {
	entry []byte
	rate  int // the track's timescale: samples a second
	// samples is how long a frame lasts that does not say it itself.
	samples int
	delay   int // samples of the codec's own at its start, not to be heard
	// roll is how many frames before one to decode for it to sound right,
	// or 0. AVFoundation plays a delay as the file says only where it says
	// this too: without, it takes AAC to have the 2112 samples of Apple's
	// encoder, and plays it 44 ms early.
	roll int
}

// soundOf is how a track's sound goes in MP4, or false for a codec that
// AVFoundation does not decode, as Vorbis and DTS. first is its first
// frame's first bytes.
func soundOf(t *mkvTrack, first []byte) (sound, bool) {
	s := sound{rate: int(t.rate)}
	channels := max(t.channels, 1)
	var kind string
	var config []byte
	switch t.codec {
	case "A_AAC":
		rate, long, ok := aacConfig(t.private)
		if !ok {
			return s, false
		}
		s.rate, s.samples = rate, long
		kind, config = "mp4a", box("esds", esds(t.private))
		s.roll = 1
	case "A_MPEG/L3":
		rate, long, ok := mp3Header(first)
		if !ok {
			return s, false
		}
		s.rate, s.samples = rate, long
		// QuickTime's own name: AVFoundation finds no sound in an "mp4a"
		// entry that says MP3.
		kind = ".mp3"
	case "A_AC3":
		rate, dac3, ok := ac3Header(first)
		if !ok {
			return s, false
		}
		s.rate, s.samples = rate, 1536
		kind, config = "ac-3", box("dac3", dac3)
	case "A_EAC3":
		rate, long, dec3, ok := eac3Header(first)
		if !ok {
			return s, false
		}
		s.rate, s.samples = rate, long
		kind, config = "ec-3", box("dec3", dec3)
	case "A_OPUS":
		h := t.private
		if len(h) < 19 || string(h[:8]) != "OpusHead" {
			return s, false
		}
		le := binary.LittleEndian
		dops := be(uint8(0), h[9], le.Uint16(h[10:]), le.Uint32(h[12:]), le.Uint16(h[16:]), h[18])
		if h[18] != 0 {
			if len(h) < 21+int(h[9]) {
				return s, false
			}
			dops = append(dops, h[19:21+int(h[9])]...)
		}
		s.rate, s.samples = 48000, 960
		channels = int(h[9])
		kind, config = "Opus", box("dOps", dops)
		s.delay = int(le.Uint16(h[10:]))
		s.roll = 4 // 80 ms of the usual 20 ms packets
	case "A_FLAC":
		// "fLaC", then its metadata, the stream's own first.
		if len(t.private) < 42 || string(t.private[:4]) != "fLaC" || t.private[4]&0x7f != 0 {
			return s, false
		}
		info := t.private[8:42]
		s.rate = int(info[10])<<12 | int(info[11])<<4 | int(info[12])>>4
		s.samples = max(int(binary.BigEndian.Uint16(info[2:])), 1)
		kind, config = "fLaC", box("dfLa", be(uint32(0), uint32(0x80<<24|34), info))
	case "A_ALAC":
		if len(t.private) < 24 {
			return s, false
		}
		s.samples = int(max(min(binary.BigEndian.Uint32(t.private), 1<<16), 1))
		s.rate = int(binary.BigEndian.Uint32(t.private[20:]))
		kind, config = "alac", box("alac", be(uint32(0), t.private[:24]))
	default:
		return s, false
	}
	if s.rate <= 0 || s.rate > 768000 {
		return s, false
	}
	if t.delay > 0 {
		s.delay = int(math.Round(float64(t.delay) * float64(s.rate) / 1e9))
	}
	depth := t.depth
	if depth == 0 {
		depth = 16
	}
	rate := uint32(0) // too high for its field: the codec's box says it
	if s.rate <= math.MaxUint16 {
		rate = uint32(s.rate) << 16
	}
	s.entry = box(kind, be(uint32(0), uint16(0), uint16(1), uint64(0), uint16(channels), uint16(depth), uint32(0), rate), config)
	return s, true
}

// esds is an MPEG-4 elementary stream's descriptor, of AAC and its
// decoder's configuration.
func esds(config []byte) []byte {
	desc := func(tag uint8, parts ...[]byte) []byte {
		b := bytes.Join(parts, nil)
		n := len(b)
		return append([]byte{tag, 0x80 | uint8(n>>21), 0x80 | uint8(n>>14), 0x80 | uint8(n>>7), uint8(n & 0x7f)}, b...)
	}
	decoder := be(uint8(0x40), uint8(0x15), make([]byte, 11), desc(5, config)) // audio, and rates not said
	return be(uint32(0), desc(3, be(uint16(0), uint8(0)), desc(4, decoder), desc(6, []byte{2})))
}

// bits reads a header's bits, first to last, and zeros past its end.
type bits struct {
	b []byte
	n int
}

func (r *bits) read(n int) int {
	v := 0
	for range n {
		v <<= 1
		if i := r.n >> 3; i < len(r.b) {
			v |= int(r.b[i]>>(7-r.n&7)) & 1
		}
		r.n++
	}
	return v
}

// aacConfig is the rate and the length of a frame that an
// AudioSpecificConfig gives: those of AAC itself where bandwidth
// replication doubles them.
func aacConfig(b []byte) (rate, samples int, ok bool) {
	if len(b) < 2 {
		return 0, 0, false
	}
	r := &bits{b: b}
	object := func() int {
		if o := r.read(5); o != 31 {
			return o
		}
		return 32 + r.read(6)
	}
	rates := [...]int{96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050, 16000, 12000, 11025, 8000, 7350}
	freq := func() int {
		i := r.read(4)
		if i == 15 {
			return r.read(24)
		}
		if i < len(rates) {
			return rates[i]
		}
		return 0
	}
	o := object()
	rate = freq()
	r.read(4) // channels
	if o == 5 || o == 29 {
		freq()
		o = object()
	}
	samples = 1024
	if (o <= 4 || o == 23) && r.read(1) == 1 {
		samples = 960
		if o == 23 {
			samples = 480
		}
	} else if o == 23 || o == 39 {
		samples = 512
	}
	return rate, samples, rate > 0
}

func mp3Header(b []byte) (rate, samples int, ok bool) {
	if len(b) < 4 || b[0] != 0xff || b[1]&0xe6 != 0xe2 { // layer III
		return 0, 0, false
	}
	i := b[2] >> 2 & 3
	if i == 3 {
		return 0, 0, false
	}
	rate = [...]int{44100, 48000, 32000}[i]
	switch b[1] >> 3 & 3 {
	case 3: // MPEG-1
		return rate, 1152, true
	case 2:
		return rate / 2, 576, true
	case 0:
		return rate / 4, 576, true
	}
	return 0, 0, false
}

var ac3Rates = [...]int{48000, 44100, 32000}

func ac3Header(b []byte) (rate int, dac3 []byte, ok bool) {
	if len(b) < 8 || b[0] != 0x0b || b[1] != 0x77 {
		return 0, nil, false
	}
	r := &bits{b: b, n: 32}
	fscod, size, bsid, bsmod, acmod := r.read(2), r.read(6), r.read(5), r.read(3), r.read(3)
	if fscod == 3 || size > 37 || bsid > 10 {
		return 0, nil, false
	}
	if acmod&1 != 0 && acmod != 1 {
		r.read(2)
	}
	if acmod&4 != 0 {
		r.read(2)
	}
	if acmod == 2 {
		r.read(2)
	}
	v := fscod<<22 | bsid<<17 | bsmod<<14 | acmod<<11 | r.read(1)<<10 | size>>1<<5
	return ac3Rates[fscod] >> max(bsid-8, 0), []byte{uint8(v >> 16), uint8(v >> 8), uint8(v)}, true
}

// eac3Header reads the frames of an access unit, one of each substream.
func eac3Header(b []byte) (rate, samples int, dec3 []byte, ok bool) {
	var main struct{ fscod, bsid, acmod, lfe int }
	units, dependent, first := 0, 0, 0
	for p := b; len(p) >= 6 && p[0] == 0x0b && p[1] == 0x77; {
		r := &bits{b: p, n: 16}
		kind, id, size := r.read(2), r.read(3), (r.read(11)+1)*2
		fscod, blocks := r.read(2), 0
		if fscod == 3 {
			r.read(2) // half rates
			return 0, 0, nil, false
		}
		blocks = [...]int{1, 2, 3, 6}[r.read(2)]
		acmod, lfe, bsid := r.read(3), r.read(1), r.read(5)
		if bsid <= 10 || bsid > 16 {
			return 0, 0, nil, false
		}
		switch {
		case kind == 1:
			dependent = 1
		case id == 0:
			if units == 0 {
				rate = ac3Rates[fscod]
				main.fscod, main.bsid, main.acmod, main.lfe = fscod, bsid, acmod, lfe
			}
			units++
			samples += blocks * 256
		}
		first += size
		if size > len(p) {
			break
		}
		p = p[size:]
	}
	if units == 0 || samples == 0 {
		return 0, 0, nil, false
	}
	kbps := min(first*8*rate/samples/1000, 1<<13-1)
	v := uint64(kbps)<<3 | 0 // one independent substream
	v = v<<2 | uint64(main.fscod)
	v = v<<5 | uint64(main.bsid)
	v = v<<5 | 0 // reserved, asvc, bsmod
	v = v<<3 | uint64(main.acmod)
	v = v<<1 | uint64(main.lfe)
	v = v<<3 | 0
	v = v<<4 | uint64(dependent)
	n := 39
	if dependent > 0 {
		v = v << 9 // where its channels are, which the stream says
		n = 48
	} else {
		v = v << 1
		n = 40
	}
	for ; n > 0; n -= 8 {
		dec3 = append(dec3, uint8(v>>(n-8)))
	}
	return rate, samples, dec3, true
}

// opusSamples is how long an Opus packet lasts, at 48 kHz.
func opusSamples(b []byte) int {
	if len(b) == 0 {
		return 0
	}
	c := int(b[0] >> 3)
	var n int
	switch {
	case c >= 16: // CELT: 2.5 to 20 ms
		n = 120 << (c & 3)
	case c >= 12: // hybrid: 10 or 20
		n = 480 << (c & 1)
	case c&3 == 3:
		n = 2880
	default: // SILK: 10 to 60
		n = 480 << (c & 3)
	}
	switch b[0] & 3 {
	case 0:
	case 3:
		if len(b) < 2 {
			return 0
		}
		n *= int(b[1] & 0x3f)
	default:
		n *= 2
	}
	return min(n, 5760)
}

// flacSamples is how long a FLAC frame lasts, by its header.
func flacSamples(b []byte) int {
	if len(b) < 7 || b[0] != 0xff || b[1]&0xfe != 0xf8 {
		return 0
	}
	switch c := int(b[2] >> 4); {
	case c == 1:
		return 192
	case c >= 2 && c <= 5:
		return 576 << (c - 2)
	case c >= 8:
		return 256 << (c - 8)
	case c == 6 || c == 7:
		// After the frame's number, which is coded as UTF-8 is.
		i := 5
		for x := b[4]; x&0xc0 == 0xc0; x <<= 1 {
			i++
		}
		if c == 6 && i < len(b) {
			return int(b[i]) + 1
		}
		if c == 7 && i+1 < len(b) {
			return int(binary.BigEndian.Uint16(b[i:])) + 1
		}
	}
	return 0
}
