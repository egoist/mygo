package remux

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"sync"
)

// The IDs of Matroska's elements (RFC 9559), with their marker bits.
const (
	idEBML               = 0x1A45DFA3
	idSegment            = 0x18538067
	idInfo               = 0x1549A966
	idTimestampScale     = 0x2AD7B1
	idTracks             = 0x1654AE6B
	idTrackEntry         = 0xAE
	idTrackNumber        = 0xD7
	idTrackType          = 0x83
	idFlagEnabled        = 0xB9
	idFlagDefault        = 0x88
	idDefaultDuration    = 0x23E383
	idCodecID            = 0x86
	idCodecPrivate       = 0x63A2
	idCodecDelay         = 0x56AA
	idVideo              = 0xE0
	idPixelWidth         = 0xB0
	idPixelHeight        = 0xBA
	idDisplayWidth       = 0x54B0
	idDisplayHeight      = 0x54BA
	idDisplayUnit        = 0x54B2
	idColour             = 0x55B0
	idMatrix             = 0x55B1
	idRange              = 0x55B9
	idTransfer           = 0x55BA
	idPrimaries          = 0x55BB
	idAudio              = 0xE1
	idSamplingRate       = 0xB5
	idChannels           = 0x9F
	idBitDepth           = 0x6264
	idContentEncodings   = 0x6D80
	idContentEncoding    = 0x6240
	idEncodingScope      = 0x5032
	idCompression        = 0x5034
	idCompAlgo           = 0x4254
	idCompSettings       = 0x4255
	idEncryption         = 0x5035
	idSeekHead           = 0x114D9B74
	idSeek               = 0x4DBB
	idSeekID             = 0x53AB
	idSeekPosition       = 0x53AC
	idCues               = 0x1C53BB6B
	idCueTrackPositions  = 0xB7
	idCueClusterPosition = 0xF1
	idCluster            = 0x1F43B675
	idTimestamp          = 0xE7
	idSimpleBlock        = 0xA3
	idBlockGroup         = 0xA0
	idBlock              = 0xA1
	idBlockDuration      = 0x9B
	idReferenceBlock     = 0xFB
	idDiscardPadding     = 0x75A2
)

// unknownSize is the size of an element that does not say it, as those of
// a file written as it was recorded.
const unknownSize = -1

const (
	typeVideo = 1
	typeAudio = 2
)

// mkvTrack is a track, as its TrackEntry describes it, and its frames.
type mkvTrack struct {
	number, kind        uint64
	codec               string
	private             []byte
	disabled, secondary bool  // FlagEnabled 0, FlagDefault 0
	frameDuration       int64 // ns, or 0
	delay               int64 // CodecDelay, ns
	width, height       int
	displayW, displayH  int
	displayUnit         uint64
	colour              struct{ matrix, rng, transfer, primaries uint64 }
	rate                float64
	channels            int
	depth               int
	// strip is what every frame lacks at its start (header stripping),
	// opaque why its frames are not what the codec takes: compressed or
	// encrypted.
	strip  []byte
	opaque string
	// samples is how long a packet lasts, by its first bytes, for the
	// codecs whose do not all last as long, or nil.
	samples func(head []byte) int

	frames []frame
}

// frame is a frame of a track: where its bytes are, and its block's time.
type frame struct {
	off  int64
	time int64 // in the file's ticks
	size uint32
	lace uint8 // its place among the frames of its block, which share the time
	key  bool
	// samples is how long a packet of sound says it lasts, for the codecs
	// whose do not all last as long.
	samples uint16
	// duration, in ticks, and discard, in ns, are its block's, on the last
	// of its frames: 0 where the block does not say.
	duration int32
	discard  int32
}

// mkv is a Matroska file's tracks and the frames of those of pictures and
// sound.
type mkv struct {
	scale  int64 // ns a tick
	tracks []*mkvTrack
}

var (
	errEnd = fmt.Errorf("%w: it ends early", ErrFormat)
	// errBlock is a block that is damaged, which is passed over.
	errBlock = errors.New("remux: a damaged block")
)

// window reads a file a piece at a time, for the small elements between
// its frames, which it skips.
type window struct {
	r    io.ReaderAt
	size int64
	off  int64
	b    []byte
	buf  [4 << 10]byte
}

// at returns n bytes at off, until the next call.
func (w *window) at(off int64, n int) ([]byte, error) {
	if off < 0 || n < 0 || off > w.size-int64(n) {
		return nil, errEnd
	}
	if off < w.off || off+int64(n) > w.off+int64(len(w.b)) {
		if n > len(w.buf) {
			b := make([]byte, n)
			return b, full(w.r, b, off)
		}
		w.off, w.b = off, w.buf[:min(int64(len(w.buf)), w.size-off)]
		if err := full(w.r, w.b, off); err != nil {
			w.b = nil
			return nil, err
		}
	}
	i := int(off - w.off)
	return w.b[i : i+n], nil
}

// whole returns an element that holds no frames, its own copy of it.
func (w *window) whole(off, n int64) ([]byte, error) {
	if n > maxHeader {
		return nil, fmt.Errorf("%w: %d bytes of headers", ErrFormat, n)
	}
	b := make([]byte, n)
	return b, full(w.r, b, off)
}

// maxHeader bounds what whole reads: tracks take kilobytes, and a film's
// index some hundreds of them.
const maxHeader = 16 << 20

// full reads all of b at off.
func full(r io.ReaderAt, b []byte, off int64) error {
	n, err := r.ReadAt(b, off)
	if n == len(b) {
		return nil
	}
	if err == nil || err == io.EOF {
		return errEnd
	}
	return err
}

// vint reads a variable-length integer: its value, or for all ones
// unknownSize, and its length. An ID keeps its marker.
func (w *window) vint(off int64, id bool) (int64, int64, error) {
	b, err := w.at(off, 1)
	if err != nil {
		return 0, 0, err
	}
	n, mask := 1, byte(0x80)
	for ; n <= 8 && b[0]&mask == 0; n++ {
		mask >>= 1
	}
	if n > 8 || id && n > 4 {
		return 0, 0, fmt.Errorf("%w: no element at %d", ErrFormat, off)
	}
	if b, err = w.at(off, n); err != nil {
		return 0, 0, err
	}
	v := int64(b[0])
	if !id {
		v &= int64(mask) - 1
	}
	for _, c := range b[1:] {
		v = v<<8 | int64(c)
	}
	if !id && v == 1<<(7*n)-1 {
		v = unknownSize
	}
	return v, int64(n), nil
}

// element reads an element's header: its ID, the size of its data, or
// unknownSize, and where that starts.
func (w *window) element(off int64) (id, size, data int64, err error) {
	id, n, err := w.vint(off, true)
	if err != nil {
		return 0, 0, 0, err
	}
	size, m, err := w.vint(off+n, false)
	return id, size, off + n + m, err
}

func (w *window) uint(off, size int64) (uint64, error) {
	if size < 0 || size > 8 {
		return 0, fmt.Errorf("%w: a number of %d bytes", ErrFormat, size)
	}
	b, err := w.at(off, int(size))
	return beUint(b), err
}

func beUint(b []byte) uint64 {
	var v uint64
	for _, c := range b {
		v = v<<8 | uint64(c)
	}
	return v
}

func beFloat(b []byte) float64 {
	switch len(b) {
	case 4:
		return float64(math.Float32frombits(binary.BigEndian.Uint32(b)))
	case 8:
		return math.Float64frombits(binary.BigEndian.Uint64(b))
	}
	return 0
}

// children calls fn with each element in b, the data of a master element
// held in memory, until b ends or holds none.
func children(b []byte, fn func(id int64, data []byte)) {
	w := window{size: int64(len(b)), b: b}
	for off := int64(0); off < w.size; {
		id, size, data, err := w.element(off)
		if err != nil || size < 0 || size > w.size-data {
			return
		}
		fn(id, b[data:data+size])
		off = data + size
	}
}

// readMatroska reads the tracks of a Matroska or WebM file, and an index of
// its frames, without the frames themselves. A file that ends early, as one
// still downloading or cut off, has those it holds whole.
func readMatroska(r io.ReaderAt, size int64, canceled func() bool) (*mkv, error) {
	w := &window{r: r, size: size}
	id, n, data, err := w.element(0)
	if err != nil || id != idEBML || n < 0 {
		return nil, fmt.Errorf("%w: not Matroska", ErrFormat)
	}
	f := &mkv{scale: 1e6}
	// What comes before the clusters, which hold the frames.
	segment, seeks := int64(0), map[int64]int64{}
	off := data + n
	for {
		id, n, data, err := w.element(off)
		if err == errEnd {
			return f, nil
		}
		if err != nil {
			return nil, err
		}
		if id == idSegment && segment == 0 {
			// Its elements come next, whether it says its size or not.
			segment, off = data, data
			continue
		}
		if id == idCluster {
			break
		}
		if n < 0 || n > size-data {
			return f, nil // cut off
		}
		if id == idInfo || id == idTracks || id == idSeekHead {
			b, err := w.whole(data, n)
			if err != nil {
				return nil, err
			}
			children(b, func(id int64, b []byte) { f.header(id, b, seeks) })
		}
		off = data + n
	}
	if err := f.index(r, size, off, f.cues(w, segment, off, seeks), canceled); err != nil {
		return nil, err
	}
	f.settle()
	return f, nil
}

// header reads an element of the segment's information, tracks or table of
// contents, which seeks gets.
func (f *mkv) header(id int64, b []byte, seeks map[int64]int64) {
	switch id {
	case idTimestampScale:
		if v := beUint(b); v > 0 && v <= 1e9 {
			f.scale = int64(v)
		}
	case idTrackEntry:
		t := readTrack(b)
		if f.track(t.number) == nil {
			f.tracks = append(f.tracks, t)
		}
	case idSeek:
		var what, where uint64
		children(b, func(id int64, b []byte) {
			switch id {
			case idSeekID:
				what = beUint(b)
			case idSeekPosition:
				where = beUint(b)
			}
		})
		seeks[int64(what)] = int64(min(where, math.MaxInt64/2))
	}
}

func (f *mkv) track(number uint64) *mkvTrack {
	for _, t := range f.tracks {
		if t.number == number {
			return t
		}
	}
	return nil
}

// cues returns where clusters start after the first, in order, by the
// file's own index, for frames to be read from several at once. A file that
// was not finished has none.
func (f *mkv) cues(w *window, segment, first int64, seeks map[int64]int64) []int64 {
	at, ok := seeks[idCues]
	if !ok {
		return nil
	}
	id, n, data, err := w.element(segment + at)
	if err != nil || id != idCues || n < 0 {
		return nil
	}
	b, err := w.whole(data, n)
	if err != nil {
		return nil
	}
	var starts []int64
	children(b, func(_ int64, b []byte) { // CuePoint
		children(b, func(id int64, b []byte) {
			if id != idCueTrackPositions {
				return
			}
			children(b, func(id int64, b []byte) {
				if v := beUint(b); id == idCueClusterPosition && v < math.MaxInt64/2 && segment+int64(v) > first {
					starts = append(starts, segment+int64(v))
				}
			})
		})
	})
	slices.Sort(starts)
	return slices.Compact(starts)
}

// index reads where the frames are, from the first cluster on. A disk
// answers many reads at once sooner than one after another, and a film
// takes hundreds of thousands: starts, where the file says clusters start,
// share them out. If a part does not end where the next starts, the file's
// index is not of this file, and it is read from first to last.
func (f *mkv) index(r io.ReaderAt, size, first int64, starts []int64, canceled func() bool) error {
	const workers = 16
	ends := []int64{}
	for i := 1; i < workers && len(starts) >= workers; i++ {
		ends = append(ends, starts[i*len(starts)/workers])
	}
	ends = append(ends, size)
	type part struct {
		frames [][]frame
		end    int64
		err    error
	}
	parts := make([]part, len(ends))
	var wg sync.WaitGroup
	for i, end := range ends {
		wg.Go(func() {
			p, from := &parts[i], first
			if i > 0 {
				from = ends[i-1]
			}
			p.frames, p.end, p.err = f.scan(&window{r: r, size: size}, from, end, canceled)
		})
	}
	wg.Wait()
	for i, p := range parts {
		if p.err != nil {
			return p.err
		}
		if i < len(parts)-1 && p.end != ends[i] {
			return f.index(r, size, first, nil, canceled)
		}
	}
	for k, t := range f.tracks {
		n := 0
		for _, p := range parts {
			n += len(p.frames[k])
		}
		t.frames = make([]frame, 0, n)
		for _, p := range parts {
			t.frames = append(t.frames, p.frames[k]...)
		}
	}
	return nil
}

// scan reads where the frames of the clusters from off to end are, by
// track, and returns where it stopped: at end, but in a file that is cut
// off or damaged.
func (f *mkv) scan(w *window, off, end int64, canceled func() bool) ([][]frame, int64, error) {
	frames := make([][]frame, len(f.tracks))
	var cluster int64 // its time
	for step := 0; off < end; step++ {
		if step&1023 == 0 && canceled() {
			return nil, off, errors.New("remux: closed")
		}
		id, n, data, err := w.element(off)
		if err != nil || id == idSegment { // another file after this one, whose times start over
			break
		}
		if id == idCluster {
			off = data
			continue
		}
		if n < 0 || n > w.size-data {
			break
		}
		switch id {
		case idTimestamp:
			var v uint64
			v, err = w.uint(data, n)
			cluster = int64(min(v, math.MaxInt64/2))
		case idSimpleBlock:
			err = f.block(w, frames, data, n, cluster, blockInfo{simple: true})
		case idBlockGroup:
			err = f.group(w, frames, data, n, cluster)
		}
		if err != nil && !errors.Is(err, errBlock) {
			return nil, off, err
		}
		off = data + n
	}
	return frames, off, nil
}

// settle has the file's times in ticks an MP4's timescale can count, a
// whole number of them a second, whatever its own are: milliseconds, or,
// for others than those, microseconds.
func (f *mkv) settle() {
	if f.scale >= 1000 && 1e9%f.scale == 0 {
		return
	}
	for _, t := range f.tracks {
		for i := range t.frames {
			fr := &t.frames[i]
			fr.time = int64(float64(fr.time) * float64(f.scale) / 1000)
			fr.duration = int32(min(int64(fr.duration)*f.scale/1000, math.MaxInt32))
		}
	}
	f.scale = 1000
}

func readTrack(b []byte) *mkvTrack {
	t := &mkvTrack{}
	children(b, func(id int64, b []byte) {
		switch id {
		case idTrackNumber:
			t.number = beUint(b)
		case idTrackType:
			t.kind = beUint(b)
		case idFlagEnabled:
			t.disabled = beUint(b) == 0
		case idFlagDefault:
			t.secondary = beUint(b) == 0
		case idDefaultDuration:
			t.frameDuration = int64(min(beUint(b), 1e12))
		case idCodecID:
			t.codec = string(trimZeros(b))
		case idCodecPrivate:
			t.private = b
		case idCodecDelay:
			t.delay = int64(min(beUint(b), 1e10))
		case idVideo:
			children(b, t.readVideo)
		case idAudio:
			children(b, func(id int64, b []byte) {
				switch id {
				case idSamplingRate:
					t.rate = beFloat(b)
				case idChannels:
					t.channels = int(min(beUint(b), 255))
				case idBitDepth:
					t.depth = int(min(beUint(b), 64))
				}
			})
		case idContentEncodings:
			children(b, func(id int64, b []byte) {
				if id == idContentEncoding {
					t.readEncoding(b)
				}
			})
		}
	})
	switch t.codec {
	case "A_OPUS":
		t.samples = opusSamples
	case "A_FLAC":
		t.samples = flacSamples
	}
	return t
}

func (t *mkvTrack) readVideo(id int64, b []byte) {
	dim := func() int { return int(min(beUint(b), 1<<16)) }
	switch id {
	case idPixelWidth:
		t.width = dim()
	case idPixelHeight:
		t.height = dim()
	case idDisplayWidth:
		t.displayW = dim()
	case idDisplayHeight:
		t.displayH = dim()
	case idDisplayUnit:
		t.displayUnit = beUint(b)
	case idColour:
		children(b, func(id int64, b []byte) {
			switch id {
			case idMatrix:
				t.colour.matrix = beUint(b)
			case idRange:
				t.colour.rng = beUint(b)
			case idTransfer:
				t.colour.transfer = beUint(b)
			case idPrimaries:
				t.colour.primaries = beUint(b)
			}
		})
	}
}

// readEncoding reads how a track's frames are stored: with bytes all of
// them start with stripped, as mkvmerge may, or in a way that is not
// undone here.
func (t *mkvTrack) readEncoding(b []byte) {
	scope, compressed, algo := uint64(1), false, uint64(0)
	var settings []byte
	children(b, func(id int64, b []byte) {
		switch id {
		case idEncodingScope:
			scope = beUint(b)
		case idEncryption:
			t.opaque = "encrypted"
		case idCompression:
			compressed = true
			children(b, func(id int64, b []byte) {
				switch id {
				case idCompAlgo:
					algo = beUint(b)
				case idCompSettings:
					settings = b
				}
			})
		}
	})
	const frames, stripping = 1, 3
	switch {
	case !compressed || scope&frames == 0:
	case algo != stripping || scope != frames:
		t.opaque = "compressed"
	default:
		t.strip = append(append([]byte{}, settings...), t.strip...)
	}
}

func trimZeros(b []byte) []byte {
	for i, c := range b {
		if c == 0 {
			return b[:i]
		}
	}
	return b
}

// whole is a frame, or its start, with what it misses.
func (t *mkvTrack) whole(b []byte) []byte {
	if len(t.strip) == 0 {
		return b
	}
	return slices.Concat(t.strip, b)
}

// blockInfo is what a block's group says of it.
type blockInfo struct {
	simple            bool // a SimpleBlock, which says itself whether it is a keyframe
	key               bool
	duration, discard int64
}

func (f *mkv) group(w *window, frames [][]frame, off, size, cluster int64) error {
	info := blockInfo{key: true}
	var block, n int64
	for end := off + size; off < end; {
		id, size, data, err := w.element(off)
		if err != nil {
			return err
		}
		if size < 0 || size > end-data {
			return errBlock
		}
		switch id {
		case idBlock:
			block, n = data, size
		case idReferenceBlock:
			info.key = false
		case idBlockDuration, idDiscardPadding:
			v, err := w.uint(data, size)
			if err != nil {
				return err
			}
			if id == idBlockDuration {
				info.duration = int64(min(v, math.MaxInt32))
			} else if s := int64(v<<(64-8*size)) >> (64 - 8*size); s > 0 && s < math.MaxInt32 {
				info.discard = s // signed: from the block's end, or, below 0, its start
			}
		}
		off = data + size
	}
	if n == 0 {
		return nil
	}
	return f.block(w, frames, block, n, cluster, info)
}

// block adds a block's frames to its track's.
func (f *mkv) block(w *window, frames [][]frame, off, size, cluster int64, info blockInfo) error {
	end := off + size
	number, n, err := w.vint(off, false)
	if err != nil {
		return err
	}
	k := slices.IndexFunc(f.tracks, func(t *mkvTrack) bool { return t.number == uint64(number) })
	if k < 0 {
		return nil
	}
	t := f.tracks[k]
	if t.kind != typeVideo && t.kind != typeAudio || t.opaque != "" {
		return nil
	}
	if size < n+3 {
		return errBlock
	}
	h, err := w.at(off+n, 3)
	if err != nil {
		return err
	}
	at, flags := cluster+int64(int16(binary.BigEndian.Uint16(h))), h[2]
	if info.simple {
		info.key = flags&0x80 != 0
	}
	p, before := off+n+3, len(frames[k])
	add := func(off, size int64, lace int) {
		if size <= 0 || size > math.MaxInt32 {
			return
		}
		fr := frame{off: off, time: at, size: uint32(size), lace: uint8(lace), key: info.key}
		if t.samples != nil {
			if b, err := w.at(off, int(min(size, 16))); err == nil {
				fr.samples = uint16(t.samples(t.whole(b)))
			}
		}
		frames[k] = append(frames[k], fr)
	}
	const xiph, fixed, ebml = 1, 2, 3
	lacing := flags >> 1 & 3
	if lacing == 0 {
		add(p, end-p, 0)
	} else {
		c, err := w.at(p, 1)
		if err != nil || p >= end {
			return errBlock
		}
		count := int(c[0]) + 1
		p++
		sizes := make([]int64, count)
		var sum int64
		switch lacing {
		case fixed:
			if (end-p)%int64(count) != 0 {
				return errBlock
			}
			for i := range sizes {
				sizes[i] = (end - p) / int64(count)
			}
			sum = end - p
		case xiph, ebml:
			for i := range count - 1 {
				if lacing == xiph {
					for {
						c, err := w.at(p, 1)
						if err != nil || p >= end {
							return errBlock
						}
						p++
						sizes[i] += int64(c[0])
						if c[0] != 255 {
							break
						}
					}
				} else {
					v, n, err := w.vint(p, false)
					if err != nil || v == unknownSize || p+n > end {
						return errBlock
					}
					p += n
					if i > 0 {
						// The difference from the one before, around the
						// middle of the integer's range.
						v += sizes[i-1] - (1<<(7*n-1) - 1)
					}
					sizes[i] = v
				}
				if sizes[i] < 0 || sizes[i] > end-p {
					return errBlock
				}
				sum += sizes[i]
			}
			sizes[count-1] = end - p - sum
			sum = end - p
		}
		if sizes[count-1] < 0 || sum != end-p {
			return errBlock
		}
		for i, n := range sizes {
			add(p, n, i)
			p += n
		}
	}
	if n := len(frames[k]); n > before {
		last := &frames[k][n-1]
		last.duration, last.discard = int32(info.duration), int32(info.discard)
	}
	return nil
}
